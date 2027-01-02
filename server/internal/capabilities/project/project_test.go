package project_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/capabilities/project"
	"github.com/flexdinesh/stage/server/internal/capability/captest"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/t3"
)

var testDB dbtest.DB

// folders is a harness that adds one kind of workspace: an existing folder.
type folders struct {
	execution.Adapter
	rows     []execution.WorkspaceInfo
	requests []execution.WorkspaceAddRequest
}

func (*folders) Features(context.Context) (execution.Capabilities, error) {
	return execution.Capabilities{
		Operations: map[execution.Op]execution.Availability{execution.OpWorkspaceAdd: {Available: true}},
		WorkspaceSources: []execution.WorkspaceSource{{
			ID: "folder", Label: "Existing folder", Confirm: "Trust it?", Availability: execution.Availability{Available: true},
			Input: []execution.Field{{ID: "path", Label: "Folder", Kind: execution.FieldPath, Required: true}},
		}},
	}, nil
}

func (f *folders) Workspaces(context.Context) ([]execution.WorkspaceInfo, error) { return f.rows, nil }

func (f *folders) AddWorkspace(_ context.Context, r execution.WorkspaceAddRequest) (execution.WorkspaceAdded, error) {
	f.requests = append(f.requests, r)
	var in struct{ Path string }
	_ = json.Unmarshal(r.Input, &in)
	info := execution.WorkspaceInfo{ID: in.Path, Title: "added", WorkspaceRoot: in.Path}
	f.rows = append(f.rows, info)
	return execution.WorkspaceAdded{Workspace: info, Message: "added " + in.Path}, nil
}

