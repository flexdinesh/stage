package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/auth"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/notify"
)

// Shared by the retained notification stream.
var streamPing = 15 * time.Second

func lastEventID(r *http.Request) (string, string) {
	if v := r.Header.Get("Last-Event-ID"); v != "" {
		return v, "Last-Event-ID"
	}
	return r.URL.Query().Get("after"), "after"
}

// notificationReplayMax caps the rows a (re)connecting stream replays.
const notificationReplayMax = 100

// streamNotification is one inbox row on GET /api/notifications/stream.
type streamNotification struct {
	ID        int64                `json:"id"`
	Event     db.NotificationEvent `json:"event"`
	CreatedAt time.Time            `json:"createdAt"`
	Read      bool                 `json:"read"`
	Tag       string               `json:"tag"`
	Title     string               `json:"title"`
	Body      string               `json:"body"`
	URL       string               `json:"url"`
	Tier      notify.Tier          `json:"tier"`
	ProjectID int64                `json:"projectId,omitempty"`
}

type streamHello struct {
	LatestID int64 `json:"latestId"`
	Reset    bool  `json:"reset"`
}

// Unread counts all unread groups, including those without a push tag.
// Badge retains the personal needs-input count for older clients and the server list.
type streamUnread struct {
	Tags   []string `json:"tags"`
	Badge  int      `json:"badge"`
	Unread int      `json:"unread"`
}

// streamCursorPrefix starts an opaque Teams v1 stream cursor (#903).
const streamCursorPrefix = "v1."

// streamCursor is the opaque SSE id of a Teams v1 stream (#903): event id
// bound to the stream's installation, account, team and membership
// generation, so a cursor from another team, account, installation or an
// earlier membership never positions this stream. Event payloads keep the
// numeric id.
func streamCursor(scope db.InboxScope, id int64) string {
	raw := strings.Join([]string{scope.Installation, strconv.FormatInt(scope.AccountID, 10), strconv.FormatInt(scope.TeamID, 10),
		strconv.FormatInt(scope.Generation, 10), strconv.FormatInt(id, 10)}, "|")
	return streamCursorPrefix + base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// parseStreamCursor reads an opaque cursor; bound false when it belongs to
// another scope (or does not decode), which resets the stream to its
// visible baseline without an error.
func parseStreamCursor(scope db.InboxScope, raw string) (id int64, bound bool) {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(raw, streamCursorPrefix))
	if err != nil {
		return 0, false
	}
	parts := strings.Split(string(b), "|")
	if len(parts) != 5 {
		return 0, false
	}
	id, err = strconv.ParseInt(parts[4], 10, 64)
	if err != nil || id < 0 {
		return 0, false
	}
	want := streamCursor(scope, id)
	return id, want == raw
}

// notificationStreamCursor: the lastEventID notification id (>= 0), ok false
// when none. On a Teams v1 stream (scope set) an opaque cursor of another
// scope reads as foreign (ok true, foreign true); a numeric cursor stays
// valid, unbound, for older clients: every row is filtered by scope anyway.
func notificationStreamCursor(r *http.Request, scope *db.InboxScope) (cursor int64, ok, foreign bool, err error) {
	raw, name := lastEventID(r)
	if raw == "" {
		return 0, false, false, nil
	}
	if scope != nil && strings.HasPrefix(raw, streamCursorPrefix) {
		id, bound := parseStreamCursor(*scope, raw)
		return id, true, !bound, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return 0, false, false, db.Invalid("invalid %s %q", name, raw)
	}
	return n, true, false, nil
}

