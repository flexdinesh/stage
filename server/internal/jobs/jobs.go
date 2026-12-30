// Package jobs runs the background jobs of the Queue (ADR 0004,
// docs/runtime.md "Background jobs"): it claims due jobs, hands each to its
// kind's handler, and completes, retries or drops it. It holds no business
// rules, and knows a job only by its kind and ids.
//
// A job runs at least once. One interrupted by a crash runs again when its
// lease ends, so handlers tolerate repeats.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
)

// Handler runs one kind of job.
type Handler struct {
	Kind string
	// MaxAttempts drops a job after that many failed or crashed runs. A
	// job's own limit wins.
	MaxAttempts int
	// Timeout bounds one run.
	Timeout time.Duration
	// Backoff spaces retries.
	Backoff Backoff
	// Run does the job outside any transaction. The Done it returns commits
	// together with the job's completion. An error retries the job, unless it
	// is a Discard, a RetryAfter or a Postpone.
	Run func(ctx context.Context, job db.Job) (Done, error)
}

// Done holds a handler's own writes (nil: none). The engine may rerun it, so
// it works through tx only. It commits nothing when the job was claimed again
// meanwhile.
type Done func(ctx context.Context, tx *db.Store) error

// Backoff doubles from Base up to Max, give or take a quarter.
type Backoff struct{ Base, Max time.Duration }

// after is the delay before the run that follows attempt; spread is in [0,1).
func (b Backoff) after(attempt int, spread float64) time.Duration {
	d := b.Base
	for i := 1; i < attempt && d < b.Max; i++ {
		d *= 2
	}
	return time.Duration(float64(min(d, b.Max)) * (0.75 + spread/2))
}

type discardError struct{ error }

func (e discardError) Unwrap() error { return e.error }

// Discard drops the job: another run cannot succeed.
func Discard(err error) error { return discardError{err} }

type retryError struct {
	error
	after time.Duration
}

func (e retryError) Unwrap() error { return e.error }

// RetryAfter retries the job no sooner than after from now.
func RetryAfter(err error, after time.Duration) error { return retryError{err, after} }

type postponeError struct{ by time.Duration }

func (e postponeError) Error() string { return "postponed by " + e.by.String() }

// Postpone puts the job back untouched: this run did nothing and does not
// count as an attempt.
func Postpone(by time.Duration) error { return postponeError{by} }

const (
	defaultWorkers = 16
	// pollEvery is the fallback behind Kick: it finds jobs another process
	// queued. The runner also wakes when the next known job is due.
	pollEvery = 30 * time.Second
	// contended is the wait after finding due jobs another runner holds.
	contended = time.Second
	// settleTimeout bounds saving a finished run's outcome, also while the
	// server stops.
	settleTimeout = 5 * time.Second
	// leaseMargin keeps a lease past its handler's timeout.
	leaseMargin = 30 * time.Second
	pruneEvery  = time.Hour
	// retention keeps ended jobs for diagnosis.
	retention = 24 * time.Hour
)

// Runner claims and runs jobs, up to Workers at a time.
type Runner struct {
	store    *db.Store
	log      *slog.Logger
	handlers map[string]Handler
	kinds    []string
	lease    time.Duration
	kick     chan struct{}
	slots    chan struct{}
	running  sync.WaitGroup

	// Machines are the machines this server can reach now: only their
	// machine jobs run (nil: none). Kick when one comes online.
	Machines func() []int64
	// Now is the clock (tests inject).
	Now func() time.Time
}

// NewRunner returns a runner for the kinds of handlers.
func NewRunner(store *db.Store, log *slog.Logger, handlers ...Handler) *Runner {
	if log == nil {
		log = slog.Default()
	}
	r := &Runner{store: store, log: log.With("component", "jobs"), handlers: map[string]Handler{},
		kick: make(chan struct{}, 1), slots: make(chan struct{}, defaultWorkers), Now: time.Now,
		Machines: func() []int64 { return nil }}
	for _, h := range handlers {
		if _, dup := r.handlers[h.Kind]; dup || h.Run == nil || h.Timeout <= 0 {
			panic(fmt.Sprintf("jobs: invalid or duplicate handler %q", h.Kind))
		}
		r.handlers[h.Kind] = h
		r.kinds = append(r.kinds, h.Kind)
		r.lease = max(r.lease, h.Timeout+settleTimeout+leaseMargin)
	}
	return r
}

// Kick wakes the runner. Call it after committing a job.
func (r *Runner) Kick() {
	select {
	case r.kick <- struct{}{}:
	default: // already awake
	}
}

// Run runs jobs until ctx ends, then waits for the ones in progress: their
// contexts end too, and each goes back to the queue unless it finished.
func (r *Runner) Run(ctx context.Context) {
	defer r.running.Wait()
	prune := time.NewTicker(pruneEvery)
	defer prune.Stop()
	r.prune(ctx)
	for ctx.Err() == nil {
		_, wait := r.start(ctx)
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
		case <-r.kick:
		case <-timer.C:
		case <-prune.C:
			r.prune(ctx)
		}
		timer.Stop()
	}
}

// RunDue runs every job due now, and the due jobs those enqueue, then
// returns. Tests drive a queue with it instead of Run.
func (r *Runner) RunDue(ctx context.Context) {
	for {
		started, _ := r.start(ctx)
		r.running.Wait()
		if started == 0 {
			return
		}
	}
}

