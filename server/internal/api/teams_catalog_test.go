package api_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// The team catalog (#895): a member sees only groups that hold a workspace
// they may use, a grant opens exactly that connection's rows, a revoked
// grant voids a pending regroup, and the default connection is per team
// and per use.
func TestTeamsCatalogAccess(t *testing.T) {
	se := newSharingEnv(t)
	ctx := t.Context()
	refresh := func(conn int64, rows ...execution.WorkspaceInfo) {
		t.Helper()
		if _, err := se.store.RefreshWorkspaces(ctx, conn, rows); err != nil {
			t.Fatal(err)
		}
	}
	alpha := execution.WorkspaceInfo{ID: "alpha", Title: "Alpha", WorkspaceRoot: "/private/alice/alpha"}
	beta := execution.WorkspaceInfo{ID: "beta", Title: "Beta", WorkspaceRoot: "/private/alice/beta"}
	refresh(se.c1, alpha)
	refresh(se.c2, beta)

	groups := func(cookie string) map[int64]db.ProjectGroup {
		t.Helper()
		var out struct{ Groups []db.ProjectGroup }
		se.do(t, call{method: "GET", path: "/api/project-groups", cookie: cookie}, 200, &out)
		m := map[int64]db.ProjectGroup{}
		for _, g := range out.Groups {
			m[g.ID] = g
		}
		return m
	}
	byConnection := func(gs map[int64]db.ProjectGroup, conn int64) (db.ProjectGroup, bool) {
		for _, g := range gs {
			for _, m := range g.Members {
				if m.ConnectionID == conn {
					return g, true
				}
			}
		}
		return db.ProjectGroup{}, false
	}
	mine := groups(se.alice)
	alphaGroup, ok1 := byConnection(mine, se.c1)
	betaGroup, ok2 := byConnection(mine, se.c2)
	if !ok1 || !ok2 || alphaGroup.ID == betaGroup.ID {
		t.Fatalf("Alice groups = %+v", mine)
	}
	// Auto groups of unshared inventory stay hidden from the team.
	for _, cookie := range []string{se.carol, se.owner, se.bob} {
		if gs := groups(cookie); len(gs) != 0 {
			t.Fatalf("unshared auto groups listed: %+v", gs)
		}
	}
	se.do(t, call{method: "GET", path: fmt.Sprintf("/api/project-groups/%d", alphaGroup.ID), cookie: se.bob}, 404, nil)
	se.do(t, call{method: "GET", path: fmt.Sprintf("/api/projects/%d", alphaGroup.ID), cookie: se.bob}, 404, nil)

	// A connection grant opens c1 only.
	var g struct{ ID int64 }
	se.do(t, call{method: "PUT", path: fmt.Sprintf("/api/connections/%d/grants", se.c1),
		body: fmt.Sprintf(`{"subject":{"kind":"member","userId":%d}}`, se.bobID), cookie: se.alice}, 201, &g)
	bobs := groups(se.bob)
	if len(bobs) != 1 || len(bobs[alphaGroup.ID].Members) != 1 || bobs[alphaGroup.ID].Members[0].ConnectionID != se.c1 {
		t.Fatalf("Bob groups after grant = %+v", bobs)
	}
	se.do(t, call{method: "GET", path: fmt.Sprintf("/api/project-groups/%d", betaGroup.ID), cookie: se.bob}, 404, nil)
	se.do(t, call{method: "GET", path: fmt.Sprintf("/api/connections/%d/workspaces", se.c2), cookie: se.bob}, 404, nil)
	var summary struct {
		Destinations []db.Destination
	}
	se.do(t, call{method: "GET", path: "/api/projects?view=summary", cookie: se.bob}, 200, &summary)
	for _, d := range summary.Destinations {
		if d.ConnectionID != se.c1 {
			t.Fatalf("destination outside Bob's use: %+v", d)
		}
	}

	// Bob previews moving alpha out of its group; Alice revokes the grant;
	// the confirm no longer finds the row.
	selected := db.GroupEditInput{ConnectionID: se.c1, WorkspaceID: db.WorkspaceID(se.c1, alpha.ID, alpha.WorkspaceRoot)}
	body, err := json.Marshal(selected)
	var preview db.GroupEdit
	se.do(t, call{method: "POST", path: "/api/project-groups/membership", body: string(mustValue(t, body, err)), cookie: se.bob}, 200, &preview)
	if preview.PreviewToken == "" {
		t.Fatalf("preview = %+v", preview)
	}
	se.do(t, call{method: "DELETE", path: fmt.Sprintf("/api/connections/%d/grants/%d", se.c1, g.ID), cookie: se.alice}, 200, nil)
	selected.PreviewToken = preview.PreviewToken
	body, err = json.Marshal(selected)
	se.do(t, call{method: "POST", path: "/api/project-groups/membership", body: string(mustValue(t, body, err)), cookie: se.bob}, 404, nil)
	if gs := groups(se.alice); len(gs[alphaGroup.ID].Members) != 1 {
		t.Fatalf("revoked preview moved the row: %+v", gs)
	}

	// Workspace add requires managing the connection.
	se.do(t, call{method: "POST", path: fmt.Sprintf("/api/connections/%d/workspaces", se.c1),
		body: `{"sourceId":"folder","requestId":"r1","input":{}}`, cookie: se.carol}, 404, nil)

	// The default connection is the team's, shown only to members who may use it.
	se.do(t, call{method: "PUT", path: "/api/preferences/default-connection", body: fmt.Sprintf(`{"connectionId":%d}`, se.c1), cookie: se.alice}, 200, nil)
	var prefs struct{ DefaultConnectionID *int64 }
	se.do(t, call{method: "GET", path: "/api/preferences", cookie: se.alice}, 200, &prefs)
	if prefs.DefaultConnectionID == nil || *prefs.DefaultConnectionID != se.c1 {
		t.Fatalf("Alice default = %v", prefs.DefaultConnectionID)
	}
	prefs.DefaultConnectionID = nil
	se.do(t, call{method: "GET", path: "/api/preferences", cookie: se.carol}, 200, &prefs)
	if prefs.DefaultConnectionID != nil {
		t.Fatalf("Carol sees an unusable default: %v", *prefs.DefaultConnectionID)
	}
}

