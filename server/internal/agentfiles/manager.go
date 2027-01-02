package agentfiles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/agenthome"
	"github.com/flexdinesh/stage/server/internal/filelock"
)

// RecordFile is the record's name in Stage's data folder on the machine.
const RecordFile = "agent-files.json"

// places are the files agents read instructions from. hides is a file in the
// same folder that the agent reads instead.
var places = []struct {
	agent       agenthome.Agent
	name, hides string
}{
	{agent: agenthome.Claude, name: "CLAUDE.md"},
	{agent: agenthome.Codex, name: "AGENTS.md", hides: "AGENTS.override.md"},
	{agent: agenthome.OpenCode, name: "AGENTS.md"},
}

// Manager keeps the shared instructions on this machine.
type Manager struct {
	Home string
	// Record is the file that keeps what Stage wrote. Each Stage data folder
	// has its own, so two installations never undo each other's work.
	Record string
	// Has reports whether a command is on PATH (nil: none is).
	Has func(command string) bool
	// Getenv is the environment the agents run with (nil: default folders).
	Getenv func(string) string

	mu     sync.Mutex
	wanted *Wanted
	last   atomic.Pointer[State]
	// rename is os.Rename (tests stop it halfway).
	rename func(from, to string) error
}

// New keeps the record in dataDir, Stage's data folder on this machine.
func New(home, dataDir string, getenv func(string) string, has func(command string) bool) *Manager {
	return &Manager{Home: home, Record: filepath.Join(dataDir, RecordFile), Getenv: getenv, Has: has}
}

// record is Manager.Record: the files Stage wrote, by path.
type record struct {
	Files map[string]entry `json:"files"`
}

// entry is one file Stage wrote, or took over.
type entry struct {
	Agent string `json:"agent"`
	// SHA is the SHA-256 of the file as Stage knows it. "" until the first
	// write finished.
	SHA string `json:"sha256,omitempty"`
	// Next is the SHA-256 Stage is writing and Temp the file it renames into
	// place. Saved first, so a stop halfway is recognised.
	Next string `json:"next,omitempty"`
	Temp string `json:"temp,omitempty"`
	// Backup is the full path of the person's original.
	Backup string `json:"backup,omitempty"`
	// Taken: the file already held this text, so it is the person's too. It
	// moves aside before the first change and stays when turned off.
	Taken bool `json:"taken,omitempty"`
	// Made is the topmost folder Stage created for the file.
	Made string `json:"made,omitempty"`
	// Restoring: Stage is taking its file away. Saved first, like Next.
	Restoring bool `json:"restoring,omitempty"`
	// Left: turned off, and the changed file stayed.
	Left bool `json:"left,omitempty"`
}

// Apply makes this machine's files what w says and keeps them so (Sync).
func (m *Manager) Apply(w Wanted) *State {
	st, _ := m.run(&w, "")
	return st
}

// Use puts the shared instructions in agent's file, also when that is the
// person's own, edited or deleted. What is there moves aside first.
func (m *Manager) Use(w Wanted, agent string) (*State, error) {
	if !w.On || w.Text == "" {
		return nil, errors.New("the shared instructions are off or empty")
	}
	return m.run(&w, agent)
}

// Sync looks at the files again: a new agent gets the text and an edit shows.
// Nil before the main server said what it wants and a record says there may be
// something to do.
func (m *Manager) Sync() *State {
	if m == nil {
		return nil
	}
	st, _ := m.run(nil, "")
	return st
}

// State is what the last look found; nil before one.
func (m *Manager) State() *State {
	if m == nil {
		return nil
	}
	return m.last.Load()
}

// Off turns the instructions off for good: this machine leaves Stage, or Stage
// leaves it. It returns what stayed because someone changed it or Stage could
// not move it.
func (m *Manager) Off() []string {
	if m == nil {
		return nil
	}
	var kept []string
	for _, f := range m.Apply(Wanted{}).Files {
		kept = append(kept, f.Path)
		if f.Backup != "" {
			kept = append(kept, f.Backup)
		}
	}
	return kept
}

// Existing reads the instructions files there are now, through links.
func (m *Manager) Existing() []Existing {
	out := []Existing{}
	for _, pl := range places {
		path := filepath.Join(pl.agent.Dir(m.Home, m.Getenv), pl.name)
		if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(f, MaxExisting+1))
		_ = f.Close()
		if err != nil || strings.TrimSpace(string(b)) == "" || !utf8.Valid(b) && len(b) <= MaxExisting {
			continue
		}
		e := Existing{Agent: pl.agent.Kind, Path: agenthome.Tilde(m.Home, path), TooLarge: len(b) > MaxExisting}
		if !e.TooLarge {
			e.Text = string(b)
		}
		out = append(out, e)
	}
	return out
}

