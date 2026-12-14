package storetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Run stop (ADR 0033 "Revocation", docs/storage.md "Run stop", #900): a
// stop or finish choice is recorded on the run attempt, a stop moves
// through its states by compare-and-set, and an attempt has at most one
// opaque run handle, unique across attempts. The stop survives the store
// being opened again.

func init() {
	register("RunStopDisposition", caseRunStopDisposition)
	register("RunStopHandles", caseRunStopHandles)
	register("RunStopPersists", caseRunStopPersists)
}

// stopWorld is the start world with Dave's claimed attempt on the laptop's
// t3 connection.
type stopWorld struct {
	*startWorld
	task    int64
	attempt int
}

func newStopWorld(t *testing.T, open Factory) *stopWorld {
	t.Helper()
	w := &stopWorld{startWorld: newStartWorld(t, open)}
	w.task, w.attempt = w.claimed(t)
	return w
}

// claimed is a new task on the laptop's t3 connection claimed by Dave.
func (w *stopWorld) claimed(t *testing.T) (int64, int) {
	t.Helper()
	task := w.startWorld.task(t, w.laptopConn)
	res, err := w.claim(as(w.blue, w.dave), task.ID)
	if err != nil || !res.Changed {
		t.Fatalf("claim %+v, %v", res, err)
	}
	return task.ID, res.Attempt
}

// attempts runs fn in one write transaction.
func attempts(t *testing.T, e store.Engine, fn func(r store.Attempts) error) {
	t.Helper()
	if err := e.Write(context.Background(), func(tx store.Tx) error { return fn(tx.Attempts()) }); err != nil {
		t.Fatal(err)
	}
}

func stopOf(t *testing.T, s *db.Store, task int64, n int) db.AttemptStop {
	t.Helper()
	a, err := s.Attempt(context.Background(), task, n)
	if err != nil {
		t.Fatal(err)
	}
	return a.Stop
}

func sameTime(a *time.Time, b time.Time) bool { return a != nil && a.Equal(b) }

// The first choice is recorded; stop replaces finish and enters pending;
// finish never replaces stop. The stop state moves only from an expected
// state, with a closed error code that a later move clears.
func caseRunStopDisposition(t *testing.T, open Factory) {
	w := newStopWorld(t, open)
	ctx := context.Background()
	t0, t1, t2 := teamsNow, teamsNow.Add(time.Minute), teamsNow.Add(2*time.Minute)
	if st := stopOf(t, w.s, w.task, w.attempt); st != (db.AttemptStop{}) {
		t.Fatalf("new attempt stop %+v", st)
	}
	record := func(disposition string, by int64, at time.Time) bool {
		t.Helper()
		var changed bool
		attempts(t, w.e, func(r store.Attempts) error {
			var err error
			changed, err = r.RecordDisposition(ctx, w.task, w.attempt, disposition, &by, at)
			return err
		})
		return changed
	}
	setState := func(from []string, to, code string, at time.Time) bool {
		t.Helper()
		var changed bool
		attempts(t, w.e, func(r store.Attempts) error {
			var err error
			changed, err = r.SetStopState(ctx, w.task, w.attempt, from, to, code, at)
			return err
		})
		return changed
	}

	if !record(db.DispositionFinish, w.alice, t0) {
		t.Fatal("first finish not recorded")
	}
	st := stopOf(t, w.s, w.task, w.attempt)
	if st.Disposition != db.DispositionFinish || st.State != "" || st.RequestedBy == nil || *st.RequestedBy != w.alice || !sameTime(st.RequestedAt, t0) {
		t.Fatalf("finish %+v", st)
	}
	if record(db.DispositionFinish, w.carol, t1) {
		t.Fatal("a second finish replaced the first")
	}
	if setState([]string{db.StopPending}, db.StopAcknowledged, "", t1) {
		t.Fatal("a finish has a stop state")
	}
	if !record(db.DispositionStop, w.carol, t1) {
		t.Fatal("stop did not replace finish")
	}
	st = stopOf(t, w.s, w.task, w.attempt)
	if st.Disposition != db.DispositionStop || st.State != db.StopPending || *st.RequestedBy != w.carol || !sameTime(st.RequestedAt, t1) || !sameTime(st.UpdatedAt, t1) {
		t.Fatalf("stop over finish %+v", st)
	}
	if record(db.DispositionFinish, w.alice, t2) || record(db.DispositionStop, w.alice, t2) {
		t.Fatal("a later choice replaced the stop")
	}
	if got := stopOf(t, w.s, w.task, w.attempt); got.Disposition != db.DispositionStop || *got.RequestedBy != w.carol || !sameTime(got.RequestedAt, t1) {
		t.Fatalf("stop after refused choices %+v", got)
	}

	// Compare-and-set: a move from the wrong state changes nothing.
	if setState([]string{db.StopAcknowledged}, db.StopStopped, "", t2) || setState(nil, db.StopStopped, "", t2) {
		t.Fatal("stop moved from a state it was not in")
	}
	if got := stopOf(t, w.s, w.task, w.attempt); got.State != db.StopPending {
		t.Fatalf("refused move changed the state: %+v", got)
	}
	if !setState([]string{db.StopPending}, db.StopFailed, db.StopErrorHarness, t2) {
		t.Fatal("pending -> failed refused")
	}
	if got := stopOf(t, w.s, w.task, w.attempt); got.State != db.StopFailed || got.ErrorCode != db.StopErrorHarness || !sameTime(got.UpdatedAt, t2) {
		t.Fatalf("failed %+v", got)
	}
	if !setState([]string{db.StopUnsupported, db.StopFailed}, db.StopPending, "", t2) {
		t.Fatal("failed -> pending refused")
	}
	if got := stopOf(t, w.s, w.task, w.attempt); got.State != db.StopPending || got.ErrorCode != "" {
		t.Fatalf("retried %+v", got)
	}
	if !setState([]string{db.StopPending, db.StopAcknowledged}, db.StopStopped, "", t2) {
		t.Fatal("pending -> stopped refused")
	}
	// A recorded stop on one attempt leaves another attempt alone.
	other, n := w.claimed(t)
	if got := stopOf(t, w.s, other, n); got != (db.AttemptStop{}) {
		t.Fatalf("other attempt stop %+v", got)
	}
}

// EnsureHandle gives an attempt one handle for good, never another
// attempt's; ByHandle and Store.RunByHandle resolve it.
func caseRunStopHandles(t *testing.T, open Factory) {
	w := newStopWorld(t, open)
	ctx := context.Background()
	other, otherN := w.claimed(t)
	ensure := func(task int64, n int, candidate string) (string, error) {
		var h string
		err := w.e.Write(ctx, func(tx store.Tx) error {
			var err error
			h, err = tx.Attempts().EnsureHandle(ctx, task, n, candidate)
			return err
		})
		return h, err
	}
	if h, err := ensure(w.task, w.attempt, "run_first"); err != nil || h != "run_first" {
		t.Fatalf("first handle %q, %v", h, err)
	}
	if h, err := ensure(w.task, w.attempt, "run_second"); err != nil || h != "run_first" {
		t.Fatalf("repeat handle %q, %v; want run_first", h, err)
	}
	if _, err := ensure(other, otherN, "run_first"); err == nil {
		t.Fatal("another attempt took the same handle")
	}
	if h, err := ensure(other, otherN, "run_other"); err != nil || h != "run_other" {
		t.Fatalf("other handle %q, %v", h, err)
	}
	if _, err := ensure(w.task, w.attempt+5, "run_absent"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("handle of an absent attempt: %v", err)
	}
	if st := stopOf(t, w.s, w.task, w.attempt); st.Handle != "run_first" || st.Disposition != "" {
		t.Fatalf("attempt stop after handle %+v", st)
	}
	if err := w.e.Read(ctx, func(tx store.Tx) error {
		got, err := tx.Attempts().ByHandle(ctx, "run_other")
		if err != nil || got != (db.RunOwner{TaskID: other, Attempt: otherN}) {
			t.Errorf("ByHandle run_other = %+v, %v", got, err)
		}
		if _, err := tx.Attempts().ByHandle(ctx, "run_absent"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("ByHandle absent: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := w.s.RunByHandle(ctx, "run_first"); err != nil || got != (db.RunOwner{TaskID: w.task, Attempt: w.attempt}) {
		t.Fatalf("RunByHandle = %+v, %v", got, err)
	}
	if _, err := w.s.RunByHandle(ctx, ""); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("RunByHandle empty: %v", err)
	}

	// The store's handles are random and stable per attempt.
	third, thirdN := w.claimed(t)
	runs := []db.ActiveRun{{TaskID: third, Attempt: thirdN}, {TaskID: third}, {TaskID: w.task, Attempt: w.attempt}}
	var first, again []string
	for _, out := range []*[]string{&first, &again} {
		if err := w.e.Write(ctx, func(tx store.Tx) error {
			var err error
			*out, err = db.RunHandles(ctx, tx, runs)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if len(first) != 3 || first[0] == "" || first[1] != "" || first[2] != "run_first" || first[0] != again[0] {
		t.Fatalf("RunHandles %v then %v", first, again)
	}
}

// A pending stop recorded with a revocation's disposition is read back by
// a store opened again over the same engine, handle and all, and keeps
// moving from there.
func caseRunStopPersists(t *testing.T, open Factory) {
	w := newStopWorld(t, open)
	ctx := context.Background()
	if err := w.e.Write(ctx, func(tx store.Tx) error {
		return db.RecordRunDispositions(ctx, tx, []db.ActiveRun{{TaskID: w.task, Attempt: w.attempt}, {TaskID: w.task}}, db.DispositionStop, w.alice, teamsNow)
	}); err != nil {
		t.Fatal(err)
	}
	reopened := db.NewStore(w.e)
	st := stopOf(t, reopened, w.task, w.attempt)
	if st.Disposition != db.DispositionStop || st.State != db.StopPending || st.Handle == "" || st.RequestedBy == nil || *st.RequestedBy != w.alice {
		t.Fatalf("reopened stop %+v", st)
	}
	if ok, err := reopened.SetStopState(ctx, w.task, w.attempt, []string{db.StopPending}, db.StopAcknowledged, ""); err != nil || !ok {
		t.Fatalf("acknowledge after reopen: %v, %v", ok, err)
	}
	if got := stopOf(t, db.NewStore(w.e), w.task, w.attempt); got.State != db.StopAcknowledged || got.Handle != st.Handle {
		t.Fatalf("stop after a second reopen %+v", got)
	}
	// A finish recorded later never weakens it.
	if err := w.e.Write(ctx, func(tx store.Tx) error {
		return db.RecordRunDispositions(ctx, tx, []db.ActiveRun{{TaskID: w.task, Attempt: w.attempt}}, db.DispositionFinish, w.carol, teamsNow)
	}); err != nil {
		t.Fatal(err)
	}
	if got := stopOf(t, reopened, w.task, w.attempt); got.Disposition != db.DispositionStop || got.State != db.StopAcknowledged {
		t.Fatalf("finish over stop %+v", got)
	}
}
