package agentskill

import (
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

var update = flag.Bool("update", false, "rewrite skills/stage/SKILL.md")

const repoSkill = "../../../skills/stage/SKILL.md"

// npx skills installs the repository's copy, so it is the same file Stage
// writes. Regenerate it with: go test ./internal/agentskill -update
func TestRepositorySkill(t *testing.T) {
	want := File("stage")
	if *update {
		if err := os.WriteFile(repoSkill, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(repoSkill)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Error("skills/stage/SKILL.md is not the generated skill: run go test ./internal/agentskill -update")
	}
}

// Agents skip a skill whose frontmatter does not parse, or whose name is not
// its folder's, and cut descriptions over 1024 characters.
func TestFile(t *testing.T) {
	for _, cli := range []string{"stage", "stage-dev", "My_Stage.2"} {
		text := File(cli)
		if !Untouched(text) || Untouched(strings.Replace(text, "Never install it.", "Install it.", 1)) || Untouched(text+"\n") {
			t.Errorf("%s: the hash does not tell an edit", cli)
		}
		front, _, _ := strings.Cut(text, "\n---\n")
		_, desc, _ := strings.Cut(front, "\ndescription: ")
		desc, _, _ = strings.Cut(desc, "\n")
		if desc == "" || strings.Contains(desc, ": ") || strings.Contains(desc, " #") || utf8.RuneCountInString(desc) > 1024 {
			t.Errorf("%s: invalid plain YAML description: %s", cli, desc)
		}
		if strings.Contains(text, "{cli}") || !strings.Contains(text, "`"+cli+" guide`") {
			t.Errorf("%s: does not point at its guide:\n%s", cli, text)
		}
	}
	if Name("My_Stage.2") != "my-stage-2" {
		t.Errorf("name: %s", Name("My_Stage.2"))
	}
}

// machine is a home with the named agent folders and Stage's manager on it.
func machine(t *testing.T, cli string, agents ...string) *Manager {
	t.Helper()
	m := &Manager{Home: t.TempDir(), CLI: cli}
	m.Record = filepath.Join(m.Home, ".local/lib/stage/skill.json")
	for _, a := range agents {
		mkdir(t, filepath.Join(m.Home, a))
	}
	return m
}

func mkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	mkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

func wantStatus(t *testing.T, st *State, want string) {
	t.Helper()
	if st == nil || st.Status != want {
		t.Fatalf("status: %+v, want %s", st, want)
	}
}

func (m *Manager) claude() string {
	return filepath.Join(m.Home, ".claude/skills", Name(m.CLI), "SKILL.md")
}
func (m *Manager) shared() string {
	return filepath.Join(m.Home, ".agents/skills", Name(m.CLI), "SKILL.md")
}

// Only the folders of agents found here get the skill, each once its agent
// appears.
func TestSyncFollowsAgents(t *testing.T) {
	m := machine(t, "stage")
	wantStatus(t, m.Sync(), StatusNone)
	if entries, _ := os.ReadDir(m.Home); len(entries) != 0 {
		t.Fatalf("wrote without agents: %v", entries)
	}
	mkdir(t, filepath.Join(m.Home, ".claude"))
	wantStatus(t, m.Sync(), StatusCurrent)
	if read(t, m.claude()) != File("stage") || read(t, m.shared()) != "" {
		t.Fatal("want Claude Code's folder only")
	}
	m.Has = func(c string) bool { return c == "codex" }
	st := m.Sync()
	wantStatus(t, st, StatusCurrent)
	if read(t, m.shared()) != File("stage") || len(st.Places) != 2 || !slices.Equal(st.Places[1].Agents, []string{"codex"}) {
		t.Fatalf("codex: %+v", st)
	}
}

// Stage replaces only what it can prove nobody changed.
func TestSyncUpdatesAndKeepsEdits(t *testing.T) {
	m := machine(t, "stage", ".claude", ".codex")
	// An older version's copy: the hash covers its own text.
	old := strings.Replace(File("stage"), "Never install it.", "Ask the user.", 1)
	before, rest, _ := strings.Cut(old, hashKey)
	_, after, _ := strings.Cut(rest, "\n")
	old = before + hashKey + digest(before+after) + "\n" + after
	if !Untouched(old) {
		t.Fatal("bad fixture")
	}
	write(t, m.claude(), old)
	write(t, m.shared(), "my own notes")
	st := m.Sync()
	wantStatus(t, st, StatusEdited)
	if read(t, m.claude()) != File("stage") || read(t, m.shared()) != "my own notes" {
		t.Fatal("want the old copy updated and the edited one kept")
	}

	st, err := m.Do(ActionInstall)
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, st, StatusCurrent)
	if read(t, m.shared()) != File("stage") || read(t, m.shared()+".edited") != "my own notes" {
		t.Fatal("want the skill, and the edited copy beside it")
	}
	write(t, m.shared(), "again")
	if _, err := m.Do(ActionRemove); err != nil {
		t.Fatal(err)
	}
	if read(t, m.shared()) != "" || read(t, m.shared()+".edited") != "my own notes" || read(t, m.shared()+".edited-2") != "again" {
		t.Fatal("removing lost an edited copy")
	}
}

// A removal sticks, by command or by hand, until Install.
func TestRemovedStaysAway(t *testing.T) {
	for name, remove := range map[string]func(*Manager) error{
		"command": func(m *Manager) error { _, err := m.Do(ActionRemove); return err },
		"by hand": func(m *Manager) error { return os.RemoveAll(filepath.Dir(m.claude())) },
	} {
		t.Run(name, func(t *testing.T) {
			m := machine(t, "stage", ".claude")
			wantStatus(t, m.Sync(), StatusCurrent)
			if err := remove(m); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				wantStatus(t, m.Sync(), StatusRemoved)
			}
			if _, err := os.Stat(filepath.Dir(m.claude())); err == nil {
				t.Fatal("the folder is back")
			}
			if _, err := m.Do(ActionInstall); err != nil {
				t.Fatal(err)
			}
			wantStatus(t, m.Sync(), StatusCurrent)
		})
	}
}

