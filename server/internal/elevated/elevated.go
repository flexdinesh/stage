// Package elevated is the server side of elevated commands (ADR 0048): an
// agent asks or a person types a command, a person approves it, a machine
// runs it (package elevate) and the person answers what it asks. Passwords
// and hidden replies pass through sealed and are never kept. What a command
// prints stays in memory; the database keeps the command and its outcome.
package elevated

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/elevate"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

const (
	// Expiry is how long a request waits for a person.
	Expiry = 24 * time.Hour

	maxOutput  = 64 << 10
	toldOutput = 6 << 10
	maxReason  = 2000
	recent     = 20

	sweepEvery  = 30 * time.Second
	retryHost   = 2 * time.Second
	pollWait    = 20 * time.Second
	startWait   = 30 * time.Second
	hostTimeout = 20 * time.Second
	// A run never outlives this on its machine (elevate's own limit, and
	// time to hear of it).
	forgetRun = 25 * time.Hour
	// toldGrace lets an agent that is waiting read the result itself.
	toldGrace = 3 * time.Second
	tellRetry = 20 * time.Second
	tellFor   = 6 * time.Hour
	keepLive  = time.Hour
)

// Service owns every elevated command of this server.
type Service struct {
	Store *db.Store
	Log   *slog.Logger
	// Host is a hosted machine's runner.
	Host func(machine int64) (elevate.Host, bool)
	// Notify alerts the task's owner that a command waits for them.
	Notify func(ctx context.Context, task int64, attempt int, marker string)
	// Tell sends the task's session a message, or says why it can't yet. It
	// gets the same id again when retried.
	Tell func(ctx context.Context, task int64, attempt int, id, text string) error

	ctx   context.Context
	loops sync.WaitGroup
	mu    sync.Mutex
	live  map[string]*live
}

// live is what the server knows of a command beyond its record.
type live struct {
	task     int64
	attempt  int
	status   elevate.Status
	out      []byte
	rejected bool // the last password was wrong
	offline  bool
	// marker names the current wait for the user in links ("": none).
	marker  string
	told    bool
	changed chan struct{}
	at      time.Time
}

// Start picks up what an earlier process left and runs until ctx ends.
func (s *Service) Start(ctx context.Context) error {
	s.ctx = ctx
	open, err := s.Store.OpenElevated(ctx)
	if err != nil {
		return err
	}
	for _, e := range open {
		switch e.State {
		case db.ElevatedPending:
			s.update(e, func(l *live) { l.marker = uuid.NewString() })
		case db.ElevatedRunning:
			s.follow(e)
		default:
			s.tell(e)
		}
	}
	s.loops.Go(func() {
		t := time.NewTicker(sweepEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.Sweep(time.Now())
			}
		}
	})
	return nil
}

// Wait returns once the loops ended.
func (s *Service) Wait() { s.loops.Wait() }

// update changes e's live entry and wakes who waits on it.
func (s *Service) update(e db.Elevated, fn func(*live)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.entry(e)
	fn(l)
	l.at = time.Now()
	close(l.changed)
	l.changed = make(chan struct{})
}

func (s *Service) changed(id string) <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l := s.live[id]; l != nil {
		return l.changed
	}
	return nil
}

func (s *Service) entry(e db.Elevated) *live {
	l := s.live[e.ID]
	if l == nil {
		if s.live == nil {
			s.live = map[string]*live{}
		}
		l = &live{attempt: e.Attempt, changed: make(chan struct{}), at: time.Now()}
		if e.TaskID != nil {
			l.task = *e.TaskID
		}
		s.live[e.ID] = l
	}
	return l
}

