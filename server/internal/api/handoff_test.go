package api_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/t3"
)

type handoffRec struct {
	Attempt      int            `json:"attempt"`
	Status       string         `json:"status"`
	SourceTaskID *int64         `json:"sourceTaskId"`
	Session      *db.SessionRef `json:"session"`
	SourceTitle  string         `json:"sourceTitle"`
	Text         string         `json:"text"`
	Reason       *string        `json:"reason"`
}

type handoffTask struct {
	task
	CurrentHandoffs []handoffRec `json:"currentHandoffs"`
}

// one is the current attempt's only handoff record (nil when none).
func (h handoffTask) one(t *testing.T) *handoffRec {
	t.Helper()
	switch len(h.CurrentHandoffs) {
	case 0:
		return nil
	case 1:
		return &h.CurrentHandoffs[0]
	}
	t.Fatalf("want at most one handoff, got %+v", h.CurrentHandoffs)
	return nil
}

func (e *env) handoffTask(id int64) handoffTask {
	e.t.Helper()
	var out handoffTask
	e.must("GET", fmt.Sprintf("/api/tasks/%d", id), nil, 200, &out)
	return out
}

// acceptSession completes and settles a T3 session, then drives release
// (launch failures are asserted through task state).
func (e *env) acceptSession(thread string) {
	e.t.Helper()
	_ = e.fake.SetStatus(thread, t3.StatusCompleted)
	_ = e.fake.Settle(thread)
	e.poll()
	tasks, err := e.store.ListTasks(context.Background(), db.TaskFilter{Finished: "all"})
	if err != nil {
		e.t.Fatal(err)
	}
	for _, task := range tasks {
		if task.ExternalSessionID != nil && *task.ExternalSessionID == thread {
			e.complete(task.ID)
		}
	}
	_ = e.runner.Reconcile(context.Background())
}

// lastMessage is the prompt of the newest launch.
func (e *env) lastMessage() string {
	e.t.Helper()
	if len(e.fake.Launched) == 0 {
		e.t.Fatal("no launch")
	}
	return e.fake.Launched[len(e.fake.Launched)-1].Message
}

func (e *env) hasEvent(id int64, prefix string) bool {
	for _, ev := range e.getTask(id).Events {
		if strings.HasPrefix(ev.Detail, prefix) {
			return true
		}
	}
	return false
}

func TestHandoffAppendedForNeed(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/handoff")
	a := e.task(p.ID, "Build API", map[string]any{"start": true})
	b := e.task(p.ID, "Write docs", map[string]any{"needs": []int64{a.ID}})
	if got := e.handoffTask(b.ID); got.CurrentHandoffs == nil || len(got.CurrentHandoffs) != 0 {
		t.Fatalf("task with needs: no handoff record before launch: %+v", got)
	}
	thread := *a.ExternalSessionID
	_ = e.fake.SetThread(thread, func(d *t3.ThreadDetail) {
		d.Branch, d.WorktreePath = "feat/api", "/w/wt-api"
		d.PullRequests = []t3.PullRequest{{Repository: "me/app", Number: 41, URL: "https://github.com/me/app/pull/41", State: "open"}}
	})
	_ = e.fake.SetReply(thread, t3.Reply{Text: "Shipped the API; see PR 41."})
	e.acceptSession(thread)

	got := e.handoffTask(b.ID)
	h := got.one(t)
	if got.State != "running" || h == nil {
		t.Fatalf("dependent must run with a handoff: %+v", got)
	}
	if h.Status != "sent" || h.Attempt != 1 || h.SourceTaskID == nil || *h.SourceTaskID != a.ID ||
		h.Session == nil || *h.Session != (db.SessionRef{ConnectionID: 1, ExternalSessionID: thread}) {
		t.Fatalf("handoff record %+v", h)
	}
	var detail struct {
		CurrentHandoffs []map[string]any `json:"currentHandoffs"`
	}
	e.must("GET", taskPath(b.ID), nil, 200, &detail)
	if len(detail.CurrentHandoffs) != 1 {
		t.Fatalf("handoff JSON %+v", detail)
	}
	if _, exists := detail.CurrentHandoffs[0]["sourceThreadId"]; exists {
		t.Fatal("handoff still has sourceThreadId")
	}
	if strings.Contains(h.Text, "Artifact:") || strings.Contains(h.Text, "https://github.com/me/app/pull/41") {
		t.Fatalf("handoff includes removed PR artifact: %s", h.Text)
	}
	if msg := e.lastMessage(); !strings.HasPrefix(msg, "reply OK\n\n"+h.Text+"\n\n<stage-journal>") {
		t.Fatalf("launch prompt must be prompt + stored block:\n%q\nblock:\n%q", msg, h.Text)
	}
	// The block is the projected result (#901): no session, branch,
	// worktree or observed reply.
	for _, want := range []string{
		`<handoff from="stage">`, fmt.Sprintf(`This task needs "Build API" (task #%d), completed `, a.ID),
		"Shared summary: none.", "</handoff>",
	} {
		if !strings.Contains(h.Text, want) {
			t.Fatalf("block missing %q:\n%s", want, h.Text)
		}
	}
	for _, leak := range []string{"Harness session", thread, "feat/api", "/w/wt-api", "Shipped the API"} {
		if strings.Contains(h.Text, leak) {
			t.Fatalf("block leaks %q:\n%s", leak, h.Text)
		}
	}
	if !e.hasEvent(b.ID, fmt.Sprintf("handoff from #%d appended", a.ID)) {
		t.Fatal("missing handoff event")
	}
}

