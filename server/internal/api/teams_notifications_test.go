package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/notify"
	"github.com/flexdinesh/stage/server/internal/workevent"
)

// teamInboxEnv is a liveNotifyEnv with a second team, Blue: Ada is its
// first admin and Bob a member of both teams (#903).
type teamInboxEnv struct {
	*liveNotifyEnv
	blue, ada                string
	blueID                   int64
	redTask, privTask, blueT int64
	redN, privN, blueN       int64
}

func newTeamInboxEnv(t *testing.T) *teamInboxEnv {
	t.Helper()
	le := newLiveNotifyEnv(t)
	ti := &teamInboxEnv{liveNotifyEnv: le}
	var blue struct{ ID int64 }
	le.do(t, call{method: "POST", path: "/api/admin/teams", body: `{"name":"Blue"}`, cookie: le.owner}, 201, &blue)
	ti.blueID, ti.blue = blue.ID, fmt.Sprint(blue.ID)
	ti.ada = le.member(t, le.owner, fmt.Sprintf("/api/admin/teams/%d/first-admin-invitations", blue.ID), "ada@example.test", "").Token.Reveal()
	var issued struct{ URL string }
	le.do(t, call{method: "POST", path: fmt.Sprintf("/api/teams/%d/invitations", blue.ID), body: `{"email":"bob@example.test","role":"member"}`,
		cookie: ti.ada}, 201, &issued)
	le.do(t, call{method: "POST", path: "/api/auth/invite/accept", body: fmt.Sprintf(`{"token":%q}`, notificationToken(t, issued.URL)), cookie: le.bob}, 200, nil)

	red := ti.in(le.def)
	var project struct{ ID int64 }
	le.do(t, call{method: "POST", path: "/api/projects", body: `{"title":"Red work"}`, cookie: le.alice, headers: red}, 201, &project)
	task := func(cookie string, headers [][2]string, projectID int64, extra string) int64 {
		var out struct{ ID int64 }
		le.do(t, call{method: "POST", path: "/api/tasks", cookie: cookie, headers: headers,
			body: fmt.Sprintf(`{"projectId":%d,"title":"t","prompt":"p"%s}`, projectID, extra)}, 201, &out)
		return out.ID
	}
	ti.redTask = task(le.alice, red, project.ID, "")
	ti.privTask = task(le.alice, red, project.ID, `,"visibility":"private"`)
	le.do(t, call{method: "POST", path: "/api/projects", body: `{"title":"Blue work"}`, cookie: ti.ada, headers: ti.in(blue.ID)}, 201, &project)
	ti.blueT = task(ti.ada, ti.in(blue.ID), project.ID, "")
	ti.redN = ti.insert(t, ti.redTask, "red-team-title")
	ti.privN = ti.insert(t, ti.privTask, "alice-private-title")
	ti.blueN = ti.insert(t, ti.blueT, "blue-team-title")
	return ti
}

func (ti *teamInboxEnv) in(team int64) [][2]string {
	return [][2]string{{"Stage-Team-Id", fmt.Sprint(team)}}
}

// insert records a done entry for task the way the notifier does on a
// Teams server: it takes the task's team and visibility.
func (ti *teamInboxEnv) insert(t *testing.T, task int64, title string) int64 {
	t.Helper()
	id, err := ti.store.InsertNotification(context.Background(), db.NewNotification{
		Event: db.EventDone, Title: title, URL: fmt.Sprintf("/tasks/%d", task), TaskID: &task, TeamScoped: true})
	return mustValue(t, id, err)
}

// ids lists the entry IDs cookie reads in team, newest first.
func (ti *teamInboxEnv) ids(t *testing.T, cookie string, team int64) []int64 {
	t.Helper()
	var list struct{ Notifications []struct{ ID int64 } }
	ti.do(t, call{method: "GET", path: "/api/notifications", cookie: cookie, headers: ti.in(team)}, 200, &list)
	out := []int64{}
	for _, n := range list.Notifications {
		out = append(out, n.ID)
	}
	return out
}

