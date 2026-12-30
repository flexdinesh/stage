package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/principal"
)

// ---- explicit session lookup ----

func requestSession(r *http.Request) (db.SessionRef, error) {
	id, err := strconv.ParseInt(r.PathValue("connectionId"), 10, 64)
	ref := db.SessionRef{ConnectionID: id, ExternalSessionID: r.PathValue("id")}
	if err != nil || id <= 0 || strings.TrimSpace(ref.ExternalSessionID) == "" {
		return ref, db.Invalid("connectionId and externalSessionId are required")
	}
	return ref, nil
}

// humanCaller: a person (not an agent tool) is asking. People also see a
// session workspace's historical project and live previews of sessions
// Stage has not observed.
func humanCaller(r *http.Request) bool {
	actor, _ := principal.From(r.Context())
	return actor.IsHuman() || actor.Kind == principal.Personal && r.Header.Get(principal.ToolTransportHeader) != "mcp"
}

// humanSurface refuses an agent tool call on a person's surface (folder
// browsing) with 403 principal_forbidden.
func humanSurface(w http.ResponseWriter, r *http.Request, msg string) bool {
	if !humanCaller(r) {
		accessError(w, http.StatusForbidden, "principal_forbidden", msg)
		return false
	}
	return true
}

// A session's directory can be a worktree. Use it to disambiguate native
// roots only when the adapter reported an exact match.
func sessionWorkspaceRoot(o execution.Observation, ps []execution.WorkspaceInfo) (execution.WorkspaceInfo, error) {
	var matches, exact []execution.WorkspaceInfo
	for _, p := range ps {
		if p.ID == o.Project {
			matches = append(matches, p)
			if o.Directory != "" && p.WorkspaceRoot == o.Directory {
				exact = append(exact, p)
			}
		}
	}
	if len(matches) > 1 {
		if len(exact) != 1 {
			return execution.WorkspaceInfo{}, db.Conflict("session workspace is ambiguous in this harness")
		}
		matches = exact
	}
	if len(matches) == 0 || matches[0].DeletedAt != nil || matches[0].ArchivedAt != nil ||
		matches[0].Evidence != nil && matches[0].Evidence.Gone {
		return execution.WorkspaceInfo{}, db.Conflict("session workspace is unavailable; restore it in its harness")
	}
	return matches[0], nil
}

// sessionWorkspace reads a session no task owns on its active connection
// and resolves the workspace it runs in.
func (s *server) sessionWorkspace(ctx context.Context, ref db.SessionRef, mode execution.SessionReadMode) (execution.Observation, db.ProjectBinding, error) {
	var o execution.Observation
	var b db.ProjectBinding
	c, err := s.Store.GetHarnessConnection(ctx, ref.ConnectionID)
	if err != nil {
		return o, b, err
	}
	active, _, err := s.Store.ActiveConnectionIdentity(ctx, c.MachineID, c.Harness)
	if err != nil {
		return o, b, err
	}
	if active != ref.ConnectionID {
		return o, b, db.ConnectionRetired()
	}
	// Inventory refreshes an adapter's roster when its polling observations
	// can be cached, including on older workers.
	inventory, inventoryErr := s.Engine.Discovery.Inventory(ctx, ref.ConnectionID)
	o, err = s.Engine.Coordinator.ReadScopedSession(execution.WithSessionReadMode(ctx, mode), ref)
	if err != nil {
		return o, b, err
	}
	if inventoryErr != nil {
		return o, b, &db.HarnessError{Err: inventoryErr}
	}
	p, err := sessionWorkspaceRoot(o, inventory)
	if err != nil {
		return o, b, err
	}
	return o, db.ProjectBinding{ConnectionID: ref.ConnectionID, ExternalProjectID: p.ID, Workspace: p.WorkspaceRoot}, nil
}

// sessionContextAllowed admits a session context read (#900). With
// restricted live session access the caller needs LiveRead on the session
// (its owning attempt's initiator, or the initiator's agents), or must be
// the agent inside it: a worker-gateway machine agent naming a session of
// its own registration. Anything else, an unowned session included, is
// db.ErrSessionUnavailable.
func (s *server) sessionContextAllowed(ctx context.Context, ref db.SessionRef) error {
	_, _, err := s.Store.AuthorizeLiveSession(ctx, ref, db.LiveRead)
	var hidden *db.UnavailableError
	if err == nil || !errors.As(err, &hidden) {
		return err
	}
	actor, _ := principal.From(ctx)
	machine, scoped := db.ScopedMachine(ctx)
	// An agent credential over the same private socket keeps the machine
	// proof (#902), so it names its machine's sessions the same way.
	if actor.Kind != principal.Agent || actor.MachineID == 0 || !scoped || machine != actor.MachineID {
		return err
	}
	c, cerr := s.Store.GetHarnessConnection(ctx, ref.ConnectionID)
	if cerr != nil || c.MachineID != machine {
		return err
	}
	return nil
}

