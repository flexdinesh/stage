package itest

import (
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flexdinesh/stage/desktop/app/alerts"
	"github.com/flexdinesh/stage/desktop/app/session"
	"github.com/flexdinesh/stage/desktop/app/target"
)

// teamsServer is a scripted Teams v1 shared server (the real server only
// selects Teams v1 in its own tests until cutover, #911): sign-in, account
// bootstrap, team membership checks, a team-scoped task and attachment, a
// slow scoped request and a notification stream per team with opaque
// cursors and team-ended.
type teamsServer struct {
	t            *testing.T
	srv          *httptest.Server
	installation string
	token        string

	mu       sync.Mutex
	members  map[int64]bool
	revoked  bool
	streams  map[*teamStream]struct{}
	queries  []string
	seen     []http.Header
	slowOpen int
	release  chan struct{}
}

type teamStream struct {
	team   int64
	events chan string
}

func newTeamsServer(t *testing.T, installation string, teams ...int64) *teamsServer {
	s := &teamsServer{t: t, installation: installation, members: map[int64]bool{}, streams: map[*teamStream]struct{}{},
		token: base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%-32s", installation))), release: make(chan struct{})}
	for _, team := range teams {
		s.members[team] = true
	}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *teamsServer) url() string {
	u, err := target.NormalizeURL(s.srv.URL)
	if err != nil {
		s.t.Fatal(err)
	}
	return u
}

func (s *teamsServer) member(team int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.members[team]
}

// remove takes the account out of team: open streams of it end with
// team-ended, later checks get 403.
func (s *teamsServer) remove(team int64) {
	s.mu.Lock()
	delete(s.members, team)
	for st := range s.streams {
		if st.team == team {
			st.events <- "event: team-ended\ndata: {}\n\n"
		}
	}
	s.mu.Unlock()
}

func (s *teamsServer) add(team int64) {
	s.mu.Lock()
	s.members[team] = true
	s.mu.Unlock()
}

// notify sends a row of team to its open streams.
func (s *teamsServer) notify(team, id int64, tag string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for st := range s.streams {
		if st.team == team {
			st.events <- fmt.Sprintf("event: notification\nid: v1.%d.%d\ndata: {\"id\":%d,\"tag\":%q,\"title\":\"Task\",\"createdAt\":%q}\n\n"+
				"event: unread\ndata: {\"tags\":[%q],\"badge\":1}\n\n", team, id, id, tag, time.Now().UTC().Format(time.RFC3339), tag)
		}
	}
}

func (s *teamsServer) streamQueries() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.queries)
}

func (s *teamsServer) headers() []http.Header {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.seen)
}

func (s *teamsServer) slow() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.slowOpen
}

func teamError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	fmt.Fprintf(w, `{"error":%q,"code":%q}`, code, code)
}

