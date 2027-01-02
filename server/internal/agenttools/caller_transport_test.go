package agenttools_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/agenttools"
	contextcap "github.com/flexdinesh/stage/server/internal/capabilities/context"
	taskcap "github.com/flexdinesh/stage/server/internal/capabilities/task"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/cli"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The second harness only implements operations exercised by this workflow.
type callerHarness struct {
	execution.Adapter
	offline atomic.Bool
}

func (h *callerHarness) Health(context.Context) execution.Health {
	return execution.Health{Availability: execution.Availability{Available: !h.offline.Load()}}
}
func (h *callerHarness) Features(context.Context) (execution.Capabilities, error) {
	return execution.Capabilities{
		Operations: map[execution.Op]execution.Availability{execution.OpLaunch: {Reason: "not exercised"}},
		Models: []execution.Model{
			{Choice: execution.Choice{ID: "blocked", Availability: execution.Availability{Reason: "read-only subscription"}}},
			{Choice: execution.Choice{ID: "remote-model", Availability: execution.Availability{Available: true}},
				Options: []execution.Option{{ID: "cache", Values: []execution.OptionValue{execution.BoolValue(true), execution.StringValue("true")}}}},
		},
	}, nil
}
func (h *callerHarness) Workspaces(context.Context) ([]execution.WorkspaceInfo, error) {
	return []execution.WorkspaceInfo{{ID: "external", WorkspaceRoot: "volume://remote/root"}}, nil
}
func (h *callerHarness) Observe(_ context.Context, ref db.SessionRef) (execution.Observation, error) {
	if h.offline.Load() {
		return execution.Observation{}, execution.ErrUnavailable
	}
	now := time.Now().UTC()
	return execution.Observation{Project: "external", Session: ref, Title: "OpenCode plan", State: "done", CreatedAt: now, UpdatedAt: now, Directory: "volume://remote/worktree", Reply: &execution.Reply{Text: "retained reply", UpdatedAt: now}, Usage: &execution.Usage{Turns: 2, OutputTokens: 40}, Links: execution.Links{Web: "https://example.invalid/session"}}, nil
}

func TestMCPSubprocess(t *testing.T) {
	if os.Getenv("STAGE_TEST_CALLER_STDIO") != "1" {
		return
	}
	os.Exit(cli.Run(context.Background(), []string{"mcp"}, cli.OSEnv()))
}

// headerTransport sends the caller header on every request.
type headerTransport struct{ value string }

func (h headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set(agentctx.CallerHeader, h.value)
	return http.DefaultTransport.RoundTrip(r)
}

// transportClient connects over HTTP MCP (caller is its Stage-Caller-Session
// header) or stdio (caller is the subprocess's STAGE_CALLER_SESSION, which a
// shared MCP server ignores).
func transportClient(t *testing.T, e *env, transport, caller string, extraEnv ...string) (*mcp.ClientSession, error) {
	t.Helper()
	var tr mcp.Transport
	if transport == "http" {
		srv := httptest.NewServer(agenttools.HTTPHandler(&capability.API{Client: e.client, LocalFiles: true}))
		t.Cleanup(srv.Close)
		st := &mcp.StreamableClientTransport{Endpoint: srv.URL}
		if caller != "" {
			st.HTTPClient = &http.Client{Transport: headerTransport{caller}}
		}
		tr = st
	} else {
		cmd := exec.Command(os.Args[0], "-test.run=^TestMCPSubprocess$")
		cmd.Env = append(scrubbedEnv(), "STAGE_TEST_CALLER_STDIO=1", "STAGE_URL="+e.url)
		if caller != "" {
			cmd.Env = append(cmd.Env, agentctx.CallerEnv+"="+caller)
		}
		cmd.Env = append(cmd.Env, extraEnv...)
		tr = &mcp.CommandTransport{Command: cmd}
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "caller-test", Version: "1"}, nil).Connect(t.Context(), tr, nil)
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { cs.Close() })
	return cs, nil
}

// scrubbedEnv is this process's environment without the harness session
// variables an agent running the tests may have (the stdio server reads them).
func scrubbedEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "T3CODE_THREAD_ID=") && !strings.HasPrefix(kv, "OPENCODE_SESSION_ID=") {
			out = append(out, kv)
		}
	}
	return out
}

