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
)

// Launcher starts a task through its connection with a launching event detail
// (sync.Service.LaunchScheduled).
type Launcher interface {
	LaunchScheduled(ctx context.Context, id int64, detail string) (db.Task, error)
}

// Grace: a recurring fire later than this (server was down) is missed.
const Grace = 2 * time.Minute

// lateAfter: a spawned task launched later than this after its fire notes
// how late it was (the server was down between spawn and launch).
const lateAfter = time.Minute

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
	// OnRun is called with each recorded cron fire's outcome (db.RunStarted,
	// RunReady, RunSkipped or RunMissed) and the task it spawned (started and
	// ready); nil = none.
	OnRun func(ctx context.Context, scheduleID int64, outcome string, taskID *int64)
	// Teams: this server authorizes starts (Teams v1, #899). Schedules run
	// by Stage fire and their spawns launch only under their stored
	// authorizer's current access, evaluated by StartAccess; legacy
	// servers leave both zero.
	Teams       bool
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
		if r.Teams {
			res, err = r.store.FireScheduleAuthorized(ctx, id, now, Grace, r.Since, r.StartAccess)
		} else {
			res, err = r.store.FireScheduleSince(ctx, id, now, Grace, r.Since)
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if res.Outcome != "" {
			r.log.Info("schedule fired", "schedule", id, "outcome", res.Outcome)
			if r.OnRun != nil {
				r.OnRun(ctx, id, res.Outcome, res.TaskID)
			}
		}
	}
	if r.RunBy == db.RunByAgent {
		return errors.Join(errs...) // an agent picks the spawned tasks up
	}
	tasks, err := r.pending(ctx)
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
		var conflict *db.ConflictError
		if errors.As(err, &conflict) {
			switch conflict.Code {
			case "destination_required", "destination_unavailable", "binding_unavailable", "connection_unavailable":
				if holdErr := r.store.HoldScheduled(ctx, t.ID, conflict.Error()); holdErr != nil {
					errs = append(errs, holdErr)
				}
			}
			continue // started or changed concurrently
		}
		if err != nil {
			errs = append(errs, err) // A rejected launch records lastError on the task.
		}
	}
	return errors.Join(errs...)
}

// pending is the spawns to launch: on a Teams server only those whose
// automation is authorized for their current instructions (#899); a paused
// spawn waits for confirmation, still suppressing its schedule's fires.
func (r *Runner) pending(ctx context.Context) ([]db.DueTask, error) {
	tasks, err := r.store.PendingLaunches(ctx, r.ConnectionID)
	if err != nil || !r.Teams {
		return tasks, err
	}
	ids := make([]int64, 0, len(tasks))
	for _, t := range tasks {
		ids = append(ids, t.ID)
	}
	keep, err := r.store.RunnableAutomation(ctx, ids, true)
	if err != nil {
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
