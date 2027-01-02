// Package harness is the harness capability (docs/reference/harness.md): the
// connections work launches on, what each offers and its declared actions. It
// reads what harnesses declare and names none of them. Setting a connection
// up is the server's own `stage harness KIND` command.
package harness

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/capability/runconfig"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Capability declares harness.
var Capability = capability.Capability{
	Name:    "harness",
	Summary: "connections, their models and launch options, and harness actions",
	Help:    help,
	Run:     run,
	Operations: []capability.Operation{
		{
			Verb: "list", Effect: capability.Read,
			Route: "GET /api/harnesses", Formerly: []string{"list_harnesses"}, Handler: capability.Handle(List),
			Description: "List harness kinds on a machine (default: the server's): availability, session and attribution policy, setup fields and actions.",
		},
		{
			Verb: "status", Effect: capability.Read,
			Route: "GET /api/harnesses/{kind}/status", Formerly: []string{"get_harness_status"}, Handler: capability.Handle(Status),
			Description: "Read a harness kind's connection setup on a machine (default: the server's): configured, connected, state, phase, lastError, fix, fields and actions. Refreshes a stale probe.",
		},
		{
			Verb: "connections", Effect: capability.Read,
			Route: "GET /api/connections", Formerly: []string{"list_connections"}, Handler: capability.Handle(Connections),
			Description: "List harness connections (the active one per harness and replaced ones): id, machineId, harness, label, active, configured, autoComplete, retiredAt, task count and newTaskConfig (the model pin).",
		},
		{
			Verb: "models", Effect: capability.Read,
			Route: "GET /api/connections/{connectionId}/capabilities", Formerly: []string{"list_models"}, Handler: capability.Handle(Models),
			Description: "List execution capabilities for connectionId. Supply workspaceId for exact workspace-specific models and agents.",
		},
		{
			Verb: "action list", Effect: capability.Read,
			Route: "GET /api/connections/{id}/actions", Formerly: []string{"list_actions"}, Handler: capability.Handle(ActionList),
			Description: "List harness actions for exactly one connectionId, taskId, or projectId. For a project, also supply onConnectionId and workspaceId.",
		},
		{
			Verb: "action run", Effect: capability.Write,
			Route: "POST /api/connections/{id}/actions/{action}", Formerly: []string{"run_action"}, Handler: capability.Handle(ActionRun),
			Description: "Run a harness action by actionId from harness_action_list. Use the same target and pass its declared input fields. Send confirmed=true only after the user agreed to the action's confirm text; an action may require it. A journalError in the result means the action succeeded and Stage could not record it.",
		},
		{
			Verb: "preferences", Effect: capability.Read,
			Route: "GET /api/preferences", Formerly: []string{"get_preferences"}, Handler: capability.Handle(Preferences),
			Description: "Read preferences: defaultConnectionId (the shared new-task connection default) and notifyEvents (empty for agents on a shared server).",
		},
	},
}

// ListArgs is harness_list.
type ListArgs struct {
	MachineID *int64 `json:"machineId,omitempty" jsonschema:"machine id from machine_list; omitted = the server's machine"`
}

func List(ctx context.Context, api *capability.API, a ListArgs) (client.Harnesses, error) {
	if a.MachineID != nil {
		return api.Client.MachineHarnesses(ctx, *a.MachineID)
	}
	return api.Client.Harnesses(ctx)
}

// StatusArgs is harness_status.
type StatusArgs struct {
	Kind      string `json:"kind" jsonschema:"harness kind from harness_list"`
	MachineID *int64 `json:"machineId,omitempty" jsonschema:"machine id from machine_list; omitted = the server's machine"`
}

func Status(ctx context.Context, api *capability.API, a StatusArgs) (client.HarnessStatus, error) {
	if a.Kind == "" {
		return client.HarnessStatus{}, errors.New("kind is required: choose a harness kind from harness_list")
	}
	if a.MachineID != nil {
		return api.Client.MachineHarnessStatus(ctx, *a.MachineID, a.Kind)
	}
	return api.Client.HarnessStatus(ctx, a.Kind)
}

