package task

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

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// next is `task next` (ADR 0025): the ready work in scope, or with --claim the
// next ready task claimed for the caller. claims: `task claim next`.
func (c command) next(ctx context.Context, claims bool) error {
	name := c.Flags.Name()
	caller := c.callerFlags()
	var scope ScopeArgs
	var all, shared bool
	var tree int64
	var limit int
	reporter := c.ReporterFlags()
	c.Flags.StringVar(&scope.Project, "project", "", "project id or title (default: your session's project)")
	c.Flags.BoolVar(&all, "all", false, "every project")
	c.Flags.Int64Var(&tree, "tree", 0, "only this tree's ready members")
	if !claims {
		c.Flags.IntVar(&limit, "limit", 0, "max tasks (default 20)")
		c.Flags.BoolVar(&claims, "claim", false, "claim the next ready task for your session and print its brief")
	}
	c.Flags.BoolVar(&shared, "shared", false, "share the claim (default: exclusive to your session)")
	pos, err := c.Parse(c.args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return capability.Usagef("%s takes no arguments", name)
	}
	if all {
		if scope.Project != "" {
			return capability.Usagef("%s: --project and --all exclude each other", name)
		}
		scope.Project = "all"
	}
	scope.TreeID = capability.IfGiven(c.Command, "tree", tree)
	if shared && !claims {
		return capability.Usagef("%s: --shared applies with --claim", name)
	}
	if reporter() != nil && !claims {
		return capability.Usagef("%s: --as, --harness and --session-url apply with --claim", name)
	}
	ca, err := caller()
	if err != nil {
		return err
	}
	if !claims {
		res, err := Next(ctx, c.API(), NextArgs{CallerArgs: ca, ScopeArgs: scope, Limit: limit})
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) { printReady(w, res, false) })
	}
	if c.Given("limit") {
		return capability.Usagef("%s: --limit does not apply with --claim", name)
	}
	a := ClaimNextArgs{CallerArgs: ca, ScopeArgs: scope, Exclusive: new(!shared)}
	a.Reporter = reporter()
	res, err := ClaimNext(ctx, c.API(), a)
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) {
		if res.Task == nil {
			capability.Warn(w, "%s", res.Message)
			return
		}
		capability.Success(w, "Claimed task %d", res.Task.ID)
		fmt.Fprintln(w, res.Brief)
	})
}

// RunTreeNext is `stage tree next ID`: the tree's ready members with briefs.
func RunTreeNext(ctx context.Context, cli capability.CLI, args []string) error {
	c := command{Command: cli("tree next"), args: args}
	caller := c.callerFlags()
	id, err := c.parseID()
	if err != nil {
		return err
	}
	a := NextArgs{ScopeArgs: ScopeArgs{TreeID: &id}, Limit: 100, Briefs: true}
	if a.CallerArgs, err = caller(); err != nil {
		return err
	}
	res, err := Next(ctx, c.API(), a)
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) { printReady(w, res, true) })
}

func (c command) claim(ctx context.Context) error {
	caller := c.callerFlags()
	reporter := c.ReporterFlags()
	var shared bool
	c.Flags.BoolVar(&shared, "shared", false, "share the claim: other sessions may claim the task too (default: exclusive to your session)")
	id, err := c.parseID()
	if err != nil {
		return err
	}
	a := ClaimArgs{TaskID: id, Exclusive: new(!shared)}
	a.Reporter = reporter()
	if a.CallerArgs, err = caller(); err != nil {
		return err
	}
	res, err := Claim(ctx, c.API(), a)
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) {
		if res.Created {
			capability.Success(w, "Claimed task %d", id)
		} else {
			capability.Warn(w, "Task %d was already claimed", id)
		}
		fmt.Fprintln(w, res.Brief)
	})
}

func (c command) attach(ctx context.Context) error {
	caller := c.callerFlags()
	reporter := c.ReporterFlags()
	id, err := c.parseID()
	if err != nil {
		return err
	}
	a := AttachArgs{TaskID: id}
	a.Reporter = reporter()
	if a.CallerArgs, err = caller(); err != nil {
		return err
	}
	res, err := Attach(ctx, c.API(), a)
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) { capability.Success(w, "Listed on task %d's claim", id) })
}

