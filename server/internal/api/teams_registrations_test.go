package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/machine"
	"github.com/flexdinesh/stage/server/internal/rollout"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// registrationsEnv is a Teams v1 shared server with a public URL: Red is the
// default team, Blue a second team. Alice is in Red only, Bob in both,
// Carol in Red only.
type registrationsEnv struct {
	*teamsEnv
	owner, alice, bob, carol string
	aliceID, bobID           int64
	red, blue                int64
}

func newRegistrationsEnv(t *testing.T) *registrationsEnv {
	t.Helper()
	te := newTeamsEnv(t, rollout.EnableTeams(), withPublicURL)
	if _, err := te.store.ReconcileTeams(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	re := &registrationsEnv{teamsEnv: te, owner: te.owner.Token.Reveal(), red: te.def}
	invite := fmt.Sprintf("/api/teams/%d/invitations", te.def)
	alice := te.member(t, re.owner, invite, "alice@example.test", "member")
	bob := te.member(t, re.owner, invite, "bob@example.test", "member")
	re.alice, re.aliceID = alice.Token.Reveal(), alice.Account.ID
	re.bob, re.bobID = bob.Token.Reveal(), bob.Account.ID
	re.carol = te.member(t, re.owner, invite, "carol@example.test", "member").Token.Reveal()
	var blue struct{ ID int64 }
	te.do(t, call{method: "POST", path: "/api/admin/teams", body: `{"name":"Blue"}`, cookie: re.owner}, 201, &blue)
	re.blue = blue.ID
	var issued struct{ URL string }
	te.do(t, call{method: "POST", path: fmt.Sprintf("/api/admin/teams/%d/first-admin-invitations", blue.ID), body: `{"email":"bob@example.test"}`,
		cookie: re.owner}, 201, &issued)
	te.do(t, call{method: "POST", path: "/api/auth/invite/accept", body: fmt.Sprintf(`{"token":%q}`, notificationToken(t, issued.URL)), cookie: re.bob}, 200, nil)
	return re
}

// pair creates a pairing code as cookie in team.
func (re *registrationsEnv) pair(t *testing.T, cookie string, team int64, body string) (id int64, code string) {
	t.Helper()
	if body == "" {
		body = "{}"
	}
	var p struct {
		ID   int64
		Code string
	}
	re.do(t, call{method: "POST", path: "/api/machines/pairings", body: body, cookie: cookie, headers: [][2]string{teamOf(team)}}, 201, &p)
	return p.ID, p.Code
}

func teamOf(id int64) [2]string { return [2]string{api.TeamHeader, fmt.Sprint(id)} }

// privateRaw is raw from a private peer, as shared servers require of
// worker routes.
func privateRaw(t *testing.T, h http.Handler, method, path string, headers map[string]string, body any, out any) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, notificationOrigin+path, r)
	req.RemoteAddr = "127.0.0.1:32101"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if out != nil && rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: decode %q: %v", method, path, rec.Body.String(), err)
		}
	}
	return rec
}

// join redeems code with fingerprint fp; want is the expected status.
func (re *registrationsEnv) join(t *testing.T, code, fp string, want int) joinOut {
	t.Helper()
	h := workerHeaders("")
	if fp != "" {
		h[workerchan.FingerprintHeader] = fp
	}
	var out joinOut
	if rec := privateRaw(t, re.h, "POST", "/api/worker/join", h, map[string]any{"code": code, "label": "laptop", "version": "9.9.9"}, &out); rec.Code != want {
		t.Fatalf("join = %d %s, want %d", rec.Code, rec.Body, want)
	}
	return out
}

// gw sends a request through token's private agent gateway.
func (re *registrationsEnv) gw(t *testing.T, token, method, path string, body any, extra map[string]string, out any) int {
	t.Helper()
	h := workerHeaders(token)
	h[workerchan.PrivateGatewayHeader] = workerchan.PrivateGatewayProof(token)
	for k, v := range extra {
		h[k] = v
	}
	return privateRaw(t, re.h, method, api.GatewayPrefix+path, h, body, out).Code
}

