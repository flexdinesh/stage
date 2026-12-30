package api

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
)

type fakeConn struct {
	machine int64
	harness string
}

// fakeTargets is a targetWorld over fixed connections, inventories and
// capabilities.
type fakeTargets struct {
	conns     map[int64]fakeConn
	offline   map[int64]bool // machines
	inventory map[int64]map[int64][]string
	caps      map[int64]execution.Capabilities
}

func (f fakeTargets) machineOf(id int64) (int64, error)         { return f.conns[id].machine, nil }
func (f fakeTargets) machines(context.Context) ([]int64, error) { return []int64{1, 2}, nil }
func (f fakeTargets) harnessOf(id int64) string                 { return f.conns[id].harness }
func (f fakeTargets) activeConnection(machine int64, harness string) (int64, error) {
	for id, c := range f.conns {
		if c.machine == machine && c.harness == harness {
			return id, nil
		}
	}
	return 0, nil
}
func (f fakeTargets) usable(context.Context, int64) error { return nil }
func (f fakeTargets) machineLabel(_ context.Context, m int64) string {
	return map[int64]string{1: "laptop", 2: "studio"}[m]
}
func (f fakeTargets) harnessName(kind string) string {
	return map[string]string{"alpha": "Alpha", "beta": "Beta"}[kind]
}
func (f fakeTargets) workspaces(_ context.Context, c, project int64) ([]string, error) {
	return f.inventory[c][project], nil
}
func (f fakeTargets) capabilities(_ context.Context, c int64, _ string) (execution.Capabilities, bool, error) {
	if f.offline[f.conns[c].machine] {
		return execution.Capabilities{}, false, nil
	}
	return f.caps[c], true, nil
}

func available(id string) execution.Choice {
	return execution.Choice{ID: id, Availability: execution.Availability{Available: true}}
}

func choiceOption(id string, values ...string) execution.Option {
	o := execution.Option{ID: id, Kind: execution.OptionChoice}
	for _, v := range values {
		o.Values = append(o.Values, execution.StringValue(v))
	}
	return o
}

// Connections: 1 alpha@laptop, 2 beta@laptop, 3 alpha@studio, 4 beta@studio.
// Alpha's model "a1" takes effort (low|high); beta's "b1" takes reasoning
// (low|max) and "b0" none; both offer "shared" with effort low|high.
func targetFixture() fakeTargets {
	alpha := execution.Capabilities{
		Permissions: []execution.Choice{available("ask")},
		Models: []execution.Model{
			{Choice: available("a1"), Options: []execution.Option{choiceOption("effort", "low", "high")}},
			{Choice: available("shared"), Options: []execution.Option{choiceOption("effort", "low", "high")}},
		},
	}
	beta := execution.Capabilities{
		Permissions: []execution.Choice{available("ask")},
		Models: []execution.Model{
			{Choice: available("b1"), Options: []execution.Option{choiceOption("reasoning", "low", "max")}},
			{Choice: available("b0")},
			{Choice: available("shared"), Options: []execution.Option{choiceOption("effort", "low", "high")}},
		},
	}
	return fakeTargets{
		conns:   map[int64]fakeConn{1: {1, "alpha"}, 2: {1, "beta"}, 3: {2, "alpha"}, 4: {2, "beta"}},
		offline: map[int64]bool{},
		inventory: map[int64]map[int64][]string{
			1: {10: {"ws_a10"}, 20: {"ws_a20"}}, 2: {10: {"ws_b10"}},
			3: {10: {"ws_c10"}, 20: {"ws_c20"}}, 4: {10: {"ws_d10"}, 20: {"ws_d20a", "ws_d20b"}},
		},
		caps: map[int64]execution.Capabilities{1: alpha, 2: beta, 3: alpha, 4: beta},
	}
}

func member(id, project, connection int64, workspace string, c execution.Config) db.Task {
	t := db.Task{ID: id, ProjectID: project, ProjectTitle: fmt.Sprintf("P%d", project), State: db.StateBacklog, WorkspaceID: workspace, ExecutionConfig: &c}
	if connection != 0 {
		t.ConnectionID = &connection
	}
	return t
}

func cfg(model string, options ...string) execution.Config {
	c := execution.Config{Model: model, Options: []execution.ModelOption{}, Permission: "ask"}
	for i := 0; i+1 < len(options); i += 2 {
		c.Options = append(c.Options, execution.ModelOption{ID: options[i], Value: execution.StringValue(options[i+1])})
	}
	return c
}

func ptr[T any](v T) *T { return &v }

