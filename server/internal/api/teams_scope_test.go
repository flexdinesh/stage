package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/auth"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

// teamsEnv is a claimed shared server: the owner is instance admin and
// default team admin.
type teamsEnv struct {
	*env
	auth  *auth.Service
	owner auth.SignInResult
	def   int64
	deps  *api.Deps
}

func newTeamsEnv(t *testing.T, opts ...func(*api.Deps)) *teamsEnv {
	t.Helper()
	ctx := t.Context()
	te := &teamsEnv{}
	te.env = newEnvOn(t, true, nil, append(opts, func(d *api.Deps) {
		te.deps = d
		te.auth = auth.New(d.Store, notificationOrigin, nil)
		// serve.Run wires start authorization the same way (#898).
		d.Engine.Coordinator.StartAccess = te.auth.StartAccess
		on := true
		_, link, err := te.auth.Start(ctx, &on)
		if err != nil {
			t.Fatal(err)
		}
		te.owner, err = te.auth.ClaimSetup(ctx, notificationToken(t, link.URL()), "owner@example.test", "Owner", ownerPassphrase)
		if err != nil {
			t.Fatal(err)
		}
		state, _, err := te.auth.Start(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		d.Access = api.NewAccess(te.auth, notificationOrigin, state, nil)
		if err := d.Store.ReadAccess(ctx, func(r store.Access) error {
			def, err := r.DefaultTeam(ctx)
			te.def = def.ID
			return err
		}); err != nil {
			t.Fatal(err)
		}
	})...)
	return te
}

// call is one request with a browser cookie or, for an agent credential, a
// bearer. headers are added as given, so a test can repeat one.
type call struct {
	method, path, body string
	cookie, bearer     string
	headers            [][2]string
}

func (te *teamsEnv) do(t *testing.T, c call, want int, out any) map[string]any {
	t.Helper()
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
	te.h.ServeHTTP(w, req)
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if w.Code != want {
		t.Fatalf("%s %s %v: got %d, want %d: %s", c.method, c.path, c.headers, w.Code, want, w.Body)
	}
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
	return body
}

func (te *teamsEnv) code(t *testing.T, c call, want int, code string) {
	t.Helper()
	if got := te.do(t, c, want, nil)["code"]; got != code {
		t.Fatalf("%s %s %v: code %v, want %s", c.method, c.path, c.headers, got, code)
	}
}

func team(id int64) [2]string { return [2]string{api.TeamHeader, fmt.Sprint(id)} }

// member adds an account through the API: an invitation from inviter's
// cookie redeemed by a new person. It returns the new person's session.
func (te *teamsEnv) member(t *testing.T, inviter, invitePath, email, role string) auth.SignInResult {
	t.Helper()
	body := fmt.Sprintf(`{"email":%q}`, email)
	if role != "" {
		body = fmt.Sprintf(`{"email":%q,"role":%q}`, email, role)
	}
	var issued struct{ URL string }
	te.do(t, call{method: "POST", path: invitePath, body: body, cookie: inviter}, 201, &issued)
	result, err := te.auth.RedeemTeamInvite(t.Context(), notificationToken(t, issued.URL), "Person", memberPassphrase)
	return mustValue(t, result, err)
}

// The Teams v1 request contract over REST (docs/api.md "Team selection"):
// two teams, an account in both, an instance admin in none, forged and
// ambiguous selectors, unconverted product routes, team administration,
// invitation acceptance, team-bound agent credentials and removal.
func TestTeamsRequestScope(t *testing.T) {
	te := newTeamsEnv(t)
	owner := te.owner.Token.Reveal()
	def := te.def
	p, err := te.store.InsertProject(t.Context(), db.Project{Title: "Teams"})
	p = mustValue(t, p, err)

	// Owner: instance admin and default team admin.
	me := te.do(t, call{method: "GET", path: "/api/me", cookie: owner}, 200, nil)
	if me["instanceAdmin"] != true {
		t.Fatalf("owner /api/me = %v", me)
	}
	var mine []map[string]any
	te.do(t, call{method: "GET", path: "/api/teams", cookie: owner}, 200, &mine)
	if len(mine) != 1 || mine[0]["id"] != float64(def) || mine[0]["role"] != "admin" {
		t.Fatalf("owner teams = %v", mine)
	}
	te.do(t, call{method: "GET", path: "/api/projects", cookie: owner}, 200, nil)
	te.do(t, call{method: "GET", path: "/api/projects", cookie: owner, headers: [][2]string{team(def)}}, 200, nil)

	// Instance administration provisions Red; its first admin is Ada.
	var red struct{ ID int64 }
	te.do(t, call{method: "POST", path: "/api/admin/teams", body: `{"name":"Red"}`, cookie: owner}, 201, &red)
	var teams []map[string]any
	te.do(t, call{method: "GET", path: "/api/admin/teams", cookie: owner}, 200, &teams)
	if len(teams) != 2 {
		t.Fatalf("admin teams = %v", teams)
	}
	ada := te.member(t, owner, fmt.Sprintf("/api/admin/teams/%d/first-admin-invitations", red.ID), "ada@example.test", "").Token.Reveal()
	te.code(t, call{method: "POST", path: fmt.Sprintf("/api/admin/teams/%d/first-admin-invitations", red.ID),
		body: `{"email":"late@example.test"}`, cookie: owner}, 409, "account_conflict")
	// The instance admin gets no Red access from instance authority.
	te.code(t, call{method: "GET", path: fmt.Sprintf("/api/teams/%d", red.ID), cookie: owner}, 403, "team_forbidden")
	te.code(t, call{method: "GET", path: "/api/projects", cookie: owner, headers: [][2]string{team(red.ID)}}, 403, "team_forbidden")
	te.code(t, call{method: "GET", path: fmt.Sprintf("/api/teams/%d/members", red.ID), cookie: owner}, 403, "team_forbidden")

	// Ada (Red only): her sole team is Red, which converted routes (the
	// team catalog, #895) serve and unconverted ones refuse.
	if got := te.do(t, call{method: "GET", path: fmt.Sprintf("/api/teams/%d", red.ID), cookie: ada}, 200, nil); got["name"] != "Red" || got["role"] != "admin" {
		t.Fatalf("Ada checks Red = %v", got)
	}
	if got := te.do(t, call{method: "GET", path: "/api/me", cookie: ada}, 200, nil); got["instanceAdmin"] != false {
		t.Fatalf("Ada /api/me = %v", got)
	}
	te.do(t, call{method: "GET", path: "/api/projects", cookie: ada}, 200, nil)
	te.code(t, call{method: "GET", path: "/api/workspaces/review", cookie: ada}, 403, "team_forbidden")
	te.do(t, call{method: "GET", path: "/api/projects", cookie: ada, headers: [][2]string{team(red.ID)}}, 200, nil)
	te.code(t, call{method: "GET", path: "/api/workspaces/review", cookie: ada, headers: [][2]string{team(red.ID)}}, 403, "team_forbidden")
	te.code(t, call{method: "GET", path: "/api/projects", cookie: ada, headers: [][2]string{team(def)}}, 403, "team_forbidden")
	te.code(t, call{method: "GET", path: fmt.Sprintf("/api/teams/%d", def), cookie: ada}, 403, "team_forbidden")
	te.code(t, call{method: "GET", path: "/api/teams/9999", cookie: ada}, 403, "team_forbidden")
	te.code(t, call{method: "GET", path: "/api/admin/teams", cookie: ada}, 403, "principal_forbidden")

	// Bob: a default team member who joins Red by explicit acceptance.
	bobResult := te.member(t, owner, fmt.Sprintf("/api/teams/%d/invitations", def), "bob@example.test", "member")
	bob := bobResult.Token.Reveal()
	te.do(t, call{method: "GET", path: "/api/projects", cookie: bob}, 200, nil)
	var issued struct{ URL string }
	te.do(t, call{method: "POST", path: fmt.Sprintf("/api/teams/%d/invitations", red.ID), body: `{"email":"bob@example.test","role":"member"}`,
		cookie: ada}, 201, &issued)
	token := notificationToken(t, issued.URL)
	te.code(t, call{method: "POST", path: fmt.Sprintf("/api/teams/%d/invitations", red.ID), body: `{"email":"x@example.test","role":"member"}`,
		cookie: bob}, 403, "team_forbidden")
	inspected := te.do(t, call{method: "POST", path: "/api/auth/invite/inspect", body: fmt.Sprintf(`{"token":%q}`, token)}, 200, nil)
	if inspected["teamName"] != "Red" || inspected["role"] != "member" || inspected["email"] != "bob@example.test" {
		t.Fatalf("inspect = %v", inspected)
	}
	te.code(t, call{method: "POST", path: "/api/auth/invite", body: fmt.Sprintf(`{"token":%q,"name":"Bob","password":%q}`, token, memberPassphrase)},
		409, "invite_sign_in")
	te.code(t, call{method: "POST", path: "/api/auth/invite/accept", body: fmt.Sprintf(`{"token":%q}`, token), cookie: ada}, 403, "grant_unavailable")
	if got := te.do(t, call{method: "POST", path: "/api/auth/invite/accept", body: fmt.Sprintf(`{"token":%q}`, token), cookie: bob}, 200, nil); got["id"] != float64(red.ID) || got["role"] != "member" {
		t.Fatalf("accept = %v", got)
	}

	// Two teams: no selector is ambiguous; malformed, repeated and
	// conflicting selectors are refused; each request carries its own team
	// under the same cookie.
	te.code(t, call{method: "GET", path: "/api/projects", cookie: bob}, 400, "team_required")
	te.do(t, call{method: "GET", path: "/api/projects", cookie: bob, headers: [][2]string{team(def)}}, 200, nil)
	te.do(t, call{method: "GET", path: "/api/projects", cookie: bob, headers: [][2]string{team(red.ID)}}, 200, nil)
	te.code(t, call{method: "GET", path: "/api/workspaces/review", cookie: bob, headers: [][2]string{team(red.ID)}}, 403, "team_forbidden")
	for _, bad := range []string{"abc", "0", "-1", "+1", " 1", "1,2", "01x", "99999999999999999999"} {
		te.code(t, call{method: "GET", path: "/api/projects", cookie: bob, headers: [][2]string{{api.TeamHeader, bad}}}, 400, "invalid_team")
	}
	te.code(t, call{method: "GET", path: "/api/projects", cookie: bob, headers: [][2]string{team(def), team(def)}}, 400, "invalid_team")
	// The query selects only on the enumerated GETs.
	events := fmt.Sprintf("/api/projects/%d/events", p.ID)
	te.do(t, call{method: "GET", path: fmt.Sprintf("%s?teamId=%d", events, def), cookie: bob}, 200, nil)
	te.do(t, call{method: "GET", path: fmt.Sprintf("%s?teamId=%d", events, def), cookie: bob, headers: [][2]string{team(def)}}, 200, nil)
	te.code(t, call{method: "GET", path: fmt.Sprintf("%s?teamId=%d", events, red.ID), cookie: bob, headers: [][2]string{team(def)}}, 400, "invalid_team")
	te.code(t, call{method: "GET", path: fmt.Sprintf("%s?teamId=%d&teamId=%d", events, def, def), cookie: bob}, 400, "invalid_team")
	te.code(t, call{method: "GET", path: fmt.Sprintf("/api/projects?teamId=%d", def), cookie: bob}, 400, "team_required")
	// Account routes neither require nor honor a team.
	te.do(t, call{method: "GET", path: "/api/me", cookie: bob, headers: [][2]string{{api.TeamHeader, "abc"}}}, 200, nil)
	te.do(t, call{method: "GET", path: "/api/teams", cookie: bob, headers: [][2]string{team(9999)}}, 200, &mine)
	if len(mine) != 2 {
		t.Fatalf("Bob's teams = %v", mine)
	}
	// Team administration takes the path's team; a disagreeing header is
	// refused before any decision.
	te.code(t, call{method: "GET", path: fmt.Sprintf("/api/teams/%d/members", red.ID), cookie: ada, headers: [][2]string{team(def)}}, 400, "invalid_team")
	te.code(t, call{method: "GET", path: "/api/teams/abc/members", cookie: ada}, 400, "invalid_team")
	var members []map[string]any
	te.do(t, call{method: "GET", path: fmt.Sprintf("/api/teams/%d/members", red.ID), cookie: ada, headers: [][2]string{team(red.ID)}}, 200, &members)
	if len(members) != 2 {
		t.Fatalf("Red members = %v", members)
	}
	te.code(t, call{method: "GET", path: fmt.Sprintf("/api/teams/%d/members", red.ID), cookie: bob}, 403, "team_forbidden")

	// Team-bound agent credentials: the legacy form needs an unambiguous
	// team; the body names it; a selector never overrides the binding.
	te.code(t, call{method: "POST", path: "/api/account/agent-credential", cookie: bob}, 400, "team_required")
	te.code(t, call{method: "POST", path: "/api/account/agent-credential", body: `{"teamId":0}`, cookie: bob}, 400, "invalid_account_input")
	te.code(t, call{method: "POST", path: "/api/account/agent-credential", body: `{"teamId":9999}`, cookie: bob}, 403, "team_forbidden")
	var cred struct {
		Token          string
		UserID, TeamID int64
	}
	te.do(t, call{method: "POST", path: "/api/account/agent-credential", body: fmt.Sprintf(`{"teamId":%d}`, def), cookie: bob}, 200, &cred)
	if cred.UserID != bobResult.Account.ID || cred.TeamID != def || !strings.HasPrefix(cred.Token, "stage_agent_") {
		t.Fatalf("agent credential = %+v", cred)
	}
	te.do(t, call{method: "GET", path: "/api/projects", bearer: cred.Token}, 200, nil)
	te.do(t, call{method: "GET", path: "/api/projects", bearer: cred.Token, headers: [][2]string{team(def)}}, 200, nil)
	te.code(t, call{method: "GET", path: "/api/projects", bearer: cred.Token, headers: [][2]string{team(red.ID)}}, 403, "team_forbidden")

	// Instance-only admin: account and instance routes, no team data.
	ivan := te.member(t, owner, fmt.Sprintf("/api/teams/%d/invitations", def), "ivan@example.test", "member")
	te.do(t, call{method: "PATCH", path: fmt.Sprintf("/api/admin/accounts/%d/role", ivan.Account.ID), body: `{"role":"admin"}`, cookie: owner}, 204, nil)
	te.do(t, call{method: "DELETE", path: fmt.Sprintf("/api/teams/%d/members/%d", def, ivan.Account.ID), cookie: owner}, 204, nil)
	ivanToken := ivan.Token.Reveal()
	if got := te.do(t, call{method: "GET", path: "/api/me", cookie: ivanToken}, 200, nil); got["instanceAdmin"] != true {
		t.Fatalf("Ivan /api/me = %v", got)
	}
	te.do(t, call{method: "GET", path: "/api/admin/teams", cookie: ivanToken}, 200, nil)
	te.code(t, call{method: "GET", path: "/api/projects", cookie: ivanToken}, 403, "team_forbidden")
	te.code(t, call{method: "GET", path: "/api/projects", cookie: ivanToken, headers: [][2]string{team(def)}}, 403, "team_forbidden")
	// Health: harness summaries only for default-team members.
	if got := te.do(t, call{method: "GET", path: "/api/health", cookie: ivanToken}, 200, nil); got["harnesses"] != nil || got["sharedAccess"] != true {
		t.Fatalf("Ivan health = %v", got)
	}
	if got := te.do(t, call{method: "GET", path: "/api/health", cookie: owner}, 200, nil); got["harnesses"] == nil {
		t.Fatalf("owner health = %v", got)
	}

	// Removal: Bob leaves Red. A stale Red selection is refused, his Red
	// membership never comes back by inference, and the default team's
	// agent credential keeps working.
	te.code(t, call{method: "DELETE", path: fmt.Sprintf("/api/teams/%d/members/%d", red.ID, accountID(t, te, ada)), cookie: ada}, 409, "last_team_admin")
	te.do(t, call{method: "DELETE", path: fmt.Sprintf("/api/teams/%d/members/%d", red.ID, bobResult.Account.ID), cookie: ada}, 204, nil)
	te.code(t, call{method: "GET", path: fmt.Sprintf("/api/teams/%d", red.ID), cookie: bob}, 403, "team_forbidden")
	te.code(t, call{method: "GET", path: "/api/projects", cookie: bob}, 400, "team_required")
	te.do(t, call{method: "GET", path: "/api/projects", cookie: bob, headers: [][2]string{team(def)}}, 200, nil)
	te.do(t, call{method: "GET", path: "/api/projects", bearer: cred.Token}, 200, nil)
	te.do(t, call{method: "DELETE", path: "/api/account/agent-credential", body: fmt.Sprintf(`{"teamId":%d}`, def), cookie: bob}, 204, nil)
	te.code(t, call{method: "GET", path: "/api/projects", bearer: cred.Token}, 401, "authentication_required")
}

// accountID is the cookie's account ID, read from its own profile.
func accountID(t *testing.T, te *teamsEnv, cookie string) int64 {
	t.Helper()
	var me struct{ ID int64 }
	te.do(t, call{method: "GET", path: "/api/me", cookie: cookie}, 200, &me)
	return me.ID
}

// Production defaults (#911): a shared server exposes the team routes and
// enforces selection; personal mode has no team routes, ignores every
// selector and serves user 1 through the implicit default team.
func TestProductionDefaultTeamControls(t *testing.T) {
	t.Run("shared", func(t *testing.T) {
		te := newTeamsEnv(t)
		owner := te.owner.Token.Reveal()
		te.code(t, call{method: "GET", path: "/api/projects", cookie: owner, headers: [][2]string{{api.TeamHeader, "abc"}}}, 400, "invalid_team")
		te.code(t, call{method: "GET", path: "/api/projects", cookie: owner, headers: [][2]string{team(9999)}}, 403, "team_forbidden")
		te.do(t, call{method: "GET", path: "/api/projects", cookie: owner, headers: [][2]string{team(te.def)}}, 200, nil)
		if got := te.do(t, call{method: "GET", path: "/api/me", cookie: owner}, 200, nil); got["instanceAdmin"] != true {
			t.Fatalf("/api/me = %v", got)
		}
		for _, path := range []string{"/api/teams", fmt.Sprintf("/api/teams/%d", te.def), "/api/admin/teams"} {
			te.do(t, call{method: "GET", path: path, cookie: owner}, 200, nil)
		}
		var cred map[string]any
		te.do(t, call{method: "POST", path: "/api/account/agent-credential", cookie: owner}, 200, &cred)
		if cred["teamId"] != float64(te.def) {
			t.Fatalf("agent credential = %v", cred)
		}
		if got := te.do(t, call{method: "GET", path: "/api/health", cookie: owner}, 200, nil); got["harnesses"] == nil {
			t.Fatalf("default team admin health = %v", got)
		}
	})
	t.Run("personal", func(t *testing.T) {
		e := newEnv(t)
		def := defaultTeam(t, e)
		for _, path := range []string{"/api/teams", fmt.Sprintf("/api/teams/%d", def), "/api/admin/teams"} {
			e.must("GET", path, nil, 404, nil)
		}
		p := e.project("/w/personal")
		send := func(method, path, body string, want int) map[string]any {
			t.Helper()
			req := httptest.NewRequest(method, path, strings.NewReader(body))
			req.Header.Add(api.TeamHeader, "9999")
			req.Header.Add(api.TeamHeader, "abc")
			w := httptest.NewRecorder()
			e.h.ServeHTTP(w, req)
			if w.Code != want {
				t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, want, w.Body)
			}
			var out map[string]any
			_ = json.Unmarshal(w.Body.Bytes(), &out)
			return out
		}
		send("GET", "/api/projects?teamId=9999", "", 200)
		created := send("POST", "/api/tasks?teamId=9999", fmt.Sprintf(`{"projectId":%d,"title":"t","prompt":"p"}`, p.ID), 201)
		if created["visibility"] != "team" || created["ownerId"] != nil {
			t.Fatalf("personal task scope = %v %v", created["visibility"], created["ownerId"])
		}
		got := send("GET", fmt.Sprintf("/api/tasks/%v?teamId=9999", created["id"]), "", 200)
		if got["id"] != created["id"] {
			t.Fatalf("personal task read = %v", got)
		}
	})
}

