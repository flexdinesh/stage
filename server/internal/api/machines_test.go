package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/buildinfo"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/guard"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/updates"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

const stagePublic = "https://stage.example.test"

var apiVersion = strconv.Itoa(buildinfo.APIVersion)

type machineOut struct {
	ID          int64   `json:"id"`
	Label       string  `json:"label"`
	Kind        string  `json:"kind"`
	Online      bool    `json:"online"`
	LastSeenAt  *string `json:"lastSeenAt"`
	Version     *string `json:"version"`
	OS          *string `json:"os"`
	CLI         string  `json:"cli"`
	CLIInferred bool    `json:"cliInferred"`
	CreatedBy   int64   `json:"createdBy"`
	CreatedAt   string  `json:"createdAt"`
	Connections []struct {
		ID      int64  `json:"id"`
		Harness string `json:"harness"`
		Label   string `json:"label"`
	} `json:"connections"`
}

type pairingOut struct {
	ID        int64  `json:"id"`
	Code      string `json:"code"`
	Label     string `json:"label"`
	ExpiresAt string `json:"expiresAt"`
	Link      string `json:"link"`
	Command   string `json:"command"`
	CLI       string `json:"cli"`
	Install   string `json:"install"`
}

type joinOut struct {
	MachineID int64  `json:"machineId"`
	Label     string `json:"label"`
	Token     string `json:"token"`
	Restored  bool   `json:"restored"`
}

type errOut struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

// raw sends a request with headers to h and decodes the JSON body into out.
func raw(t *testing.T, h http.Handler, method, path string, headers map[string]string, body any, out any) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if out != nil && rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: decode %q: %v", method, path, rec.Body.String(), err)
		}
	}
	return rec
}

func workerHeaders(token string) map[string]string {
	h := map[string]string{buildinfo.APIVersionHeader: apiVersion}
	if token != "" {
		h["Authorization"] = "Bearer " + token
	}
	return h
}

func withPublicURL(d *api.Deps) { d.Config.PublicURL = stagePublic + "/" }

// join pairs a machine through the API and returns the join response.
func (e *env) join(label string) joinOut {
	e.t.Helper()
	var p pairingOut
	e.must("POST", "/api/machines/pairings", map[string]any{}, 201, &p)
	var j joinOut
	if rec := raw(e.t, e.h, "POST", "/api/worker/join", workerHeaders(""), map[string]any{"code": p.Code, "label": label, "version": "9.9.9"}, &j); rec.Code != 201 {
		e.t.Fatalf("join: %d %s", rec.Code, rec.Body)
	}
	return j
}

func TestMachinesListRenameRemove(t *testing.T) {
	e := newEnv(t, withPublicURL)
	var list struct {
		Machines []machineOut `json:"machines"`
	}
	e.must("GET", "/api/machines", nil, 200, &list)
	ms := list.Machines
	if len(ms) != 1 || ms[0].ID != 1 || ms[0].Kind != "local" || !ms[0].Online || ms[0].Version == nil || *ms[0].Version != buildinfo.Version || ms[0].CreatedBy != 1 {
		t.Fatalf("machines %+v", ms)
	}
	if len(ms[0].Connections) != 1 || ms[0].Connections[0].Harness != "t3" {
		t.Fatalf("local connections %+v", ms[0].Connections)
	}
	j := e.join("laptop")
	var m machineOut
	e.must("GET", fmt.Sprintf("/api/machines/%d", j.MachineID), nil, 200, &m)
	if m.Kind != "remote" || m.Online || m.Label != "laptop" || m.Version == nil || *m.Version != "9.9.9" || m.LastSeenAt == nil || len(m.Connections) != 0 {
		t.Fatalf("remote %+v", m)
	}
	e.must("PATCH", fmt.Sprintf("/api/machines/%d", j.MachineID), map[string]any{"label": "work laptop"}, 200, &m)
	if m.Label != "work laptop" {
		t.Fatalf("renamed %+v", m)
	}
	e.must("PATCH", fmt.Sprintf("/api/machines/%d", j.MachineID), map[string]any{"label": " "}, 400, nil)
	e.must("PATCH", fmt.Sprintf("/api/machines/%d", j.MachineID), map[string]any{"name": "x"}, 400, nil)
	// Update policy (docs/adr/0015-worker-updates.md).
	var conflict errOut
	var full struct {
		Update *struct {
			Policy, Status, Reason string
		} `json:"update"`
		Build *struct{ Commit, Channel string } `json:"build"`
	}
	e.must("GET", fmt.Sprintf("/api/machines/%d", j.MachineID), nil, 200, &full)
	if full.Update == nil || full.Update.Policy != "notify" || full.Update.Status != "unknown" || full.Update.Reason == "" || full.Build != nil {
		t.Fatalf("offline update %+v build %+v", full.Update, full.Build)
	}
	e.must("PATCH", fmt.Sprintf("/api/machines/%d", j.MachineID), map[string]any{"updatePolicy": "auto"}, 200, &full)
	if full.Update.Policy != "auto" {
		t.Fatalf("policy %+v", full.Update)
	}
	e.must("PATCH", fmt.Sprintf("/api/machines/%d", j.MachineID), map[string]any{"updatePolicy": "always"}, 400, nil)
	e.must("PATCH", fmt.Sprintf("/api/machines/%d", j.MachineID), map[string]any{}, 400, nil)
	e.must("PATCH", "/api/machines/1", map[string]any{"updatePolicy": "auto"}, 409, &conflict)
	if conflict.Code != "local_machine" {
		t.Fatalf("local policy %+v", conflict)
	}
	e.must("POST", fmt.Sprintf("/api/machines/%d/update", j.MachineID), map[string]any{}, 409, &conflict)
	if conflict.Code != "machine_offline" {
		t.Fatalf("offline update %+v", conflict)
	}
	e.must("POST", "/api/machines/1/update", map[string]any{}, 409, &conflict)
	if conflict.Code != "local_machine" {
		t.Fatalf("local update %+v", conflict)
	}
	e.must("GET", "/api/machines/1", nil, 200, &full)
	if full.Update != nil || full.Build == nil {
		t.Fatalf("local update %+v build %+v", full.Update, full.Build)
	}
	conflict = errOut{}
	e.must("DELETE", "/api/machines/1", nil, 409, &conflict)
	if conflict.Code != "local_machine" {
		t.Fatalf("remove local %+v", conflict)
	}
	e.must("DELETE", fmt.Sprintf("/api/machines/%d", j.MachineID), nil, 204, nil)
	e.must("GET", fmt.Sprintf("/api/machines/%d", j.MachineID), nil, 404, nil)
	e.must("DELETE", fmt.Sprintf("/api/machines/%d", j.MachineID), nil, 404, nil)
	e.must("GET", "/api/machines", nil, 200, &list)
	if ms = list.Machines; len(ms) != 1 {
		t.Fatalf("after removal %+v", ms)
	}
}

