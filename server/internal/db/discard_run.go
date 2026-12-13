package db

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// discardFrom: the states whose run a person may discard (ADR 0029). Not
// backlog (no run), launching (link or reconcile it) or a completed task.
var discardFrom = []TaskState{StateDone, StateFailed, StateInterrupted, StateCancelled, StateRunning, StateNeedsInput}

// DiscardRunInput is POST /api/tasks/{id}/discard-run's body.
type DiscardRunInput struct {
	// Attempt is the attempt the caller saw and discards (the task's
	// launchAttempt; 0 for work only ever claimed): a repeat for an attempt
	// already discarded replays, another attempt is a Conflict.
	Attempt int `json:"attempt"`
	// Stop asks the harness to stop an active run first.
	Stop bool `json:"stop"`
	// Prompt optionally replaces the prompt for the next run.
	Prompt *string `json:"prompt,omitempty"`
}

// Validate checks the input's shape.
func (in DiscardRunInput) Validate() error {
	if in.Attempt < 0 {
		return Invalid("attempt must be 0 or more")
	}
	if in.Prompt != nil && (strings.TrimSpace(*in.Prompt) == "" || !utf8.ValidString(*in.Prompt)) {
		return Invalid("prompt must be a non-empty UTF-8 string")
	}
	return nil
}

// DiscardRunResult is a discard: the task, its transition (nil on a replay)
// and whether this call replayed one already made.
type DiscardRunResult struct {
	Task     Task
	Change   *TransitionResult
	Replayed bool
}

// DiscardRun moves task id's run back to backlog (ADR 0029): Stage stops
// following the attempt's session (the attempt keeps it, readable as a past
// attempt), the task is held until a transition out of backlog, and prompt,
// when set, replaces its prompt. stopped records whether the caller stopped
// an active session first. Refuses a completed, claimed, launching or never
// run task, and an attempt other than the current one.
func (s *Store) DiscardRun(ctx context.Context, id int64, in DiscardRunInput, stopped bool) (DiscardRunResult, error) {
	var r DiscardRunResult
	if err := in.Validate(); err != nil {
		return r, err
	}
	err := s.e.Write(ctx, func(tx store.Tx) error {
		// Write may rerun fn (Postgres retry): start each run from scratch.
		if err := guardWork(ctx, tx, WorkTask, id); err != nil {
			return err
		}
		r = DiscardRunResult{}
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return err
		}
		t, err := tx.Tasks().Get(ctx, id)
		if err != nil {
			return err
		}
		if t.State == StateBacklog && t.RunDiscardedAt != nil && t.LaunchAttempt == in.Attempt {
			r.Replayed = true
			return nil
		}
		if t.LaunchAttempt != in.Attempt {
			return Conflict("Attempt %d is not task #%d's current attempt. Refresh and try again.", in.Attempt, id)
		}
		if t.AcceptanceID != nil {
			return Conflict("Task #%d is completed. Change its state back before discarding its run.", id)
		}
		if err := taskClosed(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.AgentClaims().Open(ctx, id); err == nil {
			return Conflict("Task #%d is claimed by an agent. Release it instead.", id)
		} else if !errors.Is(err, ErrNotFound) {
			return err
		}
		if !slices.Contains(discardFrom, t.State) {
			switch t.State {
			case StateBacklog:
				return Conflict("Task #%d has no run to discard.", id)
			case StateLaunching:
				return Conflict("Task #%d's launch is not confirmed yet. Link its session or wait for it to reconcile.", id)
			}
			return Conflict("task is %s; no run to discard", t.State)
		}
		detail := "run discarded by " + actorLabel(claimActor(ctx)) + "; back to backlog"
		switch {
		case stopped:
			detail += "; session stopped"
		case t.State.Active():
			detail += "; session left running"
		}
		if in.Prompt != nil {
			detail += "; prompt edited"
		}
		res, err := s.transitionTx(ctx, tx, Transition{TaskID: id, From: []TaskState{t.State}, To: StateBacklog, Detail: detail})
		if err != nil {
			return err
		}
		if !res.Changed {
			return Conflict("Task #%d changed. Refresh and try again.", id)
		}
		if err := tx.Tasks().DiscardRun(ctx, id); err != nil {
			return err
		}
		if in.Prompt != nil {
			if err := tx.Tasks().Update(ctx, id, store.TaskUpdate{Prompt: Optional[string]{Set: true, V: *in.Prompt}}); err != nil {
				return err
			}
		}
		r.Change = &res
		return nil
	})
	if err != nil {
		return r, err
	}
	r.Task, err = s.GetTask(ctx, id)
	return r, err
}
