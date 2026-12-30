package db

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/execution"
)

func (s *Store) GetTask(ctx context.Context, id int64) (Task, error) {
	task, err := read(ctx, s, func(tx store.Tx) (Task, error) {
		if err := guardWork(ctx, tx, WorkTask, id); err != nil {
			return Task{}, err
		}
		t, err := tx.Tasks().Get(ctx, id)
		if err != nil {
			return t, err
		}
		marked := []Task{t}
		if err = markStartEligibility(ctx, tx, marked); err != nil {
			return marked[0], err
		}
		err = markAutomation(ctx, tx, marked)
		return marked[0], err
	})
	task.WorkspaceID = selectorOf(connID(task.ConnectionID), task.WorkspacePin)
	return task, err
}

type TaskFilter = store.TaskFilter

// ReadyTasks is the work an agent may take, oldest ready first (ADR 0025).
func (s *Store) ReadyTasks(ctx context.Context, f ReadyFilter) ([]Task, error) {
	f.Viewer = viewerFilter(ctx)
	return read(ctx, s, func(tx store.Tx) ([]Task, error) {
		tasks, err := tx.Tasks().Ready(ctx, f)
		if err != nil {
			return nil, err
		}
		return tasks, markTasks(ctx, tx, tasks)
	})
}

// ReadyFilter scopes ReadyTasks.
type ReadyFilter = store.ReadyFilter

func (s *Store) ListTasks(ctx context.Context, f TaskFilter) ([]Task, error) {
	f.Viewer = viewerFilter(ctx)
	return read(ctx, s, func(tx store.Tx) ([]Task, error) {
		tasks, err := tx.Tasks().List(ctx, f)
		if err != nil {
			return nil, err
		}
		return tasks, markTasks(ctx, tx, tasks)
	})
}

// PollableTasks: tasks whose session may still change state. Active tasks
// always; done tasks updated in the last hour always, older uncompleted
// ones only when includeStale (the poller passes it at most once a minute);
// failed/interrupted/cancelled when touched in the last 10 minutes (e.g. a
// follow-up restarted the session) or the mirror shows the session active.
func (s *Store) PollableTasks(ctx context.Context, includeStale bool) ([]Task, error) {
	return read(ctx, s, func(tx store.Tx) ([]Task, error) { return tx.Tasks().Pollable(ctx, includeStale) })
}

func (s *Store) TaskEvents(ctx context.Context, taskID int64) ([]TaskEvent, error) {
	return read(ctx, s, func(tx store.Tx) ([]TaskEvent, error) {
		if err := guardWork(ctx, tx, WorkTask, taskID); err != nil {
			return nil, err
		}
		return tx.Tasks().Events(ctx, taskID)
	})
}

// NewTask is a validated create input. ConnectionID 0 names no harness
// connection (backlog any agent can claim, ADR 0019); a nil
// ExecutionConfig takes the connection's Stage defaults when it has any,
// else the harness defaults (withNewTaskDefaults).
type NewTask struct {
	ExecutionConfig *execution.Config
	// DefaultsResolved: the caller already applied the Stage defaults, or left
	// out ones the destination does not offer. ExecutionConfig is final.
	DefaultsResolved    bool
	ConnectionID        int64
	OriginSession       *SessionRef
	ProjectID           int64
	BindingID           *int64
	WorkspaceID         string
	UnresolvedWorkspace bool
	AutoMachine         bool // Stage picks the machine at launch (ADR 0040)
	workspacePin        *WorkspacePin
	Title               string
	Prompt              string
	InitialNote         string
	AttachmentIDs       []int64 // staged images to attach (setAttachments)
	ScheduleID          *int64  // spawning schedule
	// TreeID: join this tree (docs/api.md "Tree rules"); nil with Needs joins
	// the needs' tree (or a new one).
	TreeID *int64
	// Needs: tasks this one needs (setNeeds rules).
	Needs  []int64
	RunBy  RunBy   // standalone only; "" = stage (a member follows its tree)
	Review *Review // nil = inherit the tree's (optional outside a tree)
	// Visibility: team or private (ADR 0033); "" takes the tree's (or the
	// needs') when joining one, else team. Private work is the viewer's own.
	Visibility Visibility
	// scope copies a source's visibility and owner (duplicate, schedule
	// spawn) instead of Visibility.
	scope *WorkScope
}

// errRunByMember: a tree member follows its tree's run-by.
var errRunByMember = Invalid("runBy is set on the tree: a tree member follows its tree's run by (update_tree, stage tree edit ID --run-by)")

