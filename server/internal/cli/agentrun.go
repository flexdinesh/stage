package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// Agent-run tasks (ADR 0016): claim, attach, ask, done, fail and release.
// The caller session (detected, or --caller-connection/--caller-session)
// and the reporter (--as, --harness, --session-url) go with each write.

// reporterFlags are --as, --harness and --session-url: who the caller says
// it is (ADR 0016 "Reporters, sessions and evidence").
type reporterFlags struct{ label, harness, url string }

func (r *reporterFlags) register(c *cmd) {
	c.fs.StringVar(&r.label, "as", "", "what to call you on the task, e.g. your session title")
	c.fs.StringVar(&r.harness, "harness", "", "your harness or app by name")
	c.fs.StringVar(&r.url, "session-url", "", "a link to your session")
}

// arg is the reporter to send; nil when no flag is set (the CLI then sends
// your harness's name and session id when it has no Stage connection).
func (r reporterFlags) arg(c *cmd) *agenttools.ReporterArg {
	if !c.set("as") && !c.set("harness") && !c.set("session-url") {
		return nil
	}
	return &agenttools.ReporterArg{Label: r.label, Harness: r.harness, URL: r.url}
}

// parseLinks reads --link LABEL=URL values.
func parseLinks(values []string) ([]agenttools.LinkArg, error) {
	var out []agenttools.LinkArg
	for _, v := range values {
		label, url, ok := strings.Cut(v, "=")
		if !ok || strings.TrimSpace(label) == "" || strings.TrimSpace(url) == "" {
			return nil, Usagef("--link takes LABEL=URL, got %q", v)
		}
		out = append(out, agenttools.LinkArg{Label: label, URL: url})
	}
	return out, nil
}

// prFlags are repeatable pull requests: --pr URL adds one and --pr-state S
// states the one before it.
type prFlags []agenttools.PullRequestArg

func (p *prFlags) register(c *cmd) {
	c.fs.Func("pr", "pull request link (repeatable)", func(v string) error {
		*p = append(*p, agenttools.PullRequestArg{URL: v})
		return nil
	})
	c.fs.Func("pr-state", "state of the --pr before it: "+prStates, func(v string) error {
		if len(*p) == 0 {
			return errors.New("put --pr URL before its --pr-state")
		}
		(*p)[len(*p)-1].State = v
		return nil
	})
}

const prStates = "draft, open, merged or closed"

// runTaskDetails is `task details ID` (ADR 0039): it records the given work
// details, or prints the recorded ones when no flag is given.
func runTaskDetails(ctx context.Context, c *cmd, rest []string, callerArgs func() (agenttools.CallerArgs, error)) error {
	var prs prFlags
	var branch, commit, worktree string
	var links list
	var replace bool
	prs.register(c)
	c.fs.StringVar(&branch, "branch", "", "branch the work is on (empty clears it)")
	c.fs.StringVar(&commit, "commit", "", "commit the work is in (empty clears it)")
	c.fs.StringVar(&worktree, "worktree", "", "worktree path (empty clears it)")
	c.fs.Var(&links, "link", "a labelled link, LABEL=URL (repeatable, up to 20)")
	c.fs.BoolVar(&replace, "replace", false, "keep only the given pull requests and links, each where given")
	if err := c.parse(rest); err != nil {
		return err
	}
	id, err := c.oneID()
	if err != nil {
		return err
	}
	a := agenttools.SetWorkDetailsArgs{TaskID: id, PullRequests: prs, Replace: replace}
	for name, f := range map[string]struct {
		from *string
		to   **string
	}{"branch": {&branch, &a.Branch}, "commit": {&commit, &a.Commit}, "worktree": {&worktree, &a.Worktree}} {
		if c.set(name) {
			*f.to = f.from
		}
	}
	if a.Links, err = parseLinks(links); err != nil {
		return err
	}
	if a.PullRequests == nil && a.Links == nil && a.Branch == nil && a.Commit == nil && a.Worktree == nil {
		if replace {
			return Usagef("task details: --replace needs --pr or --link")
		}
		t, err := c.ops().GetTask(ctx, agenttools.GetTaskArgs{ID: id})
		if err != nil {
			return err
		}
		return c.out(t.Work, func(w io.Writer) {
			if t.Work == nil {
				fmt.Fprintf(w, "No work details recorded for task %d\n", id)
				return
			}
			printWorkDetails(w, *t.Work)
		})
	}
	if a.CallerArgs, err = callerArgs(); err != nil {
		return err
	}
	res, err := c.ops().SetWorkDetails(ctx, a)
	if err != nil {
		return err
	}
	return c.out(res, func(w io.Writer) {
		Success(w, "Recorded task %d's work details", id)
		printWorkDetails(w, res)
	})
}

