package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/principal"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// Teams v1 agent credentials on private agent sockets (#902, docs/api.md
// "Team selection"): the credential travels in principal.AgentCredentialHeader
// beside the socket's machine proof and acts for its account in its bound
// team, which must be the machine's registration team.

// agentCredential issues cookie's agent credential for team.
func (te *teamsEnv) agentCredential(t *testing.T, cookie string, team int64) string {
	t.Helper()
	var cred struct {
		Token  string
		TeamID int64
		UserID int64
	}
	te.do(t, call{method: "POST", path: "/api/account/agent-credential", body: fmt.Sprintf(`{"teamId":%d}`, team), cookie: cookie}, 200, &cred)
	if cred.TeamID != team || cred.UserID == 0 {
		t.Fatalf("issued credential binding %+v", cred)
	}
	return cred.Token
}

// localAgent sends a request on the owner-private agent socket.
func localAgent(t *testing.T, access *api.Access, h http.Handler, method, path, body string, headers map[string][]string, out any) (int, errOut) {
	t.Helper()
	req := httptest.NewRequest(method, "http://stage"+path, strings.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.UnixAddr{Name: "agent.sock", Net: "unix"}))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, vs := range headers {
		req.Header[http.CanonicalHeaderKey(k)] = vs
	}
	rec := httptest.NewRecorder()
	access.LocalAgent(h).ServeHTTP(rec, req)
	var e errOut
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	if out != nil && rec.Code < 300 {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: %s", method, path, rec.Body)
		}
	}
	return rec.Code, e
}

func withCredential(token string, caller string) map[string][]string {
	h := map[string][]string{agentctx.CallerHeader: {"1:" + caller}}
	if token != "" {
		h[principal.AgentCredentialHeader] = []string{token}
	}
	return h
}

// On the owner-private agent socket, Carol's credential (no destination
// grant) claims visible work while the same agent's direct start is denied,
// exactly as over the product address; a machine-only call keeps Team work
// only; bad, repeated, revoked credentials are refused, never downgraded.
func TestTeamsAgentSocketCredential(t *testing.T) {
	se := newStartEnv(t)
	access := se.deps.Access
	carol := se.agentCredential(t, se.carol, se.def)

	var status map[string]any
	if code, _ := localAgent(t, access, se.h, "GET", "/api/auth/status", "", nil, &status); code != 200 || status["agentOnly"] != true || status["agentCredentials"] != true {
		t.Fatalf("agent socket status = %d %v", code, status)
	}

	claimable := se.task(t, se.alice, dbtest.T3Connection, se.ws, `,"runBy":"agent"`)
	var claimed struct{ Task struct{ ID int64 } }
	if code, e := localAgent(t, access, se.h, "POST", fmt.Sprintf("/api/tasks/%d/claim", claimable), "", withCredential(carol, "carol-sock"), &claimed); code != 201 || claimed.Task.ID != claimable {
		t.Fatalf("socket claim = %d %+v", code, e)
	}
	startable := se.task(t, se.alice, dbtest.T3Connection, se.ws, "")
	if code, e := localAgent(t, access, se.h, "POST", startPath(startable), "", withCredential(carol, "carol-sock"), nil); code != 403 || e.Code != db.StartDestinationUnavailable {
		t.Fatalf("socket start = %d %+v", code, e)
	}
	se.denied(t, call{method: "POST", path: startPath(startable), bearer: carol})
	if n := se.launches(); n != 0 {
		t.Fatalf("refused starts launched %d", n)
	}

	// Private work: only the owner's agent sees it; the machine alone does not.
	secret := se.task(t, se.alice, dbtest.T3Connection, se.ws, `,"visibility":"private"`)
	path := fmt.Sprintf("/api/tasks/%d", secret)
	if code, _ := localAgent(t, access, se.h, "GET", path, "", nil, nil); code != 404 {
		t.Fatalf("machine-only private read = %d", code)
	}
	if code, _ := localAgent(t, access, se.h, "GET", path, "", withCredential(carol, "carol-sock"), nil); code != 404 {
		t.Fatalf("another member's agent read private work = %d", code)
	}
	alice := se.agentCredential(t, se.alice, se.def)
	if code, e := localAgent(t, access, se.h, "GET", path, "", withCredential(alice, "alice-sock"), nil); code != 200 {
		t.Fatalf("owner's agent private read = %d %+v", code, e)
	}

	for name, h := range map[string]map[string][]string{
		"invalid":  {principal.AgentCredentialHeader: {principal.AgentTokenPrefix + "AAAA"}},
		"unscoped": {principal.AgentCredentialHeader: {strings.TrimPrefix(alice, principal.AgentTokenPrefix)}},
		"repeated": {principal.AgentCredentialHeader: {alice, alice}},
	} {
		if code, e := localAgent(t, access, se.h, "GET", path, "", h, nil); code != 401 || e.Code != "authentication_required" {
			t.Fatalf("%s credential = %d %+v", name, code, e)
		}
	}
	if code, e := localAgent(t, access, se.h, "GET", path, "", map[string][]string{"Authorization": {"Bearer " + alice}}, nil); code != 403 || e.Code != "private_agent_required" {
		t.Fatalf("Authorization on the agent socket = %d %+v", code, e)
	}
	se.do(t, call{method: "DELETE", path: "/api/account/agent-credential", body: fmt.Sprintf(`{"teamId":%d}`, se.def), cookie: se.alice}, 204, nil)
	if code, _ := localAgent(t, access, se.h, "GET", path, "", withCredential(alice, "alice-sock"), nil); code != 401 {
		t.Fatalf("revoked credential on the socket = %d", code)
	}
}

