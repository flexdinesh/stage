package notify

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/jobs"
	"github.com/flexdinesh/stage/server/internal/t3"
	"github.com/flexdinesh/stage/server/internal/workevent"
)

var testDB dbtest.DB

const subject = "https://stage.test"

func newNotifier(t *testing.T) (*Notifier, *db.Store) {
	store := db.NewStore(testDB.Reset(t))
	return New(store, subject, slog.New(slog.NewTextHandler(io.Discard, nil))), store
}

// record commits notices' inbox entries as a producer does; their push jobs
// wait.
func record(t *testing.T, n *Notifier, notices ...workevent.Notice) {
	t.Helper()
	err := workevent.Recorder(n.Record).Write(t.Context(), n.store, func(*db.Store) ([]workevent.Notice, error) { return notices, nil })
	if err != nil {
		t.Fatal(err)
	}
}

// handle records notices and runs every job due now.
func handle(t *testing.T, n *Notifier, notices ...workevent.Notice) {
	t.Helper()
	record(t, n, notices...)
	runDue(t, n)
}

// runDue runs every job due on n's clock.
func runDue(t *testing.T, n *Notifier) {
	t.Helper()
	runnerFor(n).RunDue(t.Context())
}

// pushJobs claims every job due on n's clock, as a worker that then dies.
func pushJobs(t *testing.T, n *Notifier) []db.Job {
	t.Helper()
	jobs, err := n.store.ClaimJobs(t.Context(), n.now(), []string{jobEntry, jobHeld, jobSend}, nil, 100, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return jobs
}

func runnerFor(n *Notifier) *jobs.Runner {
	r := jobs.NewRunner(n.store, n.log, n.Handlers()...)
	r.Now = n.now
	return r
}

// pushServer is a fake push service recording requests.
type pushServer struct {
	*httptest.Server
	mu     gosync.Mutex
	status int
	paths  map[string]pushAnswer // answers other than status
	reqs   []pushReq
}

type pushAnswer struct {
	status int
	header http.Header
}

type pushReq struct {
	path   string
	header http.Header
	body   []byte
}

func newPushServer(t *testing.T) *pushServer {
	p := &pushServer{status: http.StatusCreated, paths: map[string]pushAnswer{}}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		p.mu.Lock()
		defer p.mu.Unlock()
		p.reqs = append(p.reqs, pushReq{path: r.URL.Path, header: r.Header.Clone(), body: body})
		a, ok := p.paths[r.URL.Path]
		if !ok {
			a.status = p.status
		}
		maps.Copy(w.Header(), a.header)
		w.WriteHeader(a.status)
		_, _ = w.Write([]byte("nope"))
	}))
	t.Cleanup(p.Close)
	return p
}

func (p *pushServer) setStatus(s int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.status = s
}

func (p *pushServer) answer(path string, status int, header http.Header) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.paths[path] = pushAnswer{status, header}
}

func (p *pushServer) requests() []pushReq {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]pushReq(nil), p.reqs...)
}

// subscribe stores a subscription with real browser-style keys.
func subscribe(t *testing.T, store *db.Store, endpoint string) {
	t.Helper()
	subscribeSession(t, store, 0, endpoint)
}

func subscribeSession(t *testing.T, store *db.Store, sessionID int64, endpoint string) {
	t.Helper()
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	if _, err := rand.Read(auth); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertPushSubscription(t.Context(), sessionID, endpoint,
		base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()),
		base64.RawURLEncoding.EncodeToString(auth), "test-agent"); err != nil {
		t.Fatal(err)
	}
}

