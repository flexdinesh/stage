package note_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/capabilities/note"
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

// A note kept by an agent over MCP and by a person and an agent over the CLI,
// through the real REST handler: who changed it last is right, edits land in
// place, and nobody overwrites text they have not read.
func TestNoteContract(t *testing.T) {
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
	project, err := rest.CreateProject(t.Context(), "App")
	if err != nil {
		t.Fatal(err)
	}
	task, err := rest.CreateTask(t.Context(), client.CreateTask{Title: "Ship", Prompt: "p", ProjectID: project.ID})
	if err != nil {
		t.Fatal(err)
	}

	st, ct := mcp.NewInMemoryTransports()
	if _, err := agenttools.NewServer(&agenttools.Ops{Client: rest.AsToolTransport()}).Connect(t.Context(), st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	// tool calls an MCP tool, decodes its result into out and returns its error.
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
	person, agent := "", "th-1" // the harness session variable of who runs the CLI
	stage := func(session, stdin string, args ...string) (int, string, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := cli.Run(t.Context(), args, cli.Env{
			Stdin: strings.NewReader(stdin), Stdout: &stdout, Stderr: &stderr, Home: t.TempDir(),
			Getenv: func(k string) string {
				return map[string]string{cli.URLEnv: srv.URL, t3.Descriptor.Attribution.Env: session}[k]
			},
		})
		return code, stdout.String(), stderr.String()
	}
	cliNote := func(session, stdin string, args ...string) (n contract.Note) {
		t.Helper()
		code, out, stderr := stage(session, stdin, append(append([]string{"note"}, args...), "--json")...)
		if code != 0 {
			t.Fatalf("note %v: %d %s", args, code, stderr)
		}
		if err := json.Unmarshal([]byte(out), &n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	must := func(msg string) {
		t.Helper()
		if msg != "" {
			t.Fatal(msg)
		}
	}

	// MCP: an agent leaves steps for the task, which bring its project.
	var n contract.Note
	must(tool("note_create", map[string]any{"title": "Finish the release", "taskId": task.ID, "body": "- [ ] Add the DNS record\n- [ ] Turn it on"}, &n))
	if n.TaskID == nil || *n.TaskID != task.ID || n.ProjectID == nil || *n.ProjectID != project.ID || n.UpdatedBy != contract.ByAgent || n.Unticked != 2 {
		t.Fatalf("note_create %+v", n)
	}
	read := n.Revision
	must(tool("note_tick", map[string]any{"id": n.ID, "items": []int{1}, "done": true, "revision": read}, &n))
	must(tool("note_edit", map[string]any{"id": n.ID, "edits": []map[string]any{{"old": "Turn it on", "new": "Turn on the flag"}}, "append": "- [ ] Tell support", "projectId": nil}, &n))
	if n.Body != "- [x] Add the DNS record\n- [ ] Turn on the flag\n- [ ] Tell support" || n.ProjectID != nil || n.TaskID == nil {
		t.Fatalf("note_edit %+v", n)
	}
	if msg := tool("note_edit", map[string]any{"id": n.ID, "body": "mine", "revision": read}, nil); !strings.Contains(msg, "Read it again") {
		t.Errorf("stale body: %q", msg)
	}
	if msg := tool("note_edit", map[string]any{"id": n.ID, "body": "mine"}, nil); !strings.Contains(msg, "revision") {
		t.Errorf("body without a revision: %q", msg)
	}
	for label, c := range map[string]struct {
		args map[string]any
		want int
	}{
		"task":      {map[string]any{"task": task.ID, "unticked": true}, 1},
		"text":      {map[string]any{"q": "dns"}, 1},
		"project":   {map[string]any{"project": project.Title}, 0},
		"not there": {map[string]any{"status": "archived"}, 0},
	} {
		var list note.ListOut
		must(tool("note_list", c.args, &list))
		if list.Notes == nil || len(list.Notes) != c.want {
			t.Errorf("note_list by %s: %+v", label, list)
		}
	}
	var ref agenttools.RefOut
	must(tool("read_ref", map[string]any{"ref": fmt.Sprintf("stage://notes/%d", n.ID)}, &ref))
	if ref.Kind != "note" || ref.Note == nil || ref.Note.Body != n.Body {
		t.Fatalf("read_ref %+v", ref)
	}
	must(tool("note_archive", map[string]any{"id": n.ID}, &n))
	if n.ArchivedAt == nil {
		t.Fatalf("note_archive %+v", n)
	}
	// An old name still runs its tool, over MCP and stage call.
	must(tool("archive_note", map[string]any{"id": n.ID, "archived": false}, &n))
	if n.ArchivedAt != nil {
		t.Fatalf("restored %+v", n)
	}
	if code, out, stderr := stage(person, "", "call", "get_note", fmt.Sprintf(`{"id":%d}`, n.ID)); code != 0 || !strings.Contains(out, "Tell support") {
		t.Fatalf("call get_note: %d %s", code, stderr)
	}
	must(tool("note_delete", map[string]any{"id": n.ID}, new(any)))
	if _, err := rest.Note(t.Context(), n.ID); !client.IsStatus(err, 404) {
		t.Fatalf("deleted note: %v", err)
	}

	// CLI: text from stdin, ticks by number, old verb spellings.
	n = cliNote(agent, "Before launch\n\n- [ ] Pay, live\n- [ ] Invoice\n", "create", "--title", "Checkout", "--body-file", "-")
	if len(n.Items) != 2 || n.Items[0].Text != "Pay, live" || n.UpdatedBy != contract.ByAgent {
		t.Fatalf("created %+v", n)
	}
	id := fmt.Sprint(n.ID)
	n = cliNote(person, "", "tick", id, "2", "1")
	if n.Unticked != 0 || n.UpdatedBy != contract.ByUser {
		t.Fatalf("ticked %+v", n)
	}
	cliNote(agent, "", "edit", id, "--replace", "Pay, live", "--with", "Pay by card", "--replace", "Before launch", "--with", "Before the launch")
	n = cliNote(agent, "", "append", id, "- [ ] Refund")
	if n.Body != "Before the launch\n\n- [x] Pay by card\n- [x] Invoice\n- [ ] Refund" {
		t.Fatalf("edited %q", n.Body)
	}
	for _, c := range []struct {
		args []string
		code int
		want string // in stdout, or in stderr when code is not 0
	}{
		{[]string{"show", id}, 0, "  3  - [ ] Refund\n"},
		{[]string{"show", id}, 0, "revision 4 by agent"},
		{[]string{"show", id, "--raw"}, 0, n.Body + "\n"},
		{[]string{"edit", id, "--body", "all new"}, 2, "--revision"},
		{[]string{"edit", id, "--body", "all new", "--revision", "1"}, 1, "Read it again"},
		{[]string{"archive", id}, 0, "archived"},
		{nil, 0, "no notes"},
		{[]string{"ls", "--status", "all", "--q", "refund", "--unticked"}, 0, "2 of 3"},
		{[]string{"rm", id}, 0, "Deleted note " + id},
	} {
		code, out, stderr := stage(person, "", append([]string{"note"}, c.args...)...)
		if code != 0 {
			out = stderr
		}
		if code != c.code || !strings.Contains(out, c.want) {
			t.Errorf("note %v: %d %s", c.args, code, out)
		}
	}
}