// parseLinks reads --link LABEL=URL values.
func parseLinks(values []string) ([]Link, error) {
	var out []Link
	for _, v := range values {
		label, url, ok := strings.Cut(v, "=")
		if !ok || strings.TrimSpace(label) == "" || strings.TrimSpace(url) == "" {
			return nil, capability.Usagef("--link takes LABEL=URL, got %q", v)
		}
		out = append(out, Link{Label: label, URL: url})
	}
	return out, nil
}

const prStates = "draft, open, merged or closed"

// details is `task details ID` (ADR 0039): it records the given work details,
// or prints the recorded ones when no flag is given.
func (c command) details(ctx context.Context) error {
	caller := c.callerFlags()
	var a DetailsArgs
	var branch, commit, worktree string
	var links capability.Texts
	// --pr URL adds a pull request and --pr-state S states the one before it.
	c.Flags.Func("pr", "pull request link (repeatable)", func(v string) error {
		a.PullRequests = append(a.PullRequests, PullRequest{URL: v})
		return nil
	})
	c.Flags.Func("pr-state", "state of the --pr before it: "+prStates, func(v string) error {
		if len(a.PullRequests) == 0 {
			return errors.New("put --pr URL before its --pr-state")
		}
		a.PullRequests[len(a.PullRequests)-1].State = v
		return nil
	})
	c.Flags.StringVar(&branch, "branch", "", "branch the work is on (empty clears it)")
	c.Flags.StringVar(&commit, "commit", "", "commit the work is in (empty clears it)")
	c.Flags.StringVar(&worktree, "worktree", "", "worktree path (empty clears it)")
	c.Flags.Var(&links, "link", "a labelled link, LABEL=URL (repeatable, up to 20)")
	c.Flags.BoolVar(&a.Replace, "replace", false, "keep only the given pull requests and links, each where given")
	var err error
	if a.TaskID, err = c.parseID(); err != nil {
		return err
	}
	a.Branch = capability.IfGiven(c.Command, "branch", branch)
	a.Commit = capability.IfGiven(c.Command, "commit", commit)
	a.Worktree = capability.IfGiven(c.Command, "worktree", worktree)
	if a.Links, err = parseLinks(links); err != nil {
		return err
	}
	if a.PullRequests == nil && a.Links == nil && a.Branch == nil && a.Commit == nil && a.Worktree == nil {
		if a.Replace {
			return capability.Usagef("task details: --replace needs --pr or --link")
		}
		t, err := Show(ctx, c.API(), ShowArgs{ID: a.TaskID})
		if err != nil {
			return err
		}
		return c.Out(t.Work, func(w io.Writer) {
			if t.Work == nil {
				fmt.Fprintf(w, "No work details recorded for task %d\n", a.TaskID)
				return
			}
			capability.PrintWorkDetails(w, *t.Work)
		})
	}
	if a.CallerArgs, err = caller(); err != nil {
		return err
	}
	res, err := Details(ctx, c.API(), a)
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) {
		capability.Success(w, "Recorded task %d's work details", a.TaskID)
		capability.PrintWorkDetails(w, res)
	})
}

// States a report names on the wire.
const (
	stateCompleted = "completed"
	stateClosed    = "closed"
	stateFailed    = "failed"
)

