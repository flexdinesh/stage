package db

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Automation under the authorizer's access (ADR 0033 "Automation", #899,
// docs/storage.md "Automation authorization"). On a Teams v1 server a
// schedule run by Stage and a dependent in a tree run by Stage start on
// their own only while their stored authorizer is authorized for the
// current instruction revision. The authorizer is the last account that
// made an execution-affecting change while able to start the work at its
// destination (#898's decision); an editor without that keeps the edit and
// pauses the automation (confirmation_required). Each fire, claim,
// dispatch and retry rechecks the authorizer's current membership,
// visibility and destination use; a denial pauses (access_lost). Paused
// automation resumes only through ResumeAutomation, with the revision the
// caller reviewed. A never authorized row (unknown: legacy, or created by
// someone who could not start it) never starts on its own until a member
// who can start it confirms it or makes an execution change. Personal mode
// and legacy servers check and record nothing.

type (
	// Automation is a task's or schedule's stored automation.
	Automation = store.Automation
	// AutomationView is automation as a client sees it.
	AutomationView = store.AutomationView
)

const (
	AutomationUnknown               = store.AutomationUnknown
	AutomationAuthorized            = store.AutomationAuthorized
	AutomationConfirmationRequired  = store.AutomationConfirmationRequired
	AutomationAccessLost            = store.AutomationAccessLost
	AutomationAuthorizationRequired = store.AutomationAuthorizationRequired
	AutomationActive                = store.AutomationActive
	AutomationPaused                = store.AutomationPaused
)

// ErrAutomationPaused refuses an unattended start whose automation is not
// authorized for the current instructions.
var ErrAutomationPaused = &ConflictError{Code: "automation_paused",
	Msg: "Automatic start is paused until a member who can start this work confirms it."}

// ErrAutomationRevision refuses a resume confirming instructions that have
// changed since the caller read them.
var ErrAutomationRevision = &ConflictError{Code: "automation_revision_changed",
	Msg: "The instructions changed since you reviewed them. Refresh, review them again and confirm."}

// runnable: a starts on its own (authorized for the current revision).
func runnable(a *Automation) bool {
	return a != nil && a.State == AutomationAuthorized && a.AuthorizerUserID != nil &&
		a.ApprovedRevision != nil && *a.ApprovedRevision == a.InstructionRevision
}

// pauseReason is a's client pause reason ("" when runnable).
func pauseReason(a *Automation) string {
	switch {
	case runnable(a):
		return ""
	case a == nil || a.State == AutomationUnknown:
		return AutomationAuthorizationRequired
	case a.State == AutomationAccessLost:
		return AutomationAccessLost
	}
	return AutomationConfirmationRequired
}

// automationBlocked: schedule automation a (run by runBy) may not fire on
// its own. A schedule run by agent launches nothing and needs no
// authorizer; it stops only when its private owner left the team.
func automationBlocked(runBy RunBy, a *Automation) bool {
	if runBy == RunByAgent {
		return a != nil && a.State == AutomationAccessLost
	}
	return !runnable(a)
}

// teamsRequest: ctx is a request under a Teams v1 work viewer on a shared
// installation (personal mode is implicit and unrestricted).
func teamsRequest(ctx context.Context, tx store.Tx) (bool, error) {
	if _, ok := WorkViewerFrom(ctx); !ok {
		return false, nil
	}
	f, err := loadStartFacts(ctx, tx, false)
	return err == nil && !f.personal, err
}

func scheduleDestination(ctx context.Context, tx store.Tx, sc Schedule) (destination, error) {
	dst := destination{kind: WorkSchedule, id: sc.ID, connection: connID(sc.ConnectionID), pin: sc.WorkspacePin}
	if dst.connection == 0 {
		return dst, nil
	}
	active, err := tx.Connections().IsActive(ctx, dst.connection)
	dst.active = active
	return dst, err
}

