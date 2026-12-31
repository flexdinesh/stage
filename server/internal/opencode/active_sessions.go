package opencode

import (
	"context"
	"errors"

	"github.com/flexdinesh/stage/server/internal/execution"
)

var _ execution.SessionLister = (*Adapter)(nil)

// ActiveSessions lists the top-level sessions that run or wait for their
// user, whoever started them. OpenCode lists active ids only, so each is
// read; one that ended meanwhile is left out.
func (a *Adapter) ActiveSessions(ctx context.Context) (execution.ActiveSessions, error) {
	var out execution.ActiveSessions
	waiting, err := a.attentionSessions(ctx)
	if err != nil {
		return out, err
	}
	reads := 0
	for id, needsInput := range waiting {
		if reads == execution.MaxActiveSessions {
			out.Truncated = true
			break
		}
		reads++
		s, err := a.readSession(ctx, execution.SessionRef{ConnectionID: a.connection, ExternalSessionID: id})
		if errors.Is(err, execution.ErrNotFound) {
			continue
		}
		if err != nil {
			return out, err
		}
		if s.ParentID != "" || s.Time.Archived > 0 {
			continue
		}
		out.Sessions = append(out.Sessions, execution.ActiveSession{
			ID: s.ID, Title: s.Title, NeedsInput: needsInput, Directory: s.Location.Directory,
			Links:     execution.Links{Web: a.sessionWebURL(s.ID)},
			CreatedAt: *millis(s.Time.Created), UpdatedAt: *millis(s.Time.Updated),
		})
	}
	return out, nil
}
