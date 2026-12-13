package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Two outcomes (ADR 0031): a task or tree ends completed or closed. Closed
// is not an acceptance: a closed need never releases its dependents.

type (
	// By is who finished a task or tree.
	By = store.By
	// TaskClose is when, by whom and why a task was closed.
	TaskClose = store.TaskClose
	// TreeFinish is a tree's outcome with who finished it, when and why.
	TreeFinish = store.TreeFinish
)

const (
	ByUser   = store.ByUser
	ByAgent  = store.ByAgent
	BySystem = store.BySystem

	TreeCompleted = store.TreeCompleted
	TreeClosed    = store.TreeClosed
)

// CodeFinished: the task or tree is completed or closed and accepts no
// changes (409 "finished").
const CodeFinished = "finished"

// maxReason caps a close or finish reason (UTF-8 bytes).
const maxReason = 16 * 1024

// actingBy is who the context acts as: an agent, else a person.
func actingBy(ctx context.Context) By {
	if WorkAttribution(ctx).Actor.Kind == "agent" {
		return ByAgent
	}
	return ByUser
}

// byLabel names who finished something in a message read by people and
// agents alike.
func byLabel(by *By) string {
	if by == nil {
		return "someone"
	}
	switch *by {
	case ByAgent:
		return "an agent"
	case BySystem:
		return "Stage"
	}
	return "a person"
}

// detailLabel names the actor in a journal detail ("you" for a person).
func detailLabel(by By) string {
	switch by {
	case ByAgent:
		return "agent"
	case BySystem:
		return "Stage"
	}
	return "you"
}

// finishedMessage: "<subject> was <outcome> by <who> on <date>[: "<reason>"].
// It accepts no changes; notes are kept."
func finishedMessage(subject, outcome string, at *time.Time, by *By, reason *string, hint string) string {
	msg := fmt.Sprintf("%s was %s by %s", subject, outcome, byLabel(by))
	if at != nil {
		msg += " on " + at.UTC().Format(time.DateOnly)
	}
	if reason != nil && strings.TrimSpace(*reason) != "" {
		msg += fmt.Sprintf(": %q", *reason)
	}
	msg += ". It accepts no changes; notes are kept."
	if hint != "" {
		msg += " " + hint
	}
	return msg
}

// treeFinished: a 409 unless tree id is open and not archived (changes to a
// tree or its members need an open tree). A missing tree is not checked.
func treeFinished(ctx context.Context, tx store.Tx, id int64) error {
	f, err := tx.Trees().Finished(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	}
	if f.Status != TreeOpen {
		return &ConflictError{Code: CodeFinished, Msg: finishedMessage(fmt.Sprintf("Tree %d", id), string(f.Status), f.At, f.By, f.Reason, "Reopen the tree first.")}
	}
	if f.Archived {
		return Conflict("tree %d is archived: unarchive it first", id)
	}
	return nil
}

// taskClosed: a 409 when task id is closed (it refuses state changes,
// claims, reports and edits). A missing task is not checked.
func taskClosed(ctx context.Context, tx store.Tx, id int64) error {
	c, err := tx.Tasks().CloseState(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	}
	if c.At == nil {
		return nil
	}
	hint := "Reopen it first."
	if c.WithTree {
		hint = "Reopen its tree first."
	}
	return &ConflictError{Code: CodeFinished, Msg: finishedMessage(fmt.Sprintf("Task #%d", id), "closed", c.At, c.By, c.Reason, hint)}
}

// cleanReason validates a close or finish reason: trimmed, UTF-8, at most
// 16 KiB, required from an agent. nil: none.
func cleanReason(ctx context.Context, reason string) (*string, error) {
	reason = strings.TrimSpace(reason)
	if !utf8.ValidString(reason) || len(reason) > maxReason {
		return nil, Invalid("reason must be UTF-8, at most 16 KiB")
	}
	if reason == "" {
		if actingBy(ctx) == ByAgent {
			return nil, &InvalidError{Code: "reason_required", Msg: "An agent gives a reason when it closes work: say why it will not be done."}
		}
		return nil, nil
	}
	return &reason, nil
}

