package agenttools_test

import (
	"context"
	"encoding/json"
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
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/config"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/engine"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/notify"
	"github.com/flexdinesh/stage/server/internal/opencode"
	"github.com/flexdinesh/stage/server/internal/release"
	"github.com/flexdinesh/stage/server/internal/t3"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var testDB dbtest.DB

type env struct {
	t       *testing.T
	handler http.Handler // the /api router
	fake    *t3.Fake
	engine  *engine.Engine
	runner  *release.Runner
	client  *client.Client
	store   *db.Store
	url     string
}

func newEnv(t *testing.T) *env {
	return harnessEnv(t, nil)
}
func harnessEnv(t *testing.T, other execution.Adapter) *env {
	pool := testDB.Reset(t)
	store := db.NewStore(pool)
	// These tests record acceptance explicitly.
	if _, err := store.SetAutoComplete(t.Context(), store.ActiveID(db.LocalMachine, "t3"), false); err != nil {
		t.Fatal(err)
	}
	fake := t3.NewFake()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	adapters := map[int64]execution.Adapter{1: t3.NewAdapter(fake)}
	if other != nil {
		// Raw inserts skip the creator's scoping: scope the connection to
		// its machine's registration team as a created one would be.
		for _, q := range []string{
			"INSERT INTO harness_connections(id,harness) VALUES(7,'opencode')",
			`INSERT INTO connection_scopes(connection_id, machine_id, team_id)
				SELECT c.id, c.machine_id, r.team_id FROM harness_connections c
				JOIN machine_registrations r ON r.machine_id = c.machine_id WHERE c.id = 7`,
		} {
			if _, err := pool.ExecContext(t.Context(), q); err != nil {
				t.Fatal(err)
			}
		}
		adapters[7] = other
	}
	svc := engine.NewWithAdapters(store, harness.MustRegistry(t3.Descriptor, opencode.Descriptor), adapters, log)
	runner := release.NewRunner(store, svc.Coordinator, log)
	svc.Coordinator.OnTransition = runner.OnTransition
	push := notify.New(store, "https://stage.test", log)
	h := api.NewRouter(api.Deps{
		Config:    config.Config{},
		Harnesses: harness.MustRegistry(t3.Descriptor, opencode.Descriptor),
		Store:     store, Engine: svc, Push: push, Logger: log,
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &env{store: store, t: t, handler: h, fake: fake, engine: svc, runner: runner, client: client.New(srv.URL), url: srv.URL}
}

func (e *env) project(root string) db.Project {
	e.t.Helper()
	ctx := context.Background()
	p, err := e.fake.CreateProject(ctx, t3.CreateProjectInput{Title: "P " + root, WorkspaceRoot: root})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.engine.Discovery.FullSync(ctx); err != nil {
		e.t.Fatal(err)
	}
	// The sync pass imports the T3 project.
	out, err := e.store.BoundProject(ctx, db.ProjectBinding{ConnectionID: 1, ExternalProjectID: p.ID, Workspace: root})
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

func (e *env) workspaceID(b db.ProjectBinding) string {
	e.t.Helper()
	catalog, err := e.client.ProjectSummaries(e.t.Context())
	if err != nil {
		e.t.Fatal(err)
	}
	want := db.WorkspaceID(b.ConnectionID, b.ExternalProjectID, b.Workspace)
	for _, dest := range catalog.Destinations {
		if dest.ConnectionID == b.ConnectionID && dest.WorkspaceID == want && dest.Available {
			return dest.WorkspaceID
		}
	}
	e.t.Fatalf("seeded workspace %s missing from destinations: %+v", want, catalog.Destinations)
	return ""
}

// t3 is session id s on the T3 connection.
func (e *env) t3(s string) *db.SessionRef {
	return &db.SessionRef{ConnectionID: e.store.ActiveID(db.LocalMachine, "t3"), ExternalSessionID: s}
}

// session launches a running external session in project p.
func (e *env) session(p db.Project, title string) string {
	e.t.Helper()
	ctx := context.Background()
	out, err := e.fake.LaunchThread(ctx, t3.LaunchInput{ProjectID: p.Bindings[0].ExternalProjectID, Title: title})
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.engine.Coordinator.RefreshScopedSession(ctx, execution.SessionRef{ConnectionID: e.store.ActiveID(db.LocalMachine, "t3"), ExternalSessionID: out.ThreadID}); err != nil {
		e.t.Fatal(err)
	}
	return out.ThreadID
}

// connect starts an in-memory MCP session over ops.
func connect(t *testing.T, o *agenttools.Ops) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	if _, err := agenttools.NewServer(o).Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// call invokes a tool; out (if non-nil) receives the structured result.
// Returns the tool error text ("" on success).
func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, out any) string {
	t.Helper()
	return callMeta(t, cs, name, args, nil, out)
}
func callMeta(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, meta mcp.Meta, out any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args, Meta: meta})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if res.IsError {
		var msgs []string
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				msgs = append(msgs, tc.Text)
			}
		}
		return strings.Join(msgs, " ")
	}
	if out != nil {
		b, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatalf("%s: decode %s: %v", name, b, err)
		}
	}
	return ""
}

func mustCall(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, out any) {
	t.Helper()
	if msg := call(t, cs, name, args, out); msg != "" {
		t.Fatalf("%s: %s", name, msg)
	}
}

func TestToolList(t *testing.T) {
	cs := connect(t, &agenttools.Ops{Client: client.New("http://127.0.0.1:1")})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	want := []string{
		"get_context", "list_projects", "list_models", "list_tasks", "get_task", "create_task", "update_task",
		"delete_task", "archive_task", "start_task", "stop_task", "duplicate_task",
		"wait_task", "list_schedules", "get_schedule", "create_schedule", "update_schedule", "delete_schedule",
		"run_schedule", "preview_schedule", "read_ref",
		"list_trees", "get_tree", "create_tree", "update_tree", "delete_tree", "add_to_tree", "remove_from_tree", "set_needs", "start_tree", "set_tree_target",
		"read_journal", "get_journal_entry", "append_note",
		"list_actions", "run_action",
		"dissolve_tree", "get_project", "list_project_groups", "get_project_group", "list_connections",
		"list_machines", "get_machine", "list_harnesses", "get_harness_status", "get_preferences",
		"create_project", "update_project", "get_project_events", "preview_membership", "set_membership",
		"list_snippets", "get_snippet", "create_snippet", "update_snippet", "delete_snippet", "delete_attachment",
		"reopen_task", "list_requests", "get_session_activity", "queued_messages",
		"list_workspace_sources", "add_workspace",
	}
	// Every expected tool is registered once; other tools may join.
	slices.Sort(names)
	if len(slices.Compact(slices.Clone(names))) != len(names) {
		t.Fatalf("duplicate tools %v", names)
	}
	for _, name := range want {
		if !slices.Contains(names, name) {
			t.Fatalf("tools %v, missing %s", names, name)
		}
	}
	// Tree steering is gone (ADR 0018); agents finish work with
	// report_task (ADR 0016), only read sessions (ADR 0021) and adoption
	// is gone (ADR 0022).
	for _, name := range []string{"set_tree_steerer", "end_tree_steering", "get_steering_events", "escalate_to_user", "get_completion_preview", "complete_task", "respond_request", "send_message", "adopt_session", "get_opening_prompt"} {
		if slices.Contains(names, name) {
			t.Fatalf("removed tool %s is registered", name)
		}
	}
	init := cs.InitializeResult()
	if init == nil || !strings.Contains(init.Instructions, "claim=true") || !strings.Contains(init.Instructions, "read_ref") ||
		!strings.Contains(init.Instructions, "trees are the only way to express dependencies") || strings.Contains(init.Instructions, "adopt") ||
		strings.Contains(init.Instructions, "afterMe") {
		t.Fatalf("instructions missing: %+v", init)
	}
}

