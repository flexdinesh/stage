package cli_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agenttools"
)

// stage setup installs the skill for detected agents (Claude Code and
// OpenCode here: codex is not on PATH), shrinks an old guide block to the
// pointer and registers MCP only with --mcp; --check writes nothing.
func TestSetupAgents(t *testing.T) {
	h := newHarness(t)
	h.home = t.TempDir()
	claudeMD := filepath.Join(h.home, ".claude", "CLAUDE.md")
	if err := os.MkdirAll(filepath.Dir(claudeMD), 0o755); err != nil {
		t.Fatal(err)
	}
	old := "# Mine\n\n<!-- stage:begin -->\n## stage (task queue)\n\nthe old full guide, afterMe and all\n<!-- stage:end -->\n"
	if err := os.WriteFile(claudeMD, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	claudeSkill := filepath.Join(h.home, ".claude", "skills", "stage", "SKILL.md")
	agentsSkill := filepath.Join(h.home, ".agents", "skills", "stage", "SKILL.md")

	code, stdout, _ := h.run("", "setup", "--check")
	if code != 1 || !strings.Contains(stdout, "missing ~/.claude/skills/stage/SKILL.md") || !strings.Contains(stdout, "old Stage block") {
		t.Fatalf("check before setup: %d\n%s", code, stdout)
	}
	if _, err := os.Stat(claudeSkill); err == nil {
		t.Fatal("--check wrote the skill")
	}

	code, stdout, stderr := h.run("", "setup")
	if code != 0 || len(h.execs) != 0 {
		t.Fatalf("setup: %d %v\n%s%s", code, h.execs, stdout, stderr)
	}
	skill := agenttools.Skill("stage")
	for _, path := range []string{claudeSkill, agentsSkill} {
		if b, err := os.ReadFile(path); err != nil || string(b) != skill {
			t.Fatalf("skill %s: %v", path, err)
		}
	}
	if b, _ := os.ReadFile(claudeMD); !strings.HasPrefix(string(b), "# Mine\n\n") || strings.Contains(string(b), "afterMe") || !strings.Contains(string(b), "`stage` skill") {
		t.Fatalf("instructions not shrunk:\n%s", b)
	}
	if _, err := os.Stat(filepath.Join(h.home, ".codex")); err == nil {
		t.Fatal("configured an undetected agent")
	}

	code, stdout, _ = h.run("", "setup", "--check", "--json")
	if r := decode[struct {
		Problems int `json:"problems"`
		Agents   []struct {
			Agent string `json:"agent"`
		} `json:"agents"`
	}](t, stdout); code != 0 || r.Problems != 0 || len(r.Agents) != 2 {
		t.Fatalf("check after setup: %d %s", code, stdout)
	}

	code, _, stderr = h.run("", "setup", "--claude", "--mcp")
	if code != 0 || len(h.execs) != 2 || h.execs[1][0] != "claude" || !strings.Contains(strings.Join(h.execs[1], " "), "stage -- /usr/local/bin/stage mcp") {
		t.Fatalf("setup --mcp: %d %v %s", code, h.execs, stderr)
	}

	h.execs = nil
	codexSkill := filepath.Join(h.home, ".agents", "skills", "stage", "SKILL.md")
	if err := os.Remove(codexSkill); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := h.run("", "setup", "skill", "--codex"); code != 0 || len(h.execs) != 0 {
		t.Fatalf("setup skill: %d", code)
	}
	if _, err := os.Stat(codexSkill); err != nil {
		t.Fatal("setup skill --codex did not write ~/.agents/skills", err)
	}
}

// The setup report groups rows under a heading per agent, labels every
// row, keeps the warn glyph off items with nothing to do, prints paths
// under home as ~/ (JSON keeps them absolute) and ends with next steps.
func TestSetupReport(t *testing.T) {
	h := newHarness(t)
	h.home = t.TempDir()

	code, stdout, _ := h.run("", "setup", "--check")
	if code != 1 || !strings.Contains(stdout, "✗ Claude Code\n") || !strings.Contains(stdout, "✗ OpenCode\n") ||
		!strings.Contains(stdout, "2 problem(s)") {
		t.Fatalf("check before setup: %d\n%s", code, stdout)
	}
	if steps := nextStepCommands(stdout); !slices.Equal(steps, []string{"stage setup", "stage setup --mcp"}) {
		t.Fatalf("next steps before setup: %q\n%s", steps, stdout)
	}

	if code, out, errOut := h.run("", "setup"); code != 0 {
		t.Fatalf("setup: %d\n%s%s", code, out, errOut)
	}
	code, stdout, _ = h.run("", "setup", "--check")
	if code != 0 {
		t.Fatalf("check after setup: %d\n%s", code, stdout)
	}
	row := func(label, value string) string { return fmt.Sprintf("  %-11s %s\n", label, value) }
	for _, want := range []string{
		"✓ stage ",
		row("cli", "/usr/local/bin/stage"),
		row("caller", "none here (agents get it from their harness)"),
		"✓ Claude Code\n" + row("skill", "~/.claude/skills/stage/SKILL.md") + row("pointer", "~/.claude/CLAUDE.md"),
		row("mcp", "not registered (optional)"),
		"✓ OpenCode\n" + row("skill", "~/.agents/skills/stage/SKILL.md"),
		row("pointer", "not needed (OpenCode loads the skill)"),
		row("mcp", "not set by stage setup (optional)"),
		"optional: stdio MCP for Claude Code",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("check after setup lacks %q:\n%s", want, stdout)
		}
	}
	for _, l := range strings.Split(stdout, "\n") {
		if strings.HasPrefix(l, "! ") || strings.HasPrefix(l, "✓  ") || strings.Contains(l, h.home) {
			t.Fatalf("check after setup: warn glyph, unlabeled row or absolute home path %q:\n%s", l, stdout)
		}
	}
	if steps := nextStepCommands(stdout); !slices.Equal(steps, []string{"stage setup --mcp"}) {
		t.Fatalf("next steps after setup: %q\n%s", steps, stdout)
	}

	code, stdout, _ = h.run("", "setup", "--check", "--json")
	type line struct{ Status, Detail string }
	r := decode[struct {
		Caller line
		Agents []struct {
			Agent                    string
			Skill, Instructions, MCP line
		}
	}](t, stdout)
	if code != 0 || r.Caller.Status != "info" || len(r.Agents) != 2 {
		t.Fatalf("json: %d %s", code, stdout)
	}
	claude, open := r.Agents[0], r.Agents[1]
	if claude.Skill.Detail != filepath.Join(h.home, ".claude", "skills", "stage", "SKILL.md") || claude.MCP.Status != "info" ||
		open.Agent != "OpenCode" || open.Instructions.Status != "info" || open.MCP.Status != "info" {
		t.Fatalf("json agents: %s", stdout)
	}
}

