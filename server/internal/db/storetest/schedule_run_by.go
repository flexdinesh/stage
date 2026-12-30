package storetest

import (
	"fmt"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
)

func init() {
	register("ScheduleRunByAgent", caseScheduleRunByAgent)
	register("ScheduleRunByAgentOverlap", caseScheduleRunByAgentOverlap)
}

// caseScheduleRunByAgent: a schedule run by agent saves unpaused without a
// harness and its fires and Run now spawn a backlog task run by agent with
// no destination (fire outcome ready, nothing to launch); switching it to
// Stage without a harness needs a pause (ADR 0024).
func caseScheduleRunByAgent(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-agent-schedule")
	if _, err := s.CreateSchedule(ctx, db.NewSchedule{ProjectID: p.ID, Title: "x", Cron: "0 2 * * *", Tz: "UTC", RunBy: "robot"}); err == nil {
		t.Fatal("invalid runBy saved")
	}
	sc, err := s.CreateSchedule(ctx, db.NewSchedule{ProjectID: p.ID, Title: "triage", Cron: "*/5 * * * *", Tz: "UTC", RunBy: db.RunByAgent})
	if err != nil || sc.RunBy != db.RunByAgent || sc.ConnectionID != nil || sc.Paused || sc.NextRunAt == nil {
		t.Fatalf("agent schedule = %+v, %v", sc, err)
	}
	if got, err := s.GetSchedule(ctx, sc.ID); err != nil || got.RunBy != db.RunByAgent {
		t.Fatalf("read back = %+v, %v", got, err)
	}
	stage := mustSchedule(t, s, ctx, p.ID, "0 3 * * *")
	if stage.RunBy != db.RunByStage {
		t.Fatalf("default run by = %q", stage.RunBy)
	}

	res := mustFire(t, s, ctx, sc.ID, sc.NextRunAt.Add(time.Second))
	if res.Outcome != db.RunReady || res.TaskID == nil {
		t.Fatalf("fire = %+v", res)
	}
	task, err := s.GetTask(ctx, *res.TaskID)
	if err != nil || task.State != db.StateBacklog || task.RunBy != db.RunByAgent || task.ConnectionID != nil || task.TreeID != nil {
		t.Fatalf("spawned = %+v, %v", task, err)
	}
	if run := lastRun(t, s, ctx, sc.ID); run.Outcome != db.RunReady || run.TaskID == nil || *run.TaskID != task.ID {
		t.Fatalf("run = %+v", run)
	}
	pending, err := s.PendingLaunches(ctx, 0)
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending launches = %+v, %v", pending, err)
	}
	later := time.Now().Add(48 * time.Hour)
	if due, err := s.DueSchedules(ctx, later, 0, db.RunByStage); err != nil || len(due) != 1 || due[0] != stage.ID {
		t.Fatalf("due stage = %v, %v", due, err)
	}
	if due, err := s.DueSchedules(ctx, later, 0, db.RunByAgent); err != nil || len(due) != 1 || due[0] != sc.ID {
		t.Fatalf("due agent = %v, %v", due, err)
	}

	manual, err := s.RunScheduleNow(ctx, sc.ID)
	if err != nil || manual.RunBy != db.RunByAgent || manual.State != db.StateBacklog || manual.ConnectionID != nil {
		t.Fatalf("run now = %+v, %v", manual, err)
	}
	if run := lastRun(t, s, ctx, sc.ID); run.Outcome != db.RunManual {
		t.Fatalf("run now outcome = %+v", run)
	}

	toStage := db.SchedulePatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByStage}}
	if _, err := s.UpdateSchedule(ctx, sc.ID, toStage); conflictCode(err) != "destination_required" {
		t.Fatalf("to stage unpaused without harness: %v", err)
	}
	toStage.Paused = db.Optional[bool]{Set: true, V: true}
	got, err := s.UpdateSchedule(ctx, sc.ID, toStage)
	if err != nil || got.RunBy != db.RunByStage || !got.Paused {
		t.Fatalf("to stage paused = %+v, %v", got, err)
	}
	// A Stage draft becomes live run by agent, still without a harness.
	got, err = s.UpdateSchedule(ctx, sc.ID, db.SchedulePatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByAgent}, Paused: db.Optional[bool]{Set: true, V: false}})
	if err != nil || got.RunBy != db.RunByAgent || got.Paused {
		t.Fatalf("to agent = %+v, %v", got, err)
	}
	if _, err := s.UpdateSchedule(ctx, sc.ID, db.SchedulePatch{RunBy: db.Optional[db.RunBy]{Set: true, V: "robot"}}); err == nil {
		t.Fatal("invalid runBy patched")
	}
	// Stage schedules spawn tasks run by Stage.
	stageRes := mustFire(t, s, ctx, stage.ID, stage.NextRunAt.Add(time.Second))
	if stageRes.Outcome != db.RunStarted || stageRes.TaskID == nil {
		t.Fatalf("stage fire = %+v", stageRes)
	}
	if st, err := s.GetTask(ctx, *stageRes.TaskID); err != nil || st.RunBy != db.RunByStage {
		t.Fatalf("stage spawned = %+v, %v", st, err)
	}
}

// caseScheduleRunByAgentOverlap: a spawned task run by agent keeps the next
// fire from spawning while it waits for an agent, is claimed or needs
// input; archived or reported, it no longer does.
func caseScheduleRunByAgentOverlap(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-agent-overlap")
	sc, err := s.CreateSchedule(ctx, db.NewSchedule{ProjectID: p.ID, Title: "triage", Cron: "*/5 * * * *", Tz: "UTC", RunBy: db.RunByAgent})
	if err != nil {
		t.Fatal(err)
	}
	now := sc.NextRunAt.Add(time.Second)
	fire := func() db.FireResult {
		t.Helper()
		res := mustFire(t, s, ctx, sc.ID, now)
		now = now.Add(5 * time.Minute)
		return res
	}
	res := fire()
	if res.Outcome != db.RunReady || res.TaskID == nil {
		t.Fatalf("first fire = %+v", res)
	}
	id := *res.TaskID
	skip := func(detail string) {
		t.Helper()
		if got := fire(); got.Outcome != db.RunSkipped {
			t.Fatalf("fire = %+v, want skipped (%s)", got, detail)
		}
		if run := lastRun(t, s, ctx, sc.ID); run.Detail != fmt.Sprintf("#%d still %s", id, detail) {
			t.Fatalf("detail = %q, want %q", run.Detail, detail)
		}
	}
	skip("waiting for an agent")
	if _, err := s.ClaimTask(ctx, id, db.ClaimOptions{Exclusive: true}); err != nil {
		t.Fatal(err)
	}
	skip("running")
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: id, From: []db.TaskState{db.StateRunning}, To: db.StateNeedsInput}); err != nil {
		t.Fatal(err)
	}
	skip("needs input")
	if _, _, err := s.ReleaseTask(ctx, id); err != nil {
		t.Fatal(err)
	}
	skip("waiting for an agent")
	if _, err := s.ArchiveTask(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if got := fire(); got.Outcome != db.RunReady || got.TaskID == nil || *got.TaskID == id {
		t.Fatalf("fire after archive = %+v", got)
	}
}