// ConnectionsOut is harness_connections.
type ConnectionsOut struct {
	Connections []contract.HarnessConnection `json:"connections"`
}

func Connections(ctx context.Context, api *capability.API, _ struct{}) (ConnectionsOut, error) {
	cs, err := api.Client.Connections(ctx)
	if cs == nil {
		cs = []contract.HarnessConnection{}
	}
	return ConnectionsOut{Connections: cs}, err
}

// ModelsArgs is harness_models.
type ModelsArgs struct {
	ConnectionID int64   `json:"connectionId" jsonschema:"harness connection from project_list"`
	WorkspaceID  *string `json:"workspaceId,omitempty" jsonschema:"exact workspace on the selected connection from project_list"`
}

// ModelsOut is harness_models.
type ModelsOut struct {
	Capabilities *execution.Capabilities `json:"capabilities,omitempty"`
}

// Models is what the connection, or one workspace on it, offers a launch.
// Actions only a person may run are left out.
func Models(ctx context.Context, api *capability.API, a ModelsArgs) (ModelsOut, error) {
	if a.ConnectionID <= 0 {
		return ModelsOut{}, errors.New("connectionId is required: choose a harness connection from project_list")
	}
	if err := runconfig.ValidateWorkspace(a.WorkspaceID); err != nil {
		return ModelsOut{}, err
	}
	c, err := runconfig.Capabilities(ctx, api, a.ConnectionID, a.WorkspaceID)
	c.Actions = slices.DeleteFunc(c.Actions, func(a execution.Action) bool { return !a.Allows(execution.CallerAgent) })
	return ModelsOut{Capabilities: &c}, err
}

// ActionListArgs is harness_action_list.
type ActionListArgs struct {
	client.ActionScope
	CallerSession *contract.SessionRef `json:"callerSession,omitempty" jsonschema:"your Stage connectionId and externalSessionId, if not supplied by your harness"`
}

// ActionListOut is harness_action_list.
type ActionListOut struct {
	Actions []execution.Action `json:"actions"`
}

func ActionList(ctx context.Context, api *capability.API, a ActionListArgs) (ActionListOut, error) {
	caller, err := agentCaller(ctx, api, a.CallerSession)
	if err != nil {
		return ActionListOut{}, err
	}
	actions, err := api.Client.ListActions(ctx, a.ActionScope, caller)
	return ActionListOut{Actions: actions}, err
}

// ActionRunArgs is harness_action_run.
type ActionRunArgs struct {
	ActionListArgs
	ActionID string         `json:"actionId" jsonschema:"stable action ID from harness_action_list"`
	Input    map[string]any `json:"input,omitempty" jsonschema:"action input object matching its declared fields"`
	// Confirmed sends Stage-Action-Confirmed: the caller agreed to the
	// action's confirm text for this request.
	Confirmed bool `json:"confirmed,omitempty" jsonschema:"true only after the user confirmed the action's confirm text"`
}

func ActionRun(ctx context.Context, api *capability.API, a ActionRunArgs) (execution.ActionResult, error) {
	var input json.RawMessage
	if a.Input != nil {
		var err error
		if input, err = json.Marshal(a.Input); err != nil {
			return execution.ActionResult{}, err
		}
	}
	caller, err := agentCaller(ctx, api, a.CallerSession)
	if err != nil {
		return execution.ActionResult{}, err
	}
	caller.Confirmed = a.Confirmed
	return api.Client.RunAction(ctx, a.ActionScope, a.ActionID, input, caller)
}

// agentCaller is the caller of an action over MCP, always an agent. The CLI
// is one only in an agent's session (API.ActionCaller).
func agentCaller(ctx context.Context, api *capability.API, session *contract.SessionRef) (client.ActionCaller, error) {
	caller, err := api.ActionCaller(ctx, capability.CallerArgs{CallerSession: session})
	caller.Agent = true
	return caller, err
}

func Preferences(ctx context.Context, api *capability.API, _ struct{}) (client.Preferences, error) {
	return api.Client.Preferences(ctx)
}
