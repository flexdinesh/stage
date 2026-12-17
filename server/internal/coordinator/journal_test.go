package coordinator

import (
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
	both := []string{
		"<stage-journal>\n",
		"Use whichever Stage interface you have: the stage CLI (stage context, stage task show, stage task|tree notes; stage call TOOL JSON runs any tool named below), Stage MCP tools (names below), or",
		"If none is reachable, say so and continue; never install one.",
		"get_context is GET /api/connections/{connectionId}/sessions/{externalSessionId}/context",
		"GET and POST /api/tasks/{id}/journal or /api/trees/{id}/journal",
		"HTTP: pass sourceSession {connectionId, externalSessionId} in the journal POST body.",
		"Before read_journal, use get_context or get_task",
		"Whether Stage or an agent runs this task's tree, and this message's delivery path, only decide when and how this session started.",
		"The user watches this session and answers in it",
		"including asking the user when they call for it. Don't treat this launch as unattended.",
		"The task is finished only when everything its prompt and the user's later messages ask for is done and nothing waits on the user.",
		"while a plan or preview awaits approval, or you asked a question or need a go-ahead for the next step, end your turn without reporting.",
		"When the task is finished, report it from this session: stage task complete",
		"if the user then asks for more work on it, reopen it first (stage task reopen",
		"Stage keeps following this session. If the work continues in another session or app, report it from there; Stage then stops following this session.",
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
			want:    []string{"or the HTTP API at http://127.0.0.1:7381/api (MCP at http://127.0.0.1:7381/mcp) on this machine's Stage agent gateway."},
			not:     []string{"stage.example", "unix-socket"}},
		{name: "remote machine with only the gateway socket", publicURL: "https://stage.example", task: t3, remote: true,
			gateway: []string{"unix:///run/user/1000/stage/stage.sock"},
			want:    []string{"or the HTTP API on this machine's Stage agent gateway socket /run/user/1000/stage/stage.sock (curl --unix-socket /run/user/1000/stage/stage.sock http://stage/api/...)."},
			not:     []string{"stage.example", "unix://"}},
		{name: "remote machine with no gateway known", publicURL: "https://stage.example", task: t3, remote: true,
			want: []string{"or the HTTP API through this machine's Stage agent gateway (the CLI and its mcp command find it)."},
			not:  []string{"stage.example"}},
		{"opencode without public url", "", openCode,
			[]string{"Stage taskId: 7. TreeId at launch: 4. ConnectionId: 2.\n", "or the Stage server's HTTP API.", "direct OpenCode MCP supplies it per call", "The stage CLI and its stdio MCP detect it from OPENCODE_SESSION_ID (stage context shows it); otherwise pass --caller-connection 2 --caller-session ID."},
			[]string{"T3CODE_THREAD_ID", "/mcp)", "http", "connectionId: {connectionId}", "{connectionId}:"}, false, nil},
		{"t3 with public url", "https://stage.example/", t3,
			[]string{"Stage taskId: 8. TreeId at launch: none. ConnectionId: 1.\n", "or the HTTP API at https://stage.example/api (MCP at https://stage.example/mcp).", "T3 sets your session id in T3CODE_THREAD_ID; the stage CLI and its stdio MCP detect it (stage context shows it).", "MCP: pass callerSession {connectionId: 1, externalSessionId: $T3CODE_THREAD_ID}", "Stage-Caller-Session: 1:$T3CODE_THREAD_ID"},
			[]string{"OpenCode", "the Stage server's HTTP API", "example//", "callerThreadId", "t3-session-env", "gateway"}, false, nil},
		{"generic hint for a harness without one", "", db.Task{ID: 9, ConnectionID: new(int64(5)), Harness: new("document")},
			[]string{"MCP: pass callerSession {connectionId: 5, externalSessionId: <your session id>}", "Stage-Caller-Session: 5:<your session id>", "STAGE_CALLER_SESSION=5:<your session id>"},
			[]string{"T3CODE_THREAD_ID", "OpenCode", "connectionId: {connectionId}", "{connectionId}:"}, false, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := journalInstructions(tc.task, testAttribution[tc.task.HarnessKind()], httpAPI(tc.publicURL, tc.remote, tc.gateway), "")
			for _, w := range append(both, tc.want...) {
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
	got := journalInstructions(db.Task{ID: 1, ConnectionID: new(int64(1)), Harness: new("opencode")}, opencode.Descriptor.Attribution, httpAPI("", false, nil), "stage-dev")
	want := "the stage-dev CLI (stage-dev context, stage-dev task show, stage-dev task|tree notes; stage-dev call TOOL JSON runs any tool named below), Stage MCP tools (names below), or the Stage server's HTTP API."
	if !strings.Contains(got, want) {
		t.Errorf("missing %q in:\n%s", want, got)
	}
	if strings.Contains(got, "%!") {
		t.Errorf("format error in:\n%s", got)
	}
}

// A task whose review is required at launch says a done report leaves it
// done (ADR 0026); an optional one says nothing about review.
func TestJournalInstructionsReview(t *testing.T) {
	for _, review := range []db.Review{db.ReviewOptional, db.ReviewRequired} {
		got := journalInstructions(db.Task{ID: 1, ConnectionID: new(int64(1)), Harness: new("opencode"), EffectiveReview: review}, opencode.Descriptor.Attribution, httpAPI("", false, nil), "stage")
		if strings.Contains(got, "Review required") != (review == db.ReviewRequired) || strings.Contains(got, "%!") {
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
