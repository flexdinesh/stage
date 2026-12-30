package store

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/contract"
)

// Agent questions (ADR 0016 "Agent questions"): an agent working a claimed
// task asks the user through Stage; the user answers in Stage.

// Question close reasons (agent_questions.close_reason): the claim it was
// asked under ended by a report or a release while it was pending.
const (
	QuestionReported = "reported"
	QuestionReleased = "released"
)

type AgentQuestion = contract.AgentQuestion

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
