//go:build unix

package exec_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/cli"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/elevate"
	"github.com/flexdinesh/stage/server/internal/elevated"
	"github.com/flexdinesh/stage/server/internal/engine"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/notify"
	"github.com/flexdinesh/stage/server/internal/t3"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var testDB dbtest.DB

// fixture is a server with a task Stage launched on this machine. Its sudo
// does not exist: a root command can be asked for, never run.
type fixture struct {
	t       *testing.T
	url     string
	store   *db.Store
	task    int64
	session contract.SessionRef
	tools   *mcp.ClientSession
}

func setup(t *testing.T) *fixture {
	t.Helper()
	store := db.NewStore(testDB.Reset(t))
	log := slog.New(slog.DiscardHandler)
	fake := t3.NewFake()
	kinds := harness.MustRegistry(t3.Descriptor)
	eng := engine.NewWithAdapters(store, kinds, map[int64]execution.Adapter{dbtest.T3Connection: t3.NewAdapter(fake)}, log)
	t.Cleanup(eng.Coordinator.StopDispatches)
	runner := &elevate.Runner{Sudo: filepath.Join(t.TempDir(), "no-sudo")}
	commands := &elevated.Service{Store: store, Log: log, Host: func(int64) (elevate.Host, bool) { return runner, true }}
	ctx, cancel := context.WithCancel(t.Context())
	if err := commands.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); commands.Wait() })
	srv := httptest.NewServer(api.NewRouter(api.Deps{
		Store: store, Engine: eng, Push: notify.New(store, "https://stage.test", log), Logger: log, Harnesses: kinds, Elevated: commands,
	}))
	t.Cleanup(srv.Close)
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

	st, ct := mcp.NewInMemoryTransports()
	if _, err := agenttools.NewServer(&capability.API{Client: rest.AsToolTransport()}, agenttools.ProfileFull).Connect(t.Context(), st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return &fixture{t: t, url: srv.URL, store: store, task: task.ID, tools: cs,
		session: contract.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: *task.ExternalSessionID}}
}

