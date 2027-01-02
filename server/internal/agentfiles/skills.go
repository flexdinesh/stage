package agentfiles

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/flexdinesh/stage/server/internal/agenthome"
	"github.com/flexdinesh/stage/server/internal/skillpack"
)

const (
	// SkillsRecordFile is the skills' record in Stage's data folder.
	SkillsRecordFile = "agent-skills.json"
	// OwnSkillsDir has the person's own folders while a shared skill is in
	// their place. Agents would read a copy beside the skill as another one.
	OwnSkillsDir = "own-skills"
)

// StatusWaiting: this machine does not have the skill's files yet (Problem says
// why, when getting them failed).
const StatusWaiting = "waiting"

// WantedSkill is a shared skill this machine should have.
type WantedSkill struct {
	Name string `json:"name"`
	// Hash is skillpack.Manifest.Hash of its files.
	Hash string `json:"hash"`
	// Added is higher each time the person adds the skill to this machine. A
	// folder deleted here stays away until it is.
	Added int64 `json:"added"`
}

// SkillsDigest identifies what a machine should have. SkillsState echoes it.
func SkillsDigest(w []WantedSkill) string {
	if len(w) == 0 {
		return "off"
	}
	b, _ := json.Marshal(w)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// UseSkill names a folder that makes way for the shared skill, whatever is in
// it: the one Agent (a harness kind) reads Name from.
type UseSkill struct {
	Name  string `json:"name"`
	Agent string `json:"agent"`
}

// SkillsState is the shared skills on one machine.
type SkillsState struct {
	// Wanted is the SkillsDigest of what this state answers.
	Wanted string `json:"wanted"`
	// Folders has one entry per skill and folder, and the folders that stayed
	// behind when their skill was removed.
	Folders []SkillFolder `json:"folders"`
}

// SkillFolder is one skill in one of the folders agents read skills from.
type SkillFolder struct {
	Name string `json:"name"`
	// Agents are the harness kinds of the agents found here that read it.
	Agents []string `json:"agents"`
	// Path, Backup and Aside have the home directory as ~.
	Path   string `json:"path"`
	Status string `json:"status"`
	// Backup is where the person's own folder is while Stage's is in its place.
	Backup string `json:"backup,omitempty"`
	// Aside is where an own or edited folder would move to make way for the
	// shared skill.
	Aside   string             `json:"aside,omitempty"`
	Problem *agenthome.Problem `json:"problem,omitempty"`
}

// Has reports whether a folder has this status.
func (s *SkillsState) Has(status string) bool {
	return slices.ContainsFunc(s.Folders, func(f SkillFolder) bool { return f.Status == status })
}

// FetchSkill gets a skill's packed files by hash.
type FetchSkill func(ctx context.Context, hash string) ([]byte, error)

// Skills keeps the shared skills in the folders agents read them from. Only
// the files Stage wrote count: what agents and people add to a folder never
// makes it read as edited, moves along with an update and is never deleted.
type Skills struct {
	Home string
	// Record is the file that keeps what Stage wrote, and Aside the folder
	// for what it moved out of the way.
	Record, Aside string
	// Has and Getenv are as in Manager.
	Has    func(command string) bool
	Getenv func(string) string

	mu     sync.Mutex
	wanted *[]WantedSkill
	// missed is why a skill's files did not arrive, by hash.
	missed map[string]string
	// seen are the files that held what Stage wrote at the last look, by path.
	seen map[string]seenFile
	// clashes are the file names of the skills that had no room at the last
	// look, by hash: they need not be fetched again to tell.
	clashes map[string][]string
	last    atomic.Pointer[SkillsState]
	// rename is os.Rename (tests stop it halfway).
	rename func(from, to string) error
}

// seenFile is a file as it was when it held entry. Looking is frequent, so a
// file that did not change since is not read again. Before it deletes or
// replaces one, Stage always reads it.
type seenFile struct {
	entry skillpack.Entry
	mod   time.Time
}

// Apply makes this machine's folders what w says and keeps them so (Sync). It
// asks fetch only for files that are not on this machine yet.
func (m *Skills) Apply(ctx context.Context, w []WantedSkill, use UseSkill, fetch FetchSkill) (*SkillsState, error) {
	for _, s := range w {
		if err := skillpack.CheckName(s.Name); err != nil {
			return nil, err
		}
	}
	st, err := m.run(&w, use, nil)
	asked := map[string]bool{}
	for err == nil {
		i := slices.IndexFunc(w, func(s WantedSkill) bool {
			return !asked[s.Hash] && slices.ContainsFunc(st.Folders, func(f SkillFolder) bool { return f.Name == s.Name && f.Status == StatusWaiting })
		})
		if i < 0 {
			break
		}
		asked[w[i].Hash] = true
		// The lock is free meanwhile: a slow line must not hold up Sync.
		st, err = m.run(&w, use, get(ctx, w[i].Hash, fetch))
	}
	return st, err
}

// fetched is a skill's files, or why they did not arrive.
type fetched struct {
	hash  string
	files []skillpack.File
	err   error
}

func get(ctx context.Context, hash string, fetch FetchSkill) *fetched {
	pack, err := fetch(ctx, hash)
	if err != nil {
		return &fetched{hash: hash, err: err}
	}
	files, err := skillpack.Unpack(pack)
	if err == nil && skillpack.ManifestOf(files).Hash() != hash {
		err = errors.New("the files are not the ones asked for")
	}
	return &fetched{hash: hash, files: files, err: err}
}

// Sync looks at the folders again. Nil before the main server said what it
// wants and a record says there may be something to do.
func (m *Skills) Sync() *SkillsState {
	if m == nil {
		return nil
	}
	st, _ := m.run(nil, UseSkill{}, nil)
	return st
}

// State is what the last look found; nil before one.
func (m *Skills) State() *SkillsState {
	if m == nil {
		return nil
	}
	return m.last.Load()
}

// off takes every skill away and returns what stayed.
func (m *Skills) off() []string {
	if m == nil {
		return nil
	}
	st, _ := m.run(&[]WantedSkill{}, UseSkill{}, nil)
	var kept []string
	for _, f := range st.Folders {
		kept = append(kept, f.Path)
		if f.Backup != "" {
			kept = append(kept, f.Backup)
		}
	}
	return kept
}

// skillsRecord is Skills.Record: the folders Stage wrote, by their path with
// no links in it.
type skillsRecord struct {
	Folders map[string]skillEntry `json:"folders"`
}

// skillEntry is one folder Stage wrote.
type skillEntry struct {
	Name string `json:"name"`
	// Path is the folder as the person knows it.
	Path string `json:"path"`
	// Files is what Stage wrote. Nil until the first write finished.
	Files skillpack.Manifest `json:"files,omitempty"`
	Added int64              `json:"added"`
	// Aside is where the person's own folder is.
	Aside string `json:"aside,omitempty"`
	// Made is the topmost folder Stage created to hold this one.
	Made string `json:"made,omitempty"`

	// A write under way, saved first, so a stop halfway is finished or undone.
	// Next is what it writes, in Temp's folder "new". Old is where the folder
	// that was there goes: into Aside's place when Keep, for the person, else
	// into Temp, until its files are gone.
	Next skillpack.Manifest `json:"next,omitempty"`
	Temp string             `json:"temp,omitempty"`
	Old  string             `json:"old,omitempty"`
	Keep bool               `json:"keep,omitempty"`
	// Removing: Stage is taking its files away. Saved first, like Next.
	Removing bool `json:"removing,omitempty"`
}

// skillRoot is a folder agents read skills from.
type skillRoot struct {
	// key names it in Aside.
	key string
	// dir is its path, real the same with no links in it.
	dir, real string
	agents    []string
}

// roots are the folders for the agents, found here or not. Claude Code reads
// only its own; the others share one. Two that are one folder on disk count
// once.
func (m *Skills) roots() []skillRoot {
	var out []skillRoot
	for _, r := range []struct {
		key, dir string
		agents   []agenthome.Agent
	}{
		{"claude", filepath.Join(agenthome.Claude.Dir(m.Home, m.Getenv), "skills"), []agenthome.Agent{agenthome.Claude}},
		{"agents", filepath.Join(m.Home, ".agents", "skills"), []agenthome.Agent{agenthome.Codex, agenthome.OpenCode}},
	} {
		root := skillRoot{key: r.key, dir: r.dir, real: resolve(r.dir), agents: []string{}}
		for _, a := range r.agents {
			if a.Found(m.Home, m.Getenv, m.Has) {
				root.agents = append(root.agents, a.Kind)
			}
		}
		if i := slices.IndexFunc(out, func(o skillRoot) bool { return o.real == root.real }); i >= 0 {
			out[i].agents = append(out[i].agents, root.agents...)
			continue
		}
		out = append(out, root)
	}
	return out
}

// resolve is path without links in the part of it that exists.
func resolve(path string) string {
	rest := ""
	for p := path; ; p = filepath.Dir(p) {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(real, rest)
		}
		if p == filepath.Dir(p) {
			return path
		}
		rest = filepath.Join(filepath.Base(p), rest)
	}
}

