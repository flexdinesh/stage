package api_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/t3"
)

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

// An edit refuses what a create refuses inside executionConfig, and takes back
// the stored one as the API returned it.
func TestEditRefusesUnknownExecutionConfigFields(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/strict")
	for path, body := range map[string]map[string]any{
		"/api/tasks":     {},
		"/api/schedules": {"cron": "0 2 * * *", "tz": "UTC"},
	} {
		maps.Copy(body, map[string]any{
			"projectId": p.ID, "title": "A", "prompt": "p", "connectionId": dbtest.T3Connection, "workspaceId": p.workspaceID(),
			"executionConfig": map[string]any{"model": t3.ModelKey("claude", "claude-haiku-5-5"), "options": []map[string]any{{"id": "effort", "value": "low"}}},
		})
		var made struct {
			ID     int64           `json:"id"`
			Config json.RawMessage `json:"executionConfig"`
		}
		e.must("POST", path, body, 201, &made)
		item := fmt.Sprintf("%s/%d", path, made.ID)
		for _, config := range []map[string]any{
			{"modle": "x"},
			{"options": []map[string]any{{"id": "effort", "value": "low", "label": "Low"}}},
		} {
			body["executionConfig"] = config
			want := e.refused("POST", path, body, 400)
			if got := e.refused("PATCH", item, map[string]any{"executionConfig": config}, 400); got != want || !strings.Contains(got, "unknown field") {
				t.Errorf("PATCH %s %v: %q, want %q", item, config, got, want)
			}
		}
		var kept struct {
			Config json.RawMessage `json:"executionConfig"`
		}
		e.must("PATCH", item, map[string]any{"executionConfig": made.Config}, 200, &kept)
		if string(kept.Config) != string(made.Config) {
			t.Errorf("PATCH %s: %s, want %s", item, kept.Config, made.Config)
		}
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
