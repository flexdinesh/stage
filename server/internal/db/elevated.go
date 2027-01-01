package db

import (
	"context"
	"errors"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Elevated is a command a person approves to run on a machine (ADR 0048).
type Elevated = store.Elevated

// Elevated command states. Pending waits for the approval, Running covers
// the time it waits for a reply.
const (
	ElevatedPending   = "pending"
	ElevatedRunning   = "running"
	ElevatedSucceeded = "succeeded"
	ElevatedFailed    = "failed"
	ElevatedDenied    = "denied"
	ElevatedExpired   = "expired"
	ElevatedStopped   = "stopped"
	ElevatedLost      = "lost"
)

// A machine's elevated command policy (machines.elevated, migration 0108).
const (
	ElevatedAsk = "ask"
	ElevatedOff = "off"
)

// keepElevated is how long an ended command stays in the record.
const keepElevated = 90 * 24 * time.Hour

var (
	ErrElevatedOff      = &ConflictError{Code: "elevated_off", Msg: "Commands are off for this machine. Turn them on in its settings."}
	ErrElevatedBusy     = &ConflictError{Code: "elevated_busy", Msg: "This run already has a command waiting or running."}
	ErrElevatedConflict = &ConflictError{Code: "elevated_conflict", Msg: "This command changed or was already answered."}
	errElevatedOwner    = &ConflictError{Code: "elevated_unavailable", Msg: "Only the machine's owner can run commands there, and this run is not theirs."}
)

// SetMachineElevated sets whether commands can be requested on a machine.
func (s *Store) SetMachineElevated(ctx context.Context, id int64, policy string) error {
	if policy != ElevatedAsk && policy != ElevatedOff {
		return Invalid("An elevated command policy must be %s or %s.", ElevatedAsk, ElevatedOff)
	}
	set, err := write(ctx, s, func(tx store.Tx) (bool, error) { return tx.Machines().SetElevated(ctx, id, policy) })
	if err == nil && !set {
		err = ErrNotFound
	}
	return err
}

// ElevatedRun is the task run a command belongs to and its machine.
type ElevatedRun struct {
	TaskID    int64
	Attempt   int
	MachineID int64
	Session   SessionRef
	// Working: its turn is running, so its agent may ask.
	Working bool
}

// ElevatedRun resolves task id's current run for ctx's viewer. LiveRead is
// the run's agent. LiveInteract is a person answering, also after the
// agent's turn ended; on a shared server that is the run's initiator and
// only on a machine they own.
func (s *Store) ElevatedRun(ctx context.Context, id int64, right LiveRight) (ElevatedRun, error) {
	return read(ctx, s, func(tx store.Tx) (ElevatedRun, error) { return elevatedRun(ctx, tx, id, right) })
}

func elevatedRun(ctx context.Context, tx store.Tx, id int64, right LiveRight) (ElevatedRun, error) {
	v, ok := WorkViewerFrom(ctx)
	if !ok || v.System || right != LiveRead && right != LiveInteract || right == LiveInteract && v.Agent {
		return ElevatedRun{}, ErrSessionUnavailable
	}
	if _, err := VisibleWork(ctx, tx, WorkTask, id); err != nil {
		return ElevatedRun{}, err
	}
	t, err := tx.Tasks().Get(ctx, id)
	if err != nil {
		return ElevatedRun{}, err
	}
	run, err := currentElevatedRun(ctx, tx, t)
	if err != nil {
		return ElevatedRun{}, err
	}
	inst, err := tx.Access().Installation(ctx)
	if err != nil || inst.Mode == store.AccessPersonal {
		return run, err
	}
	checker := newLiveChecker(tx, v)
	if err := checker.decide(ctx, id, run.Attempt, run.Session.ConnectionID, right); err != nil {
		return ElevatedRun{}, err
	}
	// Nobody but the machine's owner could answer.
	err = ownsRegistration(ctx, tx, v, run.MachineID)
	if errors.Is(err, ErrSessionUnavailable) && right == LiveRead {
		err = errElevatedOwner
	}
	if err != nil {
		return ElevatedRun{}, err
	}
	return run, nil
}

// currentElevatedRun is t's launched session where a command can still
// belong to it.
func currentElevatedRun(ctx context.Context, tx store.Tx, t Task) (ElevatedRun, error) {
	if t.LaunchAttempt <= 0 || t.ArchivedAt != nil || t.ClosedAt != nil || !t.ConnectionActive || t.Session == nil || t.Session.ExternalSessionID == "" {
		return ElevatedRun{}, ErrSessionUnavailable
	}
	a, err := tx.Attempts().Get(ctx, t.ID, t.LaunchAttempt)
	if errors.Is(err, store.ErrNotFound) || err == nil && (a.Phase != "confirmed" || a.Stop.Disposition == DispositionStop) {
		err = ErrSessionUnavailable
	}
	if err != nil {
		return ElevatedRun{}, err
	}
	machine, err := tx.Connections().MachineOf(ctx, t.Session.ConnectionID)
	return ElevatedRun{TaskID: t.ID, Attempt: t.LaunchAttempt, MachineID: machine, Session: *t.Session,
		Working: t.Pause == nil && (t.State == StateRunning || t.State == StateNeedsInput)}, err
}

func ownsRegistration(ctx context.Context, tx store.Tx, v WorkViewer, machine int64) error {
	reg, err := tx.Scopes().Registration(ctx, machine)
	if err != nil {
		return err
	}
	if v.AccountID <= 0 || reg.TeamID != v.TeamID || reg.OwnerUserID != v.AccountID {
		return ErrSessionUnavailable
	}
	return nil
}

// ElevatedMachine checks that ctx's viewer may run commands on machine by
// hand: a person, and on a shared server the machine's owner.
func (s *Store) ElevatedMachine(ctx context.Context, machine int64) error {
	return s.e.Read(ctx, func(tx store.Tx) error {
		v, ok := WorkViewerFrom(ctx)
		if !ok || v.System || v.Agent {
			return ErrSessionUnavailable
		}
		inst, err := tx.Access().Installation(ctx)
		if err != nil || inst.Mode == store.AccessPersonal {
			return err
		}
		return ownsRegistration(ctx, tx, v, machine)
	})
}

// AddElevated records e as pending. An identical retry of a request
// returns the first one.
func (s *Store) AddElevated(ctx context.Context, e Elevated) (Elevated, error) {
	return write(ctx, s, func(tx store.Tx) (Elevated, error) {
		ms, err := tx.Machines().List(ctx, e.MachineID)
		if err != nil {
			return e, err
		}
		if len(ms) == 0 {
			return e, ErrNotFound
		}
		if ms[0].Elevated == ElevatedOff {
			return e, ErrElevatedOff
		}
		repo := tx.ElevatedCommands()
		if e.TaskID != nil {
			if err := tx.Tasks().Lock(ctx, *e.TaskID); err != nil {
				return e, err
			}
			rows, err := repo.ForAttempt(ctx, *e.TaskID, e.Attempt)
			if err != nil {
				return e, err
			}
			for _, r := range rows {
				if r.RequestID == e.RequestID {
					if !sameElevated(r, e) {
						return e, ErrElevatedConflict
					}
					return r, nil
				}
			}
			for _, r := range rows {
				if r.Ended == nil {
					return e, ErrElevatedBusy
				}
			}
		}
		if err := repo.Prune(ctx, e.Created.Add(-keepElevated)); err != nil {
			return e, err
		}
		return e, repo.Insert(ctx, e)
	})
}

func sameElevated(a, b Elevated) bool {
	if a.Root != b.Root || a.Dir != b.Dir || a.Reason != b.Reason || a.MachineID != b.MachineID || len(a.Argv) != len(b.Argv) {
		return false
	}
	for i := range a.Argv {
		if a.Argv[i] != b.Argv[i] {
			return false
		}
	}
	return true
}

// ElevatedCommand is one record. It checks no permission.
func (s *Store) ElevatedCommand(ctx context.Context, id string) (Elevated, error) {
	return read(ctx, s, func(tx store.Tx) (Elevated, error) { return tx.ElevatedCommands().Get(ctx, id) })
}

// ElevatedForRun are a run's commands, newest first.
func (s *Store) ElevatedForRun(ctx context.Context, r ElevatedRun) ([]Elevated, error) {
	return read(ctx, s, func(tx store.Tx) ([]Elevated, error) {
		return tx.ElevatedCommands().ForAttempt(ctx, r.TaskID, r.Attempt)
	})
}

// ElevatedForMachine are a machine's latest commands, newest first.
func (s *Store) ElevatedForMachine(ctx context.Context, machine int64, limit int) ([]Elevated, error) {
	return read(ctx, s, func(tx store.Tx) ([]Elevated, error) {
		return tx.ElevatedCommands().ForMachine(ctx, machine, limit)
	})
}

// OpenElevated are the commands the server still acts on.
func (s *Store) OpenElevated(ctx context.Context) ([]Elevated, error) {
	return read(ctx, s, func(tx store.Tx) ([]Elevated, error) { return tx.ElevatedCommands().Open(ctx) })
}

// AdvanceElevated writes after over before (ErrElevatedConflict when the
// command changed meanwhile).
func (s *Store) AdvanceElevated(ctx context.Context, before, after Elevated) error {
	ok, err := write(ctx, s, func(tx store.Tx) (bool, error) { return tx.ElevatedCommands().Advance(ctx, before, after) })
	if err == nil && !ok {
		err = ErrElevatedConflict
	}
	return err
}

// ElevatedCurrent reports whether e can still be approved: its task's run
// is the current one, or it was asked by hand.
func (s *Store) ElevatedCurrent(ctx context.Context, e Elevated) (bool, error) {
	if e.TaskID == nil {
		return true, nil
	}
	return read(ctx, s, func(tx store.Tx) (bool, error) {
		t, err := tx.Tasks().Get(ctx, *e.TaskID)
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		run, err := currentElevatedRun(ctx, tx, t)
		if errors.Is(err, ErrSessionUnavailable) {
			return false, nil
		}
		return err == nil && run.Attempt == e.Attempt && run.MachineID == e.MachineID, err
	})
}
