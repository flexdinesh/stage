package db

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Team catalog (ADR 0033 "Projects", docs/storage.md "Team catalog", #895).
// On a Teams v1 request every member sees the team's projects, but only the
// catalog rows, bindings and destinations on connections they may use, and
// nothing derived from rows they may not: group members, states, related
// groups, repositories and import summaries are computed from visible rows
// only. A discovered group with no work, schedules or snippets appears only
// to viewers who can use one of its members, so unshared inventory and its
// folder names stay with its owner. Without a work viewer (legacy servers,
// background work) nothing is filtered.

// catalogScope is a request's catalog view, verified in the acting
// transaction.
type catalogScope struct {
	viewer bool
	team   int64
	usable Usable
}

// loadCatalogScope rechecks the viewer's membership and evaluates its
// connection use in tx.
func loadCatalogScope(ctx context.Context, tx store.Tx) (catalogScope, error) {
	v, ok := WorkViewerFrom(ctx)
	if !ok {
		return catalogScope{usable: AllConnections()}, nil
	}
	if _, err := currentScope(ctx, tx, v); err != nil {
		return catalogScope{}, err
	}
	u, err := usableConnections(ctx, tx)
	if err != nil {
		return catalogScope{}, err
	}
	return catalogScope{viewer: true, team: v.TeamID, usable: u}, nil
}

// connection reports whether the viewer may use connection of team.
func (c catalogScope) connection(team, connection int64) bool {
	return !c.viewer || team == c.team && c.usable.Has(connection)
}

// row reports whether the viewer sees a catalog row.
func (c catalogScope) row(w store.StoredWorkspace) bool {
	return c.connection(w.TeamID, w.ConnectionID)
}

// rows keeps the visible catalog rows.
func (c catalogScope) rows(rows []store.StoredWorkspace) []store.StoredWorkspace {
	if !c.viewer {
		return rows
	}
	out := make([]store.StoredWorkspace, 0, len(rows))
	for _, r := range rows {
		if c.row(r) {
			out = append(out, r)
		}
	}
	return out
}

// binding reports whether the viewer sees a project's binding (its
// connection must be the project's team's and usable).
func (c catalogScope) binding(p Project, b ProjectBinding) bool {
	return c.connection(p.TeamID, b.ConnectionID)
}

// project reports whether the viewer sees p, given the visible rows: a
// project of the team, unless it is a discovered group nobody references
// whose members and bindings the viewer cannot use.
func (c catalogScope) project(p Project, visible []store.StoredWorkspace) bool {
	if !c.viewer {
		return true
	}
	if p.TeamID != c.team {
		return false
	}
	if !p.CatalogGroup || p.Referenced {
		return true
	}
	for _, r := range visible {
		if r.GroupProjectID != nil && *r.GroupProjectID == p.ID {
			return true
		}
	}
	for _, b := range p.Bindings {
		if c.binding(p, b) {
			return true
		}
	}
	return false
}

// trim drops the bindings the viewer cannot use and recomputes the
// repositories from the rest.
func (c catalogScope) trim(p Project) Project {
	if !c.viewer {
		return p
	}
	bindings := make([]ProjectBinding, 0, len(p.Bindings))
	repos := []string{}
	for _, b := range p.Bindings {
		if !c.binding(p, b) {
			continue
		}
		bindings = append(bindings, b)
		if b.Remote != "" && !slices.Contains(repos, b.Remote) {
			repos = append(repos, b.Remote)
		}
	}
	slices.Sort(repos)
	p.Bindings, p.Repos = bindings, repos
	return p
}

// projects keeps and trims the visible projects.
func (c catalogScope) projects(ps []Project, visible []store.StoredWorkspace) []Project {
	if !c.viewer {
		return ps
	}
	out := make([]Project, 0, len(ps))
	for _, p := range ps {
		if c.project(p, visible) {
			out = append(out, c.trim(p))
		}
	}
	return out
}

// visibleRows reads the catalog rows the scope sees (nil without a viewer,
// when no filtering needs them).
func (c catalogScope) visibleRows(ctx context.Context, tx store.Tx) ([]store.StoredWorkspace, error) {
	if !c.viewer {
		return nil, nil
	}
	rows, err := tx.Projects().WorkspaceRows(ctx)
	if err != nil {
		return nil, err
	}
	return c.rows(rows), nil
}

func projectNotFound(id int64) error { return fmt.Errorf("project %d: %w", id, ErrNotFound) }

// visibleProject resolves id (a merged alias resolves) to a project the
// request's viewer sees, trimmed; another team's project, or a discovered
// group the viewer cannot use, reads as absent.
func visibleProject(ctx context.Context, tx store.Tx, c catalogScope, id int64) (Project, error) {
	canonical, err := projectID(ctx, tx, id)
	if err != nil {
		return Project{}, err
	}
	p, err := tx.Projects().Get(ctx, canonical)
	if err != nil {
		return Project{}, err
	}
	if !c.viewer {
		return p, nil
	}
	rows, err := c.visibleRows(ctx, tx)
	if err != nil {
		return Project{}, err
	}
	if !c.project(p, rows) {
		return Project{}, projectNotFound(id)
	}
	return c.trim(p), nil
}

// ResolveTeamDestination is the scoped launch destination lookup for direct
// starts (#898): on a Teams request the connection must be the viewer's
// team's, on a live registration, usable by the caller now (owner, machine
// grant or connection grant), and the selector one exact, launchable row of
// its current catalog; with project, the row must belong to that project's
// group. Anything else outside the caller's access reads as absent.
func (s *Store) ResolveTeamDestination(ctx context.Context, connection int64, selector string, project *int64) (Workspace, error) {
	return read(ctx, s, func(tx store.Tx) (Workspace, error) {
		c, err := loadCatalogScope(ctx, tx)
		if err != nil {
			return Workspace{}, err
		}
		if !c.viewer {
			return Workspace{}, ErrNoTeamScope
		}
		if connection <= 0 || selector == "" {
			return Workspace{}, DestinationRequired()
		}
		absent := fmt.Errorf("harness connection %d: %w", connection, ErrNotFound)
		team, err := tx.Scopes().ConnectionTeam(ctx, connection)
		if errors.Is(err, store.ErrNotFound) || err == nil && team != c.team {
			return Workspace{}, absent
		}
		if err != nil {
			return Workspace{}, err
		}
		live, err := liveRegistration(ctx, tx, team, connection)
		if err != nil {
			return Workspace{}, err
		}
		if !live || !c.usable.Has(connection) {
			return Workspace{}, absent
		}
		w, err := resolveDestination(ctx, tx, connection, selector)
		if err != nil || project == nil {
			return w, err
		}
		p, err := visibleProject(ctx, tx, c, *project)
		if err != nil {
			return Workspace{}, err
		}
		if w.GroupProjectID == nil || *w.GroupProjectID != p.ID {
			return Workspace{}, &ConflictError{Code: "destination_outside_project", Msg: "That workspace is not in this project. Choose one of the project's destinations."}
		}
		return w, nil
	})
}

// TeamConnectionUse is the request's usable connections: on a Teams request
// the viewer's team's not forgotten connections the caller may use now
// (#895 sync enumerates them before probing anything); without a viewer,
// every connection.
func (s *Store) TeamConnectionUse(ctx context.Context) (Usable, error) {
	return read(ctx, s, func(tx store.Tx) (Usable, error) {
		c, err := loadCatalogScope(ctx, tx)
		if err != nil || !c.viewer {
			return AllConnections(), err
		}
		conns, err := tx.Scopes().TeamConnections(ctx, c.team)
		if err != nil {
			return Usable{}, err
		}
		var ids []int64
		for _, conn := range conns {
			if c.usable.Has(conn.ConnectionID) {
				ids = append(ids, conn.ConnectionID)
			}
		}
		return UsableConnections(ids...), nil
	})
}

// liveRegistration reports whether connection is a not forgotten connection
// of a not removed registration of team.
func liveRegistration(ctx context.Context, tx store.Tx, team, connection int64) (bool, error) {
	conns, err := tx.Scopes().TeamConnections(ctx, team)
	if err != nil {
		return false, err
	}
	var machine int64
	for _, c := range conns {
		if c.ConnectionID == connection {
			machine = c.MachineID
		}
	}
	if machine == 0 {
		return false, nil
	}
	regs, err := tx.Scopes().TeamRegistrations(ctx, team)
	if err != nil {
		return false, err
	}
	for _, r := range regs {
		if r.MachineID == machine {
			return true, nil
		}
	}
	return false, nil
}