// CloseRequest closes a task.
type CloseRequest struct {
	RequestID string `json:"requestId"`
	Reason    string `json:"reason"`
}

// CloseResult is a closed task, or one whose close review required held for
// a person.
type CloseResult struct {
	Task Task `json:"task"`
	Held bool `json:"held"`
}

// CloseTask closes task id (ADR 0031). Closing a closed task replays. A
// completed task must be reopened first; an active run must be stopped; an
// open claim must be reported or released. Review required holds an
// agent's close: a note proposes it and the task is unchanged.
func (s *Store) CloseTask(ctx context.Context, id int64, in CloseRequest) (CloseResult, error) {
	var res CloseResult
	reason, err := cleanReason(ctx, in.Reason)
	if err != nil {
		return res, err
	}
	by := actingBy(ctx)
	ctx = WithWorkCause(ctx, Cause{Kind: "close_request", RequestID: in.RequestID})
	err = s.e.Write(ctx, func(tx store.Tx) error {
		if err := guardWork(ctx, tx, WorkTask, id); err != nil {
			return err
		}
		res = CloseResult{}
		if err := lockTreeWork(ctx, tx, nil, []int64{id}); err != nil {
			return err
		}
		t, err := tx.Tasks().Get(ctx, id)
		if err != nil {
			return err
		}
		if t.ClosedAt != nil {
			return nil
		}
		if t.TreeID != nil {
			if err := treeFinished(ctx, tx, *t.TreeID); err != nil {
				return err
			}
		}
		switch {
		case t.AcceptanceID != nil:
			return Conflict("Task #%d is completed. Reopen it before closing it.", id)
		case t.State.Active():
			return Conflict("#%d is %s: stop it first", id, strings.ReplaceAll(string(t.State), "_", " "))
		case t.AgentRun != nil && t.AgentRun.Active:
			return Conflict("Task #%d is claimed. Report it closed (report_task {state: \"closed\"}) or release it first.", id)
		}
		if by == ByAgent && t.EffectiveReview == ReviewRequired {
			res.Held = true
			text := "Close proposed by agent"
			if reason != nil {
				text += ": " + *reason
			}
			if _, err := appendNote(ctx, tx, JournalOwner{TaskID: &id}, AppendNoteInput{Text: text, Category: "decision", RequestID: "close:" + in.RequestID}); err != nil {
				return err
			}
			return tx.Acceptances().JournalEvent(ctx, id, "task_close_proposed", "close proposed by agent; review required", ActingUser(ctx), ActingMachine(ctx), WorkAttribution(ctx))
		}
		return closeTaskTx(ctx, tx, id, by, reason)
	})
	if err != nil {
		return res, err
	}
	res.Task, err = s.GetTask(ctx, id)
	return res, err
}

// closeTaskTx closes task id and journals it.
func closeTaskTx(ctx context.Context, tx store.Tx, id int64, by By, reason *string) error {
	if err := tx.Tasks().Close(ctx, id, by, reason); err != nil {
		return err
	}
	if err := tx.Tasks().MarkRecordedWork(ctx, id); err != nil {
		return err
	}
	detail := "Closed by " + detailLabel(by)
	if reason != nil {
		detail += ": " + *reason
	}
	return tx.Acceptances().JournalEvent(ctx, id, "task_closed", detail, ActingUser(ctx), ActingMachine(ctx), WorkAttribution(ctx))
}