func mustTransport(t *testing.T, e *env, transport, caller string) *mcp.ClientSession {
	t.Helper()
	cs, err := transportClient(t, e, transport, caller)
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

func TestScopedCallerTransports(t *testing.T) {
	for _, transport := range []string{"http", "stdio"} {
		t.Run(transport, func(t *testing.T) {
			h := &callerHarness{}
			e := harnessEnv(t, h)
			t3project := e.project("/w/plan")
			id := e.session(t3project, "T3 plan")
			other, err := e.store.InsertProject(t.Context(), db.Project{Title: "Remote", Bindings: []db.ProjectBinding{{ConnectionID: 7, ExternalProjectID: "external", Workspace: "volume://remote/root"}}})
			if err != nil {
				t.Fatal(err)
			}
			// The bound project also owns the workspace's group, as a
			// membership edit leaves it.
			edit := db.GroupEditInput{ConnectionID: 7, WorkspaceID: db.WorkspaceID(7, "external", "volume://remote/root"), TargetProjectID: &other.ID}
			preview, err := e.store.EditProjectGroup(t.Context(), edit)
			if err != nil {
				t.Fatal(err)
			}
			edit.PreviewToken = preview.PreviewToken
			if _, err := e.store.EditProjectGroup(t.Context(), edit); err != nil {
				t.Fatal(err)
			}
			cs := mustTransport(t, e, transport, "")
			ref := db.SessionRef{ConnectionID: 7, ExternalSessionID: id}
			meta := mcp.Meta{"ai.opencode/sessionID": id}
			calls := []struct {
				args                map[string]any
				meta                mcp.Meta
				connection, project int64
			}{
				{map[string]any{"callerSession": db.SessionRef{ConnectionID: 1, ExternalSessionID: id}}, nil, 1, t3project.ID}, {nil, meta, 7, other.ID},
			}
			owners := make([]int64, 2)
			var group sync.WaitGroup
			for i, tc := range calls {
				group.Go(func() {
					var ctx contextcap.ShowOut
					if msg := callMeta(t, cs, "context_show", tc.args, tc.meta, &ctx); msg != "" || ctx.Project == nil || ctx.Project.ID != tc.project || ctx.Session == nil || ctx.Session.ConnectionID != tc.connection {
						t.Errorf("context %d: %+v %s", i, ctx, msg)
						return
					}
					args := map[string]any{"title": fmt.Sprintf("owner %d", i), "prompt": "plan", "claim": true}
					for k, v := range tc.args {
						args[k] = v
					}
					var got client.TaskClaim
					if msg := callMeta(t, cs, "task_create", args, tc.meta, &got); msg != "" || got.Task.AgentRun == nil || got.Task.AgentRun.Session == nil ||
						got.Task.AgentRun.Session.ConnectionID != tc.connection || got.Task.ProjectID != tc.project {
						t.Errorf("create and claim %d: %+v %s", i, got, msg)
						return
					}
					owners[i] = got.Task.ID
				})
			}
			group.Wait()
			if t.Failed() {
				return
			}
			if owners[0] == owners[1] {
				t.Fatal("same external ID conflated owners")
			}
			var task client.Task
			args := map[string]any{"title": "mixed tree", "prompt": "report", "connectionId": 1, "needs": []int64{owners[1], owners[0]}, "initialNote": "initial"}
			if msg := callMeta(t, cs, "task_create", args, meta, &task); msg != "" {
				t.Fatal(msg)
			}
			if task.Connection() != 1 || task.ProjectID != other.ID || task.OriginSession == nil || *task.OriginSession != ref || len(task.Needs) != 2 || task.Readiness == nil || *task.Readiness != "blocked" {
				t.Fatalf("mixed task %+v", task)
			}
			var rows taskcap.ListOut
			mustCall(t, cs, "task_list", map[string]any{"originSession": ref}, &rows)
			if rows.Total != 2 || rows.Tasks[0].ID != task.ID || rows.Tasks[1].ID != owners[1] {
				t.Fatal(rows)
			}
			var page db.JournalPage
			mustCall(t, cs, "journal_list", map[string]any{"taskId": task.ID}, &page)
			if len(page.Entries) != 1 || page.Entries[0].SourceSession == nil || *page.Entries[0].SourceSession != ref {
				t.Fatal(page)
			}
			note := map[string]any{"taskId": task.ID, "requestId": "note", "text": "outcome"}
			for _, bad := range []mcp.Meta{{"ai.opencode/sessionID": false}, {"ai.opencode/sessionID": ""}} {
				if msg := callMeta(t, cs, "journal_add", note, bad, nil); msg == "" {
					t.Fatal("accepted malformed metadata")
				}
			}
			note["callerSession"] = db.SessionRef{ConnectionID: 1, ExternalSessionID: id}
			if msg := callMeta(t, cs, "journal_add", note, meta, nil); !strings.Contains(msg, "conflict") {
				t.Fatal("caller mismatch", msg)
			}
			delete(note, "callerSession")
			var entry db.JournalEntry
			if msg := callMeta(t, cs, "journal_add", note, meta, &entry); msg != "" || entry.SourceSession == nil || *entry.SourceSession != ref {
				t.Fatal(entry, msg)
			}
			mustCall(t, cs, "task_show", map[string]any{"id": task.ID}, &task)
			if task.AcceptanceID != nil || task.Readiness == nil || *task.Readiness != "blocked" {
				t.Fatal("report released dependent", task)
			}
			note["requestId"] = "anon"
			entry = db.JournalEntry{}
			mustCall(t, cs, "journal_add", note, &entry)
			if entry.SourceSession != nil {
				t.Fatal("shared connection leaked caller", entry)
			}
			h.offline.Store(true)
			var ctx contextcap.ShowOut
			mustCall(t, cs, "context_show", map[string]any{"callerSession": ref}, &ctx)
			if ctx.CallerTaskID == nil || *ctx.CallerTaskID != owners[1] || ctx.TreeID == nil || *ctx.TreeID != *task.TreeID {
				t.Fatal(ctx)
			}
			var d contextcap.ReadOut
			mustCall(t, cs, "context_read", map[string]any{"ref": fmt.Sprintf("#%d", owners[1])}, &d)
			if d.Task == nil || d.Task.ID != owners[1] || d.Task.AgentRun == nil || d.Session != nil {
				t.Fatal(d)
			}
			var anon contextcap.ShowOut
			mustCall(t, cs, "context_show", nil, &anon)
			if anon.Session != nil || anon.CallerTaskID != nil {
				t.Fatal(anon)
			}
			t3ref := fmt.Sprintf("1:%s", id)
			named := mustTransport(t, e, transport, t3ref)
			var me contextcap.ShowOut
			mustCall(t, named, "context_show", nil, &me)
			if transport == "stdio" {
				if me.Session != nil {
					t.Fatal("shared stdio MCP server used its environment caller", me)
				}
				return
			}
			if me.Session == nil || me.Session.ConnectionID != 1 || me.Session.ExternalSessionID != id || me.CallerTaskID == nil || *me.CallerTaskID != owners[0] {
				t.Fatal(me)
			}
			if msg := callMeta(t, named, "context_show", nil, meta, nil); !strings.Contains(msg, "conflicts") {
				t.Fatal("header and metadata disagree", msg)
			}
			if _, err := transportClient(t, e, "http", "not-a-session"); err == nil || !strings.Contains(err.Error(), "Bad Request") {
				t.Fatal("accepted malformed caller header", err)
			}
		})
	}
}

// A stdio server spawned by an agent names that agent from its harness's
// session variable (T3CODE_THREAD_ID) on the harness's connection on this
// machine; per-call metadata and explicit callers still win.
func TestStdioHarnessEnvCaller(t *testing.T) {
	e := harnessEnv(t, &callerHarness{})
	t3project := e.project("/w/env")
	id := e.session(t3project, "T3 env")
	cs, err := transportClient(t, e, "stdio", "", "T3CODE_THREAD_ID="+id)
	if err != nil {
		t.Fatal(err)
	}
	var ctx contextcap.ShowOut
	mustCall(t, cs, "context_show", nil, &ctx)
	if ctx.Session == nil || *ctx.Session != (db.SessionRef{ConnectionID: 1, ExternalSessionID: id}) || ctx.SessionSource != "T3CODE_THREAD_ID" || ctx.Project == nil || ctx.Project.ID != t3project.ID {
		t.Fatalf("harness env caller: %+v", ctx)
	}
	var entry db.JournalEntry
	var task client.Task
	mustCall(t, cs, "task_create", map[string]any{"title": "child", "prompt": "work"}, &task)
	mustCall(t, cs, "journal_add", map[string]any{"taskId": task.ID, "requestId": "env", "text": "x"}, &entry)
	if task.OriginSession == nil || task.OriginSession.ExternalSessionID != id || entry.SourceSession == nil || entry.SourceSession.ExternalSessionID != id {
		t.Fatal("harness env caller not recorded", task.OriginSession, entry.SourceSession)
	}
	ctx = contextcap.ShowOut{}
	if msg := callMeta(t, cs, "context_show", nil, mcp.Meta{"ai.opencode/sessionID": "oc"}, &ctx); msg != "" || ctx.Session == nil || ctx.Session.ConnectionID != 7 || ctx.SessionSource != agentctx.SourceRequest {
		t.Fatal("metadata must win over the environment", ctx, msg)
	}
	ctx = contextcap.ShowOut{}
	mustCall(t, cs, "context_show", map[string]any{"callerSession": db.SessionRef{ConnectionID: 7, ExternalSessionID: "explicit"}}, &ctx)
	if ctx.Session == nil || ctx.Session.ExternalSessionID != "explicit" || ctx.SessionSource != agentctx.SourceArgument {
		t.Fatal("explicit caller must win over the environment", ctx)
	}

	both, err := transportClient(t, e, "stdio", "", "T3CODE_THREAD_ID="+id, "OPENCODE_SESSION_ID=oc")
	if err != nil {
		t.Fatal(err)
	}
	ctx = contextcap.ShowOut{}
	mustCall(t, both, "context_show", nil, &ctx)
	if ctx.Session != nil || !strings.Contains(ctx.CallerWarning, "several harness session variables") {
		t.Fatal("ambiguous harness env must name no caller", ctx)
	}
}

func TestDestinationAndScheduleProvenance(t *testing.T) {
	e := harnessEnv(t, &callerHarness{})
	ctx := t.Context()
	p := e.project("/w/both")
	_, err := e.store.BindProject(ctx, db.ProjectBinding{ProjectID: p.ID, ConnectionID: 7, ExternalProjectID: "external", Workspace: "volume://remote/root"})
	if err != nil {
		t.Fatal(err)
	}
	defaultConnection := int64(1)
	if _, err := e.store.SetDefaultConnection(ctx, &defaultConnection); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &capability.API{Client: e.client})
	ref := db.SessionRef{ConnectionID: 7, ExternalSessionID: "remote-caller"}
	args := map[string]any{"project": fmt.Sprint(p.ID), "title": "nightly", "prompt": "test", "callerSession": ref}
	var backlog client.Task
	mustCall(t, cs, "task_create", args, &backlog)
	if backlog.ProjectID != p.ID || backlog.ConnectionID != nil || backlog.WorkspaceID != "" ||
		backlog.OriginSession == nil || *backlog.OriginSession != ref {
		t.Fatalf("backlog lost caller planning context: %+v", backlog)
	}
	args["connectionId"] = 7
	args["executionConfig"] = map[string]any{"model": "blocked"}
	if msg := call(t, cs, "task_create", args, nil); !strings.Contains(msg, "read-only subscription") {
		t.Fatal(msg)
	}
	args["executionConfig"] = map[string]any{"model": "remote-model", "options": []map[string]any{{"id": "cache", "value": true}}}
	args["cron"] = "0 2 * * *"
	args["tz"] = "UTC"
	args["notes"] = "template"
	if _, err := e.client.Workspaces(ctx, 7); err != nil {
		t.Fatal(err)
	}
	workspace := e.workspaceID(db.ProjectBinding{ConnectionID: 7, ExternalProjectID: "external", Workspace: "volume://remote/root"})
	args["workspaceId"] = workspace
	var sched db.Schedule
	mustCall(t, cs, "schedule_create", args, &sched)
	if sched.Connection() != 7 || sched.WorkspaceID != workspace || sched.OriginSession == nil || *sched.OriginSession != ref {
		t.Fatal(sched)
	}
	task, err := e.store.RunScheduleNow(ctx, sched.ID)
	if err != nil || task.Connection() != 7 || task.OriginSession == nil || *task.OriginSession != ref {
		t.Fatal(task, err)
	}
	if task.ExecutionConfig == nil || task.ExecutionConfig.Model != "remote-model" || len(task.ExecutionConfig.Options) != 1 || task.ExecutionConfig.Options[0].Value != execution.BoolValue(true) {
		t.Fatalf("schedule lost execution config: %+v", task.ExecutionConfig)
	}
	page, err := e.store.ReadJournal(ctx, db.JournalOwner{TaskID: &task.ID}, db.JournalQuery{})
	if err != nil || len(page.Entries) != 1 || page.Entries[0].SourceSession == nil || *page.Entries[0].SourceSession != ref {
		t.Fatal(page, err)
	}
	unbound, err := e.store.InsertProject(ctx, db.Project{Title: "Offline plan"})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	env := cli.OSEnv()
	env.Stdout = &out
	env.Stderr = &out
	env.Caller = agentctx.Caller{Session: &db.SessionRef{ConnectionID: 1, ExternalSessionID: "inherited"}}
	add := []string{"task", "add", "--url", e.url, "--project", fmt.Sprint(unbound.ID), "--title", "CLI", "--prompt", "Work", "--caller-connection", "7", "--caller-session", ref.ExternalSessionID, "--json"}
	for _, tc := range []struct {
		args       []string
		connection int64
	}{
		{add, 0}, // no harness: the caller's connection is not borrowed
		{append(add, "--connection", "1"), 1},
	} {
		out.Reset()
		code := cli.Run(ctx, tc.args, env)
		var created client.Task
		if code != 0 || json.Unmarshal(out.Bytes(), &created) != nil || created.ProjectID != unbound.ID ||
			created.Connection() != tc.connection || created.WorkspaceID != "" || created.OriginSession == nil || *created.OriginSession != ref {
			t.Fatal(code, out.String())
		}
	}
}

