package api_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/machine"
	"github.com/flexdinesh/stage/server/internal/rollout"
	"github.com/flexdinesh/stage/server/internal/t3"
)

// startEnv is a sharingEnv whose local machine (T3 on dbtest.T3Connection,
// launching through the fake) Alice owns too, with its team grant revoked:
// Bob holds a machine grant, Dan a grant on the T3 connection only, Carol
// and the team admin nothing. sibling is a second connection on the same
// machine.
type startEnv struct {
	*sharingEnv
	dan           string
	danID         int64
	danGrant      int64
	sibling       int64
	ws, sibWS     string
	root, sibRoot string
}

func newStartEnv(t *testing.T) *startEnv {
	t.Helper()
	ctx := t.Context()
	se := &startEnv{sharingEnv: newSharingEnv(t)}
	dan := se.member(t, se.owner, fmt.Sprintf("/api/teams/%d/invitations", se.def), "dan@example.test", "member")
	se.dan, se.danID = dan.Token.Reveal(), dan.Account.ID
	if err := se.store.WriteResources(ctx, func(tx db.ResourceTx) error {
		return tx.Scopes().SetRegistration(ctx, db.LocalMachine, se.def, se.aliceID)
	}); err != nil {
		t.Fatal(err)
	}
	machineGrants := fmt.Sprintf("/api/machines/%d/grants", db.LocalMachine)
	var grants struct{ Grants []struct{ ID int64 } }
	se.do(t, call{method: "GET", path: machineGrants, cookie: se.alice}, 200, &grants)
	for _, g := range grants.Grants {
		se.do(t, call{method: "DELETE", path: fmt.Sprintf("%s/%d", machineGrants, g.ID), cookie: se.alice}, 200, nil)
	}
	sw, err := se.store.SwitchInstance(ctx, db.LocalMachine, harness.Descriptor{Kind: "opencode", Name: "OpenCode"}, "opencode-local", "Sibling OpenCode", 0)
	se.sibling = mustValue(t, sw, err).New
	// The sibling launches through the same fake, so launch counts cover it.
	m, ok := se.engine.Connections.Machines().Get(db.LocalMachine)
	local, isLocal := m.(*machine.Local)
	if !ok || !isLocal {
		t.Fatal("no local machine")
	}
	local.Install(se.sibling, se.sibling, t3.NewAdapter(se.t3))

	se.root, se.sibRoot = "/private/alice/startable", "/private/alice/sibling"
	ext := se.fake.AddProject("Startable", se.root)
	if _, err := se.store.RefreshWorkspaces(ctx, dbtest.T3Connection, []execution.WorkspaceInfo{{ID: ext.ID, Title: "Startable", WorkspaceRoot: se.root}}); err != nil {
		t.Fatal(err)
	}
	if _, err := se.store.RefreshWorkspaces(ctx, se.sibling, []execution.WorkspaceInfo{{ID: "sib", Title: "Sibling", WorkspaceRoot: se.sibRoot}}); err != nil {
		t.Fatal(err)
	}
	se.ws = db.WorkspaceID(dbtest.T3Connection, ext.ID, se.root)
	se.sibWS = db.WorkspaceID(se.sibling, "sib", se.sibRoot)

	se.do(t, call{method: "PUT", path: machineGrants, body: fmt.Sprintf(`{"subject":{"kind":"member","userId":%d}}`, se.bobID), cookie: se.alice}, 201, nil)
	var g struct{ ID int64 }
	se.do(t, call{method: "PUT", path: fmt.Sprintf("/api/connections/%d/grants", dbtest.T3Connection),
		body: fmt.Sprintf(`{"subject":{"kind":"member","userId":%d}}`, se.danID), cookie: se.alice}, 201, &g)
	se.danGrant = g.ID
	return se
}

// task creates a task on connection/workspace as cookie; extra is appended
// to the JSON body.
func (se *startEnv) task(t *testing.T, cookie string, connection int64, workspace, extra string) int64 {
	t.Helper()
	var out struct{ ID int64 }
	se.do(t, call{method: "POST", path: "/api/tasks", cookie: cookie,
		body: fmt.Sprintf(`{"connectionId":%d,"workspaceId":%q,"title":"t","prompt":"p"%s}`, connection, workspace, extra)}, 201, &out)
	return out.ID
}

func (se *startEnv) launches() int { return len(se.t3.launchRequestIDs()) }

func startPath(id int64) string { return fmt.Sprintf("/api/tasks/%d/start", id) }

