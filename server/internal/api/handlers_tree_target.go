package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// treeTargetRequest is POST /api/trees/{id}/target: the one run target
// dimension (or several) to change on every unstarted member. Model ""
// and effort "" are the harness default.
type treeTargetRequest struct {
	MachineID *int64 `json:"machineId"`
	// AutoMachine: Stage picks each member's machine when it starts (ADR
	// 0040). With a machineId it is false.
	AutoMachine *bool   `json:"autoMachine"`
	Harness     *string `json:"harness"`
	Model       *string `json:"model"`
	Effort      *string `json:"effort"`
}

// Target fields a skip names.
const (
	targetMachine   = "machine"
	targetHarness   = "harness"
	targetWorkspace = "workspace"
	targetModel     = "model"
	targetEffort    = "effort"
	targetState     = "state"
)

// targetDraft is the partial target a skipped member would have had: the
// skipped field and what depends on it are null ("" for model and effort).
type targetDraft struct {
	MachineID    *int64  `json:"machineId"`
	Harness      *string `json:"harness"`
	ConnectionID *int64  `json:"connectionId"`
	WorkspaceID  *string `json:"workspaceId"`
	Model        string  `json:"model"`
	Effort       string  `json:"effort"`
}

type targetSkip struct {
	TaskID int64       `json:"taskId"`
	Field  string      `json:"field"`
	Reason string      `json:"reason"`
	Draft  targetDraft `json:"draft"`
}

type treeTargetResult struct {
	Updated   []int64      `json:"updated"`
	Unchanged []int64      `json:"unchanged"`
	Skipped   []targetSkip `json:"skipped"`
}

// targetWorld is what resolving a member's target reads: connections,
// labels, workspace inventory and capabilities.
type targetWorld interface {
	machineOf(connection int64) (int64, error)
	harnessOf(connection int64) string
	// machines are the machines an Auto member can be planned on.
	machines(ctx context.Context) ([]int64, error)
	// activeConnection is the harness's active connection on the machine (0: none).
	activeConnection(machine int64, harness string) (int64, error)
	// usable refuses a connection new work can't be planned on.
	usable(ctx context.Context, connection int64) error
	machineLabel(ctx context.Context, machine int64) string
	harnessName(kind string) string
	// workspaces are the eligible workspaces of project on the connection.
	workspaces(ctx context.Context, connection, project int64) ([]string, error)
	// capabilities: readable is false when they can't be read now (the
	// machine is offline); err is a harness that failed to answer.
	capabilities(ctx context.Context, connection int64, workspace string) (caps execution.Capabilities, readable bool, err error)
}

// memberTarget is a member's resolved target: a skip, or the destination
// and config to save (changed false: it already has them).
type memberTarget struct {
	connection int64
	workspace  string
	config     execution.Config
	effort     string
	auto       bool
	changed    bool
	skip       *targetSkip
}

// resolveTarget is resolveMemberTarget with Auto (ADR 0040): it keeps the
// member's harness, model and effort, a chosen machine ends it, and an Auto
// member takes a harness or model any machine offers.
func resolveTarget(ctx context.Context, w targetWorld, t db.Task, req treeTargetRequest) (memberTarget, error) {
	auto := t.AutoMachine && req.MachineID == nil
	if req.AutoMachine != nil {
		auto = *req.AutoMachine
	}
	if auto && (t.Connection() == 0 || t.WorkspaceID == "") {
		return memberTarget{skip: &targetSkip{TaskID: t.ID, Field: targetMachine, Reason: "Choose a machine first: Auto takes the harness and model from it.", Draft: draftNow(w, t)}}, nil
	}
	r, err := resolveMemberTarget(ctx, w, t, req)
	if err != nil {
		return r, err
	}
	if auto && r.skip != nil {
		ms, err := w.machines(ctx)
		if err != nil {
			return r, err
		}
		for _, m := range ms {
			there := req
			there.MachineID = &m
			other, err := resolveMemberTarget(ctx, w, t, there)
			if err != nil {
				return r, err
			}
			if other.skip == nil {
				r = other
				break
			}
		}
	}
	r.auto = auto
	r.changed = r.changed || auto != t.AutoMachine
	return r, nil
}

// draftNow is t's target as it is.
func draftNow(w targetWorld, t db.Task) targetDraft {
	d := targetDraft{}
	if t.ExecutionConfig != nil {
		d.Model = t.ExecutionConfig.Model
	}
	if c := t.Connection(); c != 0 {
		harness := w.harnessOf(c)
		d.ConnectionID, d.Harness = &c, &harness
	}
	return d
}

