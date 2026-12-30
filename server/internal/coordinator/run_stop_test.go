package coordinator_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/coordinator"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/jobs"
	"github.com/flexdinesh/stage/server/internal/machine"
)

// Run stop (ADR 0033 "Revocation", #900): a stop is persisted, then sent
// to the attempt's own session; offline and unanswered stops stay pending
// and are retried after the session is observed again; a stop recorded
// before dispatch fences the launch; nothing ever targets a replacement
// attempt. Bob initiates every run on the registration user 1 owns.

// stopFake is authFake declaring stop, with a switchable Stop answer and a
// session that can end.
type stopFake struct {
	*authFake
	mu      sync.Mutex
	stopErr error
	ended   bool
}

func (f *stopFake) Features(ctx context.Context) (execution.Capabilities, error) {
	caps, err := f.authFake.Features(ctx)
	caps.Operations[execution.OpStop] = execution.Availability{Available: true}
	return caps, err
}

func (f *stopFake) Stop(context.Context, execution.SessionRef) error {
	f.count("Stop")
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stopErr
}

func (f *stopFake) Observe(ctx context.Context, ref execution.SessionRef) (execution.Observation, error) {
	o, err := f.authFake.Observe(ctx, ref)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ended {
		o.State, o.Active = "interrupted", false
	}
	return o, err
}

func (f *stopFake) answer(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopErr = err
}

func (f *stopFake) end() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ended = true
}

// newStopEnv is newAuthEnv on a claimed installation with stopFake
// installed for its connection.
func newStopEnv(t *testing.T) (*authEnv, *stopFake) {
	t.Helper()
	e := newAuthEnv(t, authKind, true, true)
	f := &stopFake{authFake: e.fake}
	machineID, err := e.store.ConnectionMachine(e.conn)
	if err != nil {
		t.Fatal(err)
	}
	m, ok := e.eng.Connections.Machines().Get(machineID)
	local, isLocal := m.(*machine.Local)
	if !ok || !isLocal {
		t.Fatal("connection has no local machine")
	}
	local.Install(e.conn, e.conn, f)
	return e, f
}

// running starts the env's task as Bob and returns its attempt.
func (e *authEnv) running(t *testing.T) int {
	t.Helper()
	got, err := e.eng.Coordinator.StartTask(e.as(t.Context(), e.bob, false), e.task.ID)
	if err != nil || got.State != db.StateRunning {
		t.Fatalf("start: %s, %v", got.State, err)
	}
	return got.LaunchAttempt
}

func (e *authEnv) stop(t *testing.T, n int) db.AttemptStop {
	t.Helper()
	a, err := e.store.Attempt(context.Background(), e.task.ID, n)
	if err != nil {
		t.Fatal(err)
	}
	return a.Stop
}

// sendStops runs the stop jobs due a while from now, with the env's machine
// online or not.
func (e *authEnv) sendStops(t *testing.T, online bool) {
	t.Helper()
	machineID, err := e.store.ConnectionMachine(e.conn)
	if err != nil {
		t.Fatal(err)
	}
	r := jobs.NewRunner(e.store, slog.New(slog.DiscardHandler), e.eng.Coordinator.Handlers()...)
	e.later += 5 * time.Minute
	r.Now = func() time.Time { return time.Now().Add(e.later) }
	r.Machines = func() []int64 {
		if online {
			return []int64{machineID}
		}
		return nil
	}
	r.RunDue(context.Background())
}

