package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/cli"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/config"
	"github.com/flexdinesh/stage/server/internal/db/sqlite"
	"github.com/flexdinesh/stage/server/internal/service"
	"github.com/flexdinesh/stage/server/internal/startuptrace"
	"github.com/flexdinesh/stage/server/internal/testdir"
	"github.com/flexdinesh/stage/server/internal/workercli"
)

// noManager is a Runner with no reachable service manager.
type noManager struct{ calls int }

func (n *noManager) Run(context.Context, service.Cmd) (service.Result, error) {
	n.calls++
	return service.Result{Code: 1, Stderr: "Failed to connect to bus: No medium found\n"}, nil
}

func runService(t *testing.T, r service.Runner, args ...string) (int, string, string) {
	t.Helper()
	home := testdir.Short(t)
	var out, errb bytes.Buffer
	env := cli.Env{Schema: sqlite.MaxVersion(),
		Stdout: &out, Stderr: &errb, Getenv: func(k string) string { return map[string]string{"HOME": home, "STAGE_URL": "http://remote:7380"}[k] },
		Service: func() service.Deps {
			return service.Deps{
				GOOS: "linux", UID: 1000, Getenv: func(k string) string { return map[string]string{"HOME": home, "XDG_RUNTIME_DIR": "/run/user/1000"}[k] },
				Runner: r, Self: func() string { return "/usr/bin/stage" },
				Health: func(context.Context, string) (client.Health, error) { return client.Health{}, context.Canceled },
			}
		},
	}
	run := cli.Run
	if len(args) > 0 && args[0] == "worker" {
		run = workercli.Run
	}
	code := run(context.Background(), args, env)
	return code, out.String(), errb.String()
}

func TestServiceRejectsURL(t *testing.T) {
	r := &noManager{}
	if code, _, errOut := runService(t, r, "service", "start", "--url", "http://x"); code != 2 || !strings.Contains(errOut, "--url/STAGE_URL do not apply") {
		t.Fatalf("--url: %d %q", code, errOut)
	}
	if code, _, _ := runService(t, r, "service", "bogus"); code != 2 {
		t.Fatalf("bogus verb: %d", code)
	}
	if r.calls != 0 {
		t.Fatal("manager called on a usage error")
	}
}

func TestServiceNoManager(t *testing.T) {
	code, out, _ := runService(t, &noManager{}, "service", "start", "--json")
	var rep service.Report
	if code != 6 || json.Unmarshal([]byte(out), &rep) != nil || rep.OK || rep.Code != 6 || !strings.Contains(rep.Fix, "enable-linger") {
		t.Fatalf("start: %d %s", code, out)
	}
	code, out, _ = runService(t, &noManager{}, "service", "status", "--json")
	var st service.Status
	if code != 6 || json.Unmarshal([]byte(out), &st) != nil || st.State != "unknown" || st.Manager.Reachable {
		t.Fatalf("status: %d %s", code, out)
	}
	code, out, _ = runService(t, &noManager{}, "service", "status")
	if code != 6 || !strings.Contains(out, "✗ stage service (systemd stage.service): unknown") || !strings.Contains(out, "✗ No systemd user manager") {
		t.Fatalf("status text: %d %s", code, out)
	}
}

func TestVersionJSON(t *testing.T) {
	code, out, _ := runService(t, &noManager{}, "version", "--json")
	var bi service.BuildInfo
	if code != 0 || json.Unmarshal([]byte(out), &bi) != nil || bi.Identity != "stage" || bi.APIVersion != 10 || bi.ServiceUnit != "stage.service" || bi.ServiceLabel != "io.github.flexdinesh.stage" || bi.Schema != sqlite.MaxVersion() || !slices.Equal(bi.Engines, config.Engines()) || bi.Engines[0] != "sqlite" {
		t.Fatalf("version: %d %s", code, out)
	}
	code, out, _ = runService(t, &noManager{}, "version")
	want := fmt.Sprintf("schema %d, engines %s)", bi.Schema, strings.Join(config.Engines(), ","))
	if code != 0 || !strings.Contains(out, want) {
		t.Fatalf("version text: %d %s", code, out)
	}
}

