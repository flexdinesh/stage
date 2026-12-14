package serve_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/config"
	"github.com/flexdinesh/stage/server/internal/serve"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// matrixPerson is one account of the ADR 0033 cast: a browser cookie jar
// and an OS account (home) for the CLI.
type matrixPerson struct {
	name, email, password string
	id                    int64
	web                   *http.Client
	home                  string
}

func newMatrixPerson(t *testing.T, name string) *matrixPerson {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &matrixPerson{name: name, email: strings.ToLower(name) + "@example.test", password: "quartz meridian " + strings.ToLower(name),
		web: &http.Client{Jar: jar}, home: t.TempDir()}
}

// redeem creates p's account from an invitation link and signs p in.
func (f *teamsAgentFixture) redeem(p *matrixPerson, link string) {
	f.t.Helper()
	var out struct{ ID int64 }
	f.send(p.web, "POST", "/api/auth/invite", nil, fmt.Sprintf(`{"token":%q,"name":%q,"password":%q}`, linkToken(f.t, link), p.name, p.password), 200, &out)
	p.id = out.ID
}

// joinTeam invites p to team as a member (issued by admin) and redeems it
// as a new account.
func (f *teamsAgentFixture) joinTeam(admin *http.Client, team int64, p *matrixPerson) {
	f.t.Helper()
	var invite struct{ URL string }
	f.send(admin, "POST", fmt.Sprintf("/api/teams/%d/invitations", team), nil, fmt.Sprintf(`{"email":%q,"role":"member"}`, p.email), 201, &invite)
	f.redeem(p, invite.URL)
}

// login signs p in to the CLI at f.origin.
func (f *teamsAgentFixture) login(p *matrixPerson) {
	f.t.Helper()
	if code, text := f.runCLI(p.home, p.password, nil, "", append([]string{"auth", "login", "--email", p.email}, f.url()...)...); code != 0 {
		f.t.Fatalf("%s CLI login exited %d: %s", p.name, code, text)
	}
}

// as runs the CLI as p and requires exit code want. A mismatch names the
// boundary and the command, never the output (which may hold private
// work) unless the command was expected to succeed.
func (f *teamsAgentFixture) as(p *matrixPerson, boundary string, want int, env map[string]string, args ...string) string {
	f.t.Helper()
	code, text := f.runCLI(p.home, p.password, env, "", args...)
	if code != want {
		detail := ""
		if want == 0 {
			detail = ": " + text
		}
		f.t.Fatalf("%s: %v exited %d, want %d%s", boundary, args, code, want, detail)
	}
	return text
}

// refused sends a request that must fail with status and, when code is
// set, that error code.
func (f *teamsAgentFixture) refused(h *http.Client, boundary, method, path string, headers http.Header, body string, status int, code string) {
	f.t.Helper()
	var out struct{ Code string }
	f.send(h, method, path, headers, body, status, &out)
	if code != "" && out.Code != code {
		f.t.Fatalf("%s: %s %s code %q, want %q", boundary, method, path, out.Code, code)
	}
}

// raw is the body of a GET that must answer 200.
func (f *teamsAgentFixture) raw(h *http.Client, path string, headers http.Header) string {
	f.t.Helper()
	var b json.RawMessage
	f.send(h, "GET", path, headers, "", 200, &b)
	return string(b)
}

// work creates a task with a prompt in team; extra is appended to the body.
func (f *teamsAgentFixture) work(h *http.Client, team, project int64, title, prompt, extra string) int64 {
	f.t.Helper()
	var out struct{ ID int64 }
	f.send(h, "POST", "/api/tasks", teamHeader(team), fmt.Sprintf(`{"projectId":%d,"title":%q,"prompt":%q,"runBy":"agent"%s}`, project, title, prompt, extra), 201, &out)
	return out.ID
}

func hasMarkers(t *testing.T, boundary, text string, markers ...string) {
	t.Helper()
	for _, m := range markers {
		if !strings.Contains(text, m) {
			t.Fatalf("%s: missing marker %q", boundary, m)
		}
	}
}

func lacksMarkers(t *testing.T, boundary, text string, markers ...string) {
	t.Helper()
	for _, m := range markers {
		if strings.Contains(text, m) {
			t.Fatalf("%s: leaked marker %q", boundary, m)
		}
	}
}

// surface reads tasks and trees through one transport as one principal.
// Each call returns the output and whether it was refused.
type surface struct {
	label     string
	listTasks func() (string, bool)
	listTrees func() (string, bool)
	task      func(id int64) (string, bool)
	tree      func(id int64) (string, bool)
}

