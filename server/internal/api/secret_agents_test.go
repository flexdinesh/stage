package api_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/api"
	contextcap "github.com/flexdinesh/stage/server/internal/capabilities/context"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/cli"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/secretuse"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func (f *secretFixture) connectAgent(transport mcp.Transport) *mcp.ClientSession {
	t := f.t
	t.Helper()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func (f *secretFixture) tool(cs *mcp.ClientSession, name string, args map[string]any, want string) string {
	t := f.t
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil || strings.Contains(liveText(t, res), f.canary) {
		t.Fatal("transport failure or private data in MCP result")
	}
	if res.IsError {
		if want == "" || !strings.Contains(toolText(res), want) {
			t.Fatalf("%s unexpected error: %s", name, toolText(res))
		}
		return ""
	}
	return f.receipt(toolText(res), want)
}

func (f *secretFixture) receipt(text, state string) string {
	f.t.Helper()
	var data map[string]any
	if strings.Contains(text, f.canary) || json.Unmarshal([]byte(text), &data) != nil || len(data) != 3 || data["state"] != state || data["expires"] == nil || data["ref"] == nil {
		f.t.Fatalf("expected only a %s receipt", state)
	}
	return data["ref"].(string)
}

// Exercise the real stdio entry point in a subprocess with an isolated home.
func TestSecretAgentStdio(t *testing.T) {
	if os.Getenv("STAGE_TEST_SECRET_STDIO") == "1" {
		os.Exit(cli.Run(t.Context(), []string{"mcp", "--profile", "runner"}, cli.OSEnv()))
	}
	var d api.Deps
	e := newEnv(t, func(deps *api.Deps) { d = *deps })
	if _, err := e.store.ConfigureAccess(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	id := e.task(e.project("/work/app").ID, "check", nil).ID
	var running task
	e.must("POST", startPath(id), nil, 200, &running)
	session := db.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: *running.ExternalSessionID}
	f := &secretFixture{t: t, canary: rand.Text(), path: fmt.Sprintf("/api/tasks/%d/attempts/1/secret-requests", id)}
	var err error
	d.Secrets, err = secretuse.NewService(t.Context(), e.store, nil, f.provider, d.Engine.Connections.ProposalSession)
	if err != nil {
		t.Fatal(err)
	}
	f.serve(d)
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestSecretAgentStdio$")
	cmd.Env = []string{"STAGE_TEST_SECRET_STDIO=1", "HOME=" + t.TempDir(), "STAGE_URL=" + f.server.URL}
	cs := f.connectAgent(&mcp.CommandTransport{Command: cmd})
	run := func(args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		env := cli.Env{Home: t.TempDir(), Stdout: &out, Stderr: &stderr, Caller: agentctx.Caller{Session: &session}, Getenv: func(string) string { return "" }}
		code := cli.Run(t.Context(), append(args, "--url", f.server.URL, "--json"), env)
		if strings.Contains(out.String()+stderr.String(), f.canary) || code != 0 {
			t.Fatal("CLI failed or leaked private input")
		}
		return out.String()
	}
	var cx contextcap.ShowOut
	if json.Unmarshal([]byte(run("context")), &cx) != nil || !cx.SecretRequestsAvailable || cx.LaunchAttempt != 1 || cx.CallerTaskID == nil || *cx.CallerTaskID != id {
		t.Fatal("missing support")
	}
	taskID := fmt.Sprint(id)
	req := map[string]any{"taskId": id, "attempt": 1, "requestId": uuid.NewString(), "purpose": "check once", "key": "sample"}
	f.tool(cs, "request_secret", req, "session_unavailable")
	req["callerSession"] = session
	ref := f.tool(cs, "request_secret", req, "pending_input")
	if f.tool(cs, "request_secret", req, "pending_input") != ref {
		t.Fatal("retry changed receipt")
	}
	req["purpose"] = "changed"
	f.tool(cs, "request_secret", req, "secret_conflict")
	r := f.review()
	f.expect("owner", "/"+ref+"/decision", decisionJSON(r, true, f.canary), 200)
	status := map[string]any{"taskId": id, "attempt": 1, "callerSession": session, "ref": ref, "waitSeconds": 25}
	f.tool(cs, "get_secret_request", status, "ready")
	propose := map[string]any{"taskId": id, "attempt": 1, "callerSession": session, "ref": ref, "command": json.RawMessage(commandJSON)}
	f.tool(cs, "run_with_secret", propose, "pending_approval")
	f.tool(cs, "run_with_secret", propose, "pending_approval")
	if f.calls.Load() != 0 {
		t.Fatal("supply or proposal dispatched")
	}
	f.expect("owner", "/"+ref+"/decision", decisionJSON(f.review(), true, ""), 200)
	f.tool(cs, "get_secret_request", status, "succeeded")
	f.receipt(run("task", "secret-status", taskID, "--attempt", "1", "--ref", ref, "--wait-seconds", "25"), "succeeded")
	if f.calls.Load() != 1 {
		t.Fatal("expected one use")
	}
}

// The same caller hint never grants another account the initiator's rights.
func TestSecretAgentHTTP(t *testing.T) {
	le := newLiveEnv(t)
	id, thread := le.run(t, le.alice, le.bob, "")
	f := &secretFixture{t: t, canary: rand.Text(), owner: le.bob, path: fmt.Sprintf("/api/tasks/%d/attempts/1/secret-requests", id)}
	d := *le.deps
	start := func(provider secretuse.Provider) *httptest.Server {
		var err error
		d.Secrets, err = secretuse.NewService(t.Context(), le.store, le.auth.StartAccess, provider, d.Engine.Connections.ProposalSession)
		if err != nil {
			t.Fatal(err)
		}
		router := api.NewRouter(d)
		h := d.Access.MCP(agenttools.HTTPHandler(&capability.API{Client: client.NewInProcess(router, "http://stage")}))
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set(agentctx.CallerHeader, fmt.Sprintf("%d:%s", dbtest.T3Connection, thread))
			h.ServeHTTP(w, r)
		}))
		t.Cleanup(s.Close)
		return s
	}
	connect := func(s *httptest.Server, token string) *mcp.ClientSession {
		return f.connectAgent(&mcp.StreamableClientTransport{Endpoint: s.URL + "/mcp", HTTPClient: &http.Client{Transport: bearerTransport{http.DefaultTransport, token}}, DisableStandaloneSSE: true})
	}
	req := map[string]any{"taskId": id, "attempt": 1, "key": "sample", "purpose": "check once", "requestId": uuid.NewString(), "command": json.RawMessage(commandJSON)}
	f.tool(connect(start(nil), le.bobAgent), "request_secret", req, "secret_unavailable")
	srv := start(f.provider)
	f.serve(d)
	var other struct{ Token string }
	le.do(t, call{method: "POST", path: "/api/account/agent-credential", body: fmt.Sprintf(`{"teamId":%d}`, le.def), cookie: le.alice}, 200, &other)
	f.tool(connect(srv, other.Token), "request_secret", req, "session_unavailable")
	cs := connect(srv, le.bobAgent)
	req["attempt"] = 2
	f.tool(cs, "request_secret", req, "session_unavailable")
	req["attempt"] = 1
	req["callerSession"] = db.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: "other"}
	f.tool(cs, "request_secret", req, "session_unavailable")
	delete(req, "callerSession")
	req["value"] = f.canary
	f.tool(cs, "request_secret", req, "secret_invalid")
	delete(req, "value")
	req["command"] = nil
	f.tool(cs, "request_secret", req, "secret_invalid")
	req["command"] = json.RawMessage(commandJSON)
	ref := f.tool(cs, "request_secret", req, "pending_input")
	f.expect("owner", "/"+ref+"/decision", decisionJSON(f.review(), false, ""), 200)
	status := map[string]any{"taskId": id, "attempt": 1, "ref": ref, "waitSeconds": 25}
	f.tool(cs, "get_secret_request", status, "denied")
	req["requestId"] = uuid.NewString()
	ref = f.tool(cs, "request_secret", req, "pending_input")
	status["ref"] = ref
	f.expect("owner", "/"+ref+"/decision", decisionJSON(f.review(), true, f.canary), 200)
	f.tool(cs, "get_secret_request", status, "succeeded")
	req["requestId"] = uuid.NewString()
	status["ref"] = f.tool(cs, "request_secret", req, "pending_input")
	f.tool(connect(start(f.provider), le.bobAgent), "get_secret_request", status, "expired")
	if f.calls.Load() != 1 {
		t.Fatal("expected one authorized use")
	}
}
