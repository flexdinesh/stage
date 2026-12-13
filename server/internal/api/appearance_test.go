package api_test

import (
	"net/http"
	"testing"

	"github.com/flexdinesh/stage/server/internal/auth"
	"github.com/flexdinesh/stage/server/internal/db"
)

type appIconOut struct {
	Style        string `json:"style"`
	Color        string `json:"color"`
	Initials     string `json:"initials"`
	AutoInitials string `json:"autoInitials"`
	Drawn        struct {
		Style    string `json:"style"`
		Color    string `json:"color"`
		Initials string `json:"initials"`
	} `json:"drawn"`
	DefaultDrawn struct {
		Style string `json:"style"`
		Color string `json:"color"`
	} `json:"defaultDrawn"`
	Customized bool   `json:"customized"`
	Label      string `json:"label"`
	NameSuffix string `json:"nameSuffix"`
	Name       string `json:"name"`
	Version    string `json:"version"`
	CanEdit    bool   `json:"canEdit"`
	Palette    []struct {
		ID string `json:"id"`
	} `json:"palette"`
}

func TestAppIconPersonal(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	if err := e.store.RenameMachine(ctx, db.LocalMachine, "controlbox"); err != nil {
		t.Fatal(err)
	}
	var got appIconOut
	e.must(http.MethodGet, "/api/appearance/icon", nil, http.StatusOK, &got)
	if got.Style != "default" || got.Customized || got.Name != "Stage" || got.NameSuffix != "" || got.Label != "controlbox" || got.AutoInitials != "CO" || !got.CanEdit ||
		got.Drawn.Style != "tile" || got.Drawn.Color != "ink" || got.DefaultDrawn.Style != got.Drawn.Style || got.DefaultDrawn.Color != got.Drawn.Color ||
		len(got.Palette) != 10 || got.Version == "" {
		t.Fatalf("default %+v", got)
	}
	stock := got.Version

	e.must(http.MethodPut, "/api/appearance/icon", map[string]string{"style": "tile_badge", "color": "teal", "initials": " cb "}, http.StatusOK, &got)
	// A customized icon no longer names the machine.
	if got.Style != "tile_badge" || got.Initials != "CB" || got.Drawn.Initials != "CB" || !got.Customized ||
		got.Name != "Stage" || got.Version == stock {
		t.Fatalf("set %+v", got)
	}
	e.must(http.MethodPut, "/api/appearance/icon", map[string]string{"style": "badge", "color": "cobalt", "initials": ""}, http.StatusOK, &got)
	if got.Drawn.Initials != "CO" || got.Initials != "" {
		t.Fatalf("auto initials %+v", got)
	}
	for _, bad := range []map[string]string{
		{"style": "round", "color": "teal"},
		{"style": "tile", "color": "pink"},
		{"style": "badge", "color": "teal", "initials": "ABCD"},
	} {
		if code := e.do(http.MethodPut, "/api/appearance/icon", bad, nil); code != http.StatusBadRequest {
			t.Errorf("PUT %v = %d", bad, code)
		}
	}
	if code := e.do(http.MethodPut, "/api/appearance/icon", map[string]string{"style": "tile", "color": "teal", "shape": "round"}, nil); code != http.StatusBadRequest {
		t.Errorf("unknown field = %d", code)
	}
	e.must(http.MethodGet, "/api/appearance/icon", nil, http.StatusOK, &got)
	if got.Style != "badge" || got.Color != "cobalt" {
		t.Fatalf("a refused PUT changed %+v", got)
	}
}

func TestAppName(t *testing.T) {
	e := newEnv(t)
	var got appIconOut
	e.must(http.MethodGet, "/api/appearance/icon", nil, http.StatusOK, &got)
	plain := got.Version
	e.must(http.MethodPut, "/api/appearance/name", map[string]string{"suffix": "  work   laptop "}, http.StatusOK, &got)
	if got.NameSuffix != "work laptop" || got.Name != "Stage · work laptop" || got.Version == plain || got.Customized {
		t.Fatalf("named %+v", got)
	}
	for _, bad := range []map[string]string{
		{"suffix": "0123456789012345678901234567890123"},
		{"suffix": "a\x01b"},
		{"suffix": "work", "name": "x"},
	} {
		if code := e.do(http.MethodPut, "/api/appearance/name", bad, nil); code != http.StatusBadRequest {
			t.Errorf("PUT %v = %d", bad, code)
		}
	}
	e.must(http.MethodGet, "/api/appearance/icon", nil, http.StatusOK, &got)
	if got.NameSuffix != "work laptop" {
		t.Fatalf("a refused PUT changed %+v", got)
	}
	e.must(http.MethodPut, "/api/appearance/name", map[string]string{"suffix": ""}, http.StatusOK, &got)
	if got.NameSuffix != "" || got.Name != "Stage" || got.Version != plain {
		t.Fatalf("cleared %+v", got)
	}
}

func TestAppIconSharedAdminOnly(t *testing.T) {
	e, _, accounts, owner, _ := sharedNotificationEnv(t)
	member := addNotificationMember(t, accounts)
	var got appIconOut
	notifyRequest(t, e, member, http.MethodGet, "/api/appearance/icon", "", http.StatusOK, &got)
	if got.CanEdit {
		t.Fatal("a member can edit the shared icon")
	}
	notifyRequest(t, e, member, http.MethodPut, "/api/appearance/icon", `{"style":"tile","color":"teal","initials":""}`, http.StatusForbidden, nil)
	notifyRequest(t, e, member, http.MethodPut, "/api/appearance/name", `{"suffix":"work"}`, http.StatusForbidden, nil)
	notifyRequest(t, e, owner, http.MethodGet, "/api/appearance/icon", "", http.StatusOK, &got)
	if !got.CanEdit {
		t.Fatal("the owner cannot edit the shared icon")
	}
	notifyRequest(t, e, owner, http.MethodPut, "/api/appearance/icon", `{"style":"tile","color":"teal","initials":""}`, http.StatusOK, &got)
	if !got.Customized || got.Color != "teal" {
		t.Fatalf("owner set %+v", got)
	}
	notifyRequest(t, e, owner, http.MethodPut, "/api/appearance/name", `{"suffix":"work"}`, http.StatusOK, &got)
	if got.Name != "Stage · work" {
		t.Fatalf("owner named %+v", got)
	}
	notifyRequest(t, e, auth.SignInResult{}, http.MethodGet, "/api/appearance/icon", "", http.StatusUnauthorized, nil)
}
