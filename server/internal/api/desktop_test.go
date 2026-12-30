package api_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/api"
)

// A created record carries the link that opens it: its page at the public
// URL, else a deep link naming this server, which resolves only here.
func TestStageLink(t *testing.T) {
	type linked struct {
		ID        int64  `json:"id"`
		StageLink string `json:"stageLink"`
	}
	e := newEnv(t, func(d *api.Deps) { d.InstallationID = "inst-1" })
	p := e.project("/w/links")
	var created linked
	e.must("POST", "/api/tasks", map[string]any{"projectId": p.ID, "title": "Later"}, 201, &created)
	if want := fmt.Sprintf("stage://tasks/%d?server=inst-1", created.ID); created.StageLink != want {
		t.Fatalf("stageLink %q, want %q", created.StageLink, want)
	}
	var read linked
	e.must("GET", fmt.Sprintf("/api/tasks/%d", created.ID), nil, 200, &read)
	if read.StageLink != created.StageLink {
		t.Fatalf("detail stageLink %q", read.StageLink)
	}
	if got := e.resolve(created.StageLink, 200); !isID(got.TaskID, created.ID) {
		t.Fatalf("own link resolves to %+v", got)
	}
	e.resolve(strings.Replace(created.StageLink, "inst-1", "inst-2", 1), 400)

	e = newEnv(t, func(d *api.Deps) { d.Config.PublicURL = "https://stage.example/" })
	var note linked
	e.must("POST", "/api/notes", map[string]any{"title": "Ship"}, 201, &note)
	if want := fmt.Sprintf("https://stage.example/notes/%d", note.ID); note.StageLink != want {
		t.Fatalf("stageLink %q, want %q", note.StageLink, want)
	}
}

// A browser learns whether the desktop app opened a link it handed over:
// only from the app's answer to that link's one-time code.
func TestOpenInDesktop(t *testing.T) {
	e := newEnv(t, func(d *api.Deps) { d.InstallationID = "inst-1" })
	type app struct{ Seen, Recent bool }
	var a app
	e.must("GET", "/api/desktop", nil, 200, &a)
	if a.Seen || a.Recent {
		t.Fatalf("no desktop yet: %+v", a)
	}
	r := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	r.Header.Set(api.DesktopHeader, "stage-dev")
	e.h.ServeHTTP(httptest.NewRecorder(), r)
	if e.must("GET", "/api/desktop", nil, 200, &a); !a.Seen || !a.Recent {
		t.Fatalf("desktop not seen: %+v", a)
	}

	var o struct{ Code, Link string }
	e.must("POST", "/api/desktop/opens", map[string]any{"path": "/tasks/12?entry=4"}, 201, &o)
	u, err := url.Parse(o.Link)
	if err != nil || u.Scheme != "stage-dev" || u.Host != "tasks" || u.Path != "/12" {
		t.Fatalf("link %q", o.Link)
	}
	if q := u.Query(); q.Get("entry") != "4" || q.Get("server") != "inst-1" || q.Get("open") != o.Code || o.Code == "" {
		t.Fatalf("link query %q", o.Link)
	}
	var got struct{ Opened bool }
	if e.must("GET", "/api/desktop/opens/"+o.Code, nil, 200, &got); got.Opened {
		t.Fatal("opened before the app answered")
	}
	e.must("POST", "/api/desktop/opens/"+o.Code, nil, 204, nil)
	if e.must("GET", "/api/desktop/opens/"+o.Code, nil, 200, &got); !got.Opened {
		t.Fatal("the app's answer is missing")
	}
	e.must("POST", "/api/desktop/opens/unknown", nil, 404, nil)
	for _, path := range []string{"", "tasks/12", "//evil.example/tasks/12", "https://evil.example/tasks/12"} {
		e.must("POST", "/api/desktop/opens", map[string]any{"path": path}, 400, nil)
	}
}
