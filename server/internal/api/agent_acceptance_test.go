package api_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/auth"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/principal"
)

// An agent finishes its own Stage-launched task by report: a report on the
// done task (finished by its session, or reported for review) completes
// it, attributed to the agent, and releases the dependent. The agent
// reopens its own task too. Another machine's gateway cannot name the
// session (#894, #911).
func TestAgentFinishesOwnTaskByReport(t *testing.T) {
	e := gatewayEnv(t)
	ctx := t.Context()
	j := e.join("laptop")
	p := e.project("/w/agent-report")
	worker := e.task(p.ID, "worker", map[string]any{"start": true})
	dependent := e.task(p.ID, "dependent", map[string]any{"needs": []int64{worker.ID}})
	st, err := e.store.GetTask(ctx, worker.ID)
	if err != nil || st.Session == nil {
		t.Fatalf("worker session: %v", err)
	}
	if _, err := e.store.TransitionTask(ctx, db.Transition{TaskID: worker.ID, To: db.StateDone}); err != nil {
		t.Fatal(err)
	}
	caller := fmt.Sprintf("%d:%s", st.Session.ConnectionID, st.Session.ExternalSessionID)
	forwarded := workerHeaders(j.Token)
	forwarded[agentctx.CallerHeader] = caller
	var refused errOut
	if rec := raw(t, e.h, "POST", fmt.Sprintf("%s/api/tasks/%d/report", api.GatewayPrefix, worker.ID), forwarded,
		map[string]any{"state": "completed", "summary": "x", "requestId": "foreign"}, &refused); rec.Code != 403 || refused.Code != "session_forbidden" {
		t.Fatalf("report naming another machine's session: %d %s", rec.Code, rec.Body)
	}
	// The agent's own tools on a personal server (MCP), as the session.
	headers := map[string]string{agentctx.CallerHeader: caller, principal.ToolTransportHeader: "mcp"}
	report := func(requestID string, complete bool) reportOut {
		t.Helper()
		var out reportOut
		body := map[string]any{"state": "completed", "summary": "Shipped " + requestID, "complete": complete, "requestId": requestID}
		if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/report", worker.ID), headers, body, &out); rec.Code != 200 {
			t.Fatalf("report %s: %d %s", requestID, rec.Code, rec.Body)
		}
		return out
	}

	review := report("review", false)
	if review.Task.State != "done" || review.AcceptanceID != nil || review.Task.AcceptanceID != nil {
		t.Fatalf("report for review %+v", review)
	}
	done := report("finish", true)
	if done.AcceptanceID == nil || done.Task.AcceptanceID == nil || *done.Task.AcceptanceID != *done.AcceptanceID {
		t.Fatalf("report on done work did not complete it: %+v", done)
	}
	acceptances, err := e.store.Acceptances(ctx, worker.ID)
	if err != nil || len(acceptances) != 1 {
		t.Fatalf("acceptances %+v %v", acceptances, err)
	}
	a := acceptances[0]
	if a.Attribution.Actor.Kind != "agent" || a.Attribution.SourceMachine != nil || a.Attribution.Cause == nil ||
		a.Attribution.Cause.Session == nil || *a.Attribution.Cause.Session != *st.Session ||
		a.Evidence.Reply == nil || *a.Evidence.Reply != "Shipped finish" {
		t.Fatalf("acceptance %+v", a)
	}
	if err := e.runner.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.getTask(dependent.ID); got.LaunchAttempt != 1 {
		t.Fatalf("report did not release the auto dependent: %+v", got)
	}

	completed, err := e.store.GetTask(ctx, worker.ID)
	if err != nil {
		t.Fatal(err)
	}
	var reopened db.AcceptanceResult
	path := fmt.Sprintf("/api/tasks/%d/reopen", worker.ID)
	if rec := raw(t, e.h, "POST", path, headers, map[string]any{"requestId": "own-reopen"}, &reopened); rec.Code != 200 || reopened.AcceptanceID != nil {
		t.Fatalf("own reopen: %d %s", rec.Code, rec.Body)
	}
	if got := e.getTask(worker.ID); got.AcceptanceID != nil || got.State != "done" {
		t.Fatalf("reopened task %+v", got)
	}
	var errOut struct {
		Error string `json:"error"`
	}
	if rec := raw(t, e.h, "POST", path, headers, map[string]any{"requestId": "stale", "revision": completed.AcceptanceRevision}, &errOut); rec.Code != 409 || !strings.Contains(errOut.Error, "Acceptance changed") {
		t.Fatalf("stale revision reopen: %d %s", rec.Code, rec.Body)
	}
	if rec := raw(t, e.h, "POST", path, headers, map[string]any{"requestId": "again"}, &errOut); rec.Code != 409 || !strings.Contains(errOut.Error, "already open") {
		t.Fatalf("reopen of open work: %d %s", rec.Code, rec.Body)
	}
}

