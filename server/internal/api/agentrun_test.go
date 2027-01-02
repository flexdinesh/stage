package api_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db"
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
	for _, want := range []string{
		"Build the importer.", "<stage-agent-run task=", contract.QuestionGuidance,
		fmt.Sprintf("task ask %d --question", tk.ID), fmt.Sprintf("task complete %d --summary", tk.ID),
	} {
		if !strings.Contains(claim.Brief, want) {
			t.Fatalf("brief lacks %q:\n%s", want, claim.Brief)
		}
	}
	if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/claim", tk.ID), caller, nil, &claim); rec.Code != 200 || claim.Created {
		t.Fatalf("second claim: %d %s", rec.Code, rec.Body)
	}

	var out reportOut
	body := map[string]any{"state": "completed", "summary": "Importer built.", "prUrl": "https://example.com/pr/7", "requestId": "r1"}
	if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/report", tk.ID), caller, body, &out); rec.Code != 200 || out.AcceptanceID == nil {
		t.Fatalf("report: %d %s", rec.Code, rec.Body)
	}
	if out.Task.State != "done" || out.Task.AcceptanceID == nil || out.Task.ExternalSessionID != nil {
		t.Fatalf("reported task %+v", out.Task)
	}
	if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/report", tk.ID), caller, map[string]any{"state": "completed", "requestId": "r2"}, nil); rec.Code != 400 {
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
	e.must("POST", fmt.Sprintf("/api/tasks/%d/report", tk.ID), map[string]any{"state": "completed", "summary": "Finished in Desktop.", "requestId": "fin"}, 200, &out)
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
// and may infer completion as usual. Once completed, the task stays
// completed (ADR 0030): a late done report replaces its accepted result.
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
	report(map[string]any{"state": "completed", "summary": "Ready for review.", "complete": false, "requestId": "self-1"}, 200, &out)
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

	// Completion is terminal (ADR 0030): a done report on completed work
	// replaces the accepted result; the state stays.
	report(map[string]any{"state": "completed", "summary": "Follow-up shipped.", "requestId": "self-2"}, 200, &out)
	if out.AcceptanceID == nil || out.Task.AcceptanceID == nil || *out.AcceptanceID != *out.Task.AcceptanceID || out.Task.Status != "completed" {
		t.Fatalf("late self-report %+v", out)
	}
	state("done", 2)
	report(map[string]any{"state": "failed", "reason": "late", "requestId": "self-3"}, 409, &reportOut{})

	// Task #626: a completed task's session takes a follow-up turn. The
	// task stays completed (one status), its row reads the session's
	// activity, and the agent's done report in that turn replaces the
	// result instead of leaving the task running.
	e.must("POST", path, pushBody(sample("running", "turn-3", 5, false)), 200, nil)
	state("done", 2)
	if got := e.getTask(tk.ID); got.Status != "completed" || got.SessionActivity == nil || *got.SessionActivity != "active" {
		t.Fatalf("follow-up turn: status %s activity %v", got.Status, got.SessionActivity)
	}
	e.must("POST", path, pushBody(sample("needs_input", "turn-3", 6, false)), 200, nil)
	state("done", 2)
	if got := e.getTask(tk.ID); got.SessionActivity == nil || *got.SessionActivity != "needs_input" {
		t.Fatalf("follow-up question: activity %v", got.SessionActivity)
	}
	report(map[string]any{"state": "completed", "summary": "Implemented.", "requestId": "self-4"}, 200, &out)
	if out.AcceptanceID == nil || out.Task.State != "done" || out.Task.Status != "completed" {
		t.Fatalf("follow-up report %+v", out)
	}
	state("done", 3)
	e.must("POST", path, pushBody(sample("done", "turn-3", 7, false)), 200, nil)
	if got := e.getTask(tk.ID); got.State != "done" || got.Status != "completed" || got.SessionActivity != nil {
		t.Fatalf("follow-up finished: %+v", got)
	}

	// More work after completion, as the launch prompt asks: the session
	// reopens its task mid-turn, the turn moves it, and it reports again.
	e.must("POST", path, pushBody(sample("running", "turn-4", 8, false)), 200, nil)
	state("done", 3)
	if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/reopen", tk.ID), caller, map[string]any{"requestId": "self-reopen"}, nil); rec.Code != 200 {
		t.Fatalf("reopen: %d %s", rec.Code, rec.Body)
	}
	e.must("POST", path, pushBody(sample("running", "turn-4", 9, false)), 200, nil)
	if got := e.getTask(tk.ID); got.State != "running" || got.Status != "running" || got.AcceptanceID != nil {
		t.Fatalf("reopened mid-turn: %+v", got)
	}
	report(map[string]any{"state": "completed", "summary": "Merged.", "requestId": "self-5"}, 200, &out)
	if out.AcceptanceID == nil || out.Task.Status != "completed" {
		t.Fatalf("report after reopen %+v", out)
	}
}

