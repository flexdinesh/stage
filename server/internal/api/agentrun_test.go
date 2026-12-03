package api_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
)

type claimOut struct {
	Task    task   `json:"task"`
	Brief   string `json:"brief"`
	Created bool   `json:"created"`
}

type reportOut struct {
	Task         task   `json:"task"`
	AcceptanceID *int64 `json:"acceptanceId"`
	Replayed     bool   `json:"replayed"`
}

// An agent claims a task over HTTP and gets the brief a launch would send;
// it reports the task done (its own claim) and the report completes it.
// Stage launched nothing.
func TestAgentClaimBriefAndReport(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/claim")
	tk := e.task(p.ID, "Claimed work", map[string]any{"prompt": "Build the importer."})
	caller := map[string]string{agentctx.CallerHeader: "1:agent-desktop"}
	var claim claimOut
	if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/claim", tk.ID), caller, nil, &claim); rec.Code != 201 {
		t.Fatalf("claim: %d %s", rec.Code, rec.Body)
	}
	if !claim.Created || claim.Task.State != "running" || claim.Task.LaunchAttempt != 0 || claim.Task.ExternalSessionID != nil {
		t.Fatalf("claimed task %+v", claim.Task)
	}
	if run := claim.Task.AgentRun; run == nil || !run.Active || run.Session == nil || run.Session.ExternalSessionID != "agent-desktop" {
		t.Fatalf("agentRun %+v", run)
	}
	for _, want := range []string{"Build the importer.", "<stage-agent-run task=", fmt.Sprintf("task done %d --summary", tk.ID)} {
		if !strings.Contains(claim.Brief, want) {
			t.Fatalf("brief lacks %q:\n%s", want, claim.Brief)
		}
	}
	if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/claim", tk.ID), caller, nil, &claim); rec.Code != 200 || claim.Created {
		t.Fatalf("second claim: %d %s", rec.Code, rec.Body)
	}

	var out reportOut
	body := map[string]any{"state": "done", "summary": "Importer built.", "prUrl": "https://example.com/pr/7", "requestId": "r1"}
	if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/report", tk.ID), caller, body, &out); rec.Code != 200 || out.AcceptanceID == nil {
		t.Fatalf("report: %d %s", rec.Code, rec.Body)
	}
	if out.Task.State != "done" || out.Task.AcceptanceID == nil || out.Task.ExternalSessionID != nil {
		t.Fatalf("reported task %+v", out.Task)
	}
	if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/report", tk.ID), caller, map[string]any{"state": "done", "requestId": "r2"}, nil); rec.Code != 400 {
		t.Fatalf("report without summary: %d %s", rec.Code, rec.Body)
	}
}

// A Stage-launched task whose work continued elsewhere: a report takes its
// session over, completes it, and later observations of that session no
// longer move it.
func TestReportTakesLaunchedSessionOver(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/takeover")
	tk := e.task(p.ID, "Launched", map[string]any{"start": true})
	session := *tk.ExternalSessionID
	path := "/api/connections/1/observations"
	at := time.Now().UTC().Add(time.Minute)
	e.must("POST", path, pushBody(pushed(1, session, p.T3ProjectID, "needs_input", at)), 200, nil)
	if got := e.getTask(tk.ID); got.State != "needs_input" {
		t.Fatalf("state %s", got.State)
	}
	var out reportOut
	e.must("POST", fmt.Sprintf("/api/tasks/%d/report", tk.ID), map[string]any{"state": "done", "summary": "Finished in Desktop.", "requestId": "fin"}, 200, &out)
	if out.Task.State != "done" || out.Task.AcceptanceID == nil || out.Task.AgentRun == nil || !out.Task.AgentRun.TookOver {
		t.Fatalf("finished elsewhere %+v", out.Task)
	}
	e.must("POST", path, pushBody(pushed(1, session, p.T3ProjectID, "running", at.Add(time.Second))), 200, nil)
	if got := e.getTask(tk.ID); got.State != "done" {
		t.Fatalf("stale session moved a taken-over task to %s", got.State)
	}
}