// machineIDs lists the machines cookie sees in team.
func (re *registrationsEnv) machineIDs(t *testing.T, cookie string, team int64) map[int64]bool {
	t.Helper()
	var list struct{ Machines []map[string]any }
	re.do(t, call{method: "GET", path: "/api/machines", cookie: cookie, headers: [][2]string{teamOf(team)}}, 200, &list)
	out := map[int64]bool{}
	for _, m := range list.Machines {
		out[int64(m["id"].(float64))] = true
	}
	return out
}

const sharedFingerprint = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// One device joins two teams: separate registrations, tokens, connections
// and agent scope; codes are bound to their team and issuer; removing one
// registration leaves the other working.
func TestTeamsTwoRegistrationsOnOneDevice(t *testing.T) {
	re := newRegistrationsEnv(t)
	ctx := t.Context()

	redID, redCode := re.pair(t, re.alice, re.red, `{"label":"alice-red"}`)
	_, blueCode := re.pair(t, re.bob, re.blue, `{"label":"bob-blue"}`)

	// A code reads and revokes only for its issuer in its team.
	re.do(t, call{method: "GET", path: fmt.Sprintf("/api/machines/pairings/%d", redID), cookie: re.bob, headers: [][2]string{teamOf(re.red)}}, 404, nil)
	re.do(t, call{method: "DELETE", path: fmt.Sprintf("/api/machines/pairings/%d", redID), cookie: re.bob, headers: [][2]string{teamOf(re.red)}}, 404, nil)
	re.do(t, call{method: "GET", path: fmt.Sprintf("/api/machines/pairings/%d", redID), cookie: re.alice, headers: [][2]string{teamOf(re.red)}}, 200, nil)

	// The same host fingerprint joins both teams as distinct registrations.
	red := re.join(t, redCode, sharedFingerprint, 201)
	blue := re.join(t, blueCode, sharedFingerprint, 201)
	if red.MachineID == blue.MachineID || red.Restored || blue.Restored {
		t.Fatalf("red %+v blue %+v", red, blue)
	}
	re.join(t, blueCode, sharedFingerprint, 401) // stale: already used

	if got := re.machineIDs(t, re.alice, re.red); !got[red.MachineID] || got[blue.MachineID] {
		t.Fatalf("alice in red sees %v", got)
	}
	if got := re.machineIDs(t, re.bob, re.blue); !got[blue.MachineID] || got[red.MachineID] || got[1] {
		t.Fatalf("bob in blue sees %v", got)
	}
	if got := re.machineIDs(t, re.bob, re.red); got[red.MachineID] || got[blue.MachineID] {
		t.Fatalf("bob in red sees %v", got)
	}
	// The local machine's aliases are not Blue's.
	re.do(t, call{method: "GET", path: "/api/harnesses", cookie: re.bob, headers: [][2]string{teamOf(re.blue)}}, 404, nil)

	// Identical kinds and native identities on both registrations.
	d := harness.Descriptor{Kind: "codex", Name: "Codex"}
	rc, err := re.store.SwitchInstance(ctx, red.MachineID, d, "codex-home", "Codex", 0)
	redConn := mustValue(t, rc, err).New
	bc, err := re.store.SwitchInstance(ctx, blue.MachineID, d, "codex-home", "Codex", 0)
	blueConn := mustValue(t, bc, err).New
	if !re.store.ConnectionActive(redConn) || !re.store.ConnectionActive(blueConn) {
		t.Fatal("both registrations keep their own active connection")
	}
	moved, err := re.store.MovedConnections(ctx)
	if err != nil || len(moved) != 0 {
		t.Fatalf("moved across teams = %v, %v", moved, err)
	}

	// Each agent gateway acts in its own registration's team only.
	var list struct{ Machines []map[string]any }
	if code := re.gw(t, blue.Token, "GET", "/api/machines", nil, nil, &list); code != 200 || len(list.Machines) != 1 || list.Machines[0]["id"] != float64(blue.MachineID) {
		t.Fatalf("blue gateway machines = %d %v", code, list.Machines)
	}
	if code := re.gw(t, blue.Token, "GET", "/api/machines", nil, map[string]string{api.TeamHeader: fmt.Sprint(re.red)}, nil); code != 403 {
		t.Fatalf("blue gateway selecting red = %d", code)
	}
	if code := re.gw(t, red.Token, "GET", fmt.Sprintf("/api/machines/%d", blue.MachineID), nil, nil, nil); code != 403 {
		t.Fatalf("red gateway reading blue = %d", code)
	}

	// Wrong-team observation pushes are refused before ingest.
	push := `{"observations":[]}`
	re.do(t, call{method: "POST", path: fmt.Sprintf("/api/connections/%d/observations", blueConn), body: push, cookie: re.alice, headers: [][2]string{teamOf(re.red)}}, 404, nil)
	re.do(t, call{method: "POST", path: fmt.Sprintf("/api/connections/%d/observations", blueConn), body: push, cookie: re.bob, headers: [][2]string{teamOf(re.red)}}, 404, nil)
	if code := re.gw(t, red.Token, "POST", fmt.Sprintf("/api/connections/%d/observations", blueConn), map[string]any{"observations": []any{}}, nil, nil); code != 403 {
		t.Fatalf("red gateway pushing to blue = %d", code)
	}

	// Removal: only Blue's owner removes Blue, from Blue; Red keeps working.
	re.do(t, call{method: "DELETE", path: fmt.Sprintf("/api/machines/%d", blue.MachineID), cookie: re.alice, headers: [][2]string{teamOf(re.red)}}, 404, nil)
	re.do(t, call{method: "DELETE", path: fmt.Sprintf("/api/machines/%d", blue.MachineID), cookie: re.bob, headers: [][2]string{teamOf(re.red)}}, 404, nil)
	re.do(t, call{method: "DELETE", path: fmt.Sprintf("/api/machines/%d", blue.MachineID), cookie: re.bob, headers: [][2]string{teamOf(re.blue)}}, 204, nil)
	if rec := privateRaw(t, re.h, "GET", "/api/worker/machine", workerHeaders(blue.Token), nil, nil); rec.Code != 401 {
		t.Fatalf("removed blue token = %d", rec.Code)
	}
	if rec := privateRaw(t, re.h, "GET", "/api/worker/machine", workerHeaders(red.Token), nil, nil); rec.Code != 200 {
		t.Fatalf("red token after blue removal = %d %s", rec.Code, rec.Body)
	}
	if !re.store.ConnectionActive(redConn) || re.store.ConnectionActive(blueConn) {
		t.Fatal("removing blue changed red's connection or left blue's active")
	}

	// Rejoining from Blue restores Blue's registration only; Red's live
	// registration in Red is never revealed or taken.
	_, again := re.pair(t, re.bob, re.blue, "")
	if back := re.join(t, again, sharedFingerprint, 201); back.MachineID != blue.MachineID || !back.Restored {
		t.Fatalf("blue rejoin = %+v", back)
	}
	_, redAgain := re.pair(t, re.alice, re.red, "")
	var refused errOut
	h := workerHeaders("")
	h[workerchan.FingerprintHeader] = sharedFingerprint
	if rec := privateRaw(t, re.h, "POST", "/api/worker/join", h, map[string]any{"code": redAgain}, &refused); rec.Code != 409 || refused.Code != "machine_active" {
		t.Fatalf("red collision = %d %+v", rec.Code, refused)
	}
	if back := re.join(t, redAgain, "", 201); back.MachineID == red.MachineID {
		t.Fatalf("refused code was consumed or reused red: %+v", back)
	}
}

