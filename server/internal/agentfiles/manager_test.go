package agentfiles

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	claudeFile   = ".claude/CLAUDE.md"
	codexFile    = ".codex/AGENTS.md"
	openCodeFile = ".config/opencode/AGENTS.md"
)

func on(text string) Wanted { return Wanted{On: true, Text: Compose(text, "")} }

// newHome is a home with these files; "-> x" is a link to x, a path ending in
// / an empty folder.
func newHome(t *testing.T, files map[string]string) (*Manager, string) {
	t.Helper()
	home := t.TempDir()
	for name, text := range files {
		put(t, home, name, text)
	}
	return manager(t, home), home
}

func manager(t *testing.T, home string) *Manager {
	t.Helper()
	return &Manager{Home: home, Record: filepath.Join(t.TempDir(), "data", RecordFile)}
}

func put(t *testing.T, home, name, text string) {
	t.Helper()
	path := filepath.Join(home, name)
	err := os.MkdirAll(filepath.Dir(path), 0o755)
	if strings.HasSuffix(name, "/") {
		err = os.MkdirAll(path, 0o755)
	} else if to, ok := strings.CutPrefix(text, "-> "); ok {
		err = errors.Join(err, os.Symlink(to, path))
	} else {
		err = errors.Join(err, os.WriteFile(path, []byte(text), 0o644))
	}
	if err != nil {
		t.Fatal(err)
	}
}

