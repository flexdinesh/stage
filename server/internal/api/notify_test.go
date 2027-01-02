package api_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/db"
)

// The session Stage launched for a task tells the user something: an inbox
// entry with the plain text, and no other change. Nobody else may, and a
// retry or a refused call stores nothing.
func TestNotifyUser(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/notify")
	tk := e.task(p.ID, "Launched", map[string]any{"start": true})
	session := *tk.ExternalSessionID
	send := func(session string, body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		headers := map[string]string{}
		if session != "" {
			headers[agentctx.CallerHeader] = "1:" + session
		}
		return raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/notify", tk.ID), headers, body, nil)
	}
	stored := func() []db.Notification {
		t.Helper()
		rows, err := e.store.ListNotifications(t.Context(), 50, nil)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	before := e.getTask(tk.ID)

	for _, other := range []string{"", "another-session"} {
		if rec := send(other, map[string]any{"text": "Hi", "requestId": "x"}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "session_unavailable") {
			t.Errorf("session %q: %d %s", other, rec.Code, rec.Body)
		}
	}
	for name, body := range map[string]map[string]any{
		"blank":      {"text": " \n", "requestId": "x"},
		"long":       {"text": strings.Repeat("é", 501), "requestId": "x"},
		"control":    {"text": "a\x1b[31mb", "requestId": "x"},
		"direction":  {"text": "invoice\u202Egpj.exe", "requestId": "x"},
		"no request": {"text": "Hi"},
		"unknown":    {"text": "Hi", "requestId": "x", "title": "Stage"},
	} {
		if rec := send(session, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rows := stored(); len(rows) != 0 {
		t.Fatalf("refused calls stored %+v", rows)
	}

	first := map[string]any{"text": "  **Build** is\ngreen: https://example.test ", "requestId": "n-1"}
	for range 2 {
		if rec := send(session, first); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"notified":true`) {
			t.Fatalf("notify: %d %s", rec.Code, rec.Body)
		}
	}
	rows := stored()
	if len(rows) != 1 || rows[0].Event != db.EventAgentMessage || rows[0].Title != "Launched" || rows[0].URL != fmt.Sprintf("/tasks/%d", tk.ID) ||
		rows[0].Text == nil || *rows[0].Text != "**Build** is green: https://example.test" {
		t.Fatalf("stored %+v", rows)
	}
	if rec := send(session, map[string]any{"text": "Other", "requestId": "n-1"}); rec.Code != http.StatusConflict {
		t.Errorf("requestId reused: %d %s", rec.Code, rec.Body)
	}

	// The fourth within ten minutes is too much; retries still answer.
	for _, id := range []string{"n-2", "n-3"} {
		if rec := send(session, map[string]any{"text": "More", "requestId": id}); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", id, rec.Code, rec.Body)
		}
	}
	rec := send(session, map[string]any{"text": "More", "requestId": "n-4"})
	wait, err := strconv.Atoi(rec.Header().Get("Retry-After"))
	if rec.Code != http.StatusTooManyRequests || err != nil || wait < 590 || wait > 600 || len(stored()) != 3 {
		t.Errorf("over the limit: %d, Retry-After %q, %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body)
	}
	if rec := send(session, first); rec.Code != http.StatusOK {
		t.Errorf("retry over the limit: %d %s", rec.Code, rec.Body)
	}
	if after := e.getTask(tk.ID); after.State != before.State || after.StateRevision != before.StateRevision {
		t.Errorf("task moved from %s (%d) to %s (%d)", before.State, before.StateRevision, after.State, after.StateRevision)
	}

	// Another session claims the task: it may, the launched one no longer.
	if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/claim", tk.ID), map[string]string{agentctx.CallerHeader: "1:claimant"}, nil, nil); rec.Code != http.StatusCreated {
		t.Fatalf("claim: %d %s", rec.Code, rec.Body)
	}
	if rec := send(session, map[string]any{"text": "More", "requestId": "n-5"}); rec.Code != http.StatusConflict {
		t.Errorf("the session a claim replaced: %d %s", rec.Code, rec.Body)
	}
	if rec := send("claimant", map[string]any{"text": "More", "requestId": "n-5"}); rec.Code != http.StatusTooManyRequests {
		t.Errorf("the claim's holder: %d %s", rec.Code, rec.Body)
	}
}

// A newer agent message never hides a private request still waiting in the
// same inbox group.
func TestNotifyKeepsWaitingReview(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/notify-review")
	tk := e.task(p.ID, "Launched", map[string]any{"start": true})
	const command = "3f0a7c1e-5b1d-4c64-9f0e-2b8f5a1d9c11"
	waits := true
	e.push.CommandID = func(int64, int) string {
		if waits {
			return command
		}
		return ""
	}
	e.push.Command(t.Context(), tk.ID, tk.LaunchAttempt, command)
	if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/notify", tk.ID), map[string]string{agentctx.CallerHeader: "1:" + *tk.ExternalSessionID},
		map[string]any{"text": "Tests pass.", "requestId": "n-1"}, nil); rec.Code != http.StatusOK {
		t.Fatalf("notify: %d %s", rec.Code, rec.Body)
	}
	type group struct {
		ID            int64
		Event, Title  string
		Text          *string
		ReviewPending bool
	}
	only := func() group {
		t.Helper()
		var page struct {
			Groups   []group
			LatestID int64
		}
		e.must("GET", "/api/notifications/groups", nil, 200, &page)
		if len(page.Groups) != 1 || page.Groups[0].ID != page.LatestID {
			t.Fatalf("groups %+v", page)
		}
		return page.Groups[0]
	}
	if g := only(); !g.ReviewPending || g.Event != "needs_input" || g.Text != nil {
		t.Errorf("waiting %+v", g)
	}
	waits = false
	if g := only(); g.ReviewPending || g.Event != "agent_message" || g.Text == nil || *g.Text != "Tests pass." {
		t.Errorf("answered %+v", g)
	}
}
