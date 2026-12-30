package store

import (
	"context"
	"time"

	"github.com/flexdinesh/stage/server/internal/contract"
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

type (
	AgentRun  = contract.AgentRun
	AgentNote = contract.AgentNote
)

// FlattenLastNote turns the stored note text into its one-line preview;
// a note with no previewable text reads as none.
func FlattenLastNote(r *AgentRun) {
	if r == nil || r.LastNote == nil {
		return
	}
	r.LastNote.Preview = PreviewText(r.LastNote.Preview)
	if r.LastNote.Preview == "" {
		r.LastNote = nil
	}
}

type (
	Reporter     = contract.Reporter
	ClaimSession = contract.ClaimSession
)

// AgentClaim is an agent_claims row.
type AgentClaim struct {
	ID            int64
	TaskID        int64
	LaunchAttempt int
	SessionID     *int64
	Actor         string
	ViaTree       bool
	TookOver      bool
	Exclusive     bool
	// Reporter: the claimant's reporter (zero: none).
	Reporter        Reporter
	Ended           bool
	EndReason       *string
	ReportRequestID *string
	ReportDigest    *string
	ClaimedAt       time.Time
	// AccountUserID and TeamID are the verified account and team behind a
	// Teams v1 claim (#902), set together; nil for legacy servers and
	// machine agents.
	AccountUserID *int64
	TeamID        *int64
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
	// Reporter: the claimant's reporter (zero: none).
	Reporter Reporter
	// AccountUserID and TeamID bind a Teams v1 claim to its verified
	// account and team (#902); both nil or both set.
	AccountUserID *int64
	TeamID        *int64
}

// NewClaimSession lists a session on open claim ClaimID: by SessionID when
// set (a repeat replaces a nonempty reporter), else by the exact reporter.
type NewClaimSession struct {
	ClaimID   int64
	SessionID *int64
	Reporter  Reporter
	Actor     string
}

// AgentClaims stores task claims.
type AgentClaims interface {
	// Open is the task's open claim (ErrNotFound: none).
	Open(ctx context.Context, taskID int64) (AgentClaim, error)
	// OpenBySession is the task of the newest open claim that names the
	// session as its claimant or lists it (ErrNotFound: none).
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
	// SetReporter replaces open claim id's reporter.
	SetReporter(ctx context.Context, id int64, r Reporter) error
	// AttachSession lists a session on a claim (NewClaimSession).
	AttachSession(ctx context.Context, s NewClaimSession) error
	// SessionReporter is the reporter listed for the session on claim id
	// (ErrNotFound: not listed).
	SessionReporter(ctx context.Context, claimID, sessionID int64) (Reporter, error)
	// SetExclusive makes open claim id exclusive.
	SetExclusive(ctx context.Context, id int64) error
	// Touch sets the open claim's reported_at to now (no open claim: no-op).
	Touch(ctx context.Context, taskID int64) error
	// End closes claim id with reason; a report records its request.
	End(ctx context.Context, id int64, reason string, requestID, digest *string) error
}