func TestMachineColor(t *testing.T) {
	e := newEnv(t, withPublicURL)
	const path = "/api/machines/1"
	presets := []string{
		"violet", "copper", "berry", "denim", "coral", "amber",
		"lime", "fern", "mint", "lagoon", "sky", "orchid",
	}
	var initial map[string]any
	e.must("GET", path, nil, 200, &initial)
	auto, _ := initial["color"].(string)
	if _, set := initial["colorOverride"]; set || !slices.Contains(presets, auto) {
		t.Fatalf("automatic machine color = %v", initial)
	}
	for _, color := range presets {
		var got map[string]any
		e.must("PATCH", path, map[string]any{"color": color}, 200, &got)
		if got["color"] != color || got["colorOverride"] != color {
			t.Fatalf("setting %q returned %v", color, got)
		}
	}
	var reset map[string]any
	e.must("PATCH", path, map[string]any{"color": "auto"}, 200, &reset)
	if _, set := reset["colorOverride"]; set || reset["color"] != auto {
		t.Fatalf("reset to %q returned %v", auto, reset)
	}
}

func TestMachineColorRejectsInvalidOrMixedPatch(t *testing.T) {
	e := newEnv(t, withPublicURL)
	path := fmt.Sprintf("/api/machines/%d", e.join("laptop").MachineID)
	e.must("PATCH", path, map[string]any{"color": "copper"}, 200, nil)
	for _, body := range []map[string]any{
		{"color": "red"}, {"color": "Violet"}, {"color": " berry "},
		{"color": ""}, {"color": nil}, {"color": 1}, {"colorOverride": "berry"},
		{"color": "red", "label": "changed"}, {"color": nil, "label": "changed"},
		{"color": "berry", "label": "changed"}, {"color": "auto", "updatePolicy": "off"},
	} {
		e.must("PATCH", path, body, 400, nil)
	}
	var got struct {
		Label, Color, ColorOverride string
		Update                      struct{ Policy string }
	}
	e.must("GET", path, nil, 200, &got)
	if got.Label != "laptop" || got.Update.Policy != "notify" || got.Color != "copper" || got.ColorOverride != "copper" {
		t.Fatalf("rejected patches changed machine: %+v", got)
	}
	e.must("DELETE", path, nil, 204, nil)
	e.must("PATCH", path, map[string]any{"color": "berry"}, 404, nil)
}

// TestMachineFormFactor: the owner's choice shows over what the machine
// reports, and auto shows the report again.
func TestMachineFormFactor(t *testing.T) {
	e := newEnv(t, withPublicURL)
	id := e.join("laptop").MachineID
	path := fmt.Sprintf("/api/machines/%d", id)
	want := func(method string, body, formFactor, override any) {
		t.Helper()
		var got map[string]any
		e.must(method, path, body, 200, &got)
		v, present := got["formFactor"]
		if !present || v != formFactor || got["formFactorOverride"] != override {
			t.Fatalf("%s %v returned %v, want form factor %v override %v", method, body, got, formFactor, override)
		}
	}
	want("GET", nil, nil, nil)
	if _, err := e.store.SetMachineFormFactor(t.Context(), id, "laptop"); err != nil {
		t.Fatal(err)
	}
	want("GET", nil, "laptop", nil)
	want("PATCH", map[string]any{"formFactor": "server"}, "server", "server")
	for _, body := range []map[string]any{
		{"formFactor": "tower"}, {"formFactor": ""}, {"formFactor": nil}, {"formFactorOverride": "desktop"},
		{"formFactor": "desktop", "label": "changed"}, {"formFactor": "desktop", "color": "berry"}, {"formFactor": "auto", "updatePolicy": "off"},
	} {
		e.must("PATCH", path, body, 400, nil)
	}
	want("GET", nil, "server", "server")
	want("PATCH", map[string]any{"formFactor": "auto"}, "laptop", nil)
}

// TestMachineIcon: the owner's choice shows over the detected operating
// system, which shows over the form factor. The form factor fields older
// clients use keep working.
func TestMachineIcon(t *testing.T) {
	e := newEnv(t, withPublicURL)
	id := e.join("laptop").MachineID
	path := fmt.Sprintf("/api/machines/%d", id)
	want := func(method string, body, icon, override, formFactor, formFactorOverride any) {
		t.Helper()
		var got map[string]any
		e.must(method, path, body, 200, &got)
		v, present := got["icon"]
		if !present || v != icon || got["iconOverride"] != override || got["formFactor"] != formFactor || got["formFactorOverride"] != formFactorOverride {
			t.Fatalf("%s %v returned %v, want icon %v override %v form factor %v override %v", method, body, got, icon, override, formFactor, formFactorOverride)
		}
	}
	want("GET", nil, nil, nil, nil, nil)
	for value, set := range map[string]func(context.Context, int64, string) (bool, error){
		"laptop": e.store.SetMachineFormFactor, "linux": e.store.SetMachineOS, "arch": e.store.SetMachineDistro,
	} {
		if _, err := set(t.Context(), id, value); err != nil {
			t.Fatal(err)
		}
	}
	want("GET", nil, "arch", nil, "laptop", nil)
	var got map[string]any
	if e.must("GET", path, nil, 200, &got); got["distro"] != "arch" || got["os"] != "linux" {
		t.Fatalf("machine = %v", got)
	}
	want("PATCH", map[string]any{"icon": "windows"}, "windows", "windows", "laptop", nil)
	want("PATCH", map[string]any{"icon": "desktop"}, "desktop", "desktop", "desktop", "desktop")
	for _, body := range []map[string]any{
		{"icon": "fedora"}, {"icon": ""}, {"icon": nil}, {"iconOverride": "arch"},
		{"icon": "arch", "label": "changed"}, {"icon": "arch", "color": "berry"}, {"icon": "arch", "formFactor": "server"}, {"icon": "auto", "updatePolicy": "off"},
	} {
		e.must("PATCH", path, body, 400, nil)
	}
	want("PATCH", map[string]any{"formFactor": "server"}, "server", "server", "server", "server")
	want("PATCH", map[string]any{"formFactor": "auto"}, "arch", nil, "laptop", nil)
}

