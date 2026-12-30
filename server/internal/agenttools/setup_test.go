package agenttools_test

import (
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/agenttools"
)

// The setup names the machine's CLI; on another name (Stage Dev) the
// snippet says the skill's `stage` means it.
func TestAgentSetupNamesTheCLI(t *testing.T) {
	s := agenttools.NewAgentSetup("")
	if s.CLI != "stage" || s.SkillCommand != "npx skills add flexdinesh/stage -g" || s.MCPCommand != "stage setup --mcp" || s.OpenCodeMCPCommand != "opencode mcp add stage -- stage mcp" {
		t.Fatalf("default: %+v", s)
	}
	if !strings.HasPrefix(s.Snippet, "## Stage (tasks for future sessions)\n\n") || strings.Contains(s.Snippet, "on this machine the CLI is") {
		t.Fatalf("stage snippet:\n%s", s.Snippet)
	}
	for _, w := range []string{"only when I ask you to create or manage Stage tasks, or to work one", "Create tasks on your own only when I have told you to", "Do not check Stage for other requests", "`stage` skill", "`stage context`", "`stage task add --title TITLE --prompt PROMPT`", "`stage next --claim`", "`stage task done ID --summary TEXT`", "`stage task journal ID add --text TEXT`"} {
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
	_, desc, ok := strings.Cut(front, "\ndescription: ")
	desc, _, _ = strings.Cut(desc, "\n")
	if !ok || desc == "" {
		t.Errorf("frontmatter has no description:\n%s", front)
	}
	// An unquoted YAML value cannot hold ": "; agents skip skills whose
	// frontmatter does not parse, and descriptions over 1024 characters.
	if strings.Contains(desc, ": ") || utf8.RuneCountInString(desc) > 1024 {
		t.Errorf("frontmatter description is not a valid plain value:\n%s", desc)
	}
	if !strings.Contains(desc, "Do not use it for the work in this session") {
		t.Errorf("description does not say when to leave Stage alone:\n%s", desc)
	}
	for _, w := range []string{"## Run a tree", "Coordinator (your harness can start sessions or subagents)", "Solo (no way to start sessions)"} {
		if !strings.Contains(body, w) {
			t.Errorf("skill missing %q", w)
		}
	}
	_, when, ok := strings.Cut(agenttools.Guide("stage"), "When to use Stage\n")
	when, _, _ = strings.Cut(when, "\n\n")
	if !ok || !strings.Contains(when, "Create tasks only when the user asks, or has instructed you to create them on your own.") || !strings.Contains(when, "For any other request, leave Stage alone") {
		t.Errorf("guide does not say when to use Stage:\n%s", when)
	}
	if !strings.Contains(body, "## When to use Stage\n\n"+when+"\n") {
		t.Error("the skill and the guide differ on when to use Stage")
	}
	if strings.Contains(s, "{cli}") {
		t.Error("skill has a {cli} placeholder")
	}
}
