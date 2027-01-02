package tree_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/capabilities/tree"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/capability/captest"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
)

var testDB dbtest.DB

// A tree built, retargeted, run and finished over MCP and the CLI, through
// the real REST handler: every old spelling keeps its meaning, rm above all.
func TestTreeContract(t *testing.T) {
	e := captest.New(t, &testDB)
	workspace := e.Workspace("/w/tree")
	projects, err := e.REST.ProjectSummaries(t.Context())
	if err != nil || len(projects.Groups) != 1 {
		t.Fatalf("projects %+v %v", projects, err)
	}
	project := projects.Groups[0].ID
	task := func(title string) int64 {
		t.Helper()
		tk, err := e.REST.CreateTask(t.Context(), client.CreateTask{
			Title: title, Prompt: "do " + title, ProjectID: project, ConnectionID: dbtest.T3Connection, WorkspaceID: workspace,
		})
		if err != nil {
			t.Fatal(err)
		}
		return tk.ID
	}
	refused := func(name string, args map[string]any, want string) {
		t.Helper()
		if msg := e.Call(name, args, nil); !strings.Contains(msg, want) {
			t.Errorf("%s %v: %q, want %q", name, args, msg, want)
		}
	}
	levels := func(d client.TreeDetail, want ...[]int64) {
		t.Helper()
		if !slices.EqualFunc(d.Levels, want, slices.Equal) {
			t.Fatalf("levels %v, want %v", d.Levels, want)
		}
	}
	type args = map[string]any

	// MCP: c needs a and b, in a tree run by agent.
	a, b, c, d := task("a"), task("b"), task("c"), task("d")
	refused("tree_create", args{"title": "x", "runBy": "manual", "tasks": []args{{"id": a}}}, "stage|agent")
	refused("tree_create", args{"title": "x", "review": "inherit", "tasks": []args{{"id": a}}}, "invalid review")
	tr := captest.Tool[client.TreeDetail](e, "tree_create", args{"title": "Ship", "runBy": "agent", "review": "required", "tasks": []args{{"id": a}, {"id": b}, {"id": c, "needs": []int64{a, b}}}})
	levels(tr, []int64{a, b}, []int64{c})
	if tr.RunBy != contract.RunByAgent || tr.Review != contract.ReviewRequired {
		t.Fatalf("tree_create %+v", tr.Tree)
	}
	rows := captest.Tool[tree.ListOut](e, "tree_list", args{"project": projects.Groups[0].Title}).Trees
	if len(rows) != 1 || rows[0].ID != tr.ID || rows[0].Tasks != 3 || rows[0].Levels != 2 || len(rows[0].States) != 2 || rows[0].States["ready"] != 2 || rows[0].States["blocked"] != 1 {
		t.Fatalf("tree_list %+v", rows)
	}
	if out := captest.Tool[tree.ListOut](e, "tree_list", args{"status": "completed"}); out.Trees == nil || len(out.Trees) != 0 {
		t.Fatalf("tree_list completed %+v", out)
	}
	refused("tree_list", args{"completedFrom": "soon"}, "invalid completedFrom")
	tr = captest.Tool[client.TreeDetail](e, "tree_edit", args{"id": tr.ID, "title": "Ship it", "review": "optional"})
	if tr.Title != "Ship it" || tr.RunBy != contract.RunByAgent || tr.Review != contract.ReviewOptional {
		t.Fatalf("tree_edit %+v", tr.Tree)
	}
	refused("tree_edit", args{"id": tr.ID, "runBy": "later"}, "invalid runBy")

	levels(captest.Tool[client.TreeDetail](e, "tree_add", args{"treeId": tr.ID, "taskId": d, "needs": []int64{c}}), []int64{a, b}, []int64{c}, []int64{d})
	if out := captest.Tool[tree.Removed](e, "tree_remove", args{"taskId": c}); !out.Removed || out.TaskID != c || out.TreeID != tr.ID {
		t.Fatalf("tree_remove %+v", out)
	}
	refused("tree_remove", args{"taskId": c}, "not in a tree")
	shown := captest.Tool[client.TreeBrief](e, "tree_show", args{"id": tr.ID, "brief": true})
	levels(shown.TreeDetail, []int64{a, b}, []int64{d}) // d took over c's needs
	if !strings.Contains(shown.Brief, "<stage-tree") || !strings.Contains(shown.Brief, "do a") {
		t.Fatalf("tree_show brief %q", shown.Brief)
	}

	refused("tree_target", args{"id": tr.ID}, "set machineId, autoMachine, harness, model or effort")
	target := captest.Tool[client.TreeTarget](e, "tree_target", args{"id": tr.ID, "model": "claude/nope"})
	if len(target.Updated) != 0 || len(target.Skipped) != 3 || target.Skipped[0].Field != "model" || target.Skipped[0].Draft.ConnectionID == nil {
		t.Fatalf("tree_target %+v", target)
	}
	if target = captest.Tool[client.TreeTarget](e, "tree_target", args{"id": tr.ID, "model": ""}); len(target.Unchanged) != 3 {
		t.Fatalf("tree_target the default model %+v", target)
	}
	captest.Tool[client.TreePause](e, "tree_pause", args{"id": tr.ID})
	refused("tree_pause", args{"id": tr.ID, "running": "later"}, "finish or now")
	refused("tree_start", args{"id": tr.ID}, "paused")
	captest.Tool[client.TreePause](e, "tree_resume", args{"id": tr.ID})
	started := captest.Tool[client.TreeStart](e, "tree_start", args{"id": tr.ID})
	if len(started.Started) != 2 || started.Started[0].ID != a || started.Started[1].ID != b || len(started.Errors) != 0 {
		t.Fatalf("tree_start %+v", started)
	}
	e.Engine.Coordinator.WaitDispatches()
	refused("tree_complete", args{"id": tr.ID}, "stop it first")
	refused("tree_delete", args{"id": tr.ID}, "")

	// Finish, reopen, dissolve and delete a tree that never ran.
	other := captest.Tool[client.TreeDetail](e, "tree_create", args{"title": "Later", "tasks": []args{{"id": c}}})
	refused("tree_close", args{"id": other.ID}, "reason")
	for _, step := range []struct {
		tool string
		args args
		want contract.TreeStatus
	}{
		{"tree_close", args{"id": other.ID, "reason": "not now"}, contract.TreeClosed},
		{"tree_reopen", args{"id": other.ID}, contract.TreeOpen},
		{"tree_complete", args{"id": other.ID}, contract.TreeCompleted},
		{"reopen_tree", args{"id": other.ID}, contract.TreeOpen}, // an old name still runs its tool
	} {
		if got := captest.Tool[client.TreeDetail](e, step.tool, step.args); got.Status != step.want {
			t.Fatalf("%s: %s, want %s", step.tool, got.Status, step.want)
		}
	}
	if out := captest.Tool[tree.Dissolved](e, "tree_dissolve", args{"id": other.ID}); !out.Dissolved || out.ID != other.ID {
		t.Fatalf("tree_dissolve %+v", out)
	}
	if got := captest.Tool[client.TreeDetail](e, "tree_show", args{"id": other.ID}); got.ArchivedAt == nil || len(got.Tasks) != 0 {
		t.Fatalf("dissolved %+v", got)
	}
	refused("tree_dissolve", args{"id": 999}, "not found")
	gone := captest.Tool[client.TreeDetail](e, "tree_create", args{"title": "Gone", "tasks": []args{{"id": task("g")}}})
	if out := captest.Tool[capability.Deleted](e, "tree_delete", args{"id": gone.ID}); !out.Deleted {
		t.Fatalf("tree_delete %+v", out)
	}
	if code, out, stderr := e.Stage("", "", "call", "get_tree", fmt.Sprintf(`{"id":%d}`, tr.ID)); code != 0 || !strings.Contains(out, "Ship it") {
		t.Fatalf("call get_tree: %d %s", code, stderr)
	}

	// CLI: members as ID or ID:NEED, then every spelling.
	f, g, h := fmt.Sprint(task("f")), fmt.Sprint(task("g")), fmt.Sprint(task("h"))
	tr = captest.StageJSON[client.TreeDetail](e, "", "", "tree", "new", "--title", "Stack", "--run-by", "agent", f, "#"+g+":"+f)
	id := fmt.Sprint(tr.ID)
	if tr.Title != "Stack" || tr.RunBy != contract.RunByAgent || len(tr.Levels) != 2 {
		t.Fatalf("tree new %+v", tr)
	}
	if tr = captest.StageJSON[client.TreeDetail](e, "", "", "tree", "add", id, h, "--needs", g); len(tr.Levels) != 3 {
		t.Fatalf("tree add %v", tr.Levels)
	}
	if out := captest.StageJSON[map[string]json.RawMessage](e, "", "", "tree", "target", id, "--machine", "1"); string(out["updated"]) != "[]" {
		t.Fatalf("tree target %s", out)
	}
	cmd := func(code int, want string, args ...string) captest.Command {
		return captest.Command{Args: append([]string{"tree"}, args...), Code: code, Want: want}
	}
	e.Commands([]captest.Command{
		cmd(2, "want --title", "create", f),
		cmd(2, `invalid id "nope"`, "new", "--title", "x", "1:nope"),
		cmd(0, "tree "+id+"  Stack  (run by agent)  3 tasks, 3 levels", "show", id),
		cmd(0, "#"+g+"  backlog  g      #"+f+"     blocked", "get", id),
		cmd(0, "<stage-tree", "show", id, "--brief"),
		cmd(0, "ready 1, blocked 2"),
		cmd(0, "Stack", "ls", "--all", "--project", fmt.Sprint(project)),
		cmd(1, "invalid completedFrom", "list", "--completed-from", "soon"),
		cmd(0, "do f", "next", id),
		cmd(2, "want an owner id", "journal"),
		cmd(0, "", "notes", id, "--kind", "all"),
		// rm takes a task out: the tree and the task stay.
		cmd(0, "Removed task "+h+" from tree "+id, "rm", h),
		cmd(1, "not in a tree", "remove", h),
		cmd(0, "(run by stage)", "update", id, "--run-by", "stage"),
		cmd(1, "invalid review", "edit", id, "--review", "inherit"),
		cmd(0, "Skipped #"+f+" (model): ", "target", id, "--model", "claude/nope"),
		cmd(2, "want --machine", "target", id),
		cmd(2, `no machine "nope"`, "target", id, "--machine", "nope"),
		cmd(0, "Paused tree "+id, "pause", id, "--now"),
		cmd(1, "paused", "start", id),
		cmd(0, "Resumed tree "+id, "resume", id),
		cmd(0, "Stack", "close", id, "--reason", "no"),
		cmd(0, "Stack", "reopen", id),
		cmd(0, "Stack", "complete", id),
		cmd(0, "Stack", "ls", "--status", "completed"),
		cmd(0, "Stack", "reopen", id),
		cmd(0, "Stack", "archive", id),
		cmd(0, "Stack", "ls", "--status", "archived"),
		cmd(0, "Stack", "archive", id, "--undo"),
		cmd(2, "was removed", "done", id),
		cmd(0, "Dissolved tree "+id, "dissolve", id),
		cmd(2, "unknown", "frob"),
	})
	root := fmt.Sprint(task("root"))
	tr = captest.StageJSON[client.TreeDetail](e, "", "", "tree", "create", "--title", "Run", root, fmt.Sprint(task("leaf"))+":"+root)
	e.Commands([]captest.Command{cmd(0, "Started #"+root+" [launching] root", "start", fmt.Sprint(tr.ID))})
	for _, verb := range []string{"rm-tree", "delete"} {
		doomed := fmt.Sprint(task("doomed"))
		tr = captest.StageJSON[client.TreeDetail](e, "", "", "tree", "create", "--title", "Doomed", doomed)
		e.Commands([]captest.Command{cmd(0, fmt.Sprintf("Deleted tree %d and its tasks", tr.ID), verb, fmt.Sprint(tr.ID))})
	}
}