// CreateTask inserts a backlog task (+ creation event) and places it in its
// tree with its needs (the whole insert fails on a rule violation).
func (s *Store) CreateTask(ctx context.Context, in NewTask) (Task, error) {
	id, err := write(ctx, s, func(tx store.Tx) (int64, error) {
		if err := tx.Projects().LockIdentity(ctx); err != nil {
			return 0, err
		}
		in, err := taskCreationDestination(ctx, tx, in)
		if err != nil {
			return 0, err
		}
		return s.insertTask(ctx, tx, in, nil)
	})
	if err != nil {
		return Task{}, err
	}
	return s.GetTask(ctx, id)
}

// CreateClaimedTask creates a task and opens the caller's claim on it in one
// transaction (create-and-claim, ADR 0022): the claim's rules apply to the
// new task, and a refused claim creates nothing.
func (s *Store) CreateClaimedTask(ctx context.Context, in NewTask, opts ClaimOptions) (ClaimResult, error) {
	var r ClaimResult
	reporter, err := normalizeReporter(opts.Reporter)
	if err != nil {
		return r, err
	}
	caller := CallerRef(ctx)
	err = s.e.Write(ctx, func(tx store.Tx) error {
		// Write may rerun fn (Postgres retry): start each run from scratch.
		r = ClaimResult{}
		if err := tx.Projects().LockIdentity(ctx); err != nil {
			return err
		}
		in, err := taskCreationDestination(ctx, tx, in)
		if err != nil {
			return err
		}
		id, err := s.insertTask(ctx, tx, in, nil)
		if err != nil {
			return err
		}
		claimCtx := WithWorkCause(ctx, Cause{Kind: "agent_run", TaskID: id, Session: caller})
		t, err := tx.Tasks().Get(claimCtx, id)
		if err != nil {
			return err
		}
		viaTree, err := claimable(claimCtx, tx, t, false)
		if err != nil {
			return err
		}
		change, err := s.claimTx(claimCtx, tx, t, caller, viaTree, opts.Exclusive, reporter)
		if err != nil {
			return err
		}
		r.Task.ID, r.Created, r.Change = id, true, change
		return nil
	})
	if err != nil {
		return r, err
	}
	r.Task, err = s.GetTask(ctx, r.Task.ID)
	return r, err
}

func taskCreationDestination(ctx context.Context, tx store.Tx, in NewTask) (NewTask, error) {
	if in.ConnectionID == 0 {
		// No harness: backlog only, with no workspace.
		if in.BindingID != nil || in.WorkspaceID != "" {
			return in, DestinationRequired()
		}
		in.ExecutionConfig = nil
		project, err := projectID(ctx, tx, in.ProjectID)
		in.ProjectID = project
		return in, err
	}
	if err := connectionUsable(ctx, tx, in.ConnectionID); err != nil {
		return in, err
	}
	// New work resolves its config against the connection's Stage defaults;
	// copies (duplicate, schedule spawn) insert directly and never reach here.
	if !in.DefaultsResolved {
		cfg, err := withNewTaskDefaults(ctx, tx, in.ConnectionID, in.ExecutionConfig)
		if err != nil {
			return in, err
		}
		in.ExecutionConfig = cfg
	}
	if in.UnresolvedWorkspace {
		if in.BindingID != nil || in.WorkspaceID != "" {
			return in, DestinationRequired()
		}
		project, err := projectID(ctx, tx, in.ProjectID)
		in.ProjectID = project
		return in, err
	}
	project, pin, err := creationDestination(ctx, tx, in.ConnectionID, in.ProjectID, in.BindingID, in.WorkspaceID)
	in.ProjectID, in.workspacePin = project, pin
	return in, err
}

