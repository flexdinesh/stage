package notify_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/capability/captest"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
)

var testDB dbtest.DB

// An agent tells the user something about the task its session claimed, over
// the CLI and MCP, without naming the task.
func TestNotifyContract(t *testing.T) {
	e := captest.New(t, &testDB)
	project, err := e.REST.CreateProject(t.Context(), "App")
	if err != nil {
		t.Fatal(err)
	}
	task, err := e.REST.CreateTask(t.Context(), client.CreateTask{Title: "Deploy", Prompt: "p", ProjectID: project.ID})
	if err != nil {
		t.Fatal(err)
	}
	asAgent := func(args ...string) []string {
		return append(args, "--caller-connection", fmt.Sprint(dbtest.T3Connection), "--caller-session", "th-1")
	}
	captest.StageJSON[client.TaskClaim](e, "", "", asAgent("task", "claim", fmt.Sprint(task.ID))...)

	if got := captest.StageJSON[client.UserNotified](e, "", "Staging is up.\n", asAgent("notify", "user", "-")...); !got.Notified {
		t.Errorf("notify user %+v", got)
	}
	caller := map[string]any{"connectionId": dbtest.T3Connection, "externalSessionId": "th-1"}
	message := map[string]any{"text": "The migration ran.", "requestId": "n-1", "callerSession": caller}
	for range 2 { // a retry tells the user nothing new
		if got := captest.Tool[client.UserNotified](e, "notify_user", message); !got.Notified {
			t.Errorf("notify_user %+v", got)
		}
	}
	rows, err := e.Store.ListNotifications(t.Context(), 100, nil)
	if err != nil {
		t.Fatal(err)
	}
	var messages []string
	for _, n := range rows {
		if n.Text != nil {
			messages = append(messages, *n.Text)
		}
	}
	if strings.Join(messages, "|") != "The migration ran.|Staging is up." {
		t.Errorf("messages %q", messages)
	}

	if msg := e.Call("notify_user", map[string]any{"text": "Hi", "requestId": "n-2"}, nil); !strings.Contains(msg, "pass the task id") {
		t.Errorf("notify_user without a session or task: %q", msg)
	}
	e.Commands([]captest.Command{
		{Args: []string{"notify", "user", "Hi", "--task", fmt.Sprint(task.ID)}, Code: 1, Want: "can notify the user"},
		{Args: []string{"notify", "user"}, Code: 2, Want: "want one TEXT"},
		{Args: []string{"notify"}, Code: 2, Want: "want user"},
		{Args: []string{"notify", "--help"}, Want: "stage notify user TEXT"},
	})
}
