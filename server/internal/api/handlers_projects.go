package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/auth"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
)

func (s *server) projectID(ctx context.Context, id int64) (int64, error) {
	return s.Store.ProjectID(ctx, id)
}

func (s *server) projectView(p db.Project) db.Project {
	registry := s.registry()
	for _, b := range p.Bindings {
		for i := range b.Facts {
			if b.Facts[i].ID == "archived" {
				b.Facts[i].Value = "in " + registry.Name(b.Harness)
			}
		}
	}
	return p
}

func (s *server) projectPath(r *http.Request) (int64, error) {
	id, err := pathID(r)
	if err != nil {
		return 0, err
	}
	return s.projectID(r.Context(), id)
}

func (s *server) listProjects(w http.ResponseWriter, r *http.Request) error {
	archived := r.URL.Query().Get("archived")
	if archived != "" {
		if err := validEnum("archived", archived, []string{"true", "false", "all"}); err != nil {
			return err
		}
	}
	ps, err := s.Store.ListProjects(r.Context(), archived)
	if err != nil {
		return err
	}
	if projectSummaryRequest(r) {
		destinations, err := s.destinations(r.Context())
		if err != nil {
			return err
		}
		summaries := make([]db.ProjectSummary, 0, len(ps))
		for _, p := range ps {
			summaries = append(summaries, projectSummary(p))
		}
		groups, err := s.Store.ListProjectGroupSummaries(r.Context(), archived)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]any{"projects": summaries, "groups": groups, "destinations": destinations})
		return nil
	}
	imports, err := s.Store.ImportSummaries(r.Context())
	if err != nil {
		return err
	}
	for i := range ps {
		ps[i] = s.projectView(ps[i])
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": ps, "imports": imports})
	return nil
}

func (s *server) createProject(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Title    string          `json:"title"`
		Bindings json.RawMessage `json:"bindings"`
	}
	if err := decodeStrict(r, &in); err != nil {
		return err
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return db.Invalid("title is required")
	}
	if in.Bindings != nil {
		return db.Invalid("Project bindings were retired. Use POST /api/project-groups/membership to group an exact workspace.")
	}
	p, err := s.Store.InsertProject(r.Context(), db.Project{Title: in.Title})
	if err != nil {
		return err
	}
	if projectSummaryRequest(r) {
		writeJSON(w, http.StatusCreated, projectSummary(p))
		return nil
	}
	writeJSON(w, http.StatusCreated, s.projectView(p))
	return nil
}

func (s *server) getProject(w http.ResponseWriter, r *http.Request) error {
	id, err := s.projectPath(r)
	if err != nil {
		return err
	}
	p, err := s.Store.GetProject(r.Context(), id)
	if err != nil {
		return err
	}
	if projectSummaryRequest(r) {
		writeJSON(w, http.StatusOK, projectSummary(p))
		return nil
	}
	writeJSON(w, http.StatusOK, s.projectView(p))
	return nil
}

// plannedConnection: id has an adapter or is a connector's active
// connection (set up or not).
func (s *server) plannedConnection(ctx context.Context, id int64) error {
	if _, _, ok := s.connectors().Owner(ctx, id); ok {
		return nil
	}
	_, err := s.Engine.Connections.Adapter(id)
	return err
}

// requireActiveConnection refuses a retired connection.
func (s *server) requireActiveConnection(id int64) error {
	active, err := s.Store.ConnectionActive(id)
	if err != nil {
		return err
	}
	if !active {
		return db.ConnectionRetired()
	}
	return nil
}

// connectionPath is the {connectionId} path value.
func (s *server) connectionPath(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("connectionId"), 10, 64)
	if err != nil || id < 1 {
		return 0, db.Invalid("Choose a valid harness connection.")
	}
	return id, nil
}

func (s *server) updateProject(w http.ResponseWriter, r *http.Request) error {
	id, err := s.projectPath(r)
	if err != nil {
		return err
	}
	// An omitted field keeps its current value.
	var in struct {
		Title    *string `json:"title"`
		Archived *bool   `json:"archived"`
	}
	if err = decodeStrict(r, &in); err != nil {
		return err
	}
	p, err := s.Store.UpdateProject(r.Context(), id, in.Title, in.Archived)
	if err != nil {
		return err
	}
	if projectSummaryRequest(r) {
		writeJSON(w, http.StatusOK, projectSummary(p))
		return nil
	}
	writeJSON(w, http.StatusOK, s.projectView(p))
	return nil
}