// tool calls an MCP tool and returns its result or its error.
func (f *fixture) tool(name string, args map[string]any) (st client.ElevatedStatus, refused string) {
	f.t.Helper()
	res, err := f.tools.CallTool(f.t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		f.t.Fatalf("%s: %v", name, err)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if res.IsError {
		return st, text
	}
	if err := json.Unmarshal([]byte(text), &st); err != nil {
		f.t.Fatalf("%s: %v", name, err)
	}
	return st, ""
}

// stage runs the CLI as session (nil: none).
func (f *fixture) stage(session *contract.SessionRef, args ...string) (int, string, string) {
	f.t.Helper()
	var stdout, stderr bytes.Buffer
	code := cli.Run(f.t.Context(), args, cli.Env{
		Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr, Home: f.t.TempDir(), Caller: agentctx.Caller{Session: session},
		Getenv: func(k string) string { return map[string]string{cli.URLEnv: f.url}[k] },
	})
	return code, stdout.String(), stderr.String()
}

// page is a request of the user's own page.
func (f *fixture) page(method, path, body string, out any) error {
	req, err := http.NewRequestWithContext(f.t.Context(), method, f.url+path, strings.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("Origin", f.url)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != 200 {
		return fmt.Errorf("%s: %d %s %v", path, res.StatusCode, data, err)
	}
	return json.Unmarshal(data, out)
}

// pending is the command that waits for the user.
func (f *fixture) pending() (elevated.View, error) {
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		var got struct{ Commands []elevated.View }
		if err := f.page("GET", fmt.Sprintf("/api/tasks/%d/elevated", f.task), "", &got); err != nil {
			return elevated.View{}, err
		}
		if len(got.Commands) > 0 && got.Commands[0].State == "pending" {
			return got.Commands[0], nil
		}
	}
	return elevated.View{}, fmt.Errorf("nothing waits for the user")
}

// deny checks what the user is asked and refuses it.
func (f *fixture) deny(how string, root bool, command string) {
	f.t.Helper()
	v, err := f.pending()
	if err != nil {
		f.t.Fatal(how, err)
	}
	if v.Root != root || v.Command != command {
		f.t.Errorf("%s: asked for %q, root %t; want %q, root %t", how, v.Command, v.Root, command, root)
	}
	if err := f.page("POST", "/api/elevated/"+v.ID+"/decision", `{"allow":false}`, &v); err != nil || v.State != "denied" {
		f.t.Fatal(how, v.State, err)
	}
}

// Who a command runs as never changes silently, whichever name asks for it:
// exec_run as the user unless root, the old tool and stage sudo as root
// unless told otherwise. Input of the other name is refused.
func TestRootUnderEveryName(t *testing.T) {
	f := setup(t)
	args := func(extra string) map[string]any {
		out := map[string]any{"command": []string{"id"}, "reason": "check", "callerSession": f.session}
		if extra != "" {
			name, value, _ := strings.Cut(extra, "=")
			out[name] = value == "true"
		}
		return out
	}
	const refused = "refused"
	for _, c := range []struct{ tool, extra, want string }{
		{"exec_run", "", "user"},
		{"exec_run", "root=false", "user"},
		{"exec_run", "root=true", "root"},
		{"exec_run", "asUser=false", refused},
		{"exec_run", "asUser=true", refused},
		{"request_elevated_command", "", "root"},
		{"request_elevated_command", "asUser=false", "root"},
		{"request_elevated_command", "asUser=true", "user"},
		{"request_elevated_command", "root=false", refused},
		{"request_elevated_command", "root=true", refused},
	} {
		how := c.tool + " " + c.extra
		command := map[string]string{"user": "id", "root": "sudo id"}[c.want]
		_, msg := f.tool(c.tool, args(c.extra))
		input, _ := json.Marshal(args(c.extra))
		if c.want == refused {
			name, _, _ := strings.Cut(c.extra, "=")
			if !strings.Contains(msg, name) {
				t.Errorf("%s over MCP: %q", how, msg)
			}
			if code, _, stderr := f.stage(nil, "call", c.tool, string(input)); code != 1 || !strings.Contains(stderr, name) {
				t.Errorf("%s over stage call: %d %s", how, code, stderr)
			}
			continue
		}
		if msg != "" {
			t.Fatal(how, msg)
		}
		f.deny(how+" over MCP", c.want == "root", command)
		if code, _, stderr := f.stage(nil, "call", c.tool, string(input)); code != 0 {
			t.Fatal(how, stderr)
		}
		f.deny(how+" over stage call", c.want == "root", command)
	}
	for _, c := range []struct {
		args string
		root bool
	}{{"exec run", false}, {"exec run --root", true}, {"sudo", true}, {"sudo --as-me", false}} {
		argv := append(strings.Fields(c.args), "--wait", "0s", "--reason", "check", "--", "id")
		if code, _, stderr := f.stage(&f.session, argv...); code != 3 {
			t.Fatalf("stage %s: %d %s", c.args, code, stderr)
		}
		f.deny("stage "+c.args, c.root, map[bool]string{false: "id", true: "sudo id"}[c.root])
	}
}

// A command asked for over MCP and the CLI through the real REST handler: the
// user approves it, the CLI prints its output alone and exits with its code,
// and without the session of a Stage task nothing is asked.
func TestExecContract(t *testing.T) {
	f := setup(t)
	if _, msg := f.tool("exec_run", map[string]any{"command": []string{"id"}, "reason": "check"}); !strings.Contains(msg, "session_unavailable") {
		t.Errorf("no session over MCP: %q", msg)
	}
	other := contract.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: "other"}
	for _, session := range []*contract.SessionRef{nil, &other} {
		if code, _, stderr := f.stage(session, "exec", "run", "--", "id"); code != 1 || !strings.Contains(strings.ToLower(stderr), "session of a stage task") {
			t.Errorf("CLI without a launched session: %d %s", code, stderr)
		}
	}
	for _, args := range [][]string{{"run"}, {"run", "id"}, {"run", "--", "sudo", "id"}, {"run", "--as-me", "--", "id"}, {"status"}, {"status", "a", "--", "id"}, {"--", "id"}, {"start"}} {
		if code, _, _ := f.stage(&f.session, append([]string{"exec"}, args...)...); code != 2 {
			t.Errorf("stage exec %v exits %d, want 2", args, code)
		}
	}

	approved := make(chan error, 1)
	go func() {
		v, err := f.pending()
		if err == nil && v.Root {
			err = fmt.Errorf("asked for root")
		}
		if err == nil {
			err = f.page("POST", "/api/elevated/"+v.ID+"/decision", `{"allow":true}`, &v)
		}
		approved <- err
	}()
	code, out, stderr := f.stage(&f.session, "exec", "run", "--reason", "check", "--dir", t.TempDir(), "--wait", "30s", "--", "sh", "-c", `echo "$1"; exit 4`, "sh", "two  words")
	if err := <-approved; err != nil {
		t.Fatal(err)
	}
	if code != 4 || out != "two  words\n" || !strings.HasPrefix(stderr, "stage: ") {
		t.Fatalf("exec run: %d %q %q", code, out, stderr)
	}

	// Not answered yet: exit 3, and how to ask again. Denied: exit 1.
	code, out, stderr = f.stage(&f.session, "exec", "run", "--wait", "0s", "--", "id")
	v, err := f.pending()
	if err != nil || code != 3 || out != "" || !strings.Contains(stderr, "stage exec status "+v.ID) {
		t.Fatalf("pending: %d %q %q %v", code, out, stderr, err)
	}
	if code, _, stderr = f.stage(&f.session, "sudo", "status", v.ID, "--wait", "0s"); code != 3 || !strings.Contains(stderr, "stage sudo status "+v.ID) {
		t.Errorf("sudo status: %d %q", code, stderr)
	}
	f.deny("exec run", false, "id")
	if code, out, _ = f.stage(&f.session, "exec", "status", v.ID, "--json"); code != 1 || !strings.Contains(out, `"state": "denied"`) {
		t.Errorf("denied: %d %q", code, out)
	}
	for _, name := range []string{"exec_status", "get_elevated_command"} {
		if st, msg := f.tool(name, map[string]any{"id": v.ID, "callerSession": f.session}); msg != "" || st.State != "denied" {
			t.Errorf("%s: %+v %s", name, st, msg)
		}
	}
}

