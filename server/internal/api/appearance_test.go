package api_test

import (
	"net/http"
	"testing"

	"github.com/flexdinesh/stage/server/internal/auth"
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
