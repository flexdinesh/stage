package coordinator

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/workevent"
)

// Pause and resume (ADR 0042). Stage keeps the pause; the harness is asked
// only to stop a session and to send it a message, so every harness that can
// do those pauses and resumes the same way.

// ResumeMessage continues a paused session.
const ResumeMessage = "Continue where you left off."

// ResumeSent is a resume's event on the task's timeline.
const ResumeSent = "Resumed from Stage"

// resumeWait bounds how long a resume waits to observe its session working.
const (
	resumeWait = 5 * time.Second
	resumePoll = 250 * time.Millisecond
)

// Interrupted is a task after a pause or stop. Stop is set when the stop was
// persisted: pending while its machine is out of reach.
type Interrupted struct {
	Task db.Task
	Stop *db.AttemptStop
}

// PauseTask pauses task id's run: after the agent's current turn, or now by
// interrupting it. withTree: its tree's pause asks. A refused interrupt
// withdraws the pause.
func (s *Service) PauseTask(ctx context.Context, id int64, when db.PauseWhen, withTree bool) (Interrupted, error) {
	t, err := s.store.GetTask(ctx, id)
	if err != nil {
		return Interrupted{}, err
	}
	if t.State.Active() && t.LaunchAttempt > 0 {
		if err := s.store.AuthorizeLiveAttempt(ctx, id, t.LaunchAttempt, 0, db.LiveInteract); err != nil {
			return Interrupted{}, s.hidden(ctx, err)
		}
		// The turn the pause names is the one running now, not the one last
		// observed.
		if err := s.PollTask(ctx, t); err != nil {
			s.log.Warn("observe before pause", "task", id, "err", err)
		}
	}
	earlier := t.Pause
	if t, err = s.store.RequestPause(ctx, id, when, withTree); err != nil {
		return Interrupted{}, err
	}
	if when != db.PauseNow || !t.Pause.Pending() {
		return Interrupted{Task: t}, nil
	}
	stop, err := s.interrupt(ctx, t)
	if err != nil {
		s.restorePause(ctx, id, earlier)
		return Interrupted{Stop: stop}, err
	}
	return s.interrupted(ctx, t, stop)
}

// StopTask interrupts task id's session. For whoever may continue a run Stage
// follows it is PauseTask now. A machine's owner stopping someone else's run
// (#900), and a stop of any other session (a completed task's follow-up turn),
// just stop it.
func (s *Service) StopTask(ctx context.Context, id int64) (Interrupted, error) {
	t, err := s.store.GetTask(ctx, id)
	if err != nil {
		return Interrupted{}, err
	}
	if t.LaunchAttempt <= 0 || s.store.AuthorizeLiveAttempt(ctx, id, t.LaunchAttempt, 0, db.LiveInteract) == nil {
		out, err := s.PauseTask(ctx, id, db.PauseNow, false)
		var conflict *db.ConflictError
		if !errors.As(err, &conflict) || conflict.Code != db.CodeNotRunning {
			return out, err
		}
	}
	stop, err := s.interrupt(ctx, t)
	if err != nil {
		return Interrupted{Stop: stop}, err
	}
	if err := s.store.CancelPause(db.WithoutWorkViewer(ctx), id); err != nil {
		return Interrupted{}, err
	}
	if stop != nil {
		// Persisted: observation settles it, a repeat answers the same.
		t, err := s.store.GetTask(ctx, id)
		return Interrupted{Task: t, Stop: stop}, err
	}
	return s.interrupted(ctx, t, nil)
}

// interrupted reads t after its stop was sent, observing its session once
// unless the stop is still on its way.
func (s *Service) interrupted(ctx context.Context, t db.Task, stop *db.AttemptStop) (Interrupted, error) {
	if stop == nil || stop.State != db.StopPending {
		if err := s.PollTask(ctx, t); err != nil {
			s.log.Warn("observe after stop", "task", t.ID, "err", err)
		}
	}
	t, err := s.store.GetTask(ctx, t.ID)
	return Interrupted{Task: t, Stop: stop}, err
}

// restorePause puts back what task id's pause was before a refused interrupt.
func (s *Service) restorePause(ctx context.Context, id int64, earlier *db.TaskPause) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	var err error
	if earlier.Pending() {
		_, err = s.store.RequestPause(ctx, id, earlier.When, earlier.WithTree)
	} else {
		err = s.store.CancelPause(ctx, id)
	}
	if err != nil {
		s.log.Warn("withdraw pause", "task", id, "err", err)
	}
}

// hidden is err, or db.ErrSessionUnavailable where a restricted caller may not
// learn that the session exists.
func (s *Service) hidden(ctx context.Context, err error) error {
	var unavailable *db.UnavailableError
	if errors.Is(err, db.ErrNotFound) || errors.As(err, &unavailable) {
		return s.noSession(ctx, err)
	}
	return err
}

