package storetest

import (
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
)

// Review policy (ADR 0026).

func init() {
	register("ReviewInheritance", caseReviewInheritance)
	register("ReviewHoldsAgentReport", caseReviewHoldsAgentReport)
	register("ReviewHoldsInferredCompletion", caseReviewHoldsInferredCompletion)
	register("ReviewHoldsSelfReport", caseReviewHoldsSelfReport)
}

func reviewPtr(r db.Review) *db.Review { return &r }

func deref(r *db.Review) db.Review {
	if r == nil {
		return ""
	}
	return *r
}

// caseReviewInheritance: a tree defaults to optional; a member inherits the
// tree's review unless it sets its own; a standalone task reads optional
// unless set. Review changes in any task state and any tree status, and a
// tree change is journaled.
func caseReviewInheritance(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-review")
	a := mustTask(t, s, ctx, p.ID, "a", nil)
	b := mustTask(t, s, ctx, p.ID, "b", nil)
	tree := mustTree(t, s, ctx, "Reviewed", db.RunByAgent, db.TreeMember{TaskID: a.ID}, db.TreeMember{TaskID: b.ID, Needs: []int64{a.ID}})
	if tree.Review != db.ReviewOptional {
		t.Fatalf("new tree review %q", tree.Review)
	}
	if _, err := s.UpdateTree(ctx, tree.ID, db.TreePatch{Review: db.Optional[db.Review]{Set: true, V: db.ReviewRequired}}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetTask(ctx, a.ID)
	if err != nil || got.Review != nil || got.EffectiveReview != db.ReviewRequired {
		t.Fatalf("member inherits: own %v effective %q %v", got.Review, got.EffectiveReview, err)
	}
	// Outside backlog, review still changes (and the title); other fields do not.
	launch(t, s, ctx, a.ID, "review-a", db.StateRunning)
	got, err = s.UpdateTask(ctx, a.ID, db.TaskPatch{Review: db.Optional[db.Review]{Set: true, V: db.ReviewOptional}})
	if err != nil || got.Review == nil || *got.Review != db.ReviewOptional || got.EffectiveReview != db.ReviewOptional {
		t.Fatalf("running member override: %v %q %v", got.Review, got.EffectiveReview, err)
	}
	got, err = s.UpdateTask(ctx, a.ID, db.TaskPatch{Review: db.Optional[db.Review]{Set: true, Null: true}})
	if err != nil || got.Review != nil || got.EffectiveReview != db.ReviewRequired {
		t.Fatalf("back to inherit: %v %q %v", got.Review, got.EffectiveReview, err)
	}

	solo, err := s.CreateTask(ctx, db.NewTask{ProjectID: p.ID, Title: "solo", Prompt: "p"})
	if err != nil || solo.Review != nil || solo.EffectiveReview != db.ReviewOptional {
		t.Fatalf("standalone default: %v %q %v", solo.Review, solo.EffectiveReview, err)
	}
	solo, err = s.CreateTask(ctx, db.NewTask{ProjectID: p.ID, Title: "solo-required", Prompt: "p", Review: reviewPtr(db.ReviewRequired)})
	if err != nil || solo.Review == nil || solo.EffectiveReview != db.ReviewRequired {
		t.Fatalf("standalone required: %v %q %v", solo.Review, solo.EffectiveReview, err)
	}

	setState(t, s, ctx, a.ID, db.StateDone)
	if _, err := s.SetTreeStatus(ctx, tree.ID, db.TreeArchived); err != nil {
		t.Fatal(err)
	}
	updated, err := s.UpdateTree(ctx, tree.ID, db.TreePatch{Review: db.Optional[db.Review]{Set: true, V: db.ReviewOptional}})
	if err != nil || updated.Review != db.ReviewOptional {
		t.Fatalf("archived tree review: %q %v", updated.Review, err)
	}
	page, err := s.ReadJournal(ctx, db.JournalOwner{TreeID: &tree.ID}, db.JournalQuery{Kind: "all", Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	entries := page.Entries
	changes := 0
	for _, e := range entries {
		if e.EventType == "tree_config_changed" && strings.Contains(e.Text, "review: ") {
			changes++
		}
	}
	if changes != 2 {
		t.Fatalf("review changes journaled %d in %+v", changes, entries)
	}
}

// caseReviewHoldsAgentReport: with review required an agent's done report
// records the summary and ends the claim but leaves the task done, even
// with complete=true; its replay says so too. A person's report completes
// it, and so does an agent's once review is optional again.
func caseReviewHoldsAgentReport(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	agent := asAgent(ctx, nil)
	p := mustProject(t, s, ctx, "proj-held")
	task, err := s.CreateTask(ctx, db.NewTask{ProjectID: p.ID, Title: "held", Prompt: "p", Review: reviewPtr(db.ReviewRequired)})
	if err != nil {
		t.Fatal(err)
	}
	mustClaim(t, s, agent, task.ID)
	yes := true
	in := done("Shipped, please review.", "held-1")
	in.Complete = &yes
	res, err := s.ReportTask(agent, task.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	if !res.ReviewRequired || res.AcceptanceID != nil || res.Task.State != db.StateDone || res.Task.AcceptanceID != nil {
		t.Fatalf("held report: %+v", res)
	}
	if res.Task.AgentRun == nil || res.Task.AgentRun.Active {
		t.Fatalf("claim not ended: %+v", res.Task.AgentRun)
	}
	events, err := s.TaskEvents(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	held := false
	for _, e := range events {
		held = held || e.Detail == "reported done by agent; review required"
	}
	if !held {
		t.Fatalf("no held report event in %+v", events)
	}
	replay, err := s.ReportTask(agent, task.ID, in)
	if err != nil || !replay.Replayed || !replay.ReviewRequired || replay.AcceptanceID != nil {
		t.Fatalf("held replay: %+v %v", replay, err)
	}
	// Another agent report is held as well.
	if res, err = s.ReportTask(agent, task.ID, done("Again.", "held-2")); err != nil || !res.ReviewRequired || res.Task.AcceptanceID != nil {
		t.Fatalf("second agent report: %+v %v", res, err)
	}
	// A report naming a caller session is an agent's, whatever the actor
	// (a CLI report in personal mode).
	cliCtx := db.WithCallerSession(ctx, db.CallerSession{Ref: session("cli-session")})
	if res, err = s.ReportTask(cliCtx, task.ID, done("From the CLI.", "cli-1")); err != nil || !res.ReviewRequired || res.Task.AcceptanceID != nil {
		t.Fatalf("caller-session report: %+v %v", res, err)
	}
	// A person's report (no caller session) is the review: it completes.
	res, err = s.ReportTask(ctx, task.ID, done("Looks good.", "person-1"))
	if err != nil || res.ReviewRequired || res.AcceptanceID == nil || res.Task.AcceptanceID == nil {
		t.Fatalf("person report: %+v %v", res, err)
	}

	// Review optional again: the agent's report completes.
	other, err := s.CreateTask(ctx, db.NewTask{ProjectID: p.ID, Title: "other", Prompt: "p", Review: reviewPtr(db.ReviewRequired)})
	if err != nil {
		t.Fatal(err)
	}
	mustClaim(t, s, agent, other.ID)
	if _, err := s.UpdateTask(ctx, other.ID, db.TaskPatch{Review: db.Optional[db.Review]{Set: true, V: db.ReviewOptional}}); err != nil {
		t.Fatal(err)
	}
	res, err = s.ReportTask(agent, other.ID, done("Done.", "other-1"))
	if err != nil || res.ReviewRequired || res.AcceptanceID == nil {
		t.Fatalf("optional report: %+v %v", res, err)
	}
}

// caseReviewHoldsInferredCompletion: a closed session on an auto-complete
// connection completes a done task only when its review is optional.
func caseReviewHoldsInferredCompletion(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	conn := s.ActiveID(db.LocalMachine, "t3")
	if _, err := s.SetAutoComplete(ctx, conn, true); err != nil {
		t.Fatal(err)
	}
	p := mustProject(t, s, ctx, "proj-infer")
	closure := harness.Closure{Signal: execution.ClosedSettled, Provenance: "harness_settled", Event: "Task completed from harness closure"}
	infer := func(title, thread string, review *db.Review) (db.Task, bool) {
		t.Helper()
		task := mustTask(t, s, ctx, p.ID, title, nil)
		if _, err := s.UpdateTask(ctx, task.ID, db.TaskPatch{Review: db.Optional[db.Review]{Set: review != nil, V: deref(review)}}); err != nil {
			t.Fatal(err)
		}
		launch(t, s, ctx, task.ID, thread, db.StateDone)
		o := execution.Observation{
			Session: db.SessionRef{ConnectionID: conn, ExternalSessionID: thread}, Project: "proj-infer", State: "done",
			UpdatedAt: time.Now().UTC(), ExecutionID: thread + "-run", Closed: &execution.Closure{Signal: execution.ClosedSettled},
		}
		if err := s.PutObservation(ctx, o); err != nil {
			t.Fatal(err)
		}
		inferred, err := s.InferCompletion(ctx, task.ID, o, closure)
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.GetTask(ctx, task.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got, inferred
	}
	if got, inferred := infer("required", "infer-required", reviewPtr(db.ReviewRequired)); inferred || got.State != db.StateDone || got.AcceptanceID != nil {
		t.Fatalf("review required inferred: %v %+v", inferred, got)
	}
	if got, inferred := infer("optional", "infer-optional", nil); !inferred || got.AcceptanceID == nil {
		t.Fatalf("review optional not inferred: %v %+v", inferred, got)
	}
}

// caseReviewHoldsSelfReport: a self-report from the task's own launched
// session (ADR 0016 "Self-report") on a task whose review is required stays
// done: no takeover, no acceptance.
func caseReviewHoldsSelfReport(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-self-review")
	conn := s.ActiveID(db.LocalMachine, "t3")
	task := mustTask(t, s, ctx, p.ID, "self", nil)
	if _, err := s.UpdateTask(ctx, task.ID, db.TaskPatch{Review: db.Optional[db.Review]{Set: true, V: db.ReviewRequired}}); err != nil {
		t.Fatal(err)
	}
	launch(t, s, ctx, task.ID, "self-review", db.StateRunning)
	if err := s.PutObservation(ctx, runningSample(conn, "self-review", "turn-1", "proj-self-review")); err != nil {
		t.Fatal(err)
	}
	own := asAgent(ctx, &db.SessionRef{ConnectionID: conn, ExternalSessionID: "self-review"})
	res, err := s.ReportTask(own, task.ID, done("shipped", "self-review-1"))
	if err != nil || !res.ReviewRequired || res.AcceptanceID != nil || res.Task.State != db.StateDone || res.Task.AgentRun != nil {
		t.Fatalf("held self-report: %+v %v", res, err)
	}
	if res, err := s.ReportTask(own, task.ID, done("shipped", "self-review-1")); err != nil || !res.Replayed || !res.ReviewRequired {
		t.Fatalf("held self-report replay: %+v %v", res, err)
	}
}
