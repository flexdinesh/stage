package coordinator

import (
	"fmt"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/opencode"
	"github.com/flexdinesh/stage/server/internal/t3"
)

var testAttribution = map[string]harness.Attribution{t3.Kind: t3.Descriptor.Attribution, opencode.Kind: opencode.Descriptor.Attribution}

func TestJournalInstructionsNameEveryInterface(t *testing.T) {
	tree := int64(4)
	openCode := db.Task{ID: 7, TreeID: &tree, ConnectionID: new(int64(2)), Harness: new("opencode")}
	t3 := db.Task{ID: 8, ConnectionID: new(int64(1)), Harness: new("t3")}
	common := []string{
		"<stage-journal>\n",
		"stage context", "stage call TOOL JSON", "Stage MCP", "never install one",
		"/api/trees/{id}/journal", "sourceSession {connectionId, externalSessionId}",
		"unique requestId", "identical retries",
		"Awaiting answers or approval?", "without reporting", "including follow-ups",
		"Tell subagents to return results to you", "log progress in the journal", "prepare the final deliverable first",
		"A plan suffices only when requested alone",
		"report_task", "Reopen first", "reopen_task",
		"Stage keeps following", "Stage stops following",
	}
	cases := []struct {
		name, publicURL string
		task            db.Task
		want, not       []string
		remote          bool
		gateway         []string
	}{
		{name: "remote machine names its tcp gateway, never the public url", publicURL: "https://stage.example", task: t3, remote: true,
			gateway: []string{"unix:///run/user/1000/stage/stage.sock", "http://127.0.0.1:7381"},
			want:    []string{"http://127.0.0.1:7381/api", "http://127.0.0.1:7381/mcp"},
			not:     []string{"stage.example", "unix-socket"}},
		{name: "remote machine with only the gateway socket", publicURL: "https://stage.example", task: t3, remote: true,
			gateway: []string{"unix:///run/user/1000/stage/stage.sock"},
			want:    []string{"curl --unix-socket '/run/user/1000/stage/stage.sock' http://stage/api/..."},
			not:     []string{"stage.example", "unix://"}},
		{name: "remote machine with no gateway known", publicURL: "https://stage.example", task: t3, remote: true,
			want: []string{"through this machine's Stage agent gateway"},
			not:  []string{"stage.example"}},
		{"opencode without public url", "", openCode,
			[]string{"Stage taskId: 7. TreeId at launch: 4. ConnectionId: 2.\n", "the Stage server's HTTP API", "Direct OpenCode MCP", "callerSession {connectionId: 2, externalSessionId}", "OPENCODE_SESSION_ID", "--caller-connection 2 --caller-session ID"},
			[]string{"T3CODE_THREAD_ID", "/mcp)", "http", "connectionId: {connectionId}", "{connectionId}:"}, false, nil},
		{"t3 with public url", "https://stage.example/", t3,
			[]string{"Stage taskId: 8. TreeId at launch: none. ConnectionId: 1.\n", "https://stage.example/api", "https://stage.example/mcp", "callerSession {connectionId: 1, externalSessionId: $T3CODE_THREAD_ID}", "Stage-Caller-Session: 1:$T3CODE_THREAD_ID"},
			[]string{"OpenCode", "the Stage server's HTTP API", "example//", "callerThreadId", "t3-session-env", "gateway"}, false, nil},
		{"generic hint for a harness without one", "", db.Task{ID: 9, ConnectionID: new(int64(5)), Harness: new("document")},
			[]string{"callerSession {connectionId: 5, externalSessionId: ID}", "Stage-Caller-Session: 5:ID", "STAGE_CALLER_SESSION=5:ID"},
			[]string{"T3CODE_THREAD_ID", "OpenCode", "connectionId: {connectionId}", "{connectionId}:"}, false, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := journalInstructions(tc.task, testAttribution[tc.task.HarnessKind()], httpAPI(tc.publicURL, tc.remote, tc.gateway), "", "")
			want := append(tc.want,
				fmt.Sprintf("GET /api/connections/%d/sessions/{externalSessionId}/context", tc.task.Connection()),
				fmt.Sprintf("GET/POST /api/tasks/%d/journal", tc.task.ID),
				fmt.Sprintf("Stage-Caller-Session: %d:{externalSessionId}", tc.task.Connection()),
				fmt.Sprintf("POST /api/tasks/%d/report", tc.task.ID),
				fmt.Sprintf("/api/tasks/%d/reopen", tc.task.ID),
			)
			for _, w := range append(common, want...) {
				if !strings.Contains(got, w) {
					t.Errorf("missing %q in:\n%s", w, got)
				}
			}
			for _, n := range tc.not {
				if strings.Contains(got, n) {
					t.Errorf("unexpected %q in:\n%s", n, got)
				}
			}
			if strings.Contains(got, "—") {
				t.Error("em dash in journal instructions")
			}
		})
	}
}

func TestJournalInstructionsNameInstalledCLI(t *testing.T) {
	got := journalInstructions(db.Task{ID: 1, ConnectionID: new(int64(1)), Harness: new("opencode")}, opencode.Descriptor.Attribution, httpAPI("", false, nil), "stage-dev", "")
	for _, want := range []string{"stage-dev context", "stage-dev call TOOL JSON", "stage-dev task complete 1 --summary TEXT", "stage-dev task fail 1 --reason TEXT", "stage-dev task reopen 1"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "%!") {
		t.Errorf("format error in:\n%s", got)
	}
}

// A task whose review is required at launch says a done report leaves it
// done (ADR 0026); an optional one says nothing about review.
func TestJournalInstructionsReview(t *testing.T) {
	for _, review := range []db.Review{db.ReviewOptional, db.ReviewRequired} {
		got := journalInstructions(db.Task{ID: 1, ConnectionID: new(int64(1)), Harness: new("opencode"), EffectiveReview: review}, opencode.Descriptor.Attribution, httpAPI("", false, nil), "stage", "")
		if strings.Contains(got, "Review required") != (review == db.ReviewRequired) ||
			strings.Contains(got, "Completion releases dependents") != (review == db.ReviewOptional) || strings.Contains(got, "%!") {
			t.Errorf("review %s:\n%s", review, got)
		}
	}
}

// A task planned with a title only launches with its title as the prompt
// (ADR 0019).
func TestLaunchPromptFallsBackToTitle(t *testing.T) {
	for _, tc := range []struct{ prompt, want string }{
		{"do the thing", "do the thing"},
		{"", "Fix login"},
		{"  \n", "Fix login"},
	} {
		if got := launchPrompt(db.Task{Title: "Fix login", Prompt: tc.prompt}); got != tc.want {
			t.Fatalf("launchPrompt(%q) = %q, want %q", tc.prompt, got, tc.want)
		}
	}
}
