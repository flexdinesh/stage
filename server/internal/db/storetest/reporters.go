package storetest

import (
	"errors"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
)

// Reporters, claim sessions and report evidence (ADR 0016 "Reporters,
// sessions and evidence").

func init() {
	register("AgentClaimReporterAndSessions", caseAgentClaimReporterAndSessions)
	register("AgentReportEvidence", caseAgentReportEvidence)
	register("AgentReporterValidation", caseAgentReporterValidation)
}

// caseAgentClaimReporterAndSessions: a claim records its reporter; other
// sessions attach (once per session, or per reporter with none) and count
// as working the task; a claim or report from someone not yet listed lists
// them; attaching needs an open claim and a session or reporter.
func caseAgentClaimReporterAndSessions(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-reporters")
	task := mustTask(t, s, ctx, p.ID, "work", nil)
	desktop := &db.Reporter{Label: "  Fix login ", Harness: "Claude Desktop", URL: "https://claude.ai/chat/1"}
	lead := asAgent(ctx, nil)

	r, err := s.ClaimTask(lead, task.ID, db.ClaimOptions{Exclusive: true, Reporter: desktop})
	if err != nil {
		t.Fatal(err)
	}
	run := r.Task.AgentRun
	if run == nil || run.Reporter == nil || *run.Reporter != (db.Reporter{Label: "Fix login", Harness: "Claude Desktop", URL: "https://claude.ai/chat/1"}) {
		t.Fatalf("claim reporter %+v", run)
	}
	if len(run.Sessions) != 0 {
		t.Fatalf("claimant listed as an attached session: %+v", run.Sessions)
	}

	// A subagent attaches with its session; a repeat updates its reporter,
	// and one with no reporter keeps it.
	sub := session("subagent-1")
	subCtx := asAgent(ctx, &sub)
	if _, err := s.AttachSession(subCtx, task.ID, &db.Reporter{Label: "tests"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AttachSession(subCtx, task.ID, &db.Reporter{Label: "tests and lint"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.AttachSession(subCtx, task.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	sessions := got.AgentRun.Sessions
	if len(sessions) != 1 || sessions[0].Session == nil || *sessions[0].Session != sub || sessions[0].Reporter == nil ||
		sessions[0].Reporter.Label != "tests and lint" || sessions[0].Actor != "agent" || sessions[0].AttachedAt.IsZero() {
		t.Fatalf("attached sessions %+v", sessions)
	}

	// A session-less reporter lists once.
	for range 2 {
		if _, err := s.AttachSession(lead, task.ID, &db.Reporter{Harness: "Cursor"}); err != nil {
			t.Fatal(err)
		}
	}
	got, err = s.GetTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(got.AgentRun.Sessions); n != 2 || got.AgentRun.Sessions[1].Session != nil || got.AgentRun.Sessions[1].Reporter.Harness != "Cursor" {
		t.Fatalf("session-less reporter listed %d times: %+v", n, got.AgentRun.Sessions)
	}

	// An attached session works the task: its context resolves it, and its
	// claim on the exclusive claim is its own.
	if owned, err := s.TaskByClaimSession(ctx, sub); err != nil || owned.ID != task.ID {
		t.Fatalf("attached session's task: %v %v", owned.ID, err)
	}
	if again, err := s.ClaimTask(subCtx, task.ID, db.ClaimOptions{Exclusive: true}); err != nil || again.Created {
		t.Fatalf("attached session's claim: %+v %v", again, err)
	}
	// Another session's claim on the exclusive claim stays refused.
	other := session("other-1")
	var held *db.ClaimHeldError
	if _, err := s.ClaimTask(asAgent(ctx, &other), task.ID, db.ClaimOptions{}); !errors.As(err, &held) || !strings.Contains(err.Error(), "claimed by an agent (Fix login (Claude Desktop) https://claude.ai/chat/1)") {
		t.Fatalf("other session's claim: %v", err)
	}

	if _, err := s.AttachSession(ctx, task.ID, nil); !isInvalid(err) {
		t.Fatalf("attach with no session or reporter: %v", err)
	}

	// A report from a session not yet listed lists it before the claim ends.
	reporter := session("reporter-1")
	res, err := s.ReportTask(asAgent(ctx, &reporter), task.ID, done("done", "report-1"))
	if err != nil {
		t.Fatal(err)
	}
	sessions = res.Task.AgentRun.Sessions
	if len(sessions) != 3 || sessions[2].Session == nil || *sessions[2].Session != reporter {
		t.Fatalf("report did not list its session: %+v", sessions)
	}
	if _, err := s.AttachSession(subCtx, task.ID, nil); conflictCode(err) != "" || err == nil || !strings.Contains(err.Error(), "not claimed") {
		t.Fatalf("attach after the claim ended: %v", err)
	}

	// A shared claim from another session lists it too.
	shared := mustTask(t, s, ctx, p.ID, "shared", nil)
	if _, err := s.ClaimTask(lead, shared.ID, db.ClaimOptions{}); err != nil {
		t.Fatal(err)
	}
	second := session("second-1")
	again, err := s.ClaimTask(asAgent(ctx, &second), shared.ID, db.ClaimOptions{Reporter: &db.Reporter{Label: "helper"}})
	if err != nil || again.Created {
		t.Fatalf("shared claim: %+v %v", again, err)
	}
	if ss := again.Task.AgentRun.Sessions; len(ss) != 1 || ss[0].Reporter == nil || ss[0].Reporter.Label != "helper" {
		t.Fatalf("shared claim not listed: %+v", ss)
	}
}

// caseAgentReportEvidence: a done report's commit, links and reporter
// become accepted evidence; a reporter-less report from the claimant
// records the claimant's reporter; a self-report lists nothing.
func caseAgentReportEvidence(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-evidence")
	task := mustTask(t, s, ctx, p.ID, "work", nil)
	caller := session("claimant-1")
	agent := asAgent(ctx, &caller)
	if _, err := s.ClaimTask(agent, task.ID, db.ClaimOptions{Exclusive: true, Reporter: &db.Reporter{Label: "Fix login", Harness: "Zed"}}); err != nil {
		t.Fatal(err)
	}
	in := done("Shipped.", "evidence-1")
	commit := " abc1234 "
	in.Commit = &commit
	in.Links = []db.ReportLink{{Label: "CI run", URL: "https://ci.example/1"}, {Label: " Deploy ", URL: "ssh://box/deploy"}}
	res, err := s.ReportTask(agent, task.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	e := currentAcceptance(t, s, ctx, res.Task).Evidence
	if e.Commit == nil || *e.Commit != "abc1234" || len(e.Links) != 2 || e.Links[1] != (db.ReportLink{Label: "Deploy", URL: "ssh://box/deploy"}) ||
		e.Reporter == nil || *e.Reporter != (db.Reporter{Label: "Fix login", Harness: "Zed"}) {
		t.Fatalf("evidence %+v", e)
	}
	if len(res.Task.AgentRun.Sessions) != 0 {
		t.Fatalf("claimant's report listed it again: %+v", res.Task.AgentRun.Sessions)
	}
	if replay, err := s.ReportTask(agent, task.ID, in); err != nil || !replay.Replayed {
		t.Fatalf("replay: %+v %v", replay, err)
	}

	// A report's own reporter wins over the claimant's.
	next := mustTask(t, s, ctx, p.ID, "next", nil)
	if _, err := s.ClaimTask(agent, next.ID, db.ClaimOptions{Exclusive: true, Reporter: &db.Reporter{Label: "old"}}); err != nil {
		t.Fatal(err)
	}
	in = done("Shipped.", "evidence-2")
	in.Reporter = &db.Reporter{Label: "new"}
	res, err = s.ReportTask(agent, next.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	if e := currentAcceptance(t, s, ctx, res.Task).Evidence; e.Reporter == nil || e.Reporter.Label != "new" {
		t.Fatalf("evidence reporter %+v", e.Reporter)
	}
	if res.Task.AgentRun.Reporter == nil || res.Task.AgentRun.Reporter.Label != "new" {
		t.Fatalf("claimant reporter not updated: %+v", res.Task.AgentRun.Reporter)
	}

	// A self-report is no claim on the work: it lists nothing.
	conn := s.ActiveID(db.LocalMachine, "t3")
	own := mustTask(t, s, ctx, p.ID, "own", nil)
	launch(t, s, ctx, own.ID, "own-session", db.StateRunning)
	self := asAgent(ctx, &db.SessionRef{ConnectionID: conn, ExternalSessionID: "own-session"})
	in = done("Shipped.", "self-1")
	in.Reporter = &db.Reporter{Harness: "T3 Code"}
	res, err = s.ReportTask(self, own.ID, in)
	if err != nil || res.Task.AgentRun != nil {
		t.Fatalf("self-report: %+v %v", res.Task.AgentRun, err)
	}
	if e := currentAcceptance(t, s, ctx, res.Task).Evidence; e.Reporter == nil || e.Reporter.Harness != "T3 Code" {
		t.Fatalf("self-report evidence reporter %+v", e.Reporter)
	}
}

// caseAgentReporterValidation: reporters and evidence are checked before
// anything is recorded.
func caseAgentReporterValidation(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-validate")
	task := mustTask(t, s, ctx, p.ID, "work", nil)
	agent := asAgent(ctx, nil)
	for name, r := range map[string]*db.Reporter{
		"blank":      {Label: "  "},
		"long label": {Label: strings.Repeat("x", 201)},
		"long name":  {Harness: strings.Repeat("x", 101)},
		"long url":   {URL: strings.Repeat("x", 2049)},
	} {
		if _, err := s.ClaimTask(agent, task.ID, db.ClaimOptions{Reporter: r}); !isInvalid(err) {
			t.Fatalf("%s reporter: %v", name, err)
		}
	}
	mustClaim(t, s, agent, task.ID)
	links := make([]db.ReportLink, 21)
	for i := range links {
		links[i] = db.ReportLink{Label: "l", URL: "u"}
	}
	commit := strings.Repeat("c", 2049)
	question := db.ReportInput{State: db.StateNeedsInput, Question: "Which?", RequestID: "q-1", Commit: new("abc")}
	for name, in := range map[string]db.ReportInput{
		"too many links":   {State: db.StateDone, Summary: "s", RequestID: "v-1", Links: links},
		"link without url": {State: db.StateDone, Summary: "s", RequestID: "v-2", Links: []db.ReportLink{{Label: "CI"}}},
		"long commit":      {State: db.StateDone, Summary: "s", RequestID: "v-3", Commit: &commit},
		"blank reporter":   {State: db.StateDone, Summary: "s", RequestID: "v-4", Reporter: &db.Reporter{}},
		"question commit":  question,
	} {
		if _, err := s.ReportTask(agent, task.ID, in); !isInvalid(err) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	got, err := s.GetTask(ctx, task.ID)
	if err != nil || got.State != db.StateRunning || got.AgentRun == nil || !got.AgentRun.Active {
		t.Fatalf("a refused report changed the task: %+v %v", got.AgentRun, err)
	}
}
