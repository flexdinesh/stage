package agentskill

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Statuses of a State and a Place.
const (
	// StatusCurrent: installed and this version's.
	StatusCurrent = "current"
	// StatusEdited: someone changed the file, so Stage leaves it alone.
	StatusEdited = "edited"
	// StatusFailed: Stage could not write it (Problem).
	StatusFailed = "failed"
	// StatusRemoved: the user removed it; only Install brings it back.
	StatusRemoved = "removed"
	// StatusNone (State only): no coding agent found here.
	StatusNone = "none"
)

// Actions of Do.
const (
	ActionInstall = "install"
	ActionRemove  = "remove"
)

// State is the skill on one machine.
type State struct {
	// Status is the worst of Places.
	Status string  `json:"status"`
	Places []Place `json:"places"`
}

// Place is one folder agents read skills from.
type Place struct {
	// Dir is the skill's folder, with the home directory as ~.
	Dir string `json:"dir"`
	// Agents are the agents found here that read it, by harness kind. Empty:
	// only others do.
	Agents  []string `json:"agents"`
	Status  string   `json:"status"`
	Problem *Problem `json:"problem,omitempty"`
}

// Problem is why Stage could not write a place, and the fix.
type Problem struct {
	Summary string `json:"summary"`
	Message string `json:"message"`
	// Command fixes it, when one command does.
	Command string `json:"command,omitempty"`
}

// agent is a coding agent: on PATH as command, or with a home folder.
type agent struct{ kind, command, home string }

// root is a folder of skills below the home directory. Claude Code reads only
// its own; the other agents share ~/.agents/skills.
type root struct {
	key, dir string
	agents   []agent
	// shared: agents Stage does not know read it too, so an existing folder
	// is reason enough to install there.
	shared bool
}

var roots = []root{
	{key: "claude", dir: ".claude/skills", agents: []agent{{"claude", "claude", ".claude"}}},
	{key: "agents", dir: ".agents/skills", agents: []agent{{"codex", "codex", ".codex"}, {"opencode", "opencode", ".config/opencode"}}, shared: true},
}

// Manager installs, updates and removes the skill on this machine.
type Manager struct {
	Home string
	// CLI is the installed CLI's name.
	CLI string
	// Record is the file that keeps what Stage installed and the user removed.
	Record string
	// Has reports whether a command is on PATH (nil: none is).
	Has func(command string) bool
	// Managed reports whether the running binary is the installed one (nil:
	// yes). Sync leaves the files alone otherwise: a developer's build, or a
	// process older than the files an update just wrote.
	Managed func() bool

	mu   sync.Mutex
	last atomic.Pointer[State]
}

// record is Manager.Record: each root's last known state.
type record struct {
	// Name is the skill's name when it was written.
	Name  string            `json:"name"`
	Roots map[string]string `json:"roots"`
}

// Record states of a root.
const (
	recInstalled = "installed"
	recOff       = "off"
)

// Sync installs the skill for the agents found here and updates the copies
// nobody changed. A copy the user removed stays away. Nil: this build does not
// manage the skill.
func (m *Manager) Sync() *State {
	if m == nil {
		return nil
	}
	if m.Home == "" || m.Managed != nil && !m.Managed() {
		m.last.Store(nil)
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.each(m.sync)
}

// State is what the last Sync or Do found; nil before one, and when this
// build does not manage the skill.
func (m *Manager) State() *State {
	if m == nil {
		return nil
	}
	return m.last.Load()
}

// Watch syncs now and every interval until ctx ends, so a new agent gets the
// skill and an edit shows.
func (m *Manager) Watch(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		m.Sync()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Do runs action for the user: Install also replaces edited copies and brings
// removed ones back; Remove keeps them away. Both keep an edited copy beside
// the skill as SKILL.md.edited.
func (m *Manager) Do(action string) (*State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch action {
	case ActionInstall:
		return m.each(m.install), nil
	case ActionRemove:
		return m.each(m.remove), nil
	}
	return nil, fmt.Errorf("unknown skill action %q: want install or remove", action)
}

// Uninstall reads what Stage installed now, before stage uninstall deletes the
// record. The function it returns deletes the unchanged copies and returns the
// edited ones, which stay.
func (m *Manager) Uninstall() func() (kept []string) {
	rec := m.read()
	return func() []string { return m.uninstall(rec) }
}

func (m *Manager) uninstall(rec record) (kept []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range roots {
		if rec.Roots[r.key] != recInstalled {
			continue
		}
		dir := filepath.Join(m.Home, r.dir, rec.name(m.CLI))
		if text, err := os.ReadFile(filepath.Join(dir, "SKILL.md")); err == nil && !Untouched(string(text)) {
			kept = append(kept, dir)
			continue
		}
		_ = drop(dir)
	}
	return kept
}

func (r record) name(cli string) string {
	if r.Name != "" {
		return r.Name
	}
	return Name(cli)
}

func (m *Manager) read() record {
	var rec record
	if b, err := os.ReadFile(m.Record); err == nil {
		_ = json.Unmarshal(b, &rec)
	}
	if rec.Roots == nil {
		rec.Roots = map[string]string{}
	}
	return rec
}

// step brings one root up to date. dir is the skill's folder, known what the
// record says; it returns the place's status, what to record and the error
// that stopped it.
type step func(r root, dir, known string, used bool) (status, next string, err error)

func (m *Manager) each(run step) *State {
	rec := m.read()
	name := Name(m.CLI)
	before, _ := json.Marshal(rec)
	if rec.Name != "" && rec.Name != name {
		// The CLI was renamed: the skill moves with it.
		for _, r := range roots {
			old := filepath.Join(m.Home, r.dir, rec.Name)
			if text, err := os.ReadFile(filepath.Join(old, "SKILL.md")); rec.Roots[r.key] == recInstalled && err == nil && Untouched(string(text)) {
				_ = drop(old)
				delete(rec.Roots, r.key)
			}
		}
	}
	rec.Name = name
	st := &State{Status: StatusNone, Places: []Place{}}
	for _, r := range roots {
		dir := filepath.Join(m.Home, r.dir, name)
		p := Place{Dir: "~/" + r.dir + "/" + name, Agents: []string{}}
		for _, a := range r.agents {
			if m.Has != nil && m.Has(a.command) || isDir(filepath.Join(m.Home, a.home)) {
				p.Agents = append(p.Agents, a.kind)
			}
		}
		used := len(p.Agents) > 0 || r.shared && isDir(filepath.Join(m.Home, r.dir))
		if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); !used && err != nil {
			continue
		}
		status, next, err := run(r, dir, rec.Roots[r.key], used)
		if err != nil {
			p.Problem = m.problem(filepath.Join(m.Home, r.dir), err)
		}
		if next == "" {
			delete(rec.Roots, r.key)
		} else {
			rec.Roots[r.key] = next
		}
		p.Status = status
		st.Places = append(st.Places, p)
	}
	for _, s := range []string{StatusFailed, StatusEdited, StatusCurrent, StatusRemoved} {
		if slices.ContainsFunc(st.Places, func(p Place) bool { return p.Status == s }) {
			st.Status = s
			break
		}
	}
	if after, err := json.Marshal(rec); err == nil && string(after) != string(before) && (len(rec.Roots) > 0 || exists(m.Record)) {
		// Losing the record costs only a removal made by hand.
		_ = writeFile(m.Record, string(after)+"\n", 0o600)
	}
	m.last.Store(st)
	return st
}

func (m *Manager) sync(r root, dir, known string, _ bool) (string, string, error) {
	path := filepath.Join(dir, "SKILL.md")
	text, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// The user deleted it: same as Remove. Without the folder around it
		// the agent itself was set up again.
		if known == recOff || known == recInstalled && isDir(filepath.Join(m.Home, r.dir)) {
			return StatusRemoved, recOff, nil
		}
	case err != nil:
		return StatusFailed, known, err
	case string(text) == File(m.CLI):
		return StatusCurrent, recInstalled, nil
	case !Untouched(string(text)):
		return StatusEdited, recInstalled, nil
	}
	if err := writeFile(path, File(m.CLI), 0o644); err != nil {
		return StatusFailed, known, err
	}
	return StatusCurrent, recInstalled, nil
}

