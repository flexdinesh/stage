package db

import (
	"context"
	"errors"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db/sqlite"
	"github.com/flexdinesh/stage/server/internal/db/sqlite/sqlitetest"

	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/t3"
)

func connectionActive(t *testing.T, s *Store, id int64) bool {
	t.Helper()
	active, err := s.ConnectionActive(id)
	if err != nil {
		t.Fatal(err)
	}
	return active
}

func connectionMachine(t *testing.T, s *Store, id int64) int64 {
	t.Helper()
	machine, err := s.ConnectionMachine(id)
	if err != nil {
		t.Fatal(err)
	}
	return machine
}

func foreignKeyViolations(t *testing.T, pool *sqlite.DB) int {
	t.Helper()
	rows, err := pool.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		n++
	}
	return n
}

// Migration 0012: connections gain identity, label, active and retirement:
// each takes its instance's identity (T3 environment, verified OpenCode
// address); one active connection per harness; data stays on it.
func seedV0012ConnectionIdentity(t *testing.T, pool *sqlite.DB) {
	mustExec(t, pool, `INSERT INTO harness_connections(id,harness,auto_complete) VALUES(2,'opencode',0)`)
	mustExec(t, pool, `UPDATE t3_connection SET environment_id='env-a',token='keep'`)
	mustExec(t, pool, `UPDATE opencode_settings SET endpoint='http://oc:4096',verified_endpoint='http://oc:4096'`)
	mustExec(t, pool, `INSERT INTO projects(id,t3_project_id,title,workspace_root,source) VALUES(1,'p','P','/w','app')`)
	mustExec(t, pool, `INSERT INTO project_bindings(project_id,connection_id,external_project_id,workspace) VALUES(1,1,'p','/w'),(1,2,'oc','/w')`)
	mustExec(t, pool, `INSERT INTO session_identities(id,connection_id,external_id) VALUES(5,1,'thread'),(6,2,'ses_x')`)
	mustExec(t, pool, `INSERT INTO tasks(id,project_id,title,prompt,state,session_id,connection_id,launch_attempt) VALUES(1,1,'t3','p','running',5,1,1),(2,1,'oc','p','running',6,2,1)`)
	mustExec(t, pool, `INSERT INTO shared_paths(connection_id,harness_root,stage_root) VALUES(2,'/srv','/home')`)
}

func checkV0012ConnectionIdentity(t *testing.T, pool *sqlite.DB) {
	if n := foreignKeyViolations(t, pool); n != 0 {
		t.Fatalf("%d foreign key violations", n)
	}
	wantRows(t, pool, `SELECT id,harness,identity,label,active,retired_at,auto_complete FROM harness_connections ORDER BY id`,
		"1|t3|env-a|env-a|1|NULL|1", "2|opencode|http://oc:4096|http://oc:4096|1|NULL|0")
	wantRows(t, pool, `SELECT id,connection_id,session_id FROM tasks ORDER BY id`, "1|1|5", "2|2|6")
	wantRows(t, pool, `SELECT connection_id,external_project_id FROM project_bindings ORDER BY connection_id`, "1|p", "2|oc")
	wantRows(t, pool, `SELECT connection_id,harness_root,stage_root FROM shared_paths`, "2|/srv|/home")
	wantRows(t, pool, `SELECT token FROM t3_connection`, "keep")
	// Only one active connection per harness.
	mustFail(t, pool, "second active T3 connection", `INSERT INTO harness_connections(harness) VALUES('t3')`)
	// New AUTOINCREMENT ids never reuse an old one.
	var next int64
	if err := pool.QueryRow(`INSERT INTO harness_connections(harness,active,retired_at) VALUES('t3',0,stage_now()) RETURNING id`).Scan(&next); err != nil || next <= 2 {
		t.Fatalf("next id %d %v", next, err)
	}
}