func TestCreateTaskWithCallerContext(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/agent")
	other := e.project("/w/other")
	s := e.session(p, "Planner")
	cs := connect(t, &agenttools.Ops{Client: e.client, Caller: agentctx.Caller{Session: e.t3(s), Cwd: "/w/other/sub"}})

	var cx agenttools.ContextOut
	mustCall(t, cs, "get_context", nil, &cx)
	if cx.Session == nil || *cx.Session != *e.t3(s) || cx.Project == nil || cx.Project.ID != p.ID || cx.ProjectSource != "session" || cx.TreeID != nil || cx.TreeTitle != nil {
		t.Fatalf("context %+v (session beats cwd)", cx)
	}

	// The caller creates and claims its own task, then a follow-up that needs it.
	var mine client.TaskClaim
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "title": "Planner", "prompt": "plan it", "claim": true}, &mine)
	var tk client.Task
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "workspaceId": e.workspaceID(p.Bindings[0]), "title": "Follow-up", "prompt": "do it", "needs": []int64{mine.Task.ID}, "executionConfig": map[string]any{"model": t3.ModelKey("claude", "claude-haiku-5-5"), "options": []any{map[string]any{"id": "effort", "value": "high"}}}}, &tk)
	if tk.ProjectID != p.ID || tk.State != db.StateBacklog || len(tk.Needs) != 1 || tk.Readiness == nil || *tk.Readiness != db.ReadinessBlocked ||
		tk.OriginSession == nil || *tk.OriginSession != *e.t3(s) || tk.ExecutionConfig == nil || len(tk.ExecutionConfig.Options) != 1 || tk.ExecutionConfig.Options[0].ID != "effort" {
		t.Fatalf("task %+v", tk)
	}
	var me client.TaskDetail
	mustCall(t, cs, "get_task", map[string]any{"id": tk.Needs[0]}, &me)
	if me.ID != mine.Task.ID || me.State != db.StateRunning || me.AgentRun == nil || me.AgentRun.Session == nil || *me.AgentRun.Session != *e.t3(s) ||
		me.TreeID == nil || *me.TreeID != *tk.TreeID {
		t.Fatalf("caller task %+v", me.Task)
	}

	mustCall(t, cs, "get_context", nil, &cx)
	if cx.CallerTaskID == nil || *cx.CallerTaskID != me.ID || cx.TreeID == nil || *cx.TreeID != *tk.TreeID || cx.TreeTitle == nil {
		t.Fatalf("current tree context %+v", cx)
	}

	// Explicit project wins; arguments override the environment. Without a
	// connectionId the task has no harness: the caller's is not borrowed.
	var tk2 client.Task
	mustCall(t, cs, "create_task", map[string]any{"title": "B", "prompt": "x", "project": other.Title}, &tk2)
	if tk2.ProjectID != other.ID || tk2.ConnectionID != nil || tk2.WorkspaceID != "" {
		t.Fatalf("explicit project: %+v", tk2)
	}
	var cx2 agenttools.ContextOut
	mustCall(t, cs, "get_context", map[string]any{"callerSession": e.t3("unknown-thread"), "cwd": "/w/other/x"}, &cx2)
	if cx2.Session == nil || *cx2.Session != *e.t3("unknown-thread") || cx2.Project != nil || cx2.ProjectSource != "" {
		t.Fatalf("cwd fallback %+v", cx2)
	}

	// afterMe was removed: create and claim your task, then use needs.
	noCaller := connect(t, &agenttools.Ops{Client: e.client, Caller: agentctx.Caller{Cwd: "/w/agent"}})
	if msg := call(t, noCaller, "create_task", map[string]any{"project": "1", "title": "c", "prompt": "x", "afterMe": true}, nil); !strings.Contains(msg, "afterMe") {
		t.Fatalf("removed afterMe accepted: %q", msg)
	}
	if msg := call(t, noCaller, "create_task", map[string]any{"title": "c", "prompt": "x", "project": "nope", "connectionId": dbtest.T3Connection}, nil); !strings.Contains(msg, "no project") {
		t.Fatalf("unknown project: %q", msg)
	}

	// T3 settlement with auto-completion disabled leaves the dependent blocked.
	_ = e.fake.SetStatus(s, t3.StatusCompleted)
	_ = e.fake.Settle(s)
	if err := e.engine.Observe.PollActive(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := e.runner.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	var got client.TaskDetail
	mustCall(t, cs, "get_task", map[string]any{"id": tk.ID}, &got)
	if got.State != db.StateBacklog || got.Readiness == nil || *got.Readiness != db.ReadinessBlocked {
		t.Fatalf("after T3 settlement %+v", got.Task)
	}
	var rows agenttools.TasksOut
	mustCall(t, cs, "list_tasks", map[string]any{"project": fmt.Sprint(p.ID), "states": []string{"running"}}, &rows)
	if rows.Total != 1 || rows.Tasks[0].ID != mine.Task.ID {
		t.Fatalf("list %+v", rows)
	}
	// The caller reports its own claimed task done, which completes it.
	mustCall(t, cs, "report_task", map[string]any{"taskId": me.ID, "state": "completed", "summary": "planned", "requestId": "plan-done"}, nil)
	if err := e.runner.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	mustCall(t, cs, "get_task", map[string]any{"id": tk.ID}, &got)
	if got.State != db.StateRunning {
		t.Fatalf("dependent after acceptance %+v", got.Task)
	}
	e.acceptTask(got.Task)
	var listed struct {
		Trees []struct {
			CompletedAt *time.Time     `json:"completedAt"`
			States      map[string]int `json:"states"`
		} `json:"trees"`
	}
	mustCall(t, cs, "list_trees", map[string]any{"status": "completed"}, &listed)
	if len(listed.Trees) != 1 || listed.Trees[0].CompletedAt == nil ||
		len(listed.Trees[0].States) != 1 || listed.Trees[0].States["completed"] != 2 {
		t.Fatalf("completed tree rows %+v", listed.Trees)
	}
}

func TestCreateTaskDefaultsCarryModelNotModes(t *testing.T) {
	e := newEnv(t)
	e.project("/w/defaults")
	provider, model := "claude", "claude-haiku-5-5"
	// The pin is the connection's; permission and mode are never stored with it.
	pin := &execution.Config{Model: t3.ModelKey(provider, model), Options: []execution.ModelOption{{ID: "effort", Value: execution.StringValue("high")}}, Permission: "approval-required", Mode: "plan"}
	if _, err := e.store.SetNewTaskConfig(t.Context(), e.store.ActiveID(db.LocalMachine, "t3"), pin); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &agenttools.Ops{Client: e.client, Caller: agentctx.Caller{Cwd: "/w/defaults"}})
	var tk client.Task
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "title": "d", "prompt": "x"}, &tk)
	if c := tk.ExecutionConfig; c == nil || c.Model != t3.ModelKey(provider, model) || len(c.Options) != 1 || c.Mode == "plan" || c.Permission == "approval-required" {
		t.Fatalf("pinned config %+v", tk.ExecutionConfig)
	}
	// The removed T3 model arguments are refused by the tool schema.
	if msg := call(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "title": "e", "prompt": "x", "interactionMode": "plan", "runtimeMode": "auto"}, nil); !strings.Contains(msg, "interactionMode") {
		t.Fatalf("removed arguments: %q", msg)
	}
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "title": "e", "prompt": "x", "executionConfig": map[string]any{"mode": "plan", "permission": "auto"}}, &tk)
	if c := tk.ExecutionConfig; c == nil || c.Model != t3.ModelKey(provider, model) || c.Mode != "plan" || c.Permission != "auto" {
		t.Fatalf("explicit modes dropped: config %+v", tk.ExecutionConfig)
	}
	// An explicit model wins over the pin: none of its options are merged in.
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "title": "f", "prompt": "x", "executionConfig": map[string]any{"model": t3.ModelKey(provider, model)}}, &tk)
	if c := tk.ExecutionConfig; c == nil || c.Model != t3.ModelKey(provider, model) || len(c.Options) != 0 {
		t.Fatalf("explicit model %+v", tk.ExecutionConfig)
	}
}