// nextStepCommands is the commands under "Next:".
func nextStepCommands(out string) []string {
	_, next, found := strings.Cut(out, "Next:\n")
	if !found {
		return nil
	}
	var cmds []string
	for _, l := range strings.Split(strings.TrimRight(next, "\n"), "\n") {
		cmd, _, _ := strings.Cut(strings.TrimSpace(l), "   ")
		cmds = append(cmds, cmd)
	}
	return cmds
}

func TestSkillNamesTheCLI(t *testing.T) {
	s := agenttools.Skill("stage-dev")
	if !strings.HasPrefix(s, "---\nname: stage-dev\ndescription: ") || !strings.Contains(s, "`stage-dev call NAME") || !strings.Contains(s, agenttools.Guide("stage-dev")) {
		t.Fatalf("skill:\n%s", s)
	}
	// Run a tree follows the guide: Copy for agent's tree prompt leans on it for coordinator and solo runs.
	_, run, ok := strings.Cut(s, agenttools.Guide("stage-dev"))
	if !ok || !strings.HasPrefix(run, "\n\n## Run a tree\n") || !strings.HasSuffix(run, "\n") {
		t.Fatalf("Run a tree section after the guide:\n%s", run)
	}
	for _, w := range []string{"Coordinator (your harness can start sessions or subagents)", "Solo (no way to start sessions)", "stage-dev tree show ID --brief", "stage-dev next --tree ID --claim", "attach_session"} {
		if !strings.Contains(run, w) {
			t.Errorf("Run a tree missing %q", w)
		}
	}
	if strings.Contains(s, "{cli}") {
		t.Error("skill still has a {cli} placeholder")
	}
}