// TestRejoinKeepsMachine: a join with a removed machine's fingerprint, or
// a code that re-pairs it, brings that machine back (ADR 0032).
func TestRejoinKeepsMachine(t *testing.T) {
	e := newEnv(t, withPublicURL)
	fp := strings.Repeat("c", 64)
	joinWith := func(body map[string]any, headers map[string]string, status int, out any) {
		t.Helper()
		var p pairingOut
		e.must("POST", "/api/machines/pairings", body, 201, &p)
		h := workerHeaders("")
		maps.Copy(h, headers)
		if rec := raw(t, e.h, "POST", "/api/worker/join", h, map[string]any{"code": p.Code, "label": "host", "version": "1"}, out); rec.Code != status {
			t.Fatalf("join %d %s; want %d", rec.Code, rec.Body, status)
		}
	}
	fpHeader := map[string]string{workerchan.FingerprintHeader: fp}
	var first joinOut
	joinWith(map[string]any{"label": "mac-mini"}, fpHeader, 201, &first)
	if first.Restored {
		t.Fatalf("first join %+v", first)
	}
	var conflict errOut
	joinWith(map[string]any{}, fpHeader, 409, &conflict)
	if conflict.Code != "machine_active" || !strings.Contains(conflict.Error, "mac-mini") {
		t.Fatalf("join from a joined host %+v", conflict)
	}
	e.must("POST", "/api/machines/pairings", map[string]any{"machineId": first.MachineID}, 409, &conflict)
	if conflict.Code != "machine_active" {
		t.Fatalf("re-pair a joined machine %+v", conflict)
	}
	var removed struct {
		Machines []struct {
			ID        int64  `json:"id"`
			Label     string `json:"label"`
			RemovedAt string `json:"removedAt"`
		} `json:"machines"`
	}
	e.must("GET", "/api/machines/removed", nil, 200, &removed)
	if len(removed.Machines) != 0 {
		t.Fatalf("removed before removal %+v", removed)
	}
	e.must("DELETE", fmt.Sprintf("/api/machines/%d", first.MachineID), nil, 204, nil)
	e.must("GET", "/api/machines/removed", nil, 200, &removed)
	if len(removed.Machines) != 1 || removed.Machines[0].ID != first.MachineID || removed.Machines[0].Label != "mac-mini" || removed.Machines[0].RemovedAt == "" {
		t.Fatalf("removed %+v", removed)
	}
	var again joinOut
	joinWith(map[string]any{}, fpHeader, 201, &again)
	if !again.Restored || again.MachineID != first.MachineID || again.Label != "mac-mini" {
		t.Fatalf("rejoin %+v", again)
	}
	e.must("GET", fmt.Sprintf("/api/machines/%d", first.MachineID), nil, 200, nil)
	// A host without a fingerprint comes back through a re-pairing code.
	e.must("DELETE", fmt.Sprintf("/api/machines/%d", first.MachineID), nil, 204, nil)
	var repaired joinOut
	joinWith(map[string]any{"machineId": first.MachineID, "label": "studio"}, nil, 201, &repaired)
	if !repaired.Restored || repaired.MachineID != first.MachineID || repaired.Label != "studio" {
		t.Fatalf("re-paired %+v", repaired)
	}
	e.must("POST", "/api/machines/pairings", map[string]any{"machineId": 1}, 409, &conflict)
	if conflict.Code != "local_machine" {
		t.Fatalf("re-pair the local machine %+v", conflict)
	}
	e.must("POST", "/api/machines/pairings", map[string]any{"machineId": 999}, 404, nil)
	var bad errOut
	joinWith(map[string]any{}, map[string]string{workerchan.FingerprintHeader: "short"}, 400, &bad)
}

// A pairing names the worker's CLI and installs a worker pinned to this
// server's build, without its own server service.
func TestPairingInstallsAPinnedWorker(t *testing.T) {
	e := newEnv(t, withPublicURL)
	var p pairingOut
	e.must("POST", "/api/machines/pairings", map[string]any{}, 201, &p)
	if p.CLI != buildinfo.Identity || p.Command != buildinfo.Identity+" worker join "+p.Link {
		t.Fatalf("pairing cli %q command %q", p.CLI, p.Command)
	}
	if want := api.WorkerInstall(updates.Build{Version: buildinfo.Version, Commit: buildinfo.Revision()}); p.Install != want {
		t.Fatalf("install %q, want %q", p.Install, want)
	}
}

// A machine's CLI: the server's for the local machine, the worker's last
// report for a remote one, else inferred from its version.
func TestMachineCLI(t *testing.T) {
	e := newEnv(t, withPublicURL)
	var m machineOut
	e.must("GET", "/api/machines/1", nil, 200, &m)
	if m.CLI != "stage" || m.CLIInferred {
		t.Fatalf("local cli %q inferred %v", m.CLI, m.CLIInferred)
	}
	j := e.join("laptop") // reports version 9.9.9
	path := fmt.Sprintf("/api/machines/%d", j.MachineID)
	e.must("GET", path, nil, 200, &m)
	if m.CLI != "stage" || !m.CLIInferred {
		t.Fatalf("unreported cli %q inferred %v", m.CLI, m.CLIInferred)
	}
	if err := e.store.TouchMachine(context.Background(), j.MachineID, time.Now(), "", "my-stage"); err != nil {
		t.Fatal(err)
	}
	e.must("GET", path, nil, 200, &m)
	if m.CLI != "my-stage" || m.CLIInferred {
		t.Fatalf("reported cli %q inferred %v", m.CLI, m.CLIInferred)
	}
}