func workDestinationOf(ctx context.Context, tx store.Tx, kind WorkKind, id int64) (destination, error) {
	if kind == WorkSchedule {
		sc, err := tx.Schedules().Get(ctx, id)
		if err != nil {
			return destination{}, err
		}
		return scheduleDestination(ctx, tx, sc)
	}
	t, err := tx.Tasks().Get(ctx, id)
	if err != nil {
		return destination{}, err
	}
	return taskDestination(t), nil
}

// requestStarter is ctx's verified account when it may start dst now, else
// nil (no account, or no use of the destination).
func requestStarter(ctx context.Context, tx store.Tx, dst destination) (*AttemptIdentity, error) {
	identity, _, _ := requestIdentity(ctx)
	if identity == nil {
		return nil, nil
	}
	v, err := newDestinations(tx, requestAccess(ctx), *identity).check(ctx, dst)
	if err != nil || v != verdictAllowed {
		return nil, err
	}
	return identity, nil
}

// authorizedBy is automation a authorized by account for revision rev.
func authorizedBy(account, rev int64) Automation {
	return Automation{AuthorizerUserID: &account, State: AutomationAuthorized, InstructionRevision: rev, ApprovedRevision: &rev}
}

// launchInputs are the inputs an automatic start acts on: what it sends,
// where, how and when. Display metadata (a title next to a prompt, review,
// notes added to a task's journal) and upstream acceptance are not inputs.
type launchInputs struct {
	Prompt      string            `json:"prompt"`
	Title       string            `json:"title,omitempty"` // only as the prompt's fallback
	Connection  int64             `json:"connection"`
	Pin         *WorkspacePin     `json:"pin"`
	Binding     *int64            `json:"binding"`
	Project     int64             `json:"project"`
	Config      *execution.Config `json:"config"`
	RunBy       RunBy             `json:"runBy"`
	AutoMachine bool              `json:"autoMachine,omitempty"`
	Attachments []int64           `json:"attachments"`
	// Tasks.
	Tree  *int64  `json:"tree,omitempty"`
	Needs []int64 `json:"needs,omitempty"`
	// Schedules.
	Notes string `json:"notes,omitempty"`
	Cron  string `json:"cron,omitempty"`
	Tz    string `json:"tz,omitempty"`
}

// snapshot is one work row's inputs before or after a change.
type snapshot struct {
	digest string
	paused bool
}

func attachmentIDs(as []Attachment) []int64 {
	ids := make([]int64, 0, len(as))
	for _, a := range as {
		ids = append(ids, a.ID)
	}
	return ids
}

func digest(in launchInputs) (string, error) {
	if in.Prompt != "" {
		in.Title = ""
	}
	raw, err := json.Marshal(in)
	return string(raw), err
}

func snapshotOf(ctx context.Context, tx store.Tx, kind WorkKind, id int64) (snapshot, bool, error) {
	var in launchInputs
	var paused bool
	if kind == WorkSchedule {
		sc, err := tx.Schedules().Get(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return snapshot{}, false, nil
		}
		if err != nil {
			return snapshot{}, false, err
		}
		in = launchInputs{Prompt: sc.Prompt, Title: sc.Title, Connection: connID(sc.ConnectionID), Pin: sc.WorkspacePin, Binding: sc.BindingID,
			Project: sc.ProjectID, Config: sc.ExecutionConfig, RunBy: sc.RunBy, Attachments: attachmentIDs(sc.Attachments),
			Notes: sc.Notes, Cron: sc.Cron, Tz: sc.Tz}
		paused = sc.Paused
	} else {
		t, err := tx.Tasks().Get(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return snapshot{}, false, nil
		}
		if err != nil {
			return snapshot{}, false, err
		}
		in = launchInputs{Prompt: t.Prompt, Title: t.Title, Connection: connID(t.ConnectionID), Pin: t.WorkspacePin, Binding: t.BindingID,
			Project: t.ProjectID, Config: t.ExecutionConfig, RunBy: t.RunBy, Attachments: attachmentIDs(t.Attachments),
			AutoMachine: t.AutoMachine, Tree: t.TreeID, Needs: slices.Clone(t.Needs)}
	}
	d, err := digest(in)
	return snapshot{digest: d, paused: paused}, true, err
}