// People complete through the preview and complete routes; an agent
// credential, or a worker gateway, is refused them and finishes by report.
func TestCompletionRoutesAreHumanOnly(t *testing.T) {
	ctx := t.Context()
	var accounts *auth.Service
	e := newEnv(t, func(d *api.Deps) {
		accounts = auth.New(d.Store, notificationOrigin, nil)
		on := true
		_, link, err := accounts.Start(ctx, &on)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := accounts.ClaimSetup(ctx, notificationToken(t, link.URL()), "owner@example.test", "Owner", ownerPassphrase); err != nil {
			t.Fatal(err)
		}
		state, _, err := accounts.Start(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		d.Access = api.NewAccess(accounts, notificationOrigin, state, nil)
	})
	member := addNotificationMember(t, accounts)
	cred, err := accounts.RotateTeamAgent(ctx, member.Token.Reveal(), store.SessionBrowser, 0)
	agent := "Bearer " + principal.AgentTokenPrefix + mustValue(t, cred, err).Token.Reveal()
	row, err := e.store.InsertProject(ctx, db.Project{Title: "Shared", Bindings: []db.ProjectBinding{
		{ConnectionID: dbtest.T3Connection, ExternalProjectID: "shared", Workspace: "/w/shared"},
	}})
	row = mustValue(t, row, err)
	tk, err := e.store.CreateTask(ctx, db.NewTask{ConnectionID: dbtest.T3Connection, ProjectID: row.ID, Title: "Shared work", Prompt: "Work"})
	tk = mustValue(t, tk, err)
	send := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, notificationOrigin+path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:32101"
		req.Header.Set("Authorization", agent)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		return rec
	}
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, fmt.Sprintf("/api/tasks/%d/completion-preview", tk.ID), ""},
		{http.MethodPost, fmt.Sprintf("/api/tasks/%d/complete", tk.ID), `{"requestId":"agent","revision":0,"evidenceVersion":"v"}`},
	} {
		if rec := send(c.method, c.path, c.body); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "principal_forbidden") {
			t.Fatalf("agent %s %s: %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
	notifyRequest(t, e, member, http.MethodGet, fmt.Sprintf("/api/tasks/%d/completion-preview", tk.ID), "", http.StatusOK, nil)
	// Reopen stays an agent route: open work is a conflict, not a refusal.
	if rec := send(http.MethodPost, fmt.Sprintf("/api/tasks/%d/reopen", tk.ID), `{"requestId":"agent-reopen"}`); rec.Code != http.StatusConflict {
		t.Fatalf("agent reopen: %d %s", rec.Code, rec.Body)
	}
}

// Completed notifies for an agent's completion by report, never for a
// person's own completion.
func TestCompletionNotifiesForAgentsOnly(t *testing.T) {
	e := gatewayEnv(t)
	ctx := t.Context()
	runPushes(ctx, e.store, e.push)
	j := e.join("laptop")
	p := e.project("/w/agent-notify")
	mine := e.task(p.ID, "mine", nil)
	theirs := e.task(p.ID, "theirs", map[string]any{"start": true})
	for _, id := range []int64{mine.ID, theirs.ID} {
		if _, err := e.store.TransitionTask(ctx, db.Transition{TaskID: id, To: db.StateDone}); err != nil {
			t.Fatal(err)
		}
	}
	var preview db.CompletionPreview
	e.must("GET", fmt.Sprintf("/api/tasks/%d/completion-preview", mine.ID), nil, 200, &preview)
	request := db.AcceptanceRequest{RequestID: "person", Revision: preview.Revision, EvidenceVersion: preview.EvidenceVersion}
	body := map[string]any{"state": "completed", "summary": "Done by the agent.", "requestId": "agent"}
	for range 2 { // an exact replay notifies nothing more
		e.must("POST", fmt.Sprintf("/api/tasks/%d/complete", mine.ID), request, 200, nil)
		if rec := raw(t, e.h, "POST", fmt.Sprintf("%s/api/tasks/%d/report", api.GatewayPrefix, theirs.ID), workerHeaders(j.Token), body, nil); rec.Code != 200 {
			t.Fatalf("report: %d %s", rec.Code, rec.Body)
		}
	}

	// Events are handled in order: once the agent's completion is recorded,
	// a person's earlier completion would have been too.
	var rows []db.Notification
	deadline := time.Now().Add(5 * time.Second)
	for {
		var err error
		rows, err = e.store.ListNotifications(ctx, 10, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(rows) != 1 || rows[0].Event != db.EventCompleted || rows[0].TaskID == nil || *rows[0].TaskID != theirs.ID {
		t.Fatalf("completion notifications %+v", rows)
	}
}
