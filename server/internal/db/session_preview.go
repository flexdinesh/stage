package db

import (
	"context"
	"errors"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// SessionProjectPreview is the Stage project a session's verified workspace
// belongs to (context_show for a session no task owns): its current group,
// else its active binding, and with includeHistory also its historical
// workspace project. Group membership is what people edit, so it wins over
// a legacy binding left behind by a move.
func (s *Store) SessionProjectPreview(ctx context.Context, b ProjectBinding, includeHistory bool) (Project, error) {
	return read(ctx, s, func(tx store.Tx) (Project, error) {
		pr := tx.Projects()
		historical, group, err := pr.WorkspaceProjectReferences(ctx, b)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return Project{}, err
		}
		if group != nil {
			return pr.Get(ctx, *group)
		}
		if !includeHistory {
			return pr.Bound(ctx, b)
		}
		bound, err := pr.ActiveWorkspaceBinding(ctx, b.ConnectionID, b.ExternalProjectID, b.Workspace)
		if err == nil {
			return pr.Get(ctx, bound.ProjectID)
		}
		if !errors.Is(err, ErrNotFound) {
			return Project{}, err
		}
		if historical != nil {
			return pr.Get(ctx, *historical)
		}
		return Project{}, ErrNotFound
	})
}