func TestWaitTaskRejectsSettled(t *testing.T) {
	cs := connect(t, &agenttools.Ops{Client: client.New("http://127.0.0.1:1")})
	args := map[string]any{"id": 1, "until": []string{"done", "settled"}}
	if msg := call(t, cs, "wait_task", args, nil); msg != "until: settled was removed in API v9; wait for done" {
		t.Fatalf("wait_task settled: %q", msg)
	}
	args["until"] = []string{"unknown"}
	if msg := call(t, cs, "wait_task", args, nil); msg != `until: invalid state "unknown" (want one of backlog, launching, running, needs_input, done, failed, interrupted, cancelled)` {
		t.Fatalf("wait_task unknown: %q", msg)
	}
	if msg := call(t, cs, "list_tasks", map[string]any{"states": []string{"settled"}}, nil); msg != "state settled was removed in API v9; use state done (completedAt marks acceptance)" {
		t.Fatalf("list_tasks settled: %q", msg)
	}
}

func TestLifecycleWaitTools(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/life")
	workspace := e.workspaceID(p.Bindings[0])
	cs := connect(t, &agenttools.Ops{Client: e.client, Caller: agentctx.Caller{Cwd: "/w/life"}, PollEvery: 10 * time.Millisecond})

	var a, b client.Task
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "workspaceId": workspace, "title": "a", "prompt": "x", "start": true}, &a)
	if a.State == db.StateBacklog || a.ExternalSessionID == nil || a.WorkspaceID != workspace {
		t.Fatalf("start=true %+v", a)
	}
	var caller agenttools.ContextOut
	mustCall(t, cs, "get_context", map[string]any{"callerSession": e.t3(*a.ExternalSessionID)}, &caller)
	if caller.WorkspaceID != workspace || caller.CallerTaskID == nil || *caller.CallerTaskID != a.ID {
		t.Fatalf("launched caller context: %+v", caller)
	}
	if msg := call(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "workspaceId": workspace, "title": "b", "prompt": "y", "needs": []int64{a.ID}, "start": true}, nil); !strings.Contains(msg, "cannot also start now") {
		t.Fatalf("needs with start=true: %q", msg)
	}
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "workspaceId": workspace, "title": "b", "prompt": "y", "needs": []int64{a.ID}}, &b)
	if !slices.Equal(b.Needs, []int64{a.ID}) || b.TreeID == nil {
		t.Fatalf("needs %+v", b)
	}
	mustCall(t, cs, "update_task", map[string]any{"id": b.ID, "title": "b2"}, &b)
	if b.Title != "b2" {
		t.Fatalf("update %+v", b)
	}

	_ = e.fake.SetStatus(*a.ExternalSessionID, t3.StatusCompleted)
	if err := e.engine.Observe.PollActive(context.Background()); err != nil {
		t.Fatal(err)
	}
	var w agenttools.WaitOut
	mustCall(t, cs, "wait_task", map[string]any{"id": a.ID, "timeoutSeconds": 5}, &w)
	if !w.Reached || w.Task.State != db.StateDone {
		t.Fatalf("wait %+v", w)
	}
	mustCall(t, cs, "wait_task", map[string]any{"id": b.ID, "until": []string{"running"}, "timeoutSeconds": 1}, &w)
	if w.Reached || !w.TimedOut {
		t.Fatalf("wait timeout %+v", w)
	}

	var dup client.Task
	mustCall(t, cs, "duplicate_task", map[string]any{"id": b.ID}, &dup)
	var del agenttools.DeletedOut
	mustCall(t, cs, "delete_task", map[string]any{"id": dup.ID}, &del)
	if !del.Deleted {
		t.Fatal("delete")
	}
	mustCall(t, cs, "stop_task", map[string]any{"id": a.ID}, nil)
}

// acceptTask finishes a launched session, records acceptance and reconciles the tree.
func (e *env) acceptTask(tk client.Task) {
	e.t.Helper()
	if tk.ExternalSessionID == nil {
		e.t.Fatalf("task %d not launched", tk.ID)
	}
	if err := e.fake.SetStatus(*tk.ExternalSessionID, t3.StatusCompleted); err != nil {
		e.t.Fatal(err)
	}
	if err := e.engine.Observe.PollActive(context.Background()); err != nil {
		e.t.Fatal(err)
	}
	p, err := e.store.CompletionPreview(context.Background(), tk.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err = e.store.ChangeAcceptance(context.Background(), tk.ID, db.AcceptanceRequest{RequestID: fmt.Sprintf("accept-%d", tk.ID), Revision: p.Revision, EvidenceVersion: p.EvidenceVersion}, false); err != nil {
		e.t.Fatal(err)
	}
	if err := e.runner.Reconcile(context.Background()); err != nil {
		e.t.Fatal(err)
	}
}

func readiness(t client.Task) string {
	if t.Readiness == nil {
		return ""
	}
	return string(*t.Readiness)
}

func TestTreeDefaultsToRunByStage(t *testing.T) {
	e := newEnv(t)
	e.project("/w/default-stage")
	cs := connect(t, &agenttools.Ops{Client: e.client, Caller: agentctx.Caller{Cwd: "/w/default-stage"}})
	var a, b client.Task
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "title": "a", "prompt": "a"}, &a)
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "title": "b", "prompt": "b"}, &b)
	if a.RunBy != db.RunByStage {
		t.Fatalf("standalone default run by %q", a.RunBy)
	}
	var tree client.TreeDetail
	mustCall(t, cs, "create_tree", map[string]any{
		"title": "Defaults", "tasks": []map[string]any{{"id": a.ID}, {"id": b.ID, "needs": []int64{a.ID}}},
	}, &tree)
	if tree.RunBy != db.RunByStage {
		t.Fatalf("create_tree without runBy: %+v", tree.RunBy)
	}
	for _, m := range tree.Tasks {
		if m.RunBy != db.RunByStage {
			t.Fatalf("member must follow its tree: %+v", m)
		}
	}
	var d, x client.Task
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "title": "d", "prompt": "d"}, &d)
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "title": "x", "prompt": "x", "needs": []int64{d.ID}}, &x)
	if x.TreeID == nil || x.RunBy != db.RunByStage {
		t.Fatalf("implicit tree from needs must be run by Stage: %+v", x)
	}
	var solo client.Task
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "title": "solo", "prompt": "s", "runBy": "agent"}, &solo)
	if solo.RunBy != db.RunByAgent {
		t.Fatalf("standalone runBy agent: %+v", solo.RunBy)
	}
	mustCall(t, cs, "update_task", map[string]any{"id": solo.ID, "runBy": "stage"}, &solo)
	if solo.RunBy != db.RunByStage {
		t.Fatalf("update_task runBy stage: %+v", solo.RunBy)
	}
	if msg := call(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "title": "m", "prompt": "m", "needs": []int64{d.ID}, "runBy": "agent"}, nil); !strings.Contains(msg, "runBy is set on the tree") {
		t.Fatalf("member create_task runBy: %q", msg)
	}
	if msg := call(t, cs, "update_task", map[string]any{"id": x.ID, "runBy": "agent"}, nil); !strings.Contains(msg, "runBy is set on the tree") {
		t.Fatalf("member update_task runBy: %q", msg)
	}
	guide := agenttools.Guide("stage")
	if strings.Contains(guide, "startMode") || strings.Contains(guide, "claim_tree") || !strings.Contains(guide, "not to avoid launches you were asked for") {
		t.Fatal("guide must describe runBy and not steer agents to agent to avoid launches")
	}
}

