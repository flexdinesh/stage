// Package capability is what every Stage capability is built from: the
// declaration, the API its operations run against, its MCP tools and the
// parts of its CLI command (ADR 0049). Package capabilities lists them.
package capability

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Capability is one top-level noun of Stage for agents and the CLI.
type Capability struct {
	// Name is the noun: `stage NAME`, the tools NAME_VERB and
	// docs/reference/NAME.md.
	Name string
	// Aliases are other names of the CLI command.
	Aliases []string
	// Summary is its line in `stage help`.
	Summary string
	// Help is `stage NAME --help`.
	Help string
	// Operations are everything it does, each declared once.
	Operations []Operation
	// Run is the CLI command; args follow the noun.
	Run func(ctx context.Context, cli CLI, args []string) error
}

// Operation is one thing a capability does, over the CLI, MCP and REST.
type Operation struct {
	// Verb names it: `stage NAME VERB` and the MCP tool NAME_VERB. A verb on a
	// part of the noun is two words: "group list" is `stage project group list`
	// and project_group_list.
	Verb string
	// Description is the MCP tool's: what it does, when to use it and when not.
	Description string
	Effect      Effect
	// Runner: the runner MCP profile lists it (ADR 0028).
	Runner bool
	// Route is the REST route it calls, as the router registers it.
	Route string
	// Formerly are its MCP tool's old names. They keep working, unlisted.
	Formerly []string
	// FormerInput is Translate(fn) when the tool took other arguments under its
	// old names: a call by one keeps its old meaning. Nil: the same arguments.
	FormerInput func(json.RawMessage) (json.RawMessage, error)
	// Check refuses raw arguments before anything parses or echoes them. Nil:
	// the input schema alone decides.
	Check func(json.RawMessage) error
	// Handler is Handle(fn): the typed function that runs it.
	Handler Handler
}

// Effect is what an operation does to Stage's data.
type Effect int

const (
	Read Effect = iota
	Write
	// Destructive cannot be undone.
	Destructive
)

func (e Effect) annotations() *mcp.ToolAnnotations {
	switch e {
	case Read:
		return &mcp.ToolAnnotations{ReadOnlyHint: true}
	case Destructive:
		destructive := true
		return &mcp.ToolAnnotations{DestructiveHint: &destructive}
	}
	return nil
}

// Tool is op's MCP tool name.
func (c Capability) Tool(op Operation) string {
	return c.Name + "_" + strings.ReplaceAll(op.Verb, " ", "_")
}

// AddTools registers c's operations that want lists as MCP tools over api.
func (c Capability) AddTools(s *mcp.Server, api *API, want func(tool string) bool) {
	for _, op := range c.Operations {
		if name := c.Tool(op); want(name) {
			op.Handler(s, api, &mcp.Tool{Name: name, Description: op.Description, Annotations: op.Effect.annotations()})
		}
	}
}

// Handler registers an operation as the given MCP tool.
type Handler func(*mcp.Server, *API, *mcp.Tool)

// Handle is fn's Handler: In is the tool's input schema, Out its result. types
// are the schemas of In's field types that need their own.
func Handle[In, Out any](fn func(context.Context, *API, In) (Out, error), types ...Schemas) Handler {
	return func(s *mcp.Server, api *API, tool *mcp.Tool) {
		tool.InputSchema = InputSchema[In](types...)
		AddTool(s, api, tool, func(ctx context.Context, in In) (Out, error) { return fn(ctx, api, in) })
	}
}

// Deleted confirms a delete.
type Deleted struct {
	Deleted bool  `json:"deleted"`
	ID      int64 `json:"id"`
}
