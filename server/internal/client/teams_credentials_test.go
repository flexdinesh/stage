package client

import (
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/principal"
	"github.com/flexdinesh/stage/server/internal/testdir"
)

func agentToken() string {
	return principal.AgentTokenPrefix + base64.RawURLEncoding.EncodeToString(make([]byte, 32))
}

func TestCredentialTeamBindingValidation(t *testing.T) {
	base := Credential{Target: "https://stage.example", InstallationID: "i", Audience: store.SessionAgent, ExpiresAt: time.Now().Add(time.Hour), Token: agentToken()}
	for name, tc := range map[string]struct {
		edit func(*Credential)
		ok   bool
	}{
		"unbound":           {func(*Credential) {}, true},
		"bound":             {func(c *Credential) { c.UserID, c.TeamID = 4, 7 }, true},
		"team without user": {func(c *Credential) { c.TeamID = 7 }, false},
		"user without team": {func(c *Credential) { c.UserID = 4 }, false},
		"negative team":     {func(c *Credential) { c.UserID, c.TeamID = 4, -1 }, false},
	} {
		c := base
		tc.edit(&c)
		if err := c.Validate(store.SessionAgent); (err == nil) != tc.ok {
			t.Errorf("%s: validate = %v", name, err)
		}
	}
	cli := base
	cli.Audience, cli.Token = store.SessionCLI, base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	cli.UserID, cli.TeamID = 4, 7
	if cli.Validate(store.SessionCLI) == nil {
		t.Error("a CLI session bound to a team validated: human login stays account-wide")
	}
}

// socketServer serves status on a private Unix socket and records the
// credentials product requests carried.
func socketServer(t *testing.T, status string) (string, *atomic.Int32, *atomic.Value) {
	t.Helper()
	path := filepath.Join(testdir.Short(t), "agent.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	var product atomic.Int32
	var seen atomic.Value
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/auth/status" {
			fmt.Fprint(w, status)
			return
		}
		product.Add(1)
		seen.Store(r.Header.Clone())
		fmt.Fprint(w, `{"projects":[]}`)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return "unix://" + path, &product, &seen
}

func TestAgentSocketCredentialUsesDedicatedHeader(t *testing.T) {
	token := agentToken()
	accepting := `{"mode":"claimed","installationId":"inst","agentOnly":true,"agentCredentials":true}`
	cases := []struct {
		name, status string
		team         int64
		selected     int64
		want         string
		requests     int32
	}{
		{"teams socket", accepting, 7, 0, "", 1},
		{"selection matches", accepting, 7, 7, "", 1},
		{"selection differs", accepting, 7, 8, "bound to team 7", 0},
		{"unbound credential", accepting, 0, 0, "only team-bound", 0},
		{"legacy socket", `{"mode":"claimed","installationId":"inst","agentOnly":true}`, 7, 0, "does not accept agent credentials", 0},
		{"product socket", `{"mode":"claimed","installationId":"inst"}`, 7, 0, "does not accept agent credentials", 0},
		{"other installation", `{"mode":"claimed","installationId":"other","agentOnly":true,"agentCredentials":true}`, 7, 0, "installation changed", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			url, product, seen := socketServer(t, tc.status)
			target, err := CredentialTarget(url)
			if err != nil {
				t.Fatal(err)
			}
			cred := Credential{Target: target, InstallationID: "inst", Audience: store.SessionAgent, ExpiresAt: time.Now().Add(time.Hour), Token: token}
			if tc.team != 0 {
				cred.UserID, cred.TeamID = 4, tc.team
			}
			cl := New(url).WithTeam(tc.selected).WithCredential(func() (Credential, error) { return cred, nil })
			_, err = cl.Projects(t.Context())
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("projects error %v, want %q", err, tc.want)
			}
			if product.Load() != tc.requests {
				t.Fatalf("product requests = %d, want %d", product.Load(), tc.requests)
			}
			if tc.requests == 0 {
				return
			}
			h := seen.Load().(http.Header)
			if h.Get("Authorization") != "" || h.Get(principal.AgentCredentialHeader) != token {
				t.Fatalf("socket request carried Authorization %q and credential header set=%v", h.Get("Authorization"), h.Get(principal.AgentCredentialHeader) != "")
			}
			if h.Get(TeamHeader) != fmt.Sprint(tc.team) && tc.selected != 0 {
				t.Fatalf("team header = %q", h.Get(TeamHeader))
			}
		})
	}
}

func TestWithTeamSendsSelectorOnly(t *testing.T) {
	url, _, seen := socketServer(t, `{"mode":"personal","installationId":"inst"}`)
	if _, err := New(url).WithTeam(5).Projects(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := seen.Load().(http.Header).Get(TeamHeader); got != "5" {
		t.Fatalf("team header = %q", got)
	}
	if _, err := New(url).Projects(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := seen.Load().(http.Header).Values(TeamHeader); len(got) != 0 {
		t.Fatalf("no selection sent a team header %q", got)
	}
}
