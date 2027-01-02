package storetest

import (
	"errors"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
)

// Ready work and exclusive claims (ADR 0025).

func init() {
	register("ReadyWorkScopeAndOrder", caseReadyWorkScopeAndOrder)
	register("ExclusiveClaims", caseExclusiveClaims)
	register("ClaimNextTakesOnlyReadyWork", caseClaimNextTakesOnlyReadyWork)
	register("ClaimNextRace", caseClaimNextRace)
}

func agentTask(t *testing.T, s *db.Store, p int64, title string) db.Task {
	t.Helper()
	task, err := s.CreateTask(t.Context(), db.NewTask{ConnectionID: dbtest.T3Connection, ProjectID: p, Title: title, Prompt: "p", RunBy: db.RunByAgent})
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func readyIDs(t *testing.T, s *db.Store, f db.ReadyFilter) []int64 {
	t.Helper()
	list, err := s.ReadyTasks(t.Context(), f)
	if err != nil {
		t.Fatal(err)
	}
	ids := []int64{}
	for _, task := range list {
		ids = append(ids, task.ID)
	}
	return ids
}

func sameIDs(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// caseReadyWorkScopeAndOrder: ready work is backlog tasks run by agent
// (standalone, or members of a tree run by agent whose needs are
// completed) with no open claim, oldest first, scoped by project and
// tree. A standalone task run by agent reads ready; one run by Stage and
// members of a tree run by Stage never list.
func caseReadyWorkScopeAndOrder(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	agent := asAgent(ctx, nil)
	p := mustProject(t, s, ctx, "proj-ready")
	other := mustProject(t, s, ctx, "proj-ready-other")

	solo := agentTask(t, s, p.ID, "solo agent")
	stageSolo := mustTask(t, s, ctx, p.ID, "solo stage", nil)
	root := mustTask(t, s, ctx, p.ID, "root", nil)
	member := mustTask(t, s, ctx, p.ID, "member", []int64{root.ID})
	if _, err := s.UpdateTree(ctx, *member.TreeID, db.TreePatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByAgent}}); err != nil {
		t.Fatal(err)
	}
	stageRoot := mustTask(t, s, ctx, p.ID, "stage root", nil)
	mustTask(t, s, ctx, p.ID, "stage member", []int64{stageRoot.ID})
	elsewhere := agentTask(t, s, other.ID, "elsewhere")

	if got := getTask(t, s, ctx, solo.ID); got.Readiness == nil || *got.Readiness != db.ReadinessReady {
		t.Fatalf("standalone run by agent readiness %v", got.Readiness)
	}
	if got := getTask(t, s, ctx, stageSolo.ID); got.Readiness != nil {
		t.Fatalf("standalone run by Stage readiness %v", *got.Readiness)
	}
	if got := readyIDs(t, s, db.ReadyFilter{ProjectID: &p.ID}); !sameIDs(got, []int64{solo.ID, root.ID}) {
		t.Fatalf("ready in project = %v, want [%d %d]", got, solo.ID, root.ID)
	}
	if got := readyIDs(t, s, db.ReadyFilter{}); !sameIDs(got, []int64{solo.ID, root.ID, elsewhere.ID}) {
		t.Fatalf("ready everywhere = %v", got)
	}
	if got := readyIDs(t, s, db.ReadyFilter{TreeID: member.TreeID}); !sameIDs(got, []int64{root.ID}) {
		t.Fatalf("ready in tree = %v", got)
	}
	if got := readyIDs(t, s, db.ReadyFilter{Limit: 1}); !sameIDs(got, []int64{solo.ID}) {
		t.Fatalf("limit 1 = %v", got)
	}
	ready, err := s.ListTasks(ctx, db.TaskFilter{ProjectID: &p.ID, Readiness: db.ReadinessReady})
	if err != nil {
		t.Fatal(err)
	}
	if len(ready) != 3 { // solo, root, stage root (a root reads ready; Stage runs it on Start)
		t.Fatalf("readiness=ready lists %d tasks", len(ready))
	}
	blocked, err := s.ListTasks(ctx, db.TaskFilter{ProjectID: &p.ID, Readiness: db.ReadinessBlocked})
	if err != nil || len(blocked) != 2 {
		t.Fatalf("readiness=blocked: %d %v", len(blocked), err)
	}

	// A claim takes the root out; its report releases the member.
	mustClaim(t, s, agent, root.ID)
	if got := readyIDs(t, s, db.ReadyFilter{ProjectID: &p.ID}); !sameIDs(got, []int64{solo.ID}) {
		t.Fatalf("ready after claim = %v", got)
	}
	if _, err := s.ReportTask(agent, root.ID, done("root done", "r-root")); err != nil {
		t.Fatal(err)
	}
	if got := readyIDs(t, s, db.ReadyFilter{TreeID: member.TreeID}); !sameIDs(got, []int64{member.ID}) {
		t.Fatalf("ready after report = %v", got)
	}
	// An archived standalone task is not ready.
	if _, err := s.ArchiveTask(ctx, solo.ID, true); err != nil {
		t.Fatal(err)
	}
	if got := getTask(t, s, ctx, solo.ID); got.Readiness != nil {
		t.Fatalf("archived readiness %v", *got.Readiness)
	}
	if got := readyIDs(t, s, db.ReadyFilter{ProjectID: &p.ID}); !sameIDs(got, []int64{member.ID}) {
		t.Fatalf("ready after archive = %v", got)
	}
}

