package db

import (
	"cmp"
	"context"
	"math"
	"slices"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Machine load history (ADR 0038): stored by the minute, read in steps.

type (
	LoadSum    = store.LoadSum
	LoadMinute = store.LoadMinute
	LoadBucket = store.LoadBucket
)

const (
	// LoadKeep is how long a machine's load is stored.
	LoadKeep = 7 * 24 * time.Hour
	// MaxLoadBuckets is the most steps one read of it answers.
	MaxLoadBuckets = 500
)

// AddMachineLoad stores minutes, each added to what its minute already holds.
func (s *Store) AddMachineLoad(ctx context.Context, minutes []LoadMinute) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		for _, m := range minutes {
			if err := tx.MachineLoad().Add(ctx, m); err != nil {
				return err
			}
		}
		return nil
	})
}

// PruneMachineLoad deletes load older than LoadKeep at now.
func (s *Store) PruneMachineLoad(ctx context.Context, now time.Time) error {
	return s.e.Write(ctx, func(tx store.Tx) error { return tx.MachineLoad().Prune(ctx, now.Add(-LoadKeep)) })
}

// LoadQuery asks for a machine's load in steps from From until Now.
type LoadQuery struct {
	Machine   int64
	From, Now time.Time
	Step      time.Duration
	// Pending holds minutes not stored yet.
	Pending []LoadMinute
}

// MachineLoadHistory is every step from q.From until q.Now, oldest first,
// empty ones included, with the runs ctx's viewer sees.
func (s *Store) MachineLoadHistory(ctx context.Context, q LoadQuery) ([]LoadBucket, error) {
	from, now := q.From.UTC().Truncate(time.Minute), q.Now.UTC()
	switch {
	case q.Step < time.Minute || q.Step%time.Minute != 0:
		return nil, Invalid("step must be whole minutes, at least 1")
	case !from.Before(now):
		return nil, Invalid("from must be in the past")
	case now.Sub(from) > MaxLoadBuckets*q.Step:
		return nil, Invalid("from and step ask for more than %d steps", MaxLoadBuckets)
	}
	return read(ctx, s, func(tx store.Tx) ([]LoadBucket, error) {
		f, err := statsFilter(ctx, tx, StatsQuery{From: from, To: now}, now)
		if err != nil {
			return nil, err
		}
		spans, err := tx.Stats().Spans(ctx, f)
		if err != nil {
			return nil, err
		}
		minutes, err := tx.MachineLoad().List(ctx, q.Machine, from, now)
		if err != nil {
			return nil, err
		}
		type sums struct{ cpu, memory LoadSum }
		steps := make([]sums, int((now.Sub(from)+q.Step-1)/q.Step))
		for _, m := range append(minutes, q.Pending...) {
			if m.Machine != q.Machine || m.At.Before(from) || !m.At.Before(now) {
				continue
			}
			to := &steps[m.At.Sub(from)/q.Step]
			to.cpu.Merge(m.CPU)
			to.memory.Merge(m.Memory)
		}
		runs := mostRuns(spans, q.Machine, from, q.Step, len(steps))
		out := make([]LoadBucket, len(steps))
		for i, sum := range steps {
			b := LoadBucket{At: from.Add(time.Duration(i) * q.Step), Runs: runs[i]}
			b.CPUPercent, b.CPUPeak = loadPercents(sum.cpu)
			b.MemoryPercent, b.MemoryPeak = loadPercents(sum.memory)
			out[i] = b
		}
		return out, nil
	})
}

// loadPercents is s's average and peak to one decimal; nil without readings.
func loadPercents(s LoadSum) (average, peak *float64) {
	if s.Count == 0 {
		return nil, nil
	}
	a, p := math.Round(10*s.Sum/float64(s.Count))/10, math.Round(10*s.Peak)/10
	return &a, &p
}

// mostRuns is the most of machine's spans open at once in each of n steps.
func mostRuns(spans []store.StatsSpan, machine int64, from time.Time, step time.Duration, n int) []int {
	type change struct {
		at time.Time
		by int
	}
	var changes []change
	for _, sp := range spans {
		if sp.Run.MachineID == nil || *sp.Run.MachineID != machine {
			continue
		}
		changes = append(changes, change{sp.Start, 1})
		if sp.End != nil {
			changes = append(changes, change{*sp.End, -1})
		}
	}
	// One ending as another starts is not two at once.
	slices.SortFunc(changes, func(a, b change) int { return cmp.Or(a.at.Compare(b.at), cmp.Compare(a.by, b.by)) })
	out := make([]int, n)
	open, i := 0, 0
	for b := range out {
		start := from.Add(time.Duration(b) * step)
		for ; i < len(changes) && !changes[i].at.After(start); i++ {
			open += changes[i].by
		}
		most := open
		for ; i < len(changes) && changes[i].at.Before(start.Add(step)); i++ {
			open += changes[i].by
			most = max(most, open)
		}
		out[b] = most
	}
	return out
}
