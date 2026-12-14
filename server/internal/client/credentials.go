package client

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/flexdinesh/stage/server/internal/auth"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/listen"
	"github.com/flexdinesh/stage/server/internal/principal"
)

// Credential is the record stored in an OS-private session or agent file.
type Credential struct {
	Target         string                `json:"target"`
	InstallationID string                `json:"installationId"`
	Audience       store.SessionAudience `json:"audience"`
	ExpiresAt      time.Time             `json:"expiresAt"`
	Token          string                `json:"token"`
	// UserID and TeamID bind a Teams v1 agent credential to one account
	// and team (#892, #902). Both zero: an unbound (pre-Teams) credential.
	UserID int64 `json:"userId,omitempty"`
	TeamID int64 `json:"teamId,omitempty"`
}

// Identity is what a running process pins from its first credential: a
// rotation may change the token and expiry, never these (#902).
type Identity struct {
	Target, InstallationID string
	UserID, TeamID         int64
}

func (c Credential) Identity() Identity {
	return Identity{c.Target, c.InstallationID, c.UserID, c.TeamID}
}

func (Credential) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte("[redacted credential]")) }

func (c Credential) Validate(audience store.SessionAudience) error {
	if audience != store.SessionCLI && audience != store.SessionAgent ||
		c.Audience != audience || c.InstallationID == "" || c.ExpiresAt.IsZero() ||
		c.UserID < 0 || c.TeamID < 0 || (c.UserID == 0) != (c.TeamID == 0) ||
		c.TeamID != 0 && audience != store.SessionAgent {
		return errors.New("invalid Stage credential metadata")
	}
	raw := c.Token
	if audience == store.SessionAgent {
		var scoped bool
		raw, scoped = strings.CutPrefix(raw, principal.AgentTokenPrefix)
		if !scoped {
			return errors.New("use a Stage agent credential in agent configuration")
		}
	}
	value, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	if err != nil || len(value) != 32 {
		return errors.New("invalid Stage credential")
	}
	return nil
}

// CredentialTarget canonicalizes a credential's destination. Shared
// credentials travel only over HTTPS, loopback HTTP, or an exact Unix path.
func CredentialTarget(raw string) (string, error) {
	if strings.HasPrefix(raw, "unix:") {
		addr, err := listen.Parse(raw)
		if err != nil {
			return "", err
		}
		return addr.URL(), nil
	}
	return auth.ParsePublicOrigin(raw)
}

// Failing is a client for baseURL whose every request fails with err: a
// selection the CLI refused before sending anything.
func Failing(baseURL string, err error) *Client {
	c := New(baseURL)
	c.err = err
	return c
}

// WithCredential gives this client an explicit, purpose-specific source.
// Loading per request lets a running stdio MCP process see rotations.
func (c *Client) WithCredential(load func() (Credential, error)) *Client {
	copy := *c
	copy.credential = load
	return &copy
}

// LoadCredential is the client's current credential (zero without one).
func (c *Client) LoadCredential() (Credential, error) {
	if c.credential == nil {
		return Credential{}, nil
	}
	return c.credential()
}

func rejectRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// TeamHeader carries the client's Teams v1 selection (docs/api.md "Team
// selection"); servers without Teams ignore it.
const TeamHeader = "Stage-Team-Id"

// WithTeam selects team (zero: none) on every request this client sends.
// Selection is client-local: the server stores no current team.
func (c *Client) WithTeam(team int64) *Client {
	copy := *c
	copy.team = team
	return &copy
}

// Team is the client's selection (zero: none).
func (c *Client) Team() int64 { return c.team }

func (c *Client) roundTrip(req *http.Request) (*http.Response, error) {
	if c.team != 0 {
		req = req.Clone(req.Context())
		req.Header.Set(TeamHeader, strconv.FormatInt(c.team, 10))
	}
	if c.credential == nil {
		return c.HTTP.Do(req)
	}
	cred, err := c.credential()
	if err != nil {
		return nil, err
	}
	if cred == (Credential{}) {
		return c.HTTP.Do(req)
	}
	if err := cred.Validate(cred.Audience); err != nil {
		return nil, err
	}
	if cred.Audience == store.SessionAgent && !time.Now().Before(cred.ExpiresAt) {
		return nil, errors.New("Stage agent credential expired. Rotate it and update the credential file")
	}
	target, err := CredentialTarget(c.BaseURL)
	if err != nil || target != cred.Target {
		return nil, errors.New("Stage credential is for a different address. Select its configured target")
	}
	if cred.TeamID != 0 && c.team != 0 && c.team != cred.TeamID {
		return nil, fmt.Errorf("Stage agent credential is bound to team %d, not team %d. Use that team's credential", cred.TeamID, c.team)
	}
	if strings.HasPrefix(target, "unix:") && cred.Audience == store.SessionAgent {
		return c.sendAgentSocket(req, target, cred)
	}
	return c.sendBound(req, target, cred.InstallationID, cred.Token)
}