// run brings the folders to w (nil: what was wanted last), with the files in
// got. use names a folder that makes way.
func (m *Skills) run(w *[]WantedSkill, use UseSkill, got *fetched) (*SkillsState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case w != nil && got == nil:
		m.wanted = w
	case w != nil && m.wanted != w: // a later request came while fetching
		return m.last.Load(), nil
	case w != nil:
	case m.wanted != nil:
		w = m.wanted
	case agenthome.Exists(m.Record):
		return nil, nil
	default:
		w = &[]WantedSkill{}
	}
	st := &SkillsState{Wanted: SkillsDigest(*w), Folders: []SkillFolder{}}
	if m.Home == "" || len(*w) == 0 && !agenthome.Exists(m.Record) {
		m.last.Store(st)
		return st, nil
	}
	if got != nil {
		delete(m.missed, got.hash)
		if got.err != nil {
			if m.missed == nil {
				m.missed = map[string]string{}
			}
			m.missed[got.hash] = got.err.Error()
		}
	}
	p := &skillPass{m: m, got: got, rename: m.rename, seen: map[string]seenFile{}, clashes: map[string][]string{}}
	defer func() { m.seen, m.clashes = p.seen, p.clashes }()
	if p.rename == nil {
		p.rename = os.Rename
	}
	roots := m.roots()
	if use.Name != "" && !(slices.ContainsFunc(*w, func(s WantedSkill) bool { return s.Name == use.Name }) &&
		slices.ContainsFunc(roots, func(r skillRoot) bool { return slices.Contains(r.agents, use.Agent) })) {
		return nil, fmt.Errorf("no skill %q for an agent %q on this machine", use.Name, use.Agent)
	}
	rec, unlock, err := openRecord[skillsRecord](m.Record)
	if err == nil {
		defer unlock()
	}
	if p.rec = rec; p.rec.Folders == nil {
		p.rec.Folders = map[string]skillEntry{}
	}
	done := map[string]bool{}
	for _, s := range *w {
		for _, r := range roots {
			key := filepath.Join(r.real, s.Name)
			if _, known := p.rec.Folders[key]; !known && len(r.agents) == 0 {
				continue
			}
			done[key] = true
			f := SkillFolder{Name: s.Name, Agents: r.agents, Path: agenthome.Tilde(m.Home, filepath.Join(r.dir, s.Name))}
			if err != nil {
				st.Folders = append(st.Folders, p.failed(f, r.dir, recordError{err}))
				continue
			}
			status, ferr := p.on(s, r, key, use.Name == s.Name && slices.Contains(r.agents, use.Agent))
			if status != "" || ferr != nil {
				if ferr == nil && (status == StatusOwn || status == StatusEdited) {
					f.Aside = agenthome.Tilde(m.Home, p.freeAside(r.key, s.Name))
				}
				st.Folders = append(st.Folders, p.folder(f, r.dir, key, status, ferr))
			}
			if why, ok := m.missed[s.Hash]; ok && status == StatusWaiting && ferr == nil {
				st.Folders[len(st.Folders)-1].Problem = &agenthome.Problem{Summary: "its files didn't arrive", Message: "Stage couldn't get the skill's files: " + why + ". It tries again in a minute."}
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(p.rec.Folders)) {
		if done[key] {
			continue
		}
		e := p.rec.Folders[key]
		f := SkillFolder{Name: e.Name, Agents: []string{}, Path: agenthome.Tilde(m.Home, e.Path)}
		if status, err := p.off(key); status != "" || err != nil {
			st.Folders = append(st.Folders, p.folder(f, filepath.Dir(e.Path), key, status, err))
		}
	}
	m.last.Store(st)
	return st, nil
}

// skillPass is one look at the folders, under the record's lock.
type skillPass struct {
	m      *Skills
	got    *fetched
	rec    skillsRecord
	rename func(from, to string) error
	// seen and clashes become the next ones of Skills.
	seen    map[string]seenFile
	clashes map[string][]string
}

// set records e for the folder key (nil: nothing) and saves it.
func (p *skillPass) set(key string, e *skillEntry) error {
	if e == nil {
		delete(p.rec.Folders, key)
	} else {
		p.rec.Folders[key] = *e
	}
	return saveRecord(p.m.Record, len(p.rec.Folders) == 0, p.rec)
}

func (p *skillPass) folder(f SkillFolder, dir, key, status string, err error) SkillFolder {
	if e, ok := p.rec.Folders[key]; ok && e.Aside != "" && agenthome.Exists(e.Aside) {
		f.Backup = agenthome.Tilde(p.m.Home, e.Aside)
	}
	if err != nil {
		return p.failed(f, dir, err)
	}
	f.Status = status
	return f
}

// asideError is a folder Stage could not move out of the way or back.
type asideError struct{ error }

func (e asideError) Unwrap() error { return e.error }

func (p *skillPass) failed(f SkillFolder, dir string, err error) SkillFolder {
	f.Status = StatusFailed
	if aside := (asideError{}); errors.As(err, &aside) && errors.Is(err, syscall.EXDEV) {
		f.Problem = &agenthome.Problem{Summary: "on another disk", Message: fmt.Sprintf("Stage keeps your own skill in %s, which is on another disk, so it can't move the folder. Move it yourself.", agenthome.Tilde(p.m.Home, p.m.Aside))}
		return f
	}
	if rec := (recordError{}); errors.As(err, &rec) {
		dir = filepath.Dir(p.m.Record)
	}
	f.Problem = agenthome.Explain(p.m.Home, dir, "the skill", err)
	return f
}

// on brings one skill's folder up to date and returns its status ("": nothing
// to say about it).
func (p *skillPass) on(w WantedSkill, r skillRoot, key string, use bool) (string, error) {
	e, err := p.settle(key)
	if err != nil {
		return "", err
	}
	if e != nil && e.Removing { // wanted again before it was gone
		if err := p.remove(key, *e); err != nil {
			return "", err
		}
		e = nil
	}
	cur, err := lookAt(key, e, p.isSeen)
	if err != nil {
		return "", err
	}
	if e != nil && !cur.missing && e.Added != w.Added {
		e.Added = w.Added
		if err := p.set(key, e); err != nil {
			return "", err
		}
	}
	switch {
	case cur.missing && e != nil && e.Added == w.Added && !use:
		if len(r.agents) == 0 && e.Aside == "" { // the agent went with its folder
			return "", p.set(key, nil)
		}
		return StatusRemoved, nil
	case cur.ours && e.Files.Hash() == w.Hash:
		return StatusCurrent, nil
	case cur.missing, cur.ours:
		status, err := p.put(w, r, key, e, false)
		if use && err == nil && (status == StatusOwn || status == StatusEdited) {
			return p.put(w, r, key, e, true)
		}
		return status, err
	case use:
		return p.put(w, r, key, e, true)
	case e != nil:
		return StatusEdited, nil
	}
	return StatusOwn, nil
}

// put writes the skill to key. What is there moves away first: aside for the
// person, else Stage's own files in it go and the others move along.
func (p *skillPass) put(w WantedSkill, r skillRoot, key string, e *skillEntry, aside bool) (string, error) {
	files, names := p.files(w.Hash), p.m.clashes[w.Hash]
	if files != nil {
		names = slices.Collect(maps.Keys(skillpack.ManifestOf(files)))
	}
	next, theirs := skillEntry{Name: w.Name, Path: filepath.Join(r.dir, w.Name)}, StatusOwn
	if e != nil {
		next, theirs = *e, StatusEdited
	}
	next.Added, next.Next, next.Keep = w.Added, skillpack.ManifestOf(files), aside
	replace := agenthome.Exists(key) && !aside
	if replace {
		extra, err := extras(key, next.Files)
		if err != nil {
			return "", err
		}
		if a, _ := skillpack.Clash(slices.Concat(names, extra)); a != "" {
			p.clashes[w.Hash] = names
			return theirs, nil // the skill has a file of the same name
		}
	}
	if files == nil {
		return StatusWaiting, nil
	}
	made := missingTop(r.real)
	if next.Made == "" {
		next.Made = made
	}
	if err := os.MkdirAll(r.real, 0o755); err != nil {
		removeMade(r.real, made)
		return "", err
	}
	// Beside the skills folder, where no agent looks for skills.
	temp, err := os.MkdirTemp(filepath.Dir(r.real), ".stage-*")
	if err != nil {
		removeMade(r.real, made)
		return "", err
	}
	next.Temp = temp
	switch {
	case aside:
		next.Old = p.freeAside(r.key, w.Name)
	case replace:
		next.Old = filepath.Join(temp, "old")
	}
	undo := func(err error) (string, error) {
		if back := p.undo(key, next); back != nil {
			return "", errors.Join(err, back) // the record finishes it next time
		}
		_ = p.set(key, e)
		removeMade(r.real, made)
		return "", err
	}
	if err := writeFiles(filepath.Join(temp, "new"), files); err != nil {
		return undo(err)
	}
	if err := p.set(key, &next); err != nil {
		return undo(err)
	}
	if aside {
		if err := p.moveAside(key, next.Old); err != nil {
			return undo(err)
		}
	} else if replace {
		if err := p.rename(key, next.Old); err != nil {
			return undo(err)
		}
		// Look again now that nobody finds it under its name.
		if cur, err := lookAt(next.Old, e, isFile); err != nil || !cur.missing && !cur.ours {
			if _, err := undo(err); err != nil {
				return "", err
			}
			return theirs, nil
		}
	}
	if err := p.rename(filepath.Join(temp, "new"), key); err != nil {
		return undo(err)
	}
	// A failure from here costs nothing: the record finishes it next time.
	_, err = p.finish(key, next)
	return StatusCurrent, err
}

// files are the skill's files, just fetched or in another folder here.
func (p *skillPass) files(hash string) []skillpack.File {
	if p.got != nil && p.got.err == nil && p.got.hash == hash {
		return p.got.files
	}
	for key, e := range p.rec.Folders {
		if e.Files.Hash() != hash {
			continue
		}
		if same, err := unchanged(key, e.Files, isFile); err != nil || !same {
			continue
		}
		var files []skillpack.File
		for _, path := range slices.Sorted(maps.Keys(e.Files)) {
			b, err := os.ReadFile(filepath.Join(key, path))
			if err != nil {
				break
			}
			files = append(files, skillpack.File{Path: path, Exec: e.Files[path].Exec, Data: b})
		}
		if skillpack.ManifestOf(files).Hash() == hash {
			return files
		}
	}
	return nil
}

// settle finishes or undoes an interrupted write of key and returns what Stage
// has there (nil: nothing).
func (p *skillPass) settle(key string) (*skillEntry, error) {
	e, ok := p.rec.Folders[key]
	if !ok {
		return nil, nil
	}
	if e.Next == nil {
		return &e, nil
	}
	if !agenthome.Exists(filepath.Join(e.Temp, "new")) {
		return p.finish(key, e)
	}
	if err := p.undo(key, e); err != nil {
		return nil, err
	}
	e.Next, e.Temp, e.Old, e.Keep = nil, "", "", false
	if e.Files == nil {
		removeMade(filepath.Dir(key), e.Made)
		return nil, p.set(key, nil)
	}
	return &e, p.set(key, &e)
}

// undo puts back what a write moved away, and drops what it did not place.
func (p *skillPass) undo(key string, e skillEntry) error {
	if e.Old != "" && agenthome.Exists(e.Old) && !agenthome.Exists(key) {
		if err := p.rename(e.Old, key); err != nil {
			return err
		}
		if e.Keep {
			p.dropEmptyAside(e.Old)
		}
	}
	err := os.RemoveAll(filepath.Join(e.Temp, "new"))
	_ = os.Remove(e.Temp) // only when empty
	return err
}

// finish ends a write whose new folder is in place: Stage's old files go, and
// what others added to them moves along.
func (p *skillPass) finish(key string, e skillEntry) (*skillEntry, error) {
	switch {
	case e.Old == "":
	case !e.Keep:
		if err := dropFiles(e.Old, e.Files); err != nil {
			return nil, err
		}
		if agenthome.IsDir(key) {
			if err := p.merge(e.Old, key); err != nil {
				return nil, err
			}
		}
	case e.Aside == "" || !agenthome.Exists(e.Aside):
		// The first folder Stage moved aside is the one that comes back.
		e.Aside = e.Old
	}
	_ = os.Remove(e.Temp) // only when empty
	e.Files, e.Next, e.Temp, e.Old, e.Keep = e.Next, nil, "", "", false
	return &e, p.set(key, &e)
}

// merge moves what is in from to the same place in to, where that is free, and
// removes the folders it emptied.
func (p *skillPass) merge(from, to string) error {
	entries, err := os.ReadDir(from)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, d := range entries {
		a, b := filepath.Join(from, d.Name()), filepath.Join(to, d.Name())
		st, err := os.Lstat(b)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			err = p.rename(a, b)
		case err == nil && st.IsDir() && d.IsDir():
			err = p.merge(a, b)
		}
		if err != nil {
			return err
		}
	}
	_ = os.Remove(from) // only when empty
	return nil
}

