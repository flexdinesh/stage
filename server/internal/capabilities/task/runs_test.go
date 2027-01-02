package task_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/capabilities/task"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/capability/captest"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/t3"
)

// A run and its session over MCP and the CLI, through the real REST handler
// and a fake T3: an agent starts, pauses, stops and discards runs, waits for
// them, and only reads what the session asks, did and has queued.
func TestRunsContract(t *testing.T) {
	fake := t3.NewFake()
	e := captest.New(t, &testDB, captest.WithAdapter(t3.NewAdapter(fake)))
	p, err := fake.CreateProject(t.Context(), t3.CreateProjectInput{Title: "App", WorkspaceRoot: "/w/app"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Engine.Discovery.FullSync(t.Context()); err != nil {
		t.Fatal(err)
	}
	start := func(title string) client.Task {
		t.Helper()
		tk := captest.Tool[client.Task](e, "task_create", args{"project": "1", "connectionId": dbtest.T3Connection, "workspaceId": db.WorkspaceID(dbtest.T3Connection, p.ID, "/w/app"), "title": title, "prompt": "x", "start": true})
		e.Engine.Coordinator.WaitDispatches()
		if tk.Session == nil || tk.LaunchAttempt != 1 {
			t.Fatalf("started %+v", tk)
		}
		return tk
	}
	a := start("a")
	id, session := fmt.Sprint(a.ID), a.Session.ExternalSessionID

	// The session, read only: requests, activity and queue.
	for _, message := range []string{"Keep going", "Check the output"} {
		if err := fake.SendMessage(t.Context(), session, message, t3.SendQueue, ""); err != nil {
			t.Fatal(err)
		}
	}
	queue := captest.Tool[task.QueueOut](e, "queued_messages", args{"taskId": a.ID}) // an old name
	if len(queue.Messages) != 2 || queue.Messages[0].Text != "Keep going" {
		t.Fatalf("task_queue %+v", queue)
	}
	refused(e, t, "task_queue", args{"taskId": a.ID, "action": "cancel"}, "action")
	refused(e, t, "task_activity", args{"taskId": a.ID, "attempt": 9}, "404")
	e.SameJSON("task_queue", args{"taskId": a.ID}, "task", "queue", id)
	e.SameJSON("task_activity", args{"taskId": a.ID, "attempt": 1, "limit": 5}, "task", "activity", id, "--attempt", "1", "--limit", "5")
	e.SameJSON("task_requests", args{"taskId": a.ID}, "task", "requests", id)
	e.Commands([]captest.Command{
		{Args: []string{"task", "queue", id}, Want: "Check the output"},
		{Args: []string{"task", "show", id}, Want: fmt.Sprintf("attempt 1  running  %s (current)", session)},
		{Args: []string{"task", "queue", id, "--cancel", "x"}, Code: 2},
		{Args: []string{"task", "send", id, "--text", "hello"}, Code: 2, Want: "the user answers and messages sessions"},
		{Args: []string{"task", "respond", id, "q1", "--option", "allow"}, Code: 2, Want: "the user answers and messages sessions"},
	})

	// Waiting: for a state, or exit 3.
	refused(e, t, "task_wait", args{"id": a.ID, "until": []string{"done", "settled"}}, "until: settled was removed in API v9; wait for done")
	refused(e, t, "task_wait", args{"id": a.ID, "until": []string{"unknown"}}, `until: invalid state "unknown" (want one of backlog`)
	if out := captest.Tool[capability.WaitOut](e, "task_wait", args{"id": a.ID, "until": []string{"running"}}); !out.Reached || out.Task.ID != a.ID {
		t.Fatalf("task_wait %+v", out)
	}
	if code, out, _ := e.Stage("", "", "task", "wait", id, "--timeout", "1s"); code != 3 || !strings.Contains(out, "Timed out") {
		t.Fatalf("task wait: %d %s", code, out)
	}

	// Pause, resume and stop.
	paused := captest.Tool[client.Task](e, "task_pause", args{"id": a.ID})
	if paused.Pause == nil || paused.Pause.PausedAt != nil {
		t.Fatalf("task_pause after the turn %+v", paused.Pause)
	}
	if resumed := captest.Tool[client.Task](e, "task_resume", args{"id": a.ID}); resumed.Pause != nil {
		t.Fatalf("task_resume withdraws the pause %+v", resumed.Pause)
	}
	if paused = captest.StageJSON[client.Task](e, "", "", "task", "pause", id, "--now"); paused.Pause == nil {
		t.Fatalf("task pause --now %+v", paused)
	}
	b := start("b")
	if stopped := captest.Tool[client.Task](e, "task_stop", args{"id": b.ID}); stopped.Pause == nil && stopped.State == contract.StateRunning {
		t.Fatalf("task_stop %+v", stopped)
	}

	// Discard moves it back to backlog, held; the same call replays.
	discarded := captest.Tool[client.TaskDiscard](e, "task_discard", args{"taskId": b.ID, "attempt": 1, "prompt": "y"})
	if discarded.Task.State != contract.StateBacklog || discarded.Task.RunDiscardedAt == nil || discarded.Task.Prompt != "y" || discarded.Replayed {
		t.Fatalf("task_discard %+v", discarded)
	}
	bid := fmt.Sprint(b.ID)
	e.Commands([]captest.Command{
		{Args: []string{"task", "discard-run", bid}, Want: "already discarded"},
		{Args: []string{"task", "discard", bid, "--prompt", ""}, Code: 2, Want: "--prompt must not be empty"},
		{Args: []string{"task", "start", bid}, Want: bid},
	})

	// The launched session, found by its harness's variable, reports its own
	// task: no takeover. A required review holds it; a later report replaces
	// the accepted result.
	c := start("c")
	cid, self := fmt.Sprint(c.ID), c.Session.ExternalSessionID
	captest.StageJSON[client.Task](e, "", "", "task", "edit", cid, "--review", "required")
	if code, out, stderr := e.Stage(self, "", "task", "complete", cid, "--summary", "ready"); code != 0 || !strings.Contains(out, "Review required") {
		t.Fatalf("held for review: %d %s %s", code, out, stderr)
	}
	captest.StageJSON[client.Task](e, "", "", "task", "edit", cid, "--review", "optional")
	report := captest.StageJSON[client.TaskReport](e, self, "", "task", "complete", cid, "--summary", "shipped")
	if report.AcceptanceID == nil || report.Task.AgentRun != nil {
		t.Fatalf("a self-report %+v", report)
	}
	if code, out, stderr := e.Stage(self, "", "task", "complete", cid, "--summary", "follow-up shipped"); code != 0 || !strings.Contains(out, "already completed, so this replaced its accepted result") {
		t.Fatalf("reported again: %d %s %s", code, out, stderr)
	}
	if reopened := captest.StageJSON[contract.AcceptanceResult](e, self, "", "task", "reopen", cid); reopened.AcceptanceID != nil {
		t.Fatalf("task reopen %+v", reopened)
	}

	// A question on a claimed task: wait returns on its answer, and on the
	// user's messages.
	asking := args{"connectionId": dbtest.T3Connection, "externalSessionId": "asking"}
	d := captest.Tool[client.TaskClaim](e, "task_create", args{"project": "1", "title": "d", "claim": true, "callerSession": asking}).Task
	did := fmt.Sprint(d.ID)
	asked := captest.Tool[client.TaskReport](e, "task_report", args{"taskId": d.ID, "state": "needs_input", "question": "Ship today?", "options": []string{"yes", "no"}, "requestId": "ask", "callerSession": asking})
	if asked.Question == nil || asked.Task.State != contract.StateNeedsInput {
		t.Fatalf("task_report needs_input %+v", asked)
	}
	requests := captest.Tool[task.RequestsOut](e, "task_requests", args{"taskId": d.ID})
	if len(requests.Requests) != 1 || requests.Requests[0].ID != fmt.Sprintf("q%d", asked.Question.ID) || requests.Requests[0].Questions[0].Prompt != "Ship today?" {
		t.Fatalf("task_requests %+v", requests)
	}
	e.Commands([]captest.Command{
		{Args: []string{"task", "requests", did}, Want: "Ship today?"},
		{Args: []string{"task", "show", did}, Want: fmt.Sprintf("question %d  pending  Ship today?", asked.Question.ID)},
	})
	note, err := e.REST.AppendNote(t.Context(), contract.JournalOwner{TaskID: &d.ID}, contract.AppendNoteInput{Text: "Check the changelog first.", RequestID: "msg"})
	if err != nil {
		t.Fatal(err)
	}
	out := captest.Tool[capability.WaitOut](e, "task_wait", args{"id": d.ID, "messageAfter": 0, "question": asked.Question.ID})
	if !out.Reached || len(out.Messages) != 1 || out.Messages[0].ID != note.ID {
		t.Fatalf("task_wait messageAfter %+v", out)
	}
	out = captest.Tool[capability.WaitOut](e, "task_wait", args{"id": d.ID, "messageAfter": note.ID, "until": []string{"done"}, "timeoutSeconds": 1})
	if !out.TimedOut || len(out.Messages) != 0 {
		t.Fatalf("task_wait after the last message %+v", out)
	}
	if _, err := e.Store.AnswerQuestion(t.Context(), d.ID, asked.Question.ID, "yes", nil); err != nil {
		t.Fatal(err)
	}
	out = captest.StageJSON[capability.WaitOut](e, "", "", "task", "wait", did, "--question", fmt.Sprint(asked.Question.ID))
	if !out.Reached || out.Question == nil || out.Question.Answer == nil || *out.Question.Answer != "yes" {
		t.Fatalf("task wait --question %+v", out)
	}
}
