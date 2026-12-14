package coordinator

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/workevent"
)

func (s *Service) PollTask(ctx context.Context, task db.Task) error {
	if task.Session == nil || task.State == db.StateLaunching {
		return nil
	}
	a, e := s.conns.Sessions(task.Connection())
	if e != nil {
		return e
	}
	call, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	o, e := a.Observe(call, *task.Session)
	if e != nil {
		_ = s.store.ObservationUnavailable(ctx, *task.Session, e.Error())
		return harnessErr(e)
	}
	return s.Apply(ctx, task, o)
}

// Apply records an observation of task's session, polled or pushed, and
// moves the task to its state.
func (s *Service) Apply(ctx context.Context, task db.Task, o execution.Observation) error {
	if e := s.CheckObservation(task.HarnessKind(), o); e != nil {
		return e
	}
	var change *workevent.TaskChange
	var inferred bool
	at := time.Now().UTC()
	err := s.store.WriteObservation(ctx, func(tx *db.Store) error {
		if err := tx.LockObservationConnection(ctx, o.Session.ConnectionID); err != nil {
			return err
		}
		c, err := tx.GetHarnessConnection(ctx, o.Session.ConnectionID)
		if err != nil {
			return err
		}
		current, err := tx.GetTask(ctx, task.ID)
		if err != nil {
			return err
		}
		change, inferred, err = s.ApplyObservation(db.ObservedWork(ctx, o.Session, c.MachineID), tx, current, o, at, at)
		return err
	})
	if err == nil {
		var inferredTask int64
		if inferred {
			inferredTask = task.ID
		}
		s.PublishObservation(ctx, change, inferredTask, false)
	}
	return err
}

// ApplyObservation reconciles a validated observation within the caller's
// unit of work. The caller publishes its effects after commit.
func (s *Service) ApplyObservation(ctx context.Context, tx *db.Store, task db.Task, o execution.Observation, eventAt, capturedAt time.Time) (*workevent.TaskChange, bool, error) {
	if task.Session == nil || o.Session != *task.Session {
		return nil, false, errors.New("observation returned a different session")
	}
	previous, err := tx.ObservationSnapshot(ctx, o.Session)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return nil, false, err
	}
	if previous.UpdatedAt.After(o.UpdatedAt) ||
		(previous.UpdatedAt.Equal(o.UpdatedAt) && previous.CapturedAt.After(capturedAt)) {
		// A pushed data change outlives the stale snapshot it came with.
		if o.DataChangedAt != nil && (previous.DataChangedAt == nil || o.DataChangedAt.After(*previous.DataChangedAt)) {
			kept := previous.Observation
			kept.DataChangedAt = o.DataChangedAt
			return nil, false, tx.PutObservationAt(ctx, kept, previous.CapturedAt)
		}
		return nil, false, nil
	}
	d, _ := s.conns.Descriptor(task.HarnessKind())
	o.Facts = d.DisplayFacts(o.Facts)
	if err := tx.PutObservationAt(ctx, o, capturedAt); err != nil {
		return nil, false, err
	}
	o, err = tx.Observation(ctx, o.Session)
	if err != nil {
		return nil, false, err
	}
	if task.State == db.StateBacklog {
		return nil, false, nil
	}
	// Closed is terminal (ADR 0031): a closed task's session may work on;
	// its samples are stored and change nothing.
	if task.ClosedAt != nil {
		return nil, false, nil
	}
	// Completion is terminal (ADR 0030): a completed task's session may
	// work on, but its samples change neither the task's state nor its
	// acceptance. A follow-up turn that newly needs input still notifies.
	if task.AcceptanceID != nil {
		if o.State == string(db.StateNeedsInput) && previous.State != string(db.StateNeedsInput) {
			return &workevent.TaskChange{TaskID: task.ID, From: task.State, To: db.StateNeedsInput,
				Detail: "session needs input after completion", Followup: true, Attribution: db.WorkAttribution(ctx)}, false, nil
		}
		return nil, false, nil
	}
	// An agent claimed this attempt (ADR 0016): its reports, not the
	// session, decide the task's state and completion. The observation is
	// still stored for the session's history.
	if task.AgentRun != nil {
		return nil, false, nil
	}
	// The session reported the task itself during this execution: the
	// report decided it. A later execution moves the task as usual.
	if held, err := tx.SelfReportHolds(ctx, task.ID, task.LaunchAttempt, o.ExecutionID); err != nil || held {
		return nil, false, err
	}
	// Teams v1 publishes a declared harness's structured result (#901)
	// before the state moves or completion is inferred, so an inferred
	// acceptance pins it. No result publishes nothing; text is never read.
	if s.teams.Enabled() && o.Result != nil {
		if err := tx.PublishObservedResult(ctx, task.ID, *o.Result); err != nil {
			return nil, false, err
		}
	}
	// Idle never overwrites a known state, but it may carry a closure (a
	// Claude session removed with its state): inference reads the stored
	// task state, so only a task Stage recorded done can complete.
	var transition *workevent.TaskChange
	if o.State != "idle" && task.State != db.StateLaunching {
		detail := "execution observed " + o.State
		if o.StateReason != "" {
			detail += " (" + o.StateReason + ")"
		}
		change := db.Transition{TaskID: task.ID, From: []db.TaskState{task.State}, To: db.TaskState(o.State), Detail: detail, ObservedAt: &eventAt}
		res, err := tx.TransitionTask(ctx, change)
		if err != nil {
			return nil, false, err
		}
		if res.Changed {
			transition = &workevent.TaskChange{TaskID: task.ID, From: res.From, To: change.To, Detail: detail, Attribution: res.Attribution}
		}
	}
	closure, ok := s.closure(task.HarnessKind(), o)
	if !ok {
		return transition, false, nil
	}
	inferred, err := tx.InferCompletion(ctx, task.ID, o, closure)
	return transition, inferred, err
}