// After 0012, the store reads connections, settings and tasks on their
// instance at the latest schema.
func TestConnectionIdentityMigrationKeepsDataOnTheCurrentInstance(t *testing.T) {
	pool := openUnmigrated(t)
	migrateTo(t, pool, 11)
	seedV0012ConnectionIdentity(t, pool)
	migrateTo(t, pool, sqlite.MaxVersion()) // the store reads the latest schema
	if n := foreignKeyViolations(t, pool); n != 0 {
		t.Fatalf("%d foreign key violations", n)
	}
	s := NewStore(pool)
	ctx := context.Background()
	cs, err := s.Connections(ctx)
	if err != nil || len(cs) != 2 {
		t.Fatalf("connections %+v %v", cs, err)
	}
	if c := cs[0]; c.ID != 1 || c.Harness != "t3" || !c.Active || c.Label != "env-a" || c.Tasks != 1 || c.Bindings != 1 {
		t.Fatalf("t3 %+v", c)
	}
	if c := cs[1]; c.ID != 2 || c.Harness != "opencode" || !c.Active || c.AutoComplete || c.Label != "http://oc:4096" {
		t.Fatalf("opencode %+v", c)
	}
	t3ID, env, err := s.ActiveConnectionIdentity(ctx, LocalMachine, "t3")
	if err != nil || t3ID != 1 || env != "env-a" {
		t.Fatalf("t3 connection %d %q %v", t3ID, env, err)
	}
	if ocID, verified, err := s.ActiveConnectionIdentity(ctx, LocalMachine, "opencode"); err != nil || ocID != 2 || verified != "http://oc:4096" {
		t.Fatalf("opencode connection %d %q %v", ocID, verified, err)
	}
	task, err := s.GetTask(ctx, 2)
	if err != nil || task.Connection() != 2 || task.HarnessKind() != "opencode" || !task.ConnectionActive || task.Session == nil || task.Session.ExternalSessionID != "ses_x" {
		t.Fatalf("task %+v %v", task, err)
	}
}

func connectionStore(t *testing.T) (*Store, context.Context, *sqlite.DB) {
	t.Helper()
	pool := openUnmigrated(t)
	migrateTo(t, pool, sqlite.MaxVersion())
	sqlitetest.SeedT3Connection(t, pool)
	return NewStore(pool), context.Background(), pool
}

func projectWithBinding(t *testing.T, s *Store, connection int64, workspace string) int64 {
	t.Helper()
	p, err := s.InsertProject(context.Background(), Project{Title: workspace, Bindings: []ProjectBinding{{ConnectionID: connection, ExternalProjectID: "p" + workspace, Workspace: workspace}}})
	if err != nil {
		t.Fatal(err)
	}
	return p.ID
}

