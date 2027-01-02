package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/t3"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type sourced struct {
	ID              int64  `json:"id"`
	SourceMachineID *int64 `json:"sourceMachineId"`
	CreatedBy       int64  `json:"createdBy"`
	SourceSession   *struct {
		ConnectionID      int64  `json:"connectionId"`
		ExternalSessionID string `json:"externalSessionId"`
	} `json:"sourceSession"`
}

// gatewayEnv is an API env whose gateway route also serves MCP, wired as
// serve.go does (the MCP handler serves through the router).
func gatewayEnv(t *testing.T) *env {
	t.Helper()
	var mcpHandler http.Handler
	e := newEnv(t, withPublicURL, func(d *api.Deps) {
		d.MCP = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { mcpHandler.ServeHTTP(w, r) })
	})
	mcpHandler = agenttools.HTTPHandler(&capability.API{Client: client.NewInProcess(e.h, "http://stage")})
	return e
}

// gw sends a request through the gateway route with token.
func (e *env) gw(token, method, path string, body any, out any) *httptest.ResponseRecorder {
	e.t.Helper()
	return raw(e.t, e.h, method, api.GatewayPrefix+path, workerHeaders(token), body, out)
}

func machineIs(got *int64, want int64) bool { return got != nil && *got == want }

// workerConnection connects a harness instance on joined machine id: an
// agent there names only its own connections' sessions (#894).
func (e *env) workerConnection(id int64) int64 {
	e.t.Helper()
	sw, err := e.store.SwitchInstance(e.t.Context(), id, harness.Descriptor{Kind: "codex", Name: "Codex"}, "codex-1", "Codex", 0)
	return mustValue(e.t, sw, err).New
}

func TestWorkerGatewayRecordsForwardingMachine(t *testing.T) {
	e := gatewayEnv(t)
	j := e.join("laptop")
	laptop := e.workerConnection(j.MachineID)
	p := e.project("/w/gw")

	var created sourced
	if rec := e.gw(j.Token, "POST", "/api/tasks", e.taskBody(p.ID, "via gateway", map[string]any{"prompt": "p"}), &created); rec.Code != 201 {
		t.Fatalf("create task: %d %s", rec.Code, rec.Body)
	}
	if !machineIs(created.SourceMachineID, j.MachineID) || created.CreatedBy != 1 {
		t.Fatalf("created task %+v, want source machine %d and the default user", created, j.MachineID)
	}
	var note sourced
	body := map[string]any{"text": "from the laptop", "requestId": "gw-1", "sourceSession": map[string]any{"connectionId": laptop, "externalSessionId": "agent-1"}}
	if rec := e.gw(j.Token, "POST", fmt.Sprintf("/api/tasks/%d/journal", created.ID), body, &note); rec.Code != 201 {
		t.Fatalf("append note: %d %s", rec.Code, rec.Body)
	}
	if !machineIs(note.SourceMachineID, j.MachineID) || note.SourceSession == nil || note.SourceSession.ExternalSessionID != "agent-1" {
		t.Fatalf("note %+v", note)
	}
	// A session of another machine's connection is refused (#894).
	foreign := map[string]any{"text": "spoofed", "requestId": "gw-2", "sourceSession": map[string]any{"connectionId": 1, "externalSessionId": "agent-1"}}
	var refused errOut
	if rec := e.gw(j.Token, "POST", fmt.Sprintf("/api/tasks/%d/journal", created.ID), foreign, &refused); rec.Code != 403 || refused.Code != "session_forbidden" {
		t.Fatalf("foreign source session: %d %s", rec.Code, rec.Body)
	}
	var noteShape map[string]any
	e.must("GET", fmt.Sprintf("/api/journal/%d", note.ID), nil, 200, &noteShape)
	if _, exists := noteShape["sourceThreadId"]; exists {
		t.Fatal("journal entry still has sourceThreadId")
	}
	// Reads through either path show the stored machine.
	var got sourced
	e.must("GET", fmt.Sprintf("/api/tasks/%d", created.ID), nil, 200, &got)
	if !machineIs(got.SourceMachineID, j.MachineID) {
		t.Fatalf("direct read %+v", got)
	}
	// Direct writes have none.
	direct := e.task(p.ID, "direct", nil)
	e.must("GET", fmt.Sprintf("/api/tasks/%d", direct.ID), nil, 200, &got)
	if got.SourceMachineID != nil {
		t.Fatalf("direct task sourceMachineId %d", *got.SourceMachineID)
	}
	var directNote sourced
	e.must("POST", fmt.Sprintf("/api/tasks/%d/journal", direct.ID), map[string]any{"text": "here", "requestId": "d-1"}, 201, &directNote)
	if directNote.SourceMachineID != nil {
		t.Fatalf("direct note %+v", directNote)
	}
}

