// Package consumer binds one operator-selected program to the main machine.
// No worker operation, PATH lookup or agent-supplied launch parameters.
package consumer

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
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/machine"
	"github.com/flexdinesh/stage/server/internal/secretuse"
	"golang.org/x/sys/unix"
)

type policy struct {
	Project int64             `json:"projectId"`
	Team    int64             `json:"teamId"`
	Account int64             `json:"accountId"`
	Command secretuse.Command `json:"command"`
	SHA256  string            `json:"sha256"`
	Timeout int               `json:"timeoutSeconds"`
}

type pin struct {
	policy
	exe, dir os.FileInfo
}

// New reads only public operator configuration. Errors are safe for the
// startup log. Never include parser diagnostics, arguments or OS errors.
func New(local *machine.Local, shared bool, raw string) (secretuse.Provider, error) {
	profile := local.Profile()
	if local.ID() != db.LocalMachine || !profile.LocalProcesses ||
		(profile.Kind != harness.ProfileDesktop && profile.Kind != harness.ProfileServer) {
		return nil, errors.New("use the local desktop service or stage serve --local-harnesses")
	}
	if os.Geteuid() == 0 || os.Getuid() != os.Geteuid() || os.Getgid() != os.Getegid() {
		return nil, errors.New("run Stage as an unprivileged user")
	}
	p := pin{policy: policy{Timeout: 30}}
	invalid := errors.New("check projectId, command, sha256 and timeoutSeconds in STAGE_SECRET_CONSUMER")
	dec := jsontext.NewDecoder(strings.NewReader(raw))
	for {
		t, err := dec.ReadToken()
		if err == io.EOF {
			break
		}
		if err != nil || t.Kind() == 'n' {
			return nil, invalid
		}
	}
	if json.Unmarshal([]byte(raw), &p.policy, json.RejectUnknownMembers(true)) != nil ||
		p.Project <= 0 || !p.Command.Valid() || p.Timeout < 1 || p.Timeout > 60 {
		return nil, invalid
	}
	if shared && (p.Team <= 0 || p.Account <= 0) || !shared && (p.Team != 0 || p.Account != 0) {
		return nil, errors.New("set positive teamId and accountId only for shared access")
	}
	// Never treat stdin as a shell program. This catches common setup
	// mistakes. Only the operator can establish what a native binary does.
	switch filepath.Base(p.Command.Executable) {
	case "sh", "bash", "dash", "ash", "zsh", "ksh", "csh", "tcsh", "fish", "pwsh":
		return nil, errors.New("choose a dedicated native consumer instead of a shell")
	}
	p.exe = trustedPath(p.Command.Executable, false)
	p.dir = trustedPath(p.Command.Dir, true)
	if p.exe == nil || p.dir == nil || !p.verify() {
		return nil, errors.New("check canonical paths, permissions, native executable and SHA-256")
	}
	digest := sha256.Sum256([]byte(raw))
	target := secretuse.HostTarget{ID: hex.EncodeToString(digest[:]), Command: p.Command, Run: p.run}
	return func(ctx context.Context, r db.HostRun) (secretuse.HostTarget, bool) {
		if ctx.Err() != nil || r.MachineID != local.ID() || r.ProjectID != p.Project || r.Personal == shared ||
			shared && (r.Owner.TeamID != p.Team || r.Owner.InitiatorUserID != p.Account) ||
			!p.current() {
			return secretuse.HostTarget{}, false
		}
		return target, true
	}, nil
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

func (p *pin) current() bool {
	exe := trustedPath(p.Command.Executable, false)
	dir := trustedPath(p.Command.Dir, true)
	return exe != nil && dir != nil && os.SameFile(p.exe, exe) && os.SameFile(p.dir, dir) &&
		p.exe.Size() == exe.Size() && p.exe.ModTime() == exe.ModTime() && unix.Access(p.Command.Dir, unix.X_OK) == nil
}

// Rehash at dispatch, outside the review lock. The host account, operating
// system and consumer (including dynamic libraries) must remain trusted.
func (p *pin) verify() bool {
	if !p.current() {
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
	return err == nil && hex.EncodeToString(h.Sum(nil)) == p.SHA256 && p.current()
}

func (p *pin) run(parent context.Context, in io.Reader) secretuse.State {
	ctx, cancel := context.WithTimeout(parent, time.Duration(p.Timeout)*time.Second)
	defer cancel()
	if !p.verify() || ctx.Err() != nil {
		return secretuse.Unknown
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
		return secretuse.Failed
	}
	err := cmd.Wait()
	_ = kill() // stop any descendants still in the group on normal exit
	if ctx.Err() != nil {
		return secretuse.Unknown
	}
	if err != nil {
		return secretuse.Failed
	}
	return secretuse.Succeeded
}
