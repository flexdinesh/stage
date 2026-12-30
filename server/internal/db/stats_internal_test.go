package db

import (
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Runs at once each count in full; the clock counts the time they share
// once. Only the part of a run inside the range counts.
func TestStatsRunTime(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return from.Add(time.Duration(h) * time.Hour) }
	span := func(model string, start, end int) store.StatsSpan {
		e := at(end)
		return store.StatsSpan{Run: StatsRun{ProjectID: 1, Model: model}, Start: at(start), End: &e}
	}
	still := store.StatsSpan{Run: StatsRun{ProjectID: 1, Model: "a"}, Start: at(9)}
	w := statsWork{}
	clock := w.run([]store.StatsSpan{span("a", -5, 2), span("b", 1, 3), span("a", 5, 8), span("b", 6, 7), still}, from, at(10))
	got := map[string]int64{}
	for _, r := range w.list() {
		got[r.Model] = r.RunSeconds / 3600
	}
	if clock != 7*3600 || got["a"] != 6 || got["b"] != 3 {
		t.Fatalf("clock %dh, a %dh, b %dh; want 7, 6 and 3", clock/3600, got["a"], got["b"])
	}
}

func TestPullRequestRepo(t *testing.T) {
	for raw, want := range map[string]string{
		"https://github.com/o/r/pull/9":                       "o/r",
		"https://gitlab.com/g/sub/r/-/merge_requests/3/diffs": "g/sub/r",
		"https://bitbucket.org/o/r/pull-requests/4":           "o/r",
		"https://review.example/c/app/+/12":                   "review.example/c/app/+",
	} {
		if got := pullRequestRepo(raw); got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
}
