package storetest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/t3"
)

func init() {
	register("CreateTreeAndLevels", caseCreateTreeAndLevels)
	register("TreeLevels", caseTreeLevels)
	register("SetNeedsRules", caseSetNeedsRules)
	register("SpliceDiamondDedupe", caseSpliceDiamondDedupe)
	register("MoveBetweenTrees", caseMoveBetweenTrees)
	register("DissolveAndEmptyTrees", caseDissolveAndEmptyTrees)
	register("ReadinessAndLaunchable", caseReadinessAndLaunchable)
	register("RunByStandaloneAndLeaving", caseRunByStandaloneAndLeaving)
	register("MarkReadyOnce", caseMarkReadyOnce)
	register("ListTreesRollup", caseListTreesRollup)
	register("TreeTimesAndEvents", caseTreeTimesAndEvents)
	register("ConcurrentNeedsSerialize", caseConcurrentNeedsSerialize)
	register("ConcurrentNeedsCycle", caseConcurrentNeedsCycle)
}

func setState(t *testing.T, s *db.Store, ctx context.Context, id int64, to db.TaskState) {
	t.Helper()
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: id, To: to}); err != nil {
		t.Fatalf("task %d to %s: %v", id, to, err)
	}
}

// needs sets id's needs (failing the test on error).
func needs(t *testing.T, s *db.Store, ctx context.Context, id int64, ids ...int64) db.Task {
	t.Helper()
	got, err := s.SetNeeds(ctx, id, ids)
	if err != nil {
		t.Fatalf("set needs of %d to %v: %v", id, ids, err)
	}
	return got
}

func getTask(t *testing.T, s *db.Store, ctx context.Context, id int64) db.Task {
	t.Helper()
	got, err := s.GetTask(ctx, id)
	if err != nil {
		t.Fatalf("get task %d: %v", id, err)
	}
	return got
}

func readiness(task db.Task) string {
	if task.Readiness == nil {
		return "-"
	}
	return string(*task.Readiness)
}

func mustTree(t *testing.T, s *db.Store, ctx context.Context, title string, runBy db.RunBy, members ...db.TreeMember) db.TreeDetail {
	t.Helper()
	tree, err := s.CreateTree(ctx, db.NewTree{Title: title, RunBy: runBy, Tasks: members})
	if err != nil {
		t.Fatalf("create tree %q: %v", title, err)
	}
	return tree
}

func treeGone(t *testing.T, s *db.Store, ctx context.Context, id int64) bool {
	t.Helper()
	_, err := s.GetTree(ctx, id)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		t.Fatal(err)
	}
	return errors.Is(err, db.ErrNotFound)
}

func caseCreateTreeAndLevels(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-1")
	q := mustProject(t, s, ctx, "proj-2")
	a := mustTask(t, s, ctx, p.ID, "a", nil)
	b := mustTask(t, s, ctx, q.ID, "b", nil) // trees may span projects
	c := mustTask(t, s, ctx, p.ID, "c", nil)
	d := mustTask(t, s, ctx, p.ID, "d", nil)
	e := mustTask(t, s, ctx, p.ID, "e", nil)
	// x is alone in another tree: joining moves it and the emptied tree goes.
	x := mustTask(t, s, ctx, p.ID, "x", nil)
	old := mustTree(t, s, ctx, "old", "", db.TreeMember{TaskID: x.ID})

	tree := mustTree(t, s, ctx, "Ship it", db.RunByStage,
		db.TreeMember{TaskID: e.ID, Needs: []int64{c.ID, d.ID}}, // needs may name members listed later
		db.TreeMember{TaskID: a.ID}, db.TreeMember{TaskID: b.ID},
		db.TreeMember{TaskID: c.ID, Needs: []int64{a.ID, b.ID}},
		db.TreeMember{TaskID: d.ID, Needs: []int64{a.ID}},
		db.TreeMember{TaskID: x.ID},
	)
	if tree.Title != "Ship it" || tree.RunBy != db.RunByStage || len(tree.Tasks) != 6 {
		t.Fatalf("tree %+v", tree.Tree)
	}
	if got := fmt.Sprint(tree.Levels); got != fmt.Sprint([][]int64{{a.ID, b.ID, x.ID}, {c.ID, d.ID}, {e.ID}}) {
		t.Fatalf("levels %s", got)
	}
	want := []db.TreeEdge{{TaskID: c.ID, NeedID: a.ID}, {TaskID: c.ID, NeedID: b.ID}, {TaskID: d.ID, NeedID: a.ID}, {TaskID: e.ID, NeedID: c.ID}, {TaskID: e.ID, NeedID: d.ID}}
	if !slices.Equal(tree.Edges, want) {
		t.Fatalf("edges %v want %v", tree.Edges, want)
	}
	got := getTask(t, s, ctx, c.ID)
	if got.TreeID == nil || *got.TreeID != tree.ID || got.TreeTitle == nil || *got.TreeTitle != "Ship it" ||
		got.RunBy != db.RunByStage ||
		!slices.Equal(got.Needs, []int64{a.ID, b.ID}) || !slices.Equal(got.Dependents, []int64{e.ID}) {
		t.Fatalf("member c %+v", got)
	}
	if got, err := s.GetTree(ctx, old.ID); err != nil || got.Status != db.TreeArchived || len(got.Tasks) != 0 {
		t.Fatalf("empty tree must remain archived: %+v %v", got, err)
	}
	var invalid *db.InvalidError
	if _, err := s.CreateTree(ctx, db.NewTree{Title: "none"}); !errors.As(err, &invalid) {
		t.Fatalf("empty tree: %v", err)
	}
	if _, err := s.CreateTree(ctx, db.NewTree{Title: "dup", Tasks: []db.TreeMember{{TaskID: a.ID}, {TaskID: a.ID}}}); !errors.As(err, &invalid) {
		t.Fatalf("duplicate member: %v", err)
	}
	if _, err := s.CreateTree(ctx, db.NewTree{Title: "missing", Tasks: []db.TreeMember{{TaskID: 9999}}}); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("missing member: %v", err)
	}
}

