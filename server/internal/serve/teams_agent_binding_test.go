package serve_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/cli"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/config"
	"github.com/flexdinesh/stage/server/internal/serve"
	"github.com/flexdinesh/stage/server/internal/worker"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// teamsAgentFixture is a Teams v1 server on loopback HTTP with the default
// team (Owner admin) and Blue (Bob its first admin). Bob signs in to the
// CLI; Owner and Bob also hold browser sessions. It is the CLI and MCP
// transport fixture #910 reuses for the two-team acceptance matrix.
type teamsAgentFixture struct {
	t                 *testing.T
	inst              *inst
	origin            string
	owner, bob        *http.Client
	def, blue         int64
	bobID             int64
	home              string
	values            map[string]string
	bobPassword       string
	ownerProj, bluePj int64
}

func newTeamsAgentFixture(t *testing.T) *teamsAgentFixture {
	t.Helper()
	return newTeamsAgentFixtureWith(t, cfg)
}

// newTeamsAgentFixtureWith is newTeamsAgentFixture on the database build
// configures (cfg for SQLite, pgConfig for Postgres).
func newTeamsAgentFixtureWith(t *testing.T, build func(t *testing.T, dataDir string, listens ...string) config.Config) *teamsAgentFixture {
	t.Helper()
	short := isolate(t)
	addr := freePort(t)
	c := build(t, filepath.Join(short, "data"), addr)
	c.PublicURL = "http://" + addr
	c.MultiUser = new(true)
	output := &syncBuffer{}
	i, _ := startSharedOwner(t, serve.Options{Config: c, BootstrapOutput: output})
	f := &teamsAgentFixture{t: t, inst: i, origin: c.PublicURL, home: t.TempDir(), bobPassword: "marigold lantern hedgehog"}
	jar := func() *http.Client {
		h := &http.Client{}
		h.Jar, _ = cookiejar.New(nil)
		return h
	}
	f.owner, f.bob = jar(), jar()
	claimBrowser(t, f.owner, f.origin, output.String())
	var mine []struct{ ID int64 }
	f.send(f.owner, "GET", "/api/teams", nil, "", 200, &mine)
	f.def = mine[0].ID
	var blue struct{ ID int64 }
	f.send(f.owner, "POST", "/api/admin/teams", nil, `{"name":"Blue"}`, 201, &blue)
	f.blue = blue.ID
	var invite struct{ URL string }
	f.send(f.owner, "POST", fmt.Sprintf("/api/admin/teams/%d/first-admin-invitations", f.blue), nil, `{"email":"bob@example.test"}`, 201, &invite)
	var bob struct{ ID int64 }
	f.send(f.bob, "POST", "/api/auth/invite", nil, fmt.Sprintf(`{"token":%q,"name":"Bob","password":%q}`, linkToken(t, invite.URL), f.bobPassword), 200, &bob)
	f.bobID = bob.ID
	f.values = map[string]string{"HOME": os.Getenv("HOME"), "STAGE_DATA_DIR": c.DataDir, "XDG_RUNTIME_DIR": os.Getenv("XDG_RUNTIME_DIR")}
	f.ownerProj = f.project(f.owner, f.def, "Default project")
	f.bluePj = f.project(f.bob, f.blue, "Blue project")
	return f
}

func (f *teamsAgentFixture) send(h *http.Client, method, path string, headers http.Header, body string, want int, out any) {
	f.t.Helper()
	req := transportRequest{method: method, path: path, headers: headers, body: body}
	if method != "GET" {
		req.origin = f.origin
	}
	req.send(f.t, h, f.origin, want, out)
}

func (f *teamsAgentFixture) project(h *http.Client, team int64, title string) int64 {
	f.t.Helper()
	var p struct{ ID int64 }
	f.send(h, "POST", "/api/projects", teamHeader(team), fmt.Sprintf(`{"title":%q}`, title), 201, &p)
	return p.ID
}

// task creates an agent-run task in team; extra is appended to the body.
func (f *teamsAgentFixture) task(h *http.Client, team, project int64, title, extra string) int64 {
	f.t.Helper()
	var out struct{ ID int64 }
	f.send(h, "POST", "/api/tasks", teamHeader(team), fmt.Sprintf(`{"projectId":%d,"title":%q,"prompt":"p","runBy":"agent"%s}`, project, title, extra), 201, &out)
	return out.ID
}

// cli runs the CLI as Bob's OS account with env overriding f.values.
func (f *teamsAgentFixture) cli(want int, env map[string]string, stdin string, args ...string) string {
	f.t.Helper()
	code, text := f.runCLI(f.home, f.bobPassword, env, stdin, args...)
	if code != want {
		f.t.Fatalf("%v exited %d, want %d\n%s", args, code, want, text)
	}
	return text
}