func TestServiceTraceUsesLocalFilesWithoutServiceManager(t *testing.T) {
	var out, stderr bytes.Buffer
	env := cli.Env{Schema: sqlite.MaxVersion(), Stdout: &out, Stderr: &stderr, Home: t.TempDir(), Getenv: func(string) string { return "" }, Service: func() service.Deps {
		t.Fatal("startup trace attempted to use the service manager")
		return service.Deps{}
	}}
	run := func(args ...string) int {
		out.Reset()
		stderr.Reset()
		return cli.Run(t.Context(), args, env)
	}
	if run("service", "trace", "arm") != 0 {
		t.Fatalf("arm: %s", &stderr)
	}
	if run("worker", "service", "trace", "show") != 2 {
		t.Fatalf("worker service accepted server tracing: %s", &out)
	}
	s, err := startuptrace.ForHome(env.Home, runtime.GOOS)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Start()
	if err != nil || c == nil {
		t.Fatalf("managed process could not claim trace: %v, %v", c, err)
	}
	defer c.Close()
	if run("service", "trace", "show") != 0 || !strings.Contains(out.String(), `"event":"startup"`) {
		t.Fatalf("offline show: %s %s", &out, &stderr)
	}
	if run("service", "trace", "arm") != 0 || run("service", "trace", "cancel") != 0 {
		t.Fatalf("arm and cancel: %s", &stderr)
	}
	if next, err := s.Start(); next != nil || err != nil {
		t.Fatalf("disarmed request was claimed: %v, %v", next, err)
	}
}

// lingerManager is a reachable systemd user manager with lingering off
// that records loginctl calls.
type lingerManager struct{ calls []string }

func (m *lingerManager) Run(_ context.Context, c service.Cmd) (service.Result, error) {
	m.calls = append(m.calls, c.Name+" "+strings.Join(c.Args, " "))
	switch {
	case c.Name == "loginctl" && len(c.Args) > 0 && c.Args[0] == "show-user":
		return service.Result{Stdout: "no\n"}, nil
	case c.Name == "loginctl":
		return service.Result{}, nil
	case c.Name == "systemctl" && slices.Contains(c.Args, "show-environment"):
		return service.Result{Stdout: "PATH=/usr/bin\n"}, nil
	case c.Name == "systemctl":
		return service.Result{Stdout: "Version=262\nLoadState=not-found\nActiveState=inactive\n"}, nil
	}
	return service.Result{Code: 1}, nil
}

func TestServiceLoginStartupAndLingerFlags(t *testing.T) {
	r := &noManager{}
	for _, args := range [][]string{
		{"service", "linger"},
		{"service", "linger", "maybe"},
		{"service", "linger", "--json"},
		{"service", "linger", "on", "extra"},
		{"worker", "service", "linger"},
		{"service", "status", "--no-login-startup"},
		{"service", "enable", "--no-login-startup"},
	} {
		if code, _, _ := runService(t, r, args...); code != 2 {
			t.Fatalf("%v: code %d, want usage 2", args, code)
		}
	}
	if code, _, errOut := runService(t, r, "service", "bogus"); code != 2 || !strings.Contains(errOut, "linger") {
		t.Fatalf("usage lists linger: %d %q", code, errOut)
	}
	if r.calls != 0 {
		t.Fatal("manager called on a usage error")
	}
	// Accepted flags reach the manager (here: none, exit 6).
	for _, args := range [][]string{
		{"service", "start", "--no-login-startup", "--json"},
		{"service", "restart", "--no-login-startup", "--json"},
		{"worker", "service", "start", "--no-login-startup", "--json"},
		{"service", "linger", "off", "--json"},
	} {
		code, out, _ := runService(t, &noManager{}, args...)
		var rep service.Report
		if code != 6 || json.Unmarshal([]byte(out), &rep) != nil || rep.Code != 6 {
			t.Fatalf("%v: %d %s", args, code, out)
		}
	}
}

func TestServiceLingerOn(t *testing.T) {
	m := &lingerManager{}
	code, out, _ := runService(t, m, "service", "linger", "on", "--json")
	var rep service.Report
	if code != 0 || json.Unmarshal([]byte(out), &rep) != nil || !rep.OK || rep.Command != "linger" || rep.Changes.Linger == nil || !*rep.Changes.Linger {
		t.Fatalf("linger on: %d %s", code, out)
	}
	if !slices.Contains(m.calls, "loginctl enable-linger") {
		t.Fatalf("calls %v", m.calls)
	}
	m = &lingerManager{}
	code, out, errOut := runService(t, m, "worker", "service", "linger", "on")
	if code != 0 || !strings.Contains(out, "Lingering on") || !strings.Contains(errOut, "every user service") {
		t.Fatalf("worker linger text: %d %q %q", code, out, errOut)
	}
}
