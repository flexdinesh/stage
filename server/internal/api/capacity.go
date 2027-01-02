package api

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/coordinator"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/machineload"
)

// Machine capacity and Auto placement (docs/reference/machine.md "Capacity", ADR
// 0040).

// loadedReason says why l reads busy ("": it does not).
func loadedReason(l machineload.Load) string {
	if l.Level != machineload.Busy && l.Level != machineload.Overloaded {
		return ""
	}
	if len(l.Reasons) > 0 {
		return l.Reasons[0].Message
	}
	return string(l.Level)
}

// fleet is the server's coordinator.Fleet.
type fleet struct{ s *server }

// machineOn reports whether machine id takes work now.
func (s *server) machineOn(id int64) bool {
	return id == s.Engine.Connections.Machines().DefaultID() || s.Channels.Presence(id).Online && s.Engine.Connections.Online(id)
}

func (f fleet) Candidates(ctx context.Context, t db.Task, use func([]int64) (db.Usable, error)) ([]coordinator.Candidate, []string, error) {
	ms, err := f.s.Store.ListMachines(ctx)
	if err != nil {
		return nil, nil, err
	}
	kind := t.HarnessKind()
	ids := []int64{}
	on := map[int64]int64{}
	for _, m := range ms {
		for _, c := range m.Connections {
			if c.Harness == kind {
				on[m.ID] = c.ID
				ids = append(ids, c.ID)
			}
		}
	}
	allowed, err := use(ids)
	if err != nil {
		return nil, nil, err
	}
	var can []coordinator.Candidate
	var not []string
	for _, m := range ms {
		connection := on[m.ID]
		if connection == 0 || !allowed.Has(connection) {
			continue
		}
		label := cmp.Or(m.Label, "This computer")
		if !f.s.machineOn(m.ID) {
			not = append(not, label+": offline")
			continue
		}
		workspace := t.WorkspaceID
		if connection != t.Connection() {
			c, err := f.s.Store.GetHarnessConnection(ctx, connection)
			if err != nil {
				return nil, nil, err
			}
			ws, err := f.s.projectWorkspaces(ctx, c, t.ProjectID)
			if err != nil {
				return nil, nil, err
			}
			if len(ws) == 0 {
				not = append(not, label+": no workspace of "+t.ProjectTitle)
				continue
			}
			if len(ws) > 1 {
				not = append(not, fmt.Sprintf("%s: %d workspaces of %s, so pick one yourself", label, len(ws), t.ProjectTitle))
				continue
			}
			workspace = ws[0]
		}
		can = append(can, coordinator.Candidate{Machine: m.ID, Label: label, Connection: connection, Workspace: workspace,
			RunLimit: m.RunLimit, Loaded: loadedReason(f.s.Load.Load(m.ID, true))})
	}
	return can, not, nil
}

func (f fleet) Fit(ctx context.Context, t db.Task, c coordinator.Candidate) (db.Placement, error) {
	none := db.Placement{}
	if len(t.Attachments) > 0 {
		if err := f.s.requireImages(ctx, taskDestination{c.Connection, c.Workspace}); err != nil {
			return none, err
		}
	}
	if c.Connection == t.Connection() {
		if err := f.s.validateWorkspaceSelection(ctx, taskDestination{c.Connection, c.Workspace}, t.ExecutionConfig); err != nil {
			return none, err
		}
		p := db.Placement{Connection: c.Connection, WorkspaceID: c.Workspace}
		if t.ExecutionConfig != nil {
			p.Config = *t.ExecutionConfig
		}
		return p, nil
	}
	w := serverTargets{s: f.s, labels: map[int64]string{}, use: db.AllConnections()}
	r, err := resolveMemberTarget(ctx, w, t, treeTargetRequest{MachineID: &c.Machine})
	if err != nil {
		return none, err
	}
	if r.skip != nil {
		return none, db.Invalid("%s", r.skip.Reason)
	}
	return db.Placement{Connection: r.connection, WorkspaceID: r.workspace, Config: r.config}, nil
}

func (f fleet) Discovery(ctx context.Context, project, machine int64, cli string) string {
	// A shared server's launch text can be read by people who may not see
	// every machine: agents there read their own view from capacity.
	if personal, err := f.s.Store.PersonalServer(ctx); err != nil || !personal {
		return ""
	}
	got, err := f.s.capacity(ctx, resourceView{}, project, machine)
	if err != nil {
		f.s.log.Warn("list machines for launch", "err", err)
		return ""
	}
	return got.Discovery(cli)
}