// eligibility is the task's startEligibility as c's caller reads it.
func (se *startEnv) eligibility(t *testing.T, c call, id int64) map[string]any {
	t.Helper()
	c.method, c.path = "GET", fmt.Sprintf("/api/tasks/%d", id)
	got, _ := se.do(t, c, 200, nil)["startEligibility"].(map[string]any)
	return got
}

func (se *startEnv) wantEligibility(t *testing.T, c call, id int64, allowed bool, reason string) {
	t.Helper()
	got := se.eligibility(t, c, id)
	if got == nil || got["allowed"] != allowed || (reason == "" && got["reason"] != nil) || (reason != "" && got["reason"] != reason) {
		t.Fatalf("task %d startEligibility = %v, want allowed=%v reason=%q", id, got, allowed, reason)
	}
}

// denied asserts c is the generic destination refusal: 403
// destination_unavailable naming nothing of the destination.
func (se *startEnv) denied(t *testing.T, c call) {
	t.Helper()
	body := se.do(t, c, 403, nil)
	if body["code"] != db.StartDestinationUnavailable {
		t.Fatalf("%s %s: code %v, want %s", c.method, c.path, body["code"], db.StartDestinationUnavailable)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	se.noLeak(t, string(raw))
}

func (se *startEnv) noLeak(t *testing.T, s string) {
	t.Helper()
	for _, secret := range []string{se.root, se.sibRoot, "/private/", "Sibling OpenCode", "alice-laptop", "OpenCode", "Codex", "Startable"} {
		if strings.Contains(s, secret) {
			t.Fatalf("refusal leaks %q: %s", secret, s)
		}
	}
}

// The owner, a whole-machine grantee and a connection-only grantee start
// at the T3 destination, and each start reaches the adapter.
func TestTeamsStartAtUsableDestination(t *testing.T) {
	se := newStartEnv(t)
	for _, who := range []struct{ name, cookie string }{{"alice", se.alice}, {"bob", se.bob}, {"dan", se.dan}} {
		id := se.task(t, se.alice, dbtest.T3Connection, se.ws, "")
		se.wantEligibility(t, call{cookie: who.cookie}, id, true, "")
		before := se.launches()
		got := se.do(t, call{method: "POST", path: startPath(id), cookie: who.cookie}, 200, nil)
		if got["state"] != "running" {
			t.Fatalf("%s start: state %v", who.name, got["state"])
		}
		if e, _ := got["startEligibility"].(map[string]any); e == nil || e["allowed"] != true {
			t.Fatalf("%s start: startEligibility %v", who.name, got["startEligibility"])
		}
		if n := se.launches() - before; n != 1 {
			t.Fatalf("%s start: %d launches, want 1", who.name, n)
		}
	}
}

// Without a use of the task's connection, a start is refused before any
// adapter call: a member without a grant, the team admin and a connection
// grantee on the sibling connection. A task without a connection needs a
// destination.
func TestTeamsStartDeniedDestination(t *testing.T) {
	se := newStartEnv(t)
	t3Task := se.task(t, se.alice, dbtest.T3Connection, se.ws, "")
	sibTask := se.task(t, se.alice, se.sibling, se.sibWS, "")

	before := se.launches()
	for _, c := range []struct {
		cookie string
		task   int64
	}{
		{se.carol, t3Task}, {se.owner, t3Task}, {se.dan, sibTask}, {se.carol, sibTask},
	} {
		se.denied(t, call{method: "POST", path: startPath(c.task), cookie: c.cookie})
		se.wantEligibility(t, call{cookie: c.cookie}, c.task, false, db.StartDestinationUnavailable)
	}
	if n := se.launches() - before; n != 0 {
		t.Fatalf("refused starts reached the adapter %d times", n)
	}
	// The machine grant covers the sibling; Dan's grant still covers T3.
	se.wantEligibility(t, call{cookie: se.bob}, sibTask, true, "")
	se.wantEligibility(t, call{cookie: se.dan}, t3Task, true, "")
	for _, s := range []string{fmt.Sprint(t3Task), fmt.Sprint(sibTask)} {
		if got := se.do(t, call{method: "GET", path: "/api/tasks/" + s, cookie: se.carol}, 200, nil); got["state"] != "backlog" {
			t.Fatalf("refused task %s state %v", s, got["state"])
		}
	}

	// No connection: the destination is required, for everyone.
	var bare struct{ ID, ProjectID int64 }
	var planned struct{ ProjectID int64 }
	se.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", t3Task), cookie: se.alice}, 200, &planned)
	se.do(t, call{method: "POST", path: "/api/tasks", cookie: se.alice,
		body: fmt.Sprintf(`{"projectId":%d,"title":"bare","prompt":"p"}`, planned.ProjectID)}, 201, &bare)
	for _, cookie := range []string{se.alice, se.carol} {
		se.wantEligibility(t, call{cookie: cookie}, bare.ID, false, db.StartDestinationRequired)
	}
	if got := se.do(t, call{method: "POST", path: startPath(bare.ID), cookie: se.alice}, 409, nil); got["code"] != db.StartDestinationRequired {
		t.Fatalf("start without a destination = %v", got)
	}
	if n := se.launches() - before; n != 0 {
		t.Fatalf("refused starts reached the adapter %d times", n)
	}
}

// A connection serves only its own team's work, even for its machine
// owner: Alice, a member of Red too, holds Red work pinned to her default
// team T3 connection.
func TestTeamsStartOtherTeamDestination(t *testing.T) {
	se := newStartEnv(t)
	var red struct{ ID int64 }
	se.do(t, call{method: "POST", path: "/api/admin/teams", body: `{"name":"Red"}`, cookie: se.owner}, 201, &red)
	ada := se.member(t, se.owner, fmt.Sprintf("/api/admin/teams/%d/first-admin-invitations", red.ID), "ada@example.test", "").Token.Reveal()
	var issued struct{ URL string }
	se.do(t, call{method: "POST", path: fmt.Sprintf("/api/teams/%d/invitations", red.ID), body: `{"email":"alice@example.test","role":"member"}`,
		cookie: ada}, 201, &issued)
	se.do(t, call{method: "POST", path: "/api/auth/invite/accept", body: fmt.Sprintf(`{"token":%q}`, notificationToken(t, issued.URL)), cookie: se.alice}, 200, nil)
	inRed := [][2]string{team(red.ID)}
	var project, planned struct{ ID int64 }
	se.do(t, call{method: "POST", path: "/api/projects", body: `{"title":"Red work"}`, cookie: se.alice, headers: inRed}, 201, &project)
	// The API refuses to plan it (another team's connection is absent);
	// the store holds such a row anyway, as a legacy or raced write would.
	se.do(t, call{method: "POST", path: "/api/tasks", cookie: se.alice, headers: inRed,
		body: fmt.Sprintf(`{"projectId":%d,"connectionId":%d,"workspaceId":%q,"title":"t","prompt":"p"}`, project.ID, dbtest.T3Connection, se.ws)}, 404, nil)
	se.do(t, call{method: "POST", path: "/api/tasks", cookie: se.alice, headers: inRed,
		body: fmt.Sprintf(`{"projectId":%d,"title":"t","prompt":"p"}`, project.ID)}, 201, &planned)
	_, err := se.store.UpdateTask(t.Context(), planned.ID, db.TaskPatch{
		ConnectionID: db.Optional[int64]{Set: true, V: dbtest.T3Connection}, WorkspaceID: db.Optional[string]{Set: true, V: se.ws},
		ExecutionConfig: db.Optional[execution.Config]{Set: true}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []call{{cookie: se.alice, headers: inRed}, {cookie: ada}} {
		c.method, c.path = "POST", startPath(planned.ID)
		se.denied(t, c)
		se.wantEligibility(t, c, planned.ID, false, db.StartDestinationUnavailable)
	}
	if n := se.launches(); n != 0 {
		t.Fatalf("other team starts reached the adapter %d times", n)
	}
}

// Private work answers as absent to another member's start, grant or not.
func TestTeamsStartPrivateWork(t *testing.T) {
	se := newStartEnv(t)
	secret := se.task(t, se.alice, dbtest.T3Connection, se.ws, `,"visibility":"private"`)
	for _, cookie := range []string{se.bob, se.dan, se.carol} {
		se.do(t, call{method: "POST", path: startPath(secret), cookie: cookie}, 404, nil)
	}
	if n := se.launches(); n != 0 {
		t.Fatalf("hidden starts reached the adapter %d times", n)
	}
	se.do(t, call{method: "POST", path: startPath(secret), cookie: se.alice}, 200, nil)
}

// Save and start without a use of the destination saves the task and
// records the generic refusal; nothing launches.
func TestTeamsStartCreateBlocked(t *testing.T) {
	se := newStartEnv(t)
	var got struct {
		ID        int64
		State     string
		LastError *string
	}
	body := fmt.Sprintf(`{"connectionId":%d,"workspaceId":%q,"title":"t","prompt":"p","start":true}`, dbtest.T3Connection, se.ws)
	raw := se.do(t, call{method: "POST", path: "/api/tasks", cookie: se.carol, body: body}, 201, &got)
	if got.State != "backlog" || got.LastError == nil || *got.LastError != db.ErrStartDenied.Error() {
		t.Fatalf("save and start refused = %+v", got)
	}
	if e, _ := raw["startEligibility"].(map[string]any); e == nil || e["allowed"] != false || e["reason"] != db.StartDestinationUnavailable {
		t.Fatalf("save and start refused: startEligibility %v", raw["startEligibility"])
	}
	var detail struct {
		Events []struct{ Detail string }
	}
	se.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", got.ID), cookie: se.carol}, 200, &detail)
	blocked := false
	for _, e := range detail.Events {
		if e.Detail == "Launch blocked: "+db.ErrStartDenied.Error() {
			blocked = true
		}
		se.noLeak(t, e.Detail)
	}
	if !blocked {
		t.Fatalf("no blocked launch event: %+v", detail.Events)
	}
	if n := se.launches(); n != 0 {
		t.Fatalf("refused save and start reached the adapter %d times", n)
	}
}

// A tree start launches the members the caller may start and reports the
// rest, without launching them.
func TestTeamsStartTreePartial(t *testing.T) {
	se := newStartEnv(t)
	t3Task := se.task(t, se.alice, dbtest.T3Connection, se.ws, "")
	sibTask := se.task(t, se.alice, se.sibling, se.sibWS, "")
	var tree struct{ ID int64 }
	se.do(t, call{method: "POST", path: "/api/trees", cookie: se.alice,
		body: fmt.Sprintf(`{"title":"mixed","tasks":[{"taskId":%d},{"taskId":%d}]}`, t3Task, sibTask)}, 201, &tree)
	var out struct {
		Started []struct{ ID int64 }
		Errors  []struct {
			TaskID int64
			Error  string
		}
	}
	raw := se.do(t, call{method: "POST", path: fmt.Sprintf("/api/trees/%d/start", tree.ID), cookie: se.dan}, 200, &out)
	if len(out.Started) != 1 || out.Started[0].ID != t3Task || len(out.Errors) != 1 || out.Errors[0].TaskID != sibTask {
		t.Fatalf("tree start = %+v", out)
	}
	if out.Errors[0].Error != db.ErrStartDenied.Error() {
		t.Fatalf("tree start error = %q", out.Errors[0].Error)
	}
	b, err := json.Marshal(raw["errors"])
	se.noLeak(t, string(mustValue(t, b, err)))
	if n := se.launches(); n != 1 {
		t.Fatalf("tree start launched %d, want 1", n)
	}
	if got := se.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", sibTask), cookie: se.dan}, 200, nil); got["state"] != "backlog" {
		t.Fatalf("refused member state %v", got["state"])
	}
}

// A retry after a failed launch rechecks the destination: it starts while
// the grant stands and is refused, with no launch, once it is revoked.
func TestTeamsStartRestartAndRevocation(t *testing.T) {
	se := newStartEnv(t)
	retried := se.task(t, se.alice, dbtest.T3Connection, se.ws, "")
	stranded := se.task(t, se.alice, dbtest.T3Connection, se.ws, "")
	se.t3.failLaunch.Store(true)
	se.do(t, call{method: "POST", path: startPath(retried), cookie: se.dan}, 502, nil)
	se.do(t, call{method: "POST", path: startPath(stranded), cookie: se.dan}, 502, nil)
	se.t3.failLaunch.Store(false)
	if got := se.do(t, call{method: "POST", path: startPath(retried), cookie: se.dan}, 200, nil); got["state"] != "running" || got["launchAttempt"] != float64(2) {
		t.Fatalf("retry = %v attempt %v", got["state"], got["launchAttempt"])
	}
	before := se.launches()

	// Dan has a run on the connection: the revocation names a disposition.
	path := fmt.Sprintf("/api/connections/%d/grants/%d", dbtest.T3Connection, se.danGrant)
	se.code(t, call{method: "DELETE", path: path, cookie: se.alice}, 409, "revocation_disposition_required")
	var impact struct{ ImpactRevision string }
	se.do(t, call{method: "GET", path: path + "/impact", cookie: se.alice}, 200, &impact)
	se.do(t, call{method: "DELETE", path: path, body: fmt.Sprintf(`{"disposition":"finish","impactRevision":%q}`, impact.ImpactRevision), cookie: se.alice}, 200, nil)
	se.denied(t, call{method: "POST", path: startPath(stranded), cookie: se.dan})
	se.wantEligibility(t, call{cookie: se.dan}, stranded, false, db.StartDestinationUnavailable)
	if n := se.launches() - before; n != 0 {
		t.Fatalf("revoked retry reached the adapter %d times", n)
	}
	if got := se.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", stranded), cookie: se.dan}, 200, nil); got["state"] != "backlog" || got["launchAttempt"] != float64(1) {
		t.Fatalf("revoked retry = %v attempt %v", got["state"], got["launchAttempt"])
	}
	// The machine grantee still starts it.
	se.do(t, call{method: "POST", path: startPath(stranded), cookie: se.bob}, 200, nil)
}

// An agent claims visible work without any destination grant: by ID,
// claim-next and create-and-claim.
func TestTeamsStartAgentClaimsNeedNoGrant(t *testing.T) {
	se := newStartEnv(t)
	byID := se.task(t, se.alice, dbtest.T3Connection, se.ws, `,"runBy":"agent"`)
	var cred struct{ Token string }
	se.do(t, call{method: "POST", path: "/api/account/agent-credential", body: fmt.Sprintf(`{"teamId":%d}`, se.def), cookie: se.carol}, 200, &cred)
	agent := func(path, body string, caller string) call {
		return call{method: "POST", path: path, body: body, bearer: cred.Token, headers: [][2]string{{agentctx.CallerHeader, "1:" + caller}}}
	}
	var claimed struct {
		Task struct {
			ID    int64
			State string
		}
	}
	se.do(t, agent(fmt.Sprintf("/api/tasks/%d/claim", byID), "", "carol-a"), 201, &claimed)
	if claimed.Task.ID != byID || claimed.Task.State != "running" {
		t.Fatalf("claim = %+v", claimed)
	}
	next := se.task(t, se.alice, dbtest.T3Connection, se.ws, `,"runBy":"agent"`)
	se.do(t, agent("/api/tasks/claim-next", `{"project":"all"}`, "carol-b"), 201, &claimed)
	if claimed.Task.ID != next {
		t.Fatalf("claim-next took %d, want %d", claimed.Task.ID, next)
	}
	body := fmt.Sprintf(`{"connectionId":%d,"workspaceId":%q,"title":"mine","prompt":"p","claim":true}`, dbtest.T3Connection, se.ws)
	se.do(t, agent("/api/tasks", body, "carol-c"), 201, &claimed)
	if claimed.Task.State != "running" {
		t.Fatalf("create and claim = %+v", claimed)
	}
	if n := se.launches(); n != 0 {
		t.Fatalf("claims launched %d sessions", n)
	}
}

type bearerTransport struct {
	http.RoundTripper
	token string
}

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return b.RoundTripper.RoundTrip(r)
}