// One account in two teams reads each team's catalog and settings under
// the same cookie: projects, snippets and IDs never cross, and a Red sync
// leaves the default team's machines alone.
func TestTeamsCatalogAcrossTeams(t *testing.T) {
	se := newSharingEnv(t)
	var red struct{ ID int64 }
	se.do(t, call{method: "POST", path: "/api/admin/teams", body: `{"name":"Red"}`, cookie: se.owner}, 201, &red)
	ada := se.member(t, se.owner, fmt.Sprintf("/api/admin/teams/%d/first-admin-invitations", red.ID), "ada@example.test", "").Token.Reveal()
	var issued struct{ URL string }
	se.do(t, call{method: "POST", path: fmt.Sprintf("/api/teams/%d/invitations", red.ID), body: `{"email":"bob@example.test","role":"member"}`,
		cookie: ada}, 201, &issued)
	se.do(t, call{method: "POST", path: "/api/auth/invite/accept", body: fmt.Sprintf(`{"token":%q}`, notificationToken(t, issued.URL)), cookie: se.bob}, 200, nil)
	inDef, inRed := [][2]string{team(se.def)}, [][2]string{team(red.ID)}

	var defProject, redProject struct{ ID int64 }
	se.do(t, call{method: "POST", path: "/api/projects", body: `{"title":"Shared name"}`, cookie: se.bob, headers: inDef}, 201, &defProject)
	se.do(t, call{method: "POST", path: "/api/projects", body: `{"title":"Shared name"}`, cookie: se.bob, headers: inRed}, 201, &redProject)
	if defProject.ID == redProject.ID {
		t.Fatal("teams share a project")
	}
	list := func(headers [][2]string) []int64 {
		t.Helper()
		var out struct{ Projects []struct{ ID int64 } }
		se.do(t, call{method: "GET", path: "/api/projects", cookie: se.bob, headers: headers}, 200, &out)
		var ids []int64
		for _, p := range out.Projects {
			ids = append(ids, p.ID)
		}
		return ids
	}
	for _, id := range list(inRed) {
		if id != redProject.ID {
			t.Fatalf("Red lists project %d", id)
		}
	}
	for _, id := range list(inDef) {
		if id == redProject.ID {
			t.Fatal("default team lists the Red project")
		}
	}
	se.do(t, call{method: "GET", path: fmt.Sprintf("/api/projects/%d", defProject.ID), cookie: se.bob, headers: inRed}, 404, nil)
	se.do(t, call{method: "GET", path: fmt.Sprintf("/api/projects/%d/events", defProject.ID), cookie: se.bob, headers: inRed}, 404, nil)
	se.do(t, call{method: "PATCH", path: fmt.Sprintf("/api/projects/%d", redProject.ID), body: `{"title":"x"}`, cookie: se.bob, headers: inDef}, 404, nil)

	// The same snippet name lives once per team.
	snippet := `{"name":"build","body":"%s"}`
	var defSnippet, redSnippet struct{ ID int64 }
	se.do(t, call{method: "POST", path: "/api/snippets", body: fmt.Sprintf(snippet, "default"), cookie: se.bob, headers: inDef}, 201, &defSnippet)
	se.do(t, call{method: "POST", path: "/api/snippets", body: fmt.Sprintf(snippet, "red"), cookie: se.bob, headers: inRed}, 201, &redSnippet)
	var snippets struct{ Snippets []struct{ Body string } }
	se.do(t, call{method: "GET", path: "/api/snippets", cookie: se.bob, headers: inRed}, 200, &snippets)
	if len(snippets.Snippets) != 1 || snippets.Snippets[0].Body != "red" {
		t.Fatalf("Red snippets = %+v", snippets)
	}
	se.do(t, call{method: "GET", path: fmt.Sprintf("/api/snippets/%d", defSnippet.ID), cookie: se.bob, headers: inRed}, 404, nil)
	// Another team's project answers like a missing one.
	for _, id := range []int64{defProject.ID, 999999} {
		got := se.do(t, call{method: "POST", path: "/api/snippets", body: fmt.Sprintf(`{"name":"p","body":"b","projectId":%d}`, id), cookie: se.bob, headers: inRed}, 400, nil)
		if got["error"] != "unknown projectId" {
			t.Fatalf("snippet on project %d = %v", id, got)
		}
	}

	// A cross-team group target is not found.
	refresh := execution.WorkspaceInfo{ID: "alpha", Title: "Alpha", WorkspaceRoot: "/private/alice/alpha"}
	if _, err := se.store.RefreshWorkspaces(t.Context(), se.c1, []execution.WorkspaceInfo{refresh}); err != nil {
		t.Fatal(err)
	}
	move, err := json.Marshal(db.GroupEditInput{ConnectionID: se.c1, WorkspaceID: db.WorkspaceID(se.c1, refresh.ID, refresh.WorkspaceRoot), TargetProjectID: &redProject.ID})
	se.do(t, call{method: "POST", path: "/api/project-groups/membership", body: string(mustValue(t, move, err)), cookie: se.alice}, 404, nil)

	// A Red sync reaches no default team machine.
	se.do(t, call{method: "POST", path: "/api/sync", cookie: se.bob, headers: inRed}, 200, nil)
	for _, kind := range []string{"codex", "opencode"} {
		st, err := se.store.HarnessSyncStatus(t.Context(), se.machine, kind)
		if mustValue(t, st, err).LastFullSyncAt != nil {
			t.Fatalf("Red sync touched %s on Alice's machine", kind)
		}
	}
}
