package storetest

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
)

// Queue (ADR 0004, docs/storage.md "Queue"). Times are the callers', so every
// case runs on a fixed clock.

func init() {
	register("JobsEnqueueRollback", caseJobsEnqueueRollback)
	register("JobsUniqueKey", caseJobsUniqueKey)
	register("JobsClaimOrder", caseJobsClaimOrder)
	register("ConcurrentJobClaims", caseConcurrentJobClaims)
	register("JobsLease", caseJobsLease)
	register("JobsEnd", caseJobsEnd)
	register("JobsMachine", caseJobsMachine)
}

var jobsNow = time.Date(2026, 12, 28, 9, 0, 0, 123456000, time.UTC)

const jobKind = "test.kind"

func enqueue(t *testing.T, s *db.Store, ctx context.Context, j db.NewJob) (int64, bool) {
	t.Helper()
	if j.Kind == "" {
		j.Kind = jobKind
	}
	if j.Args == nil {
		j.Args = json.RawMessage(`{"entry": 1}`)
	}
	if j.RunAt.IsZero() {
		j.RunAt = jobsNow
	}
	id, inserted, err := s.EnqueueJob(ctx, jobsNow, j)
	if err != nil {
		t.Fatal(err)
	}
	return id, inserted
}

func claim(t *testing.T, s *db.Store, ctx context.Context, now time.Time, n int) []db.Job {
	t.Helper()
	jobs, err := s.ClaimJobs(ctx, now, []string{jobKind}, nil, n, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return jobs
}

func wantDue(t *testing.T, s *db.Store, ctx context.Context, want *time.Time) {
	t.Helper()
	due, err := s.NextJobDue(ctx, []string{jobKind}, nil)
	if err != nil || (due == nil) != (want == nil) || due != nil && !due.Equal(*want) {
		t.Fatalf("next due %v (%v), want %v", due, err, want)
	}
}

// caseJobsEnqueueRollback: a job exists only once its Write commits.
func caseJobsEnqueueRollback(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	failed := errors.New("the change failed")
	unit := func(result error) error {
		return s.WriteUnit(ctx, func(tx *db.Store) error {
			enqueue(t, tx, ctx, db.NewJob{})
			return result
		})
	}
	if err := unit(failed); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if got := claim(t, s, ctx, jobsNow, 5); len(got) != 0 {
		t.Fatalf("claimed a rolled back job: %+v", got)
	}
	wantDue(t, s, ctx, nil)
	if err := unit(nil); err != nil {
		t.Fatal(err)
	}
	if got := claim(t, s, ctx, jobsNow, 5); len(got) != 1 {
		t.Fatalf("committed job not claimed: %+v", got)
	}
}

// caseJobsUniqueKey: one live job per kind and key, waiting or running; the
// key frees up when the job ends. No key never dedupes.
func caseJobsUniqueKey(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	keyed := db.NewJob{UniqueKey: "1/2"}
	first, inserted := enqueue(t, s, ctx, keyed)
	if !inserted {
		t.Fatal("first job not inserted")
	}
	if again, inserted := enqueue(t, s, ctx, keyed); inserted || again != first {
		t.Fatalf("waiting duplicate: %d %v, want %d", again, inserted, first)
	}
	if _, inserted := enqueue(t, s, ctx, db.NewJob{Kind: "other.kind", UniqueKey: "1/2"}); !inserted {
		t.Fatal("another kind shares the key")
	}
	job := claim(t, s, ctx, jobsNow, 1)[0]
	if again, inserted := enqueue(t, s, ctx, keyed); inserted || again != first {
		t.Fatalf("running duplicate: %d %v, want %d", again, inserted, first)
	}
	if err := s.CompleteJob(ctx, jobsNow, job); err != nil {
		t.Fatal(err)
	}
	second, inserted := enqueue(t, s, ctx, keyed)
	if !inserted || second == first {
		t.Fatalf("after completion: %d %v", second, inserted)
	}
	if err := s.FailJob(ctx, jobsNow, claim(t, s, ctx, jobsNow, 1)[0], "no", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if _, inserted := enqueue(t, s, ctx, keyed); !inserted {
		t.Fatal("key still held after a discard")
	}
	if _, inserted := enqueue(t, s, ctx, db.NewJob{}); !inserted {
		t.Fatal("a job without a key deduped")
	}
	if _, inserted := enqueue(t, s, ctx, db.NewJob{}); !inserted {
		t.Fatal("a job without a key deduped")
	}
}

// caseJobsClaimOrder: only due jobs of the asked kinds, oldest run_at first,
// ties by id, at most n; the fields survive the round trip.
func caseJobsClaimOrder(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	expires := jobsNow.Add(time.Hour)
	late, _ := enqueue(t, s, ctx, db.NewJob{RunAt: jobsNow.Add(time.Second)})
	tieA, _ := enqueue(t, s, ctx, db.NewJob{ExpiresAt: &expires, MaxAttempts: 7})
	tieB, _ := enqueue(t, s, ctx, db.NewJob{})
	oldest, _ := enqueue(t, s, ctx, db.NewJob{RunAt: jobsNow.Add(-time.Hour)})
	enqueue(t, s, ctx, db.NewJob{Kind: "other.kind", RunAt: jobsNow.Add(-2 * time.Hour)})

	first := jobsNow.Add(-time.Hour)
	wantDue(t, s, ctx, &first)
	got := claim(t, s, ctx, jobsNow, 2)
	if len(got) != 2 || got[0].ID != oldest || got[1].ID != tieA {
		t.Fatalf("first claim %+v, want %d then %d", got, oldest, tieA)
	}
	var args struct{ Entry int64 }
	if j := got[1]; j.Kind != jobKind || j.Attempt != 1 || j.MaxAttempts != 7 || !j.RunAt.Equal(jobsNow) || !j.CreatedAt.Equal(jobsNow) ||
		j.ExpiresAt == nil || !j.ExpiresAt.Equal(expires) || j.LastError != nil || json.Unmarshal(j.Args, &args) != nil || args.Entry != 1 {
		t.Fatalf("claimed job %+v args %s", j, j.Args)
	}
	if got := claim(t, s, ctx, jobsNow, 5); len(got) != 1 || got[0].ID != tieB {
		t.Fatalf("second claim %+v, want %d only", got, tieB)
	}
	due := jobsNow.Add(time.Second)
	wantDue(t, s, ctx, &due)
	if got := claim(t, s, ctx, due, 5); len(got) != 1 || got[0].ID != late {
		t.Fatalf("at run_at %+v, want %d", got, late)
	}
}

// caseConcurrentJobClaims: racing claims take every job once.
func caseConcurrentJobClaims(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	const total = 20
	for range total {
		enqueue(t, s, ctx, db.NewJob{})
	}
	taken := make([][]db.Job, racers)
	for _, err := range race(racers, func(i int) error {
		for range total {
			jobs, err := s.ClaimJobs(ctx, jobsNow, []string{jobKind}, nil, 3, time.Minute)
			if err != nil {
				return err
			}
			if len(jobs) > 3 {
				return errors.New("claimed more than asked")
			}
			taken[i] = append(taken[i], jobs...)
		}
		return nil
	}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	var ids []int64
	for _, j := range slices.Concat(taken...) {
		ids = append(ids, j.ID)
	}
	slices.Sort(ids)
	if len(ids) != total || len(slices.Compact(ids)) != total {
		t.Fatalf("claimed %d jobs %v, want each of %d once", len(ids), ids, total)
	}
}

// caseJobsLease: a job whose worker died is claimed again once its lease
// ends, as a new attempt; the old worker's results no longer count.
func caseJobsLease(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	enqueue(t, s, ctx, db.NewJob{})
	stale := claim(t, s, ctx, jobsNow, 1)[0]
	expiry := jobsNow.Add(time.Minute)
	wantDue(t, s, ctx, &expiry)
	if got := claim(t, s, ctx, expiry.Add(-time.Microsecond), 1); len(got) != 0 {
		t.Fatalf("claimed a held job: %+v", got)
	}
	got := claim(t, s, ctx, expiry, 1)
	if len(got) != 1 || got[0].ID != stale.ID || got[0].Attempt != 2 {
		t.Fatalf("rescue %+v, want job %d attempt 2", got, stale.ID)
	}
	for name, end := range map[string]func() error{
		"complete": func() error { return s.CompleteJob(ctx, expiry, stale) },
		"retry":    func() error { return s.FailJob(ctx, expiry, stale, "late", expiry) },
		"discard":  func() error { return s.FailJob(ctx, expiry, stale, "late", time.Time{}) },
		"release":  func() error { return s.ReleaseJob(ctx, stale, expiry) },
	} {
		if err := end(); !errors.Is(err, db.ErrJobLost) {
			t.Errorf("stale %s: %v, want ErrJobLost", name, err)
		}
	}
	// A lost completion takes the handler's own writes back with it.
	err := s.WriteUnit(ctx, func(tx *db.Store) error {
		enqueue(t, tx, ctx, db.NewJob{UniqueKey: "follow-up"})
		return tx.CompleteJob(ctx, expiry, stale)
	})
	if !errors.Is(err, db.ErrJobLost) {
		t.Fatal(err)
	}
	if got := claim(t, s, ctx, expiry, 1); len(got) != 0 {
		t.Fatalf("a stale worker's follow-up survived: %+v", got)
	}
	if err := s.CompleteJob(ctx, expiry, got[0]); err != nil {
		t.Fatalf("current attempt: %v", err)
	}
}

// caseJobsEnd: retry, release, discard, completion and prune.
func caseJobsEnd(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	enqueue(t, s, ctx, db.NewJob{})
	retry := jobsNow.Add(10 * time.Second)
	if err := s.FailJob(ctx, jobsNow, claim(t, s, ctx, jobsNow, 1)[0], "busy", retry); err != nil {
		t.Fatal(err)
	}
	if got := claim(t, s, ctx, retry.Add(-time.Second), 1); len(got) != 0 {
		t.Fatalf("retried early: %+v", got)
	}
	second := claim(t, s, ctx, retry, 1)[0]
	if second.Attempt != 2 || second.LastError == nil || *second.LastError != "busy" {
		t.Fatalf("retry %+v", second)
	}
	// A release does not spend the attempt.
	if err := s.ReleaseJob(ctx, second, retry); err != nil {
		t.Fatal(err)
	}
	third := claim(t, s, ctx, retry, 1)[0]
	if third.Attempt != 2 {
		t.Fatalf("after release: attempt %d, want 2", third.Attempt)
	}
	if err := s.FailJob(ctx, retry, third, "gone", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := s.CompleteJob(ctx, retry, third); !errors.Is(err, db.ErrJobLost) {
		t.Fatalf("completed a discarded job: %v", err)
	}
	wantDue(t, s, ctx, nil)

	enqueue(t, s, ctx, db.NewJob{})
	if err := s.CompleteJob(ctx, retry.Add(time.Hour), claim(t, s, ctx, retry, 1)[0]); err != nil {
		t.Fatal(err)
	}
	enqueue(t, s, ctx, db.NewJob{}) // live jobs are never pruned
	for _, step := range []struct {
		before time.Time
		want   int
	}{{retry, 0}, {retry.Add(time.Second), 1}, {retry.Add(48 * time.Hour), 1}, {retry.Add(48 * time.Hour), 0}} {
		if n, err := s.PruneJobs(ctx, step.before); err != nil || n != step.want {
			t.Fatalf("prune before %s: %d %v, want %d", step.before, n, err, step.want)
		}
	}
	if got := claim(t, s, ctx, retry, 5); len(got) != 1 {
		t.Fatalf("live job pruned: %+v", got)
	}
}

// caseJobsMachine: a machine job is due and claimed only for a caller that
// names its machine; other jobs are for anyone.
func caseJobsMachine(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	kinds := []string{jobKind}
	local := db.LocalMachine
	waiting, _ := enqueue(t, s, ctx, db.NewJob{RunAt: jobsNow.Add(-time.Minute), MachineID: &local})
	wantDue(t, s, ctx, nil)
	if got := claim(t, s, ctx, jobsNow, 5); len(got) != 0 {
		t.Fatalf("claimed for no machine: %+v", got)
	}
	for _, machines := range [][]int64{{}, {local + 1}} {
		if due, err := s.NextJobDue(ctx, kinds, machines); err != nil || due != nil {
			t.Fatalf("due for %v: %v, %v", machines, due, err)
		}
	}
	anyone, _ := enqueue(t, s, ctx, db.NewJob{})
	online := []int64{local + 1, local}
	first := jobsNow.Add(-time.Minute)
	if due, err := s.NextJobDue(ctx, kinds, online); err != nil || due == nil || !due.Equal(first) {
		t.Fatalf("due while online: %v, %v", due, err)
	}
	got, err := s.ClaimJobs(ctx, jobsNow, kinds, online, 5, time.Minute)
	if err != nil || len(got) != 2 || got[0].ID != waiting || got[0].Attempt != 1 || got[1].ID != anyone {
		t.Fatalf("claim while online %+v, %v", got, err)
	}
}