func TestHandoffMissingReplyIsExplicit(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/fail")
	a := e.task(p.ID, "a", map[string]any{"start": true})
	b := e.task(p.ID, "b", map[string]any{"needs": []int64{a.ID}})
	e.t3.failReply.Store(true)
	e.acceptSession(*a.ExternalSessionID)
	got := e.handoffTask(b.ID)
	h := got.one(t)
	if got.State != "running" || h == nil || h.Status != "sent" || !strings.Contains(h.Text, "Shared summary: none.") {
		t.Fatalf("missing evidence must be explicit: %+v", got)
	}
}

// Fan-in: one block per finished need, by id, none carrying an observed
// reply.
func TestHandoffFanInPerNeed(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/fanin")
	a := e.task(p.ID, "a", map[string]any{"start": true})
	b := e.task(p.ID, "b", map[string]any{"start": true})
	c := e.task(p.ID, "c", map[string]any{"start": true})
	d := e.task(p.ID, "d", map[string]any{"needs": []int64{c.ID, a.ID, b.ID}})
	_ = e.fake.SetReply(*a.ExternalSessionID, t3.Reply{Text: strings.Repeat("a", 3000) + "TAIL"})
	_ = e.fake.SetReply(*b.ExternalSessionID, t3.Reply{Text: "b done"})
	_ = e.fake.SetReply(*c.ExternalSessionID, t3.Reply{Text: "c done"})
	e.acceptSession(*a.ExternalSessionID)
	e.acceptSession(*b.ExternalSessionID)
	e.acceptSession(*c.ExternalSessionID)
	got := e.handoffTask(d.ID)
	hs := got.CurrentHandoffs
	if got.State != "running" || len(hs) != 3 {
		t.Fatalf("fan-in %+v", got)
	}
	for i, src := range []int64{a.ID, b.ID, c.ID} {
		if hs[i].Status != "sent" || hs[i].SourceTaskID == nil || *hs[i].SourceTaskID != src {
			t.Fatalf("record %d %+v", i, hs[i])
		}
	}
	for i, h := range hs {
		if strings.Contains(h.Text, "TAIL") || strings.Contains(h.Text, " done") || !strings.Contains(h.Text, "Shared summary: none.") {
			t.Fatalf("block %d carries an observed reply:\n%s", i, h.Text)
		}
	}
	if want := "reply OK\n\n" + hs[0].Text + "\n\n" + hs[1].Text + "\n\n" + hs[2].Text; !strings.HasPrefix(e.lastMessage(), want+"\n\n<stage-journal>") {
		t.Fatalf("prompt must append the blocks by need id:\n%q", e.lastMessage())
	}
}

// A failed read skips that need only; a done but unsettled need (start
// early) still hands off; a need still running does not.
func TestUnacceptedNeedsCannotHandOff(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/blocked")
	a := e.task(p.ID, "a", map[string]any{"start": true})
	b := e.task(p.ID, "b", map[string]any{"needs": []int64{a.ID}})
	_ = e.fake.SetStatus(*a.ExternalSessionID, t3.StatusCompleted)
	e.poll()
	e.must("POST", fmt.Sprintf("/api/tasks/%d/start", b.ID), nil, 409, nil)
	if got := e.handoffTask(b.ID); len(got.CurrentHandoffs) != 0 || got.LaunchAttempt != 0 {
		t.Fatalf("unaccepted launch: %+v", got)
	}
}

