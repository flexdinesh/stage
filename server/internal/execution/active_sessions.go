package execution

import (
	"cmp"
	"context"
	"slices"
	"time"
)

// MaxActiveSessions bounds one read of a harness's active sessions.
const MaxActiveSessions = 200

// ActiveSession is a session a harness is running now, whoever started it.
// It carries what a person needs to tell it apart and open it, never its
// messages.
type ActiveSession struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// NeedsInput: it waits for its user, where the harness's list says so.
	NeedsInput bool `json:"needsInput"`
	// Directory is the session's folder, or its project's where the harness
	// lists no other; "" when it lists neither.
	Directory string    `json:"directory"`
	Links     Links     `json:"links"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// ActiveSessions is one read, latest update first. Truncated: more are
// active than it lists.
type ActiveSessions struct {
	Sessions  []ActiveSession `json:"sessions"`
	Truncated bool            `json:"truncated"`
}

// SessionLister lists the harness's active top-level sessions, including
// ones Stage did not start (OpSessionList). It reads only: Stage shows them
// and never follows, records or controls them.
type SessionLister interface {
	ActiveSessions(context.Context) (ActiveSessions, error)
}

// Bounded sorts the sessions, latest update first, and keeps at most
// MaxActiveSessions.
func (a ActiveSessions) Bounded() ActiveSessions {
	out := ActiveSessions{Sessions: append([]ActiveSession{}, a.Sessions...), Truncated: a.Truncated}
	slices.SortFunc(out.Sessions, func(x, y ActiveSession) int {
		return cmp.Or(y.UpdatedAt.Compare(x.UpdatedAt), cmp.Compare(x.ID, y.ID))
	})
	if len(out.Sessions) > MaxActiveSessions {
		out.Sessions, out.Truncated = out.Sessions[:MaxActiveSessions], true
	}
	return out
}