func TestSwitchInstanceRetiresAndRevivesWithoutRetargetingWork(t *testing.T) {
	s, ctx, pool := connectionStore(t)
	first := s.ActiveID(LocalMachine, "t3")
	// First pairing stamps the connection in place.
	if sw, err := s.SwitchInstance(ctx, LocalMachine, t3.Descriptor, "env-a", "box a", 0); err != nil || sw.Changed || s.ActiveID(LocalMachine, "t3") != first {
		t.Fatalf("stamp %+v %v", sw, err)
	}
	project := projectWithBinding(t, s, first, "/w/a")
	workspace := execution.WorkspaceInfo{ID: "p/w/a", WorkspaceRoot: "/w/a"}
	if _, err := s.RefreshWorkspaces(ctx, first, []execution.WorkspaceInfo{workspace}); err != nil {
		t.Fatal(err)
	}
	backlog, err := s.CreateTask(ctx, NewTask{ProjectID: project, Title: "queued", Prompt: "p", ConnectionID: first})
	if err != nil {
		t.Fatal(err)
	}
	ranTask(t, pool, project, first, "running", "thread-a")
	schedule, err := s.CreateSchedule(ctx, NewSchedule{ProjectID: project, Title: "nightly", Prompt: "p", Cron: "0 3 * * *", Tz: "UTC", ConnectionID: first})
	if err != nil {
		t.Fatal(err)
	}
	pin := &execution.Config{Model: `["claude","m"]`, Options: []execution.ModelOption{{ID: "effort", Value: execution.StringValue("high")}}}
	if _, err := s.SetNewTaskConfig(ctx, first, pin); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetDefaultConnection(ctx, &first); err != nil {
		t.Fatal(err)
	}

	sw, err := s.SwitchInstance(ctx, LocalMachine, t3.Descriptor, "env-b", "box b", 0)
	if err != nil || !sw.Changed || sw.Revived || sw.Old != first || sw.New == first {
		t.Fatalf("replace %+v %v", sw, err)
	}
	second := sw.New
	// The replacement takes over new-task options and the default.
	if c, _ := s.GetHarnessConnection(ctx, second); c.NewTaskConfig == nil || c.NewTaskConfig.Model != pin.Model || len(c.NewTaskConfig.Options) != 1 {
		t.Fatalf("pin not carried: %+v", c.NewTaskConfig)
	}
	if p, _ := s.GetPreferences(ctx); p.DefaultConnectionID == nil || *p.DefaultConnectionID != second {
		t.Fatalf("default not carried: %v", p.DefaultConnectionID)
	}
	if _, err := s.SetDefaultConnection(ctx, &first); err == nil {
		t.Fatal("replaced connection accepted as the default")
	}
	if s.ActiveID(LocalMachine, "t3") != second || connectionActive(t, s, first) || s.Harness(first) != "t3" {
		t.Fatalf("active %d", s.ActiveID(LocalMachine, "t3"))
	}
	ran, err := s.TaskBySession(ctx, SessionRef{ConnectionID: first, ExternalSessionID: "thread-a"})
	if err != nil || ran.Connection() != first || ran.ConnectionActive || ran.ConnectionLabel != "box a" || ran.State != StateRunning {
		t.Fatalf("launched task %+v %v", ran, err)
	}
	if got, err := s.GetTask(ctx, backlog.ID); err != nil || got.Connection() != first || got.ConnectionActive || got.WorkspaceID != backlog.WorkspaceID {
		t.Fatalf("task after replacement: %+v, %v", got, err)
	}
	if got, err := s.GetSchedule(ctx, schedule.ID); err != nil || got.Connection() != first || got.WorkspaceID != schedule.WorkspaceID {
		t.Fatalf("schedule after replacement: %+v, %v", got, err)
	}
	// The binding stays on the replaced connection: nothing is bound to env-b.
	p, _ := s.GetProject(ctx, project)
	if len(p.Bindings) != 1 || p.Bindings[0].ConnectionID != first || p.Bindings[0].ConnectionActive || p.Bindings[0].ConnectionLabel != "box a" {
		t.Fatalf("bindings %+v", p.Bindings)
	}
	// New work never lands on a replaced connection.
	var conflict *ConflictError
	if _, err := s.BindProject(ctx, ProjectBinding{ProjectID: project, ConnectionID: first, ExternalProjectID: "x", Workspace: "/x"}); !errors.As(err, &conflict) || conflict.Code != "connection_retired" {
		t.Fatalf("bind on replaced: %v", err)
	}
	if _, err := s.CreateTask(ctx, NewTask{ProjectID: project, Title: "t", Prompt: "p", ConnectionID: first}); !errors.As(err, &conflict) || conflict.Code != "connection_retired" {
		t.Fatalf("task on replaced: %v", err)
	}

	// env-a comes back with its original work. The unused env-b is removed.
	sw, err = s.SwitchInstance(ctx, LocalMachine, t3.Descriptor, "env-a", "box a", 0)
	if err != nil || !sw.Revived || sw.New != first || sw.Old != second {
		t.Fatalf("revive %+v %v", sw, err)
	}
	if got, err := s.GetTask(ctx, backlog.ID); err != nil || got.Connection() != first || !got.ConnectionActive || got.WorkspaceID != backlog.WorkspaceID {
		t.Fatalf("task after revival: %+v, %v", got, err)
	}
	if _, err := s.GetHarnessConnection(ctx, second); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty connection kept: %v", err)
	}
	// The default follows the revived connection, which keeps its own pin.
	if p, _ := s.GetPreferences(ctx); p.DefaultConnectionID == nil || *p.DefaultConnectionID != first {
		t.Fatalf("default after revive: %v", p.DefaultConnectionID)
	}
	if c, _ := s.GetHarnessConnection(ctx, first); c.NewTaskConfig == nil || c.NewTaskConfig.Model != pin.Model {
		t.Fatalf("revived pin %+v", c.NewTaskConfig)
	}
	if foreignKeyViolations(t, pool) != 0 {
		t.Fatal("foreign key violations")
	}
	if p, _ := s.GetProject(ctx, project); !p.Bindings[0].ConnectionActive {
		t.Fatal("revived binding inactive")
	}
}

