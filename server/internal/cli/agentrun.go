package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/client"
)

// Agent-run tasks (ADR 0016): claim, ask, done, fail and release. The
// caller session (detected, or --caller-connection/--caller-session) goes
// with each write.

func runTaskAgentRun(ctx context.Context, c *cmd, v string, rest []string) error {
	caller := c.sessionFlags("caller")
	callerArgs := func() (agenttools.CallerArgs, error) {
		ref, err := caller()
		return agenttools.CallerArgs{CallerSession: ref}, err
	}
	switch v {
	case "claim":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		ca, err := callerArgs()
		if err != nil {
			return err
		}
		res, err := c.ops().ClaimTask(ctx, agenttools.ClaimTaskArgs{CallerArgs: ca, TaskID: id})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) {
			if res.Created {
				success(w, "Claimed task %d", id)
			} else {
				warn(w, "Task %d was already claimed", id)
			}
			fmt.Fprintln(w, res.Brief)
		})
	case "done", "fail":
		var a agenttools.ReportTaskArgs
		var summary, summaryFile, branch, worktree, pr string
		var noComplete bool
		if v == "done" {
			c.fs.StringVar(&summary, "summary", "", "outcome summary (- = stdin); becomes the accepted result")
			c.fs.StringVar(&summaryFile, "summary-file", "", "read the summary from a file")
			c.fs.StringVar(&branch, "branch", "", "branch the work is on")
			c.fs.StringVar(&worktree, "worktree", "", "worktree path")
			c.fs.StringVar(&pr, "pr", "", "pull request link")
			c.fs.BoolVar(&noComplete, "no-complete", false, "leave the task for review instead of completing it")
		} else {
			c.fs.StringVar(&a.Reason, "reason", "", "why it failed (- = stdin)")
		}
		c.fs.StringVar(&a.RequestID, "request-id", "", "idempotency key (default: derived from the task and report)")
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		a.TaskID = id
		if v == "done" {
			a.State = "done"
			switch {
			case c.set("summary-file"):
				b, err := os.ReadFile(summaryFile)
				if err != nil {
					return err
				}
				summary = string(b)
			case summary == "-":
				b, err := io.ReadAll(c.env.Stdin)
				if err != nil {
					return err
				}
				summary = string(b)
			}
			if strings.TrimSpace(summary) == "" {
				return usagef("task done: --summary (or --summary-file) is required")
			}
			a.Summary = summary
			if c.set("branch") {
				a.Branch = &branch
			}
			if c.set("worktree") {
				a.Worktree = &worktree
			}
			if c.set("pr") {
				a.PRURL = &pr
			}
			if noComplete {
				f := false
				a.Complete = &f
			}
		} else {
			a.State = "failed"
			if a.Reason == "-" {
				b, err := io.ReadAll(c.env.Stdin)
				if err != nil {
					return err
				}
				a.Reason = string(b)
			}
			if strings.TrimSpace(a.Reason) == "" {
				return usagef("task fail: --reason is required")
			}
		}
		if a.RequestID == "" {
			raw, _ := json.Marshal(a)
			sum := sha256.Sum256(raw)
			a.RequestID = fmt.Sprintf("report-%d-%x", id, sum[:8])
		}
		if a.CallerArgs, err = callerArgs(); err != nil {
			return err
		}
		res, err := c.ops().ReportTask(ctx, a)
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) {
			switch {
			case res.Replayed:
				warn(w, "Report already recorded for task %d", id)
			case res.AcceptanceID != nil:
				success(w, "Reported task %d done and completed it", id)
			case v == "done" && res.Task.AcceptanceID != nil:
				warn(w, "Task %d already completed; summary recorded as a note", id)
			case v == "done":
				success(w, "Reported task %d done; it waits for review", id)
			default:
				success(w, "Reported task %d failed", id)
			}
		})
	case "ask":
		return runTaskAsk(ctx, c, rest, callerArgs)
	case "release":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		ca, err := callerArgs()
		if err != nil {
			return err
		}
		res, err := c.ops().ReleaseTask(ctx, agenttools.ReleaseTaskArgs{CallerArgs: ca, TaskID: id})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { success(w, "Released task %d", id) })
	}
	return usagef("task %s: unknown", v)
}

// runTaskAsk is `task ask ID --question TEXT [--option O]... [--wait]`: a
// needs_input report. It prints the question id; --wait blocks for the
// answer and prints it (exit 3 on timeout, 1 when withdrawn).
func runTaskAsk(ctx context.Context, c *cmd, rest []string, callerArgs func() (agenttools.CallerArgs, error)) error {
	var a agenttools.ReportTaskArgs
	var options list
	var wait bool
	var timeout time.Duration
	c.fs.StringVar(&a.Question, "question", "", "what to ask the user (- = stdin)")
	c.fs.Var(&options, "option", "a suggested answer (repeatable, up to 10); the user may also type one")
	c.fs.StringVar(&a.RequestID, "request-id", "", "idempotency key (default: derived from the task and question)")
	c.fs.BoolVar(&wait, "wait", false, "wait for the answer and print it")
	c.fs.DurationVar(&timeout, "timeout", time.Hour, "with --wait: give up after this long (max 1h)")
	if err := c.parse(rest); err != nil {
		return err
	}
	id, err := c.oneID()
	if err != nil {
		return err
	}
	if a.Question == "-" {
		b, err := io.ReadAll(c.env.Stdin)
		if err != nil {
			return err
		}
		a.Question = string(b)
	}
	if strings.TrimSpace(a.Question) == "" {
		return usagef("task ask: --question is required")
	}
	a.TaskID, a.State, a.Options = id, "needs_input", options
	if a.RequestID == "" {
		raw, _ := json.Marshal(a)
		sum := sha256.Sum256(raw)
		a.RequestID = fmt.Sprintf("ask-%d-%x", id, sum[:8])
	}
	if a.CallerArgs, err = callerArgs(); err != nil {
		return err
	}
	ops := c.ops()
	res, err := ops.ReportTask(ctx, a)
	if err != nil {
		return err
	}
	if res.Question == nil {
		return fmt.Errorf("task ask: the server returned no question")
	}
	q := *res.Question
	if !wait {
		return c.out(res, func(w io.Writer) {
			if res.Replayed {
				warn(w, "Question %d was already asked on task %d", q.ID, id)
			} else {
				success(w, "Asked question %d on task %d; it needs input until the user answers", q.ID, id)
			}
			printQuestion(w, q)
		})
	}
	out, err := ops.WaitTask(ctx, agenttools.WaitTaskArgs{ID: id, Question: q.ID, TimeoutSeconds: int(timeout.Seconds())})
	if err != nil {
		return err
	}
	if out.Question != nil {
		q = *out.Question
	}
	if err := c.out(out, func(w io.Writer) {
		switch {
		case q.Answer != nil:
			fmt.Fprintln(w, *q.Answer)
		case out.TimedOut:
			warn(w, "Timed out waiting for the answer to question %d", q.ID)
		default:
			warn(w, "Question %d was withdrawn; task %d is %s", q.ID, id, out.Task.State)
		}
	}); err != nil {
		return err
	}
	switch {
	case q.Answer != nil:
		return nil
	case out.TimedOut:
		return errTimeout
	default:
		return fmt.Errorf("question %d was not answered", q.ID)
	}
}

// printTreeBrief prints a tree and, when requested, its agent brief.
func printTreeBrief(w io.Writer, t client.TreeBrief) {
	printTree(w, t.TreeDetail)
	if t.Brief != "" {
		fmt.Fprintln(w)
		fmt.Fprintln(w, t.Brief)
	}
}
