package db

import (
	"context"
	"errors"

	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/projectmatch"
)

type WorkspacePin = store.WorkspacePin

func DestinationRequired() error {
	return &ConflictError{Code: "destination_required", Msg: "Choose a connection and workspace before launching. Agents can find both IDs in list_projects or GET /api/projects?view=destinations."}
}

func DestinationUnavailable() error {
	return &ConflictError{Code: "destination_unavailable", Msg: "The selected workspace is unavailable on its connection. Restore that workspace or choose a connection and workspace again."}
}

// DestinationBlocked: the workspace is listed, but its harness will not
// start a session there (Workspace.BlockedReason, in the harness's words).
func DestinationBlocked(reason string) error {
	return &ConflictError{Code: "destination_unavailable", Msg: "The selected workspace can't launch. " + reason}
}

// connID is a nullable connection reference as an id (0: none).
func connID(id *int64) int64 {
	if id == nil {
		return 0
	}
	return *id
}

// connRef is an id (0: none) as a nullable connection reference.
func connRef(id int64) *int64 {
	if id == 0 {
		return nil
	}
	return &id
}

func pinOf(w Workspace) *WorkspacePin {
	return &WorkspacePin{ExternalID: w.ExternalID, Root: w.Workspace}
}

func selectorOf(connection int64, pin *WorkspacePin) string {
	if pin == nil {
		return ""
	}
	return WorkspaceID(connection, pin.ExternalID, pin.Root)
}

// ResolveDestination resolves only a selector in the named connection's
// current catalog. Workspace native IDs and paths stay inside Stage.
func (s *Store) ResolveDestination(ctx context.Context, connection int64, selector string) (Workspace, error) {
	return read(ctx, s, func(tx store.Tx) (Workspace, error) {
		return resolveDestination(ctx, tx, connection, selector)
	})
}

// ResolveActionWorkspace resolves a selector like ResolveDestination but
// also returns a listed row its harness will not launch in (BlockedReason)
// or has archived: project actions target both, and one may fix what
// blocks the row (trusting the folder) or restore it.
func (s *Store) ResolveActionWorkspace(ctx context.Context, connection int64, selector string) (Workspace, error) {
	return read(ctx, s, func(tx store.Tx) (Workspace, error) {
		return resolveWorkspace(ctx, tx, connection, selector, true)
	})
}

func resolveDestination(ctx context.Context, tx store.Tx, connection int64, selector string) (Workspace, error) {
	return resolveWorkspace(ctx, tx, connection, selector, false)
}

// resolveWorkspace resolves a launch destination, or with action set, a
// project action's target (blocked and harness-archived rows too).
func resolveWorkspace(ctx context.Context, tx store.Tx, connection int64, selector string, action bool) (Workspace, error) {
	if connection <= 0 || selector == "" {
		return Workspace{}, DestinationRequired()
	}
	rows, err := tx.Projects().WorkspaceRows(ctx)
	if err != nil {
		return Workspace{}, err
	}
	for _, row := range rows {
		if row.ConnectionID != connection || !row.ConnectionActive || !row.Available || row.HarnessArchived && !action ||
			WorkspaceID(connection, row.ExternalID, row.Workspace.Workspace) != selector {
			continue
		}
		status, err := tx.Connections().WorkspaceRefresh(ctx, connection)
		if err != nil {
			return Workspace{}, err
		}
		if status.RefreshedAt == nil || status.LastError != nil {
			break
		}
		if row.BlockedReason != "" && !action {
			return Workspace{}, DestinationBlocked(row.BlockedReason)
		}
		row.WorkspaceID = selector
		return row.Workspace, nil
	}
	return Workspace{}, DestinationUnavailable()
}

func legacyDestination(ctx context.Context, tx store.Tx, project, connection int64, binding *int64) (*WorkspacePin, error) {
	if binding != nil {
		if err := validateBinding(ctx, tx, project, connection, binding); err != nil {
			return nil, err
		}
		b, err := tx.Projects().Binding(ctx, *binding)
		if err != nil {
			return nil, err
		}
		return &WorkspacePin{ExternalID: b.ExternalProjectID, Root: b.Workspace}, nil
	}
	if project == 0 || connection == 0 {
		return nil, nil
	}
	p, err := tx.Projects().Get(ctx, project)
	if err != nil {
		return nil, err
	}
	var pin *WorkspacePin
	for _, b := range p.Bindings {
		if b.ConnectionID == connection && b.ConnectionActive && b.Primary && b.Status == "available" {
			moved, err := groupedElsewhere(ctx, tx, project, b)
			if err != nil {
				return nil, err
			}
			if moved {
				continue
			}
			if pin != nil {
				return nil, nil
			}
			pin = &WorkspacePin{ExternalID: b.ExternalProjectID, Root: b.Workspace}
		}
	}
	return pin, nil
}

