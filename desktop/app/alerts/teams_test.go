package alerts

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/flexdinesh/stage/desktop/app/target"
)

// teamSession is a sign-in following team (0: none) on server.
func teamSession(t *testing.T, server target.Target, id string, team int64) Session {
	want := server.BaseURL() + streamPath
	if team != 0 {
		want += "?teamId=" + strconv.FormatInt(team, 10)
	}
	return Session{ID: id, Team: team, Prepare: func(r *http.Request) error {
		if r.URL.String() != want {
			t.Errorf("credential prepared for %s, want %s", r.URL, want)
			return ErrAccessEnded
		}
		r.AddCookie(&http.Cookie{Name: "stage_session", Value: id + "-credential"})
		return nil
	}}
}

// teamHello and teamNote send Teams v1 events with opaque ids.
func teamHello(c *fakeConn, id string, latest int64) {
	c.send(fmt.Sprintf("event: hello\nid: %s\ndata: {\"latestId\":%d,\"reset\":false}\n\n", id, latest))
}

func teamNote(c *fakeConn, id string, n wireNotification) {
	c.send(fmt.Sprintf("event: notification\nid: %s\ndata: {\"id\":%d,\"tag\":%q,\"title\":\"T\",\"createdAt\":%q}\n\n", id, n.ID, n.Tag, n.CreatedAt))
}

func savedServer(t *testing.T, m *multi, id string) *ServerPrefs {
	t.Helper()
	m.svc.mu.Lock()
	defer m.svc.mu.Unlock()
	if sp := m.svc.prefs.Servers[id]; sp != nil {
		return sp.clone()
	}
	return nil
}

