package coordinator

import (
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/rollout"
)

// Teams v1 servers compose dependents' handoffs and briefs from the
// projected result; legacy servers keep the full accepted snapshot (#897).
func TestComposeHandoffFollowsRollout(t *testing.T) {
	link, path := "http://127.0.0.1:3773/env/s-1", "/home/alice/wt/x"
	session := db.SessionRef{ConnectionID: 3, ExternalSessionID: "s-1"}
	a := db.Acceptance{ID: 1, TaskID: 2, Evidence: db.AcceptedEvidence{TaskID: 2, Title: "t", Session: &session, SessionLink: &link, WorktreePath: &path}}
	legacy := (&Service{}).composeHandoff(a, 4000)
	if !strings.Contains(legacy, link) || !strings.Contains(legacy, "Worktree: "+path) {
		t.Fatalf("legacy handoff changed: %s", legacy)
	}
	teams := (&Service{teams: rollout.EnableTeams()}).composeHandoff(a, 4000)
	if strings.Contains(teams, link) || strings.Contains(teams, path) || strings.Contains(teams, "s-1") {
		t.Fatalf("Teams handoff leaks session content: %s", teams)
	}
}