// lockWait bounds the wait for another process that changes the same files:
// a worker and its `leave` or `uninstall`.
const lockWait = 5 * time.Second

// run brings the files to w (nil: what was wanted last), using agent use's
// file whatever is in it.
func (m *Manager) run(w *Wanted, use string) (*State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case w != nil:
		m.wanted = w
	case m.wanted != nil:
		w = m.wanted
	case agenthome.Exists(m.Record):
		return nil, nil
	default:
		w = &Wanted{}
	}
	st := &State{Wanted: w.Digest(), Files: []File{}}
	if m.Home == "" || !w.On && !agenthome.Exists(m.Record) {
		m.last.Store(st)
		return st, nil
	}
	p := &pass{m: m, w: *w, use: use, rename: m.rename}
	if p.rename == nil {
		p.rename = os.Rename
	}
	targets := p.targets()
	known := false
	for _, t := range targets {
		known = known || t.agent.Kind == use && t.found
	}
	if use != "" && !known {
		return nil, fmt.Errorf("no agent %q on this machine", use)
	}
	unlock, err := p.open()
	if err != nil {
		for _, t := range targets {
			if t.found {
				st.Files = append(st.Files, p.failed(t.file(m.Home), "", recordError{err}))
			}
		}
		m.last.Store(st)
		return st, nil
	}
	defer unlock()
	if w.On {
		for _, t := range targets {
			if _, ok := p.rec.Files[t.path]; !t.found && !ok {
				continue
			}
			if f, ok := p.on(t); ok {
				st.Files = append(st.Files, f)
			}
		}
	}
	for _, path := range slices.Sorted(maps.Keys(p.rec.Files)) {
		// An agent whose folder moved has a file to clean up too.
		if !w.On || !slices.ContainsFunc(targets, func(t target) bool { return t.path == path }) {
			if f, ok := p.off(path); ok {
				st.Files = append(st.Files, f)
			}
		}
	}
	m.last.Store(st)
	return st, nil
}

// pass is one look at the files, under the record's lock.
type pass struct {
	m      *Manager
	w      Wanted
	use    string
	rec    record
	rename func(from, to string) error
}

type target struct {
	agent       agenthome.Agent
	path, hides string
	found       bool
}

func (t target) file(home string) File {
	f := File{Agent: t.agent.Kind, Path: agenthome.Tilde(home, t.path)}
	if t.hides != "" {
		if b, err := os.ReadFile(t.hides); err == nil && strings.TrimSpace(string(b)) != "" {
			f.HiddenBy = agenthome.Tilde(home, t.hides)
		}
	}
	return f
}

func (p *pass) targets() []target {
	var out []target
	for _, pl := range places {
		dir := pl.agent.Dir(p.m.Home, p.m.Getenv)
		t := target{agent: pl.agent, path: filepath.Join(dir, pl.name), found: pl.agent.Found(p.m.Home, p.m.Getenv, p.m.Has)}
		if pl.hides != "" {
			t.hides = filepath.Join(dir, pl.hides)
		}
		out = append(out, t)
	}
	return out
}

// open locks and reads the record. A record that is not JSON counts as lost.
func (p *pass) open() (func(), error) {
	if err := os.MkdirAll(filepath.Dir(p.m.Record), 0o700); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), lockWait)
	defer cancel()
	lock, err := filelock.AcquireContext(ctx, p.m.Record+".lock", 0o600)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p.m.Record)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		lock.Release()
		return nil, err
	}
	if json.Unmarshal(b, &p.rec) != nil || p.rec.Files == nil {
		p.rec.Files = map[string]entry{}
	}
	return lock.Release, nil
}

// recordError is a record Stage could not write, not the agent's file.
type recordError struct{ error }

func (e recordError) Unwrap() error { return e.error }

func (p *pass) save() error {
	if len(p.rec.Files) == 0 {
		if err := os.Remove(p.m.Record); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return recordError{err}
		}
		return nil
	}
	b, err := json.Marshal(p.rec)
	if err == nil {
		err = agenthome.WriteFile(p.m.Record, string(b)+"\n", 0o600)
	}
	if err != nil {
		return recordError{err}
	}
	return nil
}

// set records e for path (nil: nothing) and saves it.
func (p *pass) set(path string, e *entry) error {
	if e == nil {
		delete(p.rec.Files, path)
	} else {
		p.rec.Files[path] = *e
	}
	return p.save()
}

func (p *pass) failed(f File, dir string, err error) File {
	if rec := (recordError{}); errors.As(err, &rec) {
		dir = filepath.Dir(p.m.Record)
	}
	f.Status, f.Problem = StatusFailed, agenthome.Explain(p.m.Home, dir, "the text", err)
	return f
}

