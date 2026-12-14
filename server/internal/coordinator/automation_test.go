package coordinator_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/release"
	"github.com/flexdinesh/stage/server/internal/schedule"
)

// Unattended starts run under their stored authorizer's access (#899):
// schedule fires, spawned launches and released dependents launch as the
// authorizer, and a lost destination pauses automation instead of
// launching.

// bobSchedule is a cron schedule Bob (who may start on the connection)
// creates, so Bob is its authorizer.
func (e *authEnv) bobSchedule(t *testing.T) db.Schedule {
	t.Helper()
	if _, err := e.store.RefreshWorkspaces(t.Context(), e.conn, []execution.WorkspaceInfo{{ID: authProject, Title: "Repo", WorkspaceRoot: authRoot}}); err != nil {
		t.Fatal(err)
	}
	sc, err := e.store.CreateSchedule(e.as(t.Context(), e.bob, false), db.NewSchedule{
		ProjectID: e.task.ProjectID, ConnectionID: e.conn, BindingID: e.task.BindingID,
		Title: "Nightly", Prompt: "Run nightly", Cron: "*/5 * * * *", Tz: "UTC", ExecutionConfig: e.task.ExecutionConfig,
	})
	if err != nil {
		t.Fatal(err)
	}
	if a := sc.Automation; a == nil || a.State != db.AutomationActive || a.AuthorizerID == nil || *a.AuthorizerID != e.bob {
		t.Fatalf("schedule automation %+v, want active by Bob", a)
	}
	if sc.NextRunAt == nil {
		t.Fatal("schedule has no next run")
	}
	return sc
}

// scheduleRunner is a Teams schedule runner at the given clock.
func (e *authEnv) scheduleRunner(at time.Time) *schedule.Runner {
	r := schedule.NewRunner(e.store, e.eng.Coordinator, nil)
	r.Teams, r.StartAccess = true, e.gate.access
	r.Now = func() time.Time { return at }
	return r
}

func (e *authEnv) getSchedule(t *testing.T, id int64) db.Schedule {
	t.Helper()
	sc, err := e.store.GetSchedule(e.as(context.Background(), e.bob, false), id)
	if err != nil {
		t.Fatal(err)
	}
	return sc
}

func (e *authEnv) getTask(t *testing.T, id int64) db.Task {
	t.Helper()
	task, err := e.store.GetTask(e.as(context.Background(), e.bob, false), id)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

// spawned is the schedule's only spawned task.
func (e *authEnv) spawned(t *testing.T, scheduleID int64) db.Task {
	t.Helper()
	tasks, err := e.store.ListTasks(context.Background(), db.TaskFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var out []db.Task
	for _, task := range tasks {
		if task.ScheduleID != nil && *task.ScheduleID == scheduleID {
			out = append(out, task)
		}
	}
	if len(out) != 1 {
		t.Fatalf("schedule spawned %d tasks, want 1", len(out))
	}
	return out[0]
}

// wantLaunchedBy: the task's current attempt was claimed unattended as
// account.
func (e *authEnv) wantLaunchedBy(t *testing.T, id, account int64) {
	t.Helper()
	task := e.getTask(t, id)
	if task.LaunchAttempt == 0 {
		t.Fatalf("task #%d not launched: %+v", id, task)
	}
	a, err := e.store.Attempt(context.Background(), id, task.LaunchAttempt)
	if err != nil {
		t.Fatal(err)
	}
	if a.Identity == nil || a.Identity.InitiatorUserID != account || a.Identity.Kind != db.InitiatorAutomation {
		t.Fatalf("attempt identity %+v, want automation as %d", a.Identity, account)
	}
}

func wantPaused(t *testing.T, label string, v *db.AutomationView, reason string) {
	t.Helper()
	if v == nil || v.State != db.AutomationPaused || v.Reason != reason {
		t.Fatalf("%s: automation %+v, want paused %s", label, v, reason)
	}
}

// Two runners racing one due fire spawn and launch once, as the
// schedule's authorizer.
func TestAutomationScheduleLaunchesOnceAsAuthorizer(t *testing.T) {
	e := newAuthEnv(t, authKind, true, true)
	sc := e.bobSchedule(t)
	at := sc.NextRunAt.Add(time.Second)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = e.scheduleRunner(at).Reconcile(context.Background())
		}()
	}
	wg.Wait()
	if n := e.fake.effectCount(); n != 1 {
		t.Fatalf("effects = %d, want 1", n)
	}
	task := e.spawned(t, sc.ID)
	e.wantLaunchedBy(t, task.ID, e.bob)
	if err := e.scheduleRunner(at).Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := e.fake.effectCount(); n != 1 {
		t.Fatalf("effects after rerun = %d, want 1", n)
	}
}

