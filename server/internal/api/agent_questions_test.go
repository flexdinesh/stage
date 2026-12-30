package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/workevent"
)

// An agent asks on a claimed task with no harness connection: the task
// needs input (a needs-input transition is published), the question is a
// session request the user answers through the shared respond route, the
// task runs again and the detail's agentInbox carries the answer and the
// user's messages.
func TestAgentQuestionAnswerAndInbox(t *testing.T) {
	e := newEnv(t)
	var changes []workevent.TaskChange
	forward := e.engine.Coordinator.OnTransition
	e.engine.Coordinator.OnTransition = func(ctx context.Context, c workevent.TaskChange) {
		changes = append(changes, c)
		forward(ctx, c)
	}
	p := e.project("/w/ask")
	var tk task
	e.must("POST", "/api/tasks", map[string]any{"projectId": p.ID, "title": "No harness"}, 201, &tk)
	path := func(suffix string) string { return fmt.Sprintf("/api/tasks/%d%s", tk.ID, suffix) }
	asker := map[string]string{agentctx.CallerHeader: "1:asker"}
	if rec := raw(t, e.h, "POST", path("/claim"), asker, nil, nil); rec.Code != 201 {
		t.Fatalf("claim: %d %s", rec.Code, rec.Body)
	}
	if rec := raw(t, e.h, "GET", path("/requests"), asker, nil, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"requests":[]`) {
		t.Fatalf("requests before asking: %d %s", rec.Code, rec.Body)
	}

	body := map[string]any{"state": "needs_input", "question": "Which region?", "options": []string{"eu", "us"}, "requestId": "ask-1"}
	var asked struct {
		Task     task              `json:"task"`
		Question *db.AgentQuestion `json:"question"`
		Replayed bool              `json:"replayed"`
	}
	if rec := raw(t, e.h, "POST", path("/report"), asker, body, &asked); rec.Code != 200 {
		t.Fatalf("ask: %d %s", rec.Code, rec.Body)
	}
	if asked.Task.State != "needs_input" || asked.Question == nil || asked.Question.Question != "Which region?" || asked.Replayed {
		t.Fatalf("asked %+v", asked)
	}
	if len(changes) == 0 || changes[len(changes)-1].To != db.StateNeedsInput {
		t.Fatalf("no needs_input transition published: %+v", changes)
	}
	bad := map[string]any{"state": "needs_input", "question": "Q", "summary": "s", "requestId": "ask-x"}
	if rec := raw(t, e.h, "POST", path("/report"), asker, bad, nil); rec.Code != 400 {
		t.Fatalf("needs_input with a summary: %d %s", rec.Code, rec.Body)
	}
	if rec := raw(t, e.h, "POST", path("/report"), asker, map[string]any{"state": "needs_input", "question": "Another?", "requestId": "ask-2"}, nil); rec.Code != 409 || !strings.Contains(rec.Body.String(), "question_pending") {
		t.Fatalf("second question: %d %s", rec.Code, rec.Body)
	}

	var listed struct {
		Requests []struct {
			ID        string `json:"id"`
			Kind      string `json:"kind"`
			Title     string `json:"title"`
			Questions []struct {
				ID      string `json:"id"`
				Prompt  string `json:"prompt"`
				Custom  bool   `json:"custom"`
				Options []struct {
					Label string `json:"label"`
				} `json:"options"`
			} `json:"questions"`
		} `json:"requests"`
	}
	e.must("GET", path("/requests"), nil, 200, &listed)
	if len(listed.Requests) != 1 {
		t.Fatalf("requests %+v", listed)
	}
	r := listed.Requests[0]
	if r.ID != fmt.Sprintf("q%d", asked.Question.ID) || r.Kind != "question" || r.Title != "Agent asks" || len(r.Questions) != 1 ||
		r.Questions[0].ID != "answer" || r.Questions[0].Prompt != "Which region?" || !r.Questions[0].Custom || len(r.Questions[0].Options) != 2 {
		t.Fatalf("request %+v", r)
	}

	answer := map[string]any{"answers": map[string][]string{"answer": {"eu"}}, "expectedStateRevision": asked.Task.StateRevision}
	e.must("POST", path("/requests/"+r.ID), map[string]any{"answers": map[string][]string{"other": {"eu"}}}, 400, nil)
	var answered task
	e.must("POST", path("/requests/"+r.ID), answer, 200, &answered)
	if answered.State != "running" {
		t.Fatalf("answered task state %s", answered.State)
	}
	e.must("POST", path("/requests/"+r.ID), map[string]any{"text": "us"}, 404, nil)
	e.must("POST", path("/requests/"+r.ID), answer, 409, nil)

	e.must("POST", path("/journal"), map[string]any{"text": "Keep costs low.", "requestId": "msg-1"}, 201, nil)
	var detail struct {
		AgentInbox *db.AgentInbox `json:"agentInbox"`
	}
	e.must("GET", path(""), nil, 200, &detail)
	in := detail.AgentInbox
	if in == nil || len(in.Questions) != 1 || in.Questions[0].Answer == nil || *in.Questions[0].Answer != "eu" {
		t.Fatalf("inbox %+v", in)
	}
	if len(in.Messages) != 1 || in.Messages[0].Text != "Keep costs low." {
		t.Fatalf("inbox messages %+v", in.Messages)
	}
}

// A needs-input notification for an agent-run task reads agentRun in the
// inbox, so the app answers it like a session request.
func TestNotificationAgentRun(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/ask-notify")
	var tk task
	e.must("POST", "/api/tasks", map[string]any{"projectId": p.ID, "title": "Agent work"}, 201, &tk)
	e.must("POST", fmt.Sprintf("/api/tasks/%d/claim", tk.ID), nil, 201, nil)
	if _, err := e.store.InsertNotification(t.Context(), db.NewNotification{Event: db.EventNeedsInput, TaskID: &tk.ID, Title: tk.Title, URL: fmt.Sprintf("/tasks/%d/session", tk.ID)}); err != nil {
		t.Fatal(err)
	}
	var inbox struct {
		Groups []map[string]json.RawMessage `json:"groups"`
	}
	e.must("GET", "/api/notifications/groups", nil, 200, &inbox)
	if len(inbox.Groups) != 1 || string(inbox.Groups[0]["agentRun"]) != "true" {
		t.Fatalf("groups %+v", inbox.Groups)
	}
	e.must("POST", fmt.Sprintf("/api/tasks/%d/release", tk.ID), nil, 200, nil)
	e.must("GET", "/api/notifications/groups", nil, 200, &inbox)
	if string(inbox.Groups[0]["agentRun"]) != "false" {
		t.Fatalf("released task still agentRun: %s", inbox.Groups[0]["agentRun"])
	}
}
