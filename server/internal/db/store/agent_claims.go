package store

import (
	"context"
	"time"
)

// Agent-run tasks and trees (ADR 0016): an agent claims a task (or a whole
// tree) and reports its outcome; Stage launches and observes nothing for it.

// Agent claim end reasons (agent_claims.end_reason).
const (
	ClaimReported = "reported"
	ClaimReleased = "released"
)

// Claim actors (agent_claims.actor): an agent, or a person reporting work
// finished elsewhere.
const (
	ClaimByAgent = "agent"
	ClaimByUser  = "user"
)

// AgentRun is Task JSON's agentRun: the task's agent claim for its current
// launch attempt, open or closed by a report (nil: none, or released).
type AgentRun struct {
	// Active: the claim is open (the task is agent-run now).
	Active       bool        `json:"active"`
	Actor        string      `json:"actor"`
	ClaimedAt    time.Time   `json:"claimedAt"`
	ReportedAt   time.Time   `json:"reportedAt"`
	EndedAt      *time.Time  `json:"endedAt"`
	EndReason    *string     `json:"endReason"`
	Session      *SessionRef `json:"session"`
	SessionTitle *string     `json:"sessionTitle"`
	// ViaTree: claimed while the task's tree was agent-claimed.
	ViaTree bool `json:"viaTree"`
	// TookOver: claimed from a Stage-launched session, which Stage no
	// longer follows for this attempt.
	TookOver bool `json:"tookOver"`
}

// TreeAgentRun is Tree JSON's agentRun: the tree's open claim (nil: none).
// While it is open Stage launches no member on its own.
type TreeAgentRun struct {
	Actor        string      `json:"actor"`
	ClaimedAt    time.Time   `json:"claimedAt"`
	Session      *SessionRef `json:"session"`
	SessionTitle *string     `json:"sessionTitle"`
}

// AgentClaim is an agent_claims row.
type AgentClaim struct {
	ID              int64
	TaskID          int64
	LaunchAttempt   int
	SessionID       *int64
	Actor           string
	ViaTree         bool
	TookOver        bool
	Ended           bool
	EndReason       *string
	ReportRequestID *string
	ReportDigest    *string
}

// NewAgentClaim is an agent_claims insert.
type NewAgentClaim struct {
	TaskID        int64
	LaunchAttempt int
	SessionID     *int64
	Actor         string
	ViaTree       bool
	TookOver      bool
}

// AgentClaims stores task and tree claims.
type AgentClaims interface {
	// Open is the task's open claim (ErrNotFound: none).
	Open(ctx context.Context, taskID int64) (AgentClaim, error)
	// OpenBySession is the task of the newest open claim that names the
	// session (ErrNotFound: none).
	OpenBySession(ctx context.Context, ref SessionRef) (int64, error)
	// ForAttempt is the task's latest claim for launch attempt (ErrNotFound:
	// none).
	ForAttempt(ctx context.Context, taskID int64, attempt int) (AgentClaim, error)
	// ByReport is the task's claim ended by the report requestID
	// (ErrNotFound: none).
	ByReport(ctx context.Context, taskID int64, requestID string) (AgentClaim, error)
	Insert(ctx context.Context, c NewAgentClaim) (int64, error)
	// Touch sets the open claim's reported_at to now (no open claim: no-op).
	Touch(ctx context.Context, taskID int64) error
	// End closes claim id with reason; a report records its request.
	End(ctx context.Context, id int64, reason string, requestID, digest *string) error
	// TreeOpen reports whether the tree has an open claim.
	TreeOpen(ctx context.Context, treeID int64) (bool, error)
	InsertTree(ctx context.Context, treeID int64, sessionID *int64, actor string) error
	// EndTree releases the tree's open claim; false when it had none.
	EndTree(ctx context.Context, treeID int64) (bool, error)
	// ForTrees maps each tree with an open claim to it.
	ForTrees(ctx context.Context, treeIDs []int64) (map[int64]TreeAgentRun, error)
}