// resolveMemberTarget resolves backlog task t's target after req: each
// dimension req leaves out stays when the target still takes it.
func resolveMemberTarget(ctx context.Context, w targetWorld, t db.Task, req treeTargetRequest) (memberTarget, error) {
	current := t.Connection()
	var machine int64
	harness := ""
	if current != 0 {
		var err error
		if machine, err = w.machineOf(current); err != nil {
			return memberTarget{}, err
		}
		harness = w.harnessOf(current)
	}
	saved := execution.Config{Options: []execution.ModelOption{}}
	if t.ExecutionConfig != nil {
		saved = *t.ExecutionConfig
	}
	// The effort the task has now, by the effort option of its current
	// model on its current connection (when those can be read).
	effortID, effort := "", ""
	if current != 0 {
		if caps, ok, err := w.capabilities(ctx, current, t.WorkspaceID); ok && err == nil {
			if o, has := caps.Effort(saved.Model); has {
				effortID, effort = o.ID, caps.EffortValue(saved, saved.Model)
			}
		}
	}
	savedEffort := effort
	if req.MachineID != nil {
		machine = *req.MachineID
	}
	if req.Harness != nil {
		harness = *req.Harness
	}
	model := saved.Model
	if req.Model != nil {
		model = *req.Model
	}
	if req.Effort != nil {
		effort = *req.Effort
	}
	d := targetDraft{Model: model, Effort: effort}
	if machine != 0 {
		d.MachineID = &machine
	}
	if harness != "" {
		d.Harness = &harness
	}
	skip := func(field, reason string) (memberTarget, error) {
		switch field {
		case targetMachine:
			d.MachineID, d.ConnectionID, d.WorkspaceID = nil, nil, nil
		case targetHarness:
			d.Harness, d.ConnectionID, d.WorkspaceID, d.Model, d.Effort = nil, nil, nil, "", ""
		case targetWorkspace:
			d.WorkspaceID = nil
		case targetModel:
			d.Model, d.Effort = "", ""
		case targetEffort:
			d.Effort = ""
		}
		return memberTarget{skip: &targetSkip{TaskID: t.ID, Field: field, Reason: reason, Draft: d}}, nil
	}
	if machine == 0 {
		return skip(targetMachine, "Choose a machine: the task has no harness yet.")
	}
	if harness == "" {
		return skip(targetHarness, "Choose a harness: the task has no harness yet.")
	}
	where := w.machineLabel(ctx, machine)
	name := w.harnessName(harness)
	connection, err := w.activeConnection(machine, harness)
	if err != nil {
		return memberTarget{}, err
	}
	if connection == 0 {
		return skip(targetHarness, fmt.Sprintf("No %s on %s.", name, where))
	}
	if err := w.usable(ctx, connection); err != nil {
		return skip(targetHarness, err.Error())
	}
	d.ConnectionID = &connection
	moved := connection != current
	workspace := t.WorkspaceID
	if moved {
		ids, err := w.workspaces(ctx, connection, t.ProjectID)
		if err != nil {
			return memberTarget{}, err
		}
		switch len(ids) {
		case 1:
			workspace = ids[0]
		case 0:
			return skip(targetWorkspace, fmt.Sprintf("No workspace of %s on %s on %s. Choose one.", t.ProjectTitle, name, where))
		default:
			return skip(targetWorkspace, fmt.Sprintf("%d workspaces of %s on %s on %s. Choose one.", len(ids), t.ProjectTitle, name, where))
		}
	}
	if workspace != "" {
		d.WorkspaceID = &workspace
	}
	if !moved && model == saved.Model && effort == savedEffort {
		return memberTarget{connection: connection, workspace: workspace, config: saved, effort: effort}, nil
	}
	caps, readable, err := w.capabilities(ctx, connection, workspace)
	if err != nil {
		return skip(targetHarness, fmt.Sprintf("%s on %s: %s", name, where, err))
	}
	if readable && effortID == "" {
		// The current connection could not be read: its effort is read by
		// the new connection's effort option for the saved model.
		if o, has := caps.Effort(saved.Model); has {
			effortID = o.ID
			if req.Effort == nil {
				effort = caps.EffortValue(saved, saved.Model)
				d.Effort = effort
			}
		}
	}
	next := saved
	if !readable {
		// Offline: the config stays as is and is checked at launch, as a
		// task edit's is; only the asked-for model and effort change.
		next.Model = model
		next.Options = slices.Clone(saved.Options)
		if effort != savedEffort {
			if effortID == "" {
				return skip(targetEffort, fmt.Sprintf("%s is offline: its %s options can't be read.", where, name))
			}
			next.Options = slices.DeleteFunc(next.Options, func(o execution.ModelOption) bool { return o.ID == effortID })
			if effort != "" {
				next.Options = append(next.Options, execution.ModelOption{ID: effortID, Value: execution.StringValue(effort)})
			}
		}
	} else {
		fit, err := caps.FitConfig(saved, model, effort, req.Effort != nil, effortID)
		var refused *execution.FitError
		switch {
		case errors.As(err, &refused):
			return skip(refused.Field, fmt.Sprintf("%s on %s: %s.", name, where, refused.Reason))
		case err != nil:
			return skip(targetHarness, fmt.Sprintf("%s on %s: %s", name, where, err))
		}
		next, effort = fit, caps.EffortValue(fit, model)
	}
	return memberTarget{
		connection: connection, workspace: workspace, config: next, effort: effort,
		changed: moved || workspace != t.WorkspaceID || !sameConfig(saved, next),
	}, nil
}