// poll runs one observation pass.
func (e *authEnv) poll(t *testing.T) {
	t.Helper()
	if err := e.eng.Observe.PollActive(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// recordStop records a revocation's stop choice on attempt n by the owner.
func (e *authEnv) recordStop(t *testing.T, n int) {
	t.Helper()
	ctx := context.Background()
	if err := e.pool.Write(ctx, func(tx store.Tx) error {
		return db.RecordRunDispositions(ctx, tx, []db.ActiveRun{{TaskID: e.task.ID, Attempt: n, ConnectionID: e.conn}}, db.DispositionStop, e.owner, authNow)
	}); err != nil {
		t.Fatal(err)
	}
}

func (e *authEnv) member(t *testing.T, email string) int64 {
	t.Helper()
	ctx := t.Context()
	var id int64
	if err := e.store.WriteAccess(ctx, func(r store.Access) error {
		var err error
		if id, err = r.InsertMember(ctx, store.AccountInput{DisplayName: email, Email: email}); err != nil {
			return err
		}
		_, err = r.PutMembership(ctx, store.TeamMembership{TeamID: e.team, UserID: id, Role: store.TeamMember, Status: store.MembershipActive}, authNow)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

func wantUnavailable(t *testing.T, label string, err error) {
	t.Helper()
	if !errors.Is(err, db.ErrSessionUnavailable) {
		t.Fatalf("%s: %v, want session_unavailable", label, err)
	}
}

// The registration's owner stops Bob's private run without reading it:
// one Stop on the run's own session, acknowledged; a repeat sends nothing;
// a terminal observation settles it stopped.
func TestRunStopOwnerStopsPrivateRun(t *testing.T) {
	e, f := newStopEnv(t)
	ctx := t.Context()
	private, err := e.store.CreateTask(e.as(ctx, e.bob, false), db.NewTask{ProjectID: e.task.ProjectID, ConnectionID: e.conn, Title: "Secret", Prompt: "p",
		ExecutionConfig: &execution.Config{}, Visibility: db.VisibilityPrivate})
	if err != nil {
		t.Fatal(err)
	}
	e.task = private
	n := e.running(t)
	owner := e.as(ctx, e.owner, false)
	if _, err := e.store.GetTask(owner, private.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("owner reads Bob's private task: %v", err)
	}
	wantUnavailable(t, "owner read", e.store.AuthorizeLiveAttempt(owner, private.ID, n, 0, db.LiveRead))

	res, err := e.eng.Coordinator.RequestStop(owner, private.ID, n, &e.owner)
	if err != nil || res.Stop.State != db.StopAcknowledged || res.Handle == "" || f.n("Stop") != 1 {
		t.Fatalf("owner stop %+v, %v, %d Stop calls", res, err, f.n("Stop"))
	}
	if st := e.stop(t, n); st.RequestedBy == nil || *st.RequestedBy != e.owner || st.Handle != res.Handle {
		t.Fatalf("stored stop %+v", st)
	}
	again, err := e.eng.Coordinator.RequestStop(owner, private.ID, n, &e.owner)
	if err != nil || again.Stop.State != db.StopAcknowledged || f.n("Stop") != 1 {
		t.Fatalf("repeat stop %+v, %v, %d Stop calls", again, err, f.n("Stop"))
	}
	e.sendStops(t, true)
	if f.n("Stop") != 1 || e.stop(t, n).State != db.StopAcknowledged {
		t.Fatalf("job of an acknowledged stop: %d Stop calls, %+v", f.n("Stop"), e.stop(t, n))
	}
	f.end()
	e.poll(t)
	task, _, _ := e.state(t)
	if task.State == db.StateRunning || e.stop(t, n).State != db.StopStopped || f.n("Stop") != 1 {
		t.Fatalf("after the run ended: task %s, stop %+v, %d Stop calls", task.State, e.stop(t, n), f.n("Stop"))
	}
	// A stopped run is no longer active: its state is still readable.
	late, err := e.eng.Coordinator.RequestStop(owner, private.ID, n, &e.owner)
	if !errors.Is(err, db.ErrRunNotActive) || late.Stop.State != db.StopStopped {
		t.Fatalf("stop of an ended run %+v, %v", late, err)
	}
}

// Another member, that member's agent and a machine agent cannot stop
// Bob's run; Bob can.
func TestRunStopRefusesOthers(t *testing.T) {
	e, f := newStopEnv(t)
	ctx := t.Context()
	n := e.running(t)
	carol := e.member(t, "carol@example.test")
	for label, c := range map[string]context.Context{
		"member":        e.as(ctx, carol, false),
		"member agent":  e.as(ctx, carol, true),
		"machine agent": db.WithWorkViewer(ctx, db.WorkViewer{TeamID: e.team}),
	} {
		_, err := e.eng.Coordinator.RequestStop(c, e.task.ID, n, nil)
		wantUnavailable(t, label, err)
	}
	if f.n("Stop") != 0 || e.stop(t, n).Disposition != "" {
		t.Fatalf("refused stops: %d Stop calls, %+v", f.n("Stop"), e.stop(t, n))
	}
	if res, err := e.eng.Coordinator.RequestStop(e.as(ctx, e.bob, false), e.task.ID, n, &e.bob); err != nil || res.Stop.State != db.StopAcknowledged {
		t.Fatalf("initiator stop %+v, %v", res, err)
	}
}

// Offline and unanswered stops stay pending and are retried on the same
// session until acknowledged, never while the machine is offline.
func TestRunStopPendingRetried(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"offline", fmt.Errorf("worker away: %w", execution.ErrUnavailable)},
		{"lost acknowledgement", context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, f := newStopEnv(t)
			ctx := t.Context()
			n := e.running(t)
			f.answer(tc.err)
			res, err := e.eng.Coordinator.RequestStop(e.as(ctx, e.owner, false), e.task.ID, n, &e.owner)
			if err != nil || res.Stop.State != db.StopPending || f.n("Stop") != 1 {
				t.Fatalf("stop %+v, %v, %d Stop calls", res, err, f.n("Stop"))
			}
			e.sendStops(t, false)
			if f.n("Stop") != 1 {
				t.Fatalf("sent while the machine is offline: %d Stop calls", f.n("Stop"))
			}
			e.sendStops(t, true)
			if f.n("Stop") != 2 || e.stop(t, n).State != db.StopPending {
				t.Fatalf("retry while unanswered: %d Stop calls, %+v", f.n("Stop"), e.stop(t, n))
			}
			f.answer(nil)
			e.sendStops(t, true)
			if f.n("Stop") != 3 || e.stop(t, n).State != db.StopAcknowledged {
				t.Fatalf("retry after reconnect: %d Stop calls, %+v", f.n("Stop"), e.stop(t, n))
			}
			e.sendStops(t, true)
			if f.n("Stop") != 3 {
				t.Fatalf("acknowledged stop sent again: %d Stop calls", f.n("Stop"))
			}
		})
	}
}

// A run that ended while its machine was offline settles stopped: nothing
// is sent to its session.
func TestRunStopEndedWhileOffline(t *testing.T) {
	e, f := newStopEnv(t)
	n := e.running(t)
	f.answer(fmt.Errorf("worker away: %w", execution.ErrUnavailable))
	if res, err := e.eng.Coordinator.RequestStop(e.as(t.Context(), e.owner, false), e.task.ID, n, &e.owner); err != nil || res.Stop.State != db.StopPending {
		t.Fatalf("stop %+v, %v", res, err)
	}
	f.end()
	e.sendStops(t, true)
	if f.n("Stop") != 1 || e.stop(t, n).State != db.StopStopped {
		t.Fatalf("%d Stop calls, %+v", f.n("Stop"), e.stop(t, n))
	}
}

// A replaced connection's run gets no more stops: its job is dropped, not
// retried forever.
func TestRunStopJobEndsWithItsConnection(t *testing.T) {
	e, f := newStopEnv(t)
	n := e.running(t)
	f.answer(fmt.Errorf("worker away: %w", execution.ErrUnavailable))
	if _, err := e.eng.Coordinator.RequestStop(e.as(t.Context(), e.owner, false), e.task.ID, n, &e.owner); err != nil {
		t.Fatal(err)
	}
	machineID, err := e.store.ConnectionMachine(e.conn)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.RetireAndForget(t.Context(), e.conn); err != nil {
		t.Fatal(err)
	}
	e.sendStops(t, true)
	due, err := e.store.NextJobDue(t.Context(), []string{db.StopJobKind}, []int64{machineID})
	if err != nil || due != nil || f.n("Stop") != 1 {
		t.Fatalf("job still due %v, %v; %d Stop calls", due, err, f.n("Stop"))
	}
}

// A refusal is failed with a closed code (retried by a new request); an
// undeclared stop is unsupported.
func TestRunStopFailedAndUnsupported(t *testing.T) {
	e, f := newStopEnv(t)
	ctx := t.Context()
	n := e.running(t)
	owner := e.as(ctx, e.owner, false)
	f.answer(errors.New("thread is locked by /private/bob/secret"))
	res, err := e.eng.Coordinator.RequestStop(owner, e.task.ID, n, &e.owner)
	if !errors.Is(err, coordinator.ErrStopFailed) || res.Stop.State != db.StopFailed || res.Stop.ErrorCode != db.StopErrorHarness {
		t.Fatalf("refused stop %+v, %v", res, err)
	}
	f.answer(nil)
	if res, err = e.eng.Coordinator.RequestStop(owner, e.task.ID, n, &e.owner); err != nil || res.Stop.State != db.StopAcknowledged || f.n("Stop") != 2 {
		t.Fatalf("retried stop %+v, %v, %d Stop calls", res, err, f.n("Stop"))
	}

	// The plain auth fake declares no stop.
	u := newAuthEnv(t, authKind, true, true)
	n = u.running(t)
	res, err = u.eng.Coordinator.RequestStop(u.as(ctx, u.owner, false), u.task.ID, n, &u.owner)
	var conflict *db.ConflictError
	if !errors.As(err, &conflict) || conflict.Code != "operation_unavailable" || res.Stop.State != db.StopUnsupported || u.fake.n("Stop") != 0 {
		t.Fatalf("undeclared stop %+v, %v, %d Stop calls", res, err, u.fake.n("Stop"))
	}
}

// A stop recorded while the launch is prepared fences the dispatch: the
// effect never runs, the attempt is rejected and its stop settles stopped
// without any Stop call. The replacement attempt is never targeted.
func TestRunStopBeforeDispatch(t *testing.T) {
	e, f := newStopEnv(t)
	ctx := t.Context()
	f.beforeSave = func() { e.recordStop(t, 1) }
	_, err := e.eng.Coordinator.StartTask(e.as(ctx, e.bob, false), e.task.ID)
	requireDenied(t, err)
	if f.effectCount() != 0 || f.n("Stop") != 0 {
		t.Fatalf("fenced launch: effects %d, %d Stop calls", f.effectCount(), f.n("Stop"))
	}
	task, a, _ := e.state(t)
	if task.State != db.StateBacklog || a.Phase != "rejected" || a.Stop.State != db.StopStopped {
		t.Fatalf("task %s, attempt %s, stop %+v", task.State, a.Phase, a.Stop)
	}

	f.beforeSave = nil
	if n := e.running(t); n != 2 {
		t.Fatalf("replacement attempt %d", n)
	}
	if st, err := e.eng.Coordinator.DispatchStop(ctx, e.task.ID, 1); err != nil || st.State != db.StopStopped {
		t.Fatalf("dispatch of the replaced attempt %+v, %v", st, err)
	}
	e.sendStops(t, true)
	if f.n("Stop") != 0 || e.stop(t, 2).Disposition != "" {
		t.Fatalf("replacement attempt targeted: %d Stop calls, %+v", f.n("Stop"), e.stop(t, 2))
	}
}

// A stop recorded after the dispatch but before the launch is confirmed
// stays pending through confirmation and is sent once the run's session
// is observed.
func TestRunStopLateConfirmation(t *testing.T) {
	e, f := newStopEnv(t)
	f.afterDispatch = func() { e.recordStop(t, 1) }
	got, err := e.eng.Coordinator.StartTask(e.as(t.Context(), e.bob, false), e.task.ID)
	if err != nil || f.effectCount() != 1 {
		t.Fatalf("start %s, %v, effects %d", got.State, err, f.effectCount())
	}
	if f.n("Stop") != 0 || e.stop(t, 1).State != db.StopPending {
		t.Fatalf("before observation: %d Stop calls, %+v", f.n("Stop"), e.stop(t, 1))
	}
	e.poll(t)
	e.sendStops(t, true)
	task, _, _ := e.state(t)
	if task.Session == nil || f.n("Stop") != 1 || e.stop(t, 1).State != db.StopAcknowledged {
		t.Fatalf("after confirmation: task %s session %v, %d Stop calls, %+v", task.State, task.Session, f.n("Stop"), e.stop(t, 1))
	}
}

// The owner keeps stopping after the initiator's membership is removed.
func TestRunStopAfterMembershipRemoval(t *testing.T) {
	e, f := newStopEnv(t)
	ctx := t.Context()
	n := e.running(t)
	if err := e.store.WriteAccess(ctx, func(r store.Access) error {
		_, err := r.PutMembership(ctx, store.TeamMembership{TeamID: e.team, UserID: e.bob, Role: store.TeamMember, Status: store.MembershipRemoved}, authNow)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if res, err := e.eng.Coordinator.RequestStop(e.as(ctx, e.owner, false), e.task.ID, n, &e.owner); err != nil || res.Stop.State != db.StopAcknowledged || f.n("Stop") != 1 {
		t.Fatalf("owner stop after removal %+v, %v", res, err)
	}
}

// The automated-run fixture as #899 pins it (Store.ClaimLaunch with
// Transition.Automation): initiator_kind automation with the stored
// authorizer Bob as initiator and authorizer. Its live session is Bob's
// (his agents read only); the owner may only stop it; nobody else gets
// anything. Without a recorded account it is closed.
func TestRunStopUnattendedLiveIdentity(t *testing.T) {
	e, _ := newStopEnv(t)
	ctx := t.Context()
	n := e.running(t)
	if _, err := e.pool.ExecContext(ctx, `UPDATE execution_attempts SET initiator_user_id = ?, initiator_kind = 'automation', authorizer_user_id = ? WHERE task_id = ? AND attempt = ?`,
		e.bob, e.bob, e.task.ID, n); err != nil {
		t.Fatal(err)
	}
	a, err := e.store.Attempt(ctx, e.task.ID, n)
	want := db.AttemptIdentity{TeamID: e.team, InitiatorUserID: e.bob, Kind: store.InitiatorAutomation}
	if err != nil || a.LiveIdentity() == nil || *a.LiveIdentity() != want {
		t.Fatalf("unattended attempt identity %+v, %v", a.Identity, err)
	}
	carol := e.member(t, "carol@example.test")
	for _, tc := range []struct {
		label string
		ctx   context.Context
		right db.LiveRight
		ok    bool
	}{
		{"authorizer reads", e.as(ctx, e.bob, false), db.LiveRead, true},
		{"authorizer interacts", e.as(ctx, e.bob, false), db.LiveInteract, true},
		{"authorizer's agent reads", e.as(ctx, e.bob, true), db.LiveRead, true},
		{"authorizer's agent interacts", e.as(ctx, e.bob, true), db.LiveInteract, false},
		{"owner reads", e.as(ctx, e.owner, false), db.LiveRead, false},
		{"owner stops", e.as(ctx, e.owner, false), db.LiveStop, true},
		{"member reads", e.as(ctx, carol, false), db.LiveRead, false},
		{"member stops", e.as(ctx, carol, false), db.LiveStop, false},
		{"machine agent reads", db.WithWorkViewer(ctx, db.WorkViewer{TeamID: e.team}), db.LiveRead, false},
	} {
		err := e.store.AuthorizeLiveAttempt(tc.ctx, e.task.ID, n, 0, tc.right)
		if tc.ok && err != nil {
			t.Errorf("%s: %v", tc.label, err)
		}
		if !tc.ok && !errors.Is(err, db.ErrSessionUnavailable) {
			t.Errorf("%s: %v, want session_unavailable", tc.label, err)
		}
	}

	if _, err := e.pool.ExecContext(ctx, `UPDATE execution_attempts SET initiator_user_id = NULL, authorizer_user_id = NULL WHERE task_id = ?`, e.task.ID); err != nil {
		t.Fatal(err)
	}
	wantUnavailable(t, "unattributed attempt", e.store.AuthorizeLiveAttempt(e.as(ctx, e.bob, false), e.task.ID, n, 0, db.LiveRead))
}
