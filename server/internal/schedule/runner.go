// Package schedule runs recurring schedules and launches the tasks they spawn
// when run by Stage (docs/api.md "Schedule rules").
package schedule

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/workevent"
)

// Launcher starts a task through its connection with a launching event detail
// (coordinator.Service.LaunchScheduled); a *db.LaunchBlocked means nothing
// was claimed.
type Launcher interface {
	LaunchScheduled(ctx context.Context, id int64, detail string) (db.Task, error)
}

// Grace: a recurring fire later than this (server was down) is missed.
const Grace = 2 * time.Minute

// lateAfter: a spawned task launched later than this after its fire notes
// how late it was (the server was down between spawn and launch).
const lateAfter = time.Minute

// retryFor bounds how long a run blocked by a transient failure is retried
// before it is held like any other: later, it would start old work as a
// surprise.
const retryFor = time.Hour

// Runner fires due schedules run by RunBy, then, run by Stage, launches the
// tasks they spawned. Serialized.
type Runner struct {
	// ConnectionID is the connection this runner reconciles (zero: every
	// connection). The server runs one Stage runner per active connection.
	ConnectionID int64
	// RunBy is the schedules this runner fires (default stage). The server
	// runs one agent runner for every connection or none: it spawns tasks
	// for agents and launches nothing (ADR 0024).
	RunBy    db.RunBy
	store    *db.Store
	launcher Launcher
	log      *slog.Logger

	// Every is the tick interval.
	Every time.Duration
	// Now is the clock (tests override it).
	Now func() time.Time
	// Since is the shared installation's first claim. Earlier recurring
	// fires are missed, even if they are within the startup grace period.
	Since time.Time
	// Recorder saves each cron fire's notification with the fire.
	Recorder workevent.Recorder
	// StartAccess evaluates a stored authorizer's current access (#899):
	// schedules run by Stage fire and their spawns launch only under it
	// (nil on a personal server).
	StartAccess db.StartAccess

	mu sync.Mutex
}

func NewRunner(store *db.Store, launcher Launcher, log *slog.Logger) *Runner {
	if log == nil {
		log = slog.Default()
	}
	return &Runner{
		store: store, launcher: launcher, log: log.With("component", "schedule"),
		RunBy: db.RunByStage, Every: 15 * time.Second, Now: time.Now,
	}
}

// Run reconciles on start and every Every until ctx is done.
func (r *Runner) Run(ctx context.Context) {
	t := time.NewTicker(r.Every)
	defer t.Stop()
	for {
		if err := r.Reconcile(ctx); err != nil && ctx.Err() == nil {
			r.log.Warn("reconcile schedules", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Reconcile fires every due schedule (spawning a backlog task and recording
// its run in one transaction), then, run by Stage, launches every spawned
// task not launched yet, including one left by a crash between spawn and
// launch.
func (r *Runner) Reconcile(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.Now()
	var errs []error
	due, err := r.store.DueSchedules(ctx, now, r.ConnectionID, r.RunBy)
	if err != nil {
		return err
	}
	for _, id := range due {
		var res db.FireResult
		err := r.Recorder.Write(ctx, r.store, func(tx *db.Store) ([]workevent.Notice, error) {
			var err error
			if res, err = tx.FireScheduleAuthorized(ctx, id, now, Grace, r.Since, r.StartAccess); err != nil || res.Outcome == "" {
				return nil, err
			}
			return []workevent.Notice{{Schedule: &workevent.ScheduleRun{ScheduleID: id, Outcome: res.Outcome, TaskID: res.TaskID}}}, nil
		})
		if err != nil {
			errs = append(errs, err) // Still due: the next pass fires it.
			continue
		}
		if res.Outcome != "" {
			r.log.Info("schedule fired", "schedule", id, "outcome", res.Outcome)
		}
	}
	if r.RunBy == db.RunByAgent {
		return errors.Join(errs...) // an agent picks the spawned tasks up
	}
	tasks, err := r.pending(ctx, now)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	for _, t := range tasks {
		if ctx.Err() != nil {
			break // shutting down: start no new launch (an in-flight one finishes)
		}
		detail := "scheduled start"
		if late := now.Sub(t.FireAt); late > lateAfter {
			detail += ", late by " + compact(late)
		}
		r.log.Info("launching spawned task", "task", t.ID, "detail", detail)
		_, err := r.launcher.LaunchScheduled(ctx, t.ID, detail)
		var blocked *db.LaunchBlocked
		if errors.As(err, &blocked) {
			r.log.Warn("scheduled start blocked", "task", t.ID, "code", blocked.Code, "err", err)
			if err := r.block(ctx, blocked, now); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		var conflict *db.ConflictError
		if errors.As(err, &conflict) {
			continue // started or changed concurrently
		}
		if err != nil {
			errs = append(errs, err) // A rejected launch records lastError on the task.
		}
	}
	return errors.Join(errs...)
}

// block records why a spawn did not launch. A failure someone has to repair
// (its destination, connection, model or options) holds it: the repair must
// not start old work as a surprise, so a person starts it. A failed read can
// pass on its own, so it is retried with backoff for up to retryFor.
func (r *Runner) block(ctx context.Context, b *db.LaunchBlocked, now time.Time) error {
	if b.Transient {
		recorded, err := r.store.BlockLaunch(ctx, b, now)
		if err != nil || recorded == nil || now.Sub(recorded.Since) < retryFor {
			return err
		}
	}
	return r.store.HoldScheduled(ctx, b, now)
}

// pending is the spawns to launch: only those whose automation is authorized for their current instructions (#899); a paused
// spawn waits for confirmation and a blocked one for its retry, still
// suppressing its schedule's fires.
func (r *Runner) pending(ctx context.Context, now time.Time) ([]db.DueTask, error) {
	tasks, err := r.store.PendingLaunches(ctx, r.ConnectionID)
	if err != nil {
		return tasks, err
	}
	ids := make([]int64, 0, len(tasks))
	for _, t := range tasks {
		ids = append(ids, t.ID)
	}
	keep, err := r.store.RunnableAutomation(ctx, ids)
	if err != nil {
		return nil, err
	}
	if keep, _, err = r.store.DueLaunches(ctx, keep, now); err != nil {
		return nil, err
	}
	out := tasks[:0]
	for _, t := range tasks {
		if slices.Contains(keep, t.ID) {
			out = append(out, t)
		}
	}
	return out, nil
}

// compact formats a duration as 12m, 3h, 3h5m or 2d4h.
func compact(d time.Duration) string {
	m := int(d.Round(time.Minute) / time.Minute)
	switch {
	case m < 60:
		return fmt.Sprintf("%dm", m)
	case m < 24*60:
		if m%60 == 0 {
			return fmt.Sprintf("%dh", m/60)
		}
		return fmt.Sprintf("%dh%dm", m/60, m%60)
	default:
		h := m / 60
		if h%24 == 0 {
			return fmt.Sprintf("%dd", h/24)
		}
		return fmt.Sprintf("%dd%dh", h/24, h%24)
	}
}
