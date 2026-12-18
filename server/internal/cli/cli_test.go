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
	"slices"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/api"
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

func TestTaskCommands(t *testing.T) {
	h := newHarness(t)
	p := h.project("/w/cli")
	out, err := h.fake.LaunchThread(context.Background(), t3.LaunchInput{ProjectID: p.Bindings[0].ExternalProjectID, Title: "Me"})
	if err != nil {
		t.Fatal(err)
	}
	const prURL = "https://example.test/pulls/1"
	if err := h.fake.SetThread(out.ThreadID, func(d *t3.ThreadDetail) {
		d.PullRequests = []t3.PullRequest{{URL: prURL}}
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Coordinator.RefreshScopedSession(t.Context(), *t3Session(out.ThreadID)); err != nil {
		t.Fatal(err)
	}
	h.caller = agentctx.Caller{Session: t3Session(out.ThreadID), Cwd: "/elsewhere"}

	// Create and claim the caller's own task, then run work after it with --needs.
	code, stdout, stderr := h.run("", "task", "add", "--project", "1", "--title", "Mine", "--prompt", "track me", "--claim", "--start", "--json")
	if code != 1 || !strings.Contains(stderr, "a claimed task cannot also start") {
		t.Fatalf("claim with start: %d %s", code, stderr)
	}
	code, stdout, stderr = h.run("", "task", "add", "--project", "1", "--title", "Mine", "--prompt", "track me", "--claim")
	if code != 0 || !strings.Contains(stdout, "Created and claimed task") || !strings.Contains(stdout, "track me") {
		t.Fatalf("add --claim: %d %s %s", code, stdout, stderr)
	}
	code, stdout, _ = h.run("", "task", "ls", "--json", "--state", "running")
	running := decode[agenttools.TasksOut](t, stdout)
	if code != 0 || running.Total != 1 || running.Tasks[0].Title != "Mine" {
		t.Fatalf("claimed task: %s", stdout)
	}
	mine := running.Tasks[0].ID

	// Prompt from stdin; flags after the subcommand; session picks the project.
	code, stdout, stderr = h.run("multi\nline prompt\n", "task", "add", "--project", "1", "--title", "From agent", "--prompt", "-", "--needs", fmt.Sprint(mine), "--json")
	if code != 0 {
		t.Fatalf("add: %d %s", code, stderr)
	}
	tk := decode[client.Task](t, stdout)
	if tk.ProjectID != p.ID || tk.Prompt != "multi\nline prompt\n" || len(tk.Needs) != 1 ||
		tk.OriginSession == nil || *tk.OriginSession != *t3Session(out.ThreadID) {
		t.Fatalf("task %+v", tk)
	}

	// Positional id before flags.
	code, stdout, stderr = h.run("", "task", "edit", fmt.Sprint(tk.ID), "--title", "Renamed", "--json")
	if code != 0 || decode[client.Task](t, stdout).Title != "Renamed" {
		t.Fatalf("edit: %d %s %s", code, stdout, stderr)
	}
	code, stdout, _ = h.run("", "task", "ls", "--json", "--state", "backlog")
	if rows := decode[agenttools.TasksOut](t, stdout); code != 0 || rows.Total != 1 || rows.Tasks[0].Title != "Renamed" {
		t.Fatalf("ls: %d %s", code, stdout)
	}
	code, stdout, _ = h.run("", "task", "ls")
	if code != 0 || !strings.Contains(stdout, "Renamed") || !strings.Contains(stdout, fmt.Sprintf("needs #%d", tk.Needs[0])) {
		t.Fatalf("ls human: %s", stdout)
	}
	code, stdout, _ = h.run("", "task", "show", fmt.Sprint(tk.ID))
	if code != 0 || !strings.Contains(stdout, "created by connection 1 session "+out.ThreadID) || !strings.Contains(stdout, "line prompt") {
		t.Fatalf("show: %s", stdout)
	}
	code, stdout, _ = h.run("", "task", "show", fmt.Sprint(tk.Needs[0]))
	if code != 0 || !strings.Contains(stdout, out.ThreadID) || strings.Contains(stdout, "artifact") || strings.Contains(stdout, prURL) {
		t.Fatalf("show claimed task: %d %s", code, stdout)
	}
	if code, _, _ = h.run("", "task", "unlink", fmt.Sprint(tk.ID)); code != 2 {
		t.Fatalf("task unlink is gone: exit %d", code)
	}

	if code, _, stderr = h.run("", "task", "wait", fmt.Sprint(tk.ID), "--until", "settled"); code != 1 ||
		!strings.Contains(stderr, "until: settled was removed in API v9; wait for done") {
		t.Fatalf("wait settled: %d %s", code, stderr)
	}
	// wait times out with exit 3.
	code, _, _ = h.run("", "task", "wait", fmt.Sprint(tk.ID), "--until", "running", "--timeout", "1s")
	if code != 3 {
		t.Fatalf("wait timeout exit %d", code)
	}
	code, stdout, _ = h.run("", "task", "rm", fmt.Sprint(tk.ID))
	if code != 0 || !strings.Contains(stdout, "✓ Deleted task") {
		t.Fatalf("rm: %d %s", code, stdout)
	}

	// API errors exit 1; usage errors exit 2.
	if code, _, stderr := h.run("", "task", "show", "999"); code != 1 || !strings.Contains(stderr, "404") {
		t.Fatalf("missing task: %d %s", code, stderr)
	}
	if code, _, _ := h.run("", "task", "add", "--project", "1", "--prompt", "x"); code != 2 {
		t.Fatalf("missing title exit %d", code)
	}
	if code, _, _ := h.run("", "task", "add", "--project", "1", "--title", "x", "--no-connection"); code != 2 {
		t.Fatalf("--no-connection on add exit %d", code)
	}
	if code, _, _ := h.run("", "task", "edit", "1", "--connection", "1", "--no-connection"); code != 2 {
		t.Fatalf("--connection with --no-connection exit %d", code)
	}
	if code, _, _ := h.run("", "task", "show"); code != 2 {
		t.Fatalf("missing id exit %d", code)
	}
}

func TestTreeCommandsAndOriginSessionFilter(t *testing.T) {
	h := newHarness(t)
	p := h.project("/w/cli-o")
	out, err := h.fake.LaunchThread(context.Background(), t3.LaunchInput{ProjectID: p.Bindings[0].ExternalProjectID, Title: "Planner"})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Coordinator.RefreshScopedSession(context.Background(), execution.SessionRef{ConnectionID: h.store.ActiveID(db.LocalMachine, "t3"), ExternalSessionID: out.ThreadID}); err != nil {
		t.Fatal(err)
	}
	h.caller = agentctx.Caller{Session: t3Session(out.ThreadID)}
	workspace := h.workspaceID(p)
	add := func(args ...string) client.Task {
		t.Helper()
		code, stdout, stderr := h.run("", append([]string{"task", "add", "--project", "1", "--connection", "1", "--workspace-id", workspace, "--prompt", "p", "--json"}, args...)...)
		if code != 0 {
			t.Fatalf("add: %s", stderr)
		}
		return decode[client.Task](t, stdout)
	}
	first := add("--title", "first")
	second := add("--title", "second", "--needs", fmt.Sprint(first.ID))
	loose := add("--title", "loose")
	if !slices.Equal(second.Needs, []int64{first.ID}) || second.TreeID == nil {
		t.Fatalf("--needs: %+v", second)
	}
	if code, _, _ := h.run("", "task", "add", "--project", "1", "--title", "x", "--prompt", "p", "--needs", "nope"); code != 2 {
		t.Fatalf("bad --needs exit %d", code)
	}
	code, stdout, _ := h.run("", "task", "ls", "--origin-connection", "1", "--origin-session", out.ThreadID, "--json")
	if rows := decode[agenttools.TasksOut](t, stdout); code != 0 || rows.Total != 3 {
		t.Fatalf("origin session filter: %s", stdout)
	}
	if code, _, _ := h.run("", "task", "ls", "--origin-thread", out.ThreadID); code != 2 {
		t.Fatalf("removed --origin-thread exit %d", code)
	}

	code, stdout, stderr := h.run("", "task", "show", fmt.Sprint(second.ID), "--json")
	if code != 0 {
		t.Fatalf("task show: %s", stderr)
	}
	if _, ok := decode[map[string]json.RawMessage](t, stdout)["batch"]; ok {
		t.Fatal("task show has batch field")
	}

	// tree new with ID:NEED members, then show/ls/edit/add/rm/start.
	third, fourth := add("--title", "third"), add("--title", "fourth")
	code, stdout, stderr = h.run("", "tree", "new", "--title", "Stack", "--run-by", "agent", fmt.Sprint(third.ID), fmt.Sprintf("%d:%d", fourth.ID, third.ID), "--json")
	if code != 0 {
		t.Fatalf("tree new: %d %s", code, stderr)
	}
	tree := decode[client.TreeDetail](t, stdout)
	if tree.Title != "Stack" || tree.RunBy != db.RunByAgent || len(tree.Levels) != 2 || !slices.Equal(tree.Levels[1], []int64{fourth.ID}) {
		t.Fatalf("tree new: %+v", tree)
	}
	if code, _, _ := h.run("", "tree", "new", fmt.Sprint(loose.ID)); code != 2 {
		t.Fatalf("tree new without --title exit %d", code)
	}
	if code, _, _ := h.run("", "tree", "new", "--title", "x", "1:nope"); code != 2 {
		t.Fatalf("tree new bad member exit %d", code)
	}
	code, stdout, _ = h.run("", "tree", "show", fmt.Sprint(tree.ID))
	for _, want := range []string{
		fmt.Sprintf("tree %d  Stack  (run by agent)  2 tasks, 2 levels", tree.ID),
		fmt.Sprintf("#%d  backlog  third   -      ready", third.ID),
		fmt.Sprintf("#%d  backlog  fourth  #%d", fourth.ID, third.ID),
		"blocked",
	} {
		if code != 0 || !strings.Contains(stdout, want) {
			t.Fatalf("tree show missing %q:\n%s", want, stdout)
		}
	}
	code, stdout, _ = h.run("", "show", fmt.Sprintf("https://phone.lan/trees/%d", tree.ID))
	if code != 0 || !strings.Contains(stdout, fmt.Sprintf("tree %d  Stack  (run by agent)", tree.ID)) || !strings.Contains(stdout, "add_to_tree") {
		t.Fatalf("show tree link:\n%s", stdout)
	}
	code, stdout, _ = h.run("", "tree", "ls")
	if code != 0 || !strings.Contains(stdout, "Stack") || !strings.Contains(stdout, "ready 1, blocked 1") {
		t.Fatalf("tree ls:\n%s", stdout)
	}
	code, stdout, _ = h.run("", "tree", "ls", "--project", p.Title, "--json")
	if rows := decode[agenttools.TreesOut](t, stdout); code != 0 || len(rows.Trees) != 2 {
		t.Fatalf("tree ls --json: %s", stdout)
	}
	code, stdout, _ = h.run("", "tree", "edit", fmt.Sprint(tree.ID), "--title", "Stacked", "--run-by", "stage", "--json")
	if tr := decode[client.TreeDetail](t, stdout); code != 0 || tr.Title != "Stacked" || tr.RunBy != db.RunByStage {
		t.Fatalf("tree edit: %s", stdout)
	}
	code, stdout, stderr = h.run("", "tree", "add", fmt.Sprint(tree.ID), fmt.Sprint(loose.ID), "--needs", fmt.Sprint(fourth.ID), "--json")
	if tr := decode[client.TreeDetail](t, stdout); code != 0 || len(tr.Levels) != 3 || !slices.Equal(tr.Levels[2], []int64{loose.ID}) {
		t.Fatalf("tree add: %d %s %s", code, stdout, stderr)
	}
	// task needs replaces needs (space or comma separated); none clears.
	code, stdout, stderr = h.run("", "task", "needs", fmt.Sprint(loose.ID), fmt.Sprint(third.ID), "--json")
	if tk := decode[client.Task](t, stdout); code != 0 || !slices.Equal(tk.Needs, []int64{third.ID}) {
		t.Fatalf("task needs: %d %s %s", code, stdout, stderr)
	}
	code, stdout, _ = h.run("", "task", "needs", fmt.Sprint(loose.ID), "--json")
	if tk := decode[client.Task](t, stdout); code != 0 || len(tk.Needs) != 0 {
		t.Fatalf("task needs clear: %s", stdout)
	}
	code, stdout, _ = h.run("", "task", "show", fmt.Sprint(loose.ID))
	if code != 0 || !strings.Contains(stdout, fmt.Sprintf("tree     %d Stacked (run by stage)", tree.ID)) || !strings.Contains(stdout, "readiness ready") {
		t.Fatalf("task show tree + readiness:\n%s", stdout)
	}
	code, stdout, _ = h.run("", "tree", "rm", fmt.Sprint(loose.ID))
	if code != 0 || stdout != fmt.Sprintf("✓ Removed task %d from tree %d\n", loose.ID, tree.ID) {
		t.Fatalf("tree rm: %q", stdout)
	}
	if code, _, stderr := h.run("", "tree", "rm", fmt.Sprint(loose.ID)); code != 1 || !strings.Contains(stderr, "not in a tree") {
		t.Fatalf("tree rm twice: %d %s", code, stderr)
	}
	code, stdout, stderr = h.run("", "tree", "target", fmt.Sprint(tree.ID), "--model", "claude/nope")
	if code != 0 || !strings.Contains(stdout, fmt.Sprintf("Skipped #%d (model): ", third.ID)) {
		t.Fatalf("tree target: %d %s %s", code, stdout, stderr)
	}
	code, stdout, _ = h.run("", "tree", "target", fmt.Sprint(tree.ID), "--machine", "1", "--json")
	if res := decode[client.TreeTarget](t, stdout); code != 0 || !slices.Contains(res.Unchanged, third.ID) {
		t.Fatalf("tree target --machine: %d %s", code, stdout)
	}
	if code, _, _ := h.run("", "tree", "target", fmt.Sprint(tree.ID)); code != 2 {
		t.Fatalf("tree target without a flag exit %d", code)
	}
	if code, _, _ := h.run("", "tree", "target", fmt.Sprint(tree.ID), "--machine", "no-such-machine"); code != 2 {
		t.Fatalf("tree target unknown machine label exit %d", code)
	}
	code, stdout, _ = h.run("", "tree", "start", fmt.Sprint(tree.ID))
	if code != 0 || !strings.Contains(stdout, fmt.Sprintf("✓ Started #%d [running] third", third.ID)) || strings.Contains(stdout, "fourth") {
		t.Fatalf("tree start:\n%s", stdout)
	}
	ctx := t.Context()
	launched, err := h.store.GetTask(ctx, third.ID)
	if err != nil || launched.Session == nil {
		t.Fatalf("started task: %+v %v", launched, err)
	}
	if err := h.fake.SetStatus(launched.Session.ExternalSessionID, t3.StatusCompleted); err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Observe.PollActive(ctx); err != nil {
		t.Fatal(err)
	}
	preview, err := h.store.CompletionPreview(ctx, third.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.store.ChangeAcceptance(ctx, third.ID, db.AcceptanceRequest{
		RequestID: "complete-third", Revision: preview.Revision, EvidenceVersion: preview.EvidenceVersion,
	}, false); err != nil {
		t.Fatal(err)
	}
	code, stdout, _ = h.run("", "tree", "ls")
	if code != 0 || !strings.Contains(stdout, "backlog 1, completed 1") || strings.Contains(stdout, "settled") {
		t.Fatalf("tree ls after completion: %d %s", code, stdout)
	}
	if code, _, _ := h.run("", "tree", "frob"); code != 2 {
		t.Fatalf("unknown tree verb exit %d", code)
	}
}

func TestTreeFlags(t *testing.T) {
	h := newHarness(t)
	h.project("/w/cli-tree-flags")
	h.caller = agentctx.Caller{Cwd: "/w/cli-tree-flags"}
	add := func(args ...string) client.Task {
		t.Helper()
		code, stdout, stderr := h.run("", append([]string{"task", "add", "--project", "1", "--connection", "1", "--prompt", "p", "--json"}, args...)...)
		if code != 0 {
			t.Fatalf("add %v: %s", args, stderr)
		}
		return decode[client.Task](t, stdout)
	}
	a := add("--title", "a")
	b := add("--title", "b", "--needs", fmt.Sprint(a.ID))
	if b.TreeID == nil || b.RunBy != db.RunByStage {
		t.Fatalf("--needs: %+v", b)
	}
	solo := add("--title", "solo", "--run-by", "agent")
	if solo.TreeID != nil || solo.RunBy != db.RunByAgent {
		t.Fatalf("--run-by agent: %+v", solo)
	}
	c := add("--title", "c", "--tree", fmt.Sprint(*b.TreeID), "--needs", fmt.Sprintf("%d,%d", a.ID, b.ID))
	if c.TreeID == nil || *c.TreeID != *b.TreeID {
		t.Fatalf("--tree: %+v", c)
	}
	code, stdout, _ := h.run("", "task", "edit", fmt.Sprint(solo.ID), "--run-by", "stage", "--json")
	if tk := decode[client.Task](t, stdout); code != 0 || tk.RunBy != db.RunByStage {
		t.Fatalf("edit --run-by stage: %s", stdout)
	}
	if code, _, stderr := h.run("", "task", "edit", fmt.Sprint(c.ID), "--run-by", "agent"); code != 1 || !strings.Contains(stderr, "runBy is set on the tree") {
		t.Fatalf("member --run-by: %d %s", code, stderr)
	}
	if code, _, stderr := h.run("", "task", "edit", fmt.Sprint(solo.ID), "--run-by", "later"); code != 1 || !strings.Contains(stderr, "invalid runBy") {
		t.Fatalf("bad --run-by: %d %s", code, stderr)
	}
	if code, _, _ := h.run("", "task", "add", "--project", "1", "--title", "x", "--prompt", "p", "--tree", "nope"); code != 2 {
		t.Fatalf("bad --tree exit %d", code)
	}
}

func TestScheduleAndContextCommands(t *testing.T) {
	h := newHarness(t)
	p := h.project("/w/cli-s")
	h.caller = agentctx.Caller{Cwd: "/w/cli-s/pkg"}
	code, stdout, stderr := h.run("", "context", "--json")
	if cx := decode[agenttools.ContextOut](t, stdout); code != 0 || cx.Project != nil || cx.ProjectSource != "" {
		t.Fatalf("context: %d %s %s", code, stdout, stderr)
	}
	code, stdout, stderr = h.run("", "schedule", "add", "--connection", "1", "--workspace-id", h.workspaceID(p), "--title", "n", "--prompt", "p", "--cron", "0 2 * * *", "--tz", "UTC", "--json")
	if code != 0 {
		t.Fatalf("schedule add: %s", stderr)
	}
	sc := decode[db.Schedule](t, stdout)
	code, stdout, _ = h.run("", "schedule", "pause", fmt.Sprint(sc.ID), "--json")
	if code != 0 || !decode[db.Schedule](t, stdout).Paused {
		t.Fatalf("pause: %s", stdout)
	}
	// Run by agent: no destination, live, and Run now readies a task.
	code, stdout, stderr = h.run("", "schedule", "add", "--title", "triage", "--project", fmt.Sprint(p.ID), "--cron", "0 3 * * *", "--tz", "UTC", "--run-by", "agent", "--json")
	agent := decode[db.Schedule](t, stdout)
	if code != 0 || agent.RunBy != db.RunByAgent || agent.ConnectionID != nil || agent.Paused {
		t.Fatalf("schedule add --run-by agent: %d %s %s", code, stdout, stderr)
	}
	code, stdout, stderr = h.run("", "schedule", "run", fmt.Sprint(agent.ID))
	if code != 0 || !strings.Contains(stdout, "is ready for an agent to claim") {
		t.Fatalf("schedule run agent: %d %s %s", code, stdout, stderr)
	}
	code, stdout, stderr = h.run("", "schedule", "edit", fmt.Sprint(agent.ID), "--run-by", "stage")
	if code == 0 {
		t.Fatalf("edit to stage without harness: %s", stdout)
	}
	code, stdout, _ = h.run("", "schedule", "show", fmt.Sprint(agent.ID))
	if code != 0 || !strings.Contains(stdout, "run by agent") || strings.Contains(stdout, "no harness yet") {
		t.Fatalf("schedule show: %s", stdout)
	}
	code, stdout, _ = h.run("", "schedule", "preview", "--cron", "@hourly", "--tz", "UTC")
	if code != 0 || len(strings.Fields(stdout)) != 3 {
		t.Fatalf("preview: %s", stdout)
	}
	code, stdout, _ = h.run("", "projects", "ls")
	if code != 0 || !strings.Contains(stdout, "/w/cli-s") {
		t.Fatalf("projects: %s", stdout)
	}
}

// Stage writes no skill or instruction file: the old verbs are gone.
func TestSetupRemovedVerbs(t *testing.T) {
	h := newHarness(t)
	for _, v := range []string{"instructions", "skill"} {
		if code, _, stderr := h.run("", "setup", v); code != 2 || !strings.Contains(stderr, "want no verb or mcp") {
			t.Fatalf("setup %s: %d %s", v, code, stderr)
		}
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
	if code != 0 || decode[agenttools.ContextOut](t, stdout).APIURL != h.url {
		t.Fatalf("context apiUrl: %s", stdout)
	}
}

// The handoff toggle is gone (always on): --handoff is an unknown flag
// and task show prints no on/off line.
func TestHandoffFlagRemoved(t *testing.T) {
	h := newHarness(t)
	p := h.project("/w/cli-handoff")
	workspace := h.workspaceID(p)
	h.caller = agentctx.Caller{Cwd: "/w/cli-handoff"}
	code, stdout, stderr := h.run("", "task", "add", "--project", "1", "--connection", "1", "--workspace-id", workspace, "--title", "a", "--prompt", "x", "--json")
	if code != 0 {
		t.Fatalf("add: %d %s", code, stderr)
	}
	a := decode[client.Task](t, stdout)
	code, stdout, stderr = h.run("", "task", "add", "--project", "1", "--connection", "1", "--workspace-id", workspace, "--title", "b", "--prompt", "y", "--needs", fmt.Sprint(a.ID), "--json")
	if code != 0 {
		t.Fatalf("add b: %d %s", code, stderr)
	}
	b := decode[client.Task](t, stdout)
	code, stdout, _ = h.run("", "task", "show", fmt.Sprint(b.ID))
	if code != 0 || strings.Contains(stdout, "handoff  on") || strings.Contains(stdout, "handoff  off") {
		t.Fatalf("show: %s", stdout)
	}
	for _, cmd := range [][]string{
		{"task", "add", "--project", "1", "--connection", "1", "--workspace-id", workspace, "--title", "c", "--prompt", "z", "--needs", fmt.Sprint(a.ID), "--handoff=false"},
		{"task", "edit", fmt.Sprint(b.ID), "--handoff=true"},
	} {
		if code, _, stderr := h.run("", cmd...); code == 0 || !strings.Contains(stderr, "handoff") {
			t.Fatalf("%v: %d %s", cmd, code, stderr)
		}
	}
}

// The Stage worktree flags are gone: each fails naming the launch options
// in --execution-config.
func TestRemovedWorkspaceFlags(t *testing.T) {
	h := newHarness(t)
	h.project("/w/cli-base")
	h.caller = agentctx.Caller{Cwd: "/w/cli-base"}
	for _, flag := range []string{"--workspace=worktree", "--base-ref=origin/main", "--branch=feat", "--base=predecessor", "--base-task=1"} {
		for _, cmd := range [][]string{{"task", "add", "--project", "1", "--title", "a", "--prompt", "x"}, {"task", "edit", "1"}} {
			code, _, stderr := h.run("", append(cmd, flag)...)
			if code == 0 || !strings.Contains(stderr, "was removed") || !strings.Contains(stderr, "--execution-config") {
				t.Fatalf("%v %s: %d %s", cmd, flag, code, stderr)
			}
		}
	}
	if code, _, stderr := h.run("", "schedule", "add", "--title", "s", "--prompt", "x", "--cron", "@daily", "--tz", "UTC", "--base-ref", "main"); code == 0 || !strings.Contains(stderr, "--execution-config") {
		t.Fatalf("schedule --base-ref: %d %s", code, stderr)
	}
}

// The one-shot start flags are gone (ADR 0020): each fails naming the
// alternatives; schedule add keeps its own --tz.
func TestRemovedStartFlags(t *testing.T) {
	h := newHarness(t)
	h.project("/w/cli-start")
	h.caller = agentctx.Caller{Cwd: "/w/cli-start"}
	for _, flag := range []string{"--start-at=2999-01-01T10:00", "--tz=UTC"} {
		for _, cmd := range [][]string{{"task", "add", "--project", "1", "--title", "a", "--prompt", "x"}, {"task", "edit", "1"}} {
			code, _, stderr := h.run("", append(cmd, flag)...)
			if code == 0 || !strings.Contains(stderr, "was removed: tasks have no one-shot start") {
				t.Fatalf("%v %s: %d %s", cmd, flag, code, stderr)
			}
		}
	}
}
