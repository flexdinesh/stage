package agentfiles

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/skillpack"
)

const (
	claudeSkill = ".claude/skills/review"
	sharedSkill = ".agents/skills/review"
)

// pack is a skill named review with these files and a script, and its hash.
func pack(t *testing.T, text string, more ...string) ([]byte, string) {
	t.Helper()
	files := []skillpack.File{{Path: "SKILL.md", Data: []byte(text)}, {Path: "scripts/run.sh", Exec: true, Data: []byte("#!/bin/sh\n")}}
	for _, name := range more {
		files = append(files, skillpack.File{Path: name, Data: []byte(name)})
	}
	b, err := skillpack.Pack(files)
	if err != nil {
		t.Fatal(err)
	}
	return b, skillpack.ManifestOf(files).Hash()
}

// shop has packs by hash and counts what machines ask for.
type shop struct {
	packs map[string][]byte
	asked int
}

func (s *shop) fetch(_ context.Context, hash string) ([]byte, error) {
	s.asked++
	if b, ok := s.packs[hash]; ok {
		return b, nil
	}
	return nil, errors.New("gone")
}

// want is the skill review with this text, added for the added-th time.
func (s *shop) want(t *testing.T, added int64, text string, more ...string) []WantedSkill {
	t.Helper()
	b, hash := pack(t, text, more...)
	if s.packs == nil {
		s.packs = map[string][]byte{}
	}
	s.packs[hash] = b
	return []WantedSkill{{Name: "review", Hash: hash, Added: added}}
}

func (s *shop) apply(t *testing.T, m *Manager, w []WantedSkill, use ...string) *SkillsState {
	t.Helper()
	u := UseSkill{}
	if len(use) > 0 {
		u = UseSkill{Name: "review", Agent: use[0]}
	}
	st, err := m.Skills.Apply(t.Context(), w, u, s.fetch)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func skillHome(t *testing.T, files map[string]string) (*Manager, string) {
	t.Helper()
	_, home := newHome(t, files)
	return New(home, filepath.Join(t.TempDir(), "data"), nil, nil), home
}

func wantFolders(t *testing.T, st *SkillsState, statuses ...string) {
	t.Helper()
	got := make([]string, len(st.Folders))
	for i, f := range st.Folders {
		got[i] = f.Status
	}
	if strings.Join(got, " ") != strings.Join(statuses, " ") {
		t.Fatalf("folders %+v, want %v", st.Folders, statuses)
	}
}

// noData: nothing of the person's is left in Stage's data folder.
func noData(t *testing.T, m *Manager) {
	t.Helper()
	for _, path := range []string{m.Skills.Record, m.Skills.Aside} {
		if _, err := os.Lstat(path); err == nil {
			t.Fatalf("%s is still there", path)
		}
	}
}

// TestSkillsAddUpdateRemove: whatever was there before is there again after
// adding a skill, updating it and removing it.
func TestSkillsAddUpdateRemove(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"nothing":      {".claude/": "", ".codex/": ""},
		"other skills": {".claude/skills/mine/SKILL.md": "mine", ".agents/skills/": "", ".config/opencode/": ""},
		"own":          {claudeSkill + "/SKILL.md": "mine", claudeSkill + "/notes/a.md": "a", sharedSkill + "/SKILL.md": "mine too", ".codex/": ""},
		"links":        {"dotfiles/review/SKILL.md": "mine", claudeSkill: "-> ../../dotfiles/review", sharedSkill: "-> nowhere", ".codex/": ""},
		"linked roots": {".agents/skills/": "", ".claude/skills": "-> ../.agents/skills", ".codex/": ""},
		"a file":       {claudeSkill: "not a folder", ".codex/": ""},
	} {
		t.Run(name, func(t *testing.T) {
			m, home := skillHome(t, files)
			before := tree(t, home)
			var s shop
			other := "codex"
			if _, ok := files[".config/opencode/"]; ok {
				other = "opencode"
			}
			for _, agent := range []string{"claude", other} {
				s.apply(t, m, s.want(t, 1, "one"), agent)
			}
			st := s.apply(t, m, s.want(t, 1, "two", "new.md"))
			for _, f := range st.Folders {
				if f.Status != StatusCurrent {
					t.Fatalf("not updated: %+v", f)
				}
			}
			if s.asked != 2 {
				t.Fatalf("asked %d times for two versions", s.asked)
			}
			wantFile(t, home, claudeSkill+"/SKILL.md", "two")
			wantFile(t, home, claudeSkill+"/new.md", "new.md")
			if info, err := os.Stat(filepath.Join(home, claudeSkill, "scripts/run.sh")); err != nil || info.Mode()&0o100 == 0 {
				t.Fatalf("script: %v %v", info, err)
			}
			if name == "links" {
				wantFile(t, home, "dotfiles/review/SKILL.md", "mine")
			}
			now := tree(t, home)
			m.Skills.Sync()
			sameTree(t, home, now)
			wantFolders(t, s.apply(t, m, nil))
			sameTree(t, home, before)
			noData(t, m)
		})
	}
}