// defaultTeam is e's default team (a personal server's implicit team).
func defaultTeam(t *testing.T, e *env) int64 {
	t.Helper()
	var def int64
	if err := e.store.ReadAccess(t.Context(), func(r store.Access) error {
		d, err := r.DefaultTeam(t.Context())
		def = d.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return def
}

// Every authorized route declares its audience and, separately, its team
// class. Only the listed account routes ignore the team, only the ADR's
// enumerated GETs take the query, only team administration takes the path,
// and only the team-scoped work routes (#896), machine and connection
// sharing (#893), the team catalog (#895) and direct starts (#898) are
// converted.
func TestRouteTeamClassification(t *testing.T) {
	te := newTeamsEnv(t)
	routes := api.RouteTeams(*te.deps)
	byClass := map[string][]string{}
	for p, v := range routes {
		class := v[strings.Index(v, "/")+1:]
		if class == "unclassified" {
			t.Errorf("%s is %s", p, v)
		}
		byClass[class] = append(byClass[class], p)
	}
	want := map[string][]string{
		"scoped+converted": {
			"GET /api/tasks/{id}/attempts/{attempt}/secret-requests/support",
			"POST /api/tasks/{id}/attempts/{attempt}/secret-requests",
			"GET /api/tasks/{id}/attempts/{attempt}/secret-requests/{ref}",
			"POST /api/tasks/{id}/attempts/{attempt}/secret-requests/{ref}/propose",
			"GET /api/tasks/{id}/attempts/{attempt}/secret-requests/vault",
			"POST /api/tasks/{id}/attempts/{attempt}/secret-requests/vault",
			"GET /api/tasks/{id}/attempts/{attempt}/secret-requests/reviews",
			"POST /api/tasks/{id}/attempts/{attempt}/secret-requests/{ref}/decision",
			// Elevated commands: a run's owner answers, a machine's owner runs.
			"POST /api/elevated", "GET /api/elevated/{id}", "POST /api/elevated/{id}/decision", "POST /api/elevated/{id}/reply",
			"POST /api/elevated/{id}/stop", "GET /api/tasks/{id}/elevated", "GET /api/machines/{id}/elevated", "POST /api/machines/{id}/elevated", "GET /api/machines/{id}/packages",
			"DELETE /api/schedules/{id}", "DELETE /api/tasks/{id}", "DELETE /api/trees/{id}", "DELETE /api/trees/{id}/tasks/{taskId}",
			"GET /api/schedules", "GET /api/schedules/{id}", "GET /api/tasks", "GET /api/tasks/ready", "GET /api/tasks/{id}",
			"GET /api/tasks/{id}/completion-preview", "GET /api/trees", "GET /api/trees/{id}",
			"PATCH /api/schedules/{id}", "PATCH /api/tasks/{id}", "PATCH /api/trees/{id}",
			"POST /api/schedules", "POST /api/schedules/preview", "POST /api/schedules/{id}/run",
			"POST /api/tasks", "POST /api/tasks/claim-next", "POST /api/tasks/{id}/archive", "POST /api/tasks/{id}/claim",
			"POST /api/tasks/{id}/claim/sessions", "POST /api/tasks/{id}/close", "POST /api/tasks/{id}/complete",
			"POST /api/tasks/{id}/duplicate", "POST /api/tasks/{id}/release", "PATCH /api/tasks/{id}/work", "POST /api/tasks/{id}/reopen",
			"POST /api/tasks/{id}/report", "POST /api/tasks/{id}/notify", "POST /api/tasks/{id}/unarchive",
			"POST /api/trees", "POST /api/trees/{id}/archive", "POST /api/trees/{id}/close", "POST /api/trees/{id}/complete",
			"POST /api/trees/{id}/dissolve", "POST /api/trees/{id}/reopen", "POST /api/trees/{id}/tasks", "POST /api/trees/{id}/unarchive",
			"PUT /api/tasks/{id}/needs",
			"DELETE /api/connections/{id}/grants/{grantId}", "DELETE /api/machines/{id}/grants/{grantId}",
			"GET /api/connections/{id}/grants", "GET /api/connections/{id}/grants/recipients",
			"GET /api/machines/{id}/grants", "GET /api/machines/{id}/grants/recipients",
			"PUT /api/connections/{id}/grants", "PUT /api/machines/{id}/grants",
			// Evidence and references (#897).
			"GET /api/tasks/{id}/journal", "POST /api/tasks/{id}/journal", "GET /api/trees/{id}/journal",
			"POST /api/trees/{id}/journal", "GET /api/journal/{id}", "POST /api/uploads", "DELETE /api/attachments/{id}",
			"GET /api/refs/resolve",
			"GET /api/projects", "POST /api/projects", "GET /api/projects/{id}", "PATCH /api/projects/{id}",
			"GET /api/projects/{id}/icon/{key}", "GET /api/projects/{id}/icon.png", "PUT /api/projects/{id}/icon",
			"GET /api/project-groups", "GET /api/project-groups/{id}", "POST /api/project-groups/membership", "POST /api/sync",
			"GET /api/connections/{connectionId}/workspaces", "POST /api/connections/{connectionId}/workspaces",
			"GET /api/connections/{connectionId}/directories",
			"GET /api/snippets", "POST /api/snippets", "GET /api/snippets/{id}", "PATCH /api/snippets/{id}", "DELETE /api/snippets/{id}",
			// Notes (ADR 0043).
			"GET /api/notes", "POST /api/notes", "GET /api/notes/{id}", "PATCH /api/notes/{id}", "DELETE /api/notes/{id}", "POST /api/notes/{id}/tick",
			"GET /api/stats", "GET /api/stats/pull-requests",
			"GET /api/preferences", "PUT /api/preferences/default-connection",
			// Worker registrations and harness setup (#894).
			"GET /api/machines", "GET /api/machines/removed", "POST /api/machines/pairings", "GET /api/machines/{scope}/{id}",
			"DELETE /api/machines/pairings/{id}", "GET /api/machines/enrollment-keys", "POST /api/machines/enrollment-keys",
			"DELETE /api/machines/enrollment-keys/{id}", "GET /api/machines/{id}", "PATCH /api/machines/{id}", "DELETE /api/machines/{id}",
			"POST /api/machines/{id}/ping", "POST /api/machines/{id}/update", "POST /api/machines/{id}/skill",
			"GET /api/machines/{id}/instructions", "PATCH /api/machines/{id}/instructions", "POST /api/machines/{id}/instructions/use",
			"GET /api/machines/{id}/instructions/files",
			"GET /api/machines/{id}/skills", "PUT /api/machines/{id}/skills/{skill}", "DELETE /api/machines/{id}/skills/{skill}",
			"POST /api/machines/{id}/skills/{skill}/use",
			"GET /api/harnesses", "GET /api/harnesses/{kind}/status", "PUT /api/harnesses/{kind}/settings",
			"POST /api/harnesses/{kind}/actions/{action}", "DELETE /api/harnesses/{kind}/connection",
			"GET /api/machines/{id}/harnesses", "GET /api/machines/{id}/harnesses/{kind}/status",
			"PUT /api/machines/{id}/harnesses/{kind}/settings", "POST /api/machines/{id}/harnesses/{kind}/actions/{action}",
			"DELETE /api/machines/{id}/harnesses/{kind}/connection",
			"GET /api/connections", "PUT /api/connections/{connectionId}/auto-complete", "PUT /api/connections/{connectionId}/new-task-config",
			"GET /api/connections/{connectionId}/facts", "DELETE /api/connections/{connectionId}",
			"POST /api/connections/{connectionId}/observations", "GET /api/connections/{id}/actions", "POST /api/connections/{id}/actions/{action}",
			// Direct starts (#898).
			"POST /api/tasks/{id}/start", "POST /api/trees/{id}/start", "POST /api/trees/{id}/pause", "POST /api/trees/{id}/resume", "GET /api/connections/{connectionId}/capabilities",
			"GET /api/connections/resolve",
			// Automation confirmation (#899).
			"POST /api/tasks/{id}/resume-automation", "POST /api/schedules/{id}/resume-automation",
			// Live sessions, owner run control and revocation impact (#900).
			"GET /api/tasks/{id}/activity", "GET /api/tasks/{id}/requests", "POST /api/tasks/{id}/requests/{rid}",
			"GET /api/tasks/{id}/queue", "DELETE /api/tasks/{id}/queue/{qid}", "POST /api/tasks/{id}/queue/{qid}/steer",
			"PATCH /api/tasks/{id}/queue/{qid}", "POST /api/tasks/{id}/queue/{qid}/move", "POST /api/tasks/{id}/messages",
			"GET /api/tasks/{id}/sessions/{attempt}", "POST /api/tasks/{id}/stop", "POST /api/tasks/{id}/pause", "POST /api/tasks/{id}/resume", "POST /api/tasks/{id}/discard-run",
			"POST /api/tasks/{id}/launch-link/preview", "POST /api/tasks/{id}/launch-link",
			"GET /api/tasks/{id}/actions", "POST /api/tasks/{id}/actions/{action}",
			"GET /api/connections/{connectionId}/sessions/{id}/context", "POST /api/trees/{id}/target",
			"GET /api/machines/{id}/load", "GET /api/machines/{id}/load/history", "GET /api/machines/{id}/runs", "GET /api/machines/{id}/sessions", "POST /api/machines/{id}/runs/{handle}/stop",
			"GET /api/capacity",
			"GET /api/connections/{id}/grants/{grantId}/impact", "GET /api/machines/{id}/grants/{grantId}/impact",
			// Inboxes, badges and push (#903).
			"GET /api/notifications", "GET /api/notifications/groups", "GET /api/notifications/unread-tags",
			"POST /api/notifications/read", "GET /api/badge", "PUT /api/preferences/notifications",
			"GET /api/push/config", "POST /api/push/subscriptions", "DELETE /api/push/subscriptions",
			"POST /api/push/subscriptions/check", "POST /api/push/test",
		},
		"query+converted": {"GET /api/attachments/{id}", "GET /api/notifications/stream", "GET /api/projects/{id}/events"},
		"path": {
			"DELETE /api/admin/teams/{teamId}/first-admin-invitations/{id}", "DELETE /api/teams/{teamId}/invitations/{id}",
			"DELETE /api/teams/{teamId}/members/{userId}", "GET /api/admin/teams/{teamId}/first-admin-invitations",
			"GET /api/teams/{teamId}", "GET /api/teams/{teamId}/invitations", "GET /api/teams/{teamId}/members",
			"PATCH /api/teams/{teamId}/members/{userId}", "POST /api/admin/teams/{teamId}/first-admin-invitations",
			"POST /api/admin/teams/{teamId}/first-admin-invitations/{id}/replace", "POST /api/teams/{teamId}/invitations",
			"POST /api/teams/{teamId}/invitations/{id}/replace",
		},
		"none": {
			"/api/", "DELETE /api/account/agent-credential", "DELETE /api/admin/invitations/{id}", "GET /api/admin/accounts",
			"GET /api/admin/invitations", "GET /api/admin/teams", "GET /api/agent-setup", "GET /api/me", "GET /api/teams",
			"GET /api/instructions", "PUT /api/instructions",
			"GET /api/skills", "POST /api/skills", "POST /api/skills/find", "POST /api/skills/check",
			"GET /api/skills/{id}/changes", "POST /api/skills/{id}/apply", "DELETE /api/skills/{id}",
			"GET /api/desktop", "GET /api/desktop/opens/{code}", "POST /api/desktop/opens", "POST /api/desktop/opens/{code}",
			"PATCH /api/account", "PATCH /api/admin/accounts/{id}/role", "POST /api/account/agent-credential",
			"POST /api/account/password", "POST /api/admin/accounts/{id}/disable", "POST /api/admin/accounts/{id}/reset",
			"POST /api/admin/invitations", "POST /api/admin/invitations/{id}/replace", "POST /api/admin/teams",
			"POST /api/auth/invite/accept", "POST /api/auth/logout",
			// Presence and push redemption carry their own scope (#903).
			"POST /api/presence", "POST /api/push/delivery",
		},
	}
	for class, patterns := range want {
		got := byClass[class]
		sort.Strings(got)
		sort.Strings(patterns)
		if strings.Join(got, "\n") != strings.Join(patterns, "\n") {
			t.Errorf("%s routes =\n%s\nwant\n%s", class, strings.Join(got, "\n"), strings.Join(patterns, "\n"))
		}
	}
	if len(byClass["scoped"]) < 15 {
		t.Errorf("only %d scoped product routes", len(byClass["scoped"]))
	}
}

// A pending setup link names the default team its claimant will
// administer.
func TestSetupInspectNamesDefaultTeam(t *testing.T) {
	var token string
	e := newEnv(t, func(d *api.Deps) {
		a := auth.New(d.Store, notificationOrigin, nil)
		on := true
		state, link, err := a.Start(t.Context(), &on)
		if err != nil {
			t.Fatal(err)
		}
		token = notificationToken(t, link.URL())
		d.Access = api.NewAccess(a, notificationOrigin, state, nil)
	})
	var got map[string]any
	notifyRequest(t, e, auth.SignInResult{}, http.MethodPost, "/api/auth/setup/inspect",
		fmt.Sprintf(`{"token":%q}`, token), http.StatusOK, &got)
	if got["expiresAt"] == nil {
		t.Fatalf("inspect %v: missing expiry", got)
	}
	if got["teamName"] != "Default" || got["role"] != "admin" {
		t.Fatalf("inspect = %v", got)
	}
}
