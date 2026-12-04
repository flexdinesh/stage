package storetest

import (
	"errors"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Create-and-claim (ADR 0022) and the session project preview get_context
// shows for a session no task owns.

func init() {
	register("CreateClaimedTask", caseCreateClaimedTask)
	register("CreateClaimedTaskRefusalCreatesNothing", caseCreateClaimedTaskRefusal)
	register("SessionProjectPreview", caseSessionProjectPreview)
}

// caseCreateClaimedTask: one call creates the task and opens the caller's
// claim on it (running, no launch); a dependent created with needs on it
// waits for its report.
func caseCreateClaimedTask(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-create-claim")
	caller := session("planner")
	agent := asAgent(ctx, &caller)
	r, err := s.CreateClaimedTask(agent, db.NewTask{ConnectionID: dbtest.T3Connection, ProjectID: p.ID, Title: "mine", Prompt: "do it", OriginSession: &caller}, db.ClaimOptions{Exclusive: true})
	if err != nil {
		t.Fatal(err)
	}
	got := r.Task
	if !r.Created || got.State != db.StateRunning || got.LaunchAttempt != 0 || got.Session != nil {
		t.Fatalf("created and claimed: created %v state %s attempt %d session %v", r.Created, got.State, got.LaunchAttempt, got.Session)
	}
	if run := got.AgentRun; run == nil || !run.Active || run.Actor != "agent" || run.Session == nil || *run.Session != caller {
		t.Fatalf("agentRun %+v", got.AgentRun)
	}
	if r.Change == nil || !r.Change.Changed {
		t.Fatalf("claim transition %+v", r.Change)
	}
	if owned, err := s.TaskByClaimSession(ctx, caller); err != nil || owned.ID != got.ID {
		t.Fatalf("claimed task by caller session: %+v %v", owned.ID, err)
	}
	// No harness connection is needed: the caller runs it (ADR 0019). The
	// session's newest open claim names its task.
	bare, err := s.CreateClaimedTask(agent, db.NewTask{ProjectID: p.ID, Title: "no harness"}, db.ClaimOptions{Exclusive: true})
	if err != nil || bare.Task.State != db.StateRunning || bare.Task.ConnectionID != nil || bare.Task.AgentRun == nil || !bare.Task.AgentRun.Active {
		t.Fatalf("create and claim without a connection: %+v %v", bare.Task, err)
	}
	if owned, err := s.TaskByClaimSession(ctx, caller); err != nil || owned.ID != bare.Task.ID {
		t.Fatalf("newest open claim by caller session: %+v %v", owned.ID, err)
	}
	if _, _, err := s.ReleaseTask(agent, bare.Task.ID); err != nil {
		t.Fatal(err)
	}
	if owned, err := s.TaskByClaimSession(ctx, caller); err != nil || owned.ID != got.ID {
		t.Fatalf("after release the earlier claim: %+v %v", owned.ID, err)
	}
	events, err := s.TaskEvents(ctx, got.ID)
	if err != nil || len(events) != 2 || events[0].ToState != db.StateBacklog || events[1].ToState != db.StateRunning {
		t.Fatalf("events %+v %v", events, err)
	}
	dependent := mustTask(t, s, ctx, p.ID, "after mine", []int64{got.ID})
	if dependent.TreeID == nil || dependent.Readiness == nil || *dependent.Readiness != db.ReadinessBlocked {
		t.Fatalf("dependent before report: tree %v readiness %v", dependent.TreeID, dependent.Readiness)
	}
	if _, err := s.ReportTask(agent, got.ID, done("mine done", "r-mine")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TaskByClaimSession(ctx, caller); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("a reported claim still names its session: %v", err)
	}
	after, err := s.GetTask(ctx, dependent.ID)
	// Released: an auto member reads no readiness (Stage launches it).
	if err != nil || after.Readiness != nil && *after.Readiness == db.ReadinessBlocked {
		t.Fatalf("dependent after report: %+v %v", after.Readiness, err)
	}
}

// caseCreateClaimedTaskRefusal: a claim the new task could not take
// (prerequisites without acceptance, a member of a tree run by Stage)
// refuses the whole create.
func caseCreateClaimedTaskRefusal(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-create-refuse")
	agent := asAgent(ctx, nil)
	need := mustTask(t, s, ctx, p.ID, "need", nil)
	count := func() int {
		t.Helper()
		ts, err := s.ListTasks(ctx, db.TaskFilter{})
		if err != nil {
			t.Fatal(err)
		}
		return len(ts)
	}
	before := count()
	in := db.NewTask{ConnectionID: dbtest.T3Connection, ProjectID: p.ID, Title: "blocked", Prompt: "p", Needs: []int64{need.ID}}
	if _, err := s.CreateClaimedTask(agent, in, db.ClaimOptions{Exclusive: true}); err == nil || !strings.Contains(err.Error(), "Prerequisites") {
		t.Fatalf("created and claimed a blocked task: %v", err)
	}
	mustClaim(t, s, agent, need.ID)
	if _, err := s.ReportTask(agent, need.ID, done("need done", "r-need")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateClaimedTask(agent, in, db.ClaimOptions{Exclusive: true}); conflictCode(err) != "tree_run_by_stage" {
		t.Fatalf("created and claimed a member of a tree run by Stage: %v", err)
	}
	if after := count(); after != before {
		t.Fatalf("a refused claim left %d tasks (want %d)", after, before)
	}
	tree, err := s.GetTask(ctx, need.ID)
	if err != nil {
		t.Fatal(err)
	}
	if tree.TreeID != nil {
		if _, err := s.UpdateTree(ctx, *tree.TreeID, db.TreePatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByAgent}}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.CreateClaimedTask(agent, in, db.ClaimOptions{Exclusive: true}); err != nil {
			t.Fatalf("tree run by agent: %v", err)
		}
	}
}

// caseSessionProjectPreview: the preview names the project actively bound
// to the session's workspace; with history, also the workspace's current
// group; else none.
func caseSessionProjectPreview(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	connection := int64(dbtest.T3Connection)
	binding := func(w execution.WorkspaceInfo) db.ProjectBinding {
		return db.ProjectBinding{ConnectionID: connection, ExternalProjectID: w.ID, Workspace: w.WorkspaceRoot}
	}
	bound := mustProject(t, s, ctx, "proj-preview")
	b := db.ProjectBinding{ConnectionID: connection, ExternalProjectID: "proj-preview", Workspace: "/w/proj-preview"}
	for _, history := range []bool{false, true} {
		if p, err := s.SessionProjectPreview(ctx, b, history); err != nil || p.ID != bound.ID {
			t.Fatalf("bound preview (history %v): %+v %v", history, p, err)
		}
	}
	current, err := s.Workspaces(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	inventory := []execution.WorkspaceInfo{}
	for _, w := range current {
		inventory = append(inventory, execution.WorkspaceInfo{ID: w.ExternalID, WorkspaceRoot: w.Workspace})
	}
	grouped := execution.WorkspaceInfo{ID: "folder", Title: "Organized folder", WorkspaceRoot: "/w/folder"}
	groupID := refreshGroupWorkspaces(t, s, ctx, connection, append(inventory, grouped)...)[grouped.ID]
	if p, err := s.SessionProjectPreview(ctx, binding(grouped), true); err != nil || p.ID != groupID {
		t.Fatalf("grouped preview: %+v %v", p, err)
	}
	if _, err := s.SessionProjectPreview(ctx, binding(grouped), false); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("grouped preview without history: %v", err)
	}
	unknown := db.ProjectBinding{ConnectionID: connection, ExternalProjectID: "nowhere", Workspace: "/w/nowhere"}
	if _, err := s.SessionProjectPreview(ctx, unknown, true); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("unknown preview: %v", err)
	}
}
