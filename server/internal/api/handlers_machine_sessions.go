package api

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/remote"
)

// outsideSessionJSON is an active session Stage did not start.
type outsideSessionJSON struct {
	ConnectionID int64 `json:"connectionId"`
	execution.ActiveSession
}

// sessionSourceJSON is what one connection answered. Reason says why it
// lists nothing; "" when it answered.
type sessionSourceJSON struct {
	ConnectionID int64  `json:"connectionId"`
	Available    bool   `json:"available"`
	Reason       string `json:"reason,omitempty"`
	Truncated    bool   `json:"truncated,omitempty"`
}

const (
	sessionsFailed      = "Its active sessions could not be read. Stage tries again."
	sessionsUnsupported = "This connection does not list active sessions."
)

// outsideSessions is GET /api/machines/{id}/sessions: the machine's active
// sessions that no task owns, from each connection that declares
// sessionList. People only, and on a shared server only the machine's owner:
// they are the owner's own work outside Stage. Nothing is stored.
func (s *server) outsideSessions(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "private, no-store")
	if !humanSurface(w, r, "Sessions started outside Stage show in the Stage app only.") {
		return nil
	}
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.Store.GetMachineInfo(r.Context(), id); err != nil {
		return err
	}
	all, err := s.Store.Connections(r.Context())
	if err != nil {
		return err
	}
	var connections []db.HarnessConnection
	for _, c := range all {
		if c.MachineID == id && c.Active {
			connections = append(connections, c)
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), remote.CallTimeout)
	defer cancel()
	sources := make([]sessionSourceJSON, len(connections))
	lists := make([][]execution.ActiveSession, len(connections))
	var wg sync.WaitGroup
	for i, c := range connections {
		wg.Go(func() {
			sources[i], lists[i] = s.connectionSessions(ctx, c.ID)
		})
	}
	wg.Wait()
	sessions := []outsideSessionJSON{}
	for i, list := range lists {
		for _, v := range list {
			_, err := s.Store.TaskSessionOwner(r.Context(), db.SessionRef{ConnectionID: connections[i].ID, ExternalSessionID: v.ID})
			if err == nil {
				continue
			}
			if !errors.Is(err, db.ErrNotFound) {
				return err
			}
			sessions = append(sessions, outsideSessionJSON{ConnectionID: connections[i].ID, ActiveSession: v})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions, "sources": sources, "checkedAt": time.Now().UTC()})
	return nil
}

// connectionSessions reads one connection. A failure is its source's
// reason: the others still show.
func (s *server) connectionSessions(ctx context.Context, id int64) (sessionSourceJSON, []execution.ActiveSession) {
	out := sessionSourceJSON{ConnectionID: id}
	fail := func(err error) (sessionSourceJSON, []execution.ActiveSession) {
		out.Reason = sessionsFailed
		var offline *remote.UnavailableError
		if errors.As(err, &offline) {
			out.Reason = offline.Message
		} else {
			s.Logger.Warn("active sessions read failed", "connection", id, "error", err)
		}
		return out, nil
	}
	a, err := s.Engine.Connections.Adapter(id)
	if err != nil {
		return fail(err)
	}
	features, err := a.Features(ctx)
	if err != nil {
		return fail(err)
	}
	op := features.Operations[execution.OpSessionList]
	lister, ok := execution.As[execution.SessionLister](a)
	if !ok || !op.Available {
		if out.Reason = op.Reason; out.Reason == "" {
			out.Reason = sessionsUnsupported
		}
		return out, nil
	}
	list, err := lister.ActiveSessions(ctx)
	if err != nil {
		return fail(err)
	}
	list = list.Bounded()
	out.Available, out.Truncated = true, list.Truncated
	return out, list.Sessions
}