// capacity is each machine v may see and what it takes now: for project (0:
// any), asked from machine here (0: the server's).
func (s *server) capacity(ctx context.Context, v resourceView, project, here int64) (contract.Capacity, error) {
	out := contract.Capacity{Machines: []contract.MachineCapacity{}}
	titles := map[int64]string{}
	if project != 0 {
		p, err := s.Store.GetProject(ctx, project)
		if err != nil {
			return out, err
		}
		out.Project = &contract.CapacityProject{ID: p.ID, Title: p.Title}
	} else {
		ps, err := s.Store.ListProjects(ctx, "false")
		if err != nil {
			return out, err
		}
		for _, p := range ps {
			titles[p.ID] = p.Title
		}
	}
	if here == 0 {
		here = s.Engine.Connections.Machines().DefaultID()
	}
	ms, err := s.Store.ListMachines(ctx)
	if err != nil {
		return out, err
	}
	unset := map[int64]bool{} // connections no one has set up
	s.connectors().Each(func(machine int64, d harness.Descriptor, c harness.Connector) {
		if sum := c.Summary(ctx); sum.ConnectionID != 0 && !sum.Configured {
			unset[sum.ConnectionID] = true
		}
	})
	for _, m := range ms {
		if !v.machineVisible(m.ID) {
			continue
		}
		full := s.toMachineJSON(ctx, m)
		c := contract.MachineCapacity{ID: m.ID, Label: cmp.Or(m.Label, "This computer"), OS: full.OS, Distro: full.Distro, Here: m.ID == here,
			Online: full.Online, Load: string(full.Load.Level), Harnesses: []contract.HarnessCapacity{}}
		owner := !v.enforced || v.inv.Machines[m.ID].Share
		busy, runs, err := s.machineBusy(ctx, m, full.Load.Load, owner)
		if err != nil {
			return out, err
		}
		c.Busy, c.BusyReason = busy != "", busy
		if owner {
			c.Runs, c.RunLimit = &runs, m.RunLimit
		}
		found := map[int64]bool{}
		for _, mc := range m.Connections {
			if unset[mc.ID] || !v.connectionVisible(mc.ID, m.ID) {
				continue
			}
			conn, err := s.Store.GetHarnessConnection(ctx, mc.ID)
			if err != nil {
				return out, err
			}
			ws, _, err := s.workspaceCatalog(ctx, conn)
			if err != nil {
				return out, err
			}
			h := contract.HarnessCapacity{ConnectionID: mc.ID, Harness: mc.Harness, Name: s.registry().Name(mc.Harness)}
			for _, w := range ws {
				if !launchable(w) {
					continue
				}
				found[*w.GroupProjectID] = true
				if *w.GroupProjectID == project {
					h.Workspaces = append(h.Workspaces, contract.CapacityWorkspace{WorkspaceID: w.WorkspaceID, Path: w.Workspace})
				}
			}
			if project == 0 || len(h.Workspaces) > 0 {
				c.Harnesses = append(c.Harnesses, h)
			}
		}
		for id := range found {
			if title, ok := titles[id]; ok {
				c.Projects = append(c.Projects, contract.CapacityProject{ID: id, Title: title})
			}
		}
		slices.SortFunc(c.Projects, func(a, b contract.CapacityProject) int { return cmp.Compare(a.ID, b.ID) })
		switch {
		case !full.Online:
			c.Unusable = "offline"
		case len(c.Harnesses) == 0 && out.Project != nil:
			c.Unusable = "no workspace of " + out.Project.Title
		case len(c.Harnesses) == 0:
			c.Unusable = "no harness set up"
		default:
			c.Usable = true
		}
		out.Machines = append(out.Machines, c)
	}
	return out, nil
}

// machineBusy is why m is busy ("": it is not) and its runs. Someone else's
// machine reads busy without its numbers.
func (s *server) machineBusy(ctx context.Context, m db.MachineInfo, l machineload.Load, owner bool) (string, int, error) {
	runs, err := s.Store.ActiveRunCount(ctx, m.ID)
	if err != nil {
		return "", 0, err
	}
	why := coordinator.Busy(runs, m.RunLimit, loadedReason(l))
	if why != "" && !owner {
		why = "busy"
	}
	return why, runs, nil
}

// launchable: a workspace of a project that work can start in.
func launchable(w db.Workspace) bool {
	return w.Available && !w.HarnessArchived && w.WorkspaceID != "" && w.BlockedReason == "" && w.GroupProjectID != nil
}

// getCapacity is GET /api/capacity[?projectId=].
func (s *server) getCapacity(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var project int64
	if q := r.URL.Query().Get("projectId"); q != "" {
		id, err := strconv.ParseInt(q, 10, 64)
		if err != nil || id < 1 {
			return db.Invalid("projectId must be a positive number")
		}
		if project, err = s.projectID(ctx, id); err != nil {
			return err
		}
	}
	v, err := s.resourceView(ctx)
	if err != nil {
		return err
	}
	var here int64
	if id := db.ActingMachine(ctx); id != nil {
		here = *id
	}
	out, err := s.capacity(ctx, v, project, here)
	if err != nil {
		return err
	}
	if !v.enforced {
		n, err := s.Store.WaitingForMachine(ctx)
		if err != nil {
			return err
		}
		out.Waiting = &n
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}
