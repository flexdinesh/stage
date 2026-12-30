package db

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Run stop (ADR 0033 "Revocation", docs/execution.md "Run stop", #900). A
// stop request is persisted before anything is dispatched, so an offline
// worker, a lost acknowledgement or a restart never loses or invents one:
// pending until an adapter acknowledges it, unsupported or failed when it
// cannot, stopped only once a terminal observation of the same attempt
// arrived (or the attempt was rejected before dispatch). A machine owner
// names a run by its opaque handle, which reveals nothing about the work.

type (
	// AttemptStop is an attempt's stop request and run handle.
	AttemptStop = store.AttemptStop
	// RunOwner identifies a run attempt (task and attempt number).
	RunOwner = store.TaskSessionOwner
	// ActiveRun is a task launching, running or needing input.
	ActiveRun = store.ActiveRun
)

const (
	DispositionStop   = store.DispositionStop
	DispositionFinish = store.DispositionFinish
	StopPending       = store.StopPending
	StopAcknowledged  = store.StopAcknowledged
	StopUnsupported   = store.StopUnsupported
	StopFailed        = store.StopFailed
	StopStopped       = store.StopStopped

	// StopErrorHarness is the one stop_error_code: the harness refused or
	// failed the stop. Harness text is never stored.
	StopErrorHarness = "harness_error"
)

// ErrRunStopRequested fences a run whose stop was requested: no new
// interaction and no first dispatch (409 run_stopping).
var ErrRunStopRequested = &ConflictError{Code: "run_stopping", Msg: "A stop was requested for this run."}

// ErrRunNotActive: the handle names a run that is no longer the task's
// active attempt (409 run_not_active). Its stop state is still readable.
var ErrRunNotActive = &ConflictError{Code: "run_not_active", Msg: "This run is no longer active."}

// newRunHandle is a random opaque run handle.
func newRunHandle() (string, error) {
	var b [18]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "run_" + base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// ensureHandle gives attempt n of task id a run handle and returns it.
func ensureHandle(ctx context.Context, tx attemptsTx, id int64, n int) (string, error) {
	candidate, err := newRunHandle()
	if err != nil {
		return "", err
	}
	return tx.Attempts().EnsureHandle(ctx, id, n, candidate)
}

// attemptsTx is any transaction with attempts (store.Tx, ResourceTx).
type attemptsTx interface{ Attempts() store.Attempts }

// StopJobKind is the machine job (ADR 0041) that sends a pending stop until
// the harness answers or the run ends.
const StopJobKind = "machine.stop"

// StopJobArgs names the attempt a stop job stops.
type StopJobArgs struct {
	Task    int64 `json:"task"`
	Attempt int   `json:"attempt"`
}

// stopJobDelay leaves the request that recorded a stop time to send it and
// answer; the job takes over what is still pending then.
const stopJobDelay = 25 * time.Second

// stopTx is any transaction that can queue a stop (store.Tx, ResourceTx).
type stopTx interface {
	attemptsTx
	Connections() store.Connections
	Jobs() store.Jobs
}

// enqueueStop queues the job behind attempt n of task id's pending stop,
// once, on the machine of connection, to start at runAt.
func enqueueStop(ctx context.Context, tx stopTx, id int64, n int, connection int64, now, runAt time.Time) error {
	args, err := json.Marshal(StopJobArgs{Task: id, Attempt: n})
	if err != nil {
		return err
	}
	job := NewJob{Kind: StopJobKind, Args: args, RunAt: runAt,
		UniqueKey: strconv.FormatInt(id, 10) + "/" + strconv.Itoa(n)}
	machine, err := tx.Connections().MachineOf(ctx, connection)
	if err == nil {
		job.MachineID = &machine
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	_, _, err = tx.Jobs().Enqueue(ctx, now, job)
	return err
}

// StopPending reports whether attempt n of task id's stop still waits for
// an answer. It locks the task, as RequestStop does: called in the write that
// ends a stop job, it sees a stop requested again meanwhile, which found
// that job still live and queued no other.
func (s *Store) StopPending(ctx context.Context, id int64, n int) (bool, error) {
	return write(ctx, s, func(tx store.Tx) (bool, error) {
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return false, err
		}
		a, err := tx.Attempts().Get(ctx, id, n)
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		return a.Stop.State == StopPending, err
	})
}

// activeState: a task state with a live run.
func activeState(s TaskState) bool {
	return s == StateLaunching || s == StateRunning || s == StateNeedsInput
}

// StopRequest is the outcome of recording a stop.
type StopRequest struct {
	Run    RunOwner
	Handle string
	Stop   AttemptStop
	// Dispatch: the stop should be sent now (newly pending, or retried
	// after an unsupported or failed answer).
	Dispatch bool
}

// RequestStop records a stop of attempt n of task id by account by (nil:
// none) after authorizing ctx's LiveStop in the same transaction, which
// holds the installation against grant and membership changes, and queues the
// job that sends it until it is answered. A repeat of a pending or
// acknowledged stop changes nothing and is not dispatched again; an
// unsupported or failed one is retried. In personal mode a stopped session
// takes new messages, so an acknowledged or finished stop is asked again too.
// A run that is no longer the task's active attempt is ErrRunNotActive.
func (s *Store) RequestStop(ctx context.Context, id int64, n int, by *int64) (StopRequest, error) {
	return s.requestStop(ctx, id, n, by, stopJobDelay)
}

// KeepStop is RequestStop for a stop that was already tried: its job sends it
// as soon as the machine is online.
func (s *Store) KeepStop(ctx context.Context, id int64, n int) (StopRequest, error) {
	return s.requestStop(ctx, id, n, nil, 0)
}

func (s *Store) requestStop(ctx context.Context, id int64, n int, by *int64, delay time.Duration) (StopRequest, error) {
	return write(ctx, s, func(tx store.Tx) (StopRequest, error) {
		out := StopRequest{Run: RunOwner{TaskID: id, Attempt: n}}
		facts, err := loadStartFacts(ctx, tx, true)
		if err != nil {
			return out, err
		}
		if err := authorizeLiveAttempt(ctx, tx, id, n, 0, LiveStop); err != nil {
			return out, err
		}
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return out, err
		}
		t, err := tx.Tasks().Get(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return out, ErrSessionUnavailable
		}
		if err != nil {
			return out, err
		}
		if out.Handle, err = ensureHandle(ctx, tx, id, n); err != nil {
			return out, err
		}
		a, err := tx.Attempts().Get(ctx, id, n)
		if err != nil {
			return out, err
		}
		if t.LaunchAttempt != n || !activeState(t.State) {
			out.Stop = a.Stop
			return out, ErrRunNotActive
		}
		now := time.Now().UTC()
		switch {
		case a.Stop.Disposition != DispositionStop:
			if _, err := tx.Attempts().RecordDisposition(ctx, id, n, DispositionStop, by, now); err != nil {
				return out, err
			}
			out.Dispatch = true
		case a.Stop.State == StopUnsupported || a.Stop.State == StopFailed,
			facts.personal && (a.Stop.State == StopAcknowledged || a.Stop.State == StopStopped):
			if _, err := tx.Attempts().SetStopState(ctx, id, n, []string{a.Stop.State}, StopPending, "", now); err != nil {
				return out, err
			}
			out.Dispatch = true
		}
		if a, err = tx.Attempts().Get(ctx, id, n); err != nil {
			return out, err
		}
		out.Stop = a.Stop
		if a.Stop.State == StopPending {
			return out, enqueueStop(ctx, tx, id, n, t.Connection(), now, now.Add(delay))
		}
		return out, nil
	})
}

// SetStopState moves attempt n of task id's stop from one of from to to.
func (s *Store) SetStopState(ctx context.Context, id int64, n int, from []string, to, code string) (bool, error) {
	return write(ctx, s, func(tx store.Tx) (bool, error) {
		return tx.Attempts().SetStopState(ctx, id, n, from, to, code, time.Now().UTC())
	})
}

// SettleStop marks a pending or acknowledged stop of attempt n of task id
// stopped once a terminal observation of that attempt's session is stored,
// or the attempt was rejected before dispatch. It returns the attempt's
// stop afterwards.
func (s *Store) SettleStop(ctx context.Context, id int64, n int) (AttemptStop, error) {
	return write(ctx, s, func(tx store.Tx) (AttemptStop, error) {
		a, err := tx.Attempts().Get(ctx, id, n)
		if err != nil {
			return AttemptStop{}, err
		}
		if a.Stop.State != StopPending && a.Stop.State != StopAcknowledged {
			return a.Stop, nil
		}
		ended := a.Phase == "rejected"
		if !ended {
			sessions, err := tx.Tasks().Sessions(ctx, id)
			if err != nil {
				return a.Stop, err
			}
			for _, ts := range sessions {
				if ts.Attempt != n {
					continue
				}
				o, err := tx.Observations().ByRef(ctx, ts.Session)
				if errors.Is(err, store.ErrNotFound) {
					break
				}
				if err != nil {
					return a.Stop, err
				}
				ended = o.State != "" && !o.Active
			}
		}
		if !ended {
			return a.Stop, nil
		}
		if _, err := tx.Attempts().SetStopState(ctx, id, n, []string{StopPending, StopAcknowledged}, StopStopped, "", time.Now().UTC()); err != nil {
			return a.Stop, err
		}
		a, err = tx.Attempts().Get(ctx, id, n)
		return a.Stop, err
	})
}

// RecordRunDispositions records disposition on each run's attempt in tx
// (#893 revocation carried out by #900): stop enters pending, finish keeps
// the run under its initiator's control. by is the deciding owner.
func RecordRunDispositions(ctx context.Context, tx stopTx, runs []ActiveRun, disposition string, by int64, at time.Time) error {
	for _, r := range runs {
		if r.Attempt <= 0 {
			continue
		}
		if _, err := tx.Attempts().Get(ctx, r.TaskID, r.Attempt); errors.Is(err, store.ErrNotFound) {
			// A launching task whose attempt row is not written yet holds
			// no session to decide.
			continue
		} else if err != nil {
			return err
		}
		if _, err := ensureHandle(ctx, tx, r.TaskID, r.Attempt); err != nil {
			return err
		}
		owner := by
		if _, err := tx.Attempts().RecordDisposition(ctx, r.TaskID, r.Attempt, disposition, &owner, at); err != nil {
			return err
		}
		if disposition == DispositionStop {
			if err := enqueueStop(ctx, tx, r.TaskID, r.Attempt, r.ConnectionID, at, at.Add(stopJobDelay)); err != nil {
				return err
			}
		}
	}
	return nil
}

// RunHandles gives each run's attempt a handle in tx and returns them in
// order ("" for a run without an attempt row).
func RunHandles(ctx context.Context, tx attemptsTx, runs []ActiveRun) ([]string, error) {
	out := make([]string, len(runs))
	for i, r := range runs {
		if r.Attempt <= 0 {
			continue
		}
		h, err := ensureHandle(ctx, tx, r.TaskID, r.Attempt)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[i] = h
	}
	return out, nil
}

// RunByHandle is the attempt a run handle names; ErrNotFound when none.
func (s *Store) RunByHandle(ctx context.Context, handle string) (RunOwner, error) {
	return read(ctx, s, func(tx store.Tx) (RunOwner, error) { return tx.Attempts().ByHandle(ctx, handle) })
}

// MachineRun is one active run on a machine for its owner: an opaque
// handle and non-content facts, plus the task when the owner sees it.
type MachineRun struct {
	Handle       string
	TaskID       int64
	Attempt      int
	ConnectionID int64
	State        TaskState
	StartedAt    *time.Time
	Stop         AttemptStop
	// Visible: the requesting owner sees the work (Title and Initiator are
	// then filled).
	Visible     bool
	Title       string
	InitiatorID *int64
}

// ActiveRunCount is how many runs are active on machine.
func (s *Store) ActiveRunCount(ctx context.Context, machine int64) (int, error) {
	runs, err := read(ctx, s, func(tx store.Tx) ([]store.ActiveRun, error) { return tx.Scopes().ActiveRuns(ctx, machine) })
	return len(runs), err
}

// MachineRuns lists the active runs on machine for ctx's viewer, its
// owner (the caller checks ownership), giving each attempt a handle.
func (s *Store) MachineRuns(ctx context.Context, machine int64) ([]MachineRun, error) {
	return write(ctx, s, func(tx store.Tx) ([]MachineRun, error) {
		runs, err := tx.Scopes().ActiveRuns(ctx, machine)
		if err != nil {
			return nil, err
		}
		v, viewer := WorkViewerFrom(ctx)
		var scope *viewerScope
		if viewer {
			sc, err := currentScope(ctx, tx, v)
			if err != nil {
				return nil, err
			}
			scope = &sc
		}
		out := []MachineRun{}
		for _, r := range runs {
			if r.Attempt <= 0 {
				continue
			}
			h, err := ensureHandle(ctx, tx, r.TaskID, r.Attempt)
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			a, err := tx.Attempts().Get(ctx, r.TaskID, r.Attempt)
			if err != nil {
				return nil, err
			}
			t, err := tx.Tasks().Get(ctx, r.TaskID)
			if err != nil {
				return nil, err
			}
			m := MachineRun{Handle: h, TaskID: r.TaskID, Attempt: r.Attempt, ConnectionID: r.ConnectionID, State: t.State, StartedAt: t.RunStartedAt, Stop: a.Stop}
			if scope != nil {
				w, err := tx.Scopes().WorkScope(ctx, WorkTask, r.TaskID)
				if err != nil && !errors.Is(err, store.ErrNotFound) {
					return nil, err
				}
				m.Visible = err == nil && scope.sees(w)
			} else {
				m.Visible = true
			}
			if m.Visible {
				m.Title = t.Title
				if id := a.LiveIdentity(); id != nil {
					initiator := id.InitiatorUserID
					m.InitiatorID = &initiator
				}
			}
			out = append(out, m)
		}
		return out, nil
	})
}

// WithoutWorkViewer is ctx with no work viewer: internal reads of a run
// the caller was already authorized to stop (an owner's stop of private
// work) and background reconciliation.
func WithoutWorkViewer(ctx context.Context) context.Context {
	return context.WithValue(ctx, workViewerKey{}, noWorkViewer{})
}

type noWorkViewer struct{}
