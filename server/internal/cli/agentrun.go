package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/client"
)

// Agent-run tasks (ADR 0016): claim, done, fail and release. The caller
// session (detected, or --caller-connection/--caller-session) goes with
// each write.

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
			case v == "done":
				success(w, "Reported task %d done; it waits for review", id)
			default:
				success(w, "Reported task %d failed", id)
			}
		})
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

// runTreeAgentRun handles tree claim and release.
func runTreeAgentRun(ctx context.Context, c *cmd, v string, rest []string) error {
	caller := c.sessionFlags("caller")
	if err := c.parse(rest); err != nil {
		return err
	}
	id, err := c.oneID()
	if err != nil {
		return err
	}
	ref, err := caller()
	if err != nil {
		return err
	}
	a := agenttools.TreeClaimArgs{CallerArgs: agenttools.CallerArgs{CallerSession: ref}, ID: id}
	if v == "claim" {
		res, err := c.ops().ClaimTree(ctx, a)
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) {
			success(w, "Claimed tree %d: Stage launches none of its members until you release it", id)
			fmt.Fprintln(w, res.Brief)
		})
	}
	res, err := c.ops().ReleaseTree(ctx, a)
	if err != nil {
		return err
	}
	return c.out(res, func(w io.Writer) {
		success(w, "Released tree %d: automatic starts resume", id)
		printTree(w, res)
	})
}

// printTreeBrief prints a tree and, when requested, its agent brief.
func printTreeBrief(w io.Writer, t client.TreeBrief) {
	printTree(w, t.TreeDetail)
	if t.Brief != "" {
		fmt.Fprintln(w)
		fmt.Fprintln(w, t.Brief)
	}
}
