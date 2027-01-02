package secret_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/cli"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/engine"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/notify"
	"github.com/flexdinesh/stage/server/internal/secretuse"
	"github.com/flexdinesh/stage/server/internal/t3"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var testDB dbtest.DB

var consumer = secretuse.Command{Executable: "/opt/consume", Args: []string{"", "--url", "two words", "$HOME", "--"}, Dir: "/"}

// fixture is a server with a consumer and a task Stage launched. canary is
// the private value: nothing an agent reads may contain it.
type fixture struct {
	t       *testing.T
	url     string
	canary  string
	used    int
	task    int64
	session contract.SessionRef
	// tools are the agent tools in process (stdio) and over HTTP.
	tools map[string]*mcp.ClientSession
}

func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, canary: rand.Text(), tools: map[string]*mcp.ClientSession{}}
	store := db.NewStore(testDB.Reset(t))
	if _, err := store.ConfigureAccess(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	fake := t3.NewFake()
	kinds := harness.MustRegistry(t3.Descriptor)
	eng := engine.NewWithAdapters(store, kinds, map[int64]execution.Adapter{dbtest.T3Connection: t3.NewAdapter(fake)}, log)
	t.Cleanup(eng.Coordinator.StopDispatches)
	secrets, err := secretuse.NewService(t.Context(), store, nil, func(context.Context, db.HostRun) (secretuse.HostTarget, bool) {
		return secretuse.HostTarget{ID: "local", Command: consumer, Run: func(_ context.Context, in io.Reader) secretuse.State {
			f.used++
			if line, err := io.ReadAll(in); err != nil || string(line) != f.canary+"\n" {
				t.Error("wrong private input")
			}
			return secretuse.Succeeded
		}}, true
	}, eng.Connections.ProposalSession)
	if err != nil {
		t.Fatal(err)
	}
	router := api.NewRouter(api.Deps{
		Store: store, Engine: eng, Push: notify.New(store, "https://stage.test", log), Logger: log, Harnesses: kinds, Secrets: secrets,
	})
	mux := http.NewServeMux()
	mux.Handle("/", router)
	mux.Handle("/mcp", agenttools.HTTPHandler(&capability.API{Client: client.NewInProcess(router, "http://stage")}))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	f.url = srv.URL
	rest := client.New(srv.URL)

	ext := fake.AddProject("App", "/work/app")
	project, err := store.InsertProject(t.Context(), db.Project{Title: "App", Bindings: []db.ProjectBinding{
		{ConnectionID: dbtest.T3Connection, ExternalProjectID: ext.ID, Workspace: "/work/app"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rest.Workspaces(t.Context(), dbtest.T3Connection); err != nil {
		t.Fatal(err)
	}
	task, err := rest.CreateTask(t.Context(), client.CreateTask{Title: "Ship", Prompt: "p", ProjectID: project.ID,
		ConnectionID: dbtest.T3Connection, WorkspaceID: db.WorkspaceID(dbtest.T3Connection, ext.ID, "/work/app")})
	if err != nil {
		t.Fatal(err)
	}
	if task, err = rest.StartTask(t.Context(), task.ID); err != nil || task.ExternalSessionID == nil {
		t.Fatal("launch", err)
	}
	f.task = task.ID
	f.session = contract.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: *task.ExternalSessionID}

	st, ct := mcp.NewInMemoryTransports()
	if _, err := agenttools.NewServer(&capability.API{Client: rest.AsToolTransport()}, agenttools.ProfileFull).Connect(t.Context(), st, nil); err != nil {
		t.Fatal(err)
	}
	for name, transport := range map[string]mcp.Transport{
		"stdio": ct, "http": &mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp", DisableStandaloneSSE: true},
	} {
		cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(t.Context(), transport, nil)
		if err != nil {
			t.Fatal(name, err)
		}
		t.Cleanup(func() { _ = cs.Close() })
		f.tools[name] = cs
	}
	return f
}

// call sends input as it is to an MCP tool over stdio or HTTP, or with stage
// call, and returns the result or the error.
func (f *fixture) call(via, tool, input string) (out string, ok bool) {
	f.t.Helper()
	if via == "stage call" {
		code, stdout, stderr := f.stage(nil, "call", tool, input)
		return stdout + stderr, code == 0
	}
	res, err := f.tools[via].CallTool(f.t.Context(), &mcp.CallToolParams{Name: tool, Arguments: json.RawMessage(input)})
	if err != nil {
		f.t.Fatal(via, tool, err)
	}
	return res.Content[0].(*mcp.TextContent).Text, !res.IsError
}

// stage runs the CLI as session (nil: none).
func (f *fixture) stage(session *contract.SessionRef, args ...string) (int, string, string) {
	f.t.Helper()
	var stdout, stderr bytes.Buffer
	code := cli.Run(f.t.Context(), args, cli.Env{
		Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr, Home: f.t.TempDir(), Caller: agentctx.Caller{Session: session},
		Getenv: func(k string) string { return map[string]string{cli.URLEnv: f.url}[k] },
	})
	if strings.Contains(stdout.String()+stderr.String(), f.canary) {
		f.t.Fatalf("stage %s shows private input", args[0])
	}
	return code, stdout.String(), stderr.String()
}

// receipt checks that text is a receipt in state and nothing else, and returns its ref.
func (f *fixture) receipt(text, state string) string {
	f.t.Helper()
	var got map[string]any
	if err := json.Unmarshal([]byte(text), &got); err != nil || len(got) != 3 || got["state"] != state || got["expires"] == nil {
		f.t.Fatalf("want a %s receipt, got %s", state, text)
	}
	ref, _ := got["ref"].(string)
	return ref
}

// owner answers the open request on the owner's own page, after checking
// the launch and command it shows. value "-": deny.
func (f *fixture) owner(command *secretuse.Command, value string) {
	f.t.Helper()
	send := func(path, body string, out any) {
		f.t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req, err := http.NewRequestWithContext(f.t.Context(), method, fmt.Sprintf("%s/api/tasks/%d/attempts/1/secret-requests%s", f.url, f.task, path), strings.NewReader(body))
		if err != nil {
			f.t.Fatal(err)
		}
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Origin", f.url)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			f.t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(out) != nil {
			f.t.Fatalf("%s: %d", path, res.StatusCode)
		}
	}
	var list struct{ Reviews []secretuse.HostReview }
	send("/reviews", "", &list)
	if len(list.Reviews) != 1 || !reflect.DeepEqual(list.Reviews[0].Command, command) {
		f.t.Fatalf("the owner sees %+v", list.Reviews)
	}
	r := list.Reviews[0]
	body := map[string]any{"revision": r.Revision, "decision": r.Decision, "allow": value != "-"}
	if value != "" && value != "-" {
		body["value"] = value
	}
	b, _ := json.Marshal(body)
	send("/"+r.Ref.String()+"/decision", string(b), &map[string]any{})
}

func object(v map[string]any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// A value asked for, used and followed over MCP and the CLI through the real
// REST handler. The launch comes from the caller session, explicit ids still
// must be its own, and without a launched session nothing is asked.
func TestSecretContract(t *testing.T) {
	f := setup(t)
	id := fmt.Sprint(f.task)
	request := func(extra map[string]any) string {
		in := map[string]any{"callerSession": f.session, "requestId": uuid.NewString(), "key": "sample", "purpose": "check once"}
		for k, v := range extra {
			if in[k] = v; v == nil {
				delete(in, k)
			}
		}
		return object(in)
	}
	argv := append([]string{"--dir", consumer.Dir, "--", consumer.Executable}, consumer.Args...)

	// Nobody is asked without the session's own current launch.
	other := contract.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: "other"}
	for name, extra := range map[string]map[string]any{
		"no session":      {"callerSession": nil},
		"other session":   {"callerSession": other},
		"other task":      {"taskId": f.task + 1},
		"other task's":    {"taskId": f.task + 1, "attempt": 1},
		"another attempt": {"attempt": 2},
	} {
		for _, tool := range []string{"secret_request", "request_secret"} {
			if out, ok := f.call("stdio", tool, request(extra)); ok || !strings.HasPrefix(out, "session_unavailable") {
				t.Errorf("%s, %s: %s", tool, name, out)
			}
		}
	}
	if out, ok := f.call("stdio", "secret_request", request(map[string]any{"attempt": 0})); ok || !strings.HasPrefix(out, "secret_invalid") {
		t.Errorf("attempt 0: %s", out)
	}
	ask := []string{"secret", "request", "--request-id", uuid.NewString(), "--key", "sample", "--purpose", "check once"}
	for _, session := range []*contract.SessionRef{nil, &other} {
		if code, _, stderr := f.stage(session, ask...); code != 1 || !strings.Contains(stderr, "session_unavailable") {
			t.Errorf("CLI without a launched session: %d %s", code, stderr)
		}
	}
	for _, args := range [][]string{
		{}, {f.canary}, {"request", f.canary}, {"request", "--value=" + f.canary}, append(ask[1:], "--dir", "/"), append(ask[1:], "--task", "0"),
		{"run", "--ref", uuid.NewString()}, {"status"}, {"status", "--ref", uuid.NewString(), "--human"},
	} {
		if code, _, _ := f.stage(&f.session, append([]string{"secret"}, args...)...); code != 2 {
			t.Errorf("stage secret %v exits %d, want 2", args, code)
		}
	}

	// One approval for the value and the command, asked for over MCP.
	out, _ := f.call("http", "secret_request", request(map[string]any{"command": consumer}))
	ref := f.receipt(out, "pending_input")
	f.owner(&consumer, f.canary)
	for _, tool := range []string{"secret_status", "get_secret_request"} {
		out, _ = f.call("stdio", tool, object(map[string]any{"callerSession": f.session, "ref": ref, "waitSeconds": 1}))
		f.receipt(out, "succeeded")
	}

	// The value first and the command after it, over the CLI.
	cliRun := func(args ...string) string {
		t.Helper()
		code, out, stderr := f.stage(&f.session, append(append(args[:2:2], "--json"), args[2:]...)...)
		if code != 0 {
			t.Fatalf("%v: %d %s", args, code, stderr)
		}
		return out
	}
	ref = f.receipt(cliRun(ask...), "pending_input")
	f.owner(nil, f.canary)
	f.receipt(cliRun(append([]string{"secret", "run", "--ref", ref}, argv...)...), "pending_approval")
	f.owner(&consumer, "")
	f.receipt(cliRun("secret", "status", "--ref", ref, "--wait-seconds", "1"), "succeeded")

	// The task spelling is the same request, and a denial is a read state.
	ref = f.receipt(cliRun(append([]string{"task", "request-secret", id, "--attempt", "1", "--request-id", uuid.NewString(), "--key", "sample", "--purpose", "check once"}, argv...)...), "pending_input")
	f.owner(&consumer, "-")
	f.receipt(cliRun("task", "secret-status", id, "--attempt", "1", "--ref", ref), "denied")
	f.receipt(cliRun("secret", "status", "--task", id, "--attempt", "1", "--ref", ref), "denied")
	if f.used != 2 {
		t.Errorf("%d uses, want 2", f.used)
	}
}

// Ambiguous input is refused unread under every name, over stdio, HTTP and
// stage call, and its property names and values are never repeated.
func TestStrictInput(t *testing.T) {
	f := setup(t)
	caller, _ := json.Marshal(f.session)
	ref, scope := uuid.NewString(), `"callerSession":`+string(caller)
	valid := map[string]string{
		"secret_request": scope + `,"requestId":"` + uuid.NewString() + `","key":"sample","purpose":"check"`,
		"secret_run":     scope + `,"ref":"` + ref + `","command":{"executable":"/opt/consume","args":[],"dir":"/"}`,
		"secret_status":  scope + `,"ref":"` + ref + `"`,
	}
	for tool, old := range map[string]string{"secret_request": "request_secret", "secret_run": "run_with_secret", "secret_status": "get_secret_request"} {
		in := valid[tool]
		for name, bad := range map[string]string{
			"unknown":        `{` + in + `,"` + f.canary + `":1}`,
			"unknown value":  `{` + in + `,"value":"` + f.canary + `"}`,
			"nested unknown": `{` + strings.Replace(in, `"externalSessionId"`, `"`+f.canary+`":1,"externalSessionId"`, 1) + `}`,
			"other case":     `{` + strings.Replace(in, `"callerSession"`, `"CallerSession"`, 1) + `}`,
			"duplicate":      `{"callerSession":{"connectionId":1,"externalSessionId":"` + f.canary + `"},` + in + `}`,
			"null":           `{` + in + `,"taskId":null}`,
			"over 64 KiB":    `{` + strings.Replace(in, `"externalSessionId":"`, `"externalSessionId":"`+strings.Repeat("x", 64<<10), 1) + `}`,
		} {
			for _, called := range []string{tool, old} {
				for _, via := range []string{"stdio", "http", "stage call"} {
					out, ok := f.call(via, called, bad)
					if ok || !strings.Contains(out, "secret_invalid: public proposal fields only") || strings.Contains(out, f.canary) {
						t.Errorf("%s %s with %s: %.200s", via, called, name, out)
					}
				}
			}
		}
	}
	// Nothing reached the owner.
	out, _ := f.call("stdio", "secret_request", `{`+valid["secret_request"]+`}`)
	f.receipt(out, "pending_input")
}