func restSurface(f *teamsAgentFixture, label string, h *http.Client, headers http.Header) surface {
	get := func(path string) (string, bool) {
		f.t.Helper()
		req, err := http.NewRequestWithContext(f.t.Context(), "GET", f.origin+path, nil)
		if err != nil {
			f.t.Fatal(err)
		}
		for k, v := range headers {
			req.Header[k] = v
		}
		resp, err := h.Do(req)
		if err != nil {
			f.t.Fatalf("%s: GET %s: %v", label, path, err)
		}
		defer resp.Body.Close()
		var b strings.Builder
		if _, err := bufio.NewReader(resp.Body).WriteTo(&b); err != nil {
			f.t.Fatalf("%s: GET %s: %v", label, path, err)
		}
		if resp.StatusCode != 200 && resp.StatusCode != 404 && resp.StatusCode != 403 {
			f.t.Fatalf("%s: GET %s: status %d, want 200, 403 or 404", label, path, resp.StatusCode)
		}
		return b.String(), resp.StatusCode != 200
	}
	return surface{
		label:     label,
		listTasks: func() (string, bool) { return get("/api/tasks?finished=all") },
		listTrees: func() (string, bool) { return get("/api/trees?all=1") },
		task:      func(id int64) (string, bool) { return get(fmt.Sprintf("/api/tasks/%d", id)) },
		tree:      func(id int64) (string, bool) { return get(fmt.Sprintf("/api/trees/%d", id)) },
	}
}

// cliSurface runs the CLI as p with env and extra flags (--human --team,
// or none for an agent credential in env).
func cliSurface(f *teamsAgentFixture, label string, p *matrixPerson, env map[string]string, extra ...string) surface {
	run := func(args ...string) (string, bool) {
		f.t.Helper()
		code, text := f.runCLI(p.home, p.password, env, "", append(args, extra...)...)
		return text, code != 0
	}
	id := func(n int64) string { return strconv.FormatInt(n, 10) }
	return surface{
		label:     label,
		listTasks: func() (string, bool) { return run("task", "ls", "--json", "--finished", "all") },
		listTrees: func() (string, bool) { return run("tree", "ls", "--all", "--json") },
		task:      func(n int64) (string, bool) { return run("task", "show", id(n), "--json") },
		tree:      func(n int64) (string, bool) { return run("tree", "show", id(n), "--json") },
	}
}

func mcpSurface(t *testing.T, label string, s *mcp.ClientSession) surface {
	call := func(tool string, args map[string]any) (string, bool) {
		t.Helper()
		out, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			return err.Error(), true
		}
		return mcpText(out), out.IsError
	}
	return surface{
		label:     label,
		listTasks: func() (string, bool) { return call("list_tasks", map[string]any{"finished": "all"}) },
		listTrees: func() (string, bool) { return call("list_trees", map[string]any{"all": true}) },
		task:      func(n int64) (string, bool) { return call("get_task", map[string]any{"id": n}) },
		tree:      func(n int64) (string, bool) { return call("get_tree", map[string]any{"id": n}) },
	}
}

// stdioMCP starts `stage mcp` over stdio with the agent credential file.
func stdioMCP(t *testing.T, file string) (*mcp.ClientSession, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "mcp")
	cmd.Env = append(os.Environ(), "SERVE_TEST_STAGE_CLI=1", "STAGE_AGENT_CREDENTIAL_FILE="+file)
	s, err := mcp.NewClient(&mcp.Implementation{Name: "teams matrix stdio", Version: "1"}, nil).Connect(t.Context(), &mcp.CommandTransport{Command: cmd}, nil)
	if err == nil {
		t.Cleanup(func() { _ = s.Close() })
	}
	return s, err
}

// httpMCP connects to the server's HTTP MCP with the agent credential file.
func httpMCP(t *testing.T, origin, file string) (*mcp.ClientSession, error) {
	t.Helper()
	cred := loadCLICredential(t, file)
	h := &http.Client{Transport: credentialTransport{http.DefaultTransport, cred.Token}}
	s, err := mcp.NewClient(&mcp.Implementation{Name: "teams matrix http", Version: "1"}, nil).Connect(t.Context(),
		&mcp.StreamableClientTransport{Endpoint: origin + "/mcp", HTTPClient: h, DisableStandaloneSSE: true}, nil)
	if err == nil {
		t.Cleanup(func() { _ = s.Close() })
	}
	return s, err
}

// sseStream is a native-EventSource-style stream (no custom headers): its
// event names in order, and ended once the server closes it.
type sseStream struct {
	events <-chan string
	ended  <-chan struct{}
}

// watchStream opens url with h and requires status want; on 200 it reads
// the stream until the server ends it or ctx is done.
func watchStream(t *testing.T, ctx context.Context, h *http.Client, url string, want int) sseStream {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := h.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != want || want != 200 {
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("stream %s: status %d, want %d", url, resp.StatusCode, want)
		}
		return sseStream{}
	}
	events, ended := make(chan string, 256), make(chan struct{})
	go func() {
		defer close(ended)
		defer resp.Body.Close()
		r := bufio.NewReader(resp.Body)
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if name, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "event: "); ok {
				select {
				case events <- name:
				default:
				}
			}
		}
	}()
	return sseStream{events, ended}
}

