package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/machine"
	"github.com/flexdinesh/stage/server/internal/rollout"
	"github.com/flexdinesh/stage/server/internal/t3"
)

// Owner run control and revocation carried out (ADR 0033 "Revocation",
// #900) over REST on the start env: Alice owns the local machine, Bob holds
// a machine grant and starts runs there, Dan holds a connection grant,
// Carol and the team admin nothing.

// stopHook is the T3 adapter with a switchable Stop answer, a count of
// Stop calls and stop declared unavailable on demand.
type stopHook struct {
	*t3.Adapter
	mu     sync.Mutex
	err    error
	stops  int
	noStop bool
}

func (h *stopHook) Stop(ctx context.Context, ref execution.SessionRef) error {
	h.mu.Lock()
	h.stops++
	err := h.err
	h.mu.Unlock()
	if err != nil {
		return err
	}
	return h.Adapter.Stop(ctx, ref)
}

func (h *stopHook) Features(ctx context.Context) (execution.Capabilities, error) {
	caps, err := h.Adapter.Features(ctx)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.noStop {
		ops := make(map[execution.Op]execution.Availability, len(caps.Operations))
		for op, a := range caps.Operations {
			ops[op] = a
		}
		ops[execution.OpStop] = execution.Availability{}
		caps.Operations = ops
	}
	return caps, err
}

func (h *stopHook) answer(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.err = err
}

func (h *stopHook) calls() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.stops
}

type runsEnv struct {
	*startEnv
	hook     *stopHook
	bobGrant int64
}

func newRunsEnv(t *testing.T) *runsEnv {
	t.Helper()
	re := &runsEnv{startEnv: newStartEnv(t)}
	re.hook = &stopHook{Adapter: t3.NewAdapter(re.t3)}
	m, ok := re.engine.Connections.Machines().Get(db.LocalMachine)
	local, isLocal := m.(*machine.Local)
	if !ok || !isLocal {
		t.Fatal("no local machine")
	}
	local.Install(dbtest.T3Connection, dbtest.T3Connection, re.hook)
	var grants struct {
		Grants []struct {
			ID      int64
			Subject struct{ UserID int64 }
		}
	}
	re.do(t, call{method: "GET", path: fmt.Sprintf("/api/machines/%d/grants", db.LocalMachine), cookie: re.alice}, 200, &grants)
	for _, g := range grants.Grants {
		if g.Subject.UserID == re.bobID {
			re.bobGrant = g.ID
		}
	}
	if re.bobGrant == 0 {
		t.Fatal("Bob has no machine grant")
	}
	return re
}

// run creates a task titled title as cookie (extra appended to the body)
// and starts it, returning its ID once it runs.
func (re *runsEnv) run(t *testing.T, cookie, title, extra string) int64 {
	t.Helper()
	id := re.create(t, cookie, title, extra)
	if got := re.do(t, call{method: "POST", path: startPath(id), cookie: cookie}, 200, nil); got["state"] != "running" {
		t.Fatalf("start %q: state %v", title, got["state"])
	}
	return id
}

func (re *runsEnv) create(t *testing.T, cookie, title, extra string) int64 {
	t.Helper()
	var out struct{ ID int64 }
	re.do(t, call{method: "POST", path: "/api/tasks", cookie: cookie,
		body: fmt.Sprintf(`{"connectionId":%d,"workspaceId":%q,"title":%q,"prompt":"prompt of %s"%s}`, dbtest.T3Connection, re.ws, title, title, extra)}, 201, &out)
	return out.ID
}

type runJSON struct {
	Handle       string
	ConnectionID int64
	State        string
	StartedAt    *time.Time
	Stop         *struct {
		State, Disposition, ErrorCode string
		RequestedAt, UpdatedAt        *time.Time
	}
	Task      *struct{ ID int64 }
	Initiator *struct {
		UserID      int64
		DisplayName string
	}
}

func runsPath(machine int64) string { return fmt.Sprintf("/api/machines/%d/runs", machine) }