func (ti *teamInboxEnv) badge(t *testing.T, cookie string, team int64) int {
	t.Helper()
	var b struct{ Unread int }
	ti.do(t, call{method: "GET", path: "/api/badge", cookie: cookie, headers: ti.in(team)}, 200, &b)
	return b.Unread
}

// open opens cookie's stream in team with query (after=, or empty) and
// lastID (Last-Event-ID, or empty), and returns its events after hello.
func (ti *teamInboxEnv) open(t *testing.T, cookie string, team int64, query, lastID string, status int) (<-chan sseEvent, helloEvent, string) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	url := fmt.Sprintf("%s/api/notifications/stream?teamId=%d%s", ti.srv.URL, team, query)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	req = mustValue(t, req, err)
	req.Host = "stage.test"
	req.AddCookie(&http.Cookie{Name: "stage_session", Value: cookie})
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	res, err := ti.srv.Client().Do(req)
	res = mustValue(t, res, err)
	t.Cleanup(func() { cancel(); res.Body.Close() })
	if res.StatusCode != status {
		t.Fatalf("stream in %d: %d, want %d", team, res.StatusCode, status)
	}
	if status != 200 {
		return nil, helloEvent{}, ""
	}
	events := sseReader(t, res)
	hello, id := readHello(t, events)
	return events, hello, id
}

// replay reads notification rows until the first unread snapshot; it
// returns the rows, their event IDs and the snapshot.
func replay(t *testing.T, events <-chan sseEvent) ([]streamRow, []string, unreadEvent) {
	t.Helper()
	var rows []streamRow
	var ids []string
	for {
		ev := nextSSE(t, events, true)
		if ev.name == "unread" {
			return rows, ids, decodeEvent[unreadEvent](t, ev, "unread")
		}
		rows = append(rows, decodeEvent[streamRow](t, ev, "notification"))
		ids = append(ids, ev.id)
	}
}

func idList(rows []streamRow) []int64 {
	out := []int64{}
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out
}

func sameIDs(got, want []int64) bool { return fmt.Sprint(got) == fmt.Sprint(want) }

// One account in two teams reads two separate inboxes under one cookie:
// lists, counts, tags and read state stay in the request's team, private
// work reaches only its owner, and a team the caller left answers 403.
func TestTeamsInboxIsolatedPerTeam(t *testing.T) {
	ti := newTeamInboxEnv(t)
	red, blue := ti.def, ti.blueID
	for _, c := range []struct {
		who, cookie string
		team        int64
		want        []int64
	}{
		{"bob in Red", ti.bob, red, []int64{ti.redN}},
		{"bob in Blue", ti.bob, blue, []int64{ti.blueN}},
		{"alice", ti.alice, red, []int64{ti.privN, ti.redN}},
		{"carol", ti.carol, red, []int64{ti.redN}},
		{"team admin", ti.owner, red, []int64{ti.redN}},
		{"ada", ti.ada, blue, []int64{ti.blueN}},
	} {
		if got := ti.ids(t, c.cookie, c.team); !sameIDs(got, c.want) {
			t.Errorf("%s reads %v, want %v", c.who, got, c.want)
		}
	}
	ti.code(t, call{method: "GET", path: "/api/notifications", cookie: ti.ada, headers: ti.in(red)}, 403, "team_forbidden")
	ti.code(t, call{method: "GET", path: "/api/badge", cookie: ti.ada, headers: ti.in(red)}, 403, "team_forbidden")
	ti.code(t, call{method: "GET", path: "/api/notifications", cookie: ti.bob}, 400, "team_required")

	if ti.badge(t, ti.bob, red) != 1 || ti.badge(t, ti.bob, blue) != 1 || ti.badge(t, ti.alice, red) != 2 {
		t.Fatal("badges are not per team")
	}
	var tags struct{ Tags []string }
	ti.do(t, call{method: "GET", path: "/api/notifications/unread-tags", cookie: ti.bob, headers: ti.in(blue)}, 200, &tags)
	if strings.Join(tags.Tags, ",") != fmt.Sprintf("task-%d", ti.blueT) {
		t.Fatalf("bob's Blue tags %v", tags.Tags)
	}
	// A Blue group named in a Red request changes nothing.
	ti.do(t, call{method: "POST", path: "/api/notifications/read", cookie: ti.bob, headers: ti.in(red),
		body: fmt.Sprintf(`{"groups":["task:%d"]}`, ti.blueT)}, 204, nil)
	if ti.badge(t, ti.bob, blue) != 1 {
		t.Fatal("a Red request read a Blue entry")
	}
	ti.do(t, call{method: "POST", path: "/api/notifications/read", cookie: ti.bob, headers: ti.in(red), body: fmt.Sprintf(`{"upTo":%d}`, ti.blueN)}, 204, nil)
	if ti.badge(t, ti.bob, red) != 0 || ti.badge(t, ti.bob, blue) != 1 || ti.badge(t, ti.carol, red) != 1 {
		t.Fatal("reading all in Red reached Blue or another account")
	}
	var groups struct{ Groups []struct{ Title string } }
	ti.do(t, call{method: "GET", path: "/api/notifications/groups", cookie: ti.carol, headers: ti.in(red)}, 200, &groups)
	raw, err := json.Marshal(groups)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "alice-private-title") || strings.Contains(string(raw), "blue-team-title") {
		t.Fatalf("carol's groups leak: %s", raw)
	}
}

