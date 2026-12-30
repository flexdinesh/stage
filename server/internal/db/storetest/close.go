package storetest

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
)

func init() {
	register("CloseTreeAndReopen", caseCloseTreeAndReopen)
	register("ClosedTreeReleasesNothing", caseClosedTreeReleasesNothing)
	register("ClosedTreeRefusesActivityAndUnarchivesTask", caseClosedTreeRefusesActivityAndUnarchivesTask)
	register("ArchiveTaskRules", caseArchiveTaskRules)
	register("DeleteOnlyUnstarted", caseDeleteOnlyUnstarted)
}

// launch starts task id (attempt 1, a thread) and leaves it in end.
func launch(t *testing.T, s *db.Store, ctx context.Context, id int64, thread string, end db.TaskState) {
	t.Helper()
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: id, To: db.StateLaunching, BeginAttempt: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: id, To: db.StateRunning, Session: &db.SessionRef{ConnectionID: s.ActiveID(db.LocalMachine, "t3"), ExternalSessionID: thread}}); err != nil {
		t.Fatal(err)
	}
	if end != db.StateRunning {
		setState(t, s, ctx, id, end)
	}
}

func wantConflict(t *testing.T, err error, contains string) {
	t.Helper()
	var conflict *db.ConflictError
	if !errors.As(err, &conflict) || !strings.Contains(err.Error(), contains) {
		t.Fatalf("want conflict containing %q, got %v", contains, err)
	}
}

func listTasks(t *testing.T, s *db.Store, ctx context.Context, finished string) []int64 {
	t.Helper()
	ts, err := s.ListTasks(ctx, db.TaskFilter{Finished: finished})
	if err != nil {
		t.Fatal(err)
	}
	ids := []int64{}
	for _, x := range ts {
		ids = append(ids, x.ID)
	}
	slices.Sort(ids)
	return ids
}

func listTreeIDs(t *testing.T, s *db.Store, ctx context.Context, view db.TreeView) []int64 {
	t.Helper()
	trees, err := s.ListTrees(ctx, db.TreeFilter{View: view})
	if err != nil {
		t.Fatal(err)
	}
	ids := []int64{}
	for _, x := range trees {
		ids = append(ids, x.ID)
	}
	slices.Sort(ids)
	return ids
}

func lastEvent(t *testing.T, s *db.Store, ctx context.Context, id int64) string {
	t.Helper()
	evs, err := s.TaskEvents(ctx, id)
	if err != nil || len(evs) == 0 {
		t.Fatalf("events of %d: %v", id, err)
	}
	return evs[len(evs)-1].Detail
}