// start claims due jobs into the free slots and runs them. It returns how
// many it started and how long to wait before looking again.
func (r *Runner) start(ctx context.Context) (started int, wait time.Duration) {
	for {
		// Only this loop takes slots, so the free ones stay free.
		free := cap(r.slots) - len(r.slots)
		if free == 0 {
			return started, pollEvery // a finished job kicks
		}
		machines := r.Machines()
		due, err := r.store.NextJobDue(ctx, r.kinds, machines)
		if err != nil {
			return started, r.failed(ctx, "read next job", err)
		}
		if due == nil {
			return started, pollEvery
		}
		now := r.Now()
		if d := due.Sub(now); d > 0 {
			return started, min(d, pollEvery)
		}
		claimed, err := r.store.ClaimJobs(ctx, now, r.kinds, machines, free, r.lease)
		if err != nil {
			return started, r.failed(ctx, "claim jobs", err)
		}
		if len(claimed) == 0 {
			return started, contended
		}
		for _, job := range claimed {
			r.slots <- struct{}{}
			r.running.Go(func() {
				defer func() {
					<-r.slots
					r.Kick()
				}()
				r.run(ctx, job)
			})
		}
		started += len(claimed)
	}
}

func (r *Runner) failed(ctx context.Context, what string, err error) time.Duration {
	if ctx.Err() == nil {
		r.log.Warn(what, "err", err)
	}
	return contended
}

// run runs one claimed job and saves its outcome.
func (r *Runner) run(ctx context.Context, job db.Job) {
	h := r.handlers[job.Kind]
	limit := job.MaxAttempts
	if limit == 0 {
		limit = h.MaxAttempts
	}
	// Saving the outcome outlives ctx: work already done must not repeat
	// because the server stopped right after it.
	save := func(outcome string, err error, write func(context.Context, *db.Store) error) error {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), settleTimeout)
		defer cancel()
		saved := r.store.WriteUnit(ctx, func(tx *db.Store) error { return write(ctx, tx) })
		log := r.log.With("job", job.ID, "kind", job.Kind, "attempt", job.Attempt)
		switch {
		case errors.Is(saved, db.ErrJobLost):
			log.Warn("job was claimed again meanwhile; dropped this run", "outcome", outcome)
		case saved != nil:
			log.Warn("save job outcome", "outcome", outcome, "err", saved)
		case outcome == "discarded":
			log.Warn("job discarded", "err", err)
		case err != nil:
			log.Info("job "+outcome, "err", err)
		}
		return saved
	}
	discard := func(err error) {
		_ = save("discarded", err, func(ctx context.Context, tx *db.Store) error {
			return tx.FailJob(ctx, r.Now(), job, err.Error(), time.Time{})
		})
	}
	release := func(by time.Duration) {
		_ = save("released", nil, func(ctx context.Context, tx *db.Store) error {
			return tx.ReleaseJob(ctx, job, r.Now().Add(by))
		})
	}

	if job.ExpiresAt != nil && !r.Now().Before(*job.ExpiresAt) {
		discard(expired(job.LastError))
		return
	}
	if limit > 0 && job.Attempt > limit {
		discard(errors.New("its last attempt never finished"))
		return
	}
	done, err := r.call(ctx, h, job)
	if err == nil {
		err = save("done", nil, func(ctx context.Context, tx *db.Store) error {
			// First: a lost job must not commit the handler's writes.
			if err := tx.CompleteJob(ctx, r.Now(), job); err != nil || done == nil {
				return err
			}
			return done(ctx, tx)
		})
		if err == nil || errors.Is(err, db.ErrJobLost) {
			return
		}
	}
	var (
		dropped   discardError
		postponed postponeError
		later     retryError
	)
	switch {
	case errors.As(err, &postponed):
		release(postponed.by)
		return
	case errors.As(err, &dropped):
		discard(err)
		return
	case ctx.Err() != nil: // the server is stopping: run again after it starts
		release(0)
		return
	case limit > 0 && job.Attempt >= limit:
		discard(err)
		return
	}
	delay := h.Backoff.after(job.Attempt, rand.Float64())
	if errors.As(err, &later) {
		delay = max(delay, later.after)
	}
	retryAt := r.Now().Add(delay)
	if job.ExpiresAt != nil && !retryAt.Before(*job.ExpiresAt) {
		discard(err) // it would expire before the next run
		return
	}
	_ = save("retried later", err, func(ctx context.Context, tx *db.Store) error {
		return tx.FailJob(ctx, r.Now(), job, err.Error(), retryAt)
	})
}

func expired(last *string) error {
	if last != nil {
		return errors.New("expired; last error: " + *last)
	}
	return errors.New("expired")
}

// call runs the handler within its timeout. A panic fails the job, not the
// server.
func (r *Runner) call(ctx context.Context, h Handler, job db.Job) (done Done, err error) {
	ctx, cancel := context.WithTimeout(ctx, h.Timeout)
	defer cancel()
	defer func() {
		if p := recover(); p != nil {
			done, err = nil, fmt.Errorf("panic: %v", p)
		}
	}()
	return h.Run(ctx, job)
}

// prune deletes ended jobs past retention.
func (r *Runner) prune(ctx context.Context) {
	if n, err := r.store.PruneJobs(ctx, r.Now().Add(-retention)); err != nil && ctx.Err() == nil {
		r.log.Warn("prune jobs", "err", err)
	} else if n > 0 {
		r.log.Info("pruned jobs", "count", n)
	}
}
