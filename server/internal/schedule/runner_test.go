package schedule_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/schedule"
	"github.com/flexdinesh/stage/server/internal/workevent"
)

var testDB dbtest.DB

type launch struct {
	ID     int64
	Detail string
}

// fakeLauncher records launches and moves the task to launching.
type fakeLauncher struct {
	store *db.Store
	mu    sync.Mutex
	got   []launch
}

func (f *fakeLauncher) LaunchScheduled(ctx context.Context, id int64, detail string) (db.Task, error) {
	f.mu.Lock()
	f.got = append(f.got, launch{id, detail})
	f.mu.Unlock()
	if _, err := f.store.TransitionTask(ctx, db.Transition{
		TaskID: id, From: []db.TaskState{db.StateBacklog}, To: db.StateLaunching, Detail: detail, BeginAttempt: true,
	}); err != nil {
		return db.Task{}, err
	}
	return f.store.GetTask(ctx, id)
}

// scheduleFixture is a project on the T3 connection with a five-minute
// schedule.
func scheduleFixture(t *testing.T) (*db.Store, db.Project, db.Schedule) {
	t.Helper()
	store := db.NewStore(testDB.Reset(t))
	ctx := t.Context()
	p, err := store.InsertProject(ctx, db.Project{Title: "p", Bindings: []db.ProjectBinding{{ConnectionID: 1, ExternalProjectID: "p", Workspace: "/w/p"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.RefreshWorkspaces(ctx, dbtest.T3Connection, []execution.WorkspaceInfo{{ID: "p", WorkspaceRoot: "/w/p"}}); err != nil {
		t.Fatal(err)
	}
	sc, err := store.CreateSchedule(ctx, db.NewSchedule{ConnectionID: dbtest.T3Connection,
		ProjectID: p.ID, Title: "every5", Prompt: "p",
		Cron: "*/5 * * * *", Tz: "UTC",
	})
	if err != nil {
		t.Fatal(err)
	}
	return store, p, sc
}

// recordRuns is a Recorder that reports each fire to fn.
func recordRuns(fn func(workevent.ScheduleRun)) workevent.Recorder {
	return func(_ context.Context, _ *db.Store, notices ...workevent.Notice) (func(), error) {
		for _, n := range notices {
			fn(*n.Schedule)
		}
		return nil, nil
	}
}

func (f *fakeLauncher) launches() []launch {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.got)
}

func TestReconcileLaunchesSpawnedTask(t *testing.T) {
	store, p, sc := scheduleFixture(t)
	ctx := t.Context()
	backlog, err := store.CreateTask(ctx, db.NewTask{ConnectionID: dbtest.T3Connection, ProjectID: p.ID, Title: "parked", Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	now := sc.NextRunAt.Add(10 * time.Second)
	l := &fakeLauncher{store: store}
	r := schedule.NewRunner(store, l, nil)
	r.Now = func() time.Time { return now }
	var runs []string // each recorded fire's notice
	r.Recorder = recordRuns(func(f workevent.ScheduleRun) { runs = append(runs, fmt.Sprintf("%d:%s", f.ScheduleID, f.Outcome)) })
	if err := r.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if want := []string{fmt.Sprintf("%d:%s", sc.ID, db.RunStarted)}; !slices.Equal(runs, want) {
		t.Fatalf("runs = %v, want %v", runs, want)
	}
	got, err := store.GetSchedule(ctx, sc.ID)
	if err != nil || got.LastTaskID == nil {
		t.Fatalf("schedule did not spawn: %+v, %v", got, err)
	}
	// The fire spawns and the same pass launches it, on time; a plain
	// backlog task is not the scheduler's.
	if want := []launch{{*got.LastTaskID, "scheduled start"}}; !slices.Equal(l.launches(), want) {
		t.Fatalf("launches = %+v, want %+v", l.launches(), want)
	}
	if b, err := store.GetTask(ctx, backlog.ID); err != nil || b.State != db.StateBacklog || b.LaunchAttempt != 0 {
		t.Fatalf("backlog task = %+v, %v", b, err)
	}
	// A second pass launches nothing new (launched, next fire in the future).
	if err := r.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if len(l.launches()) != 1 || len(runs) != 1 {
		t.Fatalf("second pass launched %+v, runs %v", l.launches(), runs)
	}
}

func TestReconcileLaunchesTaskSpawnedBeforeACrash(t *testing.T) {
	store, _, sc := scheduleFixture(t)
	ctx := t.Context()
	fire := *sc.NextRunAt
	// The fire committed its task and run, then the server stopped before
	// launching it.
	res, err := store.FireSchedule(ctx, sc.ID, fire.Add(10*time.Second), schedule.Grace)
	if err != nil || res.Outcome != db.RunStarted || res.TaskID == nil {
		t.Fatalf("fire = %+v, %v", res, err)
	}
	spawned := *res.TaskID
	// Run now spawns a task its caller starts: the scheduler leaves it.
	manual, err := store.RunScheduleNow(ctx, sc.ID)
	if err != nil {
		t.Fatal(err)
	}
	now := fire.Add(12*time.Minute + 10*time.Second)
	l := &fakeLauncher{store: store}
	r := schedule.NewRunner(store, l, nil)
	r.Now = func() time.Time { return now }
	var outcomes []string
	r.Recorder = recordRuns(func(f workevent.ScheduleRun) { outcomes = append(outcomes, f.Outcome) })
	if err := r.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	// Fires missed while down are recorded missed; the spawned task still
	// launches, noting how late.
	if !slices.Equal(outcomes, []string{db.RunMissed}) {
		t.Fatalf("outcomes = %v, want missed", outcomes)
	}
	if want := []launch{{spawned, "scheduled start, late by 12m"}}; !slices.Equal(l.launches(), want) {
		t.Fatalf("launches = %+v, want %+v", l.launches(), want)
	}
	task, err := store.GetTask(ctx, spawned)
	if err != nil || task.State != db.StateLaunching || task.LaunchAttempt != 1 {
		t.Fatalf("spawned task = %+v, %v", task, err)
	}
	if m, err := store.GetTask(ctx, manual.ID); err != nil || m.State != db.StateBacklog || m.LaunchAttempt != 0 {
		t.Fatalf("run now task = %+v, %v", m, err)
	}
}

// refusingLauncher refuses every launch as an unavailable destination.
type refusingLauncher struct {
	store *db.Store
	calls int
}

func (f *refusingLauncher) LaunchScheduled(ctx context.Context, id int64, _ string) (db.Task, error) {
	f.calls++
	task, err := f.store.GetTask(ctx, id)
	if err != nil {
		return db.Task{}, err
	}
	refused := db.DestinationUnavailable()
	return db.Task{}, &db.LaunchBlocked{Code: "destination_unavailable", Reason: refused.Error(), Task: task, Err: refused}
}

func TestReconcileHoldsSpawnedTaskItCannotLaunch(t *testing.T) {
	store, _, sc := scheduleFixture(t)
	ctx := t.Context()
	now := sc.NextRunAt.Add(10 * time.Second)
	l := &refusingLauncher{store: store}
	r := schedule.NewRunner(store, l, nil)
	r.Now = func() time.Time { return now }
	if err := r.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetSchedule(ctx, sc.ID)
	if err != nil || got.LastTaskID == nil || l.calls != 1 {
		t.Fatalf("schedule %+v, %v, %d launches", got, err, l.calls)
	}
	task, err := store.GetTask(ctx, *got.LastTaskID)
	if err != nil || task.State != db.StateBacklog || task.LastError == nil {
		t.Fatalf("held task = %+v, %v", task, err)
	}
	// Held: no retry, and the next fire skips while it is pending.
	now = got.NextRunAt.Add(10 * time.Second)
	if err := r.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if l.calls != 1 {
		t.Fatalf("held task relaunched: %d launches", l.calls)
	}
	runs, err := store.ScheduleRuns(ctx, sc.ID, 1)
	if err != nil || len(runs) != 1 || runs[0].Outcome != db.RunSkipped {
		t.Fatalf("next fire = %+v, %v", runs, err)
	}
}

func TestUnresolvedScheduleSkipsUntilReselected(t *testing.T) {
	store := db.NewStore(testDB.Reset(t))
	ctx := context.Background()
	p, err := store.InsertProject(ctx, db.Project{Title: "Offline plan"})
	if err != nil {
		t.Fatal(err)
	}
	sc, err := store.CreateSchedule(ctx, db.NewSchedule{ConnectionID: dbtest.T3Connection, ProjectID: p.ID, Title: "Review", Prompt: "Review", Cron: "*/5 * * * *", Tz: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	now := sc.NextRunAt.Add(time.Second)
	launcher := &fakeLauncher{store: store}
	runner := schedule.NewRunner(store, launcher, nil)
	runner.Now = func() time.Time { return now }
	var outcomes []string
	runner.Recorder = recordRuns(func(f workevent.ScheduleRun) { outcomes = append(outcomes, f.Outcome) })
	if err = runner.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(outcomes, []string{db.RunSkipped}) {
		t.Fatalf("outcomes = %v, want skipped", outcomes)
	}
	got, err := store.GetSchedule(ctx, sc.ID)
	if err != nil || got.LastTaskID != nil || got.NextRunAt == nil {
		t.Fatalf("unresolved fire = %+v, %v", got, err)
	}
	runs, err := store.ScheduleRuns(ctx, sc.ID, 1)
	if err != nil || len(runs) != 1 || runs[0].Outcome != db.RunSkipped || !strings.Contains(runs[0].Detail, "Choose a connection and workspace") {
		t.Fatalf("unresolved run = %+v, %v", runs, err)
	}
	if _, err = store.RefreshWorkspaces(ctx, dbtest.T3Connection, []execution.WorkspaceInfo{{ID: "repaired", WorkspaceRoot: "/repaired"}}); err != nil {
		t.Fatal(err)
	}
	selector := db.WorkspaceID(dbtest.T3Connection, "repaired", "/repaired")
	if _, err = store.UpdateSchedule(ctx, sc.ID, db.SchedulePatch{WorkspaceID: db.Optional[string]{Set: true, V: selector}}); err != nil {
		t.Fatal(err)
	}
	now = got.NextRunAt.Add(time.Second)
	if err = runner.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := store.GetSchedule(ctx, sc.ID)
	if err != nil || after.LastTaskID == nil {
		t.Fatalf("reselected fire = %+v, %v", after, err)
	}
	task, err := store.GetTask(ctx, *after.LastTaskID)
	if err != nil || task.WorkspaceID != selector || task.LaunchAttempt != 1 {
		t.Fatalf("reselected task = %+v, %v", task, err)
	}
}

func TestRunnersPerConnectionFireOnlyTheirMachinesSchedules(t *testing.T) {
	pool := testDB.Reset(t)
	store := db.NewStore(pool)
	ctx := context.Background()
	// The laptop (machine 2) has its own active T3 beside the local one.
	if _, err := pool.ExecContext(ctx, `INSERT INTO machines(id,label) VALUES(2,'Laptop')`); err != nil {
		t.Fatal(err)
	}
	var laptop int64
	if err := pool.QueryRowContext(ctx, `INSERT INTO harness_connections(machine_id,harness) VALUES(2,'t3') RETURNING id`).Scan(&laptop); err != nil {
		t.Fatal(err)
	}
	local := store.ActiveID(db.LocalMachine, "t3")
	if store.ActiveID(2, "t3") != laptop || store.ActiveID(db.LocalMachine, "t3") != local {
		t.Fatal("one active T3 per machine")
	}
	p, err := store.InsertProject(ctx, db.Project{Title: "p", Bindings: []db.ProjectBinding{
		{ConnectionID: local, ExternalProjectID: "p", Workspace: "/w/p"},
		{ConnectionID: laptop, ExternalProjectID: "p", Workspace: "/w/p"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	schedules := map[int64]db.Schedule{}
	for _, id := range []int64{local, laptop} {
		if _, err := store.RefreshWorkspaces(ctx, id, []execution.WorkspaceInfo{{ID: "p", WorkspaceRoot: "/w/p"}}); err != nil {
			t.Fatal(err)
		}
		sc, err := store.CreateSchedule(ctx, db.NewSchedule{
			ProjectID: p.ID, ConnectionID: id, Title: "nightly", Prompt: "p",
			Cron: "*/5 * * * *", Tz: "UTC",
		})
		if err != nil {
			t.Fatal(err)
		}
		schedules[id] = sc
	}
	now := schedules[local].NextRunAt.Add(10 * time.Second)
	launcher := &fakeLauncher{store: store}
	runner := func(id int64) *schedule.Runner {
		r := schedule.NewRunner(store, launcher, nil)
		r.ConnectionID = id
		r.Now = func() time.Time { return now }
		return r
	}
	launchedOn := func() []int64 {
		launcher.mu.Lock()
		defer launcher.mu.Unlock()
		var out []int64
		for _, l := range launcher.got {
			task, err := store.GetTask(ctx, l.ID)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, task.Connection())
		}
		return out
	}
	// The laptop's runner fires and launches only the laptop's schedule.
	if err := runner(laptop).Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if got := launchedOn(); !slices.Equal(got, []int64{laptop}) {
		t.Fatalf("laptop runner launched on %v", got)
	}
	if sc, _ := store.GetSchedule(ctx, schedules[local].ID); sc.LastTaskID != nil {
		t.Fatal("laptop runner fired the local schedule")
	}
	if err := runner(local).Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if got := launchedOn(); !slices.Equal(got, []int64{laptop, local}) {
		t.Fatalf("launched on %v", got)
	}
}

func TestScheduleWithMissingChosenWorkspaceSkipsOccurrence(t *testing.T) {
	store := db.NewStore(testDB.Reset(t))
	ctx := t.Context()
	project, err := store.InsertProject(ctx, db.Project{Title: "Project", Bindings: []db.ProjectBinding{
		{ConnectionID: dbtest.T3Connection, ExternalProjectID: "primary", Workspace: "/primary"},
		{ConnectionID: dbtest.T3Connection, ExternalProjectID: "chosen", Workspace: "/chosen"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(project.Bindings, func(b db.ProjectBinding) bool { return b.ExternalProjectID == "chosen" })
	if i < 0 {
		t.Fatalf("chosen workspace missing: %+v", project.Bindings)
	}
	id := project.Bindings[i].ID
	sc, err := store.CreateSchedule(ctx, db.NewSchedule{
		ProjectID: project.ID, ConnectionID: dbtest.T3Connection, BindingID: &id,
		Title: "Review", Prompt: "p", Cron: "*/5 * * * *", Tz: "UTC",
	})
	if err != nil || sc.NextRunAt == nil {
		t.Fatalf("schedule %+v, %v", sc, err)
	}
	if _, err := store.RefreshWorkspaces(ctx, dbtest.T3Connection, []execution.WorkspaceInfo{{ID: "primary", WorkspaceRoot: "/primary"}}); err != nil {
		t.Fatal(err)
	}
	launcher := &fakeLauncher{store: store}
	runner := schedule.NewRunner(store, launcher, nil)
	runner.Now = func() time.Time { return sc.NextRunAt.Add(time.Second) }
	if err := runner.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetSchedule(ctx, sc.ID)
	if err != nil || got.LastTaskID != nil {
		t.Fatalf("schedule after reconciliation %+v, %v", got, err)
	}
	runs, err := store.ScheduleRuns(ctx, sc.ID, 1)
	if err != nil || len(runs) != 1 || runs[0].Outcome != db.RunSkipped || !strings.Contains(runs[0].Detail, "selected workspace is unavailable") {
		t.Fatalf("unavailable run = %+v, %v", runs, err)
	}
}

// A schedule run by agent needs no connection: the agent runner fires it,
// spawns a ready task run by agent and launches nothing; the next fires skip
// while that task waits for an agent, is claimed or needs input, and spawn
// again once it is reported (ADR 0024).
func TestAgentRunnerSpawnsTaskForAnAgent(t *testing.T) {
	store := db.NewStore(testDB.Reset(t))
	ctx := t.Context()
	p, err := store.InsertProject(ctx, db.Project{Title: "p"})
	if err != nil {
		t.Fatal(err)
	}
	sc, err := store.CreateSchedule(ctx, db.NewSchedule{ProjectID: p.ID, Title: "triage", Prompt: "p",
		Cron: "*/5 * * * *", Tz: "UTC", RunBy: db.RunByAgent})
	if err != nil || sc.NextRunAt == nil || sc.ConnectionID != nil || sc.RunBy != db.RunByAgent {
		t.Fatalf("agent schedule = %+v, %v", sc, err)
	}
	now := sc.NextRunAt.Add(10 * time.Second)
	l := &fakeLauncher{store: store}
	// Stage runners, even for every connection, leave it alone.
	stage := schedule.NewRunner(store, l, nil)
	stage.Now = func() time.Time { return now }
	if err := stage.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.GetSchedule(ctx, sc.ID); got.LastTaskID != nil {
		t.Fatal("a Stage runner fired a schedule run by agent")
	}
	agent := schedule.NewRunner(store, nil, nil)
	agent.RunBy = db.RunByAgent
	agent.Now = func() time.Time { return now }
	var runs []string
	agent.Recorder = recordRuns(func(f workevent.ScheduleRun) {
		id := int64(0)
		if f.TaskID != nil {
			id = *f.TaskID
		}
		runs = append(runs, fmt.Sprintf("%s:%d", f.Outcome, id))
	})
	fire := func() {
		t.Helper()
		if err := agent.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
		next, err := store.GetSchedule(ctx, sc.ID)
		if err != nil || next.NextRunAt == nil {
			t.Fatalf("schedule = %+v, %v", next, err)
		}
		now = next.NextRunAt.Add(10 * time.Second)
	}
	fire()
	got, err := store.GetSchedule(ctx, sc.ID)
	if err != nil || got.LastTaskID == nil {
		t.Fatalf("agent runner did not spawn: %+v, %v", got, err)
	}
	spawned := *got.LastTaskID
	if want := []string{fmt.Sprintf("%s:%d", db.RunReady, spawned)}; !slices.Equal(runs, want) {
		t.Fatalf("runs = %v, want %v", runs, want)
	}
	task, err := store.GetTask(ctx, spawned)
	if err != nil || task.State != db.StateBacklog || task.RunBy != db.RunByAgent || task.ConnectionID != nil ||
		task.LaunchAttempt != 0 || task.TreeID != nil || task.ScheduleID == nil || *task.ScheduleID != sc.ID {
		t.Fatalf("spawned task = %+v, %v", task, err)
	}
	if len(l.launches()) != 0 {
		t.Fatalf("launched %+v", l.launches())
	}

	skipped := func(detail string) {
		t.Helper()
		fire()
		rs, err := store.ScheduleRuns(ctx, sc.ID, 1)
		if err != nil || len(rs) != 1 || rs[0].Outcome != db.RunSkipped || rs[0].Detail != fmt.Sprintf("#%d still %s", spawned, detail) {
			t.Fatalf("run = %+v, %v; want skipped %q", rs, err, detail)
		}
	}
	skipped("waiting for an agent")
	if _, err := store.ClaimTask(ctx, spawned, db.ClaimOptions{Exclusive: true}); err != nil {
		t.Fatal(err)
	}
	skipped("running")
	if _, err := store.ReportTask(ctx, spawned, db.ReportInput{State: db.StateDone, Summary: "triaged", RequestID: "r1"}); err != nil {
		t.Fatal(err)
	}
	fire()
	rs, err := store.ScheduleRuns(ctx, sc.ID, 1)
	if err != nil || len(rs) != 1 || rs[0].Outcome != db.RunReady || rs[0].TaskID == nil || *rs[0].TaskID == spawned {
		t.Fatalf("run after report = %+v, %v", rs, err)
	}
	if len(l.launches()) != 0 {
		t.Fatalf("launched %+v", l.launches())
	}
}