// TestSkillsLeaveWhatIsTheirs: Stage asks before it touches a folder it did not
// write, and keeps what someone changed or deleted.
func TestSkillsLeaveWhatIsTheirs(t *testing.T) {
	m, home := skillHome(t, map[string]string{claudeSkill + "/SKILL.md": "mine", ".codex/": ""})
	before := tree(t, home)
	var s shop
	st := s.apply(t, m, s.want(t, 1, "one"))
	wantFolders(t, st, StatusOwn, StatusCurrent)
	aside := st.Folders[0].Aside
	wantFile(t, home, claudeSkill+"/SKILL.md", "mine")

	st = s.apply(t, m, s.want(t, 1, "one"), "claude")
	wantFolders(t, st, StatusCurrent, StatusCurrent)
	if f := st.Folders[0]; f.Backup != aside || f.Aside != "" {
		t.Fatalf("moved to %q, said %q", f.Backup, aside)
	}
	if entries, err := os.ReadDir(filepath.Join(home, ".claude/skills")); err != nil || len(entries) != 1 {
		t.Fatalf("a copy beside the skill: %v %v", entries, err)
	}
	if b, err := os.ReadFile(filepath.Join(m.Skills.Aside, "claude/review/SKILL.md")); err != nil || string(b) != "mine" {
		t.Fatalf("their own: %q %v", b, err)
	}

	// An edit stays through an update and a removal.
	put(t, home, claudeSkill+"/SKILL.md", "edited")
	if err := os.RemoveAll(filepath.Join(home, sharedSkill)); err != nil {
		t.Fatal(err)
	}
	wantFolders(t, s.apply(t, m, s.want(t, 1, "two")), StatusEdited, StatusRemoved)
	wantFile(t, home, claudeSkill+"/SKILL.md", "edited")
	st = s.apply(t, m, nil)
	wantFolders(t, st, StatusLeft)
	if !strings.HasSuffix(st.Folders[0].Backup, "claude/review") {
		t.Fatalf("does not name their own: %+v", st.Folders[0])
	}
	// Their own comes back once the edited one is gone.
	if err := os.RemoveAll(filepath.Join(home, claudeSkill)); err != nil {
		t.Fatal(err)
	}
	m.Skills.Sync()
	wantFile(t, home, claudeSkill+"/SKILL.md", "mine")
	if err := os.RemoveAll(filepath.Join(home, ".agents")); err != nil {
		t.Fatal(err)
	}
	sameTree(t, home, before)
	noData(t, m)
}