// sendAgentSocket sends a team-bound agent credential to a private agent
// socket (the owner-private agent socket or a worker's private gateway)
// in principal.AgentCredentialHeader, never Authorization, after the same
// single-connection probe shows that socket is an agent socket of the
// credential's installation that accepts agent credentials (#902).
func (c *Client) sendAgentSocket(req *http.Request, target string, cred Credential) (*http.Response, error) {
	if cred.TeamID == 0 {
		return nil, errors.New("Stage agent sockets accept only team-bound agent credentials. Reissue it with stage auth agent rotate --team ID")
	}
	return c.sendVerified(req, target, cred.InstallationID, func(status AccessStatus, req *http.Request) error {
		if !status.AgentOnly || !status.AgentCredentials {
			return errors.New("this Stage socket does not accept agent credentials. Select the private agent socket of a Teams server or its product address")
		}
		req.Header.Set(principal.AgentCredentialHeader, cred.Token)
		return nil
	})
}

// sendBound first probes the target without credentials. The sensitive
// request must reuse that connection and may neither redial nor redirect.
func (c *Client) sendBound(req *http.Request, target, installationID, token string) (*http.Response, error) {
	return c.sendVerified(req, target, installationID, func(status AccessStatus, req *http.Request) error {
		if status.AgentOnly {
			return errors.New("the Stage agent socket accepts agent traffic without a bearer. Use the product address to sign in")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		return nil
	})
}

// sendVerified probes target's access status on the one connection it may
// open, then lets attach check the status and add the credential.
func (c *Client) sendVerified(req *http.Request, target, installationID string, attach func(AccessStatus, *http.Request) error) (*http.Response, error) {
	transport, ok := c.HTTP.Transport.(*http.Transport)
	if c.HTTP.Transport == nil {
		transport, ok = http.DefaultTransport.(*http.Transport)
	}
	if !ok {
		return nil, errors.New("Stage credentials require a direct HTTP transport")
	}
	tr := transport.Clone()
	tr.Proxy = nil
	tr.DialTLSContext, tr.DialTLS = nil, nil
	tr.DisableKeepAlives = false
	tr.MaxIdleConnsPerHost = 1
	dial := tr.DialContext
	if dial == nil {
		dial = (&net.Dialer{Timeout: 30 * time.Second}).DialContext
	}
	var used atomic.Bool
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if !used.CompareAndSwap(false, true) {
			return nil, errors.New("Stage closed the verified connection before credentials could be sent")
		}
		conn, err := dial(ctx, network, addr)
		if err == nil && strings.HasPrefix(target, "http://") {
			if remote, ok := conn.RemoteAddr().(*net.TCPAddr); !ok || !remote.IP.IsLoopback() {
				conn.Close()
				return nil, errors.New("Stage credentials require HTTPS or a loopback connection")
			}
		}
		return conn, err
	}
	h := &http.Client{Transport: tr, Timeout: c.HTTP.Timeout, CheckRedirect: rejectRedirect}
	defer tr.CloseIdleConnections()

	base, err := url.Parse(c.base)
	if err != nil || req.URL.Scheme != base.Scheme || req.URL.Host != base.Host || req.Host != base.Host {
		return nil, errors.New("credential request does not match the Stage address")
	}
	probe, err := http.NewRequestWithContext(req.Context(), http.MethodGet, c.base+"/api/auth/status", nil)
	if err != nil {
		return nil, err
	}
	res, err := h.Do(probe)
	if err != nil {
		return nil, err
	}
	var status AccessStatus
	if _, err := c.readResponse(res, &status); err != nil {
		return nil, err
	}
	switch {
	case status.Mode != string(store.AccessClaimed):
		return nil, errors.New("this Stage server has no active shared accounts")
	case status.InstallationID == "" || status.InstallationID != installationID:
		return nil, errors.New("Stage installation changed at this address. Verify the address before signing in or configuring a credential")
	}
	req = req.Clone(req.Context())
	req.Close = true
	if err := attach(status, req); err != nil {
		return nil, err
	}
	return h.Do(req)
}

