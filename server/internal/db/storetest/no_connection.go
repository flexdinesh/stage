package storetest

import (
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Tasks and schedules without a harness connection (ADR 0019).

func init() {
	register("NoConnectionTaskBacklog", caseNoConnectionTaskBacklog)
	register("NoConnectionMemberReadsReady", caseNoConnectionMemberReadsReady)
	register("NoConnectionScheduleDraft", caseNoConnectionScheduleDraft)
}

// caseNoConnectionTaskBacklog: a task saves with a project and title only,
// reads back with no connection or harness, takes no workspace or start
// time, duplicates as such, and a task on a connection can drop it.
func caseNoConnectionTaskBacklog(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-none")
	task, err := s.CreateTask(ctx, db.NewTask{ProjectID: p.ID, Title: "Plan it"})
	if err != nil {
		t.Fatal(err)
	}
	if task.ConnectionID != nil || task.Harness != nil || task.ConnectionActive || task.WorkspacePin != nil || task.Prompt != "" {
		t.Fatalf("task without connection = %+v", task)
	}
	listed, err := s.ListTasks(ctx, db.TaskFilter{ProjectID: &p.ID})
	if err != nil || len(listed) != 1 || listed[0].ID != task.ID {
		t.Fatalf("list = %+v, %v", listed, err)
	}
	for _, in := range []db.NewTask{
		{ProjectID: p.ID, Title: "x", WorkspaceID: "ws_x"},
		{ProjectID: p.ID, Title: "x", BindingID: ptr(int64(1))},
	} {
		if _, err := s.CreateTask(ctx, in); conflictCode(err) != "destination_required" {
			t.Fatalf("create %+v: %v", in, err)
		}
	}
	dup, err := s.DuplicateTask(ctx, task.ID)
	if err != nil || dup.ConnectionID != nil {
		t.Fatalf("duplicate = %+v, %v", dup, err)
	}

	planned := mustTask(t, s, ctx, p.ID, "on T3", nil)
	if planned.Connection() != dbtest.T3Connection || planned.WorkspacePin == nil {
		t.Fatalf("planned = %+v", planned)
	}
	cleared, err := s.UpdateTask(ctx, planned.ID, db.TaskPatch{ConnectionID: db.Optional[int64]{Set: true, Null: true}})
	if err != nil || cleared.ConnectionID != nil || cleared.WorkspacePin != nil || cleared.BindingID != nil {
		t.Fatalf("cleared = %+v, %v", cleared, err)
	}
	if c := cleared.ExecutionConfig; c == nil || c.Model != "" || len(c.Options) != 0 {
		t.Fatalf("cleared config = %+v", c)
	}
	_, err = s.UpdateTask(ctx, planned.ID, db.TaskPatch{ConnectionID: db.Optional[int64]{Set: true, Null: true}, WorkspaceID: db.Optional[string]{Set: true, V: "ws_x"}})
	if conflictCode(err) != "destination_required" {
		t.Fatalf("clear with workspace: %v", err)
	}
	back, err := s.UpdateTask(ctx, planned.ID, db.TaskPatch{ConnectionID: db.Optional[int64]{Set: true, V: dbtest.T3Connection}, ExecutionConfig: db.Optional[execution.Config]{Set: true}})
	if err != nil || back.Connection() != dbtest.T3Connection {
		t.Fatalf("set connection again = %+v, %v", back, err)
	}
}

// caseNoConnectionMemberReadsReady: Stage cannot launch a member with no
// harness, so once its needs are completed it reads ready in a tree run by Stage,
// gets its readiness episode, and no connection's launch pass picks it.
func caseNoConnectionMemberReadsReady(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-none-tree")
	root := mustTask(t, s, ctx, p.ID, "root", nil)
	free, err := s.CreateTask(ctx, db.NewTask{ProjectID: p.ID, Title: "any agent"})
	if err != nil {
		t.Fatal(err)
	}
	mustTree(t, s, ctx, "auto", db.RunByStage,
		db.TreeMember{TaskID: root.ID}, db.TreeMember{TaskID: free.ID, Needs: []int64{root.ID}})
	acceptTask(t, s, ctx, root.ID)
	got, err := s.GetTask(ctx, free.ID)
	if err != nil || got.Readiness == nil || *got.Readiness != db.ReadinessReady {
		t.Fatalf("readiness = %v, %v", got.Readiness, err)
	}
	for _, connection := range []int64{0, dbtest.T3Connection} {
		ids, err := s.LaunchableForConnection(ctx, connection)
		if err != nil || len(ids) != 0 {
			t.Fatalf("launchable on %d = %v, %v", connection, ids, err)
		}
	}
	ready, err := s.MarkReady(ctx)
	if err != nil || len(ready) != 1 || ready[0] != free.ID {
		t.Fatalf("mark ready = %v, %v", ready, err)
	}
}

// caseNoConnectionScheduleDraft: a schedule with no harness saves only
// paused; resuming or running it needs a connection and workspace.
func caseNoConnectionScheduleDraft(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-none-schedule")
	base := db.NewSchedule{ProjectID: p.ID, Title: "nightly", Cron: "0 2 * * *", Tz: "UTC"}
	if _, err := s.CreateSchedule(ctx, base); conflictCode(err) != "destination_required" {
		t.Fatalf("unpaused draft: %v", err)
	}
	base.Paused = true
	draft, err := s.CreateSchedule(ctx, base)
	if err != nil || draft.ConnectionID != nil || !draft.Paused || draft.NextRunAt != nil {
		t.Fatalf("draft = %+v, %v", draft, err)
	}
	if _, err := s.UpdateSchedule(ctx, draft.ID, db.SchedulePatch{Paused: db.Optional[bool]{Set: true, V: false}}); conflictCode(err) != "destination_required" {
		t.Fatalf("resume draft: %v", err)
	}
	if _, err := s.RunScheduleNow(ctx, draft.ID); conflictCode(err) != "destination_required" {
		t.Fatalf("run draft: %v", err)
	}

	live := mustSchedule(t, s, ctx, p.ID, "0 3 * * *")
	clear := db.SchedulePatch{ConnectionID: db.Optional[int64]{Set: true, Null: true}}
	if _, err := s.UpdateSchedule(ctx, live.ID, clear); conflictCode(err) != "destination_required" {
		t.Fatalf("clear unpaused: %v", err)
	}
	clear.Paused = db.Optional[bool]{Set: true, V: true}
	got, err := s.UpdateSchedule(ctx, live.ID, clear)
	if err != nil || got.ConnectionID != nil || got.WorkspacePin != nil || !got.Paused {
		t.Fatalf("cleared = %+v, %v", got, err)
	}
}
