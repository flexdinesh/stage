package api_test

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/jobs"
	"github.com/flexdinesh/stage/server/internal/notify"
	"github.com/flexdinesh/stage/server/internal/workevent"
)

// liveNotifyEnv is a startEnv whose notifier runs as serve wires it on a
// shared Teams v1 server, pushing through a recording client.
type liveNotifyEnv struct {
	*startEnv
	pushes *pushRecorder
	srv    *httptest.Server
	// stopPushes stops the push jobs and waits for them.
	stopPushes func()
}

func newLiveNotifyEnv(t *testing.T) *liveNotifyEnv {
	t.Helper()
	le := &liveNotifyEnv{startEnv: newStartEnv(t), pushes: &pushRecorder{byPath: map[string]int{}}}
	le.push.SharedAccess = true
	le.push.HTTPClient = le.pushes
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	le.stopPushes = runPushes(ctx, le.store, le.push)
	le.srv = httptest.NewServer(le.h)
	t.Cleanup(le.srv.Close)
	return le
}

// runPushes runs p's push jobs as serve does, in the background until ctx
// ends or stop returns.
func runPushes(ctx context.Context, store *db.Store, p *notify.Notifier) (stop func()) {
	r := jobs.NewRunner(store, nil, p.Handlers()...)
	p.Kick = r.Kick
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.Run(ctx)
	}()
	return func() {
		cancel()
		<-done
	}
}

