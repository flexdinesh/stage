package agenttools_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/agenttools"
	taskcap "github.com/flexdinesh/stage/server/internal/capabilities/task"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// An agent finishes and reopens its own task: report_task completes it,
// attributed to the agent and its session, and releases the
// dependent; reopen_task needs no revision. It reads its own session's
// requests, whether its caller comes from its environment or the HTTP MCP
// header; it has no tool to answer or message one (ADR 0021, see
// TestToolList).
func TestWorkToolsFinishOwnTaskReadOwnSession(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	p := e.project("/w/work")
	workspace := e.workspaceID(p.Bindings[0])
	worker, err := e.client.CreateTask(ctx, client.CreateTask{ProjectID: p.ID, ConnectionID: dbtest.T3Connection, WorkspaceID: workspace, Title: "worker", Prompt: "z", Start: true})
	if err != nil || worker.ExternalSessionID == nil {
		t.Fatalf("worker: %+v %v", worker, err)
	}
	dependent, err := e.client.CreateTask(ctx, client.CreateTask{ProjectID: p.ID, ConnectionID: dbtest.T3Connection, WorkspaceID: workspace, Title: "dependent", Prompt: "y", Needs: []int64{worker.ID}})
	if err != nil {
		t.Fatal(err)
	}
	self := e.t3(*worker.ExternalSessionID)
	header := fmt.Sprintf("%d:%s", self.ConnectionID, self.ExternalSessionID)

	envCaller := connect(t, &agenttools.Ops{Client: e.client.AsToolTransport(), Caller: agentctx.Caller{Session: self}})
	for _, cs := range map[string]*mcp.ClientSession{"env": envCaller, "header": mustTransport(t, e, "http", header)} {
		var requests agenttools.RequestsOut
		mustCall(t, cs, "list_requests", map[string]any{"taskId": worker.ID}, &requests)
	}

	var reported struct {
		AcceptanceID *int64 `json:"acceptanceId"`
	}
	mustCall(t, envCaller, "report_task", map[string]any{"taskId": worker.ID, "state": "completed", "summary": "Verified by the worker.", "requestId": "own-report"}, &reported)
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
	mustCall(t, cs, "task_show", map[string]any{"id": 7}, &task)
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
// their own, and never change it (ADR 0021).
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

// An agent asks the user through report_task needs_input, reads it back
// with list_requests, and wait_task returns on a user message (messageAfter) and
// on the answer (question) with them (ADR 0016 "Agent questions").
func TestAskTools(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	p := e.project("/w/ask-tools")
	task, err := e.client.CreateTask(ctx, client.CreateTask{ProjectID: p.ID, Title: "ask"})
	if err != nil {
		t.Fatal(err)
	}
	self := &db.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: "asking-agent"}
	cs := connect(t, &agenttools.Ops{Client: e.client.AsToolTransport(), Caller: agentctx.Caller{Session: self}, PollEvery: 10 * time.Millisecond})
	mustCall(t, cs, "claim_task", map[string]any{"taskId": task.ID}, nil)
	var asked client.TaskReport
	mustCall(t, cs, "report_task", map[string]any{"taskId": task.ID, "state": "needs_input", "question": "Ship today?", "options": []string{"yes", "no"}, "requestId": "ask"}, &asked)
	if asked.Question == nil || asked.Task.State != db.StateNeedsInput {
		t.Fatalf("report_task needs_input %+v", asked)
	}
	rid := fmt.Sprintf("q%d", asked.Question.ID)
	var listed struct {
		Requests []execution.Request `json:"requests"`
	}
	mustCall(t, cs, "list_requests", map[string]any{"taskId": task.ID}, &listed)
	if len(listed.Requests) != 1 || listed.Requests[0].ID != rid || listed.Requests[0].Questions[0].Prompt != "Ship today?" {
		t.Fatalf("list_requests %+v", listed)
	}

	note, err := e.client.AppendNote(ctx, db.JournalOwner{TaskID: &task.ID}, db.AppendNoteInput{Text: "Check the changelog first.", RequestID: "msg"})
	if err != nil {
		t.Fatal(err)
	}
	var waited capability.WaitOut
	mustCall(t, cs, "wait_task", map[string]any{"id": task.ID, "messageAfter": 0, "timeoutSeconds": 5}, &waited)
	if !waited.Reached || len(waited.Messages) != 1 || waited.Messages[0].ID != note.ID {
		t.Fatalf("wait_task messageAfter %+v", waited)
	}
	waited = capability.WaitOut{}
	mustCall(t, cs, "wait_task", map[string]any{"id": task.ID, "messageAfter": note.ID, "timeoutSeconds": 1}, &waited)
	if !waited.TimedOut || len(waited.Messages) != 0 {
		t.Fatalf("wait_task after the last message %+v", waited)
	}
	// The user answers in the app (a human route); the store records it here.
	if _, err := e.store.AnswerQuestion(ctx, task.ID, asked.Question.ID, "yes", nil); err != nil {
		t.Fatal(err)
	}
	waited = capability.WaitOut{}
	mustCall(t, cs, "wait_task", map[string]any{"id": task.ID, "question": asked.Question.ID, "timeoutSeconds": 5}, &waited)
	if !waited.Reached || waited.Question == nil || waited.Question.Answer == nil || *waited.Question.Answer != "yes" || waited.Task.State != db.StateRunning {
		t.Fatalf("wait_task question %+v", waited)
	}
	var detail client.TaskDetail
	mustCall(t, cs, "task_show", map[string]any{"id": task.ID}, &detail)
	if detail.AgentInbox == nil || len(detail.AgentInbox.Questions) != 1 || len(detail.AgentInbox.Messages) != 1 {
		t.Fatalf("task_show agentInbox %+v", detail.AgentInbox)
	}
}

