package coordinator_test

import (
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/coordinator"
	"github.com/flexdinesh/stage/server/internal/db"
)

func TestReplyCap(t *testing.T) {
	for n, want := range map[int]int{0: 4000, 1: 4000, 2: 4000, 3: 2666, 4: 2000, 5: 1600, 8: 1000, 20: 1000} {
		if got := coordinator.ReplyCap(n); got != want {
			t.Fatalf("replyCap(%d) = %d, want %d", n, got, want)
		}
	}
}

// #897, #901: a dependent's handoff from a projected result
// carries the shared result, never its session, session link, worktree
// path, branch, an observed (unreported) reply or the reporter.
func TestComposeResultHandoff(t *testing.T) {
	session := db.SessionRef{ConnectionID: 3, ExternalSessionID: "session-secret"}
	link, path, observed, run := "http://127.0.0.1:3773/env/session-secret", "/home/alice/wt/secret", "observed secret reply", "r1"
	branch, commit, pr := "feat/x", "abc1234", "https://github.com/o/r/pull/9"
	at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	a := db.Acceptance{ID: 7, TaskID: 12, AcceptedAt: at, CapturedAt: at, Provenance: "user", Note: "Reviewed", Evidence: db.AcceptedEvidence{
		TaskID: 12, Title: "Build API", Session: &session, ExternalSessionID: &session.ExternalSessionID, SessionLink: &link, WorktreePath: &path,
		RunID: &run, ReplyRunID: &run, Reply: &observed, Branch: &branch, Commit: &commit, PRURL: &pr, JournalThroughID: 99,
		Links:    []db.ReportLink{{Label: "CI", URL: "https://ci.example/1"}},
		Reporter: &db.Reporter{Label: "agent", Harness: "codex", URL: "https://harness.example/secret-run"}}}
	got := coordinator.ComposeResultHandoff(db.ProjectResult(a), 4000)
	for _, want := range []string{"task #12", "Accepted result #7", "entry #99", "Commit: abc1234\n", "Pull request: " + pr, "- CI: https://ci.example/1", "Shared summary: none.", "User acceptance note:\nReviewed"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q: %s", want, got)
		}
	}
	for _, leak := range []string{"secret", "Harness session", "Worktree", "127.0.0.1", "feat/x", "codex", "Reported by"} {
		if strings.Contains(got, leak) {
			t.Fatalf("leaks %q: %s", leak, got)
		}
	}
	summary, by := "Shipped it", "agent"
	a.Evidence.Reply, a.Evidence.ReportedBy = &summary, &by
	if got := coordinator.ComposeResultHandoff(db.ProjectResult(a), 4); !strings.Contains(got, "Shared summary:\nShip\n[Summary truncated") {
		t.Fatal(got)
	}
}
