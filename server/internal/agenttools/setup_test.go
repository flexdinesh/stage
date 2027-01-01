package agenttools_test

import (
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agenttools"
)

// The setup names the machine's CLI, and the snippet its skill. The snippet
// names no command: users paste it once, and it must not go stale.
func TestAgentSetupNamesTheCLI(t *testing.T) {
	s := agenttools.NewAgentSetup("")
	if s.CLI != "stage" || s.SkillCommand != "npx skills add flexdinesh/stage -g" || s.MCPCommand != "stage setup --mcp" || s.OpenCodeMCPCommand != "opencode mcp add stage -- stage mcp" {
		t.Fatalf("default: %+v", s)
	}
	for _, w := range []string{"## Stage (tasks for future sessions)\n\n", "only when I ask you to create or manage Stage tasks, or to work one", "Create tasks on your own only when I have told you to", "Do not check Stage for other requests", "load the `stage` skill"} {
		if !strings.Contains(s.Snippet, w) {
			t.Errorf("snippet missing %q", w)
		}
	}
	if strings.Contains(s.Snippet, "`stage ") {
		t.Errorf("snippet names a command:\n%s", s.Snippet)
	}

	dev := agenttools.NewAgentSetup("stage-dev")
	if dev.MCPCommand != "stage-dev setup --mcp" || dev.OpenCodeMCPCommand != "opencode mcp add stage -- stage-dev mcp" || !strings.Contains(dev.Snippet, "load the `stage-dev` skill") {
		t.Fatalf("dev: %+v", dev)
	}
}