func TestAtomicScopedCreateClaim(t *testing.T) {
	e := harnessEnv(t, &callerHarness{})
	p, err := e.store.InsertProject(t.Context(), db.Project{Title: "Rollback", Bindings: []db.ProjectBinding{{ConnectionID: 7, ExternalProjectID: "external", Workspace: "volume://remote/root"}}})
	if err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &capability.API{Client: e.client})
	ref := db.SessionRef{ConnectionID: 7, ExternalSessionID: "opaque/id"}
	if msg := call(t, cs, "task_create", map[string]any{"project": fmt.Sprint(p.ID), "callerSession": ref, "claim": true, "needs": []int{9999}, "title": "invalid dependency", "prompt": "work"}, nil); msg == "" {
		t.Fatal("accepted invalid need")
	}
	var tasks taskcap.ListOut
	mustCall(t, cs, "task_list", nil, &tasks)
	if tasks.Total != 0 {
		t.Fatal("rolled back create and claim left tasks", tasks)
	}
	var claimed client.TaskClaim
	mustCall(t, cs, "task_create", map[string]any{"project": fmt.Sprint(p.ID), "callerSession": ref, "claim": true, "title": "mine", "prompt": "work", "initialNote": "my note"}, &claimed)
	if claimed.Task.AgentRun == nil || claimed.Task.AgentRun.Session == nil || *claimed.Task.AgentRun.Session != ref {
		t.Fatal(claimed)
	}
	var page db.JournalPage
	mustCall(t, cs, "journal_list", map[string]any{"taskId": claimed.Task.ID}, &page)
	if len(page.Entries) != 1 || page.Entries[0].SourceSession == nil || *page.Entries[0].SourceSession != ref {
		t.Fatal(page)
	}
	var cx contextcap.ShowOut
	mustCall(t, cs, "context_show", map[string]any{"callerSession": ref}, &cx)
	if cx.CallerTaskID == nil || *cx.CallerTaskID != claimed.Task.ID {
		t.Fatal(cx)
	}
}
