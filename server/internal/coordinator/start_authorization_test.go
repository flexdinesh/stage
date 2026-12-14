package coordinator_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/db/sqlite"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/engine"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
)

// Start authorization at the execution destination (#898): every check
// runs before the adapter effect it guards, on a claimed (shared)
// installation, with a connection use evaluator the test controls.

const (
	authKind       = "authdoc"
	authMarkedKind = "authmarked"
	authProject    = "repo"
	authRoot       = "/w/repo"
)

var authHarnesses = harness.MustRegistry(
	harness.Descriptor{Kind: authKind, Name: "Auth documents", Sessions: harness.SessionsMachine},
	harness.Descriptor{Kind: authMarkedKind, Name: "Auth marked", Sessions: harness.SessionsMachine, Launch: harness.LaunchCorrelated},
)

// authFake counts every adapter call and dispatches a reserved launch: the
// first checkpoint is the dispatch approval, after which effects counts the
// external effect.
type authFake struct {
	mu    sync.Mutex
	calls map[string]int

	effects int
	cps     []execution.Checkpoint // checkpoints Launch was resumed from

	// onFeatures runs inside Features (after inventory, before the claim).
	onFeatures func()
	// beforeSave runs in Launch before the first save (the dispatch approval).
	beforeSave func()
	// afterDispatch runs in Launch after the first save and effect.
	afterDispatch func()
	// secondSave: Launch saves a second checkpoint after afterDispatch.
	secondSave bool
	// failWorkspaces: Workspaces fails (unavailable).
	failWorkspaces bool
	// launchErr is returned by Launch after its saves; preSaveErr before any.
	launchErr, preSaveErr error
}

func newAuthFake() *authFake { return &authFake{calls: map[string]int{}} }

func (f *authFake) count(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[name]++
}

// snapshot is a copy of the call counts.
func (f *authFake) snapshot() map[string]int {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]int, len(f.calls))
	for k, v := range f.calls {
		out[k] = v
	}
	return out
}

func (f *authFake) n(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[name]
}

func (f *authFake) Health(context.Context) execution.Health {
	f.count("Health")
	return execution.Health{Availability: execution.Availability{Available: true}, Identity: "auth-local"}
}

func (f *authFake) Features(context.Context) (execution.Capabilities, error) {
	f.count("Features")
	if f.onFeatures != nil {
		f.onFeatures()
	}
	ops := map[execution.Op]execution.Availability{}
	for _, op := range execution.Ops {
		ops[op] = execution.Availability{Reason: "Auth documents do not offer " + string(op) + "."}
	}
	ops[execution.OpLaunch] = execution.Availability{Available: true}
	return execution.Capabilities{Operations: ops}, nil
}

func (f *authFake) Workspaces(context.Context) ([]execution.WorkspaceInfo, error) {
	f.count("Workspaces")
	if f.failWorkspaces {
		return nil, execution.ErrUnavailable
	}
	return []execution.WorkspaceInfo{{ID: authProject, Title: "Repo", WorkspaceRoot: authRoot}}, nil
}

func (f *authFake) observation(ref execution.SessionRef) execution.Observation {
	now := time.Now().UTC()
	return execution.Observation{Session: ref, Project: authProject, Title: "Document", State: "running", Active: true, CreatedAt: now, UpdatedAt: now}
}

func (f *authFake) Observe(_ context.Context, ref execution.SessionRef) (execution.Observation, error) {
	f.count("Observe")
	return f.observation(ref), nil
}

func (f *authFake) Attention(context.Context) ([]execution.SessionRef, error) {
	f.count("Attention")
	return nil, nil
}

func (f *authFake) Launch(ctx context.Context, in execution.Intent, cp execution.Checkpoint, save execution.SaveCheckpoint) (execution.Observation, error) {
	f.count("Launch")
	f.mu.Lock()
	f.cps = append(f.cps, cp)
	f.mu.Unlock()
	if f.preSaveErr != nil {
		return execution.Observation{}, f.preSaveErr
	}
	session := "doc:" + in.RequestID
	if cp.Version == 0 {
		if f.beforeSave != nil {
			f.beforeSave()
		}
		raw, _ := json.Marshal(map[string]string{"session": session})
		if err := save(ctx, execution.Checkpoint{Version: 1, Data: raw}); err != nil {
			return execution.Observation{}, err
		}
		f.mu.Lock()
		f.effects++
		f.mu.Unlock()
	}
	if f.afterDispatch != nil {
		f.afterDispatch()
	}
	if f.secondSave {
		raw, _ := json.Marshal(map[string]any{"session": session, "started": true})
		if err := save(ctx, execution.Checkpoint{Version: 2, Data: raw}); err != nil {
			return execution.Observation{}, err
		}
	}
	if f.launchErr != nil {
		return execution.Observation{}, f.launchErr
	}
	return f.observation(execution.SessionRef{ConnectionID: in.ConnectionID, ExternalSessionID: session}), nil
}

