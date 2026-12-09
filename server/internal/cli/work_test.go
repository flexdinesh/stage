package cli_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/t3"
)

// An agent finishes its own task with task done and reopens it with task
// reopen (no revision); task preview and task complete point to task done.
func TestTaskDoneAndReopenOwnTask(t *testing.T) {
	h := newHarness(t)
	p := h.project("/w/cli-work")
	workspace := h.workspaceID(p)
	c := client.New(h.url)
	worker, err := c.CreateTask(t.Context(), client.CreateTask{ProjectID: p.ID, ConnectionID: dbtest.T3Connection, WorkspaceID: workspace, Title: "worker", Prompt: "y", Start: true})
	if err != nil || worker.ExternalSessionID == nil {
		t.Fatalf("worker %+v %v", worker, err)
	}
	h.caller = agentctx.Caller{Session: &db.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: *worker.ExternalSessionID}}
	id := fmt.Sprint(worker.ID)
	for _, v := range []string{"preview", "done"} {
		if code, _, stderr := h.run("", "task", v, id); code != 2 || !strings.Contains(stderr, "task complete ID --summary") {
			t.Fatalf("task %s: %d %s", v, code, stderr)
		}
	}
	code, stdout, stderr := h.run("", "task", "complete", id, "--summary", "Shipped.", "--json")
	if code != 0 || !strings.Contains(stdout, `"acceptanceId"`) || strings.Contains(stdout, `"acceptanceId":null`) {
		t.Fatalf("done own task: %d %s %s", code, stdout, stderr)
	}
	code, stdout, stderr = h.run("", "task", "reopen", id, "--json")
	if res := decode[db.AcceptanceResult](t, stdout); code != 0 || res.AcceptanceID != nil || res.Revision != 2 {
		t.Fatalf("reopen own task: %d %s %s", code, stdout, stderr)
	}
	if code, _, stderr = h.run("", "task", "reopen", id, "--revision", "1"); code != 1 || !strings.Contains(stderr, "Acceptance changed") {
		t.Fatalf("stale reopen: %d %s", code, stderr)
	}
}

// Agents read sessions; task respond and task send point to the app
// (ADR 0021).
func TestTaskSessionSurfaceCommands(t *testing.T) {
	h := newHarness(t)
	p := h.project("/w/cli-delivery")
	c := client.New(h.url)
	a, err := c.CreateTask(t.Context(), client.CreateTask{ProjectID: p.ID, ConnectionID: dbtest.T3Connection, WorkspaceID: h.workspaceID(p), Title: "Delivery", Prompt: "x", Start: true})
	if err != nil {
		t.Fatal(err)
	}
	id := fmt.Sprint(a.ID)
	for _, args := range [][]string{{"send", id, "--text", "hello"}, {"respond", id, "q1", "--option", "allow"}} {
		if code, _, stderr := h.run("", append([]string{"task"}, args...)...); code != 2 || !strings.Contains(stderr, "the user answers and messages sessions") {
			t.Fatalf("task %s: %d %s", args[0], code, stderr)
		}
	}
	if len(h.fake.Sent) != 0 {
		t.Fatalf("removed commands reached the harness: %+v", h.fake.Sent)
	}
	if a.Session == nil {
		t.Fatal("started task has no session")
	}
	code, stdout, stderr := h.run("", "task", "show", id)
	wantSession := fmt.Sprintf("attempt 1  running  %s (current)", a.Session.ExternalSessionID)
	if code != 0 || !strings.Contains(stdout, wantSession) {
		t.Fatalf("task show missing %q: %d %s %s", wantSession, code, stdout, stderr)
	}

	now := time.Date(2026, 11, 29, 4, 30, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/tasks/1/activity" || r.URL.Query().Get("limit") != "5" || r.URL.Query().Get("attempt") != "0" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		_ = json.NewEncoder(w).Encode(client.SessionActivity{Activity: execution.Activity{
			Items: []execution.ActivityItem{{ID: "one", At: now, Kind: "command", Title: "Run tests", Preview: "go test"}},
			Plan:  []execution.PlanStep{{Text: "Check result", Status: "done"}},
			Files: []execution.FileChange{
				{Path: "work.go", Additions: 2, Deletions: 1, Status: "modified"},
				{Path: "path-only.go", CountsUnknown: true},
			},
		}})
	}))
	defer srv.Close()
	h.url = srv.URL
	code, stdout, stderr = h.run("", "task", "activity", "1", "--attempt", "0", "--limit", "5")
	for _, want := range []string{now.Format(time.RFC3339), "command", "Run tests", "go test", "Check result", "work.go", "+2 -1"} {
		if code != 0 || !strings.Contains(stdout, want) {
			t.Fatalf("activity missing %q: %d %s %s", want, code, stdout, stderr)
		}
	}
	if !strings.Contains(stdout, "  path-only.go\n") {
		t.Fatalf("activity should list the path alone: %s", stdout)
	}
	code, stdout, stderr = h.run("", "task", "activity", "1", "--attempt", "0", "--limit", "5", "--json")
	out := decode[client.SessionActivity](t, stdout)
	if code != 0 || len(out.Activity.Items) != 1 || out.Activity.Items[0].ID != "one" {
		t.Fatalf("activity JSON: %d %s %s", code, stdout, stderr)
	}
}

// task queue lists the native queue, the caller's own included; it has no
// write flags (ADR 0021).
func TestTaskQueueCommand(t *testing.T) {
	h := newHarness(t)
	c := client.New(h.url)
	p := h.project("/w/cli-queue")
	task, err := c.CreateTask(t.Context(), client.CreateTask{ProjectID: p.ID, ConnectionID: dbtest.T3Connection, WorkspaceID: h.workspaceID(p), Title: "Queue", Prompt: "x", Start: true})
	if err != nil || task.Session == nil {
		t.Fatal(task, err)
	}
	id := fmt.Sprint(task.ID)
	if code, stdout, stderr := h.run("", "task", "queue", id); code != 0 || !strings.Contains(stdout, "No queued messages") {
		t.Fatalf("empty: %d %s %s", code, stdout, stderr)
	}
	for _, message := range []string{"Keep going", "Check the output"} {
		if err := h.fake.SendMessage(t.Context(), task.Session.ExternalSessionID, message, t3.SendQueue, ""); err != nil {
			t.Fatal(err)
		}
	}
	h.caller = agentctx.Caller{Session: task.Session}
	if code, stdout, stderr := h.run("", "task", "queue", id); code != 0 || !strings.Contains(stdout, "Keep going") {
		t.Fatalf("list own: %d %s %s", code, stdout, stderr)
	}
	code, stdout, stderr := h.run("", "task", "queue", id, "--json")
	if code != 0 {
		t.Fatalf("list JSON: %d %s %s", code, stdout, stderr)
	}
	out := decode[client.SessionQueue](t, stdout)
	if len(out.Messages) != 2 || out.Messages[0].Text != "Keep going" || out.Messages[1].Text != "Check the output" {
		t.Fatalf("queue: %+v", out.Messages)
	}
	for _, flag := range []string{"--cancel", "--steer", "--edit", "--move"} {
		if code, _, stderr := h.run("", "task", "queue", id, flag, out.Messages[0].ID); code != 2 {
			t.Fatalf("queue %s: %d %s", flag, code, stderr)
		}
	}
	if got, err := h.fake.ListQueued(t.Context(), task.Session.ExternalSessionID); err != nil || len(got) != 2 {
		t.Fatalf("queue changed: %+v %v", got, err)
	}
}