// insertTask is createTask's insert, inside tx: insert, resolve and join
// the tree, set needs.
func (s *Store) insertTask(ctx context.Context, tx store.Tx, in NewTask, extra func(tx store.Tx, id int64) error) (int64, error) {
	if in.RunBy != "" && (in.TreeID != nil || len(in.Needs) > 0) {
		return 0, errRunByMember
	}
	if err := requireProject(ctx, tx, in.ProjectID); err != nil {
		return 0, err
	}
	if in.AutoMachine && (in.ConnectionID == 0 || in.workspacePin == nil) {
		return 0, ErrAutoMachineDestination
	}
	visibility, owner, err := newTaskScope(ctx, tx, in)
	if err != nil {
		return 0, err
	}
	var originID *int64
	if in.ConnectionID != 0 {
		if err := requireConnection(ctx, tx, in.ConnectionID); err != nil {
			return 0, err
		}
	}
	config := in.ExecutionConfig
	if config == nil {
		config = &execution.Config{Options: []execution.ModelOption{}}
	}
	if in.OriginSession != nil {
		value, err := ensureSession(ctx, tx, *in.OriginSession)
		if err != nil {
			return 0, err
		}
		originID = &value
	}
	id, err := tx.Tasks().Insert(ctx, store.TaskInsert{
		ProjectID: in.ProjectID, BindingID: in.BindingID, WorkspacePin: in.workspacePin, Title: in.Title, Prompt: in.Prompt,
		ScheduleID: in.ScheduleID,
		RunBy:      in.RunBy, Review: in.Review, ConnectionID: connRef(in.ConnectionID), OriginSessionID: originID, ExecutionConfig: config,
		CreatedBy: ActingUser(ctx), SourceMachineID: ActingMachine(ctx),
		AutoMachine: in.AutoMachine,
	})
	if err != nil {
		return 0, err
	}
	if err := setCreatedScope(ctx, tx, WorkTask, id, visibility, owner); err != nil {
		return 0, err
	}

	needs := slices.Clone(in.Needs)
	if in.TreeID != nil || len(needs) > 0 {
		tree, err := resolveTree(ctx, tx, in.TreeID, needs)
		if err != nil {
			return 0, err
		}
		if err := joinTree(ctx, tx, id, tree); err != nil {
			return 0, err
		}
		if err := setNeeds(ctx, tx, id, needs); err != nil {
			return 0, err
		}
	}
	if err := addTaskEvent(ctx, tx, id, nil, StateBacklog, "created"); err != nil {
		return 0, err
	}
	if len(in.AttachmentIDs) > 0 {
		if err := setOwned(ctx, tx, store.OwnerTask, id, in.AttachmentIDs); err != nil {
			return 0, err
		}
	}
	if in.InitialNote != "" {
		if _, err := appendNote(ctx, tx, JournalOwner{TaskID: &id}, AppendNoteInput{Text: in.InitialNote, RequestID: "initial-note", SourceSession: in.OriginSession}); err != nil {
			return 0, err
		}
	}
	if extra != nil {
		if err := extra(tx, id); err != nil {
			return 0, err
		}
	}
	if in.ScheduleID != nil {
		// A schedule's spawn takes the fire's authorizer (FireSchedule),
		// or none for Run now, which its requester starts.
		return id, nil
	}
	return id, authorizeCreated(ctx, tx, WorkTask, id)
}

// newTaskScope is a new task's visibility and private owner, decided before
// any write (ADR 0033): a copied source scope, else the requested one, else
// the tree's (or the needs') it joins, else team. On a Teams request the
// project and connection are in the viewer's team, the tree and needs are
// visible, and a requested visibility must match the tree's.
func newTaskScope(ctx context.Context, tx store.Tx, in NewTask) (Visibility, *int64, error) {
	if in.scope != nil {
		return in.scope.Visibility, in.scope.OwnerUserID, nil
	}
	if err := teamProject(ctx, tx, in.ProjectID); err != nil {
		return "", nil, err
	}
	if err := teamConnection(ctx, tx, in.ConnectionID); err != nil {
		return "", nil, err
	}
	var joined *WorkScope
	if _, ok := WorkViewerFrom(ctx); ok {
		switch {
		case in.TreeID != nil:
			w, err := VisibleWork(ctx, tx, WorkTree, *in.TreeID)
			if err != nil {
				return "", nil, fmt.Errorf("tree: %w", err)
			}
			joined = &w
		case len(in.Needs) > 0:
			w, err := VisibleWork(ctx, tx, WorkTask, in.Needs[0])
			if errors.Is(err, ErrNotFound) {
				return "", nil, fmt.Errorf("need %d: %w", in.Needs[0], ErrNotFound)
			}
			if err != nil {
				return "", nil, err
			}
			joined = &w
		}
	}
	if in.Visibility == "" && joined != nil {
		return joined.Visibility, joined.OwnerUserID, nil
	}
	visibility, owner, err := creationScope(ctx, in.Visibility)
	if err != nil {
		return "", nil, err
	}
	if joined != nil && (joined.Visibility != visibility || !equalPtr(joined.OwnerUserID, owner)) {
		return "", nil, scopeConflict("the new task", WorkScope{Visibility: visibility}, "its tree", *joined)
	}
	return visibility, owner, nil
}