// A tree run by agent reads with runBy and its brief; task_claim refuses a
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
	e.must("POST", fmt.Sprintf("/api/tasks/%d/report", a.ID), map[string]any{"state": "completed", "summary": "Foundation laid.", "requestId": "a"}, 200, nil)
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

// readyOut is GET /api/tasks/ready.
type readyOut struct {
	Scope struct {
		ProjectID *int64 `json:"projectId"`
		TreeID    *int64 `json:"treeId"`
		Source    string `json:"source"`
	} `json:"scope"`
	Tasks []struct {
		task
		ReadySince time.Time `json:"readySince"`
		Brief      string    `json:"brief"`
	} `json:"tasks"`
}

func (r readyOut) ids() []int64 {
	out := []int64{}
	for _, t := range r.Tasks {
		out = append(out, t.ID)
	}
	return out
}

// Ready work lists backlog tasks run by agent in scope, oldest first;
// task_claim_next takes the first atomically and exclusively; another session's
// claim on it is 409 claim_held naming the holder (ADR 0025).
func TestReadyWorkAndClaimNext(t *testing.T) {
	e := newEnv(t)
	e.engine.Coordinator.ClaimStaleAfter = 2 * time.Hour
	p := e.project("/w/ready")
	other := e.project("/w/ready-other")
	first := e.task(p.ID, "First", map[string]any{"runBy": "agent", "prompt": "Do the first thing."})
	e.task(p.ID, "Stage runs it", nil)
	elsewhere := e.task(other.ID, "Elsewhere", map[string]any{"runBy": "agent"})
	a := map[string]string{agentctx.CallerHeader: "1:agent-a"}
	b := map[string]string{agentctx.CallerHeader: "1:agent-b"}

	var refused map[string]any
	if rec := raw(t, e.h, "GET", "/api/tasks/ready", nil, nil, &refused); rec.Code != 400 || refused["code"] != "project_required" {
		t.Fatalf("ready without scope: %d %s", rec.Code, rec.Body)
	}
	var ready readyOut
	e.must("GET", fmt.Sprintf("/api/tasks/ready?project=%d&brief=1", p.ID), nil, 200, &ready)
	if ids := ready.ids(); len(ids) != 1 || ids[0] != first.ID || ready.Scope.Source != "project" || ready.Tasks[0].ReadySince.IsZero() {
		t.Fatalf("ready in project: %+v", ready)
	}
	if brief := ready.Tasks[0].Brief; !strings.Contains(brief, "Do the first thing.") || !strings.Contains(brief, fmt.Sprintf(`<stage-ready task="%d">`, first.ID)) {
		t.Fatalf("ready brief %q", brief)
	}
	e.must("GET", "/api/tasks/ready?project=all", nil, 200, &ready)
	if ids := ready.ids(); len(ids) != 2 || ids[0] != first.ID || ids[1] != elsewhere.ID || ready.Scope.Source != "all" {
		t.Fatalf("ready everywhere: %v %+v", ids, ready.Scope)
	}
	for _, bad := range []string{"project=all&limit=0", "project=all&limit=101", "project=some", "project=all&brief=maybe", "project=all&tree=x"} {
		e.must("GET", "/api/tasks/ready?"+bad, nil, 400, nil)
	}
	var listed struct{ Tasks []task }
	e.must("GET", fmt.Sprintf("/api/tasks?project=%d&readiness=ready", p.ID), nil, 200, &listed)
	if len(listed.Tasks) != 1 || listed.Tasks[0].ID != first.ID {
		t.Fatalf("readiness=ready: %+v", listed.Tasks)
	}
	e.must("GET", "/api/tasks?readiness=soon", nil, 400, nil)

	var next struct {
		claimOut
		Scope struct{ Source string } `json:"scope"`
	}
	if rec := raw(t, e.h, "POST", "/api/tasks/claim-next", a, map[string]any{"project": "all"}, &next); rec.Code != 201 || next.Task.ID != first.ID || !next.Created {
		t.Fatalf("claim next: %d %s", rec.Code, rec.Body)
	}
	if run := next.Task.AgentRun; run == nil || !run.Exclusive || run.StaleAt == nil || run.Stale {
		t.Fatalf("claim next agentRun %+v", run)
	}
	// The caller's session now holds a claim in p: its project scopes ready work.
	if rec := raw(t, e.h, "GET", "/api/tasks/ready", a, nil, &ready); rec.Code != 200 || len(ready.Tasks) != 0 || ready.Scope.Source != "session" || ready.Scope.ProjectID == nil || *ready.Scope.ProjectID != p.ID {
		t.Fatalf("ready in the session's project: %d %s", rec.Code, rec.Body)
	}
	if rec := raw(t, e.h, "POST", "/api/tasks/claim-next", b, map[string]any{"project": "all"}, &next); rec.Code != 201 || next.Task.ID != elsewhere.ID {
		t.Fatalf("second claim next: %d %s", rec.Code, rec.Body)
	}
	var none map[string]any
	if rec := raw(t, e.h, "POST", "/api/tasks/claim-next", b, map[string]any{"project": "all"}, &none); rec.Code != 200 || none["task"] != nil {
		t.Fatalf("claim next with nothing ready: %d %s", rec.Code, rec.Body)
	}

	var held struct {
		Code   string      `json:"code"`
		Error  string      `json:"error"`
		Holder db.AgentRun `json:"holder"`
	}
	for _, body := range []map[string]any{nil, {"exclusive": false}} {
		if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/claim", first.ID), b, body, &held); rec.Code != 409 || held.Code != "claim_held" ||
			held.Holder.Session == nil || held.Holder.Session.ExternalSessionID != "agent-a" || held.Holder.StaleAt == nil || !strings.Contains(held.Error, "task_release") {
			t.Fatalf("claim held by another session (%v): %d %s", body, rec.Code, rec.Body)
		}
	}
	if strings.Contains(held.Error, "claimed by you") {
		t.Fatalf("held error speaks to the holder: %s", held.Error)
	}
	if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/claim", first.ID), a, nil, &next.claimOut); rec.Code != 200 || next.Created {
		t.Fatalf("holder claims again: %d %s", rec.Code, rec.Body)
	}
	// Past the stale time the claim reads stale on the task, in detail and in lists.
	e.engine.Coordinator.ClaimStaleAfter = time.Nanosecond
	var detail db.Task
	e.must("GET", fmt.Sprintf("/api/tasks/%d", first.ID), nil, 200, &detail)
	if detail.AgentRun == nil || !detail.AgentRun.Stale || detail.AgentRun.StaleAt == nil {
		t.Fatalf("task detail agentRun not stale: %+v", detail.AgentRun)
	}
	var running struct{ Tasks []db.Task }
	e.must("GET", fmt.Sprintf("/api/tasks?project=%d&state=running", p.ID), nil, 200, &running)
	if len(running.Tasks) != 1 || running.Tasks[0].AgentRun == nil || !running.Tasks[0].AgentRun.Stale {
		t.Fatalf("task list agentRun not stale: %+v", running.Tasks)
	}
	e.engine.Coordinator.ClaimStaleAfter = 2 * time.Hour
	e.must("POST", fmt.Sprintf("/api/tasks/%d/claim", first.ID), map[string]any{"exclusive": "yes"}, 400, nil)
	if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/release", first.ID), b, nil, nil); rec.Code != 200 {
		t.Fatalf("release by another session: %d %s", rec.Code, rec.Body)
	}

	// Concurrent task_claim_next calls take different tasks.
	second := e.task(p.ID, "Second", map[string]any{"runBy": "agent"})
	got := make(chan int64, 2)
	for _, who := range []string{"1:racer-c", "1:racer-d"} {
		go func() {
			var out claimOut
			rec := raw(t, e.h, "POST", "/api/tasks/claim-next", map[string]string{agentctx.CallerHeader: who}, map[string]any{"project": p.ID}, &out)
			if rec.Code != 201 {
				got <- 0
				return
			}
			got <- out.Task.ID
		}()
	}
	x, y := <-got, <-got
	if x == 0 || y == 0 || x == y || (x != first.ID && x != second.ID) || (y != first.ID && y != second.ID) {
		t.Fatalf("concurrent claim next took %d and %d", x, y)
	}
	e.must("POST", "/api/tasks", map[string]any{"projectId": p.ID, "title": "x", "exclusive": true}, 400, nil)
}

