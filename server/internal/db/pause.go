package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Pause (ADR 0042). A task's pause is requested first and in effect once its
// run stopped for it: after the agent's turn (PauseTurn) or as soon as the
// harness interrupts it (PauseNow). A paused tree starts nothing new. Both are
// Stage's own state; a harness is only asked to stop a session or to send it a
// message.

// Pause conflict codes.
const (
	// CodeTreePaused: the tree starts nothing until it is resumed.
	CodeTreePaused = "tree_paused"
	// CodeNotRunning: the task has no run of Stage's to pause.
	CodeNotRunning = "not_running"
	// CodeNotPaused: there is no pause to resume.
	CodeNotPaused = "not_paused"
)

// requeueWindow: a turn that starts this soon after a pause took effect was
// waiting in the harness's queue, so the pause covers it too.
const requeueWindow = 10 * time.Second

// treePaused: a 409 when tree id is paused. A missing tree is not checked.
func treePaused(ctx context.Context, tx store.Tx, id int64) error {
	f, err := tx.Trees().Finished(ctx, id)
	if errors.Is(err, ErrNotFound) || err == nil && !f.Paused {
		return nil
	}
	if err != nil {
		return err
	}
	return &ConflictError{Code: CodeTreePaused, Msg: fmt.Sprintf("Tree %d is paused. Resume it first.", id)}
}

// pauseLabel names who paused in event details.
func pauseLabel(ctx context.Context) string { return actorLabel(claimActor(ctx)) }

// RequestPause records a pause of task id's run, to take effect as when says,
// and returns the task. withTree: its tree's pause asks. A pause already in
// effect stays; a requested one takes the new when and keeps who holds it.
// 409 CodeNotRunning unless Stage follows an active run of it.
func (s *Store) RequestPause(ctx context.Context, id int64, when PauseWhen, withTree bool) (Task, error) {
	if when != PauseTurn && when != PauseNow {
		return Task{}, Invalid(`when must be "turn" or "now"`)
	}
	err := s.e.Write(ctx, func(tx store.Tx) error {
		if err := guardWork(ctx, tx, WorkTask, id); err != nil {
			return err
		}
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return err
		}
		t, err := tx.Tasks().Get(ctx, id)
		if err != nil {
			return err
		}
		if t.Pause.Paused() {
			return nil
		}
		if t.AgentRun != nil && t.AgentRun.Active {
			return &ConflictError{Code: CodeNotRunning, Msg: fmt.Sprintf("Task #%d is worked by an agent that claimed it, not by a run Stage started. Ask the agent to stop, or release the task.", id)}
		}
		if !t.State.Active() || t.AcceptanceID != nil || t.ClosedAt != nil {
			return &ConflictError{Code: CodeNotRunning, Msg: fmt.Sprintf("Task #%d is not running.", id)}
		}
		if t.Pause.Pending() {
			if t.Pause.When == when {
				return nil
			}
			withTree = t.Pause.WithTree
		}
		if err := tx.Tasks().RequestPause(ctx, id, when, actingBy(ctx), withTree); err != nil {
			return err
		}
		detail := "pause requested by " + pauseLabel(ctx)
		if when == PauseTurn {
			detail += ", after this turn"
		}
		return addTaskEvent(ctx, tx, id, &t.State, t.State, detail)
	})
	if err != nil {
		return Task{}, err
	}
	return s.GetTask(ctx, id)
}

// CancelPause withdraws task id's requested pause; one in effect stays.
func (s *Store) CancelPause(ctx context.Context, id int64) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return err
		}
		t, err := tx.Tasks().Get(ctx, id)
		if err != nil || !t.Pause.Pending() {
			return err
		}
		if err := tx.Tasks().ClearPause(ctx, id); err != nil {
			return err
		}
		return addTaskEvent(ctx, tx, id, &t.State, t.State, "pause withdrawn by "+pauseLabel(ctx))
	})
}

// BeginResume readies task id's pause in effect for a resume: a turn that
// starts from here on is the resume, not one the pause still covers
// (PauseTurnOver).
func (s *Store) BeginResume(ctx context.Context, id int64) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return err
		}
		p, err := tx.Tasks().Pause(ctx, id)
		if err != nil || !p.Paused() || p.When == PauseNow {
			return err
		}
		if err := tx.Tasks().RequestPause(ctx, id, PauseNow, p.By, p.WithTree); err != nil {
			return err
		}
		return tx.Tasks().SetPaused(ctx, id)
	})
}

// EndPause drops task id's pause in effect after its session took a message,
// when no observation showed it running again yet, and reads it running.
func (s *Store) EndPause(ctx context.Context, id int64) (TransitionResult, error) {
	return write(ctx, s, func(tx store.Tx) (TransitionResult, error) {
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return TransitionResult{}, err
		}
		p, err := tx.Tasks().Pause(ctx, id)
		if err != nil || !p.Paused() {
			return TransitionResult{}, err
		}
		return s.transitionTx(ctx, tx, Transition{TaskID: id, From: []TaskState{StateDone, StateInterrupted}, To: StateRunning, Detail: "resumed"})
	})
}