func caseTreeLevels(t *testing.T, open Factory) {
	e := func(task, need int64) db.TreeEdge { return db.TreeEdge{TaskID: task, NeedID: need} }
	cases := []struct {
		name  string
		ids   []int64
		edges []db.TreeEdge
		want  [][]int64
	}{
		{"empty", nil, nil, [][]int64{}},
		{"diamond", []int64{4, 3, 2, 1}, []db.TreeEdge{e(2, 1), e(3, 1), e(4, 2), e(4, 3)}, [][]int64{{1}, {2, 3}, {4}}},
		// 3 needs 1 directly and through 2: longest path puts it below 2.
		{"skip level", []int64{1, 2, 3}, []db.TreeEdge{e(2, 1), e(3, 1), e(3, 2)}, [][]int64{{1}, {2}, {3}}},
		{"outside need ignored", []int64{5, 6}, []db.TreeEdge{e(5, 99), e(6, 5)}, [][]int64{{5}, {6}}},
		{"duplicates", []int64{2, 1, 2}, []db.TreeEdge{e(2, 1)}, [][]int64{{1}, {2}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := db.TreeLevels(c.ids, c.edges); fmt.Sprint(got) != fmt.Sprint(c.want) || got == nil {
				t.Fatalf("got %v want %v", got, c.want)
			}
		})
	}
}