// Sweep ends what nobody can answer any more and forgets old output. Start
// runs it every 30 seconds.
func (s *Service) Sweep(now time.Time) {
	open, err := s.Store.OpenElevated(s.ctx)
	if err != nil {
		s.Log.Warn("elevated commands", "err", err)
		return
	}
	keep := map[string]bool{}
	for _, e := range open {
		keep[e.ID] = true
		current, access, err := s.Store.ElevatedCurrent(s.ctx, e)
		over := !current || !access
		switch {
		case err != nil:
			// Unknown is not over.
			s.Log.Warn("elevated command", "err", err)
		case e.State == db.ElevatedPending && (over || !now.Before(e.Expires)):
			_ = s.end(e, db.ElevatedExpired)
		case e.State == db.ElevatedRunning && over:
			// Its run is over or its person lost the machine, so nobody can
			// answer it. One offline is stopped once it is back.
			if h, ok := s.Host(e.MachineID); ok {
				ctx, cancel := context.WithTimeout(s.ctx, hostTimeout)
				_ = h.Stop(ctx, e.RunID)
				cancel()
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, l := range s.live {
		if !keep[id] && now.Sub(l.at) > keepLive {
			delete(s.live, id)
		}
	}
}

// Marker is the marker of task's command that waits for its owner ("":
// none). Attempt 0 matches any.
func (s *Service) Marker(task int64, attempt int) string {
	if s == nil || task == 0 {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.live {
		if l.task == task && l.marker != "" && (attempt == 0 || attempt == l.attempt) {
			return l.marker
		}
	}
	return ""
}

func (s *Service) announce(e db.Elevated) {
	marker := uuid.NewString()
	s.update(e, func(l *live) { l.marker = marker })
	if e.TaskID != nil && s.Notify != nil {
		s.Notify(s.ctx, *e.TaskID, e.Attempt, marker)
	}
}

// Request is a command to run.
type Request struct {
	// RequestID makes a retry return the first request.
	RequestID string `json:"requestId"`
	// MachineID is where it runs (nil: the session's machine).
	MachineID *int64   `json:"machineId"`
	Command   []string `json:"command"`
	Root      bool     `json:"root"`
	Dir       string   `json:"dir"`
	Reason    string   `json:"reason"`
}

func unavailable(format string, args ...any) error {
	return &db.ConflictError{Code: "elevated_unavailable", Msg: fmt.Sprintf(format, args...)}
}

// hostError is why a machine refused, for the person who asked.
func hostError(err error) error {
	var re *workerchan.RemoteError
	switch {
	case errors.Is(err, workerchan.ErrOffline), errors.Is(err, workerchan.ErrNegotiating):
		return unavailable("The machine is offline. Try again when it is connected.")
	case errors.As(err, &re):
		if re.Code == workerchan.CodeOperationUnavailable {
			return unavailable("Update Stage on that machine to run commands there.")
		}
		return unavailable("%s", sentence(re.Message))
	}
	return unavailable("%s", sentence(err.Error()))
}

func sentence(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + strings.TrimSuffix(s[1:], ".") + "."
}

// Support says what machine can run now.
func (s *Service) Support(ctx context.Context, machine int64) elevate.Support {
	h, ok := s.Host(machine)
	if !ok {
		return elevate.Support{Reason: "The machine is offline. Try again when it is connected."}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	sup, err := h.Support(ctx)
	if err != nil {
		var ce *db.ConflictError
		errors.As(hostError(err), &ce)
		return elevate.Support{Reason: ce.Msg}
	}
	return sup
}

// agentRun is the run whose session calls. An earlier session of its task has
// none.
func (s *Service) agentRun(ctx context.Context, caller db.CallerSession) (db.ElevatedRun, error) {
	run, err := s.Store.ElevatedRun(ctx, caller.TaskID, db.LiveRead)
	if err == nil && run.Session != caller.Ref {
		err = db.ErrSessionUnavailable
	}
	return run, err
}

// Ask records a command the caller's task wants to run.
func (s *Service) Ask(ctx context.Context, caller db.CallerSession, in Request) (Status, error) {
	run, err := s.agentRun(ctx, caller)
	if err != nil {
		return Status{}, err
	}
	machine, err := s.target(ctx, run, in.MachineID)
	if err != nil {
		return Status{}, err
	}
	task := caller.TaskID
	if !run.Working {
		return Status{}, db.ErrSessionUnavailable
	}
	if _, err := uuid.Parse(in.RequestID); err != nil {
		return Status{}, db.Invalid("requestId must be a UUID")
	}
	e, added, err := s.add(ctx, db.Elevated{TaskID: &task, Attempt: run.Attempt, MachineID: machine.ID, MachineLabel: machine.Label}, in)
	if err != nil {
		return Status{}, onMachine(e, err)
	}
	if added {
		s.announce(e)
	}
	return s.status(e), nil
}

// target is the machine a run's command goes to: the one it names, else the
// run's own. Only one its account may use, since nobody could approve it
// elsewhere.
func (s *Service) target(ctx context.Context, run db.ElevatedRun, named *int64) (db.MachineInfo, error) {
	id, refused := run.MachineID, error(db.ErrElevatedAccess)
	if named != nil {
		if id, refused = *named, db.ErrElevatedMachine; id < 1 {
			return db.MachineInfo{}, refused
		}
	}
	access, err := s.Store.ElevatedAccess(ctx, id)
	if err != nil {
		return db.MachineInfo{}, err
	}
	if !access.Use {
		return db.MachineInfo{}, refused
	}
	m, err := s.Store.GetMachineInfo(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		err = refused
	}
	return m, err
}

// onMachine names e's machine in a refusal: the run may use several.
func onMachine(e db.Elevated, err error) error {
	var ce *db.ConflictError
	if e.TaskID == nil || e.MachineLabel == "" || !errors.As(err, &ce) || ce.Code != "elevated_unavailable" && ce.Code != db.ErrElevatedOff.Code {
		return err
	}
	return &db.ConflictError{Code: ce.Code, Msg: e.MachineLabel + ": " + ce.Msg}
}

func (s *Service) add(ctx context.Context, e db.Elevated, in Request) (db.Elevated, bool, error) {
	sup := s.Support(ctx, e.MachineID)
	if !sup.Available {
		return e, false, unavailable("%s", sup.Reason)
	}
	if in.Root && !sup.Root {
		return e, false, unavailable("Sudo is not installed on this machine.")
	}
	if in.Dir == "" {
		in.Dir = sup.Home
	}
	in.Dir = filepath.Clean(in.Dir)
	in.Reason = strings.TrimSpace(in.Reason)
	if len(in.Reason) > maxReason || !text(in.Reason) || !text(in.Dir) {
		return e, false, db.Invalid("reason and dir must be plain text, and reason at most %d bytes", maxReason)
	}
	if err := (elevate.Command{Argv: in.Command, Dir: in.Dir}).Validate(); err != nil {
		return e, false, db.Invalid("%s", err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	e.ID, e.RequestID, e.Argv, e.Root, e.Dir, e.Reason = uuid.NewString(), in.RequestID, in.Command, in.Root, in.Dir, in.Reason
	e.User, e.State, e.Created, e.Expires = sup.User, db.ElevatedPending, now, now.Add(Expiry)
	got, err := s.Store.AddElevated(ctx, e)
	return got, got.ID == e.ID, err
}

func text(s string) bool { return utf8.ValidString(s) && !strings.ContainsRune(s, 0) }

// Run starts a command a person typed for machine. line goes to a shell
// there. A wrong password leaves it waiting for another.
func (s *Service) Run(ctx context.Context, machine int64, line string, in Request, password []byte) (View, error) {
	v, _ := db.WorkViewerFrom(ctx)
	if access, err := s.Store.ElevatedAccess(ctx, machine); err != nil || v.Agent || !access.Use {
		if err == nil {
			err = db.ErrSessionUnavailable
		}
		return View{}, err
	}
	if strings.TrimSpace(line) == "" {
		return View{}, db.Invalid("command is required")
	}
	in.Command, in.RequestID, in.Reason = []string{"/bin/sh", "-c", line}, uuid.NewString(), ""
	if in.Root && len(password) == 0 {
		return View{}, errPassword
	}
	typed := db.Elevated{MachineID: machine}
	if v.AccountID > 0 {
		typed.AccountID = &v.AccountID
	}
	e, _, err := s.add(ctx, typed, in)
	if err != nil {
		return View{}, err
	}
	if err := s.approve(ctx, e, password); err != nil {
		if now, gerr := s.Store.ElevatedCommand(ctx, e.ID); gerr == nil && now.State == db.ElevatedPending {
			s.end(now, db.ElevatedDenied) // it never started and nobody waits for it
		}
		return View{}, err
	}
	return s.view(ctx, e.ID)
}

var errPassword = db.Invalid("password is required")

// authorize loads command id for a person who may answer it.
func (s *Service) authorize(ctx context.Context, id string) (db.Elevated, error) {
	e, err := s.Store.ElevatedCommand(ctx, id)
	if err != nil {
		return e, err
	}
	return e, s.Store.AuthorizeElevated(ctx, e)
}

// Decide answers a request: run it once, or not.
func (s *Service) Decide(ctx context.Context, id string, allow bool, password []byte) (View, error) {
	e, err := s.authorize(ctx, id)
	if err != nil {
		return View{}, err
	}
	if e.State != db.ElevatedPending || !time.Now().Before(e.Expires) {
		return View{}, db.ErrElevatedConflict
	}
	if allow {
		err = s.approve(ctx, e, password)
	} else {
		err = s.end(e, db.ElevatedDenied)
	}
	if err != nil {
		return View{}, onMachine(e, err)
	}
	return s.view(ctx, id)
}

func (s *Service) approve(ctx context.Context, e db.Elevated, password []byte) error {
	if e.Root && len(password) == 0 {
		return errPassword
	}
	if !elevate.ValidInput(password) {
		return db.Invalid("password must be one line")
	}
	m, err := s.Store.GetMachineInfo(ctx, e.MachineID)
	if err != nil {
		return err
	}
	if m.Elevated == db.ElevatedOff {
		return db.ErrElevatedOff
	}
	h, ok := s.Host(e.MachineID)
	if !ok {
		return hostError(workerchan.ErrOffline)
	}
	// The decision stands once made, also when the browser goes away.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), hostTimeout)
	defer cancel()
	run, now := e, time.Now().UTC().Truncate(time.Microsecond)
	run.State, run.RunID, run.Started = db.ElevatedRunning, uuid.NewString(), &now
	if v, ok := db.WorkViewerFrom(ctx); ok && v.AccountID > 0 {
		run.AccountID = &v.AccountID
	}
	opened, err := h.Open(ctx, elevate.Command{ID: run.RunID, Argv: e.Argv, Root: e.Root, Dir: e.Dir})
	if err != nil {
		return hostError(err)
	}
	if err := s.Store.ApproveElevated(ctx, e, run); err != nil {
		_ = h.Stop(ctx, run.RunID)
		return err
	}
	in, err := elevate.Seal(opened.Key, run.RunID, 0, e.Root, password)
	if err == nil {
		err = h.Send(ctx, in)
	}
	if err != nil {
		st, serr := h.Status(ctx, elevate.Query{ID: run.RunID})
		if serr == nil && (st.State == elevate.Opening || st.State == elevate.Unknown && !errors.Is(err, workerchan.ErrLostReply)) {
			// It did not start: the request waits as before.
			_ = h.Stop(ctx, run.RunID)
			if aerr := s.Store.AdvanceElevated(ctx, run, e); aerr != nil {
				return aerr
			}
			return hostError(err)
		}
	}
	s.update(run, func(l *live) {
		l.marker, l.rejected, l.status, l.out = "", false, elevate.Status{State: elevate.Running}, nil
	})
	s.follow(run)
	return nil
}

// Reply answers what command id asks.
func (s *Service) Reply(ctx context.Context, id string, text []byte, hidden bool) (View, error) {
	e, err := s.authorize(ctx, id)
	if err != nil {
		return View{}, err
	}
	h, err := s.running(e)
	if err != nil {
		return View{}, err
	}
	if !elevate.ValidInput(text) {
		return View{}, db.Invalid("a reply must be one line")
	}
	s.mu.Lock()
	st := s.entry(e).status
	s.mu.Unlock()
	if len(st.Key) == 0 {
		return View{}, onMachine(e, unavailable("The machine has not answered yet. Try again."))
	}
	ctx, cancel := context.WithTimeout(ctx, hostTimeout)
	defer cancel()
	in, err := elevate.Seal(st.Key, e.RunID, st.Seq, hidden, text)
	if err == nil {
		err = h.Send(ctx, in)
	}
	if err != nil {
		return View{}, onMachine(e, hostError(err))
	}
	s.update(e, func(l *live) {
		l.status.Seq = max(l.status.Seq, st.Seq+1)
		l.status.State, l.status.Prompt, l.marker = elevate.Running, nil, ""
	})
	return s.view(ctx, id)
}

// Stop ends running command id, for who may answer it or owns its machine.
func (s *Service) Stop(ctx context.Context, id string) (View, error) {
	e, err := s.Store.ElevatedCommand(ctx, id)
	if err != nil {
		return View{}, err
	}
	access, err := s.Store.ElevatedAccess(ctx, e.MachineID)
	if err == nil && !access.Own {
		err = s.Store.AuthorizeElevated(ctx, e)
	}
	if err != nil {
		return View{}, err
	}
	h, err := s.running(e)
	if err != nil {
		return View{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, hostTimeout)
	defer cancel()
	if err := h.Stop(ctx, e.RunID); err != nil {
		return View{}, onMachine(e, hostError(err))
	}
	if e, err = s.Store.ElevatedCommand(ctx, id); err != nil {
		return View{}, err
	}
	l, err := s.Store.ListElevated(ctx, e)
	return s.listed(l), err
}

func (s *Service) running(e db.Elevated) (elevate.Host, error) {
	if e.State != db.ElevatedRunning {
		return nil, db.ErrElevatedConflict
	}
	h, ok := s.Host(e.MachineID)
	if !ok {
		return nil, onMachine(e, hostError(workerchan.ErrOffline))
	}
	return h, nil
}

// end closes a request that did not run.
func (s *Service) end(e db.Elevated, state string) error {
	after, now := e, time.Now().UTC().Truncate(time.Microsecond)
	after.State, after.Ended, after.Told = state, &now, e.TaskID == nil
	if err := s.Store.AdvanceElevated(s.ctx, e, after); err != nil {
		return err
	}
	s.update(after, func(l *live) { l.marker, l.rejected = "", false })
	s.tell(after)
	return nil
}

// follow reads a running command from its machine until it ends. A lost
// connection is not the end: the machine keeps the run.
func (s *Service) follow(e db.Elevated) {
	s.loops.Go(func() {
		q := elevate.Query{ID: e.RunID, Revision: -1, WaitMS: int(pollWait / time.Millisecond)}
		for s.ctx.Err() == nil {
			st, err := s.poll(e, q)
			switch {
			case s.ctx.Err() != nil:
				return
			case err != nil && time.Since(*e.Started) > forgetRun:
				st = elevate.Status{State: elevate.Unknown}
			case err != nil:
				s.update(e, func(l *live) { l.offline = true })
				select {
				case <-s.ctx.Done():
				case <-time.After(retryHost):
				}
				continue
			case st.State == elevate.Opening && time.Since(*e.Started) > startWait:
				// Its first input never arrived.
				if h, ok := s.Host(e.MachineID); ok {
					_ = h.Stop(s.ctx, e.RunID)
				}
			}
			s.apply(e, st)
			if st.State.Done() {
				s.finish(e, st)
				return
			}
			q.Cursor, q.Revision = st.Cursor, st.Revision
		}
	})
}

func (s *Service) poll(e db.Elevated, q elevate.Query) (elevate.Status, error) {
	h, ok := s.Host(e.MachineID)
	if !ok {
		if _, err := s.Store.GetMachineInfo(s.ctx, e.MachineID); errors.Is(err, db.ErrNotFound) {
			return elevate.Status{State: elevate.Unknown}, nil // removed
		}
		return elevate.Status{}, workerchan.ErrOffline
	}
	return h.Status(s.ctx, q)
}

func (s *Service) apply(e db.Elevated, st elevate.Status) {
	waits := st.State == elevate.Asking || st.State == elevate.Screen
	fresh := false
	s.update(e, func(l *live) {
		l.out = append(l.out, st.Output...)
		if over := len(l.out) - maxOutput; over > 0 {
			if i := bytes.IndexByte(l.out[over:], '\n'); i >= 0 {
				over += i + 1
			}
			l.out = append([]byte(nil), l.out[over:]...)
		}
		st.Output = ""
		st.Seq = max(st.Seq, l.status.Seq)
		l.status, l.offline = st, false
		fresh = waits && l.marker == ""
		if !waits {
			l.marker = ""
		}
	})
	if fresh {
		s.announce(e)
	}
}

func (s *Service) finish(e db.Elevated, st elevate.Status) {
	after, now := e, time.Now().UTC().Truncate(time.Microsecond)
	after.Ended, after.Told, after.Overtime = &now, e.TaskID == nil, st.Overtime
	switch st.State {
	case elevate.Ended:
		after.State, after.ExitCode = db.ElevatedFailed, st.ExitCode
		if st.ExitCode != nil && *st.ExitCode == 0 {
			after.State = db.ElevatedSucceeded
		}
	case elevate.Stopped:
		after.State = db.ElevatedStopped
	case elevate.Rejected:
		after = e
		after.State, after.RunID, after.Started = db.ElevatedPending, "", nil
		if e.TaskID != nil {
			after.AccountID = nil // one typed by hand stays its person's
		}
	default:
		after.State = db.ElevatedLost
	}
	for {
		err := s.Store.AdvanceElevated(s.ctx, e, after)
		if err == nil {
			break
		}
		if errors.Is(err, db.ErrElevatedConflict) || s.ctx.Err() != nil {
			return
		}
		s.Log.Warn("record elevated command", "err", err)
		select {
		case <-s.ctx.Done():
		case <-time.After(retryHost):
		}
	}
	if after.State == db.ElevatedPending {
		// The person is there: show it again without another alert.
		s.update(after, func(l *live) { l.marker, l.rejected, l.status, l.out = uuid.NewString(), true, elevate.Status{}, nil })
		return
	}
	s.update(after, func(*live) {})
	s.tell(after)
}

// tell sends the task's session how its command ended, unless its agent
// read that itself.
func (s *Service) tell(e db.Elevated) {
	if e.TaskID == nil || e.Told || s.Tell == nil {
		return
	}
	s.loops.Go(func() {
		for wait := toldGrace; ; wait = tellRetry {
			select {
			case <-s.ctx.Done():
				return
			case <-time.After(wait):
			}
			now, err := s.Store.ElevatedCommand(s.ctx, e.ID)
			if errors.Is(err, db.ErrNotFound) || err == nil && now.Told {
				return
			}
			if err != nil {
				continue
			}
			current, access, err := s.Store.ElevatedCurrent(s.ctx, e)
			if err != nil {
				continue
			}
			if current && time.Since(*e.Ended) < tellFor {
				if err := s.Tell(s.ctx, *e.TaskID, e.Attempt, e.ID, s.message(e, access)); err != nil {
					s.Log.Debug("tell session", "task", *e.TaskID, "err", err)
					continue
				}
			}
			s.markTold(now)
			return
		}
	})
}

func (s *Service) markTold(e db.Elevated) {
	after := e
	after.Told = true
	if err := s.Store.AdvanceElevated(s.ctx, e, after); err != nil {
		s.Log.Warn("record elevated command", "err", err)
	}
}
