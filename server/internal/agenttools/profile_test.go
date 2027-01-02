package agenttools_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/capabilities"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func toolNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	return names
}

// The runner profile lists exactly what a working agent needs, with the
// runner instructions; the full profile (default) lists every tool (ADR
// 0028).
func TestRunnerProfile(t *testing.T) {
	off := client.New("http://127.0.0.1:1")
	want := slices.Clone(capabilities.RunnerTools())
	slices.Sort(want)
	runner := connectAs(t, &capability.API{Client: off}, agenttools.ProfileRunner)
	if got := toolNames(t, runner); !slices.Equal(got, want) {
		t.Fatalf("runner tools %v, want %v", got, want)
	}
	init := runner.InitializeResult()
	if init == nil || init.Instructions != agenttools.RunnerGuide("stage") ||
		!strings.Contains(init.Instructions, contract.QuestionGuidance) ||
		!strings.Contains(init.Instructions, "ask_user") || strings.Contains(init.Instructions, "task_create") {
		t.Fatalf("runner instructions %+v", init)
	}
	full := toolNames(t, connect(t, &capability.API{Client: off}))
	if len(full) != 95 {
		t.Fatalf("full profile lists %d tools: %v", len(full), full)
	}
	for _, name := range want {
		if !slices.Contains(full, name) {
			t.Fatalf("runner tool %s missing from the full profile", name)
		}
	}
	for _, v := range []string{"", "full", " runner "} {
		if _, err := agenttools.ParseProfile(v); err != nil {
			t.Fatalf("ParseProfile(%q): %v", v, err)
		}
	}
	if _, err := agenttools.ParseProfile("planner"); err == nil || !strings.Contains(err.Error(), "want full or runner") {
		t.Fatalf("ParseProfile(planner) = %v", err)
	}
}

// HTTP MCP selects the profile with the profile query parameter or the
// Stage-MCP-Profile header; an unknown or conflicting choice is 400.
func TestHTTPProfile(t *testing.T) {
	srv := httptest.NewServer(agenttools.HTTPHandler(&capability.API{Client: client.New("http://127.0.0.1:1")}))
	defer srv.Close()
	ctx := context.Background()
	list := func(endpoint string, header http.Header) int {
		t.Helper()
		hc := &http.Client{Transport: profileTransport{header}}
		cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).
			Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: hc, MaxRetries: -1, DisableStandaloneSSE: true}, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer cs.Close()
		return len(toolNames(t, cs))
	}
	if n := list(srv.URL, nil); n != 95 {
		t.Fatalf("default lists %d", n)
	}
	if n := list(srv.URL+"?profile=runner", nil); n != len(capabilities.RunnerTools()) {
		t.Fatalf("?profile=runner lists %d", n)
	}
	if n := list(srv.URL, http.Header{agenttools.ProfileHeader: {"runner"}}); n != len(capabilities.RunnerTools()) {
		t.Fatalf("header runner lists %d", n)
	}
	if n := list(srv.URL+"?profile=runner", http.Header{agenttools.ProfileHeader: {"runner"}}); n != len(capabilities.RunnerTools()) {
		t.Fatalf("agreeing query and header list %d", n)
	}
	for _, tc := range []struct {
		url    string
		header http.Header
		want   string
	}{
		{srv.URL + "?profile=planner", nil, "unknown MCP profile"},
		{srv.URL + "?profile=full", http.Header{agenttools.ProfileHeader: {"runner"}}, "disagree"},
	} {
		req, _ := http.NewRequest("POST", tc.url, strings.NewReader(`{}`))
		for k, v := range tc.header {
			req.Header[k] = v
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 400 || !strings.Contains(string(b), tc.want) {
			t.Fatalf("%s %v: %d %s", tc.url, tc.header, res.StatusCode, b)
		}
	}
}

type profileTransport struct{ header http.Header }

func (h profileTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for k, v := range h.header {
		r.Header[k] = v
	}
	return http.DefaultTransport.RoundTrip(r)
}
