package api_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/machine"
	"github.com/flexdinesh/stage/server/internal/t3"
)

// Published results (#901): on a Teams v1 server a done report publishes
// a structured result (summary, safe links, PR, commit) and its reported branch (ADR 0039) to everyone who
// sees the task, while the live session, final reply, local paths and
// reporter stay the initiator's.

// Private sentinels a report or session carries; none may reach anyone but
// the initiator.
const (
	resWorktree    = "/home/bob/SENTINEL-WORKTREE"
	resReporter    = "SENTINEL-REPORTER"
	resReporterURL = "https://harness.example.com/SENTINEL-REPORTER-URL"
	resLoopback    = "http://127.0.0.1:3773/SENTINEL-LOOPBACK"
	resToken       = "https://deploy.example.com/x?token=SENTINEL-TOKEN"
	resCred        = "https://SENTINEL-CRED:pw@docs.example.com/a"

	resSummary = "Shipped: SHARED-SUMMARY-901"
	resCI      = "https://ci.example.com/runs/1"
	resPR      = "https://github.com/o/r/pull/9"
	resBranch  = "feat/shared-901"
)

var resSentinels = []string{liveReply, liveTitle, resWorktree, resReporter, resReporterURL, "SENTINEL-LOOPBACK", "SENTINEL-TOKEN", "SENTINEL-CRED"}

type resultEnv struct {
	*startEnv
	ada string // Red's admin: in another team
}

func newResultEnv(t *testing.T) *resultEnv {
	t.Helper()
	re := &resultEnv{startEnv: newStartEnv(t)}
	var red struct{ ID int64 }
	re.do(t, call{method: "POST", path: "/api/admin/teams", body: `{"name":"Red"}`, cookie: re.owner}, 201, &red)
	re.ada = re.member(t, re.owner, fmt.Sprintf("/api/admin/teams/%d/first-admin-invitations", red.ID), "ada@example.test", "").Token.Reveal()
	return re
}

func (re *resultEnv) token(t *testing.T, cookie string) string {
	t.Helper()
	var cred struct{ Token string }
	re.do(t, call{method: "POST", path: "/api/account/agent-credential", body: fmt.Sprintf(`{"teamId":%d}`, re.def), cookie: cookie}, 200, &cred)
	return cred.Token
}

// report posts body as the agent of cookie from session conn:thread.
func (re *resultEnv) report(t *testing.T, cookie string, conn int64, thread string, id int64, body string) map[string]any {
	t.Helper()
	return re.do(t, call{method: "POST", path: fmt.Sprintf("/api/tasks/%d/report", id), body: body, bearer: re.token(t, cookie),
		headers: [][2]string{{agentctx.CallerHeader, fmt.Sprintf("%d:%s", conn, thread)}}}, 200, nil)
}

// fullReport is a done report naming every field, private ones included;
// sessionLink is the session's own URL under a misleading label.
func fullReport(requestID, sessionLink string) string {
	b, _ := json.Marshal(map[string]any{
		"state": "completed", "summary": resSummary, "requestId": requestID, "prUrl": resPR, "commit": "ABCDEF1234",
		"worktree": resWorktree, "branch": resBranch,
		"links": []map[string]string{
			{"label": "CI", "url": resCI}, {"label": "PR", "url": sessionLink}, {"label": "PR", "url": resLoopback},
			{"label": "Deploy", "url": resToken}, {"label": "Docs", "url": resCred},
		},
		"reporter": map[string]string{"label": resReporter, "harness": "t3", "url": resReporterURL},
	})
	return string(b)
}

// sessionLink is the initiator's view of task id's session web link.
func (re *resultEnv) sessionLink(t *testing.T, id int64) string {
	t.Helper()
	got := re.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", id), cookie: re.bob}, 200, nil)
	links, _ := got["links"].(map[string]any)
	web, _ := links["web"].(string)
	if web == "" {
		t.Fatalf("initiator has no session link: %v", got["links"])
	}
	return web
}

