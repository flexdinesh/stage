package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/machine"
	"github.com/flexdinesh/stage/server/internal/notify"
	"github.com/flexdinesh/stage/server/internal/rollout"
	"github.com/flexdinesh/stage/server/internal/t3"
)

// Teams v1 end to end (#910): the ADR 0033 "Two-team acceptance matrix" on
// one integrated fixture, over authenticated HTTP through the router.
//
// Teams: Red (the default team; the claimed owner is its admin and the
// instance admin) and Blue (created by Ivan). People:
//   - Alice: Red member; owns machine M (the local T3 machine) and private
//     Red tree P.
//   - Bob: Red member and Blue's first admin, one login.
//   - Charlie: Red member only (won a race of two redemptions of his
//     invitation).
//   - Nora: invited to Red, then removed: an account in no team.
//   - Ivan: invited to Red, promoted to instance admin, then removed from
//     Red: an instance admin in no team.
//
// Each phase is a subtest named after its matrix cell; a failed phase
// stops the rest. Every response an actor receives is scanned for the
// private markers it is not entitled to (scan).

// Marker classes: who may see a marker (entitled).
const (
	classRed     = "red team work"     // Red members in Red
	classBlue    = "blue team work"    // Bob in Blue
	classPrivate = "alice private"     // Alice (and her agents) in Red
	classLive    = "bob live session"  // Bob (and his agents) in Red, as initiator
	classPath    = "private workspace" // Red members in Red, never in a refusal
)

type isoMarker struct{ class, text string }

// who is one actor in one team context: a person's cookie or an agent's
// bearer, the selector sent (0: none) and the account whose entitlements
// apply.
type who struct {
	name           string
	cookie, bearer string
	team           int64
	account        string
}

func (w who) in(team int64) who {
	w.team = team
	return w
}

// dispatchHook is the counting T3 adapter with a hook run once just before
// the launch's first checkpoint save: after the start was claimed
// (enqueued), before anything is dispatched to the harness.
type dispatchHook struct {
	*t3.Adapter
	before atomic.Pointer[func()]
}

func (h *dispatchHook) Launch(ctx context.Context, in execution.Intent, cp execution.Checkpoint, save execution.SaveCheckpoint) (execution.Observation, error) {
	if f := h.before.Swap(nil); f != nil {
		inner, ran := save, false
		save = func(ctx context.Context, c execution.Checkpoint) error {
			if !ran {
				ran = true
				(*f)()
			}
			return inner(ctx, c)
		}
	}
	return h.Adapter.Launch(ctx, in, cp, save)
}

type isoEnv struct {
	*teamsEnv
	red, blue                          int64
	owner, alice, bob, charlie         who
	nora, ivan                         who
	aliceID, bobID                     int64
	noraID, ivanID                     int64
	bobInRed                           bool
	calls                              *liveT3
	local                              *machine.Local
	pushes                             *pushRecorder
	srv                                *httptest.Server
	ws, sibWS                          string
	sibling                            int64
	redProject, blueProject            int64
	redTask, blueTask                  int64
	p1, p2, tree, entry, image         int64
	aliceAgent, bobAgent, charlieAgent who
	bobBlueAgent                       who
	markers                            []isoMarker
	launched                           int // authorized launches so far
	adapters                           map[int64]*dispatchHook
	redN, privN, blueN                 int64
	bobRun, resID                      int64
	liveThread                         string
}

