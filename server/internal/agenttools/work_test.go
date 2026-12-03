package agenttools_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// An agent finishes and reopens its own task: report_task completes it,
// attributed to the agent and its session, and releases the auto
// dependent; reopen_task needs no revision. It reads its own session's
// requests, whether its caller comes from its environment or the HTTP MCP
// header, and has no tool to answer or message a session (ADR 0020).
func TestWorkToolsFinishOwnTaskReadOwnSession(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	p := e.project("/w/work")
	workspace := e.workspaceID(p.Bindings[0])
	worker, err := e.client.CreateTask(ctx, client.CreateTask{ProjectID: p.ID, ConnectionID: dbtest.T3Connection, WorkspaceID: workspace, Title: "worker", Prompt: "z", Start: true})
	if err != nil || worker.ExternalSessionID == nil {
		t.Fatalf("worker: %+v %v", worker, err)
	}
	auto := db.StartAuto
	dependent, err := e.client.CreateTask(ctx, client.CreateTask{ProjectID: p.ID, ConnectionID: dbtest.T3Connection, WorkspaceID: workspace, Title: "dependent", Prompt: "y", Needs: []int64{worker.ID}, StartMode: &auto})
	if err != nil {
		t.Fatal(err)
	}
	self := e.t3(*worker.ExternalSessionID)
	header := fmt.Sprintf("%d:%s", self.ConnectionID, self.ExternalSessionID)

	envCaller := connect(t, &agenttools.Ops{Client: e.client.AsToolTransport(), Caller: agentctx.Caller{Session: self}})
	for name, cs := range map[string]*mcp.ClientSession{"env": envCaller, "header": mustTransport(t, e, "http", header)} {
		for _, tool := range []string{"respond_request", "send_message"} {
			if msg := call(t, cs, tool, map[string]any{"taskId": worker.ID}, nil); msg == "" {
				t.Fatalf("%s: removed tool %s ran", name, tool)
			}
		}
		var requests agenttools.RequestsOut
		mustCall(t, cs, "list_requests", map[string]any{"taskId": worker.ID}, &requests)
	}

	var reported struct {
		AcceptanceID *int64 `json:"acceptanceId"`
	}
	mustCall(t, envCaller, "report_task", map[string]any{"taskId": worker.ID, "state": "done", "summary": "Verified by the worker.", "requestId": "own-report"}, &reported)
	if reported.AcceptanceID == nil {
		t.Fatalf("report_task %+v", reported)
	}
	acceptances, err := e.store.Acceptances(ctx, worker.ID)
	if err != nil || len(acceptances) != 1 {
		t.Fatalf("acceptances %+v %v", acceptances, err)
	}
	if stamp := acceptances[0].Attribution; stamp.Actor.Kind != "agent" || stamp.Cause == nil || stamp.Cause.Session == nil || *stamp.Cause.Session != *self {
		t.Fatalf("acceptance attribution %+v", stamp)
	}
	if err := e.runner.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := e.client.Task(ctx, dependent.ID)
	if err != nil || got.LaunchAttempt != 1 {
		t.Fatalf("report did not release the auto dependent: %+v %v", got.Task, err)
	}
	var reopened db.AcceptanceResult
	mustCall(t, envCaller, "reopen_task", map[string]any{"taskId": worker.ID, "requestId": "own-reopen"}, &reopened)
	if reopened.AcceptanceID != nil {
		t.Fatalf("reopen_task %+v", reopened)
	}
	if got, err := e.client.Task(ctx, worker.ID); err != nil || got.AcceptanceID != nil {
		t.Fatalf("reopened task %+v %v", got.Task, err)
	}
}

func TestSessionSurfaceTools(t *testing.T) {
	past := db.SessionRef{ConnectionID: 9, ExternalSessionID: "old"}
	current := db.SessionRef{ConnectionID: 9, ExternalSessionID: "current"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/tasks/7":
			_ = json.NewEncoder(w).Encode(client.TaskDetail{Sessions: []client.TaskSession{
				{Attempt: 2, Session: current, Current: true, State: "running"},
				{Attempt: 1, Session: past, State: "failed"},
			}})
		case "GET /api/tasks/7/activity":
			if r.URL.Query().Get("limit") != "2" || r.URL.Query().Get("attempt") != "0" {
				t.Errorf("activity query %s", r.URL)
			}
			_ = json.NewEncoder(w).Encode(client.SessionActivity{Activity: execution.Activity{
				Items: []execution.ActivityItem{{ID: "last", Title: "Working", Kind: "event", Status: "running"}},
			}})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	cs := connect(t, &agenttools.Ops{Client: client.New(srv.URL)})
	var task client.TaskDetail
	mustCall(t, cs, "get_task", map[string]any{"id": 7}, &task)
	if len(task.Sessions) != 2 || task.Sessions[0].Session != current || !task.Sessions[0].Current ||
		task.Sessions[1].Session != past || task.Sessions[1].Attempt != 1 || task.Sessions[1].Current {
		t.Fatalf("unexpected task history %+v", task.Sessions)
	}
	var out client.SessionActivity
	mustCall(t, cs, "get_session_activity", map[string]any{"taskId": 7, "attempt": 0, "limit": 2}, &out)
	if len(out.Activity.Items) != 1 || out.Activity.Items[0].ID != "last" {
		t.Fatalf("unexpected activity %+v", out)
	}
}

// queued_messages only lists: agents read a session's queue, including
// their own, and never change it (ADR 0020).
func TestQueuedMessagesTool(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.EscapedPath() {
		case "GET /api/tasks/7/queue":
			_ = json.NewEncoder(w).Encode(client.SessionQueue{Messages: []execution.QueuedMessage{
				{ID: "queue/1", Text: "preview", Delivery: execution.DeliveryQueue},
			}})
		case "GET /api/tasks/8/queue":
			_ = json.NewEncoder(w).Encode(client.SessionQueue{Messages: []execution.QueuedMessage{}})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	cs := connect(t, &agenttools.Ops{Client: client.New(srv.URL)})
	if msg := call(t, cs, "queued_messages", map[string]any{"taskId": 7, "action": "cancel", "id": "queue/1"}, nil); msg == "" {
		t.Fatal("queued_messages accepted a write action")
	}
	var list client.SessionQueue
	mustCall(t, cs, "queued_messages", map[string]any{"taskId": 7}, &list)
	if len(list.Messages) != 1 || list.Messages[0].ID != "queue/1" || list.Messages[0].Text != "preview" {
		t.Fatalf("queue %+v", list)
	}
	var empty client.SessionQueue
	mustCall(t, cs, "queued_messages", map[string]any{"taskId": 8}, &empty)
	if empty.Messages == nil || len(empty.Messages) != 0 {
		t.Fatalf("empty queue %+v", empty)
	}
}