// TaskPatch is a partial task update (JSON body of PATCH /api/tasks/:id).
// A null bindingId selects the primary. runBy applies to a standalone task
// (a member follows its tree). A null connectionId clears the harness
// connection, the workspace and the execution config (ADR 0019).
type TaskPatch struct {
	// Validated: the Validated* fields hold the destination the API checked
	// the patch against (ValidatedConnection 0: none).
	Validated             bool                       `json:"-"`
	ValidatedConnection   int64                      `json:"-"`
	ValidatedProject      int64                      `json:"-"`
	ValidatedBinding      *int64                     `json:"-"`
	ValidatedWorkspace    *WorkspacePin              `json:"-"`
	ConnectionID          Optional[int64]            `json:"connectionId"`
	ExecutionConfig       Optional[execution.Config] `json:"executionConfig"`
	ProjectID             Optional[int64]            `json:"projectId"`
	BindingID             Optional[int64]            `json:"bindingId"`
	WorkspaceID           Optional[string]           `json:"workspaceId"`
	RepairFromWorkspaceID Optional[string]           `json:"repairFromWorkspaceId"`
	Title                 Optional[string]           `json:"title"`
	Prompt                Optional[string]           `json:"prompt"`
	AttachmentIDs         Optional[[]int64]          `json:"attachmentIds"` // the exact image set; null = none
	RunBy                 Optional[RunBy]            `json:"runBy"`
	// AutoMachine: Stage picks the machine at launch (ADR 0040). A patch that
	// sets connectionId and leaves this out pins the task to that connection.
	AutoMachine Optional[bool] `json:"autoMachine"`
	// Review is editable in any state: it decides the next report or
	// inferred completion (ADR 0026). null = inherit the tree's.
	Review Optional[Review] `json:"review"`
}

// restrictedSet reports whether a field editable only in backlog is present.
func (p TaskPatch) restrictedSet() bool {
	return p.ConnectionID.Set || p.ExecutionConfig.Set || p.ProjectID.Set || p.BindingID.Set || p.WorkspaceID.Set || p.Prompt.Set || p.AttachmentIDs.Set ||
		p.RunBy.Set || p.AutoMachine.Set
}

