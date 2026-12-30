package contract

import (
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
	// StageLink opens the schedule in Stage; omitted in lists.
	StageLink       string            `json:"stageLink,omitempty"`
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
