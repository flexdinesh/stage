// Package project is the project capability (docs/reference/project.md):
// Stage projects, the workspaces grouped into them and adding a workspace.
package project

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Capability declares project.
var Capability = capability.Capability{
	Name:    "project",
	Aliases: []string{"projects"},
	Summary: "projects, their workspaces and where to launch work",
	Help:    help,
	Run:     run,
	Operations: []capability.Operation{
		{
			Verb: "list", Effect: capability.Read,
			Route: "GET /api/projects", Formerly: []string{"list_projects"}, Handler: capability.Handle(List),
			Description: "List Stage project groups and destinations. Use connectionId and workspaceId of an available destination to launch; an unavailable one carries the reason (for example, not trusted in its harness).",
		},
		{
			Verb: "show", Effect: capability.Read,
			Route: "GET /api/projects/{id}", Formerly: []string{"get_project"}, Handler: capability.Handle(Show),
			Description: "Read a Stage project by id: id, title, archivedAt, aliases.",
		},
		{
			Verb: "create", Effect: capability.Write,
			Route: "POST /api/projects", Formerly: []string{"create_project"}, Handler: capability.Handle(Create),
			Description: "Create an empty Stage project group by title. Group workspaces into it with project_membership_preview and project_membership_set.",
		},
		{
			Verb: "edit", Effect: capability.Write,
			Route: "PATCH /api/projects/{id}", Formerly: []string{"update_project"}, Handler: capability.Handle(Edit),
			Description: "Rename a project (title) or archive it (archived=true; false unarchives). Omitted fields keep their value.",
		},
		{
			Verb: "events", Effect: capability.Read,
			Route: "GET /api/projects/{id}/events", Formerly: []string{"get_project_events"}, Handler: capability.Handle(Events),
			Description: "Read a project's lifecycle events (merges, splits): id, type, text, createdAt, createdBy.",
		},
		{
			Verb: "group list", Effect: capability.Read,
			Route: "GET /api/project-groups", Formerly: []string{"list_project_groups"}, Handler: capability.Handle(GroupList),
			Description: "List logical project groups (id, title, archivedAt, aliases); unarchived by default (archived true|all for others).",
		},
		{
			Verb: "group show", Effect: capability.Read,
			Route: "GET /api/project-groups/{id}", Formerly: []string{"get_project_group"}, Handler: capability.Handle(GroupShow),
			Description: "Read a project group by id (a project id or legacy alias): id, title, archivedAt, aliases.",
		},
		{
			Verb: "membership preview", Effect: capability.Read,
			Route: "POST /api/project-groups/membership", Formerly: []string{"preview_membership"}, Handler: capability.Handle(MembershipPreview),
			Description: "Preview moving one exact workspace (connectionId and workspaceId from project_list destinations) into targetProjectId, or into a new group titled after the workspace when omitted. Returns source, target, blocked and previewToken; nothing changes.",
		},
		{
			Verb: "membership set", Effect: capability.Write,
			Route: "POST /api/project-groups/membership", Formerly: []string{"set_membership"}, Handler: capability.Handle(MembershipSet),
			Description: "Apply a project_membership_preview result: the same inputs plus its previewToken. A changed preview fails: preview again. Tasks, schedules and history stay where they are.",
		},
		{
			Verb: "workspace sources", Effect: capability.Read,
			Route: "GET /api/connections/{connectionId}/capabilities", Formerly: []string{"list_workspace_sources"}, Handler: capability.Handle(WorkspaceSources),
			Description: "Whether connectionId can add a workspace to its harness, and the harness-declared sources (id, label, help, input fields, confirm text, availability). Stage relays the request; the harness creates and owns the workspace.",
		},
		{
			Verb: "workspace add", Effect: capability.Write,
			Route: "POST /api/connections/{connectionId}/workspaces", Formerly: []string{"add_workspace"}, Handler: capability.Handle(WorkspaceAdd),
			Description: "Ask a harness to add a workspace: connectionId, sourceId and input from project_workspace_sources, a required requestId (retry an uncertain outcome with the same one), optional projectId to put it in that group, confirmed=true only after the user agreed to the source's confirm text. Returns the destination (no paths), its group and existing.",
		},
	},
}