// Streams are per team: event IDs are opaque cursors bound to the team,
// account and membership; another team's cursor resets to the visible
// baseline; numeric cursors still replay that team's rows; removal ends
// the team's stream (team-ended, then 403) and leaves the other team's,
// and logout ends every stream (access-ended, then 401).
func TestTeamsNotificationStreamScopedCursors(t *testing.T) {
	ti := newTeamInboxEnv(t)
	red, blue := ti.def, ti.blueID

	events, hello, helloID := ti.open(t, ti.bob, red, "&after=0", "", 200)
	rows, ids, unread := replay(t, events)
	if !sameIDs(idList(rows), []int64{ti.redN}) || unread.Badge != 1 || hello.Reset {
		t.Fatalf("bob's Red replay %v, snapshot %+v, hello %+v", idList(rows), unread, hello)
	}
	for _, id := range append(ids, helloID) {
		if !strings.HasPrefix(id, "v1.") {
			t.Fatalf("event ID %q is not an opaque cursor", id)
		}
	}
	redCursor := ids[0]

	// Red's cursor on Blue: the visible baseline, never a replay.
	events, hello, _ = ti.open(t, ti.bob, blue, "", redCursor, 200)
	if rows, _, unread = replay(t, events); len(rows) != 0 || !hello.Reset || unread.Badge != 1 {
		t.Fatalf("foreign cursor replayed %v, hello %+v, snapshot %+v", idList(rows), hello, unread)
	}
	// Another account's cursor in the same team resets too.
	events, hello, _ = ti.open(t, ti.carol, red, "", redCursor, 200)
	if rows, _, _ = replay(t, events); len(rows) != 0 || !hello.Reset {
		t.Fatalf("carol replayed bob's cursor: %v, %+v", idList(rows), hello)
	}
	// The same cursor in its own scope resumes after it.
	events, hello, _ = ti.open(t, ti.bob, red, "", redCursor, 200)
	if rows, _, _ = replay(t, events); len(rows) != 0 || hello.Reset {
		t.Fatalf("own cursor: %v, %+v", idList(rows), hello)
	}
	// A numeric cursor (pre-#903 clients) replays only the team's rows.
	events, _, _ = ti.open(t, ti.bob, blue, "&after=0", "", 200)
	if rows, _, _ = replay(t, events); !sameIDs(idList(rows), []int64{ti.blueN}) {
		t.Fatalf("numeric cursor on Blue replayed %v", idList(rows))
	}

	redStream, _, _ := ti.open(t, ti.bob, red, "", "", 200)
	replay(t, redStream)
	blueStream, _, _ := ti.open(t, ti.bob, blue, "", "", 200)
	replay(t, blueStream)
	ti.do(t, call{method: "DELETE", path: fmt.Sprintf("/api/teams/%d/members/%d", red, ti.bobID), cookie: ti.owner}, 204, nil)
	if ev := endEvent(t, redStream); ev.name != "team-ended" {
		t.Fatalf("removed member's Red stream: %+v", ev)
	}
	ti.open(t, ti.bob, red, "&after=0", "", 403)
	// A Red entry recorded after the removal never reaches Bob's Blue stream.
	later := ti.insert(t, ti.redTask, "after-removal")
	ti.insert(t, ti.blueT, "blue-later")
	if rows, _, _ := replay(t, mustReconnect(t, ti, blue)); len(rows) != 2 || rows[0].ID == later || rows[1].ID == later {
		t.Fatalf("bob's Blue replay after removal %v", idList(rows))
	}

	ti.do(t, call{method: "POST", path: "/api/auth/logout", cookie: ti.bob}, 204, nil)
	if ev := endEvent(t, blueStream); ev.name != "access-ended" {
		t.Fatalf("logged-out Blue stream: %+v", ev)
	}
	ti.open(t, ti.bob, blue, "", "", 401)
}

