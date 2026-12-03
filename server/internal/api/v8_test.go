package api_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/t3"
)

// API v8 removed the legacy T3 model inputs: each is a 400 that names the
// replacement, on task and schedule create and update.
func TestRemovedModelFieldsNameTheReplacement(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/v8")
	tk := e.task(p.ID, "A", nil)
	var sc schedule
	e.must("POST", "/api/schedules", e.taskBody(p.ID, "s", map[string]any{"prompt": "p", "cron": "0 2 * * *", "tz": "UTC"}), 201, &sc)
	for _, field := range []string{"providerInstanceId", "model", "modelOptions", "runtimeMode", "interactionMode"} {
		want := field + " was removed in API v8; send executionConfig with connectionId"
		for _, req := range []struct {
			method, path string
			body         map[string]any
		}{
			{"POST", "/api/tasks", map[string]any{"projectId": p.ID, "title": "x", "prompt": "y", "connectionId": dbtest.T3Connection}},
			{"PATCH", fmt.Sprintf("/api/tasks/%d", tk.ID), map[string]any{}},
			{"POST", "/api/schedules", map[string]any{"projectId": p.ID, "title": "x", "prompt": "y", "cron": "0 2 * * *", "tz": "UTC"}},
			{"PATCH", fmt.Sprintf("/api/schedules/%d", sc.ID), map[string]any{}},
		} {
			req.body[field] = nil
			if msg := e.refused(req.method, req.path, req.body, 400); msg != want {
				t.Fatalf("%s %s with %s: %q, want %q", req.method, req.path, field, msg, want)
			}
		}
	}
}

// A worktree is a harness launch option: workspace is a 400 that names
// executionConfig.options, on task and schedule create and update.
func TestRemovedWorkspaceFieldNamesLaunchOptions(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/v8-ws")
	tk := e.task(p.ID, "A", nil)
	var sc schedule
	e.must("POST", "/api/schedules", e.taskBody(p.ID, "s", map[string]any{"prompt": "p", "cron": "0 2 * * *", "tz": "UTC"}), 201, &sc)
	for _, req := range []struct {
		method, path string
		body         map[string]any
	}{
		{"POST", "/api/tasks", map[string]any{"projectId": p.ID, "title": "x", "prompt": "y", "connectionId": dbtest.T3Connection}},
		{"PATCH", fmt.Sprintf("/api/tasks/%d", tk.ID), map[string]any{}},
		{"POST", "/api/schedules", map[string]any{"projectId": p.ID, "title": "x", "prompt": "y", "cron": "0 2 * * *", "tz": "UTC"}},
		{"PATCH", fmt.Sprintf("/api/schedules/%d", sc.ID), map[string]any{}},
	} {
		req.body["workspace"] = map[string]any{"type": "worktree", "baseRef": "origin/main"}
		msg := e.refused(req.method, req.path, req.body, 400)
		if !strings.HasPrefix(msg, "workspace was removed in API v8") || !strings.Contains(msg, "executionConfig.options") {
			t.Fatalf("%s %s with workspace: %q", req.method, req.path, msg)
		}
	}
	// The replacement: T3's worktree launch options.
	opts := []map[string]any{{"id": "worktree", "value": true}, {"id": "baseRef", "value": "origin/main"}}
	var created task
	e.must("POST", "/api/tasks", map[string]any{"projectId": p.ID, "title": "x", "prompt": "y", "connectionId": dbtest.T3Connection, "executionConfig": map[string]any{"options": opts}}, 201, &created)
	if created.Config == nil || len(created.Config.Options) != 2 || !strings.Contains(string(created.Config.Options[1]), `"origin/main"`) {
		t.Fatalf("launch options %+v", created.Config)
	}
	if msg := e.refused("POST", "/api/tasks", map[string]any{"projectId": p.ID, "title": "x", "prompt": "y", "connectionId": dbtest.T3Connection, "executionConfig": map[string]any{"options": opts[1:]}}, 400); !strings.Contains(msg, "applies only when worktree is true") {
		t.Fatalf("baseRef without worktree: %q", msg)
	}
}

