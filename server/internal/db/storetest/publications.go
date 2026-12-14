package storetest

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Published results (#901, docs/storage.md "Published results").

func init() {
	register("PublishedResultFromReport", casePublishedResultFromReport)
	register("PublishedResultHeldAndReplaced", casePublishedResultHeldAndReplaced)
	register("PublishedResultObservation", casePublishedResultObservation)
}

// Private sentinels a published result must never carry.
const (
	sentinelSession     = "https://harness.example/session/sentinel-session"
	sentinelWorktree    = "/home/alice/wt/sentinel-worktree"
	sentinelBranch      = "sentinel-branch"
	sentinelReporter    = "sentinel-reporter"
	sentinelReporterURL = "https://harness.example/run/sentinel-reporter-url"
)

func latestResult(t *testing.T, s *db.Store, ctx context.Context, id int64) *db.PublishedResult {
	t.Helper()
	got, err := s.LatestResults(ctx, []int64{id})
	if err != nil {
		t.Fatal(err)
	}
	return got[id]
}

func noSentinels(t *testing.T, what string, v any) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"sentinel", "127.0.0.1", "secret-token", "alice:pw"} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("%s leaks %q: %s", what, leak, raw)
		}
	}
}

// casePublishedResultFromReport: on Teams a done report publishes only its
// sanitized shareable metadata; the acceptance pins it and keeps its own
// evidence bytes; a replay or an identical retry publishes nothing new; a
// legacy server publishes nothing; failed and superseded reports never
// publish.
func casePublishedResultFromReport(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-publish")
	conn := s.ActiveID(db.LocalMachine, "t3")
	task := mustTask(t, s, ctx, p.ID, "work", nil)
	launch(t, s, ctx, task.ID, "own-session", db.StateRunning)
	own := db.SessionRef{ConnectionID: conn, ExternalSessionID: "own-session"}
	now := time.Now().UTC()
	if err := s.PutObservationAt(ctx, execution.Observation{Session: own, Project: "proj-publish", State: "running", Active: true,
		Links: execution.Links{Web: sentinelSession}, Directory: sentinelWorktree, Branch: sentinelBranch, CreatedAt: now, UpdatedAt: now,
		Reply: &execution.Reply{Text: "sentinel observed reply", UpdatedAt: now}}, now); err != nil {
		t.Fatal(err)
	}
	in := done("  Shipped the API.  ", "pub-1")
	in.PRURL, in.Commit = ptr("https://github.com/o/r/pull/9"), ptr(" ABC1234 ")
	in.Branch, in.Worktree = ptr(sentinelBranch), ptr(sentinelWorktree)
	in.Reporter = &db.Reporter{Label: sentinelReporter, Harness: "T3 Code", URL: sentinelReporterURL}
	in.Links = []db.ReportLink{
		{Label: "CI", URL: "https://ci.example/run/1"},
		{Label: "PR", URL: sentinelSession + "/thread"},         // a misleading label on the session URL
		{Label: "Run", URL: sentinelReporterURL},                // the reporter's URL
		{Label: "Local", URL: "http://127.0.0.1:3773/x"},        // loopback
		{Label: "Creds", URL: "https://alice:pw@git.example/r"}, // userinfo
		{Label: "Signed", URL: "https://files.example/a?token=secret-token"},
		{Label: "Shell", URL: "ssh://box.example/deploy"},
		{Label: "http://127.0.0.1/sentinel", URL: "https://docs.example/a"}, // a label naming a URL
	}
	self := asAgent(ctx, &own)
	res, err := s.ReportTaskIn(self, task.ID, in, true)
	if err != nil || res.AcceptanceID == nil {
		t.Fatalf("report %+v %v", res, err)
	}
	got := latestResult(t, s, ctx, task.ID)
	if got == nil || got.Summary == nil || *got.Summary != "Shipped the API." || got.PRURL == nil || *got.PRURL != "https://github.com/o/r/pull/9" ||
		got.Commit == nil || *got.Commit != "abc1234" || len(got.Links) != 1 || got.Links[0] != (db.ReportLink{Label: "CI", URL: "https://ci.example/run/1"}) ||
		got.Source != "report" || got.PublishedAt.IsZero() {
		t.Fatalf("published %+v", got)
	}
	noSentinels(t, "published result", got)

	a := currentAcceptance(t, s, ctx, res.Task)
	if a.Published == nil || a.Published.Revision != 1 {
		t.Fatalf("acceptance pins %+v", a.Published)
	}
	shared := db.SharedResult(a)
	noSentinels(t, "shared result", shared)
	noSentinels(t, "projected result", db.ProjectResult(a))
	if shared == nil || shared.Summary == nil || *shared.Summary != "Shipped the API." {
		t.Fatalf("shared %+v", shared)
	}
	// The accepted snapshot keeps its original evidence.
	if a.Evidence.WorktreePath == nil || *a.Evidence.WorktreePath != sentinelWorktree || a.Evidence.Reporter == nil || a.Evidence.Reporter.Label != sentinelReporter ||
		len(a.Evidence.Links) != len(in.Links) {
		t.Fatalf("evidence changed: %+v", a.Evidence)
	}
	// A replay publishes nothing new.
	if replay, err := s.ReportTaskIn(self, task.ID, in, true); err != nil || !replay.Replayed {
		t.Fatalf("replay %+v %v", replay, err)
	}
	if again := latestResult(t, s, ctx, task.ID); again.PublishedAt != got.PublishedAt {
		t.Fatalf("replay republished: %+v", again)
	}

	// A summary only: the other fields stay absent.
	bare := mustTask(t, s, ctx, p.ID, "bare", nil)
	agent := asAgent(ctx, nil)
	mustClaim(t, s, agent, bare.ID)
	onlyUnsafe := done("Just this.", "bare-1")
	onlyUnsafe.Links = []db.ReportLink{{Label: "Local", URL: "file:///home/alice/x"}}
	onlyUnsafe.Commit = ptr("not-a-sha")
	if _, err := s.ReportTaskIn(agent, bare.ID, onlyUnsafe, true); err != nil {
		t.Fatal(err)
	}
	b := latestResult(t, s, ctx, bare.ID)
	raw, _ := json.Marshal(b)
	if b == nil || b.Summary == nil || b.Links != nil || b.PRURL != nil || b.Commit != nil || strings.Contains(string(raw), "prUrl") || strings.Contains(string(raw), "links") {
		t.Fatalf("summary-only result %s", raw)
	}

	// Failed reports publish nothing.
	failed := mustTask(t, s, ctx, p.ID, "failed", nil)
	mustClaim(t, s, agent, failed.ID)
	if _, err := s.ReportTaskIn(agent, failed.ID, db.ReportInput{State: db.StateFailed, Reason: "tests fail", RequestID: "f-1"}, true); err != nil {
		t.Fatal(err)
	}
	if r := latestResult(t, s, ctx, failed.ID); r != nil {
		t.Fatalf("failed report published %+v", r)
	}

	// A superseded session's report is a note only.
	gone := mustTask(t, s, ctx, p.ID, "superseded", nil)
	launch(t, s, ctx, gone.ID, "old-session", db.StateNeedsInput)
	if _, err := s.DiscardRun(ctx, gone.ID, discard(1), false); err != nil {
		t.Fatal(err)
	}
	old := session("old-session")
	if res, err := s.ReportTaskIn(asAgent(ctx, &old), gone.ID, done("Finished after all.", "late-1"), true); err != nil || !res.Superseded {
		t.Fatalf("superseded %+v %v", res, err)
	}
	if r := latestResult(t, s, ctx, gone.ID); r != nil {
		t.Fatalf("superseded report published %+v", r)
	}

	// A legacy server publishes nothing and pins nothing.
	legacy := mustTask(t, s, ctx, p.ID, "legacy", nil)
	mustClaim(t, s, agent, legacy.ID)
	res, err = s.ReportTask(agent, legacy.ID, done("Shipped.", "legacy-1"))
	if err != nil {
		t.Fatal(err)
	}
	if r := latestResult(t, s, ctx, legacy.ID); r != nil {
		t.Fatalf("legacy published %+v", r)
	}
	if a := currentAcceptance(t, s, ctx, res.Task); a.Published != nil {
		t.Fatalf("legacy acceptance pinned %+v", a.Published)
	}
}