// off takes the skill at key away and brings the person's own folder back,
// unless someone changed it. It returns the folder's status while it stays.
func (p *skillPass) off(key string) (string, error) {
	if e := p.rec.Folders[key]; resolve(filepath.Dir(key)) != filepath.Dir(key) {
		// A link took the skills folder's place: what is behind it is not
		// what Stage wrote here.
		if e.Aside != "" && agenthome.Exists(e.Aside) {
			return StatusLeft, nil
		}
		return "", p.set(key, nil)
	}
	e, err := p.settle(key)
	if e == nil || err != nil {
		return "", err
	}
	if !e.Removing {
		cur, err := lookAt(key, e, p.isSeen)
		if err != nil {
			return "", err
		}
		if !cur.missing && !cur.ours {
			return StatusLeft, nil
		}
	}
	return "", p.remove(key, *e)
}

// remove deletes Stage's files at key and brings the person's own folder back.
func (p *skillPass) remove(key string, e skillEntry) error {
	if !e.Removing {
		if e.Aside != "" && !agenthome.Exists(e.Aside) {
			e.Aside = "" // someone took it
		}
		e.Removing = true
		if err := p.set(key, &e); err != nil {
			return err
		}
	}
	// Without its aside, an interrupted removal has brought it back already.
	if e.Aside == "" || agenthome.Exists(e.Aside) {
		if err := dropFiles(key, e.Files); err != nil {
			return err
		}
	}
	if e.Aside != "" && agenthome.Exists(e.Aside) {
		if agenthome.Exists(key) { // files of others, in the way
			if err := p.moveAside(key, p.freeAside(filepath.Base(filepath.Dir(e.Aside)), e.Name+".added")); err != nil {
				return err
			}
		}
		if err := errors.Join(os.MkdirAll(filepath.Dir(key), 0o755), p.rename(e.Aside, key)); err != nil {
			return asideError{err}
		}
		p.dropEmptyAside(e.Aside)
	}
	removeMade(filepath.Dir(key), e.Made)
	if e.Made != "" && agenthome.Exists(e.Made) {
		// Another skill is still in there, and the last one takes it along.
		for other, o := range p.rec.Folders {
			if other != key && filepath.Dir(other) == filepath.Dir(key) && o.Made == "" {
				o.Made = e.Made
				p.rec.Folders[other] = o
				break
			}
		}
	}
	return p.set(key, nil)
}

