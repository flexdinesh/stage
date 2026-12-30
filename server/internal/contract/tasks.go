package contract

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/execution"
)

// TaskState values (docs/api.md TaskState).
type TaskState string

const (
	StateBacklog     TaskState = "backlog"
	StateLaunching   TaskState = "launching"
	StateRunning     TaskState = "running"
	StateNeedsInput  TaskState = "needs_input"
	StateDone        TaskState = "done"
	StateFailed      TaskState = "failed"
	StateInterrupted TaskState = "interrupted"
	StateCancelled   TaskState = "cancelled"
)

var TaskStates = []TaskState{
	StateBacklog, StateLaunching, StateRunning, StateNeedsInput, StateDone,
	StateFailed, StateInterrupted, StateCancelled,
}

func (s TaskState) Valid() bool { return slices.Contains(TaskStates, s) }

// Finished: entering one of these sets finishedAt (first entry per attempt).
func (s TaskState) Finished() bool {
	switch s {
	case StateDone, StateFailed, StateInterrupted, StateCancelled:
		return true
	}
	return false
}

// Active: a session is working or about to start; delete/edit restricted.
func (s TaskState) Active() bool {
	switch s {
	case StateLaunching, StateRunning, StateNeedsInput:
		return true
	}
	return false
}

// RunBy is who runs a tree or task (ADR 0023): stage (Stage launches a
// member once its needs are completed; roots wait for a start) or agent
// (Stage launches nothing on its own; a member whose needs are completed
// reads ready and an agent pulls it through claim and report).
type RunBy string

const (
	RunByStage RunBy = "stage"
	RunByAgent RunBy = "agent"
)

// RunByValues are the valid run-by values.
var RunByValues = []string{string(RunByStage), string(RunByAgent)}

func (m RunBy) Valid() bool { return slices.Contains(RunByValues, string(m)) }

// Review is a tree's or task's review policy (ADR 0026): optional (an
// agent's done report, or an inferred completion, completes the task) or
// required (it stops at done for a person to complete).
type Review string

const (
	ReviewOptional Review = "optional"
	ReviewRequired Review = "required"
)

// Reviews are the valid review policies.
var Reviews = []string{string(ReviewOptional), string(ReviewRequired)}

func (r Review) Valid() bool { return slices.Contains(Reviews, string(r)) }

// TreeStatus is a tree's outcome (ADR 0031): open, completed or closed. A
// finished (completed or closed) tree releases nothing and refuses changes
// to it and its members; its members leave the Dashboard. Archive is a
// separate flag.
type TreeStatus string

const (
	TreeOpen      TreeStatus = "open"
	TreeCompleted TreeStatus = "completed"
	TreeClosed    TreeStatus = "closed"
)

// TreeStatuses are the valid tree statuses.
var TreeStatuses = []string{string(TreeOpen), string(TreeCompleted), string(TreeClosed)}

// By is who finished a task or tree (ADR 0031): a person, an agent, or
// Stage itself (an inferred completion, a migration).
type By string

const (
	ByUser   By = "user"
	ByAgent  By = "agent"
	BySystem By = "system"
)

func (s TreeStatus) Valid() bool { return slices.Contains(TreeStatuses, string(s)) }

// Readiness of a backlog tree member: blocked (a need is not accepted) or
// ready (every need accepted, and run by agent, no needs or no harness);
// a standalone backlog task run by agent reads ready (ADR 0025).
type Readiness string

const (
	ReadinessBlocked Readiness = "blocked"
	ReadinessReady   Readiness = "ready"
)

// TaskStatus is a task's one status (ADR 0030, ADR 0031; paused since ADR
// 0042).
type TaskStatus string

const (
	StatusBacklog    TaskStatus = "backlog"
	StatusRunning    TaskStatus = "running"
	StatusNeedsInput TaskStatus = "needs_input"
	StatusToReview   TaskStatus = "to_review"
	StatusFailed     TaskStatus = "failed"
	StatusPaused     TaskStatus = "paused"
	StatusCompleted  TaskStatus = "completed"
	StatusClosed     TaskStatus = "closed"
)

// PauseWhen is when a task's pause takes effect: after the agent's current
// turn, or now (the turn is interrupted).
type PauseWhen string

const (
	PauseTurn PauseWhen = "turn"
	PauseNow  PauseWhen = "now"
)

// TaskPause is a task's pause (ADR 0042). PausedAt is nil until the run
// stopped for it.
type TaskPause struct {
	When        PauseWhen  `json:"when"`
	By          By         `json:"by"`
	RequestedAt time.Time  `json:"requestedAt"`
	PausedAt    *time.Time `json:"pausedAt"`
	// WithTree: its tree's pause asked for it; resuming the tree resumes it.
	WithTree bool `json:"withTree"`
}