func (f *authFake) Stop(context.Context, execution.SessionRef) error {
	f.count("Stop")
	return nil
}

func (f *authFake) effectCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.effects
}

// markedFake is authFake on a correlated harness.
type markedFake struct{ *authFake }

func (f markedFake) Correlate(context.Context, execution.Intent) (execution.Observation, error) {
	f.count("Correlate")
	return execution.Observation{}, execution.ErrNotFound
}

// gate is the test's connection use evaluator (auth.Service.StartAccess).
type gate struct {
	use    atomic.Pointer[db.Usable]
	agents atomic.Int64 // evaluations for an agent credential
}

func (g *gate) allow(ids ...int64) {
	u := db.UsableConnections(ids...)
	g.use.Store(&u)
}

func (g *gate) revoke() { g.allow() }

func (g *gate) evaluate(context.Context, db.ResourceTx) (db.Usable, error) {
	return *g.use.Load(), nil
}

func (g *gate) access(_, _ int64, agent bool) db.ConnectionUse {
	if agent {
		g.agents.Add(1)
	}
	return g.evaluate
}

type authEnv struct {
	pool  *sqlite.DB
	store *db.Store
	fake  *authFake
	eng   *engine.Engine
	gate  *gate
	team  int64
	owner int64
	bob   int64
	red   int64
	conn  int64
	task  db.Task
}

var authNow = time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)

