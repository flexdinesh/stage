package task

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// A run Stage launched, and reading its session. Only a person answers,
// messages or reorders a session (ADR 0021).

var runOperations = []capability.Operation{
	{
		Verb: "start", Effect: capability.Write,
		Route: "POST /api/tasks/{id}/start", Formerly: []string{"start_task"}, Handler: capability.Handle(Start),
		Description: "Launch an eligible task in a NEW harness session using its configured harness, now, even on a busy machine (see machine_capacity first). To do a task yourself in this session, use task_claim instead. Blocked tasks require user completion of their prerequisites.",
	},
	{
		Verb: "pause", Effect: capability.Write,
		Route: "POST /api/tasks/{id}/pause", Formerly: []string{"pause_task"}, Handler: capability.Handle(Pause),
		Description: "Pause a task Stage runs: when turn (default) once the agent's current turn ends, or now to interrupt it. It reads paused (pause.pausedAt) once its session stopped, and keeps that session for task_resume. A task reported completed first completes as usual. Not a task an agent claimed. stop.state pending as in task_stop.",
	},
	{
		Verb: "resume", Effect: capability.Write,
		Route: "POST /api/tasks/{id}/resume", Formerly: []string{"resume_task"}, Handler: capability.Handle(Resume),
		Description: "Resume a paused task: its same session continues where it left off (task_start begins a new one instead). A pause that is still only requested is withdrawn. A member of a paused tree waits for tree_resume.",
	},
	{
		Verb: "stop", Effect: capability.Write,
		Route: "POST /api/tasks/{id}/stop", Formerly: []string{"stop_task"}, Handler: capability.Handle(Stop),
		Description: "Interrupt a task's running session: the same as task_pause when now. stop.state pending: its machine may be offline; Stage sends the stop once it is back.",
	},
	{
		Verb: "discard", Effect: capability.Write,
		Route: "POST /api/tasks/{id}/discard-run", Formerly: []string{"discard_run"}, Handler: capability.Handle(Discard),
		Description: "Discard a task's run and move it back to backlog, to run it again in a new session: Stage stops following the run's session (its attempt stays readable) and holds the task until someone starts it (no automatic launch, never ready). stop (default true) stops an active session first; prompt replaces the prompt for the next run. Takes a done (not completed), failed, interrupted, cancelled, running or needs-input task; a claimed task is released instead. attempt (default current) guards against discarding a newer run; a repeat replays. Never on your own task.",
	},
	{
		Verb: "wait", Effect: capability.Read, Runner: true,
		Route: "GET /api/tasks/{id}", Formerly: []string{"wait_task"}, Handler: capability.Handle(Wait),
		Description: "Wait until a task reaches a state (default: needs input or finished) or a timeout. On an agent-run task, question waits for the user's answer to your question (as ask_wait) and messageAfter for a new message from the user (both return question and messages).",
	},
	{
		Verb: "requests", Effect: capability.Read,
		Route: "GET /api/tasks/{id}/requests", Formerly: []string{"list_requests"}, Handler: capability.Handle(Requests),
		Description: "List what a task's session waits on: approvals, questions and input requests, with their options. The user answers them in Stage or the harness.",
	},
	{
		Verb: "activity", Effect: capability.Read,
		Route: "GET /api/tasks/{id}/activity", Formerly: []string{"get_session_activity"}, Handler: capability.Handle(Activity),
		Description: "Read bounded recent activity, plan and changed files for a task's current session or recorded attempt, including your own task. Requires the session connection's activity operation.",
	},
	{
		Verb: "queue", Effect: capability.Read,
		Route: "GET /api/tasks/{id}/queue", Formerly: []string{"queued_messages"}, Handler: capability.Handle(Queue),
		Description: "List the messages in a task's current session's native queue, including your own task. Requires the session connection's queueManage operation.",
	},
}

func Start(ctx context.Context, api *capability.API, a IDArgs) (client.Task, error) {
	return api.Client.StartTask(ctx, a.ID)
}

// PauseArgs is task_pause.
type PauseArgs struct {
	ID   int64              `json:"id" jsonschema:"task id"`
	When contract.PauseWhen `json:"when,omitempty" jsonschema:"turn (default): once the agent's current turn ends | now: interrupt it"`
}

func Pause(ctx context.Context, api *capability.API, a PauseArgs) (client.Task, error) {
	if a.When == "" {
		a.When = contract.PauseTurn
	}
	return api.Client.PauseTask(ctx, a.ID, a.When)
}

func Resume(ctx context.Context, api *capability.API, a IDArgs) (client.Task, error) {
	return api.Client.ResumeTask(ctx, a.ID)
}

func Stop(ctx context.Context, api *capability.API, a IDArgs) (client.Task, error) {
	return api.Client.StopTask(ctx, a.ID)
}

// DiscardArgs is task_discard (ADR 0029).
type DiscardArgs struct {
	capability.CallerArgs
	TaskID  int64   `json:"taskId" jsonschema:"task whose run to discard"`
	Attempt int     `json:"attempt,omitempty" jsonschema:"the attempt to discard (default: the task's current attempt); another attempt is refused"`
	Stop    *bool   `json:"stop,omitempty" jsonschema:"stop an active session first (default true)"`
	Prompt  *string `json:"prompt,omitempty" jsonschema:"replace the prompt for the next run"`
}

func Discard(ctx context.Context, api *capability.API, a DiscardArgs) (client.TaskDiscard, error) {
	c, _, err := api.ResolveCaller(ctx, a.CallerArgs)
	if err != nil {
		return client.TaskDiscard{}, err
	}
	attempt := a.Attempt
	if attempt == 0 {
		t, err := api.Client.Task(ctx, a.TaskID)
		if err != nil {
			return client.TaskDiscard{}, err
		}
		attempt = t.LaunchAttempt
	}
	stop := a.Stop == nil || *a.Stop
	return api.Client.DiscardRun(ctx, a.TaskID, contract.DiscardRunInput{Attempt: attempt, Stop: stop, Prompt: a.Prompt}, c.Session)
}

// Wait polls the task until it reaches what a asks for, or times out.
func Wait(ctx context.Context, api *capability.API, a capability.WaitTaskArgs) (capability.WaitOut, error) {
	return api.WaitTask(ctx, a)
}

// RequestsOut is task_requests.
type RequestsOut struct {
	Requests []execution.Request `json:"requests"`
}

func Requests(ctx context.Context, api *capability.API, a SessionArgs) (RequestsOut, error) {
	rs, err := api.Client.Requests(ctx, a.TaskID)
	return RequestsOut{Requests: rs}, err
}

// ActivityArgs is task_activity.
type ActivityArgs struct {
	TaskID  int64 `json:"taskId" jsonschema:"task whose session to read"`
	Attempt *int  `json:"attempt,omitempty" jsonschema:"attempt number from task_show (omit for the current session)"`
	Limit   int   `json:"limit,omitempty" jsonschema:"number of recent items (default 30, capped at 100)"`
}

func Activity(ctx context.Context, api *capability.API, a ActivityArgs) (client.SessionActivity, error) {
	return api.Client.Activity(ctx, a.TaskID, a.Attempt, execution.ActivityQuery{Limit: a.Limit})
}

// QueueOut is task_queue.
type QueueOut struct {
	Messages []execution.QueuedMessage `json:"messages"`
}

func Queue(ctx context.Context, api *capability.API, a SessionArgs) (QueueOut, error) {
	out, err := api.Client.QueuedMessages(ctx, a.TaskID)
	return QueueOut{Messages: out.Messages}, err
}
