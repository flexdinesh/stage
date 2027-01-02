//go:build unix

package harnesses_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/harnesses"
	"github.com/flexdinesh/stage/server/internal/packages"
	"github.com/flexdinesh/stage/server/internal/toolpath"
)

// The declared checks read each CLI's state, and no check runs a step or a
// command that changes the machine.
func TestPackages(t *testing.T) {
	home := t.TempDir()
	log := filepath.Join(home, "calls")
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("PATH", filepath.Join(home, "none"))
	t.Setenv("PACKAGES_TEST_LOG", log)
	write := func(path, text string) {
		t.Helper()
		path = filepath.Join(home, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cli := func(path, body string) {
		write(path, "#!/bin/sh\necho \"${0##*/} $*\" >>\"$PACKAGES_TEST_LOG\"\n[ \"$1\" = --version ] && echo v1.2.3 && exit\n"+body+"\n")
	}
	tools := toolpath.Process()
	tools.Home = home
	m := packages.Machine{Packages: harnesses.Packages(), Tools: tools}
	states := func() map[string]packages.Status {
		t.Helper()
		out, ids := map[string]packages.Status{}, []string{}
		for _, s := range m.List(t.Context()) {
			out[s.ID], ids = s, append(ids, s.ID)
		}
		if got := strings.Join(ids, " "); got != "claude codex opencode t3 gh" {
			t.Fatalf("order %s", got)
		}
		return out
	}
	expect := func(got map[string]packages.Status, want map[string]packages.State) {
		t.Helper()
		for id, state := range want {
			if s := got[id]; s.State != state || s.Version != "1.2.3" {
				t.Errorf("%s: %+v, want %s", id, s, state)
			}
		}
	}

	auth := func(in string) string {
		return `[ "$*" = "auth status --json" ] && echo '{"loggedIn":` + in + `,"configDirectory":"/home/user/.claude"}'`
	}
	cli(".local/bin/claude", auth("false")+"; exit 1")
	cli(".local/bin/codex", `exit 1`)
	cli(".opencode/bin/opencode", "")
	cli(".local/bin/t3", "")
	cli(".local/bin/gh", `[ "$3" = --help ]`)
	got := states()
	expect(got, map[string]packages.State{"claude": packages.SignedOut, "codex": packages.SignedOut, "opencode": packages.Stopped, "gh": packages.SignedOut})
	bin := filepath.Join(home, ".local/bin")
	for id, want := range map[string]string{
		"claude": bin + "/claude auth login",
		"codex":  bin + "/codex login --device-auth",
		"gh":     bin + "/gh auth login --web --hostname github.com --git-protocol https </dev/null 2>&1 | cat",
	} {
		if in := got[id].Steps.SignIn; in == nil || in.Command != want {
			t.Errorf("%s sign-in %+v", id, in)
		}
	}
	for _, id := range []string{"claude", "codex", "opencode", "t3"} {
		if s := got[id].Steps; s.Update == nil || *s.Update != s.Install {
			t.Errorf("%s update %+v", id, s.Update)
		}
	}
	for id, want := range map[string]string{"opencode": home + "/.opencode/bin/opencode service start", "t3": bin + "/t3 service install"} {
		if s := got[id].Steps; s.Start == nil || s.Start.Command != want || s.SignIn != nil {
			t.Errorf("%s steps %+v", id, s)
		}
	}

	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"version":"1.2.3"}`)) }))
	defer service.Close()
	write(".local/state/opencode/service.json", `{"id":"a","version":"1.2.3","url":"`+service.URL+`","password":"p","pid":1}`)
	cli(".local/bin/claude", auth("true"))
	cli(".local/bin/codex", "exit 0")
	cli(".local/bin/gh", "exit 0")
	expect(states(), map[string]packages.State{"claude": packages.Ready, "codex": packages.Ready, "opencode": packages.Ready, "gh": packages.Ready})

	calls, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(calls)) {
		switch line = strings.TrimSpace(line); line {
		case "claude --version", "claude auth status --json", "codex --version", "codex login status", "opencode --version", "t3 --version",
			"gh --version", "gh auth token --help", "gh auth token --hostname github.com":
		default:
			t.Errorf("a check ran %q", line)
		}
	}
}
