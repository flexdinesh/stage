package schedule_test

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/capabilities/schedule"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/capability/captest"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
)

var testDB dbtest.DB

// png is a valid 1x1 PNG.
const png = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\x0bIDATx\x9cc\xf8\x0f\x00\x00\x01\x01\x00\x05\x18\xd8N\x00\x00\x00\x00IEND\xaeB`\x82"

// A schedule run by Stage and one run by agent over MCP and the CLI, through
// the real REST handler: the run configuration is stored, changed and cleared,
// and each run creates the right task.
func TestScheduleContract(t *testing.T) {
	e := captest.New(t, &testDB)
	workspace := e.Workspace("/w/schedule")
	refused := func(name string, args map[string]any, want string) {
		t.Helper()
		if msg := e.Call(name, args, nil); !strings.Contains(msg, want) {
			t.Errorf("%s %v: %q, want %q", name, args, msg, want)
		}
	}
	type args = map[string]any
	image := args{"mimeType": "image/png", "data": base64.StdEncoding.EncodeToString([]byte(png))}
	const edit, show = "schedule_edit", "schedule_show"

	// MCP, run by Stage: a destination, launch options and an image.
	create := args{
		"connectionId": dbtest.T3Connection, "title": "nightly", "prompt": "bump", "notes": "template", "cron": "0 2 * * *", "tz": "UTC",
		"executionConfig": args{"options": []args{{"id": "worktree", "value": true}}}, "images": []args{image},
		"callerSession": args{"connectionId": dbtest.T3Connection, "externalSessionId": "th-1"},
	}
	refused("schedule_create", create, "launch destination required")
	create["workspaceId"] = workspace
	sc := captest.Tool[contract.Schedule](e, "schedule_create", create)
	if sc.NextRunAt == nil || sc.RunBy != contract.RunByStage || sc.WorkspaceID != workspace || sc.Notes != "template" || len(sc.Attachments) != 1 ||
		sc.ExecutionConfig == nil || !sc.ExecutionConfig.Bool("worktree") || sc.OriginSession == nil || sc.OriginSession.ExternalSessionID != "th-1" {
		t.Fatalf("schedule_create %+v", sc)
	}
	first := sc.Attachments[0].ID
	sc = captest.Tool[contract.Schedule](e, edit, args{"id": sc.ID, "title": "weekly", "cron": "@weekly", "paused": true, "images": []args{image}})
	if sc.Title != "weekly" || !sc.Paused || sc.NextRunAt != nil || len(sc.Attachments) != 2 || sc.Attachments[0].ID != first || !sc.ExecutionConfig.Bool("worktree") {
		t.Fatalf("schedule_edit %+v", sc)
	}
	sc = captest.Tool[contract.Schedule](e, edit, args{"id": sc.ID, "executionConfig": nil, "attachmentIds": []int64{first}})
	if len(sc.Attachments) != 1 || sc.ExecutionConfig != nil && len(sc.ExecutionConfig.Options) != 0 {
		t.Fatalf("schedule_edit to the defaults %+v", sc)
	}
	refused(edit, args{"id": sc.ID, "runBy": "robot"}, "invalid runBy")
	run := captest.Tool[client.Task](e, "schedule_run", args{"id": sc.ID}) // paused or not
	if run.ScheduleID == nil || *run.ScheduleID != sc.ID || run.State == contract.StateBacklog || run.OriginSession == nil || *run.OriginSession != *sc.OriginSession {
		t.Fatalf("schedule_run %+v", run)
	}
	detail := captest.Tool[client.ScheduleDetail](e, show, args{"id": sc.ID})
	if detail.Prompt != "bump" || len(detail.Runs) != 1 || detail.Runs[0].Task == nil || detail.Runs[0].Task.ID != run.ID {
		t.Fatalf("schedule_show %+v", detail)
	}

	// Run by agent: no destination, live, and a run waits to be claimed.
	agent := captest.Tool[contract.Schedule](e, "schedule_create", args{"project": "1", "title": "triage", "cron": "0 2 * * *", "tz": "UTC", "runBy": "agent"})
	if agent.RunBy != contract.RunByAgent || agent.ConnectionID != nil || agent.Paused || agent.NextRunAt == nil {
		t.Fatalf("run by agent %+v", agent)
	}
	run = captest.Tool[client.Task](e, "schedule_run", args{"id": agent.ID})
	if run.RunBy != contract.RunByAgent || run.State != contract.StateBacklog || run.ConnectionID != nil {
		t.Fatalf("schedule_run by agent %+v", run)
	}
	for within, want := range map[string]int{"48h": 1, "0s": 0} { // the paused one never counts
		if out := captest.Tool[schedule.ListOut](e, "schedule_list", args{"project": "1", "dueWithin": within}); len(out.Schedules) != want {
			t.Errorf("schedule_list within %s: %+v", within, out)
		}
	}
	refused("schedule_list", args{"dueWithin": "soon"}, "invalid dueWithin")
	agent = captest.Tool[contract.Schedule](e, "update_schedule", args{"id": agent.ID, "runBy": "stage", "paused": true}) // an old name
	if agent.RunBy != contract.RunByStage || !agent.Paused {
		t.Fatalf("to run by Stage %+v", agent)
	}
	refused("update_schedule", args{"id": agent.ID, "bindingId": 1}, "Routing selectors were retired")
	if out := captest.Tool[schedule.PreviewOut](e, "schedule_preview", args{"cron": "@daily", "tz": "UTC"}); len(out.Next) != 3 {
		t.Fatalf("schedule_preview %+v", out)
	}
	if out := captest.Tool[capability.Deleted](e, "schedule_delete", args{"id": agent.ID}); !out.Deleted {
		t.Fatalf("schedule_delete %+v", out)
	}
	if code, out, stderr := e.Stage("", "", "call", "get_schedule", fmt.Sprintf(`{"id":%d}`, sc.ID)); code != 0 || !strings.Contains(out, "weekly") {
		t.Fatalf("call get_schedule: %d %s", code, stderr)
	}

	// CLI: the same configuration as flags, then every spelling.
	shot := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(shot, []byte(png), 0o600); err != nil {
		t.Fatal(err)
	}
	sc = captest.StageJSON[contract.Schedule](e, "", "from stdin", "schedule", "add", "--caller-connection", fmt.Sprint(dbtest.T3Connection), "--caller-session", "th-2", "--connection", fmt.Sprint(dbtest.T3Connection), "--workspace-id", workspace,
		"--title", "sweep", "--prompt", "-", "--notes", "template", "--cron", "0 3 * * *", "--tz", "UTC", "--image", shot,
		"--execution-config", `{"options":[{"id":"worktree","value":true}]}`)
	if sc.Notes != "template" || len(sc.Attachments) != 1 || !sc.ExecutionConfig.Bool("worktree") || sc.OriginSession == nil || sc.OriginSession.ExternalSessionID != "th-2" {
		t.Fatalf("schedule add %+v", sc)
	}
	id := fmt.Sprint(sc.ID)
	sc = captest.StageJSON[contract.Schedule](e, "", "", "schedule", "edit", id, "--notes", "", "--tz", "Europe/Paris", "--image", shot, "--execution-config", "null")
	if sc.Notes != "" || sc.Tz != "Europe/Paris" || len(sc.Attachments) != 2 || sc.ExecutionConfig != nil && len(sc.ExecutionConfig.Options) != 0 {
		t.Fatalf("schedule edit %+v", sc)
	}
	agent = captest.StageJSON[contract.Schedule](e, "", "", "schedule", "create", "--project", "1", "--title", "triage", "--cron", "@daily", "--tz", "UTC", "--run-by", "agent")
	byAgent := fmt.Sprint(agent.ID)
	cmd := func(code int, want string, args ...string) captest.Command {
		return captest.Command{Args: append([]string{"schedule"}, args...), Code: code, Want: want}
	}
	e.Commands([]captest.Command{
		cmd(2, "--title is required", "new", "--cron", "@daily", "--tz", "UTC"),
		cmd(1, "launch destination required", "create", "--title", "x", "--project", "1", "--cron", "@daily", "--tz", "UTC"),
		cmd(2, "clears a configuration on edit", "create", "--title", "x", "--execution-config", "null"),
		cmd(2, "choose --connection or --no-connection", "update", id, "--connection", "1", "--no-connection"),
		cmd(0, "from stdin", "show", id),
		cmd(0, "run by agent", "get", byAgent),
		cmd(1, "", "edit", byAgent, "--run-by", "stage"), // live, with nowhere to launch
		cmd(0, "triage"),
		cmd(0, "sweep", "ls", "--due-within", "48h"),
		cmd(1, "invalid dueWithin", "list", "--due-within", "soon"),
		cmd(0, "  paused", "pause", id),
		cmd(0, "sweep", "resume", id),
		cmd(0, "is ready for an agent to claim", "run", byAgent),
		cmd(0, "T00:00:00Z", "preview", "--cron", "@daily", "--tz", "UTC"),
		cmd(0, "Deleted schedule "+id, "rm", id),
		cmd(0, "Deleted schedule "+byAgent, "delete", byAgent),
		cmd(2, "unknown", "frob"),
	})
}
