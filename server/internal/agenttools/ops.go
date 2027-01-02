// Package agenttools is the agent interface to stage: operations over the
// REST client, exposed as MCP tools (stdio `stage mcp`, HTTP /mcp) and as
// CLI commands. Inputs and outputs are the tool schemas.
package agenttools

import (
	"context"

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

// TaskIDArgs names one task.
type TaskIDArgs struct {
	TaskID int64 `json:"taskId" jsonschema:"task id"`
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