// TestSkillsHiddenEdit: an edit that kept the size and time is not seen by a
// look, and still no update or removal deletes it.
func TestSkillsHiddenEdit(t *testing.T) {
	m, home := skillHome(t, map[string]string{".claude/": ""})
	var s shop
	s.apply(t, m, s.want(t, 1, "one"))
	path, old := filepath.Join(home, claudeSkill, "SKILL.md"), time.Now().Add(-time.Hour).Truncate(time.Second)
	hide := func(text string) {
		t.Helper()
		if err := errors.Join(os.WriteFile(path, []byte(text), 0o644), os.Chtimes(path, old, old)); err != nil {
			t.Fatal(err)
		}
	}
	hide("one")
	wantFolders(t, m.Skills.Sync(), StatusCurrent)
	hide("ONE")
	wantFolders(t, m.Skills.Sync(), StatusCurrent)
	wantFolders(t, s.apply(t, m, s.want(t, 1, "two")), StatusEdited)
	wantFile(t, home, claudeSkill+"/SKILL.md", "ONE")
	hide("one")
	wantFolders(t, s.apply(t, m, s.want(t, 1, "one")), StatusCurrent)
	hide("ONE")
	s.apply(t, m, nil)
	wantFile(t, home, claudeSkill+"/SKILL.md", "ONE")
}

// TestSkillsRemovedStaysAway: a folder deleted here comes back only when the
// person adds the skill again, also when this machine missed the removal.
func TestSkillsRemovedStaysAway(t *testing.T) {
	m, home := skillHome(t, map[string]string{".claude/": ""})
	var s shop
	s.apply(t, m, s.want(t, 1, "one"))
	if err := os.RemoveAll(filepath.Join(home, claudeSkill)); err != nil {
		t.Fatal(err)
	}
	wantFolders(t, m.Skills.Sync(), StatusRemoved)
	wantFolders(t, s.apply(t, m, s.want(t, 1, "two")), StatusRemoved)
	wantFolders(t, s.apply(t, m, s.want(t, 2, "two")), StatusCurrent)
	wantFile(t, home, claudeSkill+"/SKILL.md", "two")
}

// TestSkillsAddedFiles: what agents and people add to a folder never counts as
// an edit, moves along with an update and is never deleted.
func TestSkillsAddedFiles(t *testing.T) {
	m, home := skillHome(t, map[string]string{claudeSkill + "/SKILL.md": "mine"})
	var s shop
	s.apply(t, m, s.want(t, 1, "one"), "claude")
	cache, notes := claudeSkill+"/scripts/__pycache__/run.pyc", claudeSkill+"/notes.md"
	put(t, home, cache, "cache")
	put(t, home, notes, "my notes")
	put(t, home, claudeSkill+"/.DS_Store", "finder")
	wantFolders(t, m.Skills.Sync(), StatusCurrent)
	wantFolders(t, s.apply(t, m, s.want(t, 1, "two")), StatusCurrent)
	wantFile(t, home, claudeSkill+"/SKILL.md", "two")
	wantFile(t, home, cache, "cache")
	wantFile(t, home, notes, "my notes")

	// A version with a file of the same name does not replace theirs.
	three := s.want(t, 1, "three", "Notes.md")
	wantFolders(t, s.apply(t, m, three), StatusEdited)
	wantFolders(t, m.Skills.Sync(), StatusEdited)
	wantFile(t, home, notes, "my notes")
	wantFile(t, home, claudeSkill+"/SKILL.md", "two")

	// Their own folder comes back, and the added files are kept beside it.
	wantFolders(t, s.apply(t, m, nil))
	wantFile(t, home, claudeSkill+"/SKILL.md", "mine")
	if b, err := os.ReadFile(filepath.Join(m.Skills.Aside, "claude/review.added/notes.md")); err != nil || string(b) != "my notes" {
		t.Fatalf("added file: %q %v", b, err)
	}
	if entries, err := os.ReadDir(filepath.Join(home, claudeSkill)); err != nil || len(entries) != 1 {
		t.Fatalf("their folder: %v %v", entries, err)
	}
}

