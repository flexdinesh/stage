package agenttools_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	contextcap "github.com/flexdinesh/stage/server/internal/capabilities/context"
	taskcap "github.com/flexdinesh/stage/server/internal/capabilities/task"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/claudecode"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/codex"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/t3"
)

// precedenceAPI serves GET /api/harnesses with the real T3 attribution and
// wraps ("t3-like"), an OpenCode-like kind, the real Claude Code
// attribution ("cc-like": owns under a background session kind, wrapped by
// T3) and the real Codex descriptor, and resolves each kind's connection
// to a distinct id.
func precedenceAPI(t *testing.T) *client.Client {
	t.Helper()
	conns := map[string]int64{"t3-like": 1, "oc-like": 2, "cc-like": 3, codex.Kind: 4}
	descs := []map[string]any{
		{"kind": "t3-like", "attribution": t3.Descriptor.Attribution, "wraps": t3.Descriptor.Wraps},
		{"kind": "oc-like", "attribution": map[string]any{"metaKeys": []string{}, "env": "OPENCODE_SESSION_ID"}},
		{"kind": "cc-like", "attribution": claudecode.Descriptor.Attribution},
		{"kind": "no-env", "attribution": map[string]any{"metaKeys": []string{}}},
		// The real Codex descriptor: wrapped by T3.
		{"kind": codex.Kind, "attribution": codex.Descriptor.Attribution},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/harnesses":
			_ = json.NewEncoder(w).Encode(map[string]any{"harnesses": descs})
		case r.URL.Path == "/api/connections/resolve":
			id, ok := conns[r.URL.Query().Get("harness")]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "no active connection"})
				return
			}
			_ = json.NewEncoder(w).Encode(db.HarnessConnection{ID: id})
		default:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "not found"})
		}
	}))
	t.Cleanup(srv.Close)
	return client.New(srv.URL)
}

// Several harness session variables in one process resolve by each
// harness's attribution precedence, never by naming a harness.
func TestHarnessEnvPrecedence(t *testing.T) {
	c := precedenceAPI(t)
	cases := []struct {
		name    string
		env     map[string]string
		conn    int64 // 0: no caller
		id      string
		source  string
		warning string
	}{
		{"T3 inside nested harness, entrypoint", map[string]string{"T3CODE_THREAD_ID": "t3", "CLAUDE_CODE_SESSION_ID": "cc", "CLAUDE_CODE_ENTRYPOINT": "t3-code"}, 1, "t3", "T3CODE_THREAD_ID", ""},
		{"T3 inside nested harness, no entrypoint", map[string]string{"T3CODE_THREAD_ID": "t3", "CLAUDE_CODE_SESSION_ID": "cc"}, 1, "t3", "T3CODE_THREAD_ID", ""},
		{"nested background with leaked T3 id", map[string]string{"T3CODE_THREAD_ID": "stale", "CLAUDE_CODE_SESSION_ID": "cc", "CLAUDE_CODE_SESSION_KIND": "bg"}, 3, "cc", "CLAUDE_CODE_SESSION_ID", ""},
		{"nested background, entrypoint too", map[string]string{"T3CODE_THREAD_ID": "stale", "CLAUDE_CODE_SESSION_ID": "cc", "CLAUDE_CODE_SESSION_KIND": "bg", "CLAUDE_CODE_ENTRYPOINT": "t3-code"}, 3, "cc", "CLAUDE_CODE_SESSION_ID", ""},
		{"nested alone", map[string]string{"CLAUDE_CODE_SESSION_ID": "cc"}, 3, "cc", "CLAUDE_CODE_SESSION_ID", ""},
		{"nested alone, non-bg kind", map[string]string{"CLAUDE_CODE_SESSION_ID": "cc", "CLAUDE_CODE_SESSION_KIND": "interactive"}, 3, "cc", "CLAUDE_CODE_SESSION_ID", ""},
		{"T3 and OpenCode", map[string]string{"T3CODE_THREAD_ID": "t3", "OPENCODE_SESSION_ID": "oc"}, 0, "", "", "several harness session variables are set (T3CODE_THREAD_ID, OPENCODE_SESSION_ID)"},
		{"OpenCode and yielding nested", map[string]string{"OPENCODE_SESSION_ID": "oc", "CLAUDE_CODE_SESSION_ID": "cc", "CLAUDE_CODE_ENTRYPOINT": "t3-code"}, 2, "oc", "OPENCODE_SESSION_ID", ""},
		{"T3, OpenCode and yielding nested", map[string]string{"T3CODE_THREAD_ID": "t3", "OPENCODE_SESSION_ID": "oc", "CLAUDE_CODE_SESSION_ID": "cc"}, 0, "", "", "several harness session variables are set (T3CODE_THREAD_ID, OPENCODE_SESSION_ID)"},
		{"Codex inside T3", map[string]string{"T3CODE_THREAD_ID": "t3", "CODEX_THREAD_ID": "cx"}, 1, "t3", "T3CODE_THREAD_ID", ""},
		{"Codex alone", map[string]string{"CODEX_THREAD_ID": "cx"}, 4, "cx", "CODEX_THREAD_ID", ""},
		{"Codex and nested with a wrapper's entrypoint", map[string]string{"CODEX_THREAD_ID": "cx", "CLAUDE_CODE_SESSION_ID": "cc", "CLAUDE_CODE_ENTRYPOINT": "t3-code"}, 4, "cx", "CODEX_THREAD_ID", ""},
		{"Codex and OpenCode", map[string]string{"OPENCODE_SESSION_ID": "oc", "CODEX_THREAD_ID": "cx"}, 0, "", "", "several harness session variables are set (OPENCODE_SESSION_ID, CODEX_THREAD_ID)"},
		{"blank values ignored", map[string]string{"T3CODE_THREAD_ID": " ", "CLAUDE_CODE_SESSION_ID": "cc"}, 3, "cc", "CLAUDE_CODE_SESSION_ID", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := &capability.API{Client: c, HarnessEnv: func(k string) string { return tc.env[k] }}
			out, err := contextcap.Show(context.Background(), o, capability.CallerArgs{})
			if err != nil {
				t.Fatal(err)
			}
			if tc.conn == 0 {
				if out.Session != nil || !strings.Contains(out.CallerWarning, tc.warning) {
					t.Fatalf("want no caller, warning %q: %+v", tc.warning, out)
				}
				return
			}
			want := db.SessionRef{ConnectionID: tc.conn, ExternalSessionID: tc.id}
			if out.Session == nil || *out.Session != want || out.SessionSource != tc.source {
				t.Fatalf("want %+v from %s: %+v", want, tc.source, out)
			}
		})
	}
}

