package db

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Agent questions (ADR 0016 "Agent questions", docs/api.md "Agent-run
// tasks"): an agent working a claimed task asks the user through Stage (a
// report with state needs_input) and the user answers in Stage. One
// question pends per task; the claim stays open while it does.

type AgentQuestion = store.AgentQuestion

// Question bounds.
const (
	questionMaxOptions     = 10
	questionMaxOptionBytes = 200
)

func (in ReportInput) validateQuestion() error {
	if strings.TrimSpace(in.Question) == "" {
		return Invalid("question is required to report needs_input")
	}
	if !utf8.ValidString(in.Question) || len(in.Question) > reportMaxBytes {
		return Invalid("question must be UTF-8, at most 16 KiB")
	}
	if in.Summary != "" || in.Reason != "" || in.Branch != nil || in.Worktree != nil || in.PRURL != nil || in.Commit != nil || len(in.Links) > 0 || in.Complete != nil {
		return Invalid("a needs_input report takes only question, options, reporter and requestId")
	}
	if len(in.Options) > questionMaxOptions {
		return Invalid("at most %d options", questionMaxOptions)
	}
	seen := map[string]bool{}
	for _, o := range in.Options {
		label := strings.TrimSpace(o)
		if label == "" || label != o || !utf8.ValidString(o) || len(o) > questionMaxOptionBytes {
			return Invalid("each option must be nonblank UTF-8 without surrounding spaces, at most %d bytes", questionMaxOptionBytes)
		}
		if seen[o] {
			return Invalid("option %q is listed twice", o)
		}
		seen[o] = true
	}
	return nil
}

// askTx records t's question under claim: a task note, the pending
// question and the move to needs_input. The claim stays open.
func (s *Store) askTx(ctx context.Context, tx store.Tx, t Task, claim store.AgentClaim, in ReportInput, digest string, caller *SessionRef, actor string) (*AgentQuestion, *TransitionResult, error) {
	aq := tx.AgentQuestions()
	if pending, err := aq.Pending(ctx, t.ID); err == nil {
		return nil, nil, &ConflictError{Code: "question_pending", Msg: fmt.Sprintf("Question #%d on task #%d is still waiting for an answer. Wait for it (wait_task question %d, stage task wait %d --question %d).", pending.ID, t.ID, pending.ID, t.ID, pending.ID)}
	} else if !errors.Is(err, ErrNotFound) {
		return nil, nil, err
	}
	text := "Question: " + in.Question
	if len(in.Options) > 0 {
		text += "\nOptions:\n- " + strings.Join(in.Options, "\n- ")
	}
	note, err := appendNote(ctx, tx, JournalOwner{TaskID: &t.ID}, AppendNoteInput{Text: text, RequestID: "ask:" + in.RequestID, SourceSession: caller})
	if err != nil {
		return nil, nil, err
	}
	qid, err := aq.Insert(ctx, store.NewAgentQuestion{TaskID: t.ID, ClaimID: claim.ID, RequestID: in.RequestID, Digest: digest,
		Question: in.Question, Options: in.Options, AskedBy: actor, NoteID: note.ID})
	if err != nil {
		return nil, nil, err
	}
	if err := tx.AgentClaims().Touch(ctx, t.ID); err != nil {
		return nil, nil, err
	}
	detail := "asked by " + actorLabel(actor) + ": " + clip(in.Question, 200)
	var change *TransitionResult
	if t.State == StateNeedsInput {
		from := t.State
		err = addTaskEvent(ctx, tx, t.ID, &from, StateNeedsInput, detail)
	} else {
		var res TransitionResult
		res, err = s.transitionTx(ctx, tx, Transition{TaskID: t.ID, From: []TaskState{t.State}, To: StateNeedsInput, Detail: detail})
		if err == nil && !res.Changed {
			err = Conflict("task changed; retry the report")
		}
		change = &res
	}
	if err != nil {
		return nil, nil, err
	}
	q, err := aq.Get(ctx, t.ID, qid)
	if err != nil {
		return nil, nil, err
	}
	return &q, change, nil
}

func clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}

// AnswerResult is an answer's outcome.
type AnswerResult struct {
	Task   Task
	Change *TransitionResult
}