// Paused reports whether the pause is in effect.
func (p *TaskPause) Paused() bool { return p != nil && p.PausedAt != nil }

// Pending reports whether the pause still waits for the run to stop.
func (p *TaskPause) Pending() bool { return p != nil && p.PausedAt == nil }

// SessionActivity is a completed task's session working on after completion
// (ADR 0030).
type SessionActivity string

const (
	SessionActive     SessionActivity = "active"
	SessionNeedsInput SessionActivity = "needs_input"
)

// Connection is the task's harness connection id, 0 when it names none.
func (t Task) Connection() int64 {
	if t.ConnectionID == nil {
		return 0
	}
	return *t.ConnectionID
}

// HarnessKind is the task's harness kind, "" without a connection.
func (t Task) HarnessKind() string {
	if t.Harness == nil {
		return ""
	}
	return *t.Harness
}

type Task struct {
	ExecutionConfig *execution.Config `json:"executionConfig"`
	Launch          *Attempt          `json:"launch,omitempty"`
	// ConnectionID: nil while the task names no harness connection
	// (backlog any agent can claim; ADR 0019).
	ConnectionID *int64         `json:"connectionId"`
	BindingID    *int64         `json:"bindingId"`
	WorkspaceID  string         `json:"workspaceId,omitempty"`
	WorkspacePin *WorkspacePin  `json:"-"`
	Workspace    *TaskWorkspace `json:"workspace"`
	// AutoMachine: Stage picks the machine when the task starts (ADR 0040).
	// Until then connectionId and workspaceId are where it was planned; after,
	// where it runs.
	AutoMachine bool `json:"autoMachine"`
	// AgentRun: the task's agent claim for its current attempt (nil: none;
	// ADR 0016).
	AgentRun *AgentRun `json:"agentRun"`
	// Harness of the connection (nil without one); ConnectionActive is
	// false once its instance was replaced or without a connection
	// (ConnectionLabel names that instance).
	Harness          *string `json:"harness"`
	ConnectionActive bool    `json:"connectionActive"`
	ConnectionLabel  string  `json:"connectionLabel"`
	// StartEligibility: whether the request's caller may start the task at
	// its destination, from current grants (Teams v1 requests only, #898;
	// nil on legacy servers). Readiness (state, needs, health) is separate.
	StartEligibility *StartEligibility `json:"startEligibility,omitempty"`
	// Automation: the task's automatic start under its stored authorizer
	// (Teams v1 requests only, #899), for a backlog task Stage would launch
	// on its own (a dependent in a tree run by Stage, or a cron spawn not
	// launched yet); nil otherwise.
	Automation *AutomationView `json:"automation,omitempty"`
	// LaunchBlock: why Stage could not start the task on its own, while it
	// still would (nil: not blocked). It never blocks a manual start.
	LaunchBlock             *LaunchBlock `json:"launchBlock"`
	SessionIdentityID       *int64       `json:"-"`
	OriginSessionIdentityID *int64       `json:"-"`
	Session                 *SessionRef  `json:"session"`
	OriginSession           *SessionRef  `json:"originSession"`
	AcceptanceID            *int64       `json:"acceptanceId"`
	AcceptanceRevision      int64        `json:"acceptanceRevision"`
	CompletedAt             *time.Time   `json:"completedAt"`
	CompletionProvenance    *string      `json:"completionProvenance"`
	// CompletedBy: who completed it, while completed (ADR 0031).
	CompletedBy *By `json:"completedBy"`
	// ClosedAt: when the task was closed (nil: not closed; ADR 0031). Closed
	// is not an acceptance: a closed need never releases its dependents.
	ClosedAt       *time.Time `json:"closedAt"`
	ClosedBy       *By        `json:"closedBy"`
	CloseReason    *string    `json:"closeReason"`
	ClosedWithTree bool       `json:"closedWithTree"`
	// ClosedNeeds: the task's needs that are closed, by id.
	ClosedNeeds  []int64   `json:"closedNeeds"`
	ID           int64     `json:"id"`
	ProjectID    int64     `json:"projectId"`
	ProjectTitle string    `json:"projectTitle"`
	Title        string    `json:"title"`
	Prompt       string    `json:"prompt"`
	State        TaskState `json:"state"`
	// Status is the task's one status (ADR 0030, ADR 0031): closed, completed,
	// paused, to_review, running, needs_input, failed or backlog. Derived on
	// read.
	Status TaskStatus `json:"status"`
	// Pause is the task's pause, requested or in effect (nil: none, ADR 0042).
	Pause *TaskPause `json:"pause"`
	// SessionActivity: on a completed task, its session's follow-up turn
	// (active | needs_input) as last observed; nil otherwise. Not a task
	// state: completion is terminal. Derived on read.
	SessionActivity *SessionActivity `json:"sessionActivity"`
	// SessionState: the current session's last observed state (derivation
	// input).
	SessionState *string `json:"-"`
	// StateRevision counts real state transitions; AnsweredRevision is
	// the revision last answered through Stage (nil: never). ADR 0018.
	StateRevision    int64  `json:"stateRevision"`
	AnsweredRevision *int64 `json:"-"`
	// ExternalSessionID is the session's external id (nil without a session).
	ExternalSessionID *string `json:"externalSessionId"`
	TreeID            *int64  `json:"treeId"` // the task's tree (docs/api.md "Trees")
	TreeTitle         *string `json:"treeTitle"`
	// RunBy is who runs the task: its tree's for a member, else its own.
	RunBy RunBy `json:"runBy"`
	// Review is the task's own review policy (nil = inherit the tree's);
	// EffectiveReview applies the tree's (optional outside a tree).
	Review          *Review `json:"review"`
	EffectiveReview Review  `json:"effectiveReview"`
	// Readiness: blocked | ready for a backlog tree member, ready for a
	// standalone backlog task run by agent, else nil.
	Readiness          *Readiness `json:"readiness"`
	Needs              []int64    `json:"needs"`      // tasks this one needs (same tree), by id
	Dependents         []int64    `json:"dependents"` // tasks that need this one, by id
	ReadyAt            *time.Time `json:"readyAt"`    // a manual task's needs all accepted (ready notification episode)
	ScheduleID         *int64     `json:"scheduleId"` // recurring schedule that spawned the task
	ScheduleTitle      *string    `json:"scheduleTitle"`
	OriginSessionTitle *string    `json:"originSessionTitle"` // the origin session's mirrored title (null when not mirrored)
	LaunchAttempt      int        `json:"launchAttempt"`
	LastError          *string    `json:"lastError"`
	LaunchedAt         *time.Time `json:"launchedAt"`
	FinishedAt         *time.Time `json:"finishedAt"`
	RunStartedAt       *time.Time `json:"runStartedAt"` // session's elapsed run span
	RunEndedAt         *time.Time `json:"runEndedAt"`
	LastWordPreview    *string    `json:"lastWordPreview"` // session's latest assistant reply, plain one-line preview
	LastWordAt         *time.Time `json:"lastWordAt"`
	CreatedAt          time.Time  `json:"createdAt"`
	// CreatedBy: the user who created the task (a schedule's creator for a
	// task it spawned).
	CreatedBy int64 `json:"createdBy"`
	// SourceMachineID: the machine whose agent gateway forwarded the create
	// or claim (nil: not through a gateway, or spawned by a schedule).
	SourceMachineID *int64    `json:"sourceMachineId"`
	UpdatedAt       time.Time `json:"updatedAt"`
	// StateSince: when the task entered its current state (latest task event
	// into it; nil without one).
	StateSince  *time.Time   `json:"stateSince"`
	Attachments []Attachment `json:"attachments"` // images, upload order
	// ArchivedAt: when the task was archived (nil = not archived; docs/api.md
	// "Done, archive and delete").
	ArchivedAt *time.Time `json:"archivedAt"`
	// RunDiscardedAt: when a person discarded the task's last run and moved
	// it back to backlog (ADR 0029). While set the task is held: Stage
	// launches none of it on its own and it never reads ready; leaving
	// backlog clears it.
	RunDiscardedAt *time.Time `json:"runDiscardedAt"`
	// TreeStatus: its tree's status (nil outside a tree).
	TreeStatus *TreeStatus `json:"treeStatus"`
	// TreePaused: its tree is paused, so it does not start (ADR 0042).
	TreePaused bool `json:"treePaused"`
	// Deletable: no notes or execution history; otherwise archive only.
	Deletable        bool       `json:"deletable"`
	SessionUpdatedAt *time.Time `json:"-"` // mirrored session's updatedAt (tree activity)
	WorkScopeFields
}

