//go:build unix

package toolpath

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// LoginShell reads PATH after the user's interactive login startup files run.
func LoginShell(ctx context.Context, getenv func(string) string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, ProbeTimeout)
	defer cancel()
	shell := getenv("SHELL")
	if !filepath.IsAbs(shell) {
		if runtime.GOOS == "darwin" {
			shell = darwinShell(ctx, "/usr/bin/id", "/usr/bin/dscl")
		} else {
			shell = passwdShell()
		}
	}
	// sh sees the exported PATH even in fish, where the shell variable is
	// a list. NULs separate the record from login and logout messages.
	cmd := exec.CommandContext(ctx, shell, "-ilc", `/bin/sh -c 'printf "\0`+marker+`\0%s\0" "$PATH"'`)
	path, err := probeOutput(ctx, cmd, 0)
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", errors.New("login shell printed no PATH")
	}
	return path, nil
}

const marker = "__STAGE_TOOLPATH__"

// probeOutput reads one bounded stdout record: a line for account commands
// or a marked, NUL-terminated PATH for the shell.
func probeOutput(ctx context.Context, cmd *exec.Cmd, delimiter byte) (string, error) {
	r, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	if err := cmd.Start(); err != nil {
		return "", err
	}

	stop := context.AfterFunc(ctx, func() { r.Close() })
	record, readErr := readRecord(bufio.NewReader(r), delimiter)
	// Logout hooks can write more than a pipe's capacity. Wait closes the
	// pipe after the shell exits even if a background job inherited it.
	go func() { _, _ = io.Copy(io.Discard, r) }()
	err = cmd.Wait()
	stop()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", err
	}
	return record, readErr
}

func readRecord(r *bufio.Reader, delimiter byte) (string, error) {
	if delimiter == 0 {
		for {
			field, err := r.ReadSlice(0)
			if err != nil && err != bufio.ErrBufferFull {
				return "", err
			}
			if string(field) == marker+"\x00" {
				break
			}
		}
	}
	const maxOutput = 1 << 20
	record, err := bufio.NewReader(io.LimitReader(r, maxOutput)).ReadString(delimiter)
	if err != nil {
		return "", err
	}
	return record[:len(record)-1], nil
}

func darwinShell(ctx context.Context, id, dscl string) string {
	const fallback = "/bin/zsh"
	name, err := probeOutput(ctx, exec.CommandContext(ctx, id, "-un"), '\n')
	if err != nil {
		return fallback
	}
	cmd := exec.CommandContext(ctx, dscl, ".", "-read", "/Users/"+strings.TrimSpace(name), "UserShell")
	out, err := probeOutput(ctx, cmd, '\n')
	shell, ok := strings.CutPrefix(out, "UserShell:")
	shell = strings.TrimSpace(shell)
	if err == nil && ok && filepath.IsAbs(shell) {
		return shell
	}
	return fallback
}

func passwdShell() string {
	f, err := os.Open("/etc/passwd")
	if err == nil {
		defer f.Close()
		uid := strconv.Itoa(os.Getuid())
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fields := strings.Split(sc.Text(), ":")
			if len(fields) == 7 && fields[2] == uid && filepath.IsAbs(fields[6]) {
				return fields[6]
			}
		}
	}
	return "/bin/sh"
}
