package claudecode_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/flexdinesh/stage/server/internal/claudecode"
	"github.com/flexdinesh/stage/server/internal/claudecode/claudetest"
	"github.com/flexdinesh/stage/server/internal/claudecode/claudetest/fakestate"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Readiness per platform and Claude Code version: macOS and x64 Windows
// from 2.1.285, Arm Windows from 2.1.334, x64 and Arm Linux from 2.1.335;
// other platforms never. The machine's reason comes before the login, the
// login before the version.
func TestDesktopReadiness(t *testing.T) {
	for _, c := range []struct {
		platform, method, version, host string
		exists                          bool
		reason                          string
	}{
		{platform: "darwin/arm64", version: "2.1.285", exists: true},
		{platform: "darwin/amd64", version: "2.1.284", exists: true, reason: "Needs Claude Code 2.1.285 or later."},
		{platform: "windows/amd64", version: "2.1.285", exists: true},
		{platform: "windows/arm64", version: "2.1.333", exists: true, reason: "Needs Claude Code 2.1.334 or later."},
		{platform: "windows/arm64", version: "2.1.334", exists: true},
		{platform: "linux/amd64", version: "2.1.334", exists: true, reason: "Needs Claude Code 2.1.335 or later."},
		{platform: "linux/amd64", version: "2.1.335", exists: true},
		{platform: "linux/arm64", version: "2.2.0", exists: true},
		{platform: "linux/arm64", version: "", exists: true, reason: "Needs Claude Code 2.1.335 or later."},
		{platform: "linux/amd64", version: "2.1.335", method: "api_key", exists: true, reason: "Needs a claude.ai login."},
		{platform: "linux/amd64", version: "2.1.300", method: "api_key", host: "Not available over SSH.", exists: true, reason: "Not available over SSH."},
		{platform: "linux/386", version: "2.1.335"},
		{platform: "windows/386", version: "2.1.335"},
		{platform: "freebsd/amd64", version: "2.1.335"},
	} {
		method := c.method
		if method == "" {
			method = "claude.ai"
		}
		exists, reason := claudecode.DesktopReadiness(c.platform, method, c.version, c.host)
		if exists != c.exists || reason != c.reason {
			t.Errorf("%s %s %s host %q: (%v, %q), want (%v, %q)", c.platform, method, c.version, c.host, exists, reason, c.exists, c.reason)
		}
	}
}

// On Linux the machine check follows Claude Code: never in Docker or over
// SSH, the app present when a claude:// handler is registered, and a
// display (DISPLAY or WAYLAND_DISPLAY) in the environment Claude Code runs
// with, else borrowed with the session's other graphical variables from
// the systemd user manager.
func TestCheckDesktopHostLinux(t *testing.T) {
	dockerenv := filepath.Join(t.TempDir(), ".dockerenv")
	desktopSession := []string{"DISPLAY=:1", "WAYLAND_DISPLAY=wayland-0", "XAUTHORITY=/run/user/1000/xauth", "XDG_SESSION_TYPE=wayland", "XDG_CURRENT_DESKTOP=GNOME", "DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus", "LANG=C"}
	registered := func([]string) bool { return true }
	for _, c := range []struct {
		name     string
		environ  []string
		docker   bool
		manager  []string
		handler  func([]string) bool
		reason   string
		borrowed []string
	}{
		{name: "x11 session", environ: []string{"DISPLAY=:0"}, handler: registered},
		{name: "wayland session", environ: []string{"WAYLAND_DISPLAY=wayland-1"}, manager: desktopSession, handler: registered},
		{name: "not installed", environ: []string{"DISPLAY=:0"}, handler: func([]string) bool { return false }, reason: "Not installed where Claude Code runs."},
		{name: "service borrows the session", environ: []string{"DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus"}, manager: desktopSession, handler: registered,
			borrowed: []string{"DISPLAY=:1", "WAYLAND_DISPLAY=wayland-0", "XAUTHORITY=/run/user/1000/xauth", "XDG_SESSION_TYPE=wayland", "XDG_CURRENT_DESKTOP=GNOME"}},
		{name: "no display anywhere", environ: []string{"HOME=/home/u"}, manager: []string{"XDG_RUNTIME_DIR=/run/user/1000"}, handler: registered, reason: "Needs a graphical desktop session where Claude Code runs."},
		{name: "no user manager", environ: []string{"HOME=/home/u"}, handler: registered, reason: "Needs a graphical desktop session where Claude Code runs."},
		{name: "not installed beats no display", environ: []string{"HOME=/home/u"}, handler: func([]string) bool { return false }, reason: "Not installed where Claude Code runs."},
		{name: "ssh connection", environ: []string{"DISPLAY=:0", "SSH_CONNECTION=10.0.0.2 5000 10.0.0.1 22"}, handler: registered, reason: "Not available over SSH."},
		{name: "ssh tty", environ: []string{"DISPLAY=:0", "SSH_TTY=/dev/pts/3"}, handler: registered, reason: "Not available over SSH."},
		{name: "docker", environ: []string{"DISPLAY=:0"}, docker: true, handler: registered, reason: "Not available in Docker."},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), ".dockerenv")
			if c.docker {
				path = dockerenv
				if err := os.WriteFile(path, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var queried []string
			handler := func(env []string) bool {
				queried = env
				return c.handler(env)
			}
			got := claudecode.CheckDesktopHostWith("linux/amd64", c.environ, path, c.manager, handler)
			if got.Reason != c.reason || !slices.Equal(got.Env, c.borrowed) {
				t.Fatalf("host %+v, want reason %q env %q", got, c.reason, c.borrowed)
			}
			// The handler query runs with the borrowed variables too.
			for _, kv := range c.borrowed {
				if !slices.Contains(queried, kv) {
					t.Fatalf("handler queried with %q, missing %s", queried, kv)
				}
			}
		})
	}
}

// Outside Linux, macOS and Windows the app is never installed.
func TestCheckDesktopHostElsewhere(t *testing.T) {
	got := claudecode.CheckDesktopHostWith("freebsd/amd64", []string{"DISPLAY=:0"}, "", nil, func([]string) bool { return true })
	if got.Reason != "Not installed where Claude Code runs." {
		t.Fatalf("host %+v", got)
	}
}

// A handoff on Linux runs `claude --desktop` with the graphical variables
// the machine check borrowed.
func TestDesktopHandoffBorrowsDisplay(t *testing.T) {
	f := claudetest.New(t)
	f.Update(func(s *fakestate.State) { s.Version = "2.1.335" })
	opts := desktopOptions(f)
	opts.Platform = "linux/amd64"
	opts.DesktopHost = func() claudecode.DesktopHost {
		return claudecode.DesktopHost{Env: []string{"DISPLAY=:7", "WAYLAND_DISPLAY=wayland-7"}}
	}
	a := claudecode.New(opts)
	o, err := a.Launch(t.Context(), cliIntent(f, "req-linux-open"), execution.Checkpoint{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ref, id := o.Session, o.Session.ExternalSessionID
	f.Reply(id, "Done.", true)
	f.SetState(id, "done", "idle", "")
	if _, err := a.Act(t.Context(), execution.ActionRequest{ID: claudecode.ActionOpenDesktop, Target: execution.TargetSession, Session: &ref}); err != nil {
		t.Fatal(err)
	}
	calls := desktopCalls(f)
	if len(calls) != 1 || calls[0].Env["DISPLAY"] != ":7" || calls[0].Env["WAYLAND_DISPLAY"] != "wayland-7" {
		t.Fatalf("desktop calls %+v", calls)
	}
}