// ReopenTask reopens task id: a closed task's close is cleared, a completed
// task's acceptance (ChangeAcceptance). An agent cannot reopen what a person
// finished (403 reopen_forbidden); a member of a finished tree waits for its
// tree.
func (s *Store) ReopenTask(ctx context.Context, id int64, in AcceptanceRequest) (AcceptanceResult, error) {
	var closed bool
	err := s.e.Write(ctx, func(tx store.Tx) error {
		if err := guardWork(ctx, tx, WorkTask, id); err != nil {
			return err
		}
		closed = false
		if err := lockTreeWork(ctx, tx, nil, []int64{id}); err != nil {
			return err
		}
		t, err := tx.Tasks().Get(ctx, id)
		if err != nil {
			return err
		}
		if t.TreeID != nil {
			if err := treeFinished(ctx, tx, *t.TreeID); err != nil {
				return err
			}
		}
		if t.ClosedAt == nil {
			if actingBy(ctx) == ByAgent && t.CompletedBy != nil && *t.CompletedBy == ByUser {
				return reopenForbidden(fmt.Sprintf("Task #%d", id), "completed")
			}
			return nil
		}
		closed = true
		if actingBy(ctx) == ByAgent && t.ClosedBy != nil && *t.ClosedBy == ByUser {
			return reopenForbidden(fmt.Sprintf("Task #%d", id), "closed")
		}
		if _, err := tx.Tasks().Reopen(ctx, id); err != nil {
			return err
		}
		return tx.Acceptances().JournalEvent(ctx, id, "task_reopened", "Reopened by "+detailLabel(actingBy(ctx))+"; it was closed.", ActingUser(ctx), ActingMachine(ctx), WorkAttribution(ctx))
	})
	if err != nil || closed {
		return AcceptanceResult{}, err
	}
	return s.ChangeAcceptance(ctx, id, in, true)
}

func reopenForbidden(subject, outcome string) error {
	return &ForbiddenError{Code: "reopen_forbidden", Msg: fmt.Sprintf("%s was %s by a person; only a person can reopen it.", subject, outcome)}
}

// FinishRequest completes or closes a tree.
type FinishRequest struct {
	RequestID string `json:"requestId"`
	Reason    string `json:"reason"`
}

// FinishTree completes or closes tree id (ADR 0031): every member neither
// completed nor closed is closed with it. Refused while a member is
// launching, running or needs input; finishing a finished tree is a 409
// (reopen it first) unless it already has that outcome (a replay).
func (s *Store) FinishTree(ctx context.Context, id int64, status TreeStatus, in FinishRequest) (TreeDetail, error) {
	if status != TreeCompleted && status != TreeClosed {
		return TreeDetail{}, Invalid("status must be completed or closed")
	}
	reason, err := cleanReason(ctx, in.Reason)
	if err != nil && !(status == TreeCompleted && isReasonRequired(err)) {
		return TreeDetail{}, err
	}
	by := actingBy(ctx)
	ctx = WithWorkCause(ctx, Cause{Kind: "finish_request", RequestID: in.RequestID})
	err = s.e.Write(ctx, func(tx store.Tx) error {
		if err := guardWork(ctx, tx, WorkTree, id); err != nil {
			return err
		}
		tr := tx.Trees()
		if err := lockTreeWork(ctx, tx, []int64{id}, nil); err != nil {
			return err
		}
		if err := treeExists(ctx, tx, id); err != nil {
			return err
		}
		f, err := tr.Finished(ctx, id)
		if err != nil {
			return err
		}
		if f.Status == status {
			return nil
		}
		if f.Status != TreeOpen {
			return treeFinished(ctx, tx, id)
		}
		if err := noActiveTask(tr.ActiveMember(ctx, id)); err != nil {
			return err
		}
		if err := tr.Finish(ctx, id, status, by, reason); err != nil {
			return err
		}
		closed, err := tr.CloseMembers(ctx, id, by, reason)
		if err != nil {
			return err
		}
		ac := tx.Acceptances()
		for _, m := range closed {
			if err := ac.JournalEvent(ctx, m, "task_closed", "Closed with its tree by "+detailLabel(by), ActingUser(ctx), ActingMachine(ctx), WorkAttribution(ctx)); err != nil {
				return err
			}
		}
		text := fmt.Sprintf("open -> %s by %s", status, detailLabel(by))
		if reason != nil {
			text += ": " + *reason
		}
		if len(closed) > 0 {
			text += fmt.Sprintf("; %d closed with it", len(closed))
		}
		if err := tr.MarkRecordedWork(ctx, id, nil); err != nil {
			return err
		}
		return treeEvent(ctx, tx, id, "tree_status_changed", text)
	})
	if err != nil {
		return TreeDetail{}, err
	}
	return s.GetTree(ctx, id)
}

