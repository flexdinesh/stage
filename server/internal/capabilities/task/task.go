// Package task is the task capability (docs/reference/task.md): saved work,
// its run, its report and its session.
package task

import (
	"slices"
	"time"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// Capability declares task. The operations are beside their functions:
// planning in backlog.go, an agent's own work in work.go, a run and its
// session in runs.go.
var Capability = capability.Capability{
	Name:       "task",
	Aliases:    []string{"tasks"},
	Summary:    "saved work, its run, report and session",
	Help:       help,
	Run:        run,
	Operations: slices.Concat(backlogOperations, workOperations, runOperations),
}

// IDArgs names one task.
type IDArgs struct {
	ID int64 `json:"id" jsonschema:"task id"`
}

// SessionArgs names the task whose session to read.
type SessionArgs struct {
	TaskID int64 `json:"taskId" jsonschema:"task whose session to read"`
}

// Row is a compact task for lists.
type Row struct {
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

func row(t client.Task) Row {
	var lastNote *string
	if t.AgentRun != nil && t.AgentRun.LastNote != nil {
		lastNote = &t.AgentRun.LastNote.Preview
	}
	return Row{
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