// sameConfig: the same model, permission, mode and options (in any order).
func sameConfig(a, b execution.Config) bool {
	if a.Model != b.Model || a.Permission != b.Permission || a.Mode != b.Mode || len(a.Options) != len(b.Options) {
		return false
	}
	for _, o := range a.Options {
		if !slices.Contains(b.Options, o) {
			return false
		}
	}
	return true
}

// targetSteps is how applyTreeTarget reads and saves a member.
type targetSteps struct {
	reload func(ctx context.Context, id int64) (db.Task, error)
	// save applies p to current (409 when it left backlog or its
	// destination changed since current was read).
	save func(ctx context.Context, current db.Task, p db.TaskPatch) error
}

// applyTreeTarget resolves and saves each backlog member, one at a time.
func applyTreeTarget(ctx context.Context, w targetWorld, steps targetSteps, members []db.Task, req treeTargetRequest) (treeTargetResult, error) {
	out := treeTargetResult{Updated: []int64{}, Unchanged: []int64{}, Skipped: []targetSkip{}}
	for _, m := range members {
		if m.State != db.StateBacklog || m.ClosedAt != nil {
			continue
		}
		t, err := steps.reload(ctx, m.ID)
		if errors.Is(err, db.ErrNotFound) {
			continue
		}
		if err != nil {
			return out, err
		}
		if t.State != db.StateBacklog || t.ClosedAt != nil {
			out.Skipped = append(out.Skipped, startedSkip(t))
			continue
		}
		r, err := resolveTarget(ctx, w, t, req)
		switch {
		case err != nil:
			return out, err
		case r.skip != nil:
			out.Skipped = append(out.Skipped, *r.skip)
			continue
		case !r.changed:
			out.Unchanged = append(out.Unchanged, t.ID)
			continue
		}
		p := db.TaskPatch{ExecutionConfig: db.Optional[execution.Config]{Set: true, V: r.config}, AutoMachine: db.Optional[bool]{Set: true, V: r.auto}}
		if r.connection != t.Connection() {
			p.ConnectionID = db.Optional[int64]{Set: true, V: r.connection}
		}
		if r.workspace != t.WorkspaceID {
			p.WorkspaceID = db.Optional[string]{Set: true, V: r.workspace}
		}
		if err := steps.save(ctx, t, p); err != nil {
			now, rerr := steps.reload(ctx, t.ID)
			if rerr == nil && (now.State != db.StateBacklog || now.ClosedAt != nil) {
				skipped := startedSkip(now)
				skipped.Draft = draftOf(w, r)
				out.Skipped = append(out.Skipped, skipped)
				continue
			}
			out.Skipped = append(out.Skipped, targetSkip{TaskID: t.ID, Field: requestField(req), Reason: err.Error(), Draft: draftOf(w, r)})
			continue
		}
		out.Updated = append(out.Updated, t.ID)
	}
	return out, nil
}

// startedSkip: the member left backlog (it launched, was claimed or
// closed) before its target was saved.
func startedSkip(t db.Task) targetSkip {
	return targetSkip{TaskID: t.ID, Field: targetState, Reason: "started", Draft: targetDraft{}}
}

// draftOf is a resolved target as a draft.
func draftOf(w targetWorld, r memberTarget) targetDraft {
	harness, connection := w.harnessOf(r.connection), r.connection
	d := targetDraft{Harness: &harness, ConnectionID: &connection, Model: r.config.Model, Effort: r.effort}
	if machine, err := w.machineOf(connection); err == nil {
		d.MachineID = &machine
	}
	if r.workspace != "" {
		d.WorkspaceID = &r.workspace
	}
	return d
}

// requestField is the first dimension req changes.
func requestField(req treeTargetRequest) string {
	switch {
	case req.MachineID != nil, req.AutoMachine != nil:
		return targetMachine
	case req.Harness != nil:
		return targetHarness
	case req.Model != nil:
		return targetModel
	default:
		return targetEffort
	}
}

