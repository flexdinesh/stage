package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLaunchCommandsRequireExactWorkspace(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/api/harnesses" {
			io.WriteString(w, `{"harnesses":[]}`)
			return
		}
		t.Errorf("incomplete launch destination reached API: %s %s", r.Method, r.URL)
		http.NotFound(w, r)
	}))
	defer srv.Close()
	h := &harness{t: t, url: srv.URL}
	for _, args := range [][]string{
		{"task", "add", "--start"},
		{"schedule", "add", "--cron", "@daily", "--tz", "UTC"},
	} {
		args = append(args, "--project", "1", "--connection", "8", "--title", "Work", "--prompt", "Do it")
		if code, _, stderr := h.run("", args...); code != 1 || !strings.Contains(stderr, "select connectionId and workspaceId from project_list") {
			t.Errorf("%v = %d, %s", args, code, stderr)
		}
	}
}

func TestExactWorkspaceFlags(t *testing.T) {
	const workspace = "ws_second_root"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/harnesses":
			io.WriteString(w, `{"harnesses":[]}`)
		case "GET /api/connections":
			io.WriteString(w, `{"connections":[{"id":7,"active":true},{"id":8,"active":true}]}`)
		case "GET /api/connections/8/capabilities":
			if r.URL.RawQuery != "workspaceId="+workspace {
				t.Errorf("capabilities scope = %s", r.URL.RawQuery)
			}
			io.WriteString(w, `{"models":[{"id":"selected-model","label":"Selected model","available":true}]}`)
		case "POST /api/tasks", "POST /api/schedules", "PATCH /api/tasks/5", "PATCH /api/schedules/5":
			var in struct {
				Title        string          `json:"title"`
				WorkspaceID  json.RawMessage `json:"workspaceId"`
				ConnectionID int64           `json:"connectionId"`
				ProjectID    json.RawMessage `json:"projectId"`
				TreeID       *int64          `json:"treeId"`
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				t.Errorf("decode request: %v", err)
			}
			want := map[string]string{"create": `"` + workspace + `"`, "reselect": `"` + workspace + `"`, "clear": "null", "unchanged": ""}[in.Title]
			if string(in.WorkspaceID) != want || len(in.ProjectID) != 0 {
				t.Errorf("%s %s workspaceId = %s, want %s, projectId = %s", r.Method, r.URL.Path, in.WorkspaceID, want, in.ProjectID)
			}
			if (in.Title == "create" || in.Title == "reselect") && in.ConnectionID != 8 {
				t.Errorf("%s %s connectionId = %d, want 8", r.Method, r.URL.Path, in.ConnectionID)
			}
			if r.Method == "POST" && r.URL.Path == "/api/tasks" && (in.TreeID == nil || *in.TreeID != 12) {
				t.Errorf("member create lost its tree: %+v", in)
			}
			io.WriteString(w, `{"id":5}`)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	h := &harness{t: t, url: srv.URL}
	for _, kind := range []string{"task", "schedule"} {
		create := []string{kind, "add", "--title", "create", "--prompt", "Build it", "--connection", "8", "--workspace-id", workspace, "--execution-config", `{"model":"selected-model"}`}
		if kind == "task" {
			create = append(create, "--tree", "12")
		} else {
			create = append(create, "--cron", "@daily", "--tz", "UTC")
		}
		commands := [][]string{
			create,
			{kind, "edit", "5", "--title", "reselect", "--connection", "8", "--workspace-id", workspace},
			{kind, "edit", "5", "--title", "unchanged"},
		}
		if kind == "task" {
			commands = append(commands, []string{kind, "edit", "5", "--title", "clear", "--workspace-id", ""})
		}
		for _, args := range commands {
			if code, out, stderr := h.run("", args...); code != 0 || stderr != "" {
				t.Errorf("%v = %d, %s, %s", args, code, out, stderr)
			}
		}
	}
}
