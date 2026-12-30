package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
)

const kind = "test.job"

type rig struct {
	*testing.T
	store *db.Store
	clock time.Time
}

func newRig(t *testing.T) *rig {
	t.Helper()
	return &rig{T: t, store: db.NewStore(dbtest.Engine(t)), clock: time.Now().UTC().Truncate(time.Second)}
}

func (r *rig) runner(h Handler) *Runner {
	h.Kind = kind
	if h.Timeout == 0 {
		h.Timeout = time.Minute
	}
	h.Backoff = Backoff{Base: time.Second, Max: 4 * time.Second}
	run := NewRunner(r.store, slog.New(slog.NewTextHandler(io.Discard, nil)), h)
	run.Now = func() time.Time { return r.clock }
	return run
}

func (r *rig) enqueue(j db.NewJob) {
	r.Helper()
	j.Kind, j.Args = kind, json.RawMessage(`{}`)
	if j.RunAt.IsZero() {
		j.RunAt = r.clock
	}
	if _, _, err := r.store.EnqueueJob(r.Context(), r.clock, j); err != nil {
		r.Fatal(err)
	}
}

// live is when the queue's one live job is due next (nil: it ended).
func (r *rig) live() *time.Time {
	r.Helper()
	due, err := r.store.NextJobDue(r.Context(), []string{kind}, nil)
	if err != nil {
		r.Fatal(err)
	}
	return due
}

// A failing or panicking handler runs again after a growing, capped delay,
// up to its attempts.
func TestRetriesUntilAttemptsRunOut(t *testing.T) {
	r := newRig(t)
	runs := 0
	run := r.runner(Handler{MaxAttempts: 5, Run: func(context.Context, db.Job) (Done, error) {
		if runs++; runs == 2 {
			panic("bug")
		}
		return nil, errors.New("no")
	}})
	r.enqueue(db.NewJob{})
	for i, base := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 4 * time.Second} {
		run.RunDue(t.Context())
		due := r.live()
		if runs != i+1 || due == nil {
			t.Fatalf("round %d: %d runs, due %v", i, runs, due)
		}
		if d := due.Sub(r.clock); d < base*3/4 || d > base*5/4 {
			t.Fatalf("round %d: retry in %s, want about %s", i, d, base)
		}
		r.clock = *due
	}
	run.RunDue(t.Context())
	if runs != 5 || r.live() != nil {
		t.Fatalf("%d runs, still live %v; want 5 and discarded", runs, r.live())
	}
}

// A job that kills its worker every time stops at its limit too.
func TestCrashingJobStops(t *testing.T) {
	r := newRig(t)
	run := r.runner(Handler{MaxAttempts: 2, Run: func(context.Context, db.Job) (Done, error) {
		t.Error("ran past its limit")
		return nil, nil
	}})
	r.enqueue(db.NewJob{})
	for range 2 {
		if jobs, err := r.store.ClaimJobs(t.Context(), r.clock, []string{kind}, nil, 1, time.Minute); err != nil || len(jobs) != 1 {
			t.Fatalf("claim: %v %v", jobs, err)
		}
		r.clock = r.clock.Add(time.Minute)
	}
	run.RunDue(t.Context())
	if r.live() != nil {
		t.Fatal("still live")
	}
}

// A handler's writes commit with the completion or not at all, and a
// postponed run costs no attempt.
func TestDoneCommitsWithCompletion(t *testing.T) {
	r := newRig(t)
	broken := true
	var attempts []int
	run := r.runner(Handler{Run: func(_ context.Context, job db.Job) (Done, error) {
		attempts = append(attempts, job.Attempt)
		if len(attempts) == 1 {
			return nil, Postpone(time.Minute)
		}
		return func(ctx context.Context, tx *db.Store) error {
			if _, err := tx.InsertProject(ctx, db.Project{Title: "from the job"}); err != nil {
				return err
			}
			if broken {
				return errors.New("late failure")
			}
			return nil
		}, nil
	}})
	projects := func() int {
		t.Helper()
		ps, err := r.store.ListProjects(t.Context(), "all")
		if err != nil {
			t.Fatal(err)
		}
		return len(ps)
	}
	before := projects()
	r.enqueue(db.NewJob{})
	run.RunDue(t.Context())
	r.clock = r.clock.Add(time.Minute)
	run.RunDue(t.Context())
	if projects() != before || r.live() == nil {
		t.Fatal("a failed completion kept the handler's writes or ended the job")
	}
	broken = false
	r.clock = *r.live()
	run.RunDue(t.Context())
	if projects() != before+1 || r.live() != nil {
		t.Fatalf("projects %d, want %d; live %v", projects(), before+1, r.live())
	}
	if len(attempts) != 3 || attempts[0] != 1 || attempts[1] != 1 || attempts[2] != 2 {
		t.Fatalf("attempts %v, want 1 1 2", attempts)
	}
}

// Run wakes on a kick, for a job due later, and on stop saves work that just
// finished instead of repeating it.
func TestRunWakesAndStops(t *testing.T) {
	r := newRig(t)
	ran := make(chan struct{})
	ctx, stop := context.WithCancel(t.Context())
	var last atomic.Bool
	run := r.runner(Handler{Run: func(ctx context.Context, _ db.Job) (Done, error) {
		ran <- struct{}{}
		if last.Load() {
			<-ctx.Done()
		}
		return nil, nil
	}})
	run.Now = time.Now
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		run.Run(ctx)
	}()
	wait := func(what string) {
		t.Helper()
		select {
		case <-ran:
		case <-time.After(pollEvery / 2): // the poll would be too late
			t.Fatal(what)
		}
	}
	r.enqueue(db.NewJob{})
	run.Kick()
	wait("kicked job did not run")
	r.enqueue(db.NewJob{RunAt: time.Now().Add(300 * time.Millisecond)})
	run.Kick()
	wait("scheduled job did not run when due")
	last.Store(true)
	r.enqueue(db.NewJob{})
	run.Kick()
	wait("last job did not run")
	stop()
	<-stopped
	if due := r.live(); due != nil {
		t.Fatalf("finished job is still live, due %s", due)
	}
}