// An agent on a worker moves a workspace between groups as a direct agent
// does (ADR 0011); a group the edit creates records the machine.
func TestWorkerGatewayEditsMembership(t *testing.T) {
	e := gatewayEnv(t)
	j := e.join("laptop")
	conn := e.workerConnection(j.MachineID)
	root := "/w/laptop-app"
	if _, err := e.store.RefreshWorkspaces(t.Context(), conn, []execution.WorkspaceInfo{{ID: "app", Title: "App", WorkspaceRoot: root}}); err != nil {
		t.Fatal(err)
	}
	var target db.Project
	e.must("POST", "/api/projects", map[string]string{"title": "Target"}, 201, &target)
	move := func(to *int64) db.GroupEdit {
		t.Helper()
		in := db.GroupEditInput{ConnectionID: conn, WorkspaceID: db.WorkspaceID(conn, "app", root), TargetProjectID: to}
		var preview, applied db.GroupEdit
		rec := e.gw(j.Token, "POST", "/api/project-groups/membership", in, &preview)
		if rec.Code != 200 || preview.Applied || preview.PreviewToken == "" || strings.Contains(rec.Body.String(), root) {
			t.Fatalf("preview: %d %s", rec.Code, rec.Body)
		}
		in.PreviewToken = preview.PreviewToken
		rec = e.gw(j.Token, "POST", "/api/project-groups/membership", in, &applied)
		if rec.Code != 200 || !applied.Applied || applied.Target == nil || applied.Source.ID != preview.Source.ID {
			t.Fatalf("apply: %d %s", rec.Code, rec.Body)
		}
		var group db.ProjectGroup
		e.must("GET", fmt.Sprintf("/api/project-groups/%d", applied.Target.ID), nil, 200, &group)
		if len(group.Members) != 1 || group.Members[0].WorkspaceID != in.WorkspaceID {
			t.Fatalf("group after the move: %+v", group)
		}
		return applied
	}
	if got := move(&target.ID); got.Target.ID != target.ID {
		t.Fatalf("moved to %+v, want %d", got.Target, target.ID)
	}
	separated := move(nil)
	var created sourced
	e.must("GET", fmt.Sprintf("/api/projects/%d", separated.Target.ID), nil, 200, &created)
	if separated.Source.ID != target.ID || !machineIs(created.SourceMachineID, j.MachineID) {
		t.Fatalf("separated %+v into %+v, want source machine %d", separated, created, j.MachineID)
	}
}