// The authorizer losing the destination before the fire records a skip
// and pauses the schedule: restoring access alone launches nothing.
func TestAutomationScheduleRevokedBeforeFire(t *testing.T) {
	e := newAuthEnv(t, authKind, true, true)
	sc := e.bobSchedule(t)
	e.gate.revoke()
	at := sc.NextRunAt.Add(time.Second)
	if err := e.scheduleRunner(at).Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := e.getSchedule(t, sc.ID)
	wantPaused(t, "after revoked fire", got.Automation, "access_lost")
	if got.NextRunAt != nil {
		t.Fatalf("paused schedule next run %v", got.NextRunAt)
	}
	runs, err := e.store.ScheduleRuns(context.Background(), sc.ID, 10)
	if err != nil || len(runs) != 1 || runs[0].Outcome != db.RunSkipped || runs[0].TaskID != nil {
		t.Fatalf("runs %+v, %v, want one skip without a task", runs, err)
	}
	e.gate.allow(e.conn)
	if err := e.scheduleRunner(at.Add(time.Hour)).Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := e.fake.effectCount(); n != 0 || e.fake.n("Launch") != 0 {
		t.Fatalf("effects = %d, launches = %d, want none", n, e.fake.n("Launch"))
	}
}

// Access lost between the spawn and the claim: no launch, the spawn is
// paused, and restoring access alone does not relaunch it.
func TestAutomationScheduleRevokedBeforeClaim(t *testing.T) {
	e := newAuthEnv(t, authKind, true, true)
	sc := e.bobSchedule(t)
	e.fake.onFeatures = func() { e.gate.revoke() }
	at := sc.NextRunAt.Add(time.Second)
	_ = e.scheduleRunner(at).Reconcile(context.Background())
	if n := e.fake.effectCount(); n != 0 || e.fake.n("Launch") != 0 {
		t.Fatalf("effects = %d, launches = %d, want none", n, e.fake.n("Launch"))
	}
	task := e.spawned(t, sc.ID)
	wantPaused(t, "spawn after revoked claim", e.getTask(t, task.ID).Automation, "access_lost")
	e.fake.onFeatures = nil
	e.gate.allow(e.conn)
	if err := e.scheduleRunner(at.Add(time.Minute)).Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := e.fake.effectCount(); n != 0 {
		t.Fatalf("effects after restore = %d, want 0", n)
	}
}

// Access lost after the claim but before dispatch: the adapter effect is
// refused, the spawn returns to backlog and restoring access does not
// launch it on its own (it is no longer an unlaunched spawn).
func TestAutomationScheduleRevokedBeforeDispatch(t *testing.T) {
	e := newAuthEnv(t, authKind, true, true)
	sc := e.bobSchedule(t)
	e.fake.beforeSave = func() { e.gate.revoke() }
	at := sc.NextRunAt.Add(time.Second)
	_ = e.scheduleRunner(at).Reconcile(context.Background())
	if n := e.fake.effectCount(); n != 0 {
		t.Fatalf("effects = %d, want 0", n)
	}
	task := e.spawned(t, sc.ID)
	if got := e.getTask(t, task.ID); got.State != db.StateBacklog {
		t.Fatalf("spawn state %s, want backlog", got.State)
	}
	e.fake.beforeSave = nil
	e.gate.allow(e.conn)
	launches := e.fake.n("Launch")
	_ = e.scheduleRunner(at.Add(time.Minute)).Reconcile(context.Background())
	if n := e.fake.effectCount(); n != 0 || e.fake.n("Launch") != launches {
		t.Fatalf("effects = %d, launches %d -> %d after restore, want none", n, launches, e.fake.n("Launch"))
	}
}

