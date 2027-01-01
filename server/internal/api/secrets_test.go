package api_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/guard"
	"github.com/flexdinesh/stage/server/internal/notify"
	"github.com/flexdinesh/stage/server/internal/secretuse"
	"github.com/flexdinesh/stage/server/internal/t3"
	"github.com/google/uuid"
)

const commandJSON = `{"executable":"/opt/consume","args":["check","two words"],"dir":"/"}`

type secretFixture struct {
	t                                         *testing.T
	server                                    *httptest.Server
	path, caller, agent, owner, other, canary string
	calls                                     atomic.Int32
	changed                                   atomic.Bool
	run                                       func(context.Context) secretuse.State
}

func (f *secretFixture) provider(_ context.Context, run db.HostRun) (secretuse.HostTarget, bool) {
	id := "local"
	if f.changed.Load() {
		id = "replacement"
	}
	return secretuse.HostTarget{ID: id, Command: secretuse.Command{Executable: "/opt/consume", Args: []string{"check", "two words"}, Dir: "/"},
		Run: func(ctx context.Context, in io.Reader) secretuse.State {
			f.calls.Add(1)
			line, err := io.ReadAll(in)
			if err != nil || string(line) != f.canary+"\n" {
				f.t.Error("wrong private stdin")
			}
			if f.run != nil {
				return f.run(ctx)
			}
			return secretuse.Succeeded
		}}, run.ProjectID > 0 && run.MachineID == db.LocalMachine && run.Owner.InitiatorUserID > 0
}

func (f *secretFixture) serve(d api.Deps) {
	p, err := guard.New([]string{notificationOrigin}, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	f.server = httptest.NewServer(p.Wrap(api.NewRouter(d)))
	f.t.Cleanup(f.server.Close)
}

func (f *secretFixture) send(as, path, body string) (int, string) {
	method := "GET"
	if body != "" {
		method = "POST"
	}
	req, err := http.NewRequestWithContext(f.t.Context(), method, f.server.URL+f.path+path, strings.NewReader(body))
	if err != nil {
		f.t.Error(err)
		return 0, ""
	}
	if f.owner != "" {
		req.Host = "stage.test"
		req.Header.Set("Origin", notificationOrigin)
	} else {
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Origin", f.server.URL)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	switch as {
	case "agent", "stale":
		hint := f.caller
		if as == "stale" {
			hint += "wrong"
		}
		req.Header.Set("Stage-Caller-Session", hint)
		if f.agent != "" {
			req.Header.Set("Authorization", "Bearer "+f.agent)
		}
	case "owner", "other":
		cookie := f.owner
		if as == "other" {
			cookie = f.other
		}
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: "stage_session", Value: cookie})
		}
	case "untrusted":
		req.Header.Del("Sec-Fetch-Site")
	}
	res, err := f.server.Client().Do(req)
	if err != nil {
		f.t.Error(err)
		return 0, ""
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil || strings.Contains(string(data), f.canary) || !strings.Contains(res.Header.Get("Cache-Control"), "no-store") {
		f.t.Error("unsafe response")
	}
	return res.StatusCode, string(data)
}

func (f *secretFixture) expect(as, path, body string, want int) string {
	f.t.Helper()
	code, data := f.send(as, path, body)
	if code != want {
		f.t.Fatalf("%s %s: got %d want %d, %s", as, path, code, want, data)
	}
	return data
}

func (f *secretFixture) review() secretuse.HostReview {
	f.t.Helper()
	var data struct{ Reviews []secretuse.HostReview }
	if err := json.Unmarshal([]byte(f.expect("owner", "/reviews", "", 200)), &data); err != nil || len(data.Reviews) != 1 {
		f.t.Fatal("missing private review", err)
	}
	return data.Reviews[0]
}

func decisionJSON(r secretuse.HostReview, allow bool, value string) string {
	extra := ""
	if value != "" {
		extra = fmt.Sprintf(`,"value":%q`, value)
	}
	return fmt.Sprintf(`{"decision":%q,"revision":%q,"allow":%t%s}`, r.Decision, r.Revision, allow, extra)
}