func TestHandoffNoReplyStillSendsContext(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/noreply")
	a := e.task(p.ID, "a", map[string]any{"start": true})
	b := e.task(p.ID, "b", map[string]any{"needs": []int64{a.ID}})
	e.acceptSession(*a.ExternalSessionID)
	h := e.handoffTask(b.ID).one(t)
	if h == nil || h.Status != "sent" || !strings.Contains(h.Text, "Shared summary: none.") ||
		strings.Contains(h.Text, "Branch:") || strings.Contains(h.Text, "Pull requests:") {
		t.Fatalf("no-reply handoff %+v", h)
	}
}

func TestHandoffAcceptedSnapshotSurvivesNewAttempt(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/restart")
	a := e.task(p.ID, "a", map[string]any{"start": true})
	b := e.task(p.ID, "b", map[string]any{"needs": []int64{a.ID}})
	thread := *a.ExternalSessionID
	_ = e.fake.SetReply(thread, t3.Reply{ItemID: "r1", Text: "first"})
	e.t3.failLaunch.Store(true)
	e.acceptSession(thread)
	before := e.handoffTask(b.ID)
	if before.State != "backlog" || before.one(t) == nil || before.one(t).Attempt != 1 {
		t.Fatalf("first attempt %+v", before)
	}
	e.t3.failLaunch.Store(false)
	_ = e.fake.SetReply(thread, t3.Reply{ItemID: "r1", Text: "second"})
	e.must("POST", fmt.Sprintf("/api/tasks/%d/start", b.ID), nil, 200, nil)
	got := e.handoffTask(b.ID)
	h := got.one(t)
	// Rebuilt from the frozen acceptance: the same block, never a later
	// (or any observed) reply.
	if got.State != "running" || h == nil || h.Attempt != 2 || h.Text != before.one(t).Text || strings.Contains(h.Text, "second") {
		t.Fatalf("new attempt must retain accepted snapshot: %+v / %+v", got, h)
	}
	if !strings.Contains(e.lastMessage(), h.Text) {
		t.Fatal("restart prompt must carry the accepted block")
	}
}

func TestHandoffReusedForSameAttempt(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/reuse")
	a := e.task(p.ID, "a", map[string]any{"start": true})
	b := e.task(p.ID, "b", map[string]any{"needs": []int64{a.ID}})
	thread := *a.ExternalSessionID
	_ = e.fake.SetReply(thread, t3.Reply{ItemID: "r1", Text: "original"})
	e.t3.lostLaunches.Store(2) // launch + same-id retry both lose the response
	e.acceptSession(thread)
	first := e.handoffTask(b.ID)
	if first.State != "launching" || first.one(t) == nil {
		t.Fatalf("lost launch %+v", first)
	}
	_ = e.fake.SetReply(thread, t3.Reply{ItemID: "r1", Text: "changed"})
	e.must("POST", fmt.Sprintf("/api/tasks/%d/start", b.ID), nil, 200, nil)
	got := e.handoffTask(b.ID)
	if got.LaunchAttempt != first.LaunchAttempt || got.one(t) == nil || got.one(t).Text != first.one(t).Text {
		t.Fatalf("same attempt must resend the stored block: %+v", got.CurrentHandoffs)
	}
	if msg := e.lastMessage(); !strings.Contains(msg, first.one(t).Text) || strings.Contains(msg, "changed") {
		t.Fatalf("prompt %q", msg)
	}
}

// The handoff toggle is gone (API v9, ADR 0017): create and update
// refuse it naming the removal, and tasks carry no handoff field.
func TestHandoffToggleRemoved(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/toggle")
	a := e.task(p.ID, "a", nil)
	for _, v := range []any{false, true} {
		var out struct {
			Error string `json:"error"`
		}
		e.must("POST", "/api/tasks", e.taskBody(p.ID, "b", map[string]any{"needs": []int64{a.ID}, "handoff": v}), 400, &out)
		if !strings.Contains(out.Error, "handoff was removed in API v9") {
			t.Fatalf("create handoff=%v: %q", v, out.Error)
		}
		out.Error = ""
		e.must("PATCH", fmt.Sprintf("/api/tasks/%d", a.ID), map[string]any{"handoff": v}, 400, &out)
		if !strings.Contains(out.Error, "handoff was removed in API v9") {
			t.Fatalf("update handoff=%v: %q", v, out.Error)
		}
	}
	var raw map[string]any
	e.must("GET", fmt.Sprintf("/api/tasks/%d", a.ID), nil, 200, &raw)
	if _, ok := raw["handoff"]; ok {
		t.Fatalf("task still returns handoff: %v", raw["handoff"])
	}
	if _, ok := raw["currentHandoffs"]; !ok {
		t.Fatal("task detail lacks currentHandoffs")
	}
}
