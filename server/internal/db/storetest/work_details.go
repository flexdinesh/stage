package storetest

import (
	"errors"
	"slices"
	"testing"

	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db"
)

// Work details (ADR 0039, docs/storage.md "Work details").

func init() {
	register("WorkDetailsMerge", caseWorkDetailsMerge)
	register("WorkDetailsReachResult", caseWorkDetailsReachResult)
	register("WorkDetailsShared", caseWorkDetailsShared)
}

func pr(url string, state contract.PullRequestState) db.PullRequest {
	return db.PullRequest{URL: url, State: state}
}

const (
	pull1 = "https://github.com/o/r/pull/501"
	pull2 = "https://github.com/o/r/pull/502"
)

// caseWorkDetailsMerge: omitted fields stay, pull requests merge by URL and
// links by label, replace makes a given list exact, an invalid field is
// refused by name, and search finds the branch and the pull request.
func caseWorkDetailsMerge(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-work")
	task := mustTask(t, s, ctx, p.ID, "work", nil)
	mustTask(t, s, ctx, p.ID, "other", nil)
	set := func(in db.WorkDetailsInput) db.WorkDetails {
		t.Helper()
		d, err := s.SetWorkDetails(asAgent(ctx, nil), task.ID, in)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	first := set(db.WorkDetailsInput{PullRequests: []db.PullRequest{pr(pull1+"/", "open")}, Branch: ptr(" feat/work "), Worktree: ptr("/w/work"),
		Links: []db.ReportLink{{Label: "Preview", URL: "http://localhost:3000"}}})
	if first.Branch == nil || *first.Branch != "feat/work" || first.UpdatedBy == nil || *first.UpdatedBy != db.ByAgent || first.PullRequests[0].URL != pull1 {
		t.Fatalf("first %+v", first)
	}
	d := set(db.WorkDetailsInput{PullRequests: []db.PullRequest{pr(pull1, "merged"), pr(pull2, "")}, Commit: ptr("ABC1234"),
		Links: []db.ReportLink{{Label: "preview", URL: "https://p.example"}, {Label: "CI", URL: "https://ci.example"}}})
	if !slices.Equal(d.PullRequests, []db.PullRequest{pr(pull1, "merged"), pr(pull2, "")}) || *d.Branch != "feat/work" || *d.Worktree != "/w/work" || *d.Commit != "abc1234" ||
		!slices.Equal(d.Links, []db.ReportLink{{Label: "preview", URL: "https://p.example"}, {Label: "CI", URL: "https://ci.example"}}) {
		t.Fatalf("merged %+v", d)
	}
	// No state keeps the recorded one; an unchanged write keeps its time.
	if again := set(db.WorkDetailsInput{PullRequests: []db.PullRequest{pr(pull1, "")}}); again.PullRequests[0].State != "merged" || !again.UpdatedAt.Equal(d.UpdatedAt) {
		t.Fatalf("unchanged %+v", again)
	}
	if r := set(db.WorkDetailsInput{PullRequests: []db.PullRequest{pr(pull1, "closed")}, Commit: ptr(""), Replace: true}); len(r.PullRequests) != 1 || len(r.Links) != 2 || r.Commit != nil {
		t.Fatalf("replaced %+v", r)
	}

	for name, in := range map[string]db.WorkDetailsInput{
		"relative pull request": {PullRequests: []db.PullRequest{pr("o/r#1", "")}},
		"script link":           {Links: []db.ReportLink{{Label: "x", URL: "javascript:alert(1)"}}},
		"credentials":           {Links: []db.ReportLink{{Label: "x", URL: "https://a:b@c.example"}}},
		"unlabelled link":       {Links: []db.ReportLink{{URL: "https://c.example"}}},
		"unknown state":         {PullRequests: []db.PullRequest{pr(pull1, "approved")}},
		"commit":                {Commit: ptr("main")},
		"branch":                {Branch: ptr("two words")},
	} {
		var invalid *db.InvalidError
		if _, err := s.SetWorkDetails(ctx, task.ID, in); !errors.As(err, &invalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.SetWorkDetails(ctx, 9999, db.WorkDetailsInput{Branch: ptr("b")}); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("missing task: %v", err)
	}

	for q, want := range map[string]int{"501": 1, "#501": 1, "feat/w": 1, "github.com/o/r/pull/501": 1, "50": 0, "o/r": 1, "closed": 0, "github": 0, "fe": 1} {
		got, err := s.ListTasks(ctx, db.TaskFilter{Q: q, Finished: "all"})
		if err != nil || len(got) != want || want == 1 && got[0].ID != task.ID {
			t.Errorf("search %q: %d tasks %v, want %d", q, len(got), err, want)
		}
	}
}

// caseWorkDetailsReachResult: details recorded before the report complete the
// accepted result and its handoff; every final report records what it names,
// one that finishes nothing included; a finished task still takes details,
// and they never change its accepted result.
func caseWorkDetailsReachResult(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-work")
	agent := asAgent(ctx, nil)
	work := func(id int64) db.WorkDetails {
		t.Helper()
		task, err := s.GetTask(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.WorkDetails(ctx, []db.Task{task})
		if err != nil || got[id] == nil {
			t.Fatalf("details of %d: %v %v", id, got, err)
		}
		return *got[id]
	}

	task := mustTask(t, s, ctx, p.ID, "work", nil)
	mustClaim(t, s, agent, task.ID)
	if _, err := s.SetWorkDetails(agent, task.ID, db.WorkDetailsInput{PullRequests: []db.PullRequest{pr(pull1, "open"), pr(pull2, "closed")}, Branch: ptr("feat/work")}); err != nil {
		t.Fatal(err)
	}
	res, err := s.ReportTask(agent, task.ID, done("Shipped.", "r-1"))
	if err != nil {
		t.Fatal(err)
	}
	r := db.ProjectResult(currentAcceptance(t, s, ctx, res.Task))
	if r.Branch == nil || *r.Branch != "feat/work" || r.Result == nil || r.Result.PRURL == nil || *r.Result.PRURL != pull1 ||
		!slices.Equal(r.Result.Links, []db.ReportLink{{Label: "Pull request o/r#502", URL: pull2}}) {
		t.Fatalf("result %+v %+v", r, r.Result)
	}
	if d, err := s.SetWorkDetails(agent, task.ID, db.WorkDetailsInput{PullRequests: []db.PullRequest{pr(pull1, "merged")}, Commit: ptr("abcdef1")}); err != nil || d.PullRequests[0].State != "merged" {
		t.Fatalf("details after completion %+v %v", d, err)
	}
	if again := currentAcceptance(t, s, ctx, res.Task); again.Evidence.Commit != nil {
		t.Fatalf("accepted result changed: %+v", again.Evidence)
	}

	failed := mustTask(t, s, ctx, p.ID, "failed", nil)
	mustClaim(t, s, agent, failed.ID)
	if _, err := s.ReportTask(agent, failed.ID, db.ReportInput{State: db.StateFailed, Reason: "stuck", RequestID: "f-1", Branch: ptr("spike"), PRURL: ptr("not a link")}); err != nil {
		t.Fatal(err)
	}
	if d := work(failed.ID); d.Branch == nil || *d.Branch != "spike" || len(d.PullRequests) != 0 {
		t.Fatalf("failed report %+v", d)
	}

	// Held for review: the details stay, and a person's completion takes them.
	held := mustTask(t, s, ctx, p.ID, "held", nil)
	mustClaim(t, s, agent, held.ID)
	in := done("Ready.", "h-1")
	in.Complete, in.Branch, in.PRURL, in.PRState = ptr(false), ptr("feat/held"), ptr(pull2), "open"
	if _, err := s.ReportTask(agent, held.ID, in); err != nil {
		t.Fatal(err)
	}
	if d := work(held.ID); d.PullRequests[0] != pr(pull2, "open") {
		t.Fatalf("held report %+v", d)
	}
	preview, err := s.CompletionPreview(ctx, held.ID)
	if err != nil || preview.Evidence.ReportedBranch == nil || *preview.Evidence.ReportedBranch != "feat/held" || preview.Evidence.PRURL == nil {
		t.Fatalf("preview %+v %v", preview.Evidence, err)
	}
}

// caseWorkDetailsShared: on a shared server a teammate reads the branch, never
// another account's worktree path, and a link others cannot open is refused;
// hidden work reads as absent.
func caseWorkDetailsShared(t *testing.T, open Factory) {
	w := newVisibleWorld(t, open)
	carol, alice := as(w.red, w.carol), as(w.red, w.alice)
	task := w.task(t, carol, "shared", "", byAgent)
	d, err := w.s.SetWorkDetails(carol, task.ID, db.WorkDetailsInput{Branch: ptr("feat/shared"), Worktree: ptr("/home/carol/w")})
	if err != nil || d.Worktree == nil {
		t.Fatalf("own worktree %+v %v", d, err)
	}
	// Alice's change keeps carol's worktree, unseen by alice.
	if d, err = w.s.SetWorkDetails(alice, task.ID, db.WorkDetailsInput{PullRequests: []db.PullRequest{pr(pull1, "open")}}); err != nil || d.Worktree != nil || *d.Branch != "feat/shared" {
		t.Fatalf("alice reads %+v %v", d, err)
	}
	got, err := w.s.WorkDetails(carol, []db.Task{task})
	if err != nil || got[task.ID].Worktree == nil || len(got[task.ID].PullRequests) != 1 {
		t.Fatalf("carol reads %+v %v", got[task.ID], err)
	}
	var invalid *db.InvalidError
	if _, err := w.s.SetWorkDetails(carol, task.ID, db.WorkDetailsInput{Links: []db.ReportLink{{Label: "Preview", URL: "http://localhost:3000"}}}); !errors.As(err, &invalid) {
		t.Fatalf("local link on a shared server: %v", err)
	}
	private := w.task(t, carol, "mine", db.VisibilityPrivate, byAgent)
	if _, err := w.s.SetWorkDetails(alice, private.ID, db.WorkDetailsInput{Branch: ptr("b")}); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("hidden task: %v", err)
	}
}