func (m *Manager) install(_ root, dir, known string, _ bool) (string, string, error) {
	path := filepath.Join(dir, "SKILL.md")
	if err := keepEdited(path); err != nil {
		return StatusFailed, known, err
	}
	if err := writeFile(path, File(m.CLI), 0o644); err != nil {
		return StatusFailed, known, err
	}
	return StatusCurrent, recInstalled, nil
}

func (m *Manager) remove(_ root, dir, known string, used bool) (string, string, error) {
	if err := keepEdited(filepath.Join(dir, "SKILL.md")); err != nil {
		return StatusFailed, known, err
	}
	if err := drop(dir); err != nil {
		return StatusFailed, known, err
	}
	return StatusRemoved, recOff, nil
}

// keepEdited moves a changed SKILL.md aside, where agents do not read it.
func keepEdited(path string) error {
	text, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || Untouched(string(text)) {
		return err
	}
	to := path + ".edited"
	for n := 2; exists(to); n++ {
		to = fmt.Sprintf("%s.edited-%d", path, n)
	}
	return os.Rename(path, to)
}

// drop removes the skill in dir, and dir when nothing else is in it. A linked
// dir loses only its link.
func drop(dir string) error {
	st, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if st.Mode()&fs.ModeSymlink != 0 {
		return os.Remove(dir)
	}
	if err := os.Remove(filepath.Join(dir, "SKILL.md")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	_ = os.Remove(dir) // only when empty
	return nil
}

// writeFile replaces path, through the links in it, in one step.
func writeFile(path, text string, perm fs.FileMode) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".stage-*")
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	err = errors.Join(err, f.Chmod(perm), f.Close())
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// problem explains err, met while writing below dir.
func (m *Manager) problem(dir string, err error) *Problem {
	at := strings.Replace(dir, m.Home, "~", 1)
	p := &Problem{Summary: "can't write its folder", Message: fmt.Sprintf("Stage couldn't write to %s: %s", at, strings.ReplaceAll(err.Error(), m.Home, "~"))}
	switch {
	case errors.Is(err, fs.ErrPermission):
		p.Summary = "no permission to write"
		p.Message = fmt.Sprintf("Your user can't write to %s. Make it writable.", at)
		if st, serr := os.Stat(dir); serr == nil {
			if own, ok := st.Sys().(*syscall.Stat_t); ok && int(own.Uid) != os.Getuid() {
				p.Message = fmt.Sprintf("Your user doesn't own %s. Take it back with:", at)
				p.Command = `sudo chown -R "$(id -un)" ` + at
			}
		}
	case errors.Is(err, syscall.EROFS):
		p.Summary = "its folder is read-only"
		p.Message = fmt.Sprintf("%s is read-only. If another tool manages it, add the skill there.", at)
	case errors.Is(err, syscall.ENOSPC):
		p.Summary = "the disk is full"
		p.Message = "The disk is full. Free some space."
	}
	return p
}

func isDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