// streamNotifications is GET /api/notifications/stream (docs/api.md): the
// inbox rows after a cursor, then live rows and unread snapshots, re-read
// from the database on every Inbox wake. On a Teams v1 shared installation
// rows, cursor and snapshots cover only the entries of the request's team
// its account sees (#900, #903), rechecked before hello, replay, every
// live write and every snapshot; ids are opaque cursors bound to that
// scope. Losing the team ends the stream with team-ended (a reconnect
// gets 403), losing the credential with access-ended (401).
func (s *server) streamNotifications(w http.ResponseWriter, r *http.Request) error {
	scope, teams, err := s.Store.CurrentInboxScope(r.Context())
	if err != nil {
		return err
	}
	var scoped *db.InboxScope
	if teams {
		scoped = &scope
	}
	cursor, hasCursor, foreign, err := notificationStreamCursor(r, scoped)
	if err != nil {
		return err
	}
	requestCtx := r.Context()
	ctx := requestCtx
	if s.Access != nil {
		var stop func()
		ctx, stop = s.Access.watchSession(ctx)
		defer stop()
	}
	// Before any read, so a change racing the replay still wakes the loop.
	wake, unsubscribe := s.Inbox.Subscribe()
	defer unsubscribe()
	latest, _, err := s.Store.NotificationReadState(ctx)
	if err != nil {
		return err
	}
	reset := false
	switch {
	case !hasCursor:
		cursor = latest
	case foreign || cursor > latest:
		// Another team's, account's or membership's cursor, or a reset
		// database: the visible baseline, never a replay.
		cursor, reset = latest, true
	}
	eventID := func(id int64) string {
		if teams {
			return streamCursor(scope, id)
		}
		return strconv.FormatInt(id, 10)
	}

	rc := http.NewResponseController(w)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	if s.Access == nil {
		h.Set("Cache-Control", "no-cache, no-transform")
	} else {
		h.Set("Cache-Control", "private, no-store, no-transform")
	}
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	write := func(format string, args ...any) bool {
		if _, err := fmt.Fprintf(w, format, args...); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	accessEnded, teamEnded := false, false
	// ended records why a read failed: a lost team scope ends the stream.
	ended := func(err error) bool {
		teamEnded = teamEnded || errors.Is(err, db.ErrNoTeamScope)
		return false
	}
	authorized := func() bool {
		if s.Access == nil {
			return true
		}
		// A hub wake may arrive immediately after revocation, before the
		// periodic watcher runs. Recheck without touching the idle deadline.
		if _, err := s.Access.authRequest(r.WithContext(ctx), false); err != nil {
			accessEnded = errors.Is(err, auth.ErrSession)
			return false
		}
		if teams {
			// The team membership this stream was admitted with: a
			// removal, or a removal and re-add (a new generation), ends it.
			now, ok, err := s.Store.CurrentInboxScope(ctx)
			if err != nil || !ok || now != scope {
				// A new generation while still a member closes quietly: the
				// reconnect resets to the visible baseline.
				teamEnded = errors.Is(err, db.ErrNoTeamScope)
				return false
			}
		}
		return true
	}
	if s.Access != nil {
		defer func() {
			// A transient storage failure also closes the stream, but
			// leaves the client free to reconnect with the same session.
			if requestCtx.Err() != nil {
				return
			}
			cause := context.Cause(ctx)
			switch {
			case accessEnded || errors.Is(cause, auth.ErrSession):
				write("event: access-ended\ndata: {}\n\n")
			case teams && (teamEnded || errors.Is(cause, auth.ErrTeamForbidden)):
				write("event: team-ended\ndata: {}\n\n")
			}
		}()
	}
	event := func(name string, id int64, v any) bool {
		if ctx.Err() != nil {
			return false
		}
		b, err := json.Marshal(v)
		if err != nil {
			return false
		}
		return write("event: %s\nid: %s\ndata: %s\n\n", name, eventID(id), b)
	}
	if !write("retry: 3000\n\n") || !authorized() || !event("hello", cursor, streamHello{LatestID: latest, Reset: reset}) {
		return nil
	}

	lastSent := cursor
	send := func(rows []db.Notification) bool {
		if len(rows) > 0 && !authorized() {
			return false
		}
		machine := func(int64) string { return "" }
		view := db.ClosedLiveProjection()
		if len(rows) > 0 {
			machine = notify.MachineNames(ctx, s.Store)
			if teams {
				var c liveRefs
				for _, n := range rows {
					c.ref(notificationSession(n))
				}
				view = s.liveView(ctx, c)
			}
		}
		for _, n := range rows {
			if teams {
				// No session, machine or session page for a viewer who may
				// not read the session live (#900, #903).
				s.notificationLinks(ctx, &n, view)
			}
			p := notify.PayloadFor(n, 0, machine(n.ConnectionID))
			if teams && n.ExternalSessionID == nil {
				p.URL = strings.TrimSuffix(p.URL, "/session")
			}
			if !event("notification", n.ID, streamNotification{
				// Replayed, spent review links must not alert a device again.
				ID: n.ID, Event: n.Event, CreatedAt: n.CreatedAt, Read: n.ReadAt != nil || notify.IsReview(n) && !s.Push.ReviewPending(n),
				Tag: p.Tag, Title: p.Title, Body: p.Body, URL: p.URL, Tier: p.Tier, ProjectID: p.ProjectID,
			}) {
				return false
			}
			lastSent = n.ID
		}
		return true
	}
	// drain sends every row after lastSent, oldest first.
	drain := func() bool {
		for {
			rows, err := s.Store.NotificationsAfter(ctx, lastSent, notificationReplayMax, false)
			if err != nil {
				return ended(err)
			}
			if !send(rows) {
				return false
			}
			if len(rows) < notificationReplayMax {
				return true
			}
		}
	}
	lastSnapshot := ""
	// snapshot sends `unread` when it differs from the last one sent.
	snapshot := func() bool {
		for {
			if !authorized() {
				return false
			}
			tags, err := s.Store.UnreadNotificationTags(ctx)
			if err != nil {
				return ended(err)
			}
			latest, unread, err := s.Store.NotificationReadState(ctx)
			if err != nil {
				return ended(err)
			}
			// A commit can race the hub signal or a ping. Send those
			// rows before a snapshot that already includes them.
			if latest > lastSent {
				if !drain() {
					return false
				}
				continue
			}
			badge := unread
			if s.Access == nil {
				badge, err = s.Store.NeedsInputCount(ctx)
				if err != nil {
					return false
				}
			}
			b, err := json.Marshal(streamUnread{Tags: tags, Badge: badge, Unread: unread})
			if err != nil {
				return false
			}
			if string(b) == lastSnapshot {
				return true
			}
			lastSnapshot = string(b)
			return write("event: unread\ndata: %s\n\n", b)
		}
	}

	// Replay: the newest notificationReplayMax rows after the cursor.
	rows, err := s.Store.NotificationsAfter(ctx, cursor, notificationReplayMax+1, true)
	if err != nil {
		ended(err)
		return nil
	}
	if len(rows) > notificationReplayMax {
		if !write("event: gap\ndata: {}\n\n") {
			return nil
		}
		rows = rows[1:]
	}
	if !send(rows) || !drain() || !snapshot() {
		return nil
	}

	ping := time.NewTicker(streamPing)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ping.C:
			if !write(": ping\n\n") || !snapshot() {
				return nil
			}
		case _, ok := <-wake:
			if !ok || !drain() || !snapshot() {
				return nil
			}
		}
	}
}