// report is `task complete`, `task fail` and, for either and a close,
// `task report --state`.
func (c command) report(ctx context.Context) error {
	caller := c.callerFlags()
	var a ReportArgs
	var summaryFile, branch, worktree, pr, commit string
	var links capability.Texts
	var noComplete bool
	reporter := c.ReporterFlags()
	switch c.verb {
	case "complete":
		a.State = stateCompleted
	case "fail":
		a.State = stateFailed
	default:
		c.Flags.StringVar(&a.State, "state", "", "completed, closed or failed")
	}
	if c.verb != "fail" {
		c.Flags.StringVar(&a.Summary, "summary", "", "outcome summary (- = stdin); becomes the accepted result")
		c.Flags.StringVar(&summaryFile, "summary-file", "", "read the summary from a file")
		c.Flags.BoolVar(&noComplete, "no-complete", false, "leave the task for review instead of completing it")
	}
	if c.verb != "complete" {
		c.Flags.StringVar(&a.Reason, "reason", "", "why it failed (- = stdin)")
	}
	c.Flags.StringVar(&branch, "branch", "", "branch the work is on")
	c.Flags.StringVar(&worktree, "worktree", "", "worktree path")
	c.Flags.StringVar(&pr, "pr", "", "pull request link")
	c.Flags.StringVar(&a.PRState, "pr-state", "", "the pull request's state now: "+prStates)
	c.Flags.StringVar(&commit, "commit", "", "commit the work is in")
	c.Flags.Var(&links, "link", "a labelled link, LABEL=URL (repeatable, up to 20)")
	c.Flags.StringVar(&a.RequestID, "request-id", "", "idempotency key (default: derived from the task and report)")
	var err error
	if a.TaskID, err = c.parseID(); err != nil {
		return err
	}
	a.Branch = capability.IfGiven(c.Command, "branch", branch)
	a.Worktree = capability.IfGiven(c.Command, "worktree", worktree)
	a.PRURL = capability.IfGiven(c.Command, "pr", pr)
	a.Commit = capability.IfGiven(c.Command, "commit", commit)
	if a.Links, err = parseLinks(links); err != nil {
		return err
	}
	switch a.State {
	case stateCompleted, stateClosed:
		if c.Given("summary-file") {
			b, err := os.ReadFile(summaryFile)
			if err != nil {
				return err
			}
			a.Summary = string(b)
		} else if err := c.text(&a.Summary); err != nil {
			return err
		}
		if strings.TrimSpace(a.Summary) == "" {
			return capability.Usagef("task %s: --summary (or --summary-file) is required", c.verb)
		}
		if noComplete {
			a.Complete = new(false)
		}
	case stateFailed:
		if err := c.text(&a.Reason); err != nil {
			return err
		}
		if strings.TrimSpace(a.Reason) == "" {
			return capability.Usagef("task %s: --reason is required", c.verb)
		}
	default:
		return capability.Usagef("task report: want --state completed, closed or failed (ask the user with `ask user`)")
	}
	a.Reporter = reporter()
	if a.RequestID == "" {
		raw, err := json.Marshal(a)
		if err != nil {
			return err
		}
		a.RequestID = fmt.Sprintf("report-%d-%s", a.TaskID, digest(raw))
	}
	if a.CallerArgs, err = caller(); err != nil {
		return err
	}
	return c.sendReport(ctx, a)
}

// text replaces "-" with stdin.
func (c command) text(s *string) error {
	if *s != "-" {
		return nil
	}
	in, err := c.ReadStdin()
	if err != nil {
		return err
	}
	*s = *in
	return nil
}

// digest is what a derived request id names its content by.
func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return fmt.Sprintf("%x", sum[:8])
}

func (c command) sendReport(ctx context.Context, a ReportArgs) error {
	res, err := Report(ctx, c.API(), a)
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) { printReport(w, a, res) })
}

func printReport(w io.Writer, a ReportArgs, res client.TaskReport) {
	id := a.TaskID
	switch {
	case res.Replayed:
		capability.Warn(w, "Report already recorded for task %d", id)
	case res.Superseded:
		capability.Warn(w, "%s", res.Message)
	case a.State == stateClosed:
		printClosed(w, id, res.ReviewRequired)
	case res.Replaced:
		capability.Success(w, "Reported task %d completed; it was already completed, so this replaced its accepted result", id)
	case res.AcceptanceID != nil:
		capability.Success(w, "Reported task %d completed", id)
	case a.State == stateCompleted && res.Task.AcceptanceID != nil:
		capability.Warn(w, "Task %d already completed and its review is required; summary recorded as a note", id)
	case res.ReviewRequired:
		capability.Success(w, "Reported task %d completed. Review required: it stays done until a person completes it in Stage", id)
	case a.State == stateCompleted:
		capability.Success(w, "Reported task %d completed; it waits for review", id)
	default:
		capability.Success(w, "Reported task %d failed", id)
	}
}