// inputGuard records execution-affecting changes a Teams request makes in
// one transaction (#899): it snapshots the inputs of the work it may
// change, and settle compares them after the change.
type inputGuard struct {
	before map[workKey]snapshot
	order  []workKey
}

// guardInputs starts an input guard over tasks and schedules; nil (a no-op
// guard) outside a Teams request.
func guardInputs(ctx context.Context, tx store.Tx, tasks, schedules []int64) (*inputGuard, error) {
	on, err := teamsRequest(ctx, tx)
	if err != nil || !on {
		return nil, err
	}
	g := &inputGuard{before: map[workKey]snapshot{}}
	if err := g.add(ctx, tx, WorkTask, tasks...); err != nil {
		return nil, err
	}
	return g, g.add(ctx, tx, WorkSchedule, schedules...)
}

// add snapshots more work before the change (a work row already guarded
// keeps its first snapshot).
func (g *inputGuard) add(ctx context.Context, tx store.Tx, kind WorkKind, ids ...int64) error {
	if g == nil {
		return nil
	}
	for _, id := range ids {
		key := workKey{kind, id}
		if _, ok := g.before[key]; ok {
			continue
		}
		snap, found, err := snapshotOf(ctx, tx, kind, id)
		if err != nil {
			return err
		}
		if found {
			g.before[key] = snap
			g.order = append(g.order, key)
		}
	}
	return nil
}

// addTrees snapshots every member of trees.
func (g *inputGuard) addTrees(ctx context.Context, tx store.Tx, trees ...int64) error {
	if g == nil {
		return nil
	}
	for _, tree := range trees {
		members, err := tx.Trees().MemberIDs(ctx, tree)
		if err != nil {
			return err
		}
		if err := g.add(ctx, tx, WorkTask, members...); err != nil {
			return err
		}
	}
	return nil
}

// settle compares each guarded row with its snapshot and records an
// execution change on every row that changed (an unpaused schedule
// counts; pausing does not).
func (g *inputGuard) settle(ctx context.Context, tx store.Tx) error {
	if g == nil {
		return nil
	}
	for _, key := range g.order {
		after, found, err := snapshotOf(ctx, tx, key.kind, key.id)
		if err != nil {
			return err
		}
		if !found {
			continue // deleted
		}
		before := g.before[key]
		if before.digest == after.digest && !(before.paused && !after.paused) {
			if key.kind == WorkSchedule {
				// A recomputed next fire still follows the automation.
				if err := normalizeNext(ctx, tx, key.id, automationNow()); err != nil {
					return err
				}
			}
			continue
		}
		if err := recordChange(ctx, tx, key.kind, key.id); err != nil {
			return err
		}
	}
	return nil
}

// recordChange advances the row's instruction revision for an execution
// change by ctx's caller: an editor who can start it keeps (or, for a never
// authorized row, takes) the authorization at the new revision; an editor
// who cannot pauses authorized automation, keeping the authorizer for the
// record. A paused row stays paused until confirmed.
func recordChange(ctx context.Context, tx store.Tx, kind WorkKind, id int64) error {
	w, err := tx.Scopes().WorkScope(ctx, kind, id)
	if errors.Is(err, store.ErrNotFound) || err == nil && w.Automation == nil {
		return nil // unscoped: never starts on its own on a Teams server
	}
	if err != nil {
		return err
	}
	a := *w.Automation
	next := a
	next.InstructionRevision++
	dst, err := workDestinationOf(ctx, tx, kind, id)
	if err != nil {
		return err
	}
	editor, err := requestStarter(ctx, tx, dst)
	if err != nil {
		return err
	}
	switch {
	case editor != nil && (a.State == AutomationUnknown || a.State == AutomationAuthorized):
		next = authorizedBy(editor.InitiatorUserID, next.InstructionRevision)
	case editor == nil && a.State == AutomationAuthorized:
		next.State = AutomationConfirmationRequired
	}
	if err := tx.Scopes().SetAutomation(ctx, kind, id, next); err != nil {
		return err
	}
	if kind == WorkSchedule {
		return normalizeNext(ctx, tx, id, automationNow())
	}
	if a.State == AutomationAuthorized && next.State == AutomationConfirmationRequired {
		return addAutomationEvent(ctx, tx, id, "Automatic start paused: instructions changed by someone who cannot start this task. A member who can start it must confirm.")
	}
	return nil
}

