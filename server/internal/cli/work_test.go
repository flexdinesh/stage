package cli_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// task activity prints items, the plan and changed files, with counts only
// where they are known.
func TestTaskActivityCommand(t *testing.T) {
	h := newHarness(t)
	now := time.Date(2026, 11, 29, 4, 30, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/tasks/1/activity" || r.URL.Query().Get("limit") != "5" || r.URL.Query().Get("attempt") != "0" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		_ = json.NewEncoder(w).Encode(client.SessionActivity{Activity: execution.Activity{
			Items: []execution.ActivityItem{{ID: "one", At: now, Kind: "command", Title: "Run tests", Preview: "go test"}},
			Plan:  []execution.PlanStep{{Text: "Check result", Status: "done"}},
			Files: []execution.FileChange{
				{Path: "work.go", Additions: 2, Deletions: 1, Status: "modified"},
				{Path: "path-only.go", CountsUnknown: true},
			},
		}})
	}))
	defer srv.Close()
	h.url = srv.URL
	code, stdout, stderr := h.run("", "task", "activity", "1", "--attempt", "0", "--limit", "5")
	for _, want := range []string{now.Format(time.RFC3339), "command", "Run tests", "go test", "Check result", "work.go", "+2 -1"} {
		if code != 0 || !strings.Contains(stdout, want) {
			t.Fatalf("activity missing %q: %d %s %s", want, code, stdout, stderr)
		}
	}
	if !strings.Contains(stdout, "  path-only.go\n") {
		t.Fatalf("activity should list the path alone: %s", stdout)
	}
	code, stdout, stderr = h.run("", "task", "activity", "1", "--attempt", "0", "--limit", "5", "--json")
	out := decode[client.SessionActivity](t, stdout)
	if code != 0 || len(out.Activity.Items) != 1 || out.Activity.Items[0].ID != "one" {
		t.Fatalf("activity JSON: %d %s %s", code, stdout, stderr)
	}
}
