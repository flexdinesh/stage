package db

import (
	"context"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

type (
	Job    = store.Job
	NewJob = store.NewJob
)

// ErrJobLost is store.ErrJobLost.
var ErrJobLost = store.ErrJobLost

// EnqueueJob adds j to the Queue (store.Jobs). Call it on a scoped Store
// (WriteUnit), so the job commits with the change it follows.
func (s *Store) EnqueueJob(ctx context.Context, now time.Time, j NewJob) (id int64, inserted bool, err error) {
	err = s.e.Write(ctx, func(tx store.Tx) error {
		id, inserted, err = tx.Jobs().Enqueue(ctx, now, j)
		return err
	})
	return id, inserted, err
}

// ClaimJobs takes up to n due jobs of kinds for lease, machine jobs only for
// machines.
func (s *Store) ClaimJobs(ctx context.Context, now time.Time, kinds []string, machines []int64, n int, lease time.Duration) ([]Job, error) {
	return write(ctx, s, func(tx store.Tx) ([]Job, error) { return tx.Jobs().Claim(ctx, now, kinds, machines, n, lease) })
}

// NextJobDue is when the next job ClaimJobs would take becomes due (nil:
// none is live).
func (s *Store) NextJobDue(ctx context.Context, kinds []string, machines []int64) (*time.Time, error) {
	return read(ctx, s, func(tx store.Tx) (*time.Time, error) { return tx.Jobs().NextDue(ctx, kinds, machines) })
}

// CompleteJob ends j's run. Call it on a scoped Store to commit the
// handler's writes with it.
func (s *Store) CompleteJob(ctx context.Context, now time.Time, j Job) error {
	return s.e.Write(ctx, func(tx store.Tx) error { return tx.Jobs().Complete(ctx, now, j.ID, j.Attempt) })
}

// FailJob ends j's run with cause, to run again at retryAt (zero: never).
func (s *Store) FailJob(ctx context.Context, now time.Time, j Job, cause string, retryAt time.Time) error {
	return s.e.Write(ctx, func(tx store.Tx) error { return tx.Jobs().Fail(ctx, now, j.ID, j.Attempt, cause, retryAt) })
}

// ReleaseJob puts j back until runAt; the run does not count as an attempt.
func (s *Store) ReleaseJob(ctx context.Context, j Job, runAt time.Time) error {
	return s.e.Write(ctx, func(tx store.Tx) error { return tx.Jobs().Release(ctx, j.ID, j.Attempt, runAt) })
}

// PruneJobs deletes jobs that ended before the given time.
func (s *Store) PruneJobs(ctx context.Context, before time.Time) (int, error) {
	return write(ctx, s, func(tx store.Tx) (int, error) { return tx.Jobs().Prune(ctx, before) })
}
