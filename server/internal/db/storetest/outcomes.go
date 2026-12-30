package storetest

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
)

func init() {
	register("CloseTaskAndReopen", caseCloseTaskAndReopen)
	register("ClosedNeedBlocksDependents", caseClosedNeedBlocksDependents)
	register("CompleteTreeClosesTheRest", caseCompleteTreeClosesTheRest)
	register("AgentOutcomeRules", caseAgentOutcomeRules)
}

// closeEvents lists task id's close journal events as "type text".
func closeEvents(t *testing.T, s *db.Store, ctx context.Context, id int64) []string {
	t.Helper()
	page, err := s.ReadJournal(ctx, db.JournalOwner{TaskID: &id}, db.JournalQuery{Kind: "events"})
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, e := range page.Entries {
		if strings.HasPrefix(e.EventType, "task_clos") {
			out = append(out, e.EventType+" "+e.Text)
		}
	}
	return out
}

func caseCloseTaskAndReopen(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-1")
	a := mustTask(t, s, ctx, p.ID, "a", nil)

	res, err := s.CloseTask(ctx, a.ID, db.CloseRequest{RequestID: "c1", Reason: "duplicate of #9"})
	if err != nil || res.Held || res.Task.Status != db.StatusClosed || res.Task.ClosedAt == nil ||
		res.Task.ClosedBy == nil || *res.Task.ClosedBy != db.ByUser || res.Task.CloseReason == nil ||
		*res.Task.CloseReason != "duplicate of #9" || res.Task.ClosedWithTree {
		t.Fatalf("close %+v %v", res, err)
	}
	if evs := closeEvents(t, s, ctx, a.ID); !slices.Equal(evs, []string{"task_closed Closed by you: duplicate of #9"}) {
		t.Fatalf("close events %q", evs)
	}
	// Closing again replays and journals nothing.
	if again, err := s.CloseTask(ctx, a.ID, db.CloseRequest{RequestID: "c2"}); err != nil || again.Task.Status != db.StatusClosed {
		t.Fatalf("close replay %+v %v", again, err)
	}
	if evs := closeEvents(t, s, ctx, a.ID); len(evs) != 1 {
		t.Fatalf("replay journaled %q", evs)
	}
	// A closed task refuses runs and edits, naming who closed it and why.
	_, err = s.TransitionTask(ctx, db.Transition{TaskID: a.ID, To: db.StateLaunching, BeginAttempt: true})
	wantConflict(t, err, `Task #1 was closed by a person on `)
	wantConflict(t, err, `: "duplicate of #9". It accepts no changes; its journal is kept.`)
	_, err = s.UpdateTask(ctx, a.ID, db.TaskPatch{Title: db.Optional[string]{Set: true, V: "renamed"}})
	wantConflict(t, err, "accepts no changes")
	// Either outcome moves a task from the open list to the finished one.
	if ids := listTasks(t, s, ctx, ""); len(ids) != 0 {
		t.Fatalf("open list %v", ids)
	}
	if ids := listTasks(t, s, ctx, "true"); !slices.Equal(ids, []int64{a.ID}) {
		t.Fatalf("finished list %v", ids)
	}

	// Reopen clears the close.
	if _, err := s.ReopenTask(ctx, a.ID, db.AcceptanceRequest{RequestID: "r1"}); err != nil {
		t.Fatal(err)
	}
	if got := getTask(t, s, ctx, a.ID); got.Status != db.StatusBacklog || got.ClosedAt != nil || got.ClosedBy != nil || got.CloseReason != nil {
		t.Fatalf("reopened %+v", got)
	}

	// Running and completed tasks are refused.
	launch(t, s, ctx, a.ID, "th-a", db.StateRunning)
	_, err = s.CloseTask(ctx, a.ID, db.CloseRequest{RequestID: "c3"})
	wantConflict(t, err, "#1 is running: stop it first")
	setState(t, s, ctx, a.ID, db.StateDone)
	acceptTask(t, s, ctx, a.ID)
	_, err = s.CloseTask(ctx, a.ID, db.CloseRequest{RequestID: "c4"})
	wantConflict(t, err, "Task #1 is completed. Reopen it before closing it.")
}

func caseClosedNeedBlocksDependents(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-1")
	a := mustTask(t, s, ctx, p.ID, "a", nil)
	b := mustTask(t, s, ctx, p.ID, "b", []int64{a.ID})
	if _, err := s.UpdateTree(ctx, *b.TreeID, db.TreePatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByStage}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseTask(ctx, a.ID, db.CloseRequest{RequestID: "c"}); err != nil {
		t.Fatal(err)
	}
	got := getTask(t, s, ctx, b.ID)
	if readiness(got) != "blocked" || !slices.Equal(got.ClosedNeeds, []int64{a.ID}) {
		t.Fatalf("dependent of closed need %+v readiness %s", got, readiness(got))
	}
	if ids, err := s.LaunchableTasks(ctx); err != nil || len(ids) != 0 {
		t.Fatalf("launchable with closed need %v %v", ids, err)
	}
	// The tree stays open: a closed member does not finish it.
	if tree, err := s.GetTree(ctx, *b.TreeID); err != nil || tree.Status != db.TreeOpen {
		t.Fatalf("tree %+v %v", tree.Tree, err)
	}
}

