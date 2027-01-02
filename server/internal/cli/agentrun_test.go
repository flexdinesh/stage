package cli_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
)

// TestTaskAsk: an agent asks the user on a claimed task, reads it with task
// requests, the user answers, and wait --question and ask --wait
// print the answer (ADR 0016 "Agent questions").
func TestTaskAsk(t *testing.T) {
	h := newHarness(t)
	h.project("/w/cli-ask")
	h.caller = agentctx.Caller{Cwd: "/w/cli-ask"}
	code, stdout, stderr := h.run("", "task", "add", "--project", "1", "--connection", "1", "--title", "ask", "--json")
	if code != 0 {
		t.Fatalf("add: %s", stderr)
	}
	id := fmt.Sprint(decode[client.Task](t, stdout).ID)
	if code, _, stderr := h.run("", "task", "claim", id); code != 0 {
		t.Fatalf("claim: %s", stderr)
	}
	if code, _, stderr := h.run("", "task", "ask", id); code != 2 || !strings.Contains(stderr, "--question") {
		t.Fatalf("ask without --question: %d %s", code, stderr)
	}
	args := []string{"task", "ask", id, "--question", "Which region?", "--option", "eu", "--option", "us"}
	code, stdout, stderr = h.run("", append(args, "--json")...)
	asked := decode[client.TaskReport](t, stdout)
	if code != 0 || asked.Question == nil || asked.Task.State != db.StateNeedsInput || len(asked.Question.Options) != 2 {
		t.Fatalf("ask: %d %s %s", code, stdout, stderr)
	}
	qid := fmt.Sprint(asked.Question.ID)
	if code, stdout, _ := h.run("", "task", "show", id); code != 0 || !strings.Contains(stdout, "question "+qid+"  pending  Which region?") {
		t.Fatalf("show lacks the pending question: %s", stdout)
	}
	if code, stdout, _ := h.run("", "task", "wait", id, "--question", qid, "--timeout", "1s"); code != 3 || !strings.Contains(stdout, "Timed out") {
		t.Fatalf("wait on a pending question: %d %s", code, stdout)
	}
	if code, stdout, _ := h.run("", "task", "requests", id); code != 0 || !strings.Contains(stdout, "Which region?") {
		t.Fatalf("requests lacks the question: %s", stdout)
	}
	// The user answers in the app (a human route).
	if _, err := h.store.AnswerQuestion(t.Context(), asked.Task.ID, asked.Question.ID, "eu", nil); err != nil {
		t.Fatal(err)
	}
	code, stdout, _ = h.run("", "task", "wait", id, "--question", qid, "--json")
	if out := decode[struct {
		Reached  bool              `json:"reached"`
		Question *db.AgentQuestion `json:"question"`
	}](t, stdout); code != 0 || !out.Reached || out.Question == nil || out.Question.Answer == nil || *out.Question.Answer != "eu" {
		t.Fatalf("wait --question: %d %s", code, stdout)
	}
	// The same ask replays; with --wait it prints the answer.
	if code, stdout, stderr := h.run("", append(args, "--wait")...); code != 0 || strings.TrimSpace(stdout) != "eu" {
		t.Fatalf("ask --wait replay: %d %q %s", code, stdout, stderr)
	}
}