// Through a worker's private gateway the credential needs the machine
// proof too and must be for the registration's team; a spoofed header
// without the private proof is refused.
func TestTeamsGatewayAgentCredential(t *testing.T) {
	re := newRegistrationsEnv(t)
	ctx := t.Context()
	_, code := re.pair(t, re.alice, re.red, "")
	j := re.join(t, code, "", 201)
	p, err := re.store.InsertProject(ctx, db.Project{Title: "Gateway"})
	p = mustValue(t, p, err)
	var secret, shared struct{ ID int64 }
	re.do(t, call{method: "POST", path: "/api/tasks", body: fmt.Sprintf(`{"projectId":%d,"title":"secret","prompt":"p","visibility":"private"}`, p.ID), cookie: re.alice, headers: [][2]string{teamOf(re.red)}}, 201, &secret)
	re.do(t, call{method: "POST", path: "/api/tasks", body: fmt.Sprintf(`{"projectId":%d,"title":"team","prompt":"p"}`, p.ID), cookie: re.alice, headers: [][2]string{teamOf(re.red)}}, 201, &shared)
	aliceRed := re.agentCredential(t, re.alice, re.red)
	bobRed, bobBlue := re.agentCredential(t, re.bob, re.red), re.agentCredential(t, re.bob, re.blue)
	path := fmt.Sprintf("/api/tasks/%d", secret.ID)
	gw := func(cred string, extra map[string]string) (int, errOut) {
		t.Helper()
		h := map[string]string{}
		if cred != "" {
			h[principal.AgentCredentialHeader] = cred
		}
		for k, v := range extra {
			h[k] = v
		}
		var e errOut
		return re.gw(t, j.Token, "GET", path, nil, h, &e), e
	}

	var status map[string]any
	if c := re.gw(t, j.Token, "GET", "/api/auth/status", nil, nil, &status); c != 200 || status["agentCredentials"] != true {
		t.Fatalf("gateway status = %d %v", c, status)
	}
	if c, _ := gw("", nil); c != 404 {
		t.Fatalf("machine-only private read = %d", c)
	}
	if c := re.gw(t, j.Token, "GET", fmt.Sprintf("/api/tasks/%d", shared.ID), nil, nil, nil); c != 200 {
		t.Fatalf("machine-only Team read = %d", c)
	}
	if c, e := gw(aliceRed, nil); c != 200 {
		t.Fatalf("owner's agent through the gateway = %d %+v", c, e)
	}
	if c, _ := gw(bobRed, nil); c != 404 {
		t.Fatalf("another member's agent read private work = %d", c)
	}
	if c, e := gw(bobBlue, nil); c != 403 || e.Code != "agent_credential_team" {
		t.Fatalf("another team's credential = %d %+v", c, e)
	}
	if c, e := gw(aliceRed, map[string]string{api.TeamHeader: fmt.Sprint(re.blue)}); c != 403 || e.Code != "team_forbidden" {
		t.Fatalf("selector for another team = %d %+v", c, e)
	}
	if c, e := gw(principal.AgentTokenPrefix+"forged", nil); c != 401 {
		t.Fatalf("forged credential = %d %+v", c, e)
	}
	// Membership edits reach what the same principal reaches directly: the
	// machine its own workspaces, a credential its account's in the team.
	_, bobCode := re.pair(t, re.bob, re.red, "")
	_, blueCode := re.pair(t, re.bob, re.blue, "")
	edits := map[string]db.GroupEditInput{}
	for owner, machine := range map[string]int64{"alice": j.MachineID, "bob": re.join(t, bobCode, "", 201).MachineID, "blue": re.join(t, blueCode, "", 201).MachineID} {
		sw, err := re.store.SwitchInstance(ctx, machine, harness.Descriptor{Kind: "codex", Name: "Codex"}, "codex-home", "Codex", 0)
		conn, root := mustValue(t, sw, err).New, "/private/"+owner
		if _, err := re.store.RefreshWorkspaces(ctx, conn, []execution.WorkspaceInfo{{ID: owner, Title: owner, WorkspaceRoot: root}}); err != nil {
			t.Fatal(err)
		}
		edits[owner] = db.GroupEditInput{ConnectionID: conn, WorkspaceID: db.WorkspaceID(conn, owner, root), TargetProjectID: &p.ID}
	}
	const membership = "/api/project-groups/membership"
	for _, c := range []struct {
		name, cred string
		want       map[string]int
	}{
		{"machine", "", map[string]int{"alice": 200, "bob": 404, "blue": 404}},
		{"alice's agent", aliceRed, map[string]int{"alice": 200, "bob": 404, "blue": 404}},
		{"bob's agent", bobRed, map[string]int{"alice": 404, "bob": 200, "blue": 404}},
	} {
		for owner, want := range c.want {
			h := map[string]string{}
			if c.cred != "" {
				h[principal.AgentCredentialHeader] = c.cred
				body, err := json.Marshal(edits[owner])
				re.do(t, call{method: "POST", path: membership, body: string(mustValue(t, body, err)), bearer: c.cred}, want, nil)
			}
			if got := re.gw(t, j.Token, "POST", membership, edits[owner], h, nil); got != want {
				t.Errorf("%s moving %s's workspace = %d, want %d", c.name, owner, got, want)
			}
		}
	}
	// Without the private proof nothing is admitted, the credential included.
	h := workerHeaders(j.Token)
	h[principal.AgentCredentialHeader] = aliceRed
	var e errOut
	if rec := privateRaw(t, re.h, "GET", api.GatewayPrefix+path, h, nil, &e); rec.Code != 403 || e.Code != "private_gateway_required" {
		t.Fatalf("no private proof = %d %+v", rec.Code, e)
	}
	// A revoked machine token ends the credential's gateway use too.
	h[workerchan.PrivateGatewayHeader] = workerchan.PrivateGatewayProof(j.Token)
	re.do(t, call{method: "DELETE", path: fmt.Sprintf("/api/machines/%d", j.MachineID), cookie: re.alice, headers: [][2]string{teamOf(re.red)}}, 204, nil)
	if rec := privateRaw(t, re.h, "GET", api.GatewayPrefix+path, h, nil, nil); rec.Code != 401 {
		t.Fatalf("removed machine with a valid credential = %d", rec.Code)
	}
}