// await waits (bounded) for the named event; ending first fails.
func (s sseStream) await(t *testing.T, boundary, name string) {
	t.Helper()
	deadline := time.After(30 * time.Second)
	for {
		select {
		case got := <-s.events:
			if got == name {
				return
			}
		case <-s.ended:
			for {
				select {
				case got := <-s.events:
					if got == name {
						return
					}
				default:
					t.Fatalf("%s: stream ended before %q", boundary, name)
				}
			}
		case <-deadline:
			t.Fatalf("%s: no %q within 30s", boundary, name)
		}
	}
}

// awaitEnd waits (bounded) for the server to end the stream.
func (s sseStream) awaitEnd(t *testing.T, boundary string) {
	t.Helper()
	select {
	case <-s.ended:
	case <-time.After(30 * time.Second):
		t.Fatalf("%s: stream still open after 30s", boundary)
	}
}

// open fails when the server has ended the stream.
func (s sseStream) open(t *testing.T, boundary string) {
	t.Helper()
	select {
	case <-s.ended:
		t.Fatalf("%s: stream ended", boundary)
	default:
	}
}

func TestTeamsMatrixAcrossTransports(t *testing.T) {
	teamsMatrixAcrossTransports(t, cfg)
}

// teamsMatrixAcrossTransports is the ADR 0033 two-team acceptance matrix
// (#910) over the complete Teams v1 process: REST with cookie jars, the
// CLI with people's logins and team-bound agent credentials, stdio MCP,
// HTTP MCP and native SSE. The default team plays Red. Cast: Owner (user
// 1, Red admin and instance admin, provisions), Alice (Red; owns a
// private task and the private tree P), Bob (Red and Blue, Blue's first
// admin), Charlie (Red only), Nora (no team) and Ivan (instance admin, no
// team). Nora and Ivan reach "no team" the supported way: an invitation
// (Ivan's an instance invitation, which Teams maps to a Red membership),
// then removal from Red; Ivan is promoted to instance admin in between.
// Their Red agent credentials from before the removal are the ones the
// CLI and both MCP transports refuse.
//
// Rows not covered here and where they are: machine M, grants and Blue
// registrations (TestTeamsTwoWorkersOnOneHost and the api teams_start
// tests), live sessions and results (api teams_live and teams_results),
// last-admin refusal (auth TestTeamMembershipRolesRemovalAndLastAdmin and
// api teams_scope).
func teamsMatrixAcrossTransports(t *testing.T, build func(t *testing.T, dataDir string, listens ...string) config.Config) {
	f := newTeamsAgentFixtureWith(t, build)
	red, blue := f.def, f.blue
	redS, blueS := strconv.FormatInt(red, 10), strconv.FormatInt(blue, 10)

	// The cast.
	bob := &matrixPerson{name: "Bob", email: "bob@example.test", password: f.bobPassword, id: f.bobID, web: f.bob, home: f.home}
	var invite struct{ URL string }
	f.send(f.owner, "POST", fmt.Sprintf("/api/teams/%d/invitations", red), nil, `{"email":"bob@example.test","role":"member"}`, 201, &invite)
	f.send(bob.web, "POST", "/api/auth/invite/accept", nil, fmt.Sprintf(`{"token":%q}`, linkToken(t, invite.URL)), 200, nil)
	alice, charlie, nora, ivan := newMatrixPerson(t, "Alice"), newMatrixPerson(t, "Charlie"), newMatrixPerson(t, "Nora"), newMatrixPerson(t, "Ivan")
	f.joinTeam(f.owner, red, alice)
	f.joinTeam(f.owner, red, charlie)
	f.joinTeam(f.owner, red, nora)
	f.send(f.owner, "POST", "/api/admin/invitations", nil, fmt.Sprintf(`{"email":%q}`, ivan.email), 201, &invite)
	f.redeem(ivan, invite.URL)
	f.send(f.owner, "PATCH", fmt.Sprintf("/api/admin/accounts/%d/role", ivan.id), nil, `{"role":"admin"}`, 204, nil)
	for _, p := range []*matrixPerson{bob, alice, charlie, nora, ivan} {
		f.login(p)
	}
	aliceRed := f.rotateAs(alice.home, alice.password, alice.id, red, f.origin, "red.json")
	charlieRed := f.rotateAs(charlie.home, charlie.password, charlie.id, red, f.origin, "red.json")
	noraRed := f.rotateAs(nora.home, nora.password, nora.id, red, f.origin, "red.json")
	ivanRed := f.rotateAs(ivan.home, ivan.password, ivan.id, red, f.origin, "red.json")
	bobRed, bobBlue := f.rotate(red, f.origin, "red.json"), f.rotate(blue, f.origin, "blue.json")
	for _, p := range []*matrixPerson{nora, ivan} {
		f.send(f.owner, "DELETE", fmt.Sprintf("/api/teams/%d/members/%d", red, p.id), nil, "", 204, nil)
		var mine []struct{ ID int64 }
		f.send(p.web, "GET", "/api/teams", nil, "", 200, &mine)
		if len(mine) != 0 {
			t.Fatalf("%s still has teams %v", p.name, mine)
		}
	}
	var me struct{ InstanceAdmin bool }
	f.send(ivan.web, "GET", "/api/me", nil, "", 200, &me)
	if !me.InstanceAdmin {
		t.Fatal("Ivan is not an instance admin")
	}

	// The work. Markers name each kind; private ones must never appear
	// outside Alice's own views.
	const (
		redMark, blueMark                            = "matrix-red-team-work", "matrix-blue-team-work"
		secretTitle, secretPrompt                    = "matrix-alice-private-title", "matrix-alice-private-prompt"
		treeTitle, treeMemberTitle, treeMemberPrompt = "matrix-tree-p-title", "matrix-tree-p-member", "matrix-tree-p-prompt"
	)
	private := []string{secretTitle, secretPrompt, treeTitle, treeMemberTitle, treeMemberPrompt}
	redTask := f.work(f.owner, red, f.ownerProj, redMark, "red prompt", "")
	bobClaim := f.work(alice.web, red, f.ownerProj, "red claim for bob", "c", "")
	charlieClaim := f.work(charlie.web, red, f.ownerProj, "red claim for charlie", "c", "")
	blueTask := f.work(bob.web, blue, f.bluePj, blueMark, "blue prompt", "")
	secret := f.work(alice.web, red, f.ownerProj, secretTitle, secretPrompt, `,"visibility":"private"`)
	member := f.work(alice.web, red, f.ownerProj, treeMemberTitle, treeMemberPrompt, `,"visibility":"private"`)
	var tree struct {
		ID         int64
		Visibility string
	}
	f.send(alice.web, "POST", "/api/trees", teamHeader(red), fmt.Sprintf(`{"title":%q,"visibility":"private","runBy":"agent","tasks":[{"taskId":%d}]}`, treeTitle, member), 201, &tree)
	if tree.Visibility != "private" {
		t.Fatalf("tree P visibility %q", tree.Visibility)
	}
	treeP := tree.ID

	// Red team work: Alice and Charlie (sole team, no selector) and Bob
	// (with Red) see and edit it over REST.
	people := []struct {
		p       *matrixPerson
		headers http.Header
	}{{alice, nil}, {alice, teamHeader(red)}, {bob, teamHeader(red)}, {charlie, nil}, {charlie, teamHeader(red)}}
	for _, v := range people {
		boundary := fmt.Sprintf("REST %s red %v", v.p.name, v.headers != nil)
		hasMarkers(t, boundary, f.raw(v.p.web, fmt.Sprintf("/api/tasks/%d", redTask), v.headers), redMark)
		f.send(v.p.web, "PATCH", fmt.Sprintf("/api/tasks/%d", redTask), v.headers, fmt.Sprintf(`{"title":%q}`, redMark+" edited by "+v.p.name), 200, nil)
		lacksMarkers(t, boundary, f.raw(v.p.web, "/api/tasks?finished=all", v.headers), blueMark)
	}
	// No selector: Bob is ambiguous, Nora and Ivan have no team.
	f.refused(bob.web, "REST Bob no selector", "GET", fmt.Sprintf("/api/tasks/%d", redTask), nil, "", 400, "team_required")
	for _, p := range []*matrixPerson{nora, ivan} {
		for _, team := range []int64{red, blue} {
			boundary := fmt.Sprintf("REST %s team %d", p.name, team)
			f.refused(p.web, boundary, "GET", fmt.Sprintf("/api/tasks/%d", redTask), teamHeader(team), "", 403, "team_forbidden")
			f.refused(p.web, boundary, "GET", "/api/projects", teamHeader(team), "", 403, "team_forbidden")
			f.refused(p.web, boundary, "PATCH", fmt.Sprintf("/api/tasks/%d", redTask), teamHeader(team), `{"title":"x"}`, 403, "team_forbidden")
			f.refused(p.web, boundary, "POST", "/api/projects", teamHeader(team), `{"title":"intruder"}`, 403, "team_forbidden")
			f.refused(p.web, boundary, "POST", "/api/tasks", teamHeader(team), fmt.Sprintf(`{"projectId":%d,"title":"intruder","prompt":"p"}`, f.ownerProj), 403, "team_forbidden")
		}
		f.refused(p.web, "REST "+p.name+" no selector", "GET", "/api/projects", nil, "", 403, "team_forbidden")
		f.refused(p.web, "REST "+p.name+" no selector", "POST", "/api/projects", nil, `{"title":"intruder"}`, 403, "team_forbidden")
	}
	// Blue work: only Bob with Blue.
	hasMarkers(t, "REST Bob blue", f.raw(bob.web, fmt.Sprintf("/api/tasks/%d", blueTask), teamHeader(blue)), blueMark)
	lacksMarkers(t, "REST Bob blue list", f.raw(bob.web, "/api/tasks?finished=all", teamHeader(blue)), redMark)
	for _, p := range []*matrixPerson{alice, charlie, nora, ivan} {
		f.refused(p.web, "REST "+p.name+" blue", "GET", fmt.Sprintf("/api/tasks/%d", blueTask), teamHeader(blue), "", 403, "team_forbidden")
	}
	f.refused(bob.web, "REST Bob blue task in red", "GET", fmt.Sprintf("/api/tasks/%d", blueTask), teamHeader(red), "", 404, "")

	// CLI with people's logins: the same rows.
	for _, v := range []struct {
		p    *matrixPerson
		team []string
	}{{alice, nil}, {bob, []string{"--team", redS}}, {charlie, nil}} {
		boundary := "CLI " + v.p.name + " red"
		args := append(append([]string{"task", "show", strconv.FormatInt(redTask, 10), "--human", "--json"}, v.team...), f.url()...)
		hasMarkers(t, boundary, f.as(v.p, boundary, 0, nil, args...), redMark)
	}
	if text := f.as(bob, "CLI Bob no selector", 1, nil, append([]string{"task", "show", strconv.FormatInt(redTask, 10), "--human"}, f.url()...)...); !strings.Contains(text, "--team ID") {
		t.Fatal("CLI Bob no selector: missing the --team hint")
	}
	hasMarkers(t, "CLI Bob blue", f.as(bob, "CLI Bob blue", 0, nil, append([]string{"task", "show", strconv.FormatInt(blueTask, 10), "--human", "--json", "--team", blueS}, f.url()...)...), blueMark)
	for _, p := range []*matrixPerson{alice, charlie} {
		f.as(p, "CLI "+p.name+" blue", 1, nil, append([]string{"task", "ls", "--human", "--team", blueS}, f.url()...)...)
		f.as(p, "CLI "+p.name+" blue agent", 1, nil, append([]string{"auth", "agent", "rotate", "--out", filepath.Join(p.home, "agents", "blue.json"), "--team", blueS, "--target", f.origin}, f.url()...)...)
	}
	for _, p := range []*matrixPerson{nora, ivan} {
		for _, sel := range [][]string{nil, {"--team", redS}, {"--team", blueS}} {
			boundary := fmt.Sprintf("CLI %s %v", p.name, sel)
			f.as(p, boundary, 1, nil, append(append([]string{"task", "ls", "--human"}, sel...), f.url()...)...)
			f.as(p, boundary, 1, nil, append(append([]string{"projects", "ls", "--human"}, sel...), f.url()...)...)
			f.as(p, boundary, 1, nil, append(append([]string{"task", "new", "--human", "--project", strconv.FormatInt(f.ownerProj, 10), "--title", "intruder", "--prompt", "p"}, sel...), f.url()...)...)
			f.as(p, boundary+" agent", 1, nil, append(append([]string{"auth", "agent", "rotate", "--out", filepath.Join(p.home, "agents", "new.json"), "--target", f.origin}, sel...), f.url()...)...)
		}
	}

	// Agents: Bob's Blue credential sees only Blue.
	bobBlueCLI := cliSurface(f, "CLI Bob blue agent", bob, agentEnv(bobBlue))
	text, refusedErr := bobBlueCLI.listTasks()
	if refusedErr {
		t.Fatal("CLI Bob blue agent: list refused")
	}
	hasMarkers(t, bobBlueCLI.label, text, blueMark)
	lacksMarkers(t, bobBlueCLI.label, text, append(private, redMark)...)

	// Nora's and Ivan's Red agent credentials from before their removal
	// are refused over the CLI, stdio MCP and HTTP MCP.
	for _, v := range []struct {
		p    *matrixPerson
		file string
	}{{nora, noraRed}, {ivan, ivanRed}} {
		f.as(v.p, "CLI "+v.p.name+" stale agent", 1, agentEnv(v.file), "task", "ls")
		f.as(v.p, "CLI "+v.p.name+" stale agent", 1, agentEnv(v.file), "task", "show", strconv.FormatInt(redTask, 10))
		f.as(v.p, "CLI "+v.p.name+" stale agent", 1, agentEnv(v.file), "task", "claim", strconv.FormatInt(charlieClaim, 10), "--as", "intruder")
		if s, err := stdioMCP(t, v.file); err == nil {
			if text, refused := mcpSurface(t, "", s).listTasks(); !refused {
				lacksMarkers(t, "stdio MCP "+v.p.name+" stale agent", text, redMark)
				t.Fatalf("stdio MCP %s: a removed member's agent credential listed Red tasks", v.p.name)
			}
		}
		if s, err := httpMCP(t, f.origin, v.file); err == nil {
			if text, refused := mcpSurface(t, "", s).listTasks(); !refused {
				lacksMarkers(t, "HTTP MCP "+v.p.name+" stale agent", text, redMark)
				t.Fatalf("HTTP MCP %s: a removed member's agent credential listed Red tasks", v.p.name)
			}
		}
	}

	// Private task and tree P: Alice over every transport; Bob's and
	// Charlie's people and agents see them as absent.
	connect := func(label, file string) (surface, surface) {
		t.Helper()
		s, err := stdioMCP(t, file)
		if err != nil {
			t.Fatalf("stdio MCP %s: %v", label, err)
		}
		h, err := httpMCP(t, f.origin, file)
		if err != nil {
			t.Fatalf("HTTP MCP %s: %v", label, err)
		}
		return mcpSurface(t, "stdio MCP "+label, s), mcpSurface(t, "HTTP MCP "+label, h)
	}
	aliceStdio, aliceHTTP := connect("Alice", aliceRed)
	bobStdio, bobHTTP := connect("Bob red", bobRed)
	charlieStdio, charlieHTTP := connect("Charlie", charlieRed)
	human := append([]string{"--human"}, f.url()...)
	owners := []surface{
		restSurface(f, "REST Alice", alice.web, nil),
		restSurface(f, "REST Alice red", alice.web, teamHeader(red)),
		cliSurface(f, "CLI Alice", alice, nil, human...),
		cliSurface(f, "CLI Alice agent", alice, agentEnv(aliceRed)),
		aliceStdio, aliceHTTP,
	}
	others := []surface{
		restSurface(f, "REST Bob red", bob.web, teamHeader(red)),
		restSurface(f, "REST Charlie", charlie.web, nil),
		cliSurface(f, "CLI Bob red", bob, nil, append(human, "--team", redS)...),
		cliSurface(f, "CLI Charlie", charlie, nil, human...),
		cliSurface(f, "CLI Bob red agent", bob, agentEnv(bobRed)),
		cliSurface(f, "CLI Charlie agent", charlie, agentEnv(charlieRed)),
		bobStdio, bobHTTP, charlieStdio, charlieHTTP,
	}
	for _, s := range owners {
		text, refused := s.listTasks()
		if refused {
			t.Fatalf("%s: task list refused", s.label)
		}
		hasMarkers(t, s.label+" tasks", text, redMark, secretTitle, treeMemberTitle)
		lacksMarkers(t, s.label+" tasks", text, blueMark)
		if text, refused = s.listTrees(); refused {
			t.Fatalf("%s: tree list refused", s.label)
		}
		hasMarkers(t, s.label+" trees", text, treeTitle)
		if text, refused = s.task(secret); refused {
			t.Fatalf("%s: private task refused to its owner", s.label)
		}
		hasMarkers(t, s.label+" private task", text, secretTitle, secretPrompt)
		if text, refused = s.tree(treeP); refused {
			t.Fatalf("%s: tree P refused to its owner", s.label)
		}
		hasMarkers(t, s.label+" tree P", text, treeTitle, treeMemberTitle)
	}
	for _, s := range others {
		text, refused := s.listTasks()
		if refused {
			t.Fatalf("%s: task list refused", s.label)
		}
		hasMarkers(t, s.label+" tasks", text, redMark)
		lacksMarkers(t, s.label+" tasks", text, append(private, blueMark)...)
		if text, refused = s.listTrees(); refused {
			t.Fatalf("%s: tree list refused", s.label)
		}
		lacksMarkers(t, s.label+" trees", text, private...)
		for _, read := range []struct {
			what string
			fn   func(int64) (string, bool)
			id   int64
		}{{"private task", s.task, secret}, {"tree P member", s.task, member}, {"tree P", s.tree, treeP}} {
			text, refused := read.fn(read.id)
			if !refused {
				t.Fatalf("%s: %s %d was readable", s.label, read.what, read.id)
			}
			lacksMarkers(t, s.label+" "+read.what, text, private...)
		}
	}

	// Agent claims without a destination: Bob's and Charlie's agents claim
	// visible Red work; nobody but Alice's agent claims P; no Red agent
	// claims Blue work.
	f.as(bob, "CLI Bob red agent claim", 0, agentEnv(bobRed), "task", "claim", strconv.FormatInt(bobClaim, 10), "--as", "bob-red-agent")
	f.as(charlie, "CLI Charlie agent claim", 0, agentEnv(charlieRed), "task", "claim", strconv.FormatInt(charlieClaim, 10), "--as", "charlie-agent")
	for _, v := range []struct {
		p    *matrixPerson
		file string
	}{{bob, bobRed}, {charlie, charlieRed}} {
		for _, id := range []int64{member, secret, blueTask} {
			text := f.as(v.p, "CLI "+v.p.name+" agent claim", 1, agentEnv(v.file), "task", "claim", strconv.FormatInt(id, 10), "--as", "intruder")
			lacksMarkers(t, "CLI "+v.p.name+" agent claim", text, private...)
		}
	}
	f.as(alice, "CLI Alice agent claim P", 0, agentEnv(aliceRed), "task", "claim", strconv.FormatInt(member, 10), "--as", "alice-agent")
	f.as(alice, "CLI Alice agent claim blue", 1, agentEnv(aliceRed), "task", "claim", strconv.FormatInt(blueTask, 10), "--as", "alice-agent")

	// Ivan provisions a team and its first admin, which gives him no team
	// data; Nora cannot provision at all.
	var gray struct{ ID int64 }
	f.send(ivan.web, "POST", "/api/admin/teams", nil, `{"name":"Gray"}`, 201, &gray)
	f.send(ivan.web, "POST", fmt.Sprintf("/api/admin/teams/%d/first-admin-invitations", gray.ID), nil, `{"email":"gray-admin@example.test"}`, 201, nil)
	lacksMarkers(t, "REST Ivan admin teams", f.raw(ivan.web, "/api/admin/teams", nil), append(private, redMark, blueMark, "Default project", "Blue project")...)
	var mine []struct{ ID int64 }
	f.send(ivan.web, "GET", "/api/teams", nil, "", 200, &mine)
	if len(mine) != 0 {
		t.Fatalf("provisioning gave Ivan teams %v", mine)
	}
	for _, team := range []int64{red, blue, gray.ID} {
		boundary := fmt.Sprintf("REST Ivan team %d", team)
		f.refused(ivan.web, boundary, "GET", fmt.Sprintf("/api/teams/%d", team), nil, "", 403, "")
		f.refused(ivan.web, boundary, "GET", fmt.Sprintf("/api/teams/%d/members", team), nil, "", 403, "")
		f.refused(ivan.web, boundary, "GET", "/api/tasks", teamHeader(team), "", 403, "team_forbidden")
	}
	f.refused(nora.web, "REST Nora provision", "POST", "/api/admin/teams", nil, `{"name":"Nope"}`, 403, "")
	f.refused(nora.web, "REST Nora admin teams", "GET", "/api/admin/teams", nil, "", 403, "")

	// Native SSE: Nora, Ivan (and Alice for Blue) cannot open a team's
	// stream; Bob's Red stream ends when he leaves Red while his Blue
	// stream and Blue CLI keep working.
	stream := func(team int64) string { return fmt.Sprintf("%s/api/notifications/stream?teamId=%d", f.origin, team) }
	for _, p := range []*matrixPerson{nora, ivan} {
		watchStream(t, t.Context(), p.web, stream(red), 403)
		watchStream(t, t.Context(), p.web, stream(blue), 403)
	}
	watchStream(t, t.Context(), alice.web, stream(blue), 403)
	bobRedStream := watchStream(t, t.Context(), bob.web, stream(red), 200)
	bobBlueStream := watchStream(t, t.Context(), bob.web, stream(blue), 200)
	bobRedStream.await(t, "SSE Bob red", "hello")
	bobBlueStream.await(t, "SSE Bob blue", "hello")
	aliceStream := watchStream(t, t.Context(), alice.web, stream(red), 200)
	aliceStream.await(t, "SSE Alice red", "hello")

	f.send(f.owner, "DELETE", fmt.Sprintf("/api/teams/%d/members/%d", red, bob.id), nil, "", 204, nil)
	bobRedStream.await(t, "SSE Bob red after removal", "team-ended")
	bobRedStream.awaitEnd(t, "SSE Bob red after removal")
	bobBlueStream.open(t, "SSE Bob blue after Red removal")
	text, refusedErr = bobBlueCLI.listTasks()
	if refusedErr {
		t.Fatal("CLI Bob blue agent after Red removal: refused")
	}
	hasMarkers(t, "CLI Bob blue agent after Red removal", text, blueMark)
	hasMarkers(t, "CLI Bob blue after Red removal", f.as(bob, "CLI Bob blue after Red removal", 0, nil, append([]string{"task", "show", strconv.FormatInt(blueTask, 10), "--human", "--json", "--team", blueS}, f.url()...)...), blueMark)
	f.as(bob, "CLI Bob red agent after removal", 1, agentEnv(bobRed), "task", "ls")
	f.as(bob, "CLI Bob red after removal", 1, nil, append([]string{"task", "ls", "--human", "--team", redS}, f.url()...)...)
	if text, refused := bobStdio.listTasks(); !refused {
		lacksMarkers(t, "stdio MCP Bob red after removal", text, redMark)
		t.Fatal("stdio MCP Bob red after removal: listed")
	}
	f.refused(bob.web, "REST Bob red after removal", "GET", "/api/projects", teamHeader(red), "", 403, "team_forbidden")
	f.refused(bob.web, "REST Bob after removal, no selector", "GET", "/api/projects", nil, "", 400, "team_required")
	watchStream(t, t.Context(), bob.web, stream(red), 403)
	reopened := watchStream(t, t.Context(), bob.web, stream(blue), 200)
	reopened.await(t, "SSE Bob blue reopened", "hello")
	bobBlueStream.open(t, "SSE Bob blue after Red removal")
	aliceStream.open(t, "SSE Alice red after Bob's removal")
}

