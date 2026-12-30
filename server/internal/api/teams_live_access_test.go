package api_test

import (
	"fmt"
	"net/url"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db/dbtest"
)

// Live access flags (#908): Teams task responses say whether the viewer may
// read the current attempt's live session and interact with it in person;
// attempt history and session references say whether each session is
// readable. Bob runs Alice's team task on Alice's machine.

// liveAccessOf is a task response's liveAccess, failing when absent.
func liveAccessOf(t *testing.T, label string, row map[string]any) (read, interact bool) {
	t.Helper()
	got, ok := row["liveAccess"].(map[string]any)
	if !ok {
		t.Fatalf("%s: no liveAccess in %v", label, row["liveAccess"])
	}
	read, _ = got["read"].(bool)
	interact, _ = got["interact"].(bool)
	return read, interact
}

func TestTeamsLiveAccessFlags(t *testing.T) {
	le := newLiveEnv(t)
	backlog := le.task(t, le.alice, dbtest.T3Connection, le.ws, "")
	id, thread := le.run(t, le.alice, le.bob, "")
	taskPath := fmt.Sprintf("/api/tasks/%d", id)
	sessionRef := "/api/refs/resolve?ref=" + url.QueryEscape(fmt.Sprintf("/connections/%d/sessions/%s", dbtest.T3Connection, thread))

	// Bob in person reads and interacts; his agent reads only.
	bob := le.do(t, call{method: "GET", path: taskPath, cookie: le.bob}, 200, nil)
	if read, interact := liveAccessOf(t, "bob detail", bob); !read || !interact {
		t.Fatalf("initiator liveAccess = %v", bob["liveAccess"])
	}
	if read, interact := liveAccessOf(t, "bob row", le.listed(t, call{cookie: le.bob}, id)); !read || !interact {
		t.Fatal("initiator list row denied")
	}
	agent := le.do(t, call{method: "GET", path: taskPath, bearer: le.bobAgent}, 200, nil)
	if read, interact := liveAccessOf(t, "bob agent", agent); !read || interact {
		t.Fatalf("agent liveAccess = %v", agent["liveAccess"])
	}
	sessions, _ := bob["sessions"].([]any)
	if len(sessions) != 1 || sessions[0].(map[string]any)["readable"] != true {
		t.Fatalf("initiator sessions = %v", bob["sessions"])
	}
	if title, _ := sessions[0].(map[string]any)["title"].(string); title == "" {
		t.Fatal("missing initiator's session title")
	}
	if got := le.do(t, call{method: "GET", path: sessionRef, cookie: le.bob}, 200, nil); got["readable"] != true || got["taskId"] != float64(id) {
		t.Fatalf("initiator session ref = %v", got)
	}

	// Alice (machine owner), Carol and the admin keep progress, never access.
	for _, who := range []struct{ name, cookie string }{{"alice", le.alice}, {"carol", le.carol}, {"admin", le.owner}} {
		got := le.do(t, call{method: "GET", path: taskPath, cookie: who.cookie}, 200, nil)
		if read, interact := liveAccessOf(t, who.name, got); read || interact {
			t.Fatalf("%s liveAccess = %v", who.name, got["liveAccess"])
		}
		sessions, _ := got["sessions"].([]any)
		if len(sessions) != 1 || sessions[0].(map[string]any)["readable"] != false {
			t.Fatalf("%s sessions = %v", who.name, got["sessions"])
		}
		for _, field := range []string{"title", "createdAt", "activeAt"} {
			if _, ok := sessions[0].(map[string]any)[field]; ok {
				t.Fatalf("%s can read the session's %s", who.name, field)
			}
		}
		if read, _ := liveAccessOf(t, who.name+" row", le.listed(t, call{cookie: who.cookie}, id)); read {
			t.Fatalf("%s list row readable", who.name)
		}
		ref := le.do(t, call{method: "GET", path: sessionRef, cookie: who.cookie}, 200, nil)
		if ref["readable"] != false || ref["taskId"] != float64(id) {
			t.Fatalf("%s session ref = %v", who.name, ref)
		}
		noLive(t, who.name+" ref", liveText(t, ref))
	}

	// Before launch nobody reads a session.
	got := le.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", backlog), cookie: le.alice}, 200, nil)
	if read, interact := liveAccessOf(t, "backlog", got); read || interact {
		t.Fatalf("backlog liveAccess = %v", got["liveAccess"])
	}
}

// Personal mode sends no live access flags on tasks; its one account reads
// its own sessions, so a session reference resolves readable.
func TestPersonalLiveAccess(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/personal-live-access")
	a := e.task(p.ID, "A", map[string]any{"start": true})
	var got map[string]any
	e.must("GET", fmt.Sprintf("/api/tasks/%d", a.ID), nil, 200, &got)
	if _, ok := got["liveAccess"]; ok {
		t.Fatalf("personal liveAccess = %v", got["liveAccess"])
	}
	sessions, _ := got["sessions"].([]any)
	for _, s := range sessions {
		if _, ok := s.(map[string]any)["readable"]; ok {
			t.Fatalf("personal sessions readable: %v", got["sessions"])
		}
	}
	ref := url.QueryEscape(fmt.Sprintf("/connections/%d/sessions/%s", dbtest.T3Connection, *a.ExternalSessionID))
	var resolved map[string]any
	e.must("GET", "/api/refs/resolve?ref="+ref, nil, 200, &resolved)
	if resolved["readable"] != true {
		t.Fatalf("personal ref readable = %v", resolved["readable"])
	}
}
