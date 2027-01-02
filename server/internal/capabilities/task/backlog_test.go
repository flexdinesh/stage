package task_test

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/capabilities/task"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/capability/captest"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/t3"
)

var testDB dbtest.DB

// png is a valid 1x1 PNG.
const png = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\x0bIDATx\x9cc\xf8\x0f\x00\x00\x01\x01\x00\x05\x18\xd8N\x00\x00\x00\x00IEND\xaeB`\x82"

type args = map[string]any

// refused checks that a tool fails with want in its message.
func refused(e *captest.Env, t *testing.T, tool string, in args, want string) {
	t.Helper()
	if msg := e.Call(tool, in, nil); !strings.Contains(msg, want) {
		t.Errorf("%s %v: %q, want %q", tool, in, msg, want)
	}
}

// Planning over MCP and the CLI, through the real REST handler: what create
// and edit store, keep, clear and refuse, needs and trees, the list filters,
// and the operations that end a task.
func TestBacklogContract(t *testing.T) {
	e := captest.New(t, &testDB)
	workspace := e.Workspace("/w/app")
	image := func(mime, data string) args { return args{"mimeType": mime, "data": data} }
	shot := image("image/png", base64.StdEncoding.EncodeToString([]byte(png)))
	worktree := args{"options": []args{{"id": "worktree", "value": true}, {"id": "branch", "value": "stage/b"}}}

	// Create: a destination, launch options, images, a first note and who
	// planned it. The connection's default model applies, never its modes.
	model := t3.ModelKey("claude", "claude-haiku-5-5")
	if _, err := e.Store.SetNewTaskConfig(t.Context(), dbtest.T3Connection, &execution.Config{
		Model: model, Options: []execution.ModelOption{{ID: "effort", Value: execution.StringValue("high")}}, Permission: "approval-required", Mode: "plan",
	}); err != nil {
		t.Fatal(err)
	}
	create := func(extra args) args {
		in := args{"project": "1", "connectionId": dbtest.T3Connection, "title": "a", "prompt": "do a"}
		for k, v := range extra {
			in[k] = v
		}
		return in
	}
	planner := args{"connectionId": dbtest.T3Connection, "externalSessionId": "th-1"}
	a := captest.Tool[client.Task](e, "create_task", create(args{ // an old name
		"workspaceId": workspace, "images": []args{shot}, "initialNote": "first", "executionConfig": worktree, "callerSession": planner,
	}))
	if a.State != contract.StateBacklog || a.WorkspaceID != workspace || len(a.Attachments) != 1 || a.RunBy != contract.RunByStage || a.OriginSession == nil || a.OriginSession.ExternalSessionID != "th-1" ||
		a.ExecutionConfig == nil || a.ExecutionConfig.Model != model || !a.ExecutionConfig.Bool("worktree") || a.ExecutionConfig.Mode == "plan" || a.ExecutionConfig.Permission == "approval-required" {
		t.Fatalf("task_create %+v %+v", a, a.ExecutionConfig)
	}
	own := captest.Tool[client.Task](e, "task_create", create(args{"title": "own model", "executionConfig": args{"model": model, "mode": "plan", "permission": "auto"}})).ExecutionConfig
	if own == nil || own.Model != model || len(own.Options) != 0 || own.Mode != "plan" || own.Permission != "auto" {
		t.Fatalf("a chosen model takes none of the default's options: %+v", own)
	}
	if page := captest.Tool[contract.JournalPage](e, "journal_list", args{"taskId": a.ID}); len(page.Entries) != 1 || page.Entries[0].Text != "first" {
		t.Fatalf("initial note %+v", page)
	}
	if plain := captest.Tool[client.Task](e, "task_create", args{"project": "1", "title": "No harness", "runBy": "agent"}); plain.ConnectionID != nil || plain.RunBy != contract.RunByAgent {
		t.Fatalf("no connection %+v", plain)
	}
	for _, c := range []struct {
		extra args
		want  string
	}{
		{args{"project": "nope"}, "no project"},
		{args{"start": true}, "select connectionId and workspaceId from project_list"},
		{args{"claim": true, "start": true}, "cannot also start"},
		{args{"workspaceId": ""}, "workspaceId is empty"},
		{args{"review": "sometimes"}, "invalid review"},
		{args{"executionConfig": args{"options": []args{{"id": "baseRef", "value": "main"}}}}, "applies only when worktree is true"},
		{args{"branch": "x"}, "branch"},
		{args{"afterMe": true}, "afterMe"},
		{args{"notes": "x"}, "notes"},
		{args{"images": []args{image("image/png", "not base64!")}}, "not valid base64"},
		{args{"images": []args{image("image/jpeg", shot["data"].(string))}}, "not mimeType image/jpeg"},
		{args{"images": slices.Repeat([]args{shot}, 9)}, "at most 8 images"},
		{args{"imagePaths": []string{"/tmp/x.png"}}, "local file access"},
	} {
		refused(e, t, "task_create", create(c.extra), c.want)
	}

	// Edit: omitted fields stay, null clears, images are added unless the
	// kept set is named.
	edit := func(extra args) client.Task {
		t.Helper()
		extra["id"] = a.ID
		return captest.Tool[client.Task](e, "task_edit", extra)
	}
	first := a.Attachments[0].ID
	a = edit(args{"title": "renamed", "images": []args{shot}})
	if a.Title != "renamed" || a.Prompt != "do a" || !a.ExecutionConfig.Bool("worktree") || len(a.Attachments) != 2 || a.Attachments[0].ID != first {
		t.Fatalf("task_edit %+v", a)
	}
	second := a.Attachments[1].ID
	if a = edit(args{"attachmentIds": []int64{second}, "executionConfig": nil}); len(a.Attachments) != 1 || a.Attachments[0].ID != second || a.ExecutionConfig != nil && a.ExecutionConfig.Bool("worktree") {
		t.Fatalf("task_edit replaces and clears %+v", a)
	}
	if out := captest.Tool[capability.Deleted](e, "task_attachment_delete", args{"id": second}); !out.Deleted || out.ID != second {
		t.Fatalf("task_attachment_delete %+v", out)
	}
	refused(e, t, "task_attachment_delete", args{"id": second}, "not found")
	if a = edit(args{"workspaceId": nil}); a.WorkspaceID != "" || a.ConnectionID == nil {
		t.Fatalf("task_edit clears the workspace %+v", a)
	}
	refused(e, t, "task_start", args{"id": a.ID}, "Choose a connection and workspace before launching")
	refused(e, t, "task_edit", args{"id": a.ID, "runBy": "soon"}, "invalid runBy")
	refused(e, t, "task_edit", args{"id": a.ID, "notes": "x"}, "notes")
	refused(e, t, "task_edit", args{"id": a.ID, "initialNote": "x"}, "initialNote")

	// Needs make a tree; its members follow its run by and review.
	b := captest.Tool[client.Task](e, "task_create", create(args{"title": "b", "needs": []int64{a.ID}}))
	if b.TreeID == nil || !slices.Equal(b.Needs, []int64{a.ID}) || b.Readiness == nil || *b.Readiness != contract.ReadinessBlocked {
		t.Fatalf("needs on create %+v", b)
	}
	refused(e, t, "task_create", create(args{"needs": []int64{a.ID}, "start": true, "workspaceId": workspace}), "cannot also start now")
	refused(e, t, "task_edit", args{"id": b.ID, "runBy": "agent"}, "runBy is set on the tree")
	captest.Tool[client.TreeDetail](e, "tree_edit", args{"id": *b.TreeID, "runBy": "agent", "review": "required"})
	c := captest.Tool[client.Task](e, "task_create", create(args{"title": "c", "treeId": *b.TreeID, "review": "optional"}))
	if c.RunBy != contract.RunByAgent || c.EffectiveReview != contract.ReviewOptional || c.Readiness == nil || *c.Readiness != contract.ReadinessReady {
		t.Fatalf("a member %+v", c)
	}
	if c = captest.Tool[client.Task](e, "task_edit", args{"id": c.ID, "review": "inherit"}); c.Review != nil || c.EffectiveReview != contract.ReviewRequired {
		t.Fatalf("review inherit %+v", c)
	}
	if c = captest.Tool[client.Task](e, "task_needs", args{"taskId": c.ID, "needs": []int64{b.ID}}); !slices.Equal(c.Needs, []int64{b.ID}) {
		t.Fatalf("task_needs %+v", c)
	}
	if c = captest.Tool[client.Task](e, "task_needs", args{"taskId": c.ID, "needs": []int64{}}); len(c.Needs) != 0 || c.TreeID == nil {
		t.Fatalf("task_needs [] %+v", c)
	}

	// The list: its rows and filters. The CLI returns the same.
	ids := func(in args) []int64 {
		t.Helper()
		var out []int64
		for _, r := range captest.Tool[task.ListOut](e, "task_list", in).Tasks {
			out = append(out, r.ID)
		}
		return out
	}
	sc := captest.Tool[contract.Schedule](e, "schedule_create", args{"project": "1", "title": "triage", "cron": "@daily", "tz": "UTC", "runBy": "agent"})
	run := captest.Tool[client.Task](e, "schedule_run", args{"id": sc.ID})
	for _, f := range []struct {
		in   args
		want []int64
	}{
		{args{"scheduleId": sc.ID}, []int64{run.ID}},
		{args{"originSession": planner}, []int64{a.ID}},
		{args{"query": "renamed", "from": "2000-01-01", "to": "2999-01-01T00:00"}, []int64{a.ID}},
		{args{"query": "renamed", "readiness": "blocked"}, nil},
		{args{"from": "2999-01-01T00:00:00Z"}, nil},
		{args{"to": "2000-01-01"}, nil},
		{args{"completedFrom": "2000-01-01"}, nil},
	} {
		if got := ids(f.in); !slices.Equal(got, f.want) {
			t.Errorf("task_list %v: %v, want %v", f.in, got, f.want)
		}
	}
	refused(e, t, "task_list", args{"from": "yesterday"}, "invalid from")
	refused(e, t, "task_list", args{"states": []string{"settled"}}, "state settled was removed in API v9")
	refused(e, t, "task_list", args{"originThreadId": "th-1"}, "originThreadId")
	id, tree := fmt.Sprint(a.ID), fmt.Sprint(*b.TreeID)
	e.SameJSON("task_list", args{"project": "1", "states": []string{"backlog"}, "readiness": "blocked"}, "task", "ls", "--project", "1", "--state", "backlog", "--readiness", "blocked")
	e.SameJSON("task_list", args{"scheduleId": sc.ID, "originSession": planner}, "task", "list", "--schedule", fmt.Sprint(sc.ID), "--origin-connection", "1", "--origin-session", "th-1")
	e.SameJSON("task_list", args{"from": "2000-01-01", "to": "2999-01-01", "completedFrom": "2000-01-01", "finished": "all"}, "task", "ls", "--from", "2000-01-01", "--to", "2999-01-01", "--completed-from", "2000-01-01", "--finished", "all")
	e.SameJSON("task_show", args{"id": b.ID}, "task", "show", fmt.Sprint(b.ID))

	// The CLI: stdin, local images, config and the flags that clear.
	file := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(file, []byte(png), 0o600); err != nil {
		t.Fatal(err)
	}
	d := captest.StageJSON[client.Task](e, "", "multi\nline\n", "task", "add", "--caller-connection", "1", "--caller-session", "th-2", "--project", "1", "--connection", "1", "--workspace-id", workspace, "--title", "d", "--prompt", "-",
		"--image", file, "--execution-config", `{"options":[{"id":"worktree","value":true}]}`, "--needs", id+","+fmt.Sprint(b.ID), "--tree", tree, "--initial-note", "from the CLI")
	if d.Prompt != "multi\nline\n" || len(d.Attachments) != 1 || d.Attachments[0].Name != "shot.png" || !d.ExecutionConfig.Bool("worktree") || len(d.Needs) != 2 || d.OriginSession == nil || d.OriginSession.ExternalSessionID != "th-2" {
		t.Fatalf("task add %+v", d)
	}
	did := fmt.Sprint(d.ID)
	d = captest.StageJSON[client.Task](e, "", "", "task", "edit", did, "--image", file, "--execution-config", "null", "--no-connection", "--review", "required")
	if len(d.Attachments) != 2 || d.ExecutionConfig != nil && d.ExecutionConfig.Bool("worktree") || d.ConnectionID != nil || d.Review == nil {
		t.Fatalf("task edit %+v", d)
	}
	if d = captest.StageJSON[client.Task](e, "", "", "task", "needs", did); len(d.Needs) != 0 {
		t.Fatalf("task needs clears %+v", d)
	}
	e.Commands([]captest.Command{
		{Args: []string{"task"}, Want: "needs #" + id},
		{Args: []string{"task", "show", did}, Want: "review   required"},
		{Args: []string{"task", "get", did}, Want: fmt.Sprintf("tree     %s", tree)},
		{Args: []string{"task", "show", did}, Want: "created by connection 1 session th-2"},
		{Args: []string{"task", "notes", did}, Want: "from the CLI"},
		{Args: []string{"task", "attachment", "delete", fmt.Sprint(d.Attachments[0].ID)}, Want: "✓ Deleted attachment"},
		{Args: []string{"task", "show", "999"}, Code: 1, Want: "404"},
		{Args: []string{"task", "edit", did, "--run-by", "agent"}, Code: 1, Want: "runBy is set on the tree"},
		{Args: []string{"task", "add", "--project", "1", "--prompt", "x"}, Code: 2, Want: "--title"},
		{Args: []string{"task", "add", "--project", "1", "--title", "x", "--no-connection"}, Code: 2},
		{Args: []string{"task", "add", "--project", "1", "--title", "x", "--execution-config", "null"}, Code: 2},
		{Args: []string{"task", "add", "--project", "1", "--title", "x", "--needs", "nope"}, Code: 2},
		{Args: []string{"task", "add", "--project", "1", "--title", "x", "--tree", "nope"}, Code: 2},
		{Args: []string{"task", "add", "--project", "1", "--title", "x", "--notes", "x"}, Code: 2},
		{Args: []string{"task", "add", "--project", "1", "--title", "x", "--as", "me"}, Code: 2, Want: "apply with --claim"},
		{Args: []string{"task", "edit", did, "--connection", "1", "--no-connection"}, Code: 2},
		{Args: []string{"task", "edit", did, "--initial-note", "x"}, Code: 2},
		{Args: []string{"task", "edit", did, "--notes", "x"}, Code: 2},
		{Args: []string{"task", "ls", "--origin-thread", "x"}, Code: 2},
		{Args: []string{"task", "show"}, Code: 2},
		{Args: []string{"task", "unlink", did}, Code: 2},
	})

	// Duplicate, archive, close and delete.
	dup := captest.Tool[client.Task](e, "task_duplicate", args{"id": a.ID})
	if dup.ID == a.ID || dup.Title != a.Title || dup.State != contract.StateBacklog {
		t.Fatalf("task_duplicate %+v", dup)
	}
	dupID := fmt.Sprint(dup.ID)
	if dup = captest.Tool[client.Task](e, "task_archive", args{"id": dup.ID}); dup.ArchivedAt == nil {
		t.Fatalf("task_archive %+v", dup)
	}
	if dup = captest.StageJSON[client.Task](e, "", "", "task", "archive", dupID, "--undo"); dup.ArchivedAt != nil {
		t.Fatalf("task archive --undo %+v", dup)
	}
	closed := captest.Tool[client.TaskClose](e, "task_close", args{"id": dup.ID, "reason": "not needed", "requestId": "close"})
	if closed.Task.ClosedAt == nil || closed.Task.Status != contract.StatusClosed {
		t.Fatalf("task_close %+v", closed)
	}
	again := captest.StageJSON[client.Task](e, "", "", "task", "dup", id)
	if out := captest.Tool[capability.Deleted](e, "task_delete", args{"id": again.ID}); !out.Deleted {
		t.Fatalf("task_delete %+v", out)
	}
	again = captest.StageJSON[client.Task](e, "", "", "task", "duplicate", id)
	e.Commands([]captest.Command{
		{Args: []string{"task", "close", id}, Code: 2, Want: "--reason"},
		{Args: []string{"task", "close", fmt.Sprint(run.ID), "--reason", "stale"}, Want: "losed"},
		{Args: []string{"task", "rm", fmt.Sprint(again.ID)}, Want: "✓ Deleted task"},
	})
}