// authorizeCreated records new work's authorization (#899): its creator,
// on a Teams request, when able to start it at its destination now;
// otherwise it stays never authorized.
func authorizeCreated(ctx context.Context, tx store.Tx, kind WorkKind, id int64) error {
	on, err := teamsRequest(ctx, tx)
	if err != nil || !on {
		return err
	}
	dst, err := workDestinationOf(ctx, tx, kind, id)
	if err != nil {
		return err
	}
	creator, err := requestStarter(ctx, tx, dst)
	if err != nil {
		return err
	}
	if creator != nil {
		if err := tx.Scopes().SetAutomation(ctx, kind, id, authorizedBy(creator.InitiatorUserID, 0)); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	if kind == WorkSchedule {
		return normalizeNext(ctx, tx, id, automationNow())
	}
	return nil
}

// automationNow is the scheduler's wall clock for next-fire recomputation.
var automationNow = time.Now

// normalizeNext keeps schedule id's next fire in step with its manual pause
// and automation on a Teams server: blocked or paused has no next fire;
// active without one fires next after now (a missed time never replays).
func normalizeNext(ctx context.Context, tx store.Tx, id int64, at time.Time) error {
	fs, err := tx.Schedules().FireState(ctx, id)
	if err != nil {
		return err
	}
	var a *Automation
	if w, err := tx.Scopes().WorkScope(ctx, WorkSchedule, id); err == nil {
		a = w.Automation
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	stopped := fs.Paused || automationBlocked(fs.RunBy, a)
	switch {
	case stopped && fs.NextRunAt != nil:
		return tx.Schedules().SetNextRun(ctx, id, nil)
	case !stopped && fs.NextRunAt == nil:
		next, err := nextRun(fs.Cron, fs.Tz, false, at)
		if err != nil {
			return err
		}
		return tx.Schedules().SetNextRun(ctx, id, next)
	}
	return nil
}

func addAutomationEvent(ctx context.Context, tx store.Tx, id int64, detail string) error {
	ls, err := tx.Tasks().LaunchState(ctx, id)
	if err != nil {
		return err
	}
	return addTaskEvent(ctx, tx, id, &ls.State, ls.State, detail)
}

// automationCandidate: Stage would launch task t on its own: a backlog,
// unresolved dependent in a tree run by Stage, or a cron spawn run by
// Stage not launched yet whose fire recorded an authorizer.
func automationCandidate(t Task, a *Automation) bool {
	if t.State != StateBacklog || t.AcceptanceID != nil || t.ClosedAt != nil || t.RunBy != RunByStage {
		return false
	}
	if t.TreeID != nil {
		return len(t.Needs) > 0
	}
	return t.ScheduleID != nil && t.LaunchAttempt == 0 && a != nil && a.State != AutomationUnknown
}

func viewOf(a *Automation, canStart bool) *AutomationView {
	v := &AutomationView{State: AutomationActive}
	if a != nil {
		v.Revision, v.ApprovedRevision, v.AuthorizerID = a.InstructionRevision, a.ApprovedRevision, a.AuthorizerUserID
	}
	if reason := pauseReason(a); reason != "" {
		v.State, v.Reason, v.CanResume = AutomationPaused, reason, canStart
	}
	return v
}

// markAutomation fills each candidate task's Automation for ctx's Teams
// viewer (after markStartEligibility, whose decision CanResume reuses).
func markAutomation(ctx context.Context, tx store.Tx, tasks []Task) error {
	on, err := teamsRequest(ctx, tx)
	if err != nil || !on || len(tasks) == 0 {
		return err
	}
	ids := make([]int64, 0, len(tasks))
	for _, t := range tasks {
		ids = append(ids, t.ID)
	}
	stored, err := tx.Scopes().Automations(ctx, WorkTask, ids)
	if err != nil {
		return err
	}
	for i := range tasks {
		t := &tasks[i]
		var a *Automation
		if got, ok := stored[t.ID]; ok {
			a = &got
		}
		if !automationCandidate(*t, a) {
			continue
		}
		t.Automation = viewOf(a, t.StartEligibility != nil && t.StartEligibility.Allowed)
		if t.Automation.State == AutomationPaused {
			t.LaunchBlock = nil // the pause is why it does not start
		}
	}
	return nil
}

// markScheduleAutomation fills each Stage schedule's Automation for ctx's
// Teams viewer.
func markScheduleAutomation(ctx context.Context, tx store.Tx, schedules []Schedule) error {
	on, err := teamsRequest(ctx, tx)
	if err != nil || !on || len(schedules) == 0 {
		return err
	}
	ids := make([]int64, 0, len(schedules))
	for _, sc := range schedules {
		ids = append(ids, sc.ID)
	}
	stored, err := tx.Scopes().Automations(ctx, WorkSchedule, ids)
	if err != nil {
		return err
	}
	identity, _, _ := requestIdentity(ctx)
	var d *destinations
	if identity != nil {
		d = newDestinations(tx, requestAccess(ctx), *identity)
	}
	for i := range schedules {
		sc := &schedules[i]
		if sc.RunBy != RunByStage {
			continue
		}
		var a *Automation
		if got, ok := stored[sc.ID]; ok {
			a = &got
		}
		canStart := false
		if d != nil && pauseReason(a) != "" {
			dst, err := scheduleDestination(ctx, tx, *sc)
			if err != nil {
				return err
			}
			v, err := d.check(ctx, dst)
			if err != nil {
				return err
			}
			canStart = v == verdictAllowed
		}
		sc.Automation = viewOf(a, canStart)
	}
	return nil
}

// ResumeAutomation confirms task's or schedule's current instructions
// (#899): ctx's caller, who must see the work and be able to start it at
// its destination now, becomes its authorizer for revision expected, which
// must still be current (ErrAutomationRevision otherwise). A schedule's
// next fire is recomputed from now unless it is paused by hand; missed
// fires never replay. A task Stage then launches on its next reconcile,
// once. Teams v1 servers only: elsewhere ErrNotFound.
func (s *Store) ResumeAutomation(ctx context.Context, kind WorkKind, id, expected int64) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		if _, ok := WorkViewerFrom(ctx); !ok {
			return ErrNotFound
		}
		if err := guardWork(ctx, tx, kind, id); err != nil {
			return err
		}
		f, err := loadStartFacts(ctx, tx, true)
		if err != nil {
			return err
		}
		if f.personal {
			return ErrNotFound
		}
		if err := tx.Projects().LockIdentity(ctx); err != nil {
			return err
		}
		var state TaskState
		if kind == WorkSchedule {
			if err := tx.Schedules().Lock(ctx, id); err != nil {
				return err
			}
		} else {
			if err := tx.Tasks().Lock(ctx, id); err != nil {
				return err
			}
			if err := taskClosed(ctx, tx, id); err != nil {
				return err
			}
			ls, err := tx.Tasks().LaunchState(ctx, id)
			if err != nil {
				return err
			}
			if state = ls.State; state != StateBacklog {
				return Conflict("Task is %s: only backlog work starts on its own.", state)
			}
		}
		w, err := tx.Scopes().WorkScope(ctx, kind, id)
		if err != nil {
			return err
		}
		if w.Automation == nil || w.Automation.InstructionRevision != expected {
			return ErrAutomationRevision
		}
		dst, err := workDestinationOf(ctx, tx, kind, id)
		if err != nil {
			return err
		}
		identity, _, _ := requestIdentity(ctx)
		if identity == nil {
			return ErrStartDenied
		}
		v, err := newDestinations(tx, requestAccess(ctx), *identity).check(ctx, dst)
		if err != nil {
			return err
		}
		switch v {
		case verdictAllowed:
		case verdictRequired:
			return DestinationRequired()
		default:
			return ErrStartDenied
		}
		if err := tx.Scopes().SetAutomation(ctx, kind, id, authorizedBy(identity.InitiatorUserID, expected)); err != nil {
			return err
		}
		if kind == WorkSchedule {
			return normalizeNext(ctx, tx, id, automationNow())
		}
		if err := tx.Tasks().ClearLaunchBlock(ctx, id, false); err != nil {
			return err
		}
		return addTaskEvent(ctx, tx, id, &state, state, "Automatic start confirmed")
	})
}