func TestWorkerGatewayScope(t *testing.T) {
	e := gatewayEnv(t)
	j := e.join("laptop")
	other := e.join("desktop")
	var out errOut
	// The worker route's own checks come first.
	if rec := raw(t, e.h, "GET", api.GatewayPrefix+"/api/tasks", workerHeaders(""), nil, &out); rec.Code != 401 || out.Code != "machine_token_required" {
		t.Fatalf("no token: %d %+v", rec.Code, out)
	}
	if rec := raw(t, e.h, "GET", api.GatewayPrefix+"/api/tasks", map[string]string{"Authorization": "Bearer " + j.Token}, nil, &out); rec.Code != 409 || out.Code != "api_version_mismatch" {
		t.Fatalf("no version: %d %+v", rec.Code, out)
	}
	if rec := e.gw(j.Token, "GET", "/api/machines", nil, nil); rec.Code != 200 {
		t.Fatalf("read machines: %d", rec.Code)
	}
	// A forwarded team selector changes nothing on a gateway (its team
	// comes from the machine): the same answers with or without it.
	p := e.project("/w/gw-scope")
	e.task(p.ID, "visible through the gateway", nil)
	for _, path := range []string{"/api/machines", "/api/tasks", "/api/projects", fmt.Sprintf("/api/machines/%d", j.MachineID)} {
		plain := e.gw(j.Token, "GET", path, nil, nil)
		for _, sel := range []string{"9999", "abc"} {
			h := workerHeaders(j.Token)
			h[api.TeamHeader] = sel
			if got := raw(t, e.h, "GET", api.GatewayPrefix+path, h, nil, nil); got.Code != plain.Code || got.Body.String() != plain.Body.String() {
				t.Fatalf("GET %s with Stage-Team-Id %s: %d, want the unselected %d and body", path, sel, got.Code, plain.Code)
			}
		}
	}
	var actions []execution.Action
	if rec := e.gw(j.Token, "GET", "/api/connections/1/actions", nil, &actions); rec.Code != 200 || len(actions) != 0 {
		t.Fatalf("action discovery through gateway: %d %s", rec.Code, rec.Body)
	}
	if rec := e.gw(j.Token, "POST", "/api/connections/1/actions/pair", map[string]string{"code": "fake"}, &out); rec.Code != 403 || out.Code != "action_forbidden" {
		t.Fatalf("setup action through gateway: %d %s", rec.Code, rec.Body)
	}
	// Machine management is refused.
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/machines/pairings"},
		{"DELETE", "/api/machines/pairings/1"},
		{"PATCH", fmt.Sprintf("/api/machines/%d", other.MachineID)},
		{"DELETE", fmt.Sprintf("/api/machines/%d", other.MachineID)},
		{"POST", fmt.Sprintf("/api/machines/%d/ping", other.MachineID)},
		{"POST", fmt.Sprintf("/api/machines/%d/update", other.MachineID)},
		{"GET", "/api/connections/1/workspaces"},
		{"GET", "/api/workspaces/review"},
		{"POST", "/api/connections/1/resolve"},
		{"POST", "/api/sync"},
	} {
		out = errOut{}
		if rec := e.gw(j.Token, c.method, c.path, map[string]any{"label": "x"}, &out); rec.Code != 403 || out.Code != "gateway_forbidden" {
			t.Errorf("%s %s: %d %+v", c.method, c.path, rec.Code, out)
		}
		// A forwarded selector never turns management on.
		out = errOut{}
		h := workerHeaders(j.Token)
		h[api.TeamHeader] = "1"
		if rec := raw(t, e.h, c.method, api.GatewayPrefix+c.path, h, map[string]any{"label": "x"}, &out); rec.Code != 403 || out.Code != "gateway_forbidden" {
			t.Errorf("%s %s with Stage-Team-Id: %d %+v", c.method, c.path, rec.Code, out)
		}
	}
	// Worker routes and anything but /api and /mcp are not forwarded.
	for _, path := range []string{"/api/worker/machine", "/api/worker/gateway/api/tasks", "/", "/health", "/mcpx"} {
		if rec := e.gw(j.Token, "GET", path, nil, nil); rec.Code != 404 {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
	// A removed machine's gateway is refused at once.
	e.must("DELETE", fmt.Sprintf("/api/machines/%d", j.MachineID), nil, 204, nil)
	out = errOut{}
	if rec := e.gw(j.Token, "GET", "/api/tasks", nil, &out); rec.Code != 401 || out.Code != "machine_token_invalid" {
		t.Fatalf("removed: %d %+v", rec.Code, out)
	}
}

// Every registered route, as a worker reaches it: only agent routes get
// through, so a new person-only route is refused without a list to edit.
func TestWorkerGatewayAdmitsOnlyAgentRoutes(t *testing.T) {
	var routes map[string]string
	e := newEnv(t, withPublicURL, func(d *api.Deps) { routes = api.RouteTeams(*d) })
	j := e.join("laptop")
	values := strings.NewReplacer("{scope}", "pairings", "{kind}", "t3", "{action}", "pair",
		"{connectionId}", fmt.Sprint(e.workerConnection(j.MachineID)))
	param := regexp.MustCompile(`\{[^}]+\}`)
	admitted := 0
	for pattern, class := range routes {
		method, path, ok := strings.Cut(pattern, " ")
		if !ok {
			continue // the /api/ fallback, below
		}
		path = param.ReplaceAllString(values.Replace(path), "1")
		want := strings.HasPrefix(class, "agent/")
		var out errOut
		// A stream that got through ends at the deadline.
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		req := httptest.NewRequestWithContext(ctx, method, api.GatewayPrefix+path, strings.NewReader("{}"))
		for k, v := range workerHeaders(j.Token) {
			req.Header.Set(k, v)
		}
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		cancel()
		_ = json.Unmarshal(rec.Body.Bytes(), &out) // some agent routes answer no object
		refused := rec.Code == 403 && out.Code == "gateway_forbidden"
		if refused == want {
			t.Errorf("%s (%s): %d %s", pattern, class, rec.Code, rec.Body)
		}
		if want {
			admitted++
		}
	}
	if admitted == 0 || admitted == len(routes) {
		t.Fatalf("%d of %d routes admitted", admitted, len(routes))
	}
	// Outside the audience policy: the status reads a worker's CLI makes,
	// unknown paths and wrong methods.
	for _, c := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/api/health", 200},
		{"GET", "/api/auth/status", 200},
		{"GET", "/api/nope", 404},
		{"PUT", "/api/preferences/notifications/nope", 404},
		{"DELETE", "/api/preferences/default-connection", 404},
	} {
		if rec := e.gw(j.Token, c.method, c.path, nil, nil); rec.Code != c.want {
			t.Errorf("%s %s: %d %s, want %d", c.method, c.path, rec.Code, rec.Body, c.want)
		}
	}
}

