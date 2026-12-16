package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	gosync "sync"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/machine"
	"github.com/flexdinesh/stage/server/internal/t3"
)

// liveT3 counts the T3 calls that read or change a live session, so a
// test can prove a refusal reached no adapter (#900).
type liveT3 struct {
	*flakyT3
	mu    gosync.Mutex
	calls map[string]int
}

func (c *liveT3) note(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls[name]++
}

// total is the number of counted calls so far.
func (c *liveT3) total() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, v := range c.calls {
		n += v
	}
	return n
}

func (c *liveT3) ReadThread(ctx context.Context, id string) (t3.ThreadDetail, error) {
	c.note("ReadThread")
	return c.flakyT3.ReadThread(ctx, id)
}

func (c *liveT3) ReadItems(ctx context.Context, in t3.ReadItemsInput) (t3.ItemPage, error) {
	c.note("ReadItems")
	return c.flakyT3.ReadItems(ctx, in)
}

func (c *liveT3) ListPendingQuestions(ctx context.Context, thread string) ([]string, error) {
	c.note("ListPendingQuestions")
	return c.flakyT3.ListPendingQuestions(ctx, thread)
}

func (c *liveT3) ReadPendingQuestion(ctx context.Context, thread, id string) (t3.PendingQuestion, error) {
	c.note("ReadPendingQuestion")
	return c.flakyT3.ReadPendingQuestion(ctx, thread, id)
}

func (c *liveT3) RespondPendingQuestion(ctx context.Context, thread, id string, answers map[string]t3.Answer) error {
	c.note("RespondPendingQuestion")
	return c.flakyT3.RespondPendingQuestion(ctx, thread, id, answers)
}

func (c *liveT3) SendMessage(ctx context.Context, thread, message string, mode t3.SendMode, requestID string) error {
	c.note("SendMessage")
	return c.flakyT3.SendMessage(ctx, thread, message, mode, requestID)
}

func (c *liveT3) ListQueued(ctx context.Context, thread string) ([]t3.QueuedRun, error) {
	c.note("ListQueued")
	return c.flakyT3.ListQueued(ctx, thread)
}

func (c *liveT3) CancelQueued(ctx context.Context, thread, id string) error {
	c.note("CancelQueued")
	return c.flakyT3.CancelQueued(ctx, thread, id)
}

func (c *liveT3) PromoteQueued(ctx context.Context, thread, id, target string) error {
	c.note("PromoteQueued")
	return c.flakyT3.PromoteQueued(ctx, thread, id, target)
}

func (c *liveT3) EditQueued(ctx context.Context, thread, id, text string) error {
	c.note("EditQueued")
	return c.flakyT3.EditQueued(ctx, thread, id, text)
}

func (c *liveT3) ReorderQueued(ctx context.Context, thread, id, before string) error {
	c.note("ReorderQueued")
	return c.flakyT3.ReorderQueued(ctx, thread, id, before)
}

func (c *liveT3) RenameThread(ctx context.Context, thread, title string) error {
	c.note("RenameThread")
	return c.flakyT3.RenameThread(ctx, thread, title)
}

func (c *liveT3) OrganizeThread(ctx context.Context, thread, action string) error {
	c.note("OrganizeThread")
	return c.flakyT3.OrganizeThread(ctx, thread, action)
}

func (c *liveT3) Interrupt(ctx context.Context, thread string) error {
	c.note("Interrupt")
	return c.flakyT3.Interrupt(ctx, thread)
}

// liveEnv is a startEnv whose T3 connection counts live session calls.
type liveEnv struct {
	*startEnv
	calls    *liveT3
	bobAgent string
}

func newLiveEnv(t *testing.T) *liveEnv {
	t.Helper()
	se := newStartEnv(t)
	le := &liveEnv{startEnv: se, calls: &liveT3{flakyT3: se.t3, calls: map[string]int{}}}
	m, ok := se.engine.Connections.Machines().Get(db.LocalMachine)
	local, isLocal := m.(*machine.Local)
	if !ok || !isLocal {
		t.Fatal("no local machine")
	}
	local.Install(dbtest.T3Connection, dbtest.T3Connection, t3.NewConnectionAdapter(le.calls, dbtest.T3Connection))
	var cred struct{ Token string }
	se.do(t, call{method: "POST", path: "/api/account/agent-credential", body: fmt.Sprintf(`{"teamId":%d}`, se.def), cookie: se.bob}, 200, &cred)
	le.bobAgent = cred.Token
	return le
}