// pickupBrief reads GET /api/tasks/:id?brief=1's brief.
func (e *env) pickupBrief(t *testing.T, id int64) string {
	t.Helper()
	var out map[string]json.RawMessage
	e.must("GET", fmt.Sprintf("/api/tasks/%d?brief=1", id), nil, 200, &out)
	var brief string
	if err := json.Unmarshal(out["brief"], &brief); err != nil {
		t.Fatalf("task %d brief: %v", id, err)
	}
	return brief
}

// The pickup brief (Full brief) carries the task and the next step its
// state allows; a plain read carries none; agentRun.lastNote previews the
// newest note since the claim.
func TestTaskPickupBrief(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/pickup")
	staged := e.task(p.ID, "Stage runs it", map[string]any{"prompt": "Tidy the logs."})
	pulled := e.task(p.ID, "Agents pull it", map[string]any{"runBy": "agent"})
	root := e.task(p.ID, "Root", nil)
	member := e.task(p.ID, "Member", map[string]any{"needs": []int64{root.ID}})
	tree := *e.getTask(member.ID).TreeID

	var plain map[string]json.RawMessage
	e.must("GET", fmt.Sprintf("/api/tasks/%d", staged.ID), nil, 200, &plain)
	if _, ok := plain["brief"]; ok {
		t.Fatal("plain task read carries a brief")
	}
	e.must("GET", fmt.Sprintf("/api/tasks/%d?brief=maybe", staged.ID), nil, 400, nil)

	cases := []struct {
		id    int64
		wants []string
	}{
		{staged.ID, []string{"Tidy the logs.", fmt.Sprintf(`<stage-pickup task="%d">`, staged.ID), "is run by Stage and not claimed", fmt.Sprintf("task edit %d --run-by agent", staged.ID)}},
		{pulled.ID, []string{"is ready and not claimed", fmt.Sprintf("task claim %d", pulled.ID)}},
		{member.ID, []string{fmt.Sprintf("Tree #%d is run by Stage", tree), fmt.Sprintf("tree edit %d --run-by agent", tree), fmt.Sprintf("It waits on needs #%d", root.ID)}},
	}
	for _, c := range cases {
		brief := e.pickupBrief(t, c.id)
		for _, want := range c.wants {
			if !strings.Contains(brief, want) {
				t.Fatalf("task %d brief lacks %q:\n%s", c.id, want, brief)
			}
		}
	}

	caller := map[string]string{agentctx.CallerHeader: "1:agent-pickup"}
	if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/claim", pulled.ID), caller, nil, nil); rec.Code != 201 {
		t.Fatalf("claim: %d %s", rec.Code, rec.Body)
	}
	e.must("POST", fmt.Sprintf("/api/tasks/%d/journal", pulled.ID), map[string]any{"text": "**Halfway** there\nnext: docs", "requestId": "n1"}, 201, nil)
	got := e.getTask(pulled.ID)
	if got.AgentRun == nil || got.AgentRun.LastNote == nil || got.AgentRun.LastNote.Preview != "Halfway there next: docs" || got.AgentRun.LastNote.At.IsZero() {
		t.Fatalf("lastNote %+v", got.AgentRun)
	}
	if brief := e.pickupBrief(t, pulled.ID); !strings.Contains(brief, "is claimed by") || !strings.Contains(brief, fmt.Sprintf("task release %d", pulled.ID)) {
		t.Fatalf("held brief:\n%s", brief)
	}
	if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/report", pulled.ID), caller, map[string]any{"state": "failed", "reason": "flaky", "requestId": "f1"}, nil); rec.Code != 200 {
		t.Fatalf("fail: %d %s", rec.Code, rec.Body)
	}
	if brief := e.pickupBrief(t, pulled.ID); !strings.Contains(brief, "is failed. Claim it to run it yourself") {
		t.Fatalf("failed brief:\n%s", brief)
	}
	if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/report", pulled.ID), caller, map[string]any{"state": "completed", "summary": "Fixed.", "requestId": "d1"}, nil); rec.Code != 200 {
		t.Fatalf("done: %d %s", rec.Code, rec.Body)
	}
	if brief := e.pickupBrief(t, pulled.ID); !strings.Contains(brief, "is completed in Stage. Reopen it") {
		t.Fatalf("completed brief:\n%s", brief)
	}
}

