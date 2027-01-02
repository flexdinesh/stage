// Package snippet is the snippet capability (docs/reference/snippet.md):
// saved prompt text, global or for one project.
package snippet

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// Capability declares snippet.
var Capability = capability.Capability{
	Name:    "snippet",
	Aliases: []string{"snippets"},
	Summary: "saved prompt text, global or for one project",
	Help:    help,
	Run:     run,
	Operations: []capability.Operation{
		{
			Verb: "list", Effect: capability.Read,
			Route: "GET /api/snippets", Formerly: []string{"list_snippets"}, Handler: capability.Handle(List),
			Description: "List saved prompt snippets (global first): id, name, body, projectId.",
		},
		{
			Verb: "show", Effect: capability.Read,
			Route: "GET /api/snippets/{id}", Formerly: []string{"get_snippet"}, Handler: capability.Handle(Show),
			Description: "Read a snippet by id.",
		},
		{
			Verb: "create", Effect: capability.Write,
			Route: "POST /api/snippets", Formerly: []string{"create_snippet"}, Handler: capability.Handle(Create),
			Description: "Create a prompt snippet: unique name, body, optional projectId scope (omitted = global).",
		},
		{
			Verb: "edit", Effect: capability.Write,
			Route: "PATCH /api/snippets/{id}", Formerly: []string{"update_snippet"}, Handler: capability.Handle(Edit),
			Description: "Edit a snippet's name, body or projectId (null makes it global). Omitted fields keep their value.",
		},
		{
			Verb: "delete", Effect: capability.Destructive,
			Route: "DELETE /api/snippets/{id}", Formerly: []string{"delete_snippet"}, Handler: capability.Handle(Delete),
			Description: "Delete a snippet.",
		},
	},
}

// ListOut is snippet_list.
type ListOut struct {
	Snippets []contract.Snippet `json:"snippets"`
}

func List(ctx context.Context, api *capability.API, _ struct{}) (ListOut, error) {
	sns, err := api.Client.Snippets(ctx)
	if sns == nil {
		sns = []contract.Snippet{}
	}
	return ListOut{Snippets: sns}, err
}

// IDArgs names one snippet.
type IDArgs struct {
	ID int64 `json:"id" jsonschema:"snippet id from snippet_list"`
}

func Show(ctx context.Context, api *capability.API, a IDArgs) (contract.Snippet, error) {
	return api.Client.Snippet(ctx, a.ID)
}

// CreateArgs is snippet_create.
type CreateArgs struct {
	Name      string `json:"name" jsonschema:"unique snippet name"`
	Body      string `json:"body" jsonschema:"the prompt text"`
	ProjectID *int64 `json:"projectId,omitempty" jsonschema:"scope to a Stage project; omitted = global"`
}

func Create(ctx context.Context, api *capability.API, a CreateArgs) (contract.Snippet, error) {
	p := client.Patch{"name": a.Name, "body": a.Body}
	if a.ProjectID != nil {
		p["projectId"] = *a.ProjectID
	}
	return api.Client.CreateSnippet(ctx, p)
}

// EditArgs is snippet_edit (omitted = unchanged).
type EditArgs struct {
	ID        int64                    `json:"id"`
	Name      *string                  `json:"name,omitempty"`
	Body      *string                  `json:"body,omitempty"`
	ProjectID contract.Optional[int64] `json:"projectId,omitzero" jsonschema:"scope to a Stage project; null makes it global"`
}

func Edit(ctx context.Context, api *capability.API, a EditArgs) (contract.Snippet, error) {
	p := client.Patch{}
	if a.Name != nil {
		p["name"] = *a.Name
	}
	if a.Body != nil {
		p["body"] = *a.Body
	}
	if a.ProjectID.Set {
		p["projectId"] = a.ProjectID.Ptr()
	}
	return api.Client.UpdateSnippet(ctx, a.ID, p)
}

func Delete(ctx context.Context, api *capability.API, a IDArgs) (capability.Deleted, error) {
	err := api.Client.DeleteSnippet(ctx, a.ID)
	return capability.Deleted{Deleted: err == nil, ID: a.ID}, err
}