// PublishObservation runs the after-commit hooks of an applied observation:
// inferredTask is the task whose completion it inferred (0: none).
func (s *Service) PublishObservation(ctx context.Context, change *workevent.TaskChange, inferredTask int64, inboxRecorded bool) {
	if change != nil && change.Followup {
		// Ingest already recorded its notification (inboxRecorded).
		if !inboxRecorded && s.OnFollowup != nil {
			s.OnFollowup(ctx, *change)
		}
		change = nil
	}
	if change != nil && !change.Followup && change.To != db.StateLaunching && change.To != db.StateRunning && change.To != db.StateNeedsInput {
		s.settleStop(ctx, change.TaskID)
	}
	if change != nil {
		hook := s.OnTransition
		if inboxRecorded && s.OnObservedTransition != nil {
			hook = s.OnObservedTransition
		}
		if hook != nil {
			hook(ctx, *change)
		}
	}
	if inferredTask == 0 {
		return
	}
	if s.OnAccepted != nil {
		s.OnAccepted()
	}
	if s.OnInferred != nil {
		s.OnInferred(ctx, inferredTask)
	}
}

// refusal refuses o, a session of kind that another registered harness
// wraps (its origin among that harness's Wraps): the wrapper tracks it.
// Nil: Stage may track it.
func (s *Service) refusal(kind string, o execution.Observation) error {
	if s.conns.Harnesses() == nil {
		return nil
	}
	if r := s.conns.Harnesses().Refusal(kind, o.Origin); r != nil {
		return harnessErr(r)
	}
	return nil
}

// CheckObservation validates o and checks that kind declares its state reason
// before any observation changes are applied.
func (s *Service) CheckObservation(kind string, o execution.Observation) error {
	if err := o.Valid(); err != nil {
		return err
	}
	d, _ := s.conns.Descriptor(kind)
	if o.StateReason != "" && !slices.Contains(d.StateReasons, o.StateReason) {
		return fmt.Errorf("malformed observation: harness %q did not declare state reason %q", kind, o.StateReason)
	}
	if o.Result != nil && !d.Results {
		return fmt.Errorf("malformed observation: harness %q did not declare results", kind)
	}
	return s.refusal(kind, o)
}

// closure is the harness's declared closure for o's signal.
func (s *Service) closure(kind string, o execution.Observation) (harness.Closure, bool) {
	d, ok := s.conns.Descriptor(kind)
	if o.Closed == nil || !ok {
		return harness.Closure{}, false
	}
	return d.Closure(o.Closed.Signal)
}