// Paired production controls for the matrix: the normal construction
// (serve.Run, legacy) is what ships until cutover. A personal server on
// the private socket boots and serves with no team surface and ignores
// Stage-Team-Id; a legacy shared server has no Teams routes. Shared setup
// stays sticky under serve.Run: TestSharedDataNeverStartsPersonalRuntime
// (SQLite) and TestPostgresSharedDataNeverStartsPersonalRuntime prove it,
// and TestRolloutTeamsKeepsSharedBoot proves the same under Teams.
func TestTeamsMatrixProductionControls(t *testing.T) {
	short := isolate(t)

	// Personal, private socket.
	personal := start(t, cfg(t, filepath.Join(short, "p"), "unix:"+filepath.Join(short, "p.sock")), newT3())
	if personal.ready.Teams().Enabled() {
		t.Fatalf("serve.Run selected %s", personal.ready.Teams())
	}
	if h := health(t, personal.ready.Listeners[0]); h.SharedAccess || h.SetupPending {
		t.Fatalf("personal startup left personal mode: %+v", h)
	}
	const personalTitle = "Personal matrix work"
	if _, err := clientFor(personal.ready.Listeners[0]).CreateProject(t.Context(), personalTitle); err != nil {
		t.Fatal(err)
	}
	hc, base := httpFor(personal.ready.Listeners[0])
	for _, selector := range []string{"999999", "abc"} {
		req := transportRequest{method: "GET", path: "/api/projects", headers: http.Header{api.TeamHeader: {selector}}}
		var projects json.RawMessage
		req.send(t, hc, base, 200, &projects)
		hasMarkers(t, "personal projects with selector "+selector, string(projects), personalTitle)
	}
	(transportRequest{method: "GET", path: "/api/teams"}).send(t, hc, base, 404, nil)
	var me map[string]any
	(transportRequest{method: "GET", path: "/api/me"}).send(t, hc, base, 200, &me)
	if _, ok := me["instanceAdmin"]; ok {
		t.Fatal("personal /api/me reports instanceAdmin (the app's Teams switch)")
	}
	ctx, cancel := context.WithCancel(t.Context())
	s := watchStream(t, ctx, hc, base+"/api/notifications/stream?teamId=999999", 200)
	s.await(t, "personal stream with teamId", "hello")
	cancel()
	if err := personal.stop(t); err != nil {
		t.Fatal(err)
	}

	// Legacy shared server: Teams routes are absent, the selector ignored.
	addr := freePort(t)
	c := cfg(t, filepath.Join(short, "s"), addr)
	c.PublicURL = "http://" + addr
	c.MultiUser = new(true)
	output := &syncBuffer{}
	shared, _ := startSharedOwnerWith(t, serve.Run, serve.Options{Config: c, BootstrapOutput: output})
	if shared.ready.Teams().Enabled() {
		t.Fatalf("serve.Run selected %s", shared.ready.Teams())
	}
	owner := &http.Client{}
	owner.Jar, _ = cookiejar.New(nil)
	claimBrowser(t, owner, c.PublicURL, output.String())
	send := func(method, path string, headers http.Header, body string, want int, out any) {
		t.Helper()
		req := transportRequest{method: method, path: path, headers: headers, body: body}
		if method != "GET" {
			req.origin = c.PublicURL
		}
		req.send(t, owner, c.PublicURL, want, out)
	}
	for _, path := range []string{"/api/teams", "/api/teams/1", "/api/teams/1/members", "/api/admin/teams", "/api/admin/teams/1/first-admin-invitations"} {
		send("GET", path, nil, "", 404, nil)
	}
	send("POST", "/api/admin/teams", nil, `{"name":"Blue"}`, 404, nil)
	send("POST", "/api/auth/invite/accept", nil, `{"token":"x"}`, 404, nil)
	me = nil
	send("GET", "/api/me", nil, "", 200, &me)
	if _, ok := me["instanceAdmin"]; ok {
		t.Fatal("legacy shared /api/me reports instanceAdmin (the app's Teams switch)")
	}
	send("POST", "/api/projects", http.Header{api.TeamHeader: {"999999"}}, `{"title":"Legacy shared work"}`, 201, nil)
	var projects json.RawMessage
	send("GET", "/api/projects", http.Header{api.TeamHeader: {"abc"}}, "", 200, &projects)
	hasMarkers(t, "legacy shared projects with selector", string(projects), "Legacy shared work")
}
