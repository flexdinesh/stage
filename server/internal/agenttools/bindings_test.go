package agenttools_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/client"
)

func TestMCPLaunchRequiresExactDestination(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("incomplete launch destination reached API: %s %s", r.Method, r.URL)
		http.NotFound(w, r)
	})
	cs := connect(t, &agenttools.Ops{Client: client.NewInProcess(handler, "https://stage.test")})
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"create_task", map[string]any{"start": true}},
		{"create_schedule", map[string]any{"cron": "@daily", "tz": "UTC"}},
	} {
		tc.args["project"], tc.args["connectionId"], tc.args["title"], tc.args["prompt"] = "1", 7, "Work", "Do it"
		if msg := call(t, cs, tc.tool, tc.args, nil); !strings.Contains(msg, "select connectionId and workspaceId from list_projects") {
			t.Errorf("%s %v: expected destination repair guidance, got %q", tc.tool, tc.args, msg)
		}
	}
}