// An agent credential starts with its account's destination rights, over
// REST, the CLI client and HTTP MCP: Dan's agent starts at T3, Carol's
// agent gets the generic refusal and nothing launches.
func TestTeamsStartAgentCredential(t *testing.T) {
	se := newStartEnv(t)
	credential := func(cookie string) string {
		var cred struct{ Token string }
		se.do(t, call{method: "POST", path: "/api/account/agent-credential", body: fmt.Sprintf(`{"teamId":%d}`, se.def), cookie: cookie}, 200, &cred)
		return cred.Token
	}
	dan, carol := credential(se.dan), credential(se.carol)
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	mux.Handle("/mcp", se.deps.Access.MCP(agenttools.HTTPHandler(&agenttools.Ops{Client: client.NewInProcess(se.h, srv.URL)})))
	mux.Handle("/", se.h)

	// REST.
	rest := se.task(t, se.alice, dbtest.T3Connection, se.ws, "")
	se.wantEligibility(t, call{bearer: dan}, rest, true, "")
	se.wantEligibility(t, call{bearer: carol}, rest, false, db.StartDestinationUnavailable)
	se.denied(t, call{method: "POST", path: startPath(rest), bearer: carol})
	if n := se.launches(); n != 0 {
		t.Fatalf("refused agent start launched %d", n)
	}
	se.do(t, call{method: "POST", path: startPath(rest), bearer: dan}, 200, nil)
	if n := se.launches(); n != 1 {
		t.Fatalf("agent start launched %d, want 1", n)
	}

	// CLI client.
	cli := func(token string) *client.Client {
		c := client.New(srv.URL)
		c.HTTP.Transport = bearerTransport{http.DefaultTransport, token}
		return c
	}
	viaCLI := se.task(t, se.alice, dbtest.T3Connection, se.ws, "")
	_, err := cli(carol).StartTask(t.Context(), viaCLI)
	var apiErr *client.Error
	if !errors.As(err, &apiErr) || apiErr.Status != 403 || apiErr.Code != db.StartDestinationUnavailable {
		t.Fatalf("CLI refused start err = %v", err)
	}
	se.noLeak(t, apiErr.Msg)
	if n := se.launches(); n != 1 {
		t.Fatalf("refused CLI start launched")
	}
	started, err := cli(dan).StartTask(t.Context(), viaCLI)
	if err != nil || started.State != "running" {
		t.Fatalf("CLI start = %+v %v", started, err)
	}
	if n := se.launches(); n != 2 {
		t.Fatalf("CLI start launched %d, want 2 total", n)
	}

	// HTTP MCP start_task.
	viaMCP := se.task(t, se.alice, dbtest.T3Connection, se.ws, "")
	session := func(token string) *mcp.ClientSession {
		h := &http.Client{Transport: bearerTransport{http.DefaultTransport, token}}
		s, err := mcp.NewClient(&mcp.Implementation{Name: "start-test", Version: "1"}, nil).Connect(t.Context(),
			&mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp", HTTPClient: h, DisableStandaloneSSE: true}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s
	}
	res, err := session(carol).CallTool(t.Context(), &mcp.CallToolParams{Name: "start_task", Arguments: map[string]any{"id": viaMCP}})
	if err != nil || !res.IsError {
		t.Fatalf("MCP refused start = %+v %v", res, err)
	}
	text := toolText(res)
	if !strings.Contains(text, "cannot start on its destination") {
		t.Fatalf("MCP refusal = %q", text)
	}
	se.noLeak(t, text)
	if n := se.launches(); n != 2 {
		t.Fatalf("refused MCP start launched")
	}
	res, err = session(dan).CallTool(t.Context(), &mcp.CallToolParams{Name: "start_task", Arguments: map[string]any{"id": viaMCP}})
	if err != nil || res.IsError {
		t.Fatalf("MCP start = %q %v", toolText(res), err)
	}
	if n := se.launches(); n != 3 {
		t.Fatalf("MCP start launched %d, want 3 total", n)
	}
}

func toolText(res *mcp.CallToolResult) string {
	if res == nil {
		return ""
	}
	var b strings.Builder
	for _, c := range res.Content {
		if text, ok := c.(*mcp.TextContent); ok {
			b.WriteString(text.Text)
		}
	}
	return b.String()
}

// A legacy server keeps its start contract: no startEligibility, and the
// start launches as before.
func TestTeamsStartLegacyUnchanged(t *testing.T) {
	te := newTeamsEnv(t, rollout.Teams{})
	owner := te.owner.Token.Reveal()
	root := "/w/legacy"
	ext := te.fake.AddProject("Legacy", root)
	if _, err := te.store.RefreshWorkspaces(t.Context(), dbtest.T3Connection, []execution.WorkspaceInfo{{ID: ext.ID, Title: "Legacy", WorkspaceRoot: root}}); err != nil {
		t.Fatal(err)
	}
	created := te.do(t, call{method: "POST", path: "/api/tasks", cookie: owner,
		body: fmt.Sprintf(`{"connectionId":%d,"workspaceId":%q,"title":"t","prompt":"p"}`, dbtest.T3Connection, db.WorkspaceID(dbtest.T3Connection, ext.ID, root))}, 201, nil)
	id := int64(created["id"].(float64))
	got := te.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", id), cookie: owner}, 200, nil)
	for name, body := range map[string]map[string]any{"create": created, "get": got} {
		if _, ok := body["startEligibility"]; ok {
			t.Fatalf("legacy %s response has startEligibility", name)
		}
	}
	started := te.do(t, call{method: "POST", path: startPath(id), cookie: owner}, 200, nil)
	if _, ok := started["startEligibility"]; ok || started["state"] != "running" {
		t.Fatalf("legacy start = %v eligibility %v", started["state"], started["startEligibility"])
	}
	if n := len(te.t3.launchRequestIDs()); n != 1 {
		t.Fatalf("legacy start launched %d", n)
	}
}
