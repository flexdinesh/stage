// Package toolpath finds the CLIs harnesses run and the PATH their
// processes get. A service manager (launchd, systemd) or a GUI launch starts
// Stage with a minimal PATH, so the user's tools (pnpm, mise, nvm, Homebrew)
// are found through the login shell's PATH and the usual install dirs.
package toolpath

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Tools finds harness CLIs and the PATH their processes run with.
type Tools interface {
	// LookPath resolves a command name, absolute path or ~/ path to an
	// executable, searching PATH.
	LookPath(file string) (string, error)
	// PATH is the process PATH, then the login shell's, then Dirs.
	PATH() string
	// Refresh re-reads the login shell's PATH (rate limited), so a CLI
	// installed after Stage started is found without a restart.
	Refresh()
}

// ProbeTimeout bounds one login-shell PATH read.
const ProbeTimeout = 3 * time.Second

// MinRefresh is the shortest interval between two login-shell reads.
const MinRefresh = 5 * time.Second

// Resolver is Tools for this process. The login shell is read on first
// use and cached. A failed refresh keeps the last successful shell PATH.
type Resolver struct {
	// Getenv reads the environment (nil: os.Getenv).
	Getenv func(string) string
	// Home overrides HOME for installer directories and ~/ paths.
	Home string
	// Probe reads the login shell's PATH (nil: LoginShell).
	Probe func(ctx context.Context) (string, error)

	mu    sync.Mutex
	shell string
	at    time.Time
}

// Process is a Resolver that never runs a shell: the process PATH plus
// Dirs (tests and callers without a machine).
func Process() *Resolver {
	return &Resolver{Probe: func(context.Context) (string, error) { return "", nil }}
}

func (r *Resolver) getenv(k string) string {
	if r.Getenv != nil {
		return r.Getenv(k)
	}
	return os.Getenv(k)
}

func (r *Resolver) home() string {
	if r.Home != "" {
		return r.Home
	}
	return r.getenv("HOME")
}

// PATH implements Tools.
func (r *Resolver) PATH() string {
	return Merge(r.getenv("PATH"), r.shellPath(), strings.Join(Dirs(r.home()), string(os.PathListSeparator)))
}

// Refresh implements Tools.
func (r *Resolver) Refresh() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if time.Since(r.at) < MinRefresh {
		return
	}
	r.probe()
}

func (r *Resolver) shellPath() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.at.IsZero() {
		r.probe()
	}
	return r.shell
}

// probe reads the shell PATH; r.mu is held.
func (r *Resolver) probe() {
	probe := r.Probe
	if probe == nil {
		probe = func(ctx context.Context) (string, error) { return LoginShell(ctx, r.getenv) }
	}
	ctx, cancel := context.WithTimeout(context.Background(), ProbeTimeout)
	defer cancel()
	p, err := probe(ctx)
	if err == nil && ctx.Err() == nil {
		r.shell = p
	}
	r.at = time.Now()
}

// LookPath implements Tools.
func (r *Resolver) LookPath(file string) (string, error) {
	file = strings.TrimSpace(file)
	if file == "" {
		return "", &exec.Error{Name: file, Err: exec.ErrNotFound}
	}
	if strings.HasPrefix(file, "~/") {
		home := r.home()
		if !filepath.IsAbs(home) {
			return "", &exec.Error{Name: file, Err: exec.ErrNotFound}
		}
		file = filepath.Join(home, file[2:])
	}
	if strings.ContainsRune(file, filepath.Separator) {
		if !executable(file) {
			return "", &exec.Error{Name: file, Err: exec.ErrNotFound}
		}
		return filepath.Abs(file)
	}
	for _, d := range filepath.SplitList(r.PATH()) {
		if p := filepath.Join(d, file); executable(p) {
			return p, nil
		}
	}
	return "", &exec.Error{Name: file, Err: exec.ErrNotFound}
}

func executable(p string) bool {
	// p always contains a separator, so LookPath checks effective execute
	// access without searching the process PATH.
	resolved, err := exec.LookPath(p)
	if err != nil {
		return false
	}
	st, err := os.Stat(resolved)
	return err == nil && st.Mode().IsRegular()
}

// Dirs are where installers put CLIs and runtimes when the PATH lacks
// them; searched after the process and login-shell PATH.
func Dirs(home string) []string {
	var dirs []string
	if home != "" {
		for _, d := range []string{
			".local/bin", ".npm-global/bin", ".bun/bin", ".volta/bin",
			".local/share/pnpm", ".local/share/pnpm/bin", "Library/pnpm", "Library/pnpm/bin",
			".local/share/mise/shims", ".opencode/bin",
		} {
			dirs = append(dirs, filepath.Join(home, d))
		}
	}
	return append(dirs, "/usr/local/bin", "/opt/homebrew/bin", "/usr/bin", "/bin")
}

// Merge joins PATH lists in order, dropping empty, relative and repeated
// entries.
func Merge(lists ...string) string {
	var out []string
	seen := make(map[string]bool)
	for _, l := range lists {
		for _, d := range filepath.SplitList(l) {
			if !filepath.IsAbs(d) || seen[d] {
				continue
			}
			out = append(out, d)
			seen[d] = true
		}
	}
	return strings.Join(out, string(os.PathListSeparator))
}

// Env is env with PATH replaced by binDir (when set: a script shim finds
// the runtime installed next to it) and then path.
func Env(env []string, path, binDir string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if k, _, _ := strings.Cut(kv, "="); k == "PATH" {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "PATH="+Merge(binDir, path))
}
