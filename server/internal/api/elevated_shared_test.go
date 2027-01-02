//go:build unix

package api_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/elevated"
	"github.com/google/uuid"
)

// sharedCommands is a shared server whose machine Alice owns. Bob holds a
// grant on the machine, Dan on one of its connections, Carol none.
type sharedCommands struct {
	*runsEnv
	*elevatedFixture
	credentials map[string]string // of each person's agents, by cookie
}

func newSharedCommands(t *testing.T) *sharedCommands {
	t.Helper()
	c := &sharedCommands{runsEnv: newRunsEnv(t), credentials: map[string]string{}}
	c.elevatedFixture = &elevatedFixture{store: c.runsEnv.store, secretFixture: &secretFixture{t: t, canary: "correct horse", owner: c.alice}}
	c.start(*c.deps)
	d := *c.deps
	d.Elevated = c.service
	c.h = api.NewRouter(d)
	return c
}

// launch starts a run of cookie's and returns it as a caller of its agent.
func (c *sharedCommands) launch(t *testing.T, cookie, title, extra string) (int64, call) {
	t.Helper()
	id := c.runsEnv.run(t, cookie, title, extra)
	got := c.runsEnv.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", id), cookie: cookie}, 200, nil)
	if c.credentials[cookie] == "" {
		c.credentials[cookie] = c.agentCredential(t, cookie, c.def)
	}
	return id, call{bearer: c.credentials[cookie], headers: [][2]string{{agentctx.CallerHeader, fmt.Sprintf("%d:%s", dbtest.T3Connection, got["externalSessionId"])}}}
}

func (c *sharedCommands) request(t *testing.T, agent call, want int, argv ...string) string {
	t.Helper()
	agent.method, agent.path = "POST", "/api/elevated"
	agent.body = fmt.Sprintf(`{"requestId":%q,"command":["%s"],"root":false,"dir":"/","reason":"because"}`, uuid.New(), strings.Join(argv, `","`))
	id, _ := c.runsEnv.do(t, agent, want, nil)["id"].(string)
	return id
}

// listed is machine 1's commands as cookie sees them, by ID.
func (c *sharedCommands) listed(t *testing.T, cookie string) map[string]elevated.View {
	t.Helper()
	var got struct{ Commands []elevated.View }
	c.runsEnv.do(t, call{method: "GET", path: machineCommands, cookie: cookie}, 200, &got)
	out := map[string]elevated.View{}
	for _, v := range got.Commands {
		out[v.ID] = v
	}
	return out
}

// reaches waits until Alice's list shows id in state.
func (c *sharedCommands) reaches(t *testing.T, id, state string) elevated.View {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		v := c.listed(t, c.alice)[id]
		if v.State == state {
			return v
		}
		if time.Now().After(end) {
			t.Fatalf("%s is %q, want %q", v.Command, v.State, state)
		}
	}
}

var machineCommands = fmt.Sprintf("/api/machines/%d/elevated", db.LocalMachine)

func decision(id string) string { return "/api/elevated/" + id + "/decision" }

const (
	allow = `{"allow":true}`
	// waits prints and waits for a reply.
	waits = `{"command":"echo seen; printf 'Sure? [y/N] '; read -r a","root":false,"dir":"/","password":""}`
)