func TestPairingNeedsPublicURL(t *testing.T) {
	e := newEnv(t)
	var out errOut
	e.must("POST", "/api/machines/pairings", map[string]any{}, 409, &out)
	if out.Code != "public_url_required" {
		t.Fatalf("no public URL %+v", out)
	}
}

func TestPairingAndJoin(t *testing.T) {
	e := newEnv(t, withPublicURL)
	var p pairingOut
	rec := raw(t, e.h, "POST", "/api/machines/pairings", nil, map[string]any{"label": "desk"}, &p)
	if rec.Code != 201 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("pairing %d %v", rec.Code, rec.Header())
	}
	if p.Label != "desk" || !strings.HasPrefix(p.Code, "stage_pc_") || p.Link != stagePublic+"/join#"+p.Code || p.Command != buildinfo.Identity+" worker join "+p.Link || p.ExpiresAt == "" {
		t.Fatalf("pairing %+v", p)
	}
	var j joinOut
	rec = raw(t, e.h, "POST", "/api/worker/join", workerHeaders(""), map[string]any{"code": p.Code, "label": "host", "version": "1"}, &j)
	if rec.Code != 201 || j.Label != "desk" || !strings.HasPrefix(j.Token, "stage_mt_") || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("join %d %+v", rec.Code, j)
	}
	var reuse errOut
	if rec := raw(t, e.h, "POST", "/api/worker/join", workerHeaders(""), map[string]any{"code": p.Code}, &reuse); rec.Code != 401 || reuse.Code != "pairing_code_invalid" {
		t.Fatalf("reuse %d %+v", rec.Code, reuse)
	}
	if rec := raw(t, e.h, "POST", "/api/worker/join", workerHeaders(""), map[string]any{}, &reuse); rec.Code != 401 {
		t.Fatalf("no code %d", rec.Code)
	}
	if rec := raw(t, e.h, "POST", "/api/worker/join", workerHeaders(j.Token), map[string]any{"code": "x"}, nil); rec.Code != 400 {
		t.Fatalf("join with a bearer: %d", rec.Code)
	}
	var who machineOut
	if rec := raw(t, e.h, "GET", "/api/worker/machine", workerHeaders(j.Token), nil, &who); rec.Code != 200 || who.ID != j.MachineID || who.Kind != "remote" {
		t.Fatalf("whoami %d %+v", rec.Code, who)
	}
}

func TestWorkerRoutesNeedVersionAndToken(t *testing.T) {
	e := newEnv(t, withPublicURL)
	j := e.join("a")
	var out errOut
	for name, h := range map[string]map[string]string{
		"no version":    {"Authorization": "Bearer " + j.Token},
		"other version": {"Authorization": "Bearer " + j.Token, buildinfo.APIVersionHeader: "1"},
		"pre-Teams v9":  {"Authorization": "Bearer " + j.Token, buildinfo.APIVersionHeader: "9"},
	} {
		if rec := raw(t, e.h, "GET", "/api/worker/machine", h, nil, &out); rec.Code != 409 || out.Code != "api_version_mismatch" {
			t.Errorf("%s: %d %+v", name, rec.Code, out)
		}
	}
	var p pairingOut
	e.must("POST", "/api/machines/pairings", map[string]any{}, 201, &p)
	if rec := raw(t, e.h, "POST", "/api/worker/join", nil, map[string]any{"code": p.Code}, &out); rec.Code != 409 || out.Code != "api_version_mismatch" {
		t.Fatalf("join without version: %d %+v", rec.Code, out)
	}
	if rec := raw(t, e.h, "POST", "/api/worker/join", workerHeaders(""), map[string]any{"code": p.Code}, nil); rec.Code != 201 {
		t.Fatalf("code survives a refused join: %d", rec.Code)
	}

	rec := raw(t, e.h, "GET", "/api/worker/machine", workerHeaders(""), nil, &out)
	if rec.Code != 401 || out.Code != "machine_token_required" || !strings.HasPrefix(rec.Header().Get("WWW-Authenticate"), "Bearer") {
		t.Fatalf("no token %d %+v %v", rec.Code, out, rec.Header())
	}
	bad := j.Token[:len(j.Token)-1] + "x"
	if strings.HasSuffix(j.Token, "x") {
		bad = j.Token[:len(j.Token)-1] + "y"
	}
	for name, h := range map[string]map[string]string{
		"wrong token":  workerHeaders(bad),
		"basic scheme": {buildinfo.APIVersionHeader: apiVersion, "Authorization": "Basic " + j.Token},
	} {
		if rec := raw(t, e.h, "GET", "/api/worker/machine", h, nil, &out); rec.Code != 401 {
			t.Errorf("%s: %d %+v", name, rec.Code, out)
		}
	}
	if rec := raw(t, e.h, "GET", "/api/worker/machine", map[string]string{buildinfo.APIVersionHeader: apiVersion, "Authorization": "bearer " + j.Token}, nil, nil); rec.Code != 200 {
		t.Fatalf("lowercase scheme: %d", rec.Code)
	}
	if rec := raw(t, e.h, "GET", "/api/worker/nope", workerHeaders(""), nil, nil); rec.Code != 401 {
		t.Fatalf("unknown worker route without token: %d", rec.Code)
	}
	if rec := raw(t, e.h, "GET", "/api/worker/nope", workerHeaders(j.Token), nil, nil); rec.Code != 404 {
		t.Fatalf("unknown worker route: %d", rec.Code)
	}

	// Removing the machine revokes its token at once.
	e.must("DELETE", fmt.Sprintf("/api/machines/%d", j.MachineID), nil, 204, nil)
	rec = raw(t, e.h, "GET", "/api/worker/machine", workerHeaders(j.Token), nil, &out)
	if rec.Code != 401 || out.Code != "machine_token_invalid" {
		t.Fatalf("revoked %d %+v", rec.Code, out)
	}
}