// runCLI runs the CLI as the OS account whose home is home (password
// answers its prompts) with env overriding f.values, and returns the exit
// code and combined output.
func (f *teamsAgentFixture) runCLI(home, password string, env map[string]string, stdin string, args ...string) (int, string) {
	f.t.Helper()
	values := map[string]string{}
	for k, v := range f.values {
		values[k] = v
	}
	for k, v := range env {
		values[k] = v
	}
	var out, stderr bytes.Buffer
	e := cli.Env{
		Home: home, Getenv: func(k string) string { return values[k] }, Stdin: strings.NewReader(stdin),
		Stdout: &out, Stderr: &stderr, Executable: "/example/bin/stage",
		LookPath: func(string) error { return nil }, Exec: func(string, ...string) error { return nil },
		ReadPassword: func() ([]byte, error) { return []byte(password), nil },
	}
	code := cli.Run(f.t.Context(), args, e)
	return code, out.String() + stderr.String()
}

func (f *teamsAgentFixture) url() []string { return []string{"--url", f.origin} }

// rotate writes Bob's agent credential for team (at target) to a file.
func (f *teamsAgentFixture) rotate(team int64, target, name string) string {
	f.t.Helper()
	return f.rotateAs(f.home, f.bobPassword, f.bobID, team, target, name)
}

// rotateAs writes the agent credential for team (at target) of the
// account user, signed in to the CLI at home, to a file under home.
func (f *teamsAgentFixture) rotateAs(home, password string, user, team int64, target, name string) string {
	f.t.Helper()
	path := filepath.Join(home, "agents", name)
	args := append([]string{"auth", "agent", "rotate", "--out", path, "--team", strconv.FormatInt(team, 10), "--target", target}, f.url()...)
	code, text := f.runCLI(home, password, nil, "", args...)
	if code != 0 || !strings.Contains(text, fmt.Sprintf("bound to team %d", team)) {
		f.t.Fatalf("rotate exited %d: %q", code, text)
	}
	if cred := loadCLICredential(f.t, path); cred.TeamID != team || cred.UserID != user {
		f.t.Fatalf("credential binding user %d team %d", cred.UserID, cred.TeamID)
	}
	return path
}

func agentEnv(file string) map[string]string { return map[string]string{"STAGE_AGENT_CREDENTIAL_FILE": file} }

func wantOnly(t *testing.T, label, text string, has []string, hasNot ...string) {
	t.Helper()
	for _, s := range has {
		if !strings.Contains(text, s) {
			t.Fatalf("%s: missing %q in %s", label, s, text)
		}
	}
	for _, s := range hasNot {
		if strings.Contains(text, s) {
			t.Fatalf("%s: leaked %q in %s", label, s, text)
		}
	}
}

