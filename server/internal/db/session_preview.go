package db

import (
	"context"
	"errors"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// SessionProjectPreview is the Stage project a session's verified workspace
// belongs to (get_context for a session no task owns): its active binding,
// and with includeHistory also its historical workspace project or group.
func (s *Store) SessionProjectPreview(ctx context.Context, b ProjectBinding, includeHistory bool) (Project, error) {
	if !includeHistory {
		return s.BoundProject(ctx, b)
	}
	return read(ctx, s, func(tx store.Tx) (Project, error) {
		pr := tx.Projects()
		bound, err := pr.ActiveWorkspaceBinding(ctx, b.ConnectionID, b.ExternalProjectID, b.Workspace)
		if err == nil {
			return pr.Get(ctx, bound.ProjectID)
		}
		if !errors.Is(err, ErrNotFound) {
			return Project{}, err
		}
		historical, group, err := pr.WorkspaceProjectReferences(ctx, b)
		if err != nil {
			return Project{}, err
		}
		if historical != nil {
			return pr.Get(ctx, *historical)
		}
		if group != nil {
			return pr.Get(ctx, *group)
		}
		return Project{}, ErrNotFound
	})
}