func (f *secretFixture) request(direct bool) string {
	extra := ""
	if direct {
		extra = `,"command":` + commandJSON
	}
	return fmt.Sprintf(`{"requestId":%q,"key":"sample","purpose":"check once"%s}`, uuid.New(), extra)
}

func TestSecretSharedApproval(t *testing.T) {
	le := newLiveEnv(t)
	id, thread := le.run(t, le.alice, le.bob, "")
	f := &secretFixture{t: t, canary: rand.Text(), owner: le.bob, other: le.alice, agent: le.bobAgent,
		caller: fmt.Sprintf("%d:%s", dbtest.T3Connection, thread), path: fmt.Sprintf("/api/tasks/%d/attempts/1/secret-requests", id)}
	d := *le.deps
	start := func(provider secretuse.Provider) {
		var err error
		d.Secrets, err = secretuse.NewService(t.Context(), le.store, le.auth.StartAccess, provider, d.Engine.Connections.ProposalSession)
		if err != nil {
			t.Fatal(err)
		}
		le.push.SharedAccess = true
		d.Secrets.Notify = le.push.Review
		le.push.ReviewID = d.Secrets.ReviewID
		le.h = api.NewRouter(d)
		f.serve(d)
	}
	start(nil)
	body := f.request(false)
	f.expect("agent", "", body, 409)
	if !strings.Contains(f.expect("agent", "/support", "", 200), "secret_unavailable") || !strings.Contains(f.expect("owner", "/reviews", "", 200), `"reviews":[]`) {
		t.Fatal("unsupported target solicited input")
	}
	f.server.Close()
	start(f.provider)
	f.expect("agent", "/reviews", "", 403)
	f.expect("other", "/reviews", "", 404)
	f.expect("stale", "", body, 404)
	for _, bad := range []string{body + "{}", strings.Replace(body, "key", "Key", 1), strings.Replace(body, `"key"`, `"key":"a","key"`, 1),
		strings.Replace(body, `"key"`, `"command":null,"key"`, 1), strings.Replace(body, `"key"`, `"value":"`+f.canary+`","key"`, 1)} {
		f.expect("agent", "", bad, 400)
	}
	data := f.expect("agent", "", body, 200)
	var receipt map[string]any
	if json.Unmarshal([]byte(data), &receipt) != nil || len(receipt) != 3 || receipt["state"] != "pending_input" {
		t.Fatal("unexpected agent receipt")
	}
	f.expect("agent", "", strings.Replace(body, "once", "again", 1), 409)
	r := f.review()
	if r.Command != nil || r.AccountID != le.bobID || r.TaskID != id || r.Session.ExternalSessionID != thread || receipt["ref"] != r.Ref.String() {
		t.Fatal("review scope")
	}
	checkNotice := func(review secretuse.HostReview, count int) {
		t.Helper()
		var inbox struct{ Notifications []db.Notification }
		le.do(t, call{method: "GET", path: "/api/notifications", cookie: le.bob}, 200, &inbox)
		if len(inbox.Notifications) != count {
			t.Fatalf("got %d notices, want %d", len(inbox.Notifications), count)
		}
		detail := fmt.Sprintf("/api/tasks/%d", id)
		if le.do(t, call{method: "GET", path: detail, cookie: le.bob}, 200, nil)["reviewId"] != review.ReviewID ||
			le.do(t, call{method: "GET", path: detail, cookie: le.alice}, 200, nil)["reviewId"] != nil {
			t.Fatal("review marker not scoped to initiator")
		}
		row := inbox.Notifications[0]
		p := notify.PayloadFor(row, 1, "ignored")
		if !le.push.ReviewPending(row) || p.URL != fmt.Sprintf("/tasks/%d/session#review-%s", id, review.ReviewID) ||
			p.Title != "Private request" || p.Body != "Needs input · Review in Stage" || p.ProjectID != 0 ||
			row.ExternalSessionID != nil || row.ProjectTitle != nil || row.Title != p.Title {
			t.Fatal("unsafe review notice")
		}
		for _, cookie := range []string{le.alice, le.owner} {
			var hidden struct{ Notifications []db.Notification }
			le.do(t, call{method: "GET", path: "/api/notifications", cookie: cookie}, 200, &hidden)
			if len(hidden.Notifications) != 0 {
				t.Fatal("private notification reached another account")
			}
		}
	}
	f.expect("agent", "", body, 200)
	checkNotice(r, 1)
	path := "/" + r.Ref.String()
	supply := decisionJSON(r, true, f.canary)
	f.expect("agent", path+"/decision", supply, 403)
	f.expect("other", path+"/decision", supply, 404)
	f.expect("owner", path+"/decision", decisionJSON(r, true, ""), 400)
	if !strings.Contains(f.expect("owner", path+"/decision", supply, 200), `"ready"`) || f.calls.Load() != 0 {
		t.Fatal("supply must not dispatch")
	}
	prop := `{"command":` + commandJSON + `}`
	f.expect("agent", path+"/propose", strings.Replace(prop, "two words", "other", 1), 409)
	f.expect("agent", path+"/propose", prop, 200)
	f.expect("agent", path+"/propose", prop, 200)
	approval := f.review()
	checkNotice(approval, 2)
	if approval.ReviewID == r.ReviewID || approval.Decision == r.Decision || approval.Revision == r.Revision || approval.Command == nil || !approval.Expires.Equal(r.Expires) {
		t.Fatal("missing immutable proposal")
	}
	f.expect("owner", path+"/decision", supply, 409)
	f.expect("owner", path+"/decision", decisionJSON(approval, true, f.canary), 400)
	allow := decisionJSON(approval, true, "")
	started, release := make(chan struct{}), make(chan struct{})
	f.run = func(ctx context.Context) secretuse.State {
		close(started)
		select {
		case <-ctx.Done():
			return secretuse.Unknown
		case <-release:
			return secretuse.Succeeded
		}
	}
	done := make(chan string, 1)
	go func() { _, data := f.send("owner", path+"/decision", allow); done <- data }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("no dispatch")
	}
	f.expect("owner", path+"/decision", allow, 409)
	if !strings.Contains(f.expect("agent", path, "", 200), `"running"`) {
		t.Error("running status unavailable")
	}
	close(release)
	if !strings.Contains(<-done, `"succeeded"`) || f.calls.Load() != 1 {
		t.Fatal("not exactly one dispatch")
	}
	if !strings.Contains(f.expect("agent", "", body, 200), `"succeeded"`) {
		t.Fatal("request replay")
	}
	f.expect("agent", path+"?waitSeconds=26", "", 400)
	if !strings.Contains(f.expect("agent", path+"?waitSeconds=1", "", 200), `"succeeded"`) {
		t.Fatal("terminal wait")
	}
	// Losing the browser that supplied deferred input must fence its use
	// even if the issuing account still has a valid agent session.
	f.expect("agent", "", f.request(false), 200)
	r = f.review()
	path = "/" + r.Ref.String()
	f.expect("owner", path+"/decision", decisionJSON(r, true, f.canary), 200)
	if err := le.auth.SignOut(t.Context(), le.bob, store.SessionBrowser); err != nil {
		t.Fatal(err)
	}
	f.expect("agent", path+"/propose", prop, 409)
	f.expect("owner", "/reviews", "", 401)
	if f.calls.Load() != 1 {
		t.Fatal("released after logout")
	}
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(f.expect("agent", path, "", 200), `"expired"`) {
		if time.Now().After(deadline) {
			t.Fatal("revoked input still ready")
		}
		time.Sleep(50 * time.Millisecond)
	}

}

