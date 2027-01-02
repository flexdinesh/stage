package agenttools

import (
	"fmt"
	"slices"
	"strings"

	"github.com/flexdinesh/stage/server/internal/capabilities"
)

// Profile selects the tools an MCP server lists (ADR 0028). Every MCP
// client loads each listed schema into context, so an agent that only
// works claimed tasks registers the runner profile.
type Profile string

const (
	// ProfileFull lists every tool (the default).
	ProfileFull Profile = "full"
	// ProfileRunner lists what a working agent needs: find, claim, read,
	// journal, leave steps for the user, ask, wait and report.
	ProfileRunner Profile = "runner"
)

// ProfileHeader selects the profile on an HTTP MCP request (also the
// profile query parameter).
const ProfileHeader = "Stage-MCP-Profile"

// RunnerTools are the runner profile's tools: each capability declares its
// own, the others are listed here. Asking the user is report_task with state
// needs_input; wait_task waits for the answer.
var RunnerTools = append([]string{
	"get_context", "list_ready", "claim_next", "get_task", "get_tree", "claim_task",
	"append_journal", "read_journal", "get_journal_entry",
	"set_work_details", "report_task", "release_task",
	"wait_task", "request_secret", "run_with_secret", "get_secret_request",
	"request_elevated_command", "get_elevated_command",
}, capabilities.RunnerTools()...)

// ParseProfile reads a profile name; empty is full.
func ParseProfile(v string) (Profile, error) {
	switch p := Profile(strings.TrimSpace(v)); p {
	case "", ProfileFull:
		return ProfileFull, nil
	case ProfileRunner:
		return p, nil
	}
	return "", fmt.Errorf("unknown MCP profile %q: want full or runner", v)
}

// lists reports whether p lists tool name.
func (p Profile) lists(name string) bool {
	return p != ProfileRunner || slices.Contains(RunnerTools, name)
}
