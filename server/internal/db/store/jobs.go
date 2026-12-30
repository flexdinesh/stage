package store

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

// ErrJobLost: the job is not running under this attempt. Its lease expired
// and it was claimed again, or it already ended; the worker drops its result.
var ErrJobLost = errors.New("job is no longer held by this attempt")

// Job is one claimed background job.
type Job struct {
	ID   int64
	Kind string
	Args json.RawMessage
	// Attempt is 1 on the first run; each claim increments it.
	Attempt int
	// MaxAttempts is the job's own limit (0: its handler's).
	MaxAttempts int
	RunAt       time.Time
	// ExpiresAt is when the job stops being worth running (nil: never).
	ExpiresAt *time.Time
	CreatedAt time.Time
	LastError *string
}

// NewJob is a job to enqueue.
type NewJob struct {
	Kind string
	// Args holds ids only: no titles, endpoints or keys.
	Args        json.RawMessage
	RunAt       time.Time
	ExpiresAt   *time.Time
	MaxAttempts int
	// UniqueKey allows one live (available or running) job per kind and
	// key ("": any number).
	UniqueKey string
	// MachineID makes it a machine job (ADR 0041): claimed only by a caller
	// that names the machine, which it does while the machine is online.
	MachineID *int64
}

// Jobs is the Queue (ADR 0004): one-shot jobs over the jobs table. Times come
// from the caller, never the engine's clock.
type Jobs interface {
	// Enqueue adds j in the caller's Write; claims see it once that commits.
	// A UniqueKey matching a live job returns that job and inserted false.
	Enqueue(ctx context.Context, now time.Time, j NewJob) (id int64, inserted bool, err error)
	// Claim marks up to n due jobs of kinds running until now+lease and
	// increments their attempt. Due: available with run_at <= now, or
	// running with an expired lease. Oldest run_at first, ties by id.
	// Concurrent claims never share a job. A machine job counts only when
	// machines has its machine.
	Claim(ctx context.Context, now time.Time, kinds []string, machines []int64, n int, lease time.Duration) ([]Job, error)
	// NextDue is when the next job Claim would take becomes due (nil: none
	// is live).
	NextDue(ctx context.Context, kinds []string, machines []int64) (*time.Time, error)
	// Complete, Fail and Release end attempt's run of a job, or return
	// ErrJobLost. Complete marks it done.
	Complete(ctx context.Context, now time.Time, id int64, attempt int) error
	// Fail records cause and makes the job available again at retryAt; a
	// zero retryAt discards it.
	Fail(ctx context.Context, now time.Time, id int64, attempt int, cause string, retryAt time.Time) error
	// Release puts the job back until runAt without spending the attempt.
	Release(ctx context.Context, id int64, attempt int, runAt time.Time) error
	// Prune deletes jobs that ended before the given time.
	Prune(ctx context.Context, before time.Time) (int, error)
}

// SortJobs orders claimed jobs as Claim promises: engines return updated rows
// in any order.
func SortJobs(jobs []Job) {
	slices.SortFunc(jobs, func(a, b Job) int { return cmp.Or(a.RunAt.Compare(b.RunAt), cmp.Compare(a.ID, b.ID)) })
}
