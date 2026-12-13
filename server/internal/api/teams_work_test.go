package api_test

import (
	"fmt"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/rollout"
)

// Team and private work over REST (docs/api.md "Visibility", #896): Team
// work is shared by the team, private work answers as absent to everyone
// but its owner and the owner's agents, hidden ready rows never block a
// claim, a tree and its members share one scope, and schedules spawn their
// own scope.
func TestTeamsWorkVisibility(t *testing.T) {
	te := newTeamsEnv(t, rollout.EnableTeams())
	owner := te.owner.Token.Reveal()
	invite := fmt.Sprintf("/api/teams/%d/invitations", te.def)
	aliceResult := te.member(t, owner, invite, "alice@example.test", "member")
	alice, carol := aliceResult.Token.Reveal(), te.member(t, owner, invite, "carol@example.test", "member").Token.Reveal()
	p, err := te.store.InsertProject(t.Context(), db.Project{Title: "Work"})
	p = mustValue(t, p, err)
	newTask := func(cookie, extra string) map[string]any {
		t.Helper()
		return te.do(t, call{method: "POST", path: "/api/tasks", cookie: cookie,
			body: fmt.Sprintf(`{"projectId":%d,"title":"t","prompt":"p"%s}`, p.ID, extra)}, 201, nil)
	}
	path := func(format string, a ...any) string { return fmt.Sprintf(format, a...) }

	secret := newTask(alice, `,"visibility":"private"`)
	shared := newTask(carol, "")
	if secret["visibility"] != "private" || secret["ownerId"] != float64(aliceResult.Account.ID) {
		t.Fatalf("private task = %v %v", secret["visibility"], secret["ownerId"])
	}
	if shared["visibility"] != "team" || shared["ownerId"] != nil {
		t.Fatalf("team task = %v %v", shared["visibility"], shared["ownerId"])
	}
	te.do(t, call{method: "POST", path: "/api/tasks", cookie: alice,
		body: fmt.Sprintf(`{"projectId":%d,"title":"t","prompt":"p","visibility":"secret"}`, p.ID)}, 400, nil)

	// The owner reads and edits; another member gets an absent ID's answer.
	te.do(t, call{method: "GET", path: path("/api/tasks/%v", secret["id"]), cookie: alice}, 200, nil)
	for _, c := range []call{
		{method: "GET", path: path("/api/tasks/%v", secret["id"])},
		{method: "PATCH", path: path("/api/tasks/%v", secret["id"]), body: `{"title":"x"}`},
		{method: "DELETE", path: path("/api/tasks/%v", secret["id"])},
		{method: "POST", path: path("/api/tasks/%v/archive", secret["id"])},
		{method: "POST", path: path("/api/tasks/%v/duplicate", secret["id"])},
		{method: "GET", path: path("/api/tasks/%v/events", secret["id"])},
		{method: "GET", path: path("/api/tasks/%v/journal", secret["id"])},
	} {
		c.cookie = carol
		te.do(t, c, 404, nil)
	}
	te.do(t, call{method: "PATCH", path: path("/api/tasks/%v", shared["id"]), body: `{"title":"alice was here"}`, cookie: alice}, 200, nil)
	var listed struct{ Tasks []map[string]any }
	te.do(t, call{method: "GET", path: "/api/tasks", cookie: carol}, 200, &listed)
	if len(listed.Tasks) != 1 || listed.Tasks[0]["id"] != shared["id"] {
		t.Fatalf("carol lists %v", listed.Tasks)
	}
	te.do(t, call{method: "GET", path: "/api/tasks", cookie: alice}, 200, &listed)
	if len(listed.Tasks) != 2 {
		t.Fatalf("alice lists %d tasks", len(listed.Tasks))
	}

	// Ready work and claim-next: 25 hidden ready rows, then Carol's.
	for range 25 {
		newTask(alice, `,"visibility":"private","runBy":"agent"`)
	}
	ready := newTask(carol, `,"runBy":"agent"`)
	var readyList struct{ Tasks []map[string]any }
	te.do(t, call{method: "GET", path: "/api/tasks/ready?project=all&limit=25", cookie: carol}, 200, &readyList)
	if len(readyList.Tasks) != 1 || readyList.Tasks[0]["id"] != ready["id"] {
		t.Fatalf("carol's ready work = %v", readyList.Tasks)
	}
	var cred struct{ Token string }
	te.do(t, call{method: "POST", path: "/api/account/agent-credential", body: fmt.Sprintf(`{"teamId":%d}`, te.def), cookie: carol}, 200, &cred)
	agent := call{method: "POST", path: "/api/tasks/claim-next", body: `{"project":"all"}`, bearer: cred.Token,
		headers: [][2]string{{agentctx.CallerHeader, "1:carol-agent"}}}
	var next struct {
		Task struct{ ID float64 }
	}
	te.do(t, agent, 201, &next)
	if next.Task.ID != ready["id"] {
		t.Fatalf("claim-next took %v, want %v", next.Task.ID, ready["id"])
	}
	agent.path = path("/api/tasks/%v/claim", secret["id"])
	agent.body = ""
	te.do(t, agent, 404, nil)
	agent.path = path("/api/tasks/%v/report", secret["id"])
	agent.body = `{"state":"done","summary":"s","requestId":"r1"}`
	te.do(t, agent, 404, nil)

	// Trees: a private tree, inherited members, conflicts and hidden needs.
	a := newTask(alice, `,"visibility":"private"`)
	tree := te.do(t, call{method: "POST", path: "/api/trees", cookie: alice,
		body: fmt.Sprintf(`{"title":"mine","visibility":"private","tasks":[{"taskId":%v}]}`, a["id"])}, 201, nil)
	if tree["visibility"] != "private" {
		t.Fatalf("private tree = %v", tree["visibility"])
	}
	te.do(t, call{method: "GET", path: path("/api/trees/%v", tree["id"]), cookie: carol}, 404, nil)
	needing := newTask(alice, fmt.Sprintf(`,"needs":[%v]`, a["id"]))
	if needing["visibility"] != "private" || needing["treeId"] != tree["id"] {
		t.Fatalf("needing a private task = %v tree %v", needing["visibility"], needing["treeId"])
	}
	te.do(t, call{method: "POST", path: "/api/tasks", cookie: alice,
		body: fmt.Sprintf(`{"projectId":%d,"title":"t","prompt":"p","visibility":"team","needs":[%v]}`, p.ID, a["id"])}, 409, nil)
	te.do(t, call{method: "POST", path: "/api/tasks", cookie: carol,
		body: fmt.Sprintf(`{"projectId":%d,"title":"t","prompt":"p","needs":[%v]}`, p.ID, a["id"])}, 404, nil)
	te.do(t, call{method: "POST", path: "/api/trees", cookie: alice,
		body: fmt.Sprintf(`{"title":"mixed","tasks":[{"taskId":%v},{"taskId":%v}]}`, shared["id"], secret["id"])}, 409, nil)
	var trees struct{ Trees []map[string]any }
	te.do(t, call{method: "GET", path: "/api/trees?view=all", cookie: carol}, 200, &trees)
	if len(trees.Trees) != 0 {
		t.Fatalf("carol's trees = %v", trees.Trees)
	}

	// Schedules spawn their own scope.
	schedule := te.do(t, call{method: "POST", path: "/api/schedules", cookie: alice,
		body: fmt.Sprintf(`{"projectId":%d,"title":"s","prompt":"p","cron":"0 9 * * *","tz":"UTC","runBy":"agent","visibility":"private"}`, p.ID)}, 201, nil)
	if schedule["visibility"] != "private" {
		t.Fatalf("private schedule = %v", schedule["visibility"])
	}
	te.do(t, call{method: "GET", path: path("/api/schedules/%v", schedule["id"]), cookie: carol}, 404, nil)
	te.do(t, call{method: "POST", path: path("/api/schedules/%v/run", schedule["id"]), cookie: carol}, 404, nil)
	spawned := te.do(t, call{method: "POST", path: path("/api/schedules/%v/run", schedule["id"]), cookie: alice}, 201, nil)
	if spawned["visibility"] != "private" || spawned["ownerId"] != float64(aliceResult.Account.ID) {
		t.Fatalf("spawned = %v %v", spawned["visibility"], spawned["ownerId"])
	}
	te.do(t, call{method: "GET", path: path("/api/tasks/%v", spawned["id"]), cookie: carol}, 404, nil)
}