// ListOut is project_list.
type ListOut struct {
	Connections []contract.ConnectionSummary `json:"connections"`
	client.ProjectSummaries
}

// ListArgs is project_list.
type ListArgs struct {
	Archived string `json:"archived,omitempty" jsonschema:"false (default: active projects) | true (archived only) | all"`
}

func List(ctx context.Context, api *capability.API, a ListArgs) (ListOut, error) {
	ps, err := api.Client.ProjectSummariesArchived(ctx, a.Archived)
	if err != nil {
		return ListOut{}, err
	}
	cs, err := api.Client.Connections(ctx)
	if err != nil {
		return ListOut{}, err
	}
	connections := make([]contract.ConnectionSummary, 0, len(cs))
	for _, c := range cs {
		connections = append(connections, contract.SummarizeConnection(c, ""))
	}
	return ListOut{ProjectSummaries: ps, Connections: connections}, nil
}

// IDArgs names one Stage project.
type IDArgs struct {
	ID int64 `json:"id" jsonschema:"Stage project id (a merged id resolves)"`
}

func Show(ctx context.Context, api *capability.API, a IDArgs) (contract.ProjectSummary, error) {
	return api.Client.ProjectSummary(ctx, a.ID)
}

// CreateArgs is project_create.
type CreateArgs struct {
	Title string `json:"title" jsonschema:"the new project group's title"`
}

func Create(ctx context.Context, api *capability.API, a CreateArgs) (contract.ProjectSummary, error) {
	return api.Client.CreateProject(ctx, a.Title)
}

// EditArgs is project_edit (nil = unchanged).
type EditArgs struct {
	ID       int64   `json:"id" jsonschema:"Stage project id (a merged id resolves)"`
	Title    *string `json:"title,omitempty" jsonschema:"rename; omitted keeps the title"`
	Archived *bool   `json:"archived,omitempty" jsonschema:"true archives, false unarchives; omitted keeps it"`
}

func Edit(ctx context.Context, api *capability.API, a EditArgs) (contract.ProjectSummary, error) {
	p := client.Patch{}
	if a.Title != nil {
		p["title"] = *a.Title
	}
	if a.Archived != nil {
		p["archived"] = *a.Archived
	}
	if len(p) == 0 {
		return contract.ProjectSummary{}, errors.New("nothing to change: pass title or archived")
	}
	return api.Client.UpdateProject(ctx, a.ID, p)
}

// EventsOut is project_events.
type EventsOut struct {
	Events []contract.ProjectEvent `json:"events"`
}

func Events(ctx context.Context, api *capability.API, a IDArgs) (EventsOut, error) {
	es, err := api.Client.ProjectEvents(ctx, a.ID)
	if es == nil {
		es = []contract.ProjectEvent{}
	}
	return EventsOut{Events: es}, err
}

// GroupListArgs is project_group_list.
type GroupListArgs struct {
	Archived string `json:"archived,omitempty" jsonschema:"false (default: unarchived) | true | all"`
}

// GroupListOut is project_group_list.
type GroupListOut struct {
	Groups []contract.ProjectGroupSummary `json:"groups"`
}

func GroupList(ctx context.Context, api *capability.API, a GroupListArgs) (GroupListOut, error) {
	gs, err := api.Client.ProjectGroups(ctx, a.Archived)
	if gs == nil {
		gs = []contract.ProjectGroupSummary{}
	}
	return GroupListOut{Groups: gs}, err
}

// GroupIDArgs names one project group.
type GroupIDArgs struct {
	ID int64 `json:"id" jsonschema:"project group id (a project id or legacy alias)"`
}

func GroupShow(ctx context.Context, api *capability.API, a GroupIDArgs) (contract.ProjectGroupSummary, error) {
	return api.Client.ProjectGroup(ctx, a.ID)
}

// MembershipArgs names one exact workspace and where it goes.
type MembershipArgs struct {
	ConnectionID    int64  `json:"connectionId" jsonschema:"the workspace's connection from project_list destinations"`
	WorkspaceID     string `json:"workspaceId" jsonschema:"the exact workspace from project_list destinations"`
	TargetProjectID *int64 `json:"targetProjectId,omitempty" jsonschema:"the project group to move it into; omitted separates it into a new group titled after the workspace"`
}