func printWorkDetails(w io.Writer, d contract.WorkDetails) {
	for _, p := range d.PullRequests {
		fmt.Fprintf(w, "  pr       %s  %s\n", p.URL, p.State)
	}
	for _, f := range []struct {
		name string
		v    *string
	}{{"branch", d.Branch}, {"commit", d.Commit}, {"worktree", d.Worktree}} {
		if f.v != nil {
			fmt.Fprintf(w, "  %-8s %s\n", f.name, *f.v)
		}
	}
	for _, l := range d.Links {
		fmt.Fprintf(w, "  link     %s: %s\n", l.Label, l.URL)
	}
}

func runTaskAgentRun(ctx context.Context, c *cmd, v string, rest []string) error {
	caller := c.sessionFlags("caller")
	callerArgs := func() (agenttools.CallerArgs, error) {
		ref, err := caller()
		return agenttools.CallerArgs{CallerSession: ref}, err
	}
	switch v {
	case "claim":
		var shared bool
		var rf reporterFlags
		c.fs.BoolVar(&shared, "shared", false, "share the claim: other sessions may claim the task too (default: exclusive to your session)")
		rf.register(c)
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
		res, err := c.ops().ClaimTask(ctx, agenttools.ClaimTaskArgs{CallerArgs: ca, ReporterArgs: agenttools.ReporterArgs{Reporter: rf.arg(c)}, TaskID: id, Exclusive: new(!shared)})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) {
			if res.Created {
				Success(w, "Claimed task %d", id)
			} else {
				Warn(w, "Task %d was already claimed", id)
			}
			fmt.Fprintln(w, res.Brief)
		})
	case "attach":
		var rf reporterFlags
		rf.register(c)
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
		res, err := c.ops().AttachSession(ctx, agenttools.AttachSessionArgs{CallerArgs: ca, ReporterArgs: agenttools.ReporterArgs{Reporter: rf.arg(c)}, TaskID: id})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { Success(w, "Listed on task %d's claim", id) })
	case "close":
		return runTaskClose(ctx, c, rest, callerArgs)
	case "complete", "fail":
		var a agenttools.ReportTaskArgs
		var summary, summaryFile, branch, worktree, pr, commit string
		var links list
		var noComplete bool
		var rf reporterFlags
		rf.register(c)
		if v == "complete" {
			c.fs.StringVar(&summary, "summary", "", "outcome summary (- = stdin); becomes the accepted result")
			c.fs.StringVar(&summaryFile, "summary-file", "", "read the summary from a file")
			c.fs.BoolVar(&noComplete, "no-complete", false, "leave the task for review instead of completing it")
		} else {
			c.fs.StringVar(&a.Reason, "reason", "", "why it failed (- = stdin)")
		}
		c.fs.StringVar(&branch, "branch", "", "branch the work is on")
		c.fs.StringVar(&worktree, "worktree", "", "worktree path")
		c.fs.StringVar(&pr, "pr", "", "pull request link")
		c.fs.StringVar(&a.PRState, "pr-state", "", "the pull request's state now: "+prStates)
		c.fs.StringVar(&commit, "commit", "", "commit the work is in")
		c.fs.Var(&links, "link", "a labelled link, LABEL=URL (repeatable, up to 20)")
		c.fs.StringVar(&a.RequestID, "request-id", "", "idempotency key (default: derived from the task and report)")
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		a.TaskID = id
		if c.set("branch") {
			a.Branch = &branch
		}
		if c.set("worktree") {
			a.Worktree = &worktree
		}
		if c.set("pr") {
			a.PRURL = &pr
		}
		if c.set("commit") {
			a.Commit = &commit
		}
		if a.Links, err = parseLinks(links); err != nil {
			return err
		}
		if v == "complete" {
			a.State = "completed"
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
				return Usagef("task complete: --summary (or --summary-file) is required")
			}
			a.Summary = summary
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
				return Usagef("task fail: --reason is required")
			}
		}
		a.Reporter = rf.arg(c)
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
				Warn(w, "Report already recorded for task %d", id)
			case res.Superseded:
				Warn(w, "%s", res.Message)
			case res.Replaced:
				Success(w, "Reported task %d completed; it was already completed, so this replaced its accepted result", id)
			case res.AcceptanceID != nil:
				Success(w, "Reported task %d completed", id)
			case v == "complete" && res.Task.AcceptanceID != nil:
				Warn(w, "Task %d already completed and its review is required; summary recorded as a note", id)
			case res.ReviewRequired:
				Success(w, "Reported task %d completed. Review required: it stays done until a person completes it in Stage", id)
			case v == "complete":
				Success(w, "Reported task %d completed; it waits for review", id)
			default:
				Success(w, "Reported task %d failed", id)
			}
		})
	case "details":
		return runTaskDetails(ctx, c, rest, callerArgs)
	case "ask":
		return runTaskAsk(ctx, c, rest, callerArgs)
	case "discard-run":
		var noStop bool
		var prompt string
		var attempt int
		c.fs.BoolVar(&noStop, "no-stop", false, "leave an active session running (default: stop it first)")
		c.fs.StringVar(&prompt, "prompt", "", "replace the prompt for the next run (- = stdin)")
		c.fs.IntVar(&attempt, "attempt", 0, "the attempt to discard (default: the task's current attempt)")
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
		a := agenttools.DiscardRunArgs{CallerArgs: ca, TaskID: id, Attempt: attempt, Stop: new(!noStop)}
		if c.set("prompt") {
			if prompt == "-" {
				b, err := io.ReadAll(c.env.Stdin)
				if err != nil {
					return err
				}
				prompt = string(b)
			}
			if strings.TrimSpace(prompt) == "" {
				return Usagef("task discard-run: --prompt must not be empty")
			}
			a.Prompt = &prompt
		}
		res, err := c.ops().DiscardRun(ctx, a)
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) {
			if res.Replayed {
				Warn(w, "Task %d's run was already discarded", id)
				return
			}
			Success(w, "Discarded task %d's run; back to backlog. Start it to run attempt %d", id, res.Task.LaunchAttempt+1)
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
		return c.out(res, func(w io.Writer) { Success(w, "Released task %d", id) })
	}
	return missingf("task %s: unknown", v)
}

