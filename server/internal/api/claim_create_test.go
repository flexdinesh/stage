package api_test

import (
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
)

// A session tracks its own work by creating and claiming a task; work after
// it needs that task. The claim stands in for removed session adoption.
func TestCreateAndClaimTask(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/claim-create")
	s := runningSession(t, e, p.T3ProjectID, "Planner")
	for _, extra := range []map[string]any{{"start": true}, {"startLocal": "2030-01-01T09:00", "startTz": "UTC"}} {
		e.createClaimed(s, e.taskBody(p.ID, "Mine", extra), 400)
	}
	if all, err := e.store.ListTasks(t.Context(), db.TaskFilter{}); err != nil || len(all) != 0 {
		t.Fatalf("refused claims created tasks: %+v %v", all, err)
	}
	got := e.createClaimed(s, e.taskBody(p.ID, "Mine", map[string]any{"initialNote": "context"}), 201)
	if !got.Created || got.Task.State != "running" || got.Task.ExternalSessionID != nil || !strings.Contains(got.Brief, "reply OK") {
		t.Fatalf("create and claim %+v", got)
	}
	if page := e.journal(taskPath(got.Task.ID, "/journal")); len(page.Entries) != 1 || page.Entries[0].Text != "context" {
		t.Fatalf("initial note %+v", page)
	}
	if len(e.fake.Sent) != 0 {
		t.Fatal("create and claim sent a message")
	}
	// The session's context names the task it claimed.
	var ctx struct {
		Task *agentTask `json:"task"`
	}
	e.must("GET", "/api/connections/1/sessions/"+s+"/context", nil, 200, &ctx)
	if ctx.Task == nil || ctx.Task.ID != got.Task.ID {
		t.Fatalf("context of a claiming session %+v", ctx)
	}
	// Work after it needs the claimed task; needsSession is gone.
	if msg := e.refused("POST", "/api/tasks", e.taskBody(p.ID, "After", map[string]any{"needsSession": e.t3Session(s)}), 400); !strings.Contains(msg, "needsSession was removed") {
		t.Fatalf("needsSession: %q", msg)
	}
	after := e.task(p.ID, "After", map[string]any{"needs": []int64{got.Task.ID}, "startMode": "auto"})
	if after.Readiness == nil || *after.Readiness != "blocked" {
		t.Fatalf("dependent of a claimed task %+v", after)
	}
}
