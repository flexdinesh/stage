package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
)

type taskDestination struct {
	connectionID int64
	workspaceID  string
}

func (s *server) projectFilter(r *http.Request, key string) (*int64, error) {
	id, err := queryInt64(r.URL.Query(), key)
	if err != nil || id == nil {
		return id, err
	}
	canonical, err := s.projectID(r.Context(), *id)
	if errors.Is(err, db.ErrNotFound) {
		return id, nil // an unknown project filter matches no rows
	}
	return &canonical, err
}

// resolveNewTaskDefaults applies a connection's Stage defaults to a create
// input before its selection is validated (an effort-only config validates
// against the default model it resolves to). Defaults the destination does
// not offer are left out, so the harness default applies; an offline machine
// can't say, so they are kept and checked at launch.
func (s *server) resolveNewTaskDefaults(ctx context.Context, in *db.NewTask) error {
	if in.ConnectionID == 0 {
		return nil
	}
	conn, err := s.Store.GetHarnessConnection(ctx, in.ConnectionID)
	if err != nil {
		return err
	}
	in.DefaultsResolved = true
	resolved := db.ResolveNewTaskDefaults(conn.NewTaskConfig, in.ExecutionConfig)
	if resolved == in.ExecutionConfig {
		return nil
	}
	err = s.validateWorkspaceSelection(ctx, taskDestination{in.ConnectionID, in.WorkspaceID}, conn.NewTaskConfig)
	var unavailable *db.InvalidError
	if errors.As(err, &unavailable) {
		return nil
	}
	if err != nil {
		return err
	}
	in.ExecutionConfig = resolved
	return nil
}

func (s *server) validateTaskDestination(ctx context.Context, in db.NewTask) error {
	d := taskDestination{in.ConnectionID, in.WorkspaceID}
	if d.workspaceID != "" {
		if _, err := s.Store.ResolveDestination(ctx, d.connectionID, d.workspaceID); err != nil {
			return err
		}
	}
	if err := s.validateWorkspaceSelection(ctx, d, in.ExecutionConfig); err != nil {
		return err
	}
	if len(in.AttachmentIDs) > 0 {
		return s.requireImages(ctx, d)
	}
	return nil
}

func (s *server) validateDestinationPatch(ctx context.Context, original taskDestination,
	connection db.Optional[int64], project *db.Optional[int64], workspace db.Optional[string],
	config *execution.Config, configPatch db.Optional[execution.Config], images []db.Attachment, imagePatch db.Optional[[]int64],
) error {
	next := original
	if connection.Null {
		// No harness: no workspace and no harness configuration to check.
		if workspace.Set && !workspace.Null {
			return db.DestinationRequired()
		}
		if project.Set {
			id, err := s.projectID(ctx, project.V)
			if err != nil {
				return err
			}
			project.V = id
		}
		return nil
	}
	if connection.Set {
		next.connectionID = connection.V
		if err := s.plannedConnection(ctx, next.connectionID); err != nil {
			return err
		}
	}
	if project.Set {
		id, err := s.projectID(ctx, project.V)
		if err != nil {
			return err
		}
		project.V = id
	}
	moved := next.connectionID != original.connectionID
	if moved && !workspace.Set {
		return db.DestinationRequired()
	}
	if workspace.Set {
		next.workspaceID = workspace.V
		if !workspace.Null {
			if _, err := s.Store.ResolveDestination(ctx, next.connectionID, workspace.V); err != nil {
				return err
			}
		} else if !configPatch.Set {
			// Clearing a saved pin leaves its options as planning data.
			config = nil
		}
	}
	changed := moved || next.workspaceID != original.workspaceID
	if err := s.requirePatchImages(ctx, next, changed, images, imagePatch); err != nil {
		return err
	}
	if configPatch.Set {
		selection := configPatch.Ptr()
		if changed || !sameSelection(config, selection) {
			return s.validateWorkspaceSelection(ctx, next, selection)
		}
	} else if changed {
		return s.validateWorkspaceSelection(ctx, next, config)
	}
	return nil
}