func (s *teamsServer) serve(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie("stage_session")
	s.mu.Lock()
	authenticated := err == nil && cookie.Value == s.token && !s.revoked
	s.seen = append(s.seen, r.Header.Clone())
	s.mu.Unlock()
	if strings.Contains(r.URL.RawQuery, target.ViewQuery) || strings.Contains(r.URL.RawQuery, target.AttachmentTarget) || r.Header.Get(target.ViewHeader) != "" {
		s.t.Errorf("bridge-only view token reached the server: %s %s", r.URL, r.Header)
	}
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/api/health":
		fmt.Fprint(w, `{"sharedAccess":true,"identity":"stage"}`)
		return
	case "/api/auth/status":
		fmt.Fprintf(w, `{"mode":"claimed","installationId":%q,"canonicalUrl":%q}`, s.installation, "http://"+r.Host)
		return
	case "/api/auth/login":
		s.mu.Lock()
		s.revoked = false
		s.mu.Unlock()
		http.SetCookie(w, &http.Cookie{Name: "stage_session", Value: s.token, Path: "/", HttpOnly: true, Expires: time.Now().Add(time.Hour)})
		fmt.Fprint(w, `{}`)
		return
	}
	if !authenticated {
		teamError(w, http.StatusUnauthorized, "authentication_required")
		return
	}
	if r.URL.Path == "/api/auth/logout" {
		s.mu.Lock()
		s.revoked = true
		s.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.URL.Path == "/api/me" {
		fmt.Fprint(w, `{"id":1,"email":"x@example.test","role":"member","status":"active","instanceAdmin":false}`)
		return
	}
	if n, ok := strings.CutPrefix(r.URL.Path, "/api/teams/"); ok {
		team, _ := strconv.ParseInt(n, 10, 64)
		if !s.member(team) {
			teamError(w, http.StatusForbidden, "team_forbidden")
			return
		}
		fmt.Fprintf(w, `{"id":%d,"name":"Team %d","role":"member"}`, team, team)
		return
	}
	selector := r.Header.Get("Stage-Team-Id")
	if q := r.URL.Query().Get("teamId"); q != "" {
		selector = q
	}
	team, _ := strconv.ParseInt(selector, 10, 64)
	if team == 0 {
		teamError(w, http.StatusBadRequest, "team_required")
		return
	}
	if !s.member(team) {
		teamError(w, http.StatusForbidden, "team_forbidden")
		return
	}
	switch {
	case r.URL.Path == "/api/notifications/stream":
		s.stream(w, r, team)
	case r.URL.Path == "/api/slow":
		s.mu.Lock()
		s.slowOpen++
		release := s.release
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			s.slowOpen--
			s.mu.Unlock()
		}()
		select {
		case <-r.Context().Done():
		case <-release:
			teamError(w, http.StatusUnauthorized, "authentication_required")
		}
	case strings.HasPrefix(r.URL.Path, "/api/attachments/"):
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprintf(w, "%s team %d %s", s.installation, team, strings.TrimPrefix(r.URL.Path, "/api/attachments/"))
	case strings.HasPrefix(r.URL.Path, "/api/tasks/"):
		fmt.Fprintf(w, `{"installation":%q,"team":%d,"id":%s}`, s.installation, team, strings.TrimPrefix(r.URL.Path, "/api/tasks/"))
	default:
		http.NotFound(w, r)
	}
}

func (s *teamsServer) stream(w http.ResponseWriter, r *http.Request, team int64) {
	st := &teamStream{team: team, events: make(chan string, 16)}
	s.mu.Lock()
	s.streams[st] = struct{}{}
	s.queries = append(s.queries, r.URL.RawQuery+"|"+r.Header.Get("Last-Event-ID"))
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.streams, st)
		s.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprintf(w, "event: hello\nid: v1.%d.0\ndata: {\"latestId\":0}\n\nevent: unread\ndata: {\"tags\":[],\"badge\":0}\n\n", team)
	rc := http.NewResponseController(w)
	_ = rc.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-st.events:
			fmt.Fprint(w, ev)
			_ = rc.Flush()
			if strings.Contains(ev, "team-ended") {
				return
			}
		}
	}
}

// personalSocket is a personal Stage server on this machine's socket.
func personalSocket(t *testing.T) string {
	dir, err := os.MkdirTemp("", "tm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(target.ViewHeader) != "" || r.Header.Get("Cookie") != "" {
			t.Errorf("personal request carried %s", r.Header)
		}
		switch r.URL.Path {
		case "/api/health":
			fmt.Fprint(w, `{"sharedAccess":false}`)
		case "/api/notifications/stream":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "event: hello\nid: 5\ndata: {\"latestId\":5}\n\nevent: unread\ndata: {\"tags\":[],\"badge\":0}\n\n")
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
		default:
			fmt.Fprint(w, `{"installation":"personal","id":7}`)
		}
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return sock
}

// send is one page request through the scheme handler with headers.
func (a *app) send(ctx context.Context, method, path string, header http.Header) (int, string) {
	a.t.Helper()
	r, err := http.NewRequestWithContext(ctx, method, "mygo://localhost"+path, nil)
	if err != nil {
		a.t.Fatal(err)
	}
	r.RequestURI = r.URL.RequestURI()
	for k, v := range header {
		r.Header[k] = v
	}
	if method != http.MethodGet {
		r.Header.Set("Origin", "mygo://localhost")
	}
	rec := newStreamRecorder()
	a.h.ServeHTTP(rec, r)
	return rec.result()
}

