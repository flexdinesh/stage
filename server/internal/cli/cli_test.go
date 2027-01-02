package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/api"
	contextcap "github.com/flexdinesh/stage/server/internal/capabilities/context"
	"github.com/flexdinesh/stage/server/internal/cli"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/config"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/engine"
	"github.com/flexdinesh/stage/server/internal/execution"
	stageharness "github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/listen"
	"github.com/flexdinesh/stage/server/internal/machine/storeports"
	"github.com/flexdinesh/stage/server/internal/notify"
	"github.com/flexdinesh/stage/server/internal/opencode"
	"github.com/flexdinesh/stage/server/internal/opencodesetup"
	"github.com/flexdinesh/stage/server/internal/service"
	"github.com/flexdinesh/stage/server/internal/t3"
	"github.com/flexdinesh/stage/server/internal/t3setup"
	"github.com/flexdinesh/stage/server/internal/workercli"
)

var testDB dbtest.DB

type harness struct {
	t       *testing.T
	url     string
	handler http.Handler // the /api router
	fake    *t3.Fake
	engine  *engine.Engine
	store   *db.Store
	caller  agentctx.Caller
	execs   [][]string
	// env is the CLI's environment besides STAGE_URL; home is its HOME
	// (default: a new temp dir per run).
	env  map[string]string
	home string
}

