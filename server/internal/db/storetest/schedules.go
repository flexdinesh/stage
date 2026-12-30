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
	register("ScheduleNotesValidatedBeforeSaving", caseScheduleNotesValidatedBeforeSaving)
	register("WhitespaceScheduleNotesDoNotBlockRuns", caseWhitespaceScheduleNotesDoNotBlockRuns)
	register("FireSchedule", caseFireSchedule)
	register("SchedulePauseAndDelete", caseSchedulePauseAndDelete)
	register("TaskScheduleFilter", caseTaskScheduleFilter)
	register("SchedulePendingLaunches", caseSchedulePendingLaunches)
}

func mustSchedule(t *testing.T, s *db.Store, ctx context.Context, projectID int64, cron string) db.Schedule {
	t.Helper()
	sc, err := s.CreateSchedule(ctx, db.NewSchedule{ConnectionID: dbtest.T3Connection,
		ProjectID: projectID, Title: "nightly", Prompt: "p",
		Cron: cron, Tz: "UTC",
	})
	if err != nil {
		t.Fatal(err)
	}
	if sc.NextRunAt == nil {
		t.Fatal("new schedule has no nextRunAt")
	}
	return sc
}

func caseScheduleNotesValidatedBeforeSaving(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "notes")
	for _, notes := range []string{strings.Repeat("界", 5462), string([]byte{0xff})} {
		_, err := s.CreateSchedule(ctx, db.NewSchedule{ConnectionID: dbtest.T3Connection, ProjectID: p.ID, Title: "invalid", Prompt: "p", Cron: "*/5 * * * *", Tz: "UTC", Notes: notes})
		var invalid *db.InvalidError
		if !errors.As(err, &invalid) {
			t.Fatalf("create invalid template: %v", err)
		}
	}
	sc := mustSchedule(t, s, ctx, p.ID, "*/5 * * * *")
	_, err := s.UpdateSchedule(ctx, sc.ID, db.SchedulePatch{Notes: db.Optional[string]{Set: true, V: strings.Repeat("x", 16385)}})
	var invalid *db.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("update invalid template: %v", err)
	}
	got, err := s.GetSchedule(ctx, sc.ID)
	if err != nil || got.Notes != "" {
		t.Fatalf("failed update changed template: %+v %v", got, err)
	}
}

func caseWhitespaceScheduleNotesDoNotBlockRuns(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "notes")
	sc := mustSchedule(t, s, ctx, p.ID, "*/5 * * * *")
	if _, err := s.UpdateSchedule(ctx, sc.ID, db.SchedulePatch{Notes: db.Optional[string]{Set: true, V: " \n\t "}}); err != nil {
		t.Fatal(err)
	}
	manual, err := s.RunScheduleNow(ctx, sc.ID)
	if err != nil {
		t.Fatal(err)
	}
	auto := mustFire(t, s, ctx, sc.ID, *sc.NextRunAt)
	if auto.TaskID == nil || auto.Outcome != db.RunStarted {
		t.Fatalf("automatic run: %+v", auto)
	}
	for _, id := range []int64{manual.ID, *auto.TaskID} {
		page, err := s.ReadJournal(ctx, db.JournalOwner{TaskID: &id}, db.JournalQuery{})
		if err != nil || len(page.Entries) != 0 {
			t.Fatalf("whitespace template produced notes: %+v %v", page, err)
		}
	}
	got, err := s.GetSchedule(ctx, sc.ID)
	if err != nil || got.NextRunAt == nil || !got.NextRunAt.After(*sc.NextRunAt) {
		t.Fatalf("automatic run did not advance: %+v %v", got, err)
	}
}