// A needs_input derives from the run's live session: on a shared server
// only the attempt's initiator gets it (#900). A run with no initiator
// records and pushes nothing, whoever subscribed.
func TestSharedLiveEventWithoutInitiatorReachesNobody(t *testing.T) {
	n, database := newNotifier(t)
	n.SharedAccess = true
	ctx := t.Context()
	var owner, member, desktop int64
	var first, second, muted int64
	now := time.Now().UTC().Truncate(time.Microsecond)
	if err := database.WriteAccess(ctx, func(a store.Access) error {
		on := true
		if _, err := db.ConfigureAccessTx(ctx, a, &on); err != nil {
			return err
		}
		if err := a.ClaimOwner(ctx, store.AccountInput{DisplayName: "Owner", Email: "owner@example.test"}); err != nil {
			return err
		}
		if err := a.MarkClaimed(ctx, now); err != nil {
			return err
		}
		owner = db.DefaultUser
		var err error
		member, err = a.InsertMember(ctx, store.AccountInput{DisplayName: "Member", Email: "member@example.test"})
		if err != nil {
			return err
		}
		for i, binding := range []struct {
			user int64
			id   *int64
		}{{owner, &first}, {owner, &second}, {member, &muted}, {member, &desktop}} {
			audience := store.SessionBrowser
			if binding.id == &desktop {
				audience = store.SessionCLI
			}
			*binding.id, err = a.InsertSession(ctx, store.TokenDigest{byte(i + 1)}, store.AuthSession{
				UserID: binding.user, Audience: audience, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
			})
			if err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	memberCtx := db.WithUser(ctx, member)
	if _, err := database.SetNotifyEvents(memberCtx, nil); err != nil {
		t.Fatal(err)
	}
	srv := newPushServer(t)
	n.HTTPClient = srv.Client()
	subscribeSession(t, database, first, srv.URL+"/owner-one")
	subscribeSession(t, database, second, srv.URL+"/owner-two")
	subscribeSession(t, database, muted, srv.URL+"/member")
	if err := database.UpsertPushSubscription(ctx, desktop, srv.URL+"/desktop", "unused", "unused", "test"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("native session registered browser push: %v", err)
	}
	task := seedTask(t, database, db.StateNeedsInput)
	handle(t, n, workevent.Notice{Task: &workevent.TaskChange{TaskID: task.ID, To: db.StateNeedsInput}})
	if requests := srv.requests(); len(requests) != 0 {
		t.Fatalf("shared push requests: %v", requests)
	}
	for _, user := range []int64{owner, member} {
		if inbox, err := database.ListNotifications(db.WithUser(ctx, user), 10, nil); err != nil || len(inbox) != 0 {
			t.Fatalf("account %d inbox: %v, %v", user, inbox, err)
		}
	}
}

func seedTask(t *testing.T, store *db.Store, state db.TaskState) db.Task {
	t.Helper()
	ctx := context.Background()
	p, err := store.InsertProject(ctx, db.Project{Title: "stage", Bindings: []db.ProjectBinding{{ConnectionID: 1, ExternalProjectID: "proj-1", Workspace: "/w/1"}}})
	if err != nil {
		t.Fatal(err)
	}
	// A grouped workspace belongs to its bound project, as a membership edit
	// leaves it; an uncatalogued one has no group to move.
	edit := db.GroupEditInput{ConnectionID: 1, WorkspaceID: db.WorkspaceID(1, "proj-1", "/w/1"), TargetProjectID: &p.ID}
	preview, err := store.EditProjectGroup(ctx, edit)
	switch {
	case errors.Is(err, db.ErrNotFound):
	case err != nil:
		t.Fatal(err)
	case preview.Blocked == nil:
		edit.PreviewToken = preview.PreviewToken
		if _, err := store.EditProjectGroup(ctx, edit); err != nil {
			t.Fatal(err)
		}
	}
	task, err := store.CreateTask(ctx, db.NewTask{ConnectionID: dbtest.T3Connection, ProjectID: p.ID, Title: "Say OK", Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if state != db.StateBacklog {
		if _, err := store.TransitionTask(ctx, db.Transition{TaskID: task.ID, To: state}); err != nil {
			t.Fatal(err)
		}
	}
	return task
}

func TestEventSelection(t *testing.T) {
	n, store := newNotifier(t)
	task := seedTask(t, store, db.StateRunning)
	change := func(to db.TaskState) workevent.Notice {
		return workevent.Notice{Task: &workevent.TaskChange{TaskID: task.ID, To: to}}
	}
	session := func(to db.TaskState) workevent.Notice {
		return workevent.Notice{Session: &workevent.SessionChange{Session: &db.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: "external"}, To: to}}
	}
	for _, to := range []db.TaskState{db.StateInterrupted, db.StateCancelled, db.StateRunning, db.StateLaunching, db.StateBacklog} {
		record(t, n, change(to), session(to))
	}
	// A task's finished run does not notify (acceptance does); an untracked
	// session's does ("Session finished").
	record(t, n, change(db.StateDone))
	if rows := recorded(t, store, 0); len(rows) != 0 || len(pushJobs(t, n)) != 0 {
		t.Fatalf("non-notifying states recorded %+v", rows)
	}
	for _, to := range []db.TaskState{db.StateNeedsInput, db.StateDone, db.StateFailed} {
		record(t, n, change(to), session(to))
	}
	if rows, queued := recorded(t, store, 0), pushJobs(t, n); len(rows) != 5 || len(queued) != 5 {
		t.Fatalf("recorded %d, queued %d, want 5", len(rows), len(queued))
	}
}

func TestPayload(t *testing.T) {
	n, store := newNotifier(t)
	ctx := context.Background()
	task := seedTask(t, store, db.StateNeedsInput)
	now := time.Now().UTC()
	waiting := t3.ThreadDetail{Thread: t3.Thread{ThreadID: "ext-1", ProjectID: "proj-1", Title: "Fix bug & test", Status: t3.StatusWaiting, CreatedAt: now, UpdatedAt: now}, PendingRequestCount: 1}
	if err := store.PutObservation(ctx, waiting.Observation()); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		e    workevent.Notice
		want Payload
	}{
		{"task needs input", workevent.Notice{Task: &workevent.TaskChange{TaskID: task.ID, To: db.StateNeedsInput}},
			Payload{Title: "Say OK", Body: "Needs input · stage", URL: fmt.Sprintf("/tasks/%d/session", task.ID), Tag: fmt.Sprintf("task-%d", task.ID), Badge: 2, Tier: TierLoud}},
		{"task failed", workevent.Notice{Task: &workevent.TaskChange{TaskID: task.ID, To: db.StateFailed}},
			Payload{Title: "Say OK", Body: "Failed · stage", URL: fmt.Sprintf("/tasks/%d", task.ID), Tag: fmt.Sprintf("task-%d", task.ID), Badge: 2, Tier: TierNormal}},
		{"session with Stage project", workevent.Notice{Session: &workevent.SessionChange{Session: &db.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: "ext-1"}, ProjectID: "proj-1", Title: "Fix bug & test", To: db.StateNeedsInput}},
			Payload{Title: "Fix bug & test", Body: "Needs input · stage", URL: "/?inbox", Tag: "session-1:ext-1", Badge: 2, Tier: TierLoud}},
		{"session without Stage project", workevent.Notice{Session: &workevent.SessionChange{Session: &db.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: "ext-2"}, ProjectID: "proj-unknown", Title: "Other", To: db.StateFailed}},
			Payload{Title: "Other", Body: "Failed · proj-unknown", URL: "/?inbox", Tag: "session-1:ext-2", Badge: 2, Tier: TierNormal}},
	}
	for _, tc := range tests {
		recs, err := notificationRecords(ctx, n.store, tc.e)
		if err != nil || len(recs) != 1 {
			t.Fatalf("%s: %v, %v", tc.name, recs, err)
		}
		badge, err := n.store.NeedsInputCount(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got := PayloadFor(notificationFrom(recs[0]), badge, "")
		if got != tc.want {
			t.Fatalf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// PayloadFor builds the push from a stored row; the stream shares it.
func TestPayloadFor(t *testing.T) {
	task, sessionID, project := int64(7), "provider:session/with%id", "stage"
	tree, schedule := int64(3), int64(4)
	created := time.Now()
	tests := []struct {
		name string
		n    db.Notification
		want Payload
	}{
		{"task needs input with session", db.Notification{ID: 1, Event: db.EventNeedsInput, TaskID: &task, ExternalSessionID: &sessionID,
			Title: "Say OK", ProjectTitle: &project, URL: "/tasks/7", CreatedAt: created},
			Payload{Title: "Say OK", Body: "Needs input · stage", URL: "/tasks/7/session", Tag: "task-7", Badge: 3, Timestamp: created.UnixMilli(), Tier: TierLoud}},
		{"deleted task waiting for input keeps its URL group", db.Notification{ID: 10, Event: db.EventNeedsInput, Title: "Gone", URL: "/tasks/9/session"},
			Payload{Title: "Gone", Body: "Needs input", URL: "/tasks/9/session", Tag: "task-9", Badge: 3, Tier: TierLoud}},
		{"older task run finished, no session", db.Notification{ID: 2, Event: db.EventDone, TaskID: &task, Title: "Say OK", ProjectTitle: &project, URL: "/tasks/7"},
			Payload{Title: "Say OK", Body: "Run finished · stage", URL: "/tasks/7", Tag: "task-7", Badge: 3, Tier: TierQuiet}},
		{"task completed", db.Notification{ID: 6, Event: db.EventCompleted, TaskID: &task, ExternalSessionID: &sessionID, Title: "Say OK", ProjectTitle: &project, URL: "/tasks/7"},
			Payload{Title: "Say OK", Body: "Task completed · stage", URL: "/tasks/7", Tag: "task-7", Badge: 3, Tier: TierQuiet}},
		{"tree completed", db.Notification{ID: 7, Event: db.EventTreeCompleted, TreeID: &tree, Title: "Ship auth", URL: "/trees/3"},
			Payload{Title: "Ship auth", Body: "Tree completed", URL: "/trees/3", Tag: "tree-3", Badge: 3, Tier: TierQuiet}},
		{"deleted tree keeps its URL group", db.Notification{ID: 8, Event: db.EventTreeCompleted, Title: "Ship auth", URL: "/trees/3"},
			Payload{Title: "Ship auth", Body: "Tree completed", URL: "/trees/3", Tag: "tree-3", Badge: 3, Tier: TierQuiet}},
		{"schedule started", db.Notification{ID: 9, Event: db.EventScheduleStarted, ScheduleID: &schedule, Title: "Nightly", ProjectTitle: &project, URL: "/schedules/4"},
			Payload{Title: "Nightly", Body: "Schedule started · stage", URL: "/schedules/4", Tag: "schedule-4", Badge: 3, Tier: TierQuiet}},
		{"schedule skipped", db.Notification{ID: 10, Event: db.EventScheduleSkipped, ScheduleID: &schedule, Title: "Nightly", ProjectTitle: &project, URL: "/schedules/4"},
			Payload{Title: "Nightly", Body: "Schedule skipped · stage", URL: "/schedules/4", Tag: "schedule-4", Badge: 3, Tier: TierNormal}},
		{"deleted task keeps its URL group", db.Notification{ID: 3, Event: db.EventFailed, ExternalSessionID: &sessionID, Title: "Gone", URL: "/tasks/9"},
			Payload{Title: "Gone", Body: "Failed", URL: "/tasks/9", Tag: "task-9", Badge: 3, Tier: TierNormal}},
		{"external session", db.Notification{ID: 4, Event: db.EventDone, ConnectionID: 1, ExternalSessionID: &sessionID, Title: "Ext", ProjectTitle: &project,
			URL: "/sessions/provider:session%2Fwith%25id"},
			Payload{Title: "Ext", Body: "Session finished · stage", URL: "/?inbox", Tag: "session-1:" + sessionID, Badge: 3, Tier: TierQuiet}},
		{"identity-less", db.Notification{ID: 5, Event: db.EventNeedsInput, Title: "Old", URL: "/"},
			Payload{Title: "Old", Body: "Needs input", URL: "/?inbox", Tag: "", Badge: 3, Tier: TierLoud}},
		{"untitled row takes the label", db.Notification{ID: 11, Event: db.EventDone, ConnectionID: 1, ExternalSessionID: &sessionID, Title: "", ProjectTitle: &project, URL: "/"},
			Payload{Title: "Session finished", Body: "stage", URL: "/?inbox", Tag: "session-1:" + sessionID, Badge: 3, Tier: TierQuiet}},
	}
	for _, tc := range tests {
		if got := PayloadFor(tc.n, 3, ""); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
	// A machine closes the body.
	n := db.Notification{ID: 1, Event: db.EventNeedsInput, TaskID: &task, ExternalSessionID: &sessionID, Title: "Say OK", ProjectTitle: &project, URL: "/tasks/7"}
	if got := PayloadFor(n, 0, "studio").Body; got != "Needs input · stage · on studio" {
		t.Errorf("body with machine = %q", got)
	}
	n.ProjectTitle = nil
	if got := PayloadFor(n, 0, "studio").Body; got != "Needs input · on studio" {
		t.Errorf("body with machine, no project = %q", got)
	}
}

// MachineNames names a connection's machine only once Stage has more than
// one machine; the main machine, no connection, an unknown one, or a removed
// machine read "".
func TestMachineNames(t *testing.T) {
	_, store := newNotifier(t)
	ctx := t.Context()
	if got := MachineNames(ctx, store)(dbtest.T3Connection); got != "" {
		t.Fatalf("one machine: got %q, want none", got)
	}
	p, err := store.CreatePairing(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	grant, err := store.RedeemPairing(ctx, p.Code, "devbox", "1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	sw, err := store.SwitchInstance(ctx, grant.MachineID, t3.Descriptor, "remote", t3.Descriptor.Name, 0)
	if err != nil {
		t.Fatal(err)
	}
	// The main machine is never named: only other machines need telling apart.
	names := MachineNames(ctx, store)
	for _, tc := range []struct {
		connection int64
		want       string
	}{{dbtest.T3Connection, ""}, {sw.New, "devbox"}, {0, ""}, {9999, ""}} {
		if got := names(tc.connection); got != tc.want {
			t.Errorf("connection %d: got %q, want %q", tc.connection, got, tc.want)
		}
	}
	if err := store.RemoveMachine(ctx, grant.MachineID); err != nil {
		t.Fatal(err)
	}
	if got := MachineNames(ctx, store)(dbtest.T3Connection); got != "" {
		t.Errorf("back to one machine: got %q, want none", got)
	}
}

// Record signals the inbox hub after commit, only when it saved an entry.
func TestRecordSignalsInbox(t *testing.T) {
	n, store := newNotifier(t)
	ctx := context.Background()
	n.Inbox = NewHub(t.Context())
	wake, unsub := n.Inbox.Subscribe()
	defer unsub()
	task := seedTask(t, store, db.StateNeedsInput)
	signalled := func() bool {
		select {
		case <-wake:
			return true
		default:
			return false
		}
	}
	if _, err := store.SetNotifyEvents(ctx, []db.NotificationEvent{db.EventNeedsInput}); err != nil {
		t.Fatal(err)
	}
	handle(t, n, workevent.Notice{Task: &workevent.TaskChange{TaskID: task.ID, To: db.StateFailed}})
	if got, err := store.ListNotifications(ctx, 10, nil); err != nil || len(got) != 0 || signalled() {
		t.Fatalf("filtered event: rows %d err %v, want no row and no signal", len(got), err)
	}
	handle(t, n, workevent.Notice{Task: &workevent.TaskChange{TaskID: task.ID, To: db.StateNeedsInput}})
	if got, err := store.ListNotifications(ctx, 10, nil); err != nil || len(got) != 1 || !signalled() {
		t.Fatalf("recorded event: rows %d err %v, want one row and a signal", len(got), err)
	}
}

func TestSendPath(t *testing.T) {
	n, store := newNotifier(t)
	ctx := context.Background()
	srv := newPushServer(t)
	n.HTTPClient = srv.Client()
	endpoint := srv.URL + "/push/abc"
	subscribe(t, store, endpoint)
	task := seedTask(t, store, db.StateNeedsInput)

	handle(t, n, workevent.Notice{Task: &workevent.TaskChange{TaskID: task.ID, To: db.StateNeedsInput}})
	reqs := srv.requests()
	if len(reqs) != 1 {
		t.Fatalf("push requests %d, want 1", len(reqs))
	}
	h := reqs[0].header
	keys, err := store.VAPIDKeys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	auth := h.Get("Authorization")
	if !strings.HasPrefix(auth, "vapid t=") || !strings.HasSuffix(auth, ", k="+keys.PublicKey) {
		t.Fatalf("Authorization %q", auth)
	}
	if got := jwtSub(t, auth); got != subject {
		t.Fatalf("VAPID sub %q, want %q", got, subject)
	}
	if h.Get("TTL") != "86400" || h.Get("Urgency") != "high" || h.Get("Content-Encoding") != "aes128gcm" {
		t.Fatalf("headers %v", h)
	}
	if got, want := h.Get("Topic"), topicFor(fmt.Sprintf("task-%d", task.ID)); got != want {
		t.Fatalf("Topic %q, want %q", got, want)
	}
	if len(reqs[0].body) == 0 {
		t.Fatal("empty push body")
	}
	sub, err := store.GetPushSubscription(ctx, 0, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	if sub.LastSuccessAt == nil || sub.LastError != nil {
		t.Fatalf("after 201: %+v", sub)
	}

	// Session finished → normal urgency; 500 records last_error and keeps the subscription.
	finished := func(id string) workevent.Notice {
		return workevent.Notice{Session: &workevent.SessionChange{Session: &db.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: id}, To: db.StateDone}}
	}
	srv.setStatus(http.StatusInternalServerError)
	handle(t, n, finished("ext-1"))
	reqs = srv.requests()
	if len(reqs) != 2 || reqs[1].header.Get("Urgency") != "normal" {
		t.Fatalf("second push %d %v", len(reqs), reqs[len(reqs)-1].header)
	}
	sub, err = store.GetPushSubscription(ctx, 0, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	if sub.LastError == nil || !strings.Contains(*sub.LastError, "500") {
		t.Fatalf("after 500: %+v", sub)
	}

	// 410 Gone deletes the subscription.
	srv.setStatus(http.StatusGone)
	handle(t, n, finished("ext-2"))
	if _, err := store.GetPushSubscription(ctx, 0, endpoint); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("after 410: %v", err)
	}
}

func TestInboxRecordedWithoutSubscriptions(t *testing.T) {
	n, store := newNotifier(t)
	ctx := context.Background()
	task := seedTask(t, store, db.StateNeedsInput)
	observed := t3.Thread{ThreadID: "ext-1", ProjectID: "proj-1", Title: "External", Status: t3.StatusCompleted, CreatedAt: time.Now().UTC()}
	if err := store.PutObservation(ctx, observed.Observation()); err != nil {
		t.Fatal(err)
	}

	handle(t, n, workevent.Notice{Task: &workevent.TaskChange{TaskID: task.ID, To: db.StateNeedsInput}})
	handle(t, n, workevent.Notice{Session: &workevent.SessionChange{Session: &db.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: "ext-1"}, ProjectID: "proj-1", Title: "External", To: db.StateDone}})

	got, err := store.ListNotifications(ctx, 10, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("notifications %d, want 2", len(got))
	}
	session, tk := got[0], got[1] // newest first
	if tk.Event != db.EventNeedsInput || tk.TaskID == nil || *tk.TaskID != task.ID || tk.Title != "Say OK" ||
		tk.ProjectTitle == nil || *tk.ProjectTitle != "stage" || tk.URL != fmt.Sprintf("/tasks/%d/session", task.ID) ||
		tk.CurrentState == nil || *tk.CurrentState != db.StateNeedsInput || tk.ReadAt != nil {
		t.Fatalf("task notification %+v", tk)
	}
	// A session no task owns: its observed title, and the title of the one
	// Stage project its harness project is bound to.
	if session.Event != db.EventDone || session.TaskID != nil || session.ExternalSessionID == nil || *session.ExternalSessionID != "ext-1" ||
		session.Title != "External" || session.ProjectTitle == nil || *session.ProjectTitle != "stage" ||
		session.URL != "/?inbox" || session.CurrentState == nil || *session.CurrentState != db.StateDone {
		t.Fatalf("session notification %+v", session)
	}
}

func TestNotifyEventsFilter(t *testing.T) {
	n, store := newNotifier(t)
	ctx := context.Background()
	srv := newPushServer(t)
	n.HTTPClient = srv.Client()
	subscribe(t, store, srv.URL+"/push/1")
	task := seedTask(t, store, db.StateNeedsInput)
	observed := t3.Thread{ThreadID: "ext-1", ProjectID: "proj-1", Title: "External", Status: t3.StatusCompleted, CreatedAt: time.Now().UTC()}
	if err := store.PutObservation(ctx, observed.Observation()); err != nil {
		t.Fatal(err)
	}
	count := func() int {
		t.Helper()
		got, err := store.ListNotifications(ctx, 50, nil)
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}

	session := workevent.Notice{Session: &workevent.SessionChange{Session: &db.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: "ext-1"}, ProjectID: "proj-1", Title: "External", To: db.StateDone}}
	// Session finished off: the session's done leaves no inbox row and no push.
	if _, err := store.SetNotifyEvents(ctx, []db.NotificationEvent{db.EventNeedsInput, db.EventFailed}); err != nil {
		t.Fatal(err)
	}
	handle(t, n, session)
	if c, r := count(), len(srv.requests()); c != 0 || r != 0 {
		t.Fatalf("done disabled: %d notifications, %d pushes", c, r)
	}
	handle(t, n, workevent.Notice{Task: &workevent.TaskChange{TaskID: task.ID, To: db.StateNeedsInput}})
	if c, r := count(), len(srv.requests()); c != 1 || r != 1 {
		t.Fatalf("needs input enabled: %d notifications, %d pushes", c, r)
	}

	// Session finished on records the session's done.
	if _, err := store.SetNotifyEvents(ctx, []db.NotificationEvent{db.EventDone}); err != nil {
		t.Fatal(err)
	}
	handle(t, n, session)
	if c, r := count(), len(srv.requests()); c != 2 || r != 2 {
		t.Fatalf("done enabled: %d notifications, %d pushes", c, r)
	}
	if got, err := store.ListNotifications(ctx, 1, nil); err != nil || len(got) != 1 || got[0].Event != db.EventDone {
		t.Fatalf("done notification %+v %v", got, err)
	}
	if p, _, err := n.payload(ctx, session); err != nil || p.Body != "Session finished · stage" || p.Tier != TierQuiet {
		t.Fatalf("done payload %+v %v", p, err)
	}

	// All off: nothing recorded or pushed.
	if _, err := store.SetNotifyEvents(ctx, nil); err != nil {
		t.Fatal(err)
	}
	for _, to := range []db.TaskState{db.StateNeedsInput, db.StateFailed} {
		handle(t, n, workevent.Notice{Task: &workevent.TaskChange{TaskID: task.ID, To: to}})
	}
	handle(t, n, workevent.Notice{Ready: task.ID})
	handle(t, n, session)
	if c, r := count(), len(srv.requests()); c != 2 || r != 2 {
		t.Fatalf("all disabled: %d notifications, %d pushes", c, r)
	}
}

// The ready event: filtered by the ready preference, recorded on the task with a "Ready" push.
func TestReadyNotification(t *testing.T) {
	n, store := newNotifier(t)
	ctx := context.Background()
	srv := newPushServer(t)
	n.HTTPClient = srv.Client()
	subscribe(t, store, srv.URL+"/push/1")
	task := seedTask(t, store, db.StateBacklog)

	if _, err := store.SetNotifyEvents(ctx, []db.NotificationEvent{db.EventDone}); err != nil {
		t.Fatal(err)
	}
	handle(t, n, workevent.Notice{Ready: task.ID})
	if got, err := store.ListNotifications(ctx, 10, nil); err != nil || len(got) != 0 || len(srv.requests()) != 0 {
		t.Fatalf("ready disabled: %+v %v", got, err)
	}
	if _, err := store.SetNotifyEvents(ctx, []db.NotificationEvent{db.EventReady}); err != nil {
		t.Fatal(err)
	}
	handle(t, n, workevent.Notice{Ready: task.ID})
	got, err := store.ListNotifications(ctx, 10, nil)
	if err != nil || len(got) != 1 || len(srv.requests()) != 1 {
		t.Fatalf("ready enabled: %+v %v", got, err)
	}
	if r := got[0]; r.Event != db.EventReady || r.TaskID == nil || *r.TaskID != task.ID || r.URL != fmt.Sprintf("/tasks/%d", task.ID) {
		t.Fatalf("ready notification %+v", r)
	}
	p, _, err := n.payload(ctx, workevent.Notice{Ready: task.ID})
	if err != nil || p.Title != "Say OK" || p.URL != fmt.Sprintf("/tasks/%d", task.ID) || p.Tag != fmt.Sprintf("task-%d", task.ID) || p.Body != "Ready to start · stage" {
		t.Fatalf("ready payload %+v %v", p, err)
	}
}

func TestNotificationNavigationWithExternalSessionID(t *testing.T) {
	n, store := newNotifier(t)
	ctx := context.Background()
	task := seedTask(t, store, db.StateRunning)
	id := "provider:session/with%id"
	if _, err := store.TransitionTask(ctx, db.Transition{TaskID: task.ID, To: db.StateNeedsInput, Session: &db.SessionRef{ConnectionID: store.ActiveID(db.LocalMachine, "t3"), ExternalSessionID: id}}); err != nil {
		t.Fatal(err)
	}
	want := "/?inbox"
	for _, e := range []workevent.Notice{
		{Task: &workevent.TaskChange{TaskID: task.ID, To: db.StateNeedsInput}},
		{Session: &workevent.SessionChange{Session: &db.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: id}, Title: "External", ProjectID: "p", To: db.StateDone}},
	} {
		payload, record, err := n.payload(ctx, e)
		wantPayload, wantRecord := want, want
		if e.Task != nil {
			wantPayload, wantRecord = fmt.Sprintf("/tasks/%d/session", task.ID), fmt.Sprintf("/tasks/%d/session", task.ID)
		}
		if err != nil || payload.URL != wantPayload || record.URL != wantRecord {
			t.Fatalf("payload=%+v record=%+v err=%v", payload, record, err)
		}
	}
}

func TestTaskNotificationGroupSurvivesSessionChange(t *testing.T) {
	n, store := newNotifier(t)
	ctx := context.Background()
	if _, err := store.RefreshWorkspaces(ctx, dbtest.T3Connection, []t3.Project{{ID: "proj-1", WorkspaceRoot: "/w/1"}}); err != nil {
		t.Fatal(err)
	}
	task := seedTask(t, store, db.StateBacklog)
	for _, sessionID := range []string{"first-session", "second-session"} {
		if _, err := store.TransitionTask(ctx, db.Transition{TaskID: task.ID, To: db.StateLaunching, BeginAttempt: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := store.TransitionTask(ctx, db.Transition{TaskID: task.ID, To: db.StateDone, Session: &db.SessionRef{ConnectionID: store.ActiveID(db.LocalMachine, "t3"), ExternalSessionID: sessionID}}); err != nil {
			t.Fatal(err)
		}
		e := workevent.Notice{Task: &workevent.TaskChange{TaskID: task.ID, To: db.StateFailed}}
		payload, _, err := n.payload(ctx, e)
		if err != nil || payload.URL != fmt.Sprintf("/tasks/%d", task.ID) {
			t.Fatalf("session navigation: %+v %v", payload, err)
		}
		handle(t, n, e)
	}
	// A started task cannot be deleted (archive only), so its group keeps the task.
	var conflict *db.ConflictError
	if err := store.DeleteTask(ctx, task.ID); !errors.As(err, &conflict) {
		t.Fatalf("delete started task: %v", err)
	}
	latest, _, err := store.NotificationReadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	groups, err := store.ListNotificationGroups(ctx, 10, nil, latest, false)
	if err != nil || len(groups) != 1 || groups[0].Key != fmt.Sprintf("task:%d", task.ID) || groups[0].EventCount != 2 ||
		groups[0].TaskID == nil || *groups[0].TaskID != task.ID {
		t.Fatalf("task lost stable notification group: %+v %v", groups, err)
	}
}

func TestSendTest(t *testing.T) {
	n, store := newNotifier(t)
	ctx := context.Background()
	srv := newPushServer(t)
	n.HTTPClient = srv.Client()
	if err := n.SendTest(ctx, 0, srv.URL+"/unknown"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("unknown endpoint: %v", err)
	}
	endpoint := srv.URL + "/push/t"
	subscribe(t, store, endpoint)
	if err := n.SendTest(ctx, 0, endpoint); err != nil {
		t.Fatal(err)
	}
	srv.setStatus(http.StatusBadRequest)
	var perr *PushError
	if err := n.SendTest(ctx, 0, endpoint); !errors.As(err, &perr) || perr.Status != 400 || strings.Contains(perr.Msg, "nope") {
		t.Fatalf("rejected: %v", err)
	}
	if sub, err := store.GetPushSubscription(ctx, 0, endpoint); err != nil || sub.LastError == nil || strings.Contains(*sub.LastError, "nope") {
		t.Fatalf("stored error: %+v %v", sub, err)
	}
	srv.setStatus(http.StatusNotFound)
	if err := n.SendTest(ctx, 0, endpoint); !errors.As(err, &perr) || perr.Status != 404 {
		t.Fatalf("404: %v", err)
	}
	if _, err := store.GetPushSubscription(ctx, 0, endpoint); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("404 kept subscription: %v", err)
	}
}

// payload builds e's push and its single inbox record.
func (n *Notifier) payload(ctx context.Context, e workevent.Notice) (Payload, db.NewNotification, error) {
	recs, err := notificationRecords(ctx, n.store, e)
	if err != nil {
		return Payload{}, db.NewNotification{}, err
	}
	if len(recs) != 1 {
		return Payload{}, db.NewNotification{}, fmt.Errorf("%d records, want 1", len(recs))
	}
	badge, err := n.store.NeedsInputCount(ctx)
	if err != nil {
		return Payload{}, db.NewNotification{}, err
	}
	return PayloadFor(notificationFrom(recs[0]), badge, ""), recs[0], nil
}

// notificationFrom is the row rec will be stored as (no id or timestamps).
func notificationFrom(rec db.NewNotification) db.Notification {
	n := db.Notification{Event: rec.Event, TaskID: rec.TaskID, TreeID: rec.TreeID, ScheduleID: rec.ScheduleID,
		Title: rec.Title, ProjectTitle: rec.ProjectTitle, URL: rec.URL}
	if rec.Session != nil {
		n.ConnectionID = rec.Session.ConnectionID
		n.ExternalSessionID = &rec.Session.ExternalSessionID
	}
	return n
}

// jwtSub decodes the sub claim of the VAPID JWT in an Authorization header.
func jwtSub(t *testing.T, auth string) string {
	t.Helper()
	tok, _, _ := strings.Cut(strings.TrimPrefix(auth, "vapid t="), ",")
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("jwt %q", tok)
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims struct {
		Sub string `json:"sub"`
	}
	if err := json.Unmarshal(raw, &claims); err != nil {
		t.Fatal(err)
	}
	return claims.Sub
}

// Topic: at most 32 URL-safe base64 chars (RFC 8030 §5.4), stable per tag,
// distinct across tags, also for session tags longer than 32 chars.
func TestTopicFor(t *testing.T) {
	long := "session-0b6f4c1e-3d2a-4f8e-9c7b-5a1d2e3f4a5b"
	seen := map[string]string{}
	for _, tag := range []string{"task-7", "task-8", "test", long} {
		got := topicFor(tag)
		if len(got) != 32 || strings.Trim(got, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_") != "" {
			t.Fatalf("topicFor(%q) = %q, want 32 URL-safe base64 chars", tag, got)
		}
		if topicFor(tag) != got {
			t.Fatalf("topicFor(%q) not stable", tag)
		}
		if prev, ok := seen[got]; ok {
			t.Fatalf("topicFor(%q) == topicFor(%q)", tag, prev)
		}
		seen[got] = tag
	}
}

func TestVAPIDSubject(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	for in, want := range map[string]string{
		"https://stage.example": "https://stage.example",
		"http://stage.lan:7380": FallbackSubject,
		"":                      FallbackSubject,
	} {
		if got := New(nil, in, log).subject; got != want {
			t.Errorf("STAGE_PUBLIC_URL %q: subject %q, want %q", in, got, want)
		}
	}
}

func acceptTask(t *testing.T, store *db.Store, id int64) int64 {
	t.Helper()
	ctx := context.Background()
	p, err := store.CompletionPreview(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	r, err := store.ChangeAcceptance(ctx, id, db.AcceptanceRequest{RequestID: fmt.Sprintf("accept-%d-%d", id, p.Revision), Revision: p.Revision, EvidenceVersion: p.EvidenceVersion}, false)
	if err != nil || r.AcceptanceID == nil {
		t.Fatalf("accept %d: %+v, %v", id, r, err)
	}
	return *r.AcceptanceID
}

// recorded lists the inbox rows newer than after, oldest first.
func recorded(t *testing.T, store *db.Store, after int64) []db.Notification {
	t.Helper()
	rows, err := store.ListNotifications(context.Background(), 50, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []db.Notification
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].ID > after {
			out = append(out, rows[i])
		}
	}
	return out
}

func lastID(rows []db.Notification) int64 {
	if len(rows) == 0 {
		return 0
	}
	return rows[len(rows)-1].ID
}

// Completion (inference or an agent): completed, then tree_completed when it
// was the last one its open tree needed.
func TestCompletionNotifications(t *testing.T) {
	n, store := newNotifier(t)
	ctx := context.Background()
	srv := newPushServer(t)
	n.HTTPClient = srv.Client()
	subscribe(t, store, srv.URL+"/push/1")
	first := seedTask(t, store, db.StateDone)
	second, err := store.CreateTask(ctx, db.NewTask{ConnectionID: dbtest.T3Connection, ProjectID: first.ProjectID, Title: "Ship it", Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	tree, err := store.CreateTree(ctx, db.NewTree{Title: "Ship auth", Tasks: []db.TreeMember{{TaskID: first.ID}, {TaskID: second.ID}}})
	if err != nil {
		t.Fatal(err)
	}

	// Not accepted: nothing.
	handle(t, n, workevent.Notice{Completed: first.ID})
	if rows := recorded(t, store, 0); len(rows) != 0 {
		t.Fatalf("unaccepted task notified: %+v", rows)
	}

	// One member accepted: completed only, on the task's group.
	acceptTask(t, store, first.ID)
	handle(t, n, workevent.Notice{Completed: first.ID})
	rows := recorded(t, store, 0)
	if len(rows) != 1 || rows[0].Event != db.EventCompleted || rows[0].TaskID == nil || *rows[0].TaskID != first.ID ||
		rows[0].URL != fmt.Sprintf("/tasks/%d", first.ID) || db.NotificationKey(rows[0]) != fmt.Sprintf("task:%d", first.ID) {
		t.Fatalf("completed row %+v", rows)
	}
	if p := PayloadFor(rows[0], 0, ""); p.Title != "Say OK" || p.Body != "Task completed · stage" {
		t.Fatalf("completed payload %+v", p)
	}
	// The last member: completed, then tree_completed on the tree's group.
	acceptTask(t, store, second.ID)
	handle(t, n, workevent.Notice{Completed: second.ID})
	got := recorded(t, store, lastID(rows))
	if len(got) != 2 || got[0].Event != db.EventCompleted || got[1].Event != db.EventTreeCompleted ||
		got[1].TreeID == nil || *got[1].TreeID != tree.ID || got[1].TaskID != nil || got[1].Title != "Ship auth" ||
		got[1].URL != fmt.Sprintf("/trees/%d", tree.ID) || db.NotificationKey(got[1]) != fmt.Sprintf("tree:%d", tree.ID) {
		t.Fatalf("last member rows %+v", got)
	}
	if p := PayloadFor(got[1], 0, ""); p.Body != "Tree completed · stage" || p.URL != fmt.Sprintf("/trees/%d", tree.ID) || p.Tag != fmt.Sprintf("tree-%d", tree.ID) {
		t.Fatalf("tree payload %+v", p)
	}
	if len(srv.requests()) != 3 {
		t.Fatalf("pushes %d, want 3", len(srv.requests()))
	}
	rows = append(rows, got...)

	// A closed tree releases nothing, and completes nothing.
	if _, err := store.FinishTree(ctx, tree.ID, db.TreeClosed, db.FinishRequest{}); err != nil {
		t.Fatal(err)
	}
	handle(t, n, workevent.Notice{Completed: second.ID})
	got = recorded(t, store, lastID(rows))
	if len(got) != 1 || got[0].Event != db.EventCompleted {
		t.Fatalf("closed tree rows %+v", got)
	}
	rows = append(rows, got...)

	// The filter applies per event.
	if _, err := store.ReopenTree(ctx, tree.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetNotifyEvents(ctx, []db.NotificationEvent{db.EventTreeCompleted}); err != nil {
		t.Fatal(err)
	}
	handle(t, n, workevent.Notice{Completed: second.ID})
	got = recorded(t, store, lastID(rows))
	if len(got) != 1 || got[0].Event != db.EventTreeCompleted {
		t.Fatalf("filtered rows %+v", got)
	}
}

func TestTreeProject(t *testing.T) {
	stage, app := db.Task{ProjectID: 1, ProjectTitle: "stage"}, db.Task{ProjectID: 2, ProjectTitle: "app"}
	if got := treeProject(nil); got != nil {
		t.Errorf("empty tree: %q", *got)
	}
	if got := treeProject([]db.Task{stage, stage}); got == nil || *got != "stage" {
		t.Errorf("one project: %v", got)
	}
	if got := treeProject([]db.Task{stage, app, stage}); got == nil || *got != "2 projects" {
		t.Errorf("two projects: %v", got)
	}
}

// Cron fires: started notifies schedule_started, skipped and missed
// schedule_skipped, on the schedule's group; manual runs never notify.
func TestScheduleRunNotifications(t *testing.T) {
	n, store := newNotifier(t)
	ctx := context.Background()
	task := seedTask(t, store, db.StateBacklog)
	sc, err := store.CreateSchedule(ctx, db.NewSchedule{ConnectionID: dbtest.T3Connection, ProjectID: task.ProjectID, Title: "Nightly", Prompt: "p", Cron: "0 3 * * *", Tz: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	fired := func(outcome string, task *int64) workevent.Notice {
		return workevent.Notice{Schedule: &workevent.ScheduleRun{ScheduleID: sc.ID, Outcome: outcome, TaskID: task}}
	}
	for _, outcome := range []string{db.RunManual, "", "unknown"} {
		handle(t, n, fired(outcome, nil))
	}
	if rows := recorded(t, store, 0); len(rows) != 0 {
		t.Fatalf("outcomes that do not notify recorded %+v", rows)
	}
	if _, err := store.SetNotifyEvents(ctx, db.NotificationEvents); err != nil {
		t.Fatal(err)
	}
	for _, outcome := range []string{db.RunStarted, db.RunSkipped, db.RunMissed} {
		handle(t, n, fired(outcome, nil))
	}
	rows := recorded(t, store, 0)
	want := []db.NotificationEvent{db.EventScheduleStarted, db.EventScheduleSkipped, db.EventScheduleSkipped}
	if len(rows) != len(want) {
		t.Fatalf("schedule rows %+v", rows)
	}
	for i, r := range rows {
		if r.Event != want[i] || r.ScheduleID == nil || *r.ScheduleID != sc.ID || r.TaskID != nil || r.Title != "Nightly" ||
			r.ProjectTitle == nil || *r.ProjectTitle != "stage" || db.NotificationKey(r) != fmt.Sprintf("schedule:%d", sc.ID) {
			t.Fatalf("schedule row %d: %+v", i, r)
		}
	}
	if p := PayloadFor(rows[0], 0, ""); p.Body != "Schedule started · stage" || p.URL != fmt.Sprintf("/schedules/%d", sc.ID) || p.Tag != fmt.Sprintf("schedule-%d", sc.ID) {
		t.Fatalf("started payload %+v", p)
	}
	if p := PayloadFor(rows[1], 0, ""); p.Title != "Nightly" || p.Body != "Schedule skipped · stage" {
		t.Fatalf("skipped payload %+v", p)
	}

	// A fire of a schedule run by agent notifies ready on the task it
	// spawned, opening the task (ADR 0024).
	handle(t, n, fired(db.RunReady, &task.ID))
	ready := recorded(t, store, lastID(rows))
	if len(ready) != 1 || ready[0].Event != db.EventReady || ready[0].TaskID == nil || *ready[0].TaskID != task.ID || ready[0].ScheduleID != nil {
		t.Fatalf("ready rows %+v", ready)
	}
	if p := PayloadFor(ready[0], 0, ""); p.URL != fmt.Sprintf("/tasks/%d", task.ID) {
		t.Fatalf("ready payload %+v", p)
	}
	rows = append(rows, ready...)

	// Run started is opt-in: the default filter leaves it out.
	if _, err := store.SetNotifyEvents(ctx, db.DefaultNotifyEvents); err != nil {
		t.Fatal(err)
	}
	handle(t, n, fired(db.RunStarted, nil))
	if got := recorded(t, store, lastID(rows)); len(got) != 0 {
		t.Fatalf("schedule_started recorded while off: %+v", got)
	}
}

// An agent's message alerts with its text alone under the task's title, and is
// not recorded once the user turned the event off.
func TestAgentMessageNotification(t *testing.T) {
	n, store := newNotifier(t)
	task := seedTask(t, store, db.StateRunning)
	message := func(id string) workevent.Notice {
		return workevent.Notice{Message: &workevent.AgentMessage{TaskID: task.ID, Text: "Tests pass.", RequestID: id}}
	}
	record(t, n, message("n-1"))
	rows := recorded(t, store, 0)
	if len(rows) != 1 {
		t.Fatalf("rows %+v", rows)
	}
	p := PayloadFor(rows[0], 0, "devbox")
	if p.Title != "Say OK" || p.Body != "Tests pass." || p.URL != fmt.Sprintf("/tasks/%d", task.ID) || p.Tier != TierNormal {
		t.Fatalf("payload %+v", p)
	}
	if count, err := store.NeedsInputCount(t.Context()); err != nil || count != 0 {
		t.Fatalf("needs input %d, %v", count, err)
	}
	if _, err := store.SetNotifyEvents(t.Context(), []db.NotificationEvent{db.EventNeedsInput}); err != nil {
		t.Fatal(err)
	}
	record(t, n, message("n-2"))
	if got := recorded(t, store, rows[0].ID); len(got) != 0 {
		t.Fatalf("recorded while off: %+v", got)
	}
}

// A blocked worker update opens the machine's settings, says what is wrong
// in its title, and alerts with sound.
func TestUpdateBlockedNotification(t *testing.T) {
	n, store := newNotifier(t)
	ctx := context.Background()
	if err := store.RenameMachine(ctx, db.LocalMachine, "devbox"); err != nil {
		t.Fatal(err)
	}
	blocked := workevent.Notice{Update: &workevent.UpdateBlocked{MachineID: db.LocalMachine, Summary: "mise is missing"}}
	record(t, n, blocked)
	rows := recorded(t, store, 0)
	if len(rows) != 1 || rows[0].Event != db.EventUpdateBlocked || db.NotificationKey(rows[0]) != "machine:1" {
		t.Fatalf("rows %+v", rows)
	}
	p := PayloadFor(rows[0], 1, "")
	if p.Title != "devbox can't update: mise is missing" || p.Body != "Update needs you" || p.URL != "/machines/1/settings" || p.Tag != "machine-1" || p.Tier != TierNormal {
		t.Fatalf("payload %+v", p)
	}
	groups, err := store.ListNotificationGroups(ctx, 10, nil, rows[0].ID, false)
	if err != nil || len(groups) != 1 || groups[0].Key != "machine:1" {
		t.Fatalf("groups %+v, %v", groups, err)
	}
	if _, err := store.SetNotifyEvents(ctx, []db.NotificationEvent{db.EventFailed}); err != nil {
		t.Fatal(err)
	}
	record(t, n, blocked)
	if got := recorded(t, store, rows[0].ID); len(got) != 0 {
		t.Fatalf("recorded while off: %+v", got)
	}
}
