package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/t3"
)

// Live session projections (#900): on a Teams v1 server a run's live
// session content belongs to its initiator. Bob runs Alice's team task on
// Alice's machine; Alice (the registration owner), Carol and the team admin
// see its progress and none of its session.

const (
	liveReply = "SENTINEL-REPLY-900"
	liveTitle = "SENTINEL-TITLE-900"
	liveError = "t3 exploded"
)

// liveRun starts task id as cookie and gives its session the sentinel
// reply and title, then lets it finish (done, awaiting review). It returns
// the session's external id.
func (se *startEnv) liveRun(t *testing.T, cookie string, id int64) string {
	t.Helper()
	got := se.do(t, call{method: "POST", path: startPath(id), cookie: cookie}, 200, nil)
	thread, _ := got["externalSessionId"].(string)
	if thread == "" {
		t.Fatalf("start of %d has no session: %v", id, got)
	}
	if err := se.fake.SetReply(thread, t3.Reply{Text: liveReply}); err != nil {
		t.Fatal(err)
	}
	if err := se.fake.SetThread(thread, func(d *t3.ThreadDetail) { d.Title = liveTitle }); err != nil {
		t.Fatal(err)
	}
	if err := se.fake.SetStatus(thread, t3.StatusCompleted); err != nil {
		t.Fatal(err)
	}
	if err := se.engine.Observe.PollActive(t.Context()); err != nil {
		t.Fatal(err)
	}
	return thread
}

