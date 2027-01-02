// Package instructions brings each person's shared instructions to the machines
// they turned them on for (docs/adr/0052-shared-instructions.md). It goes one
// way, from Stage to the machine, and always carries the whole wanted state, so
// a machine that was away only needs the latest.
package instructions

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentfiles"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// Statuses of a Machine.
const (
	// StatusUpdated: the machine has what its owner asked for. Files says
	// which of its files Stage leaves alone.
	StatusUpdated = "updated"
	// StatusPending: it is connected and has not answered yet.
	StatusPending = "pending"
	// StatusFailed: it could not write a file, or did not answer (Reason).
	StatusFailed = "failed"
	// StatusOffline: it catches up when it is back.
	StatusOffline = "offline"
	// StatusWorkerOutdated: its Stage is older than shared instructions.
	StatusWorkerOutdated = "worker_outdated"
)

// CodeOff: a file can take the shared instructions only while they are on and
// have a text.
const CodeOff = "instructions_off"

// Machine is one machine's use of its owner's text.
type Machine struct {
	MachineID int64  `json:"machineId"`
	Label     string `json:"label"`
	On        bool   `json:"on"`
	Extra     string `json:"extra"`
	Status    string `json:"status"`
	// Reason says why Status is failed, unless a file says it.
	Reason string `json:"reason,omitempty"`
	// Files is what the machine last answered while it is offline, and empty
	// when it has not since this server started.
	Files []agentfiles.File `json:"files"`
}

// Hub is the worker channel (workerchan.Hub).
type Hub interface {
	Advertisement(machineID int64) (*workerchan.Ready, string)
	CallRequiringKind(ctx context.Context, machineID int64, kind, requiredKind string, body any, timeout time.Duration) (json.RawMessage, error)
	OnReady(fn func(machineID int64))
}

// callTimeout bounds one machine's answer: it writes a few small files.
const callTimeout = 15 * time.Second

// Service reads what each person asked for and brings their machines to it.
type Service struct {
	store *db.Store
	hub   Hub
	local *agentfiles.Manager
	log   *slog.Logger

	mu sync.Mutex
	// machines has one delivery per machine at a time, so an older text never
	// lands after a newer one.
	machines map[int64]*sync.Mutex
	// files is what each machine last answered, to show while it is away.
	files map[int64][]agentfiles.File
}

// New is the service. local is the main server's own machine (nil: it keeps no
// files). A worker catches up as it becomes ready.
func New(store *db.Store, hub Hub, local *agentfiles.Manager, log *slog.Logger) *Service {
	s := &Service{store: store, hub: hub, local: local, log: log, machines: map[int64]*sync.Mutex{}, files: map[int64][]agentfiles.File{}}
	hub.OnReady(func(id int64) { go s.reconcile(context.Background(), id) })
	return s
}

// Save replaces user's text and brings it to every machine that uses it.
func (s *Service) Save(ctx context.Context, user int64, text string, revision int64) (db.Instructions, []Machine, error) {
	in, err := s.store.SaveInstructions(ctx, user, text, revision)
	if err != nil {
		return in, nil, err
	}
	mine, err := s.using(ctx, user)
	if err != nil {
		return in, nil, err
	}
	out := make([]Machine, len(mine))
	var wg sync.WaitGroup
	for i, m := range mine {
		wg.Go(func() {
			var err error
			if out[i], err = s.deliver(ctx, m.MachineID); err != nil {
				out[i] = view(m)
				out[i].Status, out[i].Reason = StatusFailed, err.Error()
			}
		})
	}
	wg.Wait()
	return in, out, nil
}

// Using is how each machine that uses user's text stands.
func (s *Service) Using(ctx context.Context, user int64) ([]Machine, error) {
	mine, err := s.using(ctx, user)
	if err != nil {
		return nil, err
	}
	out := make([]Machine, len(mine))
	for i, m := range mine {
		out[i], _ = s.known(m)
	}
	return out, nil
}

