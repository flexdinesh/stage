package store

import (
	"context"
	"time"

	"github.com/flexdinesh/stage/server/internal/execution"
)

// Connection is the schedule's harness connection id, 0 when it names none.
func (s Schedule) Connection() int64 {
	if s.ConnectionID == nil {
		return 0
	}
	return *s.ConnectionID
}

// Schedule is a recurring task template (docs/api.md "Schedules").
type Schedule struct {
	ExecutionConfig *execution.Config `json:"executionConfig"`
	ConnectionID    *int64            `json:"connectionId"` // nil: no harness connection (run by agent, or a paused draft)
	// RunBy: stage launches each spawned task; agent spawns it for an
	// agent to pick up (ADR 0024).
	RunBy         RunBy          `json:"runBy"`
	BindingID     *int64         `json:"bindingId"`
	WorkspaceID   string         `json:"workspaceId,omitempty"`
	WorkspacePin  *WorkspacePin  `json:"-"`
	Workspace     *TaskWorkspace `json:"-"`
	OriginSession *SessionRef    `json:"originSession"`
	ID            int64          `json:"id"`
	ProjectID     int64          `json:"projectId"`
	ProjectTitle  string         `json:"projectTitle"`
	Title         string         `json:"title"`
	Prompt        string         `json:"prompt"`
	Notes         string         `json:"notes"`
	Attachments   []Attachment   `json:"attachments"`
	Cron          string         `json:"cron"`
	Tz            string         `json:"tz"`
	Paused        bool           `json:"paused"`
	NextRunAt     *time.Time     `json:"nextRunAt"`
	LastRunAt     *time.Time     `json:"lastRunAt"`
	LastTaskID    *int64         `json:"lastTaskId"`
	LastTaskState *TaskState     `json:"lastTaskState"`
	CreatedAt     time.Time      `json:"createdAt"`
	CreatedBy     int64          `json:"createdBy"` // user who created it; spawned tasks inherit it
	// SourceMachineID: the machine whose agent gateway forwarded the create
	// (nil: not through a gateway). Spawned tasks do not inherit it.
	SourceMachineID *int64    `json:"sourceMachineId"`
	UpdatedAt       time.Time `json:"updatedAt"`
	// Automation: the schedule's automatic fires under its stored
	// authorizer (Teams v1 requests only, run by Stage, #899); nil
	// otherwise.
	Automation *AutomationView `json:"automation,omitempty"`
	WorkScopeFields
}

// ScheduleRun is one fire of a schedule.
type ScheduleRun struct {
	Attribution
	ID         int64     `json:"id"`
	ScheduleID int64     `json:"scheduleId"`
	FireAt     time.Time `json:"fireAt"`
	Outcome    string    `json:"outcome"`
	TaskID     *int64    `json:"taskId"`
	Detail     string    `json:"detail"`
	At         time.Time `json:"at"`
	Task       *Task     `json:"-"` // spawned task (detail reads)
}

// ScheduleFilter: ProjectID; DueBefore = unpaused with next_run_at <= it.
type ScheduleFilter struct {
	// Viewer: only schedules this viewer may see (nil: unrestricted).
	Viewer    *WorkViewer
	ProjectID *int64
	DueBefore *time.Time
}

// DueTask is a schedule-spawned task that was never launched, with the
// fire time that spawned it.
type DueTask struct {
	ID     int64
	FireAt time.Time
}

// ScheduleInsert is a new schedule's columns.
type ScheduleInsert struct {
	ProjectID       int64
	BindingID       *int64
	WorkspacePin    *WorkspacePin `json:"-"`
	Title           string
	Prompt          string
	Notes           string
	Cron            string
	Tz              string
	Paused          bool
	RunBy           RunBy
	NextRunAt       *time.Time
	OriginSessionID *int64
	ExecutionConfig *execution.Config
	ConnectionID    *int64
	CreatedBy       int64
	SourceMachineID *int64
}

