package journal_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/cli"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/engine"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/notify"
	"github.com/flexdinesh/stage/server/internal/t3"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var testDB dbtest.DB

// setup starts a server and returns its REST client, a call of an MCP tool
// (its error, "" when it ran) and the CLI.
func setup(t *testing.T) (*client.Client, func(name string, args map[string]any, out any) string, func(stdin string, args ...string) (int, string, string)) {
	t.Helper()
	store := db.NewStore(testDB.Reset(t))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	kinds := harness.MustRegistry(t3.Descriptor)
	eng := engine.NewWithAdapters(store, kinds, map[int64]execution.Adapter{dbtest.T3Connection: t3.NewAdapter(t3.NewFake())}, log)
	t.Cleanup(eng.Coordinator.StopDispatches)
	srv := httptest.NewServer(api.NewRouter(api.Deps{
		Store: store, Engine: eng, Push: notify.New(store, "https://stage.test", log), Logger: log, Harnesses: kinds,
	}))
	t.Cleanup(srv.Close)
	rest := client.New(srv.URL)

	st, ct := mcp.NewInMemoryTransports()
	if _, err := agenttools.NewServer(&agenttools.Ops{Client: rest.AsToolTransport()}).Connect(t.Context(), st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	tool := func(name string, args map[string]any, out any) string {
		t.Helper()
		res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if res.IsError {
			return res.Content[0].(*mcp.TextContent).Text
		}
		b, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return ""
	}
	stage := func(stdin string, args ...string) (int, string, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := cli.Run(t.Context(), args, cli.Env{
			Stdin: strings.NewReader(stdin), Stdout: &stdout, Stderr: &stderr, Home: t.TempDir(),
			Getenv: func(k string) string { return map[string]string{cli.URLEnv: srv.URL}[k] },
		})
		return code, stdout.String(), stderr.String()
	}
	return rest, tool, stage
}

// A task's and a tree's journal kept over MCP and the CLI through the real
// REST handler: a retry adds nothing, a tree entry comes from a current
// member, pages follow each other, and the three spellings of the command
// write the same journal.
func TestJournalContract(t *testing.T) {
	rest, tool, stage := setup(t)
	project, err := rest.CreateProject(t.Context(), "App")
	if err != nil {
		t.Fatal(err)
	}
	var tasks []int64
	for _, title := range []string{"Parser", "Printer", "Elsewhere"} {
		task, err := rest.CreateTask(t.Context(), client.CreateTask{Title: title, Prompt: "p", ProjectID: project.ID})
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, task.ID)
	}
	task, member, outsider := tasks[0], tasks[1], tasks[2]
	tree, err := rest.CreateTree(t.Context(), client.NewTree{Title: "Port", Tasks: []contract.TreeMember{{TaskID: task, Needs: []int64{}}, {TaskID: member, Needs: []int64{}}}})
	if err != nil {
		t.Fatal(err)
	}
	must := func(msg string) {
		t.Helper()
		if msg != "" {
			t.Fatal(msg)
		}
	}
	session := contract.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: "th-1"}

	// MCP: a long finding is a preview in the list, whole by id, and added once.
	long := strings.Repeat("界", 700)
	add := map[string]any{"taskId": task, "text": long, "category": "finding", "requestId": "a", "callerSession": session}
	var first, entry contract.JournalEntry
	must(tool("journal_add", add, &first))
	if first.Text != long || first.TaskID == nil || *first.TaskID != task || first.SourceSession == nil || *first.SourceSession != session {
		t.Fatalf("journal_add %+v", first)
	}
	// Both old names still run the tool.
	for _, old := range []string{"append_journal", "append_note"} {
		must(tool(old, add, &entry))
		if entry.ID != first.ID {
			t.Fatalf("%s: a retry added entry %d after %d", old, entry.ID, first.ID)
		}
	}
	add["text"] = "changed"
	if msg := tool("journal_add", add, nil); !strings.Contains(msg, "409") {
		t.Errorf("changed retry: %q", msg)
	}
	var page contract.JournalPage
	must(tool("journal_list", map[string]any{"taskId": task, "category": "finding"}, &page))
	if len(page.Entries) != 1 || !page.Entries[0].Truncated || utf8.RuneCountInString(page.Entries[0].Text) != 600 {
		t.Fatalf("preview %+v", page)
	}
	must(tool("journal_show", map[string]any{"id": first.ID}, &entry))
	if entry.Truncated || entry.Text != long {
		t.Fatalf("journal_show %+v", entry)
	}
	must(tool("journal_add", map[string]any{"treeId": tree.ID, "sourceTaskId": member, "text": "use one lexer", "category": "decision", "requestId": "a"}, &entry))
	if entry.TreeID == nil || *entry.TreeID != tree.ID || entry.TaskID != nil || entry.SourceTaskID == nil || *entry.SourceTaskID != member {
		t.Fatalf("tree entry %+v", entry)
	}
	must(tool("journal_list", map[string]any{"treeId": tree.ID, "filterTaskId": member}, &page))
	if len(page.Entries) != 1 || page.Entries[0].ID != entry.ID {
		t.Fatalf("tree journal of one member %+v", page)
	}
	for _, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"journal_list", map[string]any{}, "exactly one"},
		{"journal_list", map[string]any{"taskId": task, "treeId": tree.ID}, "exactly one"},
		{"journal_list", map[string]any{"taskId": 0}, "positive"},
		{"journal_list", map[string]any{"taskId": task, "filterTaskId": member}, "tree journal"},
		{"journal_list", map[string]any{"treeId": tree.ID, "kind": "wrong"}, "kind"},
		{"journal_list", map[string]any{"treeId": tree.ID, "limit": 101}, "limit"},
		{"journal_add", map[string]any{"treeId": tree.ID, "text": "x"}, "requestId"},
		{"journal_add", map[string]any{"treeId": tree.ID, "text": "x", "requestId": ""}, "requestId"},
		{"journal_add", map[string]any{"treeId": tree.ID, "text": " ", "requestId": "b"}, "text"},
		{"journal_add", map[string]any{"treeId": tree.ID, "text": strings.Repeat("x", 16*1024+1), "requestId": "b"}, "16 KiB"},
		{"journal_add", map[string]any{"treeId": tree.ID, "sourceTaskId": outsider, "text": "x", "requestId": "b"}, "409"},
	} {
		if msg := tool(c.tool, c.args, nil); !strings.Contains(msg, c.want) {
			t.Errorf("%s %.60v: %q, want %q", c.tool, c.args, msg, c.want)
		}
	}

	// CLI: every spelling reaches the same journals.
	taskID, treeID, memberID := fmt.Sprint(task), fmt.Sprint(tree.ID), fmt.Sprint(member)
	run := func(out any, args ...string) {
		t.Helper()
		code, stdout, stderr := stage("from stdin\nline two", append(args, "--json")...)
		if code != 0 {
			t.Fatalf("%v: %d %s", args, code, stderr)
		}
		if err := json.Unmarshal([]byte(stdout), out); err != nil {
			t.Fatal(err)
		}
	}
	var added []int64
	for _, args := range [][]string{
		{"journal", "add", "--task", taskID, "--text", "-"},
		{"task", "journal", taskID, "add", "--text", "-"}, // another key: not a retry
		{"task", "notes", taskID, "append", "--text", "-", "--request-id", "cli"},
	} {
		run(&entry, append(args, "--category", "outcome", "--caller-connection", "1", "--caller-session", "th-2")...)
		if entry.TaskID == nil || *entry.TaskID != task || entry.Text != "from stdin\nline two" || entry.Category != "outcome" ||
			entry.SourceSession == nil || entry.SourceSession.ExternalSessionID != "th-2" {
			t.Fatalf("%v: %+v", args, entry)
		}
		added = append(added, entry.ID)
	}
	if added[0] == added[1] || added[1] == added[2] {
		t.Fatalf("entries %v, want three", added)
	}
	run(&entry, "journal", "add", "--task", taskID, "--text", "-", "--category", "outcome", "--request-id", "cli", "--caller-connection", "1", "--caller-session", "th-2")
	if entry.ID != added[2] {
		t.Fatalf("retry across spellings added %d after %d", entry.ID, added[2])
	}
	for _, args := range [][]string{
		{"journal", "list", "--task", taskID},
		{"task", "journal", taskID, "list"},
	} {
		args = append(args, "--category", "outcome", "--q", "STDIN", "--limit", "2")
		run(&page, args...)
		if len(page.Entries) != 2 || page.Entries[0].ID != added[2] || page.NextCursor == nil {
			t.Fatalf("%v: %+v", args, page)
		}
		run(&page, append(args, "--cursor", *page.NextCursor)...)
		if len(page.Entries) != 1 || page.Entries[0].ID != added[0] || page.NextCursor != nil {
			t.Fatalf("%v, next page: %+v", args, page)
		}
	}
	for _, args := range [][]string{
		{"journal", "--tree", treeID, "--filter-task", memberID},
		{"tree", "notes", treeID, "--task", memberID},
	} {
		run(&page, args...)
		if len(page.Entries) != 1 || page.Entries[0].Text != "use one lexer" {
			t.Fatalf("%v: %+v", args, page)
		}
	}
	id := fmt.Sprint(first.ID)
	for _, c := range []struct {
		args []string
		code int
		want string // in stdout, or in stderr when code is not 0
	}{
		{[]string{"journal", "show", id}, 0, long},
		{[]string{"task", "journal", taskID, "get", id}, 0, long},
		{[]string{"tree", "journal", treeID, "get", id}, 0, long},
		{[]string{"journal", "list", "--task", taskID, "--category", "finding"}, 0, "[preview; use journal show ENTRY_ID for full text]"},
		{[]string{"task", "journal", taskID, "--category", "finding"}, 0, "[preview; use journal ID get ENTRY_ID for full text]"},
		{[]string{"task", "journal", taskID, "--limit", "1"}, 0, "next cursor: "},
		{[]string{"tree", "journal", treeID, "add", "--text", "x", "--source-task", fmt.Sprint(outsider)}, 1, "no longer a member"},
		{[]string{"journal"}, 2, "--task ID or --tree ID"},
		{[]string{"journal", "list", "--task", taskID, "--tree", treeID}, 2, "--task ID or --tree ID"},
		{[]string{"journal", "add", "--task", taskID}, 2, "--text"},
		{[]string{"journal", "list", "--task", taskID, "--limit", "0"}, 2, "--limit"},
		{[]string{"journal", "add", "--task", taskID, "--text", "x", "--request-id", ""}, 1, "requestId"},
		{[]string{"task", "journal"}, 2, "owner id"},
		{[]string{"task", "journal", "0"}, 2, "invalid id"},
		{[]string{"task", "journal", taskID, "get"}, 2, "one entry id"},
		{[]string{"task", "journal", taskID, "add"}, 2, "--text"},
		{[]string{"task", "journal", taskID, "--task", memberID}, 2, "not defined"},
		{[]string{"tree", "journal", treeID, "add", "--text", "x", "--q", "ignored"}, 2, "--text"},
		{[]string{"tree", "journal", treeID, "frob"}, 2, "unknown journal operation"},
	} {
		code, out, stderr := stage("", c.args...)
		if code != 0 {
			out = stderr
		}
		if code != c.code || !strings.Contains(out, c.want) {
			t.Errorf("%v: %d %s", c.args, code, out)
		}
	}
}
