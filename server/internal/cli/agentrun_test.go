package cli_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/agenttools"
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

// TestNextCommands: stage next lists ready work and refuses a caller with
// no scope; --claim takes the next task exclusively; another session's
// claim is refused naming the holder; tree next prints ready briefs; task
// ls marks the claim (ADR 0025).
func TestNextCommands(t *testing.T) {
	h := newHarness(t)
	h.project("/w/cli-next")
	add := func(args ...string) client.Task {
		t.Helper()
		code, stdout, stderr := h.run("", append([]string{"task", "add", "--project", "1", "--connection", "1", "--json"}, args...)...)
		if code != 0 {
			t.Fatalf("add %v: %s", args, stderr)
		}
		return decode[client.Task](t, stdout)
	}
	solo := add("--title", "solo", "--prompt", "pull me", "--run-by", "agent")
	root := add("--title", "root", "--prompt", "root work")
	member := add("--title", "member", "--prompt", "member work", "--needs", fmt.Sprint(root.ID))
	tree := fmt.Sprint(*member.TreeID)

	if code, _, stderr := h.run("", "next"); code == 0 || !strings.Contains(stderr, "project") {
		t.Fatalf("next without scope: %d %s", code, stderr)
	}
	code, stdout, stderr := h.run("", "next", "--project", "1")
	if code != 0 || !strings.Contains(stdout, "solo") || strings.Contains(stdout, "root") {
		t.Fatalf("next --project: %d %s %s", code, stdout, stderr)
	}
	if code, _, stderr := h.run("", "next", "--all", "--project", "1"); code != 2 {
		t.Fatalf("next --all --project: %d %s", code, stderr)
	}
	if code, _, stderr := h.run("", "next", "--all", "--shared"); code != 2 {
		t.Fatalf("next --shared without --claim: %d %s", code, stderr)
	}

	if code, stdout, stderr := h.run("", "tree", "edit", tree, "--run-by", "agent"); code != 0 {
		t.Fatalf("tree edit: %d %s %s", code, stdout, stderr)
	}
	code, stdout, stderr = h.run("", "tree", "next", tree)
	if code != 0 || !strings.Contains(stdout, "root work") || !strings.Contains(stdout, fmt.Sprintf(`<stage-ready task="%d">`, root.ID)) || strings.Contains(stdout, "member work") {
		t.Fatalf("tree next: %d %s %s", code, stdout, stderr)
	}

	h.caller = agentctx.Caller{Session: &db.SessionRef{ConnectionID: 1, ExternalSessionID: "cli-a"}}
	code, stdout, stderr = h.run("", "next", "--all", "--claim", "--json")
	next := decode[agenttools.ClaimNextOut](t, stdout)
	if code != 0 || next.Task == nil || next.Task.ID != solo.ID || next.Task.AgentRun == nil || !next.Task.AgentRun.Exclusive {
		t.Fatalf("next --claim: %d %s %s", code, stdout, stderr)
	}
	if code, stdout, _ := h.run("", "task", "ls", "--project", "1"); code != 0 || !strings.Contains(stdout, "running (agent)") {
		t.Fatalf("task ls marks the claim: %s", stdout)
	}
	if code, stdout, _ := h.run("", "task", "ls", "--project", "1", "--readiness", "ready"); code != 0 || !strings.Contains(stdout, "root") || strings.Contains(stdout, "solo") {
		t.Fatalf("task ls --readiness ready: %s", stdout)
	}
	h.caller = agentctx.Caller{Session: &db.SessionRef{ConnectionID: 1, ExternalSessionID: "cli-b"}}
	if code, _, stderr := h.run("", "task", "claim", fmt.Sprint(solo.ID)); code == 0 || !strings.Contains(stderr, "session cli-a") {
		t.Fatalf("claim held by another session: %d %s", code, stderr)
	}
	if code, _, stderr := h.run("", "task", "claim", fmt.Sprint(solo.ID), "--shared"); code == 0 || !strings.Contains(stderr, "release_task") {
		t.Fatalf("shared claim on an exclusive claim: %d %s", code, stderr)
	}
}