// automationIdentity is the stored authorizer task id starts as on its
// own: its automation must be authorized for the current revision
// (ErrAutomationPaused). nil in personal mode.
func automationIdentity(ctx context.Context, tx store.Tx, id int64, lock bool) (*AttemptIdentity, error) {
	f, err := loadStartFacts(ctx, tx, lock)
	if err != nil || f.personal {
		return nil, err
	}
	w, err := tx.Scopes().WorkScope(ctx, WorkTask, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrAutomationPaused
	}
	if err != nil {
		return nil, err
	}
	if !runnable(w.Automation) {
		return nil, ErrAutomationPaused
	}
	return &AttemptIdentity{TeamID: w.TeamID, InitiatorUserID: *w.Automation.AuthorizerUserID, Kind: InitiatorAutomation}, nil
}

// authorizerVerdict decides identity's start of kind id at dst now: its
// account still sees the work (verdictDenied otherwise) and may use dst.
func authorizerVerdict(ctx context.Context, tx store.Tx, d *destinations, identity AttemptIdentity, kind WorkKind, id int64, dst destination) (verdict, error) {
	if _, err := VisibleWork(WithWorkViewer(ctx, viewerOf(identity)), tx, kind, id); err != nil {
		var forbidden *ForbiddenError
		if errors.Is(err, ErrNotFound) || errors.As(err, &forbidden) {
			return verdictDenied, nil
		}
		return 0, err
	}
	return d.check(ctx, dst)
}