func caseSetNeedsRules(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-1")
	var conflict *db.ConflictError

	// Create with needs and no tree: treeless needs are pulled into a new
	// tree run by Stage named after the first need.
	a := mustTask(t, s, ctx, p.ID, "Plan", nil)
	b := mustTask(t, s, ctx, p.ID, "Build", []int64{a.ID})
	if b.TreeID == nil || b.TreeTitle == nil || *b.TreeTitle != "Plan" || b.RunBy != db.RunByStage || !slices.Equal(b.Needs, []int64{a.ID}) {
		t.Fatalf("created with needs %+v", b)
	}
	tree := *b.TreeID
	if got := getTask(t, s, ctx, a.ID); got.TreeID == nil || *got.TreeID != tree {
		t.Fatalf("need pulled into the tree %+v", got)
	}
	// Create with needs in a tree joins it; a treeless need is pulled in too.
	solo := mustTask(t, s, ctx, p.ID, "solo", nil)
	c := mustTask(t, s, ctx, p.ID, "Test", []int64{b.ID, solo.ID})
	if *c.TreeID != tree || *getTask(t, s, ctx, solo.ID).TreeID != tree {
		t.Fatalf("join needs' tree %+v", c)
	}
	// Needs in different trees: refused, nothing written.
	other := mustTask(t, s, ctx, p.ID, "other", nil)
	otherDep := mustTask(t, s, ctx, p.ID, "other dep", []int64{other.ID})
	if _, err := s.CreateTask(ctx, db.NewTask{ConnectionID: dbtest.T3Connection, ProjectID: p.ID, Title: "x", Prompt: "p",
		Needs: []int64{a.ID, other.ID}}); !errors.As(err, &conflict) {
		t.Fatalf("needs in two trees: %v", err)
	}
	// Explicit tree: a need in another tree is refused; no needs just joins.
	if _, err := s.CreateTask(ctx, db.NewTask{ConnectionID: dbtest.T3Connection, ProjectID: p.ID, Title: "x", Prompt: "p",
		TreeID: &tree, Needs: []int64{other.ID}}); !errors.As(err, &conflict) {
		t.Fatalf("need outside explicit tree: %v", err)
	}
	joined, err := s.CreateTask(ctx, db.NewTask{ConnectionID: dbtest.T3Connection, ProjectID: p.ID, Title: "joined", Prompt: "p",
		TreeID: otherDep.TreeID})
	if err != nil || joined.TreeID == nil || *joined.TreeID != *otherDep.TreeID || len(joined.Needs) != 0 {
		t.Fatalf("join explicit tree %+v %v", joined, err)
	}
	if _, err := s.CreateTask(ctx, db.NewTask{ConnectionID: dbtest.T3Connection, ProjectID: p.ID, Title: "x", Prompt: "p",
		TreeID: ptr[int64](9999)}); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("missing tree: %v", err)
	}

	// SetNeeds: self, missing, cycle (direct and transitive).
	if _, err := s.SetNeeds(ctx, c.ID, []int64{c.ID}); !errors.As(err, &conflict) {
		t.Fatalf("self: %v", err)
	}
	if _, err := s.SetNeeds(ctx, c.ID, []int64{9999}); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("missing need: %v", err)
	}
	if _, err := s.SetNeeds(ctx, a.ID, []int64{c.ID}); !errors.As(err, &conflict) {
		t.Fatalf("transitive cycle: %v", err)
	}
	if _, err := s.SetNeeds(ctx, b.ID, []int64{c.ID}); !errors.As(err, &conflict) {
		t.Fatalf("direct cycle: %v", err)
	}
	if got := getTask(t, s, ctx, b.ID); !slices.Equal(got.Needs, []int64{a.ID}) {
		t.Fatalf("refused change must keep needs %v", got.Needs)
	}
	// Duplicates collapse; order does not matter.
	if got := needs(t, s, ctx, c.ID, solo.ID, b.ID, b.ID); !slices.Equal(got.Needs, []int64{b.ID, solo.ID}) {
		t.Fatalf("dedupe %v", got.Needs)
	}
	// A completed need is allowed.
	setState(t, s, ctx, solo.ID, db.StateDone)
	acceptTask(t, s, ctx, solo.ID)
	d := mustTask(t, s, ctx, p.ID, "d", []int64{solo.ID})
	if !slices.Equal(d.Needs, []int64{solo.ID}) {
		t.Fatalf("completed need %+v", d)
	}
	// Needs change only in backlog; the same set is a no-op in any state.
	setState(t, s, ctx, c.ID, db.StateRunning)
	if _, err := s.SetNeeds(ctx, c.ID, []int64{b.ID}); !errors.As(err, &conflict) {
		t.Fatalf("running task needs change: %v", err)
	}
	if _, err := s.SetNeeds(ctx, c.ID, []int64{b.ID, solo.ID}); err != nil {
		t.Fatalf("unchanged needs of a running task: %v", err)
	}
	// A non-backlog task joins a tree only without needs.
	r := mustTask(t, s, ctx, p.ID, "running", nil)
	setState(t, s, ctx, r.ID, db.StateRunning)
	if _, err := s.AddToTree(ctx, tree, r.ID, []int64{a.ID}); !errors.As(err, &conflict) {
		t.Fatalf("running task with needs: %v", err)
	}
	if got := getTask(t, s, ctx, r.ID); got.TreeID != nil {
		t.Fatalf("refused add must roll back %+v", got)
	}
	if _, err := s.AddToTree(ctx, tree, r.ID, nil); err != nil {
		t.Fatalf("running task without needs: %v", err)
	}
}