// ScheduleEditState is what an edit checks before updating a schedule.
type ScheduleEditState struct {
	ExecutionConfig *execution.Config
	Cron            string
	Tz              string
	Paused          bool
	RunBy           RunBy
	ConnectionID    *int64
	ProjectID       int64
	BindingID       *int64
	WorkspacePin    *WorkspacePin `json:"-"`
}

// ScheduleUpdate lists the editable columns. Unset fields are kept.
// Null clears nullable fields.
type ScheduleUpdate struct {
	ConnectionID    Optional[int64]
	BindingID       Optional[int64]
	WorkspacePin    Optional[WorkspacePin]
	ExecutionConfig Optional[execution.Config]
	ProjectID       Optional[int64]
	Title           Optional[string]
	Prompt          Optional[string]
	Notes           Optional[string]
	Cron            Optional[string]
	Tz              Optional[string]
	Paused          Optional[bool]
	RunBy           Optional[RunBy]
	NextRunAt       Optional[time.Time]
}

// ScheduleTemplate is what a schedule spawns a task from.
type ScheduleTemplate struct {
	ProjectID       int64
	BindingID       *int64
	WorkspacePin    *WorkspacePin `json:"-"`
	Title           string
	Prompt          string
	Notes           string
	Tz              string
	RunBy           RunBy
	ConnectionID    *int64
	OriginSession   *SessionRef
	ExecutionConfig *execution.Config
	CreatedBy       int64
}

// PendingSpawn is a schedule's spawned task that keeps its next fire from
// spawning another.
type PendingSpawn struct {
	ID    int64
	State TaskState
	RunBy RunBy
}

// ScheduleFireState is what a fire reads.
type ScheduleFireState struct {
	Cron      string
	Tz        string
	Paused    bool
	RunBy     RunBy
	NextRunAt *time.Time
}

// Schedules is the recurring schedule repository.
type Schedules interface {
	// Lock locks the schedule rows id until the unit of work ends, on engines
	// with row locks (Postgres FOR NO KEY UPDATE, ascending id; a missing row
	// is skipped). SQLite's single writer already serializes writes: no-op.
	// Take locks in the order of docs/storage.md "Transactions and locking":
	// machine, connection, tree, task, schedule.
	Lock(ctx context.Context, id int64) error
	Get(ctx context.Context, id int64) (Schedule, error)
	// List orders by next fire (paused last), then id.
	List(ctx context.Context, f ScheduleFilter) ([]Schedule, error)
	Exists(ctx context.Context, id int64) (bool, error)
	Insert(ctx context.Context, in ScheduleInsert) (int64, error)
	EditState(ctx context.Context, id int64) (ScheduleEditState, error)
	// Update sets u's columns and updated_at.
	Update(ctx context.Context, id int64, u ScheduleUpdate) error
	// Delete removes the schedule, its runs and images (false: none).
	Delete(ctx context.Context, id int64) (bool, error)
	// Runs are the newest limit runs.
	Runs(ctx context.Context, id int64, limit int) ([]ScheduleRun, error)
	Template(ctx context.Context, id int64) (ScheduleTemplate, error)
	InsertRun(ctx context.Context, id int64, fireAt time.Time, outcome string, taskID *int64, detail string, attribution Attribution) error
	// Due: unpaused schedules run by runBy (of connection; 0 = any) due at
	// now.
	Due(ctx context.Context, now time.Time, connection int64, runBy RunBy) ([]int64, error)
	// PendingLaunches: open tasks (of connection; 0 = any) a cron fire
	// spawned that were never launched or held, oldest fire first.
	PendingLaunches(ctx context.Context, connection int64) ([]DueTask, error)
	FireState(ctx context.Context, id int64) (ScheduleFireState, error)
	// PendingTask is the newest spawned task still pending, waiting for an
	// agent or active, with its run by (ErrNotFound: none).
	PendingTask(ctx context.Context, id int64) (PendingSpawn, error)
	SetNextRun(ctx context.Context, id int64, next *time.Time) error
}
