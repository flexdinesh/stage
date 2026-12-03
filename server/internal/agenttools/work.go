package agenttools

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Reopening work and reading sessions. Agents finish work with report_task
// (ADR 0016); only a person answers, messages or reorders a session
// (ADR 0021).

// addWorkTools registers reopen and the session read tools.
func addWorkTools(s *mcp.Server, o *Ops, ro *mcp.ToolAnnotations) {
	add(s, o, "reopen_task", "Reopen a completed task, your own included: its accepted result stays in history and unclaimed dependents wait for acceptance again. requestId is an idempotency key.", nil, o.ReopenTask)
	add(s, o, "get_opening_prompt", "Read an adopted task's opening prompt (full=true: untruncated).", ro, o.GetOpeningPrompt)
	add(s, o, "list_requests", "List what a task's session waits on: approvals, questions and input requests, with their options. The user answers them in Stage or the harness.", ro, o.ListRequests)
	add(s, o, "get_session_activity", "Read bounded recent activity, plan and changed files for a task's current session or recorded attempt, including your own task. Requires the session connection's activity operation.", ro, o.GetSessionActivity)
	add(s, o, "queued_messages", "List the messages in a task's current session's native queue, including your own task. Requires the session connection's queueManage operation.", ro, o.QueuedMessages)
}

// ReopenTaskArgs is reopen_task.
type ReopenTaskArgs struct {
	CallerArgs
	TaskID int64 `json:"taskId" jsonschema:"task to reopen"`
	// Revision guards a reopen; omitted, Stage reopens the current result.
	Revision  int64  `json:"revision,omitempty" jsonschema:"acceptanceRevision from get_task to refuse the reopen if the task's acceptance changed since; omit to reopen the current result"`
	RequestID string `json:"requestId" jsonschema:"required idempotency key; reuse only when retrying identical content"`
}

func (o *Ops) ReopenTask(ctx context.Context, a ReopenTaskArgs) (db.AcceptanceResult, error) {
	c, err := o.caller(ctx, a.CallerArgs)
	if err != nil {
		return db.AcceptanceResult{}, err
	}
	return o.Client.ReopenTask(ctx, a.TaskID, db.AcceptanceRequest{RequestID: a.RequestID, Revision: a.Revision}, c.Session)
}

// OpeningPromptArgs is get_opening_prompt.
type OpeningPromptArgs struct {
	TaskID int64 `json:"taskId" jsonschema:"adopted task id"`
	Full   bool  `json:"full,omitempty" jsonschema:"return the untruncated prompt"`
}

func (o *Ops) GetOpeningPrompt(ctx context.Context, a OpeningPromptArgs) (client.OpeningPrompt, error) {
	return o.Client.OpeningPrompt(ctx, a.TaskID, a.Full)
}

// RequestsOut is list_requests.
type RequestsOut struct {
	Requests []execution.Request `json:"requests"`
}

func (o *Ops) ListRequests(ctx context.Context, a TaskIDArgs) (RequestsOut, error) {
	rs, err := o.Client.Requests(ctx, a.TaskID)
	return RequestsOut{Requests: rs}, err
}

// SessionActivityArgs is get_session_activity.
type SessionActivityArgs struct {
	TaskID  int64 `json:"taskId" jsonschema:"task whose session to read"`
	Attempt *int  `json:"attempt,omitempty" jsonschema:"attempt number from get_task (omit for the current session, 0 for an adopted session)"`
	Limit   int   `json:"limit,omitempty" jsonschema:"number of recent items (default 30, capped at 100)"`
}

func (o *Ops) GetSessionActivity(ctx context.Context, a SessionActivityArgs) (client.SessionActivity, error) {
	return o.Client.Activity(ctx, a.TaskID, a.Attempt, execution.ActivityQuery{Limit: a.Limit})
}

// QueuedMessagesArgs is queued_messages.
type QueuedMessagesArgs struct {
	TaskID int64 `json:"taskId" jsonschema:"task whose native session queue to read"`
}

// QueuedMessagesOut is queued_messages.
type QueuedMessagesOut struct {
	Messages []execution.QueuedMessage `json:"messages"`
}

func (o *Ops) QueuedMessages(ctx context.Context, a QueuedMessagesArgs) (QueuedMessagesOut, error) {
	out, err := o.Client.QueuedMessages(ctx, a.TaskID)
	return QueuedMessagesOut{Messages: out.Messages}, err
}