func caseSpliceDiamondDedupe(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-1")
	a := mustTask(t, s, ctx, p.ID, "a", nil)
	b := mustTask(t, s, ctx, p.ID, "b", []int64{a.ID})
	c := mustTask(t, s, ctx, p.ID, "c", []int64{a.ID})
	d := mustTask(t, s, ctx, p.ID, "d", []int64{b.ID, c.ID})
	tree := *d.TreeID

	// Splice b: d takes over b's need a (alongside c).
	if err := s.RemoveFromTree(ctx, tree, b.ID); err != nil {
		t.Fatal(err)
	}
	got := getTask(t, s, ctx, d.ID)
	if !slices.Equal(got.Needs, []int64{a.ID, c.ID}) {
		t.Fatalf("after splicing b: %+v", got.Needs)
	}
	if gb := getTask(t, s, ctx, b.ID); gb.TreeID != nil || len(gb.Needs) != 0 || len(gb.Dependents) != 0 {
		t.Fatalf("spliced b must be standalone %+v", gb)
	}
	// Splice c: its need a is already d's (deduplicated).
	if err := s.RemoveFromTree(ctx, tree, c.ID); err != nil {
		t.Fatal(err)
	}
	if got := getTask(t, s, ctx, d.ID); !slices.Equal(got.Needs, []int64{a.ID}) {
		t.Fatalf("after splicing c: %v", got.Needs)
	}
	if err := s.RemoveFromTree(ctx, tree, b.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("remove non-member: %v", err)
	}
	// Delete splices too: x <- y <- z, delete y => x <- z.
	x := mustTask(t, s, ctx, p.ID, "x", nil)
	y := mustTask(t, s, ctx, p.ID, "y", []int64{x.ID})
	z := mustTask(t, s, ctx, p.ID, "z", []int64{y.ID})
	if err := s.DeleteTask(ctx, y.ID); err != nil {
		t.Fatal(err)
	}
	if got := getTask(t, s, ctx, z.ID); !slices.Equal(got.Needs, []int64{x.ID}) {
		t.Fatalf("delete splice %v", got.Needs)
	}
}

func caseMoveBetweenTrees(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-1")
	a := mustTask(t, s, ctx, p.ID, "a", nil)
	b := mustTask(t, s, ctx, p.ID, "b", []int64{a.ID})
	c := mustTask(t, s, ctx, p.ID, "c", []int64{b.ID})
	m := mustTask(t, s, ctx, p.ID, "m", nil)
	t2 := mustTree(t, s, ctx, "second", db.RunByAgent, db.TreeMember{TaskID: m.ID})

	tree, err := s.AddToTree(ctx, t2.ID, b.ID, []int64{m.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Tasks) != 2 || fmt.Sprint(tree.Levels) != fmt.Sprint([][]int64{{m.ID}, {b.ID}}) {
		t.Fatalf("second tree %+v", tree)
	}
	gb := getTask(t, s, ctx, b.ID)
	if *gb.TreeID != t2.ID || !slices.Equal(gb.Needs, []int64{m.ID}) || len(gb.Dependents) != 0 || gb.RunBy != db.RunByAgent {
		t.Fatalf("moved b %+v", gb)
	}
	if gc := getTask(t, s, ctx, c.ID); !slices.Equal(gc.Needs, []int64{a.ID}) || *gc.TreeID != *c.TreeID {
		t.Fatalf("c must take over b's need in the old tree %+v", gc)
	}
	// A need from another tree is refused when adding.
	var conflict *db.ConflictError
	if _, err := s.AddToTree(ctx, t2.ID, b.ID, []int64{a.ID}); !errors.As(err, &conflict) {
		t.Fatalf("need from another tree: %v", err)
	}
	if _, err := s.AddToTree(ctx, 9999, b.ID, nil); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("missing tree: %v", err)
	}
}

