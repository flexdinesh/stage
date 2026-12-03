package store

import (
	"context"
	"time"
)

// Agent questions (ADR 0016 "Agent questions"): an agent working a claimed
// task asks the user through Stage; the user answers in Stage.

// Question close reasons (agent_questions.close_reason): the claim it was
// asked under ended by a report or a release while it was pending.
const (
	QuestionReported = "reported"
	QuestionReleased = "released"
)

// AgentQuestion is an agent_questions row, and Task detail JSON's
// agentInbox.questions entry.
type AgentQuestion struct {
	ID        int64     `json:"id"`
	RequestID string    `json:"requestId"`
	Question  string    `json:"question"`
	Options   []string  `json:"options"`
	AskedAt   time.Time `json:"askedAt"`
	// AskedBy: agent, or user (a person reporting needs input).
	AskedBy    string     `json:"askedBy"`
	Answer     *string    `json:"answer"`
	AnsweredAt *time.Time `json:"answeredAt"`
	AnsweredBy *string    `json:"answeredBy"`
	ClosedAt   *time.Time `json:"closedAt"`
	// CloseReason: reported or released (nil while open or answered).
	CloseReason *string `json:"closeReason"`

	TaskID       int64  `json:"-"`
	ClaimID      int64  `json:"-"`
	Digest       string `json:"-"`
	NoteID       *int64 `json:"-"`
	AnswerNoteID *int64 `json:"-"`
}

// Pending: neither answered nor closed.
func (q AgentQuestion) Pending() bool { return q.AnsweredAt == nil && q.ClosedAt == nil }

// NewAgentQuestion is an agent_questions insert.
type NewAgentQuestion struct {
	TaskID    int64
	ClaimID   int64
	RequestID string
	Digest    string
	Question  string
	Options   []string
	AskedBy   string
	NoteID    int64
}

// AgentQuestions stores agent questions and their answers.
type AgentQuestions interface {
	// Pending is the task's pending question (ErrNotFound: none).
	Pending(ctx context.Context, taskID int64) (AgentQuestion, error)
	// ByRequest is the task's question asked with requestID (ErrNotFound).
	ByRequest(ctx context.Context, taskID int64, requestID string) (AgentQuestion, error)
	// Get is the task's question id (ErrNotFound).
	Get(ctx context.Context, taskID, id int64) (AgentQuestion, error)
	Insert(ctx context.Context, q NewAgentQuestion) (int64, error)
	// Answer records the answer on question id while it is pending; false
	// when it was already answered or closed.
	Answer(ctx context.Context, id int64, answer, actor string, noteID int64) (bool, error)
	// Close closes the task's pending question with reason (none: no-op).
	Close(ctx context.Context, taskID int64, reason string) error
	// ForClaim lists the claim's questions, oldest first.
	ForClaim(ctx context.Context, claimID int64) ([]AgentQuestion, error)
}