// A connection's Stage defaults resolve once, at creation: omitted configs
// take them, explicit choices win (an empty config asks for the harness
// defaults), and existing tasks and schedule spawns keep their stored config.
func TestNewTaskDefaultsResolveAtCreation(t *testing.T) {
	s, ctx, _ := connectionStore(t)
	first := s.ActiveID(LocalMachine, "t3")
	project := projectWithBinding(t, s, first, "/w/a")
	create := func(title string, cfg *execution.Config) Task {
		tk, err := s.CreateTask(ctx, NewTask{ProjectID: project, Title: title, Prompt: "p", ConnectionID: first, ExecutionConfig: cfg})
		if err != nil {
			t.Fatal(err)
		}
		return tk
	}
	opt := func(c *execution.Config, id string) (string, bool) {
		v, ok := c.Lookup(id)
		return v.Str, ok
	}

	before, err := s.CreateTask(ctx, NewTask{ProjectID: project, Title: "before", Prompt: "p", ConnectionID: first})
	if err != nil {
		t.Fatal(err)
	}
	pin := &execution.Config{Model: `["claude","m"]`, Options: []execution.ModelOption{
		{ID: "effort", Value: execution.StringValue("high")},
		{ID: "other", Value: execution.StringValue("x")},
	}}
	if _, err := s.SetNewTaskConfig(ctx, first, pin); err != nil {
		t.Fatal(err)
	}

	// Omitted: the defaults wholesale. Existing work is not rewritten.
	if tk := create("omitted", nil); tk.ExecutionConfig == nil || tk.ExecutionConfig.Model != pin.Model || len(tk.ExecutionConfig.Options) != 2 {
		t.Fatalf("omitted %+v", tk.ExecutionConfig)
	}
	if tk, err := s.GetTask(ctx, before.ID); err != nil || tk.ExecutionConfig.Model != "" || len(tk.ExecutionConfig.Options) != 0 {
		t.Fatalf("existing task rewritten %+v %v", tk.ExecutionConfig, err)
	}
	// Explicit empty: the harness defaults.
	if tk := create("empty", &execution.Config{}); tk.ExecutionConfig.Model != "" || len(tk.ExecutionConfig.Options) != 0 {
		t.Fatalf("empty %+v", tk.ExecutionConfig)
	}
	// Effort only: the default model, the chosen effort, the other defaults.
	effortOnly := &execution.Config{Options: []execution.ModelOption{{ID: "effort", Value: execution.StringValue("low")}}}
	if tk := create("effort", effortOnly); tk.ExecutionConfig.Model != pin.Model || len(tk.ExecutionConfig.Options) != 2 {
		t.Fatalf("effort-only %+v", tk.ExecutionConfig)
	} else if v, ok := opt(tk.ExecutionConfig, "effort"); !ok || v != "low" {
		t.Fatalf("effort-only effort %q %v", v, ok)
	} else if v, ok := opt(tk.ExecutionConfig, "other"); !ok || v != "x" {
		t.Fatalf("effort-only other %q %v", v, ok)
	}
	if effortOnly.Model != "" || len(effortOnly.Options) != 1 {
		t.Fatalf("caller config mutated %+v", effortOnly)
	}
	// Permission only: still the default model and options, its permission kept.
	if tk := create("permission", &execution.Config{Permission: "auto"}); tk.ExecutionConfig.Model != pin.Model || tk.ExecutionConfig.Permission != "auto" || len(tk.ExecutionConfig.Options) != 2 {
		t.Fatalf("permission-only %+v", tk.ExecutionConfig)
	}
	// An explicit model wins outright: no default options merge in.
	if tk := create("model", &execution.Config{Model: "other-model"}); tk.ExecutionConfig.Model != "other-model" || len(tk.ExecutionConfig.Options) != 0 {
		t.Fatalf("explicit model %+v", tk.ExecutionConfig)
	}

	// Schedules resolve the same way, once; spawns copy the stored config.
	workspace := execution.WorkspaceInfo{ID: "p/w/a", WorkspaceRoot: "/w/a"}
	if _, err := s.RefreshWorkspaces(ctx, first, []execution.WorkspaceInfo{workspace}); err != nil {
		t.Fatal(err)
	}
	sc, err := s.CreateSchedule(ctx, NewSchedule{ProjectID: project, Title: "nightly", Prompt: "p", Cron: "0 3 * * *", Tz: "UTC", ConnectionID: first})
	if err != nil || sc.ExecutionConfig == nil || sc.ExecutionConfig.Model != pin.Model {
		t.Fatalf("schedule %+v %v", sc.ExecutionConfig, err)
	}
	scEmpty, err := s.CreateSchedule(ctx, NewSchedule{ProjectID: project, Title: "plain", Prompt: "p", Cron: "0 3 * * *", Tz: "UTC", ConnectionID: first, ExecutionConfig: &execution.Config{}})
	if err != nil || scEmpty.ExecutionConfig.Model != "" {
		t.Fatalf("empty schedule %+v %v", scEmpty.ExecutionConfig, err)
	}
	if spawned, err := s.RunScheduleNow(ctx, scEmpty.ID); err != nil || spawned.ExecutionConfig.Model != "" || len(spawned.ExecutionConfig.Options) != 0 {
		t.Fatalf("spawn from empty schedule %+v %v", spawned.ExecutionConfig, err)
	}
	if spawned, err := s.RunScheduleNow(ctx, sc.ID); err != nil || spawned.ExecutionConfig.Model != pin.Model || len(spawned.ExecutionConfig.Options) != 2 {
		t.Fatalf("spawn from defaults schedule %+v %v", spawned.ExecutionConfig, err)
	}

	// Clearing the defaults leaves new work on the harness defaults.
	if _, err := s.SetNewTaskConfig(ctx, first, nil); err != nil {
		t.Fatal(err)
	}
	if tk := create("cleared", nil); tk.ExecutionConfig.Model != "" || len(tk.ExecutionConfig.Options) != 0 {
		t.Fatalf("cleared %+v", tk.ExecutionConfig)
	}
}