// Whoever may use the machine runs commands on it, and answers only their
// own. Its owner sees and stops everyone's, without what private work is.
func TestElevatedSharedAccess(t *testing.T) {
	c := newSharedCommands(t)
	var red struct{ ID int64 }
	c.runsEnv.do(t, call{method: "POST", path: "/api/admin/teams", body: `{"name":"Red"}`, cookie: c.runsEnv.owner}, 201, &red)
	ada := c.member(t, c.runsEnv.owner, fmt.Sprintf("/api/admin/teams/%d/first-admin-invitations", red.ID), "ada@example.test", "").Token.Reveal()

	task, bobAgent := c.launch(t, c.bob, "Bob's", "")
	_, hidden := c.launch(t, c.bob, "Hidden plan", `,"visibility":"private"`)
	_, danAgent := c.launch(t, c.dan, "Dan's", "")
	c.request(t, danAgent, 409, "id") // a connection grant is not enough

	id := c.request(t, bobAgent, 200, "sh", "-c", "echo seen; sleep 300")
	private := c.request(t, hidden, 200, "echo", "plan")
	tasks := fmt.Sprintf("/api/tasks/%d/elevated", task)
	for who, cookie := range map[string]string{"owner": c.alice, "team admin": c.runsEnv.owner, "member": c.carol, "connection grantee": c.dan, "other team": ada} {
		c.runsEnv.do(t, call{method: "POST", path: decision(id), body: allow, cookie: cookie}, 404, nil)
		c.runsEnv.do(t, call{method: "GET", path: tasks, cookie: cookie}, 404, nil)
		if who != "owner" {
			c.runsEnv.do(t, call{method: "GET", path: machineCommands, cookie: cookie}, 404, nil)
			c.runsEnv.do(t, call{method: "POST", path: machineCommands, body: waits, cookie: cookie}, 404, nil)
			c.runsEnv.do(t, call{method: "POST", path: "/api/elevated/" + id + "/stop", cookie: cookie}, 404, nil)
		}
	}
	for _, path := range []string{decision(id), machineCommands} {
		as := bobAgent
		as.method, as.path, as.body = "POST", path, allow
		c.runsEnv.code(t, as, 403, "principal_forbidden")
	}
	c.runsEnv.do(t, call{method: "PATCH", path: fmt.Sprintf("/api/machines/%d", db.LocalMachine), body: `{"elevated":"off"}`, cookie: c.bob}, 403, nil)

	c.runsEnv.do(t, call{method: "POST", path: decision(id), body: allow, cookie: c.bob}, 200, nil)
	c.runsEnv.do(t, call{method: "POST", path: decision(private), body: allow, cookie: c.bob}, 200, nil)
	var typed, alices elevated.View
	c.runsEnv.do(t, call{method: "POST", path: machineCommands, body: waits, cookie: c.bob}, 200, &typed)
	c.runsEnv.do(t, call{method: "POST", path: machineCommands, body: waits, cookie: c.alice}, 200, &alices)
	c.reaches(t, typed.ID, "asking")
	c.reaches(t, alices.ID, "asking")
	c.reaches(t, private, "succeeded")

	all, own := c.listed(t, c.alice), c.listed(t, c.bob)
	if len(all) != 4 || len(own) != 3 || own[alices.ID].ID != "" {
		t.Fatalf("owner lists %d, grantee %d", len(all), len(own))
	}
	if v := all[id]; v.By == nil || v.By.UserID != c.bobID || v.By.DisplayName != "Person" || v.TaskID == nil || *v.TaskID != task {
		t.Errorf("owner's view of a team run: %+v", v)
	}
	if v := all[typed.ID]; v.By == nil || v.By.UserID != c.bobID || v.TaskID != nil || v.Private {
		t.Errorf("owner's view of a typed command: %+v", v)
	}
	if v := all[private]; !v.Private || v.Command != "echo plan" || v.By != nil || v.TaskID != nil || v.Reason != "" || v.Output != "" {
		t.Errorf("owner's view of a private run: %+v", v)
	}
	if v := own[private]; v.Private || v.TaskID == nil || v.Output != "plan\n" {
		t.Errorf("grantee's view of their private run: %+v", v)
	}

	reply := `{"text":"y","hidden":false}`
	c.runsEnv.do(t, call{method: "POST", path: "/api/elevated/" + typed.ID + "/reply", body: reply, cookie: c.alice}, 404, nil)
	c.runsEnv.do(t, call{method: "POST", path: "/api/elevated/" + alices.ID + "/reply", body: reply, cookie: c.bob}, 404, nil)
	c.runsEnv.do(t, call{method: "POST", path: "/api/elevated/" + alices.ID + "/stop", cookie: c.bob}, 404, nil)
	c.runsEnv.do(t, call{method: "POST", path: "/api/elevated/" + typed.ID + "/reply", body: reply, cookie: c.bob}, 200, nil)
	c.reaches(t, typed.ID, "succeeded")
	c.runsEnv.do(t, call{method: "POST", path: "/api/elevated/" + id + "/stop", cookie: c.alice}, 200, nil)
	c.reaches(t, id, "stopped")
}

// Losing the machine ends what waits and stops what runs, by a run that
// goes on or by hand, and nothing of it is readable from then on.
func TestElevatedAccessRevoked(t *testing.T) {
	c := newSharedCommands(t)
	task, waiting := c.launch(t, c.bob, "Waits", "")
	_, running := c.launch(t, c.bob, "Runs", "")
	pending := c.request(t, waiting, 200, "echo", "seen")
	id := c.request(t, running, 200, "sh", "-c", "echo seen; sleep 300")
	c.runsEnv.do(t, call{method: "POST", path: decision(id), body: allow, cookie: c.bob}, 200, nil)
	var typed elevated.View
	c.runsEnv.do(t, call{method: "POST", path: machineCommands, body: waits, cookie: c.bob}, 200, &typed)
	c.reaches(t, typed.ID, "asking")

	c.service.Sweep(time.Now())
	c.reaches(t, pending, "pending")
	grant := fmt.Sprintf("/api/machines/%d/grants/%d", db.LocalMachine, c.bobGrant)
	var impact struct{ ImpactRevision string }
	c.runsEnv.do(t, call{method: "GET", path: grant + "/impact", cookie: c.alice}, 200, &impact)
	// The runs may finish: their commands may not.
	c.runsEnv.do(t, call{method: "DELETE", path: grant, body: fmt.Sprintf(`{"disposition":"finish","impactRevision":%q}`, impact.ImpactRevision), cookie: c.alice}, 200, nil)

	for _, r := range []call{
		{method: "POST", path: decision(pending), body: allow},
		{method: "POST", path: "/api/elevated/" + typed.ID + "/reply", body: `{"text":"y","hidden":false}`},
		{method: "POST", path: "/api/elevated/" + id + "/stop"},
		{method: "GET", path: fmt.Sprintf("/api/tasks/%d/elevated", task)},
		{method: "GET", path: machineCommands},
	} {
		r.cookie = c.bob
		c.runsEnv.do(t, r, 404, nil)
	}
	c.request(t, waiting, 409, "id")
	running.method, running.path = "GET", "/api/elevated/"+id
	if got := c.runsEnv.do(t, running, 200, nil); got["output"] != "" || !strings.Contains(fmt.Sprint(got["message"]), "no longer use the machine") {
		t.Errorf("the agent still reads %v", got)
	}

	// Offline, nothing runs to stop yet. It is stopped once it is back.
	offline := func(off bool) { c.mu.Lock(); c.offline = off; c.mu.Unlock() }
	offline(true)
	c.service.Sweep(time.Now())
	c.reaches(t, pending, "expired")
	offline(false)
	if v := c.reaches(t, id, "running"); v.EndedAt != nil {
		t.Fatalf("ended while offline: %+v", v)
	}
	c.service.Sweep(time.Now())
	c.reaches(t, id, "stopped")
	c.reaches(t, typed.ID, "stopped")
}
