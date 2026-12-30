package coordinator_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/coordinator"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/engine"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
)

// Auto machine (docs/execution.md "Auto machine", ADR 0040): Stage picks an
// Auto task's machine as it starts.

// fixedFleet offers the same machines for every task.
type fixedFleet struct{ machines []coordinator.Candidate }

func (f *fixedFleet) Candidates(_ context.Context, _ db.Task, use func([]int64) (db.Usable, error)) ([]coordinator.Candidate, []string, error) {
	var ids []int64
	for _, c := range f.machines {
		ids = append(ids, c.Connection)
	}
	allowed, err := use(ids)
	var can []coordinator.Candidate
	for _, c := range f.machines {
		if allowed.Has(c.Connection) {
			can = append(can, c)
		}
	}
	return can, nil, err
}

func (f *fixedFleet) Fit(_ context.Context, t db.Task, c coordinator.Candidate) (db.Placement, error) {
	return db.Placement{Connection: c.Connection, WorkspaceID: c.Workspace, Config: *t.ExecutionConfig}, nil
}

func (f *fixedFleet) Discovery(context.Context, int64, int64, string) string { return "" }

func (f *fixedFleet) limit(n int) {
	for i := range f.machines {
		f.machines[i].RunLimit = &n
	}
}

// twoMachines adds a second machine with the project and offers both.
func (e *authEnv) twoMachines(t *testing.T) (*fixedFleet, int64) {
	t.Helper()
	ctx := t.Context()
	p, err := e.store.CreatePairing(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	g, err := e.store.RedeemJoin(ctx, db.JoinRequest{Code: p.Code, Label: "second", Version: "1.2.3"})
	if err != nil {
		t.Fatal(err)
	}
	sw, err := e.store.SwitchInstance(ctx, g.MachineID, harness.Descriptor{Kind: authKind}, "auth-second", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.InsertProject(ctx, db.Project{Title: "Repo on second", Bindings: []db.ProjectBinding{{ConnectionID: sw.New, ExternalProjectID: authProject, Workspace: authRoot}}}); err != nil {
		t.Fatal(err)
	}
	e.eng = engine.NewWithAdapters(e.store, authHarnesses, map[int64]execution.Adapter{e.conn: e.fake, sw.New: e.fake}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	f := &fixedFleet{}
	for label, connection := range map[string]int64{"first": e.conn, "second": sw.New} {
		m, err := e.store.ConnectionMachine(connection)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := e.eng.Discovery.RefreshInventory(ctx, connection); err != nil {
			t.Fatal(err)
		}
		ws, _, err := e.store.WorkspaceCatalog(ctx, connection)
		if err != nil || len(ws) != 1 {
			t.Fatalf("workspaces of %s: %+v %v", label, ws, err)
		}
		f.machines = append(f.machines, coordinator.Candidate{Machine: m, Label: label, Connection: connection, Workspace: ws[0].WorkspaceID})
	}
	e.eng.Coordinator.SetFleet(f)
	return f, sw.New
}

// auto are n Auto tasks planned on the first machine, needing needs.
func (e *authEnv) auto(t *testing.T, n int, needs ...int64) []int64 {
	t.Helper()
	ids := make([]int64, n)
	for i := range ids {
		task, err := e.store.CreateTask(t.Context(), db.NewTask{ProjectID: e.task.ProjectID, ConnectionID: e.conn, BindingID: e.task.BindingID,
			Title: fmt.Sprintf("auto %d", i), Prompt: "p", ExecutionConfig: &execution.Config{}, AutoMachine: true, Needs: needs})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = task.ID
	}
	return ids
}

func (e *authEnv) runsOn(t *testing.T, connection int64) int {
	t.Helper()
	m, err := e.store.ConnectionMachine(connection)
	if err != nil {
		t.Fatal(err)
	}
	n, err := e.store.ActiveRunCount(t.Context(), m)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// A batch started at once spreads over the machines instead of piling on the
// one that was free when it began.
func TestAutoStartsSpread(t *testing.T) {
	e := newAuthEnv(t, authKind, false, false)
	_, second := e.twoMachines(t)
	for _, r := range e.eng.Coordinator.StartTasks(t.Context(), e.auto(t, 4)) {
		if r.Err != nil {
			t.Fatal(r.Err)
		}
	}
	e.eng.Coordinator.WaitDispatches()
	if a, b := e.runsOn(t, e.conn), e.runsOn(t, second); a != 2 || b != 2 {
		t.Fatalf("%d runs on the first machine and %d on the second, want 2 and 2", a, b)
	}
}

// Stage's own starts never pass a machine's limit, even in parallel. The rest
// wait, say why and start as soon as a run ends.
func TestAutoWaitsWhileMachinesAreBusy(t *testing.T) {
	e := newAuthEnv(t, authKind, false, false)
	fleet, second := e.twoMachines(t)
	fleet.limit(1)
	waiting := e.auto(t, 4, e.task.ID)
	_, r, _ := e.blockedRelease(t, execution.Config{Model: "retired-model"})
	reconciled(t, r)
	if a, b := e.runsOn(t, e.conn), e.runsOn(t, second); a != 1 || b != 1 {
		t.Fatalf("%d and %d runs, want the limit of 1 on each", a, b)
	}
	var started, blocked []int64
	for _, id := range waiting {
		if task := e.getTask(t, id); task.State == db.StateBacklog {
			if b := wantBlock(t, task, db.BlockMachinesBusy); !strings.Contains(b.Reason, "1 of 1 runs") {
				t.Fatalf("reason %q does not say why", b.Reason)
			}
			blocked = append(blocked, id)
		} else {
			started = append(started, id)
		}
	}
	if len(started) != 2 || len(blocked) != 2 {
		t.Fatalf("started %v, waiting %v", started, blocked)
	}
	reconciled(t, r)
	e.want(t, db.StateBacklog, blocked...)

	if _, err := e.store.TransitionTask(t.Context(), db.Transition{TaskID: started[0], To: db.StateDone}); err != nil {
		t.Fatal(err)
	}
	reconciled(t, r) // inside the backoff
	if n := e.runsOn(t, e.conn) + e.runsOn(t, second); n != 2 {
		t.Fatalf("%d runs after one ended, want 2", n)
	}
}

// A machine that is loaded takes no Auto task while another is free, and a
// person's start goes ahead when none is.
func TestAutoSkipsLoadedMachines(t *testing.T) {
	e := newAuthEnv(t, authKind, false, false)
	fleet, second := e.twoMachines(t)
	for i := range fleet.machines {
		if fleet.machines[i].Connection == e.conn {
			fleet.machines[i].Loaded = "CPU full, keeping up"
		}
	}
	ids := e.auto(t, 2)
	for _, id := range ids {
		if _, err := e.eng.Coordinator.StartTask(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.runsOn(t, second); n != 2 {
		t.Fatalf("%d runs on the free machine, want 2", n)
	}
	if task := e.getTask(t, ids[0]); task.Connection() != second || !task.AutoMachine {
		t.Fatalf("task on connection %d (auto %v), want it to say where it runs", task.Connection(), task.AutoMachine)
	}
	fleet.limit(1)
	if _, err := e.eng.Coordinator.StartTask(t.Context(), e.auto(t, 1)[0]); err != nil {
		t.Fatalf("a person's start on busy machines: %v", err)
	}
	if n := e.runsOn(t, e.conn); n != 1 {
		t.Fatalf("%d runs on the machine with the fewest, want 1", n)
	}
}

// A limit holds back Auto only: a task pinned to the machine starts.
func TestRunLimitLeavesPinnedTasks(t *testing.T) {
	e := newAuthEnv(t, authKind, false, false)
	fleet, _ := e.twoMachines(t)
	fleet.limit(1)
	for _, id := range e.tasks(t, 2) {
		if _, err := e.eng.Coordinator.StartTask(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.runsOn(t, e.conn); n != 2 {
		t.Fatalf("%d runs, want both pinned tasks", n)
	}
}

func TestAutoWithNoMachine(t *testing.T) {
	e := newAuthEnv(t, authKind, false, false)
	e.eng.Coordinator.SetFleet(&fixedFleet{})
	id := e.auto(t, 1)[0]
	var conflict *db.ConflictError
	if _, err := e.eng.Coordinator.StartTask(t.Context(), id); !errors.As(err, &conflict) || conflict.Code != db.BlockNoMachine {
		t.Fatalf("start with no machine: %v", err)
	}
	e.want(t, db.StateBacklog, id)
}