// runTaskAsk is `task ask ID --question TEXT [--option O]... [--wait]`: a
// needs_input report. It prints the question id; --wait blocks for the
// answer and prints it (exit 3 on timeout, 1 when withdrawn).
func runTaskAsk(ctx context.Context, c *cmd, rest []string, callerArgs func() (agenttools.CallerArgs, error)) error {
	var a agenttools.ReportTaskArgs
	var options list
	var wait bool
	var timeout time.Duration
	var rf reporterFlags
	rf.register(c)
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
		return Usagef("task ask: --question is required")
	}
	a.TaskID, a.State, a.Options, a.Reporter = id, "needs_input", options, rf.arg(c)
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
				Warn(w, "Question %d was already asked on task %d", q.ID, id)
			} else {
				Success(w, "Asked question %d on task %d; it needs input until the user answers", q.ID, id)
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
			Warn(w, "Timed out waiting for the answer to question %d", q.ID)
		default:
			Warn(w, "Question %d was withdrawn; task %d is %s", q.ID, id, out.Task.State)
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

// runNext is stage next: the ready work in scope, or with --claim the next
// ready task claimed for the caller (ADR 0025).
func runNext(ctx context.Context, env Env, args []string) error {
	c := newCmd(env, "next")
	caller := c.sessionFlags("caller")
	var scope agenttools.ReadyScopeArgs
	var all, claim, shared bool
	var tree int64
	var limit int
	var rf reporterFlags
	rf.register(c)
	c.fs.StringVar(&scope.Project, "project", "", "project id or title (default: your session's project)")
	c.fs.BoolVar(&all, "all", false, "every project")
	c.fs.Int64Var(&tree, "tree", 0, "only this tree's ready members")
	c.fs.IntVar(&limit, "limit", 0, "max tasks (default 20)")
	c.fs.BoolVar(&claim, "claim", false, "claim the next ready task for your session and print its brief")
	c.fs.BoolVar(&shared, "shared", false, "with --claim: share the claim (default: exclusive to your session)")
	if err := c.parse(args); err != nil {
		return err
	}
	if len(c.pos) > 0 {
		return Usagef("next takes no arguments")
	}
	if all {
		if scope.Project != "" {
			return Usagef("next: --project and --all exclude each other")
		}
		scope.Project = "all"
	}
	scope.TreeID = int64Flag(c, "tree", tree)
	if shared && !claim {
		return Usagef("next: --shared applies with --claim")
	}
	if rf.arg(c) != nil && !claim {
		return Usagef("next: --as, --harness and --session-url apply with --claim")
	}
	ref, err := caller()
	if err != nil {
		return err
	}
	ca := agenttools.CallerArgs{CallerSession: ref}
	if claim {
		if c.set("limit") {
			return Usagef("next: --limit does not apply with --claim")
		}
		res, err := c.ops().ClaimNext(ctx, agenttools.ClaimNextArgs{CallerArgs: ca, ReadyScopeArgs: scope, ReporterArgs: agenttools.ReporterArgs{Reporter: rf.arg(c)}, Exclusive: new(!shared)})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) {
			if res.Task == nil {
				Warn(w, "%s", res.Message)
				return
			}
			Success(w, "Claimed task %d", res.Task.ID)
			fmt.Fprintln(w, res.Brief)
		})
	}
	res, err := c.ops().ListReady(ctx, agenttools.ListReadyArgs{CallerArgs: ca, ReadyScopeArgs: scope, Limit: limit})
	if err != nil {
		return err
	}
	return c.out(res, func(w io.Writer) { printReady(w, res, false) })
}