// gatewayTransport is what a worker's gateway adds: the machine token and
// the API version, on the main server's public Host. The caller header
// passes through.
type gatewayTransport struct{ token, caller string }

func (g gatewayTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Host = "stage.example.test" // a public Host on a loopback listener
	r.Header.Set("Authorization", "Bearer "+g.token)
	r.Header.Set("Stage-Api-Version", apiVersion)
	r.Header.Set(agentctx.CallerHeader, g.caller)
	return http.DefaultTransport.RoundTrip(r)
}

func TestWorkerGatewayMCPKeepsCallerAndMachine(t *testing.T) {
	e := gatewayEnv(t)
	j := e.join("laptop")
	laptop := e.workerConnection(j.MachineID)
	p := e.project("/w/mcp")
	tk := e.task(p.ID, "mcp", nil)
	srv := httptest.NewServer(e.h)
	defer srv.Close()
	tr := &mcp.StreamableClientTransport{
		Endpoint:   srv.URL + api.GatewayPrefix + "/mcp",
		HTTPClient: &http.Client{Transport: gatewayTransport{token: j.Token, caller: fmt.Sprintf("%d:agent-mcp", laptop)}},
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "gateway-test", Version: "1"}, nil).Connect(t.Context(), tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "journal_add", Arguments: map[string]any{"taskId": tk.ID, "text": "over mcp", "requestId": "mcp-1"}})
	if err != nil || res.IsError {
		t.Fatalf("journal_add: %v %+v", err, res)
	}
	var page struct {
		Entries []sourced `json:"entries"`
	}
	e.must("GET", fmt.Sprintf("/api/tasks/%d/journal?kind=notes", tk.ID), nil, 200, &page)
	if len(page.Entries) != 1 {
		t.Fatalf("entries %+v", page.Entries)
	}
	n := page.Entries[0]
	if !machineIs(n.SourceMachineID, j.MachineID) || n.SourceSession == nil || n.SourceSession.ConnectionID != laptop || n.SourceSession.ExternalSessionID != "agent-mcp" {
		t.Fatalf("mcp note %+v (source session %+v)", n, n.SourceSession)
	}
	if strings.Contains(fmt.Sprint(res.Content), "machine_token") {
		t.Fatalf("token error leaked: %+v", res.Content)
	}
}