// connections lists every connection: the active one per harness (when
// usable) and the replaced ones, so tasks on them still name their harness.
// On Teams v1 shared servers it lists only connections the caller can use.
func (s *server) connections(w http.ResponseWriter, r *http.Request) error {
	v, err := s.resourceView(r.Context())
	if err != nil {
		return err
	}
	cs, err := s.Store.Connections(r.Context())
	if err != nil {
		return err
	}
	out := []any{}
	for _, c := range cs {
		if !v.connectionVisible(c.ID, c.MachineID) {
			continue
		}
		if !c.Active || s.plannedConnection(r.Context(), c.ID) == nil {
			out = append(out, connectionView(v, s.configured(r.Context(), c)))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"connections": out})
	return nil
}

// connectionAccessJSON is the caller's effective access to a connection
// (Teams v1 shared servers only).
type connectionAccessJSON struct {
	Use       bool               `json:"use"`
	Configure bool               `json:"configure"`
	Sources   []auth.GrantSource `json:"sources"`
	Owner     accessOwnerJSON    `json:"owner"`
	// Shared summarizes the connection's own grants, for its owner only.
	Shared *accessSharedJSON `json:"shared,omitempty"`
}

type connectionJSON struct {
	db.HarnessConnection
	Access *connectionAccessJSON `json:"access,omitempty"`
}

// connectionMinimalJSON is a connection the caller may use but not
// configure: no settings, counts or new-task configuration.
type connectionMinimalJSON struct {
	ID         int64                `json:"id"`
	MachineID  int64                `json:"machineId"`
	Harness    string               `json:"harness"`
	Label      string               `json:"label"`
	Active     bool                 `json:"active"`
	Configured bool                 `json:"configured"`
	RetiredAt  *string              `json:"retiredAt"`
	Access     connectionAccessJSON `json:"access"`
}

// connectionView is c as the caller may see it.
func connectionView(v resourceView, c db.HarnessConnection) any {
	if !v.enforced || v.machineAgent() {
		return c
	}
	a := v.inv.Connections[c.ID]
	access := connectionAccessJSON{Use: a.Use, Configure: a.Configure, Sources: a.Sources, Owner: viewOwner(a.Owner), Shared: viewShared(a.Shared)}
	if access.Sources == nil {
		access.Sources = []auth.GrantSource{}
	}
	if a.Configure {
		return connectionJSON{HarnessConnection: c, Access: &access}
	}
	return connectionMinimalJSON{ID: c.ID, MachineID: c.MachineID, Harness: c.Harness, Label: c.Label, Active: c.Active,
		Configured: c.Configured, RetiredAt: c.RetiredAt, Access: access}
}

// sessionCheckTimeout bounds asking a harness whether it has a session.
const sessionCheckTimeout = 3 * time.Second

// lacksSession reports whether connection c's harness says it has no such
// session. Only a harness reached over the network can be another instance
// than the one the caller runs in (T3 paired with a T3 elsewhere). A session
// a task ran in is known without asking; no answer is not a no.
func (s *server) lacksSession(ctx context.Context, d harness.Descriptor, c db.HarnessConnection, session string) bool {
	if session == "" || d.LocalProcesses {
		return false
	}
	ref := db.SessionRef{ConnectionID: c.ID, ExternalSessionID: session}
	if _, err := s.Store.TaskSessionOwner(ctx, ref); err == nil {
		return false
	}
	a, err := s.Engine.Connections.Adapter(c.ID)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(execution.WithSessionReadMode(ctx, execution.SessionReadPreview), sessionCheckTimeout)
	defer cancel()
	_, err = a.Observe(ctx, ref)
	return errors.Is(err, execution.ErrNotFound)
}

// resolveConnection is GET /api/connections/resolve?harness=KIND&session=ID: the
// active configured connection of KIND on the request's machine (the
// forwarding machine of an agent gateway request, else the local machine).
// Agents use it to name their session from the harness's environment
// (harness.Attribution.Env). 404 no_active_connection when there is none,
// or, on Teams v1 shared servers, when the caller cannot use it; 404
// session_not_found when session is given and that harness does not have it
// (lacksSession).
func (s *server) resolveConnection(w http.ResponseWriter, r *http.Request) error {
	kind := r.URL.Query().Get("harness")
	d, ok := s.registry().Lookup(kind)
	if !ok {
		return &db.InvalidError{Msg: fmt.Sprintf("harness: unknown kind %q", kind)}
	}
	machine := s.Engine.Connections.Machines().DefaultID()
	if m := db.ActingMachine(r.Context()); m != nil {
		machine = *m
	}
	v, err := s.resourceView(r.Context())
	if err != nil {
		return err
	}
	cs, err := s.Store.Connections(r.Context())
	if err != nil {
		return err
	}
	for _, c := range cs {
		if c.Active && c.Harness == d.Kind && c.MachineID == machine && v.connectionVisible(c.ID, c.MachineID) {
			if c = s.configured(r.Context(), c); c.Configured {
				if s.lacksSession(r.Context(), d, c, r.URL.Query().Get("session")) {
					msg := fmt.Sprintf("no such session on this machine's %s connection", d.Name)
					if c.Label != "" {
						msg += fmt.Sprintf(" '%s'", c.Label)
					}
					writeJSON(w, http.StatusNotFound, map[string]string{"error": msg, "code": "session_not_found"})
					return nil
				}
				writeJSON(w, http.StatusOK, connectionView(v, c))
				return nil
			}
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]string{
		"error": fmt.Sprintf("no configured %s connection on machine %d: set it up in Stage", d.Name, machine),
		"code":  "no_active_connection",
	})
	return nil
}

