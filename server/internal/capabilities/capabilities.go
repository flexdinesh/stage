// Package capabilities is the registration point for the capabilities Stage
// ships (ADR 0049). The server, the CLI and the worker read this one list.
package capabilities

import (
	"encoding/json"
	"slices"

	"github.com/flexdinesh/stage/server/internal/capabilities/ask"
	"github.com/flexdinesh/stage/server/internal/capabilities/context"
	"github.com/flexdinesh/stage/server/internal/capabilities/exec"
	"github.com/flexdinesh/stage/server/internal/capabilities/harness"
	"github.com/flexdinesh/stage/server/internal/capabilities/journal"
	"github.com/flexdinesh/stage/server/internal/capabilities/machine"
	"github.com/flexdinesh/stage/server/internal/capabilities/note"
	"github.com/flexdinesh/stage/server/internal/capabilities/notify"
	"github.com/flexdinesh/stage/server/internal/capabilities/project"
	"github.com/flexdinesh/stage/server/internal/capabilities/schedule"
	"github.com/flexdinesh/stage/server/internal/capabilities/secret"
	"github.com/flexdinesh/stage/server/internal/capabilities/snippet"
	"github.com/flexdinesh/stage/server/internal/capabilities/task"
	"github.com/flexdinesh/stage/server/internal/capabilities/tree"
	"github.com/flexdinesh/stage/server/internal/capability"
)

var all = []capability.Capability{
	ask.Capability,
	context.Capability,
	exec.Capability,
	journal.Capability,
	note.Capability,
	notify.Capability,
	schedule.Capability,
	secret.Capability,
	snippet.Capability,
	task.Capability,
	tree.Capability,
	project.Capability,
	machine.Capability,
	harness.Capability,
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

// ToolCall is the MCP call (tool, args) as its operation takes it: an old name
// becomes the current one together with what its arguments meant, and arguments
// the operation refuses unread are an error. A tool of no capability is
// unchanged.
func ToolCall(tool string, args json.RawMessage) (string, json.RawMessage, error) {
	for _, c := range all {
		for _, op := range c.Operations {
			former := slices.Contains(op.Formerly, tool)
			if !former && c.Tool(op) != tool {
				continue
			}
			if former && op.FormerInput != nil {
				var err error
				if args, err = op.FormerInput(args); err != nil {
					return "", nil, err
				}
			}
			if op.Check != nil {
				if err := op.Check(args); err != nil {
					return "", nil, err
				}
			}
			return c.Tool(op), args, nil
		}
	}
	return tool, args, nil
}
