package storetest

import (
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/execution"
)

func init() {
	register("WorkspaceCatalogLastTaskAt", caseWorkspaceLastTaskAt)
}

// The catalog dates each workspace by its newest pinned task's creation:
// archived tasks count, scheduled runs and other connections' tasks do not,
// and a workspace without tasks has none.
func caseWorkspaceLastTaskAt(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	const connection = dbtest.T3Connection
	p := mustProject(t, s, ctx, "activity")
	busy := execution.WorkspaceInfo{ID: "busy", WorkspaceRoot: "/w/busy"}
	archived := execution.WorkspaceInfo{ID: "archived", WorkspaceRoot: "/w/archived"}
	scheduled := execution.WorkspaceInfo{ID: "scheduled", WorkspaceRoot: "/w/scheduled"}
	idle := execution.WorkspaceInfo{ID: "idle", WorkspaceRoot: "/w/idle"}
	inventory := []execution.WorkspaceInfo{busy, archived, scheduled, idle}
	if _, err := s.RefreshWorkspaces(ctx, connection, inventory); err != nil {
		t.Fatal(err)
	}
	id := func(w execution.WorkspaceInfo) string { return db.WorkspaceID(connection, w.ID, w.WorkspaceRoot) }
	create := func(w execution.WorkspaceInfo) db.Task {
		t.Helper()
		task, err := s.CreateTask(ctx, db.NewTask{ProjectID: p.ID, ConnectionID: connection, WorkspaceID: id(w), Title: w.ID, Prompt: "p"})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}

	create(busy)
	newest := create(busy)
	old := create(archived)
	if _, err := s.ArchiveTask(ctx, old.ID, true); err != nil {
		t.Fatal(err)
	}
	schedule, err := s.CreateSchedule(ctx, db.NewSchedule{ProjectID: p.ID, ConnectionID: connection, WorkspaceID: id(scheduled),
		Title: "nightly", Prompt: "p", Cron: "0 2 * * *", Tz: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RunScheduleNow(ctx, schedule.ID); err != nil {
		t.Fatal(err)
	}

	// The same harness workspace seen through another connection keeps its own activity.
	other := groupConnection(t, s, ctx, db.LocalMachine, "opencode")
	if _, err := s.RefreshWorkspaces(ctx, other, inventory); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTask(ctx, db.NewTask{ProjectID: p.ID, ConnectionID: other, WorkspaceID: db.WorkspaceID(other, idle.ID, idle.WorkspaceRoot), Title: "elsewhere", Prompt: "p"}); err != nil {
		t.Fatal(err)
	}

	rows, _, err := s.WorkspaceCatalog(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]db.Workspace{}
	for _, row := range rows {
		got[row.ExternalID] = row
	}
	if len(got) != len(inventory) {
		t.Fatalf("catalog rows %+v", rows)
	}
	if at := got[busy.ID].LastTaskAt; at == nil || !at.Equal(newest.CreatedAt) {
		t.Fatalf("busy lastTaskAt %v, want the newest task's creation %v", at, newest.CreatedAt)
	}
	if at := got[archived.ID].LastTaskAt; at == nil || !at.Equal(old.CreatedAt) {
		t.Fatalf("archived task still dates its workspace: got %v, want %v", at, old.CreatedAt)
	}
	if at := got[scheduled.ID].LastTaskAt; at != nil {
		t.Fatalf("a scheduled run dated its workspace: %v", at)
	}
	if at := got[idle.ID].LastTaskAt; at != nil {
		t.Fatalf("another connection's task dated this connection's workspace: %v", at)
	}
}