// UpdateTask applies a validated patch. Outside backlog only the title
// and review may change (Conflict otherwise).
func (s *Store) UpdateTask(ctx context.Context, id int64, p TaskPatch) (Task, error) {
	err := s.e.Write(ctx, func(tx store.Tx) error {
		if err := guardWork(ctx, tx, WorkTask, id); err != nil {
			return err
		}
		if err := tx.Projects().LockIdentity(ctx); err != nil {
			return err
		}
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return err
		}
		if err := taskClosed(ctx, tx, id); err != nil {
			return err
		}
		guard, err := guardInputs(ctx, tx, []int64{id}, nil)
		if err != nil {
			return err
		}
		e, err := tx.Tasks().EditState(ctx, id)
		if err != nil {
			return err
		}
		if p.Validated && (connID(e.ConnectionID) != p.ValidatedConnection || e.ProjectID != p.ValidatedProject ||
			!equalPtr(e.BindingID, p.ValidatedBinding) || !equalPtr(e.WorkspacePin, p.ValidatedWorkspace)) {
			return Conflict("The destination changed during editing. Refresh and choose the task settings again.")
		}
		if p.RepairFromWorkspaceID.Set && (!p.Validated || !p.WorkspaceID.Set || p.RepairFromWorkspaceID.V != selectorOf(connID(e.ConnectionID), e.WorkspacePin)) {
			return Conflict("The saved workspace changed. Review it again.")
		}
		if e.State != StateBacklog && p.restrictedSet() {
			return Conflict("task is %s: only the title is editable outside backlog", e.State)
		}
		if p.RunBy.Set {
			t, err := tx.Tasks().Get(ctx, id)
			if err != nil {
				return err
			}
			if t.TreeID != nil {
				return errRunByMember
			}
		}
		if p.AttachmentIDs.Set {
			if err := setOwned(ctx, tx, store.OwnerTask, id, p.AttachmentIDs.V); err != nil {
				return err
			}
		}
		u := store.TaskUpdate{ConnectionID: p.ConnectionID, ExecutionConfig: p.ExecutionConfig, ProjectID: p.ProjectID,
			Title: p.Title, Prompt: p.Prompt, RunBy: p.RunBy, Review: p.Review}
		if p.ConnectionID.Null {
			// No harness: no workspace and no harness configuration.
			if p.WorkspaceID.Set && !p.WorkspaceID.Null || p.BindingID.Set && !p.BindingID.Null {
				return DestinationRequired()
			}
			if e.ConnectionID != nil {
				u.ExecutionConfig = Optional[execution.Config]{Set: true, V: execution.Config{Options: []execution.ModelOption{}}}
			}
		} else if p.ConnectionID.Set {
			if err := checkDestinationChange(ctx, tx, connID(e.ConnectionID), p.ConnectionID.V, p.ExecutionConfig); err != nil {
				return err
			}
			if err := teamConnection(ctx, tx, p.ConnectionID.V); err != nil {
				return err
			}
		}
		if u.ProjectID.Set {
			u.ProjectID.V, err = projectID(ctx, tx, u.ProjectID.V)
			if err != nil {
				return err
			}
			if err := teamProject(ctx, tx, u.ProjectID.V); err != nil {
				return err
			}
		}
		var follow Optional[int64]
		follow, u.BindingID, u.WorkspacePin, err = destinationPatch(ctx, tx, e.ProjectID, connID(e.ConnectionID), e.WorkspacePin, u.ProjectID, p.ConnectionID, p.BindingID, p.WorkspaceID)
		if err != nil {
			return err
		}
		if follow.Set {
			u.ProjectID = follow
		}
		if !u.ConnectionID.Set && !u.ExecutionConfig.Set && !p.ProjectID.Set && !u.BindingID.Set && !u.WorkspacePin.Set && !p.Title.Set && !p.Prompt.Set &&
			!p.RunBy.Set && !p.Review.Set && !p.AttachmentIDs.Set && !p.AutoMachine.Set {
			return nil
		}
		if u.AutoMachine, err = autoMachinePatch(p, e, u.WorkspacePin); err != nil {
			return err
		}
		u.ClearLaunchError = p.RepairFromWorkspaceID.Set
		if err := tx.Tasks().Update(ctx, id, u); err != nil {
			return err
		}
		if p.restrictedSet() {
			// The recorded reason describes the old inputs: try the new ones now.
			if err := tx.Tasks().ClearLaunchBlock(ctx, id, false); err != nil {
				return err
			}
		}
		if err := addTaskEventType(ctx, tx, id, &e.State, e.State, "Task edited", nil, "task_edited"); err != nil {
			return err
		}
		return guard.settle(ctx, tx)
	})
	if err != nil {
		return Task{}, err
	}
	return s.GetTask(ctx, id)
}

// ErrAutoMachineDestination: autoMachine on work with no connection and
// workspace to take its harness, model and project from.
var ErrAutoMachineDestination = &InvalidError{Msg: "autoMachine needs a connectionId and workspaceId: they pick the harness, model and project. Stage then picks the machine when the task starts."}

// autoMachinePatch is what p leaves of a task's autoMachine: an explicit
// choice of connection pins it, and so does losing its destination.
func autoMachinePatch(p TaskPatch, e store.TaskEditState, pin Optional[WorkspacePin]) (Optional[bool], error) {
	lost := p.ConnectionID.Null || pin.Null || !pin.Set && e.WorkspacePin == nil
	switch {
	case p.AutoMachine.Set && p.AutoMachine.V && lost:
		return Optional[bool]{}, ErrAutoMachineDestination
	case p.AutoMachine.Set:
		return p.AutoMachine, nil
	case lost || p.ConnectionID.Set:
		return Optional[bool]{Set: true}, nil
	}
	return Optional[bool]{}, nil
}

// DeleteTask removes a task without notes or execution history;
// recorded work can only be archived (Conflict). It is spliced out of its
// tree first (its dependents take over its needs).
func (s *Store) DeleteTask(ctx context.Context, id int64) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		if err := guardWork(ctx, tx, WorkTask, id); err != nil {
			return err
		}
		state, unstarted, err := tx.Tasks().Deletability(ctx, id)
		if err != nil {
			return err
		}
		if state.Active() {
			return Conflict("task is %s: stop it first", state)
		}
		if !unstarted {
			return Conflict("task %d has recorded work: archive it instead", id)
		}
		guard, err := guardTaskTree(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := spliceOut(ctx, tx, id); err != nil {
			return err
		}
		if err := tx.Tasks().Delete(ctx, id); err != nil {
			return err
		}
		return guard.settle(ctx, tx)
	})
}

