package storetest

import (
	"context"
	"slices"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
)

func init() {
	register("PauseFollowsTheRun", casePauseFollowsTheRun)
	register("PausedTreeStartsNothing", casePausedTreeStartsNothing)
}

func pause(t *testing.T, s *db.Store, ctx context.Context, id int64, when db.PauseWhen, withTree bool) db.Task {
	t.Helper()
	got, err := s.RequestPause(ctx, id, when, withTree)
	if err != nil {
		t.Fatalf("pause %d: %v", id, err)
	}
	return got
}

// casePauseFollowsTheRun: a requested pause takes effect when the run ends for
// it, ends when the run works again, and never hides a failure or a report
// (ADR 0042).
func casePauseFollowsTheRun(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-pause")
	run := func(title string) int64 {
		id := mustTask(t, s, ctx, p.ID, title, nil).ID
		if _, err := s.RequestPause(ctx, id, db.PauseTurn, false); conflictCode(err) != db.CodeNotRunning {
			t.Fatalf("pause of a task that never ran: %v", err)
		}
		setState(t, s, ctx, id, db.StateRunning)
		return id
	}
	want := func(id int64, status db.TaskStatus, paused bool) {
		t.Helper()
		if got := getTask(t, s, ctx, id); got.Status != status || got.Pause.Paused() != paused {
			t.Fatalf("task %q: %s, pause %+v; want %s, paused %v", got.Title, got.Status, got.Pause, status, paused)
		}
	}

	turn := run("after the turn")
	if got := pause(t, s, ctx, turn, db.PauseTurn, false); got.Status != db.StatusRunning || !got.Pause.Pending() || got.Pause.By != "user" {
		t.Fatalf("requested %+v", got.Pause)
	}
	setState(t, s, ctx, turn, db.StateNeedsInput)
	want(turn, db.StatusNeedsInput, false)
	setState(t, s, ctx, turn, db.StateRunning)
	setState(t, s, ctx, turn, db.StateDone)
	want(turn, db.StatusPaused, true)
	setState(t, s, ctx, turn, db.StateRunning)
	setState(t, s, ctx, turn, db.StateDone)
	want(turn, db.StatusToReview, false)

	now := run("now")
	pause(t, s, ctx, now, db.PauseNow, false)
	setState(t, s, ctx, now, db.StateInterrupted)
	want(now, db.StatusPaused, true)

	failed := run("fails")
	pause(t, s, ctx, failed, db.PauseTurn, false)
	setState(t, s, ctx, failed, db.StateFailed)
	want(failed, db.StatusFailed, false)

	withdrawn := run("withdrawn")
	pause(t, s, ctx, withdrawn, db.PauseTurn, false)
	if err := s.CancelPause(ctx, withdrawn); err != nil {
		t.Fatal(err)
	}
	setState(t, s, ctx, withdrawn, db.StateDone)
	want(withdrawn, db.StatusToReview, false)

	reported := run("reports first")
	pause(t, s, ctx, reported, db.PauseTurn, false)
	if _, err := s.ReportTask(asAgent(ctx, nil), reported, db.ReportInput{RequestID: "r1", State: db.StateDone, Summary: "All done"}); err != nil {
		t.Fatal(err)
	}
	want(reported, db.StatusCompleted, false)
}

// casePausedTreeStartsNothing: neither Stage, a person nor an agent starts a
// member of a paused tree; resuming returns the members its pause stopped.
func casePausedTreeStartsNothing(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-tree-pause")
	a := mustTask(t, s, ctx, p.ID, "a", nil)
	b := mustTask(t, s, ctx, p.ID, "b", []int64{a.ID})
	c := needs(t, s, ctx, mustTask(t, s, ctx, p.ID, "c", nil).ID, a.ID)
	tree := *b.TreeID
	setState(t, s, ctx, a.ID, db.StateDone)
	acceptTask(t, s, ctx, a.ID)
	own := mustTask(t, s, ctx, p.ID, "paused on its own", []int64{a.ID})
	for _, id := range []int64{c.ID, own.ID} {
		setState(t, s, ctx, id, db.StateRunning)
	}
	pause(t, s, ctx, own.ID, db.PauseNow, false)
	launchable := func(want ...int64) {
		t.Helper()
		if ids, err := s.LaunchableTasks(ctx); err != nil || !slices.Equal(ids, want) {
			t.Fatalf("launchable %v %v, want %v", ids, err, want)
		}
	}
	launchable(b.ID)
	for range 2 { // a repeat changes nothing
		if err := s.PauseTree(ctx, tree); err != nil {
			t.Fatal(err)
		}
	}
	launchable()
	if _, err := s.StartableInTree(ctx, tree); conflictCode(err) != db.CodeTreePaused {
		t.Fatalf("start ready: %v", err)
	}
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: b.ID, To: db.StateLaunching, BeginAttempt: true}); conflictCode(err) != db.CodeTreePaused {
		t.Fatalf("launch claim: %v", err)
	}
	if _, err := s.UpdateTree(ctx, tree, db.TreePatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByAgent}}); err != nil {
		t.Fatal(err)
	}
	if ids := readyIDs(t, s, db.ReadyFilter{TreeID: &tree}); len(ids) != 0 {
		t.Fatalf("agents see ready work %v", ids)
	}
	if ids, err := s.MarkReady(ctx); err != nil || len(ids) != 0 {
		t.Fatalf("ready notifications %v %v", ids, err)
	}
	if _, err := s.ClaimTask(asAgent(ctx, nil), b.ID, db.ClaimOptions{}); conflictCode(err) != db.CodeTreePaused {
		t.Fatalf("agent claim: %v", err)
	}

	pause(t, s, ctx, c.ID, db.PauseNow, true)
	for _, id := range []int64{c.ID, own.ID} {
		setState(t, s, ctx, id, db.StateInterrupted)
	}
	list, err := s.ListTrees(ctx, db.TreeFilter{})
	if err != nil || len(list) != 1 || list[0].PausedAt == nil || list[0].Counts.Paused != 2 {
		t.Fatalf("roll-up %+v %v", list, err)
	}
	stopped, err := s.ResumeTree(ctx, tree)
	if err != nil || len(stopped) != 1 || stopped[0].ID != c.ID {
		t.Fatalf("resumed members %+v %v", stopped, err)
	}
	if _, err := s.ResumeTree(ctx, tree); conflictCode(err) != db.CodeNotPaused {
		t.Fatalf("second resume: %v", err)
	}
	if ids := readyIDs(t, s, db.ReadyFilter{TreeID: &tree}); !slices.Equal(ids, []int64{b.ID}) {
		t.Fatalf("ready after resume %v", ids)
	}
}