func TestTreeRunByAgentAndSwitch(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/run-by")
	workspace := e.workspaceID(p.Bindings[0])
	cs := connect(t, &agenttools.Ops{Client: e.client, Caller: agentctx.Caller{Cwd: "/w/run-by"}})
	var root client.Task
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "workspaceId": workspace, "title": "root", "prompt": "root", "start": true}, &root)
	var tree client.TreeDetail
	mustCall(t, cs, "create_tree", map[string]any{
		"title": "Agent work", "runBy": "agent", "tasks": []map[string]any{{"id": root.ID}},
	}, &tree)
	if tree.RunBy != db.RunByAgent || len(tree.Tasks) != 1 || tree.Tasks[0].RunBy != db.RunByAgent {
		t.Fatalf("create_tree runBy agent: %+v", tree)
	}
	var members []client.Task
	for _, title := range []string{"one", "two"} {
		var member client.Task
		mustCall(t, cs, "create_task", map[string]any{
			"project": "1", "connectionId": dbtest.T3Connection, "workspaceId": workspace,
			"title": title, "prompt": "work", "treeId": tree.ID, "needs": []int64{root.ID},
		}, &member)
		members = append(members, member)
	}
	e.acceptTask(root)
	for _, member := range members {
		var got client.TaskDetail
		mustCall(t, cs, "get_task", map[string]any{"id": member.ID}, &got)
		if got.State != db.StateBacklog || readiness(got.Task) != "ready" {
			t.Fatalf("member of a tree run by agent must wait ready: %+v", got.Task)
		}
	}
	mustCall(t, cs, "update_tree", map[string]any{"id": tree.ID, "runBy": "stage"}, &tree)
	if err := e.runner.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, member := range members {
		var got client.TaskDetail
		mustCall(t, cs, "get_task", map[string]any{"id": member.ID}, &got)
		if got.State != db.StateRunning || got.RunBy != db.RunByStage {
			t.Fatalf("switching to Stage must launch completed-needs members: %+v", got.Task)
		}
	}
}

func TestLifecycleTreeTools(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/trees")
	workspace := e.workspaceID(p.Bindings[0])
	cs := connect(t, &agenttools.Ops{Client: e.client, Caller: agentctx.Caller{Cwd: "/w/trees"}})
	newTask := func(title string, extra map[string]any) client.Task {
		t.Helper()
		args := map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "workspaceId": workspace, "title": title, "prompt": "do " + title}
		for k, v := range extra {
			args[k] = v
		}
		var tk client.Task
		mustCall(t, cs, "create_task", args, &tk)
		return tk
	}
	a, b, c := newTask("a", nil), newTask("b", nil), newTask("c", nil)

	// Fan-in: c needs a and b; tree run by agent.
	if msg := call(t, cs, "create_tree", map[string]any{"title": "x", "runBy": "manual", "tasks": []map[string]any{{"id": a.ID}}}, nil); !strings.Contains(msg, "stage|agent") {
		t.Fatalf("create_tree runBy manual: %q", msg)
	}
	var tree client.TreeDetail
	mustCall(t, cs, "create_tree", map[string]any{"title": "Ship", "runBy": "agent", "tasks": []map[string]any{
		{"id": a.ID}, {"id": b.ID}, {"id": c.ID, "needs": []int64{a.ID, b.ID}},
	}}, &tree)
	if tree.Title != "Ship" || tree.RunBy != db.RunByAgent || len(tree.Tasks) != 3 ||
		len(tree.Levels) != 2 || !slices.Equal(tree.Levels[0], []int64{a.ID, b.ID}) || !slices.Equal(tree.Levels[1], []int64{c.ID}) {
		t.Fatalf("create_tree %+v", tree)
	}

	var trees agenttools.TreesOut
	mustCall(t, cs, "list_trees", map[string]any{"project": p.Title}, &trees)
	if len(trees.Trees) != 1 {
		t.Fatalf("list_trees %+v", trees)
	}
	if r := trees.Trees[0]; r.ID != tree.ID || r.Tasks != 3 || r.Levels != 2 || r.States["ready"] != 2 || r.States["blocked"] != 1 ||
		len(r.States) != 2 || !slices.Equal(r.Projects, []string{p.Title}) || r.CompletedAt != nil {
		t.Fatalf("tree row %+v", r)
	}

	mustCall(t, cs, "update_tree", map[string]any{"id": tree.ID, "title": "Ship it"}, &tree)
	if tree.Title != "Ship it" || tree.RunBy != db.RunByAgent {
		t.Fatalf("update_tree %+v", tree)
	}
	if msg := call(t, cs, "update_tree", map[string]any{"id": tree.ID, "runBy": "later"}, nil); !strings.Contains(msg, "invalid runBy") {
		t.Fatalf("update_tree bad runBy: %q", msg)
	}

	// list_tasks rows carry tree membership and readiness.
	var rows agenttools.TasksOut
	mustCall(t, cs, "list_tasks", map[string]any{"project": p.Title}, &rows)
	for _, r := range rows.Tasks {
		want := "ready"
		if r.ID == c.ID {
			want = "blocked"
		}
		if r.TreeID == nil || *r.TreeID != tree.ID || r.Readiness == nil || string(*r.Readiness) != want {
			t.Fatalf("row %+v, want readiness %s", r, want)
		}
	}

	// set_tree_target changes one run target dimension on backlog members.
	if msg := call(t, cs, "set_tree_target", map[string]any{"id": tree.ID}, nil); !strings.Contains(msg, "set machineId, harness, model or effort") {
		t.Fatalf("set_tree_target without a field: %q", msg)
	}
	var target client.TreeTarget
	mustCall(t, cs, "set_tree_target", map[string]any{"id": tree.ID, "model": "claude/nope"}, &target)
	if len(target.Updated) != 0 || len(target.Skipped) != 3 || target.Skipped[0].Field != "model" || target.Skipped[0].Draft.ConnectionID == nil {
		t.Fatalf("set_tree_target bad model %+v", target)
	}
	target = client.TreeTarget{}
	mustCall(t, cs, "set_tree_target", map[string]any{"id": tree.ID, "model": ""}, &target)
	if len(target.Unchanged) != 3 || len(target.Skipped) != 0 {
		t.Fatalf("set_tree_target default model %+v", target)
	}

	// start_tree starts the ready roots only.
	var started client.TreeStart
	mustCall(t, cs, "start_tree", map[string]any{"id": tree.ID}, &started)
	if len(started.Started) != 2 || started.Started[0].ID != a.ID || started.Started[1].ID != b.ID || len(started.Errors) != 0 {
		t.Fatalf("start_tree roots %+v", started)
	}
	e.acceptTask(started.Started[0])
	e.acceptTask(started.Started[1])
	// Manual: c reads ready instead of launching.
	var cd client.TaskDetail
	mustCall(t, cs, "get_task", map[string]any{"id": c.ID}, &cd)
	if cd.State != db.StateBacklog || readiness(cd.Task) != "ready" || cd.ReadyAt == nil || cd.Tree == nil || cd.Tree.ID != tree.ID {
		t.Fatalf("manual c after needs complete %+v", cd.Task)
	}

	// set_needs on a loose task joins the tree; add_to_tree with needs; remove_from_tree splices.
	d := newTask("d", nil)
	var dt client.Task
	mustCall(t, cs, "set_needs", map[string]any{"taskId": d.ID, "needs": []int64{c.ID}}, &dt)
	if dt.TreeID == nil || *dt.TreeID != tree.ID || !slices.Equal(dt.Needs, []int64{c.ID}) || readiness(dt) != "blocked" {
		t.Fatalf("set_needs %+v", dt)
	}
	f := newTask("f", nil)
	mustCall(t, cs, "add_to_tree", map[string]any{"treeId": tree.ID, "taskId": f.ID, "needs": []int64{d.ID}}, &tree)
	if len(tree.Levels) != 4 || !slices.Equal(tree.Levels[3], []int64{f.ID}) {
		t.Fatalf("add_to_tree levels %+v", tree.Levels)
	}
	var removed agenttools.RemovedOut
	mustCall(t, cs, "remove_from_tree", map[string]any{"taskId": d.ID}, &removed)
	if !removed.Removed || removed.TreeID != tree.ID {
		t.Fatalf("remove_from_tree %+v", removed)
	}
	mustCall(t, cs, "get_tree", map[string]any{"id": tree.ID}, &tree)
	var ft client.Task
	for _, m := range tree.Tasks {
		if m.ID == f.ID {
			ft = m
		}
		if m.ID == d.ID {
			t.Fatalf("d still in tree %+v", tree)
		}
	}
	if !slices.Equal(ft.Needs, []int64{c.ID}) {
		t.Fatalf("f takes over d's needs: %+v", ft)
	}
	if msg := call(t, cs, "remove_from_tree", map[string]any{"taskId": d.ID}, nil); !strings.Contains(msg, "not in a tree") {
		t.Fatalf("remove_from_tree outside a tree: %q", msg)
	}
	mustCall(t, cs, "set_needs", map[string]any{"taskId": f.ID, "needs": []int64{}}, &ft)
	if len(ft.Needs) != 0 || ft.TreeID == nil {
		t.Fatalf("set_needs [] clears needs, keeps the tree: %+v", ft)
	}

	// create_task with treeId follows the tree's run by.
	g := newTask("g", map[string]any{"treeId": tree.ID, "needs": []int64{c.ID, f.ID}})
	if g.TreeID == nil || *g.TreeID != tree.ID || g.RunBy != db.RunByAgent {
		t.Fatalf("create_task tree fields %+v", g)
	}
	if msg := call(t, cs, "update_task", map[string]any{"id": g.ID, "runBy": "soon"}, nil); !strings.Contains(msg, "invalid runBy") {
		t.Fatalf("update_task bad runBy: %q", msg)
	}

	// start_tree starts the ready c (run by agent) and f (a root now).
	mustCall(t, cs, "start_tree", map[string]any{"id": tree.ID}, &started)
	if len(started.Started) != 2 || started.Started[0].ID != c.ID || started.Started[1].ID != f.ID {
		t.Fatalf("start_tree ready c %+v", started)
	}
}