// A crash between the spawn and its launch: the next runner (a restart)
// launches the spawn once, as the authorizer.
func TestAutomationScheduleRestartLaunchesOnce(t *testing.T) {
	e := newAuthEnv(t, authKind, true, true)
	sc := e.bobSchedule(t)
	at := sc.NextRunAt.Add(time.Second)
	res, err := e.store.FireScheduleAuthorized(context.Background(), sc.ID, at, schedule.Grace, time.Time{}, e.gate.access)
	if err != nil || res.TaskID == nil {
		t.Fatalf("fire %+v, %v", res, err)
	}
	for i := range 2 {
		if err := e.scheduleRunner(at.Add(time.Duration(i+1) * time.Second)).Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.fake.effectCount(); n != 1 {
		t.Fatalf("effects = %d, want 1", n)
	}
	e.wantLaunchedBy(t, *res.TaskID, e.bob)
}

// A dependent Bob placed launches as Bob after another member accepts its
// prerequisite.
func TestAutomationReleaseLaunchesAsAuthorizer(t *testing.T) {
	e := newAuthEnv(t, authKind, true, true)
	bob := e.as(t.Context(), e.bob, false)
	create := func(title string) db.Task {
		task, err := e.store.CreateTask(bob, db.NewTask{ProjectID: e.task.ProjectID, ConnectionID: e.conn, BindingID: e.task.BindingID,
			Title: title, Prompt: "p", ExecutionConfig: e.task.ExecutionConfig})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	up, follow := create("upstream"), create("follow-up")
	if _, err := e.store.CreateTree(bob, db.NewTree{Title: "plan", Tasks: []db.TreeMember{{TaskID: up.ID}, {TaskID: follow.ID, Needs: []int64{up.ID}}}}); err != nil {
		t.Fatal(err)
	}
	owner := e.as(t.Context(), e.owner, false)
	p, err := e.store.CompletionPreview(owner, up.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.ChangeAcceptance(owner, up.ID, db.AcceptanceRequest{RequestID: fmt.Sprintf("accept-%d", up.ID), Revision: p.Revision, EvidenceVersion: p.EvidenceVersion}, false); err != nil {
		t.Fatal(err)
	}
	r := release.NewRunner(e.store, e.eng.Coordinator, nil)
	r.Teams = true
	for range 2 {
		if err := r.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.fake.effectCount(); n != 1 {
		t.Fatalf("effects = %d, want 1", n)
	}
	e.wantLaunchedBy(t, follow.ID, e.bob)
}

// A legacy dependent (no stored authorizer) waits for confirmation.
func TestAutomationReleaseLegacyWaits(t *testing.T) {
	e := newAuthEnv(t, authKind, true, true)
	ctx := context.Background()
	follow, err := e.store.CreateTask(ctx, db.NewTask{ProjectID: e.task.ProjectID, ConnectionID: e.conn, BindingID: e.task.BindingID,
		Title: "follow-up", Prompt: "p", ExecutionConfig: e.task.ExecutionConfig})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.CreateTree(ctx, db.NewTree{Title: "plan", Tasks: []db.TreeMember{{TaskID: e.task.ID}, {TaskID: follow.ID, Needs: []int64{e.task.ID}}}}); err != nil {
		t.Fatal(err)
	}
	p, err := e.store.CompletionPreview(ctx, e.task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.ChangeAcceptance(ctx, e.task.ID, db.AcceptanceRequest{RequestID: "accept-legacy", Revision: p.Revision, EvidenceVersion: p.EvidenceVersion}, false); err != nil {
		t.Fatal(err)
	}
	r := release.NewRunner(e.store, e.eng.Coordinator, nil)
	r.Teams = true
	if err := r.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.fake.effectCount(); n != 0 {
		t.Fatalf("effects = %d, want 0", n)
	}
	wantPaused(t, "legacy dependent", e.getTask(t, follow.ID).Automation, db.AutomationAuthorizationRequired)
}
