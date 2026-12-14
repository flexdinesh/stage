// Package release releases tree members whose needs have user acceptance
// (docs/api.md "Tree rules"): members of trees run by Stage launch;
// members of trees run by agent with needs read ready once per episode and are reported to OnReady (the ready
// notification). A failed, interrupted or cancelled need keeps dependents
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

// Launcher starts a task in its harness (sync.Service.LaunchTask).
type Launcher interface {
	LaunchTask(ctx context.Context, id int64) (db.Task, error)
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
	// reports them to OnReady. On by default; the server turns it off on
	// its per-connection runners, so ready marking runs once, with or
	// without connections (ADR 0019).
	Ready bool

	// Every is the reconcile interval (catches changes missed while down).
	Every time.Duration
	// OnReady is called for each agent-run tree member that became ready (set
	// before Run). Must not block for long.
	OnReady func(ctx context.Context, taskID int64)
	// Teams: this server authorizes starts (Teams v1, #899): only members
	// whose automation is authorized for their current instructions
	// launch, as their stored authorizer; the rest wait for confirmation.
	Teams bool

	mu   sync.Mutex
	kick chan struct{}
}

func NewRunner(store *db.Store, launcher Launcher, log *slog.Logger) *Runner {
	if log == nil {
		log = slog.Default()
	}
	return &Runner{
		store: store, launcher: launcher, log: log.With("component", "release"),
		Every: 10 * time.Second, Ready: true,
		kick: make(chan struct{}, 1),
	}
}

// NewReadyRunner marks ready members only: no connection, no launches.
func NewReadyRunner(store *db.Store, log *slog.Logger) *Runner {
	return NewRunner(store, nil, log)
}

// OnTransition reconciles when a launch ends a readiness episode.
func (r *Runner) OnTransition(_ context.Context, c workevent.TaskChange) {
	if c.From == db.StateBacklog {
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
// user acceptance, then records readiness episodes of members of trees run by
// agent and reports new ones to
// OnReady.
func (r *Runner) Reconcile(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	var ids []int64
	if r.launcher != nil {
		var err error
		if ids, err = r.store.LaunchableForConnection(ctx, r.ConnectionID); err != nil {
			return err
		}
		if ids, err = r.store.RunnableAutomation(ctx, ids, r.Teams); err != nil {
			return err
		}
	}
	var errs []error
	for _, id := range ids {
		if ctx.Err() != nil {
			return errors.Join(errs...) // shutting down: start no new launch (an in-flight one finishes)
		}
		r.log.Info("needs accepted; launching", "task", id)
		_, err := r.launcher.LaunchTask(ctx, id)
		var conflict *db.ConflictError
		if errors.As(err, &conflict) {
			continue // started or changed concurrently
		}
		if err != nil {
			errs = append(errs, err) // The task is failed with lastError.
		}
	}
	if !r.Ready {
		return errors.Join(errs...)
	}
	ready, err := r.store.MarkReady(ctx)
	if err != nil {
		errs = append(errs, err)
	}
	for _, id := range ready {
		r.log.Info("needs accepted; ready to start", "task", id)
		if r.OnReady != nil {
			r.OnReady(ctx, id)
		}
	}
	return errors.Join(errs...)
}
