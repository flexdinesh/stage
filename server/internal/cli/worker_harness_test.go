package cli_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/buildinfo"
	"github.com/flexdinesh/stage/server/internal/worker"
)

// fakeWorkerSetup serves /api/worker/harnesses for one machine: T3 with a
// pair action, starting (503 machine_setup_starting) for the first
// `starting` requests, then unpaired until paired.
type fakeWorkerSetup struct {
	t        *testing.T
	mu       sync.Mutex
	starting int
	paired   bool
	pairs    []map[string]any
}

func (f *fakeWorkerSetup) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer stage_mt_7_secret" || r.Header.Get(buildinfo.APIVersionHeader) != strconv.Itoa(buildinfo.APIVersion) {
		f.t.Errorf("%s %s without the worker credentials: %v", r.Method, r.URL.Path, r.Header)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if f.starting > 0 {
		f.starting--
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"box is still starting","code":"machine_setup_starting"}`))
		return
	}
	status := func() map[string]any {
		phase, state := "needs_setup", "unpaired"
		if f.paired {
			phase, state = "connected", "connected"
		}
		return map[string]any{"kind": "t3", "name": "T3", "phase": phase, "state": state, "connected": f.paired, "fields": []any{}, "actions": []any{}}
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /api/worker/harnesses":
		_ = json.NewEncoder(w).Encode(map[string]any{
			"machine": map[string]any{"id": 7, "label": "box", "profile": map[string]any{"kind": "server"}},
			"harnesses": []any{map[string]any{
				"kind": "t3", "name": "T3", "available": true, "connectable": true,
				"setup": map[string]any{"fields": []any{}, "actions": []any{map[string]any{
					"id": "pair", "label": "Pair with code", "target": "connection", "callers": []string{"user"},
					"input": []any{map[string]any{"id": "code", "label": "Pairing code", "kind": "secret", "required": true}},
				}}},
			}},
		})
	case "GET /api/worker/harnesses/t3/status":
		_ = json.NewEncoder(w).Encode(status())
	case "POST /api/worker/harnesses/t3/actions/pair":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.pairs = append(f.pairs, body)
		f.paired = true
		_ = json.NewEncoder(w).Encode(status())
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"not found"}`))
	}
}

func workerConfig(t *testing.T, url string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), worker.ConfigFile)
	if err := worker.SaveConfig(path, worker.Config{Schema: worker.ConfigSchema, URL: url, MachineID: 7, Label: "box", Token: "stage_mt_7_secret", JoinedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestWorkerHarnessCommands: a boot script connects this machine's harnesses
// after join (ADR 0034): it waits for the worker's setup, reads a secret from
// a file and runs once.
func TestWorkerHarnessCommands(t *testing.T) {
	h := newHarness(t)
	fake := &fakeWorkerSetup{t: t, starting: 1}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	cfg := workerConfig(t, srv.URL)

	// Without --wait a starting machine fails at once.
	if code, _, errb := h.run("", "worker", "harness", "t3", "status", "--config", cfg); code == 0 || !strings.Contains(errb, "still starting") {
		t.Fatalf("status while starting %d %q", code, errb)
	}
	code, out, errb := h.run("", "worker", "harness", "--config", cfg)
	if code != 0 || !strings.Contains(out, "machine box") || !strings.Contains(out, "T3") {
		t.Fatalf("list %d %q %q", code, out, errb)
	}
	secret := filepath.Join(t.TempDir(), "code")
	if err := os.WriteFile(secret, []byte("ABCD-1234\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fake.mu.Lock()
	fake.starting = 1
	fake.mu.Unlock()
	code, out, errb = h.run("", "worker", "harness", "t3", "run", "pair", "code=@"+secret, "--if-disconnected", "--wait", "5s", "--config", cfg, "--json")
	if code != 0 {
		t.Fatalf("run pair %d %q %q", code, out, errb)
	}
	if len(fake.pairs) != 1 || fake.pairs[0]["code"] != "ABCD-1234" {
		t.Fatalf("pair requests %+v", fake.pairs)
	}
	// Again on the next boot: already connected, nothing runs.
	code, out, errb = h.run("", "worker", "harness", "t3", "run", "pair", "code=@"+secret, "--if-disconnected", "--config", cfg)
	if code != 0 || !strings.Contains(out, "already connected") || len(fake.pairs) != 1 {
		t.Fatalf("second run %d %q %q; pairs %d", code, out, errb, len(fake.pairs))
	}
	if code, _, errb := h.run("", "worker", "harness", "t3", "run", "pair", "code=@/nope", "--config", cfg); code == 0 || !strings.Contains(errb, "code:") {
		t.Fatalf("missing secret file %d %q", code, errb)
	}
	if code, _, errb := h.run("", "worker", "harness", "nope", "status", "--config", cfg); code == 0 || !strings.Contains(errb, "unknown harness") {
		t.Fatalf("unknown kind %d %q", code, errb)
	}
	if code, _, errb := h.run("", "worker", "harness", "--config", filepath.Join(t.TempDir(), "none.json")); code == 0 || errb == "" {
		t.Fatalf("not joined %d %q", code, errb)
	}
}