func (a MembershipArgs) input(token string) contract.GroupEditInput {
	return contract.GroupEditInput{ConnectionID: a.ConnectionID, WorkspaceID: a.WorkspaceID, TargetProjectID: a.TargetProjectID, PreviewToken: token}
}

func MembershipPreview(ctx context.Context, api *capability.API, a MembershipArgs) (contract.GroupEdit, error) {
	return api.Client.EditProjectGroup(ctx, a.input(""))
}

// MembershipSetArgs is project_membership_set.
type MembershipSetArgs struct {
	MembershipArgs
	PreviewToken string `json:"previewToken" jsonschema:"previewToken from project_membership_preview with the same inputs; a changed preview fails, so preview again"`
}

func MembershipSet(ctx context.Context, api *capability.API, a MembershipSetArgs) (contract.GroupEdit, error) {
	if a.PreviewToken == "" {
		return contract.GroupEdit{}, errors.New("previewToken is required: call project_membership_preview first")
	}
	return api.Client.EditProjectGroup(ctx, a.input(a.PreviewToken))
}

var errNoConnection = errors.New("connectionId is required: choose a harness connection from harness_connections")

// WorkspaceSourcesArgs is project_workspace_sources.
type WorkspaceSourcesArgs struct {
	ConnectionID int64 `json:"connectionId" jsonschema:"the harness connection from harness_connections or project_list"`
}

// WorkspaceSourcesOut is whether the connection can add workspaces and how.
type WorkspaceSourcesOut struct {
	Availability execution.Availability      `json:"availability"`
	Sources      []execution.WorkspaceSource `json:"sources"`
}

func WorkspaceSources(ctx context.Context, api *capability.API, a WorkspaceSourcesArgs) (WorkspaceSourcesOut, error) {
	if a.ConnectionID <= 0 {
		return WorkspaceSourcesOut{}, errNoConnection
	}
	c, err := api.Client.Capabilities(ctx, a.ConnectionID)
	if err != nil {
		return WorkspaceSourcesOut{}, err
	}
	out := WorkspaceSourcesOut{Availability: c.Operations[execution.OpWorkspaceAdd], Sources: c.WorkspaceSources}
	if out.Sources == nil {
		out.Sources = []execution.WorkspaceSource{}
	}
	if !out.Availability.Available && out.Availability.Reason == "" {
		out.Availability.Reason = "This connection does not declare adding workspaces."
	}
	return out, nil
}

// WorkspaceAddArgs is project_workspace_add (ADR 0012).
type WorkspaceAddArgs struct {
	capability.CallerArgs
	ConnectionID int64          `json:"connectionId" jsonschema:"the harness connection that adds the workspace"`
	SourceID     string         `json:"sourceId" jsonschema:"a source id from project_workspace_sources"`
	Input        map[string]any `json:"input,omitempty" jsonschema:"input object matching the source's declared fields"`
	RequestID    string         `json:"requestId" jsonschema:"required key (at most 256 bytes); retry an uncertain outcome with the same requestId"`
	ProjectID    *int64         `json:"projectId,omitempty" jsonschema:"Stage project group to put the workspace in; omitted lets Stage group it"`
	Confirmed    bool           `json:"confirmed,omitempty" jsonschema:"true only after the user confirmed the source's confirm text"`
}

func WorkspaceAdd(ctx context.Context, api *capability.API, a WorkspaceAddArgs) (client.AddedWorkspace, error) {
	if a.ConnectionID <= 0 {
		return client.AddedWorkspace{}, errNoConnection
	}
	if strings.TrimSpace(a.RequestID) == "" {
		return client.AddedWorkspace{}, errors.New("requestId is required: reuse it only to retry the same request")
	}
	input := json.RawMessage("{}")
	if a.Input != nil {
		var err error
		if input, err = json.Marshal(a.Input); err != nil {
			return client.AddedWorkspace{}, err
		}
	}
	c, _, err := api.ResolveCaller(ctx, a.CallerArgs)
	if err != nil {
		return client.AddedWorkspace{}, err
	}
	return api.Client.AddWorkspace(ctx, a.ConnectionID, client.WorkspaceAdd{
		SourceID: a.SourceID, Input: input, RequestID: a.RequestID, ProjectID: a.ProjectID, Confirmed: a.Confirmed,
	}, c.Session)
}
