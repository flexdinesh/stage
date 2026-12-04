package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/install"
)

func writeSkill(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readSkill(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// An install refreshes outdated skills this CLI wrote, once per shared
// directory, and never creates a missing one.
func TestRefreshSkillsRewritesOutdated(t *testing.T) {
	env := Env{Home: t.TempDir()}
	cli := env.cliName()
	claude := filepath.Join(env.Home, ".claude/skills", cli, "SKILL.md")
	shared := filepath.Join(env.Home, ".agents/skills", cli, "SKILL.md")
	writeSkill(t, claude, "---\nname: "+cli+"\ndescription: old\n---\n\nold text\n")
	r := withSkillRefresh(env, &install.Result{OK: true, Notes: []string{}, Warnings: []string{}})
	if !r.OK || r.Code != 0 || len(r.Warnings) != 0 {
		t.Fatalf("result: %+v", r)
	}
	if !slices.Equal(r.Notes, []string{"Refreshed " + claude}) {
		t.Fatalf("notes: %q", r.Notes)
	}
	if readSkill(t, claude) != agenttools.Skill(cli) {
		t.Fatal("claude skill not rewritten")
	}
	if _, err := os.Stat(shared); !os.IsNotExist(err) {
		t.Fatalf("missing shared skill created: %v", err)
	}

	writeSkill(t, shared, "---\nname: "+cli+"\n---\nold\n")
	notes, warnings := refreshSkills(env)
	if !slices.Equal(notes, []string{"Refreshed " + shared}) || len(warnings) != 0 {
		t.Fatalf("shared: notes %q warnings %q", notes, warnings)
	}
	if readSkill(t, shared) != agenttools.Skill(cli) {
		t.Fatal("shared skill not rewritten")
	}
	if notes, warnings := refreshSkills(env); len(notes) != 0 || len(warnings) != 0 {
		t.Fatalf("current skills: notes %q warnings %q", notes, warnings)
	}
}

// A skill another CLI or the user wrote (other name) is left alone.
func TestRefreshSkillsKeepsOtherNames(t *testing.T) {
	env := Env{Home: t.TempDir()}
	cli := env.cliName()
	path := filepath.Join(env.Home, ".claude/skills", cli, "SKILL.md")
	other := "---\nname: " + cli + "-dev\n---\nmine\n"
	writeSkill(t, path, other)
	noFront := filepath.Join(env.Home, ".agents/skills", cli, "SKILL.md")
	writeSkill(t, noFront, "# no frontmatter\nname: "+cli+"\n")
	if notes, warnings := refreshSkills(env); len(notes) != 0 || len(warnings) != 0 {
		t.Fatalf("notes %q warnings %q", notes, warnings)
	}
	if readSkill(t, path) != other {
		t.Fatal("other-named skill rewritten")
	}
}

// A write failure is a warning; the install still succeeds.
func TestRefreshSkillsWriteFailureWarns(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions")
	}
	env := Env{Home: t.TempDir()}
	cli := env.cliName()
	path := filepath.Join(env.Home, ".claude/skills", cli, "SKILL.md")
	old := "---\nname: " + cli + "\n---\nold\n"
	writeSkill(t, path, old)
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	r := withSkillRefresh(env, &install.Result{OK: true, Message: "Installed", Notes: []string{}, Warnings: []string{}})
	if !r.OK || r.Code != 0 || r.Message != "Installed" || len(r.Notes) != 0 {
		t.Fatalf("result: %+v", r)
	}
	if len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], path) {
		t.Fatalf("warnings: %q", r.Warnings)
	}
	if readSkill(t, path) != old {
		t.Fatal("read-only skill changed")
	}
}

// A failed install touches no skill.
func TestFailedInstallSkipsSkillRefresh(t *testing.T) {
	env := Env{Home: t.TempDir()}
	cli := env.cliName()
	path := filepath.Join(env.Home, ".claude/skills", cli, "SKILL.md")
	old := "---\nname: " + cli + "\n---\nold\n"
	writeSkill(t, path, old)
	r := withSkillRefresh(env, &install.Result{Code: install.CodeVerify, Notes: []string{}, Warnings: []string{}})
	if len(r.Notes) != 0 || readSkill(t, path) != old {
		t.Fatalf("failed install refreshed: %+v", r)
	}
}