// text is v as JSON.
func liveText(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// noLive asserts text names none of the session's content.
func noLive(t *testing.T, label, text string, secrets ...string) {
	t.Helper()
	for _, s := range append(secrets, liveReply, liveTitle, liveError) {
		if strings.Contains(text, s) {
			t.Fatalf("%s discloses %q: %s", label, s, text)
		}
	}
}

// hiddenTask asserts a task row shows progress and no session fields.
func hiddenTask(t *testing.T, label string, row map[string]any, status string) {
	t.Helper()
	if row["status"] != status {
		t.Fatalf("%s: status %v, want %s", label, row["status"], status)
	}
	for _, k := range []string{"session", "externalSessionId", "lastWordPreview", "lastWordAt", "lastError"} {
		if row[k] != nil {
			t.Fatalf("%s: %s = %v, want null", label, k, row[k])
		}
	}
	if links, _ := row["links"].(map[string]any); len(links) != 0 {
		t.Fatalf("%s: links = %v", label, links)
	}
}

func (se *startEnv) listed(t *testing.T, c call, id int64) map[string]any {
	t.Helper()
	var list struct{ Tasks []map[string]any }
	c.method, c.path = "GET", "/api/tasks?finished=all"
	se.do(t, c, 200, &list)
	for _, row := range list.Tasks {
		if row["id"] == float64(id) {
			return row
		}
	}
	t.Fatalf("task %d not listed", id)
	return nil
}

func TestTeamsLiveProjectionInitiatorOnly(t *testing.T) {
	se := newStartEnv(t)
	id := se.task(t, se.alice, dbtest.T3Connection, se.ws, "")
	tree := se.do(t, call{method: "POST", path: "/api/trees", cookie: se.alice,
		body: fmt.Sprintf(`{"title":"live","tasks":[{"taskId":%d}]}`, id)}, 201, nil)
	thread := se.liveRun(t, se.bob, id)
	taskPath := fmt.Sprintf("/api/tasks/%d", id)
	treePath := fmt.Sprintf("/api/trees/%v", tree["id"])
	refPath := "/api/refs/resolve?ref=" + url.QueryEscape(fmt.Sprintf("#%d", id))

	// Bob, the initiator, reads his session.
	bob := se.do(t, call{method: "GET", path: taskPath, cookie: se.bob}, 200, nil)
	if bob["externalSessionId"] != thread || bob["session"] == nil {
		t.Fatalf("initiator task = %v", liveText(t, bob))
	}
	if text := liveText(t, bob); !strings.Contains(text, liveReply) {
		t.Fatalf("initiator misses the reply: %s", text)
	}
	if links, _ := bob["links"].(map[string]any); len(links) == 0 {
		t.Fatalf("initiator links = %v", bob["links"])
	}
	status, _ := bob["status"].(string)
	if row := se.listed(t, call{cookie: se.bob}, id); row["externalSessionId"] != thread {
		t.Fatalf("initiator list row = %v", row)
	}
	if got := se.do(t, call{method: "GET", path: refPath, cookie: se.bob}, 200, nil); got["session"] == nil {
		t.Fatalf("initiator ref = %v", got)
	}

	for _, who := range []struct{ name, cookie string }{{"alice", se.alice}, {"carol", se.carol}, {"admin", se.owner}} {
		got := se.do(t, call{method: "GET", path: taskPath, cookie: who.cookie}, 200, nil)
		hiddenTask(t, who.name+" get", got, status)
		noLive(t, who.name+" get", liveText(t, got), thread)
		for _, k := range []string{"finalReply", "usage", "facts", "sessionPush", "sessionOperations", "reported"} {
			if _, ok := got[k]; ok {
				t.Fatalf("%s get: %s = %v", who.name, k, got[k])
			}
		}
		sessions, _ := got["sessions"].([]any)
		if len(sessions) != 1 {
			t.Fatalf("%s get: sessions %v", who.name, got["sessions"])
		}
		if s := sessions[0].(map[string]any); s["attempt"] != float64(1) || s["current"] != true || s["state"] == nil {
			t.Fatalf("%s get: session entry %v", who.name, s)
		}

		row := se.listed(t, call{cookie: who.cookie}, id)
		hiddenTask(t, who.name+" list", row, status)
		noLive(t, who.name+" list", liveText(t, row), thread)

		tr := se.do(t, call{method: "GET", path: treePath, cookie: who.cookie}, 200, nil)
		noLive(t, who.name+" tree", liveText(t, tr), thread)
		members, _ := tr["tasks"].([]any)
		if len(members) != 1 {
			t.Fatalf("%s tree tasks = %v", who.name, tr["tasks"])
		}
		hiddenTask(t, who.name+" tree", members[0].(map[string]any), status)

		ref := se.do(t, call{method: "GET", path: refPath, cookie: who.cookie}, 200, nil)
		if ref["taskId"] != float64(id) || ref["session"] != nil {
			t.Fatalf("%s ref = %v", who.name, ref)
		}
		noLive(t, who.name+" ref", liveText(t, ref), thread)
	}

	// MCP reads through REST: the same projection.
	credential := func(cookie string) string {
		var cred struct{ Token string }
		se.do(t, call{method: "POST", path: "/api/account/agent-credential", body: fmt.Sprintf(`{"teamId":%d}`, se.def), cookie: cookie}, 200, &cred)
		return cred.Token
	}
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	mux.Handle("/mcp", se.deps.Access.MCP(agenttools.HTTPHandler(&capability.API{Client: client.NewInProcess(se.h, srv.URL)})))
	mux.Handle("/", se.h)
	tool := func(token, name string, args map[string]any) string {
		t.Helper()
		h := &http.Client{Transport: bearerTransport{http.DefaultTransport, token}}
		s, err := mcp.NewClient(&mcp.Implementation{Name: "live-test", Version: "1"}, nil).Connect(t.Context(),
			&mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp", HTTPClient: h, DisableStandaloneSSE: true}, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		res, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("MCP %s = %q %v", name, toolText(res), err)
		}
		return toolText(res)
	}
	if text := tool(credential(se.bob), "task_show", map[string]any{"id": id}); !strings.Contains(text, thread) {
		t.Fatalf("initiator's agent task_show misses its session: %s", text)
	}
	for _, who := range []struct{ name, cookie string }{{"alice", se.alice}, {"carol", se.carol}} {
		token := credential(who.cookie)
		got := tool(token, "task_show", map[string]any{"id": id})
		if !strings.Contains(got, status) {
			t.Fatalf("%s agent task_show misses progress: %s", who.name, got)
		}
		noLive(t, who.name+" agent task_show", got, thread)
		listed := tool(token, "task_list", map[string]any{"finished": "all"})
		if !strings.Contains(listed, fmt.Sprintf(`"id":%d`, id)) {
			t.Fatalf("%s agent task_list misses the task: %s", who.name, listed)
		}
		noLive(t, who.name+" agent task_list", listed, thread)
	}
}

// A failed launch's raw harness error is the initiator's too.
func TestTeamsLiveProjectionLaunchError(t *testing.T) {
	se := newStartEnv(t)
	id := se.task(t, se.alice, dbtest.T3Connection, se.ws, "")
	se.t3.failLaunch.Store(true)
	se.do(t, call{method: "POST", path: startPath(id), cookie: se.bob}, 502, nil)
	se.t3.failLaunch.Store(false)
	taskPath := fmt.Sprintf("/api/tasks/%d", id)
	bob := se.do(t, call{method: "GET", path: taskPath, cookie: se.bob}, 200, nil)
	if text := liveText(t, bob); !strings.Contains(text, liveError) {
		t.Fatalf("initiator misses the launch error: %s", text)
	}
	for _, who := range []struct{ name, cookie string }{{"alice", se.alice}, {"carol", se.carol}, {"admin", se.owner}} {
		got := se.do(t, call{method: "GET", path: taskPath, cookie: who.cookie}, 200, nil)
		if got["status"] != bob["status"] || got["state"] != bob["state"] {
			t.Fatalf("%s: progress %v/%v, want %v/%v", who.name, got["status"], got["state"], bob["status"], bob["state"])
		}
		noLive(t, who.name+" get", liveText(t, got))
		noLive(t, who.name+" list", liveText(t, se.listed(t, call{cookie: who.cookie}, id)))
	}
}

// Bob's private work is absent to everyone else, session and all.
func TestTeamsLiveProjectionPrivateWork(t *testing.T) {
	se := newStartEnv(t)
	id := se.task(t, se.bob, dbtest.T3Connection, se.ws, `,"visibility":"private"`)
	se.liveRun(t, se.bob, id)
	for _, cookie := range []string{se.alice, se.carol, se.owner} {
		se.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", id), cookie: cookie}, 404, nil)
		var list struct{ Tasks []map[string]any }
		se.do(t, call{method: "GET", path: "/api/tasks?finished=all", cookie: cookie}, 200, &list)
		if len(list.Tasks) != 0 {
			t.Fatalf("private task listed: %v", list.Tasks)
		}
	}
}

// An attempt without a verified initiator (a legacy row) is closed: nobody
// reads its session on Teams, not even the person who started it.
func TestTeamsLiveProjectionUnattributedAttempt(t *testing.T) {
	se := newStartEnv(t)
	id := se.task(t, se.alice, dbtest.T3Connection, se.ws, "")
	thread := se.liveRun(t, se.bob, id)
	if _, err := testDB.Pool.ExecContext(t.Context(), `UPDATE execution_attempts SET initiator_user_id=NULL, initiator_kind=NULL, team_id=NULL WHERE task_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	a, err := se.store.Attempt(t.Context(), id, 1)
	if err != nil || a.LiveIdentity() != nil {
		t.Fatalf("legacy attempt identity = %+v %v", a.LiveIdentity(), err)
	}
	status, _ := se.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", id), cookie: se.alice}, 200, nil)["status"].(string)
	if status == "" {
		t.Fatal("no status")
	}
	for _, who := range []struct{ name, cookie string }{{"alice", se.alice}, {"bob", se.bob}, {"carol", se.carol}, {"admin", se.owner}} {
		got := se.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", id), cookie: who.cookie}, 200, nil)
		hiddenTask(t, who.name, got, status)
		noLive(t, who.name, liveText(t, got), thread)
	}
}

// The badge and the inbox follow the same rule: needs input counts only
// for the initiator, and no other notification row names the session.
func TestTeamsLiveProjectionInbox(t *testing.T) {
	se := newStartEnv(t)
	id := se.task(t, se.alice, dbtest.T3Connection, se.ws, "")
	got := se.do(t, call{method: "POST", path: startPath(id), cookie: se.bob}, 200, nil)
	thread, _ := got["externalSessionId"].(string)
	if _, err := se.fake.AddUserInput(thread, []t3.Question{{ID: "q", Question: liveTitle, Options: []t3.QuestionOption{{Label: "Yes"}}}}); err != nil {
		t.Fatal(err)
	}
	if err := se.engine.Observe.PollActive(t.Context()); err != nil {
		t.Fatal(err)
	}
	if row := se.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", id), cookie: se.alice}, 200, nil); row["status"] != "needs_input" {
		t.Fatalf("status = %v", row["status"])
	}
	for _, who := range []struct {
		name, cookie string
		badge        float64
	}{{"bob", se.bob, 1}, {"alice", se.alice, 0}, {"carol", se.carol, 0}, {"admin", se.owner, 0}} {
		if b := se.do(t, call{method: "GET", path: "/api/badge", cookie: who.cookie}, 200, nil); b["needsInput"] != who.badge {
			t.Fatalf("%s badge = %v, want %v", who.name, b, who.badge)
		}
		groups := se.do(t, call{method: "GET", path: "/api/notifications/groups", cookie: who.cookie}, 200, nil)
		if w, _ := groups["waitingSessions"].([]any); len(w) != 0 {
			t.Fatalf("%s waitingSessions = %v", who.name, w)
		}
		if who.name == "bob" {
			continue
		}
		noLive(t, who.name+" groups", liveText(t, groups), thread)
		noLive(t, who.name+" notifications", liveText(t, se.do(t, call{method: "GET", path: "/api/notifications", cookie: who.cookie}, 200, nil)), thread)
	}
}

// An accepted result keeps what the work produced for everyone and its
// observed session evidence (session, links, observed reply) for the
// initiator only.
func TestTeamsLiveProjectionAcceptedEvidence(t *testing.T) {
	se := newStartEnv(t)
	id := se.task(t, se.alice, dbtest.T3Connection, se.ws, "")
	thread := se.liveRun(t, se.bob, id)
	var p struct {
		Revision        int64
		EvidenceVersion string
	}
	se.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d/completion-preview", id), cookie: se.bob}, 200, &p)
	preview := func(cookie string) map[string]any {
		t.Helper()
		got := se.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d/completion-preview", id), cookie: cookie}, 200, nil)
		e, _ := got["evidence"].(map[string]any)
		return e
	}
	if e := preview(se.bob); e["externalSessionId"] != thread {
		t.Fatalf("initiator preview = %v", e)
	}
	for _, cookie := range []string{se.alice, se.carol, se.owner} {
		e := preview(cookie)
		if e["session"] != nil || e["reply"] != nil {
			t.Fatalf("projected preview = %v", e)
		}
		noLive(t, "completion preview", liveText(t, e), thread, liveReply)
	}
	se.do(t, call{method: "POST", path: fmt.Sprintf("/api/tasks/%d/complete", id), cookie: se.bob,
		body: fmt.Sprintf(`{"requestId":"accept-%d","revision":%d,"evidenceVersion":%q}`, id, p.Revision, p.EvidenceVersion)}, 200, nil)
	evidence := func(cookie string) map[string]any {
		t.Helper()
		got := se.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", id), cookie: cookie}, 200, nil)
		list, _ := got["acceptances"].([]any)
		if len(list) != 1 || got["status"] != "completed" {
			t.Fatalf("acceptances = %v status %v", got["acceptances"], got["status"])
		}
		return list[0].(map[string]any)["evidence"].(map[string]any)
	}
	if e := evidence(se.bob); e["reply"] != liveReply || e["externalSessionId"] != thread {
		t.Fatalf("initiator evidence = %v", e)
	}
	for _, cookie := range []string{se.alice, se.carol, se.owner} {
		e := evidence(cookie)
		if e["taskId"] != float64(id) || e["session"] != nil || e["reply"] != nil {
			t.Fatalf("projected evidence = %v", e)
		}
		noLive(t, "evidence", liveText(t, e), thread)
	}
}