func TestStableInstanceRevivesWithNoActiveConnection(t *testing.T) {
	s, ctx, _ := connectionStore(t)
	first, err := s.SwitchInstance(ctx, LocalMachine, t3.Descriptor, "env-a", "box", 0)
	if err != nil {
		t.Fatal(err)
	}
	project := projectWithBinding(t, s, first.New, "/w/retired")
	if err := s.RetireConnection(ctx, first.New, 0); err != nil {
		t.Fatal(err)
	}
	if s.ActiveID(LocalMachine, t3.Kind) != 0 {
		t.Fatal("the connection was not retired")
	}
	returned, err := s.SwitchInstance(ctx, LocalMachine, t3.Descriptor, "env-a", "box", 0)
	if err != nil || returned.Old != 0 || returned.New != first.New || !returned.Revived {
		t.Fatalf("return to retired instance: %+v %v", returned, err)
	}
	p, err := s.GetProject(ctx, project)
	if err != nil || len(p.Bindings) != 1 || !p.Bindings[0].ConnectionActive {
		t.Fatalf("binding after revival: %+v %v", p.Bindings, err)
	}
}

func TestForgetConnection(t *testing.T) {
	s, ctx, pool := connectionStore(t)
	first := s.ActiveID(LocalMachine, "t3")
	if _, err := s.SwitchInstance(ctx, LocalMachine, t3.Descriptor, "env-a", "box a", 0); err != nil {
		t.Fatal(err)
	}
	project := projectWithBinding(t, s, first, "/w/a")
	ranTask(t, pool, project, first, "done", "thread-a")
	mustExec(t, pool, `INSERT INTO workspace_declines(connection_id,identity_key) VALUES($1,'external:old')`, first)
	var conflict *ConflictError
	if err := s.ForgetConnection(ctx, first); !errors.As(err, &conflict) {
		t.Fatalf("forgot the active connection: %v", err)
	}
	sw, err := s.SwitchInstance(ctx, LocalMachine, t3.Descriptor, "env-b", "box b", 0)
	if err != nil || !sw.Changed {
		t.Fatal(sw, err)
	}
	if err := s.ForgetConnection(ctx, first); err != nil {
		t.Fatal(err)
	}
	c, err := s.GetHarnessConnection(ctx, first)
	if err != nil || c.ForgottenAt == nil || c.Active || c.Label != "box a" || c.Bindings != 0 {
		t.Fatalf("forgotten %+v %v", c, err)
	}
	// History stays; the task still names its connection.
	task, err := s.TaskBySession(ctx, SessionRef{ConnectionID: first, ExternalSessionID: "thread-a"})
	if err != nil || task.ConnectionLabel != "box a" || task.ConnectionActive {
		t.Fatalf("task %+v %v", task, err)
	}
	var declines int
	if err := pool.QueryRow(`SELECT count(*) FROM workspace_declines WHERE connection_id=$1`, first).Scan(&declines); err != nil || declines != 0 {
		t.Fatalf("workspace declines %d %v", declines, err)
	}
	if err := s.ForgetConnection(ctx, first); !errors.Is(err, ErrNotFound) {
		t.Fatalf("forgot twice: %v", err)
	}
	// Pairing env-a again starts a new connection: forgotten is final.
	sw, err = s.SwitchInstance(ctx, LocalMachine, t3.Descriptor, "env-a", "box a", 0)
	if err != nil || sw.Revived || sw.New == first {
		t.Fatalf("forgotten revived %+v %v", sw, err)
	}
	// Forgetting removes a retired connection once only its binding remains.
	empty := sw.New
	projectWithBinding(t, s, empty, "/w/b")
	if _, err := s.SwitchInstance(ctx, LocalMachine, t3.Descriptor, "env-c", "box c", 0); err != nil {
		t.Fatal(err)
	}
	if err := s.ForgetConnection(ctx, empty); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetHarnessConnection(ctx, empty); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unreferenced connection kept: %v", err)
	}
	if n := foreignKeyViolations(t, pool); n != 0 {
		t.Fatalf("%d foreign key violations", n)
	}
}