// verdictErr is an unattended start's error for v: an inactive destination
// is a destination conflict (the schedule runner holds the work for
// repair), a denied one ErrStartDenied (its authorizer lost access).
func verdictErr(v verdict) error {
	switch v {
	case verdictAllowed:
		return nil
	case verdictRequired:
		return DestinationRequired()
	case verdictInactive:
		return DestinationUnavailable()
	}
	return ErrStartDenied
}

// authorizeAutomationStart decides an unattended start of task id in tx
// and returns the identity to pin (nil in personal mode).
func authorizeAutomationStart(ctx context.Context, tx store.Tx, access StartAccess, id int64, lock bool) (*AttemptIdentity, error) {
	identity, err := automationIdentity(ctx, tx, id, lock)
	if err != nil || identity == nil {
		return nil, err
	}
	task, err := tx.Tasks().Get(ctx, id)
	if err != nil {
		return nil, err
	}
	v, err := authorizerVerdict(ctx, tx, newDestinations(tx, access, *identity), *identity, WorkTask, id, taskDestination(task))
	if err != nil {
		return nil, err
	}
	return identity, verdictErr(v)
}

// AutomationDecision is the early check of an unattended start (#899),
// before any inventory or adapter call; the claim rechecks it under lock.
func (s *Store) AutomationDecision(ctx context.Context, id int64, access StartAccess) error {
	_, err := read(ctx, s, func(tx store.Tx) (*AttemptIdentity, error) {
		return authorizeAutomationStart(ctx, tx, access, id, false)
	})
	return err
}

// RecheckAutomation pauses task id's automation (access_lost) when its
// stored authorizer can no longer start it: no longer a member, no longer
// seeing it, or without use of its destination. It decides under the
// installation hold in its own transaction, so a stale runner never pauses
// over a newer edit or confirmation. Reports whether it paused.
func (s *Store) RecheckAutomation(ctx context.Context, id int64, access StartAccess) (bool, error) {
	return write(ctx, s, func(tx store.Tx) (bool, error) {
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return false, err
		}
		identity, err := automationIdentity(ctx, tx, id, true)
		if err != nil || identity == nil {
			if errors.Is(err, ErrAutomationPaused) {
				err = nil
			}
			return false, err
		}
		task, err := tx.Tasks().Get(ctx, id)
		if err != nil {
			return false, err
		}
		v, err := authorizerVerdict(ctx, tx, newDestinations(tx, access, *identity), *identity, WorkTask, id, taskDestination(task))
		if err != nil || v != verdictDenied {
			return false, err
		}
		return true, pauseLost(ctx, tx, WorkTask, id)
	})
}

