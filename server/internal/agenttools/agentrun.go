package agenttools

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// DiscardRunArgs is discard_run (ADR 0029).
type DiscardRunArgs struct {
	CallerArgs
	TaskID  int64   `json:"taskId" jsonschema:"task whose run to discard"`
	Attempt int     `json:"attempt,omitempty" jsonschema:"the attempt to discard (default: the task's current attempt); another attempt is refused"`
	Stop    *bool   `json:"stop,omitempty" jsonschema:"stop an active session first (default true)"`
	Prompt  *string `json:"prompt,omitempty" jsonschema:"replace the prompt for the next run"`
}

func (o *Ops) DiscardRun(ctx context.Context, a DiscardRunArgs) (client.TaskDiscard, error) {
	c, err := o.caller(ctx, a.CallerArgs)
	if err != nil {
		return client.TaskDiscard{}, err
	}
	attempt := a.Attempt
	if attempt == 0 {
		t, err := o.Client.Task(ctx, a.TaskID)
		if err != nil {
			return client.TaskDiscard{}, err
		}
		attempt = t.LaunchAttempt
	}
	stop := a.Stop == nil || *a.Stop
	return o.Client.DiscardRun(ctx, a.TaskID, contract.DiscardRunInput{Attempt: attempt, Stop: stop, Prompt: a.Prompt}, c.Session)
}
