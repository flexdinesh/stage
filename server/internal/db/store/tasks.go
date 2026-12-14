package store

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/flexdinesh/stage/server/internal/execution"
)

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

// TaskStatus is a task's one status (ADR 0030, seven values since ADR 0031).
type TaskStatus string

const (
	StatusBacklog    TaskStatus = "backlog"
	StatusRunning    TaskStatus = "running"
	StatusNeedsInput TaskStatus = "needs_input"
	StatusToReview   TaskStatus = "to_review"
	StatusFailed     TaskStatus = "failed"
	StatusCompleted  TaskStatus = "completed"
	StatusClosed     TaskStatus = "closed"
)

// SessionActivity is a completed task's session working on after completion
// (ADR 0030).
type SessionActivity string

const (
	SessionActive     SessionActivity = "active"
	SessionNeedsInput SessionActivity = "needs_input"
)

// StatusOf is the one status of a task in state (ADR 0031): closed wins,
// then acceptance; an unaccepted done run reads to_review, launching reads
// running, and interrupted and cancelled read failed.
func StatusOf(state TaskState, accepted, closed bool) TaskStatus {
	switch {
	case closed:
		return StatusClosed
	case accepted:
		return StatusCompleted
	}
	switch state {
	case StateDone:
		return StatusToReview
	case StateLaunching, StateRunning:
		return StatusRunning
	case StateNeedsInput:
		return StatusNeedsInput
	case StateFailed, StateInterrupted, StateCancelled:
		return StatusFailed
	}
	return StatusBacklog
}

// Derive fills the read-only fields computed from the stored ones: Status
// and SessionActivity.
func (t *Task) Derive() {
	t.Status = StatusOf(t.State, t.AcceptanceID != nil, t.ClosedAt != nil)
	if t.AcceptanceID == nil {
		t.CompletedBy = nil
	}
	t.SessionActivity = nil
	if t.AcceptanceID == nil || t.SessionState == nil {
		return
	}
	var a SessionActivity
	switch TaskState(*t.SessionState) {
	case StateRunning, StateLaunching:
		a = SessionActive
	case StateNeedsInput:
		a = SessionNeedsInput
	default:
		return
	}
	t.SessionActivity = &a
}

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
	Automation              *AutomationView `json:"automation,omitempty"`
	SessionIdentityID       *int64          `json:"-"`
	OriginSessionIdentityID *int64          `json:"-"`
	Session                 *SessionRef     `json:"session"`
	OriginSession           *SessionRef     `json:"originSession"`
	AcceptanceID            *int64          `json:"acceptanceId"`
	AcceptanceRevision      int64           `json:"acceptanceRevision"`
	CompletedAt             *time.Time      `json:"completedAt"`
	CompletionProvenance    *string         `json:"completionProvenance"`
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
	// to_review, running, needs_input, failed or backlog. Derived on read.
	Status TaskStatus `json:"status"`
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

// TaskSession pairs a recorded attempt with its latest stored observation.
// The observation and capture time can be absent after a legacy backfill.
type TaskSession struct {
	Attempt     int
	Session     SessionRef
	Current     bool
	RecordedAt  time.Time
	Harness     string
	Observation ObservationSnapshot
}