type TaskEvent struct {
	Attribution
	ID        int64      `json:"id"`
	TaskID    int64      `json:"taskId"`
	FromState *TaskState `json:"fromState"`
	ToState   TaskState  `json:"toState"`
	Detail    string     `json:"detail"`
	At        time.Time  `json:"at"`
}

type Attempt struct {
	Attribution
	TaskID     int64                `json:"taskId"`
	Number     int                  `json:"attempt"`
	Intent     *execution.Intent    `json:"-"`
	Checkpoint execution.Checkpoint `json:"-"`
	Phase      string               `json:"phase"`
	Revision   int64                `json:"revision"`
	Error      string               `json:"reason"`
	RetryAt    *time.Time           `json:"retryAt"`
	RetryCount int                  `json:"retryCount"`
	// Session is what the harness returned for this unconfirmed attempt when
	// Stage could not record it yet; nil when none was seen.
	Session *ObservedSession `json:"session"`
	// Identity is the verified start authorization pinned at claim on a
	// Teams v1 server (#898); nil for legacy and personal attempts. Never
	// serialized: live session access is the initiator's (#900).
	Identity *AttemptIdentity `json:"-"`
	// Stop is the attempt's stop request and run handle (#900). Never
	// serialized as is: the API projects it.
	Stop AttemptStop `json:"-"`
}