func TestMovedConnectionsRetireOntoTheirReplacement(t *testing.T) {
	s, ctx, pool := connectionStore(t)
	mustExec(t, pool, `INSERT INTO machines(id,label) VALUES(2,'worker')`)
	old := s.ActiveID(LocalMachine, "t3")
	if _, err := s.SwitchInstance(ctx, LocalMachine, t3.Descriptor, "env-a", "box", 0); err != nil {
		t.Fatal(err)
	}
	sw, err := s.SwitchInstance(ctx, 2, t3.Descriptor, "env-a", "box", 0)
	if err != nil || sw.New == old {
		t.Fatal(sw, err)
	}
	moved := sw.New
	// Another identity on the worker's OpenCode never pairs with anything.
	if _, err := s.SwitchInstance(ctx, 2, harness.Descriptor{Kind: "opencode", Name: "OpenCode", Sessions: harness.SessionsMachine}, "http://oc", "oc", 0); err != nil {
		t.Fatal(err)
	}
	moves, err := s.MovedConnections(ctx)
	if err != nil || len(moves) != 2 || moves[0] != (Move{Old: old, New: moved}) || moves[1] != (Move{Old: moved, New: old}) {
		t.Fatalf("moves %+v %v", moves, err)
	}
	project := projectWithBinding(t, s, old, "/w/a")
	ranTask(t, pool, project, old, "done", "thread-a")
	workspace := execution.WorkspaceInfo{ID: "p/w/a", WorkspaceRoot: "/w/a"}
	for _, conn := range []int64{old, moved} {
		if _, err := s.RefreshWorkspaces(ctx, conn, []execution.WorkspaceInfo{workspace}); err != nil {
			t.Fatal(err)
		}
	}
	backlog, err := s.CreateTask(ctx, NewTask{ProjectID: project, ConnectionID: old, Title: "planned", Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetDefaultConnection(ctx, &old); err != nil {
		t.Fatal(err)
	}
	var conflict *ConflictError
	if err := s.RetireConnection(ctx, old, old); !errors.As(err, &conflict) {
		t.Fatalf("retired onto itself: %v", err)
	}
	if err := s.RetireConnection(ctx, old, moved); err != nil {
		t.Fatal(err)
	}
	c, err := s.GetHarnessConnection(ctx, old)
	if err != nil || c.Active || c.RetiredAt == nil || c.ForgottenAt != nil || c.Tasks != 2 || c.Bindings != 1 {
		t.Fatalf("retired %+v %v", c, err)
	}
	if got, err := s.GetTask(ctx, backlog.ID); err != nil || got.Connection() != old || got.ConnectionActive || got.WorkspaceID != backlog.WorkspaceID {
		t.Fatalf("task after move: %+v, %v", got, err)
	}
	selector := WorkspaceID(moved, workspace.ID, workspace.WorkspaceRoot)
	got, err := s.UpdateTask(ctx, backlog.ID, TaskPatch{
		ConnectionID:    Optional[int64]{Set: true, V: moved},
		WorkspaceID:     Optional[string]{Set: true, V: selector},
		ExecutionConfig: Optional[execution.Config]{Set: true},
	})
	if err != nil || got.Connection() != moved || !got.ConnectionActive || got.WorkspaceID != selector {
		t.Fatalf("task after reselecting: %+v, %v", got, err)
	}
	if p, err := s.GetPreferences(ctx); err != nil || p.DefaultConnectionID == nil || *p.DefaultConnectionID != moved {
		t.Fatalf("default %+v %v", p, err)
	}
	if moves, err := s.MovedConnections(ctx); err != nil || len(moves) != 0 {
		t.Fatalf("moves after retiring %+v %v", moves, err)
	}
	if err := s.RetireConnection(ctx, old, moved); !errors.As(err, &conflict) {
		t.Fatalf("retired twice: %v", err)
	}
	if s.ActiveID(LocalMachine, "t3") != 0 {
		t.Fatalf("local T3 still active: %d", s.ActiveID(LocalMachine, "t3"))
	}
	if n := foreignKeyViolations(t, pool); n != 0 {
		t.Fatalf("%d foreign key violations", n)
	}
}

func TestRetireAndForgetLetsGoOfADisconnectedConnection(t *testing.T) {
	s, ctx, pool := connectionStore(t)
	used := s.ActiveID(LocalMachine, "t3")
	if _, err := s.SwitchInstance(ctx, LocalMachine, t3.Descriptor, "env-a", "box", 0); err != nil {
		t.Fatal(err)
	}
	project := projectWithBinding(t, s, used, "/w/a")
	ranTask(t, pool, project, used, "done", "thread-a")
	if _, err := s.SetDefaultConnection(ctx, &used); err != nil {
		t.Fatal(err)
	}
	if err := s.RetireAndForget(ctx, used); err != nil {
		t.Fatal(err)
	}
	c, err := s.GetHarnessConnection(ctx, used)
	if err != nil || c.Active || c.ForgottenAt == nil || c.Bindings != 0 || c.Tasks != 1 {
		t.Fatalf("forgotten %+v %v", c, err)
	}
	if p, err := s.GetPreferences(ctx); err != nil || p.DefaultConnectionID != nil {
		t.Fatalf("default %+v %v", p, err)
	}
	if err := s.RetireAndForget(ctx, used); !errors.Is(err, ErrNotFound) {
		t.Fatalf("forgot twice: %v", err)
	}
	// An empty disconnected connection is deleted outright.
	sw, err := s.SwitchInstance(ctx, LocalMachine, harness.Descriptor{Kind: "opencode", Name: "OpenCode", Sessions: harness.SessionsMachine}, "http://oc", "oc", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RetireAndForget(ctx, sw.New); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetHarnessConnection(ctx, sw.New); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty connection kept: %v", err)
	}
	if n := foreignKeyViolations(t, pool); n != 0 {
		t.Fatalf("%d foreign key violations", n)
	}
}

// ranTask inserts a task that launched as session external on connection.
func ranTask(t *testing.T, pool *sqlite.DB, project, connection int64, state, external string) {
	t.Helper()
	mustExec(t, pool, `INSERT INTO session_identities(connection_id,external_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, connection, external)
	mustExec(t, pool, `INSERT INTO tasks(project_id,title,prompt,state,connection_id,session_id)
 VALUES($1,'ran','p',$2,$3,(SELECT id FROM session_identities WHERE connection_id=$3 AND external_id=$4))`, project, state, connection, external)
}