// pauseLost marks kind id's authorized automation access_lost, keeping
// its authorizer and approved revision for the record.
func pauseLost(ctx context.Context, tx store.Tx, kind WorkKind, id int64) error {
	w, err := tx.Scopes().WorkScope(ctx, kind, id)
	if err != nil {
		return err
	}
	if w.Automation == nil || w.Automation.State != AutomationAuthorized {
		return nil
	}
	a := *w.Automation
	a.State = AutomationAccessLost
	if err := tx.Scopes().SetAutomation(ctx, kind, id, a); err != nil {
		return err
	}
	if kind == WorkSchedule {
		return tx.Schedules().SetNextRun(ctx, id, nil)
	}
	return addAutomationEvent(ctx, tx, id, "Automatic start paused: its authorizer can no longer start it. A member who can start it must confirm.")
}

// RunnableAutomation keeps the tasks of ids that may start on their own
// now (#899): authorized for their current instructions. Personal mode
// keeps every ID.
func (s *Store) RunnableAutomation(ctx context.Context, ids []int64) ([]int64, error) {
	if len(ids) == 0 {
		return ids, nil
	}
	return read(ctx, s, func(tx store.Tx) ([]int64, error) {
		f, err := loadStartFacts(ctx, tx, false)
		if err != nil || f.personal {
			return ids, err
		}
		stored, err := tx.Scopes().Automations(ctx, WorkTask, ids)
		if err != nil {
			return nil, err
		}
		var out []int64
		for _, id := range ids {
			if a, ok := stored[id]; ok && runnable(&a) {
				out = append(out, id)
			}
		}
		return out, nil
	})
}

// WriteResourcesPausing is WriteResources for a revocation (membership
// removal, grant revocation, disabling an account; #899): after fn's
// change, in the same transaction, every authorized automation of the
// teams fn returns whose authorizer can no longer start it is paused
// (access_lost), even when no runner is up.
func (s *Store) WriteResourcesPausing(ctx context.Context, access StartAccess, fn func(ResourceTx) ([]int64, error)) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		teams, err := fn(tx)
		if err != nil {
			return err
		}
		for _, team := range teams {
			if err := pauseLostAutomation(ctx, tx, access, team); err != nil {
				return err
			}
		}
		return nil
	})
}

// pauseLostAutomation pauses team's authorized automation whose authorizer
// was denied: a lost membership, visibility or destination grant. An
// inactive or missing destination is the work's own repair, not a lost
// authorization.
func pauseLostAutomation(ctx context.Context, tx store.Tx, access StartAccess, team int64) error {
	f, err := loadStartFacts(ctx, tx, false)
	if err != nil || f.personal {
		return err
	}
	refs, err := tx.Scopes().AuthorizedAutomation(ctx, team)
	if err != nil {
		return err
	}
	byAuthorizer := map[int64]*destinations{}
	for _, ref := range refs {
		if ref.AuthorizerUserID == nil {
			continue
		}
		identity := AttemptIdentity{TeamID: team, InitiatorUserID: *ref.AuthorizerUserID, Kind: InitiatorAutomation}
		d, ok := byAuthorizer[identity.InitiatorUserID]
		if !ok {
			d = newDestinations(tx, access, identity)
			byAuthorizer[identity.InitiatorUserID] = d
		}
		dst, err := workDestinationOf(ctx, tx, ref.Kind, ref.ID)
		if err != nil {
			return err
		}
		v, err := authorizerVerdict(ctx, tx, d, identity, ref.Kind, ref.ID, dst)
		if err != nil {
			return err
		}
		if v == verdictDenied {
			if err := pauseLost(ctx, tx, ref.Kind, ref.ID); err != nil {
				return err
			}
		}
	}
	return nil
}