// found is what is at a path now.
type found struct {
	missing bool
	// regular: a plain file. Anything else, a link above all, is the
	// person's.
	regular   bool
	text, sha string
}

// maxOurs is above the largest file Stage writes: text, extra and line ends.
const maxOurs = 256 << 10

func look(path string) (found, error) {
	st, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return found{missing: true}, nil
	case err != nil:
		return found{}, err
	case !st.Mode().IsRegular():
		return found{}, nil
	case st.Size() > maxOurs:
		return found{regular: true, text: "too large", sha: "too large"}, nil
	}
	b, err := os.ReadFile(path)
	return found{regular: true, text: string(b), sha: digest(string(b))}, err
}

// settle finishes what an interrupted write left in e, for the file as it is
// now. Nil: Stage has nothing there, so what is there is the person's.
func (p *pass) settle(e entry, cur found) *entry {
	if e.Temp != "" {
		_ = os.Remove(e.Temp)
		e.Temp = ""
	}
	if e.Restoring {
		if e.Backup == "" && cur.missing || e.Backup != "" && !agenthome.Exists(e.Backup) {
			return nil
		}
		e.Restoring = false
	}
	switch {
	case e.Next == "":
	case cur.regular && cur.sha == e.Next:
		e.SHA, e.Next, e.Taken = e.Next, "", false
	case cur.missing && e.SHA == "": // moved aside, not written yet
	case e.SHA != "": // the new text was never written
		e.Next = ""
	case e.Backup == "" || !agenthome.Exists(e.Backup): // nothing moved yet
		if !e.Taken || !cur.regular {
			return nil
		}
		e.SHA, e.Next, e.Backup = cur.sha, "", ""
	default: // moved aside, and someone wrote their own
		e.SHA, e.Next = e.Next, ""
	}
	return &e
}

// on brings t's file up to date. False: nothing to say about it.
func (p *pass) on(t target) (File, bool) {
	f := t.file(p.m.Home)
	dir := filepath.Dir(t.path)
	cur, err := look(t.path)
	if err != nil {
		return p.failed(f, dir, err), true
	}
	var e *entry
	lost := true // no record of this file: it may have been lost
	if known, ok := p.rec.Files[t.path]; ok {
		lost = false
		// A file that stayed when turned off is the person's own now.
		if !known.Left {
			e = p.settle(known, cur)
		}
	}
	written := e != nil && e.SHA != ""
	same := cur.regular && trim(cur.text) == trim(p.w.Text)
	use := p.use == t.agent.Kind
	done := func(status string, err error) (File, bool) {
		if err != nil {
			return p.failed(f, dir, err), true
		}
		f.Status = status
		if e, ok := p.rec.Files[t.path]; ok && e.Backup != "" && status != StatusOwn {
			f.Backup = agenthome.Tilde(p.m.Home, e.Backup)
		}
		if status == StatusOwn || status == StatusEdited {
			f.Aside = agenthome.Tilde(p.m.Home, nextBackup(t.path))
		}
		return f, true
	}
	// keep records e when it changed.
	keep := func(status string) (File, bool) {
		if before, ok := p.rec.Files[t.path]; ok == (e != nil) && (e == nil || before == *e) {
			return done(status, nil)
		}
		return done(status, p.set(t.path, e))
	}
	switch {
	case cur.missing && written && !use:
		if !t.found { // the agent went with its file
			_ = p.set(t.path, nil)
			return f, false
		}
		return keep(StatusRemoved)
	case cur.missing && e == nil && p.w.Text == "":
		return keep(StatusEmpty)
	case cur.missing:
		return done(StatusCurrent, p.put(t, e, false))
	case written && cur.regular && cur.sha == e.SHA:
		if same {
			return keep(StatusCurrent)
		}
		return done(StatusCurrent, p.put(t, e, e.Taken))
	case written && same: // someone put the text back
		e.SHA = cur.sha
		return keep(StatusCurrent)
	case use:
		if !cur.regular && agenthome.IsDir(t.path) && !isLink(t.path) {
			return done("", fmt.Errorf("%s is a folder", t.path))
		}
		return done(StatusCurrent, p.put(t, e, true))
	case written:
		return keep(StatusEdited)
	case p.w.Text == "":
		if cur.regular && trim(cur.text) == "" {
			return keep(StatusEmpty)
		}
		return keep(StatusOwn)
	case cur.regular && trim(cur.text) == "":
		return done(StatusCurrent, p.put(t, e, true))
	case same:
		e = &entry{Agent: t.agent.Kind, SHA: cur.sha, Taken: true}
		if backup := lastBackup(t.path); lost && backup != "" {
			// Stage wrote it and lost the record: the original is beside it.
			e.Taken, e.Backup = false, backup
		}
		return keep(StatusCurrent)
	}
	return keep(StatusOwn)
}