// A legacy server keeps its contract: no visibility in requests or
// responses.
func TestLegacyServerHasNoVisibility(t *testing.T) {
	te := newTeamsEnv(t, rollout.Teams{})
	owner := te.owner.Token.Reveal()
	p, err := te.store.InsertProject(t.Context(), db.Project{Title: "Legacy"})
	p = mustValue(t, p, err)
	te.do(t, call{method: "POST", path: "/api/tasks", cookie: owner,
		body: fmt.Sprintf(`{"projectId":%d,"title":"t","prompt":"p","visibility":"team"}`, p.ID)}, 400, nil)
	task := te.do(t, call{method: "POST", path: "/api/tasks", cookie: owner, body: fmt.Sprintf(`{"projectId":%d,"title":"t","prompt":"p"}`, p.ID)}, 201, nil)
	got := te.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%v", task["id"]), cookie: owner}, 200, nil)
	for _, key := range []string{"visibility", "ownerId", "teamId"} {
		if _, ok := task[key]; ok {
			t.Fatalf("legacy create response has %q", key)
		}
		if _, ok := got[key]; ok {
			t.Fatalf("legacy task response has %q", key)
		}
	}
	te.do(t, call{method: "POST", path: "/api/trees", cookie: owner, body: `{"title":"x","visibility":"team"}`}, 400, nil)
	te.do(t, call{method: "POST", path: "/api/schedules", cookie: owner,
		body: fmt.Sprintf(`{"projectId":%d,"title":"s","prompt":"p","cron":"0 9 * * *","tz":"UTC","visibility":"team"}`, p.ID)}, 400, nil)
}
