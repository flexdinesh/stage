// Package agenthome is where coding agents keep their files in a person's home
// directory, and how Stage writes there. agentskill and agentfiles share it.
package agenthome

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Agent is a coding agent: found by its command on PATH or its folder.
type Agent struct {
	// Kind is its harness kind.
	Kind string
	// command is its CLI.
	command string
	// dir is its folder below the home directory; env names the variable that
	// moves it ("": none).
	dir, env string
}

// The agents whose files Stage writes.
var (
	Claude   = Agent{Kind: "claude", command: "claude", dir: ".claude", env: "CLAUDE_CONFIG_DIR"}
	Codex    = Agent{Kind: "codex", command: "codex", dir: ".codex", env: "CODEX_HOME"}
	OpenCode = Agent{Kind: "opencode", command: "opencode", dir: ".config/opencode"}
)

// Dir is the agent's folder. getenv (nil: the default folder) is the
// environment the agent runs with.
func (a Agent) Dir(home string, getenv func(string) string) string {
	if a.env != "" && getenv != nil {
		if d := getenv(a.env); filepath.IsAbs(d) {
			return filepath.Clean(d)
		}
	}
	return filepath.Join(home, a.dir)
}

// Found reports whether the agent is on this machine. has looks a command up
// on PATH (nil: none is).
func (a Agent) Found(home string, getenv func(string) string, has func(string) bool) bool {
	return has != nil && has(a.command) || IsDir(a.Dir(home, getenv))
}

// Problem is why Stage could not write a file, and the fix.
type Problem struct {
	Summary string `json:"summary"`
	Message string `json:"message"`
	// Command fixes it, when one command does.
	Command string `json:"command,omitempty"`
}

// Explain explains err, met while writing what (such as "the skill") below
// dir. The same error reads the same each time: the system's own words, without
// the temporary file it happened to.
func Explain(home, dir, what string, err error) *Problem {
	at := Tilde(home, dir)
	why := strings.ReplaceAll(err.Error(), home, "~")
	if errno := syscall.Errno(0); errors.As(err, &errno) {
		why = errno.Error()
	}
	p := &Problem{Summary: "can't write its folder", Message: fmt.Sprintf("Stage couldn't write to %s: %s", at, why)}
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
		p.Message = fmt.Sprintf("%s is read-only. If another tool manages it, add %s there.", at, what)
	case errors.Is(err, syscall.EDQUOT):
		p.Summary = "your disk quota is used up"
		p.Message = "Your disk quota is used up. Free some space."
	case errors.Is(err, syscall.ENOSPC):
		p.Summary = "the disk is full"
		p.Message = "The disk is full. Free some space."
	}
	return p
}

// Tilde is path with the home directory as ~.
func Tilde(home, path string) string {
	if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
		return "~/" + rest
	}
	return path
}

// WriteFile replaces path, through the links in it, in one step.
func WriteFile(path, text string, perm fs.FileMode) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	tmp, err := TempFile(filepath.Dir(path), text, perm)
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// TempFile writes text to a new file in dir, ready to be renamed into place.
func TempFile(dir, text string, perm fs.FileMode) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, ".stage-*")
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(text)
	if err = errors.Join(err, f.Chmod(perm), f.Close()); err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// IsDir reports whether path is a folder, or a link to one.
func IsDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// Exists reports whether path names anything, a broken link included.
func Exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
