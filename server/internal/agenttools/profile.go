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
	// journal, leave steps for the user, ask, wait and report. Each capability
	// declares its own (Operation.Runner).
	ProfileRunner Profile = "runner"
)

// ProfileHeader selects the profile on an HTTP MCP request (also the
// profile query parameter).
const ProfileHeader = "Stage-MCP-Profile"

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
	return p != ProfileRunner || slices.Contains(capabilities.RunnerTools(), name)
}