// Machine grantees add connections but never replace, disconnect, forget
// or remove; connection-only grantees get no setup; the owner does all.
func TestTeamsSetupAuthority(t *testing.T) {
	se := newSharingEnv(t)
	ctx := t.Context()
	conn := se.store.ActiveID(db.LocalMachine, "t3")
	ports := machine.NewStorePorts(se.store.OnMachine(db.LocalMachine), testHarnesses)
	if err := ports.SetConnectionIdentity(ctx, conn, "t3-local", "T3"); err != nil {
		t.Fatal(err)
	}
	// Carol holds machine 1 through its migrated team grant.
	settings := `{"url":"http://localhost:4000"}`
	se.code(t, call{method: "PUT", path: "/api/harnesses/t3/settings", body: settings, cookie: se.carol}, 403, "owner_required")
	se.code(t, call{method: "POST", path: "/api/harnesses/t3/actions/auto-pair", body: `{}`, cookie: se.carol}, 403, "owner_required")
	se.code(t, call{method: "DELETE", path: fmt.Sprintf("/api/connections/%d", conn), cookie: se.carol}, 403, "resource_forbidden")
	// The owner passes authority and reaches the connector (which asks to
	// disconnect before re-pairing another T3).
	se.do(t, call{method: "PUT", path: "/api/harnesses/t3/settings", body: settings, cookie: se.owner}, 409, nil)

	// A connection-only grantee gets no setup on Alice's machine.
	m := fmt.Sprintf("/api/machines/%d", se.machine)
	se.do(t, call{method: "PUT", path: fmt.Sprintf("/api/connections/%d/grants", se.c1), body: fmt.Sprintf(`{"subject":{"kind":"member","userId":%d}}`, se.bobID), cookie: se.alice}, 201, nil)
	se.code(t, call{method: "PUT", path: m + "/harnesses/codex/settings", body: `{}`, cookie: se.bob}, 403, "resource_forbidden")
	se.code(t, call{method: "DELETE", path: m + "/harnesses/codex/connection", cookie: se.bob}, 403, "resource_forbidden")
	se.code(t, call{method: "DELETE", path: fmt.Sprintf("/api/connections/%d", se.c1), cookie: se.bob}, 403, "resource_forbidden")
	se.code(t, call{method: "DELETE", path: m, cookie: se.bob}, 403, "resource_forbidden")

	// Without a configured connection of the kind, a grantee may add one.
	if err := ports.SetConnectionIdentity(ctx, conn, "", "T3"); err != nil && !strings.Contains(err.Error(), "identity") {
		t.Fatal(err)
	} else if err == nil {
		se.do(t, call{method: "PUT", path: "/api/harnesses/t3/settings", body: settings, cookie: se.carol}, 200, nil)
	}
}