func caseDissolveAndEmptyTrees(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-1")
	a := mustTask(t, s, ctx, p.ID, "a", nil)
	b := mustTask(t, s, ctx, p.ID, "b", []int64{a.ID})
	if err := s.DissolveTree(ctx, *b.TreeID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetTree(ctx, *b.TreeID); err != nil || got.Status != db.TreeArchived || len(got.Tasks) != 0 {
		t.Fatalf("dissolved tree must remain archived: %+v %v", got, err)
	}
	for _, id := range []int64{a.ID, b.ID} {
		if got := getTask(t, s, ctx, id); got.TreeID != nil || len(got.Needs)+len(got.Dependents) != 0 {
			t.Fatalf("dissolved member %+v", got)
		}
	}
	if err := s.DissolveTree(ctx, *b.TreeID); err != nil {
		t.Fatalf("dissolve twice: %v", err)
	}

	// The last member leaving (removed or deleted) archives the tree.
	x := mustTask(t, s, ctx, p.ID, "x", nil)
	y := mustTask(t, s, ctx, p.ID, "y", []int64{x.ID})
	tree := *y.TreeID
	if err := s.RemoveFromTree(ctx, tree, y.ID); err != nil {
		t.Fatal(err)
	}
	if treeGone(t, s, ctx, tree) {
		t.Fatal("tree with a member left must stay")
	}
	if err := s.DeleteTask(ctx, x.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetTree(ctx, tree); err != nil || got.Status != db.TreeArchived || len(got.Tasks) != 0 {
		t.Fatalf("empty tree must remain archived: %+v %v", got, err)
	}
}

func caseReadinessAndLaunchable(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-1")
	a := mustTask(t, s, ctx, p.ID, "a", nil)
	b := mustTask(t, s, ctx, p.ID, "b", []int64{a.ID})
	if _, err := s.UpdateTree(ctx, *b.TreeID, db.TreePatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByStage}}); err != nil {
		t.Fatal(err)
	}
	launchable := func() []int64 {
		t.Helper()
		ids, err := s.LaunchableTasks(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return ids
	}
	solo := mustTask(t, s, ctx, p.ID, "solo", nil)
	if r := readiness(solo); r != "-" {
		t.Fatalf("task outside a tree has no readiness: %s", r)
	}
	// Backlog root: ready (the user starts it; auto never launches roots).
	if ra, rb := readiness(getTask(t, s, ctx, a.ID)), readiness(getTask(t, s, ctx, b.ID)); ra != "ready" || rb != "blocked" {
		t.Fatalf("initial a=%s b=%s", ra, rb)
	}
	if ids := launchable(); len(ids) != 0 {
		t.Fatalf("launchable before acceptance %v", ids)
	}
	setState(t, s, ctx, a.ID, db.StateRunning)
	setState(t, s, ctx, a.ID, db.StateDone)
	if ra, rb := readiness(getTask(t, s, ctx, a.ID)), readiness(getTask(t, s, ctx, b.ID)); ra != "-" || rb != "blocked" {
		t.Fatalf("done but unaccepted a=%s b=%s", ra, rb)
	}
	acceptTask(t, s, ctx, a.ID)
	// Auto with needs accepted: no readiness, launchable.
	if rb := readiness(getTask(t, s, ctx, b.ID)); rb != "-" {
		t.Fatalf("auto released b=%s", rb)
	}
	if ids := launchable(); !slices.Equal(ids, []int64{b.ID}) {
		t.Fatalf("launchable %v", ids)
	}
	// A member follows its tree: no runBy of its own.
	if _, err := s.UpdateTask(ctx, b.ID, db.TaskPatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByAgent}}); err == nil || !strings.Contains(err.Error(), "runBy is set on the tree") {
		t.Fatalf("member runBy patch: %v", err)
	}
	// Run by agent: ready, not launchable.
	if _, err := s.UpdateTree(ctx, *b.TreeID, db.TreePatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByAgent}}); err != nil {
		t.Fatal(err)
	}
	if got := getTask(t, s, ctx, b.ID); readiness(got) != "ready" || got.RunBy != db.RunByAgent {
		t.Fatalf("agent-run b %+v", got)
	}
	if ids := launchable(); len(ids) != 0 {
		t.Fatalf("run by agent must not launch %v", ids)
	}
	// Back to Stage: launchable again; then agent for the rest.
	if _, err := s.UpdateTree(ctx, *b.TreeID, db.TreePatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByStage}}); err != nil {
		t.Fatal(err)
	}
	if ids := launchable(); !slices.Equal(ids, []int64{b.ID}) {
		t.Fatalf("run by stage launchable %v", ids)
	}
	if _, err := s.UpdateTree(ctx, *b.TreeID, db.TreePatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByAgent}}); err != nil {
		t.Fatal(err)
	}
	// A failed, interrupted or cancelled need keeps dependents blocked.
	for _, st := range []db.TaskState{db.StateFailed, db.StateInterrupted, db.StateCancelled} {
		f := mustTask(t, s, ctx, p.ID, "f-"+string(st), nil)
		dep := mustTask(t, s, ctx, p.ID, "dep-"+string(st), []int64{f.ID})
		setState(t, s, ctx, f.ID, st)
		if r := readiness(getTask(t, s, ctx, dep.ID)); r != "blocked" {
			t.Fatalf("need %s: dependent %s", st, r)
		}
		if ids := launchable(); slices.Contains(ids, dep.ID) {
			t.Fatalf("need %s: dependent launchable", st)
		}
	}
	startable, err := s.StartableInTree(ctx, *b.TreeID)
	if err != nil || !slices.Equal(startable, []int64{b.ID}) {
		t.Fatalf("startable %v %v", startable, err)
	}
}