func TestCreateClaimTaskTool(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/claim")
	me := e.session(p, "Planner")
	cs := connect(t, &agenttools.Ops{Client: e.client, Caller: agentctx.Caller{Session: e.t3(me)}})

	var out client.TaskClaim
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "title": "Mine", "prompt": "do mine", "claim": true}, &out)
	run := out.Task.AgentRun
	if !out.Created || out.Task.State != db.StateRunning || out.Task.Session != nil || run == nil || !run.Active ||
		run.Session == nil || *run.Session != *e.t3(me) || !strings.Contains(out.Brief, "do mine") || !strings.Contains(out.Brief, "report_task") {
		t.Fatalf("create and claim %+v", out)
	}
	// get_context names the claimed task as the caller's.
	var cx agenttools.ContextOut
	mustCall(t, cs, "get_context", nil, &cx)
	if cx.CallerTaskID == nil || *cx.CallerTaskID != out.Task.ID {
		t.Fatalf("context after create and claim %+v", cx)
	}
	var next client.Task
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "title": "next", "prompt": "x", "needs": []int64{out.Task.ID}}, &next)
	if next.TreeID == nil || next.Readiness == nil || *next.Readiness != db.ReadinessBlocked {
		t.Fatalf("dependent of a claimed task %+v", next)
	}
	mustCall(t, cs, "get_context", nil, &cx)
	if cx.TreeID == nil || *cx.TreeID != *next.TreeID {
		t.Fatalf("context tree after needs %+v", cx)
	}
	// A blocked task cannot be claimed: nothing is created.
	if msg := call(t, cs, "create_task", map[string]any{"project": "1", "title": "blocked", "prompt": "x", "needs": []int64{next.ID}, "claim": true}, nil); !strings.Contains(msg, "Prerequisites") {
		t.Fatalf("claimed a blocked task: %q", msg)
	}
	if msg := call(t, cs, "create_task", map[string]any{"project": "1", "title": "both", "prompt": "x", "claim": true, "start": true}, nil); !strings.Contains(msg, "cannot also start") {
		t.Fatalf("claim with start: %q", msg)
	}
	var rows agenttools.TasksOut
	mustCall(t, cs, "list_tasks", nil, &rows)
	if rows.Total != 2 {
		t.Fatalf("refused claims left tasks %+v", rows)
	}
	// A claim needs no caller session (a person, or an agent without one).
	noCaller := connect(t, &agenttools.Ops{Client: e.client})
	mustCall(t, noCaller, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "title": "anon", "prompt": "x", "claim": true}, &out)
	if !out.Created || out.Task.AgentRun == nil || out.Task.AgentRun.Session != nil {
		t.Fatalf("claim without a caller %+v", out)
	}
}

func TestLastWordTools(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/word")
	workspace := e.workspaceID(p.Bindings[0])
	cs := connect(t, &agenttools.Ops{Client: e.client, Caller: agentctx.Caller{Cwd: "/w/word"}})
	var a client.Task
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "workspaceId": workspace, "title": "a", "prompt": "x", "start": true}, &a)
	if a.ExternalSessionID == nil {
		t.Fatalf("not launched %+v", a)
	}
	id := *a.ExternalSessionID
	if err := e.fake.SetReply(id, t3.Reply{ItemID: "i1", Text: "## Done\nFixed **the race**."}); err != nil {
		t.Fatal(err)
	}
	if err := e.fake.SetThread(id, func(d *t3.ThreadDetail) { d.ItemCount = 2 }); err != nil {
		t.Fatal(err)
	}
	_ = e.fake.SetStatus(id, t3.StatusCompleted)

	if err := e.engine.Coordinator.RefreshScopedSession(t.Context(), execution.SessionRef{ConnectionID: e.store.ActiveID(db.LocalMachine, "t3"), ExternalSessionID: id}); err != nil {
		t.Fatal(err)
	}
	var got client.TaskDetail
	mustCall(t, cs, "get_task", map[string]any{"id": a.ID}, &got)
	if got.FinalReply == nil || got.FinalReply.Text != "## Done\nFixed **the race**." {
		t.Fatalf("task final reply %+v", got.FinalReply)
	}
	const preview = "Done Fixed the race."
	if got.LastWordPreview == nil || *got.LastWordPreview != preview {
		t.Fatalf("task preview %q", strFromPtr(got.LastWordPreview))
	}
	var rows agenttools.TasksOut
	mustCall(t, cs, "list_tasks", map[string]any{"project": fmt.Sprint(p.ID)}, &rows)
	if rows.Total != 1 || rows.Tasks[0].LastWordPreview == nil || *rows.Tasks[0].LastWordPreview != preview {
		t.Fatalf("list_tasks %+v", rows)
	}

}