func mustFire(t *testing.T, s *db.Store, ctx context.Context, id int64, now time.Time) db.FireResult {
	t.Helper()
	res, err := s.FireSchedule(ctx, id, now, 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func lastRun(t *testing.T, s *db.Store, ctx context.Context, id int64) db.ScheduleRun {
	t.Helper()
	runs, err := s.ScheduleRuns(ctx, id, 1)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs %v %v", runs, err)
	}
	return runs[0]
}

func caseFireSchedule(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj")
	sc := mustSchedule(t, s, ctx, p.ID, "*/5 * * * *")
	fire := *sc.NextRunAt

	// Not due yet: nothing happens.
	if res := mustFire(t, s, ctx, sc.ID, fire.Add(-time.Second)); res.Outcome != "" {
		t.Fatalf("early fire = %+v", res)
	}

	// Due within grace: spawns a backlog task the scheduler launches.
	now := fire.Add(30 * time.Second)
	res := mustFire(t, s, ctx, sc.ID, now)
	if res.Outcome != db.RunStarted || res.TaskID == nil {
		t.Fatalf("fire = %+v", res)
	}
	task, err := s.GetTask(ctx, *res.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if task.State != db.StateBacklog || task.LaunchAttempt != 0 ||
		task.ScheduleID == nil || *task.ScheduleID != sc.ID || task.ScheduleTitle == nil || *task.ScheduleTitle != "nightly" ||
		task.Title != "nightly" {
		t.Fatalf("spawned = %+v", task)
	}
	got, _ := s.GetSchedule(ctx, sc.ID)
	if got.NextRunAt == nil || !got.NextRunAt.After(now) || got.LastRunAt == nil || !got.LastRunAt.Equal(fire) ||
		got.LastTaskID == nil || *got.LastTaskID != task.ID || got.LastTaskState == nil || *got.LastTaskState != db.StateBacklog {
		t.Fatalf("after fire = %+v", got)
	}
	if r := lastRun(t, s, ctx, sc.ID); r.Outcome != db.RunStarted || r.TaskID == nil || r.Task == nil || r.Task.ID != task.ID {
		t.Fatalf("run = %+v", r)
	}

	// A pending (spawned, not launched) previous run skips the next fire.
	fire = *got.NextRunAt
	if res := mustFire(t, s, ctx, sc.ID, fire.Add(time.Second)); res.Outcome != db.RunSkipped {
		t.Fatalf("pending fire = %+v", res)
	}
	if r := lastRun(t, s, ctx, sc.ID); r.Detail != "#1 still pending" || r.TaskID != nil {
		t.Fatalf("skip run = %+v", r)
	}

	// Active previous run skips.
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: task.ID, To: db.StateNeedsInput}); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetSchedule(ctx, sc.ID)
	fire = *got.NextRunAt
	mustFire(t, s, ctx, sc.ID, fire.Add(time.Second))
	if r := lastRun(t, s, ctx, sc.ID); r.Outcome != db.RunSkipped || r.Detail != "#1 still needs input" {
		t.Fatalf("active skip = %+v", r)
	}

	// A done run allows the next scheduled run before acceptance.
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: task.ID, To: db.StateDone}); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetSchedule(ctx, sc.ID)
	fire = *got.NextRunAt
	if res := mustFire(t, s, ctx, sc.ID, fire.Add(time.Second)); res.Outcome != db.RunStarted {
		t.Fatalf("after done = %+v", res)
	}

	// Server down for an hour: one missed row, nothing spawned, next is in the future.
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: 2, To: db.StateDone}); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetSchedule(ctx, sc.ID)
	fire = *got.NextRunAt
	now = fire.Add(time.Hour)
	if res := mustFire(t, s, ctx, sc.ID, now); res.Outcome != db.RunMissed || res.TaskID != nil {
		t.Fatalf("missed = %+v", res)
	}
	if r := lastRun(t, s, ctx, sc.ID); r.Detail != "missed 13 fires" || !r.FireAt.Equal(fire) {
		t.Fatalf("missed run = %+v", r)
	}
	got, _ = s.GetSchedule(ctx, sc.ID)
	if !got.NextRunAt.After(now) || got.NextRunAt.Sub(now) > 5*time.Minute {
		t.Fatalf("next after miss = %v (now %v)", got.NextRunAt, now)
	}
	tasks, _ := s.ListTasks(ctx, db.TaskFilter{})
	if len(tasks) != 2 {
		t.Fatalf("tasks = %d, want 2", len(tasks))
	}
}