// caseRunByStandaloneAndLeaving: a standalone task has its own run-by
// (default stage), a task joining a tree cannot set one, and a task leaving
// a tree keeps the tree's (ADR 0023).
func caseRunByStandaloneAndLeaving(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-1")
	solo := mustTask(t, s, ctx, p.ID, "solo", nil)
	if solo.RunBy != db.RunByStage {
		t.Fatalf("default run by %q", solo.RunBy)
	}
	agent, err := s.CreateTask(ctx, db.NewTask{ConnectionID: dbtest.T3Connection, ProjectID: p.ID, Title: "agent", Prompt: "p", RunBy: db.RunByAgent})
	if err != nil || agent.RunBy != db.RunByAgent {
		t.Fatalf("create run by agent %+v %v", agent, err)
	}
	if got, err := s.UpdateTask(ctx, solo.ID, db.TaskPatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByAgent}}); err != nil || got.RunBy != db.RunByAgent {
		t.Fatalf("patch standalone %+v %v", got, err)
	}
	if _, err := s.CreateTask(ctx, db.NewTask{ConnectionID: dbtest.T3Connection, ProjectID: p.ID, Title: "member", Prompt: "p",
		Needs: []int64{solo.ID}, RunBy: db.RunByAgent}); err == nil || !strings.Contains(err.Error(), "runBy is set on the tree") {
		t.Fatalf("member create with runBy: %v", err)
	}
	// A member follows its tree; leaving it keeps the tree's run-by.
	b := mustTask(t, s, ctx, p.ID, "b", []int64{solo.ID})
	if b.RunBy != db.RunByStage {
		t.Fatalf("member of a new tree %q", b.RunBy)
	}
	if _, err := s.UpdateTree(ctx, *b.TreeID, db.TreePatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByAgent}}); err != nil {
		t.Fatal(err)
	}
	c := mustTask(t, s, ctx, p.ID, "c", []int64{b.ID})
	if err := s.RemoveFromTree(ctx, *c.TreeID, c.ID); err != nil {
		t.Fatal(err)
	}
	if got := getTask(t, s, ctx, c.ID); got.TreeID != nil || got.RunBy != db.RunByAgent {
		t.Fatalf("removed member %+v", got)
	}
	if _, err := s.UpdateTree(ctx, *b.TreeID, db.TreePatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByStage}}); err != nil {
		t.Fatal(err)
	}
	tree := *b.TreeID
	if err := s.DissolveTree(ctx, tree); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{solo.ID, b.ID} {
		if got := getTask(t, s, ctx, id); got.TreeID != nil || got.RunBy != db.RunByStage {
			t.Fatalf("dissolved member %+v", got)
		}
	}
}

func caseMarkReadyOnce(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-1")
	a := mustTask(t, s, ctx, p.ID, "a", nil)
	b := mustTask(t, s, ctx, p.ID, "b", []int64{a.ID})
	if _, err := s.UpdateTree(ctx, *b.TreeID, db.TreePatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByAgent}}); err != nil {
		t.Fatal(err)
	}
	mark := func() []int64 {
		t.Helper()
		ids, err := s.MarkReady(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return ids
	}
	readyEvents := func() int {
		t.Helper()
		events, err := s.TaskEvents(ctx, b.ID)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, e := range events {
			if e.Detail == "ready: needs completed" {
				n++
			}
		}
		return n
	}
	// The ready root (no needs) never notifies.
	if ids := mark(); len(ids) != 0 {
		t.Fatalf("before acceptance %v", ids)
	}
	setState(t, s, ctx, a.ID, db.StateDone)
	acceptTask(t, s, ctx, a.ID)
	if ids := mark(); !slices.Equal(ids, []int64{b.ID}) {
		t.Fatalf("first mark %v", ids)
	}
	if got := getTask(t, s, ctx, b.ID); got.ReadyAt == nil || readiness(got) != "ready" {
		t.Fatalf("ready b %+v", got)
	}
	if ids := mark(); len(ids) != 0 || readyEvents() != 1 {
		t.Fatalf("second mark %v, %d events", ids, readyEvents())
	}
	// Blocked again (a new uncompleted need): the episode ends; the next acceptance
	// starts a new one.
	c := mustTask(t, s, ctx, p.ID, "c", nil)
	needs(t, s, ctx, b.ID, a.ID, c.ID)
	if ids := mark(); len(ids) != 0 {
		t.Fatalf("blocked mark %v", ids)
	}
	if got := getTask(t, s, ctx, b.ID); got.ReadyAt != nil {
		t.Fatalf("blocked b keeps readyAt %+v", got.ReadyAt)
	}
	setState(t, s, ctx, c.ID, db.StateDone)
	acceptTask(t, s, ctx, c.ID)
	if ids := mark(); !slices.Equal(ids, []int64{b.ID}) || readyEvents() != 2 {
		t.Fatalf("new episode %v, %d events", ids, readyEvents())
	}
	// A launch clears readyAt.
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: b.ID, To: db.StateLaunching, BeginAttempt: true}); err != nil {
		t.Fatal(err)
	}
	if got := getTask(t, s, ctx, b.ID); got.ReadyAt != nil {
		t.Fatalf("launch keeps readyAt %+v", got.ReadyAt)
	}
}