func TestMachineTokenRefusedOffWorkerRoutes(t *testing.T) {
	e := newEnv(t, withPublicURL)
	j := e.join("a")
	var out errOut
	for _, path := range []string{"/api/tasks", "/api/machines", "/api/health"} {
		if rec := raw(t, e.h, "GET", path, map[string]string{"Authorization": "Bearer " + j.Token}, nil, &out); rec.Code != 401 || out.Code != "machine_token_not_accepted" {
			t.Errorf("%s: %d %+v", path, rec.Code, out)
		}
	}
	// A proxy's own credentials pass through untouched.
	if rec := raw(t, e.h, "GET", "/api/tasks", map[string]string{"Authorization": "Bearer proxy-jwt"}, nil, nil); rec.Code != 200 {
		t.Fatalf("other bearer: %d", rec.Code)
	}
	// /mcp wraps the same check (serve.go); the wrapper alone refuses it.
	mcp := api.RejectMachineTokens(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(299) }))
	if rec := raw(t, mcp, "POST", "/mcp", map[string]string{"Authorization": "Bearer " + j.Token}, map[string]any{}, nil); rec.Code != 401 {
		t.Fatalf("/mcp with a machine token: %d", rec.Code)
	}
	if rec := raw(t, mcp, "POST", "/mcp", nil, map[string]any{}, nil); rec.Code != 299 {
		t.Fatalf("/mcp without: %d", rec.Code)
	}
}