// The pickup brief is self-contained (ADR 0028): how to reach Stage, the
// task, how to claim it and how to work, ask, report and release it over
// MCP, the CLI and HTTP. A claim brief also names the HTTP routes.
func TestPickupBriefInterfaces(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/pickup")
	tk := e.task(p.ID, "Pickup work", map[string]any{"prompt": "Write the parser."})
	var plain map[string]any
	e.must("GET", fmt.Sprintf("/api/tasks/%d", tk.ID), nil, 200, &plain)
	if _, ok := plain["brief"]; ok {
		t.Fatalf("plain task detail carries a brief: %v", plain["brief"])
	}
	e.must("GET", fmt.Sprintf("/api/tasks/%d?brief=0", tk.ID), nil, 200, &plain)
	if _, ok := plain["brief"]; ok {
		t.Fatal("brief=0 carries a brief")
	}
	var out struct {
		ID    int64  `json:"id"`
		Brief string `json:"brief"`
	}
	e.must("GET", fmt.Sprintf("/api/tasks/%d?brief=1", tk.ID), nil, 200, &out)
	for _, want := range []string{
		"<stage-interfaces>", "never install one", "mcp --profile runner", "Stage-Caller-Session",
		"Write the parser.",
		fmt.Sprintf("<stage-pickup task=\"%d\">", tk.ID), fmt.Sprintf("task_claim {taskId: %d}", tk.ID), fmt.Sprintf("HTTP POST /api/tasks/%d/claim", tk.ID),
		contract.QuestionGuidance, fmt.Sprintf("Once you claim task #%d:", tk.ID), fmt.Sprintf("task complete %d --summary", tk.ID), fmt.Sprintf("POST /api/tasks/%d/report", tk.ID),
		fmt.Sprintf("POST /api/tasks/%d/release", tk.ID),
	} {
		if !strings.Contains(out.Brief, want) {
			t.Fatalf("pickup brief lacks %q:\n%s", want, out.Brief)
		}
	}
	if strings.Contains(out.Brief, "You claimed task") {
		t.Fatalf("pickup brief says the task is claimed:\n%s", out.Brief)
	}
	e.must("GET", fmt.Sprintf("/api/tasks/%d?brief=yes", tk.ID), nil, 400, nil)

	var claim claimOut
	if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/claim", tk.ID), nil, nil, &claim); rec.Code != 201 {
		t.Fatalf("claim: %d %s", rec.Code, rec.Body)
	}
	for _, want := range []string{fmt.Sprintf("You claimed task #%d", tk.ID), fmt.Sprintf("POST /api/tasks/%d/journal", tk.ID), fmt.Sprintf("POST /api/tasks/%d/report", tk.ID)} {
		if !strings.Contains(claim.Brief, want) {
			t.Fatalf("claim brief lacks %q:\n%s", want, claim.Brief)
		}
	}
	if strings.Contains(claim.Brief, "<stage-interfaces>") {
		t.Fatalf("claim brief repeats the interfaces block:\n%s", claim.Brief)
	}
}

