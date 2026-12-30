package coordinator_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/coordinator"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/engine"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/release"
)

// Batches of launches (docs/execution.md "Launch batches"): claims in the
// request, dispatches in the background, a limit per connection.

// tasks are n more startable tasks like e.task, by id.
func (e *authEnv) tasks(t *testing.T, n int) []int64 {
	t.Helper()
	var ids []int64
	for i := range n {
		task, err := e.store.CreateTask(t.Context(), db.NewTask{ProjectID: e.task.ProjectID, ConnectionID: e.conn, BindingID: e.task.BindingID,
			Title: fmt.Sprintf("task %d", i), Prompt: "p", ExecutionConfig: &execution.Config{}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, task.ID)
	}
	return ids
}

// restart is a new server over the same store and harness.
func (e *authEnv) restart(t *testing.T) {
	t.Helper()
	e.eng = engine.NewWithAdapters(e.store, authHarnesses, map[int64]execution.Adapter{e.conn: e.fake}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	e.eng.Coordinator.RecoverLaunching(t.Context())
}

func (e *authEnv) want(t *testing.T, state db.TaskState, ids ...int64) {
	t.Helper()
	for _, id := range ids {
		if task := e.getTask(t, id); task.State != state {
			t.Fatalf("task #%d is %s (%v), want %s", id, task.State, task.LastError, state)
		}
	}
}

// slowLaunches holds every launch before its dispatch until release, and
// reports each arrival and the most held at once.
type slowLaunches struct {
	entered chan struct{}
	release func()
	peak    atomic.Int64
}

func (e *authEnv) slowLaunches(t *testing.T) *slowLaunches {
	gate := make(chan struct{})
	s := &slowLaunches{entered: make(chan struct{}, 100), release: sync.OnceFunc(func() { close(gate) })}
	var inside atomic.Int64
	e.fake.beforeSave = func() {
		n := inside.Add(1)
		defer inside.Add(-1)
		for old := s.peak.Load(); n > old && !s.peak.CompareAndSwap(old, n); old = s.peak.Load() {
		}
		s.entered <- struct{}{}
		<-gate
	}
	t.Cleanup(s.release)
	return s
}

func (s *slowLaunches) await(n int) {
	for range n {
		<-s.entered
	}
}

func TestStartTasksAnswersBeforeSlowLaunches(t *testing.T) {
	e := newAuthEnv(t, authKind, false, false)
	var refreshes atomic.Int64
	e.eng.Coordinator.CountRefreshes(func() { refreshes.Add(1) })
	ids := e.tasks(t, coordinator.LaunchLimit+2)
	slow := e.slowLaunches(t)

	for i, r := range e.eng.Coordinator.StartTasks(t.Context(), ids) {
		if r.TaskID != ids[i] || r.Err != nil || r.Task.State != db.StateLaunching {
			t.Fatalf("result %d: %+v", i, r)
		}
	}
	slow.await(coordinator.LaunchLimit)
	e.want(t, db.StateLaunching, ids...)
	if n := refreshes.Load(); n != 1 {
		t.Fatalf("%d inventory refreshes for one batch, want 1", n)
	}

	// Recovery and a repeated start leave claimed tasks to their dispatch,
	// queued or in flight, without waiting for it.
	for _, id := range ids {
		if err := e.eng.Coordinator.ReconcileLaunch(t.Context(), e.getTask(t, id)); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.fake.n("Launch"); n != coordinator.LaunchLimit {
		t.Fatalf("%d launches with every turn taken, want %d", n, coordinator.LaunchLimit)
	}

	slow.release()
	e.eng.Coordinator.WaitDispatches()
	e.want(t, db.StateRunning, ids...)
	if peak := slow.peak.Load(); peak != coordinator.LaunchLimit || e.fake.effectCount() != len(ids) {
		t.Fatalf("peak %d, %d effects; want %d and %d", peak, e.fake.effectCount(), coordinator.LaunchLimit, len(ids))
	}
}

func TestStartOfQueuedTaskIsRefused(t *testing.T) {
	e := newAuthEnv(t, authKind, false, false)
	release := e.eng.Coordinator.HoldLane(e.conn)
	if r := e.eng.Coordinator.StartTasks(t.Context(), []int64{e.task.ID}); r[0].Err != nil {
		t.Fatal(r[0].Err)
	}
	_, err := e.eng.Coordinator.StartTask(t.Context(), e.task.ID)
	var conflict *db.ConflictError
	if !errors.As(err, &conflict) || conflict.Code != "launch_in_progress" || e.fake.n("Launch") != 0 {
		t.Fatalf("start of a queued task: %v, calls %v", err, e.fake.snapshot())
	}
	release()
	e.eng.Coordinator.WaitDispatches()
	e.want(t, db.StateRunning, e.task.ID)
}

func TestStartTasksOneFailureLeavesOthers(t *testing.T) {
	e := newAuthEnv(t, authKind, false, false)
	ids := e.tasks(t, 3)
	if _, err := e.store.UpdateTask(t.Context(), ids[1], db.TaskPatch{ExecutionConfig: db.Optional[execution.Config]{Set: true, V: execution.Config{Model: "retired-model"}}}); err != nil {
		t.Fatal(err)
	}
	results := e.eng.Coordinator.StartTasks(t.Context(), append(ids, 9999))
	e.eng.Coordinator.WaitDispatches()
	var invalid *db.InvalidError
	if results[0].Err != nil || !errors.As(results[1].Err, &invalid) || results[2].Err != nil || !errors.Is(results[3].Err, db.ErrNotFound) {
		t.Fatalf("results %+v", results)
	}
	e.want(t, db.StateRunning, ids[0], ids[2])
	e.want(t, db.StateBacklog, ids[1])
}

// A dispatch that fails before it sends anything says why on its task and
// stays with recovery.
func TestBackgroundDispatchFailureShown(t *testing.T) {
	e := newAuthEnv(t, authKind, false, false)
	release := e.eng.Coordinator.HoldLane(e.conn)
	if r := e.eng.Coordinator.StartTasks(t.Context(), []int64{e.task.ID}); r[0].Err != nil {
		t.Fatal(r[0].Err)
	}
	e.fake.failWorkspaces = true
	release()
	e.eng.Coordinator.WaitDispatches()
	task, a, _ := e.state(t)
	if task.State != db.StateLaunching || task.LastError == nil || a.Phase != "prepared" || e.fake.n("Launch") != 0 {
		t.Fatalf("task %s (%v), attempt %s", task.State, task.LastError, a.Phase)
	}
	e.fake.failWorkspaces = false
	if err := e.reconcile(t); err != nil {
		t.Fatal(err)
	}
	if task, _, _ = e.state(t); task.State != db.StateRunning || task.LastError != nil {
		t.Fatalf("recovered task %s (%v)", task.State, task.LastError)
	}
}

// Shutdown waits for launches in flight and leaves queued ones to the next
// server, which sends each exactly once.
func TestStopDispatchesWaitsAndLeavesTheRestToRecovery(t *testing.T) {
	e := newAuthEnv(t, authKind, false, false)
	ids := e.tasks(t, coordinator.LaunchLimit+2)
	slow := e.slowLaunches(t)
	e.eng.Coordinator.StartTasks(t.Context(), ids)
	slow.await(coordinator.LaunchLimit)
	stopped := make(chan struct{})
	old := e.eng.Coordinator
	go func() { old.StopDispatches(); close(stopped) }()
	<-old.Stopping()
	select {
	case <-stopped:
		t.Fatal("stopped with launches in flight")
	default:
	}
	// A request the server is still draining claims, but no longer sends.
	late := e.tasks(t, 1)
	if r := old.StartTasks(t.Context(), late); r[0].Err != nil {
		t.Fatal(r[0].Err)
	}
	slow.release()
	<-stopped
	if n := e.fake.effectCount(); n != coordinator.LaunchLimit {
		t.Fatalf("%d effects at stop, want %d", n, coordinator.LaunchLimit)
	}

	ids = append(ids, late...)
	e.restart(t)
	for range 2 {
		for _, id := range ids {
			if err := e.eng.Coordinator.ReconcileLaunch(t.Context(), e.getTask(t, id)); err != nil {
				t.Fatal(err)
			}
		}
	}
	e.want(t, db.StateRunning, ids...)
	if n := e.fake.effectCount(); n != len(ids) {
		t.Fatalf("%d effects after recovery, want %d", n, len(ids))
	}
}

// A server that dies right after the claim committed, before it saved what
// to send, loses nothing: recovery prepares and sends that attempt once.
func TestRecoveryPreparesUnfinishedClaim(t *testing.T) {
	e := newAuthEnv(t, authKind, false, false)
	if _, err := e.store.RefreshWorkspaces(t.Context(), e.conn, []execution.WorkspaceInfo{{ID: authProject, Title: "Repo", WorkspaceRoot: authRoot}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.TransitionTask(t.Context(), db.Transition{TaskID: e.task.ID, From: []db.TaskState{db.StateBacklog}, To: db.StateLaunching, BeginAttempt: true}); err != nil {
		t.Fatal(err)
	}
	if _, a, _ := e.state(t); a.Phase != "prepared" || a.Intent != nil {
		t.Fatalf("attempt %+v, want claimed only", a)
	}
	e.restart(t)
	for range 2 {
		if err := e.reconcile(t); err != nil {
			t.Fatal(err)
		}
	}
	task, a, _ := e.state(t)
	if task.State != db.StateRunning || task.LaunchAttempt != 1 || e.fake.effectCount() != 1 || a.Intent == nil || a.Intent.RequestID == "" {
		t.Fatalf("task %s attempt %d, %d effects, intent %+v", task.State, task.LaunchAttempt, e.fake.effectCount(), a.Intent)
	}
}

// A background dispatch runs as the person who started it after their
// request ended, and rechecks their access before it sends.
func TestTeamsBackgroundDispatchKeepsInitiator(t *testing.T) {
	for _, revoked := range []bool{false, true} {
		t.Run(fmt.Sprintf("revoked %v", revoked), func(t *testing.T) {
			e := newAuthEnv(t, authKind, true, true)
			release := e.eng.Coordinator.HoldLane(e.conn)
			request, end := context.WithCancel(e.as(t.Context(), e.bob, false))
			r := e.eng.Coordinator.StartTasks(request, []int64{e.task.ID})
			end()
			if r[0].Err != nil {
				t.Fatal(r[0].Err)
			}
			if revoked {
				e.gate.revoke()
			}
			release()
			e.eng.Coordinator.WaitDispatches()
			task, a, _ := e.state(t)
			if a.Identity == nil || a.Identity.InitiatorUserID != e.bob || a.Identity.Kind != db.InitiatorUser {
				t.Fatalf("identity %+v, want bob", a.Identity)
			}
			state, effects := db.StateRunning, 1
			if revoked {
				state, effects = db.StateBacklog, 0
			}
			if task.State != state || e.fake.effectCount() != effects {
				t.Fatalf("task %s with %d effects, want %s with %d", task.State, e.fake.effectCount(), state, effects)
			}
		})
	}
}

// released are n dependents of e.task that Stage launches now.
func (e *authEnv) released(t *testing.T, n int) []int64 {
	t.Helper()
	ids := e.tasks(t, n)
	members := []db.TreeMember{{TaskID: e.task.ID}}
	for _, id := range ids {
		members = append(members, db.TreeMember{TaskID: id, Needs: []int64{e.task.ID}})
	}
	if _, err := e.store.CreateTree(t.Context(), db.NewTree{Title: "plan", Tasks: members}); err != nil {
		t.Fatal(err)
	}
	p, err := e.store.CompletionPreview(t.Context(), e.task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.ChangeAcceptance(t.Context(), e.task.ID, db.AcceptanceRequest{RequestID: "accept", Revision: p.Revision, EvidenceVersion: p.EvidenceVersion}, false); err != nil {
		t.Fatal(err)
	}
	return ids
}

func TestReleaseLaunchesInParallel(t *testing.T) {
	e := newAuthEnv(t, authKind, false, false)
	var refreshes atomic.Int64
	e.eng.Coordinator.CountRefreshes(func() { refreshes.Add(1) })
	ids := e.released(t, coordinator.LaunchLimit+2)
	slow := e.slowLaunches(t)
	pass := make(chan error, 1)
	go func() {
		pass <- release.NewRunner(e.store, e.eng.Coordinator, nil).Reconcile(context.WithoutCancel(t.Context()))
	}()
	slow.await(coordinator.LaunchLimit) // Hangs if they launch one by one.
	slow.release()
	if err := <-pass; err != nil {
		t.Fatal(err)
	}
	e.want(t, db.StateRunning, ids...)
	if peak, n := slow.peak.Load(), refreshes.Load(); peak != coordinator.LaunchLimit || n != 1 || e.fake.effectCount() != len(ids) {
		t.Fatalf("peak %d, %d refreshes, %d effects", peak, n, e.fake.effectCount())
	}
}

// Members that fail together each keep their own block, and one that can
// launch is not held up.
func TestReleaseBlocksEachMemberInParallel(t *testing.T) {
	e := newAuthEnv(t, authKind, false, false)
	ids := e.released(t, 3)
	for _, id := range ids[1:] {
		if _, err := e.store.UpdateTask(t.Context(), id, db.TaskPatch{ExecutionConfig: db.Optional[execution.Config]{Set: true, V: execution.Config{Model: "retired-model"}}}); err != nil {
			t.Fatal(err)
		}
	}
	r := release.NewRunner(e.store, e.eng.Coordinator, nil)
	for range 2 {
		reconciled(t, r)
	}
	e.want(t, db.StateRunning, ids[0])
	for _, id := range ids[1:] {
		wantBlock(t, e.getTask(t, id), db.BlockInvalidConfig)
	}
	if n := e.fake.n("Features"); n != 3 {
		t.Fatalf("%d tries in two passes, want 3", n)
	}
}

// A harness that refuses the claimed launch is asked again on the backoff,
// which keeps growing, not on every pass; a success ends it.
func TestReleaseBacksOffAfterRejection(t *testing.T) {
	e := newAuthEnv(t, authKind, false, false)
	id := e.released(t, 1)[0]
	r := release.NewRunner(e.store, e.eng.Coordinator, nil)
	e.fake.preSaveErr = &execution.Rejected{Reason: "Sign in first."}
	due := func() {
		t.Helper()
		if _, err := e.pool.ExecContext(t.Context(), "UPDATE task_launch_blocks SET retry_at=since"); err != nil {
			t.Fatal(err)
		}
	}
	for try, wait := range []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute} {
		before := time.Now()
		for range 3 {
			_ = r.Reconcile(t.Context()) // The first pass reports the rejection.
		}
		task := e.getTask(t, id)
		b := task.LaunchBlock
		if task.State != db.StateBacklog || task.LaunchAttempt != try+1 || b == nil || b.Code != db.BlockLaunchRejected || b.Reason != "Sign in first." || b.RetryAt == nil {
			t.Fatalf("after try %d: %s attempt %d, block %+v", try+1, task.State, task.LaunchAttempt, b)
		}
		if b.RetryAt.Before(before.Add(wait-time.Second)) || b.RetryAt.After(time.Now().Add(wait+time.Second)) {
			t.Fatalf("try %d retries in %v, want %v", try+1, b.RetryAt.Sub(before), wait)
		}
		due()
	}
	if n := e.blockEvents(t, id); n != 1 {
		t.Fatalf("%d block events, want 1", n)
	}
	e.fake.preSaveErr = nil
	reconciled(t, r)
	if task := e.getTask(t, id); task.State != db.StateRunning || task.LaunchBlock != nil {
		t.Fatalf("task %s, block %+v", task.State, task.LaunchBlock)
	}
}

// A rejection found by recovery, with no runner to see it, backs off too.
func TestRecoveredRejectionBacksOff(t *testing.T) {
	e := newAuthEnv(t, authKind, false, false)
	id := e.released(t, 1)[0]
	r := release.NewRunner(e.store, e.eng.Coordinator, nil)
	e.fake.preSaveErr = errors.New("timed out")
	_ = r.Reconcile(t.Context())
	e.want(t, db.StateLaunching, id)
	e.fake.preSaveErr = &execution.Rejected{Reason: "No."}
	e.due(t)
	_ = e.eng.Coordinator.ReconcileLaunch(t.Context(), e.getTask(t, id))
	reconciled(t, r)
	if task := e.getTask(t, id); task.LaunchAttempt != 1 || task.LaunchBlock == nil || task.LaunchBlock.Code != db.BlockLaunchRejected {
		t.Fatalf("recovered rejection: attempt %d, block %+v", task.LaunchAttempt, task.LaunchBlock)
	}
}

// A rejected scheduled run stays held for a person, with no retry.
func TestScheduledRejectionStaysHeld(t *testing.T) {
	e := newAuthEnv(t, authKind, true, true)
	sc := e.bobSchedule(t)
	e.fake.preSaveErr = &execution.Rejected{Reason: "No."}
	for i := range 2 {
		_ = e.scheduleRunner(sc.NextRunAt.Add(time.Duration(i+1) * time.Second)).Reconcile(t.Context())
	}
	if task := e.spawned(t, sc.ID); task.State != db.StateBacklog || task.LaunchAttempt != 1 || task.LaunchBlock != nil || task.LastError == nil {
		t.Fatalf("rejected run: %s attempt %d, block %+v", task.State, task.LaunchAttempt, task.LaunchBlock)
	}
}
