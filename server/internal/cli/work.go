package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// runTaskWork handles reopen and session read commands. Only a person
// answers, messages or reorders a session (ADR 0020).
func runTaskWork(ctx context.Context, c *cmd, v string, rest []string) error {
	caller := c.sessionFlags("caller")
	callerArgs := func() (agenttools.CallerArgs, error) {
		ref, err := caller()
		return agenttools.CallerArgs{CallerSession: ref}, err
	}
	switch v {
	case "reopen":
		var revision int64
		var requestID string
		c.fs.Int64Var(&revision, "revision", 0, "acceptance revision you saw (task show); refused if it changed. Default: the current one")
		c.fs.StringVar(&requestID, "request-id", "", "idempotency key (default: derived from the task and --revision, else new)")
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		if requestID == "" {
			requestID = fmt.Sprintf("reopen-%d-%d", id, revision)
			if revision == 0 {
				requestID = fmt.Sprintf("reopen-%d-t%d", id, time.Now().UnixNano())
			}
		}
		ca, err := callerArgs()
		if err != nil {
			return err
		}
		res, err := c.ops().ReopenTask(ctx, agenttools.ReopenTaskArgs{CallerArgs: ca, TaskID: id, Revision: revision, RequestID: requestID})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { success(w, "Reopened task %d", id) })
	case "requests":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		res, err := c.ops().ListRequests(ctx, agenttools.TaskIDArgs{TaskID: id})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) {
			if len(res.Requests) == 0 {
				fmt.Fprintln(w, "No pending requests")
			}
			for _, r := range res.Requests {
				kv(w, r.ID, "%s: %s", r.Kind, r.Title)
				for _, o := range r.Options {
					kv(w, "", "option %s (%s)", o.ID, o.Label)
				}
			}
		})
	case "activity":
		var limit, attempt int
		c.fs.IntVar(&limit, "limit", 0, "recent item count (default 30, capped at 100)")
		c.fs.IntVar(&attempt, "attempt", 0, "read this attempt's session (default current)")
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		in := agenttools.SessionActivityArgs{TaskID: id, Limit: limit}
		if c.set("attempt") {
			in.Attempt = &attempt
		}
		res, err := c.ops().GetSessionActivity(ctx, in)
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { printActivity(w, res.Activity) })
	case "queue":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		res, err := c.ops().QueuedMessages(ctx, agenttools.QueuedMessagesArgs{TaskID: id})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { printQueue(w, res.Messages) })
	case "opening-prompt":
		var full bool
		c.fs.BoolVar(&full, "full", false, "untruncated")
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		res, err := c.ops().GetOpeningPrompt(ctx, agenttools.OpeningPromptArgs{TaskID: id, Full: full})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) {
			if res.Item == nil {
				fmt.Fprintln(w, "No opening prompt")
				return
			}
			fmt.Fprintln(w, res.Item.Text)
		})
	}
	return usagef("task %s: unknown", v)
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
