package api_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/flexdinesh/stage/server/internal/remote"
	"github.com/flexdinesh/stage/server/internal/t3"
)

type workerHarnessesOut struct {
	Machine struct {
		ID   int64  `json:"id"`
		Kind string `json:"kind"`
	} `json:"machine"`
	Harnesses []struct {
		Kind  string `json:"kind"`
		Setup struct {
			Actions []struct {
				ID string `json:"id"`
			} `json:"actions"`
		} `json:"setup"`
	} `json:"harnesses"`
}

func setupActions(out workerHarnessesOut, kind string) []string {
	var ids []string
	for _, h := range out.Harnesses {
		if h.Kind == kind {
			for _, a := range h.Setup.Actions {
				ids = append(ids, a.ID)
			}
		}
	}
	return ids
}

// TestWorkerHarnessRoutes: a machine token sets up its own machine's
// harnesses as that machine's operator (ADR 0034); the agent gateway still
// sees only what agents may run.
func TestWorkerHarnessRoutes(t *testing.T) {
	e := remoteEnv(t)
	j := e.join("laptop")
	other := e.join("desk")
	var own workerHarnessesOut
	if rec := raw(t, e.h, "GET", "/api/worker/harnesses", workerHeaders(j.Token), nil, &own); rec.Code != 200 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if own.Machine.ID != j.MachineID || own.Machine.Kind != "remote" {
		t.Fatalf("machine %+v, want %d", own.Machine, j.MachineID)
	}
	if !slices.Contains(setupActions(own, t3.Kind), t3.ActionPair) {
		t.Fatalf("operator actions %v: want %s (a user action)", setupActions(own, t3.Kind), t3.ActionPair)
	}
	var viaGateway workerHarnessesOut
	if rec := e.gw(j.Token, "GET", fmt.Sprintf("/api/machines/%d/harnesses", j.MachineID), nil, &viaGateway); rec.Code != 200 {
		t.Fatalf("gateway list: %d %s", rec.Code, rec.Body)
	}
	if slices.Contains(setupActions(viaGateway, t3.Kind), t3.ActionPair) {
		t.Fatalf("agent actions %v include a user action", setupActions(viaGateway, t3.Kind))
	}
	// Setup reaches the token's machine: offline here, so coded at once.
	for _, c := range []struct {
		method, path string
		body         map[string]any
	}{
		{"GET", "/api/worker/harnesses/t3/status", nil},
		{"PUT", "/api/worker/harnesses/t3/settings", map[string]any{}},
		// A user action: the operator may run it.
		{"POST", "/api/worker/harnesses/t3/actions/pair", map[string]any{"code": "ABCD-1234"}},
		{"DELETE", "/api/worker/harnesses/opencode/connection", nil},
	} {
		var out errOut
		if rec := raw(t, e.h, c.method, c.path, workerHeaders(j.Token), c.body, &out); rec.Code != 503 || out.Code != remote.CodeMachineOffline {
			t.Errorf("%s %s: %d %+v", c.method, c.path, rec.Code, out)
		}
	}
	if rec := raw(t, e.h, "GET", "/api/worker/harnesses/nope/status", workerHeaders(j.Token), nil, nil); rec.Code != 404 {
		t.Fatalf("unknown kind: %d", rec.Code)
	}
	if rec := raw(t, e.h, "POST", "/api/worker/harnesses/t3/actions/nope", workerHeaders(j.Token), map[string]any{}, nil); rec.Code != 404 {
		t.Fatalf("unknown action: %d", rec.Code)
	}
	// No token, or a removed machine's, is refused.
	if rec := raw(t, e.h, "GET", "/api/worker/harnesses", workerHeaders(""), nil, nil); rec.Code != 401 {
		t.Fatalf("no token: %d", rec.Code)
	}
	e.must("DELETE", fmt.Sprintf("/api/machines/%d", other.MachineID), nil, 204, nil)
	if rec := raw(t, e.h, "GET", "/api/worker/harnesses", workerHeaders(other.Token), nil, nil); rec.Code != 401 {
		t.Fatalf("removed machine's token: %d", rec.Code)
	}
}