// freeAside is a path in Aside for the folder name that is not taken.
func (p *skillPass) freeAside(root, name string) string {
	path := filepath.Join(p.m.Aside, root, name)
	for n := 2; agenthome.Exists(path); n++ {
		path = filepath.Join(p.m.Aside, root, fmt.Sprintf("%s-%d", name, n))
	}
	return path
}

func (p *skillPass) moveAside(from, to string) error {
	err := os.MkdirAll(filepath.Dir(to), 0o700)
	if err == nil {
		err = p.rename(from, to)
	}
	if err != nil {
		p.dropEmptyAside(to)
		return asideError{err}
	}
	return nil
}

// dropEmptyAside removes the folders that held path once they are empty.
func (p *skillPass) dropEmptyAside(path string) {
	if os.Remove(filepath.Dir(path)) == nil {
		_ = os.Remove(p.m.Aside)
	}
}

// at is what is at a folder's path now. Neither: the person's.
type at struct{ missing, ours bool }

// lookAt looks at key. It is ours while it is a folder, not a link, with every
// file Stage wrote as Stage wrote it, by isFile. Anything else in it does not
// count, so what others left in a folder without a skill is no skill either.
func lookAt(key string, e *skillEntry, isFile func(string, skillpack.Entry) (bool, error)) (at, error) {
	st, err := os.Lstat(key)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return at{missing: true}, nil
	case err != nil:
		return at{}, err
	case !st.IsDir():
		return at{}, nil
	}
	var files skillpack.Manifest
	if e != nil {
		files = e.Files
	}
	if same, err := unchanged(key, files, isFile); err != nil || same {
		return at{ours: same}, err
	}
	entries, err := os.ReadDir(key)
	if err != nil {
		return at{}, err
	}
	// In any case: some disks don't tell skill.md from SKILL.md.
	if slices.ContainsFunc(entries, func(d fs.DirEntry) bool { return strings.EqualFold(d.Name(), skillpack.MainFile) }) {
		return at{}, nil
	}
	for path := range files {
		if agenthome.Exists(filepath.Join(key, path)) {
			return at{}, nil
		}
	}
	return at{missing: true}, nil
}