// Teams v1 CLI, stdio MCP, HTTP MCP and worker gateway calls bound to one
// account and team (#902): explicit human selection, team-bound agent
// credentials used side by side, forged selections, private IDs,
// rotation, replaced files, replay, removal while waiting, and the private
// gateway socket with both proofs.
func TestTeamsAgentBindingAcrossTransports(t *testing.T) {
	f := newTeamsAgentFixture(t)
	def, blue := strconv.FormatInt(f.def, 10), strconv.FormatInt(f.blue, 10)

	// Bob signs in once (account-wide), then joins the default team with an
	// authenticated invite acceptance before he can select it.
	f.cli(0, nil, "", append([]string{"auth", "login", "--email", "bob@example.test"}, f.url()...)...)
	f.cli(1, nil, "", append([]string{"projects", "ls", "--human", "--team", def}, f.url()...)...)
	var invite struct{ URL string }
	f.send(f.owner, "POST", fmt.Sprintf("/api/teams/%d/invitations", f.def), nil, `{"email":"bob@example.test","role":"member"}`, 201, &invite)
	if text := f.cli(0, nil, invite.URL+"\n", append([]string{"auth", "teams", "accept"}, f.url()...)...); !strings.Contains(text, "--team "+def) {
		t.Fatalf("accept output %q", text)
	}
	var teams []client.Team
	if err := json.Unmarshal([]byte(f.cli(0, nil, "", append([]string{"auth", "teams", "--json"}, f.url()...)...)), &teams); err != nil || len(teams) != 2 {
		t.Fatalf("auth teams = %+v %v", teams, err)
	}

	// Human selection: explicit, flag before environment, never guessed.
	if text := f.cli(1, nil, "", append([]string{"projects", "ls", "--human"}, f.url()...)...); !strings.Contains(text, "--team ID") {
		t.Fatalf("missing selection hint: %s", text)
	}
	wantOnly(t, "flag", f.cli(0, map[string]string{cli.TeamEnv: blue}, "", append([]string{"projects", "ls", "--human", "--team", def, "--json"}, f.url()...)...), []string{"Default project"}, "Blue project")
	wantOnly(t, "env", f.cli(0, map[string]string{cli.TeamEnv: blue}, "", append([]string{"projects", "ls", "--human", "--json"}, f.url()...)...), []string{"Blue project"}, "Default project")
	f.cli(1, nil, "", append([]string{"projects", "ls", "--human", "--team", "999999"}, f.url()...)...)
	f.cli(2, nil, "", append([]string{"projects", "ls", "--human", "--team", "x1"}, f.url()...)...)

	// Team-bound agent credentials, one per team.
	defTask := f.task(f.owner, f.def, f.ownerProj, "default work", "")
	blueTask := f.task(f.bob, f.blue, f.bluePj, "blue work", "")
	secret := f.task(f.owner, f.def, f.ownerProj, "owner secret", `,"visibility":"private"`)
	defFile, blueFile := f.rotate(f.def, f.origin, "default.json"), f.rotate(f.blue, f.origin, "blue.json")

	// Two team contexts at once, over the CLI and stage call.
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			wantOnly(t, "default agent", f.cli(0, agentEnv(defFile), "", "task", "ls", "--json"), []string{"default work"}, "blue work", "owner secret")
		}()
		go func() {
			defer wg.Done()
			wantOnly(t, "blue agent", f.cli(0, agentEnv(blueFile), "", "call", "list_tasks", "{}"), []string{"blue work"}, "default work", "owner secret")
		}()
	}
	wg.Wait()
	// A selection never overrides the credential's team.
	if text := f.cli(1, agentEnv(defFile), "", "task", "ls", "--team", blue); !strings.Contains(text, "bound to team "+def) {
		t.Fatalf("mismatched selection: %s", text)
	}
	f.cli(1, map[string]string{"STAGE_AGENT_CREDENTIAL_FILE": defFile, cli.TeamEnv: blue}, "", "task", "ls")
	// Private work of another member reads as absent.
	f.cli(1, agentEnv(defFile), "", "task", "show", strconv.FormatInt(secret, 10))
	// Claim and report visible work (no destination needed).
	f.cli(0, agentEnv(blueFile), "", "task", "claim", strconv.FormatInt(blueTask, 10), "--as", "blue-agent")
	f.cli(0, agentEnv(blueFile), "", "task", "complete", strconv.FormatInt(blueTask, 10), "--summary", "done in blue", "--as", "blue-agent")
	f.cli(1, agentEnv(defFile), "", "task", "claim", strconv.FormatInt(blueTask, 10), "--as", "wrong-team")

	// stdio MCP finds the credential's own address and team.
	cmd := exec.CommandContext(t.Context(), os.Args[0], "mcp")
	cmd.Env = append(os.Environ(), "SERVE_TEST_STAGE_CLI=1", "STAGE_AGENT_CREDENTIAL_FILE="+blueFile)
	stdio, err := mcp.NewClient(&mcp.Implementation{Name: "teams stdio", Version: "1"}, nil).Connect(t.Context(), &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer stdio.Close()
	stdioTasks := func(wantError bool) string {
		t.Helper()
		out, err := stdio.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_tasks", Arguments: map[string]any{"finished": "all"}})
		if err != nil || out.IsError != wantError {
			t.Fatalf("stdio list_tasks: want error %v, got %v (%s) %v", wantError, out.IsError, mcpText(out), err)
		}
		return mcpText(out)
	}
	wantOnly(t, "stdio", stdioTasks(false), []string{"blue work"}, "default work")
	// A same-scope rotation reloads; a replaced file naming another team is refused.
	f.rotate(f.blue, f.origin, "blue.json")
	stdioTasks(false)
	original, err := os.ReadFile(blueFile)
	if err != nil {
		t.Fatal(err)
	}
	other, err := os.ReadFile(defFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blueFile, other, 0o600); err != nil {
		t.Fatal(err)
	}
	if text := stdioTasks(true); !strings.Contains(text, "different installation, account, team") {
		t.Fatalf("replaced credential file: %s", text)
	}
	if err := os.WriteFile(blueFile, original, 0o600); err != nil {
		t.Fatal(err)
	}
	stdioTasks(false)

	// HTTP MCP: the bearer pins its team; a selector cannot move it.
	blueCred := loadCLICredential(t, blueFile)
	httpMCP := func(headers http.Header) (string, error) {
		t.Helper()
		h := &http.Client{Transport: headerTransport{credentialTransport{http.DefaultTransport, blueCred.Token}, headers}}
		s, err := mcp.NewClient(&mcp.Implementation{Name: "teams http", Version: "1"}, nil).Connect(t.Context(),
			&mcp.StreamableClientTransport{Endpoint: f.origin + "/mcp", HTTPClient: h, DisableStandaloneSSE: true}, nil)
		if err != nil {
			return "", err
		}
		defer s.Close()
		out, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_tasks", Arguments: map[string]any{"finished": "all"}})
		if err == nil && out.IsError {
			err = fmt.Errorf("%s", mcpText(out))
		}
		return mcpText(out), err
	}
	if text, err := httpMCP(nil); err != nil {
		t.Fatalf("HTTP MCP: %v", err)
	} else {
		wantOnly(t, "HTTP MCP", text, []string{"blue work"}, "default work")
	}
	if _, err := httpMCP(teamHeader(f.def)); err == nil {
		t.Fatal("a selector moved the HTTP MCP credential to another team")
	}

	// Removal while waiting ends the wait; the removed team's credential
	// stops working while Blue keeps working.
	waited := make(chan string, 1)
	go func() {
		values := map[string]string{"STAGE_AGENT_CREDENTIAL_FILE": defFile}
		waited <- f.cli(1, values, "", "task", "wait", strconv.FormatInt(defTask, 10), "--until", "done", "--timeout", "2m")
	}()
	time.Sleep(500 * time.Millisecond)
	f.send(f.owner, "DELETE", fmt.Sprintf("/api/teams/%d/members/%d", f.def, f.bobID), nil, "", 204, nil)
	select {
	case <-waited:
	case <-time.After(30 * time.Second):
		t.Fatal("a wait outlived the team membership")
	}
	f.cli(1, agentEnv(defFile), "", "task", "ls")
	f.cli(0, agentEnv(blueFile), "", "task", "ls")

	// Worker gateway: Bob's Blue worker; an agent on its private socket acts
	// for the machine (Team work only) or, with Bob's credential for that
	// socket, as Bob in Blue.
	bobSecret := f.task(f.bob, f.blue, f.bluePj, "bob secret", `,"visibility":"private"`)
	short := filepath.Dir(f.values["STAGE_DATA_DIR"])
	w := newTeamWorker(t, short, "bob-blue")
	var pairing struct{ Link string }
	f.send(f.bob, "POST", "/api/machines/pairings", teamHeader(f.blue), `{}`, 201, &pairing)
	if _, err := worker.JoinMachine(t.Context(), worker.JoinOptions{Link: pairing.Link, ConfigPath: w.cfgPath, Label: "bob-laptop", HTTP: http.DefaultClient}); err != nil {
		t.Fatalf("join: %v", err)
	}
	w.start(t, http.DefaultClient)
	defer func() { _ = w.stop(t) }()
	sock, err := config.DefaultSocket(w.getenv, w.env["STAGE_DATA_DIR"])
	if err != nil {
		t.Fatal(err)
	}
	gwURL := "unix://" + sock
	machine := map[string]string{"HOME": w.env["HOME"], "XDG_RUNTIME_DIR": w.env["XDG_RUNTIME_DIR"], "STAGE_DATA_DIR": w.env["STAGE_DATA_DIR"]}
	wantOnly(t, "gateway machine agent", f.cli(0, machine, "", "task", "ls", "--finished", "all", "--json"), []string{"blue work"}, "bob secret", "default work")
	gwFile := f.rotate(f.blue, gwURL, "gateway.json")
	withGW := map[string]string{"STAGE_AGENT_CREDENTIAL_FILE": gwFile}
	for k, v := range machine {
		withGW[k] = v
	}
	wantOnly(t, "gateway as Bob", f.cli(0, withGW, "", "task", "show", strconv.FormatInt(bobSecret, 10), "--json"), []string{"bob secret"})
	// That rotation replaced Bob's earlier Blue credential: replay is refused.
	f.cli(1, agentEnv(blueFile), "", "task", "ls")
	// The gateway socket is not a credential target over the network, and
	// an unbound credential never travels to it.
	gwCred := loadCLICredential(t, gwFile)
	unbound := gwCred
	unbound.UserID, unbound.TeamID = 0, 0
	b, _ := json.Marshal(unbound)
	unboundFile := filepath.Join(f.home, "agents", "unbound.json")
	if err := os.WriteFile(unboundFile, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := client.New(gwURL).WithCredential(func() (client.Credential, error) { return unbound, nil }).Projects(t.Context()); err == nil {
		t.Fatal("an unbound credential reached the gateway socket")
	}
	// An explicit socket other than the credential's own is refused, never
	// a silent machine-only call in that machine's team.
	explicit := map[string]string{"STAGE_AGENT_CREDENTIAL_FILE": gwFile, "STAGE_AGENT_URL": f.inst.ready.AgentURL}
	if text := f.cli(1, explicit, "", "task", "ls"); !strings.Contains(text, "Select that address") {
		t.Fatalf("explicit other socket: %s", text)
	}
}
