// Package notify is the notify capability (docs/reference/notify.md):
// something an agent tells the user from its task, without an answer.
package notify

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
)

// Capability declares notify. Who may call it and how often is the server's.
var Capability = capability.Capability{
	Name:    "notify",
	Summary: "tell the user something now",
	Help:    help,
	Run:     run,
	Operations: []capability.Operation{{
		Verb: "user", Effect: capability.Write, Runner: true,
		Route: "POST /api/tasks/{id}/notify", Handler: capability.Handle(User),
		Description: "Tell the user one thing worth knowing now, from the session working on a task: a notification on their devices, and you do not wait. Optional and rare: only what they asked to be told or would want to be interrupted for. Need a reply? ask_user. Progress goes in the journal (journal_add), and finishing (report_task) already notifies. The task does not change. Plain text, at most 500 characters, never a secret; 3 per task in 10 minutes, 20 in a day.",
	}},
}

// UserArgs is notify_user.
type UserArgs struct {
	capability.CallerArgs
	TaskID    *int64 `json:"taskId,omitempty" jsonschema:"the task you work on; omitted = your session's task"`
	Text      string `json:"text" jsonschema:"what the user should know, in one or two plain sentences (up to 500 characters; no markdown)"`
	RequestID string `json:"requestId" jsonschema:"required idempotency key; reuse only when retrying identical content"`
}

func User(ctx context.Context, api *capability.API, a UserArgs) (client.UserNotified, error) {
	c, _, err := api.ResolveCaller(ctx, a.CallerArgs)
	if err != nil {
		return client.UserNotified{}, err
	}
	id, err := api.CallerTask(ctx, a.TaskID, c.Session)
	if err != nil {
		return client.UserNotified{}, err
	}
	return api.Client.NotifyUser(ctx, id, a.Text, a.RequestID, c.Session)
}