func TestSecretPersonalRecovery(t *testing.T) {
	var d api.Deps
	e := newEnv(t, func(deps *api.Deps) { d = *deps })
	if _, err := e.store.ConfigureAccess(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	id := e.task(e.project("/work/app").ID, "check", nil).ID
	var running task
	e.must("POST", startPath(id), nil, 200, &running)
	f := &secretFixture{t: t, canary: rand.Text(), caller: fmt.Sprintf("%d:%s", dbtest.T3Connection, *running.ExternalSessionID),
		path: fmt.Sprintf("/api/tasks/%d/attempts/1/secret-requests", id)}
	start := func() context.CancelFunc {
		ctx, cancel := context.WithCancel(t.Context())
		var err error
		d.Secrets, err = secretuse.NewService(ctx, e.store, nil, f.provider, d.Engine.Connections.ProposalSession)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		f.serve(d)
		return cancel
	}
	stop := start()
	f.expect("untrusted", "/reviews", "", 403)
	f.expect("agent", "/reviews", "", 403)
	f.expect("agent", "", f.request(true), 200)
	r := f.review()
	path := "/" + r.Ref.String() + "/decision"
	f.expect("owner", path, decisionJSON(r, false, f.canary), 400)
	f.expect("owner", path, decisionJSON(r, false, ""), 200)
	f.expect("owner", path, decisionJSON(r, true, f.canary), 409)
	body := f.request(true)
	f.expect("agent", "", body, 200)
	r = f.review()
	path = "/" + r.Ref.String()
	f.changed.Store(true)
	f.expect("owner", path+"/decision", decisionJSON(r, true, f.canary), 409)
	stop()
	f.server.Close()
	cancel := start()
	defer cancel()
	if !strings.Contains(f.expect("agent", path, "", 200), `"expired"`) {
		t.Fatal("recovered open decision")
	}
	f.expect("owner", path+"/decision", decisionJSON(r, true, f.canary), 409)
	f.expect("agent", "", body, 409)
	if f.calls.Load() != 0 {
		t.Fatal("dispatch without authority")
	}
	// Recovery must also discard a held line.
	f.expect("agent", "", f.request(false), 200)
	r = f.review()
	path = "/" + r.Ref.String()
	f.expect("owner", path+"/decision", decisionJSON(r, true, f.canary), 200)
	cancel()
	f.server.Close()
	stopAgain := start()
	defer stopAgain()
	f.expect("agent", path+"/propose", `{"command":`+commandJSON+`}`, 409)
	if !strings.Contains(f.expect("agent", path, "", 200), `"expired"`) {
		t.Fatal("recovered held line")
	}
	f.run = func(context.Context) secretuse.State { return secretuse.State(f.canary) }
	f.expect("agent", "", f.request(true), 200)
	r = f.review()
	path = "/" + r.Ref.String() + "/decision"
	if !strings.Contains(f.expect("owner", path, decisionJSON(r, true, f.canary), 200), `"unknown"`) {
		t.Fatal("raw outcome")
	}
	f.expect("owner", path, decisionJSON(r, true, f.canary), 409)
	if f.calls.Load() != 1 {
		t.Fatal("unknown redispatched")
	}
	// Invalidate the pin in flight. The consumer must observe cancellation,
	// and even a late success must be recorded as unknown.
	started := make(chan struct{})
	f.run = func(ctx context.Context) secretuse.State {
		close(started)
		<-ctx.Done()
		return secretuse.Succeeded
	}
	f.expect("agent", "", f.request(true), 200)
	r = f.review()
	path = "/" + r.Ref.String()
	done := make(chan string, 1)
	go func() { _, data := f.send("owner", path+"/decision", decisionJSON(r, true, f.canary)); done <- data }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("dispatch did not start")
	}
	f.changed.Store(false)
	if !strings.Contains(f.expect("agent", path+"?waitSeconds=5", "", 200), `"unknown"`) {
		t.Error("lost cancellation")
	}
	if !strings.Contains(<-done, `"unknown"`) {
		t.Fatal("late success accepted")
	}
	f.expect("owner", path+"/decision", decisionJSON(r, true, f.canary), 409)

	f.expect("agent", "", f.request(true), 200)
	r = f.review()
	if _, err := e.store.TransitionTask(t.Context(), db.Transition{TaskID: id, To: db.StateFailed}); err != nil {
		t.Fatal(err)
	}
	f.expect("owner", "/"+r.Ref.String()+"/decision", decisionJSON(r, true, f.canary), 404)
	if f.calls.Load() != 2 {
		t.Fatal("stale dispatch")
	}
}

