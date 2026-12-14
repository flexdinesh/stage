package api_test

import (
	"fmt"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/rollout"
)

// automation is a schedule's automation field as c's caller reads it.
func (se *startEnv) automation(t *testing.T, c call, id int64) map[string]any {
	t.Helper()
	c.method, c.path = "GET", fmt.Sprintf("/api/schedules/%d", id)
	got, _ := se.do(t, c, 200, nil)["automation"].(map[string]any)
	return got
}

// Automation pause and resume over the API (#899): an edit by a member
// without Start pauses the schedule; only a member with Start resumes it,
// at the current revision.
func TestTeamsAutomationScheduleResume(t *testing.T) {
	se := newStartEnv(t)
	bob, carol := call{cookie: se.bob}, call{cookie: se.carol}
	var sc struct{ ID int64 }
	se.do(t, call{method: "POST", path: "/api/schedules", cookie: se.bob,
		body: fmt.Sprintf(`{"connectionId":%d,"workspaceId":%q,"title":"nightly","prompt":"p","cron":"0 3 * * *","tz":"UTC"}`, dbtest.T3Connection, se.ws)}, 201, &sc)
	path := fmt.Sprintf("/api/schedules/%d", sc.ID)
	if a := se.automation(t, bob, sc.ID); a == nil || a["state"] != "active" || a["authorizerId"] != float64(se.bobID) {
		t.Fatalf("created automation %v, want active by Bob", a)
	}

	// Carol (no grant) changes the prompt: kept, automation paused.
	se.do(t, call{method: "PATCH", path: path, cookie: se.carol, body: `{"prompt":"changed"}`}, 200, nil)
	a := se.automation(t, carol, sc.ID)
	if a == nil || a["state"] != "paused" || a["reason"] != "confirmation_required" || a["canResume"] != false {
		t.Fatalf("after carol's edit %v, want paused confirmation_required", a)
	}
	revision := a["revision"]
	if b := se.automation(t, bob, sc.ID); b["canResume"] != true {
		t.Fatalf("bob canResume = %v", b["canResume"])
	}

	resume := path + "/resume-automation"
	se.denied(t, call{method: "POST", path: resume, cookie: se.carol, body: fmt.Sprintf(`{"expectedRevision":%v}`, revision)})
	se.do(t, call{method: "POST", path: resume, cookie: se.bob, body: `{}`}, 400, nil)
	stale := se.do(t, call{method: "POST", path: resume, cookie: se.bob, body: fmt.Sprintf(`{"expectedRevision":%v}`, revision.(float64)-1)}, 409, nil)
	if stale["code"] != "automation_revision_changed" {
		t.Fatalf("stale resume code %v", stale["code"])
	}
	resumed := se.do(t, call{method: "POST", path: resume, cookie: se.bob, body: fmt.Sprintf(`{"expectedRevision":%v}`, revision)}, 200, nil)
	if got, _ := resumed["automation"].(map[string]any); got["state"] != "active" || got["authorizerId"] != float64(se.bobID) || got["approvedRevision"] != revision {
		t.Fatalf("resumed automation %v", got)
	}

	// Run now needs the requester's Start: nothing is spawned for Carol.
	se.denied(t, call{method: "POST", path: path + "/run", cookie: se.carol})
	if n := se.launches(); n != 0 {
		t.Fatalf("launches = %d", n)
	}
}

// Legacy servers have no automation field or resume route.
func TestTeamsAutomationLegacyUnchanged(t *testing.T) {
	te := newTeamsEnv(t, rollout.Teams{})
	owner := te.owner.Token.Reveal()
	root := "/w/legacy"
	ext := te.fake.AddProject("Legacy", root)
	if _, err := te.store.RefreshWorkspaces(t.Context(), dbtest.T3Connection, []execution.WorkspaceInfo{{ID: ext.ID, Title: "Legacy", WorkspaceRoot: root}}); err != nil {
		t.Fatal(err)
	}
	sc := te.do(t, call{method: "POST", path: "/api/schedules", cookie: owner,
		body: fmt.Sprintf(`{"connectionId":%d,"workspaceId":%q,"title":"nightly","prompt":"p","cron":"0 3 * * *","tz":"UTC"}`, dbtest.T3Connection, db.WorkspaceID(dbtest.T3Connection, ext.ID, root))}, 201, nil)
	if _, ok := sc["automation"]; ok {
		t.Fatalf("legacy schedule has automation: %v", sc)
	}
	te.do(t, call{method: "POST", path: fmt.Sprintf("/api/schedules/%d/resume-automation", int64(sc["id"].(float64))), cookie: owner, body: `{"expectedRevision":0}`}, 404, nil)
}