// caseExclusiveClaims: an exclusive claim holds its task for its session;
// another session's claim gets ClaimHeldError naming the holder, the
// holder gets its claim back, and a shared claim upgrades for its own
// session. Release and reports stay open to anyone.
func caseExclusiveClaims(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-exclusive")
	a, b := session("session-a"), session("session-b")
	asA, asB, bare := asAgent(ctx, &a), asAgent(ctx, &b), asAgent(ctx, nil)
	exclusive, shared := db.ClaimOptions{Exclusive: true}, db.ClaimOptions{}

	task := agentTask(t, s, p.ID, "held")
	r, err := s.ClaimTask(asA, task.ID, exclusive)
	if err != nil || !r.Created || r.Task.AgentRun == nil || !r.Task.AgentRun.Exclusive {
		t.Fatalf("exclusive claim: %+v %v", r.Task.AgentRun, err)
	}
	for name, try := range map[string]func() error{
		"exclusive": func() error { _, err := s.ClaimTask(asB, task.ID, exclusive); return err },
		"shared":    func() error { _, err := s.ClaimTask(asB, task.ID, shared); return err },
		"no session": func() error {
			_, err := s.ClaimTask(bare, task.ID, shared)
			return err
		},
	} {
		var held *db.ClaimHeldError
		if err := try(); !errors.As(err, &held) || held.TaskID != task.ID || held.Holder.Session == nil || *held.Holder.Session != a {
			t.Fatalf("%s claim by another session: %v", name, err)
		}
	}
	if again, err := s.ClaimTask(asA, task.ID, exclusive); err != nil || again.Created {
		t.Fatalf("holder claims again: created %v %v", again.Created, err)
	}
	// Release stays open to anyone, and the task is free again.
	if _, _, err := s.ReleaseTask(asB, task.ID); err != nil {
		t.Fatal(err)
	}
	if r, err := s.ClaimTask(asB, task.ID, exclusive); err != nil || !r.Created {
		t.Fatalf("claim after release: %v", err)
	}
	// A report from another session ends the claim.
	if _, err := s.ReportTask(asA, task.ID, done("done by a", "r-held")); err != nil {
		t.Fatalf("report by another session: %v", err)
	}

	open2 := agentTask(t, s, p.ID, "shared")
	if _, err := s.ClaimTask(asA, open2.ID, shared); err != nil {
		t.Fatal(err)
	}
	if r, err := s.ClaimTask(asB, open2.ID, shared); err != nil || r.Created || r.Task.AgentRun.Exclusive {
		t.Fatalf("shared claim on a shared claim: %+v %v", r, err)
	}
	var held *db.ClaimHeldError
	if _, err := s.ClaimTask(asB, open2.ID, exclusive); !errors.As(err, &held) {
		t.Fatalf("exclusive claim on another's shared claim: %v", err)
	}
	if r, err := s.ClaimTask(asA, open2.ID, exclusive); err != nil || r.Created || !r.Task.AgentRun.Exclusive {
		t.Fatalf("holder upgrades to exclusive: %+v %v", r.Task.AgentRun, err)
	}

	// Claims with no session hold for callers with none.
	solo := agentTask(t, s, p.ID, "no session")
	if _, err := s.ClaimTask(bare, solo.ID, exclusive); err != nil {
		t.Fatal(err)
	}
	if r, err := s.ClaimTask(bare, solo.ID, exclusive); err != nil || r.Created {
		t.Fatalf("no-session holder claims again: %v", err)
	}
	if _, err := s.ClaimTask(asA, solo.ID, shared); !errors.As(err, &held) {
		t.Fatalf("session claim on a no-session exclusive claim: %v", err)
	}
}

// caseClaimNextTakesOnlyReadyWork: task_claim_next's claim refuses a task that is
// no longer ready (claimed, run by Stage, blocked) with ErrNotReady and
// takes a ready one.
func caseClaimNextTakesOnlyReadyWork(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	a := session("session-next")
	agent := asAgent(ctx, &a)
	p := mustProject(t, s, ctx, "proj-next")
	next := db.ClaimOptions{Exclusive: true, Next: true}

	stageSolo := mustTask(t, s, ctx, p.ID, "run by stage", nil)
	if _, err := s.ClaimTask(agent, stageSolo.ID, next); !errors.Is(err, db.ErrNotReady) {
		t.Fatalf("next on a task run by Stage: %v", err)
	}
	ready := agentTask(t, s, p.ID, "ready")
	r, err := s.ClaimTask(agent, ready.ID, next)
	if err != nil || !r.Created || !r.Task.AgentRun.Exclusive {
		t.Fatalf("next on ready work: %v", err)
	}
	if _, err := s.ClaimTask(agent, ready.ID, next); !errors.Is(err, db.ErrNotReady) {
		t.Fatalf("next on its own claim: %v", err)
	}
}

// caseClaimNextRace: concurrent next claims on one ready task: exactly one
// claims it, the rest get ErrNotReady.
func caseClaimNextRace(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-next-race")
	task := agentTask(t, s, p.ID, "contended")
	const n = 6
	errs := race(n, func(i int) error {
		ref := session("racer-" + string(rune('a'+i)))
		_, err := s.ClaimTask(asAgent(ctx, &ref), task.ID, db.ClaimOptions{Exclusive: true, Next: true})
		return err
	})
	won := 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case errors.Is(err, db.ErrNotReady):
		default:
			t.Fatalf("racer: %v", err)
		}
	}
	if won != 1 {
		t.Fatalf("%d racers claimed the task", won)
	}
}