func isReasonRequired(err error) bool {
	var invalid *InvalidError
	return errors.As(err, &invalid) && invalid.Code == "reason_required"
}

// ReopenTree reopens a completed or closed tree and the members closed with
// it; members closed on their own stay closed. An agent cannot reopen a tree
// a person finished (403 reopen_forbidden). Reopening an open tree replays.
func (s *Store) ReopenTree(ctx context.Context, id int64) (TreeDetail, error) {
	err := s.e.Write(ctx, func(tx store.Tx) error {
		if err := guardWork(ctx, tx, WorkTree, id); err != nil {
			return err
		}
		tr := tx.Trees()
		if err := lockTreeWork(ctx, tx, []int64{id}, nil); err != nil {
			return err
		}
		if err := treeExists(ctx, tx, id); err != nil {
			return err
		}
		f, err := tr.Finished(ctx, id)
		if err != nil {
			return err
		}
		if f.Status == TreeOpen {
			return nil
		}
		by := actingBy(ctx)
		if by == ByAgent && f.By != nil && *f.By == ByUser {
			return reopenForbidden(fmt.Sprintf("Tree %d", id), string(f.Status))
		}
		if err := tr.Finish(ctx, id, TreeOpen, by, nil); err != nil {
			return err
		}
		reopened, err := tr.ReopenMembers(ctx, id)
		if err != nil {
			return err
		}
		ac := tx.Acceptances()
		for _, m := range reopened {
			if err := ac.JournalEvent(ctx, m, "task_reopened", "Reopened with its tree by "+detailLabel(by), ActingUser(ctx), ActingMachine(ctx), WorkAttribution(ctx)); err != nil {
				return err
			}
		}
		text := fmt.Sprintf("%s -> open by %s", f.Status, detailLabel(by))
		if len(reopened) > 0 {
			text += fmt.Sprintf("; %d reopened with it", len(reopened))
		}
		return treeEvent(ctx, tx, id, "tree_status_changed", text)
	})
	if err != nil {
		return TreeDetail{}, err
	}
	return s.GetTree(ctx, id)
}

// SetTreeArchived archives or unarchives tree id: a flag that hides it from
// default lists. Archiving needs no member launching, running or needing
// input.
func (s *Store) SetTreeArchived(ctx context.Context, id int64, archived bool) (TreeDetail, error) {
	err := s.e.Write(ctx, func(tx store.Tx) error {
		if err := guardWork(ctx, tx, WorkTree, id); err != nil {
			return err
		}
		if err := lockTreeWork(ctx, tx, []int64{id}, nil); err != nil {
			return err
		}
		if err := treeExists(ctx, tx, id); err != nil {
			return err
		}
		if archived {
			if err := noActiveTask(tx.Trees().ActiveMember(ctx, id)); err != nil {
				return err
			}
		}
		changed, err := tx.Trees().SetArchived(ctx, id, archived)
		if err != nil || !changed {
			return err
		}
		event := "tree_unarchived"
		if archived {
			event = "tree_archived"
		}
		return treeEvent(ctx, tx, id, event, "by "+detailLabel(actingBy(ctx)))
	})
	if err != nil {
		return TreeDetail{}, err
	}
	return s.GetTree(ctx, id)
}