// ArchiveTask archives (archived) or unarchives task id. Archiving needs a
// standalone task (a tree member is closed with its tree) that is not
// launching, running or needing input (Conflict).
func (s *Store) ArchiveTask(ctx context.Context, id int64, archived bool) (Task, error) {
	err := s.e.Write(ctx, func(tx store.Tx) error {
		if err := guardWork(ctx, tx, WorkTask, id); err != nil {
			return err
		}
		tree, err := tx.Tasks().TreeID(ctx, id)
		if err != nil {
			return err
		}
		if !archived {
			return tx.Tasks().SetArchived(ctx, id, false)
		}
		if tree != nil {
			return Conflict("task %d is in tree %d: archive the tree, or remove it from the tree first", id, *tree)
		}
		if err := noActiveTask(tx.Trees().ActiveTask(ctx, id)); err != nil {
			return err
		}
		return tx.Tasks().SetArchived(ctx, id, true)
	})
	if err != nil {
		return Task{}, err
	}
	return s.GetTask(ctx, id)
}

// DuplicateTask copies a task's config and images into a new backlog task
// (no tree, no needs).
func (s *Store) DuplicateTask(ctx context.Context, id int64) (Task, error) {
	return s.duplicateTask(ctx, id, nil)
}

// DuplicateTaskWithDraft saves a confirmed backlog copy with its own destination and source link.
func (s *Store) DuplicateTaskWithDraft(ctx context.Context, id int64, draft NewTask) (Task, error) {
	return s.duplicateTask(ctx, id, &draft)
}

func (s *Store) duplicateTask(ctx context.Context, id int64, draft *NewTask) (Task, error) {
	dst, err := write(ctx, s, func(tx store.Tx) (int64, error) {
		if err := guardWork(ctx, tx, WorkTask, id); err != nil {
			return 0, err
		}
		if err := tx.Projects().LockIdentity(ctx); err != nil {
			return 0, err
		}
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return 0, err
		}
		src, err := tx.Tasks().Get(ctx, id)
		if err != nil {
			return 0, err
		}
		scope, err := sourceScope(ctx, tx, WorkTask, id)
		if err != nil {
			return 0, err
		}
		in := NewTask{
			ProjectID: src.ProjectID, ConnectionID: connID(src.ConnectionID), BindingID: src.BindingID,
			ExecutionConfig: src.ExecutionConfig, Title: src.Title, Prompt: src.Prompt, workspacePin: src.WorkspacePin,
		}
		if draft != nil {
			in, err = taskCreationDestination(ctx, tx, *draft)
			if err != nil {
				return 0, err
			}
			// Source images stay on the original. Staged uploads and selected copies
			// are attached together in this transaction.
			in.AttachmentIDs = nil
			if err := teamProject(ctx, tx, in.ProjectID); err != nil {
				return 0, err
			}
			if err := teamConnection(ctx, tx, in.ConnectionID); err != nil {
				return 0, err
			}
		} else if in.workspacePin == nil && src.LaunchAttempt > 0 {
			frozen, err := tx.Attempts().Destination(ctx, id, src.LaunchAttempt)
			if err != nil && !errors.Is(err, ErrNotFound) {
				return 0, err
			}
			if err == nil && frozen.ConnectionID == connID(src.ConnectionID) {
				in.workspacePin = &WorkspacePin{ExternalID: frozen.ExternalProjectID, Root: frozen.Workspace}
			}
		}
		if draft == nil {
			in.AutoMachine = src.AutoMachine && in.workspacePin != nil
		}
		in.scope = scope
		return s.insertTask(ctx, tx, in, func(tx store.Tx, dst int64) error {
			var err error
			if draft == nil {
				err = tx.Attachments().CopyToTask(ctx, store.OwnerTask, src.ID, dst)
			} else {
				err = attachDuplicateImages(ctx, tx, src.ID, dst, draft.AttachmentIDs)
			}
			if err != nil {
				return err
			}
			return tx.Journal().Duplicated(ctx, dst, src.ID, ActingUser(ctx), ActingMachine(ctx), WorkAttribution(ctx))
		})
	})
	if err != nil {
		return Task{}, err
	}
	return s.GetTask(ctx, dst)
}

// TouchTask bumps updated_at (re-arms polling of failed/interrupted tasks).
func (s *Store) TouchTask(ctx context.Context, id int64) error {
	found, err := write(ctx, s, func(tx store.Tx) (bool, error) { return tx.Tasks().Touch(ctx, id) })
	if err == nil && !found {
		return ErrNotFound
	}
	return err
}