func newHarness(t *testing.T, opts ...func(*api.Deps)) *harness {
	h := &harness{t: t, url: "http://127.0.0.1:1"}
	pool := testDB.Reset(t)
	store := db.NewStore(pool)
	h.store = store
	h.fake = t3.NewFake()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	reg := stageharness.MustRegistry(t3.Descriptor, opencode.Descriptor)
	h.engine = engine.NewWithAdapters(store, reg, map[int64]execution.Adapter{dbtest.T3Connection: t3.NewAdapter(h.fake)}, log)
	t.Cleanup(h.engine.Coordinator.StopDispatches)
	local, _ := h.engine.Connections.Machines().Local(db.LocalMachine)
	ports := storeports.New(store.OnMachine(db.LocalMachine), reg)
	openCode, err := opencodesetup.Module.Compose(t.Context(), stageharness.Ports{
		Settings: ports.Settings(), Secrets: ports.Secrets(), Identity: ports, Install: local.Install,
		SaveSettingsWithSecret: ports.SaveSettingsWithSecret, Logger: log,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(openCode.Close)
	setup := t3setup.New(t3setup.Options{
		Settings: ports.Settings(), Secrets: ports.Secrets(), Identity: ports, Client: h.fake, Fake: true, Logger: log,
	})
	connectors, err := stageharness.NewConnectors(reg, map[int64]map[string]stageharness.Connector{db.LocalMachine: {
		t3.Kind: t3setup.NewConnector(setup), opencode.Kind: openCode.Connector,
	}})
	if err != nil {
		t.Fatal(err)
	}
	push := notify.New(store, "https://stage.test", log)
	deps := api.Deps{
		Config: config.Config{},
		Store:  store, Engine: h.engine, Push: push, Logger: log,
		Harnesses: reg, Connectors: connectors,
	}
	for _, opt := range opts {
		opt(&deps)
	}
	h.handler = api.NewRouter(deps)
	srv := httptest.NewServer(h.handler)
	t.Cleanup(srv.Close)
	h.url = srv.URL
	return h
}

// run executes the CLI; returns exit code, stdout, stderr.
func (h *harness) run(stdin string, args ...string) (int, string, string) {
	h.t.Helper()
	var out, errb bytes.Buffer
	home := h.home
	if home == "" {
		home = h.t.TempDir()
	}
	env := cli.Env{
		Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errb,
		Getenv: func(k string) string {
			if k == cli.URLEnv {
				return h.url
			}
			return h.env[k]
		},
		Caller: h.caller, Home: home, Executable: "/usr/local/bin/stage",
		// The service layer sees HOME and no reachable manager: never this
		// machine's definitions or service manager.
		Service: func() service.Deps {
			return service.Deps{
				GOOS: "linux", UID: 1000, Getenv: func(k string) string { return map[string]string{"HOME": home}[k] },
				Runner: &noManager{}, Self: func() string { return "/usr/local/bin/stage" },
				Health: func(context.Context, string) (client.Health, error) { return client.Health{}, context.Canceled },
			}
		},
		Exec: func(name string, args ...string) error {
			h.execs = append(h.execs, append([]string{name}, args...))
			return nil
		},
		LookPath: func(name string) error {
			if name == "codex" {
				return errors.New("not found")
			}
			return nil
		},
	}
	run := cli.Run
	if len(args) > 0 && args[0] == "worker" {
		run = workercli.Run
	}
	code := run(context.Background(), args, env)
	return code, out.String(), errb.String()
}

func (h *harness) project(root string) db.Project {
	h.t.Helper()
	ctx := context.Background()
	tp, err := h.fake.CreateProject(ctx, t3.CreateProjectInput{Title: "P " + root, WorkspaceRoot: root})
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.engine.Discovery.FullSync(ctx); err != nil {
		h.t.Fatal(err)
	}
	// The sync pass imports the T3 project.
	p, err := db.NewStore(testDB.Pool).BoundProject(ctx, db.ProjectBinding{ConnectionID: 1, ExternalProjectID: tp.ID, Workspace: root})
	if err != nil {
		h.t.Fatal(err)
	}
	return p
}

func (h *harness) workspaceID(p db.Project) string {
	h.t.Helper()
	catalog, err := client.New(h.url).ProjectSummaries(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	b := p.Bindings[0]
	want := db.WorkspaceID(b.ConnectionID, b.ExternalProjectID, b.Workspace)
	for _, d := range catalog.Destinations {
		if d.ConnectionID == b.ConnectionID && d.WorkspaceID == want && d.Available {
			return d.WorkspaceID
		}
	}
	h.t.Fatalf("seeded workspace %s missing from destinations: %+v", want, catalog.Destinations)
	return ""
}

func decode[T any](t *testing.T, s string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("decode %q: %v", s, err)
	}
	return v
}

// t3Session is session id s on the T3 connection (id 1).
func t3Session(s string) *db.SessionRef { return &db.SessionRef{ConnectionID: 1, ExternalSessionID: s} }

func TestProjectsCommand(t *testing.T) {
	h := newHarness(t)
	h.project("/w/cli-s")
	code, stdout, _ := h.run("", "projects", "ls")
	if code != 0 || !strings.Contains(stdout, "/w/cli-s") {
		t.Fatalf("projects: %s", stdout)
	}
}

func TestSetupMCP(t *testing.T) {
	h := newHarness(t)
	h.url = "http://localhost:7380"
	code, stdout, stderr := h.run("", "setup", "mcp")
	if code != 0 {
		t.Fatalf("setup mcp: %s", stderr)
	}
	got := fmt.Sprint(h.execs)
	want := "[[claude mcp remove --scope user stage] [claude mcp add --scope user -e STAGE_URL=http://localhost:7380 stage -- /usr/local/bin/stage mcp] [codex mcp remove stage]]"
	if got != want || !strings.Contains(stdout, "! Skipped codex: not installed") {
		t.Fatalf("execs %s\nstdout %s", got, stdout)
	}
	h.execs = nil
	if code, _, _ := h.run("", "setup", "mcp", "--claude", "--http"); code != 0 {
		t.Fatal("http")
	}
	if got := fmt.Sprint(h.execs); got != "[[claude mcp remove --scope user stage] [claude mcp add --scope user --transport http stage http://localhost:7380/mcp]]" {
		t.Fatalf("http execs %s", got)
	}
	h.execs = nil
	if code, _, _ := h.run("", "setup", "mcp", "--claude", "--t3-session-env"); code != 2 || len(h.execs) != 0 {
		t.Fatalf("removed --t3-session-env still accepted: %d %v", code, h.execs)
	}
	// A unix socket URL passes through unchanged to the stdio server; agents
	// cannot reach HTTP MCP over a socket.
	h.execs = nil
	h.url = "unix:///run/stage/stage.sock"
	if code, _, stderr := h.run("", "setup", "mcp", "--claude"); code != 0 {
		t.Fatalf("unix: %s", stderr)
	}
	if got := fmt.Sprint(h.execs); got != "[[claude mcp remove --scope user stage] [claude mcp add --scope user -e STAGE_URL=unix:///run/stage/stage.sock stage -- /usr/local/bin/stage mcp]]" {
		t.Fatalf("unix execs %s", got)
	}
	h.execs = nil
	if code, _, stderr := h.run("", "setup", "mcp", "--claude", "--http"); code != 2 || !strings.Contains(stderr, "--http") || h.execs != nil {
		t.Fatalf("unix --http: code %d, execs %v, stderr %s", code, h.execs, stderr)
	}
}

// The CLI reaches a server that listens only on a unix socket
// (STAGE_URL=unix:///abs/path.sock).
func TestCLIOverUnixSocket(t *testing.T) {
	h := newHarness(t)
	dir, err := os.MkdirTemp("", "stc") // short: unix socket paths are length-limited
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	addr, err := listen.Parse("unix:" + filepath.Join(dir, "stage.sock"))
	if err != nil {
		t.Fatal(err)
	}
	ln, err := addr.Listen()
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h.handler}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	h.url = addr.URL()
	if !strings.HasPrefix(h.url, "unix:///") {
		t.Fatalf("socket URL %q", h.url)
	}

	p := h.project("/w/cli-unix")
	code, stdout, stderr := h.run("", "task", "add", "--connection", "1", "--project", fmt.Sprint(p.ID), "--title", "Over unix", "--prompt", "go", "--json")
	if code != 0 {
		t.Fatalf("task add over unix socket: %d %s", code, stderr)
	}
	task := decode[client.Task](t, stdout)
	code, stdout, stderr = h.run("", "task", "show", fmt.Sprint(task.ID), "--json")
	if code != 0 || decode[client.TaskDetail](t, stdout).Title != "Over unix" {
		t.Fatalf("task show over unix socket: %d %s %s", code, stdout, stderr)
	}
	code, stdout, _ = h.run("", "context", "--json")
	if code != 0 || decode[contextcap.ShowOut](t, stdout).APIURL != h.url {
		t.Fatalf("context apiUrl: %s", stdout)
	}
}
