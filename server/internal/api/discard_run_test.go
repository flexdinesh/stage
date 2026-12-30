package api_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
)

// TestDiscardRunStopsAndHolds: discarding a running task's run stops its
// session first (a failed stop changes nothing), refuses the task's own
// session, moves it to backlog without a current session, replays, and a
// later Start runs attempt 2.
func TestDiscardRunStopsAndHolds(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/discard")
	a := e.task(p.ID, "running", map[string]any{"start": true})
	if a.State != "running" || a.ExternalSessionID == nil {
		t.Fatalf("not running: %+v", a)
	}
	path := fmt.Sprintf("/api/tasks/%d/discard-run", a.ID)
	body := map[string]any{"attempt": 1, "stop": true}

	e.t3.failInterrupt.Store(true)
	if code := e.do("POST", path, body, nil); code < 400 {
		t.Fatalf("failed stop: status %d", code)
	}
	if got := e.getTask(a.ID); got.State != "running" || got.ExternalSessionID == nil {
		t.Fatalf("a failed stop changed the task: %+v", got)
	}
	e.t3.failInterrupt.Store(false)

	self := map[string]string{agentctx.CallerHeader: fmt.Sprintf("%d:%s", dbtest.T3Connection, *a.ExternalSessionID)}
	if rec := raw(t, e.h, "POST", path, self, body, nil); rec.Code != 403 || !strings.Contains(rec.Body.String(), "self_action_forbidden") {
		t.Fatalf("own session discard: %d %s", rec.Code, rec.Body.String())
	}

	var out struct {
		Task struct {
			task
			RunDiscardedAt *string `json:"runDiscardedAt"`
		} `json:"task"`
		Replayed bool `json:"replayed"`
	}
	e.must("POST", path, body, 200, &out)
	got := out.Task
	if out.Replayed || got.State != "backlog" || got.ExternalSessionID != nil || got.RunDiscardedAt == nil || got.LaunchAttempt != 1 {
		t.Fatalf("discard: %+v replayed %v", got, out.Replayed)
	}
	if len(e.fake.Interrupted) != 1 || e.fake.Interrupted[0] != *a.ExternalSessionID {
		t.Fatalf("session not stopped: %v", e.fake.Interrupted)
	}
	e.must("POST", path, body, 200, &out)
	if !out.Replayed {
		t.Fatal("repeat did not replay")
	}

	var started task
	e.must("POST", fmt.Sprintf("/api/tasks/%d/start", a.ID), nil, 200, &started)
	if started.LaunchAttempt != 2 || started.State == "backlog" {
		t.Fatalf("start after discard: %+v", started)
	}
}