// waitNoPushJobs waits until every push job ended.
func waitNoPushJobs(t *testing.T, store *db.Store) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		due, err := store.NextJobDue(t.Context(), []string{"push.entry", "push.held", "push.send"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if due == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("push jobs still live, due %s", due)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// pushRecorder counts pushes by endpoint path.
type pushRecorder struct {
	mu     sync.Mutex
	byPath map[string]int
}

func (p *pushRecorder) Do(r *http.Request) (*http.Response, error) {
	p.mu.Lock()
	p.byPath[r.URL.Path]++
	p.mu.Unlock()
	return &http.Response{StatusCode: http.StatusCreated, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
}

func (p *pushRecorder) count(path string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.byPath[path]
}

// waitPushes waits until path received want pushes.
func (p *pushRecorder) waitPushes(t *testing.T, path string, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for p.count(path) < want {
		if time.Now().After(deadline) {
			t.Fatalf("%s: %d pushes, want %d", path, p.count(path), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// running creates a task titled title on the T3 connection as Alice and
// starts it as starter: a run on Alice's machine whose initiator is
// starter.
func (le *liveNotifyEnv) running(t *testing.T, starter, title string) int64 {
	t.Helper()
	var task struct{ ID int64 }
	le.do(t, call{method: "POST", path: "/api/tasks", cookie: le.alice,
		body: fmt.Sprintf(`{"connectionId":%d,"workspaceId":%q,"title":%q,"prompt":"p"}`, dbtest.T3Connection, le.ws, title)}, 201, &task)
	if got := le.do(t, call{method: "POST", path: startPath(task.ID), cookie: starter}, 200, nil); got["state"] != "running" {
		t.Fatalf("start: state %v", got["state"])
	}
	return task.ID
}

// bindPush binds a push subscription at https://push.example/<name> to
// cookie's browser session, with real browser-style keys.
func (le *liveNotifyEnv) bindPush(t *testing.T, cookie, name string) string {
	t.Helper()
	return le.bindPushIn(t, cookie, name, nil)
}

// bindPushIn is bindPush with request headers (a team selector).
func (le *liveNotifyEnv) bindPushIn(t *testing.T, cookie, name string, headers [][2]string) string {
	t.Helper()
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		t.Fatal(err)
	}
	le.do(t, call{method: "POST", path: "/api/push/subscriptions", cookie: cookie, headers: headers, body: fmt.Sprintf(`{"endpoint":"https://push.example/%s","keys":{"p256dh":%q,"auth":%q}}`,
		name, base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()), base64.RawURLEncoding.EncodeToString(secret))}, 204, nil)
	return "/" + name
}

// record moves the task into needs_input and records that change; the
// callback signals its delivery.
func (le *liveNotifyEnv) record(t *testing.T, id int64) func() {
	t.Helper()
	task, err := le.store.GetTask(t.Context(), id)
	if err == nil && task.State != db.StateNeedsInput {
		_, err = le.store.TransitionTask(t.Context(), db.Transition{TaskID: id, To: db.StateNeedsInput})
	}
	if err != nil {
		t.Fatal(err)
	}
	done, err := le.push.Record(t.Context(), le.store, workevent.Notice{
		Task: &workevent.TaskChange{TaskID: id, From: db.StateRunning, To: db.StateNeedsInput}, At: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	return done
}

// allRows is every stored notification (an unrestricted read).
func (le *liveNotifyEnv) allRows(t *testing.T) []db.Notification {
	t.Helper()
	rows, err := le.store.ListNotifications(context.Background(), 100, nil)
	return mustValue(t, rows, err)
}

// stream opens cookie's notification stream after 0 and returns the
// notification rows of its replay, then its first unread snapshot.
func (le *liveNotifyEnv) stream(t *testing.T, cookie string) ([]streamRow, unreadEvent) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", le.srv.URL+"/api/notifications/stream?after=0", nil)
	req = mustValue(t, req, err)
	req.Host = "stage.test"
	req.AddCookie(&http.Cookie{Name: "stage_session", Value: cookie})
	res, err := le.srv.Client().Do(req)
	res = mustValue(t, res, err)
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("stream %d", res.StatusCode)
	}
	events := sseReader(t, res)
	readHello(t, events)
	var rows []streamRow
	for {
		ev := nextSSE(t, events, true)
		if ev.name == "unread" {
			return rows, decodeEvent[unreadEvent](t, ev, "unread")
		}
		rows = append(rows, decodeEvent[streamRow](t, ev, "notification"))
	}
}

// noSentinel asserts none of cookie's inbox reads (list, groups, stream
// replay and snapshot) carry sentinel.
func (le *liveNotifyEnv) noSentinel(t *testing.T, who, cookie, sentinel string) {
	t.Helper()
	for _, path := range []string{"/api/notifications", "/api/notifications/groups", "/api/notifications/groups?filter=unread"} {
		body := le.do(t, call{method: "GET", path: path, cookie: cookie}, 200, nil)
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), sentinel) {
			t.Fatalf("%s: GET %s leaks the private notification: %s", who, path, raw)
		}
	}
	rows, unread := le.stream(t, cookie)
	if len(rows) != 0 || unread.Badge != 0 || len(unread.Tags) != 0 {
		t.Fatalf("%s: stream replay %+v, snapshot %+v; want nothing", who, rows, unread)
	}
}

// Bob's run on Alice's machine reaching needs_input notifies Bob only:
// one receipt, his stream, list and push. Alice (the machine owner),
// Carol, Dan and the team admin receive nothing and never see its title.
func TestTeamsLiveNotificationReachesOnlyInitiator(t *testing.T) {
	le := newLiveNotifyEnv(t)
	const sentinel = "sentinel-live-title-7f3a"
	bobPush := le.bindPush(t, le.bob, "bob")
	alicePush := le.bindPush(t, le.alice, "alice")
	ownerPush := le.bindPush(t, le.owner, "owner")
	id := le.running(t, le.bob, sentinel)

	le.record(t, id)()
	le.pushes.waitPushes(t, bobPush, 1)
	rows := le.allRows(t)
	if len(rows) != 1 || rows[0].Title != sentinel || rows[0].Event != db.EventNeedsInput {
		t.Fatalf("stored rows %+v", rows)
	}
	nid := rows[0].ID
	if _, err := le.store.NotificationForDelivery(db.WithUser(t.Context(), le.bobID), nid); err != nil {
		t.Fatalf("bob receipt: %v", err)
	}
	for _, user := range []int64{le.aliceID, le.danID, le.teamsEnv.owner.Account.ID} {
		if _, err := le.store.NotificationForDelivery(db.WithUser(t.Context(), user), nid); err == nil {
			t.Fatalf("user %d has a receipt for the private notification", user)
		}
	}

	got, unread := le.stream(t, le.bob)
	wantURL := fmt.Sprintf("/tasks/%d/session", id)
	if len(got) != 1 || got[0].ID != nid || got[0].Title != sentinel || got[0].URL != wantURL || got[0].Read || unread.Badge != 1 {
		t.Fatalf("bob stream %+v, snapshot %+v", got, unread)
	}
	var list struct{ Notifications []struct{ ID int64 } }
	le.do(t, call{method: "GET", path: "/api/notifications", cookie: le.bob}, 200, &list)
	if len(list.Notifications) != 1 || list.Notifications[0].ID != nid {
		t.Fatalf("bob list %+v", list)
	}
	for _, who := range []struct{ name, cookie string }{{"alice", le.alice}, {"carol", le.carol}, {"dan", le.dan}, {"admin", le.owner}} {
		le.noSentinel(t, who.name, who.cookie, sentinel)
	}
	if n := le.pushes.count(alicePush) + le.pushes.count(ownerPush); n != 0 {
		t.Fatalf("%d pushes reached Alice or the admin", n)
	}
}

// A run without a trustworthy initiator (a legacy attempt row) and a
// session no attempt owns produce no private delivery at all.
func TestTeamsLiveNotificationWithoutInitiator(t *testing.T) {
	le := newLiveNotifyEnv(t)
	const sentinel = "sentinel-legacy-title-91c2"
	id := le.running(t, le.bob, sentinel)
	if _, err := testDB.Pool.ExecContext(t.Context(), `UPDATE execution_attempts SET team_id=NULL, initiator_user_id=NULL, initiator_kind=NULL, authorizer_user_id=NULL WHERE task_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if done := le.record(t, id); done != nil {
		t.Fatal("a legacy attempt recorded a private notification")
	}
	session := workevent.Notice{Session: &workevent.SessionChange{
		Session: &db.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: "unowned-thread"}, Title: sentinel, To: db.StateNeedsInput}, At: time.Now()}
	if done, err := le.push.Record(t.Context(), le.store, session); err != nil || done != nil {
		t.Fatalf("an unowned session recorded a notification: %v", err)
	}
	if rows := le.allRows(t); len(rows) != 0 {
		t.Fatalf("stored rows %+v", rows)
	}
	for _, who := range []struct{ name, cookie string }{{"bob", le.bob}, {"alice", le.alice}, {"admin", le.owner}} {
		le.noSentinel(t, who.name, who.cookie, sentinel)
	}
}

// A session-private push is revalidated at send time: once Bob leaves the
// team after the event was recorded, nothing is pushed to him.
func TestTeamsLiveNotificationPushRevalidated(t *testing.T) {
	le := newLiveNotifyEnv(t)
	bobPush := le.bindPush(t, le.bob, "bob")
	alicePush := le.bindPush(t, le.alice, "alice")
	bobRun := le.running(t, le.bob, "bob run")
	aliceRun := le.running(t, le.alice, "alice run")

	le.record(t, bobRun)()
	le.pushes.waitPushes(t, bobPush, 1)

	le.stopPushes()
	if le.record(t, bobRun) == nil {
		t.Fatal("no notification recorded while Bob is a member")
	}
	le.do(t, call{method: "DELETE", path: fmt.Sprintf("/api/teams/%d/members/%d", le.def, le.bobID), cookie: le.owner}, 204, nil)
	le.record(t, aliceRun)
	runPushes(t.Context(), le.store, le.push)
	le.pushes.waitPushes(t, alicePush, 1)
	waitNoPushJobs(t, le.store)
	if n := le.pushes.count(bobPush); n != 1 {
		t.Fatalf("bob received %d pushes, want 1 (none after leaving the team)", n)
	}
	// Recording after the loss stores nothing for him.
	if done := le.record(t, bobRun); done != nil {
		t.Fatal("recorded a private notification for a removed member")
	}
}