// groupedElsewhere reports whether a binding's workspace now belongs to
// another project's group (a person moved it, or grouping placed it there).
// Such a legacy binding no longer selects the workspace for its project.
func groupedElsewhere(ctx context.Context, tx store.Tx, project int64, b ProjectBinding) (bool, error) {
	_, group, err := tx.Projects().WorkspaceProjectReferences(ctx, b)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return group != nil && *group != project, nil
}

// creationDestination runs under the identity lock. When the caller leaves
// project context open, use the current group or record historical context.
func creationDestination(ctx context.Context, tx store.Tx, connection, project int64, binding *int64, selector string) (int64, *WorkspacePin, error) {
	if project != 0 || selector == "" {
		var err error
		project, err = projectID(ctx, tx, project)
		if err != nil {
			return 0, nil, err
		}
	}
	if selector == "" {
		pin, err := legacyDestination(ctx, tx, project, connection, binding)
		return project, pin, err
	}
	if binding != nil {
		return 0, nil, Invalid("Choose workspaceId or the legacy bindingId.")
	}
	w, err := resolveDestination(ctx, tx, connection, selector)
	if err != nil {
		return 0, nil, err
	}
	if project == 0 {
		switch {
		case w.GroupProjectID != nil:
			project = *w.GroupProjectID
		case w.ProjectID != nil:
			project = *w.ProjectID
		default:
			b := ProjectBinding{ConnectionID: connection, ExternalProjectID: w.ExternalID, Workspace: w.Workspace}
			project, err = historicalWorkspaceProject(ctx, tx, b, WorkspaceTitle(w.Title, w.Workspace))
			if err != nil {
				return 0, nil, err
			}
		}
	}
	return project, pinOf(w), nil
}

// destinationPatch resolves an update's binding and pin. When the patch picks
// a new workspace and names no project, the work follows that workspace's
// project as on creation (its group, else its recorded project; unset when
// it has neither). Re-pinning the same workspace never moves work: a later
// group move leaves recorded work in place (ADR 0010).
func destinationPatch(ctx context.Context, tx store.Tx, project, connection int64, current *WorkspacePin, p, c, b Optional[int64], selector Optional[string]) (Optional[int64], Optional[int64], Optional[WorkspacePin], error) {
	var pin Optional[WorkspacePin]
	var follow Optional[int64]
	nextProject, nextConnection := project, connection
	if p.Set {
		nextProject = p.V
	}
	if c.Set {
		nextConnection = c.V
	}
	if selector.Set {
		if b.Set && !b.Null {
			return follow, b, pin, Invalid("Choose workspaceId or the legacy bindingId.")
		}
		pin = Optional[WorkspacePin]{Set: true, Null: selector.Null}
		if !selector.Null {
			w, err := resolveDestination(ctx, tx, nextConnection, selector.V)
			if err != nil {
				return follow, b, pin, err
			}
			pin.V = *pinOf(w)
			if moved := nextConnection != connection || !equalPtr(current, &pin.V); !p.Set && moved {
				id, err := followedProject(ctx, tx, project, w)
				if err != nil {
					return follow, b, pin, err
				}
				follow = Optional[int64]{Set: id != 0, V: id}
			}
		}
		return follow, Optional[int64]{Set: true, Null: true}, pin, nil
	}
	if !b.Set && nextConnection == connection {
		// Project-only changes cannot alter a launch pin.
		return follow, b, pin, nil
	}
	if !b.Set {
		b = Optional[int64]{Set: true, Null: true}
	}
	selected, err := legacyDestination(ctx, tx, nextProject, nextConnection, b.Ptr())
	pin = Optional[WorkspacePin]{Set: true, Null: selected == nil}
	if selected != nil {
		pin.V = *selected
	}
	return follow, b, pin, err
}