func stopRunPath(machine int64, handle string) string {
	return fmt.Sprintf("/api/machines/%d/runs/%s/stop", machine, handle)
}

// runs lists the local machine's runs as c's caller, with the raw body.
func (re *runsEnv) runs(t *testing.T, c call) ([]runJSON, string) {
	t.Helper()
	c.method, c.path = "GET", runsPath(db.LocalMachine)
	var out struct{ Runs []runJSON }
	body := re.do(t, c, 200, &out)
	raw, err := json.Marshal(body)
	return out.Runs, string(mustValue(t, raw, err))
}

// runOf is the listed run of task id (an opaque run is found by the
// attempt's stored handle).
func (re *runsEnv) runOf(t *testing.T, runs []runJSON, id int64) (runJSON, bool) {
	t.Helper()
	a, err := re.store.Attempt(context.Background(), id, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range runs {
		if r.Handle == a.Stop.Handle && a.Stop.Handle != "" {
			return r, true
		}
	}
	return runJSON{}, false
}

func (re *runsEnv) stopOf(t *testing.T, id int64) db.AttemptStop {
	t.Helper()
	a, err := re.store.Attempt(context.Background(), id, 1)
	if err != nil {
		t.Fatal(err)
	}
	return a.Stop
}

// waitStop waits for task id's attempt 1 stop to reach state (revocation
// stops are dispatched after the response).
func (re *runsEnv) waitStop(t *testing.T, id int64, state string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for re.stopOf(t, id).State != state {
		if time.Now().After(deadline) {
			t.Fatalf("task %d stop %+v, want %s", id, re.stopOf(t, id), state)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (re *runsEnv) poll(t *testing.T) {
	t.Helper()
	if err := re.engine.Observe.PollActive(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// noRunLeak asserts s names nothing of the private run.
func noRunLeak(t *testing.T, s string, secrets ...string) {
	t.Helper()
	for _, secret := range append(secrets, "/private/", publicURL, "prompt of") {
		if strings.Contains(s, secret) {
			t.Fatalf("response leaks %q: %s", secret, s)
		}
	}
}

func (re *runsEnv) credential(t *testing.T, cookie string) string {
	t.Helper()
	var cred struct{ Token string }
	re.do(t, call{method: "POST", path: "/api/account/agent-credential", body: fmt.Sprintf(`{"teamId":%d}`, re.def), cookie: cookie}, 200, &cred)
	return cred.Token
}

// Alice lists the runs on her machine: Bob's team run with its task and
// initiator, his private run opaque. She stops the private run by handle:
// one Stop, acknowledged; a repeat sends nothing; once the run ends it
// reads stopped and leaves the list. Her agent lists and stops too.
func TestTeamsMachineRunsOwnerListAndStop(t *testing.T) {
	re := newRunsEnv(t)
	teamRun := re.run(t, re.bob, "Team work", "")
	secret := re.run(t, re.bob, "Hidden plan", `,"visibility":"private"`)
	task, err := re.store.GetTask(context.Background(), secret)
	if err != nil || task.ExternalSessionID == nil {
		t.Fatalf("private run %+v, %v", task, err)
	}

	runs, raw := re.runs(t, call{cookie: re.alice})
	if len(runs) != 2 {
		t.Fatalf("runs %s", raw)
	}
	team, ok := re.runOf(t, runs, teamRun)
	if !ok || team.Task == nil || team.Task.ID != teamRun || team.Initiator == nil || team.Initiator.UserID != re.bobID || team.Initiator.DisplayName != "Person" ||
		team.State != "running" || team.ConnectionID != dbtest.T3Connection || team.StartedAt == nil || team.Stop != nil {
		t.Fatalf("team run %+v in %s", team, raw)
	}
	hidden, ok := re.runOf(t, runs, secret)
	if !ok || hidden.Task != nil || hidden.Initiator != nil || hidden.State != "running" || !strings.HasPrefix(hidden.Handle, "run_") {
		t.Fatalf("private run %+v in %s", hidden, raw)
	}
	noRunLeak(t, raw, "Hidden plan", *task.ExternalSessionID, fmt.Sprintf(`"id":%d`, secret))

	stop := call{method: "POST", path: stopRunPath(db.LocalMachine, hidden.Handle), cookie: re.alice}
	got := re.do(t, stop, 202, nil)
	st, _ := got["stop"].(map[string]any)
	if got["handle"] != hidden.Handle || st["state"] != db.StopAcknowledged || st["disposition"] != db.DispositionStop || st["requestedAt"] == nil {
		t.Fatalf("stop = %v", got)
	}
	if re.hook.calls() != 1 || len(re.fake.Interrupted) != 1 || re.fake.Interrupted[0] != *task.ExternalSessionID {
		t.Fatalf("Stop calls %d, interrupted %v", re.hook.calls(), re.fake.Interrupted)
	}
	b, _ := json.Marshal(got)
	noRunLeak(t, string(b), "Hidden plan", *task.ExternalSessionID)
	if again := re.do(t, stop, 202, nil); again["stop"].(map[string]any)["state"] != db.StopAcknowledged || re.hook.calls() != 1 {
		t.Fatalf("repeat stop = %v, %d Stop calls", again, re.hook.calls())
	}
	// Bob is fenced from steering a run whose stop was requested.
	re.code(t, call{method: "POST", path: fmt.Sprintf("/api/tasks/%d/messages", secret), body: `{"text":"hello","delivery":"queue"}`, cookie: re.bob}, 409, "run_stopping")

	re.poll(t)
	if s := re.stopOf(t, secret); s.State != db.StopStopped {
		t.Fatalf("after the run ended: %+v", s)
	}
	runs, raw = re.runs(t, call{cookie: re.alice})
	if _, listed := re.runOf(t, runs, secret); listed || len(runs) != 1 {
		t.Fatalf("ended run still listed: %s", raw)
	}
	late := re.do(t, stop, 409, nil)
	if late["code"] != "run_not_active" || late["stop"].(map[string]any)["state"] != db.StopStopped || re.hook.calls() != 1 {
		t.Fatalf("stop of an ended run = %v", late)
	}

	agent := re.credential(t, re.alice)
	runs, _ = re.runs(t, call{bearer: agent})
	if len(runs) != 1 || runs[0].Handle != team.Handle || runs[0].Task == nil {
		t.Fatalf("agent runs %+v", runs)
	}
	re.do(t, call{method: "POST", path: stopRunPath(db.LocalMachine, team.Handle), bearer: agent}, 202, nil)
	if re.hook.calls() != 2 {
		t.Fatalf("agent stop: %d Stop calls", re.hook.calls())
	}
}

// Nobody but the owner lists or stops: a grantee who sees the machine gets
// 403, others 404, and a handle only stops a run on the machine named.
func TestTeamsMachineRunsDenied(t *testing.T) {
	re := newRunsEnv(t)
	id := re.run(t, re.bob, "Bob's", "")
	runs, _ := re.runs(t, call{cookie: re.alice})
	if len(runs) != 1 {
		t.Fatalf("runs %+v", runs)
	}
	handle := runs[0].Handle
	bobAgent := re.credential(t, re.bob)
	for _, tc := range []struct {
		name   string
		c      call
		status int
		code   string
	}{
		{"machine grantee", call{cookie: re.bob}, 403, "resource_forbidden"},
		{"machine grantee's agent", call{bearer: bobAgent}, 403, "resource_forbidden"},
		{"connection grantee", call{cookie: re.dan}, 403, "resource_forbidden"},
		{"member without a grant", call{cookie: re.carol}, 404, ""},
		{"team admin", call{cookie: re.owner}, 404, ""},
	} {
		list := tc.c
		list.method, list.path = "GET", runsPath(db.LocalMachine)
		stop := tc.c
		stop.method, stop.path = "POST", stopRunPath(db.LocalMachine, handle)
		for _, c := range []call{list, stop} {
			body := re.do(t, c, tc.status, nil)
			if tc.code != "" && body["code"] != tc.code {
				t.Fatalf("%s %s %s: %v", tc.name, c.method, c.path, body)
			}
			if _, ok := body["runs"]; ok {
				t.Fatalf("%s listed runs: %v", tc.name, body)
			}
		}
	}
	// Alice also owns the sharing env's laptop: the handle is not a run
	// there. An unknown handle is no run at all.
	re.code(t, call{method: "POST", path: stopRunPath(re.machine, handle), cookie: re.alice}, 404, "run_unavailable")
	re.code(t, call{method: "POST", path: stopRunPath(db.LocalMachine, "run_unknown"), cookie: re.alice}, 404, "run_unavailable")
	if re.hook.calls() != 0 || re.stopOf(t, id).Disposition != "" {
		t.Fatalf("refused stops: %d Stop calls, %+v", re.hook.calls(), re.stopOf(t, id))
	}
}

// Offline and unanswered stops answer 202 pending and are sent again
// after the session is observed; an undeclared stop is 409 unsupported; a
// harness refusal is 502 failed without the harness's words.
func TestTeamsMachineRunsStopOutcomes(t *testing.T) {
	re := newRunsEnv(t)
	for i, cause := range []error{fmt.Errorf("worker away: %w", execution.ErrUnavailable), context.DeadlineExceeded} {
		id := re.run(t, re.bob, fmt.Sprintf("pending %d", i), "")
		before := re.hook.calls()
		re.hook.answer(cause)
		runs, _ := re.runs(t, call{cookie: re.alice})
		r, _ := re.runOf(t, runs, id)
		got := re.do(t, call{method: "POST", path: stopRunPath(db.LocalMachine, r.Handle), cookie: re.alice}, 202, nil)
		if got["stop"].(map[string]any)["state"] != db.StopPending || re.hook.calls() != before+1 {
			t.Fatalf("%v: stop = %v, %d Stop calls", cause, got, re.hook.calls()-before)
		}
		re.hook.answer(nil)
		re.poll(t)
		if s := re.stopOf(t, id); s.State != db.StopAcknowledged || re.hook.calls() != before+2 {
			t.Fatalf("%v: after reconnect %+v, %d Stop calls", cause, s, re.hook.calls()-before)
		}
		runs, _ = re.runs(t, call{cookie: re.alice})
		if r, ok := re.runOf(t, runs, id); ok && (r.Stop == nil || r.Stop.State == db.StopPending) {
			t.Fatalf("%v: listed stop %+v", cause, r.Stop)
		}
	}

	unsupported := re.run(t, re.bob, "unsupported", "")
	re.hook.mu.Lock()
	re.hook.noStop = true
	re.hook.mu.Unlock()
	runs, _ := re.runs(t, call{cookie: re.alice})
	r, _ := re.runOf(t, runs, unsupported)
	before := re.hook.calls()
	got := re.do(t, call{method: "POST", path: stopRunPath(db.LocalMachine, r.Handle), cookie: re.alice}, 409, nil)
	if got["code"] != "operation_unavailable" || got["stop"].(map[string]any)["state"] != db.StopUnsupported || re.hook.calls() != before {
		t.Fatalf("unsupported stop = %v", got)
	}
	re.hook.mu.Lock()
	re.hook.noStop = false
	re.hook.mu.Unlock()

	refused := re.run(t, re.bob, "refused", `,"visibility":"private"`)
	re.hook.answer(errors.New("t3 refused to interrupt /private/bob/refused: prompt of refused"))
	runs, _ = re.runs(t, call{cookie: re.alice})
	r, _ = re.runOf(t, runs, refused)
	got = re.do(t, call{method: "POST", path: stopRunPath(db.LocalMachine, r.Handle), cookie: re.alice}, 502, nil)
	st, _ := got["stop"].(map[string]any)
	if got["code"] != "stop_failed" || st["state"] != db.StopFailed || st["errorCode"] != db.StopErrorHarness {
		t.Fatalf("refused stop = %v", got)
	}
	b, _ := json.Marshal(got)
	noRunLeak(t, string(b), "refused to interrupt", "t3 refused")
	// A new request retries a failed stop.
	re.hook.answer(nil)
	re.do(t, call{method: "POST", path: stopRunPath(db.LocalMachine, r.Handle), cookie: re.alice}, 202, nil)
}

// Revoking Bob's grant while his runs are active needs a disposition and
// the current impact revision. The impact names runs by handle only. Stop
// records pending stops, sent after the commit, and fences Bob's steering.
func TestTeamsMachineRunsRevokeStop(t *testing.T) {
	re := newRunsEnv(t)
	teamRun := re.run(t, re.bob, "Team work", "")
	secret := re.run(t, re.bob, "Hidden plan", `,"visibility":"private"`)
	grant := fmt.Sprintf("/api/machines/%d/grants/%d", db.LocalMachine, re.bobGrant)
	re.code(t, call{method: "DELETE", path: grant, cookie: re.alice}, 409, "revocation_disposition_required")

	var impact struct {
		ImpactRevision string
		AffectedRuns   int
		Runs           []map[string]any
	}
	body := re.do(t, call{method: "GET", path: grant + "/impact", cookie: re.alice}, 200, &impact)
	raw, _ := json.Marshal(body)
	if impact.ImpactRevision == "" || impact.AffectedRuns != 2 || len(impact.Runs) != 2 {
		t.Fatalf("impact %s", raw)
	}
	for _, r := range impact.Runs {
		if len(r) != 2 || r["handle"] == nil || r["connectionId"] != float64(dbtest.T3Connection) {
			t.Fatalf("impact run %v", r)
		}
	}
	noRunLeak(t, string(raw), "Hidden plan", "Team work")
	re.code(t, call{method: "GET", path: grant + "/impact", cookie: re.bob}, 403, "sharing_forbidden")
	re.code(t, call{method: "GET", path: grant + "/impact", cookie: re.carol}, 404, "resource_unavailable")

	for _, b := range []string{`{"disposition":"stop"}`, `{"disposition":"stop","impactRevision":"stale"}`} {
		re.code(t, call{method: "DELETE", path: grant, body: b, cookie: re.alice}, 409, "revocation_impact_stale")
	}
	if re.stopOf(t, teamRun).Disposition != "" || re.hook.calls() != 0 {
		t.Fatal("a refused revocation recorded a disposition")
	}
	re.do(t, call{method: "DELETE", path: grant, body: fmt.Sprintf(`{"disposition":"stop","impactRevision":%q}`, impact.ImpactRevision), cookie: re.alice}, 200, nil)
	var grants struct{ Grants []struct{ ID int64 } }
	re.do(t, call{method: "GET", path: fmt.Sprintf("/api/machines/%d/grants", db.LocalMachine), cookie: re.alice}, 200, &grants)
	for _, g := range grants.Grants {
		if g.ID == re.bobGrant {
			t.Fatal("grant kept after revocation")
		}
	}
	for _, id := range []int64{teamRun, secret} {
		re.waitStop(t, id, db.StopAcknowledged)
		if s := re.stopOf(t, id); s.Disposition != db.DispositionStop || s.RequestedBy == nil || *s.RequestedBy != re.aliceID {
			t.Fatalf("task %d stop %+v", id, s)
		}
	}
	if re.hook.calls() != 2 {
		t.Fatalf("revocation stops: %d Stop calls, want 2", re.hook.calls())
	}
	re.code(t, call{method: "POST", path: fmt.Sprintf("/api/tasks/%d/messages", teamRun), body: `{"text":"hello","delivery":"queue"}`, cookie: re.bob}, 409, "run_stopping")
	runs, _ := re.runs(t, call{cookie: re.alice})
	for _, r := range runs {
		if r.Stop == nil || r.Stop.Disposition != db.DispositionStop {
			t.Fatalf("listed run after the revocation %+v", r)
		}
	}
}

// Finish keeps Bob reading and steering his run (live access needs no
// destination), but a new start on the machine is refused. A revocation
// whose subject keeps access through another grant affects no run.
func TestTeamsMachineRunsRevokeFinishAndOverlap(t *testing.T) {
	re := newRunsEnv(t)
	machineGrants := fmt.Sprintf("/api/machines/%d/grants", db.LocalMachine)
	var teamGrant struct{ ID int64 }
	re.do(t, call{method: "PUT", path: machineGrants, body: `{"subject":{"kind":"team"}}`, cookie: re.alice}, 201, &teamGrant)
	id := re.run(t, re.bob, "Bob's", "")
	next := re.create(t, re.bob, "Next", "")

	// Overlap: the team grant still covers Bob.
	var out struct{ AccessLoss struct{ AffectedRuns int } }
	re.do(t, call{method: "DELETE", path: fmt.Sprintf("%s/%d", machineGrants, re.bobGrant), cookie: re.alice}, 200, &out)
	if out.AccessLoss.AffectedRuns != 0 || re.stopOf(t, id).Disposition != "" {
		t.Fatalf("overlapping revocation affected %d runs, stop %+v", out.AccessLoss.AffectedRuns, re.stopOf(t, id))
	}

	team := fmt.Sprintf("%s/%d", machineGrants, teamGrant.ID)
	var impact struct{ ImpactRevision string }
	re.do(t, call{method: "GET", path: team + "/impact", cookie: re.alice}, 200, &impact)
	re.do(t, call{method: "DELETE", path: team, body: fmt.Sprintf(`{"disposition":"finish","impactRevision":%q}`, impact.ImpactRevision), cookie: re.alice}, 200, &out)
	if out.AccessLoss.AffectedRuns != 1 {
		t.Fatalf("finish affected %d runs", out.AccessLoss.AffectedRuns)
	}
	if s := re.stopOf(t, id); s.Disposition != db.DispositionFinish || s.State != "" {
		t.Fatalf("finish stop %+v", s)
	}
	re.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d/requests", id), cookie: re.bob}, 200, nil)
	re.do(t, call{method: "POST", path: fmt.Sprintf("/api/tasks/%d/messages", id), body: `{"text":"hello","delivery":"queue"}`, cookie: re.bob}, 200, nil)
	re.denied(t, call{method: "POST", path: startPath(next), cookie: re.bob})
	if re.hook.calls() != 0 {
		t.Fatalf("finish sent %d stops", re.hook.calls())
	}
	// The owner can still stop a run left to finish.
	runs, _ := re.runs(t, call{cookie: re.alice})
	r, _ := re.runOf(t, runs, id)
	if r.Stop != nil {
		t.Fatalf("finish listed as a stop: %+v", r.Stop)
	}
	re.do(t, call{method: "POST", path: stopRunPath(db.LocalMachine, r.Handle), cookie: re.alice}, 202, nil)
	if s := re.stopOf(t, id); s.Disposition != db.DispositionStop || re.hook.calls() != 1 {
		t.Fatalf("stop after finish %+v, %d Stop calls", s, re.hook.calls())
	}
}

// Without Teams the owner routes do not exist.
func TestTeamsMachineRunsLegacyAbsent(t *testing.T) {
	te := newTeamsEnv(t, rollout.Teams{})
	owner := te.owner.Token.Reveal()
	for _, c := range []call{
		{method: "GET", path: runsPath(db.LocalMachine), cookie: owner},
		{method: "POST", path: stopRunPath(db.LocalMachine, "run_x"), cookie: owner},
	} {
		te.do(t, c, 404, nil)
	}
	routes := api.RouteTeams(*te.deps)
	for _, p := range []string{"GET /api/machines/{id}/runs", "POST /api/machines/{id}/runs/{handle}/stop"} {
		if _, ok := routes[p]; ok {
			t.Fatalf("legacy server registers %s", p)
		}
	}
}