// Reporters, claim sessions and report evidence over HTTP (ADR 0016
// "Reporters, sessions and evidence"): a claim body takes a reporter, a
// subagent attaches through /claim/sessions, a report's commit, links and
// reporter become accepted evidence; strict bodies refuse unknown fields.
func TestClaimReporterSessionsAndEvidence(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/reporters")
	tk := e.task(p.ID, "Reported work", nil)
	path := func(suffix string) string { return fmt.Sprintf("/api/tasks/%d/%s", tk.ID, suffix) }
	if rec := raw(t, e.h, "POST", path("claim"), nil, map[string]any{"reporter": map[string]any{"label": "x", "colour": "red"}}, nil); rec.Code != 400 {
		t.Fatalf("unknown reporter field: %d %s", rec.Code, rec.Body)
	}
	var claim claimOut
	body := map[string]any{"reporter": map[string]any{"label": "Fix login", "harness": "Claude Desktop", "url": "https://claude.ai/chat/1"}}
	if rec := raw(t, e.h, "POST", path("claim"), nil, body, &claim); rec.Code != 201 {
		t.Fatalf("claim: %d %s", rec.Code, rec.Body)
	}
	if r := claim.Task.AgentRun.Reporter; r == nil || r.Harness != "Claude Desktop" || r.URL != "https://claude.ai/chat/1" {
		t.Fatalf("reporter %+v", r)
	}
	sub := map[string]string{agentctx.CallerHeader: "1:subagent-7"}
	var attached task
	if rec := raw(t, e.h, "POST", path("claim/sessions"), sub, map[string]any{"reporter": map[string]any{"label": "tests"}}, &attached); rec.Code != 200 {
		t.Fatalf("attach: %d %s", rec.Code, rec.Body)
	}
	if ss := attached.AgentRun.Sessions; len(ss) != 1 || ss[0].Session == nil || ss[0].Session.ExternalSessionID != "subagent-7" || ss[0].Reporter.Label != "tests" {
		t.Fatalf("sessions %+v", ss)
	}
	if rec := raw(t, e.h, "POST", path("claim/sessions"), nil, nil, nil); rec.Code != 400 {
		t.Fatalf("attach with nothing: %d %s", rec.Code, rec.Body)
	}

	var out reportOut
	report := map[string]any{"state": "completed", "summary": "Fixed.", "commit": "abc1234", "requestId": "r1",
		"links": []map[string]string{{"label": "CI run", "url": "https://ci.example/1"}}}
	if rec := raw(t, e.h, "POST", path("report"), nil, report, &out); rec.Code != 200 || out.AcceptanceID == nil {
		t.Fatalf("report: %d %s", rec.Code, rec.Body)
	}
	ev := e.acceptances(tk.ID)[0].Evidence
	if ev.Commit == nil || *ev.Commit != "abc1234" || len(ev.Links) != 1 || ev.Links[0].Label != "CI run" || ev.Reporter == nil || ev.Reporter.Label != "Fix login" {
		t.Fatalf("evidence %+v", ev)
	}
	if rec := raw(t, e.h, "POST", path("claim/sessions"), sub, nil, nil); rec.Code != 409 {
		t.Fatalf("attach after report: %d %s", rec.Code, rec.Body)
	}
	if rec := raw(t, e.h, "POST", "/api/tasks", nil, map[string]any{"projectId": p.ID, "title": "x", "reporter": map[string]any{"label": "x"}}, nil); rec.Code != 400 {
		t.Fatalf("reporter without claim: %d %s", rec.Code, rec.Body)
	}
	var created claimOut
	if rec := raw(t, e.h, "POST", "/api/tasks", nil, map[string]any{"projectId": p.ID, "title": "mine", "claim": true, "reporter": map[string]any{"harness": "Zed"}}, &created); rec.Code != 201 ||
		created.Task.AgentRun.Reporter == nil || created.Task.AgentRun.Reporter.Harness != "Zed" {
		t.Fatalf("create and claim with reporter: %d %s", rec.Code, rec.Body)
	}
}

