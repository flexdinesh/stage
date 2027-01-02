package cli_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/capabilities"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// stage tools and stage mcp take --profile (ADR 0028); setup registers it.
func TestMCPProfileFlags(t *testing.T) {
	h := &harness{t: t, url: "http://127.0.0.1:1"}
	code, out, stderr := h.run("", "tools", "--profile", "runner")
	if code != 0 {
		t.Fatalf("tools --profile runner: %d %s", code, stderr)
	}
	for _, name := range capabilities.RunnerTools() {
		if !strings.Contains(out, name+" ") {
			t.Fatalf("runner tools lack %s:\n%s", name, out)
		}
	}
	if strings.Contains(out, "task_create") {
		t.Fatalf("runner tools list task_create:\n%s", out)
	}
	for _, args := range [][]string{{"tools", "--profile", "planner"}, {"mcp", "--profile", "planner"}, {"setup", "mcp", "--profile", "planner"}} {
		if code, _, stderr := h.run("", args...); code != 2 || !strings.Contains(stderr, "unknown MCP profile") {
			t.Fatalf("%v: %d %s", args, code, stderr)
		}
	}

	h.url = "http://localhost:7380"
	if code, _, stderr := h.run("", "setup", "mcp", "--claude", "--profile", "runner"); code != 0 {
		t.Fatalf("setup mcp --profile runner: %s", stderr)
	}
	if got := fmt.Sprint(h.execs); got != "[[claude mcp remove --scope user stage] [claude mcp add --scope user -e STAGE_URL=http://localhost:7380 stage -- /usr/local/bin/stage mcp --profile runner]]" {
		t.Fatalf("stdio execs %s", got)
	}
	h.execs = nil
	if code, _, _ := h.run("", "setup", "mcp", "--claude", "--http", "--profile", "runner"); code != 0 {
		t.Fatal("http")
	}
	if got := fmt.Sprint(h.execs); got != "[[claude mcp remove --scope user stage] [claude mcp add --scope user --transport http stage http://localhost:7380/mcp?profile=runner]]" {
		t.Fatalf("http execs %s", got)
	}
	h.execs = nil
	if code, _, stderr := h.run("", "setup", "--claude", "--profile", "runner"); code != 2 || !strings.Contains(stderr, "--profile applies to --mcp") || h.execs != nil {
		t.Fatalf("setup --profile without --mcp: %d %v %s", code, h.execs, stderr)
	}
}

// newerServer serves /api/health and an HTTP MCP endpoint listing tools,
// recording each MCP request's caller header.
type newerServer struct {
	*httptest.Server
	mu      sync.Mutex
	mcpHits int
	callers []string
}

func startNewerServer(t *testing.T, tools *mcp.Server) *newerServer {
	t.Helper()
	s := &newerServer{}
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return tools }, &mcp.StreamableHTTPOptions{Stateless: true})
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/health":
			io.WriteString(w, `{"status":"ok","service":"stage","version":"9.9.9","apiVersion":9}`)
		case "/mcp":
			s.mu.Lock()
			s.mcpHits++
			s.callers = append(s.callers, r.Header.Get(agentctx.CallerHeader))
			s.mu.Unlock()
			h.ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *newerServer) hits() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mcpHits
}

// An older CLI says so when a command, verb, flag or tool it lacks meets a
// server whose tools it lacks, and stage call runs such a tool there (ADR
// 0028). A server with no newer tools, or an invalid value, gets no warning.
func TestNewerServerWarningAndCallFallback(t *testing.T) {
	type frobIn struct {
		Target string `json:"target"`
	}
	tools := mcp.NewServer(&mcp.Implementation{Name: "stage", Version: "9"}, nil)
	mcp.AddTool(tools, &mcp.Tool{Name: "frob_task", Description: "A newer tool."},
		func(_ context.Context, _ *mcp.CallToolRequest, in frobIn) (*mcp.CallToolResult, map[string]string, error) {
			return nil, map[string]string{"frobbed": in.Target}, nil
		})
	// A former name is a tool this CLI has, not one it lacks.
	mcp.AddTool(tools, &mcp.Tool{Name: "list_notes", Description: "note_list before its rename."},
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, map[string]string, error) {
			return nil, nil, nil
		})
	srv := startNewerServer(t, tools)
	h := &harness{t: t, url: srv.URL}
	for _, args := range [][]string{{"frob"}, {"task", "frob", "1"}, {"task", "show", "1", "--frob"}, {"tools", "frob_task_v2"}} {
		code, _, stderr := h.run("", args...)
		if code != 2 || !strings.Contains(stderr, "is older than the Stage server at "+srv.URL+" (9.9.9)") ||
			!strings.Contains(stderr, "has tools frob_task that") || !strings.Contains(stderr, "Ask the user to update the CLI (stage update)") ||
			strings.Contains(stderr, "Usage:") {
			t.Fatalf("%v: %d\n%s", args, code, stderr)
		}
	}
	before := srv.hits()
	if code, _, stderr := h.run("", "task", "show", "abc"); code != 2 || strings.Contains(stderr, "older than") || srv.hits() != before {
		t.Fatalf("invalid value checked the server: %d %s", code, stderr)
	}

	h.caller = agentctx.Caller{Session: &db.SessionRef{ConnectionID: 4, ExternalSessionID: "agent-1"}}
	code, out, stderr := h.run("", "call", "frob_task", `{"target":"x"}`)
	if code != 0 || !strings.Contains(out, `"frobbed": "x"`) || !strings.Contains(stderr, "older than") {
		t.Fatalf("call fallback: %d\n%s\n%s", code, out, stderr)
	}
	srv.mu.Lock()
	last := srv.callers[len(srv.callers)-1]
	srv.mu.Unlock()
	if last != "4:agent-1" {
		t.Fatalf("call fallback caller header %q", last)
	}
	if code, _, stderr := h.run("", "call", "nope_task", `{}`); code != 2 || !strings.Contains(stderr, `unknown tool "nope_task"`) {
		t.Fatalf("unknown everywhere: %d %s", code, stderr)
	}

	// The same tools as this CLI: nothing newer, plain usage.
	same := startNewerServer(t, agenttools.NewServer(&capability.API{Client: client.New("http://127.0.0.1:1")}, agenttools.ProfileFull))
	h = &harness{t: t, url: same.URL}
	if code, _, stderr := h.run("", "frob"); code != 2 || strings.Contains(stderr, "older than") || !strings.Contains(stderr, "Usage:") {
		t.Fatalf("same server: %d %s", code, stderr)
	}
}