// unchanged reports whether dir has every one of files as it was written, by
// isFile.
func unchanged(dir string, files skillpack.Manifest, isFile func(string, skillpack.Entry) (bool, error)) (bool, error) {
	for _, d := range files.Dirs() {
		// Through a link the files would be someone else's.
		if st, err := os.Lstat(filepath.Join(dir, d)); err != nil || !st.IsDir() {
			return false, unlessMissing(err)
		}
	}
	for path, want := range files {
		if same, err := isFile(filepath.Join(dir, path), want); err != nil || !same {
			return false, err
		}
	}
	return len(files) > 0, nil
}

// isSeen is isFile, without reading a file that did not change since the last
// look.
func (p *skillPass) isSeen(path string, want skillpack.Entry) (bool, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return false, unlessMissing(err)
	}
	now := seenFile{want, st.ModTime()}
	same := p.m.seen[path] == now && st.Mode().IsRegular() && st.Size() == want.Size && st.Mode()&0o100 != 0 == want.Exec
	if !same {
		same, err = isFile(path, want)
	}
	// A file written just now can change again without a new time.
	if same && time.Since(now.mod) > 2*time.Second {
		p.seen[path] = now
	}
	return same, err
}

func isFile(path string, want skillpack.Entry) (bool, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return false, unlessMissing(err)
	}
	if !st.Mode().IsRegular() || st.Size() != want.Size || st.Mode()&0o100 != 0 != want.Exec {
		return false, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false, unlessMissing(err)
	}
	return skillpack.EntryOf(want.Exec, b) == want, nil
}