func (s *server) configured(ctx context.Context, c db.HarnessConnection) db.HarnessConnection {
	if !c.Active {
		c.Configured = false
		return c
	}
	if _, k, ok := s.connectors().Owner(ctx, c.ID); ok {
		c.Configured = k.Summary(ctx).Configured
		return c
	}
	_, adapterErr := s.Engine.Connections.Adapter(c.ID)
	c.Configured = adapterErr == nil
	return c
}

// forgetConnection is DELETE /api/connections/{connectionId}: lets go of a
// replaced connection (db.Store.ForgetConnection), or of an active one that
// is disconnected on a machine that answers now (db.Store.RetireAndForget).
func (s *server) forgetConnection(w http.ResponseWriter, r *http.Request) error {
	id, err := s.connectionPath(r)
	if err != nil {
		return err
	}
	c, err := s.Store.GetHarnessConnection(r.Context(), id)
	if err != nil {
		return err
	}
	if !c.Active {
		err = s.Store.ForgetConnection(r.Context(), id)
	} else if m, ok := s.Engine.Connections.Machines().Get(c.MachineID); !ok || !m.Online() {
		err = db.Conflict("This connection's machine is offline. Remove it once the machine is back.")
	} else if s.configured(r.Context(), c).Configured {
		err = db.Conflict("This connection is in use. Disconnect it first.")
	} else if err = s.Store.RetireAndForget(r.Context(), id); err == nil {
		m.Retired(id)
	}
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// setAutoComplete is PUT /api/connections/{connectionId}/auto-complete {autoComplete}.
func (s *server) setAutoComplete(w http.ResponseWriter, r *http.Request) error {
	id, err := s.connectionPath(r)
	if err != nil {
		return err
	}
	var in struct {
		AutoComplete *bool `json:"autoComplete"`
	}
	if err = decodeStrict(r, &in); err != nil {
		return err
	}
	if in.AutoComplete == nil {
		return db.Invalid("autoComplete is required")
	}
	c, err := s.Store.SetAutoComplete(r.Context(), id, *in.AutoComplete)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"connection": s.configured(r.Context(), c)})
	return nil
}

// setNewTaskConfig is PUT /api/connections/{id}/new-task-config, body
// {"config": {model, options} | null, "workspaceId"?}: pins (or clears) the
// model and options new tasks on the connection start with. The selection is
// checked against the connection's capabilities, or the workspace's where the
// harness lists models per workspace. Permission and mode are never pinned.
func (s *server) setNewTaskConfig(w http.ResponseWriter, r *http.Request) error {
	id, err := s.connectionPath(r)
	if err != nil {
		return err
	}
	var in struct {
		Config      *execution.Config `json:"config"`
		WorkspaceID string            `json:"workspaceId"`
	}
	if err = decodeStrict(r, &in); err != nil {
		return err
	}
	active, err := s.Store.ConnectionActive(id)
	if err != nil {
		return err
	}
	if !active {
		return db.Invalid("Only an active connection takes new-task defaults.")
	}
	if c := in.Config; c != nil {
		if c.Permission != "" || c.Mode != "" {
			return db.Invalid("Permission and mode are not pinned: new tasks start at the harness default.")
		}
		if c.Model == "" && len(c.Options) == 0 {
			in.Config = nil
		} else if err := s.validateWorkspaceSelection(r.Context(), taskDestination{id, in.WorkspaceID}, c); err != nil {
			return err
		}
	}
	c, err := s.Store.SetNewTaskConfig(r.Context(), id, in.Config)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"connection": s.configured(r.Context(), c)})
	return nil
}

func (s *server) projectEvents(w http.ResponseWriter, r *http.Request) error {
	id, err := s.projectPath(r)
	if err != nil {
		return err
	}
	events, err := s.Store.ProjectEvents(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
	return nil
}