// AddTaskEvent records detail on task id's timeline (and journal) at its
// current state, without changing it.
func (s *Store) AddTaskEvent(ctx context.Context, id int64, detail string) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		ls, err := tx.Tasks().LaunchState(ctx, id)
		if err != nil {
			return err
		}
		state := ls.State
		return addTaskEvent(ctx, tx, id, &state, state, detail)
	})
}

type (
	// Transition is a guarded task state change.
	Transition = store.Transition
	// TransitionResult reports what happened.
	TransitionResult = store.TransitionResult
)

// TransitionTask applies t atomically: state, timestamps (finishedAt on first
// entry into a finished state) and a task_events row.
func (s *Store) TransitionTask(ctx context.Context, t Transition) (TransitionResult, error) {
	var res TransitionResult
	err := s.e.Write(ctx, func(tx store.Tx) error {
		// Write may rerun fn (Postgres retry): start each run from scratch.
		var err error
		res, err = s.transitionTx(ctx, tx, t)
		return err
	})
	if err != nil && !errors.Is(err, ErrNotFound) {
		return TransitionResult{}, fmt.Errorf("transition task %d: %w", t.TaskID, err)
	}
	return res, err
}

// ClaimLaunch is TransitionTask for a launch claim (t.BeginAttempt),
// authorizing the start (#898): under the claim's locks
// and a shared hold on the installation (serialized with grant and
// membership changes) it rechecks the request's visibility and destination
// access, then pins the verified initiator and team to the new attempt with
// its destination and request ID. A personal installation is unrestricted
// and pins nothing; a request without a verified account (unattended
// release and schedule fires, machine agents) is refused (#899, #902).
// Any other transition is TransitionTask. t.Automation (an unattended release or
// scheduled start, #899) authorizes and pins the stored authorizer instead
// of the request.
func (s *Store) ClaimLaunch(ctx context.Context, t Transition, access StartAccess) (TransitionResult, error) {
	if !t.BeginAttempt {
		return s.TransitionTask(ctx, t)
	}
	var res TransitionResult
	err := s.e.Write(ctx, func(tx store.Tx) error {
		var err error
		res, err = s.transitionWith(ctx, tx, t, &startClaim{access: access})
		return err
	})
	if err != nil && !errors.Is(err, ErrNotFound) {
		var denied *ForbiddenError
		if errors.As(err, &denied) {
			return TransitionResult{}, err
		}
		return TransitionResult{}, fmt.Errorf("transition task %d: %w", t.TaskID, err)
	}
	return res, err
}

// startClaim is a launch claim's start authorization (ClaimLaunch).
type startClaim struct {
	access StartAccess
}

// transitionTx is TransitionTask within the caller's unit of work.
func (s *Store) transitionTx(ctx context.Context, tx store.Tx, t Transition) (TransitionResult, error) {
	return s.transitionWith(ctx, tx, t, nil)
}