// run starts a task Alice created (extra appended to its body) as cookie
// on Alice's machine and returns it with its session's thread.
func (le *liveEnv) run(t *testing.T, creator, starter, extra string) (int64, string) {
	t.Helper()
	id := le.task(t, creator, dbtest.T3Connection, le.ws, extra)
	got := le.do(t, call{method: "POST", path: startPath(id), cookie: starter}, 200, nil)
	thread, _ := got["externalSessionId"].(string)
	if got["state"] != "running" || thread == "" {
		t.Fatalf("start = %v", got)
	}
	return id, thread
}

// liveCalls are one task's live session reads and writes, with dummy
// request and queue IDs: a refusal comes before they are looked up.
func liveCalls(id int64, thread string) (reads, writes []call) {
	p := fmt.Sprintf("/api/tasks/%d", id)
	reads = []call{
		{method: "GET", path: p + "/activity"},
		{method: "GET", path: p + "/requests"},
		{method: "GET", path: p + "/queue"},
		{method: "GET", path: p + "/sessions/1"},
		{method: "GET", path: p + "/activity?attempt=1"},
		{method: "GET", path: p + "/actions"},
		{method: "GET", path: fmt.Sprintf("/api/connections/%d/sessions/%s/context", dbtest.T3Connection, thread)},
	}
	writes = []call{
		{method: "POST", path: p + "/messages", body: `{"text":"hi","delivery":"queue"}`},
		{method: "POST", path: p + "/requests/r1", body: `{"answers":{"q":["Yes"]}}`},
		{method: "DELETE", path: p + "/queue/q1"},
		{method: "POST", path: p + "/queue/q1/steer"},
		{method: "PATCH", path: p + "/queue/q1", body: `{"text":"x"}`},
		{method: "POST", path: p + "/queue/q1/move", body: `{}`},
		{method: "POST", path: p + "/actions/archive", body: `{}`},
		{method: "POST", path: p + "/discard-run", body: `{"attempt":1}`},
	}
	return reads, writes
}

