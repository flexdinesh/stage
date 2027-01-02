package contract

import (
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/execution"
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
	// Reporter: who the claimant said it is (nil: none given).
	Reporter *Reporter `json:"reporter"`
	// Sessions: the other sessions working the claim, oldest first
	// (attached, or a later claim or report from someone not yet listed).
	Sessions []ClaimSession `json:"sessions"`
}

// AgentNote is an agent run's latest note: its one-line preview and when
// it was written.
type AgentNote struct {
	Preview string    `json:"preview"`
	At      time.Time `json:"at"`
}

// Reporter is a free-form account of who works or reports agent-run work
// (ADR 0016 "Reporters, sessions and evidence"): a label, the harness's name
// and a link to its session, for harnesses Stage has no connection for.
// Stage verifies none of it. Empty fields are omitted.
type Reporter struct {
	Label   string `json:"label,omitempty"`
	Harness string `json:"harness,omitempty"`
	URL     string `json:"url,omitempty"`
}

// Empty: no field is set.
func (r Reporter) Empty() bool { return r == Reporter{} }

// String is the reporter on one line, `label (harness) url`, with only the
// parts it has (a harness alone is bare).
func (r Reporter) String() string {
	parts := []string{}
	if r.Label != "" {
		parts = append(parts, r.Label)
	}
	switch {
	case r.Harness != "" && r.Label != "":
		parts = append(parts, "("+r.Harness+")")
	case r.Harness != "":
		parts = append(parts, r.Harness)
	}
	if r.URL != "" {
		parts = append(parts, r.URL)
	}
	return strings.Join(parts, " ")
}

// ClaimSession is a session listed on an open claim besides its claimant.
type ClaimSession struct {
	Session      *SessionRef `json:"session"`
	SessionTitle *string     `json:"sessionTitle"`
	Reporter     *Reporter   `json:"reporter"`
	Actor        string      `json:"actor"`
	AttachedAt   time.Time   `json:"attachedAt"`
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

// QuestionGuidance accompanies ordinary questions in task briefs and agent instructions.
const QuestionGuidance = "Questions and replies can be recorded. Never ask for or share passwords, tokens or other private values in Stage prompts, questions, harness chat, journals, task notes or command arguments. " +
	"Only when context_show reports secretRequestsAvailable for your current launchAttempt, use secret_request with public metadata and a fresh UUID. Include the exact enabled command or propose it with secret_run once ready. The owner decides in Stage. Check secret_status for status. Stop on denial or uncertainty. " +
	"For a command that needs root or asks for a password, use exec_run, with root true for root (CLI: sudo -- COMMAND): the user approves it and types the password in Stage. " +
	"Use the harness's own protected request only if available and documented to deliver privately to the intended consumer, keeping plaintext out of the model, session, tool history, shell history and logs. " +
	"Otherwise ask the user to perform the step outside the transcript and resume with status only."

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

// SessionRef names a harness session: its connection and external id.
type SessionRef = execution.SessionRef

// NotificationEvent is what an inbox entry reports (docs/api.md
// "Notification rules"). Ids are stable on the wire and in storage.
type NotificationEvent string

// ReportInput is the report body for a task run by an agent.
type ReportInput struct {
	// State: done (on the wire "completed"), closed (ReportClosed), failed,
	// or needs_input (a question for the user).
	State    TaskState `json:"state"`
	Summary  string    `json:"summary"`
	Reason   string    `json:"reason"`
	Branch   *string   `json:"branch"`
	Worktree *string   `json:"worktree"`
	PRURL    *string   `json:"prUrl"`
	// Complete (done only, default true): also complete the task.
	Complete  *bool  `json:"complete"`
	RequestID string `json:"requestId"`
	// Question and Options (needs_input only): what the agent asks and the
	// answers it offers (free text is always accepted). omitempty keeps
	// the digest of done and failed reports unchanged.
	Question string   `json:"question,omitempty"`
	Options  []string `json:"options,omitempty"`
	// Reporter (any state), Commit and Links (done; ADR 0016 "Reporters,
	// sessions and evidence"): who reports, and more evidence for the
	// accepted result. Unverified. omitempty keeps older digests unchanged.
	Reporter *Reporter    `json:"reporter,omitempty"`
	Commit   *string      `json:"commit,omitempty"`
	Links    []ReportLink `json:"links,omitempty"`
	// PRState is PRURL's state (ADR 0039).
	PRState PullRequestState `json:"prState,omitempty"`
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
