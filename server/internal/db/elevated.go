package db

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/principal"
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
	ErrElevatedOff  = &ConflictError{Code: "elevated_off", Msg: "Commands are off for this machine. Turn them on in its settings."}
	ErrElevatedBusy = &ConflictError{Code: "elevated_busy", Msg: "This run already has a command waiting or running."}
	// ErrElevatedMachine is one answer for a machine that does not exist and
	// one the run's account may not use, so it reveals neither.
	ErrElevatedMachine  = &UnavailableError{Code: "machine_unavailable", Msg: "There is no such machine that this run's account can use."}
	ErrElevatedConflict = &ConflictError{Code: "elevated_conflict", Msg: "This command changed or was already answered."}
	ErrElevatedAccess   = &ConflictError{Code: "elevated_unavailable", Msg: "This run's account cannot run commands on this machine. Its owner can share the whole machine with them."}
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

// ElevatedRun is the task run a command belongs to. MachineID is where its
// session is, which a command may name another than.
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
// agent's turn ended; on a shared server that is the run's initiator. Which
// machine they may use is ElevatedAccess.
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
	if err := newLiveChecker(tx, v).decide(ctx, id, run.Attempt, run.Session.ConnectionID, right); err != nil {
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

// ElevatedAccess is what a viewer may do with commands on a machine.
type ElevatedAccess struct {
	// Use: run them there. On a shared server the machine's owner and whoever
	// holds a machine grant on it; a connection grant is not enough.
	Use bool
	// Own: see and stop everyone's.
	Own bool
}

// ElevatedAccess is ctx's viewer's current access to machine. A machine that
// does not exist, or of another team, has none on a shared server.
func (s *Store) ElevatedAccess(ctx context.Context, machine int64) (ElevatedAccess, error) {
	return read(ctx, s, func(tx store.Tx) (ElevatedAccess, error) { return elevatedAccess(ctx, tx, machine) })
}

func elevatedAccess(ctx context.Context, tx store.Tx, machine int64) (ElevatedAccess, error) {
	v, ok := WorkViewerFrom(ctx)
	if !ok || v.System {
		return ElevatedAccess{}, nil
	}
	f, err := loadStartFacts(ctx, tx, false)
	if err != nil || f.personal {
		return ElevatedAccess{Use: err == nil, Own: err == nil && !v.Agent}, err
	}
	if v.AccountID <= 0 {
		return ElevatedAccess{}, nil
	}
	scope, err := currentScope(ctx, tx, v)
	if errors.Is(err, ErrNoTeamScope) {
		return ElevatedAccess{}, nil
	}
	if err != nil {
		return ElevatedAccess{}, err
	}
	// Removed machines are not listed.
	regs, err := tx.Scopes().TeamRegistrations(ctx, v.TeamID)
	if err != nil {
		return ElevatedAccess{}, err
	}
	i := slices.IndexFunc(regs, func(r store.Registration) bool { return r.MachineID == machine })
	if i < 0 {
		return ElevatedAccess{}, nil
	}
	stored, err := tx.Scopes().MachineGrants(ctx, machine)
	if err != nil {
		return ElevatedAccess{}, err
	}
	reg := policyRegistration(scope.installation, regs[i])
	grants := make([]principal.Grant, len(stored))
	for i, g := range stored {
		grants[i] = principal.Grant{Installation: scope.installation, Team: principal.TeamID(g.TeamID), Machine: reg.Machine, Grantee: principal.Grantee{WholeTeam: g.GranteeUserID == nil}}
		if g.GranteeUserID != nil {
			grants[i].Grantee.Account = principal.AccountID(*g.GranteeUserID)
		}
	}
	// The rule for a machine as a whole: its owner or a machine grant.
	return ElevatedAccess{
		Use: principal.CanManageConnections(scope.policy, reg, grants) == nil,
		Own: principal.CanShareMachine(scope.policy, reg) == nil,
	}, nil
}

// AuthorizeElevated checks that ctx's viewer may answer e now: the person
// whose run asked, or who typed it, while they may use its machine. Every
// refusal is ErrSessionUnavailable.
func (s *Store) AuthorizeElevated(ctx context.Context, e Elevated) error {
	return s.e.Read(ctx, func(tx store.Tx) error { return authorizeElevated(ctx, tx, e) })
}

func authorizeElevated(ctx context.Context, tx store.Tx, e Elevated) error {
	v, ok := WorkViewerFrom(ctx)
	if !ok || v.System || v.Agent {
		return ErrSessionUnavailable
	}
	f, err := loadStartFacts(ctx, tx, false)
	if err != nil {
		return err
	}
	if e.TaskID != nil {
		run, err := elevatedRun(ctx, tx, *e.TaskID, LiveInteract)
		var forbidden *ForbiddenError
		if errors.Is(err, ErrNotFound) || errors.As(err, &forbidden) || err == nil && run.Attempt != e.Attempt {
			return ErrSessionUnavailable
		}
		if err != nil {
			return err
		}
	} else if !f.personal && (e.AccountID == nil || *e.AccountID != v.AccountID) {
		return ErrSessionUnavailable
	}
	access, err := elevatedAccess(ctx, tx, e.MachineID)
	if err == nil && !access.Use {
		err = ErrSessionUnavailable
	}
	return err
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
		e.MachineLabel = ms[0].Label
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

// ElevatedForRun are a run's commands, newest first, on the machines ctx's
// viewer may use.
func (s *Store) ElevatedForRun(ctx context.Context, r ElevatedRun) ([]Elevated, error) {
	return read(ctx, s, func(tx store.Tx) ([]Elevated, error) {
		es, err := tx.ElevatedCommands().ForAttempt(ctx, r.TaskID, r.Attempt)
		if err != nil {
			return nil, err
		}
		may, out := map[int64]bool{}, []Elevated{}
		for _, e := range es {
			if _, known := may[e.MachineID]; !known {
				access, err := elevatedAccess(ctx, tx, e.MachineID)
				if err != nil {
					return nil, err
				}
				may[e.MachineID] = access.Use
			}
			if may[e.MachineID] {
				out = append(out, e)
			}
		}
		return out, nil
	})
}

// ListedElevated is a command in a machine's list.
type ListedElevated struct {
	Elevated
	// Private: the viewer does not see its task, so nothing of that may
	// show.
	Private bool
	// By is whose it is: the run's initiator, or who typed it (nil: private,
	// or personal mode).
	By *ElevatedPerson
}

// ElevatedPerson is an account a viewer may be told of.
type ElevatedPerson struct {
	UserID      int64  `json:"userId"`
	DisplayName string `json:"displayName"`
}

// ElevatedForMachine are a machine's latest commands for ctx's viewer, newest
// first: all of them for its owner, else the viewer's own. Without use of the
// machine it is ErrSessionUnavailable.
func (s *Store) ElevatedForMachine(ctx context.Context, machine int64, limit int) ([]ListedElevated, error) {
	return read(ctx, s, func(tx store.Tx) ([]ListedElevated, error) {
		v, _ := WorkViewerFrom(ctx)
		access, err := elevatedAccess(ctx, tx, machine)
		if err == nil && (!access.Use || v.Agent) {
			err = ErrSessionUnavailable
		}
		if err != nil {
			return nil, err
		}
		var of *int64
		if !access.Own {
			of = &v.AccountID
		}
		es, err := tx.ElevatedCommands().ForMachine(ctx, machine, of, limit)
		out := []ListedElevated{}
		for _, e := range es {
			l, err := listElevated(ctx, tx, v, e)
			if err != nil {
				return nil, err
			}
			// They started the run but no longer see its task, so they could
			// not answer this either.
			if l.Private && !access.Own && (e.AccountID == nil || *e.AccountID != v.AccountID) {
				continue
			}
			out = append(out, l)
		}
		return out, err
	})
}

// ListElevated is e as ElevatedForMachine lists it.
func (s *Store) ListElevated(ctx context.Context, e Elevated) (ListedElevated, error) {
	return read(ctx, s, func(tx store.Tx) (ListedElevated, error) {
		v, _ := WorkViewerFrom(ctx)
		return listElevated(ctx, tx, v, e)
	})
}

func listElevated(ctx context.Context, tx store.Tx, v WorkViewer, e Elevated) (ListedElevated, error) {
	out := ListedElevated{Elevated: e}
	f, err := loadStartFacts(ctx, tx, false)
	if err != nil || f.personal {
		return out, err
	}
	by := e.AccountID
	if e.TaskID != nil {
		_, err := VisibleWork(ctx, tx, WorkTask, *e.TaskID)
		if errors.Is(err, ErrNotFound) {
			out.Private = true
			return out, nil
		}
		if err != nil {
			return out, err
		}
		a, err := tx.Attempts().Get(ctx, *e.TaskID, e.Attempt)
		if err != nil {
			return out, err
		}
		if id := a.LiveIdentity(); id != nil {
			by = &id.InitiatorUserID
		}
	}
	if by == nil {
		return out, nil
	}
	out.By = &ElevatedPerson{UserID: *by}
	account, err := tx.Access().Account(ctx, *by)
	if errors.Is(err, store.ErrNotFound) {
		return out, nil
	}
	out.By.DisplayName = account.DisplayName
	return out, err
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

// ApproveElevated is AdvanceElevated for a command that starts: ctx's viewer
// may still answer it in the same transaction, which holds grants and
// memberships.
func (s *Store) ApproveElevated(ctx context.Context, before, after Elevated) error {
	ok, err := write(ctx, s, func(tx store.Tx) (bool, error) {
		if _, err := loadStartFacts(ctx, tx, true); err != nil {
			return false, err
		}
		if err := authorizeElevated(ctx, tx, before); err != nil {
			return false, err
		}
		return tx.ElevatedCommands().Advance(ctx, before, after)
	})
	if err == nil && !ok {
		err = ErrElevatedConflict
	}
	return err
}

// ElevatedCurrent reports whether e still belongs to someone. current: its
// run is the task's current one, or it was typed by hand. access: on a shared
// server, the account behind it may still answer it there. An error is
// neither.
func (s *Store) ElevatedCurrent(ctx context.Context, e Elevated) (current, access bool, err error) {
	err = s.e.Read(ctx, func(tx store.Tx) error {
		current, access = e.TaskID == nil, false
		f, err := loadStartFacts(ctx, tx, false)
		if err != nil {
			return err
		}
		if e.TaskID != nil {
			t, err := tx.Tasks().Get(ctx, *e.TaskID)
			if errors.Is(err, store.ErrNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			run, err := currentElevatedRun(ctx, tx, t)
			if errors.Is(err, ErrSessionUnavailable) {
				return nil
			}
			if err != nil {
				return err
			}
			if current = run.Attempt == e.Attempt; !current {
				return nil
			}
		}
		if f.personal {
			access = true
			return nil
		}
		v, err := elevatedViewer(ctx, tx, e)
		if err != nil || v.AccountID <= 0 {
			return err
		}
		err = authorizeElevated(WithWorkViewer(ctx, v), tx, e)
		if access = err == nil; errors.Is(err, ErrSessionUnavailable) {
			return nil
		}
		return err
	})
	return current, access, err
}

// elevatedViewer is the person e belongs to, without a request: who started
// its run, or who typed it (no account: nobody known).
func elevatedViewer(ctx context.Context, tx store.Tx, e Elevated) (WorkViewer, error) {
	if e.TaskID != nil {
		a, err := tx.Attempts().Get(ctx, *e.TaskID, e.Attempt)
		if err != nil || a.LiveIdentity() == nil {
			return WorkViewer{}, err
		}
		id := a.LiveIdentity()
		return WorkViewer{TeamID: id.TeamID, AccountID: id.InitiatorUserID}, nil
	}
	reg, err := tx.Scopes().Registration(ctx, e.MachineID)
	if errors.Is(err, store.ErrNotFound) || err == nil && e.AccountID == nil {
		return WorkViewer{}, nil
	}
	if err != nil {
		return WorkViewer{}, err
	}
	return WorkViewer{TeamID: reg.TeamID, AccountID: *e.AccountID}, nil
}