// GET /api/connections/resolve names the harness's active connection on the
// caller's machine: the server's own for a direct request, the forwarding
// machine's through a gateway (which has none here).
func TestResolveConnectionUsesCallerMachine(t *testing.T) {
	e := gatewayEnv(t)
	j := e.join("laptop")
	var local struct {
		ID        int64  `json:"id"`
		MachineID int64  `json:"machineId"`
		Harness   string `json:"harness"`
	}
	e.must("GET", "/api/connections/resolve?harness=t3", nil, 200, &local)
	if local.ID != e.store.ActiveID(db.LocalMachine, "t3") || local.MachineID != 1 || local.Harness != "t3" {
		t.Fatalf("local resolve %+v", local)
	}
	var out errOut
	if rec := e.gw(j.Token, "GET", "/api/connections/resolve?harness=t3", nil, &out); rec.Code != 404 || out.Code != "no_active_connection" {
		t.Fatalf("gateway resolve: %d %+v", rec.Code, out)
	}
	e.must("GET", "/api/connections/resolve?harness=nope", nil, 400, nil)
}

// A session named with the harness is looked up on that connection: a T3
// paired with a T3 elsewhere never gets credit for a thread of this
// machine's own T3.
func TestResolveConnectionChecksTheSession(t *testing.T) {
	e := gatewayEnv(t)
	p := e.project("/w/resolve")
	launched, err := e.fake.LaunchThread(t.Context(), t3.LaunchInput{ProjectID: p.Bindings[0].ExternalProjectID, Title: "known"})
	if err != nil {
		t.Fatal(err)
	}
	e.must("GET", "/api/connections/resolve?harness=t3&session="+launched.ThreadID, nil, 200, nil)
	var out errOut
	e.must("GET", "/api/connections/resolve?harness=t3&session=elsewhere", nil, 404, &out)
	if out.Code != "session_not_found" {
		t.Fatalf("unknown session: %+v", out)
	}
	// No answer is not a no.
	e.fake.ReadErr = errors.New("T3 is down")
	e.must("GET", "/api/connections/resolve?harness=t3&session=elsewhere", nil, 200, nil)
}

// A worker's agent reads the machine it asks for, and its own without one.
func TestGatewayHarnessStatusReadsTheNamedMachine(t *testing.T) {
	e := gatewayEnv(t)
	j := e.join("laptop")
	var hs struct {
		Machine struct {
			ID int64 `json:"id"`
		} `json:"machine"`
	}
	for path, want := range map[string]int64{
		"/api/harnesses": j.MachineID,
		fmt.Sprintf("/api/machines/%d/harnesses", j.MachineID): j.MachineID,
		"/api/machines/1/harnesses":                            db.LocalMachine,
	} {
		if rec := e.gw(j.Token, "GET", path, nil, &hs); rec.Code != 200 || hs.Machine.ID != want {
			t.Fatalf("%s: %d machine %d, want %d", path, rec.Code, hs.Machine.ID, want)
		}
	}
}
