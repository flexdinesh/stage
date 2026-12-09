package agenttools_test

import (
	"os"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agenttools"
)

// The setup names the machine's CLI; on another name (Stage Dev) the
// snippet says the skill's `stage` means it.
func TestAgentSetupNamesTheCLI(t *testing.T) {
	s := agenttools.NewAgentSetup("")
	if s.CLI != "stage" || s.SkillCommand != "npx skills add flexdinesh/stage -g" || s.MCPCommand != "stage setup --mcp" || s.OpenCodeMCPCommand != "opencode mcp add stage -- stage mcp" {
		t.Fatalf("default: %+v", s)
	}
	if !strings.HasPrefix(s.Snippet, "## Stage (task queue)\n\n") || strings.Contains(s.Snippet, "on this machine the CLI is") {
		t.Fatalf("stage snippet:\n%s", s.Snippet)
	}
	for _, w := range []string{"`stage` skill", "`stage context`", "`stage task add --title TITLE --prompt PROMPT`", "`stage next --claim`", "`stage task done ID --summary TEXT`", "`stage task notes ID add --text TEXT`"} {
		if !strings.Contains(s.Snippet, w) {
			t.Errorf("snippet missing %q", w)
		}
	}

	dev := agenttools.NewAgentSetup("stage-dev")
	if dev.MCPCommand != "stage-dev setup --mcp" || dev.OpenCodeMCPCommand != "opencode mcp add stage -- stage-dev mcp" || dev.SkillCommand != s.SkillCommand {
		t.Fatalf("dev: %+v", dev)
	}
	for _, w := range []string{"The skill says `stage`; on this machine the CLI is `stage-dev`.", "`stage-dev next --claim`"} {
		if !strings.Contains(dev.Snippet, w) {
			t.Errorf("dev snippet missing %q:\n%s", w, dev.Snippet)
		}
	}
}

// skills/stage/SKILL.md is what `npx skills add flexdinesh/stage` installs:
// it needs frontmatter with the stage name and a description, and keeps the
// Run a tree section the tree prompt points agents at.
func TestSkillFile(t *testing.T) {
	b, err := os.ReadFile("../../../skills/stage/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	front, body, ok := strings.Cut(strings.TrimPrefix(s, "---\n"), "\n---\n")
	if !strings.HasPrefix(s, "---\n") || !ok {
		t.Fatalf("no frontmatter:\n%.200s", s)
	}
	if !strings.Contains(front, "\nname: stage\n") && !strings.HasPrefix(front, "name: stage\n") {
		t.Errorf("frontmatter name is not stage:\n%s", front)
	}
	if !strings.Contains(front, "\ndescription: ") {
		t.Errorf("frontmatter has no description:\n%s", front)
	}
	for _, w := range []string{"## Run a tree", "Coordinator (your harness can start sessions or subagents)", "Solo (no way to start sessions)"} {
		if !strings.Contains(body, w) {
			t.Errorf("skill missing %q", w)
		}
	}
	if strings.Contains(s, "{cli}") {
		t.Error("skill has a {cli} placeholder")
	}
}
