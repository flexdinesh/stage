// Package release releases tree members whose needs have user acceptance
// (docs/api.md "Tree rules"): members of trees run by Stage launch;
// members of trees run by agent with needs read ready once per episode, with
// the ready notification. A failed, interrupted or cancelled need keeps dependents
// blocked.
package release

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/workevent"
)

// Launcher starts tasks in their harness (coordinator.Service).
type Launcher interface {
	// LaunchTasks launches several of ids at once and calls done with each
	// outcome, one call at a time; it returns once every launch it began has
	// ended, and begins none after ctx is done. err is a *db.LaunchBlocked when
	// nothing was claimed and the task still waits for this runner.
	LaunchTasks(ctx context.Context, ids []int64, done func(id int64, err error))
	// ConnectionReachable: whether a connection answers now.
	ConnectionReachable(ctx context.Context, connection int64) bool
}

// Runner launches released members of trees run by Stage and marks the
// others ready (trees run by agent, or members with no harness connection).
// Reconciles are serialized.
type Runner struct {
	// ConnectionID is the connection this runner launches for (zero: every
	// connection). The server runs one launching runner per active
	// connection and one ready runner (NewReadyRunner) beside them.
	ConnectionID int64
	store        *db.Store
	launcher     Launcher // nil: a ready runner, which launches nothing
	log          *slog.Logger
	// Ready: marks released members Stage does not launch as ready and
	// notifies them. On by default; the server turns it off on
	// its per-connection runners, so ready marking runs once, with or
	// without connections (ADR 0019).
	Ready bool

	// Every is the reconcile interval (catches changes missed while down).
	Every time.Duration
	// Now is the clock launch retries follow (tests override it).
	Now func() time.Time
	// Recorder saves each ready notification with its readiness episode, which
	// is recorded once (set before Run).
	Recorder workevent.Recorder

	mu   sync.Mutex
	kick chan struct{}
	// reachable is each blocked task's connection as last probed (recovered).
	reachable map[int64]bool
}

func NewRunner(store *db.Store, launcher Launcher, log *slog.Logger) *Runner {
	if log == nil {
		log = slog.Default()
	}
	return &Runner{
		store: store, launcher: launcher, log: log.With("component", "release"),
		Every: 10 * time.Second, Ready: true, Now: time.Now,
		kick: make(chan struct{}, 1),
	}
}

// NewReadyRunner marks ready members only: no connection, no launches.
func NewReadyRunner(store *db.Store, log *slog.Logger) *Runner {
	return NewRunner(store, nil, log)
}

// OnTransition reconciles when a launch ends a readiness episode, and when a
// run ends: its machine can take an Auto task that waits.
func (r *Runner) OnTransition(_ context.Context, c workevent.TaskChange) {
	if c.From == db.StateBacklog || c.From.Active() && !c.To.Active() {
		r.Kick()
	}
}

// Kick schedules a reconcile (tree changes: needs, run by, splices).
// Never blocks.
func (r *Runner) Kick() {
	select {
	case r.kick <- struct{}{}:
	default:
	}
}

// Run reconciles on start, on every kick and every Every until ctx is done.
func (r *Runner) Run(ctx context.Context) {
	t := time.NewTicker(r.Every)
	defer t.Stop()
	for {
		if err := r.Reconcile(ctx); err != nil && ctx.Err() == nil {
			r.log.Warn("reconcile trees", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-r.kick:
		case <-t.C:
		}
	}
}

// Reconcile launches every member of a tree run by Stage whose needs all have
// user acceptance, except the blocked ones waiting for their retry, then
// records readiness episodes of members of trees run by agent with their
// notifications. A notification that cannot be saved leaves its episode
// unrecorded for the next pass.
func (r *Runner) Reconcile(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	var ids []int64
	if r.launcher != nil {
		var err error
		if ids, err = r.store.LaunchableForConnection(ctx, r.ConnectionID); err != nil {
			return err
		}
		// Only members whose automation is authorized for their current
		// instructions launch, as their stored authorizer (#899); the rest
		// wait for confirmation.
		if ids, err = r.store.RunnableAutomation(ctx, ids); err != nil {
			return err
		}
		due, waiting, err := r.store.DueLaunches(ctx, ids, r.Now())
		if err != nil {
			return err
		}
		ids = append(due, r.recovered(ctx, waiting)...)
	}
	var errs []error
	if len(ids) > 0 {
		r.log.Info("needs accepted; launching", "tasks", ids)
		r.launcher.LaunchTasks(ctx, ids, func(id int64, err error) {
			var blocked *db.LaunchBlocked
			var conflict *db.ConflictError
			switch {
			case errors.As(err, &blocked):
				// Nothing was claimed: the task stays in backlog with the reason
				// and tries again after its backoff.
				r.log.Warn("automatic start blocked", "task", id, "code", blocked.Code, "err", err)
				if _, err := r.store.BlockLaunch(ctx, blocked, r.Now()); err != nil {
					errs = append(errs, err)
				}
			case errors.As(err, &conflict):
				// Started or changed concurrently.
			case err != nil:
				errs = append(errs, err) // Claimed: the attempt records the failure.
			}
		})
		if ctx.Err() != nil {
			return errors.Join(errs...) // shutting down
		}
	}
	if !r.Ready {
		return errors.Join(errs...)
	}
	var ready []int64
	err := r.Recorder.Write(ctx, r.store, func(tx *db.Store) ([]workevent.Notice, error) {
		var err error
		if ready, err = tx.MarkReady(ctx); err != nil {
			return nil, err
		}
		notices := make([]workevent.Notice, 0, len(ready))
		for _, id := range ready {
			notices = append(notices, workevent.Notice{Ready: id})
		}
		return notices, nil
	})
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	for _, id := range ready {
		r.log.Info("needs accepted; ready to start", "task", id)
	}
	return errors.Join(errs...)
}

// recovered picks the waiting tasks to retry before their backoff ends. An
// Auto task that waits for a machine retries at every pass: a machine can
// free up at any time (ADR 0040). Another retries because its connection came
// back: it was unreachable at this runner's last pass and answers now. A new
// runner (a restart, or a connection that is active again) has seen nothing
// yet and retries only the tasks blocked on the connection itself.
func (r *Runner) recovered(ctx context.Context, waiting []db.LaunchBlockState) []int64 {
	var ids []int64
	now := map[int64]bool{}
	for _, b := range waiting {
		if b.Code == db.BlockMachinesBusy || b.Code == db.BlockNoMachine {
			ids = append(ids, b.TaskID)
			continue
		}
		up, probed := now[b.ConnectionID]
		if !probed {
			up = r.launcher.ConnectionReachable(ctx, b.ConnectionID)
			now[b.ConnectionID] = up
		}
		before, seen := r.reachable[b.ConnectionID]
		if up && (seen && !before || !seen && b.Code == db.BlockConnectionUnavailable) {
			ids = append(ids, b.TaskID)
		}
	}
	r.reachable = now
	return ids
}