// newAuthEnv is a store with a remote machine registered in the default
// team (owner user 1), a connection of kind on it, member Bob, one project
// bound to the connection's workspace and one backlog task on it.
// claimed false keeps the installation personal. The gate allows the
// connection; StartAccess is wired when access is true.
func newAuthEnv(t *testing.T, kind string, claimed, access bool) *authEnv {
	t.Helper()
	ctx := t.Context()
	var d dbtest.DB
	e := &authEnv{pool: d.Reset(t), fake: newAuthFake(), gate: &gate{}, owner: db.DefaultUser}
	e.store = db.NewStore(e.pool)
	if claimed {
		claimAuthInstallation(t, e.store)
	}
	if err := e.store.ReadAccess(ctx, func(r store.Access) error {
		team, err := r.DefaultTeam(ctx)
		e.team = team.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if claimed {
		if err := e.store.WriteAccess(ctx, func(r store.Access) error {
			var err error
			if e.bob, err = r.InsertMember(ctx, store.AccountInput{DisplayName: "Bob", Email: "bob@example.test"}); err != nil {
				return err
			}
			_, err = r.PutMembership(ctx, store.TeamMembership{TeamID: e.team, UserID: e.bob, Role: store.TeamMember, Status: store.MembershipActive}, authNow)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	p, err := e.store.CreatePairing(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	g, err := e.store.RedeemJoin(ctx, db.JoinRequest{Code: p.Code, Label: "worker", Version: "1.2.3"})
	if err != nil {
		t.Fatal(err)
	}
	if claimed {
		if err := e.pool.Write(ctx, func(tx store.Tx) error { return tx.Scopes().SetRegistration(ctx, g.MachineID, e.team, e.owner) }); err != nil {
			t.Fatal(err)
		}
	}
	sw, err := e.store.SwitchInstance(ctx, g.MachineID, harness.Descriptor{Kind: kind}, "auth-"+kind, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	e.conn = sw.New
	project, err := e.store.InsertProject(ctx, db.Project{Title: "Repo", Bindings: []db.ProjectBinding{{ConnectionID: e.conn, ExternalProjectID: authProject, Workspace: authRoot}}})
	if err != nil {
		t.Fatal(err)
	}
	if e.task, err = e.store.CreateTask(ctx, db.NewTask{ProjectID: project.ID, ConnectionID: e.conn, Title: "Write", Prompt: "Keep this intent", ExecutionConfig: &execution.Config{}}); err != nil {
		t.Fatal(err)
	}
	if e.task.WorkspacePin == nil {
		t.Fatalf("task has no workspace pin: %+v", e.task)
	}
	var adapter execution.Adapter = e.fake
	if kind == authMarkedKind {
		adapter = markedFake{e.fake}
	}
	e.eng = engine.NewWithAdapters(e.store, authHarnesses, map[int64]execution.Adapter{e.conn: adapter}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	e.gate.allow(e.conn)
	if access {
		e.eng.Coordinator.StartAccess = e.gate.access
	}
	return e
}

// claimAuthInstallation claims a shared installation for user 1, as
// storetest claimTeams does.
func claimAuthInstallation(t *testing.T, s *db.Store) {
	t.Helper()
	ctx := t.Context()
	shared := true
	setup := store.TokenDigest{0xfe}
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		if _, err := db.ConfigureAccessTx(ctx, r, &shared); err != nil {
			return err
		}
		if _, err := r.InsertGrant(ctx, setup, store.AuthGrant{Purpose: store.GrantSetup, CreatedAt: authNow, ExpiresAt: authNow.Add(time.Hour)}); err != nil {
			return err
		}
		_, err := db.ClaimInstallationTx(ctx, r, setup, store.AccountInput{DisplayName: "Owner", Email: "owner@example.test"}, "verifier", authNow)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// otherTeam is a second team with Bob as a member.
func (e *authEnv) otherTeam(t *testing.T) int64 {
	t.Helper()
	ctx := t.Context()
	var id int64
	if err := e.store.WriteAccess(ctx, func(r store.Access) error {
		team, err := r.InsertTeam(ctx, "Red", authNow)
		if err != nil {
			return err
		}
		id = team.ID
		_, err = r.PutMembership(ctx, store.TeamMembership{TeamID: id, UserID: e.bob, Role: store.TeamMember, Status: store.MembershipActive}, authNow)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

// as is a request context of account in the env's team, with the gate
// bound as the request's connection use.
func (e *authEnv) as(ctx context.Context, account int64, agent bool) context.Context {
	return db.WithConnectionUse(db.WithWorkViewer(ctx, db.WorkViewer{TeamID: e.team, AccountID: account, Agent: agent}), e.gate.evaluate)
}

// state is the task's state and its current attempt, read unrestricted.
func (e *authEnv) state(t *testing.T) (db.Task, db.Attempt, bool) {
	t.Helper()
	ctx := context.Background()
	task, err := e.store.GetTask(ctx, e.task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if task.LaunchAttempt == 0 {
		return task, db.Attempt{}, false
	}
	a, err := e.store.Attempt(ctx, task.ID, task.LaunchAttempt)
	if errors.Is(err, db.ErrNotFound) {
		return task, db.Attempt{}, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return task, a, true
}

// due clears every attempt's backoff so ReconcileLaunch resumes now.
func (e *authEnv) due(t *testing.T) {
	t.Helper()
	if _, err := e.pool.ExecContext(t.Context(), "UPDATE execution_attempts SET retry_at=NULL"); err != nil {
		t.Fatal(err)
	}
}

// reconcile runs background reconciliation (no viewer) of the task.
func (e *authEnv) reconcile(t *testing.T) error {
	t.Helper()
	e.due(t)
	ctx := context.Background()
	task, err := e.store.GetTask(ctx, e.task.ID)
	if err != nil {
		t.Fatal(err)
	}
	return e.eng.Coordinator.ReconcileLaunch(ctx, task)
}

func requireDenied(t *testing.T, err error) {
	t.Helper()
	var denied *db.ForbiddenError
	if !errors.Is(err, db.ErrStartDenied) || !errors.As(err, &denied) || denied.Code != db.StartDestinationUnavailable {
		t.Fatalf("err = %v, want %s", err, db.StartDestinationUnavailable)
	}
}

func sameCalls(t *testing.T, before, after map[string]int) {
	t.Helper()
	for k, v := range after {
		if before[k] != v {
			t.Fatalf("adapter calls changed: before %v, after %v", before, after)
		}
	}
}

// A caller who may not use the destination is refused before any
// inventory or adapter call: nothing is claimed or recorded.
func TestStartAuthorizationDeniedCallerTouchesNoAdapter(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, e *authEnv)
		ctx   func(e *authEnv, ctx context.Context) context.Context
	}{
		{"no grant", func(_ *testing.T, e *authEnv) { e.gate.revoke() }, func(e *authEnv, ctx context.Context) context.Context { return e.as(ctx, e.bob, false) }},
		{"agent without grant", func(_ *testing.T, e *authEnv) { e.gate.revoke() }, func(e *authEnv, ctx context.Context) context.Context { return e.as(ctx, e.bob, true) }},
		// Bob's membership in another team: the evaluator still answers
		// the connection as usable, but neither the work nor the
		// destination is in the request's team.
		{"other team", func(t *testing.T, e *authEnv) { e.red = e.otherTeam(t) }, func(e *authEnv, ctx context.Context) context.Context {
			return db.WithConnectionUse(db.WithWorkViewer(ctx, db.WorkViewer{TeamID: e.red, AccountID: e.bob}), e.gate.evaluate)
		}},
		{"unattended", func(*testing.T, *authEnv) {}, func(_ *authEnv, ctx context.Context) context.Context { return ctx }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newAuthEnv(t, authKind, true, true)
			tc.setup(t, e)
			before := e.fake.snapshot()
			_, err := e.eng.Coordinator.StartTask(tc.ctx(e, t.Context()), e.task.ID)
			if tc.name == "other team" {
				// Work of another team reads as absent.
				if !errors.Is(err, db.ErrNotFound) {
					t.Fatalf("err = %v, want not found", err)
				}
			} else {
				requireDenied(t, err)
			}
			sameCalls(t, before, e.fake.snapshot())
			if n := e.fake.n("Health") + e.fake.n("Workspaces") + e.fake.n("Features") + e.fake.n("Launch"); n != 0 {
				t.Fatalf("adapter calls = %v", e.fake.snapshot())
			}
			task, _, attempt := e.state(t)
			if task.State != db.StateBacklog || attempt {
				t.Fatalf("task %s, attempt %v", task.State, attempt)
			}
		})
	}
}

// An allowed caller launches once; the attempt pins the verified team,
// initiator and initiator kind.
func TestStartAuthorizationAllowedPinsIdentity(t *testing.T) {
	for _, tc := range []struct {
		name  string
		agent bool
		bob   bool
		kind  string
	}{
		{"owner user", false, false, db.InitiatorUser},
		{"member user", false, true, db.InitiatorUser},
		{"member agent", true, true, db.InitiatorAgent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newAuthEnv(t, authKind, true, true)
			account := e.owner
			if tc.bob {
				account = e.bob
			}
			got, err := e.eng.Coordinator.StartTask(e.as(t.Context(), account, tc.agent), e.task.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.State != db.StateRunning || e.fake.n("Launch") != 1 || e.fake.effectCount() != 1 {
				t.Fatalf("task %s, calls %v, effects %d", got.State, e.fake.snapshot(), e.fake.effectCount())
			}
			_, a, ok := e.state(t)
			if !ok || a.Identity == nil {
				t.Fatalf("attempt %+v (found %v) has no identity", a, ok)
			}
			want := db.AttemptIdentity{TeamID: e.team, InitiatorUserID: account, Kind: tc.kind}
			if *a.Identity != want {
				t.Fatalf("identity = %+v, want %+v", *a.Identity, want)
			}
			if tc.agent && e.gate.agents.Load() == 0 {
				t.Fatal("agent start was not evaluated with the agent's own rights")
			}
		})
	}
}

// Access revoked after the claim but before the dispatch approval: the
// save is refused, nothing is dispatched and the task returns to backlog.
func TestStartAuthorizationRevokedBeforeDispatch(t *testing.T) {
	e := newAuthEnv(t, authKind, true, true)
	e.fake.beforeSave = e.gate.revoke
	got, err := e.eng.Coordinator.StartTask(e.as(t.Context(), e.bob, false), e.task.ID)
	requireDenied(t, err)
	if e.fake.effectCount() != 0 {
		t.Fatalf("effect ran after a refused save: %d", e.fake.effectCount())
	}
	if e.fake.n("Launch") != 1 {
		t.Fatalf("Launch retried after a refused save: %v", e.fake.snapshot())
	}
	task, a, ok := e.state(t)
	if got.State != db.StateBacklog || task.State != db.StateBacklog || !ok || a.Phase != "rejected" || a.Error != db.ErrStartDenied.Msg {
		t.Fatalf("returned %s, task %s, attempt %+v", got.State, task.State, a)
	}
	if a.Checkpoint.Version != 0 {
		t.Fatalf("refused checkpoint was saved: %+v", a.Checkpoint)
	}
}

// Access revoked after the first checkpoint (dispatch may have happened):
// the attempt stays unconfirmed with its evidence, and recovery never
// launches again while denied. Restored access resumes from the saved
// checkpoint without a second dispatch.
func TestStartAuthorizationRevokedAfterDispatch(t *testing.T) {
	e := newAuthEnv(t, authKind, true, true)
	e.fake.afterDispatch = e.gate.revoke
	e.fake.secondSave = true
	got, err := e.eng.Coordinator.StartTask(e.as(t.Context(), e.bob, false), e.task.ID)
	requireDenied(t, err)
	task, a, ok := e.state(t)
	if got.State != db.StateLaunching || task.State != db.StateLaunching || !ok || a.Phase != "unconfirmed" || a.Checkpoint.Version != 1 {
		t.Fatalf("returned %s, task %s, attempt %+v", got.State, task.State, a)
	}
	if e.fake.n("Launch") != 1 || e.fake.effectCount() != 1 {
		t.Fatalf("calls %v, effects %d", e.fake.snapshot(), e.fake.effectCount())
	}

	e.fake.afterDispatch, e.fake.secondSave = nil, false
	before := e.fake.snapshot()
	requireDenied(t, e.reconcile(t))
	sameCalls(t, before, e.fake.snapshot())
	task, a, _ = e.state(t)
	if task.State != db.StateLaunching || a.Phase != "unconfirmed" || a.Checkpoint.Version != 1 {
		t.Fatalf("denied reconcile changed the attempt: task %s, attempt %+v", task.State, a)
	}

	e.gate.allow(e.conn)
	if err := e.reconcile(t); err != nil {
		t.Fatal(err)
	}
	task, _, _ = e.state(t)
	if task.State != db.StateRunning || e.fake.n("Launch") != 2 || e.fake.effectCount() != 1 {
		t.Fatalf("task %s, calls %v, effects %d", task.State, e.fake.snapshot(), e.fake.effectCount())
	}
	if last := e.fake.cps[len(e.fake.cps)-1]; last.Version != 1 {
		t.Fatalf("resumed from checkpoint %+v, want the saved one", last)
	}
}

// On a correlated harness, a dispatched attempt whose access was revoked is
// only correlated, never launched again.
func TestStartAuthorizationRevokedAfterDispatchCorrelated(t *testing.T) {
	e := newAuthEnv(t, authMarkedKind, true, true)
	e.fake.launchErr = errors.New("acknowledgement lost")
	if _, err := e.eng.Coordinator.StartTask(e.as(t.Context(), e.bob, false), e.task.ID); err == nil {
		t.Fatal("lost acknowledgement launched")
	}
	task, a, _ := e.state(t)
	if task.State != db.StateLaunching || a.Phase != "unconfirmed" || e.fake.n("Launch") != 1 {
		t.Fatalf("task %s, attempt %+v, calls %v", task.State, a, e.fake.snapshot())
	}
	e.gate.revoke()
	_ = e.reconcile(t)
	if e.fake.n("Launch") != 1 || e.fake.n("Correlate") != 1 {
		t.Fatalf("denied correlated recovery calls = %v", e.fake.snapshot())
	}
	task, a, _ = e.state(t)
	if task.State != db.StateLaunching || a.Phase != "unconfirmed" {
		t.Fatalf("task %s, attempt %+v", task.State, a)
	}
}

// A stale retry of an attempt that never reached dispatch (prepared with
// its intent, the launch interrupted) is rejected to backlog by background
// reconciliation once access is gone, without any Launch call.
func TestStartAuthorizationStalePreparedRetry(t *testing.T) {
	e := newAuthEnv(t, authKind, true, true)
	// Inventory succeeds; the dispatch's workspace verification fails, so
	// the attempt stays prepared with its intent.
	e.fake.onFeatures = func() { e.fake.failWorkspaces = true }
	if _, err := e.eng.Coordinator.StartTask(e.as(t.Context(), e.bob, false), e.task.ID); err == nil {
		t.Fatal("interrupted launch succeeded")
	}
	task, a, ok := e.state(t)
	if task.State != db.StateLaunching || !ok || a.Phase != "prepared" || a.Intent == nil || e.fake.n("Launch") != 0 {
		t.Fatalf("task %s, attempt %+v, calls %v", task.State, a, e.fake.snapshot())
	}
	e.fake.onFeatures, e.fake.failWorkspaces = nil, false
	e.gate.revoke()
	before := e.fake.snapshot()
	requireDenied(t, e.reconcile(t))
	sameCalls(t, before, e.fake.snapshot())
	task, a, _ = e.state(t)
	if task.State != db.StateBacklog || a.Phase != "rejected" || e.fake.n("Launch") != 0 {
		t.Fatalf("task %s, attempt %+v, calls %v", task.State, a, e.fake.snapshot())
	}
}

// A queued retry after a transient Launch failure is never launched again
// once access is gone.
func TestStartAuthorizationQueuedRetryAfterTransientFailure(t *testing.T) {
	e := newAuthEnv(t, authKind, true, true)
	e.fake.preSaveErr = errors.New("harness busy")
	if _, err := e.eng.Coordinator.StartTask(e.as(t.Context(), e.bob, false), e.task.ID); err == nil {
		t.Fatal("transient failure launched")
	}
	task, _, _ := e.state(t)
	if task.State != db.StateLaunching || e.fake.effectCount() != 0 {
		t.Fatalf("task %s, effects %d", task.State, e.fake.effectCount())
	}
	e.fake.preSaveErr = nil
	e.gate.revoke()
	launches := e.fake.n("Launch")
	requireDenied(t, e.reconcile(t))
	if e.fake.n("Launch") != launches || e.fake.effectCount() != 0 {
		t.Fatalf("denied retry launched: calls %v, effects %d", e.fake.snapshot(), e.fake.effectCount())
	}
}

// Another account's request never resumes a launch it did not start; the
// initiator's own request does.
func TestStartAuthorizationOtherRequestCannotResume(t *testing.T) {
	e := newAuthEnv(t, authKind, true, true)
	e.fake.launchErr = errors.New("acknowledgement lost")
	if _, err := e.eng.Coordinator.StartTask(e.as(t.Context(), e.owner, false), e.task.ID); err == nil {
		t.Fatal("lost acknowledgement launched")
	}
	e.fake.launchErr = nil
	e.due(t)
	before := e.fake.snapshot()
	for _, agent := range []bool{false, true} {
		_, err := e.eng.Coordinator.StartTask(e.as(t.Context(), e.bob, agent), e.task.ID)
		var conflict *db.ConflictError
		if !errors.As(err, &conflict) || conflict.Code != "launch_in_progress" {
			t.Fatalf("agent %v: err = %v, want launch_in_progress", agent, err)
		}
	}
	sameCalls(t, before, e.fake.snapshot())
	task, a, _ := e.state(t)
	if task.State != db.StateLaunching || a.Identity == nil || a.Identity.InitiatorUserID != e.owner {
		t.Fatalf("task %s, attempt %+v", task.State, a)
	}
	got, err := e.eng.Coordinator.StartTask(e.as(t.Context(), e.owner, false), e.task.ID)
	if err != nil || got.State != db.StateRunning {
		t.Fatalf("initiator resume: %s %v", got.State, err)
	}
}

// Legacy servers (no StartAccess, Teams off) check and record nothing,
// even on a claimed installation whose evaluator would deny.
func TestStartAuthorizationLegacyUnchanged(t *testing.T) {
	e := newAuthEnv(t, authKind, true, false)
	e.gate.revoke()
	got, err := e.eng.Coordinator.StartTask(t.Context(), e.task.ID)
	if err != nil || got.State != db.StateRunning || e.fake.n("Launch") != 1 {
		t.Fatalf("legacy start: %s %v, calls %v", got.State, err, e.fake.snapshot())
	}
	if _, a, ok := e.state(t); !ok || a.Identity != nil {
		t.Fatalf("legacy attempt %+v pinned an identity", a)
	}
}

// A personal installation is unrestricted: a start with StartAccess wired
// launches without pinning an identity, whatever the evaluator says.
func TestStartAuthorizationPersonalUnrestricted(t *testing.T) {
	e := newAuthEnv(t, authKind, false, true)
	e.gate.revoke()
	got, err := e.eng.Coordinator.StartTask(e.as(t.Context(), e.owner, false), e.task.ID)
	if err != nil || got.State != db.StateRunning || e.fake.n("Launch") != 1 {
		t.Fatalf("personal start: %s %v, calls %v", got.State, err, e.fake.snapshot())
	}
	if _, a, ok := e.state(t); !ok || a.Identity != nil {
		t.Fatalf("personal attempt %+v pinned an identity", a)
	}
}