// A Teams machine agent names only its own registration's sessions as
// caller or source; legacy servers keep cross-machine provenance.
func TestTeamsGatewayProvenance(t *testing.T) {
	re := newRegistrationsEnv(t)
	ctx := t.Context()
	_, code := re.pair(t, re.alice, re.red, "")
	j := re.join(t, code, "", 201)
	sw, err := re.store.SwitchInstance(ctx, j.MachineID, harness.Descriptor{Kind: "codex", Name: "Codex"}, "codex-home", "Codex", 0)
	own := mustValue(t, sw, err).New
	p, err := re.store.InsertProject(ctx, db.Project{Title: "Gateway"})
	p = mustValue(t, p, err)
	var task struct{ ID int64 }
	if code := re.gw(t, j.Token, "POST", "/api/tasks", map[string]any{"projectId": p.ID, "title": "via gateway"}, nil, &task); code != 201 {
		t.Fatalf("create = %d", code)
	}
	note := func(conn int64, id string) (int, errOut) {
		var out errOut
		code := re.gw(t, j.Token, "POST", fmt.Sprintf("/api/tasks/%d/journal", task.ID),
			map[string]any{"text": "n", "requestId": id, "sourceSession": map[string]any{"connectionId": conn, "externalSessionId": "agent-1"}}, nil, &out)
		return code, out
	}
	if got, out := note(db.LocalMachine, "foreign"); got != 403 || out.Code != "session_forbidden" {
		t.Fatalf("foreign source session = %d %+v", got, out)
	}
	if got, _ := note(own, "own"); got != 201 {
		t.Fatalf("own source session = %d", got)
	}
	caller := map[string]string{"Stage-Caller-Session": fmt.Sprintf("%d:agent-1", db.LocalMachine)}
	var refused errOut
	if got := re.gw(t, j.Token, "GET", fmt.Sprintf("/api/tasks/%d", task.ID), nil, caller, &refused); got != 403 || refused.Code != "session_forbidden" {
		t.Fatalf("foreign caller = %d %+v", got, refused)
	}
	caller["Stage-Caller-Session"] = fmt.Sprintf("%d:agent-1", own)
	if got := re.gw(t, j.Token, "GET", fmt.Sprintf("/api/tasks/%d", task.ID), nil, caller, nil); got != 200 {
		t.Fatalf("own caller = %d", got)
	}
}
