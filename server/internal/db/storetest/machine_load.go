package storetest

import (
	"errors"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
)

// Machine load history (ADR 0038, docs/storage.md "Machine load").

func init() {
	register("MachineLoadHistory", caseMachineLoadHistory)
}

func caseMachineLoadHistory(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	now := time.Now().UTC()
	from := now.Truncate(time.Minute).Add(-58 * time.Minute) // two steps, even when the next minute starts
	sum := func(readings ...float64) (out db.LoadSum) {
		for _, r := range readings {
			out.Add(r)
		}
		return out
	}
	minute := func(machine int64, after time.Duration, cpu, memory db.LoadSum) db.LoadMinute {
		return db.LoadMinute{Machine: machine, At: from.Add(after), CPU: cpu, Memory: memory}
	}
	add := func(m ...db.LoadMinute) {
		t.Helper()
		if err := s.AddMachineLoad(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	add(minute(1, 0, sum(10, 20), sum(40)), minute(1, 29*time.Minute, sum(90), sum(50)), minute(1, -time.Minute, sum(99), sum(99)))
	add(minute(1, 0, sum(40), db.LoadSum{})) // the same minute, after a restart

	p := mustProject(t, s, ctx, "app")
	task := mustTask(t, s, ctx, p.ID, "runs", nil)
	ref := session("load")
	for _, tr := range []db.Transition{{TaskID: task.ID, To: db.StateLaunching, BeginAttempt: true}, {TaskID: task.ID, To: db.StateRunning, Session: &ref}} {
		if _, err := s.TransitionTask(ctx, tr); err != nil {
			t.Fatal(err)
		}
	}

	passClock(t, mustTask(t, s, ctx, p.ID, "last", nil).CreatedAt)
	q := db.LoadQuery{Machine: 1, From: from, Now: time.Now().UTC().Add(time.Millisecond), Step: 30 * time.Minute}
	history := func() []db.LoadBucket {
		t.Helper()
		got, err := s.MachineLoadHistory(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := history()
	if len(got) != 2 || !got[0].At.Equal(from) || !got[1].At.Equal(from.Add(30*time.Minute)) {
		t.Fatalf("steps %+v", got)
	}
	// The average is over readings, not over minutes.
	if a := got[0]; a.CPUPercent == nil || *a.CPUPercent != 40 || *a.CPUPeak != 90 || *a.MemoryPercent != 45 || *a.MemoryPeak != 50 || a.Runs != 0 {
		t.Fatalf("first step %+v", a)
	}
	if b := got[1]; b.CPUPercent != nil || b.CPUPeak != nil || b.MemoryPercent != nil || b.MemoryPeak != nil || b.Runs != 1 {
		t.Fatalf("a step without readings, with a run: %+v", b)
	}
	q.Pending = []db.LoadMinute{minute(1, 40*time.Minute, sum(12.34), sum(30)), minute(2, 40*time.Minute, sum(80), sum(80))}
	if b := history()[1]; b.CPUPercent == nil || *b.CPUPercent != 12.3 {
		t.Fatalf("minutes not stored yet: %+v", b)
	}

	for name, bad := range map[string]db.LoadQuery{
		"from now on":  {Machine: 1, From: now.Add(time.Hour), Now: now, Step: time.Minute},
		"part minutes": {Machine: 1, From: from, Now: now, Step: 90 * time.Second},
		"too many":     {Machine: 1, From: now.Add(-24 * time.Hour), Now: now, Step: time.Minute},
	} {
		var invalid *db.InvalidError
		if _, err := s.MachineLoadHistory(ctx, bad); !errors.As(err, &invalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}

	if err := s.PruneMachineLoad(ctx, from.Add(db.LoadKeep+time.Minute)); err != nil {
		t.Fatal(err)
	}
	q.Pending = nil
	if a := history()[0]; a.CPUPercent == nil || *a.CPUPercent != 90 {
		t.Fatalf("only what is a week old goes: %+v", a)
	}
}
