package task_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/capabilities/task"
	"github.com/flexdinesh/stage/server/internal/capability/captest"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
)

// An agent's own work over MCP and the CLI, through the real REST handler:
// it finds ready work in its scope, claims it against other sessions, records
// where the work lives, reports it once however often it is sent, and hands
// it back or reopens it.
func TestWorkContract(t *testing.T) {
	e := captest.New(t, &testDB)
	e.Workspace("/w/app")
	create := func(title string, extra args) client.Task {
		t.Helper()
		in := args{"project": "1", "title": title, "prompt": "do " + title, "runBy": "agent"}
		for k, v := range extra {
			in[k] = v
		}
		return captest.Tool[client.Task](e, "task_create", in)
	}
	session := func(id string) args {
		return args{"connectionId": dbtest.T3Connection, "externalSessionId": id}
	}
	as := func(id string, command ...string) []string {
		return append(command, "--caller-connection", fmt.Sprint(dbtest.T3Connection), "--caller-session", id)
	}
	reporter := args{"label": "Fix login", "harness": "Claude Desktop", "url": "https://claude.ai/chat/1"}

	// Ready work: a scope is required; a blocked member is not ready.
	solo := create("solo", nil)
	root := create("root", args{"runBy": "stage"})
	member := create("member", args{"runBy": "", "needs": []int64{root.ID}})
	tree := *member.TreeID
	refused(e, t, "task_next", nil, "project")
	next := captest.Tool[task.NextOut](e, "list_ready", args{"project": "1"}) // an old name
	if len(next.Tasks) != 1 || next.Tasks[0].ID != solo.ID {
		t.Fatalf("task_next %+v", next)
	}
	captest.Tool[client.TreeDetail](e, "tree_edit", args{"id": tree, "runBy": "agent"})
	next = captest.Tool[task.NextOut](e, "task_next", args{"treeId": tree, "briefs": true})
	if len(next.Tasks) != 1 || next.Tasks[0].ID != root.ID || !strings.Contains(next.Tasks[0].Brief, fmt.Sprintf(`<stage-ready task="%d">`, root.ID)) {
		t.Fatalf("task_next in a tree %+v", next)
	}
	e.SameJSON("task_next", args{"project": "1"}, "next", "--project", "1")
	e.SameJSON("task_next", args{"project": "all", "limit": 1}, "task", "next", "--all", "--limit", "1")

	// Claims are exclusive to a session unless shared, and name who works.
	taken := captest.Tool[task.ClaimNextOut](e, "task_claim_next", args{"project": "1", "callerSession": session("a"), "reporter": reporter})
	if taken.Task == nil || taken.Task.ID != solo.ID || taken.Task.AgentRun == nil || !taken.Task.AgentRun.Exclusive || !strings.Contains(taken.Brief, "do solo") || !strings.Contains(taken.Brief, "task_report") {
		t.Fatalf("task_claim_next %+v", taken)
	}
	refused(e, t, "task_claim", args{"taskId": solo.ID, "callerSession": session("b")}, "session a")
	refused(e, t, "task_claim", args{"taskId": solo.ID, "exclusive": false, "callerSession": session("b")}, "task_release")
	refused(e, t, "task_claim", args{"taskId": member.ID, "callerSession": session("b")}, "Prerequisites")
	captest.Tool[client.Task](e, "task_attach", args{"taskId": solo.ID, "callerSession": session("sub"), "reporter": args{"label": "tests"}})
	got := captest.StageJSON[task.ClaimNextOut](e, "", "", as("c", "next", "--claim", "--tree", fmt.Sprint(tree), "--as", "runner")...)
	if got.Task == nil || got.Task.ID != root.ID || got.Task.AgentRun.Reporter == nil || got.Task.AgentRun.Reporter.Label != "runner" {
		t.Fatalf("next --claim %+v", got)
	}
	if got = captest.StageJSON[task.ClaimNextOut](e, "", "", as("c", "task", "claim", "next", "--all")...); got.Task != nil {
		t.Fatalf("nothing is ready: %+v", got)
	}

	// A claim's own record: work details, latest note, brief.
	sid, rid := fmt.Sprint(solo.ID), fmt.Sprint(root.ID)
	work := captest.Tool[contract.WorkDetails](e, "task_details", args{"taskId": solo.ID, "branch": "feat/a", "pullRequests": []args{{"url": "https://example.com/pr/1", "state": "draft"}}})
	if work.Branch == nil || *work.Branch != "feat/a" || len(work.PullRequests) != 1 {
		t.Fatalf("task_details %+v", work)
	}
	work = captest.StageJSON[contract.WorkDetails](e, "", "", "task", "details", sid, "--link", "CI run=https://ci.example/1?a=b", "--commit", "abc1234")
	if work.Branch == nil || *work.Branch != "feat/a" || work.Commit == nil || *work.Commit != "abc1234" || len(work.Links) != 1 || work.Links[0].URL != "https://ci.example/1?a=b" {
		t.Fatalf("task details adds %+v", work)
	}
	captest.Tool[contract.JournalEntry](e, "journal_add", args{"taskId": solo.ID, "text": "Parser **ported**", "requestId": "n"})
	rows := captest.Tool[task.ListOut](e, "task_list", args{"query": "solo"})
	if len(rows.Tasks) != 1 || !rows.Tasks[0].Claimed || rows.Tasks[0].LastNote == nil || *rows.Tasks[0].LastNote != "Parser ported" {
		t.Fatalf("a claimed row %+v", rows)
	}
	if d := captest.Tool[client.TaskDetail](e, "task_show", args{"id": solo.ID}); d.Brief != "" {
		t.Errorf("task_show without brief: %q", d.Brief)
	}
	if d := captest.Tool[client.TaskDetail](e, "task_show", args{"id": solo.ID, "brief": true}); !strings.Contains(d.Brief, fmt.Sprintf(`<stage-pickup task="%d">`, solo.ID)) {
		t.Errorf("task_show brief: %q", d.Brief)
	}
	e.Commands([]captest.Command{
		{Args: []string{"task", "show", sid, "--brief"}, Want: `<stage-pickup task="` + sid + `">`},
		{Args: []string{"task", "show", sid}, Want: "claimed by agent (Fix login (Claude Desktop) https://claude.ai/chat/1, connection 1 session a, exclusive)"},
		{Args: []string{"task", "show", sid}, Want: "also working: tests"},
		{Args: []string{"task", "show", sid}, Want: "  last note Parser ported ("},
		{Args: []string{"task", "ls"}, Want: "running (agent)"},
		{Args: as("b", "task", "claim", sid), Code: 1, Want: "session a"},
	})

	// A report completes the task once; the same command replays, a changed
	// one replaces the accepted result.
	refused(e, t, "task_report", args{"taskId": root.ID, "state": "completed", "requestId": "r", "callerSession": session("c")}, "summary")
	complete := as("c", "task", "complete", rid, "--summary", "-", "--branch", "feat/root", "--pr", "https://example.com/pr/2", "--link", "Docs=https://example.com/docs")
	for _, replayed := range []bool{false, true} {
		report := captest.StageJSON[client.TaskReport](e, "", "Built root.\n", complete...)
		if report.AcceptanceID == nil || report.Replayed != replayed {
			t.Fatalf("task complete, replayed %v: %+v", replayed, report)
		}
	}
	detail := captest.Tool[client.TaskDetail](e, "task_show", args{"id": root.ID})
	if len(detail.Acceptances) != 1 || len(detail.Acceptances[0].Evidence.Links) != 1 || detail.Acceptances[0].Evidence.Reporter == nil || detail.Acceptances[0].Evidence.Reporter.Label != "runner" {
		t.Fatalf("evidence %+v", detail.Acceptances)
	}
	claimed := captest.Tool[client.TaskClaim](e, "task_claim", args{"taskId": member.ID, "callerSession": session("c")})
	if !claimed.Created || !strings.Contains(claimed.Brief, "Built root.") {
		t.Fatalf("a brief carries its needs' results: %+v", claimed)
	}
	if claimed = captest.StageJSON[client.TaskClaim](e, "", "", as("c", "task", "claim", fmt.Sprint(member.ID))...); claimed.Created {
		t.Fatalf("claiming again created %+v", claimed)
	}
	if released := captest.Tool[client.Task](e, "task_release", args{"taskId": member.ID, "callerSession": session("c")}); released.State != contract.StateBacklog || released.AgentRun != nil {
		t.Fatalf("task_release %+v", released)
	}

	// A task whose review is required stays done; reopening needs no revision.
	captest.Tool[client.Task](e, "task_edit", args{"id": solo.ID, "review": "required"})
	held := captest.Tool[client.TaskReport](e, "task_report", args{"taskId": solo.ID, "state": "completed", "summary": "Ported.", "requestId": "held", "callerSession": session("a")})
	if !held.ReviewRequired || held.AcceptanceID != nil || held.Task.State != contract.StateDone {
		t.Fatalf("held for review %+v", held)
	}
	captest.Tool[client.Task](e, "task_edit", args{"id": solo.ID, "review": "optional"})
	done := captest.Tool[client.TaskReport](e, "task_report", args{"taskId": solo.ID, "state": "completed", "summary": "Ported.", "requestId": "done", "callerSession": session("a")})
	if done.ReviewRequired || done.AcceptanceID == nil {
		t.Fatalf("task_report %+v", done)
	}
	refused(e, t, "task_reopen", args{"taskId": root.ID, "requestId": "reopen"}, "only a person can reopen it")
	reopened := captest.Tool[contract.AcceptanceResult](e, "task_reopen", args{"taskId": solo.ID, "requestId": "reopen", "callerSession": session("a")})
	if reopened.AcceptanceID != nil || reopened.Revision != 2 {
		t.Fatalf("task_reopen %+v", reopened)
	}

	// Create and claim in one call: nothing is stored when the claim fails.
	own := captest.Tool[client.TaskClaim](e, "task_create", args{"project": "1", "title": "own", "prompt": "mine", "claim": true, "callerSession": session("d")})
	if !own.Created || own.Task.State != contract.StateRunning || own.Task.AgentRun.Session == nil || own.Task.AgentRun.Session.ExternalSessionID != "d" || !strings.Contains(own.Brief, "mine") {
		t.Fatalf("task_create claim %+v", own)
	}
	refused(e, t, "task_create", args{"project": "1", "title": "blocked", "needs": []int64{own.Task.ID}, "claim": true}, "Prerequisites")
	if rows := captest.Tool[task.ListOut](e, "task_list", args{"query": "blocked"}); rows.Total != 0 {
		t.Fatalf("a refused claim left %+v", rows)
	}
	oid := fmt.Sprint(own.Task.ID)
	failed := captest.StageJSON[client.TaskReport](e, "", "", as("d", "task", "report", oid, "--state", "failed", "--reason", "tests fail")...)
	if failed.Task.State != contract.StateFailed || failed.AcceptanceID != nil {
		t.Fatalf("task report failed %+v", failed)
	}
	e.Commands([]captest.Command{
		{Args: []string{"task", "add", "--project", "1", "--title", "mine", "--prompt", "track me", "--claim"}, Want: "Created and claimed task"},
		{Args: []string{"task", "edit", sid, "--review", "required"}, Want: "review   required"},
		{Args: []string{"task", "reopen", rid, "--revision", "9"}, Code: 1, Want: "Acceptance changed"},
		{Args: []string{"task", "report", oid, "--state", "needs_input"}, Code: 2, Want: "--state completed, closed or failed"},
		{Args: []string{"task", "complete", oid}, Code: 2, Want: "--summary"},
		{Args: []string{"task", "complete", oid, "--summary", "s", "--link", "no-url"}, Code: 2, Want: "LABEL=URL"},
		{Args: []string{"task", "fail", oid}, Code: 2, Want: "--reason"},
		{Args: []string{"task", "done", oid}, Code: 2, Want: "task complete ID --summary"},
		{Args: []string{"task", "preview", oid}, Code: 2, Want: "task complete ID --summary"},
		{Args: []string{"next"}, Code: 1, Want: "project"},
		{Args: []string{"next", "--all", "--project", "1"}, Code: 2},
		{Args: []string{"next", "--all", "--shared"}, Code: 2},
		{Args: []string{"task", "claim", "next", "--all", "--limit", "2"}, Code: 2},
	})
}