// A task or schedule may name no harness connection (ADR 0019): backlog
// any agent can claim, or a paused schedule draft. Starting needs both a
// connection and a workspace.
func TestTaskAndScheduleWithoutConnection(t *testing.T) {
	e := newEnv(t)
	var p project
	e.must("POST", "/api/projects", map[string]any{"title": "Unbound"}, 201, &p)
	var created struct {
		ID              int64           `json:"id"`
		ConnectionID    *int64          `json:"connectionId"`
		Harness         *string         `json:"harness"`
		Prompt          string          `json:"prompt"`
		ExecutionConfig json.RawMessage `json:"executionConfig"`
	}
	e.must("POST", "/api/tasks", map[string]any{"projectId": p.ID, "title": "Plan it"}, 201, &created)
	if created.ConnectionID != nil || created.Harness != nil || created.Prompt != "" {
		t.Fatalf("task without connection = %+v", created)
	}
	if msg := e.refused("POST", fmt.Sprintf("/api/tasks/%d/start", created.ID), nil, 409); !strings.Contains(msg, "Choose a connection and workspace") {
		t.Fatalf("start without connection: %q", msg)
	}
	for _, body := range []map[string]any{
		{"projectId": p.ID, "title": "x", "start": true},
		{"projectId": p.ID, "title": "x", "workspaceId": "ws_x"},
		{"projectId": p.ID, "title": "x", "connectionId": nil, "workspaceId": "ws_x"},
	} {
		if msg := e.refused("POST", "/api/tasks", body, 409); !strings.Contains(msg, "Choose a connection and workspace") {
			t.Fatalf("create %v: %q", body, msg)
		}
	}
	e.refused("POST", "/api/tasks", map[string]any{"projectId": p.ID, "title": "x", "executionConfig": map[string]any{"model": ""}}, 400)

	// A task on a connection can drop it in backlog: workspace and config go too.
	var planned struct {
		ID           int64  `json:"id"`
		ConnectionID *int64 `json:"connectionId"`
	}
	e.must("POST", "/api/tasks", map[string]any{"projectId": p.ID, "title": "On T3", "prompt": "p", "connectionId": dbtest.T3Connection}, 201, &planned)
	if planned.ConnectionID == nil || *planned.ConnectionID != dbtest.T3Connection {
		t.Fatalf("planned on T3 = %+v", planned)
	}
	e.must("PATCH", fmt.Sprintf("/api/tasks/%d", planned.ID), map[string]any{"connectionId": nil, "workspaceId": nil}, 200, &created)
	if created.ConnectionID != nil || created.Harness != nil {
		t.Fatalf("cleared connection = %+v", created)
	}
	e.refused("PATCH", fmt.Sprintf("/api/tasks/%d", planned.ID), map[string]any{"connectionId": nil, "workspaceId": "ws_x"}, 409)

	// Claiming needs neither a connection nor a workspace.
	var claim struct {
		Created bool `json:"created"`
	}
	e.must("POST", fmt.Sprintf("/api/tasks/%d/claim", planned.ID), nil, 201, &claim)

	// A schedule with no harness is a paused draft until it has one.
	sched := map[string]any{"projectId": p.ID, "title": "x", "cron": "0 2 * * *", "tz": "UTC"}
	if msg := e.refused("POST", "/api/schedules", sched, 409); !strings.Contains(msg, "Choose a connection and workspace") {
		t.Fatalf("unpaused schedule without connection: %q", msg)
	}
	sched["paused"] = true
	var draft struct {
		ID           int64  `json:"id"`
		ConnectionID *int64 `json:"connectionId"`
		Paused       bool   `json:"paused"`
	}
	e.must("POST", "/api/schedules", sched, 201, &draft)
	if draft.ConnectionID != nil || !draft.Paused {
		t.Fatalf("schedule draft = %+v", draft)
	}
	e.refused("PATCH", fmt.Sprintf("/api/schedules/%d", draft.ID), map[string]any{"paused": false}, 409)
	e.refused("POST", fmt.Sprintf("/api/schedules/%d/run", draft.ID), nil, 409)
	sched["connectionId"] = dbtest.T3Connection
	e.refused("POST", "/api/schedules", sched, 409) // a connection needs its workspace
}

