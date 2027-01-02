package agenttools_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	capharness "github.com/flexdinesh/stage/server/internal/capabilities/harness"
	"github.com/flexdinesh/stage/server/internal/capabilities/project"
	taskcap "github.com/flexdinesh/stage/server/internal/capabilities/task"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
)

type exactWorkspaceHarness struct{ callerHarness }

func (*exactWorkspaceHarness) Workspaces(context.Context) ([]execution.WorkspaceInfo, error) {
	return []execution.WorkspaceInfo{
		{ID: "external", Title: "Root one", WorkspaceRoot: "volume://remote/one"},
		{ID: "external", Title: "Root two", WorkspaceRoot: "volume://remote/two"},
	}, nil
}

func (*exactWorkspaceHarness) FeaturesForWorkspace(_ context.Context, _, root string) (execution.Capabilities, error) {
	model := strings.TrimPrefix(root, "volume://remote/")
	return execution.Capabilities{Models: []execution.Model{{Choice: execution.Choice{
		ID: model, Availability: execution.Availability{Available: true},
	}}}}, nil
}

func TestMCPExactDestinations(t *testing.T) {
	e := harnessEnv(t, &exactWorkspaceHarness{})
	p := e.project("/w/origin")
	caller := e.t3(e.session(p, "Planner"))
	if _, err := e.client.Workspaces(t.Context(), 7); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &capability.API{Client: e.client})
	var catalog project.ListOut
	mustCall(t, cs, "project_list", nil, &catalog)
	workspace, group := map[string]string{}, map[string]int64{}
	for _, d := range catalog.Destinations {
		if d.ConnectionID != 7 {
			continue
		}
		if !d.Available || d.WorkspaceID == "" || d.GroupProjectID == nil {
			t.Fatalf("expected an available, grouped exact destination, got %+v", d)
		}
		workspace[d.Title], group[d.Title] = d.WorkspaceID, *d.GroupProjectID
	}
	one, two := workspace["Root one"], workspace["Root two"]
	if one == "" || two == "" || one == two || group["Root one"] == group["Root two"] {
		t.Fatalf("same native ID needs distinct exact selectors and groups: %+v, %+v", workspace, group)
	}
	var connectionModels capharness.ModelsOut
	mustCall(t, cs, "harness_models", map[string]any{"connectionId": 7}, &connectionModels)
	if connectionModels.Capabilities == nil || !slices.ContainsFunc(connectionModels.Capabilities.Models, func(m execution.Model) bool {
		return m.ID == "remote-model"
	}) {
		t.Fatalf("connection-wide models: %+v", connectionModels.Capabilities)
	}
	for selector, want := range map[string]string{one: "one", two: "two"} {
		var models capharness.ModelsOut
		mustCall(t, cs, "harness_models", map[string]any{"connectionId": 7, "workspaceId": selector}, &models)
		if models.Capabilities == nil || len(models.Capabilities.Models) != 1 || models.Capabilities.Models[0].ID != want {
			t.Fatalf("harness_models for %s = %+v, want %s", selector, models.Capabilities, want)
		}
	}

	var root client.Task
	mustCall(t, cs, "task_create", map[string]any{"project": fmt.Sprint(p.ID), "connectionId": 1, "title": "Root", "prompt": "plan"}, &root)
	if root.ProjectID != p.ID || root.Connection() != 1 || root.WorkspaceID != "" || root.State != db.StateBacklog {
		t.Fatalf("unresolved backlog: %+v", root)
	}
	if msg := call(t, cs, "task_start", map[string]any{"id": root.ID}, nil); !strings.Contains(msg, "Choose a connection and workspace before launching") {
		t.Fatalf("unresolved backlog launch: %q", msg)
	}
	var tree client.TreeDetail
	mustCall(t, cs, "tree_create", map[string]any{"title": "Plan", "tasks": []map[string]any{{"id": root.ID}}}, &tree)
	args := map[string]any{
		"workspaceId": "", "callerSession": caller, "title": "Exact member", "prompt": "work", "treeId": tree.ID,
	}
	if msg := call(t, cs, "task_create", args, nil); !strings.Contains(msg, "workspaceId is empty") {
		t.Fatalf("an empty selector fell back to caller context: %s", msg)
	}
	args["workspaceId"] = one
	if msg := call(t, cs, "task_create", args, nil); !strings.Contains(msg, "connectionId is required") {
		t.Fatalf("a workspace selector used the caller's connection: %s", msg)
	}
	args["connectionId"] = 1
	if msg := call(t, cs, "task_create", args, nil); !strings.Contains(msg, "workspace is unavailable") {
		t.Fatalf("the caller connection admitted another connection's workspace: %s", msg)
	}
	args["connectionId"] = 7
	args["executionConfig"] = map[string]any{"model": "one"}
	var task client.Task
	mustCall(t, cs, "task_create", args, &task)
	if task.Connection() != 7 || task.WorkspaceID != one || task.ProjectID == 0 || task.ProjectID == p.ID ||
		task.TreeID == nil || *task.TreeID != tree.ID || task.OriginSession == nil || *task.OriginSession != *caller {
		t.Fatalf("exact member: %+v", task)
	}
	var listed taskcap.ListOut
	mustCall(t, cs, "task_list", nil, &listed)
	if !slices.ContainsFunc(listed.Tasks, func(row taskcap.Row) bool { return row.ID == task.ID && row.WorkspaceID == one }) {
		t.Fatalf("task_list lost the exact destination: %+v", listed.Tasks)
	}
	var schedule db.Schedule
	mustCall(t, cs, "schedule_create", map[string]any{
		"connectionId": 7, "workspaceId": one, "callerSession": caller, "title": "Exact schedule", "prompt": "work", "cron": "@daily", "tz": "UTC",
	}, &schedule)
	if schedule.WorkspaceID != one || schedule.ProjectID != task.ProjectID || schedule.OriginSession == nil || *schedule.OriginSession != *caller {
		t.Fatalf("exact schedule: %+v", schedule)
	}

	for tool, id := range map[string]int64{"task_edit": task.ID, "schedule_edit": schedule.ID} {
		var updated struct {
			WorkspaceID string `json:"workspaceId"`
			ProjectID   int64  `json:"projectId"`
		}
		mustCall(t, cs, tool, map[string]any{
			"id": id, "connectionId": 7, "workspaceId": two, "executionConfig": map[string]any{"model": "two"},
		}, &updated)
		// Another workspace moves the work to its project, as creating it there would.
		if updated.WorkspaceID != two || updated.ProjectID != group["Root two"] {
			t.Fatalf("%s reselect: %+v", tool, updated)
		}
		mustCall(t, cs, tool, map[string]any{"id": id, "title": "Renamed"}, &updated)
		if updated.WorkspaceID != two {
			t.Fatalf("%s lost the pin on an unrelated edit: %+v", tool, updated)
		}
		clear := map[string]any{"id": id, "workspaceId": nil, "executionConfig": map[string]any{}}
		if tool == "schedule_edit" {
			if msg := call(t, cs, tool, clear, nil); !strings.Contains(msg, "Choose a connection and workspace before launching") {
				t.Fatalf("schedule accepted a cleared workspace: %q", msg)
			}
			continue
		}
		updated.WorkspaceID = ""
		mustCall(t, cs, tool, clear, &updated)
		if updated.WorkspaceID != "" || updated.ProjectID != group["Root two"] {
			t.Fatalf("%s clear: %+v", tool, updated)
		}
	}
}

// task_create leaves out a default model the chosen workspace does not offer.
func TestCreateTaskSkipsUnavailableDefault(t *testing.T) {
	e := harnessEnv(t, &exactWorkspaceHarness{})
	p := e.project("/w/origin")
	if _, err := e.client.Workspaces(t.Context(), 7); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.SetNewTaskConfig(t.Context(), 7, &execution.Config{Model: "one"}); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &capability.API{Client: e.client})
	for root, want := range map[string]string{"volume://remote/one": "one", "volume://remote/two": ""} {
		args := map[string]any{"project": fmt.Sprint(p.ID), "connectionId": 7, "workspaceId": db.WorkspaceID(7, "external", root), "title": root, "prompt": "p"}
		var task client.Task
		mustCall(t, cs, "task_create", args, &task)
		if task.ExecutionConfig == nil || task.ExecutionConfig.Model != want {
			t.Fatalf("%s: %+v, want model %q", root, task.ExecutionConfig, want)
		}
		args["executionConfig"] = map[string]any{"model": "one"}
		if msg := call(t, cs, "task_create", args, nil); want == "" && !strings.Contains(msg, "model one") {
			t.Fatalf("explicit unavailable model accepted: %q", msg)
		}
	}
}