// close is `task close ID --reason TEXT` (ADR 0031): a task that ran is
// reported closed (a claim or the launched session ends with it); one that
// never ran is closed directly.
func (c command) close(ctx context.Context) error {
	caller := c.callerFlags()
	var reason, requestID string
	reporter := c.ReporterFlags()
	c.Flags.StringVar(&reason, "reason", "", "why the work will not be done (- = stdin)")
	c.Flags.StringVar(&requestID, "request-id", "", "idempotency key (default: derived from the task and reason)")
	id, err := c.parseID()
	if err != nil {
		return err
	}
	if err := c.text(&reason); err != nil {
		return err
	}
	if strings.TrimSpace(reason) == "" {
		return capability.Usagef("task close: --reason is required")
	}
	if requestID == "" {
		requestID = fmt.Sprintf("close-%d-%s", id, digest([]byte(reason)))
	}
	t, err := Show(ctx, c.API(), ShowArgs{ID: id})
	if err != nil {
		return err
	}
	if t.State == contract.StateBacklog && (t.AgentRun == nil || !t.AgentRun.Active) {
		res, err := Close(ctx, c.API(), CloseArgs{ID: id, Reason: reason, RequestID: requestID})
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) { printClosed(w, id, res.Held) })
	}
	a := ReportArgs{TaskID: id, State: stateClosed, Summary: reason, RequestID: requestID}
	a.Reporter = reporter()
	if a.CallerArgs, err = caller(); err != nil {
		return err
	}
	return c.sendReport(ctx, a)
}

func printClosed(w io.Writer, id int64, held bool) {
	if held {
		capability.Success(w, "Proposed closing task %d. Review required: a person closes it in Stage", id)
		return
	}
	capability.Success(w, "Closed task %d", id)
}

func (c command) release(ctx context.Context) error {
	caller := c.callerFlags()
	id, err := c.parseID()
	if err != nil {
		return err
	}
	a := ReleaseArgs{TaskID: id}
	if a.CallerArgs, err = caller(); err != nil {
		return err
	}
	res, err := Release(ctx, c.API(), a)
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) { capability.Success(w, "Released task %d", id) })
}

func (c command) reopen(ctx context.Context) error {
	caller := c.callerFlags()
	var a ReopenArgs
	c.Flags.Int64Var(&a.Revision, "revision", 0, "acceptance revision you saw (task show); refused if it changed. Default: the current one")
	c.Flags.StringVar(&a.RequestID, "request-id", "", "idempotency key (default: derived from the task and --revision, else new)")
	id, err := c.parseID()
	if err != nil {
		return err
	}
	a.TaskID = id
	if a.RequestID == "" {
		a.RequestID = fmt.Sprintf("reopen-%d-%d", id, a.Revision)
		if a.Revision == 0 {
			a.RequestID = fmt.Sprintf("reopen-%d-t%d", id, time.Now().UnixNano())
		}
	}
	if a.CallerArgs, err = caller(); err != nil {
		return err
	}
	res, err := Reopen(ctx, c.API(), a)
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) { capability.Success(w, "Reopened task %d", id) })
}

// printReady prints ready work: a row per task, then each brief.
func printReady(w io.Writer, res NextOut, briefs bool) {
	if len(res.Tasks) == 0 {
		capability.Warn(w, "No ready task in scope (%s).", scopeLabel(res.Scope))
		return
	}
	capability.Table(w, "ID\tPROJECT\tTREE\tTITLE\tREADY SINCE", func(tw io.Writer) {
		for _, t := range res.Tasks {
			tree := "-"
			if t.TreeID != nil {
				tree = fmt.Sprintf("#%d", *t.TreeID)
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", t.ID, t.Project, tree, t.Title, t.ReadySince.Local().Format("2006-01-02 15:04"))
		}
	})
	fmt.Fprintln(w, capability.Dim("  Scope: "+scopeLabel(res.Scope)+". Claim one to work it (task claim ID), or take the next: next --claim."))
	if !briefs {
		return
	}
	for _, t := range res.Tasks {
		fmt.Fprintln(w)
		fmt.Fprintln(w, t.Brief)
	}
}

func scopeLabel(s client.ReadyScope) string {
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