// endEvent skips live rows and snapshots to the event that ends a stream.
func endEvent(t *testing.T, events <-chan sseEvent) sseEvent {
	t.Helper()
	for {
		if ev := nextSSE(t, events, true); ev.name != "notification" && ev.name != "unread" {
			return ev
		}
	}
}

// mustReconnect opens Bob's stream in team after 0.
func mustReconnect(t *testing.T, ti *teamInboxEnv, team int64) <-chan sseEvent {
	t.Helper()
	events, _, _ := ti.open(t, ti.bob, team, "&after=0", "", 200)
	return events
}

// A browser's push subscription delivers for one team: enabling it in
// another team moves it there and rotates its binding, a refresh in the
// same team keeps it, another device keeps its own team, payloads carry
// the team and its link, and removal or logout stop delayed deliveries.
func TestTeamsPushBindingPerTeam(t *testing.T) {
	ti := newTeamInboxEnv(t)
	red, blue := ti.def, ti.blueID
	ctx := t.Context()
	device, err := ti.auth.SignIn(ctx, "bob@example.test", memberPassphrase, netip.MustParseAddr("127.0.0.1"), store.SessionBrowser)
	device = mustValue(t, device, err)
	laptop, phone := ti.bob, device.Token.Reveal()
	const endpoint = "https://push.example/bob-laptop"
	sub := `{"endpoint":"` + endpoint + `","keys":{"p256dh":"key","auth":"secret"}}`
	check := func(cookie string, team int64, want bool) {
		t.Helper()
		var b struct{ Bound bool }
		ti.do(t, call{method: "POST", path: "/api/push/subscriptions/check", cookie: cookie, headers: ti.in(team),
			body: `{"endpoint":"` + endpoint + `"}`}, 200, &b)
		if b.Bound != want {
			t.Fatalf("bound in %d = %t, want %t", team, b.Bound, want)
		}
	}
	binding := func() db.PushSubscription {
		t.Helper()
		subs, err := ti.store.ListPushSubscriptions(ctx)
		for _, s := range mustValue(t, subs, err) {
			if s.Endpoint == endpoint {
				return s
			}
		}
		t.Fatal("no laptop subscription")
		return db.PushSubscription{}
	}
	redeem := func(cookie, b string, id int64, status int) notify.Payload {
		t.Helper()
		var p notify.Payload
		var out any
		if status == 200 {
			out = &p
		}
		ti.do(t, call{method: "POST", path: "/api/push/delivery", cookie: cookie,
			body: fmt.Sprintf(`{"binding":%q,"eventId":%d}`, b, id)}, status, out)
		return p
	}

	ti.do(t, call{method: "POST", path: "/api/push/subscriptions", cookie: laptop, headers: ti.in(red), body: sub}, 204, nil)
	first := binding()
	if first.TeamID != red {
		t.Fatalf("laptop bound to team %d, want Red", first.TeamID)
	}
	check(laptop, red, true)
	check(laptop, blue, false)
	p := redeem(laptop, first.Binding, ti.redN, 200)
	if p.TeamID != red || p.URL != fmt.Sprintf("/t/%d/tasks/%d", red, ti.redTask) || p.Title != "red-team-title" || p.Badge != 1 {
		t.Fatalf("Red payload %+v", p)
	}
	redeem(laptop, first.Binding, ti.blueN, 204)
	redeem(laptop, first.Binding, ti.privN, 204)

	// A refresh in the bound team keeps the binding.
	ti.do(t, call{method: "POST", path: "/api/push/subscriptions", cookie: laptop, headers: ti.in(red), body: sub}, 204, nil)
	if binding().Binding != first.Binding {
		t.Fatal("a same-team refresh rotated the binding")
	}
	// Enabling in Blue moves the browser and rotates the binding.
	ti.do(t, call{method: "POST", path: "/api/push/subscriptions", cookie: laptop, headers: ti.in(blue), body: sub}, 204, nil)
	moved := binding()
	if moved.TeamID != blue || moved.Binding == first.Binding {
		t.Fatalf("moved subscription %+v", moved)
	}
	check(laptop, red, false)
	check(laptop, blue, true)
	redeem(laptop, first.Binding, ti.redN, 204)
	redeem(laptop, moved.Binding, ti.redN, 204)
	if p := redeem(laptop, moved.Binding, ti.blueN, 200); p.TeamID != blue || !strings.HasPrefix(p.URL, fmt.Sprintf("/t/%d/", blue)) {
		t.Fatalf("Blue payload %+v", p)
	}
	ti.do(t, call{method: "POST", path: "/api/push/test", cookie: laptop, headers: ti.in(red), body: `{"endpoint":"` + endpoint + `"}`}, 404, nil)
	// Removing it from Red leaves the Blue binding.
	ti.do(t, call{method: "DELETE", path: "/api/push/subscriptions", cookie: laptop, headers: ti.in(red), body: `{"endpoint":"` + endpoint + `"}`}, 204, nil)
	check(laptop, blue, true)

	// The phone, another session of the same account, stays in Red.
	phoneSub := strings.Replace(sub, "bob-laptop", "bob-phone", 1)
	ti.do(t, call{method: "POST", path: "/api/push/subscriptions", cookie: phone, headers: ti.in(red), body: phoneSub}, 204, nil)
	subs, err := ti.store.ListPushSubscriptions(ctx)
	var phoneBinding string
	for _, s := range mustValue(t, subs, err) {
		if s.Endpoint == "https://push.example/bob-phone" {
			phoneBinding = s.Binding
			if s.TeamID != red {
				t.Fatalf("phone bound to %d", s.TeamID)
			}
		}
	}
	redeem(phone, phoneBinding, ti.redN, 200)
	if binding().TeamID != blue {
		t.Fatal("the phone changed the laptop's team")
	}

	// Offline delivery after removal from Red: nothing for the phone, the
	// laptop's Blue deliveries continue.
	ti.do(t, call{method: "DELETE", path: fmt.Sprintf("/api/teams/%d/members/%d", red, ti.bobID), cookie: ti.owner}, 204, nil)
	redeem(phone, phoneBinding, ti.redN, 204)
	redeem(laptop, moved.Binding, ti.blueN, 200)
	// A delayed push after logout redeems nothing.
	ti.do(t, call{method: "POST", path: "/api/auth/logout", cookie: laptop}, 204, nil)
	redeem(laptop, moved.Binding, ti.blueN, 401)
}

