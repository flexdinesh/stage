package storetest

import (
	"context"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Stats (docs/storage.md "Stats"): what finished and ran is counted once, by
// what it ran with, and only from work the viewer sees.

func init() {
	register("StatsCounts", caseStatsCounts)
	register("StatsVisibility", caseStatsVisibility)
}

func mustStats(t *testing.T, s *db.Store, ctx context.Context, q db.StatsQuery) db.Stats {
	t.Helper()
	got, err := s.Stats(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// statsTotals sums Work: tasks completed and sessions started.
func statsTotals(st db.Stats) (tasks, sessions int) {
	for _, w := range st.Work {
		tasks += w.Tasks
		sessions += w.Sessions
	}
	return tasks, sessions
}

// passClock waits until this process's clock is past at, a time the database
// wrote: Stats counts until this clock's now, and a database in a VM can run
// a little ahead of it.
func passClock(t *testing.T, at time.Time) {
	t.Helper()
	ahead := time.Until(at)
	if ahead > 5*time.Second {
		t.Fatalf("the database clock is %v ahead", ahead)
	}
	time.Sleep(ahead + time.Millisecond)
}

func caseStatsCounts(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "app")
	other := mustProject(t, s, ctx, "other")
	if empty := mustStats(t, s, ctx, db.StatsQuery{}); empty.Since != nil || empty.PullRequestsSince != nil || len(empty.Work) != 0 || len(empty.Trees) != 0 || len(empty.PullRequests) != 0 {
		t.Fatalf("empty %+v", empty)
	}
	run := func(id int64, name, model string) {
		t.Helper()
		ref := session(name)
		for _, tr := range []db.Transition{{TaskID: id, To: db.StateLaunching, BeginAttempt: true}, {TaskID: id, To: db.StateRunning, Session: &ref}} {
			if _, err := s.TransitionTask(ctx, tr); err != nil {
				t.Fatal(err)
			}
		}
		now := time.Now().UTC()
		if err := s.PutObservationAt(ctx, execution.Observation{Session: ref, State: "done", Project: "app", Config: execution.Config{Model: model}, UpdatedAt: now}, now); err != nil {
			t.Fatal(err)
		}
	}
	finish := func(id int64) {
		t.Helper()
		if _, err := s.TransitionTask(ctx, db.Transition{TaskID: id, To: db.StateDone}); err != nil {
			t.Fatal(err)
		}
		acceptTask(t, s, ctx, id)
	}
	a, b := mustTask(t, s, ctx, p.ID, "a", nil), mustTask(t, s, ctx, other.ID, "b", nil)
	byHand, open2 := mustTask(t, s, ctx, p.ID, "by hand", nil), mustTask(t, s, ctx, p.ID, "open", nil)
	for _, in := range []db.NewTree{{Title: "done", Tasks: []db.TreeMember{{TaskID: a.ID}, {TaskID: b.ID}}}, {Title: "going", Tasks: []db.TreeMember{{TaskID: open2.ID}}}} {
		if _, err := s.CreateTree(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	run(a.ID, "first", "one")
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: a.ID, To: db.StateFailed}); err != nil {
		t.Fatal(err)
	}
	run(a.ID, "second", "two")
	run(b.ID, "third", "two")
	run(open2.ID, "fourth", "two")
	for _, id := range []int64{a.ID, b.ID} {
		finish(id)
	}
	acceptTask(t, s, ctx, byHand.ID)
	// One pull request two tasks name counts once, in its latest state.
	for _, d := range []struct {
		task int64
		prs  []db.PullRequest
	}{{a.ID, []db.PullRequest{pr(pull1, "open"), pr(pull2, "")}}, {b.ID, []db.PullRequest{pr(pull1, "merged")}}} {
		if _, err := s.SetWorkDetails(ctx, d.task, db.WorkDetailsInput{PullRequests: d.prs}); err != nil {
			t.Fatal(err)
		}
	}
	passClock(t, mustTask(t, s, ctx, p.ID, "last", nil).CreatedAt)

	got := mustStats(t, s, ctx, db.StatsQuery{})
	if tasks, sessions := statsTotals(got); tasks != 3 || sessions != 4 {
		t.Fatalf("%d tasks and %d sessions, want 3 and 4: %+v", tasks, sessions, got.Work)
	}
	for _, w := range got.Work {
		switch {
		case w.ProjectID == p.ID && w.Model == "one": // a's first attempt
			if w.Tasks != 0 || w.Sessions != 1 {
				t.Fatalf("first attempt %+v", w)
			}
		case w.ProjectID == p.ID && w.Model == "two":
			if w.Tasks != 1 || w.Sessions != 2 || w.Harness == nil || *w.Harness != "t3" || w.MachineID == nil {
				t.Fatalf("a's last attempt and the open task %+v", w)
			}
		case w.ProjectID == p.ID && w.Model == "": // completed by hand: nothing ran
			if w.Tasks != 1 || w.Sessions != 0 || w.Harness != nil || w.MachineID != nil {
				t.Fatalf("by hand %+v", w)
			}
		case w.ProjectID == other.ID && w.Model == "two" && w.Tasks == 1 && w.Sessions == 1:
		default:
			t.Fatalf("unexpected %+v", w)
		}
	}
	if len(got.Trees) != 1 || len(got.Trees[0].Runs) != 2 {
		t.Fatalf("trees %+v, want the finished one with both its projects", got.Trees)
	}
	if got.Since == nil || got.PullRequestsSince == nil || len(got.PullRequests) != 2 {
		t.Fatalf("%+v", got)
	}
	page, err := s.StatsPullRequests(ctx, db.StatsQuery{}, "o/r", ptr("merged"), 1)
	if err != nil || page.Total != 1 || page.PullRequests[0].URL != pull1 || page.PullRequests[0].TaskID != a.ID {
		t.Fatalf("merged %+v %v", page, err)
	}
	if page, err = s.StatsPullRequests(ctx, db.StatsQuery{}, "", ptr(""), 1); err != nil || page.Total != 1 || page.PullRequests[0].URL != pull2 {
		t.Fatalf("no state %+v %v", page, err)
	}

	one := mustStats(t, s, ctx, db.StatsQuery{ProjectID: &other.ID})
	if tasks, sessions := statsTotals(one); tasks != 1 || sessions != 1 || len(one.Trees) != 1 || len(one.Trees[0].Runs) != 1 || len(one.PullRequests) != 1 {
		t.Fatalf("one project %+v", one)
	}
	before := mustStats(t, s, ctx, db.StatsQuery{To: got.Since.Add(-time.Hour)})
	if before.Since == nil || len(before.Work) != 0 || len(before.Trees) != 0 || len(before.PullRequests) != 0 {
		t.Fatalf("before any work %+v", before)
	}
}

func caseStatsVisibility(t *testing.T, open Factory) {
	w := newVisibleWorld(t, open)
	s := w.s
	alice, carol, blue := as(w.red, w.alice), as(w.red, w.carol), as(w.blue, w.bob)
	secret, shared := w.task(t, alice, "secret", db.VisibilityPrivate), w.task(t, carol, "shared", "")
	for ctx, task := range map[context.Context]db.Task{alice: secret, carol: shared} {
		if _, err := s.CreateTree(ctx, db.NewTree{Title: task.Title, Visibility: *task.Visibility, Tasks: []db.TreeMember{{TaskID: task.ID}}}); err != nil {
			t.Fatal(err)
		}
		acceptTask(t, s, ctx, task.ID)
	}
	if _, err := s.SetWorkDetails(alice, secret.ID, db.WorkDetailsInput{PullRequests: []db.PullRequest{pr(pull1, "open")}}); err != nil {
		t.Fatal(err)
	}
	passClock(t, w.task(t, alice, "last", db.VisibilityPrivate).CreatedAt)
	for _, c := range []struct {
		label          string
		ctx            context.Context
		tasks, pull, n int
	}{{"owner", alice, 2, 1, 2}, {"teammate", carol, 1, 0, 1}, {"other team", blue, 0, 0, 0}} {
		got := mustStats(t, s, c.ctx, db.StatsQuery{})
		tasks, _ := statsTotals(got)
		page, err := s.StatsPullRequests(c.ctx, db.StatsQuery{}, "", nil, 10)
		if err != nil {
			t.Fatal(err)
		}
		if tasks != c.tasks || len(got.Trees) != c.n || len(got.PullRequests) != c.pull || page.Total != c.pull || (got.Since == nil) != (c.tasks == 0) {
			t.Fatalf("%s sees %+v and %+v", c.label, got, page)
		}
	}
	// A member no longer in the team counts nothing.
	_, err := s.Stats(as(w.red, w.nora), db.StatsQuery{})
	wantNoScope(t, "outsider", err)
}
