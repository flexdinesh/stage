package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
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
}

type streamHello struct {
	LatestID int64 `json:"latestId"`
	Reset    bool  `json:"reset"`
}

// streamUnread: push tags of groups with unread entries and the badge count.
type streamUnread struct {
	Tags  []string `json:"tags"`
	Badge int      `json:"badge"`
}

// notificationStreamCursor: the lastEventID notification id (>= 0), ok false
// when none.
func notificationStreamCursor(r *http.Request) (cursor int64, ok bool, err error) {
	raw, name := lastEventID(r)
	if raw == "" {
		return 0, false, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return 0, false, db.Invalid("invalid %s %q", name, raw)
	}
	return n, true, nil
}

// streamNotifications is GET /api/notifications/stream (docs/api.md): the
// inbox rows after a cursor, then live rows and unread snapshots, re-read
// from the database on every Inbox wake. On a Teams v1 shared installation
// rows, cursor and snapshots cover only the entries the viewer received
// (the store's own inbox, #900): another member's session-private rows
// never reach the stream.
func (s *server) streamNotifications(w http.ResponseWriter, r *http.Request) error {
	cursor, hasCursor, err := notificationStreamCursor(r)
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
	case cursor > latest:
		cursor, reset = latest, true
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
	accessEnded := false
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
		return true
	}
	if s.Access != nil {
		defer func() {
			// A transient storage failure also closes the stream, but
			// leaves the client free to reconnect with the same session.
			if requestCtx.Err() == nil && (accessEnded || errors.Is(context.Cause(ctx), auth.ErrSession)) {
				write("event: access-ended\ndata: {}\n\n")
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
		return write("event: %s\nid: %d\ndata: %s\n\n", name, id, b)
	}
	if !write("retry: 3000\n\n") || !event("hello", cursor, streamHello{LatestID: latest, Reset: reset}) {
		return nil
	}

	lastSent := cursor
	send := func(rows []db.Notification) bool {
		if len(rows) > 0 && !authorized() {
			return false
		}
		machine := func(int64) string { return "" }
		if len(rows) > 0 {
			machine = notify.MachineNames(ctx, s.Store)
		}
		for _, n := range rows {
			p := notify.PayloadFor(n, 0, machine(n.ConnectionID))
			if !event("notification", n.ID, streamNotification{
				ID: n.ID, Event: n.Event, CreatedAt: n.CreatedAt, Read: n.ReadAt != nil,
				Tag: p.Tag, Title: p.Title, Body: p.Body, URL: p.URL, Tier: p.Tier,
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
			if err != nil || !send(rows) {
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
				return false
			}
			latest, badge, err := s.Store.NotificationReadState(ctx)
			if err != nil {
				return false
			}
			// A commit can race the hub signal or a ping. Send those
			// rows before a snapshot that already includes them.
			if latest > lastSent {
				if !drain() {
					return false
				}
				continue
			}
			if s.Access == nil {
				badge, err = s.Store.NeedsInputCount(ctx)
				if err != nil {
					return false
				}
			}
			b, err := json.Marshal(streamUnread{Tags: tags, Badge: badge})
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