func viewHeader(view uint64, teams ...int64) http.Header {
	h := http.Header{}
	if view != 0 {
		h.Set(target.ViewHeader, strconv.FormatUint(view, 10))
	}
	for _, team := range teams {
		h.Add("Stage-Team-Id", strconv.FormatInt(team, 10))
	}
	return h
}

// TestDesktopTeamSessions: one desktop account on two teams of saved
// server X and on saved server Y with colliding task IDs, next to this
// machine's personal server. Each scoped request, stream, attachment and
// native notification belongs to the target, sign-in, team and view it
// was made in; switching, delayed responses, revoked membership, a
// restart, removal and sign-out affect only their own server and team.
func TestDesktopTeamSessions(t *testing.T) {
	ctx := t.Context()
	localSock := personalSocket(t)
	x := newTeamsServer(t, "install-x", 1, 2)
	y := newTeamsServer(t, "install-y", 1)
	local := target.Local(localSock)
	tx := target.Target{ID: "s-xxxxxxxx", Name: "X", Kind: target.KindRemote, URL: x.url()}
	ty := target.Target{ID: "s-yyyyyyyy", Name: "Y", Kind: target.KindRemote, URL: y.url()}

	dir := filepath.Join(t.TempDir(), "sessions")
	sink := &recSink{}
	var svc *alerts.Service
	var store *session.Store
	accountChanges := map[string]int{}
	var mu sync.Mutex
	store, err := session.Open(dir, func(t target.Target) {
		mu.Lock()
		accountChanges[t.ID]++
		mu.Unlock()
		svc.SetSession(t, store.AlertSession(t))
	})
	if err != nil {
		t.Fatal(err)
	}
	store.OnTeamChanged(func(t target.Target) { svc.SetSession(t, store.AlertSession(t)) })
	svc = alerts.New(alerts.Config{
		Sink: sink, RestoreSession: store.AlertSession,
		AccessEnded: func(server target.Target, id string) { t.Errorf("access ended for %s", server.ID) },
		TeamEnded: func(server target.Target, id string, team int64) {
			go func() {
				if err := store.AlertTeamEnded(server, id, team); err != nil {
					t.Error(err)
				}
			}()
		},
		MinBackoff: 10 * time.Millisecond, MaxBackoff: 30 * time.Millisecond,
	})
	svc.SetServers([]target.Target{local, tx, ty})
	svc.Start()
	t.Cleanup(func() { _ = svc.Close() })
	a := newApp(t, "")
	a.proxy.Sessions = store
	epoch := 0
	a.proxy.AccountEpoch = func() int { return epoch }

	// This machine: personal, no team and no view token reaches the server.
	a.proxy.SetServer(local, false)
	if code, body := a.send(ctx, "GET", "/api/tasks/7", viewHeader(9)); code != 200 || !strings.Contains(body, "personal") {
		t.Fatalf("personal request: %d %s", code, body)
	}

	// X: sign in, no team selected yet (pre-selection requests pass as
	// before), then team 1.
	a.proxy.SetServer(tx, true)
	login := func() {
		t.Helper()
		a.json("POST", "/api/auth/login", map[string]string{"email": "x@example.test", "password": "pw"}, 200, nil)
	}
	login()
	if v := store.View(tx); v.Teams {
		t.Fatal("a sign-in starts without a team view")
	}
	if _, err := store.Select(ctx, tx, 3); err == nil {
		t.Fatal("selected a team the account is not a member of")
	}
	g1, err := store.Select(ctx, tx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if code, body := a.send(ctx, "GET", "/api/tasks/7", viewHeader(g1, 1)); code != 200 || !strings.Contains(body, `"team":1`) {
		t.Fatalf("team 1 task: %d %s", code, body)
	}
	for name, h := range map[string]http.Header{
		"no view":    viewHeader(0, 1),
		"stale view": viewHeader(g1+100, 1),
		"other team": viewHeader(g1, 2),
		"no team":    viewHeader(g1),
		"two teams":  viewHeader(g1, 1, 1),
	} {
		if code, body := a.send(ctx, "GET", "/api/tasks/7", h); code == 200 {
			t.Errorf("%s: forwarded %s", name, body)
		}
	}
	if code, _ := a.send(ctx, "GET", "/api/me", nil); code != 200 {
		t.Fatalf("account route needs no team: %d", code)
	}
	waitUntil(t, "X stream follows team 1", 5*time.Second, func() bool {
		return slices.ContainsFunc(x.streamQueries(), func(q string) bool { return strings.HasPrefix(q, "teamId=1|") })
	})

	// Team 1 work in flight: a page stream, a slow request that would
	// answer 401 late, and an attachment of view g1.
	streamCtx, cancelStream := context.WithCancel(ctx)
	defer cancelStream()
	_, streamDone := a.stream(streamCtx, "/api/notifications/stream?teamId=1&stage-view="+strconv.FormatUint(g1, 10), "")
	slowDone := make(chan int, 1)
	go func() {
		code, _ := a.send(ctx, "GET", "/api/slow", viewHeader(g1, 1))
		slowDone <- code
	}()
	waitUntil(t, "slow team 1 request", 5*time.Second, func() bool { return x.slow() == 1 })
	asset := func(view uint64, team int64) string {
		return "/api/attachments/9?" + url.Values{target.AttachmentTarget: {tx.AttachmentScope(epoch, view)}, "teamId": {strconv.FormatInt(team, 10)}}.Encode()
	}
	if code, body := a.send(ctx, "GET", asset(g1, 1), nil); code != 200 || body != "install-x team 1 9" {
		t.Fatalf("team 1 attachment: %d %s", code, body)
	}
	x.notify(1, 11, "task-7")
	waitUntil(t, "team 1 notification", 5*time.Second, func() bool {
		return slices.ContainsFunc(sink.notes(), func(n alerts.Note) bool { return n.ID == tx.ID+"/t1/task-7" })
	})

	// Team 2 of the same sign-in: team 1's view ends everywhere.
	g2, err := store.Select(ctx, tx, 2)
	if err != nil || g2 <= g1 {
		t.Fatalf("select team 2: %d %v", g2, err)
	}
	select {
	case <-streamDone:
	case <-time.After(3 * time.Second):
		t.Fatal("team 1 page stream survived the team change")
	}
	select {
	case code := <-slowDone:
		if code == 200 {
			t.Fatalf("slow team 1 request answered %d", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("team 1 request survived the team change")
	}
	close(x.release) // a late 401 of the old view never reaches the store
	if code, _ := a.send(ctx, "GET", "/api/me", nil); code != 200 {
		t.Fatal("a delayed old-view response ended the sign-in")
	}
	if code, _ := a.send(ctx, "GET", asset(g1, 1), nil); code != http.StatusGone {
		t.Fatalf("team 1 attachment URL after the change: %d", code)
	}
	if code, _ := a.send(ctx, "GET", "/api/tasks/7", viewHeader(g1, 1)); code != http.StatusConflict {
		t.Fatalf("team 1 request after the change: %d", code)
	}
	if code, body := a.send(ctx, "GET", asset(g2, 2), nil); code != 200 || body != "install-x team 2 9" {
		t.Fatalf("team 2 attachment: %d %s", code, body)
	}
	waitUntil(t, "X stream follows team 2", 5*time.Second, func() bool {
		return slices.ContainsFunc(x.streamQueries(), func(q string) bool { return q == "teamId=2|" })
	})
	waitUntil(t, "team 1 notification closed", 5*time.Second, func() bool { return slices.Contains(sink.closed(), tx.ID+"/t1/task-7") })
	if server, _, path := svc.Target(tx.ID + "/t1/task-7"); server != "" || path != "/" {
		t.Fatalf("a team 1 click after the change opened %q %q", server, path)
	}
	x.notify(2, 12, "task-7")

	// Y: the same task id, another installation; X keeps its stream.
	a.proxy.SetServer(ty, true)
	if code, _ := a.send(ctx, "GET", "/api/tasks/7", viewHeader(g2, 2)); code != http.StatusUnauthorized {
		t.Fatalf("X's view reached Y: %d", code)
	}
	login()
	gy, err := store.Select(ctx, ty, 1)
	if err != nil {
		t.Fatal(err)
	}
	if code, body := a.send(ctx, "GET", "/api/tasks/7", viewHeader(gy, 1)); code != 200 || !strings.Contains(body, "install-y") {
		t.Fatalf("Y task: %d %s", code, body)
	}
	waitUntil(t, "Y stream", 5*time.Second, func() bool { return len(y.streamQueries()) > 0 })
	y.notify(1, 13, "task-7")
	waitUntil(t, "notes of both servers", 5*time.Second, func() bool {
		var ids []string
		for _, n := range sink.notes() {
			ids = append(ids, n.ID)
		}
		return slices.Contains(ids, tx.ID+"/t2/task-7") && slices.Contains(ids, ty.ID+"/t1/task-7")
	})
	if server, team, path := svc.Target(ty.ID + "/t1/task-7"); server != ty.ID || team != 1 || path != "/tasks/7" {
		t.Fatalf("Y click %q %d %q", server, team, path)
	}
	if err := store.CheckTeam(ctx, ty, 1); err != nil {
		t.Fatalf("click recheck: %v", err)
	}
	waitUntil(t, "badge sums verified streams", 5*time.Second, func() bool {
		b := svc.Badges()
		return b[tx.ID] == 1 && b[ty.ID] == 1
	})

	// Revoked membership on X: team loss, not sign-out; Y untouched.
	x.remove(2)
	waitUntil(t, "X team 2 ended", 5*time.Second, func() bool { v := store.View(tx); return v.Teams && v.Team == 0 })
	if hint, err := store.Hint(ctx, tx); err != nil || hint != 0 {
		t.Fatalf("X hint after removal: %d %v", hint, err)
	}
	waitUntil(t, "X team 2 alerts purged", 5*time.Second, func() bool {
		return slices.Contains(sink.closed(), tx.ID+"/t2/task-7") && svc.Badges()[tx.ID] == 0
	})
	if slices.Contains(sink.closed(), ty.ID+"/t1/task-7") {
		t.Fatal("X's team loss closed Y's notification")
	}
	if err := store.CheckTeam(ctx, tx, 2); err == nil {
		t.Fatal("a click into a revoked team passed its recheck")
	}
	if code, _ := a.send(ctx, "GET", "/api/me", nil); code != 200 {
		t.Fatal("Y lost its sign-in")
	}
	a.proxy.SetServer(tx, true)
	if code, _ := a.send(ctx, "GET", "/api/me", nil); code != 200 {
		t.Fatal("team loss signed X out")
	}
	if code, body := a.send(ctx, "GET", "/api/tasks/7", viewHeader(store.View(tx).Generation, 2)); code != http.StatusConflict || !strings.Contains(body, "team_required") {
		t.Fatalf("scoped request without a team: %d %s", code, body)
	}

	// Restart: a new store resumes Y's team after rechecking it.
	restarted, err := session.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if hint, err := restarted.Hint(ctx, ty); err != nil || hint != 1 {
		t.Fatalf("Y hint after restart: %d %v", hint, err)
	}
	if s := restarted.AlertSession(ty); s.Team != 1 || s.ID == "" {
		t.Fatalf("Y alerts after restart follow team %d", s.Team)
	}
	if hint, _ := restarted.Hint(ctx, tx); hint != 0 {
		t.Fatalf("X resumed a lost team %d", hint)
	}
	y.remove(1)
	if hint, err := restarted.Hint(ctx, ty); err != nil || hint != 0 {
		t.Fatalf("a revoked team resumed after restart: %d %v", hint, err)
	}
	y.add(1)
	if _, err := store.Select(ctx, ty, 1); err != nil {
		t.Fatal(err)
	}

	// Sign-out of X keeps Y's sign-in and team; removing Y forgets them.
	a.json("POST", "/api/auth/logout", nil, 204, nil)
	if v := store.View(tx); v.Teams {
		t.Fatal("sign-out kept X's team view")
	}
	if hint, err := store.Hint(ctx, ty); err != nil || hint != 1 {
		t.Fatalf("X's sign-out changed Y: %d %v", hint, err)
	}
	if err := store.Forget(ty); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 0 {
		t.Fatalf("sign-out and removal left session files: %v %v", files, err)
	}
	for _, h := range x.headers() {
		if h.Get(target.ViewHeader) != "" {
			t.Fatal("view header reached X")
		}
	}
}