func (c *Client) Login(ctx context.Context, installationID, email, password string) (Credential, error) {
	target, err := CredentialTarget(c.BaseURL)
	if err != nil {
		return Credential{}, err
	}
	body, err := json.Marshal(struct{ Email, Password string }{email, password})
	if err != nil {
		return Credential{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/api/auth/cli/login", bytes.NewReader(body))
	if err != nil {
		return Credential{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.sendBound(req, target, installationID, "")
	if err != nil {
		return Credential{}, err
	}
	cred := Credential{Target: target, Audience: store.SessionCLI}
	_, err = c.readResponse(res, &cred)
	if err != nil {
		return Credential{}, err
	}
	if cred.InstallationID != installationID {
		return Credential{}, errors.New("Stage installation changed during sign-in")
	}
	return cred, cred.Validate(store.SessionCLI)
}

func (c *Client) Logout(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/api/auth/logout", nil, nil)
}

type Account struct {
	store.User
	Email  *string             `json:"email"`
	Role   store.AccountRole   `json:"role"`
	Status store.AccountStatus `json:"status"`
}

func (c *Client) Me(ctx context.Context) (Account, error) {
	var account Account
	err := c.do(ctx, http.MethodGet, "/api/me", nil, &account)
	return account, err
}

// RotateAgent replaces the account's agent credential. team (Teams v1
// servers only) binds it to that team; zero sends no body, so a Teams
// server picks the sole team and a legacy server issues an unbound one.
func (c *Client) RotateAgent(ctx context.Context, team int64) (Credential, error) {
	target, err := CredentialTarget(c.BaseURL)
	if err != nil {
		return Credential{}, err
	}
	cred := Credential{Target: target, Audience: store.SessionAgent}
	if err := c.do(ctx, http.MethodPost, "/api/account/agent-credential", agentTeamBody(team), &cred); err != nil {
		return Credential{}, err
	}
	if team != 0 && cred.TeamID != team {
		return Credential{}, fmt.Errorf("Stage issued an agent credential for team %d, not team %d", cred.TeamID, team)
	}
	return cred, cred.Validate(store.SessionAgent)
}

// RevokeAgent revokes the account's agent credential (for team on a Teams
// v1 server; zero: the sole team, or the only credential on legacy).
func (c *Client) RevokeAgent(ctx context.Context, team int64) error {
	return c.do(ctx, http.MethodDelete, "/api/account/agent-credential", agentTeamBody(team), nil)
}

func agentTeamBody(team int64) any {
	if team == 0 {
		return nil
	}
	return struct {
		TeamID int64 `json:"teamId"`
	}{team}
}

// Team is one of the account's memberships (GET /api/teams).
type Team struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

// ErrNoTeams: the server has no Teams v1 routes (personal, pre-Teams).
var ErrNoTeams = errors.New("this Stage server has no teams")

// Teams lists the account's active memberships.
func (c *Client) Teams(ctx context.Context) ([]Team, error) {
	var out []Team
	err := c.do(ctx, http.MethodGet, "/api/teams", nil, &out)
	if IsStatus(err, http.StatusNotFound) {
		return nil, ErrNoTeams
	}
	return out, err
}

// CheckTeam is GET /api/teams/{id}: whether the account may select team.
func (c *Client) CheckTeam(ctx context.Context, team int64) (Team, error) {
	var out Team
	err := c.do(ctx, http.MethodGet, "/api/teams/"+strconv.FormatInt(team, 10), nil, &out)
	return out, err
}

// AcceptTeamInvite accepts a team invitation addressed to the signed-in
// account (POST /api/auth/invite/accept) with its single-use token.
func (c *Client) AcceptTeamInvite(ctx context.Context, token string) (Team, error) {
	var out Team
	err := c.do(ctx, http.MethodPost, "/api/auth/invite/accept", struct {
		Token string `json:"token"`
	}{token}, &out)
	if IsStatus(err, http.StatusNotFound) {
		return out, ErrNoTeams
	}
	return out, err
}

// MCPEndpoint is the server's streamable HTTP MCP endpoint as this client
// reaches it: pass it with MCPHTTPClient to an MCP client transport.
func (c *Client) MCPEndpoint() string { return c.base + "/mcp" }

// MCPHTTPClient sends MCP requests the way this client sends API requests
// (socket dialing, credentials), adding header to each one.
func (c *Client) MCPHTTPClient(header http.Header) *http.Client {
	return &http.Client{Timeout: c.HTTP.Timeout, Transport: mcpTransport{c: c, header: header}}
}

type mcpTransport struct {
	c      *Client
	header http.Header
}

func (t mcpTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.c.err != nil {
		return nil, t.c.err
	}
	req = req.Clone(req.Context())
	for k, vs := range t.header {
		req.Header[k] = vs
	}
	return t.c.roundTrip(req)
}