func caseListTreesRollup(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "alpha")
	q := mustProject(t, s, ctx, "beta")
	a := mustTask(t, s, ctx, p.ID, "a", nil)
	b := mustTask(t, s, ctx, q.ID, "b", []int64{a.ID})
	c := mustTask(t, s, ctx, p.ID, "c", []int64{b.ID})
	r := mustTask(t, s, ctx, p.ID, "r", nil)
	active := *c.TreeID
	if _, err := s.AddToTree(ctx, active, r.ID, nil); err != nil {
		t.Fatal(err)
	}
	setState(t, s, ctx, a.ID, db.StateRunning)

	x := mustTask(t, s, ctx, q.ID, "x", nil)
	y := mustTask(t, s, ctx, q.ID, "y", []int64{x.ID})
	done := *y.TreeID
	setState(t, s, ctx, x.ID, db.StateDone)
	acceptTask(t, s, ctx, x.ID)
	setState(t, s, ctx, y.ID, db.StateDone)
	acceptTask(t, s, ctx, y.ID)

	list := func(f db.TreeFilter) []db.TreeSummary {
		t.Helper()
		out, err := s.ListTrees(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	ids := func(sums []db.TreeSummary) []int64 {
		out := []int64{}
		for _, s := range sums {
			out = append(out, s.ID)
		}
		return out
	}
	got := list(db.TreeFilter{})
	if !slices.Equal(ids(got), []int64{active}) {
		t.Fatalf("active trees %v", ids(got))
	}
	sum := got[0]
	want := db.TreeCounts{Total: 4, Backlog: 3, Blocked: 2, Ready: 1, Running: 1}
	if sum.Counts != want || sum.Levels != 3 || !slices.Equal(sum.Projects, []string{"alpha", "beta"}) || sum.CompletedAt != nil || sum.Title != "a" {
		t.Fatalf("rollup %+v", sum)
	}
	_ = c
	if got := list(db.TreeFilter{View: db.TreeViewAll}); len(got) != 2 {
		t.Fatalf("all trees %v", ids(got))
	}
	past := time.Now().Add(-time.Hour)
	got = list(db.TreeFilter{CompletedFrom: &past})
	if !slices.Contains(ids(got), done) || len(got) != 2 {
		t.Fatalf("completed from past %v", ids(got))
	}
	for _, sm := range got {
		if sm.ID == done && (sm.CompletedAt == nil || sm.Counts.Completed != 2) {
			t.Fatalf("completed tree %+v", sm)
		}
	}
	future := time.Now().Add(time.Hour)
	if got := list(db.TreeFilter{CompletedFrom: &future}); !slices.Equal(ids(got), []int64{active}) {
		t.Fatalf("completed from future %v", ids(got))
	}
	if got := list(db.TreeFilter{View: db.TreeViewAll, ProjectID: &q.ID}); len(got) != 2 {
		t.Fatalf("project beta %v", ids(got))
	}
	if got := list(db.TreeFilter{View: db.TreeViewAll, ProjectID: &p.ID}); !slices.Equal(ids(got), []int64{active}) {
		t.Fatalf("project alpha %v", ids(got))
	}
}

// Tree times: startedAt is the first member launch; lastActivityAt follows
// member and thread updates and orders the list. Detail carries the members'
// events newest first, and each task when it entered its state.
func caseTreeTimesAndEvents(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "alpha").ID
	a := mustTask(t, s, ctx, p, "a", nil)
	b := mustTask(t, s, ctx, p, "b", []int64{a.ID})
	x := mustTask(t, s, ctx, p, "x", nil)
	y := mustTask(t, s, ctx, p, "y", []int64{x.ID})
	first, second := *b.TreeID, *y.TreeID
	list := func() []db.TreeSummary {
		t.Helper()
		out, err := s.ListTrees(ctx, db.TreeFilter{View: db.TreeViewAll})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	got := list()
	if len(got) != 2 || got[0].ID != second || got[0].StartedAt != nil || got[0].LastActivityAt.Before(got[0].CreatedAt) {
		t.Fatalf("newest tree first, not started: %+v", got)
	}

	thread := "th-a"
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: a.ID, To: db.StateLaunching, BeginAttempt: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: a.ID, To: db.StateRunning, Session: &db.SessionRef{ConnectionID: s.ActiveID(db.LocalMachine, "t3"), ExternalSessionID: thread}}); err != nil {
		t.Fatal(err)
	}
	// Observed session times count at millisecond precision (SQLite).
	later := time.Now().UTC().Add(time.Hour).Truncate(time.Millisecond)
	detail := t3.ThreadDetail{Thread: t3.Thread{ThreadID: thread, ProjectID: "proj-1", Title: "a", Status: t3.StatusRunning, CreatedAt: later, UpdatedAt: later}}
	if err := s.PutObservation(ctx, detail.Observation()); err != nil {
		t.Fatal(err)
	}
	setState(t, s, ctx, x.ID, db.StateRunning) // member update, older than the session's
	got = list()
	// Activity updates the times but never the order: newest created first.
	if len(got) != 2 || got[0].ID != second || got[1].ID != first || got[1].StartedAt == nil || !got[1].LastActivityAt.Equal(later) {
		t.Fatalf("thread activity counts, order stays by creation: %+v", got)
	}

	tree, err := s.GetTree(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	if !tree.LastActivityAt.Equal(later) || tree.StartedAt == nil {
		t.Fatalf("detail times %+v", tree.TreeTimes)
	}
	states := []db.TaskState{}
	for _, e := range tree.Events {
		if e.TaskID != a.ID && e.TaskID != b.ID {
			t.Fatalf("foreign event %+v", e)
		}
		states = append(states, e.ToState)
	}
	if len(states) < 4 || states[0] != db.StateRunning || states[1] != db.StateLaunching {
		t.Fatalf("events newest first %v", states)
	}
	for _, m := range tree.Tasks {
		if m.StateSince == nil {
			t.Fatalf("task %d stateSince nil", m.ID)
		}
		if m.ID == a.ID && !m.StateSince.Equal(tree.Events[0].At) {
			t.Fatalf("running since %v, event %v", m.StateSince, tree.Events[0].At)
		}
	}
}

