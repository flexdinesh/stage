package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/install"
)

func guideEnv(t *testing.T) (Env, *bytes.Buffer) {
	t.Helper()
	var out, errOut bytes.Buffer
	return Env{Home: t.TempDir(), Stdout: &out, Stderr: &errOut, Getenv: func(string) string { return "" }}, &out
}

func okResult(previous string) *install.Result {
	return &install.Result{OK: true, Message: "Installed", Previous: previous, Notes: []string{}, Warnings: []string{}}
}

// A fresh install tells the user how to set up agents: the skill through
// npx skills and the snippet to add; an update asks to make sure.
func TestFinishInstallPrintsGuide(t *testing.T) {
	env, out := guideEnv(t)
	if err := finishInstall(env, false, okResult("")); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	for _, w := range []string{"Set up your agents on this machine", agenttools.SkillCommand, "~/.claude/CLAUDE.md or ~/.codex/AGENTS.md", "## Stage (tasks for future sessions)", "stage next --claim", "stage setup --mcp"} {
		if !strings.Contains(s, w) {
			t.Errorf("fresh install output missing %q:\n%s", w, s)
		}
	}

	env, out = guideEnv(t)
	if err := finishInstall(env, false, okResult("0.9.0")); err != nil {
		t.Fatal(err)
	}
	s = out.String()
	for _, w := range []string{
		"Make sure your agents on this machine are set up",
		agenttools.SkillCommand,
		agenttools.SkillUpdateCommand,
		"Run stage setup and copy the “## Stage (tasks for future sessions)” block.",
		"Paste it into ~/.claude/CLAUDE.md (Claude Code)",
		"or ~/.codex/AGENTS.md (Codex).",
		"stage setup --mcp (optional)",
	} {
		if !strings.Contains(s, w) {
			t.Errorf("update output missing %q:\n%s", w, s)
		}
	}
	if strings.Contains(s, "stage next --claim") {
		t.Errorf("update output repeats the snippet:\n%s", s)
	}
}

// --json prints only the result; a failed install prints no guide.
func TestFinishInstallQuietGuide(t *testing.T) {
	env, out := guideEnv(t)
	if err := finishInstall(env, true, okResult("")); err != nil {
		t.Fatal(err)
	}
	var r install.Result
	if err := json.Unmarshal(out.Bytes(), &r); err != nil || !r.OK {
		t.Fatalf("json output: %v\n%s", err, out)
	}

	env, out = guideEnv(t)
	_ = finishInstall(env, false, &install.Result{Code: install.CodeVerify, Message: "invalid release", Notes: []string{}, Warnings: []string{}})
	if strings.Contains(out.String(), agenttools.SkillCommand) {
		t.Fatalf("failed install printed the guide:\n%s", out)
	}
}

// An install leaves a skill on disk alone: Stage no longer writes skills.
func TestFinishInstallLeavesSkills(t *testing.T) {
	env, _ := guideEnv(t)
	path := filepath.Join(env.Home, ".claude", "skills", "stage", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	old := "---\nname: stage\n---\nold\n"
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := finishInstall(env, false, okResult("0.9.0")); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != old {
		t.Fatalf("skill changed: %q %v", b, err)
	}
}