// unavailable asserts c is 404 session_unavailable and returns its body.
func (le *liveEnv) unavailable(t *testing.T, c call) string {
	t.Helper()
	body := le.do(t, c, 404, nil)
	if body["code"] != "session_unavailable" {
		t.Fatalf("%s %s: %v, want session_unavailable", c.method, c.path, body)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// withCookie is c with cookie.
func withCookie(c call, cookie string) call {
	c.cookie = cookie
	return c
}

// The initiator reads and interacts with the live session of a run on
// someone else's machine; their agent reads only.
func TestTeamsLiveInitiator(t *testing.T) {
	le := newLiveEnv(t)
	id, thread := le.run(t, le.alice, le.bob, "")
	p := fmt.Sprintf("/api/tasks/%d", id)
	rid, err := le.fake.AddUserInput(thread, []t3.Question{{ID: "q", Question: "Go?", Options: []t3.QuestionOption{{Label: "Yes"}, {Label: "No"}}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []call{{cookie: le.bob}, {bearer: le.bobAgent}} {
		c.method, c.path = "GET", p+"/requests"
		var list struct{ Requests []struct{ ID string } }
		le.do(t, c, 200, &list)
		if len(list.Requests) != 1 || list.Requests[0].ID != rid {
			t.Fatalf("requests = %+v", list)
		}
		c.path = p + "/activity"
		le.do(t, c, 200, nil)
		c.path = p + "/queue"
		le.do(t, c, 200, nil)
		c.path = p + "/sessions/1"
		le.do(t, c, 200, nil)
		c.path = fmt.Sprintf("/api/connections/%d/sessions/%s/context", dbtest.T3Connection, thread)
		got := le.do(t, c, 200, nil)
		if task, _ := got["task"].(map[string]any); task == nil || task["id"] != float64(id) {
			t.Fatalf("session context = %v", got)
		}
	}
	// The agent never interacts.
	for _, c := range []call{
		{method: "POST", path: p + "/messages", body: `{"text":"hi","delivery":"queue"}`},
		{method: "POST", path: fmt.Sprintf("%s/requests/%s", p, rid), body: `{"answers":{"q":["Yes"]}}`},
	} {
		c.bearer = le.bobAgent
		le.code(t, c, 403, "principal_forbidden")
	}
	le.do(t, call{method: "POST", path: fmt.Sprintf("%s/requests/%s", p, rid), body: `{"answers":{"q":["Yes"]}}`, cookie: le.bob}, 200, nil)
	if len(le.fake.Responses) != 1 {
		t.Fatalf("responses = %+v", le.fake.Responses)
	}
	le.do(t, call{method: "POST", path: p + "/messages", body: `{"text":"next","delivery":"queue"}`, cookie: le.bob}, 200, nil)
	var queue struct{ Messages []struct{ ID string } }
	le.do(t, call{method: "GET", path: p + "/queue", cookie: le.bob}, 200, &queue)
	if len(queue.Messages) != 1 {
		t.Fatalf("queue = %+v", queue)
	}
	le.do(t, call{method: "DELETE", path: p + "/queue/" + queue.Messages[0].ID, cookie: le.bob}, 204, nil)
	// The counting connection served all of it.
	for _, name := range []string{"ReadItems", "ListPendingQuestions", "RespondPendingQuestion", "SendMessage", "ListQueued", "CancelQueued"} {
		if le.calls.calls[name] == 0 {
			t.Fatalf("no %s call counted: %v", name, le.calls.calls)
		}
	}
}

// Everyone but the initiator gets one indistinguishable 404 on every live
// session read and write, and nothing reaches the adapter: the machine's
// owner, a connection grantee, a teammate and the team admin.
func TestTeamsLiveOthersDenied(t *testing.T) {
	le := newLiveEnv(t)
	id, thread := le.run(t, le.alice, le.bob, "")
	idle := le.task(t, le.alice, dbtest.T3Connection, le.ws, "")
	if _, err := le.fake.AddUserInput(thread, []t3.Question{{ID: "q", Question: "Go?", Options: []t3.QuestionOption{{Label: "Yes"}}}}); err != nil {
		t.Fatal(err)
	}
	reads, writes := liveCalls(id, thread)
	before := le.calls.total()
	for _, who := range []struct{ name, cookie string }{{"alice", le.alice}, {"dan", le.dan}, {"carol", le.carol}, {"admin", le.owner}} {
		// A task with no session answers the same.
		absent := le.unavailable(t, withCookie(call{method: "GET", path: fmt.Sprintf("/api/tasks/%d/requests", idle)}, who.cookie))
		for _, c := range append(append([]call{}, reads...), writes...) {
			if got := le.unavailable(t, withCookie(c, who.cookie)); got != absent {
				t.Fatalf("%s %s %s: %s, want %s", who.name, c.method, c.path, got, absent)
			}
		}
	}
	if n := le.calls.total() - before; n != 0 {
		t.Fatalf("refusals reached the adapter: %v", le.calls.calls)
	}
	if len(le.fake.Responses) != 0 || len(le.fake.Interrupted) != 0 {
		t.Fatalf("refusals changed the session: %+v %v", le.fake.Responses, le.fake.Interrupted)
	}
	// The run is untouched.
	if got := le.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", id), cookie: le.bob}, 200, nil); got["state"] != "running" {
		t.Fatalf("state = %v", got["state"])
	}
}

// The machine's owner stops a run of work she sees without reading it;
// a stop requested fences the initiator's writes, not reads. Others
// cannot stop.
func TestTeamsLiveOwnerStop(t *testing.T) {
	le := newLiveEnv(t)
	id, thread := le.run(t, le.alice, le.bob, "")
	stop := call{method: "POST", path: fmt.Sprintf("/api/tasks/%d/stop", id)}
	for _, cookie := range []string{le.carol, le.owner, le.dan} {
		le.unavailable(t, withCookie(stop, cookie))
	}
	if len(le.fake.Interrupted) != 0 {
		t.Fatalf("denied stops interrupted %v", le.fake.Interrupted)
	}
	var out struct {
		ID   int64
		Stop struct {
			State, Disposition string
			RequestedAt        *string
		}
	}
	le.do(t, withCookie(stop, le.alice), 200, &out)
	if out.ID != id || out.Stop.State != db.StopAcknowledged || out.Stop.Disposition != db.DispositionStop || out.Stop.RequestedAt == nil {
		t.Fatalf("stop = %+v", out)
	}
	if len(le.fake.Interrupted) != 1 || le.fake.Interrupted[0] != thread {
		t.Fatalf("interrupted = %v", le.fake.Interrupted)
	}
	p := fmt.Sprintf("/api/tasks/%d", id)
	le.code(t, call{method: "POST", path: p + "/messages", body: `{"text":"hi","delivery":"queue"}`, cookie: le.bob}, 409, "run_stopping")
	le.do(t, call{method: "GET", path: p + "/requests", cookie: le.bob}, 200, nil)
	// Stopping again is the same answer, not a new dispatch.
	le.do(t, withCookie(stop, le.alice), 200, nil)
	if len(le.fake.Interrupted) != 1 {
		t.Fatalf("a repeat stop dispatched again: %v", le.fake.Interrupted)
	}
}

// On private work the machine's owner cannot see, the task route answers
// 404 (she stops through the machine's run list instead).
func TestTeamsLiveOwnerStopPrivateWork(t *testing.T) {
	le := newLiveEnv(t)
	id, _ := le.run(t, le.bob, le.bob, `,"visibility":"private"`)
	le.do(t, call{method: "POST", path: fmt.Sprintf("/api/tasks/%d/stop", id), cookie: le.alice}, 404, nil)
	if len(le.fake.Interrupted) != 0 {
		t.Fatalf("hidden stop interrupted %v", le.fake.Interrupted)
	}
	le.do(t, call{method: "POST", path: fmt.Sprintf("/api/tasks/%d/stop", id), cookie: le.bob}, 200, nil)
}

// An attempt without a verified initiator (a legacy row) is closed to
// everyone, its former initiator included.
func TestTeamsLiveLegacyAttemptClosed(t *testing.T) {
	le := newLiveEnv(t)
	id, thread := le.run(t, le.alice, le.bob, "")
	if _, err := testDB.Pool.ExecContext(t.Context(), `UPDATE execution_attempts SET team_id=NULL, initiator_user_id=NULL, initiator_kind=NULL WHERE task_id=?`, id); err != nil {
		t.Fatal(err)
	}
	reads, writes := liveCalls(id, thread)
	before := le.calls.total()
	for _, cookie := range []string{le.bob, le.alice} {
		for _, c := range append(append([]call{}, reads...), writes...) {
			le.unavailable(t, withCookie(c, cookie))
		}
	}
	if n := le.calls.total() - before; n != 0 {
		t.Fatalf("refusals reached the adapter: %v", le.calls.calls)
	}
}

// A session no attempt owns has no context for anyone on Teams; a newer
// attempt's initiator gets nothing of an earlier attempt's session.
func TestTeamsLiveUnownedAndEarlierAttempt(t *testing.T) {
	le := newLiveEnv(t)
	other, err := le.fake.LaunchThread(t.Context(), t3.LaunchInput{ProjectID: le.fake.AddProject("Loose", "/loose").ID, Title: "Loose"})
	if err != nil {
		t.Fatal(err)
	}
	before := le.calls.total()
	for _, cookie := range []string{le.bob, le.alice, le.owner} {
		le.unavailable(t, call{method: "GET", path: fmt.Sprintf("/api/connections/%d/sessions/%s/context", dbtest.T3Connection, other.ThreadID), cookie: cookie})
	}
	if n := le.calls.total() - before; n != 0 {
		t.Fatalf("unowned context reached the adapter: %v", le.calls.calls)
	}

	id, first := le.run(t, le.alice, le.bob, "")
	p := fmt.Sprintf("/api/tasks/%d", id)
	le.do(t, call{method: "POST", path: p + "/discard-run", body: `{"attempt":1,"stop":true}`, cookie: le.bob}, 200, nil)
	got := le.do(t, call{method: "POST", path: startPath(id), cookie: le.dan}, 200, nil)
	if got["launchAttempt"] != float64(2) {
		t.Fatalf("restart = %v", got)
	}
	for _, path := range []string{p + "/activity?attempt=1", p + "/sessions/1",
		fmt.Sprintf("/api/connections/%d/sessions/%s/context", dbtest.T3Connection, first)} {
		le.unavailable(t, call{method: "GET", path: path, cookie: le.dan})
		le.do(t, call{method: "GET", path: path, cookie: le.bob}, 200, nil)
	}
	// Dan's own attempt is his, not Bob's.
	le.do(t, call{method: "GET", path: p + "/activity", cookie: le.dan}, 200, nil)
	le.unavailable(t, call{method: "GET", path: p + "/activity", cookie: le.bob})
	le.unavailable(t, call{method: "GET", path: p + "/sessions/9", cookie: le.dan})
}

// Only the launching attempt's initiator previews a pasted session link,
// and never one the attempt cannot be proven to own.
func TestTeamsLiveLaunchLink(t *testing.T) {
	le := newLiveEnv(t)
	id := le.task(t, le.alice, dbtest.T3Connection, le.ws, "")
	le.t3.lostLaunches.Store(2)
	le.do(t, call{method: "POST", path: startPath(id), cookie: le.bob}, 502, nil)
	if got := le.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", id), cookie: le.bob}, 200, nil); got["state"] != "launching" {
		t.Fatalf("state = %v", got["state"])
	}
	foreign, err := le.fake.LaunchThread(t.Context(), t3.LaunchInput{ProjectID: le.fake.AddProject("Foreign", "/foreign").ID, Title: "Someone's secret"})
	if err != nil {
		t.Fatal(err)
	}
	link := fmt.Sprintf(`{"link":%q}`, t3.AppThreadURL(t3.FakeEnvironmentID, foreign.ThreadID))
	preview := fmt.Sprintf("/api/tasks/%d/launch-link/preview", id)
	before := le.calls.total()
	for _, cookie := range []string{le.alice, le.carol, le.bob} {
		if body := le.unavailable(t, call{method: "POST", path: preview, body: link, cookie: cookie}); len(body) == 0 {
			t.Fatal("empty body")
		}
	}
	le.unavailable(t, call{method: "POST", path: fmt.Sprintf("/api/tasks/%d/launch-link", id), cookie: le.alice,
		body: fmt.Sprintf(`{"link":%q,"attempt":1,"revision":1,"environment":"x"}`, t3.AppThreadURL(t3.FakeEnvironmentID, foreign.ThreadID))})
	if n := le.calls.total() - before; n != 0 {
		t.Fatalf("refused previews read the session: %v", le.calls.calls)
	}
}

// A title edit renames the live session only when its editor may interact
// with it: the initiator's does, the machine owner's leaves it alone.
func TestTeamsLiveRenameInitiatorOnly(t *testing.T) {
	le := newLiveEnv(t)
	id, thread := le.run(t, le.alice, le.bob, "")
	path := fmt.Sprintf("/api/tasks/%d", id)
	le.do(t, call{method: "PATCH", path: path, body: `{"title":"Alice's title"}`, cookie: le.alice}, 200, nil)
	le.engine.Coordinator.WaitRenames()
	if len(le.fake.Renamed) != 0 {
		t.Fatalf("the owner's edit renamed the session: %+v", le.fake.Renamed)
	}
	le.do(t, call{method: "PATCH", path: path, body: `{"title":"Bob's title"}`, cookie: le.bob}, 200, nil)
	le.engine.Coordinator.WaitRenames()
	if len(le.fake.Renamed) != 1 || le.fake.Renamed[0].ThreadID != thread || le.fake.Renamed[0].Title != fmt.Sprintf("#%d · Bob's title", id) {
		t.Fatalf("renamed = %+v", le.fake.Renamed)
	}
}

// A tree target on a connection the caller cannot use skips the member as
// harness, saving nothing.
func TestTeamsLiveTreeTargetUnusable(t *testing.T) {
	le := newLiveEnv(t)
	member := le.task(t, le.alice, dbtest.T3Connection, le.ws, "")
	var tree struct{ ID int64 }
	le.do(t, call{method: "POST", path: "/api/trees", cookie: le.alice,
		body: fmt.Sprintf(`{"title":"target","tasks":[{"taskId":%d}]}`, member)}, 201, &tree)
	var out struct {
		Updated []int64
		Skipped []struct {
			TaskID        int64
			Field, Reason string
		}
	}
	le.do(t, call{method: "POST", path: fmt.Sprintf("/api/trees/%d/target", tree.ID), body: `{"harness":"opencode"}`, cookie: le.dan}, 200, &out)
	const unusable = "You cannot use this connection. Choose one you can use."
	if len(out.Updated) != 0 || len(out.Skipped) != 1 || out.Skipped[0].TaskID != member || out.Skipped[0].Field != "harness" || out.Skipped[0].Reason != unusable {
		t.Fatalf("dan target = %+v", out)
	}
	if got := le.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", member), cookie: le.alice}, 200, nil); got["connectionId"] != float64(dbtest.T3Connection) {
		t.Fatalf("an unusable target was saved: %v", got["connectionId"])
	}
	out.Skipped = nil
	le.do(t, call{method: "POST", path: fmt.Sprintf("/api/trees/%d/target", tree.ID), body: `{"harness":"opencode"}`, cookie: le.bob}, 200, &out)
	for _, s := range out.Skipped {
		if s.Reason == unusable {
			t.Fatalf("bob holds a machine grant, skipped as %+v", s)
		}
	}
}
