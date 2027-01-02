//go:build unix

package packages

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/toolpath"
)

// write puts an executable shell script at dir/name.
func write(t *testing.T, dir, name, script string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// check is the state of p on a machine whose home and PATH are dir.
func check(t *testing.T, dir string, p Package) Status {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("PATH", dir)
	tools := toolpath.Process()
	m := Machine{Packages: []Package{p}, Tools: tools, Timeout: 5 * time.Second}
	if strings.Contains(dir, "hang") {
		m.Timeout = 300 * time.Millisecond
	}
	return m.List(t.Context())[0]
}

func TestStates(t *testing.T) {
	p := Package{ID: "acme", Name: "Acme", Bin: "stage-test-acme", Install: "install acme", Installed: "stage-test-acme",
		Start: &Start{Command: "{bin} start", Running: func(ctx context.Context, c CLI) (bool, error) { return c.Succeeds(ctx, "running") }},
		SignIn: &SignIn{Command: "{bin} login | cat", How: Device, Host: "acme.test",
			SignedIn: func(ctx context.Context, c CLI) (bool, error) { return c.Succeeds(ctx, "signed-in") }}}
	for _, tc := range []struct {
		name, script, version string
		state                 State
	}{
		{"missing", "", "", Missing},
		{"stopped", `[ "$1" = --version ] && echo "acme v1.2.3 (stable)"`, "1.2.3", Stopped},
		{"signed out", `case $1 in --version) echo acme-cli 1.2.3-rc.1;; running) ;; *) exit 1;; esac`, "1.2.3-rc.1", SignedOut},
		{"ready", `echo 1.2.3`, "1.2.3", Ready},
		{"broken", `exit 127`, "", Unknown},
		{"version hangs", `exec /bin/sleep 60`, "", Unknown},
		{"sign-in hangs", `[ "$1" = signed-in ] && exec /bin/sleep 60; echo 1.2.3`, "1.2.3", Unknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The path needs quoting.
			dir := filepath.Join(t.TempDir(), "it's "+strings.ReplaceAll(tc.name, " ", "-"))
			if tc.script != "" {
				write(t, dir, p.Bin, tc.script)
			}
			start := time.Now()
			s := check(t, dir, p)
			if s.State != tc.state || s.Version != tc.version || (s.Problem != "") != (tc.state == Unknown) {
				t.Fatalf("got %+v", s)
			}
			if d := time.Since(start); d > 30*time.Second {
				t.Fatalf("took %s", d)
			}
			if tc.state == Missing {
				if s.Path != "" || s.Steps.Update != nil || s.Steps.Start == nil || s.Steps.Start.Command != "" || s.Steps.SignIn.Command != "" || s.Steps.Install.Command != p.Install {
					t.Fatalf("missing: %+v", s)
				}
				return
			}
			if s.Steps.Update == nil || s.Steps.Update.Command != p.Install {
				t.Fatalf("update %+v", s.Steps.Update)
			}
			// Installing again would leave a copy from elsewhere as it is.
			elsewhere := p
			elsewhere.Installed = ".local/bin/stage-test-acme"
			if s := check(t, dir, elsewhere); s.Path == "" || s.Steps.Update != nil {
				t.Fatalf("another installer's copy: %+v", s)
			}
			// The line runs exactly the binary found.
			write(t, dir, p.Bin, `echo "ran $*"`)
			if out, err := exec.Command("/bin/sh", "-c", strings.Replace(s.Steps.SignIn.Command, "| cat", "| /bin/cat", 1)).CombinedOutput(); string(out) != "ran login\n" {
				t.Fatalf("%s: %q %v", s.Steps.SignIn.Command, out, err)
			}
		})
	}
}

// gh rotates an expiring credential when asked for it and loses it when cut
// off, so the check must say not to. The token goes nowhere.
func TestGitHubCheck(t *testing.T) {
	const script = `
case "$*" in
--version) echo "gh version 2.108.0 (2026-12-16)";;
"auth token --help") echo "%s";;
"auth token --hostname github.com%s") [ -e "$0.in" ] && echo gho_canary || exit 1;;
*) exit 3;;
esac`
	for name, tc := range map[string]struct{ help, flag string }{"refreshes": {"--no-refresh  Do not refresh", " --no-refresh"}, "older": {"--hostname", ""}} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "mise", "shims")
			write(t, dir, "gh", strings.Replace(strings.Replace(script, "%s", tc.help, 1), "%s", tc.flag, 1))
			if s := check(t, dir, GitHub); s.State != SignedOut || s.Version != "2.108.0" {
				t.Fatalf("signed out: %+v", s)
			}
			write(t, dir, "gh.in", "")
			write(t, dir, "mise", "")
			s := check(t, dir, GitHub)
			raw, err := json.Marshal(s)
			if err != nil || s.State != Ready || strings.Contains(string(raw), "canary") {
				t.Fatalf("signed in: %s %v", raw, err)
			}
			if s.Steps.Update == nil || s.Steps.Update.Command != filepath.Join(dir, "mise")+" upgrade gh" {
				t.Fatalf("update %+v", s.Steps.Update)
			}
		})
	}
	// Another installer's copy is not mise's to update.
	dir := t.TempDir()
	write(t, dir, "gh", `echo 2.0.0`)
	write(t, dir, "mise", "")
	if s := check(t, dir, GitHub); s.Steps.Update != nil {
		t.Fatalf("update %+v", s.Steps.Update)
	}
}