// runTreeNext is stage tree next ID: the tree's ready members with briefs.
func runTreeNext(ctx context.Context, c *cmd, rest []string) error {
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
	res, err := c.ops().ListReady(ctx, agenttools.ListReadyArgs{CallerArgs: agenttools.CallerArgs{CallerSession: ref},
		ReadyScopeArgs: agenttools.ReadyScopeArgs{TreeID: &id}, Limit: 100, Briefs: true})
	if err != nil {
		return err
	}
	return c.out(res, func(w io.Writer) { printReady(w, res, true) })
}

// printReady prints ready work: a row per task, then each brief.
func printReady(w io.Writer, res agenttools.ReadyOut, briefs bool) {
	if len(res.Tasks) == 0 {
		Warn(w, "No ready task in scope (%s).", readyScopeLabel(res.Scope))
		return
	}
	table(w, "ID\tPROJECT\tTREE\tTITLE\tREADY SINCE", func(tw io.Writer) {
		for _, t := range res.Tasks {
			tree := "-"
			if t.TreeID != nil {
				tree = fmt.Sprintf("#%d", *t.TreeID)
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", t.ID, t.Project, tree, t.Title, t.ReadySince.Local().Format("2006-01-02 15:04"))
		}
	})
	fmt.Fprintln(w, Dim("  Scope: "+readyScopeLabel(res.Scope)+". Claim one to work it (task claim ID), or take the next: next --claim."))
	if !briefs {
		return
	}
	for _, t := range res.Tasks {
		fmt.Fprintln(w)
		fmt.Fprintln(w, t.Brief)
	}
}

func readyScopeLabel(s client.ReadyScope) string {
	parts := []string{}
	switch {
	case s.ProjectID != nil && s.Source == "session":
		parts = append(parts, fmt.Sprintf("project %d (your session's)", *s.ProjectID))
	case s.ProjectID != nil:
		parts = append(parts, fmt.Sprintf("project %d", *s.ProjectID))
	case s.Source == "all":
		parts = append(parts, "every project")
	}
	if s.TreeID != nil {
		parts = append(parts, fmt.Sprintf("tree %d", *s.TreeID))
	}
	return strings.Join(parts, ", ")
}

// printTreeBrief prints a tree and, when requested, its agent brief.
func printTreeBrief(w io.Writer, t client.TreeBrief) {
	printTree(w, t.TreeDetail)
	if t.Brief != "" {
		fmt.Fprintln(w)
		fmt.Fprintln(w, t.Brief)
	}
}

// runTaskClose is `task close ID --reason TEXT` (ADR 0031): a task that ran
// is reported closed (a claim or the launched session ends with it); one
// that never ran is closed directly.
func runTaskClose(ctx context.Context, c *cmd, rest []string, callerArgs func() (agenttools.CallerArgs, error)) error {
	var reason, requestID string
	var rf reporterFlags
	rf.register(c)
	c.fs.StringVar(&reason, "reason", "", "why the work will not be done (- = stdin)")
	c.fs.StringVar(&requestID, "request-id", "", "idempotency key (default: derived from the task and reason)")
	if err := c.parse(rest); err != nil {
		return err
	}
	id, err := c.oneID()
	if err != nil {
		return err
	}
	if reason == "-" {
		b, err := io.ReadAll(c.env.Stdin)
		if err != nil {
			return err
		}
		reason = string(b)
	}
	if strings.TrimSpace(reason) == "" {
		return Usagef("task close: --reason is required")
	}
	if requestID == "" {
		sum := sha256.Sum256([]byte(reason))
		requestID = fmt.Sprintf("close-%d-%x", id, sum[:8])
	}
	t, err := c.ops().GetTask(ctx, agenttools.GetTaskArgs{ID: id})
	if err != nil {
		return err
	}
	if t.State == contract.StateBacklog && (t.AgentRun == nil || !t.AgentRun.Active) {
		res, err := c.ops().CloseTask(ctx, agenttools.CloseTaskArgs{ID: id, Reason: reason, RequestID: requestID})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) {
			if res.Held {
				Success(w, "Proposed closing task %d. Review required: a person closes it in Stage", id)
				return
			}
			Success(w, "Closed task %d", id)
		})
	}
	a := agenttools.ReportTaskArgs{TaskID: id, State: "closed", Summary: reason, RequestID: requestID}
	a.Reporter = rf.arg(c)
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
			Warn(w, "Report already recorded for task %d", id)
		case res.Superseded:
			Warn(w, "%s", res.Message)
		case res.ReviewRequired:
			Success(w, "Proposed closing task %d. Review required: a person closes it in Stage", id)
		default:
			Success(w, "Closed task %d", id)
		}
	})
}
