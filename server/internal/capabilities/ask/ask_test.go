package ask_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/capability/captest"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
)

var testDB dbtest.DB

// An agent asks about the task its session claimed, over the CLI and MCP,
// without naming it; the user answers in the app and the wait returns the
// answer.
func TestAskContract(t *testing.T) {
	e := captest.New(t, &testDB)
	project, err := e.REST.CreateProject(t.Context(), "App")
	if err != nil {
		t.Fatal(err)
	}
	task, err := e.REST.CreateTask(t.Context(), client.CreateTask{Title: "Deploy", Prompt: "p", ProjectID: project.ID})
	if err != nil {
		t.Fatal(err)
	}
	caller := map[string]any{"connectionId": dbtest.T3Connection, "externalSessionId": "th-1"}
	asAgent := func(args ...string) []string {
		return append(args, "--caller-connection", fmt.Sprint(dbtest.T3Connection), "--caller-session", "th-1")
	}
	captest.StageJSON[client.TaskClaim](e, "", "", asAgent("task", "claim", fmt.Sprint(task.ID))...)
	answer := func(question int64, text string) {
		t.Helper()
		res, err := http.Post(fmt.Sprintf("%s/api/tasks/%d/requests/q%d", e.REST.BaseURL, task.ID, question), "application/json", strings.NewReader(fmt.Sprintf(`{"text":%q}`, text)))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("answer: %d", res.StatusCode)
		}
	}

	// CLI: the session's task is the default.
	asked := captest.StageJSON[client.TaskReport](e, "", "Which region?", asAgent("ask", "user", "--question", "-", "--option", "eu", "--option", "us")...)
	if asked.Task.ID != task.ID || asked.Task.State != contract.StateNeedsInput || asked.Question == nil || asked.Question.Question != "Which region?" || len(asked.Question.Options) != 2 {
		t.Fatalf("ask user %+v", asked)
	}
	first := asked.Question.ID
	if code, out, _ := e.Stage("", "", asAgent("ask", "wait", fmt.Sprint(first), "--wait", "1s")...); code != 3 || !strings.Contains(out, "Timed out") {
		t.Errorf("wait on a pending question: %d %s", code, out)
	}
	answer(first, "eu")
	if code, out, stderr := e.Stage("", "", asAgent("ask", "wait", fmt.Sprint(first))...); code != 0 || strings.TrimSpace(out) != "eu" {
		t.Errorf("wait: %d %q %s", code, out, stderr)
	}
	// stage task ask is the same question: asked again, it replays.
	if code, out, stderr := e.Stage("", "", asAgent("task", "ask", fmt.Sprint(task.ID), "--question", "Which region?", "--option", "eu", "--option", "us", "--wait")...); code != 0 || strings.TrimSpace(out) != "eu" {
		t.Errorf("task ask --wait: %d %q %s", code, out, stderr)
	}

	// MCP, as the same session.
	asked = captest.Tool[client.TaskReport](e, "ask_user", map[string]any{"question": "Ship today?", "requestId": "q-2", "callerSession": caller})
	if asked.Task.ID != task.ID || asked.Question == nil {
		t.Fatalf("ask_user %+v", asked)
	}
	answer(asked.Question.ID, "yes")
	waited := captest.Tool[capability.WaitOut](e, "ask_wait", map[string]any{"questionId": asked.Question.ID, "taskId": task.ID})
	if !waited.Reached || waited.Question == nil || waited.Question.Answer == nil || *waited.Question.Answer != "yes" {
		t.Errorf("ask_wait %+v", waited)
	}

	// A withdrawn question is no answer.
	asked = captest.Tool[client.TaskReport](e, "ask_user", map[string]any{"taskId": task.ID, "question": "Anything else?", "requestId": "q-3", "callerSession": caller})
	captest.StageJSON[client.TaskReport](e, "", "", asAgent("task", "complete", fmt.Sprint(task.ID), "--summary", "Shipped.")...)
	withdrawn := fmt.Sprint(asked.Question.ID)

	if msg := e.Call("ask_user", map[string]any{"question": "Who am I?", "requestId": "q-4"}, nil); !strings.Contains(msg, "pass the task id") {
		t.Errorf("ask_user without a session or task: %q", msg)
	}
	e.Commands([]captest.Command{
		{Args: []string{"ask", "wait", withdrawn, "--task", fmt.Sprint(task.ID)}, Code: 1, Want: "was not answered"},
		{Args: []string{"ask", "user", "--question", "Who am I?"}, Code: 1, Want: "pass the task id"},
		{Args: []string{"ask", "user"}, Code: 2, Want: "--question is required"},
		{Args: []string{"task", "ask", fmt.Sprint(task.ID)}, Code: 2, Want: "--question is required"},
		{Args: []string{"ask"}, Code: 2, Want: "want user or wait"},
		{Args: []string{"ask", "--help"}, Want: "stage ask wait QUESTION_ID"},
	})
}
