package db

import (
	"context"
	"errors"

	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Auto machine (ADR 0040, docs/execution.md "Auto machine"): a task with
// AutoMachine names the connection and workspace it was planned on, and
// Stage places it on the machine that runs it when it starts.

// Placement is where an Auto task was placed.
type Placement struct {
	Connection  int64
	WorkspaceID string
	Config      execution.Config
}

// PlaceTask moves Auto task t, as read, to p before its launch claim, and
// returns it (Conflict: it changed since, or started). It is Stage's choice
// under the task's instructions, not an edit of them: it needs no new
// authorization and the claim checks the starter's use of p.
func (s *Store) PlaceTask(ctx context.Context, t Task, p Placement) (Task, error) {
	err := s.e.Write(ctx, func(tx store.Tx) error {
		if err := tx.Projects().LockIdentity(ctx); err != nil {
			return err
		}
		if err := tx.Tasks().Lock(ctx, t.ID); err != nil {
			return err
		}
		now, err := tx.Tasks().Get(ctx, t.ID)
		if err != nil {
			return err
		}
		if now.State != StateBacklog || !now.AutoMachine || now.ProjectID != t.ProjectID || connID(now.ConnectionID) != connID(t.ConnectionID) ||
			!equalPtr(now.WorkspacePin, t.WorkspacePin) || !sameLaunchConfig(now.ExecutionConfig, t.ExecutionConfig) {
			return Conflict("The task changed while Stage picked its machine. Review the task and start again.")
		}
		w, err := resolveDestination(ctx, tx, p.Connection, p.WorkspaceID)
		if err != nil {
			return err
		}
		return tx.Tasks().Update(ctx, t.ID, store.TaskUpdate{
			ConnectionID: Optional[int64]{Set: true, V: p.Connection}, BindingID: Optional[int64]{Set: true, Null: true},
			WorkspacePin: Optional[WorkspacePin]{Set: true, V: *pinOf(w)}, ExecutionConfig: Optional[execution.Config]{Set: true, V: p.Config},
		})
	})
	if err != nil {
		return t, err
	}
	return s.GetTask(ctx, t.ID)
}

// StartableConnections are the connections of ids where task id may start:
// for ctx's caller, or with automation set its stored authorizer. A personal
// server allows all.
func (s *Store) StartableConnections(ctx context.Context, id int64, automation bool, access StartAccess, ids []int64) (Usable, error) {
	return read(ctx, s, func(tx store.Tx) (Usable, error) {
		f, err := loadStartFacts(ctx, tx, false)
		if err != nil {
			return Usable{}, err
		}
		if f.personal {
			return AllConnections(), nil
		}
		var identity *AttemptIdentity
		if automation {
			if identity, err = automationIdentity(ctx, tx, id, false); err != nil {
				return Usable{}, err
			}
		} else {
			if _, err := VisibleWork(ctx, tx, WorkTask, id); err != nil {
				return Usable{}, err
			}
			identity, _, _ = requestIdentity(ctx)
		}
		if identity == nil {
			return UsableConnections(), nil
		}
		d := newDestinations(tx, access, *identity)
		allowed := []int64{}
		for _, c := range ids {
			// The placement resolves the workspace; only the connection's use
			// is decided here.
			dst := destination{kind: WorkTask, id: id, connection: c, pin: &WorkspacePin{}, active: true}
			v := verdictAllowed
			if automation {
				v, err = authorizerVerdict(ctx, tx, d, *identity, WorkTask, id, dst)
			} else {
				v, err = d.check(ctx, dst)
			}
			if err != nil && !errors.Is(err, ErrNotFound) {
				return Usable{}, err
			}
			if err == nil && v == verdictAllowed {
				allowed = append(allowed, c)
			}
		}
		return UsableConnections(allowed...), nil
	})
}

// PersonalServer: the installation is in personal mode, where one person
// sees every machine.
func (s *Store) PersonalServer(ctx context.Context) (bool, error) {
	f, err := read(ctx, s, func(tx store.Tx) (startFacts, error) { return loadStartFacts(ctx, tx, false) })
	return f.personal, err
}

// ActiveRunTasks are the tasks with an active run on machine.
func (s *Store) ActiveRunTasks(ctx context.Context, machine int64) ([]int64, error) {
	return read(ctx, s, func(tx store.Tx) ([]int64, error) {
		runs, err := tx.Scopes().ActiveRuns(ctx, machine)
		ids := make([]int64, len(runs))
		for i, r := range runs {
			ids[i] = r.TaskID
		}
		return ids, err
	})
}

// WaitingForMachine counts the Auto tasks waiting for a machine that is not
// busy.
func (s *Store) WaitingForMachine(ctx context.Context) (int, error) {
	return read(ctx, s, func(tx store.Tx) (int, error) { return tx.Tasks().CountLaunchBlocks(ctx, BlockMachinesBusy) })
}