// wantResult asserts r is a published result with exactly these fields.
func wantResult(t *testing.T, label string, r any, summary string, links []string, pr, commit string) {
	t.Helper()
	m, ok := r.(map[string]any)
	if !ok {
		t.Fatalf("%s: result = %v", label, r)
	}
	keys := []string{"publishedAt", "source"}
	if m["summary"] != nil || summary != "" {
		keys = append(keys, "summary")
		if m["summary"] != summary {
			t.Fatalf("%s: summary %v, want %q", label, m["summary"], summary)
		}
	}
	if len(links) > 0 {
		keys = append(keys, "links")
		var got []string
		for _, l := range m["links"].([]any) {
			got = append(got, l.(map[string]any)["url"].(string))
		}
		if !slices.Equal(got, links) {
			t.Fatalf("%s: links %v, want %v", label, got, links)
		}
	}
	if pr != "" {
		keys = append(keys, "prUrl")
		if m["prUrl"] != pr {
			t.Fatalf("%s: prUrl %v", label, m["prUrl"])
		}
	}
	if commit != "" {
		keys = append(keys, "commit")
		if m["commit"] != commit {
			t.Fatalf("%s: commit %v", label, m["commit"])
		}
	}
	slices.Sort(keys)
	if got := sortedKeys(m); got != strings.Join(keys, ",") {
		t.Fatalf("%s: result fields %s, want %s: %v", label, got, strings.Join(keys, ","), m)
	}
}