func TestPlanningSessionTasks(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/plan")
	s := e.session(p, "Planner")
	cs := connect(t, &agenttools.Ops{Client: e.client, Caller: agentctx.Caller{Session: e.t3(s)}})
	var a, b, c client.Task
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "title": "a", "prompt": "do a"}, &a)
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "title": "b", "prompt": "do b", "needs": []int64{a.ID}}, &b)
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "title": "c", "prompt": "do c"}, &c)
	mustCall(t, cs, "get_task", map[string]any{"id": a.ID}, &a)
	if b.TreeID == nil || a.TreeID == nil || *b.TreeID != *a.TreeID {
		t.Fatalf("b joins a's tree: %+v %+v", a, b)
	}

	var rows agenttools.TasksOut
	mustCall(t, cs, "list_tasks", map[string]any{"originSession": e.t3(s)}, &rows)
	if rows.Total != 3 {
		t.Fatalf("tasks created by %s: %+v", s, rows)
	}
	if msg := call(t, cs, "list_tasks", map[string]any{"originThreadId": s}, nil); !strings.Contains(msg, "originThreadId") {
		t.Fatalf("removed originThreadId accepted: %q", msg)
	}
	var detail struct {
		client.TaskDetail
		Batch json.RawMessage `json:"batch"`
	}
	mustCall(t, cs, "get_task", map[string]any{"id": c.ID}, &detail)
	if detail.Batch != nil {
		t.Fatalf("task %d has batch field", c.ID)
	}
	if detail.ID != c.ID || detail.OriginSession == nil || *detail.OriginSession != *e.t3(s) || detail.Tree != nil {
		t.Fatalf("task detail: %+v", detail.TaskDetail)
	}
}

// TestScheduleToolsRunByAgent: create_schedule with runBy agent needs no
// destination and stays live; run_schedule spawns a task run by agent
// without launching it; update_schedule switches runBy (ADR 0024).
func TestScheduleToolsRunByAgent(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/sched-agent")
	s := e.session(p, "Owner")
	cs := connect(t, &agenttools.Ops{Client: e.client, Caller: agentctx.Caller{Session: e.t3(s)}})
	var sc db.Schedule
	mustCall(t, cs, "create_schedule", map[string]any{"project": "1", "title": "triage", "cron": "0 2 * * *", "tz": "UTC", "runBy": "agent"}, &sc)
	if sc.RunBy != db.RunByAgent || sc.ConnectionID != nil || sc.Paused || sc.NextRunAt == nil {
		t.Fatalf("schedule %+v", sc)
	}
	var run client.Task
	mustCall(t, cs, "run_schedule", map[string]any{"id": sc.ID}, &run)
	if run.RunBy != db.RunByAgent || run.State != db.StateBacklog || run.ConnectionID != nil {
		t.Fatalf("run %+v", run)
	}
	mustCall(t, cs, "update_schedule", map[string]any{"id": sc.ID, "runBy": "stage", "paused": true}, &sc)
	if sc.RunBy != db.RunByStage || !sc.Paused {
		t.Fatalf("to stage %+v", sc)
	}
	if res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "update_schedule", Arguments: map[string]any{"id": sc.ID, "runBy": "robot"}}); err == nil && !res.IsError {
		t.Fatal("invalid runBy accepted")
	}
}

func TestScheduleTools(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/sched")
	workspace := e.workspaceID(p.Bindings[0])
	s := e.session(p, "Owner")
	cs := connect(t, &agenttools.Ops{Client: e.client, Caller: agentctx.Caller{Session: e.t3(s)}})

	var sc db.Schedule
	mustCall(t, cs, "create_schedule", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "workspaceId": workspace, "title": "nightly", "prompt": "bump", "cron": "0 2 * * *", "tz": "UTC"}, &sc)
	if sc.ProjectID != p.ID || sc.OriginSession == nil || *sc.OriginSession != *e.t3(s) || sc.NextRunAt == nil {
		t.Fatalf("schedule %+v", sc)
	}
	mustCall(t, cs, "update_schedule", map[string]any{"id": sc.ID, "paused": true}, &sc)
	if !sc.Paused || sc.NextRunAt != nil {
		t.Fatalf("pause %+v", sc)
	}
	var prev agenttools.PreviewOut
	mustCall(t, cs, "preview_schedule", map[string]any{"cron": "@daily", "tz": "UTC"}, &prev)
	if len(prev.Next) != 3 {
		t.Fatalf("preview %+v", prev)
	}
	var run client.Task
	mustCall(t, cs, "run_schedule", map[string]any{"id": sc.ID}, &run)
	if run.ScheduleID == nil || *run.ScheduleID != sc.ID || run.OriginSession == nil || *run.OriginSession != *e.t3(s) {
		t.Fatalf("run %+v", run)
	}
	var list agenttools.SchedulesOut
	mustCall(t, cs, "list_schedules", nil, &list)
	if len(list.Schedules) != 1 {
		t.Fatalf("list %+v", list)
	}
	var detail client.ScheduleDetail
	mustCall(t, cs, "get_schedule", map[string]any{"id": sc.ID}, &detail)
	if len(detail.Runs) != 1 || detail.Runs[0].Task == nil {
		t.Fatalf("detail %+v", detail)
	}
	mustCall(t, cs, "delete_schedule", map[string]any{"id": sc.ID}, nil)
}

