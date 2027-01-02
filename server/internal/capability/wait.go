package capability

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// ErrTimeout: a wait command timed out (exit 3).
var ErrTimeout = errors.New("timed out")

// WaitTaskArgs is task_wait.
type WaitTaskArgs struct {
	ID             int64    `json:"id"`
	Until          []string `json:"until,omitempty" jsonschema:"states to wait for (default: needs_input done failed interrupted cancelled; with question or messageAfter: done failed interrupted cancelled)"`
	TimeoutSeconds int      `json:"timeoutSeconds,omitempty" jsonschema:"give up after this many seconds (default 600, max 3600)"`
	Question       int64    `json:"question,omitempty" jsonschema:"agent-run task: also return once this question (question.id from ask_user) is answered or withdrawn"`
	MessageAfter   *int64   `json:"messageAfter,omitempty" jsonschema:"agent-run task: also return once the user leaves a message (a note) newer than this journal entry id (0: any message under the claim)"`
}

// WaitOut is task_wait and ask_wait.
type WaitOut struct {
	Task     client.Task `json:"task"`
	Reached  bool        `json:"reached"`
	TimedOut bool        `json:"timedOut"`
	// Question: the waited-for question as last read (answer set once answered).
	Question *contract.AgentQuestion `json:"question,omitempty"`
	// Messages: the user's messages newer than messageAfter, oldest first.
	Messages []contract.AgentMessage `json:"messages,omitempty"`
}

var (
	defaultUntil = []string{"needs_input", "done", "failed", "interrupted", "cancelled"}
	// inboxUntil: waiting on an answer or a message, needs_input is the
	// question itself; return on it only when the task ends.
	inboxUntil = []string{"done", "failed", "interrupted", "cancelled"}
)

// inboxReached reports whether d's inbox has what a wait asks for, with
// the waited-for question and the newer messages.
func (a WaitTaskArgs) inboxReached(d client.TaskDetail) (bool, *contract.AgentQuestion, []contract.AgentMessage) {
	if d.AgentInbox == nil {
		// No claim any more (released, or a new launch): nothing will come.
		return true, nil, nil
	}
	reached := false
	var question *contract.AgentQuestion
	for i := range d.AgentInbox.Questions {
		if q := d.AgentInbox.Questions[i]; q.ID == a.Question {
			question = &q
			reached = !q.Pending()
		}
	}
	var messages []contract.AgentMessage
	if a.MessageAfter != nil {
		for _, m := range d.AgentInbox.Messages {
			if m.ID > *a.MessageAfter {
				messages = append(messages, m)
			}
		}
		reached = reached || len(messages) > 0
	}
	return reached, question, messages
}

// WaitTask polls the task until it reaches what a asks for, or times out.
func (api *API) WaitTask(ctx context.Context, a WaitTaskArgs) (WaitOut, error) {
	inbox := a.Question != 0 || a.MessageAfter != nil
	until := a.Until
	if len(until) == 0 {
		until = defaultUntil
		if inbox {
			until = inboxUntil
		}
	}
	if slices.Contains(until, "settled") {
		return WaitOut{}, contract.Invalid("until: settled was removed in API v9; wait for done")
	}
	for _, state := range until {
		if !contract.TaskState(state).Valid() {
			want := make([]string, len(contract.TaskStates))
			for i, s := range contract.TaskStates {
				want[i] = string(s)
			}
			return WaitOut{}, contract.Invalid("until: invalid state %q (want one of %s)", state, strings.Join(want, ", "))
		}
	}
	timeout := time.Duration(a.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	timeout = min(timeout, time.Hour)
	every := api.PollEvery
	if every <= 0 {
		every = 3 * time.Second
	}
	deadline := time.Now().Add(timeout)
	for {
		d, err := api.Client.Task(ctx, a.ID)
		if err != nil {
			return WaitOut{}, err
		}
		got, question, messages := false, (*contract.AgentQuestion)(nil), []contract.AgentMessage(nil)
		if inbox {
			got, question, messages = a.inboxReached(d)
		}
		if a.Question != 0 && question == nil && d.AgentInbox != nil {
			return WaitOut{}, contract.Invalid("question %d is not under task %d's agent claim", a.Question, a.ID)
		}
		out := WaitOut{Task: d.Task, Question: question, Messages: messages}
		if got || slices.Contains(until, string(d.State)) {
			out.Reached = true
			return out, nil
		}
		if !time.Now().Before(deadline) {
			out.TimedOut = true
			return out, nil
		}
		select {
		case <-ctx.Done():
			out.TimedOut = true
			return out, ctx.Err()
		case <-time.After(min(every, time.Until(deadline))):
		}
	}
}
