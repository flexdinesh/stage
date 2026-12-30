package storetest

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Agent questions (ADR 0016 "Agent questions").

func init() {
	register("AgentAskAndAnswer", caseAgentAskAndAnswer)
	register("AgentAskGates", caseAgentAskGates)
	register("AgentQuestionWithdrawn", caseAgentQuestionWithdrawn)
	register("AgentInboxMessages", caseAgentInboxMessages)
	register("AgentAskFromLaunchedSession", caseAgentAskFromLaunchedSession)
}

func ask(question, requestID string, options ...string) db.ReportInput {
	return db.ReportInput{State: db.StateNeedsInput, Question: question, Options: options, RequestID: requestID}
}

// asPerson is ctx as a person (personal access).
func asPerson(ctx context.Context) context.Context {
	return db.WithAttribution(ctx, db.Attribution{Actor: store.Actor{Kind: "personal"}})
}

// caseAgentAskAndAnswer: a needs_input report asks a question (a task note,
// needs_input, claim open); it replays; a person's answer is stored, noted
// and moves the task back to running; the inbox lists both.
func caseAgentAskAndAnswer(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-ask")
	task := mustTask(t, s, ctx, p.ID, "work", nil)
	caller := session("asker")
	agent := asAgent(ctx, &caller)
	mustClaim(t, s, agent, task.ID)

	in := ask("Which database?", "ask-1", "SQLite", "Postgres")
	res, err := s.ReportTask(agent, task.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	q := res.Question
	if q == nil || !q.Pending() || q.Question != "Which database?" || len(q.Options) != 2 || q.AskedBy != "agent" || q.RequestID != "ask-1" {
		t.Fatalf("question %+v", q)
	}
	got := res.Task
	if got.State != db.StateNeedsInput || got.AgentRun == nil || !got.AgentRun.Active || res.Change == nil || !res.Change.Changed {
		t.Fatalf("asked: state %s agentRun %+v change %+v", got.State, got.AgentRun, res.Change)
	}
	replay, err := s.ReportTask(agent, task.ID, in)
	if err != nil || !replay.Replayed || replay.Question == nil || replay.Question.ID != q.ID {
		t.Fatalf("replay %+v %v", replay, err)
	}
	if _, err := s.ReportTask(agent, task.ID, ask("Other?", "ask-1")); err == nil || !strings.Contains(err.Error(), "requestId") {
		t.Fatalf("replay with other content: %v", err)
	}
	pending, err := s.PendingQuestion(ctx, task.ID)
	if err != nil || pending.ID != q.ID {
		t.Fatalf("pending %+v %v", pending, err)
	}

	person := asPerson(ctx)
	if _, err := s.AnswerQuestion(person, task.ID, q.ID, "  ", nil); err == nil {
		t.Fatal("accepted a blank answer")
	}
	stale := got.StateRevision - 1
	var lost *db.AlreadyAnsweredError
	if _, err := s.AnswerQuestion(person, task.ID, q.ID, "Postgres", &stale); !errors.As(err, &lost) {
		t.Fatalf("stale guarded answer: %v", err)
	}
	expected := got.StateRevision
	ans, err := s.AnswerQuestion(person, task.ID, q.ID, "Postgres", &expected)
	if err != nil {
		t.Fatal(err)
	}
	if ans.Task.State != db.StateRunning || ans.Change == nil || !ans.Task.AgentRun.Active {
		t.Fatalf("answered: %s %+v", ans.Task.State, ans.Change)
	}
	if _, err := s.AnswerQuestion(person, task.ID, q.ID, "SQLite", nil); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("second answer: %v", err)
	}
	if _, err := s.AnswerQuestion(person, task.ID, q.ID, "SQLite", &expected); !errors.As(err, &lost) {
		t.Fatalf("second guarded answer: %v", err)
	}
	if _, err := s.PendingQuestion(ctx, task.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("pending after answer: %v", err)
	}

	got, err = s.GetTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	inbox, err := s.AgentInbox(ctx, got)
	if err != nil || inbox == nil || len(inbox.Questions) != 1 || len(inbox.Messages) != 0 {
		t.Fatalf("inbox %+v %v", inbox, err)
	}
	a := inbox.Questions[0]
	if a.Answer == nil || *a.Answer != "Postgres" || a.AnsweredBy == nil || *a.AnsweredBy != "user" || a.AnsweredAt == nil || a.Pending() {
		t.Fatalf("answered question %+v", a)
	}
	page, err := s.ReadJournal(ctx, db.JournalOwner{TaskID: &task.ID}, db.JournalQuery{Kind: "notes"})
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, e := range page.Entries {
		texts = append(texts, e.Text)
	}
	joined := strings.Join(texts, "|")
	if !strings.Contains(joined, "Question: Which database?\nOptions:\n- SQLite\n- Postgres") || !strings.Contains(joined, "Answer: Postgres") {
		t.Fatalf("notes %q", texts)
	}
	events, err := s.TaskEvents(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	var details []string
	for _, e := range events {
		details = append(details, e.Detail)
	}
	if d := strings.Join(details, "|"); !strings.Contains(d, "asked by agent: Which database?") || !strings.Contains(d, "answered by you") {
		t.Fatalf("events %v", details)
	}

	// A second question after the answer; a done report then completes.
	if _, err := s.ReportTask(agent, task.ID, ask("Ship it?", "ask-2")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReportTask(agent, task.ID, done("Shipped.", "done-1")); err != nil {
		t.Fatal(err)
	}
}

// caseAgentAskGates: one pending question per task; asking validates its
// input, takes a running task over like a report, refuses backlog and done
// work, and an ask's requestId cannot be reused by a report.
func caseAgentAskGates(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-ask-gates")
	agent := asAgent(ctx, nil)
	task := mustTask(t, s, ctx, p.ID, "work", nil)

	if _, err := s.ReportTask(agent, task.ID, ask("Early?", "early")); err == nil || !strings.Contains(err.Error(), "Claim it first") {
		t.Fatalf("ask on backlog: %v", err)
	}
	mustClaim(t, s, agent, task.ID)
	for name, in := range map[string]db.ReportInput{
		"blank":     ask(" ", "x"),
		"summary":   {State: db.StateNeedsInput, Question: "Q?", Summary: "s", RequestID: "x"},
		"dup":       ask("Q?", "x", "A", "A"),
		"padded":    ask("Q?", "x", " A"),
		"too many":  ask("Q?", "x", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"),
		"done+q":    {State: db.StateDone, Summary: "s", Question: "Q?", RequestID: "x"},
		"no reqid":  {State: db.StateNeedsInput, Question: "Q?"},
		"bad state": {State: db.StateRunning, Question: "Q?", RequestID: "x"},
	} {
		var invalid *db.InvalidError
		if _, err := s.ReportTask(agent, task.ID, in); !errors.As(err, &invalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := s.ReportTask(agent, task.ID, ask("First?", "q1")); err != nil {
		t.Fatal(err)
	}
	var conflict *db.ConflictError
	if _, err := s.ReportTask(agent, task.ID, ask("Second?", "q2")); !errors.As(err, &conflict) || conflict.Code != "question_pending" {
		t.Fatalf("second pending: %v", err)
	}
	if _, err := s.ReportTask(agent, task.ID, done("Done.", "q1")); err == nil || !strings.Contains(err.Error(), "requestId") {
		t.Fatalf("report reusing an ask's requestId: %v", err)
	}

	// A Stage-launched running task: asking takes its session over.
	launched := mustTask(t, s, ctx, p.ID, "launched", nil)
	launch(t, s, ctx, launched.ID, "launched-session", db.StateRunning)
	res, err := s.ReportTask(agent, launched.ID, ask("Continue?", "take"))
	if err != nil || res.Task.State != db.StateNeedsInput || res.Task.AgentRun == nil || !res.Task.AgentRun.TookOver || !res.Task.AgentRun.Active {
		t.Fatalf("takeover ask: %+v %v", res.Task.AgentRun, err)
	}

	// Done work: report it instead.
	finished := mustTask(t, s, ctx, p.ID, "finished", nil)
	launch(t, s, ctx, finished.ID, "finished-session", db.StateDone)
	if _, err := s.ReportTask(agent, finished.ID, ask("Anything else?", "late")); err == nil || !strings.Contains(err.Error(), "already finished") {
		t.Fatalf("ask on done work: %v", err)
	}
}

// caseAgentQuestionWithdrawn: a report or release withdraws a pending
// question; answering it is then not found.
func caseAgentQuestionWithdrawn(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-withdrawn")
	agent := asAgent(ctx, nil)

	reported := mustTask(t, s, ctx, p.ID, "reported", nil)
	mustClaim(t, s, agent, reported.ID)
	res, err := s.ReportTask(agent, reported.ID, ask("Which?", "r-ask"))
	if err != nil {
		t.Fatal(err)
	}
	failed, err := s.ReportTask(agent, reported.ID, db.ReportInput{State: db.StateFailed, Reason: "Blocked.", RequestID: "r-fail"})
	if err != nil || failed.Task.State != db.StateFailed {
		t.Fatalf("failed report: %v", err)
	}
	inbox, err := s.AgentInbox(ctx, failed.Task)
	if err != nil || inbox == nil || len(inbox.Questions) != 1 {
		t.Fatalf("inbox after report %+v %v", inbox, err)
	}
	if q := inbox.Questions[0]; q.CloseReason == nil || *q.CloseReason != store.QuestionReported || q.ClosedAt == nil {
		t.Fatalf("reported question %+v", q)
	}
	if _, err := s.AnswerQuestion(asPerson(ctx), reported.ID, res.Question.ID, "Late", nil); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("answer after report: %v", err)
	}

	released := mustTask(t, s, ctx, p.ID, "released", nil)
	mustClaim(t, s, agent, released.ID)
	res, err = s.ReportTask(agent, released.ID, ask("Which?", "rel-ask"))
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := s.ReleaseTask(ctx, released.ID)
	if err != nil || got.State != db.StateBacklog {
		t.Fatalf("release: %v", err)
	}
	if inbox, err := s.AgentInbox(ctx, got); err != nil || inbox != nil {
		t.Fatalf("inbox after release %+v %v", inbox, err)
	}
	if _, err := s.PendingQuestion(ctx, released.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("pending after release: %v", err)
	}
	// A new claim asks again (the old question is closed).
	mustClaim(t, s, agent, released.ID)
	again, err := s.ReportTask(agent, released.ID, ask("Which, again?", "rel-ask-2"))
	if err != nil || again.Question.ID == res.Question.ID {
		t.Fatalf("ask after release: %v", err)
	}
}

// caseAgentInboxMessages: notes a person adds under the claim are
// messages; the agent's own notes (question notes excluded) are notes;
// answers and notes from before the claim are neither.
func caseAgentInboxMessages(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-inbox")
	agent := asAgent(ctx, nil)
	person := asPerson(ctx)
	task := mustTask(t, s, ctx, p.ID, "work", nil)
	owner := db.JournalOwner{TaskID: &task.ID}
	if _, err := s.AppendNote(person, owner, db.AppendNoteInput{Text: "Before the claim", RequestID: "before"}); err != nil {
		t.Fatal(err)
	}
	mustClaim(t, s, agent, task.ID)
	progress, err := s.AppendNote(agent, owner, db.AppendNoteInput{Text: "Agent progress", Category: "finding", RequestID: "progress"})
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.AppendNote(person, owner, db.AppendNoteInput{Text: "Use the staging DB", RequestID: "m1"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.ReportTask(agent, task.ID, ask("Which?", "ask"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AnswerQuestion(person, task.ID, res.Question.ID, "Staging", nil); err != nil {
		t.Fatal(err)
	}
	second, err := s.AppendNote(person, owner, db.AppendNoteInput{Text: "Also update docs", RequestID: "m2"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	inbox, err := s.AgentInbox(ctx, got)
	if err != nil || inbox == nil {
		t.Fatalf("inbox %v", err)
	}
	if len(inbox.Messages) != 2 || inbox.Messages[0].ID != first.ID || inbox.Messages[1].ID != second.ID || inbox.Messages[1].Text != "Also update docs" {
		t.Fatalf("messages %+v", inbox.Messages)
	}
	if len(inbox.Notes) != 1 || inbox.Notes[0].ID != progress.ID || inbox.Notes[0].Category != "finding" || inbox.Notes[0].Text != "Agent progress" {
		t.Fatalf("notes %+v", inbox.Notes)
	}
	plain := mustTask(t, s, ctx, p.ID, "plain", nil)
	if inbox, err := s.AgentInbox(ctx, plain); err != nil || inbox != nil {
		t.Fatalf("inbox without a claim %+v %v", inbox, err)
	}
}

// caseAgentAskFromLaunchedSession: the session Stage launched for a task
// asks through its harness, not report_task (ADR 0016 "Agent questions"):
// no question, no takeover. Once it claims the task it may ask.
func caseAgentAskFromLaunchedSession(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-ask-self")
	task := mustTask(t, s, ctx, p.ID, "self", nil)
	launch(t, s, ctx, task.ID, "self-session", db.StateRunning)
	own := asAgent(ctx, &db.SessionRef{ConnectionID: s.ActiveID(db.LocalMachine, "t3"), ExternalSessionID: "self-session"})
	var conflict *db.ConflictError
	if _, err := s.ReportTask(own, task.ID, ask("Which?", "self-ask")); !errors.As(err, &conflict) || conflict.Code != "self_session_question" {
		t.Fatalf("ask from the launched session: %v", err)
	}
	got, err := s.GetTask(ctx, task.ID)
	if err != nil || got.State != db.StateRunning || got.AgentRun != nil {
		t.Fatalf("refused ask changed the task: %+v %v", got, err)
	}
	mustClaim(t, s, own, task.ID)
	if res, err := s.ReportTask(own, task.ID, ask("Which?", "self-ask")); err != nil || res.Question == nil || res.Task.State != db.StateNeedsInput {
		t.Fatalf("ask after claiming: %+v %v", res, err)
	}
}