// Fan-out: a team-visible event pushes to each recipient's devices bound to
// its team only; Bob's Blue-bound phone gets nothing from Red, and private
// work pushes only to its owner.
func TestTeamsFanoutUsesDeviceTeam(t *testing.T) {
	ti := newTeamInboxEnv(t)
	red, blue := ti.def, ti.blueID
	device, err := ti.auth.SignIn(t.Context(), "bob@example.test", memberPassphrase, netip.MustParseAddr("127.0.0.1"), store.SessionBrowser)
	device = mustValue(t, device, err)
	bind := func(cookie string, team int64, name string) string {
		return ti.bindPushIn(t, cookie, name, ti.in(team))
	}
	bobRed := bind(ti.bob, red, "bob-red")
	bobBlue := bind(device.Token.Reveal(), blue, "bob-blue")
	carol := bind(ti.carol, red, "carol")
	ada := bind(ti.ada, blue, "ada")

	commitNotice(t, ti.push, ti.store, workevent.Notice{Ready: ti.redTask})
	commitNotice(t, ti.push, ti.store, workevent.Notice{Ready: ti.privTask})
	commitNotice(t, ti.push, ti.store, workevent.Notice{Ready: ti.blueT})
	ti.pushes.waitPushes(t, ada, 1)
	ti.pushes.waitPushes(t, bobBlue, 1)
	ti.pushes.waitPushes(t, bobRed, 1)
	ti.pushes.waitPushes(t, carol, 1)
	waitNoPushJobs(t, ti.store)
	for path, want := range map[string]int{bobRed: 1, bobBlue: 1, carol: 1, ada: 1} {
		if got := ti.pushes.count(path); got != want {
			t.Errorf("%s: %d pushes, want %d", path, got, want)
		}
	}
}