func caseSchedulePauseAndDelete(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj")
	sc := mustSchedule(t, s, ctx, p.ID, "0 2 * * *")

	got, err := s.UpdateSchedule(ctx, sc.ID, db.SchedulePatch{Paused: db.Optional[bool]{Set: true, V: true}})
	if err != nil || !got.Paused || got.NextRunAt != nil {
		t.Fatalf("paused = %+v %v", got, err)
	}
	due, _ := s.ListSchedules(ctx, db.ScheduleFilter{DueBefore: new(time.Now().Add(48 * time.Hour))})
	if len(due) != 0 {
		t.Fatalf("paused schedule listed as due: %+v", due)
	}
	got, err = s.UpdateSchedule(ctx, sc.ID, db.SchedulePatch{Paused: db.Optional[bool]{Set: true, V: false}})
	if err != nil || got.Paused || got.NextRunAt == nil || !got.NextRunAt.After(time.Now()) {
		t.Fatalf("resumed = %+v %v", got, err)
	}
	if _, err := s.UpdateSchedule(ctx, sc.ID, db.SchedulePatch{Tz: db.Optional[string]{Set: true, V: "Nope/Zone"}}); err == nil {
		t.Fatal("bad tz accepted")
	}

	task, err := s.RunScheduleNow(ctx, sc.ID)
	if err != nil || task.ScheduleID == nil || task.State != db.StateBacklog {
		t.Fatalf("run now = %+v %v", task, err)
	}
	if r := lastRun(t, s, ctx, sc.ID); r.Outcome != db.RunManual {
		t.Fatalf("manual run = %+v", r)
	}
	if err := s.DeleteSchedule(ctx, sc.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetSchedule(ctx, sc.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("get deleted = %v", err)
	}
	task, err = s.GetTask(ctx, task.ID)
	if err != nil || task.ScheduleID != nil || task.ScheduleTitle != nil {
		t.Fatalf("task after delete = %+v %v", task, err)
	}
}

// caseTaskScheduleFilter: TaskFilter.ScheduleID lists only the tasks that
// schedule spawned, composing with the other filters.
func caseTaskScheduleFilter(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj")
	a := mustSchedule(t, s, ctx, p.ID, "0 2 * * *")
	b := mustSchedule(t, s, ctx, p.ID, "0 3 * * *")
	mustTask(t, s, ctx, p.ID, "manual", nil)
	runA, err := s.RunScheduleNow(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RunScheduleNow(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	ids := func(f db.TaskFilter) []int64 {
		t.Helper()
		ts, err := s.ListTasks(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		out := []int64{}
		for _, task := range ts {
			out = append(out, task.ID)
		}
		return out
	}
	if got := ids(db.TaskFilter{ScheduleID: &a.ID}); !slices.Equal(got, []int64{runA.ID}) {
		t.Fatalf("schedule a = %v, want [%d]", got, runA.ID)
	}
	if got := ids(db.TaskFilter{ScheduleID: &a.ID, ProjectID: &p.ID, Finished: "all"}); !slices.Equal(got, []int64{runA.ID}) {
		t.Fatalf("schedule a in project = %v", got)
	}
	if got := ids(db.TaskFilter{ScheduleID: &a.ID, Q: "no such text"}); len(got) != 0 {
		t.Fatalf("schedule a with q = %v", got)
	}
	unknown := int64(9999)
	if got := ids(db.TaskFilter{ScheduleID: &unknown}); len(got) != 0 {
		t.Fatalf("unknown schedule = %v", got)
	}
	if got := ids(db.TaskFilter{}); len(got) != 3 {
		t.Fatalf("unfiltered = %v", got)
	}
}

// caseSchedulePendingLaunches: a task a cron fire spawned is pending until
// launched or held; run now spawns are their caller's to start.
func caseSchedulePendingLaunches(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj")
	sc := mustSchedule(t, s, ctx, p.ID, "*/5 * * * *")
	fire := *sc.NextRunAt
	if _, err := s.RunScheduleNow(ctx, sc.ID); err != nil {
		t.Fatal(err)
	}
	mustTask(t, s, ctx, p.ID, "plain", nil)
	if due, err := s.PendingLaunches(ctx, 0); err != nil || len(due) != 0 {
		t.Fatalf("pending before a fire = %+v %v", due, err)
	}
	res := mustFire(t, s, ctx, sc.ID, fire.Add(time.Second))
	if res.TaskID == nil {
		t.Fatalf("fire = %+v", res)
	}
	pending := func(connection int64) []db.DueTask {
		t.Helper()
		due, err := s.PendingLaunches(ctx, connection)
		if err != nil {
			t.Fatal(err)
		}
		return due
	}
	if due := pending(0); len(due) != 1 || due[0].ID != *res.TaskID || !due[0].FireAt.Equal(fire) {
		t.Fatalf("pending = %+v, want task %d at %v", due, *res.TaskID, fire)
	}
	if due := pending(dbtest.T3Connection); len(due) != 1 {
		t.Fatalf("pending on its connection = %+v", due)
	}
	if due := pending(dbtest.T3Connection + 100); len(due) != 0 {
		t.Fatalf("pending on another connection = %+v", due)
	}
	// While it is pending the next fire skips.
	next := mustFire(t, s, ctx, sc.ID, fire.Add(5*time.Minute+time.Second))
	if next.Outcome != db.RunSkipped {
		t.Fatalf("fire while pending = %+v", next)
	}
	// Held: no longer pending, still blocks fires.
	spawned, err := s.GetTask(ctx, *res.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.HoldScheduled(ctx, &db.LaunchBlocked{Code: db.BlockConnectionUnavailable, Reason: "connection unavailable", Task: spawned}, fire); err != nil {
		t.Fatal(err)
	}
	if due := pending(0); len(due) != 0 {
		t.Fatalf("held task pending = %+v", due)
	}
	if held := mustFire(t, s, ctx, sc.ID, fire.Add(10*time.Minute+time.Second)); held.Outcome != db.RunSkipped {
		t.Fatalf("fire while held = %+v", held)
	}
	// A launch (manual Start of the held task) ends it.
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: *res.TaskID, From: []db.TaskState{db.StateBacklog}, To: db.StateLaunching, BeginAttempt: true}); err != nil {
		t.Fatal(err)
	}
	if due := pending(0); len(due) != 0 {
		t.Fatalf("launched task pending = %+v", due)
	}
}
