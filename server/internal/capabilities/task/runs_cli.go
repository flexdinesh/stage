package task

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/execution"
)

func (c command) pause(ctx context.Context) error {
	var now bool
	c.Flags.BoolVar(&now, "now", false, "interrupt the agent instead of waiting for its turn to end")
	id, err := c.parseID()
	if err != nil {
		return err
	}
	a := PauseArgs{ID: id}
	if now {
		a.When = contract.PauseNow
	}
	return c.printTask(Pause(ctx, c.API(), a))
}

func (c command) discard(ctx context.Context) error {
	caller := c.callerFlags()
	var noStop bool
	var prompt string
	var a DiscardArgs
	c.Flags.BoolVar(&noStop, "no-stop", false, "leave an active session running (default: stop it first)")
	c.Flags.StringVar(&prompt, "prompt", "", "replace the prompt for the next run (- = stdin)")
	c.Flags.IntVar(&a.Attempt, "attempt", 0, "the attempt to discard (default: the task's current attempt)")
	id, err := c.parseID()
	if err != nil {
		return err
	}
	a.TaskID, a.Stop = id, new(!noStop)
	if a.CallerArgs, err = caller(); err != nil {
		return err
	}
	if c.Given("prompt") {
		if err := c.text(&prompt); err != nil {
			return err
		}
		if strings.TrimSpace(prompt) == "" {
			return capability.Usagef("task %s: --prompt must not be empty", c.verb)
		}
		a.Prompt = &prompt
	}
	res, err := Discard(ctx, c.API(), a)
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) {
		if res.Replayed {
			capability.Warn(w, "Task %d's run was already discarded", id)
			return
		}
		capability.Success(w, "Discarded task %d's run; back to backlog. Start it to run attempt %d", id, res.Task.LaunchAttempt+1)
	})
}

func (c command) wait(ctx context.Context) error {
	var a capability.WaitTaskArgs
	var until string
	var timeout time.Duration
	var messageAfter int64
	c.Flags.StringVar(&until, "until", "", "comma-separated states (default: needs_input,done,failed,interrupted,cancelled)")
	c.Flags.DurationVar(&timeout, "timeout", 10*time.Minute, "timeout")
	c.Flags.Int64Var(&a.Question, "question", 0, "agent-run: also return once this question is answered or withdrawn")
	c.Flags.Int64Var(&messageAfter, "message-after", 0, "agent-run: also return once the user leaves a message newer than this entry id")
	var err error
	if a.ID, err = c.parseID(); err != nil {
		return err
	}
	a.Until, a.TimeoutSeconds = capability.CSV(until), int(timeout.Seconds())
	a.MessageAfter = capability.IfGiven(c.Command, "message-after", messageAfter)
	res, err := Wait(ctx, c.API(), a)
	if err != nil {
		return err
	}
	if err := c.Out(res, func(w io.Writer) {
		capability.PrintTask(w, res.Task)
		if res.Question != nil {
			capability.PrintQuestion(w, *res.Question)
		}
		printMessages(w, res.Messages)
		if res.TimedOut {
			capability.Warn(w, "Timed out")
		}
	}); err != nil {
		return err
	}
	if res.TimedOut {
		return capability.ErrTimeout
	}
	return nil
}

func (c command) requests(ctx context.Context) error {
	c.callerFlags() // accepted, as on every command of a session
	id, err := c.parseID()
	if err != nil {
		return err
	}
	res, err := Requests(ctx, c.API(), SessionArgs{TaskID: id})
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) { printRequests(w, res.Requests) })
}

func (c command) activity(ctx context.Context) error {
	c.callerFlags()
	var a ActivityArgs
	var attempt int
	c.Flags.IntVar(&a.Limit, "limit", 0, "recent item count (default 30, capped at 100)")
	c.Flags.IntVar(&attempt, "attempt", 0, "read this attempt's session (default current)")
	var err error
	if a.TaskID, err = c.parseID(); err != nil {
		return err
	}
	a.Attempt = capability.IfGiven(c.Command, "attempt", attempt)
	res, err := Activity(ctx, c.API(), a)
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) { printActivity(w, res.Activity) })
}

func (c command) queue(ctx context.Context) error {
	c.callerFlags()
	id, err := c.parseID()
	if err != nil {
		return err
	}
	res, err := Queue(ctx, c.API(), SessionArgs{TaskID: id})
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) { printQueue(w, res.Messages) })
}

func printRequests(w io.Writer, requests []execution.Request) {
	if len(requests) == 0 {
		fmt.Fprintln(w, "No pending requests")
	}
	for _, r := range requests {
		capability.KV(w, r.ID, "%s: %s", r.Kind, r.Title)
		for _, o := range r.Options {
			capability.KV(w, "", "option %s (%s)", o.ID, o.Label)
		}
		for _, q := range r.Questions {
			labels := make([]string, len(q.Options))
			for i, o := range q.Options {
				labels[i] = o.Label
			}
			capability.KV(w, "", "question %s: %s", q.ID, q.Prompt)
			if len(labels) > 0 {
				capability.KV(w, "", "  options: %s", strings.Join(labels, " | "))
			}
		}
	}
}

func printQueue(w io.Writer, messages []execution.QueuedMessage) {
	if len(messages) == 0 {
		fmt.Fprintln(w, "No queued messages")
	}
	for _, message := range messages {
		fmt.Fprintf(w, "%s  %s", message.ID, message.Delivery)
		if !message.CreatedAt.IsZero() {
			fmt.Fprintf(w, "  %s", message.CreatedAt.Format(time.RFC3339))
		}
		if message.Source != "" {
			fmt.Fprintf(w, "  %s", message.Source)
		}
		if message.Truncated {
			fmt.Fprint(w, "  truncated")
		}
		fmt.Fprintf(w, "\n  %s\n", message.Text)
	}
}

func printActivity(w io.Writer, a execution.Activity) {
	if len(a.Items) == 0 {
		fmt.Fprintln(w, "No recent activity")
	}
	for _, item := range a.Items {
		fmt.Fprintf(w, "%s  %s  %s", item.At.Format(time.RFC3339), item.Kind, item.Title)
		if item.Preview != "" {
			fmt.Fprintf(w, "  %s", item.Preview)
		}
		fmt.Fprintln(w)
	}
	if len(a.Plan) > 0 {
		fmt.Fprintln(w, "Plan")
		for _, step := range a.Plan {
			fmt.Fprintf(w, "  %s  %s\n", step.Status, step.Text)
		}
	}
	if len(a.Files) > 0 {
		fmt.Fprintln(w, "Files")
		for _, file := range a.Files {
			if file.CountsUnknown {
				fmt.Fprintf(w, "  %s\n", file.Path)
				continue
			}
			fmt.Fprintf(w, "  %s  +%d -%d %s\n", file.Path, file.Additions, file.Deletions, file.Status)
		}
	}
}
