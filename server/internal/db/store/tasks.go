package store

import (
	"context"
	"fmt"
	"time"

	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/execution"
)

type RunBy = contract.RunBy

const (
	RunByStage = contract.RunByStage
	RunByAgent = contract.RunByAgent
)

var RunByValues = contract.RunByValues

type Review = contract.Review

const (
	ReviewOptional = contract.ReviewOptional
	ReviewRequired = contract.ReviewRequired
)

var Reviews = contract.Reviews

type TreeStatus = contract.TreeStatus

const (
	TreeOpen      = contract.TreeOpen
	TreeCompleted = contract.TreeCompleted
	TreeClosed    = contract.TreeClosed
)

var TreeStatuses = contract.TreeStatuses

type By = contract.By

const (
	ByUser   = contract.ByUser
	ByAgent  = contract.ByAgent
	BySystem = contract.BySystem
)

type Readiness = contract.Readiness

const (
	ReadinessBlocked = contract.ReadinessBlocked
	ReadinessReady   = contract.ReadinessReady
)

type TaskStatus = contract.TaskStatus

const (
	StatusBacklog    = contract.StatusBacklog
	StatusRunning    = contract.StatusRunning
	StatusNeedsInput = contract.StatusNeedsInput
	StatusToReview   = contract.StatusToReview
	StatusFailed     = contract.StatusFailed
	StatusPaused     = contract.StatusPaused
	StatusCompleted  = contract.StatusCompleted
	StatusClosed     = contract.StatusClosed
)

type SessionActivity = contract.SessionActivity

const (
	SessionActive     = contract.SessionActive
	SessionNeedsInput = contract.SessionNeedsInput
)

// StatusOf is the one status of a task in state (ADR 0031): closed wins,
// then acceptance, then a pause in effect (ADR 0042); an unaccepted done run
// reads to_review, launching reads running, and interrupted and cancelled
// read failed.
func StatusOf(state TaskState, accepted, closed, paused bool) TaskStatus {
	switch {
	case closed:
		return StatusClosed
	case accepted:
		return StatusCompleted
	case paused:
		return StatusPaused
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

// DeriveTask fills the read-only fields computed from the stored ones: Status
// and SessionActivity.
func DeriveTask(t *Task) {
	t.Status = StatusOf(t.State, t.AcceptanceID != nil, t.ClosedAt != nil, t.Pause.Paused())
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

type (
	PauseWhen = contract.PauseWhen
	TaskPause = contract.TaskPause
)

const (
	PauseTurn = contract.PauseTurn
	PauseNow  = contract.PauseNow
)

type (
	Task      = contract.Task
	TaskEvent = contract.TaskEvent
)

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

type Attempt = contract.Attempt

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

type AttemptStop = contract.AttemptStop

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

type (
	StartEligibility = contract.StartEligibility
	AutomationView   = contract.AutomationView
	LaunchBlock      = contract.LaunchBlock
)

// Automation view states and the pause reason of a never authorized row.
const (
	AutomationActive                = "active"
	AutomationPaused                = "paused"
	AutomationAuthorizationRequired = "authorization_required"
)

type (
	AttemptIdentity = contract.AttemptIdentity
	ObservedSession = contract.ObservedSession
)

const (
	HandoffSent    = contract.HandoffSent
	HandoffSkipped = contract.HandoffSkipped
)

type Handoff = contract.Handoff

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

type (
	WorkspacePin  = contract.WorkspacePin
	TaskWorkspace = contract.TaskWorkspace
)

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
	// Finished: "false" (work left: neither completed nor closed, not
	// archived, tree open or none), "true" (completed or closed, archived
	// or not) or "all". "": see FinishedView.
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
	// (completion time DESC; needs FinishedView or Completed true); then
	// id DESC.
	Sort ListSort
	// After: only rows after this task in the sort order (keyset paging;
	// a row that left the sort, deleted or reopened, ends the list).
	After *int64
	// Limit: at most this many rows (0: no limit).
	Limit int
}

// FinishedView is Finished, or its default: "true" when the filter asks for
// completions (Completed true, or a completion bound), else "false".
func (f TaskFilter) FinishedView() string {
	switch {
	case f.Finished != "":
		return f.Finished
	case f.Completed != nil && *f.Completed, f.CompletedFrom != nil, f.CompletedBefore != nil:
		return "true"
	}
	return "false"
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
	AutoMachine     bool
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
	ClearLaunchError bool
	ConnectionID     Optional[int64]
	BindingID        Optional[int64]
	WorkspacePin     Optional[WorkspacePin]
	ExecutionConfig  Optional[execution.Config]
	ProjectID        Optional[int64]
	Title            Optional[string]
	Prompt           Optional[string]
	RunBy            Optional[RunBy]
	Review           Optional[Review]
	AutoMachine      Optional[bool]
}

// TaskLaunchState is a task's state and launch identity.
type TaskLaunchState struct {
	State     TaskState
	Attempt   int
	RequestID string // "" before the first launch
}

// LaunchBlockState is a task's stored launch block with what its next retry
// is decided from.
type LaunchBlockState struct {
	LaunchBlock
	TaskID       int64
	ConnectionID int64 // the task's connection now (0: none)
	Failures     int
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
	// LaunchBlocks are the stored launch blocks among tasks ids, by task id.
	LaunchBlocks(ctx context.Context, ids []int64) ([]LaunchBlockState, error)
	// CountLaunchBlocks counts the tasks blocked with code.
	CountLaunchBlocks(ctx context.Context, code string) (int, error)
	// SetLaunchBlock stores b as its task's launch block.
	SetLaunchBlock(ctx context.Context, b LaunchBlockState) error
	// ClearLaunchBlock drops task id's launch block; a held one (no retry)
	// only with held.
	ClearLaunchBlock(ctx context.Context, id int64, held bool) error
	// SweepLaunchBlocks drops the blocks of tasks Stage would no longer start
	// on its own, which reads already leave out. A launching task keeps its.
	SweepLaunchBlocks(ctx context.Context) error
	// Pause is the task's pause (nil: none; ErrNotFound: no such task).
	Pause(ctx context.Context, id int64) (*TaskPause, error)
	// RequestPause records a pause to take effect as when says, replacing an
	// earlier one; it is not in effect yet.
	RequestPause(ctx context.Context, id int64, when PauseWhen, by By, withTree bool) error
	// SetPaused puts the task's requested pause in effect.
	SetPaused(ctx context.Context, id int64) error
	// ClearPause drops the task's pause, requested or in effect.
	ClearPause(ctx context.Context, id int64) error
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
	// ClearStop forgets the attempt's stop, so its session takes work again
	// (ADR 0042 resume). A pending one stays.
	ClearStop(ctx context.Context, taskID int64, n int) error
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