// Need writes serialize (BEGIN IMMEDIATE): racing opposite needs between two
// tasks get exactly one edge and a Conflict, never a loop, raw constraint
// error or SQLITE_BUSY.
func caseConcurrentNeedsSerialize(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "p-race").ID
	for round := range 5 {
		x := mustTask(t, s, ctx, p, fmt.Sprintf("x-%d", round), nil)
		y := mustTask(t, s, ctx, p, fmt.Sprintf("y-%d", round), nil)
		mustTree(t, s, ctx, fmt.Sprintf("race-%d", round), "", db.TreeMember{TaskID: x.ID}, db.TreeMember{TaskID: y.ID})
		errs := make(chan error, 2)
		for _, pair := range [][2]int64{{x.ID, y.ID}, {y.ID, x.ID}} {
			go func() {
				_, err := s.SetNeeds(ctx, pair[0], []int64{pair[1]})
				errs <- err
			}()
		}
		ok := 0
		for range 2 {
			err := <-errs
			var conflict *db.ConflictError
			switch {
			case err == nil:
				ok++
			case errors.As(err, &conflict):
			default:
				t.Fatalf("round %d: unexpected error %v", round, err)
			}
		}
		gx, gy := getTask(t, s, ctx, x.ID), getTask(t, s, ctx, y.ID)
		if ok != 1 || len(gx.Needs)+len(gy.Needs) != 1 {
			t.Fatalf("round %d: %d succeeded, needs x=%v y=%v", round, ok, gx.Needs, gy.Needs)
		}
	}
}

// Two needs changes on disjoint tasks of one tree that would close a cycle
// together (y needs u and v needs x exist; x needs y and u needs v race):
// no task is shared, so only the tree's serialization keeps the graph
// acyclic. Exactly one succeeds; the other is a conflict.
func caseConcurrentNeedsCycle(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "p-cycle").ID
	for round := range 5 {
		x := mustTask(t, s, ctx, p, fmt.Sprintf("x-%d", round), nil)
		y := mustTask(t, s, ctx, p, fmt.Sprintf("y-%d", round), nil)
		u := mustTask(t, s, ctx, p, fmt.Sprintf("u-%d", round), nil)
		v := mustTask(t, s, ctx, p, fmt.Sprintf("v-%d", round), nil)
		mustTree(t, s, ctx, fmt.Sprintf("cycle-%d", round), "",
			db.TreeMember{TaskID: x.ID}, db.TreeMember{TaskID: u.ID},
			db.TreeMember{TaskID: y.ID, Needs: []int64{u.ID}}, db.TreeMember{TaskID: v.ID, Needs: []int64{x.ID}})
		errs := race(2, func(i int) error {
			pair := [][2]int64{{x.ID, y.ID}, {u.ID, v.ID}}[i]
			_, err := s.SetNeeds(ctx, pair[0], []int64{pair[1]})
			return err
		})
		ok := 0
		for _, err := range errs {
			var conflict *db.ConflictError
			switch {
			case err == nil:
				ok++
			case errors.As(err, &conflict):
			default:
				t.Fatalf("round %d: unexpected error %v", round, err)
			}
		}
		gx, gu := getTask(t, s, ctx, x.ID), getTask(t, s, ctx, u.ID)
		if ok != 1 || len(gx.Needs)+len(gu.Needs) != 1 {
			t.Fatalf("round %d: %d succeeded, needs x=%v u=%v", round, ok, gx.Needs, gu.Needs)
		}
	}
}
