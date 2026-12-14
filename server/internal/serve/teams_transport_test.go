package serve_test

import (
	"bufio"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/serve"
	"github.com/flexdinesh/stage/server/internal/t3"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// headerTransport adds fixed headers to every request.
type headerTransport struct {
	http.RoundTripper
	headers http.Header
}

func (h headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for k, v := range h.headers {
		r.Header[k] = v
	}
	return h.RoundTripper.RoundTrip(r)
}

func teamHeader(id int64) http.Header { return http.Header{api.TeamHeader: {strconv.FormatInt(id, 10)}} }

// openStream opens a native-EventSource-style stream (no custom headers)
// and returns a channel that closes when the server ends it.
func openStream(t *testing.T, h *http.Client, url string) <-chan struct{} {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), "GET", url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := h.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		_ = resp.Body.Close()
		t.Fatalf("stream %s: status %d", url, resp.StatusCode)
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		defer resp.Body.Close()
		r := bufio.NewReader(resp.Body)
		for {
			if _, err := r.ReadString('\n'); err != nil {
				return
			}
		}
	}()
	return ended
}

// Teams v1 over the real transports (docs/api.md "Team selection"): one
// browser cookie, two tabs selecting different teams at once, a native
// stream pinned by ?teamId= that ends when its membership does, forged
// selectors, the preserved origin policy, and HTTP MCP pinned by the
// header or by a team-bound agent credential.
func TestTeamsRequestScopeThroughHTTPSProxy(t *testing.T) {
	short := isolate(t)
	upstream := freePort(t)
	proxy := proxyFor(t, upstream)
	origin := proxy.URL
	c := cfg(t, filepath.Join(short, "data"), upstream, "unix:"+filepath.Join(short, "product.sock"))
	c.PublicURL = origin
	c.MultiUser = new(true)
	output := &syncBuffer{}
	i, _ := startSharedOwnerWith(t, serve.RunTeams, serve.Options{Config: c, BootstrapOutput: output, HarnessOverrides: map[string]any{t3.Kind: newT3()}})
	if !i.ready.Teams().Enabled() {
		t.Fatal("RunTeams composed a legacy server")
	}
	owner, ada, bob := browserClient(t, proxy), browserClient(t, proxy), browserClient(t, proxy)
	claimBrowser(t, owner, origin, output.String())
	send := func(h *http.Client, method, path string, headers http.Header, body string, want int, out any) {
		t.Helper()
		req := transportRequest{method: method, path: path, headers: headers, body: body}
		if method != "GET" {
			req.origin = origin
		}
		req.send(t, h, origin, want, out)
	}
	var mine []struct{ ID int64 }
	send(owner, "GET", "/api/teams", nil, "", 200, &mine)
	if len(mine) != 1 {
		t.Fatalf("owner teams = %+v", mine)
	}
	def := mine[0].ID

	// Provision Red with Ada as its first admin; Bob joins both teams.
	var red struct{ ID int64 }
	send(owner, "POST", "/api/admin/teams", nil, `{"name":"Red"}`, 201, &red)
	var invite struct{ URL string }
	send(owner, "POST", fmt.Sprintf("/api/admin/teams/%d/first-admin-invitations", red.ID), nil, `{"email":"ada@example.test"}`, 201, &invite)
	send(ada, "POST", "/api/auth/invite", nil, fmt.Sprintf(`{"token":%q,"name":"Ada","password":"starfish collides tonight"}`, linkToken(t, invite.URL)), 200, nil)
	send(owner, "POST", fmt.Sprintf("/api/teams/%d/invitations", def), nil, `{"email":"bob@example.test","role":"member"}`, 201, &invite)
	var bobAccount struct{ ID int64 }
	send(bob, "POST", "/api/auth/invite", nil, fmt.Sprintf(`{"token":%q,"name":"Bob","password":"starfish collides tonight"}`, linkToken(t, invite.URL)), 200, &bobAccount)
	send(ada, "POST", fmt.Sprintf("/api/teams/%d/invitations", red.ID), nil, `{"email":"bob@example.test","role":"member"}`, 201, &invite)
	send(bob, "POST", "/api/auth/invite/accept", nil, fmt.Sprintf(`{"token":%q}`, linkToken(t, invite.URL)), 200, nil)

	// Two tabs under one cookie, at once: tab A streams the default team
	// through ?teamId= (native EventSource cannot set headers), tab B works
	// in Red. Neither changes the other.
	stream := openStream(t, bob, fmt.Sprintf("%s/api/notifications/stream?teamId=%d", origin, def))
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 5 {
			send(bob, "GET", fmt.Sprintf("/api/teams/%d", red.ID), nil, "", 200, nil)
			// Red reads its own catalog (#895); unconverted routes refuse it.
			send(bob, "GET", "/api/projects", teamHeader(red.ID), "", 200, nil)
			send(bob, "GET", "/api/connections/resolve", teamHeader(red.ID), "", 403, nil)
		}
	}()
	for range 5 {
		send(bob, "GET", "/api/projects", teamHeader(def), "", 200, nil)
	}
	<-done
	send(bob, "GET", "/api/projects", nil, "", 400, nil)
	send(bob, "GET", "/api/projects", http.Header{api.TeamHeader: {"abc"}}, "", 400, nil)
	send(bob, "GET", fmt.Sprintf("/api/projects?teamId=%d", def), nil, "", 400, nil)
	send(ada, "GET", "/api/projects", teamHeader(def), "", 403, nil)
	select {
	case <-stream:
		t.Fatal("another tab's requests ended the default team stream")
	case <-time.After(200 * time.Millisecond):
	}
	// The origin policy still applies before any team decision.
	(transportRequest{method: "POST", path: "/api/projects", origin: "https://other.example", headers: teamHeader(def), body: `{"title":"x"}`}).
		send(t, bob, origin, 403, nil)

	// HTTP MCP: Bob's team-bound agent credential and the header on a
	// person's credential each pin one team.
	var cred struct {
		Token  string
		TeamID int64
	}
	send(bob, "POST", "/api/account/agent-credential", nil, fmt.Sprintf(`{"teamId":%d}`, def), 200, &cred)
	if cred.TeamID != def {
		t.Fatalf("agent credential team = %d", cred.TeamID)
	}
	mcpCall := func(token string, headers http.Header) error {
		t.Helper()
		h := *proxy.Client()
		h.Transport = headerTransport{credentialTransport{proxy.Client().Transport, token}, headers}
		m := mcp.NewClient(&mcp.Implementation{Name: "teams transport test", Version: "1"}, nil)
		s, err := m.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: origin + "/mcp", HTTPClient: &h, DisableStandaloneSSE: true}, nil)
		if err != nil {
			return err
		}
		defer s.Close()
		out, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_projects", Arguments: map[string]any{}})
		if err == nil && out.IsError {
			err = fmt.Errorf("list_projects: %s", mcpText(out))
		}
		return err
	}
	if err := mcpCall(cred.Token, nil); err != nil {
		t.Fatalf("bound agent MCP: %v", err)
	}
	if err := mcpCall(cred.Token, teamHeader(red.ID)); err == nil {
		t.Fatal("a selector overrode the agent credential's team")
	}

	// Removing Bob from the default team ends tab A's stream and retires
	// that team's agent credential; Red keeps working and is never chosen
	// for him without a selector.
	send(owner, "DELETE", fmt.Sprintf("/api/teams/%d/members/%d", def, bobAccount.ID), nil, "", 204, nil)
	select {
	case <-stream:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream outlived its team membership")
	}
	if err := mcpCall(cred.Token, nil); err == nil {
		t.Fatal("a removed membership's agent credential still reached MCP")
	}
	send(bob, "GET", "/api/projects", teamHeader(def), "", 403, nil)
	send(bob, "GET", "/api/projects", nil, "", 400, nil)
	send(bob, "GET", fmt.Sprintf("/api/teams/%d", red.ID), nil, "", 200, nil)
	send(bob, "GET", "/api/me", nil, "", 200, nil)
}