func caseCloseTreeAndReopen(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-1")
	a := mustTask(t, s, ctx, p.ID, "a", nil)
	b := mustTask(t, s, ctx, p.ID, "b", []int64{a.ID})
	c := mustTask(t, s, ctx, p.ID, "c", []int64{b.ID})
	tree := *b.TreeID
	solo := mustTask(t, s, ctx, p.ID, "solo", nil)

	// A running member blocks close and archive (named in the error).
	launch(t, s, ctx, a.ID, "th-a", db.StateRunning)
	_, err := s.FinishTree(ctx, tree, db.TreeClosed, db.FinishRequest{})
	wantConflict(t, err, "#1 is running")
	_, err = s.SetTreeArchived(ctx, tree, true)
	wantConflict(t, err, "#1 is running")

	// Cancelled a, unstarted b and c: closing closes every member with it.
	setState(t, s, ctx, a.ID, db.StateCancelled)
	got, err := s.FinishTree(ctx, tree, db.TreeClosed, db.FinishRequest{Reason: "approach abandoned"})
	if err != nil || got.Status != db.TreeClosed || got.FinishedAt == nil || got.FinishedBy == nil || *got.FinishedBy != db.ByUser ||
		got.FinishReason == nil || *got.FinishReason != "approach abandoned" {
		t.Fatalf("close %+v %v", got.Tree, err)
	}
	for _, id := range []int64{a.ID, b.ID, c.ID} {
		st := getTask(t, s, ctx, id)
		if st.Status != db.StatusClosed || !st.ClosedWithTree || st.ClosedBy == nil || *st.ClosedBy != db.ByUser ||
			st.TreeStatus == nil || *st.TreeStatus != db.TreeClosed || readiness(st) != "-" {
			t.Fatalf("member %d of closed tree %+v", id, st)
		}
	}
	if st := getTask(t, s, ctx, a.ID); st.State != db.StateCancelled {
		t.Fatalf("closing changed a's execution state %s", st.State)
	}
	if got.Deletable {
		t.Fatal("tree with a launched member is not deletable")
	}
	// Closing again replays; completing a closed tree needs a reopen.
	if again, err := s.FinishTree(ctx, tree, db.TreeClosed, db.FinishRequest{}); err != nil || again.Status != db.TreeClosed {
		t.Fatalf("close replay %+v %v", again.Tree, err)
	}
	_, err = s.FinishTree(ctx, tree, db.TreeCompleted, db.FinishRequest{})
	wantConflict(t, err, "Reopen the tree first")

	// Members leave the default (open) list; finished and all list them.
	if ids := listTasks(t, s, ctx, ""); !slices.Equal(ids, []int64{solo.ID}) {
		t.Fatalf("open tasks %v", ids)
	}
	if ids := listTasks(t, s, ctx, "true"); !slices.Equal(ids, []int64{a.ID, b.ID, c.ID}) {
		t.Fatalf("finished tasks %v", ids)
	}
	if ids := listTasks(t, s, ctx, "all"); len(ids) != 4 {
		t.Fatalf("all tasks %v", ids)
	}
	if ids := listTreeIDs(t, s, ctx, db.TreeViewActive); len(ids) != 0 {
		t.Fatalf("active trees %v", ids)
	}
	for _, view := range []db.TreeView{db.TreeViewClosed, db.TreeViewFinished} {
		if ids := listTreeIDs(t, s, ctx, view); !slices.Equal(ids, []int64{tree}) {
			t.Fatalf("%s trees %v", view, ids)
		}
	}
	if ids := listTreeIDs(t, s, ctx, db.TreeViewCompleted); len(ids) != 0 {
		t.Fatalf("completed trees %v", ids)
	}

	// A finished tree refuses changes, naming who closed it and why; rename
	// does not.
	d := mustTask(t, s, ctx, p.ID, "d", nil)
	_, err = s.AddToTree(ctx, tree, d.ID, nil)
	wantConflict(t, err, `Tree 1 was closed by a person on `)
	wantConflict(t, err, `: "approach abandoned". It accepts no changes; its journal is kept.`)
	_, err = s.SetNeeds(ctx, c.ID, []int64{a.ID})
	wantConflict(t, err, "accepts no changes")
	wantConflict(t, s.RemoveFromTree(ctx, tree, c.ID), "accepts no changes")
	_, err = s.StartableInTree(ctx, tree)
	wantConflict(t, err, "accepts no changes")
	_, err = s.UpdateTree(ctx, tree, db.TreePatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByAgent}})
	wantConflict(t, err, "accepts no changes")
	_, err = s.CreateTask(ctx, db.NewTask{ConnectionID: dbtest.T3Connection, ProjectID: p.ID, Title: "e", Prompt: "p",
		TreeID: &tree})
	wantConflict(t, err, "accepts no changes")
	if _, err := s.UpdateTree(ctx, tree, db.TreePatch{Title: db.Optional[string]{Set: true, V: "renamed"}}); err != nil {
		t.Fatalf("rename closed tree: %v", err)
	}

	// Archive is a flag: the tree stays closed and leaves the closed view.
	if got, err = s.SetTreeArchived(ctx, tree, true); err != nil || got.ArchivedAt == nil || got.Status != db.TreeClosed {
		t.Fatalf("archive %+v %v", got.Tree, err)
	}
	if ids := listTreeIDs(t, s, ctx, db.TreeViewArchived); !slices.Equal(ids, []int64{tree}) {
		t.Fatalf("archived trees %v", ids)
	}
	if ids := listTreeIDs(t, s, ctx, db.TreeViewClosed); len(ids) != 0 {
		t.Fatalf("closed trees while archived %v", ids)
	}
	if got, err = s.SetTreeArchived(ctx, tree, false); err != nil || got.ArchivedAt != nil {
		t.Fatalf("unarchive %+v %v", got.Tree, err)
	}

	// Reopen: the tree and the members closed with it.
	if got, err = s.ReopenTree(ctx, tree); err != nil || got.Status != db.TreeOpen || got.FinishedAt != nil || got.FinishedBy != nil {
		t.Fatalf("reopen %+v %v", got.Tree, err)
	}
	if st := getTask(t, s, ctx, b.ID); st.ClosedAt != nil || readiness(st) != "blocked" {
		t.Fatalf("reopened member %+v readiness %s", st, readiness(st))
	}
	if st := getTask(t, s, ctx, a.ID); st.Status != db.StatusFailed || st.ClosedAt != nil {
		t.Fatalf("reopened cancelled member %+v", st)
	}
}

