package store

import (
	"context"
	"time"
)

// Agent-run tasks (ADR 0016): an agent claims a task and reports its
// outcome; Stage launches and observes nothing for it.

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
	// ViaTree: claimed while the task's tree was run by agent (ADR 0023).
	ViaTree bool `json:"viaTree"`
	// TookOver: claimed from a Stage-launched session, which Stage no
	// longer follows for this attempt.
	TookOver bool `json:"tookOver"`
	// Exclusive: the claim holds the task for its session; another
	// session's claim is refused (ADR 0025).
	Exclusive bool `json:"exclusive"`
	// StaleAt: when an open claim with no further note or report reads
	// stale (ReportedAt + the configured stale time; nil when ended).
	// Stale: StaleAt has passed. Both are derived when the task is read
	// (MarkStale), never stored: Stage never releases a claim on its own.
	StaleAt *time.Time `json:"staleAt"`
	Stale   bool       `json:"stale"`
	// LastNote: the newest task note since the claim opened, from anyone,
	// as one plain line (PreviewText); nil before the first note.
	LastNote *AgentNote `json:"lastNote"`
}

// AgentNote is an agent run's latest note: its one-line preview and when
// it was written.
type AgentNote struct {
	Preview string    `json:"preview"`
	At      time.Time `json:"at"`
}

// FlattenLastNote turns the stored note text into its one-line preview;
// a note with no previewable text reads as none.
func (r *AgentRun) FlattenLastNote() {
	if r == nil || r.LastNote == nil {
		return
	}
	r.LastNote.Preview = PreviewText(r.LastNote.Preview)
	if r.LastNote.Preview == "" {
		r.LastNote = nil
	}
}

// MarkStale derives StaleAt and Stale for an open claim that has gone
// after with no note or report (ADR 0025).
func (r *AgentRun) MarkStale(after time.Duration, now time.Time) {
	if r == nil {
		return
	}
	r.StaleAt, r.Stale = nil, false
	if !r.Active || after <= 0 {
		return
	}
	at := r.ReportedAt.Add(after)
	r.StaleAt, r.Stale = &at, !now.Before(at)
}

// MarkClaimStale marks t's open claim stale (AgentRun.MarkStale) unless t
// waits on the user's answer to the agent's question (needs input): a
// pending question is not a quiet agent (ADR 0025).
func (t *Task) MarkClaimStale(after time.Duration, now time.Time) {
	if t.State == StateNeedsInput {
		after = 0
	}
	t.AgentRun.MarkStale(after, now)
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
	Exclusive       bool
	Ended           bool
	EndReason       *string
	ReportRequestID *string
	ReportDigest    *string
	ClaimedAt       time.Time
}

// NewAgentClaim is an agent_claims insert.
type NewAgentClaim struct {
	TaskID        int64
	LaunchAttempt int
	SessionID     *int64
	Actor         string
	ViaTree       bool
	TookOver      bool
	// SelfReport: a report from the task's own current session, which
	// keeps that session followed (never the task's agentRun).
	SelfReport bool
	// ExecutionID: a self-report's session execution when it reported
	// (nil: unknown); observations of it change nothing.
	ExecutionID *string
	Exclusive   bool
}

// AgentClaims stores task claims.
type AgentClaims interface {
	// Open is the task's open claim (ErrNotFound: none).
	Open(ctx context.Context, taskID int64) (AgentClaim, error)
	// OpenBySession is the task of the newest open claim that names the
	// session (ErrNotFound: none).
	OpenBySession(ctx context.Context, ref SessionRef) (int64, error)
	// ForAttempt is the task's latest claim for launch attempt (ErrNotFound:
	// none).
	ForAttempt(ctx context.Context, taskID int64, attempt int) (AgentClaim, error)
	// SelfReportExecution is the execution of the latest self-report on
	// the task's launch attempt (nil: none, or its execution was unknown).
	SelfReportExecution(ctx context.Context, taskID int64, attempt int) (*string, error)
	// ByReport is the task's claim ended by the report requestID
	// (ErrNotFound: none).
	ByReport(ctx context.Context, taskID int64, requestID string) (AgentClaim, error)
	Insert(ctx context.Context, c NewAgentClaim) (int64, error)
	// SetExclusive makes open claim id exclusive.
	SetExclusive(ctx context.Context, id int64) error
	// Touch sets the open claim's reported_at to now (no open claim: no-op).
	Touch(ctx context.Context, taskID int64) error
	// End closes claim id with reason; a report records its request.
	End(ctx context.Context, id int64, reason string, requestID, digest *string) error
}