// Work details (ADR 0039): an agent records them on a finished task; task
// detail returns them and task lists never do.
func TestWorkDetails(t *testing.T) {
	e := newEnv(t)
	tk := e.task(e.project("/w/work").ID, "Work", nil)
	caller := map[string]string{agentctx.CallerHeader: "1:agent-desktop"}
	path := fmt.Sprintf("/api/tasks/%d", tk.ID)
	report := map[string]any{"state": "completed", "summary": "Done.", "requestId": "r1", "branch": "feat/x", "prUrl": "https://github.com/o/r/pull/7", "prState": "open"}
	if rec := raw(t, e.h, "POST", path+"/claim", caller, nil, nil); rec.Code != 201 {
		t.Fatalf("claim: %d %s", rec.Code, rec.Body)
	}
	if rec := raw(t, e.h, "POST", path+"/report", caller, report, nil); rec.Code != 200 {
		t.Fatalf("report: %d %s", rec.Code, rec.Body)
	}
	merged := map[string]any{"pullRequests": []map[string]string{{"url": "https://github.com/o/r/pull/7", "state": "merged"}}}
	if rec := raw(t, e.h, "PATCH", path+"/work", caller, merged, nil); rec.Code != 200 {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}
	if rec := raw(t, e.h, "PATCH", path+"/work", caller, map[string]any{"commit": "main"}, nil); rec.Code != 400 {
		t.Fatalf("invalid commit: %d %s", rec.Code, rec.Body)
	}
	var got struct{ Work *db.WorkDetails }
	if rec := raw(t, e.h, "GET", path, nil, nil, &got); rec.Code != 200 || got.Work == nil || got.Work.PullRequests[0].State != "merged" || *got.Work.Branch != "feat/x" {
		t.Fatalf("detail: %d %+v", rec.Code, got.Work)
	}
	if rec := raw(t, e.h, "GET", "/api/tasks?finished=all", nil, nil, nil); rec.Code != 200 || strings.Contains(rec.Body.String(), `"work"`) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
}
