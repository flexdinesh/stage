package storetest

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Agent-run tasks and trees (ADR 0016).

func init() {
	register("AgentClaimReportCompletes", caseAgentClaimReportCompletes)
	register("AgentClaimGates", caseAgentClaimGates)
	register("AgentRunTreePausesAutoStarts", caseAgentRunTreePausesAutoStarts)
	register("AgentReportTakesSessionOver", caseAgentReportTakesSessionOver)
	register("AgentClaimRelease", caseAgentClaimRelease)
	register("AgentReportFailedAndReview", caseAgentReportFailedAndReview)
	register("AgentReportOnDoneWork", caseAgentReportOnDoneWork)
	register("AgentSelfReport", caseAgentSelfReport)
	register("AgentRunLastNote", caseAgentRunLastNote)
}

// caseAgentRunLastNote: agentRun.lastNote is the newest note since the
// claim opened, from anyone, flattened to one plain line; notes from
// before the claim do not count, and a report's outcome note does.
func caseAgentRunLastNote(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	agent := asAgent(ctx, nil)
	person := asPerson(ctx)
	p := mustProject(t, s, ctx, "proj-last-note")
	task := mustTask(t, s, ctx, p.ID, "work", nil)
	owner := db.JournalOwner{TaskID: &task.ID}
	if _, err := s.AppendNote(person, owner, db.AppendNoteInput{Text: "Before the claim", RequestID: "before"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	claimed := mustClaim(t, s, agent, task.ID)
	if claimed.Task.AgentRun == nil || claimed.Task.AgentRun.LastNote != nil {
		t.Fatalf("fresh claim lastNote: %+v", claimed.Task.AgentRun)
	}
	if _, err := s.AppendNote(agent, owner, db.AppendNoteInput{Text: "## Progress\n\n- **Tests** pass\n- [docs](https://x.test) next", RequestID: "progress"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	note := got.AgentRun.LastNote
	if note == nil || note.Preview != "Progress Tests pass docs next" || note.At.IsZero() {
		t.Fatalf("lastNote after agent note: %+v", note)
	}
	if _, err := s.AppendNote(person, owner, db.AppendNoteInput{Text: "Use staging", RequestID: "msg"}); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListTasks(ctx, db.TaskFilter{ProjectID: &p.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].AgentRun == nil || list[0].AgentRun.LastNote == nil || list[0].AgentRun.LastNote.Preview != "Use staging" {
		t.Fatalf("listed lastNote: %+v", list)
	}
	res, err := s.ReportTask(agent, task.ID, done("Shipped it", "d-1"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Task.AgentRun == nil || res.Task.AgentRun.LastNote == nil || res.Task.AgentRun.LastNote.Preview != "Shipped it" {
		t.Fatalf("reported lastNote: %+v", res.Task.AgentRun)
	}
}

// asAgent is ctx as an agent naming caller session ref (nil: none).
func asAgent(ctx context.Context, ref *db.SessionRef) context.Context {
	ctx = db.WithAttribution(ctx, db.Attribution{Actor: store.Actor{Kind: "agent"}})
	if ref != nil {
		ctx = db.WithCallerSession(ctx, db.CallerSession{Ref: *ref})
	}
	return ctx
}

func mustClaim(t *testing.T, s *db.Store, ctx context.Context, id int64) db.ClaimResult {
	t.Helper()
	r, err := s.ClaimTask(ctx, id, db.ClaimOptions{Exclusive: true})
	if err != nil {
		t.Fatalf("claim %d: %v", id, err)
	}
	return r
}

func done(summary, requestID string) db.ReportInput {
	return db.ReportInput{State: db.StateDone, Summary: summary, RequestID: requestID}
}

func currentAcceptance(t *testing.T, s *db.Store, ctx context.Context, task db.Task) db.Acceptance {
	t.Helper()
	if task.AcceptanceID == nil {
		t.Fatalf("task %d not completed", task.ID)
	}
	list, err := s.Acceptances(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range list {
		if a.ID == *task.AcceptanceID {
			return a
		}
	}
	t.Fatalf("task %d acceptance %d missing", task.ID, *task.AcceptanceID)
	return db.Acceptance{}
}

// caseAgentClaimReportCompletes: a claim marks a task running without a
// launch and records the caller; a done report completes it with the
// summary and references as its accepted result; the report replays.
func caseAgentClaimReportCompletes(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-claim")
	task := mustTask(t, s, ctx, p.ID, "work", nil)
	caller := session("agent-session")
	agent := asAgent(ctx, &caller)

	r := mustClaim(t, s, agent, task.ID)
	got := r.Task
	if !r.Created || got.State != db.StateRunning || got.LaunchAttempt != 0 || got.Session != nil {
		t.Fatalf("claimed task: created %v state %s attempt %d session %v", r.Created, got.State, got.LaunchAttempt, got.Session)
	}
	run := got.AgentRun
	if run == nil || !run.Active || run.Actor != "agent" || run.TookOver || run.Session == nil || *run.Session != caller {
		t.Fatalf("agentRun %+v", run)
	}
	if again := mustClaim(t, s, agent, task.ID); again.Created {
		t.Fatal("second claim created another claim")
	}

	pr, branch := "https://example.com/pr/1", "feat/x"
	in := done("Shipped the thing.", "report-1")
	in.PRURL, in.Branch = &pr, &branch
	res, err := s.ReportTask(agent, task.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	got = res.Task
	if got.State != db.StateDone || got.AcceptanceID == nil || res.AcceptanceID == nil || res.Replayed {
		t.Fatalf("reported: state %s acceptance %v replayed %v", got.State, got.AcceptanceID, res.Replayed)
	}
	if got.AgentRun == nil || got.AgentRun.Active || got.AgentRun.EndReason == nil || *got.AgentRun.EndReason != "reported" {
		t.Fatalf("agentRun after report %+v", got.AgentRun)
	}
	e := currentAcceptance(t, s, ctx, got).Evidence
	if e.Reply == nil || *e.Reply != "Shipped the thing." || e.PRURL == nil || *e.PRURL != pr || e.Branch == nil || *e.Branch != branch ||
		e.ReportedBy == nil || *e.ReportedBy != "agent" || e.Session == nil || *e.Session != caller {
		t.Fatalf("evidence %+v", e)
	}

	replay, err := s.ReportTask(agent, task.ID, in)
	if err != nil || !replay.Replayed || replay.AcceptanceID == nil || *replay.AcceptanceID != *res.AcceptanceID {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	changed := done("Something else.", "report-1")
	if _, err := s.ReportTask(agent, task.ID, changed); err == nil || !strings.Contains(err.Error(), "requestId") {
		t.Fatalf("replay with other content: %v", err)
	}
	if _, err := s.ClaimTask(agent, task.ID, db.ClaimOptions{Exclusive: true}); err == nil {
		t.Fatal("claimed a completed task")
	}
}

// caseAgentClaimGates: a claim needs completed prerequisites, refuses a
// backlog member of a tree run by Stage (roots included; ADR 0023) but takes
// a launched member over, and refuses finished work; reports validate their
// content.
func caseAgentClaimGates(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	agent := asAgent(ctx, nil)
	p := mustProject(t, s, ctx, "proj-gates")
	a := mustTask(t, s, ctx, p.ID, "a", nil)
	b := mustTask(t, s, ctx, p.ID, "b", []int64{a.ID})
	if _, err := s.ClaimTask(agent, b.ID, db.ClaimOptions{Exclusive: true}); err == nil || !strings.Contains(err.Error(), "Prerequisites") {
		t.Fatalf("claimed a blocked task: %v", err)
	}
	// A root of a tree run by Stage: switch the tree first.
	_, err := s.ClaimTask(agent, a.ID, db.ClaimOptions{Exclusive: true})
	if conflictCode(err) != "tree_run_by_stage" || !strings.Contains(err.Error(), "--run-by agent") {
		t.Fatalf("claimed a root of a tree run by Stage: %v", err)
	}
	if _, err := s.UpdateTree(ctx, *b.TreeID, db.TreePatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByAgent}}); err != nil {
		t.Fatal(err)
	}
	mustClaim(t, s, agent, a.ID)
	if _, err := s.ReportTask(agent, a.ID, done("a done", "r-a")); err != nil {
		t.Fatal(err)
	}
	mustClaim(t, s, agent, b.ID)

	// A launched member of a tree run by Stage is taken over.
	x := mustTask(t, s, ctx, p.ID, "x", nil)
	y := mustTask(t, s, ctx, p.ID, "y", []int64{x.ID})
	launch(t, s, ctx, x.ID, "th-x", db.StateRunning)
	if got := mustClaim(t, s, agent, x.ID); !got.Task.AgentRun.TookOver || got.Task.AgentRun.ViaTree {
		t.Fatalf("takeover in a tree run by Stage %+v", got.Task.AgentRun)
	}
	if getTask(t, s, ctx, y.ID).RunBy != db.RunByStage {
		t.Fatal("takeover changed the tree's run by")
	}

	solo := mustTask(t, s, ctx, p.ID, "solo", nil)
	if _, err := s.ReportTask(agent, solo.ID, done("x", "r-solo")); err == nil || !strings.Contains(err.Error(), "Claim it first") {
		t.Fatalf("report on an unclaimed backlog task: %v", err)
	}
	for _, in := range []db.ReportInput{
		{State: db.StateDone, RequestID: "r"},
		{State: db.StateFailed, RequestID: "r"},
		{State: db.StateDone, Summary: "x"},
		{State: db.StateRunning, Summary: "x", RequestID: "r"},
	} {
		if _, err := s.ReportTask(agent, b.ID, in); err == nil {
			t.Fatalf("accepted report %+v", in)
		}
	}
	setState(t, s, ctx, solo.ID, db.StateDone)
	if _, err := s.ClaimTask(agent, solo.ID, db.ClaimOptions{Exclusive: true}); err == nil || !strings.Contains(err.Error(), "already finished. Report it") {
		t.Fatalf("claimed finished work: %v", err)
	}
}

// caseAgentRunTreePausesAutoStarts: while a tree is run by agent Stage
// launches none of its members (released members read ready); switching
// it back to Stage resumes automatic starts and keeps member claims.
func caseAgentRunTreePausesAutoStarts(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	agent := asAgent(ctx, nil)
	p := mustProject(t, s, ctx, "proj-tree")
	a := mustTask(t, s, ctx, p.ID, "a", nil)
	b := mustTask(t, s, ctx, p.ID, "b", []int64{a.ID})
	c := mustTask(t, s, ctx, p.ID, "c", []int64{a.ID})
	tree := *b.TreeID
	runBy := func(v db.RunBy) {
		t.Helper()
		if d, err := s.UpdateTree(agent, tree, db.TreePatch{RunBy: db.Optional[db.RunBy]{Set: true, V: v}}); err != nil || d.RunBy != v {
			t.Fatalf("run by %s: %+v %v", v, d, err)
		}
	}
	runBy(db.RunByAgent)
	r := mustClaim(t, s, agent, a.ID)
	if r.Task.AgentRun == nil || !r.Task.AgentRun.ViaTree {
		t.Fatalf("member claim %+v", r.Task.AgentRun)
	}
	if _, err := s.ReportTask(agent, a.ID, done("a done", "r-a")); err != nil {
		t.Fatal(err)
	}
	launchable, err := s.LaunchableForConnection(ctx, 0)
	if err != nil || len(launchable) != 0 {
		t.Fatalf("agent-run tree launchable %v %v", launchable, err)
	}
	if got := getTask(t, s, ctx, b.ID); readiness(got) != "ready" {
		t.Fatalf("released member reads %s", readiness(got))
	}
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: b.ID, From: []db.TaskState{db.StateBacklog}, To: db.StateLaunching, BeginAttempt: true, RequireAuto: true}); err == nil {
		t.Fatal("automatic launch in a tree run by agent")
	}
	mustClaim(t, s, agent, c.ID)

	runBy(db.RunByStage)
	launchable, err = s.LaunchableForConnection(ctx, 0)
	if err != nil || !slices.Equal(launchable, []int64{b.ID}) {
		t.Fatalf("run by Stage launchable %v %v", launchable, err)
	}
	if got := getTask(t, s, ctx, c.ID); got.AgentRun == nil || !got.AgentRun.Active || got.State != db.StateRunning {
		t.Fatalf("member claim after switching to Stage %+v %s", got.AgentRun, got.State)
	}
}

// caseAgentReportTakesSessionOver: a report on a Stage-launched task that
// waits for input takes its session over and completes it, by a person
// ("finished elsewhere") as by an agent.
func caseAgentReportTakesSessionOver(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-takeover")
	task := mustTask(t, s, ctx, p.ID, "launched", nil)
	launch(t, s, ctx, task.ID, "stale-session", db.StateNeedsInput)
	res, err := s.ReportTask(ctx, task.ID, done("Finished in Desktop; PR merged.", "finish-1"))
	if err != nil {
		t.Fatal(err)
	}
	got := res.Task
	if got.State != db.StateDone || got.AcceptanceID == nil {
		t.Fatalf("takeover report: state %s acceptance %v", got.State, got.AcceptanceID)
	}
	if run := got.AgentRun; run == nil || !run.TookOver || run.Actor != "user" || run.Active {
		t.Fatalf("agentRun %+v", run)
	}
	if got.Session == nil || got.Session.ExternalSessionID != "stale-session" {
		t.Fatal("takeover dropped the launched session")
	}
	events, err := s.TaskEvents(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	var details []string
	for _, e := range events {
		details = append(details, e.Detail)
	}
	joined := strings.Join(details, "|")
	if !strings.Contains(joined, "taken over by you") || !strings.Contains(joined, "reported done by you") {
		t.Fatalf("events %v", details)
	}
	e := currentAcceptance(t, s, ctx, got).Evidence
	if e.ReportedBy == nil || *e.ReportedBy != "you" || e.Reply == nil || *e.Reply != "Finished in Desktop; PR merged." {
		t.Fatalf("evidence %+v", e)
	}

	// An interrupted run accepted as finished elsewhere reads done.
	other := mustTask(t, s, ctx, p.ID, "interrupted", nil)
	launch(t, s, ctx, other.ID, "other-session", db.StateInterrupted)
	res, err = s.ReportTask(ctx, other.ID, done("Done elsewhere.", "finish-2"))
	if err != nil || res.Task.State != db.StateDone || res.Task.AcceptanceID == nil || res.Task.AgentRun.TookOver {
		t.Fatalf("interrupted report: %+v %v", res.Task.AgentRun, err)
	}
}

// caseAgentClaimRelease: release returns a claimed task to backlog with no
// agentRun; a later Start is an ordinary launch.
func caseAgentClaimRelease(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	agent := asAgent(ctx, nil)
	p := mustProject(t, s, ctx, "proj-release")
	task := mustTask(t, s, ctx, p.ID, "work", nil)
	mustClaim(t, s, agent, task.ID)
	got, _, err := s.ReleaseTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != db.StateBacklog || got.AgentRun != nil {
		t.Fatalf("released: %s %+v", got.State, got.AgentRun)
	}
	if _, _, err := s.ReleaseTask(ctx, task.ID); err == nil {
		t.Fatal("released an unclaimed task")
	}
	if err := s.TouchAgentClaim(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
}

// caseAgentReportFailedAndReview: failed records the reason; a done report
// with complete=false leaves the task for review.
func caseAgentReportFailedAndReview(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	agent := asAgent(ctx, nil)
	p := mustProject(t, s, ctx, "proj-failed")
	task := mustTask(t, s, ctx, p.ID, "work", nil)
	mustClaim(t, s, agent, task.ID)
	res, err := s.ReportTask(agent, task.ID, db.ReportInput{State: db.StateFailed, Reason: "tests fail", RequestID: "f-1"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Task.State != db.StateFailed || res.Task.LastError == nil || *res.Task.LastError != "tests fail" || res.Task.AcceptanceID != nil {
		t.Fatalf("failed report: %s %v", res.Task.State, res.Task.LastError)
	}
	mustClaim(t, s, agent, task.ID)
	no := false
	in := done("needs a look", "d-1")
	in.Complete = &no
	res, err = s.ReportTask(agent, task.ID, in)
	if err != nil || res.Task.State != db.StateDone || res.Task.AcceptanceID != nil {
		t.Fatalf("review report: %s %v %v", res.Task.State, res.Task.AcceptanceID, err)
	}

	// A takeover left for review completes later even though the old
	// session last read active: the report decided the attempt.
	stale := mustTask(t, s, ctx, p.ID, "stale", nil)
	launch(t, s, ctx, stale.ID, "stale-active", db.StateRunning)
	session := db.SessionRef{ConnectionID: s.ActiveID(db.LocalMachine, "t3"), ExternalSessionID: "stale-active"}
	if err := s.PutObservation(ctx, execution.Observation{Session: session, State: "running", Active: true, Project: "proj-failed", UpdatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	review := done("finished elsewhere", "stale-1")
	review.Complete = &no
	if _, err := s.ReportTask(ctx, stale.ID, review); err != nil {
		t.Fatal(err)
	}
	preview, err := s.CompletionPreview(ctx, stale.ID)
	if err != nil || preview.BlockedReason != "" {
		t.Fatalf("completion after takeover blocked: %q %v", preview.BlockedReason, err)
	}
}

// caseAgentReportOnDoneWork: a report decides work already done (finished
// by its Stage-observed session, or reported for review): done completes
// it with the summary, its own session included, and failed moves it to
// failed. A completed task is not reported on.
func caseAgentReportOnDoneWork(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-done")
	task := mustTask(t, s, ctx, p.ID, "work", nil)
	launch(t, s, ctx, task.ID, "done-session", db.StateDone)
	own := asAgent(ctx, &db.SessionRef{ConnectionID: s.ActiveID(db.LocalMachine, "t3"), ExternalSessionID: "done-session"})

	no := false
	review := done("for review", "review-1")
	review.Complete = &no
	res, err := s.ReportTask(own, task.ID, review)
	if err != nil || res.Task.State != db.StateDone || res.Task.AcceptanceID != nil || res.Task.AgentRun != nil {
		t.Fatalf("review self-report on done work: %+v %v", res.Task, err)
	}
	if res, err = s.ReportTask(own, task.ID, review); err != nil || !res.Replayed {
		t.Fatalf("replay: %+v %v", res, err)
	}
	res, err = s.ReportTask(own, task.ID, done("shipped", "done-1"))
	if err != nil || res.AcceptanceID == nil || res.Task.AcceptanceID == nil {
		t.Fatalf("done report on done work: %+v %v", res, err)
	}
	if a := currentAcceptance(t, s, ctx, res.Task); a.Evidence.Reply == nil || *a.Evidence.Reply != "shipped" ||
		a.Attribution.Actor.Kind != "agent" || a.Attribution.Cause == nil || a.Attribution.Cause.Session == nil ||
		a.Attribution.Cause.Session.ExternalSessionID != "done-session" {
		t.Fatalf("accepted %+v", a)
	}
	events, err := s.TaskEvents(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	reported := 0
	for _, e := range events {
		if e.Detail == "reported done by agent" {
			reported++
		}
	}
	if reported != 2 {
		t.Fatalf("reported events %d in %+v", reported, events)
	}
	// Completion is terminal (ADR 0030): its own session reporting
	// completed work again replaces the accepted result as a new revision;
	// the state stays. Failed would contradict the completion.
	completedID := *res.Task.AcceptanceID
	revision := res.Task.AcceptanceRevision
	res, err = s.ReportTask(own, task.ID, done("again", "done-2"))
	if err != nil || res.AcceptanceID == nil || *res.AcceptanceID == completedID || res.Task.AcceptanceID == nil ||
		*res.Task.AcceptanceID != *res.AcceptanceID || res.Task.AcceptanceRevision != revision+1 || res.Task.State != db.StateDone ||
		res.Task.Status != db.StatusCompleted || res.Task.AgentRun != nil {
		t.Fatalf("self-report on completed work: %+v %v", res, err)
	}
	if a := currentAcceptance(t, s, ctx, res.Task); a.Evidence.Reply == nil || *a.Evidence.Reply != "again" {
		t.Fatalf("replaced result %+v", a)
	}
	want := fmt.Sprintf("reported done by agent; result replaced (revision %d)", revision+1)
	if events, err = s.TaskEvents(ctx, task.ID); err != nil || events[len(events)-1].Detail != want {
		t.Fatalf("late report event %+v %v", events, err)
	}
	if replay, err := s.ReportTask(own, task.ID, done("again", "done-2")); err != nil || !replay.Replayed || replay.AcceptanceID == nil || *replay.AcceptanceID != *res.AcceptanceID {
		t.Fatalf("late report replay: %+v %v", replay, err)
	}
	if _, err := s.ReportTask(own, task.ID, db.ReportInput{State: db.StateFailed, Reason: "late", RequestID: "fail-0"}); err == nil || !strings.Contains(err.Error(), "completed") {
		t.Fatalf("failed report on completed work: %v", err)
	}
	// Another session's done report replaces it too, without a takeover:
	// Stage keeps following the task's session.
	other := asAgent(ctx, &db.SessionRef{ConnectionID: s.ActiveID(db.LocalMachine, "t3"), ExternalSessionID: "elsewhere"})
	previous := *res.AcceptanceID
	res, err = s.ReportTask(other, task.ID, done("from elsewhere", "done-3"))
	if err != nil || res.AcceptanceID == nil || *res.AcceptanceID == previous || res.Task.AgentRun != nil ||
		res.Task.ExternalSessionID == nil || *res.Task.ExternalSessionID != "done-session" || res.Task.State != db.StateDone {
		t.Fatalf("report from another session on completed work: %+v %v", res, err)
	}
	if a := currentAcceptance(t, s, ctx, res.Task); a.Evidence.Reply == nil || *a.Evidence.Reply != "from elsewhere" ||
		a.Evidence.ExternalSessionID == nil || *a.Evidence.ExternalSessionID != "elsewhere" {
		t.Fatalf("replaced from elsewhere %+v", a)
	}

	// Its own session reopens it without a revision, then reports it failed.
	if _, err := s.ChangeAcceptance(own, task.ID, db.AcceptanceRequest{RequestID: "reopen"}, true); err != nil {
		t.Fatal(err)
	}
	res, err = s.ReportTask(own, task.ID, db.ReportInput{State: db.StateFailed, Reason: "regressed", RequestID: "fail-1"})
	if err != nil || res.Task.State != db.StateFailed || res.Task.LastError == nil || *res.Task.LastError != "regressed" || res.Task.AcceptanceID != nil {
		t.Fatalf("failed report on done work: %+v %v", res.Task, err)
	}
}

// caseAgentSelfReport: the task's own launched session reports it: no
// takeover (agentRun stays null), its session, link and run stay on the
// task and the accepted result, and the execution it reported in is held.
// Another session's report, or one with no caller, takes the session over,
// and a later report from the launched session does not undo that.
func caseAgentSelfReport(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-self")
	conn := s.ActiveID(db.LocalMachine, "t3")
	observe := func(thread, executionID string) {
		t.Helper()
		o := runningSample(conn, thread, executionID, "proj-self")
		if err := s.PutObservation(ctx, o); err != nil {
			t.Fatal(err)
		}
	}
	task := mustTask(t, s, ctx, p.ID, "self", nil)
	launch(t, s, ctx, task.ID, "self-session", db.StateRunning)
	observe("self-session", "turn-1")
	own := asAgent(ctx, &db.SessionRef{ConnectionID: conn, ExternalSessionID: "self-session"})
	res, err := s.ReportTask(own, task.ID, done("shipped", "self-1"))
	if err != nil || res.AcceptanceID == nil || res.Task.State != db.StateDone || res.Task.AgentRun != nil {
		t.Fatalf("self-report: %+v %v", res.Task, err)
	}
	if res.Task.Session == nil || res.Task.Session.ExternalSessionID != "self-session" {
		t.Fatalf("self-report dropped the session: %+v", res.Task.Session)
	}
	e := currentAcceptance(t, s, ctx, res.Task).Evidence
	if e.Reply == nil || *e.Reply != "shipped" || e.ReportedBy == nil || e.RunID == nil || *e.RunID != "turn-1" ||
		e.SessionLink == nil || *e.SessionLink != "https://t3.example/self-session" {
		t.Fatalf("self-report evidence %+v", e)
	}
	events, err := s.TaskEvents(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if strings.Contains(ev.Detail, "taken over") || strings.Contains(ev.Detail, "claimed by") {
			t.Fatalf("self-report took over: %q", ev.Detail)
		}
	}
	for id, want := range map[string]bool{"turn-1": true, "turn-2": false, "": false} {
		if held, err := s.SelfReportHolds(ctx, task.ID, res.Task.LaunchAttempt, id); err != nil || held != want {
			t.Fatalf("held %q: %v %v", id, held, err)
		}
	}
	if res, err := s.ReportTask(own, task.ID, done("shipped", "self-1")); err != nil || !res.Replayed {
		t.Fatalf("self-report replay: %+v %v", res, err)
	}

	// Another session's report takes the launched session over.
	moved := mustTask(t, s, ctx, p.ID, "moved", nil)
	launch(t, s, ctx, moved.ID, "launched", db.StateRunning)
	observe("launched", "turn-1")
	elsewhere := asAgent(ctx, &db.SessionRef{ConnectionID: conn, ExternalSessionID: "elsewhere"})
	no := false
	review := done("continued elsewhere", "moved-1")
	review.Complete = &no
	res, err = s.ReportTask(elsewhere, moved.ID, review)
	if err != nil || res.Task.AgentRun == nil || !res.Task.AgentRun.TookOver {
		t.Fatalf("report from another session: %+v %v", res.Task.AgentRun, err)
	}
	if held, err := s.SelfReportHolds(ctx, moved.ID, res.Task.LaunchAttempt, "turn-1"); err != nil || held {
		t.Fatalf("takeover recorded a self-report hold: %v %v", held, err)
	}
	// The launched session reporting a taken-over attempt stays a takeover.
	launched := asAgent(ctx, &db.SessionRef{ConnectionID: conn, ExternalSessionID: "launched"})
	res, err = s.ReportTask(launched, moved.ID, done("done after all", "moved-2"))
	if err != nil || res.AcceptanceID == nil || res.Task.AgentRun == nil {
		t.Fatalf("report on a taken-over attempt: %+v %v", res.Task.AgentRun, err)
	}

	// No caller session: a takeover.
	anon := mustTask(t, s, ctx, p.ID, "anon", nil)
	launch(t, s, ctx, anon.ID, "anon-session", db.StateNeedsInput)
	res, err = s.ReportTask(asAgent(ctx, nil), anon.ID, done("reported over HTTP", "anon-1"))
	if err != nil || res.Task.AgentRun == nil || !res.Task.AgentRun.TookOver {
		t.Fatalf("report with no caller: %+v %v", res.Task.AgentRun, err)
	}
}

// runningSample is a running observation of thread in executionID.
func runningSample(conn int64, thread, executionID, project string) execution.Observation {
	return execution.Observation{Session: db.SessionRef{ConnectionID: conn, ExternalSessionID: thread}, State: "running", Active: true,
		Project: project, ExecutionID: executionID, Links: execution.Links{Web: "https://t3.example/" + thread}, UpdatedAt: time.Now().UTC()}
}