func caseCompleteTreeClosesTheRest(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-1")
	a := mustTask(t, s, ctx, p.ID, "a", nil)
	b := mustTask(t, s, ctx, p.ID, "b", []int64{a.ID})
	c := mustTask(t, s, ctx, p.ID, "c", []int64{a.ID})
	tree := *b.TreeID
	launch(t, s, ctx, a.ID, "th-a", db.StateDone)
	acceptTask(t, s, ctx, a.ID)
	if _, err := s.CloseTask(ctx, c.ID, db.CloseRequest{RequestID: "c", Reason: "not needed"}); err != nil {
		t.Fatal(err)
	}

	got, err := s.FinishTree(ctx, tree, db.TreeCompleted, db.FinishRequest{RequestID: "f"})
	if err != nil || got.Status != db.TreeCompleted || got.FinishedAt == nil || got.FinishReason != nil {
		t.Fatalf("complete %+v %v", got.Tree, err)
	}
	if st := getTask(t, s, ctx, a.ID); st.Status != db.StatusCompleted || st.ClosedAt != nil {
		t.Fatalf("completed member %+v", st)
	}
	if st := getTask(t, s, ctx, b.ID); st.Status != db.StatusClosed || !st.ClosedWithTree {
		t.Fatalf("rest not closed with tree %+v", st)
	}
	if st := getTask(t, s, ctx, c.ID); st.Status != db.StatusClosed || st.ClosedWithTree {
		t.Fatalf("own close changed %+v", st)
	}
	if ids := listTreeIDs(t, s, ctx, db.TreeViewCompleted); !slices.Equal(ids, []int64{tree}) {
		t.Fatalf("completed trees %v", ids)
	}

	// Reopen restores only the members closed with the tree.
	if _, err := s.ReopenTree(ctx, tree); err != nil {
		t.Fatal(err)
	}
	if st := getTask(t, s, ctx, b.ID); st.ClosedAt != nil || st.Status != db.StatusBacklog {
		t.Fatalf("member closed with tree %+v", st)
	}
	if ids, err := s.LaunchableTasks(ctx); err != nil || !slices.Equal(ids, []int64{b.ID}) {
		t.Fatalf("launchable after reopen %v %v", ids, err)
	}
	if st := getTask(t, s, ctx, c.ID); st.Status != db.StatusClosed {
		t.Fatalf("member closed on its own reopened %+v", st)
	}
	if st := getTask(t, s, ctx, a.ID); st.Status != db.StatusCompleted {
		t.Fatalf("completed member %+v", st)
	}
}

func caseAgentOutcomeRules(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-1")
	agent := asAgent(ctx, nil)
	x := mustTask(t, s, ctx, p.ID, "x", nil)
	y := mustTask(t, s, ctx, p.ID, "y", nil)

	// An agent states why.
	_, err := s.CloseTask(agent, x.ID, db.CloseRequest{RequestID: "x0"})
	var invalid *db.InvalidError
	if !errors.As(err, &invalid) || invalid.Code != "reason_required" {
		t.Fatalf("agent close without reason: %v", err)
	}
	res, err := s.CloseTask(agent, x.ID, db.CloseRequest{RequestID: "x1", Reason: "superseded"})
	if err != nil || res.Held || res.Task.ClosedBy == nil || *res.Task.ClosedBy != db.ByAgent {
		t.Fatalf("agent close %+v %v", res, err)
	}
	// An agent reopens an agent's close, never a person's.
	if _, err := s.ReopenTask(agent, x.ID, db.AcceptanceRequest{RequestID: "xr"}); err != nil {
		t.Fatalf("agent reopens agent close: %v", err)
	}
	if _, err := s.CloseTask(ctx, y.ID, db.CloseRequest{RequestID: "y1"}); err != nil {
		t.Fatal(err)
	}
	_, err = s.ReopenTask(agent, y.ID, db.AcceptanceRequest{RequestID: "yr"})
	var forbidden *db.ForbiddenError
	if !errors.As(err, &forbidden) || forbidden.Code != "reopen_forbidden" {
		t.Fatalf("agent reopens person's close: %v", err)
	}

	// Review required holds an agent's close for a person.
	required := db.ReviewRequired
	z, err := s.CreateTask(ctx, db.NewTask{ConnectionID: dbtest.T3Connection, ProjectID: p.ID, Title: "z", Prompt: "p", Review: &required})
	if err != nil {
		t.Fatal(err)
	}
	res, err = s.CloseTask(agent, z.ID, db.CloseRequest{RequestID: "z1", Reason: "obsolete"})
	if err != nil || !res.Held || res.Task.ClosedAt != nil || res.Task.Status != db.StatusBacklog {
		t.Fatalf("held close %+v %v", res, err)
	}
	if evs := closeEvents(t, s, ctx, z.ID); !slices.Equal(evs, []string{"task_close_proposed close proposed by agent; review required"}) {
		t.Fatalf("held events %q", evs)
	}

	// Agents finish trees too; closing one needs a reason.
	a := mustTask(t, s, ctx, p.ID, "a", nil)
	b := mustTask(t, s, ctx, p.ID, "b", []int64{a.ID})
	_, err = s.FinishTree(agent, *b.TreeID, db.TreeClosed, db.FinishRequest{RequestID: "t0"})
	if !errors.As(err, &invalid) || invalid.Code != "reason_required" {
		t.Fatalf("agent tree close without reason: %v", err)
	}
	tree, err := s.FinishTree(agent, *b.TreeID, db.TreeClosed, db.FinishRequest{RequestID: "t1", Reason: "plan changed"})
	if err != nil || tree.FinishedBy == nil || *tree.FinishedBy != db.ByAgent {
		t.Fatalf("agent tree close %+v %v", tree.Tree, err)
	}
}
