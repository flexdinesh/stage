package cli_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/google/uuid"
)

func TestSecretCLI(t *testing.T) {
	ref, key, canary := uuid.NewString(), uuid.NewString(), rand.Text()
	cmd := client.SecretCommand{Executable: "/opt/consumer", Dir: "/work/./two words", Args: []string{"", "--url", "x y", "$(noop)", "$HOME", "*", "--"}}
	const base = "/api/tasks/7/attempts/2/secret-requests"
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(agentctx.CallerHeader) != "4:current" || r.Header.Get(client.TeamHeader) != "3" {
			t.Error("lost caller or team")
		}
		switch r.Method + " " + r.RequestURI {
		case "POST " + base:
			var in client.SecretRequest
			if json.NewDecoder(r.Body).Decode(&in) != nil || in.RequestID != key || in.Key != "sample" || in.Purpose != "check once" || !reflect.DeepEqual(in.Command, &cmd) {
				t.Error("changed proposal or retry id")
			}
		case "POST " + base + "/" + ref + "/propose":
			var in struct{ Command client.SecretCommand }
			if json.NewDecoder(r.Body).Decode(&in) != nil || !reflect.DeepEqual(in.Command, cmd) {
				t.Error("changed deferred command")
			}
		case "GET " + base + "/" + ref + "?waitSeconds=25":
			w.WriteHeader(503)
			fmt.Fprintf(w, `{"code":%q,"error":%q}`, canary, canary)
			return
		case "GET " + base + "/" + ref + "?waitSeconds=1":
			fmt.Fprintf(w, `{"ref":%q,"state":%q,"expires":"2030-01-01T00:00:00Z"}`, ref, canary)
			return
		default:
			t.Error("unexpected route")
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"ref":%q,"state":"pending_approval","expires":"2030-01-01T00:00:00Z","output":%q,"decision":%q}`, ref, canary, canary)
	}))
	defer srv.Close()
	h := &harness{t: t, url: srv.URL, caller: agentctx.Caller{Session: &contract.SessionRef{ConnectionID: 4, ExternalSessionID: "current"}}, env: map[string]string{"STAGE_TEAM_ID": "3"}}

	run := func(want bool, verb string, args ...string) {
		t.Helper()
		code, out, stderr := h.run("", append([]string{"task", verb, "7", "--attempt", "2", "--json"}, args...)...)
		if (code == 0) != want || strings.Contains(out+stderr, canary) || !want && out != "" {
			t.Fatalf("unsafe output or wrong exit %d for %s", code, verb)
		}
		if want {
			r := decode[map[string]any](t, out)
			if len(r) != 3 || r["ref"] != ref || r["state"] != "pending_approval" || r["expires"] == nil {
				t.Fatal("unexpected receipt")
			}
		}
	}
	argv := append([]string{"--dir", cmd.Dir, "--", cmd.Executable}, cmd.Args...)
	for range 2 {
		run(true, "request-secret", append([]string{"--request-id", key, "--key", "sample", "--purpose", "check once"}, argv...)...)
	}
	run(true, "run-with-secret", append([]string{"--ref", ref}, argv...)...)
	for _, wait := range []string{"1", "25", "26", "-1"} {
		run(false, "secret-status", "--ref", ref, "--wait-seconds", wait)
	}
	run(false, "secret-status", "--ref", "reviews")
	run(false, "run-with-secret", append([]string{"--ref", "../reviews"}, argv...)...)
	run(false, "request-secret", "--value="+canary)
	run(false, "request-secret", "--request-id", key, "--key", "sample", "--purpose", "check once", "--dir", "/")
	if calls.Load() != 5 {
		t.Fatal("invalid arguments reached the server")
	}
}