// using lists the machines that use user's text.
func (s *Service) using(ctx context.Context, user int64) ([]db.MachineInstructions, error) {
	all, err := s.store.ListMachineInstructions(ctx)
	return slices.DeleteFunc(all, func(m db.MachineInstructions) bool { return m.OwnerUserID != user || !m.On }), err
}

// Machine is how machine uses its owner's text. Only its owner sees it.
func (s *Service) Machine(ctx context.Context, user, machine int64) (Machine, error) {
	m, err := s.owned(ctx, user, machine)
	if err != nil {
		return Machine{}, err
	}
	out, _ := s.known(m)
	return out, nil
}

// SetMachine changes how user's machine uses their text, and brings it there.
func (s *Service) SetMachine(ctx context.Context, user, machine int64, p db.MachineInstructionsPatch) (Machine, error) {
	if _, err := s.store.SetMachineInstructions(ctx, user, machine, p); err != nil {
		return Machine{}, err
	}
	return s.deliver(ctx, machine)
}

// Use puts the shared instructions in agent's file on machine, in place of the
// person's own, edited or deleted one. What was there moves aside.
func (s *Service) Use(ctx context.Context, user, machine int64, agent string) (Machine, error) {
	defer s.lock(machine)()
	m, err := s.owned(ctx, user, machine)
	if err != nil {
		return Machine{}, err
	}
	w := wanted(m)
	if !w.On || w.Text == "" {
		return Machine{}, &db.ConflictError{Code: CodeOff, Msg: "Turn the shared instructions on for this machine and write a text first."}
	}
	st, err := s.send(ctx, machine, w, agent)
	if err != nil {
		return Machine{}, err
	}
	return s.answered(m, st), nil
}

// Files are the instructions files machine has now, to start a text from.
func (s *Service) Files(ctx context.Context, user, machine int64) ([]agentfiles.Existing, error) {
	if _, err := s.owned(ctx, user, machine); err != nil {
		return nil, err
	}
	if machine == db.LocalMachine {
		if s.local == nil {
			return nil, errNoFiles
		}
		return s.local.Existing(), nil
	}
	raw, err := s.hub.CallRequiringKind(ctx, machine, workerchan.KindWorkerAgentFilesRead, workerchan.KindWorkerAgentFilesRead, nil, callTimeout)
	if err != nil {
		return nil, err
	}
	var out workerchan.AgentFilesFound
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Instructions, nil
}

// Watch looks at every machine again each interval until ctx ends. Workers look
// at their own files themselves.
func (s *Service) Watch(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		ms, err := s.store.ListMachineInstructions(ctx)
		if err != nil && ctx.Err() == nil {
			s.log.Warn("shared instructions", "err", err)
		}
		var wg sync.WaitGroup
		for _, m := range ms {
			wg.Go(func() { s.reconcile(ctx, m.MachineID) })
		}
		wg.Wait()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) reconcile(ctx context.Context, machine int64) {
	if _, err := s.deliver(ctx, machine); err != nil && ctx.Err() == nil && !errors.Is(err, db.ErrNotFound) {
		s.log.Warn("shared instructions", "machine", machine, "err", err)
	}
}

// deliver brings machine to what its owner wants now. It outlives the request
// that asked for it: the change is saved already.
func (s *Service) deliver(ctx context.Context, machine int64) (Machine, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*callTimeout)
	defer cancel()
	defer s.lock(machine)()
	m, err := s.store.GetMachineInstructions(ctx, machine)
	if err != nil {
		return Machine{}, err
	}
	// The local look is cheap and puts right what changed on disk. A worker
	// does that itself, and only needs a state it does not have.
	if out, settled := s.known(m); settled && machine != db.LocalMachine {
		return out, nil
	}
	st, err := s.send(ctx, machine, wanted(m), "")
	var re *workerchan.RemoteError
	switch {
	case err == nil:
		return s.answered(m, st), nil
	case errors.Is(err, workerchan.ErrReplyTimeout), errors.Is(err, context.DeadlineExceeded), errors.Is(err, errNoFiles), errors.As(err, &re):
		out := view(m)
		out.Status, out.Reason = StatusFailed, err.Error()
		return out, nil
	case errors.Is(err, workerchan.ErrOffline), errors.Is(err, workerchan.ErrNegotiating), errors.Is(err, workerchan.ErrLostReply):
		return s.away(m), nil
	}
	return Machine{}, err
}