func publications(t *testing.T, id int64) int {
	t.Helper()
	var n int
	if err := testDB.Pool.QueryRowContext(t.Context(), `SELECT count(*) FROM task_publications WHERE task_id=$1`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func latestAcceptance(t *testing.T, detail map[string]any) map[string]any {
	t.Helper()
	list, _ := detail["acceptances"].([]any)
	if len(list) == 0 {
		t.Fatalf("no acceptances: %v", detail["acceptances"])
	}
	return list[0].(map[string]any)
}

// Bob runs Alice's team task and his agent reports it done: everyone in
// the team reads the shared result; Bob alone reads the session; another
// team sees nothing.
func TestTeamsResultPublishedToAudience(t *testing.T) {
	re := newResultEnv(t)
	id := re.task(t, re.alice, dbtest.T3Connection, re.ws, "")
	tree := re.do(t, call{method: "POST", path: "/api/trees", cookie: re.alice,
		body: fmt.Sprintf(`{"title":"results","tasks":[{"taskId":%d}]}`, id)}, 201, nil)
	thread := re.liveRun(t, re.bob, id)
	link := re.sessionLink(t, id)
	re.report(t, re.bob, dbtest.T3Connection, thread, id, fullReport("r1", link))
	sentinels := append(slices.Clone(resSentinels), thread, link)
	taskPath := fmt.Sprintf("/api/tasks/%d", id)

	bob := re.do(t, call{method: "GET", path: taskPath, cookie: re.bob}, 200, nil)
	if bob["status"] != "completed" {
		t.Fatalf("status = %v", bob["status"])
	}
	wantResult(t, "initiator", bob["result"], resSummary, []string{resCI}, resPR, "abcdef1234")
	if text := liveText(t, re.do(t, call{method: "GET", path: taskPath + "/journal?kind=all", cookie: re.bob}, 200, nil)); !strings.Contains(text, thread) {
		t.Fatalf("initiator's journal lost its session refs: %s", text)
	}
	if text := liveText(t, bob); !strings.Contains(text, liveReply) || !strings.Contains(text, resWorktree) {
		t.Fatalf("initiator misses the live reply or the original snapshot: %s", text)
	}

	for _, who := range []struct{ name, cookie string }{{"alice", re.alice}, {"carol", re.carol}, {"admin", re.owner}} {
		got := re.do(t, call{method: "GET", path: taskPath, cookie: who.cookie}, 200, nil)
		wantResult(t, who.name+" task", got["result"], resSummary, []string{resCI}, resPR, "abcdef1234")
		a := latestAcceptance(t, got)
		wantResult(t, who.name+" acceptance", a["result"], resSummary, []string{resCI}, resPR, "abcdef1234")
		if e := a["evidence"].(map[string]any); e["branch"] != nil || e["reporter"] != nil || e["worktreePath"] != nil {
			t.Fatalf("%s evidence = %v", who.name, e)
		}
		noLive(t, who.name+" task", liveText(t, got), sentinels...)

		row := re.listed(t, call{cookie: who.cookie}, id)
		wantResult(t, who.name+" list", row["result"], resSummary, []string{resCI}, resPR, "abcdef1234")
		noLive(t, who.name+" list", liveText(t, row), sentinels...)

		tr := re.do(t, call{method: "GET", path: fmt.Sprintf("/api/trees/%v", tree["id"]), cookie: who.cookie}, 200, nil)
		wantResult(t, who.name+" tree", tr["tasks"].([]any)[0].(map[string]any)["result"], resSummary, []string{resCI}, resPR, "abcdef1234")
		noLive(t, who.name+" tree", liveText(t, tr), sentinels...)

		p := re.do(t, call{method: "GET", path: taskPath + "/completion-preview", cookie: who.cookie}, 200, nil)
		wantResult(t, who.name+" preview", p["result"], resSummary, []string{resCI}, resPR, "abcdef1234")
		noLive(t, who.name+" preview", liveText(t, p), sentinels...)

		// Journal reads and search drop the launched session's refs
		// (source and cause sessions) and carry no private sentinel.
		for _, j := range []string{taskPath + "/journal?kind=all", taskPath + "/journal?q=SENTINEL", fmt.Sprintf("/api/trees/%v/journal?kind=all", tree["id"])} {
			noLive(t, who.name+" "+j, liveText(t, re.do(t, call{method: "GET", path: j, cookie: who.cookie}, 200, nil)), sentinels...)
		}
	}
	// Another team: absent.
	re.do(t, call{method: "GET", path: taskPath, cookie: re.ada}, 404, nil)
	var list struct{ Tasks []map[string]any }
	re.do(t, call{method: "GET", path: "/api/tasks?finished=all", cookie: re.ada}, 200, &list)
	if len(list.Tasks) != 0 {
		t.Fatalf("other team lists %v", list.Tasks)
	}
}

// Bob's private work: only Bob reads its result.
func TestTeamsResultPrivateWork(t *testing.T) {
	re := newResultEnv(t)
	id := re.task(t, re.bob, dbtest.T3Connection, re.ws, `,"visibility":"private"`)
	thread := re.liveRun(t, re.bob, id)
	re.report(t, re.bob, dbtest.T3Connection, thread, id, fullReport("p1", re.sessionLink(t, id)))
	got := re.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", id), cookie: re.bob}, 200, nil)
	wantResult(t, "owner", got["result"], resSummary, []string{resCI}, resPR, "abcdef1234")
	for _, cookie := range []string{re.alice, re.carol, re.owner, re.ada} {
		re.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", id), cookie: cookie}, 404, nil)
		re.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d/completion-preview", id), cookie: cookie}, 404, nil)
	}
}

// Review required holds the agent's report: its result is published to
// the team at once, but the task is not accepted and its dependent stays.
func TestTeamsResultHeldForReview(t *testing.T) {
	re := newResultEnv(t)
	id := re.task(t, re.alice, dbtest.T3Connection, re.ws, `,"review":"required"`)
	dep := re.task(t, re.alice, dbtest.T3Connection, re.ws, fmt.Sprintf(`,"needs":[%d]`, id))
	thread := re.liveRun(t, re.bob, id)
	launches := re.launches()
	if got := re.report(t, re.bob, dbtest.T3Connection, thread, id, fullReport("h1", re.sessionLink(t, id))); got["reviewRequired"] != true {
		t.Fatalf("report = %v", got)
	}
	got := re.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", id), cookie: re.carol}, 200, nil)
	wantResult(t, "held", got["result"], resSummary, []string{resCI}, resPR, "abcdef1234")
	if got["acceptanceId"] != nil || got["status"] == "completed" || len(got["acceptances"].([]any)) != 0 {
		t.Fatalf("held task accepted: %v %v", got["status"], got["acceptances"])
	}
	d := re.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", dep), cookie: re.carol}, 200, nil)
	if d["state"] != "backlog" || re.launches() != launches {
		t.Fatalf("dependent released: %v launches %d->%d", d["state"], launches, re.launches())
	}
}

// Metadata is optional and never invented: a summary alone stays alone,
// and unsafe links, a non-URL PR and a non-commit are omitted.
func TestTeamsResultMissingMetadata(t *testing.T) {
	re := newResultEnv(t)
	for _, c := range []struct{ name, body string }{
		{"summary only", `{"state":"completed","summary":"only summary","requestId":"m1"}`},
		{"unsafe only", fmt.Sprintf(`{"state":"completed","summary":"only summary","requestId":"m2","prUrl":"file:///home/bob/pr","commit":"not-a-sha",
			"links":[{"label":"Session","url":%q},{"label":"Deploy","url":%q},{"label":"Docs","url":%q},{"label":"/home/bob/x","url":"https://ok.example.com/"}]}`, resLoopback, resToken, resCred)},
	} {
		id := re.task(t, re.alice, dbtest.T3Connection, re.ws, "")
		thread := re.liveRun(t, re.bob, id)
		re.report(t, re.bob, dbtest.T3Connection, thread, id, c.body)
		got := re.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", id), cookie: re.carol}, 200, nil)
		wantResult(t, c.name, got["result"], "only summary", nil, "", "")
		wantResult(t, c.name+" acceptance", latestAcceptance(t, got)["result"], "only summary", nil, "", "")
		noLive(t, c.name, liveText(t, got), resSentinels...)
	}
}

// Replays publish once; a late report replaces the result, keeping the
// recorded pull request and links it leaves out, and its acceptance pins the
// new one; a manual acceptance after reopen pins the
// current publication.
func TestTeamsResultReplayReplaceReopen(t *testing.T) {
	re := newResultEnv(t)
	id := re.task(t, re.alice, dbtest.T3Connection, re.ws, "")
	thread := re.liveRun(t, re.bob, id)
	body := fullReport("r1", re.sessionLink(t, id))
	re.report(t, re.bob, dbtest.T3Connection, thread, id, body)
	path := fmt.Sprintf("/api/tasks/%d", id)
	first := re.do(t, call{method: "GET", path: path, cookie: re.carol}, 200, nil)["result"].(map[string]any)
	if replay := re.report(t, re.bob, dbtest.T3Connection, thread, id, body); replay["task"] == nil {
		t.Fatalf("replay = %v", replay)
	}
	again := re.do(t, call{method: "GET", path: path, cookie: re.carol}, 200, nil)
	if publications(t, id) != 1 || again["result"].(map[string]any)["publishedAt"] != first["publishedAt"] || len(again["acceptances"].([]any)) != 1 {
		t.Fatalf("replay published again: %d %v", publications(t, id), again["result"])
	}

	re.report(t, re.bob, dbtest.T3Connection, thread, id, `{"state":"completed","summary":"Replaced result","requestId":"r2","commit":"1234567"}`)
	got := re.do(t, call{method: "GET", path: path, cookie: re.carol}, 200, nil)
	wantResult(t, "replaced", got["result"], "Replaced result", []string{resCI}, resPR, "1234567")
	if n := len(got["acceptances"].([]any)); n != 2 || publications(t, id) != 2 {
		t.Fatalf("acceptances %d publications %d", n, publications(t, id))
	}
	wantResult(t, "replaced acceptance", latestAcceptance(t, got)["result"], "Replaced result", []string{resCI}, resPR, "1234567")
	wantResult(t, "earlier acceptance", got["acceptances"].([]any)[1].(map[string]any)["result"], resSummary, []string{resCI}, resPR, "abcdef1234")

	re.do(t, call{method: "POST", path: path + "/reopen", body: `{"requestId":"re-1"}`, cookie: re.bob}, 200, nil)
	var p struct {
		Revision        int64
		EvidenceVersion string
	}
	re.do(t, call{method: "GET", path: path + "/completion-preview", cookie: re.carol}, 200, &p)
	re.do(t, call{method: "POST", path: path + "/complete", cookie: re.carol,
		body: fmt.Sprintf(`{"requestId":"accept-1","revision":%d,"evidenceVersion":%q}`, p.Revision, p.EvidenceVersion)}, 200, nil)
	got = re.do(t, call{method: "GET", path: path, cookie: re.carol}, 200, nil)
	if n := len(got["acceptances"].([]any)); n != 3 || publications(t, id) != 2 {
		t.Fatalf("manual acceptance: acceptances %d publications %d", n, publications(t, id))
	}
	wantResult(t, "manual acceptance", latestAcceptance(t, got)["result"], "Replaced result", []string{resCI}, resPR, "1234567")
}

// A dependent launched after the source's harness is gone gets the shared
// result only, and a retry rebuilds it from the frozen acceptance instead
// of replaying cached text (which stays stored as it was).
func TestTeamsResultDependentAfterHarnessOffline(t *testing.T) {
	re := newResultEnv(t)
	// The source runs on the sibling connection, whose harness goes away.
	ext := re.fake.AddProject("Sibling", re.sibRoot)
	if _, err := re.store.RefreshWorkspaces(t.Context(), re.sibling, []execution.WorkspaceInfo{{ID: ext.ID, Title: "Sibling", WorkspaceRoot: re.sibRoot}}); err != nil {
		t.Fatal(err)
	}
	src := re.task(t, re.alice, re.sibling, db.WorkspaceID(re.sibling, ext.ID, re.sibRoot), "")
	dep := re.task(t, re.alice, dbtest.T3Connection, re.ws, fmt.Sprintf(`,"needs":[%d]`, src))
	thread := re.liveRun(t, re.bob, src)
	link := resLoopback + "/" + thread
	re.report(t, re.bob, re.sibling, thread, src, fullReport("d1", link))
	if got := re.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", src), cookie: re.bob}, 200, nil); got["status"] != "completed" {
		t.Fatalf("source status %v", got["status"])
	}
	m, _ := re.engine.Connections.Machines().Get(db.LocalMachine)
	m.(*machine.Local).Retired(re.sibling)

	sentinels := append(slices.Clone(resSentinels), thread, link, "Harness session", "Worktree", "Reported by", "SENTINEL-CACHED")
	wantShared := func(label, text string) {
		t.Helper()
		for _, want := range []string{resSummary, resPR, "Commit: abcdef1234", "Branch: " + resBranch, "- CI: " + resCI, fmt.Sprintf("(task #%d)", src)} {
			if !strings.Contains(text, want) {
				t.Fatalf("%s misses %q: %s", label, want, text)
			}
		}
		noLive(t, label, text, sentinels...)
	}
	re.t3.lostLaunches.Store(2) // the launch and its same-id retry lose the response
	re.do(t, call{method: "POST", path: startPath(dep), cookie: re.bob}, 502, nil)
	wantShared("first prompt", re.fake.Launched[len(re.fake.Launched)-1].Message)

	// Cached text from before publications carries session content.
	if _, err := testDB.Pool.ExecContext(t.Context(), `UPDATE task_handoffs SET text = text || 'SENTINEL-CACHED ' || $2 WHERE task_id=$1`, dep, link); err != nil {
		t.Fatal(err)
	}
	re.do(t, call{method: "POST", path: startPath(dep), cookie: re.bob}, 200, nil)
	wantShared("retry prompt", re.fake.Launched[len(re.fake.Launched)-1].Message)
	for _, cookie := range []string{re.bob, re.carol} {
		var d handoffTask
		re.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", dep), cookie: cookie}, 200, &d)
		h := d.one(t)
		if h == nil || h.Attempt != 1 || d.LaunchAttempt != 1 {
			t.Fatalf("retry is not the same attempt: %+v", d.CurrentHandoffs)
		}
		wantShared("displayed handoff", h.Text)
	}
	var stored string
	if err := testDB.Pool.QueryRowContext(t.Context(), `SELECT text FROM task_handoffs WHERE task_id=$1`, dep).Scan(&stored); err != nil || !strings.Contains(stored, "SENTINEL-CACHED") {
		t.Fatalf("stored handoff changed: %q %v", stored, err)
	}
}

// Accepted results captured before publications: a reported snapshot
// shares its summary, a raw (observed) one shares nothing, and the stored
// bytes stay as they were for the initiator.
func TestTeamsResultHistoricalSnapshots(t *testing.T) {
	re := newResultEnv(t)
	seed := func(evidence string) (int64, string) {
		t.Helper()
		id := re.task(t, re.alice, dbtest.T3Connection, re.ws, "")
		thread := re.liveRun(t, re.bob, id)
		evidence = strings.ReplaceAll(strings.ReplaceAll(evidence, "TASK", fmt.Sprint(id)), "THREAD", thread)
		var aid int64
		if err := testDB.Pool.QueryRowContext(t.Context(), `INSERT INTO task_acceptances(task_id, provenance, evidence) VALUES($1, 'user', $2) RETURNING id`, id, evidence).Scan(&aid); err != nil {
			t.Fatal(err)
		}
		if _, err := testDB.Pool.ExecContext(t.Context(), `UPDATE tasks SET acceptance_id=$2, acceptance_revision=1 WHERE id=$1`, id, aid); err != nil {
			t.Fatal(err)
		}
		return id, evidence
	}
	session := fmt.Sprintf(`"session":{"connectionId":%d,"externalSessionId":"THREAD"}`, dbtest.T3Connection)
	raw, rawEvidence := seed(`{"taskId":TASK,"title":"t",` + session + `,"reply":"SENTINEL-HIST-REPLY","sessionLink":"http://127.0.0.1:3773/THREAD","worktreePath":"/home/SENTINEL-HIST-WT","branch":"SENTINEL-HIST-BRANCH"}`)
	reported, _ := seed(`{"taskId":TASK,"title":"t",` + session + `,"reply":"Historical shared summary","reportedBy":"agent","worktreePath":"/home/SENTINEL-HIST-WT","prUrl":"https://github.com/o/r/pull/1",` +
		`"links":[{"label":"CI","url":"https://ci.example.com/h"},{"label":"PR","url":"http://127.0.0.1:3773/SENTINEL-HIST-LINK"}],"reporter":{"label":"SENTINEL-HIST-REPORTER","harness":"t3","url":"https://h.example.com/SENTINEL-HIST-RURL"}}`)
	hist := []string{"SENTINEL-HIST-REPLY", "SENTINEL-HIST-WT", "SENTINEL-HIST-BRANCH", "SENTINEL-HIST-LINK", "SENTINEL-HIST-REPORTER", "SENTINEL-HIST-RURL"}
	for _, cookie := range []string{re.carol, re.alice, re.owner} {
		got := re.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", raw), cookie: cookie}, 200, nil)
		a := latestAcceptance(t, got)
		if _, ok := a["result"]; ok || a["evidence"].(map[string]any)["reply"] != nil || got["result"] != nil {
			t.Fatalf("raw snapshot shared: %v", a)
		}
		noLive(t, "raw snapshot", liveText(t, got), hist...)
		got = re.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", reported), cookie: cookie}, 200, nil)
		a = latestAcceptance(t, got)
		wantResult(t, "reported snapshot", a["result"], "Historical shared summary", []string{"https://ci.example.com/h"}, "https://github.com/o/r/pull/1", "")
		if a["result"].(map[string]any)["source"] != db.ResultSnapshot {
			t.Fatalf("source = %v", a["result"])
		}
		noLive(t, "reported snapshot", liveText(t, got), hist...)
	}
	bob := latestAcceptance(t, re.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", raw), cookie: re.bob}, 200, nil))
	if e := bob["evidence"].(map[string]any); e["reply"] != "SENTINEL-HIST-REPLY" || e["worktreePath"] != "/home/SENTINEL-HIST-WT" {
		t.Fatalf("initiator evidence = %v", e)
	}
	var stored string
	if err := testDB.Pool.QueryRowContext(t.Context(), `SELECT evidence FROM task_acceptances WHERE task_id=$1`, raw).Scan(&stored); err != nil || stored != rawEvidence {
		t.Fatalf("stored snapshot changed: %q %v", stored, err)
	}
	if publications(t, raw)+publications(t, reported) != 0 {
		t.Fatal("historical reads published")
	}
}

// A declared harness's observed result publishes (sanitized); a harness
// that does not declare results is refused; a report then decides the
// attempt's result and later observations do not overwrite it.
func TestTeamsResultObserved(t *testing.T) {
	re := newResultEnv(t)
	ctx := t.Context()
	id := re.task(t, re.alice, dbtest.T3Connection, re.ws, "")
	got := re.do(t, call{method: "POST", path: startPath(id), cookie: re.bob}, 200, nil)
	thread := got["externalSessionId"].(string)
	link := re.sessionLink(t, id)
	ref := db.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: thread}
	observe := func(r execution.Result) {
		t.Helper()
		o, err := re.store.Observation(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		o.UpdatedAt = time.Now().UTC().Add(time.Second)
		o.Result = &r
		if err := re.engine.Coordinator.CheckObservation(t3.Kind, o); err == nil || !strings.Contains(err.Error(), "did not declare results") {
			t.Fatalf("undeclared result accepted: %v", err)
		}
		if err := re.store.WriteUnit(ctx, func(tx *db.Store) error {
			if err := tx.LockObservationConnection(ctx, dbtest.T3Connection); err != nil {
				return err
			}
			task, err := tx.GetTask(ctx, id)
			if err != nil {
				return err
			}
			_, _, err = re.engine.Coordinator.ApplyObservation(db.ObservedWork(ctx, ref, db.LocalMachine), tx, task, o, o.UpdatedAt, time.Now().UTC())
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	observe(execution.Result{Summary: "Observed shared", PRURL: resPR, Commit: "ABCDEF1",
		Links: []execution.ResultLink{{Label: "CI", URL: resCI}, {Label: "Session", URL: link}, {Label: "Token", URL: resToken}}})
	row := re.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", id), cookie: re.carol}, 200, nil)
	wantResult(t, "observed", row["result"], "Observed shared", []string{resCI}, resPR, "abcdef1")
	if src := row["result"].(map[string]any)["source"]; src != "observation" {
		t.Fatalf("source = %v", src)
	}
	observe(execution.Result{}) // empty: nothing to publish
	if publications(t, id) != 1 {
		t.Fatalf("empty result published: %d", publications(t, id))
	}

	if err := re.fake.SetStatus(thread, t3.StatusCompleted); err != nil {
		t.Fatal(err)
	}
	if err := re.engine.Observe.PollActive(ctx); err != nil {
		t.Fatal(err)
	}
	re.report(t, re.bob, dbtest.T3Connection, thread, id, `{"state":"completed","summary":"Reported shared","requestId":"o1"}`)
	observe(execution.Result{Summary: "Observed later"})
	row = re.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", id), cookie: re.carol}, 200, nil)
	wantResult(t, "report decides", row["result"], "Reported shared", nil, "", "")
	wantResult(t, "pinned", latestAcceptance(t, row)["result"], "Reported shared", nil, "", "")
}

// Personal mode follows the Teams path (#911): a report publishes its
// shareable result, and a dependent's handoff carries that result, never
// the session, worktree or reporter.
func TestPersonalResultShared(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/personal-results")
	a := e.task(p.ID, "A", map[string]any{"start": true})
	thread := *a.ExternalSessionID
	_ = e.fake.SetThread(thread, func(d *t3.ThreadDetail) { d.WorktreePath = "/w/wt-personal" })
	_ = e.fake.SetStatus(thread, t3.StatusCompleted)
	e.poll()
	body := map[string]any{"state": "completed", "summary": "Personal summary", "requestId": "l1", "prUrl": resPR,
		"links": []map[string]string{{"label": "CI", "url": resCI}}}
	if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/report", a.ID), map[string]string{agentctx.CallerHeader: "1:" + thread}, body, nil); rec.Code != 200 {
		t.Fatalf("report: %d %s", rec.Code, rec.Body)
	}
	var got map[string]any
	e.must("GET", taskPath(a.ID), nil, 200, &got)
	if got["status"] != "completed" {
		t.Fatalf("status %v", got["status"])
	}
	wantResult(t, "task", got["result"], "Personal summary", []string{resCI}, resPR, "")
	wantResult(t, "acceptance", latestAcceptance(t, got)["result"], "Personal summary", []string{resCI}, resPR, "")
	if publications(t, a.ID) != 1 {
		t.Fatalf("publications = %d", publications(t, a.ID))
	}
	b := e.task(p.ID, "B", map[string]any{"needs": []int64{a.ID}})
	e.must("POST", fmt.Sprintf("/api/tasks/%d/start", b.ID), nil, 200, nil)
	msg := e.lastMessage()
	for _, want := range []string{"Shared summary:\nPersonal summary", "Pull request: " + resPR, "- CI: " + resCI} {
		if !strings.Contains(msg, want) {
			t.Fatalf("handoff misses %q: %s", want, msg)
		}
	}
	for _, leak := range []string{"Harness session", thread, "/w/wt-personal", "Reported by"} {
		if strings.Contains(msg, leak) {
			t.Fatalf("handoff leaks %q: %s", leak, msg)
		}
	}
}
