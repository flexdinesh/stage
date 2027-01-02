package context_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/capabilities/context"
	"github.com/flexdinesh/stage/server/internal/capability/captest"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
)

var testDB dbtest.DB

// The caller's context and every kind of reference over MCP and the CLI,
// through the real REST handler: a reference carries only what it names, and
// `stage show` prints what `stage context read` does.
func TestContextContract(t *testing.T) {
	e := captest.New(t, &testDB)
	workspace := e.Workspace("/w/app")
	projects, err := e.REST.ProjectSummaries(t.Context())
	if err != nil || len(projects.Groups) != 1 {
		t.Fatalf("projects %+v %v", projects, err)
	}
	project := projects.Groups[0]
	type args = map[string]any
	task := captest.Tool[client.Task](e, "create_task", args{"title": "Fix login", "prompt": "fix it", "project": project.Title, "connectionId": dbtest.T3Connection, "workspaceId": workspace})
	tree := captest.Tool[client.TreeDetail](e, "tree_create", args{"title": "Ship", "tasks": []args{{"id": task.ID}}})
	schedule := captest.Tool[client.ScheduleDetail](e, "schedule_create", args{"title": "Nightly", "prompt": "bump", "project": project.Title, "connectionId": dbtest.T3Connection, "workspaceId": workspace, "cron": "0 2 * * *", "tz": "UTC"})
	note := captest.Tool[contract.Note](e, "note_create", args{"title": "Release", "body": "- [ ] Add the DNS record"})
	entry := captest.Tool[contract.JournalEntry](e, "journal_add", args{"taskId": task.ID, "text": "Refresh races logout.", "requestId": "a"})
	read := func(ref string) context.ReadOut {
		t.Helper()
		return captest.Tool[context.ReadOut](e, "context_read", args{"ref": ref})
	}
	taskRef := fmt.Sprintf("[stage task #%d: Fix login](http://phone.lan:7380/tasks/%d)", task.ID, task.ID)
	if r := read(taskRef); r.Kind != "task" || r.Task == nil || r.Task.Prompt != "fix it" || r.SessionRef != nil || r.Session != nil || !strings.Contains(r.Next, "Not launched") {
		t.Fatalf("backlog task %+v", r)
	}

	// The caller: none, one that is its task's launched session, one Stage
	// does not know. A directory names no project.
	if cx := captest.Tool[context.ShowOut](e, "context_show", args{"cwd": "/w/app/pkg"}); cx.Session != nil || cx.Project != nil || cx.Cwd != "/w/app/pkg" || !strings.Contains(cx.ProjectError, "No caller session") {
		t.Fatalf("no caller %+v", cx)
	}
	launched := captest.Tool[client.Task](e, "start_task", args{"id": task.ID})
	e.Engine.Coordinator.WaitDispatches()
	session := *launched.Session
	for _, name := range []string{"context_show", "get_context"} { // the old name still runs the tool
		cx := captest.Tool[context.ShowOut](e, name, args{"callerSession": session})
		if cx.Session == nil || *cx.Session != session || cx.SessionSource != "argument" || cx.Project == nil || cx.Project.ID != project.ID || cx.ProjectSource != "session" ||
			cx.CallerTaskID == nil || *cx.CallerTaskID != task.ID || cx.LaunchAttempt != 1 || cx.SecretRequestsAvailable || cx.SecretRequestsReason == "" ||
			cx.WorkspaceID != workspace || cx.TreeID == nil || *cx.TreeID != tree.ID || cx.TreeTitle == nil || *cx.TreeTitle != "Ship" {
			t.Fatalf("%s %+v", name, cx)
		}
	}
	if cx := captest.Tool[context.ShowOut](e, "context_show", args{"callerSession": args{"connectionId": dbtest.T3Connection, "externalSessionId": "nope"}}); cx.Session == nil || cx.Project != nil || cx.ProjectError == "" {
		t.Fatalf("unknown session %+v", cx)
	}
	if msg := e.Call("context_show", args{"callerSession": args{"connectionId": dbtest.T3Connection, "externalSessionId": ""}}, nil); !strings.Contains(msg, "requires connectionId and externalSessionId") {
		t.Errorf("half a session: %q", msg)
	}

	// References: each kind over MCP, and printed the same by both commands.
	sessionRef := fmt.Sprintf("http://127.0.0.1:7380/connections/%d/sessions/%s", session.ConnectionID, session.ExternalSessionID)
	if r := captest.Tool[context.ReadOut](e, "read_ref", args{"session": session}); r.Kind != "session" || r.SessionRef == nil || *r.SessionRef != session || r.Task == nil || r.Task.ID != task.ID {
		t.Fatalf("scoped session %+v", r)
	}
	for _, c := range []struct {
		ref, kind, want string
		names           func(context.ReadOut) bool
	}{
		{fmt.Sprintf("#%d", task.ID), "task", "session " + session.ExternalSessionID, func(r context.ReadOut) bool {
			return r.Task != nil && r.Task.ID == task.ID && r.SessionRef != nil && *r.SessionRef == session && strings.Contains(r.Next, "native harness")
		}},
		{fmt.Sprintf("http://phone.lan/t/1/tasks/%d", task.ID), "task", "Fix login", func(r context.ReadOut) bool { return r.Task != nil && r.Task.ID == task.ID }},
		{sessionRef, "session", "Fix login", func(r context.ReadOut) bool { return r.Task != nil && r.Task.ID == task.ID }},
		{fmt.Sprintf("https://phone.lan/trees/%d", tree.ID), "tree", fmt.Sprintf("tree_add (treeId %d)", tree.ID), func(r context.ReadOut) bool {
			return r.Tree != nil && r.Tree.ID == tree.ID && len(r.Tree.Tasks) == 1 && r.Task == nil && strings.Contains(r.Next, "tree_add")
		}},
		{fmt.Sprintf("/schedules/%d", schedule.ID), "schedule", "Nightly", func(r context.ReadOut) bool { return r.Schedule != nil && r.Schedule.Prompt == "bump" && r.Task == nil }},
		{fmt.Sprintf("stage://notes/%d", note.ID), "note", "  1  - [ ] Add the DNS record", func(r context.ReadOut) bool { return r.Note != nil && r.Note.Body == note.Body }},
		{fmt.Sprintf("stage://projects/%d", project.ID), "project", fmt.Sprintf("project %d  %s\n", project.ID, project.Title), func(r context.ReadOut) bool { return r.Project != nil && r.Project.ID == project.ID }},
		{fmt.Sprintf("/tasks/%d?entry=%d#journal-%d", task.ID, entry.ID, entry.ID), "journal", entry.Text, func(r context.ReadOut) bool { return r.Entry != nil && r.Entry.Text == entry.Text && r.Task == nil }},
	} {
		if r := read(c.ref); r.Kind != c.kind || !c.names(r) {
			t.Errorf("context_read %s: %+v", c.ref, r)
		}
		code, out, stderr := e.Stage("", "", "context", "read", c.ref)
		if code != 0 || strings.Count(out, c.want) != 1 {
			t.Errorf("context read %s: %d %s%s, want %q once", c.ref, code, out, stderr, c.want)
		}
		if code, short, _ := e.Stage("", "", "show", c.ref); code != 0 || short != out {
			t.Errorf("show %s: %d %s, want %s", c.ref, code, short, out)
		}
		if r := captest.StageJSON[context.ReadOut](e, "", "", "context", "read", c.ref); r.Kind != c.kind || !c.names(r) {
			t.Errorf("context read %s --json: %+v", c.ref, r)
		}
	}
	for ref, want := range map[string]string{
		"#99999":                            "task 99999 not found",
		"http://phone.lan:7380/trees/99999": "tree 99999 not found",
		fmt.Sprintf("/trees/%d?entry=%d", tree.ID, entry.ID):              fmt.Sprintf("journal entry %d not found on tree %d", entry.ID, tree.ID),
		fmt.Sprintf("http://phone.lan/t/x/tasks/%d", task.ID):             "malformed team",
		"https://github.com/o/r/pull/3":                                   "not a stage task, tree, schedule, note, project, journal entry or session reference",
		session.ExternalSessionID:                                         "connectionId is required",
		fmt.Sprintf("/connections/%d/sessions/nope", dbtest.T3Connection): "not found",
	} {
		if msg := e.Call("context_read", args{"ref": ref}, nil); !strings.Contains(msg, want) {
			t.Errorf("context_read %s: %q, want %q", ref, msg, want)
		}
	}
	if msg := e.Call("context_read", args{"ref": "#1", "session": session}, nil); !strings.Contains(msg, "a reference or a session") {
		t.Errorf("both targets: %q", msg)
	}

	// CLI: the harness's session variable names the caller.
	code, out, stderr := e.Stage(session.ExternalSessionID, "", "context")
	for _, want := range []string{
		fmt.Sprintf("session  %s (connection %d), from T3CODE_THREAD_ID\n", session.ExternalSessionID, session.ConnectionID),
		fmt.Sprintf("project  %d %s (from session)\n", project.ID, project.Title),
		fmt.Sprintf("task     %d\n", task.ID), fmt.Sprintf("tree     %d Ship\n", tree.ID), "attempt  1, secret requests available: false\n",
	} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("context: %d %s%s, want %q", code, out, stderr, want)
		}
	}
	e.Commands([]captest.Command{
		{Args: []string{"context", "show", "--cwd", "/w/app"}, Want: "session  -\ncwd      /w/app\n"},
		{Args: []string{"context", "--caller-session", "x"}, Code: 2, Want: "--caller-connection and --caller-session"},
		{Args: []string{"context", "read", "--target-connection", fmt.Sprint(session.ConnectionID), "--target-session", session.ExternalSessionID}, Want: "Fix login"},
		{Args: []string{"context", "read"}, Code: 2, Want: "context read: pass one reference"},
		{Args: []string{"show"}, Code: 2, Want: "show: pass one reference"},
		{Args: []string{"context", "frob"}, Code: 2, Want: "unknown"},
	})
}
