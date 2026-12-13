package api_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/workerchan"
)

type enrollmentKeyOut struct {
	ID           int64      `json:"id"`
	Label        string     `json:"label"`
	CreatedBy    int64      `json:"createdBy"`
	ExpiresAt    *time.Time `json:"expiresAt"`
	MaxUses      *int64     `json:"maxUses"`
	Uses         int64      `json:"uses"`
	UpdatePolicy string     `json:"updatePolicy"`
	LastUsedAt   *time.Time `json:"lastUsedAt"`
	Expired      bool       `json:"expired"`
	Key          string     `json:"key"`
	URL          string     `json:"url"`
	Command      string     `json:"command"`
	CLI          string     `json:"cli"`
}

type keyJoinOut struct {
	joinOut
	Rotated bool `json:"rotated"`
}

// TestEnrollmentKeys: create (shown once), list (never the secret), revoke
// (ADR 0034).
func TestEnrollmentKeys(t *testing.T) {
	e := newEnv(t, withPublicURL)
	expires := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)
	var k enrollmentKeyOut
	rec := raw(t, e.h, "POST", "/api/machines/enrollment-keys", nil, map[string]any{"label": "fleet", "expiresAt": expires, "maxUses": 2, "updatePolicy": "off"}, &k)
	if rec.Code != 201 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if !strings.HasPrefix(k.Key, "stage_ek_") || k.Label != "fleet" || k.MaxUses == nil || *k.MaxUses != 2 || k.UpdatePolicy != "off" || k.Uses != 0 ||
		k.ExpiresAt == nil || !k.ExpiresAt.Equal(expires) || k.URL != stagePublic || k.CreatedBy != 1 || k.Expired ||
		k.Command != k.CLI+" worker join "+stagePublic+" --key-file /run/secrets/stage-enrollment-key" {
		t.Fatalf("created %+v", k)
	}
	var list struct {
		Keys []map[string]any `json:"keys"`
	}
	e.must("GET", "/api/machines/enrollment-keys", nil, 200, &list)
	if len(list.Keys) != 1 || list.Keys[0]["label"] != "fleet" {
		t.Fatalf("listed %+v", list)
	}
	if _, ok := list.Keys[0]["key"]; ok {
		t.Fatalf("list shows the key: %+v", list.Keys[0])
	}
	e.must("POST", "/api/machines/enrollment-keys", map[string]any{"maxUses": 0}, 400, nil)
	e.must("POST", "/api/machines/enrollment-keys", map[string]any{"expiresAt": time.Now().Add(-time.Hour)}, 400, nil)
	e.must("POST", "/api/machines/enrollment-keys", map[string]any{"updatePolicy": "weekly"}, 400, nil)
	e.must("POST", "/api/machines/enrollment-keys", map[string]any{"machineId": 2}, 400, nil)
	e.must("DELETE", fmt.Sprintf("/api/machines/enrollment-keys/%d", k.ID), nil, 204, nil)
	e.must("DELETE", fmt.Sprintf("/api/machines/enrollment-keys/%d", k.ID), nil, 404, nil)
	var refused errOut
	if rec := raw(t, e.h, "POST", "/api/worker/join", workerHeaders(""), map[string]any{"key": k.Key, "label": "box"}, &refused); rec.Code != 401 || refused.Code != "enrollment_key_invalid" {
		t.Fatalf("revoked key: %d %+v", rec.Code, refused)
	}
	// Workers need an address: no key without STAGE_PUBLIC_URL.
	bare := newEnv(t)
	var conflict errOut
	bare.must("POST", "/api/machines/enrollment-keys", map[string]any{}, 409, &conflict)
	if conflict.Code != "public_url_required" {
		t.Fatalf("no public URL %+v", conflict)
	}
}

// TestEnrollmentKeyJoin: a key adds a machine, then gives the same identity
// its machine back with a new token while its worker is gone.
func TestEnrollmentKeyJoin(t *testing.T) {
	e := newEnv(t, withPublicURL)
	var k enrollmentKeyOut
	e.must("POST", "/api/machines/enrollment-keys", map[string]any{"updatePolicy": "auto"}, 201, &k)
	h := workerHeaders("")
	h[workerchan.FingerprintHeader] = strings.Repeat("d", 64)
	join := func(status int, out any) {
		t.Helper()
		if rec := raw(t, e.h, "POST", "/api/worker/join", h, map[string]any{"key": k.Key, "label": "pod-0", "version": "9.9.9"}, out); rec.Code != status {
			t.Fatalf("join: %d %s; want %d", rec.Code, rec.Body, status)
		}
	}
	var first keyJoinOut
	join(201, &first)
	if first.Label != "pod-0" || first.Restored || first.Rotated || !strings.HasPrefix(first.Token, "stage_mt_") {
		t.Fatalf("first %+v", first)
	}
	var m struct {
		Update struct{ Policy string } `json:"update"`
	}
	e.must("GET", fmt.Sprintf("/api/machines/%d", first.MachineID), nil, 200, &m)
	if m.Update.Policy != "auto" {
		t.Fatalf("policy %+v", m)
	}
	var again keyJoinOut
	join(201, &again)
	if !again.Rotated || again.MachineID != first.MachineID || again.Token == first.Token {
		t.Fatalf("again %+v", again)
	}
	if rec := raw(t, e.h, "GET", "/api/worker/machine", workerHeaders(first.Token), nil, nil); rec.Code != 401 {
		t.Fatalf("old token after rotation: %d", rec.Code)
	}
	if rec := raw(t, e.h, "GET", "/api/worker/machine", workerHeaders(again.Token), nil, nil); rec.Code != 200 {
		t.Fatalf("new token: %d", rec.Code)
	}
	var keys struct {
		Keys []enrollmentKeyOut `json:"keys"`
	}
	e.must("GET", "/api/machines/enrollment-keys", nil, 200, &keys)
	if len(keys.Keys) != 1 || keys.Keys[0].Uses != 1 || keys.Keys[0].LastUsedAt == nil {
		t.Fatalf("key after joins %+v", keys)
	}
	// One credential per join.
	var p pairingOut
	e.must("POST", "/api/machines/pairings", map[string]any{}, 201, &p)
	if rec := raw(t, e.h, "POST", "/api/worker/join", h, map[string]any{"key": k.Key, "code": p.Code}, nil); rec.Code != 400 {
		t.Fatalf("code and key: %d %s", rec.Code, rec.Body)
	}
}

// TestWorkerGatewayRefusesEnrollmentKeys: a machine token never manages
// enrollment keys.
func TestWorkerGatewayRefusesEnrollmentKeys(t *testing.T) {
	e := remoteEnv(t)
	j := e.join("laptop")
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/machines/enrollment-keys"},
		{"POST", "/api/machines/enrollment-keys"},
		{"DELETE", "/api/machines/enrollment-keys/1"},
	} {
		var out errOut
		if rec := e.gw(j.Token, c.method, c.path, map[string]any{}, &out); rec.Code != 403 || out.Code != "gateway_forbidden" {
			t.Errorf("%s %s: %d %+v", c.method, c.path, rec.Code, out)
		}
	}
}