func (s *Store) transitionWith(ctx context.Context, tx store.Tx, t Transition, start *startClaim) (TransitionResult, error) {
	var res TransitionResult
	err := func() error {
		var identity *AttemptIdentity
		eventCtx := ctx
		if t.BeginAttempt {
			if err := tx.Projects().LockIdentity(ctx); err != nil {
				return err
			}
		}
		// Launch claim: one attempt begins per task and attempt number.
		if err := tx.Tasks().Lock(ctx, t.TaskID); err != nil {
			return err
		}
		// A closed task refuses state changes (ADR 0031).
		if err := taskClosed(ctx, tx, t.TaskID); err != nil {
			return err
		}
		ls, err := tx.Tasks().LaunchState(ctx, t.TaskID)
		if err != nil {
			return err
		}
		res.From, res.Attempt, res.RequestID = ls.State, ls.Attempt, ls.RequestID
		if (len(t.From) > 0 && !slices.Contains(t.From, res.From)) || (res.From == t.To && !t.BeginAttempt) {
			return nil
		}
		if t.BeginAttempt {
			if err := checkLaunchClaim(ctx, tx, t, res.Attempt); err != nil {
				return err
			}
			if start != nil {
				authorize := authorizeRequestStart
				if t.Automation {
					// An unattended start runs as its stored authorizer (#899).
					authorize = authorizeAutomationStart
				}
				if identity, err = authorize(ctx, tx, start.access, t.TaskID, true); err != nil {
					return err
				}
			}
		} else if t.To.Active() {
			// Completion is terminal (ADR 0030): an accepted task never
			// reads active.
			current, err := tx.Acceptances().Current(ctx, t.TaskID)
			if err != nil {
				return err
			}
			if current != nil {
				return Conflict("Task is completed. Reopen it before starting work.")
			}
		}
		var sessionID *int64
		if t.Session != nil {
			id, err := ensureSession(ctx, tx, *t.Session)
			if err != nil {
				return err
			}
			sessionID = &id
		}
		res.Attempt, res.RequestID, err = tx.Tasks().ApplyTransition(ctx, t, sessionID)
		if err != nil {
			return err
		}
		if sessionID != nil && !t.BeginAttempt {
			if err := s.recordTaskSession(ctx, tx, t.TaskID, res.Attempt, *sessionID); err != nil {
				return err
			}
		}
		if t.BeginAttempt {
			// An automatic claim keeps the block until the launch is confirmed:
			// a refusal then continues its backoff.
			if !t.Automation {
				if err := tx.Tasks().ClearLaunchBlock(ctx, t.TaskID, true); err != nil {
					return err
				}
			}
			a := tx.Attempts()
			cause := WorkAttribution(ctx).Cause
			switch {
			case t.RequireAuto:
				eventCtx, err = releaseAttribution(ctx, tx, t.TaskID)
			case cause != nil && cause.Kind == "scheduled_start":
				eventCtx, err = scheduledStart(ctx, tx, t.TaskID)
			}
			if err != nil {
				return err
			}
			if err := a.Begin(ctx, t.TaskID, res.Attempt, WorkAttribution(eventCtx)); err != nil {
				return err
			}
			if identity != nil {
				if err := a.SetIdentity(ctx, t.TaskID, res.Attempt, *identity); errors.Is(err, store.ErrNotFound) {
					return Conflict("launch changed; reload the task")
				} else if err != nil {
					return err
				}
			}
			if err := pinDestination(ctx, tx, t.TaskID, res.Attempt, t.LaunchCheck); err != nil {
				return err
			}
			claimed, err := a.Claim(ctx, t.TaskID, res.Attempt)
			if err != nil {
				return err
			}
			if claimed {
				if err := a.PinInputs(ctx, t.TaskID, res.Attempt); err != nil {
					return err
				}
			}
		}
		from := res.From
		if err := addTaskEventAt(eventCtx, tx, t.TaskID, &from, t.To, t.Detail, t.ObservedAt); err != nil {
			return err
		}
		if err := settlePause(eventCtx, tx, t.TaskID, t.To, res.Attempt, t.BeginAttempt); err != nil {
			return err
		}
		if t.To.Active() {
			if err := reopenOnActivity(ctx, tx, t.TaskID, t.To, t.ObservedAt); err != nil {
				return err
			}
		}
		res.Changed = true
		res.Attribution = WorkAttribution(eventCtx)
		return nil
	}()
	return res, err
}

// reopenOnActivity: task id became active (to), so an archived task is
// unarchived and a done or archived tree reopened, each with a task event
// (docs/api.md "Done, archive and delete").
func reopenOnActivity(ctx context.Context, tx store.Tx, id int64, to TaskState, observedAt *time.Time) error {
	label := strings.ReplaceAll(string(to), "_", " ")
	unarchived, err := tx.Tasks().Unarchive(ctx, id)
	if err != nil {
		return err
	}
	if unarchived {
		if err := addTaskEventAt(ctx, tx, id, &to, to, "unarchived: became "+label, observedAt); err != nil {
			return err
		}
	}
	return nil
}

// nonNilIDs is ids, or [] for nil.
func nonNilIDs(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}
	return ids
}

// markTasks fills the request caller's start eligibility and automation on
// tasks (Teams v1 requests only).
func markTasks(ctx context.Context, tx store.Tx, tasks []Task) error {
	if err := markStartEligibility(ctx, tx, tasks); err != nil {
		return err
	}
	return markAutomation(ctx, tx, tasks)
}

// guardTaskTree guards task id's inputs and, for a tree member, every
// member of its tree (a splice moves needs to dependents).
func guardTaskTree(ctx context.Context, tx store.Tx, id int64) (*inputGuard, error) {
	guard, err := guardInputs(ctx, tx, []int64{id}, nil)
	if err != nil || guard == nil {
		return guard, err
	}
	tree, err := tx.Tasks().TreeID(ctx, id)
	if err != nil {
		return nil, err
	}
	if tree != nil {
		err = guard.addTrees(ctx, tx, *tree)
	}
	return guard, err
}
