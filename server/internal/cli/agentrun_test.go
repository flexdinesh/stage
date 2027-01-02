package cli_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
)

// TestAgentRunCommands: an agent reads a tree brief, claims the tree and
// its members, reports them done or failed and releases claims (ADR 0016).
func TestAgentRunCommands(t *testing.T) {
	h := newHarness(t)
	h.project("/w/cli-agent-run")
	h.caller = agentctx.Caller{Cwd: "/w/cli-agent-run"}
	add := func(args ...string) client.Task {
		t.Helper()
		code, stdout, stderr := h.run("", append([]string{"task", "add", "--project", "1", "--connection", "1", "--json"}, args...)...)
		if code != 0 {
			t.Fatalf("add %v: %s", args, stderr)
		}
		return decode[client.Task](t, stdout)
	}
	a := add("--title", "a", "--prompt", "build a")
	b := add("--title", "b", "--prompt", "build b", "--needs", fmt.Sprint(a.ID))
	tree := fmt.Sprint(*b.TreeID)

	code, stdout, stderr := h.run("", "tree", "show", tree, "--brief")
	if code != 0 || !strings.Contains(stdout, "<stage-tree id=\""+tree+"\">") || !strings.Contains(stdout, "Level 1") || !strings.Contains(stdout, "build b") {
		t.Fatalf("tree show --brief: %d %s %s", code, stdout, stderr)
	}
	if code, stdout, _ := h.run("", "tree", "show", tree); code != 0 || strings.Contains(stdout, "<stage-tree") {
		t.Fatalf("tree show without --brief printed a brief: %s", stdout)
	}

	if code, stdout, stderr := h.run("", "tree", "claim", tree); code == 0 {
		t.Fatalf("tree claim still exists: %s %s", stdout, stderr)
	}
	code, stdout, stderr = h.run("", "tree", "edit", tree, "--run-by", "agent")
	if code != 0 {
		t.Fatalf("tree edit --run-by agent: %d %s %s", code, stdout, stderr)
	}
	if code, stdout, _ := h.run("", "tree", "show", tree); code != 0 || !strings.Contains(stdout, "(run by agent)") {
		t.Fatalf("tree show of an agent-run tree: %s", stdout)
	}

	code, stdout, stderr = h.run("", "task", "claim", fmt.Sprint(a.ID))
	if code != 0 || !strings.Contains(stdout, "Claimed task") || !strings.Contains(stdout, "build a") || !strings.Contains(stdout, "task complete") {
		t.Fatalf("task claim: %d %s %s", code, stdout, stderr)
	}
	code, stdout, _ = h.run("", "task", "claim", fmt.Sprint(a.ID), "--json")
	if claim := decode[client.TaskClaim](t, stdout); code != 0 || claim.Created || claim.Task.State != db.StateRunning {
		t.Fatalf("second claim: %s", stdout)
	}

	code, stdout, stderr = h.run("Built a.\n", "task", "complete", fmt.Sprint(a.ID), "--summary", "-", "--branch", "feat/a", "--pr", "https://example.com/pr/1", "--json")
	report := decode[client.TaskReport](t, stdout)
	if code != 0 || report.AcceptanceID == nil || report.Task.AcceptanceID == nil || report.Replayed {
		t.Fatalf("task done: %d %s %s", code, stdout, stderr)
	}
	// The same command replays: the default request id derives from it.
	code, stdout, _ = h.run("Built a.\n", "task", "complete", fmt.Sprint(a.ID), "--summary", "-", "--branch", "feat/a", "--pr", "https://example.com/pr/1", "--json")
	if again := decode[client.TaskReport](t, stdout); code != 0 || !again.Replayed {
		t.Fatalf("task done replay: %s", stdout)
	}

	// b's brief carries a's accepted result as its handoff.
	code, stdout, stderr = h.run("", "task", "claim", fmt.Sprint(b.ID))
	if code != 0 || !strings.Contains(stdout, "Built a.") {
		t.Fatalf("claim b brief lacks the handoff: %d %s %s", code, stdout, stderr)
	}
	code, stdout, stderr = h.run("", "task", "fail", fmt.Sprint(b.ID), "--reason", "tests fail", "--json")
	if failed := decode[client.TaskReport](t, stdout); code != 0 || failed.Task.State != db.StateFailed || failed.AcceptanceID != nil {
		t.Fatalf("task fail: %d %s %s", code, stdout, stderr)
	}
	if code, _, stderr := h.run("", "task", "fail", fmt.Sprint(b.ID)); code != 2 || !strings.Contains(stderr, "--reason") {
		t.Fatalf("fail without --reason: %d %s", code, stderr)
	}
	if code, _, stderr := h.run("", "task", "complete", fmt.Sprint(b.ID)); code != 2 || !strings.Contains(stderr, "--summary") {
		t.Fatalf("done without --summary: %d %s", code, stderr)
	}

	// Discarding the failed run moves b back to backlog, held.
	code, stdout, stderr = h.run("", "task", "discard-run", fmt.Sprint(b.ID), "--json")
	if discarded := decode[client.TaskDiscard](t, stdout); code != 0 || discarded.Task.State != db.StateBacklog || discarded.Task.RunDiscardedAt == nil || discarded.Replayed {
		t.Fatalf("task discard-run: %d %s %s", code, stdout, stderr)
	}
	if code, stdout, _ := h.run("", "task", "discard-run", fmt.Sprint(b.ID)); code != 0 || !strings.Contains(stdout, "already discarded") {
		t.Fatalf("discard-run replay: %d %s", code, stdout)
	}

	h.run("", "task", "claim", fmt.Sprint(b.ID))
	code, stdout, stderr = h.run("", "task", "release", fmt.Sprint(b.ID), "--json")
	if released := decode[client.Task](t, stdout); code != 0 || released.State != db.StateBacklog || released.AgentRun != nil {
		t.Fatalf("task release: %d %s %s", code, stdout, stderr)
	}
}

// TestSelfReportCommands: the launched session reports its own task with
// task done: no takeover; reported again once completed, it only records
// the summary.
func TestSelfReportCommands(t *testing.T) {
	h := newHarness(t)
	p := h.project("/w/cli-self-report")
	h.caller = agentctx.Caller{Cwd: "/w/cli-self-report"}
	code, stdout, stderr := h.run("", "task", "add", "--project", fmt.Sprint(p.ID), "--connection", "1", "--workspace-id", h.workspaceID(p), "--title", "launched", "--prompt", "p", "--start", "--json")
	if code != 0 {
		t.Fatalf("task add --start: %d %s %s", code, stdout, stderr)
	}
	task := decode[client.Task](t, stdout)
	if task.ExternalSessionID == nil {
		t.Fatalf("task add --start: %d %s %s", code, stdout, stderr)
	}
	h.caller = agentctx.Caller{Session: t3Session(*task.ExternalSessionID)}
	id := fmt.Sprint(task.ID)
	code, stdout, stderr = h.run("", "task", "complete", id, "--summary", "shipped", "--json")
	report := decode[client.TaskReport](t, stdout)
	if code != 0 || report.AcceptanceID == nil || report.Task.AgentRun != nil {
		t.Fatalf("self-report: %d %s %s", code, stdout, stderr)
	}
	code, stdout, stderr = h.run("", "task", "complete", id, "--summary", "follow-up shipped")
	if code != 0 || !strings.Contains(stdout, "already completed, so this replaced its accepted result") {
		t.Fatalf("late self-report: %d %s %s", code, stdout, stderr)
	}
}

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