// Several harnesses owning the same environment is ambiguous; all
// yielding names no caller and warns nothing.
func TestHarnessEnvPrecedenceOwnsAndYieldsAll(t *testing.T) {
	descs := []map[string]any{
		{"kind": "a", "attribution": map[string]any{"metaKeys": []string{}, "env": "A_ID",
			"precedence": harness.Precedence{Owns: []harness.EnvMatch{{Env: "MODE", Value: "x"}}, Yields: []harness.EnvMatch{{Env: "MODE", Value: "y"}}}}},
		{"kind": "b", "attribution": map[string]any{"metaKeys": []string{}, "env": "B_ID",
			"precedence": harness.Precedence{Owns: []harness.EnvMatch{{Env: "MODE", Value: "x"}}, Yields: []harness.EnvMatch{{Env: "MODE", Value: "y"}}}}},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/harnesses" {
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"harnesses": descs})
	}))
	t.Cleanup(srv.Close)
	for mode, warning := range map[string]string{"x": "several harness session variables are set (A_ID, B_ID); pass the caller explicitly", "y": ""} {
		env := map[string]string{"A_ID": "a", "B_ID": "b", "MODE": mode}
		o := &capability.API{Client: client.New(srv.URL), HarnessEnv: func(k string) string { return env[k] }}
		out, err := contextcap.Show(context.Background(), o, capability.CallerArgs{})
		if err != nil {
			t.Fatal(err)
		}
		if out.Session != nil || out.CallerWarning != warning {
			t.Fatalf("MODE=%s: want warning %q: %+v", mode, warning, out)
		}
	}
}

// A harness session variable whose harness has no Stage connection names
// no caller, so claims and reports send that harness's name and the
// session id as the reporter, unless one is given; a resolved caller sends
// none (ADR 0016 "Reporters, sessions and evidence").
func TestReporterFromUnconnectedHarness(t *testing.T) {
	var connected bool
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/harnesses":
			_ = json.NewEncoder(w).Encode(map[string]any{"harnesses": []map[string]any{
				{"kind": "oc-like", "name": "OpenCode", "attribution": map[string]any{"metaKeys": []string{}, "env": "OPENCODE_SESSION_ID"}}}})
		case "/api/connections/resolve":
			if got := r.URL.Query().Get("session"); got != "oc-1" {
				t.Errorf("resolved session %q, want the variable's", got)
			}
			if !connected {
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "no active connection", "code": "no_active_connection"})
				return
			}
			_ = json.NewEncoder(w).Encode(db.HarnessConnection{ID: 2})
		case "/api/tasks/5/claim":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			bodies = append(bodies, body)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"task": map[string]any{"id": 5}, "brief": "b", "created": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	env := func(k string) string {
		if k == "OPENCODE_SESSION_ID" {
			return "oc-1"
		}
		return ""
	}
	claim := func(r *capability.ReporterArg) map[string]any {
		t.Helper()
		o := &capability.API{Client: client.New(srv.URL), HarnessEnv: env}
		if _, err := taskcap.Claim(context.Background(), o, taskcap.ClaimArgs{TaskID: 5, ReporterArgs: capability.ReporterArgs{Reporter: r}}); err != nil {
			t.Fatal(err)
		}
		return bodies[len(bodies)-1]
	}
	got, _ := json.Marshal(claim(nil)["reporter"])
	if string(got) != `{"harness":"OpenCode","label":"oc-1"}` {
		t.Fatalf("filled reporter %s", got)
	}
	got, _ = json.Marshal(claim(&capability.ReporterArg{Label: "mine"})["reporter"])
	if string(got) != `{"label":"mine"}` {
		t.Fatalf("given reporter %s", got)
	}
	connected = true
	if r, ok := claim(nil)["reporter"]; ok {
		t.Fatalf("a resolved caller sent a reporter: %v", r)
	}
}