// An agent over MCP and a person over the CLI keep projects, move a workspace
// between them and have a harness add one, through the real REST handler:
// nothing moves without its preview, no answer shows an agent a path, and a
// repeated command is the same request.
func TestProjectContract(t *testing.T) {
	harness := &folders{Adapter: t3.NewAdapter(t3.NewFake()), rows: []execution.WorkspaceInfo{
		{ID: "alpha", Title: "alpha", WorkspaceRoot: "/w/alpha"}, {ID: "beta", Title: "beta", WorkspaceRoot: "/w/beta"},
		{ID: "beta-2", Title: "beta", WorkspaceRoot: "/v/beta"},
	}}
	s := captest.New(t, &testDB, captest.WithAdapter(harness))
	if _, err := s.Engine.Discovery.FullSync(t.Context()); err != nil {
		t.Fatal(err)
	}

	// Lifecycle: an omitted field keeps its value.
	p := captest.Tool[contract.ProjectSummary](s, "project_create", map[string]any{"title": " Atlas "})
	if p.ID == 0 || p.Title != "Atlas" || p.ArchivedAt != nil {
		t.Fatalf("project_create %+v", p)
	}
	p = captest.Tool[contract.ProjectSummary](s, "project_edit", map[string]any{"id": p.ID, "archived": true})
	p = captest.Tool[contract.ProjectSummary](s, "project_edit", map[string]any{"id": p.ID, "title": "Atlas 2"})
	if p.Title != "Atlas 2" || p.ArchivedAt == nil {
		t.Fatalf("project_edit %+v", p)
	}
	for archived, want := range map[string]bool{"": false, "true": true, "all": true} {
		groups := captest.Tool[project.GroupListOut](s, "project_group_list", map[string]any{"archived": archived})
		list := captest.Tool[project.ListOut](s, "project_list", map[string]any{"archived": archived})
		if got := slices.ContainsFunc(groups.Groups, func(g contract.ProjectGroupSummary) bool { return g.ID == p.ID }); got != want {
			t.Errorf("group list archived %q has it: %v", archived, got)
		}
		if got := slices.ContainsFunc(list.Groups, func(g contract.ProjectGroupSummary) bool { return g.ID == p.ID }); got != want {
			t.Errorf("list archived %q has it: %v", archived, got)
		}
	}
	for _, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"project_create", map[string]any{"title": ""}, "title is required"},
		{"project_edit", map[string]any{"id": p.ID}, "nothing to change"},
		{"project_show", map[string]any{"id": 999}, "not found"},
		{"project_list", map[string]any{"archived": "nope"}, "invalid archived"},
		{"project_group_list", map[string]any{"archived": "nope"}, "invalid archived"},
		{"project_workspace_sources", map[string]any{"connectionId": 0}, "harness_connections"},
	} {
		if msg := s.Call(c.tool, c.args, nil); !strings.Contains(msg, c.want) {
			t.Errorf("%s %v: %q", c.tool, c.args, msg)
		}
	}
	p = captest.Tool[contract.ProjectSummary](s, "project_edit", map[string]any{"id": p.ID, "archived": false})

	// A merged project's id still reads the project, and its history.
	older, err := s.Store.InsertProject(t.Context(), db.Project{Title: "Older"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Store.MergeProjects(t.Context(), p.ID, older.ID, true); err != nil {
		t.Fatal(err)
	}
	events := captest.Tool[project.EventsOut](s, "project_events", map[string]any{"id": older.ID})
	if len(events.Events) != 1 || events.Events[0].Type != "project_merged" {
		t.Fatalf("project_events %+v", events)
	}
	for _, name := range []string{"project_show", "get_project", "project_group_show", "get_project_group"} {
		got := captest.Tool[contract.ProjectSummary](s, name, map[string]any{"id": older.ID})
		if got.ID != p.ID || got.Title != "Atlas 2" {
			t.Errorf("%s %+v", name, got)
		}
	}

	// Membership: preview, then apply it, in MCP and the CLI.
	workspace := db.WorkspaceID(dbtest.T3Connection, "alpha", "/w/alpha")
	groupOf := func() int64 {
		t.Helper()
		list := captest.Tool[project.ListOut](s, "list_projects", nil)
		for _, d := range list.Destinations {
			if d.WorkspaceID == workspace && d.GroupProjectID != nil {
				return *d.GroupProjectID
			}
		}
		t.Fatalf("no group for %s: %+v", workspace, list)
		return 0
	}
	source := groupOf()
	move := map[string]any{"connectionId": dbtest.T3Connection, "workspaceId": workspace, "targetProjectId": p.ID}
	edit := captest.Tool[contract.GroupEdit](s, "project_membership_preview", move)
	if edit.Applied || edit.Source.ID != source || edit.Target == nil || edit.Target.ID != p.ID || edit.Workspace.Path != "" || groupOf() != source {
		t.Fatalf("preview %+v", edit)
	}
	for token, want := range map[string]string{"": "previewToken is required", "stale": "preview changed"} {
		move["previewToken"] = token
		if msg := s.Call("project_membership_set", move, nil); !strings.Contains(msg, want) {
			t.Errorf("token %q: %q", token, msg)
		}
	}
	move["previewToken"] = edit.PreviewToken
	edit = captest.Tool[contract.GroupEdit](s, "project_membership_set", move)
	if !edit.Applied || edit.Workspace.Path != "" || groupOf() != p.ID {
		t.Fatalf("set %+v", edit)
	}
	flags := []string{"--connection", fmt.Sprint(dbtest.T3Connection), "--workspace-id", workspace, "--json"}
	membership := func(args ...string) (e contract.GroupEdit) {
		t.Helper()
		code, out, stderr := s.Stage("", "", slices.Concat([]string{"project", "membership"}, args, flags)...)
		if err := json.Unmarshal([]byte(out), &e); code != 0 || err != nil {
			t.Fatalf("membership %v: %d %v %s", args, code, err, stderr)
		}
		return e
	}
	// Without a target: a project of its own.
	edit = membership("preview")
	if edit.Target != nil || edit.NewTitle == "" {
		t.Fatalf("separate preview %+v", edit)
	}
	edit = membership("set", "--preview-token", edit.PreviewToken)
	if got := groupOf(); !edit.Applied || edit.Target == nil || got != edit.Target.ID || got == source || got == p.ID {
		t.Fatalf("separated into %d: %+v", got, edit)
	}

	// An agent has the harness add a workspace: its session is on record, the
	// path is not in what it or the project's readers see.
	sources := captest.Tool[project.WorkspaceSourcesOut](s, "project_workspace_sources", map[string]any{"connectionId": dbtest.T3Connection})
	if !sources.Availability.Available || len(sources.Sources) != 1 || sources.Sources[0].Input[0].Kind != execution.FieldPath {
		t.Fatalf("sources %+v", sources)
	}
	add := map[string]any{
		"connectionId": dbtest.T3Connection, "sourceId": "folder", "input": map[string]any{"path": "/w/added"},
		"requestId": " ", "callerSession": map[string]any{"connectionId": dbtest.T3Connection, "externalSessionId": "caller"},
	}
	if msg := s.Call("project_workspace_add", add, nil); !strings.Contains(msg, "requestId is required") {
		t.Errorf("no requestId: %q", msg)
	}
	add["requestId"] = "mcp-1"
	if msg := s.Call("project_workspace_add", add, nil); !strings.Contains(msg, "confirm") || len(harness.requests) != 0 {
		t.Errorf("unconfirmed: %q", msg)
	}
	add["confirmed"] = true
	added := captest.Tool[client.AddedWorkspace](s, "project_workspace_add", add)
	if added.Workspace.Title != "added" || added.Workspace.Path != "" || added.Message != "" || added.Group.ID == 0 || added.Existing ||
		len(harness.requests) != 1 || harness.requests[0].RequestID != "mcp-1" {
		t.Fatalf("added %+v by %+v", added, harness.requests)
	}
	events = captest.Tool[project.EventsOut](s, "project_events", map[string]any{"id": added.Group.ID})
	if e := events.Events; len(e) != 1 || e[0].Type != "workspace_added" || strings.Contains(e[0].Text, "/w/added") ||
		e[0].Cause == nil || e[0].Cause.Session == nil || e[0].Cause.Session.ExternalSessionID != "caller" {
		t.Fatalf("events %+v", events.Events)
	}

	// CLI: a repeated command derives the same request, another input another.
	target := fmt.Sprint(p.ID)
	for _, c := range []struct {
		stdin string
		args  []string
		want  string
	}{
		{`{"path":"/w/cli"}`, []string{"workspaces", "add", "--input", "-", "--project", target}, "Added ws_"},
		{"", []string{"project", "workspace", "add", "--input", `{"path":"/w/cli"}`, "--project", target}, "project #" + target + " Atlas 2"},
		{"", []string{"project", "workspace", "add", "--input", `{"path":"/w/cli2"}`, "--project", target}, "Added ws_"},
		{"", []string{"workspace", "add", "--input", `{"path":"/w/cli3"}`, "--request-id", "mine"}, "Added ws_"},
	} {
		code, out, stderr := s.Stage("", c.stdin, append(c.args, "--connection", fmt.Sprint(dbtest.T3Connection), "--source", "folder", "--confirm")...)
		if code != 0 || !strings.Contains(out, c.want) {
			t.Fatalf("%v: %d %s %s", c.args, code, out, stderr)
		}
	}
	var ids []string
	for _, r := range harness.requests[1:] {
		if !slices.Contains(ids, r.RequestID) {
			ids = append(ids, r.RequestID)
		}
	}
	if len(ids) != 3 || !strings.HasPrefix(ids[0], "workspace-add-") || ids[2] != "mine" {
		t.Fatalf("request ids %v", ids)
	}

	s.SameJSON("project_list", nil, "projects", "ls")
	s.SameJSON("project_show", map[string]any{"id": p.ID}, "project", "show", target)
	s.SameJSON("project_events", map[string]any{"id": p.ID}, "project", "events", target)
	s.SameJSON("project_group_list", map[string]any{"archived": "all"}, "project", "group", "list", "--archived", "all")
	s.SameJSON("project_workspace_sources", map[string]any{"connectionId": 1}, "workspaces", "sources", "--connection", "1")
	s.Commands([]captest.Command{
		{Args: []string{"project"}, Want: "#" + target + "  Atlas 2"},
		{Args: []string{"projects", "ls"}, Want: workspace},
		{Args: []string{"projects", "ls"}, Want: "beta ("}, // same title: told apart
		{Args: []string{"projects", "add", "--title", "Two"}, Want: "Two"},
		{Args: []string{"projects", "edit", target, "--archived", "true"}, Want: "Atlas 2  (archived)"},
		{Args: []string{"projects", "edit", target, "--archived", "maybe"}, Code: 2, Want: "want true or false"},
		{Args: []string{"project", "group", "get", target}, Want: "(archived)"},
		{Args: []string{"workspaces"}, Code: 2, Want: "want --connection ID"},
		{Args: []string{"workspaces", "sources", "--connection", "1"}, Want: "Trust it? (requires --confirm)"},
		{Args: []string{"workspaces", "add", "--connection", "1"}, Code: 2, Want: "--source S"},
		{Args: []string{"workspaces", "add", "--connection", "1", "--source", "folder", "--input", "[]"}, Code: 2, Want: "JSON object"},
		{Args: []string{"project", "membership", "set", "--connection", "1", "--workspace-id", workspace}, Code: 2, Want: "--preview-token"},
		{Args: []string{"projects", "merge", "1", "2"}, Code: 2, Want: "projects merge was retired"},
		{Args: []string{"projects", "workspaces"}, Code: 2, Want: "projects workspaces was retired"},
	})
}