// connectionId and executionConfig choose the harness and its config, on
// T3 like any other harness.
func TestConnectionAndExecutionConfigOnT3(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/t3")
	cfg := map[string]any{"model": t3.ModelKey("claude", "claude-haiku-5-5"), "options": []map[string]any{{"id": "effort", "value": "low"}}}
	var tk struct {
		task
		ConnectionID int64 `json:"connectionId"`
	}
	e.must("POST", "/api/tasks", map[string]any{"projectId": p.ID, "title": "A", "prompt": "p", "connectionId": dbtest.T3Connection, "workspaceId": p.workspaceID(), "executionConfig": cfg}, 201, &tk)
	if tk.ConnectionID != dbtest.T3Connection || tk.Config == nil || tk.Config.Model != t3.ModelKey("claude", "claude-haiku-5-5") || len(tk.Config.Options) != 1 {
		t.Fatalf("task %+v", tk)
	}
	var started task
	e.must("POST", fmt.Sprintf("/api/tasks/%d/start", tk.ID), nil, 200, &started)
	d, err := e.fake.ReadThread(t.Context(), *started.ExternalSessionID)
	if err != nil || d.ProviderInstanceID != "claude" || d.Model != "claude-haiku-5-5" {
		t.Fatalf("launched %+v %v", d, err)
	}
	var sc struct {
		ID           int64       `json:"id"`
		ConnectionID int64       `json:"connectionId"`
		Config       *execConfig `json:"executionConfig"`
	}
	e.must("POST", "/api/schedules", map[string]any{"projectId": p.ID, "title": "s", "prompt": "p", "cron": "0 2 * * *", "tz": "UTC", "connectionId": dbtest.T3Connection, "workspaceId": p.workspaceID(), "executionConfig": cfg}, 201, &sc)
	if sc.ConnectionID != dbtest.T3Connection || sc.Config == nil || sc.Config.Model != t3.ModelKey("claude", "claude-haiku-5-5") {
		t.Fatalf("schedule %+v", sc)
	}
}

// The same inputs choose a non-T3 harness.
func TestConnectionAndExecutionConfigOnAnotherHarness(t *testing.T) {
	e, _, _, textConn, projectID := imagesEnv(t)
	cfg := map[string]any{"model": "m"}
	var tk struct {
		task
		ConnectionID int64 `json:"connectionId"`
	}
	e.must("POST", "/api/tasks", map[string]any{"projectId": projectID, "title": "A", "prompt": "p", "connectionId": textConn, "workspaceId": db.WorkspaceID(textConn, "repo", hostedWorkspace), "executionConfig": cfg}, 201, &tk)
	if tk.ConnectionID != textConn || tk.Config == nil || tk.Config.Model != "m" {
		t.Fatalf("task %+v", tk)
	}
	var sc struct {
		ConnectionID int64       `json:"connectionId"`
		Config       *execConfig `json:"executionConfig"`
	}
	e.must("POST", "/api/schedules", map[string]any{"projectId": projectID, "title": "s", "prompt": "p", "cron": "0 2 * * *", "tz": "UTC", "connectionId": textConn, "workspaceId": db.WorkspaceID(textConn, "repo", hostedWorkspace), "executionConfig": cfg}, 201, &sc)
	if sc.ConnectionID != textConn || sc.Config == nil || sc.Config.Model != "m" {
		t.Fatalf("schedule %+v", sc)
	}
}

// API v8 removed the T3-only routes.
func TestT3RoutesRemoved(t *testing.T) {
	e := newEnv(t)
	e.must("GET", "/api/catalog", nil, 404, nil)
	// "t3" is no connection id: the generic connection route refuses it.
	if msg := e.refused("GET", "/api/connections/t3/workspaces", nil, 400); !strings.Contains(msg, "connection") {
		t.Fatalf("t3 workspaces %q", msg)
	}
}
