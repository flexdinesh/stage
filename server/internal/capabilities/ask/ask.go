// Package ask is the ask capability (docs/reference/ask.md): a question an
// agent asks the user about the task it works on.
package ask

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// Capability declares ask. A question is a report with state needs_input, so
// both operations use task routes.
var Capability = capability.Capability{
	Name:    "ask",
	Summary: "a question to the user about your task",
	Help:    help,
	Run:     run,
	Operations: []capability.Operation{
		{
			Verb: "user", Effect: capability.Write, Runner: true,
			Route: "POST /api/tasks/{id}/report", Handler: capability.Handle(User),
			Description: "Ask the user one question about a task you claimed, with optional suggested answers. The task needs input and the user is notified; your claim stays open. Returns question: wait for its answer with ask_wait {questionId}. One question at a time. From the session Stage launched for the task, ask through your harness instead: Stage shows that request. Stage records questions and answers: never ask for secrets (context_show says whether secret_request works). Not for progress (journal_add) or steps the user does later (note_create).",
		},
		{
			Verb: "wait", Effect: capability.Read, Runner: true,
			Route: "GET /api/tasks/{id}", Handler: capability.Handle(Wait),
			Description: "Wait for the user's answer to a question from ask_user: returns once it is answered (question.answer), withdrawn by a report or release, or timedOut. Call it again to keep waiting.",
		},
	},
}

// UserArgs is ask_user.
type UserArgs struct {
	capability.CallerArgs
	capability.ReporterArgs
	TaskID    *int64   `json:"taskId,omitempty" jsonschema:"task you claimed; omitted = the task your session works"`
	Question  string   `json:"question" jsonschema:"what you need to know (up to 16 KiB). No secrets"`
	Options   []string `json:"options,omitempty" jsonschema:"up to 10 suggested answers; the user may also type one"`
	RequestID string   `json:"requestId" jsonschema:"required idempotency key; reuse only when retrying identical content"`
}

func User(ctx context.Context, api *capability.API, a UserArgs) (client.TaskReport, error) {
	c, reporter, err := api.ReportingCaller(ctx, a.CallerArgs, a.Reporter)
	if err != nil {
		return client.TaskReport{}, err
	}
	id, err := api.CallerTask(ctx, a.TaskID, c.Session)
	if err != nil {
		return client.TaskReport{}, err
	}
	return api.Client.ReportTask(ctx, id, contract.ReportInput{
		State: contract.StateNeedsInput, Question: a.Question, Options: a.Options, Reporter: reporter, RequestID: a.RequestID,
	}, c.Session)
}

// WaitArgs is ask_wait.
type WaitArgs struct {
	capability.CallerArgs
	QuestionID     int64  `json:"questionId" jsonschema:"question.id from ask_user"`
	TaskID         *int64 `json:"taskId,omitempty" jsonschema:"the question's task; omitted = the task your session works"`
	TimeoutSeconds int    `json:"timeoutSeconds,omitempty" jsonschema:"give up after this many seconds (default 600, max 3600)"`
}

func Wait(ctx context.Context, api *capability.API, a WaitArgs) (capability.WaitOut, error) {
	c, _, err := api.ResolveCaller(ctx, a.CallerArgs)
	if err != nil {
		return capability.WaitOut{}, err
	}
	id, err := api.CallerTask(ctx, a.TaskID, c.Session)
	if err != nil {
		return capability.WaitOut{}, err
	}
	if a.QuestionID <= 0 {
		return capability.WaitOut{}, contract.Invalid("questionId is required")
	}
	return api.WaitTask(ctx, capability.WaitTaskArgs{ID: id, Question: a.QuestionID, TimeoutSeconds: a.TimeoutSeconds})
}