// LiveIdentity is the verified account whose live session this attempt is
// (#900): the pinned initiator, which for an unattended launch is its
// stored authorizer (kind InitiatorAutomation, #899); nil when the attempt
// carries no trustworthy attribution (legacy, personal or unverified rows).
func (a Attempt) LiveIdentity() *AttemptIdentity {
	return a.Identity
}

// AttemptStop is an attempt's stop request (#900). Disposition is "" when
// none was recorded; State is set only for a stop disposition.
type AttemptStop struct {
	Handle      string
	Disposition string
	RequestedBy *int64
	RequestedAt *time.Time
	State       string
	ErrorCode   string
	UpdatedAt   *time.Time
}

// StartEligibility is a caller's start authorization for one task.
type StartEligibility struct {
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason,omitempty"`
}

// AutomationView is a task's or schedule's automatic start as a client sees
// it (#899). State is AutomationActive or AutomationPaused; Reason (paused
// only) is AutomationConfirmationRequired, AutomationAccessLost or
// AutomationAuthorizationRequired. Revision is the current instruction
// revision, the expectedRevision a resume confirms. CanResume: the caller
// may confirm it now (it is paused and the caller can start it).
type AutomationView struct {
	State            string `json:"state"`
	Reason           string `json:"reason,omitempty"`
	Revision         int64  `json:"revision"`
	ApprovedRevision *int64 `json:"approvedRevision,omitempty"`
	AuthorizerID     *int64 `json:"authorizerId,omitempty"`
	CanResume        bool   `json:"canResume"`
}

// LaunchBlock is an automatic start (a released tree member or a scheduled
// run) that failed before its launch claim: the task stays in backlog.
type LaunchBlock struct {
	Code   string    `json:"code"`
	Reason string    `json:"reason"`
	Since  time.Time `json:"since"`
	// RetryAt is when Stage tries again (nil: held until a person starts it).
	RetryAt *time.Time `json:"retryAt"`
}

// AttemptIdentity is who authorized a run attempt and in which team: the
// verified account (a person, or the account an agent credential is bound
// to) and the team whose work and destination it was admitted to.
type AttemptIdentity struct {
	TeamID          int64
	InitiatorUserID int64
	// Kind is InitiatorUser, InitiatorAgent or InitiatorAutomation (an
	// unattended launch run as its stored authorizer, #899; the account is
	// then also the attempt's authorizer).
	Kind string
}

// ObservedSession is a session a harness reported for a launch attempt before
// Stage recorded it. Links are filled at the API edge; only the resume
// command (Links.Command) is stored as a fallback when recording the
// observation failed.
type ObservedSession struct {
	SessionRef
	Title string           `json:"title"`
	State string           `json:"state"`
	Links *execution.Links `json:"links,omitempty"`
}

// Handoff statuses: sent (the block went out with the launch prompt) or
// skipped (the need's read failed; the task launched without its block).
const (
	HandoffSent    = "sent"
	HandoffSkipped = "skipped"
)

// Handoff is what one launch attempt appended to its prompt for one need
// (docs/api.md "Handoff").
type Handoff struct {
	Session      *SessionRef `json:"session,omitempty"`
	Attempt      int         `json:"attempt"`
	Status       string      `json:"status"`
	SourceTaskID *int64      `json:"sourceTaskId"`
	SourceTitle  string      `json:"sourceTitle"`
	Text         string      `json:"text"`   // "" when skipped
	Reason       *string     `json:"reason"` // why skipped
	At           time.Time   `json:"at"`
}

// WorkspacePin is the exact workspace key on the owner's connection.
type WorkspacePin struct {
	ExternalID string `json:"externalId"`
	Root       string `json:"root"`
}

// TaskWorkspace describes the workspace projected for a task or schedule.
type TaskWorkspace struct {
	BindingID  int64  `json:"bindingId"`
	Path       string `json:"path"`
	Source     string `json:"source"`               // pinned, chosen or primary
	ExternalID string `json:"externalId,omitempty"` // exact workspace or historical binding identity
}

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

// CloseRequest closes a task.
type CloseRequest struct {
	RequestID string `json:"requestId"`
	Reason    string `json:"reason"`
}

// FinishRequest completes or closes a tree.
type FinishRequest struct {
	RequestID string `json:"requestId"`
	Reason    string `json:"reason"`
}
