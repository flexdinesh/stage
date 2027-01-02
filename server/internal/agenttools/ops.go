// Package agenttools is the agent interface to stage: operations over the
// REST client, exposed as MCP tools (stdio `stage mcp`, HTTP /mcp) and as
// CLI commands. Inputs and outputs are the tool schemas.
package agenttools

import (
	"context"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// Ops runs the agent operations that have not moved to a capability yet
// (ADR 0049).
type Ops struct {
	capability.API
	// Profile selects the tools NewServer lists ("" is full, ADR 0028).
	Profile Profile
}

func (o *Ops) cli() string {
	if o.CLI == "" {
		return "stage"
	}
	return o.CLI
}

// CallerArgs override the environment's caller.
type CallerArgs = capability.CallerArgs

func (o *Ops) caller(ctx context.Context, a CallerArgs) (agentctx.Caller, error) {
	c, _, err := o.ResolveCaller(ctx, a)
	return c, err
}

// IDArgs names one task.
type IDArgs struct {
	ID int64 `json:"id" jsonschema:"task id"`
}

// ---- tasks ----

// TaskRow is a compact task for lists.
type TaskRow struct {
	ConnectionID *int64             `json:"connectionId"` // null: no harness yet
	WorkspaceID  string             `json:"workspaceId,omitempty"`
	ID           int64              `json:"id"`
	Title        string             `json:"title"`
	State        contract.TaskState `json:"state"`
	// Status is the task's one status (ADR 0031): backlog, running,
	// needs_input, paused, to_review, failed, completed or closed.
	Status            contract.TaskStatus `json:"status"`
	ProjectID         int64               `json:"projectId"`
	Project           string              `json:"project"`
	ExternalSessionID *string             `json:"externalSessionId,omitempty"`
	TreeID            *int64              `json:"treeId,omitempty"`
	Needs             []int64             `json:"needs,omitempty"`
	// Readiness: blocked | ready for a backlog tree member, ready for a
	// standalone backlog task run by agent.
	Readiness  *contract.Readiness  `json:"readiness,omitempty"`
	TreeStatus *contract.TreeStatus `json:"treeStatus,omitempty"` // its tree's status (open | completed | closed)
	TreePaused bool                 `json:"treePaused,omitempty"` // it starts only once tree_resume ran
	Archived   bool                 `json:"archived,omitempty"`
	ScheduleID *int64               `json:"scheduleId,omitempty"`
	// LastWordPreview is the session's latest assistant reply, one plain
	// line (task_show has the full finalReply).
	LastWordPreview *string   `json:"lastWordPreview,omitempty"`
	UpdatedAt       time.Time `json:"updatedAt"`
	// Claimed: an open agent claim; Stale: it has had no note or report for
	// the configured stale time (ADR 0025).
	Claimed bool `json:"claimed,omitempty"`
	Stale   bool `json:"stale,omitempty"`
	// LastNote: an agent-run task's newest note since the claim, one plain
	// line (agentRun.lastNote).
	LastNote *string `json:"lastNote,omitempty"`
	// LaunchBlock: why Stage could not start it on its own, and when it
	// tries again (retryAt null: held until started manually).
	LaunchBlock *contract.LaunchBlock `json:"launchBlock,omitempty"`
	// Pause: requested, or in effect once pausedAt is set (status paused).
	Pause *contract.TaskPause `json:"pause,omitempty"`
}

func taskRow(t client.Task) TaskRow {
	var lastNote *string
	if t.AgentRun != nil && t.AgentRun.LastNote != nil {
		lastNote = &t.AgentRun.LastNote.Preview
	}
	return TaskRow{
		LastNote:     lastNote,
		LaunchBlock:  t.LaunchBlock,
		Pause:        t.Pause,
		ConnectionID: t.ConnectionID,
		WorkspaceID:  t.WorkspaceID,
		ID:           t.ID, Title: t.Title, State: t.State, Status: t.Status, ProjectID: t.ProjectID, Project: t.ProjectTitle,
		ExternalSessionID: t.ExternalSessionID, TreeID: t.TreeID, Needs: t.Needs, Readiness: t.Readiness, TreeStatus: t.TreeStatus, TreePaused: t.TreePaused,
		Archived:   t.ArchivedAt != nil,
		ScheduleID: t.ScheduleID, LastWordPreview: t.LastWordPreview,
		UpdatedAt: t.UpdatedAt,
		Claimed:   t.AgentRun != nil && t.AgentRun.Active,
		Stale:     t.AgentRun != nil && t.AgentRun.Stale,
	}
}

// TaskIDArgs names one task.
type TaskIDArgs struct {
	TaskID int64 `json:"taskId" jsonschema:"task id"`
}

// CloseTaskArgs is close_task (ADR 0031).
type CloseTaskArgs struct {
	ID        int64  `json:"id" jsonschema:"task id"`
	Reason    string `json:"reason" jsonschema:"required: why the work will not be done (up to 16 KiB)"`
	RequestID string `json:"requestId,omitempty" jsonschema:"idempotency key"`
}

func (o *Ops) CloseTask(ctx context.Context, a CloseTaskArgs) (client.TaskClose, error) {
	return o.Client.CloseTask(ctx, a.ID, contract.CloseRequest{RequestID: a.RequestID, Reason: a.Reason})
}

func (o *Ops) StartTask(ctx context.Context, a IDArgs) (client.Task, error) {
	return o.Client.StartTask(ctx, a.ID)
}

func (o *Ops) StopTask(ctx context.Context, a IDArgs) (client.Task, error) {
	return o.Client.StopTask(ctx, a.ID)
}

// PauseTaskArgs is pause_task.
type PauseTaskArgs struct {
	ID   int64              `json:"id" jsonschema:"task id"`
	When contract.PauseWhen `json:"when,omitempty" jsonschema:"turn (default): once the agent's current turn ends | now: interrupt it"`
}

func (o *Ops) PauseTask(ctx context.Context, a PauseTaskArgs) (client.Task, error) {
	if a.When == "" {
		a.When = contract.PauseTurn
	}
	return o.Client.PauseTask(ctx, a.ID, a.When)
}

func (o *Ops) ResumeTask(ctx context.Context, a IDArgs) (client.Task, error) {
	return o.Client.ResumeTask(ctx, a.ID)
}
