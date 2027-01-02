// Package captest runs a capability's contract test: its MCP tools and its CLI
// command through the real REST handler, on a temporary database with a fake
// T3 connection.
package captest

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/cli"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/engine"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/notify"
	"github.com/flexdinesh/stage/server/internal/t3"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Env is one Stage server with an MCP client and a CLI.
type Env struct {
	t *testing.T
	// REST is a person's plain client.
	REST   *client.Client
	Store  *db.Store
	Engine *engine.Engine
	fake   *t3.Fake
	url    string
	mcp    *mcp.ClientSession
}

// Option changes the server New starts.
type Option func(*options)

type options struct {
	adapter execution.Adapter
	deps    []func(*api.Deps)
}

// WithAdapter is the T3 connection's adapter, in place of the fake T3's.
func WithAdapter(a execution.Adapter) Option { return func(o *options) { o.adapter = a } }

// WithDeps changes the REST handler's dependencies.
func WithDeps(f func(*api.Deps)) Option {
	return func(o *options) { o.deps = append(o.deps, f) }
}

// New starts a server on testDB.
func New(t *testing.T, testDB *dbtest.DB, opts ...Option) *Env {
	store := db.NewStore(testDB.Reset(t))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	kinds := harness.MustRegistry(t3.Descriptor)
	fake := t3.NewFake()
	o := options{adapter: t3.NewAdapter(fake)}
	for _, opt := range opts {
		opt(&o)
	}
	eng := engine.NewWithAdapters(store, kinds, map[int64]execution.Adapter{dbtest.T3Connection: o.adapter}, log)
	t.Cleanup(eng.Coordinator.StopDispatches)
	push := notify.New(store, "https://stage.test", log)
	eng.Coordinator.Recorder = push.Record
	deps := api.Deps{Store: store, Engine: eng, Push: push, Logger: log, Harnesses: kinds}
	for _, f := range o.deps {
		f(&deps)
	}
	srv := httptest.NewServer(api.NewRouter(deps))
	t.Cleanup(srv.Close)
	rest := client.New(srv.URL)
	st, ct := mcp.NewInMemoryTransports()
	if _, err := agenttools.NewServer(&capability.API{Client: rest.AsToolTransport()}, agenttools.ProfileFull).Connect(t.Context(), st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return &Env{t: t, REST: rest, Store: store, Engine: eng, fake: fake, url: srv.URL, mcp: cs}
}

// Workspace adds a project directory on the T3 connection and returns its
// workspace id.
func (e *Env) Workspace(root string) string {
	e.t.Helper()
	p, err := e.fake.CreateProject(e.t.Context(), t3.CreateProjectInput{Title: "App", WorkspaceRoot: root})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.Engine.Discovery.FullSync(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
	return db.WorkspaceID(dbtest.T3Connection, p.ID, root)
}

// Call calls an MCP tool, decodes its result into out and returns its
// error ("" when it succeeded).
func (e *Env) Call(name string, args map[string]any, out any) string {
	e.t.Helper()
	res, err := e.mcp.CallTool(e.t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		e.t.Fatalf("%s: %v", name, err)
	}
	if res.IsError {
		return res.Content[0].(*mcp.TextContent).Text
	}
	if out == nil {
		return ""
	}
	b, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(b, out); err != nil {
		e.t.Fatalf("%s: %v", name, err)
	}
	return ""
}

// Tool calls an MCP tool that must succeed.
func Tool[Out any](e *Env, name string, args map[string]any) (out Out) {
	e.t.Helper()
	if msg := e.Call(name, args, &out); msg != "" {
		e.t.Fatalf("%s: %s", name, msg)
	}
	return out
}

// Stage runs the CLI. session is the harness session variable of who runs it:
// "" is a person.
func (e *Env) Stage(session, stdin string, args ...string) (code int, stdout, stderr string) {
	e.t.Helper()
	var out, errs bytes.Buffer
	code = cli.Run(e.t.Context(), args, cli.Env{
		Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errs, Home: e.t.TempDir(),
		Getenv: func(k string) string {
			return map[string]string{cli.URLEnv: e.url, t3.Descriptor.Attribution.Env: session}[k]
		},
	})
	return code, out.String(), errs.String()
}

// StageJSON runs a CLI command that must succeed with --json.
func StageJSON[Out any](e *Env, session, stdin string, args ...string) (out Out) {
	e.t.Helper()
	code, stdout, stderr := e.Stage(session, stdin, append(args, "--json")...)
	if code != 0 {
		e.t.Fatalf("stage %v: %d %s", args, code, stderr)
	}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		e.t.Fatalf("stage %v: %v\n%s", args, err, stdout)
	}
	return out
}

// SameJSON checks that a command's --json is what the tool returns.
func (e *Env) SameJSON(tool string, args map[string]any, command ...string) {
	e.t.Helper()
	fromTool, _ := json.Marshal(Tool[any](e, tool, args))
	fromCLI, _ := json.Marshal(StageJSON[any](e, "", "", command...))
	if !bytes.Equal(fromTool, fromCLI) {
		e.t.Errorf("stage %v --json\n%s\n%s\n%s", command, fromCLI, tool, fromTool)
	}
}

// Command is one CLI command and what it must print.
type Command struct {
	Args []string
	Code int
	Want string // in stdout, or in stderr when Code is not 0
}

// Commands runs each command as a person.
func (e *Env) Commands(commands []Command) {
	e.t.Helper()
	for _, c := range commands {
		code, out, stderr := e.Stage("", "", c.Args...)
		if code != 0 {
			out = stderr
		}
		if code != c.Code || !strings.Contains(out, c.Want) {
			e.t.Errorf("stage %v: %d %s", c.Args, code, out)
		}
	}
}