// put writes the text to t's file. With aside, what is there moves aside
// first, and comes back when the write fails. e is what Stage knows of the
// file (nil: nothing).
func (p *pass) put(t target, e *entry, aside bool) error {
	dir := filepath.Dir(t.path)
	made := missingTop(dir)
	next := entry{Agent: t.agent.Kind, Next: digest(p.w.Text), Made: made}
	backup := ""
	if aside {
		backup = nextBackup(t.path)
		next.Backup = backup
	}
	if e != nil {
		next.Taken = e.Taken
		if !aside {
			next.SHA = e.SHA
		}
		if e.Made != "" {
			next.Made = e.Made
		}
		if e.Backup != "" && agenthome.Exists(e.Backup) {
			// The first file Stage moved aside is the one that comes back.
			next.Backup = e.Backup
		}
	}
	tmp, err := agenthome.TempFile(dir, p.w.Text, 0o600)
	if err != nil {
		removeMade(dir, made)
		return err
	}
	next.Temp = tmp
	undo := func(err error) error {
		_ = os.Remove(tmp)
		_ = p.set(t.path, e)
		removeMade(dir, made)
		return err
	}
	if err := p.set(t.path, &next); err != nil {
		return undo(err)
	}
	if aside {
		if err := p.rename(t.path, backup); err != nil {
			return undo(err)
		}
	}
	if err := p.rename(tmp, t.path); err != nil {
		if aside {
			if back := p.rename(backup, t.path); back != nil {
				// The original stays in the backup; the record finishes this
				// write next time.
				return errors.Join(err, back)
			}
		}
		return undo(err)
	}
	next.SHA, next.Next, next.Temp, next.Taken = next.Next, "", "", false
	// A failed save costs nothing: the record already names this text as Next.
	_ = p.set(t.path, &next)
	return nil
}

// off takes Stage's file at path away and brings the original back, unless
// someone changed it. False: nothing of Stage's is there any more.
func (p *pass) off(path string) (File, bool) {
	known := p.rec.Files[path]
	f := File{Agent: known.Agent, Path: agenthome.Tilde(p.m.Home, path)}
	dir := filepath.Dir(path)
	cur, err := look(path)
	if err != nil {
		return p.failed(f, dir, err), true
	}
	left := func(e entry) (File, bool) {
		f.Status = StatusLeft
		if e.Backup != "" && agenthome.Exists(e.Backup) {
			f.Backup = agenthome.Tilde(p.m.Home, e.Backup)
		}
		return f, true
	}
	if known.Left && !cur.missing {
		return left(known)
	}
	e := p.settle(known, cur)
	if e == nil || known.Left {
		removeMade(dir, known.Made)
		_ = p.set(path, nil)
		return f, false
	}
	switch {
	case e.Taken: // it was the person's before Stage
	case !cur.missing && (!cur.regular || cur.sha != e.SHA):
		e.Left = true
		if err := p.set(path, e); err != nil {
			return p.failed(f, dir, err), true
		}
		return left(*e)
	default:
		if e.Backup != "" && !agenthome.Exists(e.Backup) {
			e.Backup = "" // someone took it
		}
		e.Restoring = true
		if err = p.set(path, e); err != nil {
			break
		}
		if e.Backup != "" {
			// One step: the original is never without a name.
			err = p.rename(e.Backup, path)
		} else if !cur.missing {
			err = os.Remove(path)
		}
	}
	if err != nil {
		return p.failed(f, dir, err), true
	}
	removeMade(dir, e.Made)
	// A failed save is settled next time (Restoring).
	_ = p.set(path, nil)
	return f, false
}

const backupSuffix = ".before-stage"

func backupName(path string, n int) string {
	if n == 1 {
		return path + backupSuffix
	}
	return fmt.Sprintf("%s%s-%d", path, backupSuffix, n)
}

func nextBackup(path string) string {
	n := 1
	for agenthome.Exists(backupName(path, n)) {
		n++
	}
	return backupName(path, n)
}

// lastBackup is the newest backup of path ("": none).
func lastBackup(path string) string {
	last := ""
	for n := 1; agenthome.Exists(backupName(path, n)); n++ {
		last = backupName(path, n)
	}
	return last
}

// missingTop is the topmost folder that creating dir would make ("": none).
func missingTop(dir string) string {
	top := ""
	for !agenthome.Exists(dir) {
		top = dir
		dir = filepath.Dir(dir)
	}
	return top
}

// removeMade removes the folders Stage made, from dir up to made, while they
// are empty.
func removeMade(dir, made string) {
	for made != "" && os.Remove(dir) == nil && dir != made {
		dir = filepath.Dir(dir)
	}
}

func isLink(path string) bool {
	st, err := os.Lstat(path)
	return err == nil && st.Mode()&fs.ModeSymlink != 0
}