// AnswerQuestion records answer on task id's pending question qid and
// moves the task back to running. ErrNotFound: no such question, or it is
// no longer pending (answered, or withdrawn by a report or release). With
// expected (expectedStateRevision) the answer is guarded like a session
// answer: the task must still need input at that revision and the
// question be unanswered, else AlreadyAnsweredError.
func (s *Store) AnswerQuestion(ctx context.Context, id, qid int64, answer string, expected *int64) (AnswerResult, error) {
	var r AnswerResult
	if strings.TrimSpace(answer) == "" || !utf8.ValidString(answer) || len(answer) > reportMaxBytes {
		return r, Invalid("answer: nonblank UTF-8, at most 16 KiB")
	}
	caller := CallerRef(ctx)
	ctx = WithWorkCause(ctx, Cause{Kind: "agent_question", TaskID: id, Session: caller, RequestID: fmt.Sprintf("q%d", qid)})
	err := s.e.Write(ctx, func(tx store.Tx) error {
		// Write may rerun fn (Postgres retry): start each run from scratch.
		r = AnswerResult{}
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return err
		}
		t, err := tx.Tasks().Get(ctx, id)
		if err != nil {
			return err
		}
		gone := func() error {
			if expected != nil {
				return &AlreadyAnsweredError{State: t.State, StateRevision: t.StateRevision}
			}
			return fmt.Errorf("%w: question %d is no longer pending", ErrNotFound, qid)
		}
		q, err := tx.AgentQuestions().Get(ctx, id, qid)
		if errors.Is(err, ErrNotFound) {
			return fmt.Errorf("%w: question %d is no longer pending", ErrNotFound, qid)
		} else if err != nil {
			return err
		}
		if !q.Pending() {
			return gone()
		}
		if expected != nil && (t.State != StateNeedsInput || t.StateRevision != *expected) {
			return &AlreadyAnsweredError{State: t.State, StateRevision: t.StateRevision}
		}
		actor := claimActor(ctx)
		note, err := appendNote(ctx, tx, JournalOwner{TaskID: &id}, AppendNoteInput{Text: "Answer: " + answer, RequestID: fmt.Sprintf("answer:%d", qid), SourceSession: caller})
		if err != nil {
			return err
		}
		ok, err := tx.AgentQuestions().Answer(ctx, qid, answer, actor, note.ID)
		if err != nil {
			return err
		}
		if !ok {
			return gone()
		}
		if t.State != StateNeedsInput {
			return nil
		}
		res, err := s.transitionTx(ctx, tx, Transition{TaskID: id, From: []TaskState{StateNeedsInput}, To: StateRunning, Detail: "answered by " + actorLabel(actor)})
		if err != nil {
			return err
		}
		if res.Changed {
			r.Change = &res
		}
		return nil
	})
	if err != nil {
		return r, err
	}
	r.Task, err = s.GetTask(ctx, id)
	return r, err
}

// PendingQuestion is task id's pending question while it is agent-run
// (ErrNotFound: none).
func (s *Store) PendingQuestion(ctx context.Context, id int64) (AgentQuestion, error) {
	return read(ctx, s, func(tx store.Tx) (AgentQuestion, error) {
		if _, err := tx.AgentClaims().Open(ctx, id); err != nil {
			return AgentQuestion{}, err
		}
		return tx.AgentQuestions().Pending(ctx, id)
	})
}

// AgentInbox is Task detail JSON's agentInbox: what passed between the
// agent and the user under the task's agent claim (the one agentRun
// shows).
type AgentInbox struct {
	// Questions the agent asked, oldest first.
	Questions []AgentQuestion `json:"questions"`
	// Messages are notes a person added to the task since the claim
	// opened (question and answer notes excluded), oldest first; at most inboxMessages, the
	// newest.
	Messages []AgentMessage `json:"messages"`
	// Notes are the other notes since the claim opened: the agent's
	// progress, findings and reported outcome (question notes excluded),
	// oldest first; at most inboxMessages, the newest. The app's Agent view
	// lists them beside the questions and messages.
	Notes []AgentMessage `json:"notes"`
}

// AgentMessage is a note under the claim: a person's message, or the
// agent's own note (Category set when it has one).
type AgentMessage struct {
	ID        int64     `json:"id"`
	Text      string    `json:"text"`
	Category  string    `json:"category,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// inboxMessages caps an inbox's messages, and its notes.
const inboxMessages = 100

// personKinds are the attribution actor kinds of a person.
var personKinds = map[string]bool{"personal": true, "human": true}

// AgentInbox is task t's inbox (nil when t has no agent claim agentRun
// shows: none for its current attempt, or the latest was released).
func (s *Store) AgentInbox(ctx context.Context, t Task) (*AgentInbox, error) {
	if t.AgentRun == nil {
		return nil, nil
	}
	return read(ctx, s, func(tx store.Tx) (*AgentInbox, error) {
		claim, err := tx.AgentClaims().ForAttempt(ctx, t.ID, t.LaunchAttempt)
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
		if claim.EndReason != nil && *claim.EndReason == store.ClaimReleased {
			return nil, nil
		}
		questions, err := tx.AgentQuestions().ForClaim(ctx, claim.ID)
		if err != nil {
			return nil, err
		}
		// The question and answer notes are not messages.
		answers := map[int64]bool{}
		for _, q := range questions {
			for _, id := range []*int64{q.NoteID, q.AnswerNoteID} {
				if id != nil {
					answers[*id] = true
				}
			}
		}
		inbox := &AgentInbox{Questions: questions, Messages: []AgentMessage{}, Notes: []AgentMessage{}}
		owner := JournalOwner{TaskID: &t.ID}
		before := int64(0)
	page:
		for len(inbox.Messages) < inboxMessages || len(inbox.Notes) < inboxMessages {
			entries, err := tx.Journal().Read(ctx, owner, store.JournalQuery{Kind: "notes"}, before, inboxMessages)
			if err != nil {
				return nil, err
			}
			for _, e := range entries {
				if e.CreatedAt.Before(claim.ClaimedAt) {
					break page
				}
				before = e.ID
				if answers[e.ID] {
					continue
				}
				list := &inbox.Notes
				if personKinds[e.Actor.Kind] {
					list = &inbox.Messages
				}
				if len(*list) < inboxMessages {
					*list = append(*list, AgentMessage{ID: e.ID, Text: e.Text, Category: e.Category, CreatedAt: e.CreatedAt})
				}
			}
			if len(entries) < inboxMessages {
				break
			}
		}
		slices.Reverse(inbox.Messages)
		slices.Reverse(inbox.Notes)
		return inbox, nil
	})
}