func caseClosedTreeReleasesNothing(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-1")
	a := mustTask(t, s, ctx, p.ID, "a", nil)
	b := mustTask(t, s, ctx, p.ID, "b", []int64{a.ID})
	launch(t, s, ctx, a.ID, "th-a", db.StateDone)
	acceptTask(t, s, ctx, a.ID)
	if _, err := s.UpdateTree(ctx, *b.TreeID, db.TreePatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByStage}}); err != nil {
		t.Fatal(err)
	}
	if ids, err := s.LaunchableTasks(ctx); err != nil || !slices.Equal(ids, []int64{b.ID}) {
		t.Fatalf("launchable while open %v %v", ids, err)
	}
	if _, err := s.FinishTree(ctx, *b.TreeID, db.TreeCompleted, db.FinishRequest{}); err != nil {
		t.Fatal(err)
	}
	if ids, err := s.LaunchableTasks(ctx); err != nil || len(ids) != 0 {
		t.Fatalf("launchable in completed tree %v %v", ids, err)
	}
	if st := getTask(t, s, ctx, a.ID); st.Status != db.StatusCompleted {
		t.Fatalf("completed member %+v", st)
	}
	// Run by agent: no ready episode while archived.
	if _, err := s.ReopenTree(ctx, *b.TreeID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateTree(ctx, *b.TreeID, db.TreePatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByAgent}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetTreeArchived(ctx, *b.TreeID, true); err != nil {
		t.Fatal(err)
	}
	if ids, err := s.MarkReady(ctx); err != nil || len(ids) != 0 {
		t.Fatalf("ready in archived tree %v %v", ids, err)
	}
}

func caseClosedTreeRefusesActivityAndUnarchivesTask(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-1")
	a := mustTask(t, s, ctx, p.ID, "a", nil)
	b := mustTask(t, s, ctx, p.ID, "b", []int64{a.ID})
	launch(t, s, ctx, a.ID, "th-a", db.StateCancelled)
	if _, err := s.FinishTree(ctx, *b.TreeID, db.TreeClosed, db.FinishRequest{}); err != nil {
		t.Fatal(err)
	}
	// A closed member refuses state changes; the tree stays closed.
	_, err := s.TransitionTask(ctx, db.Transition{TaskID: a.ID, To: db.StateRunning})
	wantConflict(t, err, "Task #1 was closed by a person")
	tree, err := s.GetTree(ctx, *b.TreeID)
	if err != nil || tree.Status != db.TreeClosed || tree.FinishedAt == nil {
		t.Fatalf("activity reopened closed tree %+v %v", tree.Tree, err)
	}

	solo := mustTask(t, s, ctx, p.ID, "solo", nil)
	launch(t, s, ctx, solo.ID, "th-solo", db.StateFailed)
	if got, err := s.ArchiveTask(ctx, solo.ID, true); err != nil || got.ArchivedAt == nil {
		t.Fatalf("archive %+v %v", got, err)
	}
	setState(t, s, ctx, solo.ID, db.StateNeedsInput)
	if got := getTask(t, s, ctx, solo.ID); got.ArchivedAt != nil {
		t.Fatalf("activity did not unarchive %+v", got)
	}
	if ev := lastEvent(t, s, ctx, solo.ID); ev != "unarchived: became needs input" {
		t.Fatalf("event %q", ev)
	}
}