// npx skills writes ~/.agents/skills and links ~/.claude/skills to it. Stage
// takes over its published skill through the link, and removes only the link.
func TestSyncThroughNpxLink(t *testing.T) {
	m := machine(t, "stage", ".claude", ".codex")
	write(t, m.shared(), File("stage"))
	mkdir(t, filepath.Join(m.Home, ".claude/skills"))
	if err := os.Symlink("../../.agents/skills/stage", filepath.Dir(m.claude())); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, m.Sync(), StatusCurrent)
	if st, err := os.Lstat(filepath.Dir(m.claude())); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link is gone: %v %v", st, err)
	}
	wantStatus(t, must(m.Do(ActionRemove)), StatusRemoved)
	if _, err := os.Lstat(filepath.Dir(m.claude())); err == nil || read(t, m.shared()) != "" {
		t.Fatal("not removed")
	}
}

func must(st *State, err error) *State {
	if err != nil {
		panic(err)
	}
	return st
}

// The skill is named after the CLI: another Stage's copy is not touched, and
// a renamed CLI takes its own along.
func TestNamesFollowTheCLI(t *testing.T) {
	m := machine(t, "stage-dev", ".claude")
	other := filepath.Join(m.Home, ".claude/skills/stage/SKILL.md")
	write(t, other, File("stage"))
	wantStatus(t, m.Sync(), StatusCurrent)
	m.CLI = "stagex"
	wantStatus(t, m.Sync(), StatusCurrent)
	if _, err := os.Stat(filepath.Join(m.Home, ".claude/skills/stage-dev")); err == nil {
		t.Error("the old name is still there")
	}
	if read(t, other) != File("stage") || read(t, m.claude()) != File("stagex") {
		t.Error("want both skills")
	}
}

func TestProblemSaysHowToFixIt(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes anywhere")
	}
	m := machine(t, "stage", ".claude/skills")
	dir := filepath.Join(m.Home, ".claude/skills")
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	st := m.Sync()
	wantStatus(t, st, StatusFailed)
	p := st.Places[0].Problem
	if p == nil || p.Summary != "no permission to write" || !strings.Contains(p.Message, "~/.claude/skills") || strings.Contains(p.Message, m.Home) {
		t.Fatalf("problem: %+v", p)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, m.Sync(), StatusCurrent)
}

// A process that is not the installed version leaves the files alone.
func TestUnmanagedWritesNothing(t *testing.T) {
	m := machine(t, "stage", ".claude")
	m.Managed = func() bool { return false }
	if m.Sync() != nil || m.State() != nil || read(t, m.claude()) != "" {
		t.Fatal("an unmanaged build wrote the skill")
	}
}

func TestUninstall(t *testing.T) {
	m := machine(t, "stage", ".claude", ".codex")
	m.Sync()
	write(t, m.shared(), "mine")
	drop := m.Uninstall()
	if err := os.RemoveAll(filepath.Dir(m.Record)); err != nil {
		t.Fatal(err)
	}
	if kept := drop(); !slices.Equal(kept, []string{filepath.Dir(m.shared())}) || read(t, m.claude()) != "" || read(t, m.shared()) != "mine" {
		t.Fatalf("kept %v", kept)
	}
}
