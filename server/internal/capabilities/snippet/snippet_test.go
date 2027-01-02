package snippet_test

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
	"github.com/flexdinesh/stage/server/internal/capabilities/snippet"
	"github.com/flexdinesh/stage/server/internal/capability"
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

// Snippets kept over MCP and the CLI through the real REST handler: an edit
// keeps what it leaves out, null or --no-project makes one global, and a name
// is used once.
func TestSnippetContract(t *testing.T) {
	rest, tool, stage := setup(t)
	project, err := rest.CreateProject(t.Context(), "App")
	if err != nil {
		t.Fatal(err)
	}
	must := func(msg string) {
		t.Helper()
		if msg != "" {
			t.Fatal(msg)
		}
	}

	var sn contract.Snippet
	must(tool("snippet_create", map[string]any{"name": "Review", "body": "review the diff", "projectId": project.ID}, &sn))
	if sn.ID == 0 || sn.Name != "Review" || sn.ProjectID == nil || *sn.ProjectID != project.ID {
		t.Fatalf("snippet_create %+v", sn)
	}
	if msg := tool("snippet_create", map[string]any{"name": "Review", "body": "again"}, nil); !strings.Contains(msg, "already exists") {
		t.Errorf("duplicate name: %q", msg)
	}
	must(tool("snippet_edit", map[string]any{"id": sn.ID, "body": "review it"}, &sn))
	if sn.Body != "review it" || sn.Name != "Review" || sn.ProjectID == nil {
		t.Fatalf("edit keeps the rest: %+v", sn)
	}
	// An old name still runs its tool.
	must(tool("update_snippet", map[string]any{"id": sn.ID, "projectId": nil}, &sn))
	if sn.ProjectID != nil {
		t.Fatalf("null projectId makes it global: %+v", sn)
	}
	must(tool("snippet_show", map[string]any{"id": sn.ID}, &sn))
	if sn.Body != "review it" {
		t.Fatalf("snippet_show %+v", sn)
	}
	var list snippet.ListOut
	must(tool("snippet_list", nil, &list))
	if len(list.Snippets) != 1 || list.Snippets[0].ID != sn.ID {
		t.Fatalf("snippet_list %+v", list)
	}
	var deleted capability.Deleted
	must(tool("snippet_delete", map[string]any{"id": sn.ID}, &deleted))
	if _, err := rest.Snippet(t.Context(), sn.ID); !deleted.Deleted || deleted.ID != sn.ID || !client.IsStatus(err, 404) {
		t.Fatalf("snippet_delete %+v: %v", deleted, err)
	}
	must(tool("snippet_list", nil, &list))
	if list.Snippets == nil || len(list.Snippets) != 0 {
		t.Fatalf("empty list %+v", list)
	}

	projectID := fmt.Sprint(project.ID)
	code, out, stderr := stage("plan first\n", "snippet", "create", "--name", "Plan", "--body-file", "-", "--project", projectID, "--json")
	if err := json.Unmarshal([]byte(out), &sn); err != nil || code != 0 || sn.Body != "plan first\n" || sn.ProjectID == nil {
		t.Fatalf("snippet create: %d %s %s", code, out, stderr)
	}
	id := fmt.Sprint(sn.ID)
	for _, c := range []struct {
		args []string
		code int
		want string // in stdout, or in stderr when code is not 0
	}{
		{nil, 0, "project " + projectID},
		{[]string{"add", "--name", "Plan", "--body", "x"}, 1, "already exists"},
		{[]string{"create", "--name", "No text"}, 2, "--body"},
		{[]string{"edit", id}, 2, "--no-project"},
		{[]string{"edit", id, "--project", projectID, "--no-project"}, 2, "choose --project or --no-project"},
		{[]string{"edit", id, "--name", "Plan first", "--no-project"}, 0, "Plan first\n  global\n\nplan first\n"},
		{[]string{"show", id}, 0, "plan first"},
		{[]string{"rm", id}, 0, "Deleted snippet " + id},
		{[]string{"ls"}, 0, "no snippets"},
		{[]string{"frob"}, 2, "unknown"},
	} {
		code, out, stderr := stage("", append([]string{"snippet"}, c.args...)...)
		if code != 0 {
			out = stderr
		}
		if code != c.code || !strings.Contains(out, c.want) {
			t.Errorf("snippet %v: %d %s", c.args, code, out)
		}
	}
}