func resolve(t *testing.T, w targetWorld, task db.Task, req treeTargetRequest) memberTarget {
	t.Helper()
	r, err := resolveMemberTarget(t.Context(), w, task, req)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func wantSkip(t *testing.T, r memberTarget, field string) targetSkip {
	t.Helper()
	if r.skip == nil || r.skip.Field != field {
		t.Fatalf("want skip %s, got %+v (skip %+v)", field, r, r.skip)
	}
	return *r.skip
}

func TestTargetMachineKeepsEachHarness(t *testing.T) {
	w := targetFixture()
	req := treeTargetRequest{MachineID: ptr(int64(2))}
	a := resolve(t, w, member(1, 10, 1, "ws_a10", cfg("a1", "effort", "high")), req)
	b := resolve(t, w, member(2, 10, 2, "ws_b10", cfg("b1", "reasoning", "max")), req)
	if a.skip != nil || !a.changed || a.connection != 3 || a.workspace != "ws_c10" || !sameConfig(a.config, cfg("a1", "effort", "high")) {
		t.Fatalf("alpha member %+v %+v", a, a.skip)
	}
	if b.skip != nil || !b.changed || b.connection != 4 || b.workspace != "ws_d10" || !sameConfig(b.config, cfg("b1", "reasoning", "max")) {
		t.Fatalf("beta member %+v %+v", b, b.skip)
	}
}

func TestTargetHarnessKeepsWhatIsValid(t *testing.T) {
	w := targetFixture()
	r := resolve(t, w, member(1, 10, 1, "ws_a10", cfg("shared", "effort", "high")), treeTargetRequest{Harness: ptr("beta")})
	if r.skip != nil || r.connection != 2 || r.workspace != "ws_b10" || !sameConfig(r.config, cfg("shared", "effort", "high")) {
		t.Fatalf("harness change %+v %+v", r, r.skip)
	}
	// A model the new harness lacks is a skip; the draft keeps the target.
	s := wantSkip(t, resolve(t, w, member(2, 10, 1, "ws_a10", cfg("a1", "effort", "high")), treeTargetRequest{Harness: ptr("beta")}), targetModel)
	if s.Draft.ConnectionID == nil || *s.Draft.ConnectionID != 2 || s.Draft.WorkspaceID == nil || *s.Draft.WorkspaceID != "ws_b10" || s.Draft.Model != "" || s.Draft.Effort != "" {
		t.Fatalf("model draft %+v", s.Draft)
	}
	// A carried effort the new model does not take is a skip.
	s = wantSkip(t, resolve(t, w, member(3, 10, 2, "ws_b10", cfg("shared", "effort", "high")), treeTargetRequest{Model: ptr("b1")}), targetEffort)
	if s.Draft.Model != "b1" || s.Draft.Effort != "" {
		t.Fatalf("effort draft %+v", s.Draft)
	}
	// A model with no effort drops a carried one.
	r = resolve(t, w, member(4, 10, 2, "ws_b10", cfg("b1", "reasoning", "max")), treeTargetRequest{Model: ptr("b0")})
	if r.skip != nil || !r.changed || !sameConfig(r.config, cfg("b0")) {
		t.Fatalf("no effort %+v %+v", r, r.skip)
	}
}

func TestTargetMissingHarnessOnMachine(t *testing.T) {
	w := targetFixture()
	delete(w.conns, 4)
	s := wantSkip(t, resolve(t, w, member(1, 10, 2, "ws_b10", cfg("b1")), treeTargetRequest{MachineID: ptr(int64(2))}), targetHarness)
	if s.Reason != "No Beta on studio." || s.Draft.MachineID == nil || *s.Draft.MachineID != 2 || s.Draft.Harness != nil || s.Draft.ConnectionID != nil || s.Draft.Model != "" {
		t.Fatalf("skip %+v", s)
	}
}

func TestTargetWorkspaceNeedsExactlyOne(t *testing.T) {
	w := targetFixture()
	// Beta on studio has two P20 workspaces; beta on laptop none.
	s := wantSkip(t, resolve(t, w, member(1, 20, 3, "ws_c20", cfg("")), treeTargetRequest{Harness: ptr("beta")}), targetWorkspace)
	if !strings.HasPrefix(s.Reason, "2 workspaces of P20") || s.Draft.ConnectionID == nil || *s.Draft.ConnectionID != 4 || s.Draft.WorkspaceID != nil {
		t.Fatalf("two %+v", s)
	}
	s = wantSkip(t, resolve(t, w, member(2, 20, 1, "ws_a20", cfg("")), treeTargetRequest{Harness: ptr("beta")}), targetWorkspace)
	if !strings.HasPrefix(s.Reason, "No workspace of P20") {
		t.Fatalf("none %+v", s)
	}
}

func TestTargetModelAndEffortRefused(t *testing.T) {
	w := targetFixture()
	s := wantSkip(t, resolve(t, w, member(1, 10, 1, "ws_a10", cfg("a1")), treeTargetRequest{Model: ptr("nope")}), targetModel)
	if !strings.Contains(s.Reason, "nope") || s.Draft.Model != "" {
		t.Fatalf("model %+v", s)
	}
	wantSkip(t, resolve(t, w, member(2, 10, 1, "ws_a10", cfg("a1")), treeTargetRequest{Effort: ptr("max")}), targetEffort)
	// An effort on a model with none is a skip, "" is not.
	wantSkip(t, resolve(t, w, member(3, 10, 2, "ws_b10", cfg("b0")), treeTargetRequest{Effort: ptr("low")}), targetEffort)
	if r := resolve(t, w, member(4, 10, 2, "ws_b10", cfg("b0")), treeTargetRequest{Effort: ptr("")}); r.skip != nil || r.changed {
		t.Fatalf("default effort %+v %+v", r, r.skip)
	}
	// The effort option is found by declaration: beta's is "reasoning".
	r := resolve(t, w, member(5, 10, 2, "ws_b10", cfg("b1", "reasoning", "low")), treeTargetRequest{Effort: ptr("max")})
	if r.skip != nil || !sameConfig(r.config, cfg("b1", "reasoning", "max")) {
		t.Fatalf("reasoning %+v %+v", r, r.skip)
	}
	r = resolve(t, w, member(6, 10, 2, "ws_b10", cfg("b1", "reasoning", "low")), treeTargetRequest{Effort: ptr("")})
	if r.skip != nil || !sameConfig(r.config, cfg("b1")) {
		t.Fatalf("effort cleared %+v %+v", r, r.skip)
	}
}

func TestTargetOfflineKeepsConfig(t *testing.T) {
	w := targetFixture()
	w.offline[2] = true
	saved := cfg("a1", "effort", "high", "unknown", "x")
	r := resolve(t, w, member(1, 10, 1, "ws_a10", saved), treeTargetRequest{MachineID: ptr(int64(2))})
	if r.skip != nil || r.connection != 3 || r.workspace != "ws_c10" || !sameConfig(r.config, saved) {
		t.Fatalf("offline %+v %+v", r, r.skip)
	}
	// An effort change offline uses the effort option read on the old connection.
	r = resolve(t, w, member(2, 10, 1, "ws_a10", saved), treeTargetRequest{MachineID: ptr(int64(2)), Effort: ptr("low")})
	if r.skip != nil || !sameConfig(r.config, cfg("a1", "effort", "low", "unknown", "x")) {
		t.Fatalf("offline effort %+v %+v", r, r.skip)
	}
	// Neither connection readable: the effort can't be placed.
	wantSkip(t, resolve(t, w, member(3, 10, 3, "ws_c10", saved), treeTargetRequest{Effort: ptr("low")}), targetEffort)
	// The old machine offline: the effort is read by the new connection's option.
	w.offline = map[int64]bool{1: true}
	r = resolve(t, w, member(5, 10, 1, "ws_a10", cfg("shared", "effort", "high")), treeTargetRequest{Harness: ptr("alpha"), MachineID: ptr(int64(2))})
	if r.skip != nil || r.connection != 3 || !sameConfig(r.config, cfg("shared", "effort", "high")) {
		t.Fatalf("old offline %+v %+v", r, r.skip)
	}
	w.offline = map[int64]bool{2: true}
	// A model is taken as given (checked at launch).
	r = resolve(t, w, member(4, 10, 3, "ws_c10", saved), treeTargetRequest{Model: ptr("whatever")})
	if r.skip != nil || r.config.Model != "whatever" || len(r.config.Options) != 2 {
		t.Fatalf("offline model %+v %+v", r, r.skip)
	}
}

func TestTargetMultiProjectAndNoHarness(t *testing.T) {
	w := targetFixture()
	req := treeTargetRequest{MachineID: ptr(int64(2))}
	a := resolve(t, w, member(1, 10, 1, "ws_a10", cfg("")), req)
	b := resolve(t, w, member(2, 20, 1, "ws_a20", cfg("")), req)
	if a.workspace != "ws_c10" || b.workspace != "ws_c20" {
		t.Fatalf("projects %+v %+v", a, b)
	}
	// No harness yet: both machine and harness must resolve.
	none := member(3, 10, 0, "", cfg(""))
	none.ExecutionConfig = nil
	s := wantSkip(t, resolve(t, w, none, req), targetHarness)
	if s.Draft.MachineID == nil || *s.Draft.MachineID != 2 {
		t.Fatalf("no harness draft %+v", s.Draft)
	}
	wantSkip(t, resolve(t, w, none, treeTargetRequest{Harness: ptr("alpha")}), targetMachine)
	r := resolve(t, w, none, treeTargetRequest{MachineID: ptr(int64(2)), Harness: ptr("alpha")})
	if r.skip != nil || r.connection != 3 || r.workspace != "ws_c10" || !r.changed {
		t.Fatalf("no harness resolved %+v %+v", r, r.skip)
	}
	// The same target is unchanged.
	if r := resolve(t, w, member(4, 10, 3, "ws_c10", cfg("a1")), req); r.skip != nil || r.changed {
		t.Fatalf("unchanged %+v", r)
	}
}

func TestApplyTreeTarget(t *testing.T) {
	w := targetFixture()
	running := member(2, 10, 1, "ws_a10", cfg("a1"))
	running.State = db.StateRunning
	racing := member(3, 10, 1, "ws_a10", cfg("a1"))
	members := []db.Task{member(1, 10, 1, "ws_a10", cfg("a1")), running, racing, member(4, 10, 3, "ws_c10", cfg("a1"))}
	started := map[int64]bool{}
	var saved []db.TaskPatch
	steps := targetSteps{
		reload: func(_ context.Context, id int64) (db.Task, error) {
			i := slices.IndexFunc(members, func(m db.Task) bool { return m.ID == id })
			t := members[i]
			if started[id] {
				t.State = db.StateLaunching
			}
			return t, nil
		},
		save: func(_ context.Context, current db.Task, p db.TaskPatch) error {
			if current.ID == racing.ID {
				started[racing.ID] = true
				return db.Conflict("task is launching: only the title is editable outside backlog")
			}
			saved = append(saved, p)
			return nil
		},
	}
	out, err := applyTreeTarget(t.Context(), w, steps, members, treeTargetRequest{MachineID: ptr(int64(2))})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(out.Updated, []int64{1}) || !slices.Equal(out.Unchanged, []int64{4}) || len(out.Skipped) != 1 {
		t.Fatalf("result %+v", out)
	}
	if s := out.Skipped[0]; s.TaskID != racing.ID || s.Field != targetState || s.Reason != "started" {
		t.Fatalf("race %+v", s)
	}
	if len(saved) != 1 || !saved[0].ConnectionID.Set || saved[0].ConnectionID.V != 3 || saved[0].WorkspaceID.V != "ws_c10" || !saved[0].ExecutionConfig.Set {
		t.Fatalf("patch %+v", saved)
	}
	// A save refused for another reason is a skip naming the asked field.
	steps.save = func(context.Context, db.Task, db.TaskPatch) error { return errors.New("boom") }
	out, err = applyTreeTarget(t.Context(), w, steps, members[:1], treeTargetRequest{MachineID: ptr(int64(2))})
	if err != nil || len(out.Skipped) != 1 || out.Skipped[0].Field != targetMachine || out.Skipped[0].Reason != "boom" {
		t.Fatalf("save error %+v %v", out, err)
	}
}

// Auto keeps what each member runs with and only gives up its machine: a
// chosen machine ends it, and an Auto member takes a harness another machine
// offers.
func TestResolveTargetAuto(t *testing.T) {
	w := targetFixture()
	delete(w.conns, 2) // no beta on the laptop
	pinned := member(1, 10, 1, "ws_a10", cfg("shared", "effort", "high"))
	auto := pinned
	auto.AutoMachine = true
	for _, tc := range []struct {
		name       string
		task       db.Task
		req        treeTargetRequest
		connection int64
		auto       bool
		changed    bool
	}{
		{"on", pinned, treeTargetRequest{AutoMachine: ptr(true)}, 1, true, true},
		{"already on", auto, treeTargetRequest{AutoMachine: ptr(true)}, 1, true, false},
		{"off stays where it is", auto, treeTargetRequest{AutoMachine: ptr(false)}, 1, false, true},
		{"a machine ends it", auto, treeTargetRequest{MachineID: ptr(int64(1))}, 1, false, true},
		{"effort keeps it", auto, treeTargetRequest{Effort: ptr("low")}, 1, true, true},
		{"a harness only another machine has", auto, treeTargetRequest{Harness: ptr("beta")}, 4, true, true},
	} {
		r, err := resolveTarget(t.Context(), w, tc.task, tc.req)
		if err != nil || r.skip != nil {
			t.Fatalf("%s: %+v %v", tc.name, r.skip, err)
		}
		if r.connection != tc.connection || r.auto != tc.auto || r.changed != tc.changed || r.config.Model != "shared" {
			t.Errorf("%s: %+v", tc.name, r)
		}
	}
	if r, err := resolveTarget(t.Context(), w, pinned, treeTargetRequest{Harness: ptr("beta")}); err != nil || r.skip == nil || r.skip.Field != targetHarness {
		t.Errorf("a pinned member left its machine for a harness: %+v %v", r, err)
	}
	if r, err := resolveTarget(t.Context(), w, member(2, 10, 0, "", execution.Config{}), treeTargetRequest{AutoMachine: ptr(true)}); err != nil || r.skip == nil || r.skip.Field != targetMachine {
		t.Errorf("Auto without a harness: %+v %v", r, err)
	}
}