// send applies w on machine and returns what its files are then. use is an
// agent whose file makes way ("": none does).
func (s *Service) send(ctx context.Context, machine int64, w agentfiles.Wanted, use string) (*agentfiles.State, error) {
	if machine == db.LocalMachine {
		switch {
		case s.local == nil:
			return nil, errNoFiles
		case use == "":
			return s.local.Apply(w), nil
		}
		st, err := s.local.Use(w, use)
		if err != nil {
			return nil, &workerchan.RemoteError{Code: workerchan.CodeAgentNotFound, Message: err.Error()}
		}
		return st, nil
	}
	raw, err := s.hub.CallRequiringKind(ctx, machine, workerchan.KindWorkerAgentFiles, workerchan.KindWorkerAgentFiles,
		workerchan.AgentFilesRequest{Instructions: &workerchan.InstructionsRequest{Wanted: w, Use: use}}, callTimeout)
	if err != nil {
		return nil, err
	}
	var out workerchan.AgentFiles
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	if out.Instructions == nil {
		return nil, &workerchan.RemoteError{Code: workerchan.CodeInternal, Message: "The worker did not say what it did."}
	}
	return out.Instructions, nil
}

var errNoFiles = errors.New("this server keeps no instructions files")

// known is m as its machine last reported it. settled is false while asking the
// machine could change that.
func (s *Service) known(m db.MachineInstructions) (out Machine, settled bool) {
	var st *agentfiles.State
	if m.MachineID == db.LocalMachine {
		st = s.local.State()
	} else {
		ready, _ := s.hub.Advertisement(m.MachineID)
		out = view(m)
		switch {
		case ready == nil:
			return s.away(m), true
		case !slices.Contains(ready.ChannelKinds, workerchan.KindWorkerAgentFiles):
			out.Status = StatusWorkerOutdated
			return out, true
		case ready.AgentFiles != nil:
			st = ready.AgentFiles.Instructions
		}
	}
	if st == nil || st.Wanted != wanted(m).Digest() {
		out = view(m)
		out.Status = StatusPending
		return out, false
	}
	return s.answered(m, st), true
}

func (s *Service) owned(ctx context.Context, user, machine int64) (db.MachineInstructions, error) {
	m, err := s.store.GetMachineInstructions(ctx, machine)
	if err == nil && m.OwnerUserID != user {
		err = db.NotMachineOwner()
	}
	return m, err
}

func (s *Service) lock(machine int64) (unlock func()) {
	s.mu.Lock()
	l := s.machines[machine]
	if l == nil {
		l = &sync.Mutex{}
		s.machines[machine] = l
	}
	s.mu.Unlock()
	l.Lock()
	return l.Unlock
}

func wanted(m db.MachineInstructions) agentfiles.Wanted {
	if !m.On {
		return agentfiles.Wanted{}
	}
	return agentfiles.Wanted{On: true, Text: agentfiles.Compose(m.Text, m.Extra)}
}

func view(m db.MachineInstructions) Machine {
	return Machine{MachineID: m.MachineID, Label: m.Label, On: m.On, Extra: m.Extra, Files: []agentfiles.File{}}
}

func (s *Service) away(m db.MachineInstructions) Machine {
	out := view(m)
	out.Status = StatusOffline
	s.mu.Lock()
	defer s.mu.Unlock()
	if files := s.files[m.MachineID]; files != nil {
		out.Files = files
	}
	return out
}

func (s *Service) answered(m db.MachineInstructions, st *agentfiles.State) Machine {
	s.mu.Lock()
	s.files[m.MachineID] = st.Files
	s.mu.Unlock()
	out := view(m)
	out.Status, out.Files = StatusUpdated, st.Files
	if st.Failed() {
		out.Status = StatusFailed
	}
	return out
}