// Worker routes stay behind guard.Policy: a worker reaches the public host
// with no Origin and a JSON body, so it passes; a rebinding Host or a
// cross-site browser request does not.
func TestWorkerRoutesBehindRequestOriginPolicy(t *testing.T) {
	e := newEnv(t, withPublicURL)
	policy, err := guard.New([]string{stagePublic}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	h := policy.Wrap(e.h)
	var p pairingOut
	e.must("POST", "/api/machines/pairings", map[string]any{}, 201, &p)
	send := func(host string, extra map[string]string) int {
		req := httptest.NewRequest("POST", "/api/worker/join", strings.NewReader(`{"code":"`+p.Code+`"}`))
		req.Host = host
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(buildinfo.APIVersionHeader, apiVersion)
		for k, v := range extra {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if got := send("evil.example", nil); got != 403 {
		t.Fatalf("rebinding host: %d", got)
	}
	if got := send("stage.example.test", map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"}); got != 403 {
		t.Fatalf("cross-site browser: %d", got)
	}
	if got := send("stage.example.test", nil); got != 201 {
		t.Fatalf("worker: %d", got)
	}
}

func TestPairingStatusAndRevoke(t *testing.T) {
	e := newEnv(t, withPublicURL)
	var p pairingOut
	e.must("POST", "/api/machines/pairings", map[string]any{}, 201, &p)
	if p.ID <= 0 {
		t.Fatalf("pairing id %+v", p)
	}
	path := "/api/machines/pairings/" + strconv.FormatInt(p.ID, 10)
	var st map[string]any
	rec := raw(t, e.h, "GET", path, nil, nil, &st)
	if rec.Code != 200 || st["state"] != "waiting" || st["machineId"] != nil || st["expiresAt"] != p.ExpiresAt {
		t.Fatalf("waiting %d %v", rec.Code, st)
	}
	if strings.Contains(rec.Body.String(), "stage_pc_") {
		t.Fatalf("status reveals the code: %s", rec.Body)
	}
	var j joinOut
	if rec := raw(t, e.h, "POST", "/api/worker/join", workerHeaders(""), map[string]any{"code": p.Code}, &j); rec.Code != 201 {
		t.Fatalf("join %d", rec.Code)
	}
	st = nil
	e.must("GET", path, nil, 200, &st)
	if st["state"] != "joined" || st["machineId"] != float64(j.MachineID) {
		t.Fatalf("joined %v", st)
	}
	var out errOut
	if rec := raw(t, e.h, "DELETE", path, nil, nil, &out); rec.Code != 409 || out.Code != "pairing_redeemed" {
		t.Fatalf("revoke joined %d %+v", rec.Code, out)
	}

	var q pairingOut
	e.must("POST", "/api/machines/pairings", map[string]any{}, 201, &q)
	qpath := "/api/machines/pairings/" + strconv.FormatInt(q.ID, 10)
	e.must("DELETE", qpath, nil, 204, nil)
	e.must("GET", qpath, nil, 404, nil)
	e.must("DELETE", qpath, nil, 404, nil)
	if rec := raw(t, e.h, "POST", "/api/worker/join", workerHeaders(""), map[string]any{"code": q.Code}, &out); rec.Code != 401 || out.Code != "pairing_code_invalid" {
		t.Fatalf("join revoked %d %+v", rec.Code, out)
	}
}

// sharingEnv is a Teams v1 shared server where Alice owns a registration of
// the default team with connections c1 and c2; Bob and Carol are members
// and the instance owner is the default team admin.
type sharingEnv struct {
	*teamsEnv
	owner, alice, bob, carol string
	aliceID, bobID           int64
	machine, c1, c2          int64
}

func newSharingEnv(t *testing.T) *sharingEnv {
	t.Helper()
	ctx := t.Context()
	te := newTeamsEnv(t)
	se := &sharingEnv{teamsEnv: te, owner: te.owner.Token.Reveal()}
	invite := fmt.Sprintf("/api/teams/%d/invitations", te.def)
	alice := te.member(t, se.owner, invite, "alice@example.test", "member")
	bob := te.member(t, se.owner, invite, "bob@example.test", "member")
	se.alice, se.aliceID = alice.Token.Reveal(), alice.Account.ID
	se.bob, se.bobID = bob.Token.Reveal(), bob.Account.ID
	se.carol = te.member(t, se.owner, invite, "carol@example.test", "member").Token.Reveal()
	p, err := te.store.CreatePairing(ctx, "")
	p = mustValue(t, p, err)
	g, err := te.store.RedeemJoin(ctx, db.JoinRequest{Code: p.Code, Label: "alice-laptop", Version: "9.9.9"})
	se.machine = mustValue(t, g, err).MachineID
	if err := te.store.WriteResources(ctx, func(tx db.ResourceTx) error {
		return tx.Scopes().SetRegistration(ctx, se.machine, te.def, se.aliceID)
	}); err != nil {
		t.Fatal(err)
	}
	se.c1 = se.addConnection(t, "codex", "Codex")
	se.c2 = se.addConnection(t, "opencode", "OpenCode")
	return se
}

// addConnection connects a harness instance on Alice's machine.
func (se *sharingEnv) addConnection(t *testing.T, kind, name string) int64 {
	t.Helper()
	sw, err := se.store.SwitchInstance(t.Context(), se.machine, harness.Descriptor{Kind: kind, Name: name}, kind+"-1", name, 0)
	return mustValue(t, sw, err).New
}

// machines lists the machines cookie sees, by ID.
func (se *sharingEnv) machines(t *testing.T, cookie string) map[int64]map[string]any {
	t.Helper()
	var list struct{ Machines []map[string]any }
	se.do(t, call{method: "GET", path: "/api/machines", cookie: cookie}, 200, &list)
	out := map[int64]map[string]any{}
	for _, m := range list.Machines {
		out[int64(m["id"].(float64))] = m
	}
	return out
}

func sortedKeys(m map[string]any) string {
	keys := slices.Sorted(maps.Keys(m))
	return strings.Join(keys, ",")
}

// Machines are private to their owner: a team admin sees nothing of
// Alice's machine; a connection grant shows a minimal machine with that
// connection only and no setup; a machine grant opens setup but never
// owner operations; only Alice manages grants, and revocation reports who
// lost use. Migrated machines keep their default team grant.
func TestTeamsMachineSharing(t *testing.T) {
	se := newSharingEnv(t)
	m := fmt.Sprintf("/api/machines/%d", se.machine)

	if got := se.machines(t, se.owner); got[se.machine] != nil || got[1] == nil {
		t.Fatalf("team admin machines = %v", got)
	}
	aliceView := se.machines(t, se.alice)
	if a, _ := aliceView[se.machine]["access"].(map[string]any); a["share"] != true || a["addConnections"] != true {
		t.Fatalf("owner machine = %v", aliceView[se.machine])
	}
	if a, _ := aliceView[1]["access"].(map[string]any); a["use"] != true || a["share"] != false || fmt.Sprint(a["sources"]) != "[machine_team]" {
		t.Fatalf("migrated machine for a member = %v", aliceView[1])
	}
	se.do(t, call{method: "GET", path: m, cookie: se.carol}, 404, nil)
	se.code(t, call{method: "GET", path: m + "/grants", cookie: se.owner}, 404, "resource_unavailable")
	se.do(t, call{method: "PATCH", path: m, body: `{"color":"berry"}`, cookie: se.alice}, 200, nil)
	se.do(t, call{method: "PATCH", path: m, body: `{"formFactor":"server"}`, cookie: se.alice}, 200, nil)

	// Alice shares c1 with Bob: idempotent PUT.
	grant := fmt.Sprintf(`{"subject":{"kind":"member","userId":%d}}`, se.bobID)
	var g1 struct {
		ID      int64
		Subject map[string]any
	}
	se.do(t, call{method: "PUT", path: fmt.Sprintf("/api/connections/%d/grants", se.c1), body: grant, cookie: se.alice}, 201, &g1)
	if g1.Subject["kind"] != "member" || g1.Subject["displayName"] != "Person" {
		t.Fatalf("grant = %+v", g1)
	}
	se.do(t, call{method: "PUT", path: fmt.Sprintf("/api/connections/%d/grants", se.c1), body: grant, cookie: se.alice}, 200, nil)

	bobView := se.machines(t, se.bob)[se.machine]
	if sortedKeys(bobView) != "access,color,connections,formFactor,icon,id,kind,label,online,status" || bobView["color"] != "berry" || bobView["formFactor"] != "server" || bobView["icon"] != "server" {
		t.Fatalf("connection grantee machine = %v", bobView)
	}
	if cs, _ := bobView["connections"].([]any); len(cs) != 1 || cs[0].(map[string]any)["id"] != float64(se.c1) {
		t.Fatalf("connection grantee sees %v", bobView["connections"])
	}
	if a := bobView["access"].(map[string]any); a["use"] != false || a["addConnections"] != false {
		t.Fatalf("connection grantee machine access = %v", a)
	}
	got := se.do(t, call{method: "GET", path: m, cookie: se.bob}, 200, nil)
	if sortedKeys(got) != "access,color,connections,formFactor,icon,id,kind,label,online,status" || got["color"] != "berry" {
		t.Fatalf("connection grantee GET machine = %v", got)
	}
	se.code(t, call{method: "GET", path: m + "/harnesses", cookie: se.bob}, 403, "resource_forbidden")
	se.code(t, call{method: "GET", path: m + "/grants", cookie: se.bob}, 403, "sharing_forbidden")
	se.code(t, call{method: "PUT", path: m + "/grants", body: `{"subject":{"kind":"team"}}`, cookie: se.bob}, 403, "sharing_forbidden")
	se.code(t, call{method: "PATCH", path: m, body: `{"label":"mine"}`, cookie: se.bob}, 403, "resource_forbidden")
	se.code(t, call{method: "PATCH", path: m, body: `{"color":"auto"}`, cookie: se.bob}, 403, "resource_forbidden")
	se.code(t, call{method: "PATCH", path: m, body: `{"formFactor":"auto"}`, cookie: se.bob}, 403, "resource_forbidden")
	se.code(t, call{method: "PATCH", path: m, body: `{"icon":"arch"}`, cookie: se.bob}, 403, "resource_forbidden")

	// A whole-team machine grant: setup and adding connections, no owner
	// operations and no resharing.
	var teamGrant struct{ ID int64 }
	se.do(t, call{method: "PUT", path: m + "/grants", body: `{"subject":{"kind":"team"}}`, cookie: se.alice}, 201, &teamGrant)
	se.do(t, call{method: "GET", path: m + "/harnesses", cookie: se.carol}, 200, nil)
	se.code(t, call{method: "PATCH", path: m, body: `{"label":"mine"}`, cookie: se.carol}, 403, "resource_forbidden")
	se.code(t, call{method: "PATCH", path: m, body: `{"color":"denim"}`, cookie: se.carol}, 403, "resource_forbidden")
	se.code(t, call{method: "PATCH", path: m, body: `{"formFactor":"laptop"}`, cookie: se.carol}, 403, "resource_forbidden")
	se.code(t, call{method: "PATCH", path: m, body: `{"icon":"arch"}`, cookie: se.carol}, 403, "resource_forbidden")
	se.code(t, call{method: "DELETE", path: m, cookie: se.carol}, 403, "resource_forbidden")
	se.code(t, call{method: "PUT", path: m + "/grants", body: grant, cookie: se.carol}, 403, "sharing_forbidden")
	if got := se.machines(t, se.carol)[se.machine]; got["version"] == nil || got["access"].(map[string]any)["use"] != true ||
		got["color"] != "berry" || got["colorOverride"] != "berry" {
		t.Fatalf("machine grantee machine = %v", got)
	}

	// The grant editor: a machine's grants exclude its connections' grants;
	// recipients carry no email.
	var list struct{ Grants []map[string]any }
	se.do(t, call{method: "GET", path: m + "/grants", cookie: se.alice}, 200, &list)
	if len(list.Grants) != 1 || list.Grants[0]["subject"].(map[string]any)["kind"] != "team" {
		t.Fatalf("machine grants = %v", list.Grants)
	}
	se.do(t, call{method: "GET", path: fmt.Sprintf("/api/connections/%d/grants", se.c1), cookie: se.alice}, 200, &list)
	if len(list.Grants) != 1 || list.Grants[0]["id"] != float64(g1.ID) {
		t.Fatalf("connection grants = %v", list.Grants)
	}
	var recipients struct{ Recipients []map[string]any }
	se.do(t, call{method: "GET", path: m + "/grants/recipients", cookie: se.alice}, 200, &recipients)
	if len(recipients.Recipients) != 3 {
		t.Fatalf("recipients = %v", recipients.Recipients)
	}
	for _, r := range recipients.Recipients {
		if sortedKeys(r) != "displayName,userId" || r["userId"] == float64(se.aliceID) {
			t.Fatalf("recipient = %v", r)
		}
	}

	// Forged subjects and bodies change nothing.
	se.code(t, call{method: "PUT", path: m + "/grants", body: fmt.Sprintf(`{"subject":{"kind":"member","userId":%d}}`, se.aliceID), cookie: se.alice}, 400, "invalid_subject")
	se.code(t, call{method: "PUT", path: m + "/grants", body: `{"subject":{"kind":"member","userId":9999}}`, cookie: se.alice}, 400, "invalid_subject")
	se.code(t, call{method: "PUT", path: m + "/grants", body: `{"subject":{"kind":"team","userId":3}}`, cookie: se.alice}, 400, "invalid_subject")
	se.code(t, call{method: "PUT", path: m + "/grants", body: `{"subject":{"kind":"team"},"teamId":9}`, cookie: se.alice}, 400, "invalid_subject")
	se.code(t, call{method: "DELETE", path: fmt.Sprintf("%s/grants/%d", m, teamGrant.ID), body: `{"disposition":"later"}`, cookie: se.alice}, 400, "invalid_disposition")
	se.code(t, call{method: "DELETE", path: fmt.Sprintf("%s/grants/%d", m, g1.ID), cookie: se.alice}, 404, "grant_unavailable")
	se.do(t, call{method: "GET", path: m + "/grants", cookie: se.alice}, 200, &list)
	if len(list.Grants) != 1 {
		t.Fatalf("refused writes changed grants: %v", list.Grants)
	}

	// Revocation: Bob keeps c1; Carol loses everything.
	var revoked struct{ AccessLoss map[string]any }
	se.do(t, call{method: "DELETE", path: fmt.Sprintf("%s/grants/%d", m, teamGrant.ID), cookie: se.alice}, 200, &revoked)
	if l := revoked.AccessLoss; l["affectedRuns"] != float64(0) || l["disposition"] != nil || len(l["users"].([]any)) != 3 {
		t.Fatalf("access loss = %v", l)
	}
	if got := se.machines(t, se.carol); got[se.machine] != nil {
		t.Fatalf("carol still sees %v", got[se.machine])
	}
	if cs := se.machines(t, se.bob)[se.machine]["connections"].([]any); len(cs) != 1 {
		t.Fatalf("bob after revocation sees %v", cs)
	}

	// Agents never share; other teams see nothing.
	var cred struct{ Token string }
	se.do(t, call{method: "POST", path: "/api/account/agent-credential", body: fmt.Sprintf(`{"teamId":%d}`, se.def), cookie: se.alice}, 200, &cred)
	se.code(t, call{method: "PUT", path: m + "/grants", body: `{"subject":{"kind":"team"}}`, bearer: cred.Token}, 403, "principal_forbidden")
	if got := se.do(t, call{method: "GET", path: m, bearer: cred.Token}, 200, nil); got["access"].(map[string]any)["share"] != false {
		t.Fatalf("owner's agent machine = %v", got)
	}
	var red struct{ ID int64 }
	se.do(t, call{method: "POST", path: "/api/admin/teams", body: `{"name":"Red"}`, cookie: se.owner}, 201, &red)
	ada := se.member(t, se.owner, fmt.Sprintf("/api/admin/teams/%d/first-admin-invitations", red.ID), "ada@example.test", "").Token.Reveal()
	se.code(t, call{method: "GET", path: m + "/grants", cookie: ada, headers: [][2]string{team(red.ID)}}, 404, "resource_unavailable")
	se.code(t, call{method: "GET", path: m + "/grants", cookie: se.alice, headers: [][2]string{team(red.ID)}}, 403, "team_forbidden")
}

// Access names the owner to everyone who sees a machine or connection and
// summarizes direct grants for the owner only (#906). Losing the last grant
// removes the connection from every list, and a default set while it was
// usable is no longer served or accepted.
func TestTeamsAccessOwnerAndSharing(t *testing.T) {
	se := newSharingEnv(t)
	m := fmt.Sprintf("/api/machines/%d", se.machine)
	c1 := fmt.Sprintf("/api/connections/%d", se.c1)
	connections := func(cookie string) map[int64]map[string]any {
		var list struct{ Connections []map[string]any }
		se.do(t, call{method: "GET", path: "/api/connections", cookie: cookie}, 200, &list)
		out := map[int64]map[string]any{}
		for _, c := range list.Connections {
			out[int64(c["id"].(float64))] = c
		}
		return out
	}
	access := func(v map[string]any) map[string]any {
		a, _ := v["access"].(map[string]any)
		return a
	}
	owner := func(v map[string]any) string {
		o, _ := access(v)["owner"].(map[string]any)
		return fmt.Sprint(o["userId"], " ", o["displayName"])
	}
	want := fmt.Sprintf("%d Person", se.aliceID)

	c2 := fmt.Sprintf("/api/connections/%d", se.c2)

	// Private: the owner sees an empty summary.
	alice := se.machines(t, se.alice)[se.machine]
	if a := access(alice); owner(alice) != want || fmt.Sprint(a["shared"]) != "map[members:0 team:false]" {
		t.Fatalf("owner machine access = %v", a)
	}

	// Bob gets c1 and c2 directly, the team gets the machine.
	var c1Grant, teamGrant struct{ ID int64 }
	member := fmt.Sprintf(`{"subject":{"kind":"member","userId":%d}}`, se.bobID)
	se.do(t, call{method: "PUT", path: c1 + "/grants", body: member, cookie: se.alice}, 201, &c1Grant)
	se.do(t, call{method: "PUT", path: c2 + "/grants", body: member, cookie: se.alice}, 201, nil)
	se.do(t, call{method: "PUT", path: m + "/grants", body: `{"subject":{"kind":"team"}}`, cookie: se.alice}, 201, &teamGrant)
	if a := access(se.machines(t, se.alice)[se.machine]); fmt.Sprint(a["shared"]) != "map[members:0 team:true]" {
		t.Fatalf("owner machine summary = %v", a)
	}
	// /api/connections lists an active connection only once it runs; retire
	// c2 to read its record.
	if err := se.store.WriteResources(t.Context(), func(tx db.ResourceTx) error { return tx.Connections().Retire(t.Context(), se.c2) }); err != nil {
		t.Fatal(err)
	}
	if c := connections(se.alice)[se.c2]; owner(c) != want || fmt.Sprint(access(c)["shared"]) != "map[members:1 team:false]" {
		t.Fatalf("owner connection = %v", c)
	}

	// Grantees learn the owner, never the summary.
	carol := se.machines(t, se.carol)[se.machine]
	if owner(carol) != want || access(carol)["shared"] != nil {
		t.Fatalf("machine grantee access = %v", access(carol))
	}
	if c := connections(se.bob)[se.c2]; owner(c) != want || access(c)["shared"] != nil || fmt.Sprint(access(c)["sources"]) != "[machine_team connection_member]" {
		t.Fatalf("overlapping grantee connection = %v", c)
	}

	// Removing the team grant: Bob keeps his own connections.
	se.do(t, call{method: "DELETE", path: fmt.Sprintf("%s/grants/%d", m, teamGrant.ID), cookie: se.alice}, 200, nil)
	bob := se.machines(t, se.bob)[se.machine]
	if owner(bob) != want || sortedKeys(bob) != "access,color,connections,formFactor,icon,id,kind,label,online,status" {
		t.Fatalf("connection-only machine = %v", bob)
	}
	if c := connections(se.bob)[se.c2]; owner(c) != want || fmt.Sprint(access(c)["sources"]) != "[connection_member]" {
		t.Fatalf("connection-only connection = %v", c)
	}

	// Bob makes c1 his team default; then that grant goes.
	se.do(t, call{method: "PUT", path: "/api/preferences/default-connection", body: fmt.Sprintf(`{"connectionId":%d}`, se.c1), cookie: se.bob}, 200, nil)
	se.do(t, call{method: "DELETE", path: fmt.Sprintf("%s/grants/%d", c1, c1Grant.ID), cookie: se.alice}, 200, nil)
	if cs := se.machines(t, se.bob)[se.machine]["connections"].([]any); len(cs) != 0 {
		t.Fatalf("revoked connection still listed: %v", cs)
	}
	var prefs struct{ DefaultConnectionID *int64 }
	se.do(t, call{method: "GET", path: "/api/preferences", cookie: se.bob}, 200, &prefs)
	if prefs.DefaultConnectionID != nil {
		t.Fatalf("stale default served: %d", *prefs.DefaultConnectionID)
	}
	se.do(t, call{method: "PUT", path: "/api/preferences/default-connection", body: fmt.Sprintf(`{"connectionId":%d}`, se.c1), cookie: se.bob}, 400, nil)
	se.do(t, call{method: "GET", path: c1 + "/workspaces", cookie: se.bob}, 404, nil)
}

// Personal mode has no sharing: grants are refused and machines carry no
// access fields.
func TestSharingAbsentOnPersonal(t *testing.T) {
	e := newEnv(t)
	var personal struct{ Machines []map[string]any }
	e.must("GET", "/api/machines", nil, 200, &personal)
	if len(personal.Machines) != 1 || personal.Machines[0]["access"] != nil {
		t.Fatalf("personal machines = %v", personal.Machines)
	}
	e.must("GET", "/api/machines/1/grants", nil, 404, nil)
}