// Resolve an owner entirely from Stage: the task the session runs, else the
// task it claimed. Observe only an explicitly named unowned session.
func (s *server) sessionContext(w http.ResponseWriter, r *http.Request) error {
	ref, err := requestSession(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if err := s.sessionContextAllowed(ctx, ref); err != nil {
		return err
	}
	out := struct {
		UnavailableReason string          `json:"unavailableReason,omitempty"`
		Workspace         string          `json:"workspace,omitempty"`
		Session           db.SessionRef   `json:"session"`
		Task              *taskJSON       `json:"task"`
		Project           *db.Project     `json:"project"`
		Title             string          `json:"title"`
		Links             execution.Links `json:"links"`
	}{Session: ref}
	t, err := s.Store.TaskBySession(ctx, ref)
	if errors.Is(err, db.ErrNotFound) {
		// A session that claimed work (create-and-claim) has it as its task.
		t, err = s.Store.TaskByClaimSession(ctx, ref)
	}
	if err == nil {
		p, e := s.Store.GetProject(ctx, t.ProjectID)
		if e != nil {
			return e
		}
		shaped := s.task(r.Context(), t)
		out.Task = &shaped
		p = s.projectView(p)
		out.Project = &p
		out.Title = t.Title
		o, e := s.Store.Observation(ctx, ref)
		if e == nil {
			out.Links = o.Links
		} else if !errors.Is(e, db.ErrNotFound) {
			return e
		}
	} else {
		if !errors.Is(err, db.ErrNotFound) {
			return err
		}
		o, binding, e := s.sessionWorkspace(ctx, ref, execution.SessionReadPreview)
		out.Title = o.Title
		out.Links = o.Links
		if e != nil {
			var conflict *db.ConflictError
			if !errors.As(e, &conflict) || o.Session != ref {
				return e
			}
			out.UnavailableReason = conflict.Msg
			writeJSON(w, 200, out)
			return nil
		}
		out.Workspace = binding.Workspace
		p, e := s.Store.SessionProjectPreview(ctx, binding, humanCaller(r))
		if e == nil {
			out.Project = &p
		} else if !errors.Is(e, db.ErrNotFound) {
			return e
		}
	}
	writeJSON(w, 200, out)
	return nil
}

// ---- snippets ----

func validateSnippet(p *db.SnippetPatch, create bool) error {
	if create && !p.Name.Set {
		return db.Invalid("name is required")
	}
	if create && !p.Body.Set {
		return db.Invalid("body is required")
	}
	if err := requiredText("name", &p.Name); err != nil {
		return err
	}
	if p.Body.Set && (p.Body.Null || strings.TrimSpace(p.Body.V) == "") {
		return db.Invalid("body must be a non-empty string")
	}
	return nil
}

func (s *server) resolveSnippetProject(ctx context.Context, p *db.SnippetPatch) error {
	if !p.ProjectID.Set || p.ProjectID.Null {
		return nil
	}
	id, err := s.projectID(ctx, p.ProjectID.V)
	if errors.Is(err, db.ErrNotFound) {
		return db.Invalid("unknown projectId")
	}
	if err != nil {
		return err
	}
	p.ProjectID.V = id
	return nil
}

func (s *server) listSnippets(w http.ResponseWriter, r *http.Request) error {
	sns, err := s.Store.ListSnippets(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"snippets": sns})
	return nil
}

func (s *server) createSnippet(w http.ResponseWriter, r *http.Request) error {
	var p db.SnippetPatch
	if err := decode(r, &p); err != nil {
		return err
	}
	if err := validateSnippet(&p, true); err != nil {
		return err
	}
	if err := s.resolveSnippetProject(r.Context(), &p); err != nil {
		return err
	}
	sn, err := s.Store.CreateSnippet(r.Context(), p)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, sn)
	return nil
}

func (s *server) getSnippet(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	sn, err := s.Store.GetSnippet(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, sn)
	return nil
}

func (s *server) updateSnippet(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var p db.SnippetPatch
	if err := decode(r, &p); err != nil {
		return err
	}
	if err := validateSnippet(&p, false); err != nil {
		return err
	}
	if err := s.resolveSnippetProject(r.Context(), &p); err != nil {
		return err
	}
	sn, err := s.Store.UpdateSnippet(r.Context(), id, p)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, sn)
	return nil
}

func (s *server) deleteSnippet(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.Store.DeleteSnippet(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