// A team-visible entry about a live run keeps its session details and
// session page only for a viewer who may read the session live: Bob (the
// initiator) gets them, Carol (no session rights) gets the task link
// without them, in the list, the stream and a redeemed push.
func TestTeamsNotificationDetailsFollowSessionRights(t *testing.T) {
	ti := newTeamInboxEnv(t)
	var task struct{ ID int64 }
	ti.do(t, call{method: "POST", path: "/api/tasks", cookie: ti.alice,
		body: fmt.Sprintf(`{"connectionId":%d,"workspaceId":%q,"title":"live-run","prompt":"p"}`, dbtest.T3Connection, ti.ws)}, 201, &task)
	run := task.ID
	if got := ti.do(t, call{method: "POST", path: startPath(run), cookie: ti.bob, headers: ti.in(ti.def)}, 200, nil); got["state"] != "running" {
		t.Fatalf("start: %v", got["state"])
	}
	id, err := ti.store.InsertNotification(context.Background(), db.NewNotification{
		Event: db.EventDone, Title: "live-run", URL: fmt.Sprintf("/tasks/%d/session", run), TaskID: &run, TeamScoped: true})
	id = mustValue(t, id, err)
	type row struct {
		ID                int64
		URL               string
		ExternalSessionID *string
		Links             map[string]any
	}
	read := func(cookie string) row {
		t.Helper()
		var list struct{ Notifications []row }
		ti.do(t, call{method: "GET", path: "/api/notifications", cookie: cookie, headers: ti.in(ti.def)}, 200, &list)
		for _, r := range list.Notifications {
			if r.ID == id {
				return r
			}
		}
		t.Fatalf("entry %d missing", id)
		return row{}
	}
	if bob := read(ti.bob); bob.ExternalSessionID == nil || !strings.HasSuffix(bob.URL, "/session") {
		t.Fatalf("initiator lost the session: %+v", bob)
	}
	carol := read(ti.carol)
	if carol.ExternalSessionID != nil || carol.URL != fmt.Sprintf("/tasks/%d", run) || len(carol.Links) != 0 {
		t.Fatalf("carol sees session details: %+v", carol)
	}
	events, _, _ := ti.open(t, ti.carol, ti.def, "&after=0", "", 200)
	rows, _, _ := replay(t, events)
	for _, r := range rows {
		if r.ID == id && r.URL != fmt.Sprintf("/tasks/%d", run) {
			t.Fatalf("carol's stream row %+v", r)
		}
	}
	ti.bindPushIn(t, ti.carol, "carol", ti.in(ti.def))
	subs, err := ti.store.ListPushSubscriptions(t.Context())
	var binding string
	for _, s := range mustValue(t, subs, err) {
		if s.Endpoint == "https://push.example/carol" {
			binding = s.Binding
		}
	}
	var p notify.Payload
	ti.do(t, call{method: "POST", path: "/api/push/delivery", cookie: ti.carol, body: fmt.Sprintf(`{"binding":%q,"eventId":%d}`, binding, id)}, 200, &p)
	if strings.HasSuffix(p.URL, "/session") {
		t.Fatalf("carol's push opens the session page: %+v", p)
	}
}