// TaskSessionOwner identifies the attempt that owns a scoped session.
type TaskSessionOwner struct {
	TaskID  int64
	Attempt int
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

// Stop dispositions (execution_attempts.stop_disposition) and stop states
// (execution_attempts.stop_state, #900).
const (
	DispositionStop   = "stop"
	DispositionFinish = "finish"

	// StopPending: requested and persisted; not yet acknowledged by the
	// harness (offline worker, lost acknowledgement or not dispatched yet).
	StopPending = "pending"
	// StopAcknowledged: the adapter accepted the stop; the run is not
	// reported stopped until a terminal observation arrives.
	StopAcknowledged = "acknowledged"
	// StopUnsupported: the connection declares stop unavailable.
	StopUnsupported = "unsupported"
	// StopFailed: the harness refused or failed the stop.
	StopFailed = "failed"
	// StopStopped: a terminal observation of the same attempt arrived after
	// the request.
	StopStopped = "stopped"
)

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

// Initiator kinds of a run attempt (execution_attempts.initiator_kind).
const (
	InitiatorUser       = "user"
	InitiatorAgent      = "agent"
	InitiatorAutomation = "automation"
)

// Start eligibility reasons: stable, and safe to show to any caller who
// sees the work.
const (
	// StartDestinationRequired: no connection and workspace are chosen yet.
	StartDestinationRequired = "destination_required"
	// StartDestinationUnavailable: the caller cannot use the destination
	// (no grant, another team's, a removed machine or a replaced
	// connection), or the caller has no account to start as.
	StartDestinationUnavailable = "destination_unavailable"
)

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

// Automation view states and the pause reason of a never authorized row.
const (
	AutomationActive                = "active"
	AutomationPaused                = "paused"
	AutomationAuthorizationRequired = "authorization_required"
)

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

// HandoffSource is a need a launch reads: a task (TaskID set; its current
// session). Records from before trees may name a session (TaskID nil).
type HandoffSource struct {
	TaskID *int64
	Title  string
}

// Label names the source in event details and the block: `#12` or
// `session "Title"`.
func (s HandoffSource) Label() string {
	if s.TaskID != nil {
		return fmt.Sprintf("#%d", *s.TaskID)
	}
	return fmt.Sprintf("session %q", s.Title)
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

type LaunchDestination struct {
	ConnectionID      int64
	ExternalProjectID string
	Workspace         string
	BindingID         int64 // zero when the attempt has no binding
	BindingRevision   int64
}

type TaskFilter struct {
	// Viewer: only work this viewer may see (nil: unrestricted, ADR 0033).
	Viewer        *WorkViewer
	OriginSession *SessionRef
	ProjectID     *int64
	ScheduleID    *int64 // tasks the schedule spawned
	States        []string
	// Q is the Search capability (docs/storage.md "Search"): a
	// case-insensitive substring of title or prompt, every character
	// literal; it filters without changing the order.
	Q             string
	From, To      *time.Time
	CompletedFrom *time.Time // accepted_at >= CompletedFrom
	// Finished: "" or "false" (open only: not archived, tree open or none),
	// "true" (archived, or in a completed or closed tree) or "all".
	Finished string
	// Readiness: only tasks with this readiness (ready | blocked).
	Readiness Readiness
	// Completed: only tasks completed or closed (true), or neither (false).
	Completed *bool
	// CompletedBefore: completion time (accepted_at, else closed_at) <
	// CompletedBefore.
	CompletedBefore *time.Time
	// NoTree: only tasks outside a tree.
	NoTree bool
	// Sort: SortCreated ("", created_at DESC) or SortCompleted
	// (accepted_at DESC; needs Completed true); then id DESC.
	Sort ListSort
	// After: only rows after this task in the sort order (keyset paging;
	// a row that left the sort, deleted or reopened, ends the list).
	After *int64
	// Limit: at most this many rows (0: no limit).
	Limit int
}

// ListSort orders a paged list, newest first.
type ListSort string

const (
	SortCreated   ListSort = "created"
	SortCompleted ListSort = "completed"
)

// ReadyFilter scopes ready work (ADR 0025): backlog tasks run by agent
// whose needs are completed, with no open claim.
type ReadyFilter struct {
	// Viewer: only work this viewer may see (nil: unrestricted).
	Viewer    *WorkViewer
	ProjectID *int64
	TreeID    *int64
	Limit     int // 0: no limit
}

// Transition is a guarded task state change.
type Transition struct {
	RequireAuto bool // release runner: recheck policy while claiming the launch
	// Automation: an unattended start (tree release or scheduled start) on
	// a server that authorizes starts runs as the work's stored authorizer
	// (#899, Store.ClaimLaunch).
	Automation bool
	TaskID     int64
	From       []TaskState // allowed current states; empty = any
	To         TaskState
	Detail     string

	BeginAttempt bool // launch start: attempt+1 and a new launch_request_id, clear session/error/finished/start/ready_at
	LaunchCheck  *LaunchCheck
	Session      *SessionRef // set the session (+ launched_at)
	ObservedAt   *time.Time  // observation time for the event and first finish
	LastError    *string     // set last_error
}

// LaunchCheck is the destination and configuration validated by the coordinator.
type LaunchCheck struct {
	ConnectionID int64
	WorkspacePin WorkspacePin
	Config       *execution.Config
}

// TransitionResult reports what happened. Changed=false: current state not
// in From (or already To); nothing written.
type TransitionResult struct {
	Attribution
	Changed bool
	From    TaskState
	Attempt int
	// RequestID is the attempt's clientRequestId (launch_request_id); ""
	// before the first launch.
	RequestID string
}

// TaskInsert is a new backlog task's columns.
type TaskInsert struct {
	ProjectID       int64
	BindingID       *int64
	WorkspacePin    *WorkspacePin `json:"-"`
	Title           string
	Prompt          string
	ScheduleID      *int64
	RunBy           RunBy // "" = stage
	Review          *Review
	ConnectionID    *int64
	OriginSessionID *int64
	ExecutionConfig *execution.Config
	CreatedBy       int64
	SourceMachineID *int64
}

// TaskEditState is what an edit checks before updating a task.
type TaskEditState struct {
	State           TaskState
	ExecutionConfig *execution.Config
	ConnectionID    *int64
	ProjectID       int64
	BindingID       *int64
	WorkspacePin    *WorkspacePin `json:"-"`
}

// TaskUpdate lists the editable columns. Unset fields are kept.
// Null clears nullable fields.
type TaskUpdate struct {
	ConnectionID    Optional[int64]
	BindingID       Optional[int64]
	WorkspacePin    Optional[WorkspacePin]
	ExecutionConfig Optional[execution.Config]
	ProjectID       Optional[int64]
	Title           Optional[string]
	Prompt          Optional[string]
	RunBy           Optional[RunBy]
	Review          Optional[Review]
}

// TaskLaunchState is a task's state and launch identity.
type TaskLaunchState struct {
	State     TaskState
	Attempt   int
	RequestID string // "" before the first launch
}

// Tasks is the task repository (task rows and their events).
type Tasks interface {
	// Lock locks the task rows ids until the unit of work ends, on engines
	// with row locks (Postgres FOR NO KEY UPDATE, ascending id; a missing row
	// is skipped). SQLite's single writer already serializes writes: no-op.
	// Take locks in the order of docs/storage.md "Transactions and locking":
	// machine, connection, tree, task, schedule.
	Lock(ctx context.Context, ids ...int64) error
	Get(ctx context.Context, id int64) (Task, error)
	// List orders by f.Sort, newest first (created_at or accepted_at DESC,
	// then id DESC).
	List(ctx context.Context, f TaskFilter) ([]Task, error)
	// Count counts List's rows for f, ignoring After and Limit.
	Count(ctx context.Context, f TaskFilter) (int, error)
	// Ready is the claimable work an agent may take, oldest ready first
	// (ready_at, else when it entered backlog, else creation; then id).
	Ready(ctx context.Context, f ReadyFilter) ([]Task, error)
	// Pollable: see db.Store.PollableTasks.
	Pollable(ctx context.Context, includeStale bool) ([]Task, error)
	BySession(ctx context.Context, ref SessionRef) (Task, error)
	// ByIDs reads the tasks with these ids (unknown ids are skipped).
	ByIDs(ctx context.Context, ids []int64) ([]Task, error)
	// BySessionID is the task owning a session identity (ErrNotFound).
	BySessionID(ctx context.Context, sessionID int64) (int64, error)
	// SessionOccupied: another task than taskID owns the session.
	SessionOccupied(ctx context.Context, sessionID, taskID int64) (bool, error)
	RecordSession(ctx context.Context, taskID int64, attempt int, sessionID int64) error
	Sessions(ctx context.Context, taskID int64) ([]TaskSession, error)
	SessionAttempt(ctx context.Context, taskID int64, attempt int) (TaskSession, error)
	SessionOwner(ctx context.Context, ref SessionRef) (TaskSessionOwner, error)
	Events(ctx context.Context, taskID int64) ([]TaskEvent, error)
	// AddEvent appends a task event (from nil: none) and returns its time.
	AddEvent(ctx context.Context, taskID int64, from *TaskState, to TaskState, detail string, observedAt *time.Time, attribution Attribution) (time.Time, error)
	// JournalState is what the task's derived journal events read
	// (ErrNotFound).
	JournalState(ctx context.Context, id int64) (TaskJournalState, error)
	// MarkRecordedWork protects the task from deletion.
	MarkRecordedWork(ctx context.Context, id int64) error
	// ProjectBySession is the project of the task owning the session (nil:
	// no such task).
	ProjectBySession(ctx context.Context, sessionID int64) (*int64, error)
	Insert(ctx context.Context, in TaskInsert) (int64, error)
	EditState(ctx context.Context, id int64) (TaskEditState, error)
	// Update sets u's columns and updated_at.
	Update(ctx context.Context, id int64, u TaskUpdate) error
	// Deletability is the task's state and whether it has no notes or
	// execution history.
	Deletability(ctx context.Context, id int64) (state TaskState, unstarted bool, err error)
	Delete(ctx context.Context, id int64) error
	TreeID(ctx context.Context, id int64) (*int64, error)
	SetArchived(ctx context.Context, id int64, archived bool) error
	// Unarchive reports whether the task was archived.
	Unarchive(ctx context.Context, id int64) (bool, error)
	// BumpStateRevision counts one real state transition.
	BumpStateRevision(ctx context.Context, id int64) error
	// SetAnswered records revision as answered.
	SetAnswered(ctx context.Context, id int64, revision int64) error
	// Touch bumps updated_at (false: no such task).
	Touch(ctx context.Context, id int64) (bool, error)
	LaunchState(ctx context.Context, id int64) (TaskLaunchState, error)
	// ApplyTransition writes t's state change and returns the launch
	// attempt and request id after it.
	// sessionID: t.Session's identity (nil: none).
	ApplyTransition(ctx context.Context, t Transition, sessionID *int64) (attempt int, requestID string, err error)
	// Confirm attaches session to the launching attempt (false: the task
	// no longer has it).
	Confirm(ctx context.Context, a Attempt, state string, sessionID int64, endedAt *time.Time) (bool, error)
	// Reject returns the launching attempt's task to backlog, held.
	Reject(ctx context.Context, a Attempt, reason string) error
	// SetLaunchError records a launching attempt's error.
	SetLaunchError(ctx context.Context, a Attempt, msg string) error
	// NoteBlocked sets a backlog task's last error (false: not in backlog).
	NoteBlocked(ctx context.Context, id int64, reason string) (bool, error)
	// HoldScheduled holds a never launched backlog task (false: not one).
	HoldScheduled(ctx context.Context, id int64, reason string) (bool, error)
	// CloseState is the task's close (zero At: not closed; ErrNotFound).
	CloseState(ctx context.Context, id int64) (TaskClose, error)
	// Close closes the task (ADR 0031): closed now, by, with reason.
	Close(ctx context.Context, id int64, by By, reason *string) error
	// Reopen clears the task's close (false: it was not closed).
	Reopen(ctx context.Context, id int64) (bool, error)
	// DiscardRun marks a backlog task's run discarded (ADR 0029): it holds
	// the task and clears its current session, which Stage stops following
	// (the attempt keeps its recorded session).
	DiscardRun(ctx context.Context, id int64) error
}

// TaskClose is when, by whom and why a task was closed (ADR 0031).
type TaskClose struct {
	At       *time.Time
	By       *By
	Reason   *string
	WithTree bool
}

// TaskJournalState is a task's tree, session, launch attempt, title and
// recorded-work markers.
type TaskJournalState struct {
	TreeID, SessionID *int64
	Title             string
	LaunchAttempt     int
	// RecordedWork: deletion is blocked.
	RecordedWork bool
}

// Attempts is the launch attempt repository: attempts, claims, pinned
// destinations and inputs, and handoffs.
type Attempts interface {
	Get(ctx context.Context, taskID int64, n int) (Attempt, error)
	// Prepare records the intent of a prepared attempt that has none.
	Prepare(ctx context.Context, taskID int64, n int, in execution.Intent) error
	// SaveCheckpoint stores c at a's revision (false: it changed).
	SaveCheckpoint(ctx context.Context, a Attempt, c execution.Checkpoint) (bool, error)
	// Unconfirmed keeps a open (false: it changed); seen nil keeps the
	// observed session.
	Unconfirmed(ctx context.Context, a Attempt, cause string, retryAt time.Time, seen *ObservedSession) (bool, error)
	// Recover opens an unconfirmed attempt for every launching task.
	Recover(ctx context.Context) error
	Confirm(ctx context.Context, a Attempt) (bool, error)
	Reject(ctx context.Context, a Attempt, reason string) (bool, error)
	// Begin records a prepared attempt (kept when present).
	Begin(ctx context.Context, taskID int64, n int, attribution Attribution) error
	// SetIdentity pins the attempt's verified start authorization.
	SetIdentity(ctx context.Context, taskID int64, n int, id AttemptIdentity) error
	// Claim claims the attempt's launch (false: already claimed).
	Claim(ctx context.Context, taskID int64, n int) (bool, error)
	// PinInputs records the accepted needs the attempt reads.
	PinInputs(ctx context.Context, taskID int64, n int) error
	Destination(ctx context.Context, taskID int64, n int) (LaunchDestination, error)
	HasDestination(ctx context.Context, taskID int64, n int) (bool, error)
	PinDestination(ctx context.Context, taskID int64, n int, d LaunchDestination) error
	// RecordHandoff replaces the attempt's handoff from h's source.
	RecordHandoff(ctx context.Context, taskID int64, h Handoff, sourceSessionID *int64) error
	// Handoffs are the attempt's handoffs by source task id.
	Handoffs(ctx context.Context, taskID int64, n int) ([]Handoff, error)
	// RecordDisposition records a stop or finish choice on the attempt
	// (#900): a first choice, or stop replacing finish; a stop also enters
	// StopPending. by is the requesting account (nil: none). false when
	// nothing changed.
	RecordDisposition(ctx context.Context, taskID int64, n int, disposition string, by *int64, at time.Time) (bool, error)
	// SetStopState moves a stop request from one of from to to, with a
	// closed error code ("" clears it). false when the state was not in
	// from or no stop was requested.
	SetStopState(ctx context.Context, taskID int64, n int, from []string, to, code string, at time.Time) (bool, error)
	// EnsureHandle gives the attempt candidate as its run handle unless it
	// has one, and returns the handle it has. ErrNotFound when absent.
	EnsureHandle(ctx context.Context, taskID int64, n int, candidate string) (string, error)
	// ByHandle is the attempt a run handle names; ErrNotFound when none.
	ByHandle(ctx context.Context, handle string) (TaskSessionOwner, error)
}

// ObservationSnapshot stores Stage's capture time alongside the harness payload.
type ObservationSnapshot struct {
	execution.Observation
	CapturedAt time.Time `json:"stageCapturedAt,omitzero"`
}

// Observations is the normalized execution observation repository.
type Observations interface {
	// Get is a session identity's observation (ErrNotFound).
	Get(ctx context.Context, sessionID int64) (execution.Observation, error)
	ByRef(ctx context.Context, ref SessionRef) (ObservationSnapshot, error)
	// Put stores o and clears its unavailable reason.
	Put(ctx context.Context, sessionID int64, o ObservationSnapshot) error
	Unavailable(ctx context.Context, ref SessionRef, reason string) error
	// Watched: connection's top-level sessions observed running, needing
	// input or done.
	Watched(ctx context.Context, connection int64) ([]SessionRef, error)
	// NeedsInputCount: tasks in needs_input plus top-level sessions no task
	// owns observed needing input.
	NeedsInputCount(ctx context.Context) (int, error)
}
