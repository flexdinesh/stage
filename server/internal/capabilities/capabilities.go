// Package capabilities is the registration point for the capabilities Stage
// ships (ADR 0049). The server, the CLI and the worker read this one list.
package capabilities

import (
	"slices"

	"github.com/flexdinesh/stage/server/internal/capabilities/journal"
	"github.com/flexdinesh/stage/server/internal/capabilities/note"
	"github.com/flexdinesh/stage/server/internal/capabilities/schedule"
	"github.com/flexdinesh/stage/server/internal/capabilities/snippet"
	"github.com/flexdinesh/stage/server/internal/capabilities/tree"
	"github.com/flexdinesh/stage/server/internal/capability"
)

var all = []capability.Capability{
	journal.Capability,
	note.Capability,
	schedule.Capability,
	snippet.Capability,
	tree.Capability,
}

// All lists the capabilities.
func All() []capability.Capability { return slices.Clone(all) }

// Command is the capability whose CLI command is name.
func Command(name string) (capability.Capability, bool) {
	for _, c := range all {
		if c.Name == name || slices.Contains(c.Aliases, name) {
			return c, true
		}
	}
	return capability.Capability{}, false
}

// RunnerTools are the MCP tools the runner profile lists.
func RunnerTools() []string {
	var out []string
	for _, c := range all {
		for _, op := range c.Operations {
			if op.Runner {
				out = append(out, c.Tool(op))
			}
		}
	}
	return out
}

// FormerTools maps the old names of renamed MCP tools to the current ones.
func FormerTools() map[string]string {
	out := map[string]string{}
	for _, c := range all {
		for _, op := range c.Operations {
			for _, old := range op.Formerly {
				out[old] = c.Tool(op)
			}
		}
	}
	return out
}