func caseArchiveTaskRules(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-1")
	a := mustTask(t, s, ctx, p.ID, "a", nil)
	b := mustTask(t, s, ctx, p.ID, "b", []int64{a.ID})
	_, err := s.ArchiveTask(ctx, b.ID, true)
	wantConflict(t, err, "archive the tree, or remove it from the tree first")

	solo := mustTask(t, s, ctx, p.ID, "solo", nil)
	launch(t, s, ctx, solo.ID, "th-solo", db.StateRunning)
	_, err = s.ArchiveTask(ctx, solo.ID, true)
	wantConflict(t, err, "#3 is running")
	setState(t, s, ctx, solo.ID, db.StateDone)
	if _, err := s.ArchiveTask(ctx, solo.ID, true); err != nil {
		t.Fatal(err)
	}
	if ids := listTasks(t, s, ctx, ""); slices.Contains(ids, solo.ID) {
		t.Fatalf("archived task listed as open %v", ids)
	}
	// Archiving is no outcome: work left to do is not finished, only hidden.
	if ids := listTasks(t, s, ctx, "true"); len(ids) != 0 {
		t.Fatalf("finished %v", ids)
	}
	if ids := listTasks(t, s, ctx, "all"); !slices.Contains(ids, solo.ID) {
		t.Fatalf("all %v", ids)
	}
	// An archived task cannot join a tree.
	_, err = s.AddToTree(ctx, *b.TreeID, solo.ID, nil)
	wantConflict(t, err, "is archived: unarchive it first")
	if got, err := s.ArchiveTask(ctx, solo.ID, false); err != nil || got.ArchivedAt != nil {
		t.Fatalf("unarchive %+v %v", got, err)
	}

	// An unlaunched spawned task can be archived too; its launch waits.
	sc := mustSchedule(t, s, ctx, p.ID, "*/5 * * * *")
	fired := mustFire(t, s, ctx, sc.ID, sc.NextRunAt.Add(time.Second))
	if fired.TaskID == nil {
		t.Fatalf("fire %+v", fired)
	}
	timed := getTask(t, s, ctx, *fired.TaskID)
	due := func() []int64 {
		t.Helper()
		ds, err := s.PendingLaunches(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		ids := []int64{}
		for _, d := range ds {
			ids = append(ids, d.ID)
		}
		return ids
	}
	if ids := due(); !slices.Equal(ids, []int64{timed.ID}) {
		t.Fatalf("due %v", ids)
	}
	if _, err := s.ArchiveTask(ctx, timed.ID, true); err != nil {
		t.Fatal(err)
	}
	if ids := due(); len(ids) != 0 {
		t.Fatalf("archived task due %v", ids)
	}
}

func caseDeleteOnlyUnstarted(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-1")

	fresh := mustTask(t, s, ctx, p.ID, "fresh", nil)
	if !fresh.Deletable {
		t.Fatal("fresh task is deletable")
	}
	failed := mustTask(t, s, ctx, p.ID, "failed", nil)
	launch(t, s, ctx, failed.ID, "th-f", db.StateFailed)
	if got := getTask(t, s, ctx, failed.ID); got.Deletable {
		t.Fatal("launched task is not deletable")
	}
	wantConflict(t, s.DeleteTask(ctx, failed.ID), "has recorded work: archive it instead")
	// Restart after a failed launch keeps it started (launch_attempt > 0, no thread).
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: failed.ID, To: db.StateLaunching, BeginAttempt: true}); err != nil {
		t.Fatal(err)
	}
	setState(t, s, ctx, failed.ID, db.StateFailed)
	wantConflict(t, s.DeleteTask(ctx, failed.ID), "has recorded work")
	if err := s.DeleteTask(ctx, fresh.ID); err != nil {
		t.Fatalf("delete fresh: %v", err)
	}

	// Trees: deletable only while every member is unstarted; delete removes the tasks.
	a := mustTask(t, s, ctx, p.ID, "a", nil)
	b := mustTask(t, s, ctx, p.ID, "b", []int64{a.ID})
	tree, err := s.GetTree(ctx, *b.TreeID)
	if err != nil || !tree.Deletable {
		t.Fatalf("unstarted tree deletable %+v %v", tree.Tree, err)
	}
	if err := s.DeleteTree(ctx, *b.TreeID); err != nil {
		t.Fatal(err)
	}
	if !treeGone(t, s, ctx, *b.TreeID) {
		t.Fatal("deleted tree exists")
	}
	for _, id := range []int64{a.ID, b.ID} {
		if _, err := s.GetTask(ctx, id); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("member %d survived tree delete: %v", id, err)
		}
	}
	x := mustTask(t, s, ctx, p.ID, "x", nil)
	y := mustTask(t, s, ctx, p.ID, "y", []int64{x.ID})
	launch(t, s, ctx, x.ID, "th-x", db.StateDone)
	wantConflict(t, s.DeleteTree(ctx, *y.TreeID), "has recorded work: archive it instead")
	if got, err := s.GetTree(ctx, *y.TreeID); err != nil || got.Deletable {
		t.Fatalf("started tree deletable %+v %v", got.Tree, err)
	}
}