// A command on another machine, named by id or label: it runs in that user's
// home, never in the local folder, and its status says where. The former tool
// has no machine, and a server from before machineId is named as the reason.
func TestExecOnAnotherMachine(t *testing.T) {
	f := setup(t)
	code, err := f.store.CreatePairing(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	devbox, err := f.store.RedeemPairing(t.Context(), code.Code, "devbox", "1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	home, err := (&elevate.Runner{}).Support(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	there := func(how string) {
		t.Helper()
		v, err := f.pending()
		if err != nil || v.MachineID != devbox.MachineID || v.MachineLabel != "devbox" || v.Dir != home.Home {
			t.Fatalf("%s: %+v %v", how, v, err)
		}
		f.deny(how, false, "id")
	}
	id := strconv.FormatInt(devbox.MachineID, 10)
	for _, args := range []string{"exec run --machine DevBox", "exec run --machine " + id, "sudo --as-me --machine devbox"} {
		code, _, stderr := f.stage(&f.session, append(strings.Fields(args), "--wait", "0s", "--", "id")...)
		if code != 3 || !strings.Contains(stderr, "devbox: ") {
			t.Fatalf("stage %s: %d %s", args, code, stderr)
		}
		there("stage " + args)
	}
	args := map[string]any{"command": []string{"id"}, "reason": "check", "callerSession": f.session, "machineId": devbox.MachineID}
	st, msg := f.tool("exec_run", args)
	if msg != "" || st.MachineID != devbox.MachineID || st.MachineLabel != "devbox" {
		t.Fatalf("exec_run: %+v %s", st, msg)
	}
	there("exec_run")
	if _, msg := f.tool("request_elevated_command", args); !strings.Contains(msg, "machineId") {
		t.Errorf("the former tool took a machine: %q", msg)
	}
	args["machineId"] = 999
	if _, msg := f.tool("exec_run", args); !strings.Contains(msg, "no such machine") {
		t.Errorf("unknown machine: %q", msg)
	}
	for _, args := range []string{"--machine nope", "--machine devbox --dir src"} {
		if code, _, stderr := f.stage(&f.session, append(append([]string{"exec", "run"}, strings.Fields(args)...), "--", "id")...); code != 2 {
			t.Errorf("stage exec run %s: %d %s", args, code, stderr)
		}
	}

	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/elevated" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"invalid command request"}`)
			return
		}
		_, _ = io.WriteString(w, `{}`)
	}))
	defer old.Close()
	f.url = old.URL
	if code, _, stderr := f.stage(&f.session, "exec", "run", "--machine", id, "--", "id"); code != 1 || !strings.Contains(stderr, "update the Stage server") {
		t.Errorf("an older server: %d %s", code, stderr)
	}
}