// interrupt asks t's session to stop. On a shared server the stop is
// persisted first (#900). In personal mode it is persisted only when it could
// not be delivered yet: the machine is offline, or the launch is not
// confirmed.
func (s *Service) interrupt(ctx context.Context, t db.Task) (*db.AttemptStop, error) {
	restricted, err := s.store.LiveRestricted(ctx)
	if err != nil {
		return nil, err
	}
	if restricted {
		var by *int64
		if v, ok := db.WorkViewerFrom(ctx); ok && v.AccountID != 0 {
			by = &v.AccountID
		}
		run, err := s.RequestStop(ctx, t.ID, t.LaunchAttempt, by)
		if err != nil {
			return nil, s.hidden(ctx, err)
		}
		return &run.Stop, nil
	}
	if t.Session == nil {
		if t.State != db.StateLaunching {
			return nil, db.Conflict("task has no execution session")
		}
		st, err := s.StopLater(ctx, t)
		return &st, err
	}
	err = s.Stop(ctx, t)
	if err == nil || !errors.Is(err, execution.ErrUnavailable) {
		return nil, err
	}
	// Out of reach: the stop is kept and sent once it is back. A run it
	// cannot be kept for (no longer active) answers as before.
	st, later := s.StopLater(ctx, t)
	if later != nil {
		return nil, err
	}
	return &st, nil
}

// ResumeTask ends task id's pause: a requested one is withdrawn, one in
// effect continues the same session. A member of a paused tree waits for the
// tree.
func (s *Service) ResumeTask(ctx context.Context, id int64) (db.Task, error) {
	t, err := s.store.GetTask(ctx, id)
	if err != nil {
		return t, err
	}
	if t.Pause.Paused() {
		if err := s.store.TreePaused(ctx, t); err != nil {
			return t, err
		}
	}
	return s.resumePaused(ctx, id)
}

func (s *Service) resumePaused(ctx context.Context, id int64) (db.Task, error) {
	defer s.lock(id)()
	t, err := s.store.GetTask(ctx, id)
	if err != nil {
		return t, err
	}
	switch p := t.Pause; {
	case p == nil:
		return t, &db.ConflictError{Code: db.CodeNotPaused, Msg: fmt.Sprintf("Task #%d is not paused.", id)}
	case p.Pending() && p.When == db.PauseNow:
		return t, &db.ConflictError{Code: db.ErrRunStopRequested.Code, Msg: "Stage is still interrupting this run. Resume it once it is paused."}
	case p.Pending():
		if err := s.store.AuthorizeLiveAttempt(ctx, id, t.LaunchAttempt, 0, db.LiveInteract); err != nil {
			return t, s.hidden(ctx, err)
		}
		if err := s.store.CancelPause(ctx, id); err != nil {
			return t, err
		}
		return s.store.GetTask(ctx, id)
	}
	m := execution.Message{Text: ResumeMessage, Delivery: execution.DeliverySend,
		RequestID: fmt.Sprintf("stage-resume:%d:%d:%d", id, t.LaunchAttempt, t.StateRevision)}
	return s.deliver(ctx, id, m, ResumeSent, nil)
}

// awaitResumed observes t, whose pause was in effect when its session took a
// message, until it reads working again. A harness that has not shown it by
// then still took the message: the pause ends anyway.
func (s *Service) awaitResumed(ctx context.Context, t db.Task) (db.Task, error) {
	ctx = context.WithoutCancel(ctx)
	deadline := time.Now().Add(resumeWait)
	for {
		now, err := s.observeAfter(ctx, t)
		if err != nil || !now.Pause.Paused() {
			return now, err
		}
		if !time.Now().Before(deadline) {
			break
		}
		time.Sleep(resumePoll)
	}
	res, err := s.store.EndPause(ctx, t.ID)
	if err != nil {
		return t, err
	}
	if res.Changed && s.OnTransition != nil {
		s.OnTransition(ctx, workevent.TaskChange{TaskID: t.ID, From: res.From, To: db.StateRunning, Detail: "resumed", Attribution: res.Attribution})
	}
	return s.store.GetTask(ctx, t.ID)
}

// MemberResult is one member's part of a tree pause or resume.
type MemberResult struct {
	Task db.Task
	Err  error
}

// memberConcurrency bounds how many members a tree pause or resume reaches at
// once.
const memberConcurrency = 4

// PauseTree pauses tree id: nothing new of it starts. running also interrupts
// the members Stage runs, which ResumeTree continues; otherwise they finish.
func (s *Service) PauseTree(ctx context.Context, id int64, running bool) ([]MemberResult, error) {
	if err := s.store.PauseTree(ctx, id); err != nil || !running {
		return nil, err
	}
	members, err := s.store.PausableMembers(ctx, id)
	if err != nil {
		return nil, err
	}
	return eachMember(members, func(t db.Task) (db.Task, error) {
		out, err := s.PauseTask(ctx, t.ID, db.PauseNow, true)
		return out.Task, err
	}), nil
}

// ResumeTree ends tree id's pause and continues the members it stopped.
func (s *Service) ResumeTree(ctx context.Context, id int64) ([]MemberResult, error) {
	members, err := s.store.ResumeTree(ctx, id)
	if err != nil {
		return nil, err
	}
	return eachMember(members, func(t db.Task) (db.Task, error) { return s.resumePaused(ctx, t.ID) }), nil
}

// eachMember runs do on every member, a few at a time, in order of members.
func eachMember(members []db.Task, do func(db.Task) (db.Task, error)) []MemberResult {
	out := make([]MemberResult, len(members))
	slots := make(chan struct{}, memberConcurrency)
	var wg sync.WaitGroup
	for i, m := range members {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			t, err := do(m)
			if err != nil {
				t = m
			}
			out[i] = MemberResult{Task: t, Err: err}
		})
	}
	wg.Wait()
	// Finished between the read and the call: nothing was left to do.
	return slices.DeleteFunc(out, func(r MemberResult) bool {
		var c *db.ConflictError
		return errors.As(r.Err, &c) && (c.Code == db.CodeNotRunning || c.Code == db.CodeNotPaused)
	})
}