// task show --brief prints the pickup brief; task show prints an agent-run
// task's latest note.
func TestTaskShowBriefAndLastNote(t *testing.T) {
	h := newHarness(t)
	h.project("/w/cli-pickup")
	h.caller = agentctx.Caller{Cwd: "/w/cli-pickup"}
	code, stdout, stderr := h.run("", "task", "add", "--project", "1", "--title", "pickup", "--prompt", "port the parser", "--json")
	if code != 0 {
		t.Fatalf("add: %s", stderr)
	}
	id := fmt.Sprint(decode[client.Task](t, stdout).ID)
	code, stdout, stderr = h.run("", "task", "show", id, "--brief")
	if code != 0 || !strings.Contains(stdout, `<stage-pickup task="`+id+`">`) || !strings.Contains(stdout, "port the parser") {
		t.Fatalf("task show --brief: %d %s %s", code, stdout, stderr)
	}
	if code, stdout, _ := h.run("", "task", "show", id); code != 0 || strings.Contains(stdout, "<stage-pickup") {
		t.Fatalf("task show without --brief printed a brief: %s", stdout)
	}
	if code, _, stderr := h.run("", "task", "claim", id); code != 0 {
		t.Fatalf("claim: %s", stderr)
	}
	if code, _, stderr := h.run("", "task", "notes", id, "add", "--text", "Parser **ported**"); code != 0 {
		t.Fatalf("note: %s", stderr)
	}
	if code, stdout, _ := h.run("", "task", "show", id); code != 0 || !strings.Contains(stdout, "  last note Parser ported (") {
		t.Fatalf("task show lacks the last note: %s", stdout)
	}
}

// TestReporterFlags: claim, attach and done take the reporter flags; done
// takes --commit and --link LABEL=URL, which become accepted evidence; task
// show prints who works the claim (ADR 0016 "Reporters, sessions and
// evidence").
func TestReporterFlags(t *testing.T) {
	h := newHarness(t)
	h.project("/w/cli-reporters")
	h.caller = agentctx.Caller{Cwd: "/w/cli-reporters"}
	code, stdout, stderr := h.run("", "task", "add", "--project", "1", "--title", "work", "--json")
	if code != 0 {
		t.Fatalf("add: %s", stderr)
	}
	id := fmt.Sprint(decode[client.Task](t, stdout).ID)
	if code, _, stderr := h.run("", "task", "add", "--project", "1", "--title", "x", "--as", "me"); code == 0 || !strings.Contains(stderr, "apply with --claim") {
		t.Fatalf("reporter without --claim: %d %s", code, stderr)
	}
	code, stdout, stderr = h.run("", "task", "claim", id, "--as", "Fix login", "--harness", "Claude Desktop", "--session-url", "https://claude.ai/chat/1", "--json")
	claim := decode[client.TaskClaim](t, stdout)
	if code != 0 || claim.Task.AgentRun.Reporter == nil || claim.Task.AgentRun.Reporter.Harness != "Claude Desktop" {
		t.Fatalf("claim: %d %s %s", code, stdout, stderr)
	}
	code, stdout, stderr = h.run("", "task", "attach", id, "--as", "tests", "--caller-connection", "1", "--caller-session", "sub-1")
	if code != 0 || !strings.Contains(stdout, "Listed on task") {
		t.Fatalf("attach: %d %s %s", code, stdout, stderr)
	}
	code, stdout, _ = h.run("", "task", "show", id)
	if code != 0 || !strings.Contains(stdout, "claimed by user (Fix login (Claude Desktop) https://claude.ai/chat/1, exclusive)") ||
		!strings.Contains(stdout, "also working: tests, connection 1 session sub-1 (user)") {
		t.Fatalf("task show: %s", stdout)
	}
	if code, _, stderr := h.run("", "task", "complete", id, "--summary", "s", "--link", "no-url"); code == 0 || !strings.Contains(stderr, "LABEL=URL") {
		t.Fatalf("malformed --link: %d %s", code, stderr)
	}
	code, stdout, stderr = h.run("", "task", "complete", id, "--summary", "Fixed.", "--commit", "abc1234", "--link", "CI run=https://ci.example/1?a=b", "--json")
	if report := decode[client.TaskReport](t, stdout); code != 0 || report.AcceptanceID == nil {
		t.Fatalf("done: %d %s %s", code, stdout, stderr)
	}
	code, stdout, _ = h.run("", "task", "show", id, "--json")
	detail := decode[client.TaskDetail](t, stdout)
	if code != 0 || len(detail.Acceptances) != 1 {
		t.Fatalf("task show --json: %s", stdout)
	}
	ev := detail.Acceptances[0].Evidence
	if ev.Commit == nil || *ev.Commit != "abc1234" || len(ev.Links) != 1 || ev.Links[0] != (db.ReportLink{Label: "CI run", URL: "https://ci.example/1?a=b"}) ||
		ev.Reporter == nil || ev.Reporter.Label != "Fix login" {
		t.Fatalf("evidence %+v", ev)
	}
}