// tree is everything in home: modes, contents and link targets.
func tree(t *testing.T, home string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(home, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		what := st.Mode().String()
		if st.Mode().IsRegular() {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			what += " " + st.ModTime().String() + " " + string(b)
		} else if st.Mode()&fs.ModeSymlink != 0 {
			to, err := os.Readlink(path)
			if err != nil {
				return err
			}
			what += " -> " + to
		}
		out[strings.TrimPrefix(path, home)] = what
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameTree(t *testing.T, home string, want map[string]string) {
	t.Helper()
	if got := tree(t, home); !maps.Equal(got, want) {
		t.Fatalf("home changed:\n got %q\nwant %q", got, want)
	}
}

func wantFile(t *testing.T, home, name, text string) {
	t.Helper()
	if b, err := os.ReadFile(filepath.Join(home, name)); err != nil || string(b) != text {
		t.Fatalf("%s: %q %v, want %q", name, b, err, text)
	}
}

func file(t *testing.T, st *State, agent string) File {
	t.Helper()
	for _, f := range st.Files {
		if f.Agent == agent {
			return f
		}
	}
	return File{}
}

func wantStatus(t *testing.T, st *State, agent, status string) File {
	t.Helper()
	f := file(t, st, agent)
	if f.Status != status {
		t.Fatalf("%s is %+v, want %s", agent, f, status)
	}
	return f
}

func use(t *testing.T, m *Manager, w Wanted, agent string) *State {
	t.Helper()
	st, err := m.Use(w, agent)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// TestOnChangeOff: whatever was there before is there again after turning the
// instructions on, changing them and turning them off.
func TestOnChangeOff(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"nothing":   {".claude/": "", ".codex/": ""},
		"own":       {claudeFile: "mine", codexFile: "my codex", openCodeFile: "my opencode"},
		"links":     {"dotfiles/claude.md": "linked", claudeFile: "-> ../dotfiles/claude.md", codexFile: "-> nowhere"},
		"empty":     {claudeFile: "", codexFile: " \n"},
		"same text": {claudeFile: "one\r\n\n", codexFile: "one"},
		"backups":   {claudeFile: "mine", claudeFile + ".before-stage": "older", claudeFile + ".before-stage-2": "-> gone"},
	} {
		t.Run(name, func(t *testing.T) {
			m, home := newHome(t, files)
			m.Has = func(command string) bool { return command == "opencode" } // its folder is Stage's to make
			before := tree(t, home)
			m.Apply(on("one"))
			for _, agent := range []string{"claude", "codex", "opencode"} {
				if file(t, m.State(), agent).Status != "" {
					wantStatus(t, use(t, m, on("one"), agent), agent, StatusCurrent)
				}
			}
			for _, f := range m.Apply(on("two")).Files {
				if f.Status != StatusCurrent {
					t.Fatalf("after a change: %+v", f)
				}
				wantFile(t, home, strings.TrimPrefix(f.Path, "~/"), "two\n")
			}
			if st := m.Apply(Wanted{}); len(st.Files) != 0 {
				t.Fatalf("off left %+v", st.Files)
			}
			sameTree(t, home, before)
		})
	}
}

// TestOwnFiles: Stage leaves the person's own files and links alone, and
// using the shared text moves them aside without touching a link's target or
// an older backup.
func TestOwnFiles(t *testing.T) {
	m, home := newHome(t, map[string]string{
		"dotfiles/claude.md": "linked", claudeFile: "-> ../dotfiles/claude.md", claudeFile + ".before-stage": "older",
		codexFile: "mine", ".codex/AGENTS.override.md": "hides it",
	})
	before := tree(t, home)
	st := m.Apply(on("shared"))
	if f := wantStatus(t, st, "claude", StatusOwn); f.Aside != "~/"+claudeFile+".before-stage-2" {
		t.Fatalf("where it would move: %+v", f)
	}
	if f := wantStatus(t, st, "codex", StatusOwn); f.HiddenBy != "~/.codex/AGENTS.override.md" {
		t.Fatalf("override not reported: %+v", f)
	}
	sameTree(t, home, before)

	if f := wantStatus(t, use(t, m, on("shared"), "claude"), "claude", StatusCurrent); f.Backup != "~/"+claudeFile+".before-stage-2" {
		t.Fatalf("backup: %+v", f)
	}
	wantFile(t, home, claudeFile, "shared\n")
	wantFile(t, home, "dotfiles/claude.md", "linked")
	wantFile(t, home, claudeFile+".before-stage", "older")
	if to, err := os.Readlink(filepath.Join(home, claudeFile+".before-stage-2")); err != nil || to != "../dotfiles/claude.md" {
		t.Fatalf("the link itself moves: %q %v", to, err)
	}
	if _, err := m.Use(on("shared"), "opencode"); err == nil {
		t.Fatal("used an agent that is not here")
	}
}

// TestEditedAndDeleted: a change or deletion made by someone stays until they
// ask for the shared text again.
func TestEditedAndDeleted(t *testing.T) {
	m, home := newHome(t, map[string]string{claudeFile: "mine", ".codex/": ""})
	m.Apply(on("one"))
	use(t, m, on("one"), "claude")
	put(t, home, claudeFile, "one, and more")
	if err := os.Remove(filepath.Join(home, codexFile)); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		st := m.Apply(on("two"))
		wantStatus(t, st, "claude", StatusEdited)
		wantStatus(t, st, "codex", StatusRemoved)
	}
	wantFile(t, home, claudeFile, "one, and more")

	// Off leaves both, and says so once the file is the person's again.
	off := m.Apply(Wanted{})
	if f := wantStatus(t, off, "claude", StatusLeft); f.Backup != "~/"+claudeFile+".before-stage" || len(off.Files) != 1 {
		t.Fatalf("off: %+v", off.Files)
	}
	wantFile(t, home, claudeFile, "one, and more")
	wantFile(t, home, claudeFile+".before-stage", "mine")
	wantStatus(t, m.Apply(on("two")), "claude", StatusOwn)

	use(t, m, on("two"), "claude")
	wantFile(t, home, claudeFile, "two\n")
	wantFile(t, home, claudeFile+".before-stage-2", "one, and more")
	put(t, home, claudeFile, "edited again")
	use(t, m, on("two"), "claude")
	wantFile(t, home, claudeFile+".before-stage-3", "edited again")
	m.Apply(Wanted{})
	wantFile(t, home, claudeFile, "one, and more")
	wantFile(t, home, claudeFile+".before-stage-3", "edited again")
}

// TestStoppedHalfway stops Stage before and after every rename it makes. The
// original always has one of its two names, and the next run sorts it out.
func TestStoppedHalfway(t *testing.T) {
	type killed struct{}
	for name, tc := range map[string]struct {
		file string
		run  func(m *Manager)
	}{
		"use":    {"mine", func(m *Manager) { _, _ = m.Use(on("one"), "claude") }},
		"empty":  {"", func(m *Manager) { m.Apply(on("one")) }},
		"first":  {"missing", func(m *Manager) { m.Apply(on("one")) }},
		"change": {"one", func(m *Manager) { m.Apply(on("one")); m.Apply(on("two")) }},
		"off":    {"mine", func(m *Manager) { _, _ = m.Use(on("one"), "claude"); m.Apply(Wanted{}) }},
	} {
		for stop := 1; stop <= 6; stop++ {
			files := map[string]string{claudeFile: tc.file}
			if tc.file == "missing" {
				files = map[string]string{".claude/": ""}
			}
			m, home := newHome(t, files)
			before := tree(t, home)
			step := 0
			m.rename = func(from, to string) error {
				if step++; step == stop {
					panic(killed{})
				}
				err := os.Rename(from, to)
				if step++; step == stop {
					panic(killed{})
				}
				return err
			}
			func() {
				defer func() {
					if r := recover(); r != nil && r != (killed{}) {
						panic(r)
					}
				}()
				tc.run(m)
			}()
			if tc.file == "mine" {
				a, _ := os.ReadFile(filepath.Join(home, claudeFile))
				b, _ := os.ReadFile(filepath.Join(home, claudeFile+".before-stage"))
				if string(a) != "mine" && string(b) != "mine" {
					t.Fatalf("%s, stopped at %d: the original is gone", name, stop)
				}
			}
			again := &Manager{Home: home, Record: m.Record}
			if st := again.Apply(on("three")); st.Failed() {
				t.Fatalf("%s, stopped at %d: %+v", name, stop, st)
			}
			if st := again.Apply(Wanted{}); len(st.Files) != 0 {
				t.Fatalf("%s, stopped at %d: off left %+v", name, stop, st)
			}
			sameTree(t, home, before)
		}
	}
}

// TestWriteFails: a failed write puts the original back; when even that fails
// it stays in the backup, and the next run finishes.
func TestWriteFails(t *testing.T) {
	m, home := newHome(t, map[string]string{claudeFile: "mine"})
	before := tree(t, home)
	fail := 2
	step := 0
	m.rename = func(from, to string) error {
		if step++; step >= 2 && step < 2+fail {
			return fs.ErrPermission
		}
		return os.Rename(from, to)
	}
	fail = 1
	if f := wantStatus(t, use(t, m, on("one"), "claude"), "claude", StatusFailed); f.Problem == nil {
		t.Fatalf("no reason: %+v", f)
	}
	sameTree(t, home, before)

	fail, step = 2, 0
	wantStatus(t, use(t, m, on("one"), "claude"), "claude", StatusFailed)
	wantFile(t, home, claudeFile+".before-stage", "mine")
	m.rename = nil
	wantStatus(t, m.Sync(), "claude", StatusCurrent)
	m.Apply(Wanted{})
	sameTree(t, home, before)
}

// TestLostRecord: Stage takes its own file over again and still knows the
// original beside it. It never guesses about a file with another text.
func TestLostRecord(t *testing.T) {
	m, home := newHome(t, map[string]string{claudeFile: "mine", codexFile: "mine too"})
	before := tree(t, home)
	m.Apply(on("one"))
	use(t, m, on("one"), "claude")
	use(t, m, on("one"), "codex")
	put(t, home, codexFile, "changed")
	lost := manager(t, home)
	st := lost.Apply(on("one"))
	if f := wantStatus(t, st, "claude", StatusCurrent); f.Backup != "~/"+claudeFile+".before-stage" {
		t.Fatalf("backup: %+v", f)
	}
	wantStatus(t, st, "codex", StatusOwn)
	lost.Apply(Wanted{})
	wantFile(t, home, claudeFile, "mine")
	wantFile(t, home, codexFile, "changed")
	wantFile(t, home, codexFile+".before-stage", "mine too")
	if got := tree(t, home)["/"+claudeFile]; got != before["/"+claudeFile] {
		t.Fatalf("original changed: %s", got)
	}
}

// TestMovedFolder: the variables that move an agent's folder count, and a
// folder left behind is cleaned up.
func TestMovedFolder(t *testing.T) {
	m, home := newHome(t, map[string]string{".codex/": "", "work/codex/": ""})
	before := tree(t, home)
	m.Apply(on("one"))
	wantFile(t, home, codexFile, "one\n")
	m.Getenv = func(k string) string {
		if k == "CODEX_HOME" {
			return filepath.Join(home, "work/codex")
		}
		return ""
	}
	if f := wantStatus(t, m.Sync(), "codex", StatusCurrent); f.Path != "~/work/codex/AGENTS.md" {
		t.Fatalf("path: %+v", f)
	}
	if _, err := os.Lstat(filepath.Join(home, codexFile)); err == nil {
		t.Fatal("the old file stayed")
	}
	if kept := m.Off(); len(kept) != 0 {
		t.Fatalf("kept %v", kept)
	}
	sameTree(t, home, before)
}
