package store

import (
	"testing"
	"time"
)

// TestMarkClaimStale: an open claim with no note or report past the stale
// time reads stale; an ended claim, a zero stale time and a task waiting on
// the user's answer (needs input) never do (ADR 0025).
func TestMarkClaimStale(t *testing.T) {
	reported := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	after := 2 * time.Hour
	run := func(active bool) *AgentRun { return &AgentRun{Active: active, ReportedAt: reported} }
	for _, c := range []struct {
		name      string
		task      Task
		now       time.Time
		after     time.Duration
		stale     bool
		hasMarker bool
	}{
		{"fresh", Task{State: StateRunning, AgentRun: run(true)}, reported.Add(time.Hour), after, false, true},
		{"at the stale time", Task{State: StateRunning, AgentRun: run(true)}, reported.Add(after), after, true, true},
		{"quiet", Task{State: StateRunning, AgentRun: run(true)}, reported.Add(3 * time.Hour), after, true, true},
		{"waiting on the user's answer", Task{State: StateNeedsInput, AgentRun: run(true)}, reported.Add(3 * time.Hour), after, false, false},
		{"ended", Task{State: StateDone, AgentRun: run(false)}, reported.Add(3 * time.Hour), after, false, false},
		{"no stale time", Task{State: StateRunning, AgentRun: run(true)}, reported.Add(3 * time.Hour), 0, false, false},
		{"no claim", Task{State: StateRunning}, reported.Add(3 * time.Hour), after, false, false},
	} {
		c.task.MarkClaimStale(c.after, c.now)
		r := c.task.AgentRun
		if r == nil {
			if c.stale || c.hasMarker {
				t.Fatalf("%s: no agentRun", c.name)
			}
			continue
		}
		if r.Stale != c.stale || (r.StaleAt != nil) != c.hasMarker {
			t.Fatalf("%s: stale %v staleAt %v, want stale %v marker %v", c.name, r.Stale, r.StaleAt, c.stale, c.hasMarker)
		}
		if c.hasMarker && !r.StaleAt.Equal(reported.Add(after)) {
			t.Fatalf("%s: staleAt %v, want %v", c.name, r.StaleAt, reported.Add(after))
		}
	}
}
