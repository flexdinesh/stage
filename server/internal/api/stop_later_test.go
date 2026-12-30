package api_test

import (
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/engine"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/jobs"
	"github.com/flexdinesh/stage/server/internal/t3"
)

// sendStops runs the stop jobs due after later, with the local machine online.
func sendStops(t *testing.T, store *db.Store, eng *engine.Engine, later time.Duration) {
	t.Helper()
	r := jobs.NewRunner(store, slog.New(slog.DiscardHandler), eng.Coordinator.Handlers()...)
	r.Now = func() time.Time { return time.Now().Add(later) }
	r.Machines = func() []int64 { return []int64{db.LocalMachine} }
	r.RunDue(t.Context())
}

// In personal mode a stop its machine cannot take is kept (202 pending) and
// sent once it is back. The session then takes messages again, and a later
// stop of the same run is kept too.
func TestStopKeptWhileOutOfReach(t *testing.T) {
	var hook *stopHook
	e := newEnvWrapped(t, func(a *t3.Adapter) execution.Adapter {
		hook = &stopHook{Adapter: a}
		return hook
	})
	p := e.project("/w/later")
	a := e.task(p.ID, "running", map[string]any{"start": true})
	path := fmt.Sprintf("/api/tasks/%d/", a.ID)
	message := map[string]any{"text": "go on"}
	var refused struct{ Error, Code string }
	var out struct {
		State string
		Stop  *struct{ State string }
	}
	for round := range 2 {
		hook.answer(fmt.Errorf("worker away: %w", execution.ErrUnavailable))
		for range 2 { // a repeat changes nothing
			out.Stop = nil
			e.must("POST", path+"stop", nil, 202, &out)
			if out.State != "running" || out.Stop == nil || out.Stop.State != db.StopPending {
				t.Fatalf("round %d: kept stop %+v", round, out)
			}
		}
		if code := e.do("POST", path+"messages", message, &refused); code != 409 || refused.Code != "run_stopping" {
			t.Fatalf("round %d: message during a waiting stop: %d %+v", round, code, refused)
		}
		hook.answer(nil)
		sendStops(t, e.store, e.engine, time.Duration(round+1)*time.Minute)
		if len(e.fake.Interrupted) != round+1 {
			t.Fatalf("round %d: %d interrupts", round, len(e.fake.Interrupted))
		}
		if code := e.do("POST", path+"messages", message, &refused); code >= 300 {
			t.Fatalf("round %d: message after the stop: %d %+v", round, code, refused)
		}
		if got := e.getTask(a.ID); got.State != "running" {
			t.Fatalf("round %d: after the message the task is %s", round, got.State)
		}
	}
}