// TestTeamStreamsAreScoped: a Teams v1 sign-in's stream follows one team
// (teamId), resumes from the server's opaque cursor, namespaces its note
// IDs by team, and a team change or team-ended purges only that scope:
// the sign-in, this machine's stream and its colliding task IDs stay.
func TestTeamStreamsAreScoped(t *testing.T) {
	type ended struct {
		server, session string
		team            int64
	}
	teamEnded := make(chan ended, 4)
	accessEnded := make(chan string, 4)
	m := newMulti(t, `{"version":2,"enabled":true,"servers":{"local":{"cursor":5}}}`, func(cfg *Config) {
		cfg.TeamEnded = func(server target.Target, id string, team int64) { teamEnded <- ended{server.ID, id, team} }
		cfg.AccessEnded = func(server target.Target, id string) { accessEnded <- id }
	})
	lc := m.local.next(t)
	_ = m.remote.next(t)
	lc.hello(5, false)
	lc.note(row(6, "task-7", 0))
	lc.unread(1, "task-7")
	m.badge(1)

	if !m.svc.SetSession(m.box, teamSession(t, m.box, "signin", 4)) {
		t.Fatal("team session rejected")
	}
	rc := m.remote.next(t)
	if rc.query != "teamId=4" || rc.hasCursor {
		t.Fatalf("team stream query %q, cursor %q", rc.query, rc.lastEventID)
	}
	teamHello(rc, "v1.A40", 40)
	teamNote(rc, "v1.A41", row(41, "task-7", 0))
	rc.unread(2, "task-7")
	m.badge(3)
	m.idle()
	if ids := m.sink.showIDs(); !slices.Contains(ids, "local/task-7") || !slices.Contains(ids, "s-box/t4/task-7") {
		t.Fatalf("shown %v: the same task on another server or team must not collide", ids)
	}
	if sp := savedServer(t, m, "s-box"); sp == nil || sp.Replay != "v1.A41" || sp.Cursor == nil || *sp.Cursor != 41 {
		t.Fatalf("saved %+v: replay token and numeric cursor are kept apart", sp)
	}
	if server, team, path := m.svc.Target("s-box/t4/task-7"); server != "s-box" || team != 4 || path != "/tasks/7" {
		t.Fatalf("click target %q %d %q", server, team, path)
	}

	// A transport failure resumes the same scope with the opaque cursor.
	rc.close()
	rc = m.remote.next(t)
	if rc.query != "teamId=4" || rc.lastEventID != "v1.A41" {
		t.Fatalf("reconnect query %q cursor %q", rc.query, rc.lastEventID)
	}
	teamHello(rc, "v1.A41", 41)
	rc.unread(2, "task-7")

	// Another team of the same sign-in starts over; team 4's alerts go.
	m.sink.mu.Lock()
	m.sink.gate = make(chan struct{})
	m.sink.mu.Unlock()
	teamNote(rc, "v1.A42", row(42, "task-9", 0))
	eventually(t, "delayed team 4 note in show", func() bool {
		m.sink.mu.Lock()
		defer m.sink.mu.Unlock()
		return m.sink.started >= 3
	})
	if !m.svc.SetSession(m.box, teamSession(t, m.box, "signin", 5)) {
		t.Fatal("second team rejected")
	}
	m.sink.mu.Lock()
	close(m.sink.gate)
	m.sink.gate = nil
	m.sink.mu.Unlock()
	rc = m.remote.next(t)
	if rc.query != "teamId=5" || rc.hasCursor {
		t.Fatalf("new team stream query %q cursor %q", rc.query, rc.lastEventID)
	}
	m.badge(1)
	eventually(t, "team 4 notes closed", func() bool { return slices.Contains(m.sink.closed(), "s-box/t4/task-7") })
	if slices.Contains(m.sink.showIDs(), "s-box/t4/task-9") {
		t.Fatal("a delayed note of the old team showed after the switch")
	}
	if slices.Contains(m.sink.closed(), "local/task-7") {
		t.Fatal("a team change closed another server's notification")
	}
	if server, _, path := m.svc.Target("s-box/t4/task-7"); server != "" || path != "/" {
		t.Fatalf("a stale team's click opened %q %q", server, path)
	}
	teamHello(rc, "v1.B9", 9)
	teamNote(rc, "v1.B10", row(10, "task-7", 0))
	rc.unread(1, "task-7")
	m.badge(2)
	m.idle()
	if !slices.Contains(m.sink.showIDs(), "s-box/t5/task-7") {
		t.Fatalf("shown %v", m.sink.showIDs())
	}

	// Leaving the team purges its scope, keeps the sign-in.
	rc.send("event: team-ended\ndata: {}\n\n")
	select {
	case got := <-teamEnded:
		if got != (ended{"s-box", "signin", 5}) {
			t.Fatalf("team ended %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("credential owner did not get team-ended")
	}
	m.badge(1)
	eventually(t, "team 5 notes closed", func() bool { return slices.Contains(m.sink.closed(), "s-box/t5/task-7") })
	if sp := savedServer(t, m, "s-box"); sp != nil {
		t.Fatalf("team scope survived team-ended: %+v", sp)
	}
	select {
	case id := <-accessEnded:
		t.Fatalf("team-ended ended the sign-in %q", id)
	default:
	}
	if b := m.svc.Badges(); b[target.LocalID] != 1 {
		t.Fatalf("badges %v", b)
	}

	// A membership refused on connect is a team loss too; a multi-team
	// account without a selection waits for one.
	m.remote.setStatusBody(http.StatusForbidden, `{"code":"team_forbidden"}`)
	m.svc.SetSession(m.box, teamSession(t, m.box, "signin", 6))
	select {
	case got := <-teamEnded:
		if got.team != 6 {
			t.Fatalf("team ended %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("membership 403 did not end the team")
	}
	m.remote.setStatusBody(http.StatusBadRequest, `{"code":"team_required"}`)
	m.svc.SetSession(m.box, teamSession(t, m.box, "signin", 0))
	eventually(t, "team required request", func() bool { return m.remote.requestCount() >= 6 })
	n := m.remote.requestCount()
	time.Sleep(100 * time.Millisecond)
	if m.remote.requestCount() != n {
		t.Fatal("a stream without a team kept retrying instead of waiting for a selection")
	}
	select {
	case id := <-accessEnded:
		t.Fatalf("team errors ended the sign-in %q", id)
	default:
	}
	m.remote.setStatus(0)
	m.svc.SetSession(m.box, teamSession(t, m.box, "signin", 7))
	if rc = m.remote.next(t); rc.query != "teamId=7" {
		t.Fatalf("selection did not resume the stream: %q", rc.query)
	}
}

// TestOnlyVerifiedBadgesCount: a stream's badge counts only once it
// arrived in the stream's current sign-in and team.
func TestOnlyVerifiedBadgesCount(t *testing.T) {
	m := newMulti(t, "")
	_ = m.local.next(t)
	_ = m.remote.next(t)
	m.svc.SetSession(m.box, teamSession(t, m.box, "signin", 4))
	rc := m.remote.next(t)
	teamHello(rc, "v1.A1", 1)
	rc.unread(3)
	m.badge(3)
	m.svc.mu.Lock()
	m.svc.streams["s-box"].session.Team = 9 // a scope the badge was not verified in
	stale := m.svc.badgeLocked()
	sum := m.svc.badge
	m.svc.mu.Unlock()
	if !stale || sum != 0 {
		t.Fatalf("unverified badge counted: changed %v sum %d", stale, sum)
	}
}