// setTreeTarget: POST /api/trees/{id}/target {machineId?, autoMachine?,
// harness?, model?, effort?} changes one run target dimension on every backlog member,
// keeping the others the new target takes -> {updated, unchanged,
// skipped: [{taskId, field, reason, draft}]}.
func (s *server) setTreeTarget(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var req treeTargetRequest
	if err := decodeStrict(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	if req.MachineID == nil && req.AutoMachine == nil && req.Harness == nil && req.Model == nil && req.Effort == nil {
		return db.Invalid("set machineId, autoMachine, harness, model or effort")
	}
	if req.MachineID != nil && req.AutoMachine != nil && *req.AutoMachine {
		return db.Invalid("set machineId or autoMachine: Auto lets Stage pick the machine")
	}
	if req.MachineID != nil {
		if _, err := s.Store.GetMachineInfo(ctx, *req.MachineID); errors.Is(err, db.ErrNotFound) {
			return db.Invalid("unknown machine %d", *req.MachineID)
		} else if err != nil {
			return err
		}
	}
	if req.Harness != nil {
		if _, ok := s.registry().Lookup(*req.Harness); !ok {
			return db.Invalid("unknown harness %q", *req.Harness)
		}
	}
	tree, err := s.Store.GetTree(ctx, id)
	if err != nil {
		return err
	}
	if tree.Status != db.TreeOpen {
		return &db.ConflictError{Code: db.CodeFinished, Msg: fmt.Sprintf("Tree %d is %s. It accepts no changes. Reopen the tree first.", id, tree.Status)}
	}
	steps := targetSteps{
		reload: s.Store.GetTask,
		save: func(ctx context.Context, current db.Task, p db.TaskPatch) error {
			_, err := s.patchTask(ctx, current, p)
			return err
		},
	}
	// A connection the caller cannot use (#898) is a harness skip.
	use, err := s.Store.TeamConnectionUse(ctx)
	if err != nil {
		return err
	}
	out, err := applyTreeTarget(ctx, serverTargets{s: s, labels: map[int64]string{}, use: use}, steps, tree.Tasks, req)
	if err != nil {
		return err
	}
	if len(out.Updated) > 0 {
		s.treeChanged()
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// serverTargets is the server's targetWorld. use is the caller's
// connection use.
type serverTargets struct {
	s      *server
	labels map[int64]string
	use    db.Usable
}

// errTargetUnusable: the caller cannot use the target connection.
var errTargetUnusable = errors.New("You cannot use this connection. Choose one you can use.")

func (t serverTargets) machineOf(id int64) (int64, error) { return t.s.Store.ConnectionMachine(id) }
func (t serverTargets) machines(ctx context.Context) ([]int64, error) {
	ms, err := t.s.Store.ListMachines(ctx)
	ids := make([]int64, len(ms))
	for i, m := range ms {
		ids[i] = m.ID
	}
	return ids, err
}
func (t serverTargets) harnessOf(id int64) string { return t.s.Store.Harness(id) }
func (t serverTargets) activeConnection(machine int64, harness string) (int64, error) {
	return t.s.Store.CurrentActiveID(machine, harness)
}
func (t serverTargets) usable(ctx context.Context, id int64) error {
	if !t.use.Has(id) {
		return errTargetUnusable
	}
	return t.s.plannedConnection(ctx, id)
}
func (t serverTargets) harnessName(kind string) string { return t.s.registry().Name(kind) }

func (t serverTargets) machineLabel(ctx context.Context, machine int64) string {
	if label, ok := t.labels[machine]; ok {
		return label
	}
	label := "This computer"
	if m, err := t.s.Store.GetMachineInfo(ctx, machine); err == nil {
		label = cmp.Or(m.Label, label)
	}
	t.labels[machine] = label
	return label
}

func (t serverTargets) workspaces(ctx context.Context, connection, project int64) ([]string, error) {
	c, err := t.s.Store.GetHarnessConnection(ctx, connection)
	if err != nil {
		return nil, err
	}
	return t.s.projectWorkspaces(ctx, c, project)
}

func (t serverTargets) capabilities(ctx context.Context, connection int64, workspace string) (execution.Capabilities, bool, error) {
	m, err := t.s.Store.ConnectionMachine(connection)
	if err != nil {
		return execution.Capabilities{}, false, err
	}
	if m == 0 || !t.s.Engine.Connections.Online(m) {
		return execution.Capabilities{}, false, nil
	}
	caps, err := t.s.capabilities(ctx, taskDestination{connectionID: connection, workspaceID: workspace})
	if err != nil && workspace != "" {
		// A pin that no longer resolves: the connection's own capabilities.
		caps, err = t.s.capabilities(ctx, taskDestination{connectionID: connection})
	}
	if err != nil {
		return execution.Capabilities{}, false, err
	}
	return caps, true, nil
}