// The session Stage launched reports its own task: no takeover. Samples of
// the turn it reported in change nothing (no flicker, no inferred
// completion of a report left for review); a follow-up turn moves the task
// and may infer completion as usual. A late self-report then adds a note
// and no second acceptance.
func TestSelfReportKeepsSessionFollowed(t *testing.T) {
	e := newEnv(t)
	e.autoComplete(1, true)
	p := e.project("/w/self-report")
	tk := e.task(p.ID, "Launched", map[string]any{"start": true})
	session := *tk.ExternalSessionID
	path := "/api/connections/1/observations"
	at := time.Now().UTC().Add(time.Minute)
	sample := func(state, execution string, step int, closed bool) map[string]any {
		o := pushed(1, session, p.T3ProjectID, state, at.Add(time.Duration(step)*time.Second))
		o["executionId"] = execution
		if closed {
			o["closed"] = map[string]any{"signal": "settled"}
		}
		return o
	}
	state := func(want string, accepted int) {
		t.Helper()
		if got := e.getTask(tk.ID); got.State != want || len(e.acceptances(tk.ID)) != accepted || got.AgentRun != nil {
			t.Fatalf("task %s (want %s), acceptances %d (want %d), agentRun %+v", got.State, want, len(e.acceptances(tk.ID)), accepted, got.AgentRun)
		}
	}
	e.must("POST", path, pushBody(sample("running", "turn-1", 0, false)), 200, nil)
	caller := map[string]string{agentctx.CallerHeader: "1:" + session}
	report := func(body map[string]any, code int, out *reportOut) {
		t.Helper()
		if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/report", tk.ID), caller, body, out); rec.Code != code {
			t.Fatalf("report: %d %s", rec.Code, rec.Body)
		}
	}
	var out reportOut
	report(map[string]any{"state": "done", "summary": "Ready for review.", "complete": false, "requestId": "self-1"}, 200, &out)
	if out.Task.State != "done" || out.Task.AcceptanceID != nil || out.Task.AgentRun != nil {
		t.Fatalf("self-report %+v", out.Task)
	}
	e.must("POST", path, pushBody(sample("running", "turn-1", 1, false)), 200, nil)
	state("done", 0)
	e.must("POST", path, pushBody(sample("done", "turn-1", 2, true)), 200, nil)
	state("done", 0)

	e.must("POST", path, pushBody(sample("running", "turn-2", 3, false)), 200, nil)
	state("running", 0)
	e.must("POST", path, pushBody(sample("done", "turn-2", 4, true)), 200, nil)
	state("done", 1)

	report(map[string]any{"state": "done", "summary": "Follow-up shipped.", "requestId": "self-2"}, 200, &out)
	if out.AcceptanceID != nil || out.Task.AcceptanceID == nil {
		t.Fatalf("late self-report %+v", out)
	}
	state("done", 1)
	report(map[string]any{"state": "failed", "reason": "late", "requestId": "self-3"}, 409, &reportOut{})
}

// A tree run by agent reads with runBy and its brief; claim_task refuses a
// backlog member of a tree run by Stage; Stage launches no member of a tree
// run by agent until it is switched back (ADR 0023). The tree claim routes
// are gone.
func TestTreeRunByAgentBrief(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/tree-run-by")
	a := e.task(p.ID, "Root", map[string]any{"prompt": "Lay the foundation."})
	b := e.task(p.ID, "Next", map[string]any{"needs": []int64{a.ID}})
	tree := *e.getTask(b.ID).TreeID
	var refused map[string]any
	e.must("POST", fmt.Sprintf("/api/tasks/%d/claim", a.ID), nil, 409, &refused)
	if refused["code"] != "tree_run_by_stage" {
		t.Fatalf("claim in a tree run by Stage: %v", refused)
	}
	e.must("POST", fmt.Sprintf("/api/trees/%d/claim", tree), nil, 404, nil)
	e.must("POST", fmt.Sprintf("/api/trees/%d/release", tree), nil, 404, nil)
	var switched map[string]json.RawMessage
	e.must("PATCH", treePath(tree), map[string]any{"runBy": "agent"}, 200, &switched)
	if string(switched["runBy"]) != `"agent"` {
		t.Fatalf("runBy %s", switched["runBy"])
	}
	if _, ok := switched["agentRun"]; ok {
		t.Fatal("tree JSON still carries agentRun")
	}
	var plain map[string]json.RawMessage
	e.must("GET", fmt.Sprintf("/api/trees/%d", tree), nil, 200, &plain)
	if _, ok := plain["brief"]; ok {
		t.Fatal("plain tree read carries a brief")
	}
	e.must("GET", fmt.Sprintf("/api/trees/%d?brief=1", tree), nil, 200, &plain)
	var brief string
	if err := json.Unmarshal(plain["brief"], &brief); err != nil || !strings.Contains(brief, "Level 0") || !strings.Contains(brief, "Lay the foundation.") || !strings.Contains(brief, "Run by agent") {
		t.Fatalf("tree brief %q %v", brief, err)
	}
	e.must("GET", fmt.Sprintf("/api/trees/%d?brief=maybe", tree), nil, 400, nil)

	var claim claimOut
	e.must("POST", fmt.Sprintf("/api/tasks/%d/claim", a.ID), nil, 201, &claim)
	e.must("POST", fmt.Sprintf("/api/tasks/%d/report", a.ID), map[string]any{"state": "done", "summary": "Foundation laid.", "requestId": "a"}, 200, nil)
	if err := e.runner.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := e.getTask(b.ID); got.LaunchAttempt != 0 || got.Readiness == nil || *got.Readiness != "ready" {
		t.Fatalf("tree run by agent launched or did not ready its member: %+v", got)
	}
	e.must("PATCH", treePath(tree), map[string]any{"runBy": "stage"}, 200, nil)
	if err := e.runner.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := e.getTask(b.ID); got.LaunchAttempt != 1 {
		t.Fatalf("run by Stage did not resume automatic starts: %+v", got)
	}
}