func unlessMissing(err error) error {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return nil
	}
	return err
}

// extras lists what is in dir besides files: other files, links and empty
// folders.
func extras(dir string, files skillpack.Manifest) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == dir {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			inside, err := os.ReadDir(path)
			if err != nil || len(inside) > 0 {
				return err
			}
		}
		if _, ours := files[rel]; !ours {
			out = append(out, rel)
		}
		return nil
	})
	return out, err
}

// writeFiles makes dir with files in it.
func writeFiles(dir string, files []skillpack.File) error {
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	for _, f := range files {
		path, perm := filepath.Join(dir, f.Path), fs.FileMode(0o644)
		if f.Exec {
			perm = 0o755
		}
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, f.Data, perm)); err != nil {
			return err
		}
	}
	return nil
}

// dropFiles deletes those of files that dir still has as they were written,
// and the folders that empties.
func dropFiles(dir string, files skillpack.Manifest) error {
	// Behind a link, or a file in a folder's place, nothing is Stage's.
	dirs, isDir := append([]string{"."}, files.Dirs()...), map[string]bool{}
	for _, d := range dirs {
		st, err := os.Lstat(filepath.Join(dir, d))
		isDir[d] = err == nil && st.IsDir() && (d == "." || isDir[filepath.Dir(d)])
	}
	// Without the first one, agents no longer see a skill here.
	for _, path := range append([]string{skillpack.MainFile}, slices.Sorted(maps.Keys(files))...) {
		if !isDir[filepath.Dir(path)] {
			continue
		}
		same, err := isFile(filepath.Join(dir, path), files[path])
		if err == nil && same {
			err = os.Remove(filepath.Join(dir, path))
		}
		if err != nil {
			return err
		}
	}
	for _, d := range slices.Backward(dirs) {
		if isDir[d] {
			_ = os.Remove(filepath.Join(dir, d)) // only when empty
		}
	}
	return nil
}