// task_show with brief returns the pickup brief; task_list rows and
// task_show carry an agent-run task's latest note.
func TestPickupBriefAndLastNoteTools(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	p := e.project("/w/pickup-tools")
	task, err := e.client.CreateTask(ctx, client.CreateTask{ProjectID: p.ID, Title: "pickup", Prompt: "Port the parser."})
	if err != nil {
		t.Fatal(err)
	}
	self := &db.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: "pickup-agent"}
	cs := connect(t, &agenttools.Ops{Client: e.client.AsToolTransport(), Caller: agentctx.Caller{Session: self}})
	var plain client.TaskDetail
	mustCall(t, cs, "task_show", map[string]any{"id": task.ID}, &plain)
	if plain.Brief != "" {
		t.Fatalf("task_show without brief carries one: %q", plain.Brief)
	}
	var briefed client.TaskDetail
	mustCall(t, cs, "task_show", map[string]any{"id": task.ID, "brief": true}, &briefed)
	if !strings.Contains(briefed.Brief, "Port the parser.") || !strings.Contains(briefed.Brief, fmt.Sprintf(`<stage-pickup task="%d">`, task.ID)) {
		t.Fatalf("task_show brief %q", briefed.Brief)
	}
	mustCall(t, cs, "claim_task", map[string]any{"taskId": task.ID}, nil)
	mustCall(t, cs, "journal_add", map[string]any{"taskId": task.ID, "text": "Parser ported, tests next", "requestId": "n1"}, nil)
	var rows taskcap.ListOut
	mustCall(t, cs, "task_list", map[string]any{"project": fmt.Sprint(p.ID)}, &rows)
	if len(rows.Tasks) != 1 || rows.Tasks[0].LastNote == nil || *rows.Tasks[0].LastNote != "Parser ported, tests next" {
		t.Fatalf("task_list lastNote %+v", rows.Tasks)
	}
	var detail client.TaskDetail
	mustCall(t, cs, "task_show", map[string]any{"id": task.ID}, &detail)
	if detail.AgentRun == nil || detail.AgentRun.LastNote == nil || detail.AgentRun.LastNote.Preview != "Parser ported, tests next" {
		t.Fatalf("task_show lastNote %+v", detail.AgentRun)
	}
}