// TestSkillsAddedAgain: what an agent left behind in a removed skill's folder is
// no skill of the person's, so it does not keep the skill from coming back.
func TestSkillsAddedAgain(t *testing.T) {
	m, home := skillHome(t, map[string]string{".claude/": ""})
	var s shop
	s.apply(t, m, s.want(t, 1, "one"))
	cache := claudeSkill + "/scripts/__pycache__/run.pyc"
	put(t, home, cache, "cache")
	wantFolders(t, s.apply(t, m, nil))
	left := tree(t, home)
	wantFolders(t, s.apply(t, m, s.want(t, 2, "one")), StatusCurrent)
	wantFile(t, home, claudeSkill+"/SKILL.md", "one")
	wantFile(t, home, cache, "cache")
	wantFolders(t, s.apply(t, m, nil))
	sameTree(t, home, left)

	// Deleted by the person, and an agent wrote its cache again.
	s.apply(t, m, s.want(t, 3, "one"))
	if err := os.RemoveAll(filepath.Join(home, claudeSkill)); err != nil {
		t.Fatal(err)
	}
	put(t, home, cache, "cache")
	wantFolders(t, m.Skills.Sync(), StatusRemoved)
	wantFolders(t, s.apply(t, m, s.want(t, 4, "one")), StatusCurrent)
	wantFile(t, home, cache, "cache")
	wantFolders(t, s.apply(t, m, nil))
	noData(t, m)

	// A name the skill needs, or a skill in any case, is left alone until asked.
	clash := s.want(t, 5, "one", "scripts/__pycache__")
	left = tree(t, home)
	wantFolders(t, s.apply(t, m, clash), StatusOwn)
	asked := s.asked
	wantFolders(t, m.Skills.Sync(), StatusOwn)
	if wantFolders(t, s.apply(t, m, clash), StatusOwn); s.asked != asked {
		t.Fatal("asked for the files again")
	}
	sameTree(t, home, left)
	wantFolders(t, s.apply(t, m, clash, "claude"), StatusCurrent)
	wantFolders(t, s.apply(t, m, nil))
	wantFile(t, home, cache, "cache")
	put(t, home, claudeSkill+"/skill.md", "mine")
	asked = s.asked
	if wantFolders(t, s.apply(t, m, s.want(t, 6, "one")), StatusOwn); s.asked != asked {
		t.Fatal("asked for files there is no place for")
	}

	// Without its SKILL.md, but with Stage's other files, it is edited.
	if err := os.RemoveAll(filepath.Join(home, claudeSkill)); err != nil {
		t.Fatal(err)
	}
	wantFolders(t, s.apply(t, m, s.want(t, 7, "one")), StatusCurrent)
	if err := os.Remove(filepath.Join(home, claudeSkill, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	wantFolders(t, m.Skills.Sync(), StatusEdited)
}

// TestSkillsThroughLinks: a folder inside the skill that became a link is not
// Stage's any more, and nothing behind it is deleted.
func TestSkillsThroughLinks(t *testing.T) {
	m, home := skillHome(t, map[string]string{".claude/": "", "mine/run.sh": "#!/bin/sh\n"})
	if err := os.Chmod(filepath.Join(home, "mine/run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	var s shop
	s.apply(t, m, s.want(t, 1, "one"))
	if err := os.RemoveAll(filepath.Join(home, claudeSkill, "scripts")); err != nil {
		t.Fatal(err)
	}
	put(t, home, claudeSkill+"/scripts", "-> ../../../mine")
	wantFolders(t, m.Skills.Sync(), StatusEdited)
	wantFolders(t, s.apply(t, m, nil), StatusLeft)
	wantFile(t, home, "mine/run.sh", "#!/bin/sh\n")
}

// TestSkillsStopHalfway: whichever rename is the last one before a failing disk
// or a crash, the next look finishes or undoes the write, and nothing is lost.
func TestSkillsStopHalfway(t *testing.T) {
	type stop struct {
		// at is the rename it stops at, done whether that one still happened,
		// and crash whether the process ends there.
		at          int
		done, crash bool
		added       bool // a file of someone else is in the folder
		left        bool // only such a file was there before
	}
	var stops []stop
	for at := range 8 {
		for _, added := range []bool{false, true} {
			stops = append(stops, stop{at: at, added: added}, stop{at: at, crash: true, added: added}, stop{at: at, done: true, crash: true, added: added})
		}
		stops = append(stops, stop{at: at, left: true}, stop{at: at, crash: true, left: true}, stop{at: at, done: true, crash: true, left: true})
	}
	crashed := errors.New("crashed")
	for _, c := range stops {
		t.Run(fmt.Sprintf("%+v", c), func(t *testing.T) {
			// Their own has a file that is just like one of the skill's.
			had := map[string]string{claudeSkill + "/SKILL.md": "mine", claudeSkill + "/scripts/run.sh": "#!/bin/sh\n"}
			if c.left {
				had = map[string]string{claudeSkill + "/scripts/added": "added"}
			}
			m, home := skillHome(t, had)
			if err := os.Chmod(filepath.Join(home, claudeSkill, "scripts/run.sh"), 0o755); err != nil && !c.left {
				t.Fatal(err)
			}
			before := tree(t, home)
			data := filepath.Dir(m.Skills.Record)
			var s shop
			n := 0
			// run is one process, from what is on disk until it stops.
			run := func(stops bool, w []WantedSkill, use ...string) *SkillsState {
				m = New(home, data, nil, nil)
				if stops {
					m.Skills.rename = func(from, to string) error {
						n++
						if n-1 < c.at {
							return os.Rename(from, to)
						}
						if c.done && n-1 == c.at {
							if err := os.Rename(from, to); err != nil {
								return err
							}
						}
						if c.crash {
							panic(crashed)
						}
						return errors.New("the disk fails")
					}
				}
				defer func() {
					if e := recover(); e != nil && e != any(crashed) {
						panic(e)
					}
				}()
				return s.apply(t, m, w, use...)
			}
			run(true, s.want(t, 1, "one"), "claude")
			if b, err := os.ReadFile(filepath.Join(home, claudeSkill, "SKILL.md")); err == nil && string(b) == "one" && c.added {
				put(t, home, claudeSkill+"/scripts/added", "added")
			}
			run(true, s.want(t, 1, "two"))
			run(true, nil)
			run(false, s.want(t, 1, "two"), "claude")
			wantFile(t, home, claudeSkill+"/SKILL.md", "two")
			wantFolders(t, run(false, nil))
			sameTree(t, home, before)
			if !c.added {
				noData(t, m)
			}
		})
	}
}

// TestSkillsMissingFiles: a skill whose files do not arrive, or are others,
// leaves everything as it is.
func TestSkillsMissingFiles(t *testing.T) {
	m, home := skillHome(t, map[string]string{claudeSkill + "/SKILL.md": "mine"})
	before := tree(t, home)
	var s shop
	w := s.want(t, 1, "one")
	_, other := pack(t, "two")
	s.packs[other] = s.packs[w[0].Hash]
	for _, hash := range []string{other, strings.Repeat("0", 64)} {
		st := s.apply(t, m, []WantedSkill{{Name: "review", Hash: hash, Added: 1}}, "claude")
		wantFolders(t, st, StatusWaiting)
		if st.Folders[0].Problem == nil {
			t.Fatal("does not say why")
		}
		sameTree(t, home, before)
	}
	for _, name := range []string{"../review", "a/b", "", "stage", "Review"} {
		if _, err := m.Skills.Apply(t.Context(), []WantedSkill{{Name: name, Hash: w[0].Hash}}, UseSkill{}, s.fetch); err == nil {
			t.Fatalf("took the name %q", name)
		}
	}
	sameTree(t, home, before)
}

// TestSkillsOff: leaving Stage removes the skills with the instructions.
func TestSkillsOff(t *testing.T) {
	m, home := skillHome(t, map[string]string{".claude/": ""})
	before := tree(t, home)
	var s shop
	w := s.want(t, 1, "one")
	s.apply(t, m, append(w, WantedSkill{Name: "second", Hash: w[0].Hash, Added: 2}))
	wantFile(t, home, ".claude/skills/second/SKILL.md", "one")
	m.Apply(on("text"))
	if kept := m.Off(); len(kept) != 0 || !maps.Equal(tree(t, home), before) {
		t.Fatalf("kept %v: %v", kept, tree(t, home))
	}
}
