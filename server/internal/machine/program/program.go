// Package program pins one native stdin consumer on the machine that runs it.
package program

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/machine"
	"golang.org/x/sys/unix"
)

// Command is an argv vector, never interpreted by a shell.
type Command struct {
	Executable string   `json:"executable"`
	Args       []string `json:"args"`
	Dir        string   `json:"dir"`
}

func (c Command) Valid() bool { return c.Args != nil && c.WellFormed() }

// WellFormed also permits omitted argv for the isolated launch proof.
func (c Command) WellFormed() bool {
	if !path.IsAbs(c.Executable) || !path.IsAbs(c.Dir) || len(c.Args) > 64 {
		return false
	}
	remaining := 8192
	for _, s := range append([]string{c.Executable, c.Dir}, c.Args...) {
		remaining -= len(s)
		if remaining < 0 || !utf8.ValidString(s) || strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
			return false
		}
	}
	return true
}

type Policy struct {
	Project int64   `json:"projectId"`
	Team    int64   `json:"teamId"`
	Account int64   `json:"accountId"`
	Command Command `json:"command"`
	SHA256  string  `json:"sha256"`
	Timeout int     `json:"timeoutSeconds"`
}

type WorkerPolicy struct {
	Policy
	Machine      int64  `json:"machineId"`
	Registration string `json:"registration"`
	Origin       string `json:"origin"`
}

func ID(raw string) string {
	digest := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(digest[:])
}

func LocalPolicy(raw string, shared bool) (Policy, error) {
	p := Policy{Timeout: 30}
	err := parse(raw, shared, &p, &p)
	return p, err
}

func RemotePolicy(raw, origin string) (WorkerPolicy, error) {
	p := WorkerPolicy{Policy: Policy{Timeout: 30}}
	if err := parse(raw, true, &p.Policy, &p); err != nil {
		return WorkerPolicy{}, err
	}
	validDigest := func(v string) bool { return len(v) == 64 && strings.Trim(v, "0123456789abcdef") == "" }
	if p.Machine <= 1 || !strings.HasPrefix(origin, "https://") || p.Origin != origin ||
		!validDigest(p.Registration) || !validDigest(p.SHA256) {
		return WorkerPolicy{}, errors.New("check HTTPS origin, machineId, registration and sha256")
	}
	return p, nil
}

func parse(raw string, shared bool, p *Policy, dest any) error {
	invalid := errors.New("check projectId, command, sha256 and timeoutSeconds in consumer policy")
	dec := jsontext.NewDecoder(strings.NewReader(raw))
	for {
		t, err := dec.ReadToken()
		if err == io.EOF {
			break
		}
		if err != nil || t.Kind() == 'n' {
			return invalid
		}
	}
	if json.Unmarshal([]byte(raw), dest, json.RejectUnknownMembers(true)) != nil ||
		p.Project <= 0 || !p.Command.Valid() || p.Timeout < 1 || p.Timeout > 60 {
		return invalid
	}
	if shared && (p.Team <= 0 || p.Account <= 0) || !shared && (p.Team != 0 || p.Account != 0) {
		return errors.New("set positive teamId and accountId only for shared access")
	}

	return nil
}

type Pin struct {
	Policy
	exe, dir os.FileInfo
}

func Open(local *machine.Local, policy Policy) (*Pin, error) {
	profile := local.Profile()
	if !profile.LocalProcesses ||
		(profile.Kind != harness.ProfileDesktop && profile.Kind != harness.ProfileServer) {
		return nil, errors.New("use the local desktop service or stage serve --local-harnesses")
	}
	if os.Geteuid() == 0 || os.Getuid() != os.Geteuid() || os.Getgid() != os.Getegid() {
		return nil, errors.New("run Stage as an unprivileged user")
	}

	p := &Pin{Policy: policy}
	// Never treat stdin as a shell program. This catches common setup
	// mistakes. Only the operator can establish what a native binary does.
	switch filepath.Base(p.Command.Executable) {
	case "sh", "bash", "dash", "ash", "zsh", "ksh", "csh", "tcsh", "fish", "pwsh":
		return nil, errors.New("choose a dedicated native consumer instead of a shell")
	}
	p.exe = trustedPath(p.Command.Executable, false)
	p.dir = trustedPath(p.Command.Dir, true)
	if p.exe == nil || p.dir == nil || !p.Verify() {
		return nil, errors.New("check canonical paths, permissions, native executable and SHA-256")
	}

	return p, nil
}

// Refuse redirects and writable path components. A sticky system temp
// directory may contain a private directory but cannot itself be the cwd.
func trustedPath(path string, dir bool) os.FileInfo {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil
	}
	var leaf os.FileInfo
	for name := path; ; name = filepath.Dir(name) {
		fi, err := os.Lstat(name)
		if err != nil {
			return nil
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok || st.Uid != 0 && int(st.Uid) != os.Geteuid() {
			return nil
		}
		mode := fi.Mode()
		if mode.Perm()&0022 != 0 && !(name != path && st.Uid == 0 && mode&os.ModeSticky != 0) {
			return nil
		}
		if name == path && !dir {
			if !mode.IsRegular() || mode&(os.ModeSetuid|os.ModeSetgid) != 0 || unix.Access(name, unix.X_OK) != nil {
				return nil
			}
		} else if !fi.IsDir() {
			return nil
		}
		if name == path {
			leaf = fi
		}
		if name == "/" {
			return leaf
		}
	}
}

func (p *Pin) Current() bool {
	exe := trustedPath(p.Command.Executable, false)
	dir := trustedPath(p.Command.Dir, true)
	return exe != nil && dir != nil && os.SameFile(p.exe, exe) && os.SameFile(p.dir, dir) &&
		p.exe.Size() == exe.Size() && p.exe.ModTime() == exe.ModTime() && unix.Access(p.Command.Dir, unix.X_OK) == nil
}

// Rehash at dispatch, outside the review lock. The host account, operating
// system and consumer (including dynamic libraries) must remain trusted.
func (p *Pin) Verify() bool {
	if !p.Current() {
		return false
	}
	f, err := os.Open(p.Command.Executable)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(info, p.exe) || !nativeProgram(f) {
		return false
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	return err == nil && hex.EncodeToString(h.Sum(nil)) == p.SHA256 && p.Current()
}

func (p *Pin) Run(parent context.Context, in io.Reader) string {
	ctx, cancel := context.WithTimeout(parent, time.Duration(p.Timeout)*time.Second)
	defer cancel()
	if !p.Verify() || ctx.Err() != nil {
		return "unknown"
	}
	c := p.Command
	cmd := exec.CommandContext(ctx, c.Executable, c.Args...)
	cmd.Dir, cmd.Env = c.Dir, []string{}
	// The service already validated and framed exactly one line. Both
	// output streams go to the null device, even for a noisy child.
	cmd.Stdin = io.LimitReader(in, 4097)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	kill := func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.Cancel = kill
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return "failed"
	}
	err := cmd.Wait()
	_ = kill() // stop any descendants still in the group on normal exit
	if ctx.Err() != nil {
		return "unknown"
	}
	if err != nil {
		return "failed"
	}
	return "succeeded"
}