// casePublishedResultHeldAndReplaced: a held review result is published
// without an acceptance or a released dependent; the person's acceptance
// pins it, and a newer publication changes the reviewed version; complete
// false publishes without completing; a late report replaces the result as
// a new revision; reopen then accept pins the newest.
func casePublishedResultHeldAndReplaced(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	agent := asAgent(ctx, nil)
	p := mustProject(t, s, ctx, "proj-publish-held")
	need, err := s.CreateTask(ctx, db.NewTask{ProjectID: p.ID, Title: "need", Prompt: "p", Review: reviewPtr(db.ReviewRequired)})
	if err != nil {
		t.Fatal(err)
	}
	dep := mustTask(t, s, ctx, p.ID, "dependent", nil)
	mustTree(t, s, ctx, "Held", db.RunByAgent, db.TreeMember{TaskID: need.ID}, db.TreeMember{TaskID: dep.ID, Needs: []int64{need.ID}})
	mustClaim(t, s, agent, need.ID)
	res, err := s.ReportTaskIn(agent, need.ID, done("Please review.", "held-1"), true)
	if err != nil || !res.ReviewRequired || res.Task.AcceptanceID != nil {
		t.Fatalf("held %+v %v", res, err)
	}
	if r := latestResult(t, s, ctx, need.ID); r == nil || *r.Summary != "Please review." {
		t.Fatalf("held result not published: %+v", r)
	}
	if got, err := s.GetTask(ctx, dep.ID); err != nil || got.Readiness != nil && *got.Readiness == db.ReadinessReady {
		t.Fatalf("dependent released by a held result: %+v %v", got.Readiness, err)
	}
	preview, err := s.CompletionPreview(ctx, need.ID)
	if err != nil || preview.Result == nil || *preview.Result.Summary != "Please review." {
		t.Fatalf("preview %+v %v", preview.Result, err)
	}
	// A newer publication changes what is reviewed.
	if _, err := s.ReportTaskIn(agent, need.ID, done("Revised.", "held-2"), true); err != nil {
		t.Fatal(err)
	}
	_, err = s.ChangeAcceptance(ctx, need.ID, db.AcceptanceRequest{RequestID: "acc-stale", Revision: preview.Revision, EvidenceVersion: preview.EvidenceVersion}, false)
	wantConflict(t, err, "changed")
	preview, err = s.CompletionPreview(ctx, need.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChangeAcceptance(ctx, need.ID, db.AcceptanceRequest{RequestID: "acc-1", Revision: preview.Revision, EvidenceVersion: preview.EvidenceVersion}, false); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetTask(ctx, need.ID)
	if err != nil {
		t.Fatal(err)
	}
	first := currentAcceptance(t, s, ctx, got)
	if first.Published == nil || *first.Published.Summary != "Revised." {
		t.Fatalf("manual acceptance pins %+v", first.Published)
	}

	// complete=false publishes without completing.
	partial := mustTask(t, s, ctx, p.ID, "partial", nil)
	mustClaim(t, s, agent, partial.ID)
	no := false
	in := done("Halfway.", "partial-1")
	in.Complete = &no
	if res, err := s.ReportTaskIn(agent, partial.ID, in, true); err != nil || res.Task.AcceptanceID != nil {
		t.Fatalf("complete=false %+v %v", res, err)
	}
	if r := latestResult(t, s, ctx, partial.ID); r == nil || *r.Summary != "Halfway." {
		t.Fatalf("complete=false not published: %+v", r)
	}

	// A late report on completed work replaces the result (review optional).
	solo := mustTask(t, s, ctx, p.ID, "solo", nil)
	mustClaim(t, s, agent, solo.ID)
	if _, err := s.ReportTaskIn(agent, solo.ID, done("v1", "solo-1"), true); err != nil {
		t.Fatal(err)
	}
	res, err = s.ReportTaskIn(agent, solo.ID, done("v2", "solo-2"), true)
	if err != nil || !res.Replaced {
		t.Fatalf("late %+v %v", res, err)
	}
	list, err := s.Acceptances(ctx, solo.ID)
	if err != nil || len(list) != 2 || list[0].Published == nil || *list[0].Published.Summary != "v2" || list[1].Published == nil || *list[1].Published.Summary != "v1" {
		t.Fatalf("replaced acceptances %+v %v", list, err)
	}
	// Reopen, then a person accepts: it pins the newest.
	if _, err := s.ChangeAcceptance(ctx, solo.ID, db.AcceptanceRequest{RequestID: "reopen-1"}, true); err != nil {
		t.Fatal(err)
	}
	preview, err = s.CompletionPreview(ctx, solo.ID)
	if err != nil || preview.Result == nil || *preview.Result.Summary != "v2" {
		t.Fatalf("reopened preview %+v %v", preview.Result, err)
	}
	if _, err := s.ChangeAcceptance(ctx, solo.ID, db.AcceptanceRequest{RequestID: "acc-2", Revision: preview.Revision, EvidenceVersion: preview.EvidenceVersion}, false); err != nil {
		t.Fatal(err)
	}
	if list, err = s.Acceptances(ctx, solo.ID); err != nil || len(list) != 3 || list[0].Published == nil || list[0].Published.ID != list[1].Published.ID {
		t.Fatalf("re-accepted %+v %v", list, err)
	}
}

// casePublishedResultObservation: a declared harness's result publishes
// once (retries deduplicate), an empty one publishes nothing, and it never
// overwrites a report of the same attempt.
func casePublishedResultObservation(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-publish-observed")
	task := mustTask(t, s, ctx, p.ID, "observed", nil)
	launch(t, s, ctx, task.ID, "obs-session", db.StateRunning)
	if err := s.PublishObservedResult(ctx, task.ID, execution.Result{Links: []execution.ResultLink{{Label: "Local", URL: "http://localhost:3000"}}}); err != nil {
		t.Fatal(err)
	}
	if r := latestResult(t, s, ctx, task.ID); r != nil {
		t.Fatalf("empty result published %+v", r)
	}
	result := execution.Result{Summary: "Observed done.", Commit: "deadbeef"}
	for range 2 {
		if err := s.PublishObservedResult(ctx, task.ID, result); err != nil {
			t.Fatal(err)
		}
	}
	r := latestResult(t, s, ctx, task.ID)
	if r == nil || r.Source != "observation" || *r.Summary != "Observed done." || *r.Commit != "deadbeef" {
		t.Fatalf("observed %+v", r)
	}
	first := r.PublishedAt
	// A report then decides this attempt; a later observation leaves it.
	own := db.SessionRef{ConnectionID: s.ActiveID(db.LocalMachine, "t3"), ExternalSessionID: "obs-session"}
	if _, err := s.ReportTaskIn(asAgent(ctx, &own), task.ID, done("Reported.", "obs-report"), true); err != nil {
		t.Fatal(err)
	}
	if err := s.PublishObservedResult(ctx, task.ID, execution.Result{Summary: "Observed later."}); err != nil {
		t.Fatal(err)
	}
	r = latestResult(t, s, ctx, task.ID)
	if r == nil || r.Source != "report" || *r.Summary != "Reported." || !r.PublishedAt.After(first) && !r.PublishedAt.Equal(first) {
		t.Fatalf("after report %+v", r)
	}
}