// followedProject is the project work in current moves to when an update
// picks workspace w and names no project (0: it stays). Work stays in a
// project the workspace already belongs to, by group or active binding.
// Otherwise it moves to the workspace's home in the work's own team: its
// group project, else its bound project. Another team's project is never a
// home: work scopes pin team and project together.
func followedProject(ctx context.Context, tx store.Tx, current int64, w Workspace) (int64, error) {
	var homes []int64
	for _, id := range []*int64{w.GroupProjectID, w.ProjectID} {
		if id == nil {
			continue
		}
		home, err := tx.Projects().CanonicalID(ctx, *id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if home == current {
			return 0, nil
		}
		homes = append(homes, home)
	}
	team, err := projectScope(ctx, tx, current)
	if err != nil {
		return 0, err
	}
	for _, home := range homes {
		scope, err := projectScope(ctx, tx, home)
		if err != nil {
			return 0, err
		}
		if scope == team {
			return home, nil
		}
	}
	return 0, nil
}

// teamScope is a project's team; scoped false: none (a legacy row).
type teamScope struct {
	team   int64
	scoped bool
}

func projectScope(ctx context.Context, tx store.Tx, project int64) (teamScope, error) {
	team, err := tx.Scopes().ProjectTeam(ctx, project)
	if errors.Is(err, store.ErrNotFound) {
		return teamScope{}, nil
	}
	return teamScope{team: team, scoped: err == nil}, err
}

func verifiedPin(ctx context.Context, tx store.Tx, connection int64, pin *WorkspacePin) (Workspace, error) {
	if pin == nil {
		return Workspace{}, DestinationRequired()
	}
	return resolveDestination(ctx, tx, connection, selectorOf(connection, pin))
}

func workDestination(ctx context.Context, tx store.Tx, task Task) (LaunchDestination, error) {
	if _, err := verifiedPin(ctx, tx, connID(task.ConnectionID), task.WorkspacePin); err != nil {
		var conflict *ConflictError
		if task.BindingID != nil && errors.As(err, &conflict) && conflict.Code == "destination_unavailable" {
			return LaunchDestination{}, BindingUnavailable()
		}
		return LaunchDestination{}, err
	}
	d := LaunchDestination{ConnectionID: connID(task.ConnectionID), ExternalProjectID: task.WorkspacePin.ExternalID, Workspace: task.WorkspacePin.Root}
	// Binding evidence is optional and never supplies launch identity.
	b, err := tx.Projects().ActiveWorkspaceBinding(ctx, d.ConnectionID, d.ExternalProjectID, d.Workspace)
	if err == nil && b.ProjectID == task.ProjectID {
		d.BindingID, d.BindingRevision = b.ID, b.Revision
	} else if err != nil && !errors.Is(err, ErrNotFound) {
		return LaunchDestination{}, err
	}
	return d, nil
}

func historicalWorkspaceProject(ctx context.Context, tx store.Tx, b ProjectBinding, title string) (int64, error) {
	pr := tx.Projects()
	historical, group, err := pr.WorkspaceProjectReferences(ctx, b)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return 0, err
	}
	if historical != nil {
		return *historical, nil
	}
	state, err := loadIdentity(ctx, pr, b.ConnectionID)
	if err != nil {
		return 0, err
	}
	i, ok := state.byRef[workspaceRef{b.ConnectionID, b.ExternalProjectID, b.Workspace}]
	if !ok || !state.rows[i].Available || state.rows[i].HarnessArchived {
		return 0, Conflict("workspace is unavailable; refresh and retry")
	}
	row := state.rows[i]
	var id int64
	if group != nil {
		id = *group
	} else {
		id = projectmatch.NewResolver(state.input).StrongProject(state.input.Workspaces[i])
	}
	if id == 0 {
		title := splitProjectTitle(title, store.ProjectSplitWorkspace{
			Title: row.Title, Workspace: row.Workspace.Workspace, ExternalID: row.ExternalID,
		}, row.ExternalID)
		id, err = pr.Insert(ctx, title, ActingUser(ctx), ActingMachine(ctx))
		if err != nil {
			return 0, err
		}
		if err := placeProject(ctx, tx, id, row.TeamID); err != nil {
			return 0, err
		}
	}
	return id, pr.SetHistoricalWorkspaceProject(ctx, b, id)
}
