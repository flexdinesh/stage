package store

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/contract"
)

type (
	AcceptedEvidence = contract.AcceptedEvidence
	ReportLink       = contract.ReportLink
	Acceptance       = contract.Acceptance
)

type AcceptanceImpact struct {
	TaskID  int64  `json:"taskId"`
	Title   string `json:"title"`
	Claimed bool   `json:"claimed"`
	RunBy   RunBy  `json:"runBy"`
}
type AcceptanceResult = contract.AcceptanceResult

// ClaimState is what a launch claim checks.
type ClaimState struct {
	Accepted *int64
	TreeID   *int64
	RunBy    RunBy // effective
}

// Acceptances is the task completion repository.
type Acceptances interface {
	// List is a task's acceptances, newest first.
	List(ctx context.Context, taskID int64) ([]Acceptance, error)
	// LaunchInputs are the acceptances the attempt read, by source task.
	LaunchInputs(ctx context.Context, taskID int64, attempt int) ([]Acceptance, error)
	// ReleaseCause returns the latest current acceptance among the task's needs.
	ReleaseCause(ctx context.Context, taskID int64) (Acceptance, error)
	// JournalThrough is the newest journal entry id of the task or tree.
	JournalThrough(ctx context.Context, taskID int64, treeID *int64) (int64, error)
	// Dependents are the tasks needing taskID, by id.
	Dependents(ctx context.Context, taskID int64) ([]AcceptanceImpact, error)
	// Request is a recorded request's input and result (ErrNotFound).
	Request(ctx context.Context, taskID int64, requestID string) (string, AcceptanceResult, error)
	SaveRequest(ctx context.Context, taskID int64, requestID, input string, result AcceptanceResult) error
	Current(ctx context.Context, taskID int64) (*int64, error)
	// MarkReopened suppresses inference for the task's observed execution.
	MarkReopened(ctx context.Context, taskID int64) error
	// Insert records an acceptance; sourceSessionID is the task's session.
	Insert(ctx context.Context, taskID int64, provenance string, evidence AcceptedEvidence, note string, sourceSessionID *int64, attribution Attribution) (int64, error)
	// SetCurrent sets the task's current acceptance (nil clears) at
	// revision and marks it and its tree as having recorded work.
	SetCurrent(ctx context.Context, taskID, revision int64, acceptanceID *int64) error
	// JournalEvent journals a task event in the task's tree too.
	JournalEvent(ctx context.Context, taskID int64, event, detail string, createdBy int64, sourceMachine *int64, attribution Attribution) error
	// ResetDependentsReady clears ready_at on the task's backlog dependents.
	ResetDependentsReady(ctx context.Context, taskID int64) error
	// InferenceEligible: a done, uncompleted task of ref on an auto-complete
	// connection, whose effective review is optional (ADR 0026), with no
	// inference for executionID (ErrNotFound: no such task session).
	InferenceEligible(ctx context.Context, taskID int64, ref SessionRef, executionID string) (bool, error)
	RecordInference(ctx context.Context, taskID int64, executionID, signal string, acceptanceID int64) error
	ClaimState(ctx context.Context, taskID int64, attempt int) (ClaimState, error)
	// UnacceptedNeeds are the task's needs without an acceptance, by id.
	UnacceptedNeeds(ctx context.Context, taskID int64) ([]int64, error)
	// Released: a backlog task whose needs are all accepted (releasedSQL).
	Released(ctx context.Context, taskID int64) (bool, error)
}
