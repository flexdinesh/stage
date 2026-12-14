package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
)

func (s *server) runSync(w http.ResponseWriter, r *http.Request) error {
	if _, ok := db.WorkViewerFrom(r.Context()); ok {
		return s.runTeamSync(w, r)
	}
	// An unconfigured connection is skipped once another one is configured,
	// so a fresh server with one harness set up syncs only that one.
	var skip []int64
	configured := false
	s.connectors().Each(func(_ int64, _ harness.Descriptor, c harness.Connector) {
		sum := c.Summary(r.Context())
		if sum.Configured {
			configured = true
		} else if sum.ConnectionID != 0 {
			skip = append(skip, sum.ConnectionID)
		}
	})
	if !configured {
		skip = nil
	}
	res, err := s.Engine.Discovery.FullSync(r.Context(), skip...)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

// runTeamSync is POST /api/sync on a Teams request (#895): it enumerates the
// team's connections the caller may use first, probes only their
// connectors, and refreshes only them. Other teams' and unshared
// connections are never touched.
func (s *server) runTeamSync(w http.ResponseWriter, r *http.Request) error {
	use, err := s.Store.TeamConnectionUse(r.Context())
	if err != nil {
		return err
	}
	usable := map[int64]bool{}
	for _, id := range use.IDs() {
		usable[id] = true
	}
	skip := map[int64]bool{}
	configured := false
	s.connectors().Each(func(machine int64, d harness.Descriptor, c harness.Connector) {
		if !usable[s.Store.ActiveID(machine, d.Kind)] {
			return
		}
		sum := c.Summary(r.Context())
		if sum.Configured {
			configured = true
		} else if sum.ConnectionID != 0 {
			skip[sum.ConnectionID] = true
		}
	})
	var only []int64
	for _, id := range use.IDs() {
		if !configured || !skip[id] {
			only = append(only, id)
		}
	}
	res, err := s.Engine.Discovery.FullSyncOnly(r.Context(), only)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

// refreshWorkspaces persists a complete live inventory without applying the resolver.
func (s *server) refreshWorkspaces(ctx context.Context, connection int64) ([]execution.WorkspaceInfo, error) {
	ws, _, err := s.Engine.Discovery.RefreshInventory(ctx, connection)
	return ws, err
}

type workspaceInventoryStatus struct {
	db.WorkspaceRefresh
	State string `json:"state"`
}

func (s *server) inventoryStatus(c db.HarnessConnection, refresh db.WorkspaceRefresh) workspaceInventoryStatus {
	state := "ready"
	_, adapterErr := s.Engine.Connections.Adapter(c.ID)
	switch {
	case !c.Active:
		state = "retired"
	case !s.Engine.Connections.Online(c.MachineID):
		state = "offline"
	case adapterErr != nil:
		state = "unavailable"
	case s.Engine.Discovery.RefreshingInventory(c.ID):
		state = "refreshing"
	case refresh.LastError != nil:
		state = "stale"
	case refresh.RefreshedAt == nil:
		state = "pending"
	}
	return workspaceInventoryStatus{WorkspaceRefresh: refresh, State: state}
}

func (s *server) workspaces(w http.ResponseWriter, r *http.Request) error {
	id, err := s.connectionPath(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := s.Store.GetHarnessConnection(ctx, id)
	if err != nil {
		return err
	}
	if c.ForgottenAt != nil {
		return db.ErrNotFound
	}
	if c.Active && r.URL.Query().Get("refresh") != "false" && !s.Engine.Discovery.RefreshingInventory(id) {
		var failed *db.HarnessError
		if _, err := s.refreshWorkspaces(ctx, id); err != nil && !errors.As(err, &failed) {
			return err
		}
	}
	ws, status, err := s.workspaceCatalog(ctx, c)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspaces": ws, "inventory": status})
	return nil
}

// workspaceCatalog is c's stored inventory as clients list it: rows stay
// available only while the inventory is ready, or while its machine is
// offline after a complete refresh.
func (s *server) workspaceCatalog(ctx context.Context, c db.HarnessConnection) ([]db.Workspace, workspaceInventoryStatus, error) {
	ws, refresh, err := s.Store.WorkspaceCatalog(ctx, c.ID)
	if err != nil {
		return nil, workspaceInventoryStatus{}, err
	}
	status := s.inventoryStatus(c, refresh)
	// An offline machine keeps its last complete inventory choosable: work can
	// be planned there and starts once the machine is back.
	lastKnown := status.State == "offline" && refresh.LastError == nil && refresh.RefreshedAt != nil
	if status.State != "ready" && !lastKnown {
		for i := range ws {
			ws[i].Available = false
		}
	}
	return ws, status, nil
}

// projectWorkspaces are the workspaces on connection c a task of project
// may be pinned to: listed, not blocked, and grouped in that project (as
// clients suggest one).
func (s *server) projectWorkspaces(ctx context.Context, c db.HarnessConnection, project int64) ([]string, error) {
	ws, _, err := s.workspaceCatalog(ctx, c)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, w := range ws {
		if w.Available && !w.HarnessArchived && w.WorkspaceID != "" && w.BlockedReason == "" &&
			w.GroupProjectID != nil && *w.GroupProjectID == project {
			out = append(out, w.WorkspaceID)
		}
	}
	return out, nil
}