func (s *server) executionCapabilities(w http.ResponseWriter, r *http.Request) error {
	id, err := strconv.ParseInt(r.PathValue("connectionId"), 10, 64)
	if err != nil {
		return db.Invalid("invalid connection")
	}
	ctx := r.Context()
	d := taskDestination{connectionID: id}
	q := r.URL.Query()
	if q.Has("projectId") || q.Has("bindingId") {
		return db.Invalid("Project and binding capability selectors were retired. Send workspaceId on the selected connection.")
	}
	if q.Has("workspaceId") {
		d.workspaceID = q.Get("workspaceId")
		if d.workspaceID == "" {
			return db.DestinationRequired()
		}
	}
	c, err := s.capabilities(ctx, d)
	if err != nil {
		return err
	}
	if c.Actions != nil {
		if a, err := s.Engine.Connections.Catalog(id); err == nil {
			checked, err := validateActionCapabilities(a, c)
			if err != nil {
				s.log.Warn("discarded invalid action declarations", "connection", id, "err", err)
				c.Actions = nil
			} else {
				c.Actions = visibleActions(checked.Actions, "", actionCaller(r))
			}
		} else {
			c.Actions = nil
		}
	}
	if a, err := s.Engine.Connections.Catalog(id); err == nil {
		checked, err := checkWorkspaceAdd(a, c)
		if err != nil {
			s.log.Warn("discarded invalid workspace sources", "connection", id, "err", err)
			checked.WorkspaceSources = nil
			checked.Operations = cloneOperations(checked.Operations)
			checked.Operations[execution.OpWorkspaceAdd] = execution.Availability{Reason: "The harness declared invalid workspace sources."}
		}
		c = checked
	}
	writeJSON(w, 200, c)
	return nil
}
func (s *server) capabilities(ctx context.Context, d taskDestination) (execution.Capabilities, error) {
	var empty execution.Capabilities
	var pin *db.WorkspacePin
	if d.workspaceID != "" {
		w, err := s.Store.ResolveDestination(ctx, d.connectionID, d.workspaceID)
		if err != nil {
			return empty, err
		}
		pin = &db.WorkspacePin{ExternalID: w.ExternalID, Root: w.Workspace}
	}
	a, err := s.Engine.Connections.Catalog(d.connectionID)
	if err != nil {
		return empty, err
	}
	if scoped, ok := execution.As[execution.WorkspaceFeatures](a); ok && pin != nil {
		c, err := scoped.FeaturesForWorkspace(ctx, pin.ExternalID, pin.Root)
		if err != nil {
			return empty, &db.HarnessError{Err: err}
		}
		return c, nil
	}
	c, err := a.Features(ctx)
	if err != nil {
		return empty, &db.HarnessError{Err: err}
	}
	return c, nil
}

func (s *server) validateWorkspaceSelection(ctx context.Context, d taskDestination, c *execution.Config) error {
	if c == nil || (c.Model == "" && c.Permission == "" && c.Mode == "" && len(c.Options) == 0) {
		return nil
	}
	// An offline machine cannot answer for its harness: the selection is
	// checked at launch (coordinator), which waits for the machine anyway.
	if d.workspaceID != "" {
		m, err := s.Store.ConnectionMachine(d.connectionID)
		if err != nil {
			return err
		}
		if m != 0 && !s.Engine.Connections.Online(m) {
			return nil
		}
	}
	caps, err := s.capabilities(ctx, d)
	if err != nil {
		return err
	}
	if caps.ReplacementExternalID != "" {
		return db.DestinationBlocked(caps.Operations[execution.OpLaunch].Reason)
	}
	if err := caps.ValidateConfig(*c); err != nil {
		return db.Invalid("%s", err)
	}
	return nil
}

// requireImages refuses images on a connection whose capabilities do not
// offer the images operation, with the operation's reason (as MCP does;
// capabilities that can't be read refuse too). Connection 0 has no
// destination yet: its launch checks.
func (s *server) requireImages(ctx context.Context, d taskDestination) error {
	if d.connectionID == 0 {
		return nil
	}
	caps, err := s.capabilities(ctx, d)
	if err != nil {
		return err
	}
	return imagesAvailable(caps)
}

func imagesAvailable(caps execution.Capabilities) error {
	op := caps.Operations[execution.OpImages]
	if op.Available {
		return nil
	}
	reason := strings.TrimSpace(op.Reason)
	if reason == "" {
		reason = "This connection does not offer images."
	}
	return db.Invalid("Images are unavailable on this connection: %s Remove them or choose another connection.", reason)
}

// requirePatchImages checks the images a patch leaves on a task or schedule
// when it changes their destination or adds an image.
func (s *server) requirePatchImages(ctx context.Context, d taskDestination, moved bool, current []db.Attachment, patch db.Optional[[]int64]) error {
	ids := make([]int64, 0, len(current))
	for _, a := range current {
		ids = append(ids, a.ID)
	}
	added := false
	if patch.Set {
		added = slices.ContainsFunc(patch.V, func(id int64) bool { return !slices.Contains(ids, id) })
		ids = patch.V
	}
	if len(ids) == 0 || !moved && !added {
		return nil
	}
	return s.requireImages(ctx, d)
}
func sameSelection(a, b *execution.Config) bool {
	return a != nil && b != nil && a.Model == b.Model && a.Permission == b.Permission && a.Mode == b.Mode && slices.Equal(a.Options, b.Options)
}
func (s *server) previewLaunchLink(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Link string `json:"link"`
	}
	if err = decodeStrict(r, &in); err != nil {
		return err
	}
	p, err := s.Engine.Coordinator.PreviewExisting(r.Context(), id, in.Link)
	if err != nil {
		return err
	}
	writeJSON(w, 200, p)
	return nil
}
func (s *server) attachLaunchLink(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Link        string `json:"link"`
		Attempt     int    `json:"attempt"`
		Revision    int64  `json:"revision"`
		Environment string `json:"environment"`
	}
	if err = decodeStrict(r, &in); err != nil {
		return err
	}
	t, err := s.Engine.Coordinator.LinkExisting(r.Context(), id, in.Link, in.Attempt, in.Revision, in.Environment)
	if err != nil {
		return err
	}
	writeJSON(w, 200, s.task(r.Context(), t))
	return nil
}