// A copied root hint from a nested process may request review, but cannot
// read it, submit input, spend the decision or carry it into another run.
func TestSecretProposalContinuity(t *testing.T) {
	var d api.Deps
	e := newEnv(t, func(deps *api.Deps) { d = *deps })
	ctx := t.Context()
	if _, err := e.store.ConfigureAccess(ctx, nil); err != nil {
		t.Fatal(err)
	}
	id := e.task(e.project("/work/app").ID, "check", nil).ID
	var running task
	e.must("POST", startPath(id), nil, 200, &running)
	ref := *running.ExternalSessionID
	const conn = dbtest.T3Connection
	local, ok := d.Engine.Connections.Machines().Local(db.LocalMachine)
	if !ok {
		t.Fatal("missing local machine")
	}
	a, ok := local.Adapter(conn)
	if !ok {
		t.Fatal("missing adapter")
	}
	f := &secretFixture{t: t, canary: rand.Text(), caller: fmt.Sprintf("%d:%s", conn, ref),
		path: fmt.Sprintf("/api/tasks/%d/attempts/1/secret-requests", id)}
	var err error
	d.Secrets, err = secretuse.NewService(ctx, e.store, nil, f.provider, d.Engine.Connections.ProposalSession)
	if err != nil {
		t.Fatal(err)
	}
	f.serve(d)
	unavailable := func() {
		t.Helper()
		if !strings.Contains(f.expect("agent", "/support", "", 200), "secret_session_unavailable") {
			t.Fatal("missing session guidance")
		}
		f.expect("agent", "", f.request(true), 409)
	}
	// An adapter with all required operations but no declaration is off.
	local.Install(conn, conn, struct{ execution.Adapter }{a})
	unavailable()
	local.Install(conn, conn, a)
	if err := e.fake.SetThread(ref, func(th *t3.ThreadDetail) { th.RelationshipToParent = "subagent"; th.ParentThreadID = "parent" }); err != nil {
		t.Fatal(err)
	}
	unavailable()
	if err := e.fake.SetThread(ref, func(th *t3.ThreadDetail) { th.RelationshipToParent = ""; th.ParentThreadID = "" }); err != nil {
		t.Fatal(err)
	}

	for _, change := range []string{"offline", "reconnect", "new turn", "replacement attempt"} {
		f.expect("stale", "", f.request(true), 404)
		f.expect("agent", "", f.request(true), 200)
		r := f.review()
		path := "/" + r.Ref.String() + "/decision"
		f.expect("agent", "/reviews", "", 403)
		f.expect("agent", path, decisionJSON(r, true, ""), 403)
		f.expect("untrusted", path, decisionJSON(r, true, ""), 403)
		code := 409
		switch change {
		case "offline":
			e.fake.SetProbe(t3.Probe{})
			f.expect("owner", path, decisionJSON(r, true, f.canary), 409)
			e.fake.SetProbe(t3.Probe{Reachable: true})
		case "reconnect":
			local.Retired(conn)
			unavailable()
			local.Install(conn, conn, a)
		case "new turn":
			if err := e.fake.SetThread(ref, func(th *t3.ThreadDetail) { th.LatestRunID = "replacement" }); err != nil {
				t.Fatal(err)
			}
		case "replacement attempt":
			if _, err := e.store.TransitionTask(ctx, db.Transition{TaskID: id, To: db.StateFailed}); err != nil {
				t.Fatal(err)
			}
			e.must("POST", startPath(id), nil, 200, &running)
			if *running.ExternalSessionID == ref {
				t.Fatal("old session reused")
			}
			code = 404
		}
		f.expect("owner", path, decisionJSON(r, true, f.canary), code)
		if f.calls.Load() != 0 {
			t.Fatalf("%s released input", change)
		}
	}
}