func newIsoEnv(t *testing.T) *isoEnv {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	hub := notify.NewHub(ctx)
	te := newTeamsEnv(t, rollout.EnableTeams(), withPublicURL, func(d *api.Deps) { d.Inbox = hub })
	// serve.run wires releases, the notifier and the inbox hub this way on
	// Teams servers.
	te.runner.Teams = true
	te.push.Inbox = hub
	if _, err := te.store.ReconcileTeams(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	iso := &isoEnv{teamsEnv: te, red: te.def, bobInRed: true, pushes: &pushRecorder{byPath: map[string]int{}}, adapters: map[int64]*dispatchHook{}}
	iso.owner = who{name: "owner (instance admin, Red admin)", cookie: te.owner.Token.Reveal(), account: "owner"}
	te.push.SharedAccess = true
	te.push.Teams = rollout.EnableTeams()
	te.push.HTTPClient = iso.pushes
	go te.push.Run(ctx)
	iso.srv = httptest.NewServer(te.h)
	t.Cleanup(iso.srv.Close)
	return iso
}

func (iso *isoEnv) mark(class string, texts ...string) {
	for _, s := range texts {
		iso.markers = append(iso.markers, isoMarker{class, s})
	}
}

// effective is the team a request of w acts in: its selector, else the
// sole team of an account never removed from one.
func (iso *isoEnv) effective(w who) int64 {
	if w.team != 0 {
		return w.team
	}
	switch w.account {
	case "alice", "charlie", "owner":
		return iso.red
	}
	return 0
}

func (iso *isoEnv) entitled(w who, class string, status int) bool {
	team := iso.effective(w)
	member := team == iso.red && (slices.Contains([]string{"alice", "charlie", "owner"}, w.account) || (w.account == "bob" && iso.bobInRed))
	switch class {
	case classRed:
		return member
	case classPath:
		return member && status < 400
	case classPrivate:
		return team == iso.red && w.account == "alice"
	case classLive:
		return team == iso.red && w.account == "bob" && iso.bobInRed
	case classBlue:
		return team == iso.blue && w.account == "bob"
	}
	return false
}

// scan fails when text (a response w received on route) names a marker w
// is not entitled to. The failure names the marker, never the payload.
func (iso *isoEnv) scan(t *testing.T, w who, route string, status int, text string) {
	t.Helper()
	for _, m := range iso.markers {
		if !iso.entitled(w, m.class, status) && strings.Contains(text, m.text) {
			t.Fatalf("%s as %s (team %d): %d response discloses %s marker %q", route, w.name, w.team, status, m.class, m.text)
		}
	}
}

// send serves one request; it is safe from several goroutines.
func (iso *isoEnv) send(c call) (int, []byte, http.Header) {
	req := httptest.NewRequest(c.method, notificationOrigin+c.path, strings.NewReader(c.body))
	req.RemoteAddr = "127.0.0.1:32101"
	if c.method != http.MethodGet {
		req.Header.Set("Origin", notificationOrigin)
		req.Header.Set("Content-Type", "application/json")
	}
	if c.cookie != "" {
		req.AddCookie(&http.Cookie{Name: "stage_session", Value: c.cookie})
	}
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	for _, h := range c.headers {
		req.Header.Add(h[0], h[1])
	}
	w := httptest.NewRecorder()
	iso.h.ServeHTTP(w, req)
	return w.Code, w.Body.Bytes(), w.Header()
}

func (w who) call(c call) call {
	c.cookie, c.bearer = w.cookie, w.bearer
	if w.team != 0 {
		c.headers = append(slices.Clone(c.headers), team(w.team))
	}
	return c
}

// req sends c as w, scans the answer (body and headers) and checks its
// status. A failure names the route, actor and error code only.
func (iso *isoEnv) req(t *testing.T, w who, c call, want int) map[string]any {
	t.Helper()
	code, body, hdr := iso.send(w.call(c))
	route := c.method + " " + c.path
	iso.scan(t, w, route, code, string(body)+fmt.Sprint(hdr))
	var out map[string]any
	_ = json.Unmarshal(body, &out)
	if code != want {
		// The scan above passed, so the error text names no private marker.
		t.Fatalf("%s as %s (team %d): status %d (code %v: %v), want %d", route, w.name, w.team, code, out["code"], out["error"], want)
	}
	return out
}

// into is req decoding the body into out.
func (iso *isoEnv) into(t *testing.T, w who, c call, want int, out any) {
	t.Helper()
	code, body, hdr := iso.send(w.call(c))
	route := c.method + " " + c.path
	iso.scan(t, w, route, code, string(body)+fmt.Sprint(hdr))
	if code != want {
		var e errOut
		_ = json.Unmarshal(body, &e)
		t.Fatalf("%s as %s (team %d): status %d (code %q: %s), want %d", route, w.name, w.team, code, e.Code, e.Error, want)
	}
	if err := json.Unmarshal(body, out); err != nil {
		t.Fatalf("%s as %s: decode: %v", route, w.name, err)
	}
}

// absent asserts c as w is a 404 carrying nothing but an error message
// and code: no metadata of the hidden resource.
func (iso *isoEnv) absent(t *testing.T, w who, c call) {
	t.Helper()
	body := iso.req(t, w, c, 404)
	for k := range body {
		if k != "error" && k != "code" {
			t.Fatalf("%s %s as %s: 404 carries %q", c.method, c.path, w.name, k)
		}
	}
}

// status sends c as w, scans the answer and returns its status.
func (iso *isoEnv) status(t *testing.T, w who, c call) int {
	t.Helper()
	code, body, hdr := iso.send(w.call(c))
	iso.scan(t, w, c.method+" "+c.path, code, string(body)+fmt.Sprint(hdr))
	return code
}

// refused asserts c as w is status with code.
func (iso *isoEnv) refused(t *testing.T, w who, c call, status int, code string) {
	t.Helper()
	if got := iso.req(t, w, c, status)["code"]; got != code {
		t.Fatalf("%s %s as %s (team %d): code %v, want %s", c.method, c.path, w.name, w.team, got, code)
	}
}

func step(t *testing.T, name string, fn func(t *testing.T)) {
	t.Helper()
	if !t.Run(name, fn) {
		t.FailNow()
	}
}

func sessionCookie(h http.Header) string {
	for _, c := range (&http.Response{Header: h}).Cookies() {
		if c.Name == "stage_session" {
			return c.Value
		}
	}
	return ""
}

// invite issues an invitation to team as inviter and returns its token.
func (iso *isoEnv) invite(t *testing.T, inviter who, path, email, role string) string {
	t.Helper()
	body := fmt.Sprintf(`{"email":%q}`, email)
	if role != "" {
		body = fmt.Sprintf(`{"email":%q,"role":%q}`, email, role)
	}
	var issued struct{ URL string }
	iso.into(t, inviter, call{method: "POST", path: path, body: body}, 201, &issued)
	return notificationToken(t, issued.URL)
}

// redeem is the new-account invitation form: status, session cookie, code.
func (iso *isoEnv) redeem(token, name string) (int, string, string) {
	code, body, hdr := iso.send(call{method: "POST", path: "/api/auth/invite",
		body: fmt.Sprintf(`{"token":%q,"name":%q,"password":%q}`, token, name, memberPassphrase)})
	var e errOut
	_ = json.Unmarshal(body, &e)
	return code, sessionCookie(hdr), e.Code
}

// person is a new account invited to Red by the owner over HTTP.
func (iso *isoEnv) person(t *testing.T, name, email string) (who, int64) {
	t.Helper()
	token := iso.invite(t, iso.owner, fmt.Sprintf("/api/teams/%d/invitations", iso.red), email, "member")
	code, cookie, e := iso.redeem(token, name)
	if code != 200 || cookie == "" {
		t.Fatalf("%s redeems a Red invitation: %d %s", name, code, e)
	}
	w := who{name: name, cookie: cookie, account: strings.ToLower(name)}
	var me struct{ ID int64 }
	iso.into(t, w, call{method: "GET", path: "/api/me"}, 200, &me)
	return w, me.ID
}

func (iso *isoEnv) agent(t *testing.T, w who, team int64, name string) who {
	t.Helper()
	return who{name: name, bearer: iso.agentCredential(t, w.cookie, team), team: team, account: w.account}
}

func agentCaller(caller string) [][2]string {
	return [][2]string{{agentctx.CallerHeader, "1:" + caller}}
}

func idOf(t *testing.T, body map[string]any) int64 {
	t.Helper()
	id, ok := body["id"].(float64)
	if !ok {
		t.Fatalf("response has no id (keys %s)", sortedKeys(body))
	}
	return int64(id)
}

// createTask creates a task as w with the JSON fields in fields.
func (iso *isoEnv) createTask(t *testing.T, w who, fields string) int64 {
	t.Helper()
	return idOf(t, iso.req(t, w, call{method: "POST", path: "/api/tasks", body: "{" + fields + "}"}, 201))
}

// onM is the JSON fields of a Red task pinned to connection/workspace.
func onM(connection int64, workspace, title, prompt string) string {
	return fmt.Sprintf(`"connectionId":%d,"workspaceId":%q,"title":%q,"prompt":%q`, connection, workspace, title, prompt)
}

// ids lists the IDs under key of GET path as w.
func (iso *isoEnv) ids(t *testing.T, w who, path, key string) []int64 {
	t.Helper()
	body := iso.req(t, w, call{method: "GET", path: path}, 200)
	rows, _ := body[key].([]any)
	out := []int64{}
	for _, r := range rows {
		if m, ok := r.(map[string]any); ok {
			if id, ok := m["id"].(float64); ok {
				out = append(out, int64(id))
			}
		}
	}
	return out
}

func (iso *isoEnv) eligibility(t *testing.T, w who, id int64) (bool, string) {
	t.Helper()
	got, _ := iso.req(t, w, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", id)}, 200)["startEligibility"].(map[string]any)
	allowed, _ := got["allowed"].(bool)
	reason, _ := got["reason"].(string)
	return allowed, reason
}

func (iso *isoEnv) launches() int { return len(iso.t3.launchRequestIDs()) }

// wantLaunches asserts the adapter launched exactly the authorized starts.
func (iso *isoEnv) wantLaunches(t *testing.T, cell string) {
	t.Helper()
	if n := iso.launches(); n != iso.launched {
		t.Fatalf("%s: adapter launched %d sessions, want exactly the %d authorized", cell, n, iso.launched)
	}
}

// start starts task id as w and expects it running, one more launch.
func (iso *isoEnv) start(t *testing.T, w who, id int64) map[string]any {
	t.Helper()
	got := iso.req(t, w, call{method: "POST", path: startPath(id)}, 200)
	if got["state"] != "running" {
		t.Fatalf("%s starts %d: state %v", w.name, id, got["state"])
	}
	iso.launched++
	iso.wantLaunches(t, w.name+" start")
	return got
}

// install puts conn on M behind the counting, hookable T3 adapter.
func (iso *isoEnv) install(conn int64) {
	h := &dispatchHook{Adapter: t3.NewConnectionAdapter(iso.calls, conn)}
	iso.adapters[conn] = h
	iso.local.Install(conn, conn, h)
}

// workspace refreshes conn's inventory with one fake T3 project at root.
func (iso *isoEnv) workspace(t *testing.T, conn int64, title, root string) string {
	t.Helper()
	ext := iso.fake.AddProject(title, root)
	if _, err := iso.store.RefreshWorkspaces(t.Context(), conn, []execution.WorkspaceInfo{{ID: ext.ID, Title: title, WorkspaceRoot: root}}); err != nil {
		t.Fatal(err)
	}
	return db.WorkspaceID(conn, ext.ID, root)
}

// inbox is a view of the fixture as the notification helpers' env, so
// they serve this fixture's router, stream server and push recorder.
func (iso *isoEnv) inbox() *teamInboxEnv {
	return &teamInboxEnv{liveNotifyEnv: &liveNotifyEnv{startEnv: &startEnv{sharingEnv: &sharingEnv{teamsEnv: iso.teamsEnv}}, pushes: iso.pushes, srv: iso.srv}}
}

// streamRows opens w's stream in team after 0 and returns its replay,
// scanned.
func (iso *isoEnv) streamRows(t *testing.T, w who, team int64) ([]int64, int) {
	t.Helper()
	events, _, _ := iso.inbox().open(t, w.cookie, team, "&after=0", "", 200)
	rows, _, unread := replay(t, events)
	iso.scan(t, w.in(team), "GET /api/notifications/stream (replay)", 200, liveText(t, rows))
	return idList(rows), unread.Badge
}

func (iso *isoEnv) badge(t *testing.T, w who) int {
	t.Helper()
	b, _ := iso.req(t, w, call{method: "GET", path: "/api/badge"}, 200)["unread"].(float64)
	return int(b)
}

// TestTeamsIsolation runs the matrix: bootstrap and invitations, roles,
// selection, team and private work, evidence, inboxes, discovery, agent
// pickup, starts, revocation, live sessions, run stop, results,
// automation and removal.
func TestTeamsIsolation(t *testing.T) {
	iso := newIsoEnv(t)
	ctx := t.Context()
	teamPath := func(id int64) string { return fmt.Sprintf("/api/teams/%d", id) }
	outsiders := func() []who { return []who{iso.nora, iso.ivan} }

	step(t, "bootstrap/claimed-owner-is-instance-and-red-admin", func(t *testing.T) {
		if got := iso.req(t, iso.owner, call{method: "GET", path: "/api/me"}, 200); got["instanceAdmin"] != true {
			t.Fatalf("owner instanceAdmin = %v", got["instanceAdmin"])
		}
		var mine []struct {
			ID   int64
			Role string
		}
		iso.into(t, iso.owner, call{method: "GET", path: "/api/teams"}, 200, &mine)
		if len(mine) != 1 || mine[0].ID != iso.red || mine[0].Role != "admin" {
			t.Fatalf("owner teams = %+v", mine)
		}
	})

	step(t, "bootstrap/red-member-invitations", func(t *testing.T) {
		iso.alice, iso.aliceID = iso.person(t, "Alice", "alice@example.test")
		iso.bob, iso.bobID = iso.person(t, "Bob", "bob@example.test")
		var inspected map[string]any
		token := iso.invite(t, iso.owner, teamPath(iso.red)+"/invitations", "late@example.test", "member")
		iso.into(t, who{name: "anonymous"}, call{method: "POST", path: "/api/auth/invite/inspect", body: fmt.Sprintf(`{"token":%q}`, token)}, 200, &inspected)
		if inspected["role"] != "member" || inspected["email"] != "late@example.test" {
			t.Fatalf("inspect = %v", inspected)
		}
		iso.req(t, iso.owner, call{method: "DELETE", path: fmt.Sprintf("%s/invitations/%v", teamPath(iso.red), invitationID(t, iso, token))}, 204)
		if code, _, _ := iso.redeem(token, "Late"); code < 400 {
			t.Fatalf("revoked invitation redeemed: %d", code)
		}
	})

	step(t, "bootstrap/concurrent-redemptions-one-wins", func(t *testing.T) {
		token := iso.invite(t, iso.owner, teamPath(iso.red)+"/invitations", "charlie@example.test", "member")
		type result struct {
			status       int
			cookie, code string
		}
		results := make(chan result, 2)
		var ready sync.WaitGroup
		ready.Add(1)
		for range 2 {
			go func() {
				ready.Wait()
				status, cookie, code := iso.redeem(token, "Charlie")
				results <- result{status, cookie, code}
			}()
		}
		ready.Done()
		var won []result
		var lost []result
		for range 2 {
			r := <-results
			if r.status == 200 {
				won = append(won, r)
			} else {
				lost = append(lost, r)
			}
		}
		if len(won) != 1 || won[0].cookie == "" || len(lost) != 1 || lost[0].status < 400 || lost[0].status >= 500 {
			t.Fatalf("two redemptions of one invitation: %d won, losers %+v", len(won), lost)
		}
		if status, _, code := iso.redeem(token, "Charlie"); status < 400 || status >= 500 {
			t.Fatalf("replayed invitation: %d %s", status, code)
		}
		iso.charlie = who{name: "Charlie", cookie: won[0].cookie, account: "charlie"}
		var mine []struct{ ID int64 }
		iso.into(t, iso.charlie, call{method: "GET", path: "/api/teams"}, 200, &mine)
		if len(mine) != 1 || mine[0].ID != iso.red {
			t.Fatalf("Charlie's teams = %+v", mine)
		}
	})

	step(t, "bootstrap/nora-no-team-ivan-instance-admin-no-team", func(t *testing.T) {
		iso.nora, iso.noraID = iso.person(t, "Nora", "nora@example.test")
		iso.req(t, iso.owner, call{method: "DELETE", path: fmt.Sprintf("%s/members/%d", teamPath(iso.red), iso.noraID)}, 204)
		iso.ivan, iso.ivanID = iso.person(t, "Ivan", "ivan@example.test")
		iso.req(t, iso.owner, call{method: "PATCH", path: fmt.Sprintf("/api/admin/accounts/%d/role", iso.ivanID), body: `{"role":"admin"}`}, 204)
		iso.req(t, iso.owner, call{method: "DELETE", path: fmt.Sprintf("%s/members/%d", teamPath(iso.red), iso.ivanID)}, 204)
		iso.nora.name, iso.ivan.name = "Nora (no team)", "Ivan (instance admin, no team)"
		for _, w := range outsiders() {
			var mine []any
			iso.into(t, w, call{method: "GET", path: "/api/teams"}, 200, &mine)
			if len(mine) != 0 {
				t.Fatalf("%s teams = %v", w.name, mine)
			}
		}
		if got := iso.req(t, iso.ivan, call{method: "GET", path: "/api/me"}, 200); got["instanceAdmin"] != true {
			t.Fatalf("Ivan instanceAdmin = %v", got["instanceAdmin"])
		}
		if got := iso.req(t, iso.nora, call{method: "GET", path: "/api/me"}, 200); got["instanceAdmin"] != false {
			t.Fatalf("Nora instanceAdmin = %v", got["instanceAdmin"])
		}
	})

	step(t, "matrix/create-team-invite-first-admin", func(t *testing.T) {
		var blue struct{ ID int64 }
		iso.into(t, iso.ivan, call{method: "POST", path: "/api/admin/teams", body: `{"name":"Blue"}`}, 201, &blue)
		iso.blue = blue.ID
		for _, w := range []who{iso.alice, iso.bob, iso.charlie, iso.nora} {
			iso.refused(t, w, call{method: "POST", path: "/api/admin/teams", body: `{"name":"Mine"}`}, 403, "principal_forbidden")
			iso.refused(t, w, call{method: "POST", path: fmt.Sprintf("/api/admin/teams/%d/first-admin-invitations", iso.blue),
				body: `{"email":"x@example.test"}`}, 403, "principal_forbidden")
		}
		token := iso.invite(t, iso.ivan, fmt.Sprintf("/api/admin/teams/%d/first-admin-invitations", iso.blue), "bob@example.test", "")
		// An existing account accepts explicitly, signed in as itself.
		if status, _, code := iso.redeem(token, "Bob"); status != 409 || code != "invite_sign_in" {
			t.Fatalf("Bob's first-admin invitation through the new-account form: %d %s", status, code)
		}
		accept := call{method: "POST", path: "/api/auth/invite/accept", body: fmt.Sprintf(`{"token":%q}`, token)}
		iso.refused(t, iso.alice, accept, 403, "grant_unavailable")
		if got := iso.req(t, iso.bob, accept, 200); got["id"] != float64(iso.blue) || got["role"] != "admin" {
			t.Fatalf("Bob accepts Blue = %v", got)
		}
		if status := iso.status(t, iso.bob, accept); status < 400 {
			t.Fatalf("replayed acceptance: %d", status)
		}
		iso.refused(t, iso.ivan, call{method: "POST", path: fmt.Sprintf("/api/admin/teams/%d/first-admin-invitations", iso.blue),
			body: `{"email":"y@example.test"}`}, 409, "account_conflict")
		// Instance authority gives no team access.
		iso.refused(t, iso.ivan, call{method: "GET", path: teamPath(iso.blue)}, 403, "team_forbidden")
		var mine []struct {
			ID   int64
			Role string
		}
		iso.into(t, iso.bob, call{method: "GET", path: "/api/teams"}, 200, &mine)
		roles := map[int64]string{}
		for _, m := range mine {
			roles[m.ID] = m.Role
		}
		if len(mine) != 2 || roles[iso.red] != "member" || roles[iso.blue] != "admin" {
			t.Fatalf("Bob's teams = %+v", mine)
		}
	})

	step(t, "matrix/manage-red-memberships-if-red-admin", func(t *testing.T) {
		members := teamPath(iso.red) + "/members"
		bobRole := func() map[int64]string {
			var mine []struct {
				ID   int64
				Role string
			}
			iso.into(t, iso.bob, call{method: "GET", path: "/api/teams"}, 200, &mine)
			out := map[int64]string{}
			for _, m := range mine {
				out[m.ID] = m.Role
			}
			return out
		}
		iso.req(t, iso.owner, call{method: "PATCH", path: fmt.Sprintf("%s/%d", members, iso.bobID), body: `{"role":"admin"}`}, 200)
		if r := bobRole(); r[iso.red] != "admin" || r[iso.blue] != "admin" {
			t.Fatalf("after Red promotion Bob's roles = %v", r)
		}
		var list []map[string]any
		iso.into(t, iso.bob, call{method: "GET", path: members}, 200, &list)
		if len(list) != 4 {
			t.Fatalf("Red admin Bob lists %d Red members, want 4", len(list))
		}
		iso.req(t, iso.owner, call{method: "PATCH", path: fmt.Sprintf("%s/%d", members, iso.bobID), body: `{"role":"member"}`}, 200)
		if r := bobRole(); r[iso.red] != "member" || r[iso.blue] != "admin" {
			t.Fatalf("after Red demotion Bob's roles = %v (Blue must not change)", r)
		}
		for _, w := range []who{iso.alice, iso.bob, iso.charlie, iso.nora, iso.ivan} {
			iso.refused(t, w, call{method: "GET", path: members}, 403, "team_forbidden")
			iso.refused(t, w, call{method: "POST", path: teamPath(iso.red) + "/invitations", body: `{"email":"z@example.test","role":"member"}`}, 403, "team_forbidden")
		}
		iso.into(t, iso.bob, call{method: "GET", path: teamPath(iso.blue) + "/members"}, 200, &list)
		if len(list) != 1 {
			t.Fatalf("Blue members = %d", len(list))
		}
	})

	step(t, "matrix/remove-red-last-admin-refused", func(t *testing.T) {
		ownerID := iso.teamsEnv.owner.Account.ID
		self := fmt.Sprintf("%s/members/%d", teamPath(iso.red), ownerID)
		iso.refused(t, iso.owner, call{method: "PATCH", path: self, body: `{"role":"member"}`}, 409, "last_team_admin")
		iso.refused(t, iso.owner, call{method: "DELETE", path: self}, 409, "last_team_admin")
		for _, w := range []who{iso.alice, iso.bob, iso.charlie, iso.nora, iso.ivan} {
			iso.refused(t, w, call{method: "DELETE", path: self}, 403, "team_forbidden")
		}
		blueSelf := fmt.Sprintf("%s/members/%d", teamPath(iso.blue), iso.bobID)
		iso.refused(t, iso.bob, call{method: "PATCH", path: blueSelf, body: `{"role":"member"}`}, 409, "last_team_admin")
		iso.refused(t, iso.bob, call{method: "DELETE", path: blueSelf}, 409, "last_team_admin")
		// A global disable never removes a team's last admin either.
		iso.refused(t, iso.ivan, call{method: "POST", path: fmt.Sprintf("/api/admin/accounts/%d/disable", iso.bobID)}, 409, "last_team_admin")
	})

	step(t, "fixture/machine-M-owned-by-alice", func(t *testing.T) {
		// Test-only construction, as startEnv: the local T3 machine is
		// Alice's Red registration, private (its migrated team grant
		// removed), with a sibling connection, all launching through the
		// counting fake.
		if err := iso.store.WriteResources(ctx, func(tx db.ResourceTx) error {
			return tx.Scopes().SetRegistration(ctx, db.LocalMachine, iso.red, iso.aliceID)
		}); err != nil {
			t.Fatal(err)
		}
		grants := fmt.Sprintf("/api/machines/%d/grants", db.LocalMachine)
		var list struct{ Grants []struct{ ID int64 } }
		iso.into(t, iso.alice, call{method: "GET", path: grants}, 200, &list)
		for _, g := range list.Grants {
			iso.req(t, iso.alice, call{method: "DELETE", path: fmt.Sprintf("%s/%d", grants, g.ID)}, 200)
		}
		m, ok := iso.engine.Connections.Machines().Get(db.LocalMachine)
		local, isLocal := m.(*machine.Local)
		if !ok || !isLocal {
			t.Fatal("no local machine")
		}
		iso.local = local
		iso.calls = &liveT3{flakyT3: iso.t3, calls: map[string]int{}}
		iso.install(dbtest.T3Connection)
		sw, err := iso.store.SwitchInstance(ctx, db.LocalMachine, harness.Descriptor{Kind: "opencode", Name: "OpenCode"}, "opencode-local", "Sibling OpenCode", 0)
		iso.sibling = mustValue(t, sw, err).New
		iso.install(iso.sibling)
		iso.ws = iso.workspace(t, dbtest.T3Connection, "M repo", "/private/alice/m-repo")
		iso.sibWS = iso.workspace(t, iso.sibling, "M sibling", "/private/alice/m-sibling")
		iso.mark(classPath, "/private/alice/")
	})

	step(t, "matrix/see-and-edit-red-team-work", func(t *testing.T) {
		iso.mark(classRed, "RED-TEAM-TITLE-910", "RED-TEAM-PROMPT-910")
		iso.mark(classBlue, "BLUE-TEAM-TITLE-910", "BLUE-TEAM-PROMPT-910")
		iso.redProject = idOf(t, iso.req(t, iso.alice, call{method: "POST", path: "/api/projects", body: `{"title":"Red work"}`}, 201))
		iso.blueProject = idOf(t, iso.req(t, iso.bob.in(iso.blue), call{method: "POST", path: "/api/projects", body: `{"title":"Blue work"}`}, 201))
		iso.redTask = iso.createTask(t, iso.charlie, onM(dbtest.T3Connection, iso.ws, "RED-TEAM-TITLE-910", "RED-TEAM-PROMPT-910"))
		iso.blueTask = iso.createTask(t, iso.bob.in(iso.blue), fmt.Sprintf(`"projectId":%d,"title":"BLUE-TEAM-TITLE-910","prompt":"BLUE-TEAM-PROMPT-910"`, iso.blueProject))
		red := fmt.Sprintf("/api/tasks/%d", iso.redTask)
		for _, w := range []who{iso.alice, iso.bob.in(iso.red), iso.charlie, iso.owner} {
			if got := iso.req(t, w, call{method: "GET", path: red}, 200); got["visibility"] != "team" {
				t.Fatalf("%s reads Red work: visibility %v", w.name, got["visibility"])
			}
		}
		iso.req(t, iso.bob.in(iso.red), call{method: "PATCH", path: red, body: `{"title":"RED-TEAM-TITLE-910 edited by Bob"}`}, 200)
		if got := iso.req(t, iso.alice, call{method: "GET", path: red}, 200); got["title"] != "RED-TEAM-TITLE-910 edited by Bob" {
			t.Fatalf("Alice reads Bob's edit: %v", got["title"])
		}
		iso.req(t, iso.charlie, call{method: "PATCH", path: red, body: `{"title":"RED-TEAM-TITLE-910"}`}, 200)
		for _, w := range outsiders() {
			iso.refused(t, w.in(iso.red), call{method: "GET", path: red}, 403, "team_forbidden")
			iso.refused(t, w.in(iso.red), call{method: "PATCH", path: red, body: `{"title":"x"}`}, 403, "team_forbidden")
			iso.refused(t, w.in(iso.red), call{method: "GET", path: "/api/tasks"}, 403, "team_forbidden")
		}
		// Bob's Blue context never reaches Red work and vice versa.
		iso.req(t, iso.bob.in(iso.blue), call{method: "GET", path: red}, 404)
		iso.req(t, iso.bob.in(iso.blue), call{method: "PATCH", path: red, body: `{"title":"x"}`}, 404)
		iso.req(t, iso.bob.in(iso.red), call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", iso.blueTask)}, 404)
		iso.req(t, iso.bob.in(iso.red), call{method: "PATCH", path: fmt.Sprintf("/api/tasks/%d", iso.blueTask), body: `{"title":"x"}`}, 404)
		for _, w := range []who{iso.alice, iso.bob.in(iso.red), iso.charlie, iso.owner} {
			if got := iso.ids(t, w, "/api/tasks?finished=all", "tasks"); !slices.Equal(got, []int64{iso.redTask}) {
				t.Fatalf("%s lists Red tasks %v, want [%d]", w.name, got, iso.redTask)
			}
		}
	})

	step(t, "matrix/see-blue-team-work", func(t *testing.T) {
		blue := fmt.Sprintf("/api/tasks/%d", iso.blueTask)
		iso.req(t, iso.bob.in(iso.blue), call{method: "GET", path: blue}, 200)
		if got := iso.ids(t, iso.bob.in(iso.blue), "/api/tasks?finished=all", "tasks"); !slices.Equal(got, []int64{iso.blueTask}) {
			t.Fatalf("Bob lists Blue tasks %v", got)
		}
		for _, w := range []who{iso.alice, iso.charlie, iso.owner, iso.nora, iso.ivan} {
			iso.refused(t, w.in(iso.blue), call{method: "GET", path: blue}, 403, "team_forbidden")
			iso.refused(t, w.in(iso.blue), call{method: "GET", path: "/api/tasks"}, 403, "team_forbidden")
		}
		// Red members' own team answers Blue IDs as absent.
		for _, w := range []who{iso.alice, iso.charlie, iso.owner} {
			iso.req(t, w, call{method: "GET", path: blue}, 404)
		}
	})

	step(t, "matrix/no-selector-on-scoped-route", func(t *testing.T) {
		for _, w := range []who{iso.alice, iso.charlie, iso.owner} {
			if got := iso.ids(t, w, "/api/tasks?finished=all", "tasks"); !slices.Equal(got, []int64{iso.redTask}) {
				t.Fatalf("%s without a selector lists %v, want Red's [%d]", w.name, got, iso.redTask)
			}
		}
		iso.refused(t, iso.bob, call{method: "GET", path: "/api/tasks"}, 400, "team_required")
		iso.refused(t, iso.bob, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", iso.redTask)}, 400, "team_required")
		for _, w := range outsiders() {
			iso.refused(t, w, call{method: "GET", path: "/api/tasks"}, 403, "team_forbidden")
			iso.refused(t, w, call{method: "GET", path: "/api/projects"}, 403, "team_forbidden")
		}
	})

	step(t, "selection/concurrent-team-contexts-one-login", func(t *testing.T) {
		type outcome struct {
			team int64
			code int
			ids  []int64
			body string
		}
		const n = 16
		out := make(chan outcome, n)
		var ready sync.WaitGroup
		ready.Add(1)
		for i := range n {
			tm := iso.red
			if i%2 == 1 {
				tm = iso.blue
			}
			go func() {
				ready.Wait()
				code, body, _ := iso.send(iso.bob.in(tm).call(call{method: "GET", path: "/api/tasks?finished=all"}))
				var list struct{ Tasks []struct{ ID int64 } }
				_ = json.Unmarshal(body, &list)
				var ids []int64
				for _, r := range list.Tasks {
					ids = append(ids, r.ID)
				}
				out <- outcome{tm, code, ids, string(body)}
			}()
		}
		ready.Done()
		for range n {
			o := <-out
			iso.scan(t, iso.bob.in(o.team), "concurrent GET /api/tasks", o.code, o.body)
			want := []int64{iso.redTask}
			if o.team == iso.blue {
				want = []int64{iso.blueTask}
			}
			if o.code != 200 || !slices.Equal(o.ids, want) {
				t.Fatalf("Bob's concurrent request in team %d: %d %v, want %v", o.team, o.code, o.ids, want)
			}
		}
	})

	step(t, "matrix/see-or-claim-private-tree-P", func(t *testing.T) {
		iso.mark(classPrivate, "P-TITLE-910", "P-PROMPT-910", "P-TREE-910", "P-NOTE-910", "P-TREE-NOTE-910", "alice-sentinel")
		iso.image = iso.upload(t, iso.alice.cookie)
		iso.p1 = iso.createTask(t, iso.alice, fmt.Sprintf(`"projectId":%d,"title":"P-TITLE-910 one","prompt":"P-PROMPT-910","visibility":"private","runBy":"agent","attachmentIds":[%d]`, iso.redProject, iso.image))
		iso.tree = idOf(t, iso.req(t, iso.alice, call{method: "POST", path: "/api/trees",
			body: fmt.Sprintf(`{"title":"P-TREE-910","visibility":"private","runBy":"agent","tasks":[{"taskId":%d}]}`, iso.p1)}, 201))
		iso.p2 = iso.createTask(t, iso.alice, fmt.Sprintf(`"projectId":%d,"title":"P-TITLE-910 two","prompt":"P-PROMPT-910","needs":[%d]`, iso.redProject, iso.p1))
		if got := iso.req(t, iso.alice, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", iso.p2)}, 200); got["visibility"] != "private" || got["treeId"] != float64(iso.tree) {
			t.Fatalf("P member inherits: %v tree %v", got["visibility"], got["treeId"])
		}
		iso.entry = idOf(t, iso.req(t, iso.alice, call{method: "POST", path: fmt.Sprintf("/api/tasks/%d/journal", iso.p1), body: `{"text":"P-NOTE-910","requestId":"p-note"}`}, 201))
		iso.req(t, iso.alice, call{method: "POST", path: fmt.Sprintf("/api/trees/%d/journal", iso.tree), body: `{"text":"P-TREE-NOTE-910","requestId":"p-tree-note"}`}, 201)

		reads := []call{
			{method: "GET", path: fmt.Sprintf("/api/tasks/%d", iso.p1)},
			{method: "GET", path: fmt.Sprintf("/api/tasks/%d", iso.p2)},
			{method: "GET", path: fmt.Sprintf("/api/trees/%d", iso.tree)},
			{method: "GET", path: fmt.Sprintf("/api/tasks/%d/journal", iso.p1)},
			{method: "GET", path: fmt.Sprintf("/api/trees/%d/journal", iso.tree)},
			{method: "GET", path: fmt.Sprintf("/api/journal/%d", iso.entry)},
			{method: "GET", path: fmt.Sprintf("/api/attachments/%d?teamId=%d", iso.image, iso.red)},
			{method: "GET", path: "/api/refs/resolve?ref=" + url.QueryEscape(fmt.Sprintf("#%d", iso.p1))},
			{method: "GET", path: "/api/refs/resolve?ref=" + url.QueryEscape(fmt.Sprintf("/t/%d/tasks/%d", iso.red, iso.p1))},
			{method: "GET", path: "/api/refs/resolve?ref=" + url.QueryEscape(fmt.Sprintf("/trees/%d", iso.tree))},
			{method: "GET", path: "/api/refs/resolve?ref=" + url.QueryEscape(fmt.Sprintf("/tasks/%d?entry=%d", iso.p1, iso.entry))},
		}
		for _, c := range reads {
			iso.req(t, iso.alice, c, 200)
		}
		iso.aliceAgent = iso.agent(t, iso.alice, iso.red, "Alice's Red agent")
		iso.req(t, iso.aliceAgent, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", iso.p1)}, 200)
		iso.req(t, iso.aliceAgent, call{method: "POST", path: fmt.Sprintf("/api/tasks/%d/claim", iso.p1), headers: agentCaller("alice-p")}, 201)

		iso.bobAgent = iso.agent(t, iso.bob, iso.red, "Bob's Red agent")
		iso.charlieAgent = iso.agent(t, iso.charlie, iso.red, "Charlie's Red agent")
		writes := []call{
			{method: "PATCH", path: fmt.Sprintf("/api/tasks/%d", iso.p2), body: `{"title":"x"}`},
			{method: "POST", path: startPath(iso.p2)},
			{method: "POST", path: fmt.Sprintf("/api/tasks/%d/journal", iso.p2), body: `{"text":"x","requestId":"p-note"}`},
			{method: "DELETE", path: fmt.Sprintf("/api/attachments/%d", iso.image)},
		}
		for _, w := range []who{iso.bob.in(iso.red), iso.charlie, iso.owner, iso.bobAgent, iso.charlieAgent} {
			for _, c := range append(slices.Clone(reads), writes...) {
				iso.absent(t, w, c)
			}
			iso.req(t, w, call{method: "POST", path: fmt.Sprintf("/api/tasks/%d/claim", iso.p2), headers: agentCaller("guess")}, 404)
			if got := iso.ids(t, w, "/api/trees?view=all", "trees"); len(got) != 0 {
				t.Fatalf("%s lists trees %v", w.name, got)
			}
			for _, id := range iso.ids(t, w, "/api/tasks?finished=all", "tasks") {
				if id == iso.p1 || id == iso.p2 {
					t.Fatalf("%s lists private task %d", w.name, id)
				}
			}
		}
		for _, w := range outsiders() {
			for _, c := range reads {
				iso.refused(t, w.in(iso.red), c, 403, "team_forbidden")
			}
		}
		// Bob's Blue context: absent too.
		iso.req(t, iso.bob.in(iso.blue), reads[0], 404)
	})

	step(t, "inbox/counts-badges-and-replay-exact-per-team", func(t *testing.T) {
		iso.mark(classRed, "RED-NOTE-910")
		iso.mark(classPrivate, "P-INBOX-910")
		iso.mark(classBlue, "BLUE-NOTE-910")
		ti := iso.inbox()
		iso.redN = ti.insert(t, iso.redTask, "RED-NOTE-910")
		iso.privN = ti.insert(t, iso.p1, "P-INBOX-910")
		iso.blueN = ti.insert(t, iso.blueTask, "BLUE-NOTE-910")
		for _, c := range []struct {
			w     who
			want  []int64
			badge int
		}{
			{iso.alice, []int64{iso.privN, iso.redN}, 2},
			{iso.charlie, []int64{iso.redN}, 1},
			{iso.owner, []int64{iso.redN}, 1},
			{iso.bob.in(iso.red), []int64{iso.redN}, 1},
			{iso.bob.in(iso.blue), []int64{iso.blueN}, 1},
		} {
			if got := iso.ids(t, c.w, "/api/notifications", "notifications"); !slices.Equal(got, c.want) {
				t.Fatalf("%s (team %d) inbox %v, want %v", c.w.name, c.w.team, got, c.want)
			}
			if b := iso.badge(t, c.w); b != c.badge {
				t.Fatalf("%s (team %d) badge %d, want %d", c.w.name, c.w.team, b, c.badge)
			}
			iso.req(t, c.w, call{method: "GET", path: "/api/notifications/groups"}, 200)
			iso.req(t, c.w, call{method: "GET", path: "/api/notifications/unread-tags"}, 200)
			team := c.w.team
			if team == 0 {
				team = iso.red
			}
			rows, badge := iso.streamRows(t, c.w, team)
			wantRows := slices.Clone(c.want)
			slices.Reverse(wantRows)
			if !slices.Equal(rows, wantRows) || badge != c.badge {
				t.Fatalf("%s (team %d) stream replay %v badge %d, want %v badge %d", c.w.name, team, rows, badge, wantRows, c.badge)
			}
		}
		iso.refused(t, iso.bob, call{method: "GET", path: "/api/badge"}, 400, "team_required")
		for _, w := range outsiders() {
			for _, tm := range []int64{iso.red, iso.blue} {
				iso.refused(t, w.in(tm), call{method: "GET", path: "/api/notifications"}, 403, "team_forbidden")
				iso.refused(t, w.in(tm), call{method: "GET", path: "/api/badge"}, 403, "team_forbidden")
				ti.open(t, w.cookie, tm, "&after=0", "", 403)
			}
		}
		// Reading in Bob's Red context leaves his Blue badge.
		iso.req(t, iso.bob.in(iso.red), call{method: "POST", path: "/api/notifications/read", body: fmt.Sprintf(`{"upTo":%d}`, iso.blueN)}, 204)
		if iso.badge(t, iso.bob.in(iso.red)) != 0 || iso.badge(t, iso.bob.in(iso.blue)) != 1 || iso.badge(t, iso.charlie) != 1 {
			t.Fatal("reading all in Red changed Blue or another account's badge")
		}
	})

	step(t, "matrix/use-M-for-blue-only-through-blue-registration", func(t *testing.T) {
		// Identical repository identifiers on a Red registration (Alice's)
		// and a Blue registration (Bob's) of one device stay separate.
		reg := &registrationsEnv{teamsEnv: iso.teamsEnv}
		_, redCode := reg.pair(t, iso.alice.cookie, iso.red, `{"label":"alice-red"}`)
		_, blueCode := reg.pair(t, iso.bob.cookie, iso.blue, `{"label":"bob-blue"}`)
		redJ, blueJ := reg.join(t, redCode, sharedFingerprint, 201), reg.join(t, blueCode, sharedFingerprint, 201)
		d := harness.Descriptor{Kind: "codex", Name: "Codex"}
		rc, err := iso.store.SwitchInstance(ctx, redJ.MachineID, d, "codex-home", "Codex", 0)
		redConn := mustValue(t, rc, err).New
		bc, err := iso.store.SwitchInstance(ctx, blueJ.MachineID, d, "codex-home", "Codex", 0)
		blueConn := mustValue(t, bc, err).New
		repo := execution.WorkspaceInfo{ID: "repo", Title: "Repo", WorkspaceRoot: "/srv/shared/repo"}
		for _, conn := range []int64{redConn, blueConn} {
			if _, err := iso.store.RefreshWorkspaces(ctx, conn, []execution.WorkspaceInfo{repo}); err != nil {
				t.Fatal(err)
			}
		}
		groupOf := func(w who, conn int64) (int64, bool) {
			var out struct{ Groups []db.ProjectGroup }
			iso.into(t, w, call{method: "GET", path: "/api/project-groups"}, 200, &out)
			for _, g := range out.Groups {
				for _, m := range g.Members {
					if m.ConnectionID == conn {
						return g.ID, true
					}
				}
			}
			return 0, false
		}
		redGroup, okRed := groupOf(iso.alice, redConn)
		blueGroup, okBlue := groupOf(iso.bob.in(iso.blue), blueConn)
		if !okRed || !okBlue || redGroup == blueGroup {
			t.Fatalf("identical evidence: Red group %d (%t), Blue group %d (%t)", redGroup, okRed, blueGroup, okBlue)
		}
		if _, ok := groupOf(iso.alice, blueConn); ok {
			t.Fatal("Alice's Red catalog holds Bob's Blue connection")
		}
		if _, ok := groupOf(iso.bob.in(iso.blue), redConn); ok {
			t.Fatal("Bob's Blue catalog holds Alice's Red connection")
		}
		for _, w := range []who{iso.bob.in(iso.red), iso.charlie} {
			if _, ok := groupOf(w, redConn); ok {
				t.Fatalf("%s sees Alice's unshared Red registration", w.name)
			}
			if _, ok := groupOf(w, blueConn); ok {
				t.Fatalf("%s sees Bob's Blue registration in Red", w.name)
			}
		}
		iso.req(t, iso.bob.in(iso.blue), call{method: "GET", path: fmt.Sprintf("/api/project-groups/%d", redGroup)}, 404)
		iso.req(t, iso.alice, call{method: "GET", path: fmt.Sprintf("/api/project-groups/%d", blueGroup)}, 404)
		iso.req(t, iso.alice, call{method: "GET", path: fmt.Sprintf("/api/connections/%d/workspaces", blueConn)}, 404)
		iso.req(t, iso.bob.in(iso.red), call{method: "GET", path: fmt.Sprintf("/api/connections/%d/workspaces", blueConn)}, 404)
		iso.req(t, iso.bob.in(iso.blue), call{method: "GET", path: fmt.Sprintf("/api/connections/%d/workspaces", dbtest.T3Connection)}, 404)
		// M's Red connection is absent to Blue work, so Blue work cannot
		// even be planned on it.
		iso.req(t, iso.bob.in(iso.blue), call{method: "POST", path: "/api/tasks",
			body: fmt.Sprintf(`{"projectId":%d,%s}`, iso.blueProject, onM(dbtest.T3Connection, iso.ws, "blue on M", "p"))}, 404)
		for _, w := range outsiders() {
			iso.refused(t, w.in(iso.red), call{method: "GET", path: "/api/project-groups"}, 403, "team_forbidden")
		}
	})

	step(t, "matrix/agent-claims-visible-red-task-without-destination", func(t *testing.T) {
		iso.bobBlueAgent = iso.agent(t, iso.bob, iso.blue, "Bob's Blue agent")
		for _, w := range []who{iso.aliceAgent, iso.bobAgent, iso.charlieAgent} {
			id := iso.createTask(t, iso.charlie, onM(dbtest.T3Connection, iso.ws, "RED-TEAM-TITLE-910 agent pickup", "p")+`,"runBy":"agent"`)
			var claimed struct {
				Task struct {
					ID    int64
					State string
				}
			}
			iso.into(t, w, call{method: "POST", path: fmt.Sprintf("/api/tasks/%d/claim", id), headers: agentCaller(w.account + "-pickup")}, 201, &claimed)
			if claimed.Task.ID != id || claimed.Task.State != "running" {
				t.Fatalf("%s claim = %+v", w.name, claimed)
			}
			if w.account == "bob" {
				iso.req(t, w, call{method: "POST", path: fmt.Sprintf("/api/tasks/%d/report", id), headers: agentCaller("bob-pickup"),
					body: `{"state":"completed","summary":"picked up by Bob's agent","requestId":"bob-pickup"}`}, 200)
			}
		}
		iso.wantLaunches(t, "agent pickup")
		for _, w := range outsiders() {
			iso.refused(t, w, call{method: "POST", path: "/api/account/agent-credential", body: fmt.Sprintf(`{"teamId":%d}`, iso.red)}, 403, "team_forbidden")
		}
		// Each credential acts only in its own team.
		iso.refused(t, iso.bobAgent.in(iso.blue), call{method: "GET", path: "/api/tasks"}, 403, "team_forbidden")
		iso.req(t, iso.bobAgent, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", iso.blueTask)}, 404)
		iso.req(t, iso.bobBlueAgent, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", iso.redTask)}, 404)
		iso.req(t, iso.bobBlueAgent, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", iso.blueTask)}, 200)
	})

	var t1 int64
	step(t, "matrix/start-red-task-on-M-no-grant", func(t *testing.T) {
		t1 = iso.createTask(t, iso.charlie, onM(dbtest.T3Connection, iso.ws, "RED-TEAM-TITLE-910 start", "p"))
		if ok, _ := iso.eligibility(t, iso.alice, t1); !ok {
			t.Fatal("owner Alice not eligible on M")
		}
		for _, w := range []who{iso.bob.in(iso.red), iso.charlie, iso.owner} {
			if ok, reason := iso.eligibility(t, w, t1); ok || reason != db.StartDestinationUnavailable {
				t.Fatalf("%s eligibility = %t %q", w.name, ok, reason)
			}
			iso.refused(t, w, call{method: "POST", path: startPath(t1)}, 403, db.StartDestinationUnavailable)
		}
		for _, w := range outsiders() {
			iso.refused(t, w.in(iso.red), call{method: "POST", path: startPath(t1)}, 403, "team_forbidden")
		}
		iso.wantLaunches(t, "refused starts")
		iso.start(t, iso.alice, t1)
	})

	step(t, "revocation/between-enqueue-and-dispatch", func(t *testing.T) {
		grant := fmt.Sprintf("/api/connections/%d/grants", dbtest.T3Connection)
		g := idOf(t, iso.req(t, iso.alice, call{method: "PUT", path: grant, body: fmt.Sprintf(`{"subject":{"kind":"member","userId":%d}}`, iso.bobID)}, 201))
		id := iso.createTask(t, iso.charlie, onM(dbtest.T3Connection, iso.ws, "RED-TEAM-TITLE-910 raced", "p"))
		if ok, _ := iso.eligibility(t, iso.bob.in(iso.red), id); !ok {
			t.Fatal("Bob's connection grant does not admit the start")
		}
		revoked := false
		revoke := func() {
			revoked = true
			path := fmt.Sprintf("%s/%d", grant, g)
			var impact struct{ ImpactRevision string }
			iso.into(t, iso.alice, call{method: "GET", path: path + "/impact"}, 200, &impact)
			iso.req(t, iso.alice, call{method: "DELETE", path: path, body: fmt.Sprintf(`{"disposition":"finish","impactRevision":%q}`, impact.ImpactRevision)}, 200)
		}
		iso.adapters[dbtest.T3Connection].before.Store(&revoke)
		iso.refused(t, iso.bob.in(iso.red), call{method: "POST", path: startPath(id)}, 403, db.StartDestinationUnavailable)
		if !revoked {
			t.Fatal("the start never reached its dispatch approval")
		}
		iso.wantLaunches(t, "start revoked before dispatch")
		if got := iso.req(t, iso.charlie, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", id)}, 200); got["state"] != "backlog" {
			t.Fatalf("raced start left the task %v", got["state"])
		}
		iso.refused(t, iso.bob.in(iso.red), call{method: "POST", path: startPath(id)}, 403, db.StartDestinationUnavailable)
		iso.wantLaunches(t, "retry after revocation")
	})

	var t2, s1 int64
	step(t, "matrix/start-with-connection-grant-only-that-connection", func(t *testing.T) {
		iso.req(t, iso.alice, call{method: "PUT", path: fmt.Sprintf("/api/connections/%d/grants", dbtest.T3Connection),
			body: fmt.Sprintf(`{"subject":{"kind":"member","userId":%d}}`, iso.bobID)}, 201)
		t2 = iso.createTask(t, iso.charlie, onM(dbtest.T3Connection, iso.ws, "RED-TEAM-TITLE-910 bob run", "p"))
		s1 = iso.createTask(t, iso.charlie, onM(iso.sibling, iso.sibWS, "RED-TEAM-TITLE-910 sibling", "p"))
		iso.refused(t, iso.bob.in(iso.red), call{method: "POST", path: startPath(s1)}, 403, db.StartDestinationUnavailable)
		iso.refused(t, iso.charlie, call{method: "POST", path: startPath(t2)}, 403, db.StartDestinationUnavailable)
		got := iso.start(t, iso.bob.in(iso.red), t2)
		iso.bobRun = t2
		thread, _ := got["externalSessionId"].(string)
		if thread == "" {
			t.Fatal("initiator Bob gets no session")
		}
		iso.liveThread = thread
	})

	var future int64
	step(t, "matrix/start-with-machine-grant-current-and-future-connections", func(t *testing.T) {
		iso.req(t, iso.alice, call{method: "PUT", path: fmt.Sprintf("/api/machines/%d/grants", db.LocalMachine),
			body: fmt.Sprintf(`{"subject":{"kind":"member","userId":%d}}`, iso.bobID)}, 201)
		if ok, _ := iso.eligibility(t, iso.bob.in(iso.red), s1); !ok {
			t.Fatal("Bob's machine grant does not cover the current sibling")
		}
		iso.start(t, iso.bob.in(iso.red), s1)
		// A connection added after the grant.
		sw, err := iso.store.SwitchInstance(ctx, db.LocalMachine, harness.Descriptor{Kind: "codex", Name: "Codex"}, "codex-future", "Future Codex", 0)
		future = mustValue(t, sw, err).New
		iso.install(future)
		ws := iso.workspace(t, future, "M future", "/private/alice/m-future")
		f := iso.createTask(t, iso.charlie, onM(future, ws, "RED-TEAM-TITLE-910 future", "p"))
		for _, w := range []who{iso.charlie, iso.owner} {
			iso.refused(t, w, call{method: "POST", path: startPath(f)}, 403, db.StartDestinationUnavailable)
		}
		iso.start(t, iso.bob.in(iso.red), f)
		// Bob's Red grant never reaches Blue work, even pinned to M.
		planned := iso.createTask(t, iso.bob.in(iso.blue), fmt.Sprintf(`"projectId":%d,"title":"BLUE-TEAM-TITLE-910 on M","prompt":"p"`, iso.blueProject))
		if _, err := iso.store.UpdateTask(ctx, planned, db.TaskPatch{
			ConnectionID: db.Optional[int64]{Set: true, V: dbtest.T3Connection}, WorkspaceID: db.Optional[string]{Set: true, V: iso.ws},
			ExecutionConfig: db.Optional[execution.Config]{Set: true}}); err != nil {
			t.Fatal(err)
		}
		iso.refused(t, iso.bob.in(iso.blue), call{method: "POST", path: startPath(planned)}, 403, db.StartDestinationUnavailable)
		iso.refused(t, iso.bobBlueAgent, call{method: "POST", path: startPath(planned)}, 403, db.StartDestinationUnavailable)
		iso.wantLaunches(t, "Blue work on M")
	})

	step(t, "matrix/see-or-steer-bobs-live-session", func(t *testing.T) {
		iso.mark(classLive, liveReply, liveTitle)
		if err := iso.fake.SetReply(iso.liveThread, t3.Reply{Text: liveReply}); err != nil {
			t.Fatal(err)
		}
		if err := iso.fake.SetThread(iso.liveThread, func(d *t3.ThreadDetail) { d.Title = liveTitle }); err != nil {
			t.Fatal(err)
		}
		if err := iso.engine.Observe.PollActive(ctx); err != nil {
			t.Fatal(err)
		}
		p := fmt.Sprintf("/api/tasks/%d", iso.bobRun)
		for _, w := range []who{iso.bob.in(iso.red), iso.bobAgent} {
			for _, path := range []string{"/activity", "/requests", "/queue", "/sessions/1"} {
				iso.req(t, w, call{method: "GET", path: p + path}, 200)
			}
		}
		iso.refused(t, iso.bobAgent, call{method: "POST", path: p + "/messages", body: `{"text":"hi","delivery":"queue"}`}, 403, "principal_forbidden")
		reads, writes := liveCalls(iso.bobRun, iso.liveThread)
		before := iso.calls.total()
		for _, w := range []who{iso.alice, iso.charlie, iso.owner} {
			for _, c := range append(slices.Clone(reads), writes...) {
				iso.refused(t, w, c, 404, "session_unavailable")
			}
		}
		// Other accounts' agents: no read; writes are refused for any agent
		// before the session is looked up.
		for _, w := range []who{iso.aliceAgent, iso.charlieAgent} {
			for _, c := range reads {
				iso.refused(t, w, c, 404, "session_unavailable")
			}
			for _, c := range writes {
				if code := iso.status(t, w, c); code != 403 && code != 404 {
					t.Fatalf("%s %s as %s: %d, want a refusal", c.method, c.path, w.name, code)
				}
			}
		}
		if n := iso.calls.total() - before; n != 0 {
			t.Fatalf("refused live reads and writes reached the adapter %d times", n)
		}
		for _, w := range outsiders() {
			iso.refused(t, w.in(iso.red), reads[0], 403, "team_forbidden")
		}
		iso.req(t, iso.bob.in(iso.blue), reads[0], 404)
		if got := iso.req(t, iso.bob.in(iso.red), call{method: "GET", path: p}, 200); got["state"] != "running" {
			t.Fatalf("Bob's run %v after refusals", got["state"])
		}
	})

	step(t, "matrix/alice-stops-bobs-run-on-M-without-reading-it", func(t *testing.T) {
		var runs struct {
			Runs []struct {
				Handle    string
				Task      *struct{ ID int64 }
				Initiator *struct{ UserID int64 }
			}
		}
		iso.into(t, iso.alice, call{method: "GET", path: runsPath(db.LocalMachine)}, 200, &runs)
		handle := ""
		for _, r := range runs.Runs {
			if r.Task != nil && r.Task.ID == iso.bobRun {
				if r.Initiator == nil || r.Initiator.UserID != iso.bobID {
					t.Fatalf("Bob's run initiator %+v", r.Initiator)
				}
				handle = r.Handle
			}
		}
		if handle == "" {
			t.Fatalf("Alice's runs list lacks Bob's run (%d runs)", len(runs.Runs))
		}
		iso.refused(t, iso.bob.in(iso.red), call{method: "GET", path: runsPath(db.LocalMachine)}, 403, "resource_forbidden")
		iso.req(t, iso.charlie, call{method: "GET", path: runsPath(db.LocalMachine)}, 404)
		iso.req(t, iso.owner, call{method: "POST", path: stopRunPath(db.LocalMachine, handle)}, 404)
		for _, w := range outsiders() {
			iso.refused(t, w.in(iso.red), call{method: "GET", path: runsPath(db.LocalMachine)}, 403, "team_forbidden")
		}
		interrupts := len(iso.fake.Interrupted)
		got := iso.req(t, iso.alice, call{method: "POST", path: stopRunPath(db.LocalMachine, handle)}, 202)
		if st, _ := got["stop"].(map[string]any); st["state"] != db.StopAcknowledged {
			t.Fatalf("owner stop = %v", got["stop"])
		}
		if len(iso.fake.Interrupted) != interrupts+1 || iso.fake.Interrupted[interrupts] != iso.liveThread {
			t.Fatalf("owner stop interrupted %v", iso.fake.Interrupted[interrupts:])
		}
		iso.refused(t, iso.alice, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d/activity", iso.bobRun)}, 404, "session_unavailable")
		iso.refused(t, iso.bob.in(iso.red), call{method: "POST", path: fmt.Sprintf("/api/tasks/%d/messages", iso.bobRun), body: `{"text":"hi","delivery":"queue"}`}, 409, "run_stopping")
	})

	step(t, "matrix/receive-bobs-structured-result", func(t *testing.T) {
		iso.mark(classLive, resWorktree, resBranch, resReporter, resReporterURL, "SENTINEL-LOOPBACK", "SENTINEL-TOKEN", "SENTINEL-CRED")
		id := iso.createTask(t, iso.charlie, onM(dbtest.T3Connection, iso.ws, "RED-TEAM-TITLE-910 result", "p"))
		got := iso.start(t, iso.bob.in(iso.red), id)
		thread, _ := got["externalSessionId"].(string)
		if err := iso.fake.SetReply(thread, t3.Reply{Text: liveReply}); err != nil {
			t.Fatal(err)
		}
		if err := iso.fake.SetThread(thread, func(d *t3.ThreadDetail) { d.Title = liveTitle }); err != nil {
			t.Fatal(err)
		}
		if err := iso.fake.SetStatus(thread, t3.StatusCompleted); err != nil {
			t.Fatal(err)
		}
		if err := iso.engine.Observe.PollActive(ctx); err != nil {
			t.Fatal(err)
		}
		links, _ := iso.req(t, iso.bob.in(iso.red), call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", id)}, 200)["links"].(map[string]any)
		web, _ := links["web"].(string)
		if web == "" {
			t.Fatal("initiator has no session link")
		}
		iso.mark(classLive, web)
		iso.req(t, iso.bobAgent, call{method: "POST", path: fmt.Sprintf("/api/tasks/%d/report", id), body: fullReport("iso-r1", web),
			headers: [][2]string{{agentctx.CallerHeader, fmt.Sprintf("%d:%s", dbtest.T3Connection, thread)}}}, 200)
		path := fmt.Sprintf("/api/tasks/%d", id)
		// Positive control for the scan: the initiator reads his reply.
		if text := liveText(t, iso.req(t, iso.bob.in(iso.red), call{method: "GET", path: path}, 200)); !strings.Contains(text, liveReply) {
			t.Fatal("initiator Bob misses his own live reply")
		}
		audience := []who{iso.alice, iso.bob.in(iso.red), iso.charlie, iso.owner}
		for _, w := range audience {
			wantResult(t, w.name, iso.req(t, w, call{method: "GET", path: path}, 200)["result"], resSummary, []string{resCI}, resPR, "abcdef1234")
		}
		// The adapter goes offline: the published result still reads.
		iso.t3.offline.Store(true)
		for _, w := range audience {
			wantResult(t, w.name+" offline", iso.req(t, w, call{method: "GET", path: path}, 200)["result"], resSummary, []string{resCI}, resPR, "abcdef1234")
			iso.req(t, w, call{method: "GET", path: path + "/completion-preview"}, 200)
			iso.req(t, w, call{method: "GET", path: path + "/journal?kind=all"}, 200)
		}
		iso.t3.offline.Store(false)
		for _, w := range outsiders() {
			iso.refused(t, w.in(iso.red), call{method: "GET", path: path}, 403, "team_forbidden")
		}
		iso.req(t, iso.bob.in(iso.blue), call{method: "GET", path: path}, 404)
		iso.resID = id
	})

	step(t, "automation/execution-edit-pauses-resume-by-start-holder", func(t *testing.T) {
		sc := idOf(t, iso.req(t, iso.bob.in(iso.red), call{method: "POST", path: "/api/schedules",
			body: "{" + onM(dbtest.T3Connection, iso.ws, "RED-TEAM-TITLE-910 nightly", "p") + `,"cron":"0 3 * * *","tz":"UTC"}`}, 201))
		path := fmt.Sprintf("/api/schedules/%d", sc)
		automation := func(w who) map[string]any {
			a, _ := iso.req(t, w, call{method: "GET", path: path}, 200)["automation"].(map[string]any)
			return a
		}
		if a := automation(iso.bob.in(iso.red)); a["state"] != "active" || a["authorizerId"] != float64(iso.bobID) {
			t.Fatalf("Bob's schedule automation %v", a)
		}
		iso.req(t, iso.charlie, call{method: "PATCH", path: path, body: `{"prompt":"changed by Charlie"}`}, 200)
		a := automation(iso.charlie)
		if a["state"] != "paused" || a["reason"] != "confirmation_required" || a["canResume"] != false {
			t.Fatalf("after Charlie's edit %v", a)
		}
		if b := automation(iso.bob.in(iso.red)); b["canResume"] != true {
			t.Fatalf("Bob canResume %v", b["canResume"])
		}
		resume := call{method: "POST", path: path + "/resume-automation", body: fmt.Sprintf(`{"expectedRevision":%v}`, a["revision"])}
		iso.refused(t, iso.charlie, resume, 403, db.StartDestinationUnavailable)
		resumed, _ := iso.req(t, iso.bob.in(iso.red), resume, 200)["automation"].(map[string]any)
		if resumed["state"] != "active" || resumed["authorizerId"] != float64(iso.bobID) {
			t.Fatalf("resumed %v", resumed)
		}
		iso.refused(t, iso.charlie, call{method: "POST", path: path + "/run"}, 403, db.StartDestinationUnavailable)
		for _, w := range outsiders() {
			iso.refused(t, w.in(iso.red), call{method: "GET", path: path}, 403, "team_forbidden")
		}
		iso.wantLaunches(t, "schedule edits")
	})

	step(t, "automation/dependent-releases-under-bobs-authority", func(t *testing.T) {
		up := iso.createTask(t, iso.charlie, fmt.Sprintf(`"projectId":%d,"title":"RED-TEAM-TITLE-910 upstream","prompt":"p"`, iso.redProject))
		dep := iso.createTask(t, iso.bob.in(iso.red), onM(dbtest.T3Connection, iso.ws, "RED-TEAM-TITLE-910 dependent", "p")+fmt.Sprintf(`,"needs":[%d]`, up))
		if a, _ := iso.req(t, iso.charlie, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", dep)}, 200)["automation"].(map[string]any); a["authorizerId"] != float64(iso.bobID) {
			t.Fatalf("dependent automation %v", a)
		}
		var p struct {
			Revision        int64
			EvidenceVersion string
		}
		upPath := fmt.Sprintf("/api/tasks/%d", up)
		iso.into(t, iso.charlie, call{method: "GET", path: upPath + "/completion-preview"}, 200, &p)
		iso.req(t, iso.charlie, call{method: "POST", path: upPath + "/complete",
			body: fmt.Sprintf(`{"requestId":"charlie-up","revision":%d,"evidenceVersion":%q}`, p.Revision, p.EvidenceVersion)}, 200)
		iso.reconcile()
		iso.launched++
		iso.wantLaunches(t, "released dependent")
		task, err := iso.store.GetTask(ctx, dep)
		task = mustValue(t, task, err)
		a, err := iso.store.Attempt(ctx, dep, task.LaunchAttempt)
		a = mustValue(t, a, err)
		if a.Identity == nil || a.Identity.InitiatorUserID != iso.bobID || a.Identity.Kind != db.InitiatorAutomation {
			t.Fatalf("released dependent identity %+v, want automation as Bob", a.Identity)
		}
	})

	step(t, "removal/bob-leaves-red-blue-keeps-working", func(t *testing.T) {
		ti := iso.inbox()
		code, _, hdr := iso.send(call{method: "POST", path: "/api/auth/login", body: fmt.Sprintf(`{"email":"bob@example.test","password":%q}`, memberPassphrase)})
		phone := sessionCookie(hdr)
		if code != 200 || phone == "" {
			t.Fatalf("Bob's second device sign-in: %d", code)
		}
		bobRedPush := ti.bindPushIn(t, iso.bob.cookie, "bob-red", ti.in(iso.red))
		bobBluePush := ti.bindPushIn(t, phone, "bob-blue", ti.in(iso.blue))
		charliePush := ti.bindPushIn(t, iso.charlie.cookie, "charlie-red", ti.in(iso.red))
		bindings := map[string]string{}
		subs, err := iso.store.ListPushSubscriptions(ctx)
		for _, s := range mustValue(t, subs, err) {
			bindings[s.Endpoint] = s.Binding
		}
		latest := func() int64 {
			rows, err := iso.store.ListNotifications(ctx, 1, nil)
			rows = mustValue(t, rows, err)
			if len(rows) == 0 {
				t.Fatal("no notification")
			}
			return rows[0].ID
		}
		redeem := func(w who, endpoint string, id int64, status int) {
			t.Helper()
			iso.req(t, w, call{method: "POST", path: "/api/push/delivery",
				body: fmt.Sprintf(`{"binding":%q,"eventId":%d}`, bindings["https://push.example/"+endpoint], id)}, status)
		}

		iso.push.OnReady(ctx, iso.redTask)
		iso.pushes.waitPushes(t, bobRedPush, 1)
		iso.pushes.waitPushes(t, charliePush, 1)
		before := latest()
		redeem(iso.bob.in(iso.red), "bob-red", before, 200)
		redeem(iso.charlie, "charlie-red", before, 200)
		redeem(iso.bob.in(iso.red), "bob-red", iso.privN, 204)
		redeem(who{name: "Bob's phone", cookie: phone, account: "bob", team: iso.blue}, "bob-blue", before, 204)

		redStream, _, _ := ti.open(t, iso.bob.cookie, iso.red, "", "", 200)
		replay(t, redStream)
		blueStream, _, _ := ti.open(t, iso.bob.cookie, iso.blue, "", "", 200)
		replay(t, blueStream)

		iso.req(t, iso.owner, call{method: "DELETE", path: fmt.Sprintf("%s/members/%d", teamPath(iso.red), iso.bobID)}, 204)
		iso.bobInRed = false
		if ev := endEvent(t, redStream); ev.name != "team-ended" {
			t.Fatalf("Bob's Red stream ended with %q, want team-ended", ev.name)
		}
		ti.open(t, iso.bob.cookie, iso.red, "&after=0", "", 403)

		// A Red event after removal reaches Charlie, not Bob; the Blue
		// event queued after it reaches Bob's Blue device, so the Red one
		// was handled.
		iso.push.OnReady(ctx, iso.redTask)
		iso.push.OnReady(ctx, iso.blueTask)
		iso.pushes.waitPushes(t, charliePush, 2)
		iso.pushes.waitPushes(t, bobBluePush, 1)
		if n := iso.pushes.count(bobRedPush); n != 1 {
			t.Fatalf("Bob's Red device got %d pushes, want 1 (none after removal)", n)
		}
		redeem(iso.bob.in(iso.red), "bob-red", latest()-1, 204)
		blueID := latest()
		redeem(who{name: "Bob's phone", cookie: phone, account: "bob", team: iso.blue}, "bob-blue", blueID, 200)
		for {
			ev := nextSSE(t, blueStream, true)
			if ev.name == "team-ended" || ev.name == "access-ended" {
				t.Fatalf("Bob's Blue stream ended with %q", ev.name)
			}
			if ev.name == "notification" {
				row := decodeEvent[streamRow](t, ev, "notification")
				iso.scan(t, iso.bob.in(iso.blue), "Blue stream", 200, liveText(t, row))
				if row.ID == blueID {
					break
				}
			}
		}

		// Removal ends the membership's agent credentials (docs/api.md
		// "Teams"): the Red credential no longer authenticates at all.
		iso.refused(t, iso.bobAgent, call{method: "GET", path: "/api/tasks"}, 401, "authentication_required")
		iso.refused(t, iso.bobAgent, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", iso.redTask)}, 401, "authentication_required")
		iso.refused(t, iso.bob.in(iso.red), call{method: "GET", path: "/api/tasks"}, 403, "team_forbidden")
		iso.refused(t, iso.bob.in(iso.red), call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", iso.resID)}, 403, "team_forbidden")
		iso.refused(t, iso.bob, call{method: "GET", path: "/api/tasks"}, 400, "team_required")
		iso.req(t, iso.bob.in(iso.blue), call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", iso.blueTask)}, 200)
		iso.req(t, iso.bobBlueAgent, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", iso.blueTask)}, 200)
		// His direct grants on M went with the membership.
		for _, path := range []string{fmt.Sprintf("/api/machines/%d/grants", db.LocalMachine), fmt.Sprintf("/api/connections/%d/grants", dbtest.T3Connection)} {
			var list struct {
				Grants []struct{ Subject struct{ UserID int64 } }
			}
			iso.into(t, iso.alice, call{method: "GET", path: path}, 200, &list)
			for _, g := range list.Grants {
				if g.Subject.UserID == iso.bobID {
					t.Fatalf("%s keeps Bob's grant after removal", path)
				}
			}
		}
	})
}

// invitationID finds the open Red invitation whose token is token, by its
// address, as the owner lists them.
func invitationID(t *testing.T, iso *isoEnv, token string) int64 {
	t.Helper()
	var info struct{ Email string }
	iso.into(t, who{name: "anonymous"}, call{method: "POST", path: "/api/auth/invite/inspect", body: fmt.Sprintf(`{"token":%q}`, token)}, 200, &info)
	var list []struct {
		ID     int64
		Email  string
		Status string
	}
	iso.into(t, iso.owner, call{method: "GET", path: fmt.Sprintf("/api/teams/%d/invitations", iso.red)}, 200, &list)
	for _, inv := range list {
		if inv.Email == info.Email && inv.Status == "pending" {
			return inv.ID
		}
	}
	t.Fatalf("no open invitation for %s", info.Email)
	return 0
}