// settlePause moves task id's pause with its state change to to: a run that
// ended for a requested pause puts it in effect, a run that works again ends
// it, and anything else (a new attempt, a failure, back to backlog) drops it.
func settlePause(ctx context.Context, tx store.Tx, id int64, to TaskState, attempt int, begin bool) error {
	p, err := tx.Tasks().Pause(ctx, id)
	if err != nil || p == nil {
		return err
	}
	switch {
	case !begin && p.Pending() && to.Active():
		return nil
	case !begin && p.Pending() && (to == StateDone || to == StateInterrupted):
		if err := tx.Tasks().SetPaused(ctx, id); err != nil {
			return err
		}
		return addTaskEvent(ctx, tx, id, &to, to, "paused")
	case !begin && p.Paused() && to.Active():
		// The pause's own stop no longer fences the session.
		if err := tx.Attempts().ClearStop(ctx, id, attempt); err != nil {
			return err
		}
	}
	return tx.Tasks().ClearPause(ctx, id)
}

// PauseTurnOver reports whether o starts a turn that task t's pause after an
// earlier turn covers, given the session's previous observation: the turn
// changed between two samples, or began right after the pause took effect.
func PauseTurnOver(t Task, previous, o ObservedTurn, now time.Time) bool {
	p := t.Pause
	if p == nil || p.When != PauseTurn || o.State != StateRunning {
		return false
	}
	if p.Paused() {
		return now.Sub(*p.PausedAt) < requeueWindow
	}
	return previous.State == StateRunning && previous.ID != "" && o.ID != "" && previous.ID != o.ID
}

// ObservedTurn is the turn an observation shows.
type ObservedTurn struct {
	ID    string
	State TaskState
}

// EscalatePause turns task id's pause after a turn into an interrupt: another
// turn began. The caller asks the session to stop (KeepStop).
func (s *Store) EscalatePause(ctx context.Context, id int64) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		p, err := tx.Tasks().Pause(ctx, id)
		if err != nil || p == nil {
			return err
		}
		return tx.Tasks().RequestPause(ctx, id, PauseNow, p.By, p.WithTree)
	})
}

// PauseTree pauses tree id: Stage and agents start nothing new of it. A
// repeat changes nothing.
func (s *Store) PauseTree(ctx context.Context, id int64) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		if err := lockTreeWork(ctx, tx, []int64{id}, nil); err != nil {
			return err
		}
		if err := treeExists(ctx, tx, id); err != nil {
			return err
		}
		if err := guardWork(ctx, tx, WorkTree, id); err != nil {
			return err
		}
		if err := treeFinished(ctx, tx, id); err != nil {
			return err
		}
		by := actingBy(ctx)
		_, err := tx.Trees().SetPaused(ctx, id, &by)
		return err
	})
}

// ResumeTree ends tree id's pause and returns the members its pause stopped,
// or was about to, by id.
func (s *Store) ResumeTree(ctx context.Context, id int64) ([]Task, error) {
	return write(ctx, s, func(tx store.Tx) ([]Task, error) {
		if err := lockTreeWork(ctx, tx, []int64{id}, nil); err != nil {
			return nil, err
		}
		if err := treeExists(ctx, tx, id); err != nil {
			return nil, err
		}
		if err := guardWork(ctx, tx, WorkTree, id); err != nil {
			return nil, err
		}
		if err := treeFinished(ctx, tx, id); err != nil {
			return nil, err
		}
		resumed, err := tx.Trees().SetPaused(ctx, id, nil)
		if err != nil {
			return nil, err
		}
		if !resumed {
			return nil, &ConflictError{Code: CodeNotPaused, Msg: fmt.Sprintf("Tree %d is not paused.", id)}
		}
		members, err := tx.Trees().Members(ctx, []int64{id})
		if err != nil {
			return nil, err
		}
		out := []Task{}
		for _, m := range members {
			if m.Pause != nil && m.Pause.WithTree && m.AcceptanceID == nil && m.ClosedAt == nil {
				out = append(out, m)
			}
		}
		return out, nil
	})
}

// PausableMembers are tree id's members with an active run Stage follows, by
// id.
func (s *Store) PausableMembers(ctx context.Context, id int64) ([]Task, error) {
	return read(ctx, s, func(tx store.Tx) ([]Task, error) {
		members, err := tx.Trees().Members(ctx, []int64{id})
		if err != nil {
			return nil, err
		}
		out := []Task{}
		for _, m := range members {
			if m.State.Active() && m.AcceptanceID == nil && m.ClosedAt == nil && (m.AgentRun == nil || !m.AgentRun.Active) {
				out = append(out, m)
			}
		}
		return out, nil
	})
}

// TreePaused: a 409 CodeTreePaused when task t's tree is paused.
func (s *Store) TreePaused(ctx context.Context, t Task) error {
	if t.TreeID == nil {
		return nil
	}
	return s.e.Read(ctx, func(tx store.Tx) error { return treePaused(ctx, tx, *t.TreeID) })
}
