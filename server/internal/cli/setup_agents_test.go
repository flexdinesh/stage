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

// stage setup prints how to set up agents (the skill through npx skills and
// the instructions snippet) and writes neither; it registers MCP only with
// --mcp; --check prints only the check.
func TestSetupAgents(t *testing.T) {
	h := newHarness(t)
	h.home = t.TempDir()
	claudeMD := filepath.Join(h.home, ".claude", "CLAUDE.md")
	if err := os.MkdirAll(filepath.Dir(claudeMD), 0o755); err != nil {
		t.Fatal(err)
	}
	mine := "# Mine\n"
	if err := os.WriteFile(claudeMD, []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := h.run("", "setup")
	if code != 0 || len(h.execs) != 0 {
		t.Fatalf("setup: %d %v\n%s%s", code, h.execs, stdout, stderr)
	}
	for _, w := range []string{"Set up your agents on this machine", agenttools.SkillCommand, "## Stage (tasks for future sessions)", "stage task done ID --summary TEXT", "stage setup --mcp", "opencode mcp add stage -- stage mcp"} {
		if !strings.Contains(stdout, w) {
			t.Errorf("setup output missing %q:\n%s", w, stdout)
		}
	}
	for _, path := range []string{
		filepath.Join(h.home, ".claude", "skills"),
		filepath.Join(h.home, ".agents"),
		filepath.Join(h.home, ".codex"),
	} {
		if _, err := os.Stat(path); err == nil {
			t.Fatalf("setup wrote %s", path)
		}
	}
	if b, _ := os.ReadFile(claudeMD); string(b) != mine {
		t.Fatalf("setup changed CLAUDE.md:\n%s", b)
	}

	code, stdout, _ = h.run("", "setup", "--check")
	if code != 0 || strings.Contains(stdout, "## Stage (tasks for future sessions)") {
		t.Fatalf("check: %d\n%s", code, stdout)
	}

	code, stdout, _ = h.run("", "setup", "--json")
	if r := decode[struct {
		Problems int `json:"problems"`
		Agents   []struct {
			Agent string `json:"agent"`
		} `json:"agents"`
	}](t, stdout); code != 0 || r.Problems != 0 || len(r.Agents) != 2 {
		t.Fatalf("setup --json: %d %s", code, stdout)
	}

	code, _, stderr = h.run("", "setup", "--claude", "--mcp")
	if code != 0 || len(h.execs) != 2 || h.execs[1][0] != "claude" || !strings.Contains(strings.Join(h.execs[1], " "), "stage -- /usr/local/bin/stage mcp") {
		t.Fatalf("setup --mcp: %d %v %s", code, h.execs, stderr)
	}
}

// The setup report groups rows under a heading per agent, labels every
// row, keeps the warn glyph off items with nothing to do, prints paths
// under home as ~/ (JSON keeps them absolute) and ends with next steps.
func TestSetupReport(t *testing.T) {
	h := newHarness(t)
	h.home = t.TempDir()

	code, stdout, _ := h.run("", "setup", "--check")
	if code != 0 {
		t.Fatalf("check: %d\n%s", code, stdout)
	}
	row := func(label, value string) string { return fmt.Sprintf("  %-11s %s\n", label, value) }
	for _, want := range []string{
		"✓ stage ",
		row("cli", "/usr/local/bin/stage"),
		row("caller", "none here (agents get it from their harness)"),
		"✓ Claude Code\n" + row("mcp", "not registered (optional)"),
		"✓ OpenCode\n" + row("mcp", "not set by stage setup (optional)"),
		"optional: stdio MCP for Claude Code",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("check lacks %q:\n%s", want, stdout)
		}
	}
	for _, gone := range []string{"skill ", "pointer "} {
		if strings.Contains(stdout, "  "+gone) {
			t.Fatalf("check still has a %q row:\n%s", gone, stdout)
		}
	}
	for _, l := range strings.Split(stdout, "\n") {
		if strings.HasPrefix(l, "! ") || strings.HasPrefix(l, "✓  ") || strings.Contains(l, h.home) {
			t.Fatalf("check: warn glyph, unlabeled row or absolute home path %q:\n%s", l, stdout)
		}
	}
	if steps := nextStepCommands(stdout); !slices.Equal(steps, []string{agenttools.SkillCommand, "stage setup --mcp"}) {
		t.Fatalf("next steps: %q\n%s", steps, stdout)
	}

	code, stdout, _ = h.run("", "setup", "--check", "--json")
	type line struct{ Status, Detail string }
	r := decode[struct {
		Caller line
		Agents []struct {
			Agent string
			MCP   line
		}
	}](t, stdout)
	if code != 0 || r.Caller.Status != "info" || len(r.Agents) != 2 {
		t.Fatalf("json: %d %s", code, stdout)
	}
	if claude, open := r.Agents[0], r.Agents[1]; claude.MCP.Status != "info" || open.Agent != "OpenCode" || open.MCP.Status != "info" {
		t.Fatalf("json agents: %s", stdout)
	}
	if strings.Contains(stdout, `"skill"`) || strings.Contains(stdout, `"instructions"`) {
		t.Fatalf("json still reports skill or instructions: %s", stdout)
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