// pngBytes is a valid 1x1 PNG.
var pngBytes = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\x0bIDATx\x9cc\xf8\x0f\x00\x00\x01\x01\x00\x05\x18\xd8N\x00\x00\x00\x00IEND\xaeB`\x82")

func TestImagePaths(t *testing.T) {
	e := newEnv(t)
	e.project("/w/img")
	img := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(img, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"title": "i", "prompt": "see image", "imagePaths": []string{img}, "project": "P /w/img", "connectionId": dbtest.T3Connection}

	remote := connect(t, &agenttools.Ops{Client: e.client})
	if msg := call(t, remote, "create_task", args, nil); !strings.Contains(msg, "local file access") {
		t.Fatalf("HTTP-mode imagePaths: %q", msg)
	}
	local := connect(t, &agenttools.Ops{Client: e.client, LocalFiles: true})
	var tk client.Task
	mustCall(t, local, "create_task", args, &tk)
	if len(tk.Attachments) != 1 || tk.Attachments[0].Name != "shot.png" || tk.Attachments[0].MimeType != "image/png" {
		t.Fatalf("attachments %+v", tk.Attachments)
	}
}

func TestHTTPHandler(t *testing.T) {
	e := newEnv(t)
	e.project("/w/http")
	srv := httptest.NewServer(agenttools.HTTPHandler(&agenttools.Ops{Client: e.client}))
	defer srv.Close()
	ctx := context.Background()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).
		Connect(ctx, &mcp.StreamableClientTransport{Endpoint: srv.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.ListTools(ctx, nil)
	if err != nil || !slices.ContainsFunc(res.Tools, func(tool *mcp.Tool) bool { return tool.Name == "list_projects" }) {
		t.Fatalf("tools %v %v", res, err)
	}
	var out agenttools.ProjectsOut
	mustCall(t, cs, "list_projects", nil, &out)
	if len(out.Groups) != 1 || len(out.Destinations) != 1 ||
		out.Destinations[0].GroupProjectID == nil || *out.Destinations[0].GroupProjectID != out.Groups[0].ID {
		t.Fatalf("project destinations %+v", out)
	}
	var cx agenttools.ContextOut
	mustCall(t, cs, "get_context", map[string]any{"cwd": "/w/http/pkg"}, &cx)
	if cx.Project != nil || cx.ProjectSource != "" {
		t.Fatalf("http context %+v", cx)
	}
}

// The handoff toggle is gone (always on): create_task and update_task
// refuse it and get_task returns no handoff field.
func TestHandoffArgRemoved(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/handoff")
	workspace := e.workspaceID(p.Bindings[0])
	cs := connect(t, &agenttools.Ops{Client: e.client, Caller: agentctx.Caller{Cwd: "/w/handoff"}, PollEvery: 10 * time.Millisecond})

	var a client.Task
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "workspaceId": workspace, "title": "a", "prompt": "x"}, &a)
	if msg := call(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "workspaceId": workspace, "title": "b", "prompt": "y", "needs": []int64{a.ID}, "handoff": false}, nil); msg == "" {
		t.Fatal("create_task accepted removed handoff")
	}
	if msg := call(t, cs, "update_task", map[string]any{"id": a.ID, "handoff": false}, nil); msg == "" {
		t.Fatal("update_task accepted removed handoff")
	}
	var d map[string]any
	mustCall(t, cs, "get_task", map[string]any{"id": a.ID}, &d)
	if _, ok := d["handoff"]; ok {
		t.Fatalf("get_task still returns handoff: %v", d["handoff"])
	}
	if _, ok := d["currentHandoffs"]; !ok {
		t.Fatalf("get_task lacks currentHandoffs: %v", d)
	}
}

// A worktree is a launch option in executionConfig; the removed
// workspace arguments fail.
func TestLaunchOptionTools(t *testing.T) {
	e := newEnv(t)
	e.project("/w/base")
	cs := connect(t, &agenttools.Ops{Client: e.client, Caller: agentctx.Caller{Cwd: "/w/base"}, PollEvery: 10 * time.Millisecond})

	opts := []map[string]any{{"id": "worktree", "value": true}, {"id": "baseRef", "value": "origin/main"}, {"id": "branch", "value": "stage/b"}}
	var b client.Task
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "title": "b", "prompt": "y", "executionConfig": map[string]any{"options": opts}}, &b)
	c := b.ExecutionConfig
	if c == nil || !c.Bool("worktree") || c.Text("baseRef") != "origin/main" || c.Text("branch") != "stage/b" {
		t.Fatalf("create_task launch options %+v", b.ExecutionConfig)
	}
	if msg := call(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "title": "x", "prompt": "z", "executionConfig": map[string]any{"options": []map[string]any{{"id": "baseRef", "value": "origin/main"}}}}, nil); !strings.Contains(msg, "applies only when worktree is true") {
		t.Fatalf("baseRef without a worktree: %s", msg)
	}
	for _, arg := range []string{"workspaceType", "baseRef", "branch", "base", "baseTaskId"} {
		if msg := call(t, cs, "create_task", map[string]any{"project": "1", "connectionId": dbtest.T3Connection, "title": "x", "prompt": "z", arg: "worktree"}, nil); msg == "" {
			t.Fatalf("create_task accepted removed %s", arg)
		}
		if msg := call(t, cs, "update_task", map[string]any{"id": b.ID, arg: "worktree"}, nil); msg == "" {
			t.Fatalf("update_task accepted removed %s", arg)
		}
	}
}

// The server's HTTP /mcp endpoint serves tools from the /api router
// in-process: no TCP listener is involved anywhere (the MCP client also
// reaches /mcp in-process).
func TestHTTPMCPWithoutListener(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/http-mcp")
	mux := http.NewServeMux()
	mux.Handle("/api/", e.handler)
	mux.Handle("/mcp", agenttools.HTTPHandler(&agenttools.Ops{Client: client.NewInProcess(e.handler, "unix:///run/stage.sock")}))
	// Nothing listens here; reaching it would fail the calls below.
	mux.Handle("/", http.NotFoundHandler())

	ctx := context.Background()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:             "http://stage/mcp",
		HTTPClient:           &http.Client{Transport: client.HandlerTransport(mux)},
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	var cx agenttools.ContextOut
	mustCall(t, cs, "get_context", nil, &cx)
	if cx.APIURL != "unix:///run/stage.sock" {
		t.Fatalf("apiUrl %q", cx.APIURL)
	}
	var created struct {
		ID    int64  `json:"id"`
		Title string `json:"title"`
	}
	mustCall(t, cs, "create_task", map[string]any{"project": p.Title, "connectionId": dbtest.T3Connection, "title": "via http mcp", "prompt": "go"}, &created)
	if created.ID == 0 || created.Title != "via http mcp" {
		t.Fatalf("create_task %+v", created)
	}
	got, err := e.client.Task(ctx, created.ID)
	if err != nil || got.Title != "via http mcp" {
		t.Fatalf("task not stored: %+v, %v", got, err)
	}
}

func TestReadRefTool(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/refs")
	workspace := e.workspaceID(p.Bindings[0])
	cs := connect(t, &agenttools.Ops{Client: e.client})

	var tk client.Task
	mustCall(t, cs, "create_task", map[string]any{"title": "Fix login", "prompt": "fix it", "project": p.Title, "connectionId": dbtest.T3Connection, "workspaceId": workspace}, &tk)

	// Backlog task: no session yet.
	var r agenttools.RefOut
	mustCall(t, cs, "read_ref", map[string]any{"ref": fmt.Sprintf("[stage task #%d: Fix login](http://phone.lan:7380/tasks/%d)", tk.ID, tk.ID)}, &r)
	if r.Kind != "task" || r.Task == nil || r.Task.ID != tk.ID || r.Task.Prompt != "fix it" || r.Session != nil || !strings.Contains(r.Next, "Not launched") {
		t.Fatalf("backlog ref %+v", r)
	}

	mustCall(t, cs, "start_task", map[string]any{"id": tk.ID}, &tk)
	sessionID := *tk.ExternalSessionID
	if err := e.fake.SetReply(sessionID, t3.Reply{Text: "Fixed the token refresh."}); err != nil {
		t.Fatal(err)
	}
	_ = e.fake.SetStatus(sessionID, t3.StatusCompleted)
	if err := e.engine.Observe.PollActive(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Task ref carries its session; session ref carries its task.
	r = agenttools.RefOut{}
	mustCall(t, cs, "read_ref", map[string]any{"ref": fmt.Sprintf("#%d", tk.ID)}, &r)
	if r.Kind != "task" || r.Task == nil || r.SessionRef == nil || r.SessionRef.ExternalSessionID != sessionID || !strings.Contains(r.Next, "native harness") {
		t.Fatalf("task ref %+v", r)
	}
	r = agenttools.RefOut{}
	mustCall(t, cs, "read_ref", map[string]any{"ref": fmt.Sprintf("http://127.0.0.1:7380/connections/%d/sessions/%s", dbtest.T3Connection, sessionID)}, &r)
	if r.Kind != "session" || r.SessionRef == nil || r.Task == nil || r.Task.ID != tk.ID {
		t.Fatalf("session ref %+v", r)
	}
	if r.Task.FinalReply == nil || !strings.Contains(r.Task.FinalReply.Text, "token refresh") {
		t.Fatalf("session final reply %+v", r.Task.FinalReply)
	}
	// A bare session id names no connection.
	if msg := call(t, cs, "read_ref", map[string]any{"ref": sessionID}, nil); !strings.Contains(msg, "connectionId is required") {
		t.Fatalf("bare session id %q", msg)
	}

	// External session: no task owns it, so it does not resolve.
	ext := e.session(p, "Outside")
	if msg := call(t, cs, "read_ref", map[string]any{"session": map[string]any{"connectionId": dbtest.T3Connection, "externalSessionId": ext}}, nil); !strings.Contains(msg, "not found") {
		t.Fatalf("external ref %q", msg)
	}

	if msg := call(t, cs, "read_ref", map[string]any{"ref": "https://github.com/o/r/pull/3"}, nil); !strings.Contains(msg, "not a stage task, tree, schedule, project, journal entry or session reference") {
		t.Fatalf("bad ref error %q", msg)
	}
	if msg := call(t, cs, "read_ref", map[string]any{"ref": "#99999"}, nil); !strings.Contains(msg, "task 99999 not found") {
		t.Fatalf("missing task error %q", msg)
	}
	// Team-qualified links (#897): the personal team's qualifier reads the
	// task it names; a malformed qualifier is refused, never reread by a
	// harness.
	r = agenttools.RefOut{}
	mustCall(t, cs, "read_ref", map[string]any{"ref": fmt.Sprintf("[stage task #%d](http://phone.lan/t/1/tasks/%d)", tk.ID, tk.ID)}, &r)
	if r.Kind != "task" || r.Task == nil || r.Task.ID != tk.ID {
		t.Fatalf("qualified ref %+v", r)
	}
	if msg := call(t, cs, "read_ref", map[string]any{"ref": fmt.Sprintf("http://phone.lan/t/x/tasks/%d", tk.ID)}, nil); !strings.Contains(msg, "malformed team") {
		t.Fatalf("malformed qualifier error %q", msg)
	}

	// Tree link: the tree, ready for the tree tools.
	var tr client.TreeDetail
	mustCall(t, cs, "create_tree", map[string]any{"title": "Ship", "tasks": []any{map[string]any{"id": tk.ID}}}, &tr)
	r = agenttools.RefOut{}
	mustCall(t, cs, "read_ref", map[string]any{"ref": fmt.Sprintf("[stage tree #%d: Ship](http://phone.lan:7380/trees/%d)", tr.ID, tr.ID)}, &r)
	if r.Kind != "tree" || r.Tree == nil || r.Tree.ID != tr.ID || len(r.Tree.Tasks) != 1 || r.Task != nil || r.Session != nil ||
		!strings.Contains(r.Next, fmt.Sprintf("add_to_tree (treeId %d)", tr.ID)) {
		t.Fatalf("tree ref %+v", r)
	}
	if msg := call(t, cs, "read_ref", map[string]any{"ref": "http://phone.lan:7380/trees/99999"}, nil); !strings.Contains(msg, "tree 99999 not found") {
		t.Fatalf("missing tree error %q", msg)
	}

	// Schedule link: as get_schedule.
	var sc db.Schedule
	mustCall(t, cs, "create_schedule", map[string]any{"project": p.Title, "connectionId": dbtest.T3Connection, "workspaceId": workspace, "title": "nightly", "prompt": "bump", "cron": "0 2 * * *", "tz": "UTC"}, &sc)
	r = agenttools.RefOut{}
	mustCall(t, cs, "read_ref", map[string]any{"ref": fmt.Sprintf("[stage schedule #%d: nightly](http://phone.lan:7380/schedules/%d)", sc.ID, sc.ID)}, &r)
	if r.Kind != "schedule" || r.Schedule == nil || r.Schedule.ID != sc.ID || r.Schedule.Prompt != "bump" || r.Task != nil {
		t.Fatalf("schedule ref %+v", r)
	}

	// Project link: the project.
	r = agenttools.RefOut{}
	mustCall(t, cs, "read_ref", map[string]any{"ref": fmt.Sprintf("stage://projects/%d", p.ID)}, &r)
	if r.Kind != "project" || r.Project == nil || r.Project.ID != p.ID || r.Project.Title != p.Title {
		t.Fatalf("project ref %+v", r)
	}

	// Journal entry link: the full entry, checked against its owner.
	var note db.JournalEntry
	mustCall(t, cs, "append_note", map[string]any{"taskId": tk.ID, "text": "Token refresh races logout.", "category": "finding", "requestId": "ref-note"}, &note)
	r = agenttools.RefOut{}
	mustCall(t, cs, "read_ref", map[string]any{"ref": fmt.Sprintf("http://phone.lan:7380/tasks/%d?entry=%d#journal-%d", tk.ID, note.ID, note.ID)}, &r)
	if r.Kind != "journal" || r.Entry == nil || r.Entry.ID != note.ID || r.Entry.Text != "Token refresh races logout." || r.Task != nil {
		t.Fatalf("journal ref %+v", r)
	}
	if msg := call(t, cs, "read_ref", map[string]any{"ref": fmt.Sprintf("/trees/%d?entry=%d", tr.ID, note.ID)}, nil); !strings.Contains(msg, fmt.Sprintf("journal entry %d not found on tree %d", note.ID, tr.ID)) {
		t.Fatalf("owner mismatch error %q", msg)
	}
}

func TestGuideNamesEveryInterface(t *testing.T) {
	for _, w := range []string{
		"Use whichever Stage interface you have: the stage CLI (stage help; stage call TOOL JSON runs any tool named here, stage tools NAME shows its input), Stage MCP tools (names here), or the Stage server's HTTP API (/api).",
		"If none is reachable, say so and continue; never install one.",
		"The stage CLI and stdio MCP detect it from your harness's session variable (stage context shows it). Harness integrations may also send it per call.",
		"CLI: export STAGE_CALLER_SESSION=<connectionId>:<externalSessionId>, or pass --caller-connection and --caller-session.",
		"over HTTP MCP send the header Stage-Caller-Session: <connectionId>:<externalSessionId>",
		"HTTP: pass {connectionId, externalSessionId} as originSession on task creates and sourceSession on journal notes, and send Stage-Caller-Session on claims and reports",
	} {
		if !strings.Contains(agenttools.Guide("stage"), w) {
			t.Errorf("guide missing %q", w)
		}
	}
}

func TestGuideSummarizesRunningATree(t *testing.T) {
	g := agenttools.Guide("stage")
	for _, w := range []string{"coordinate it when your harness can start sessions or subagents", "claim_next {treeId}", "Run a tree section"} {
		if !strings.Contains(g, w) {
			t.Errorf("guide missing %q", w)
		}
	}
	if strings.Contains(g, "## Run a tree") {
		t.Error("the full Run a tree section belongs to the skill, not the MCP instructions")
	}
}

func TestGuideNamesInstalledCLI(t *testing.T) {
	g := agenttools.Guide("stage-dev")
	for _, w := range []string{"the stage-dev CLI (stage-dev help;", "stage-dev call TOOL JSON", "through stage-dev task, tree,", "Run stage-dev help"} {
		if !strings.Contains(g, w) {
			t.Errorf("guide missing %q", w)
		}
	}
	if strings.Contains(g, "{cli}") || strings.Contains(g, " stage ") {
		t.Errorf("guide still names the default CLI:\n%s", g)
	}
}

func strFromPtr(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}
