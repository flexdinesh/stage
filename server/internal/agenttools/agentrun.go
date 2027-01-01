package agenttools

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"

	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// Agent-run tasks and trees (ADR 0016): an agent claims work, runs it
// however it likes and reports the outcome. The caller session goes with
// every write and is recorded on the claim.

// ReporterArg is who you are, free-form (ADR 0016 "Reporters, sessions and
// evidence"). Field order matches contract.Reporter.
type ReporterArg struct {
	Label   string `json:"label,omitempty" jsonschema:"what to call you, e.g. your session or chat title (up to 200 bytes)"`
	Harness string `json:"harness,omitempty" jsonschema:"your harness or app by name (up to 100 bytes)"`
	URL     string `json:"url,omitempty" jsonschema:"a link to your session; the app links http and https only"`
}

// ReporterArgs carry the reporter.
type ReporterArgs struct {
	Reporter *ReporterArg `json:"reporter,omitempty" jsonschema:"who you are, shown on the task (label, harness, url; at least one); Stage verifies none of it. Omitted with no caller session, the CLI and stdio MCP send your harness's name and session id when that harness has no Stage connection"`
}

// LinkArg is a labelled link a report names.
type LinkArg struct {
	Label string `json:"label" jsonschema:"what it is, e.g. CI run, deploy, design doc (up to 200 bytes)"`
	URL   string `json:"url" jsonschema:"where it is (up to 2 KiB)"`
}

// ClaimTaskArgs is claim_task.
type ClaimTaskArgs struct {
	CallerArgs
	ReporterArgs
	TaskID    int64 `json:"taskId" jsonschema:"task to claim and work yourself"`
	Exclusive *bool `json:"exclusive,omitempty" jsonschema:"hold the task for your session (default true): another session's claim is refused (409 claim_held, naming the holder) until you report or release it; false shares the claim"`
}

func (o *Ops) ClaimTask(ctx context.Context, a ClaimTaskArgs) (client.TaskClaim, error) {
	c, reporter, err := o.reportingCaller(ctx, a.CallerArgs, a.Reporter)
	if err != nil {
		return client.TaskClaim{}, err
	}
	return o.Client.ClaimTask(ctx, a.TaskID, client.ClaimInput{Exclusive: exclusive(a.Exclusive), Reporter: reporter}, c.Session)
}

// AttachSessionArgs is attach_session.
type AttachSessionArgs struct {
	CallerArgs
	ReporterArgs
	TaskID int64 `json:"taskId" jsonschema:"claimed task you (a subagent or another session) work on too"`
}

func (o *Ops) AttachSession(ctx context.Context, a AttachSessionArgs) (client.Task, error) {
	c, reporter, err := o.reportingCaller(ctx, a.CallerArgs, a.Reporter)
	if err != nil {
		return client.Task{}, err
	}
	return o.Client.AttachSession(ctx, a.TaskID, reporter, c.Session)
}

// exclusive: claims hold their task unless the caller shares (ADR 0025).
func exclusive(v *bool) bool { return v == nil || *v }

// ReadyScopeArgs scope ready work (ADR 0025).
type ReadyScopeArgs struct {
	Project string `json:"project,omitempty" jsonschema:"project id or title, or all for every project; omitted = your session's project (with treeId: any project)"`
	TreeID  *int64 `json:"treeId,omitempty" jsonschema:"only this tree's ready members"`
}

// readyProject is the REST project scope: an id, all, or "" (the caller
// session's project).
func (o *Ops) readyProject(ctx context.Context, project string) (string, error) {
	switch project = strings.TrimSpace(project); project {
	case "", "all":
		return project, nil
	}
	p, _, err := agentctx.ResolveProject(ctx, o.Client, agentctx.Caller{}, project)
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(p.ID, 10), nil
}

// ListReadyArgs is list_ready.
type ListReadyArgs struct {
	CallerArgs
	ReadyScopeArgs
	Limit  int  `json:"limit,omitempty" jsonschema:"max tasks (default 20, at most 100)"`
	Briefs bool `json:"briefs,omitempty" jsonschema:"add each task's brief: prompt, accepted results of its needs and how to claim it"`
}

// ReadyRow is a ready task: the list_tasks row, when it became ready and,
// with briefs, its brief.
type ReadyRow struct {
	TaskRow
	ReadySince time.Time `json:"readySince"`
	Brief      string    `json:"brief,omitempty"`
}

// ReadyOut is list_ready.
type ReadyOut struct {
	Scope client.ReadyScope `json:"scope"`
	Tasks []ReadyRow        `json:"tasks"`
}

func (o *Ops) ListReady(ctx context.Context, a ListReadyArgs) (ReadyOut, error) {
	c, err := o.caller(ctx, a.CallerArgs)
	if err != nil {
		return ReadyOut{}, err
	}
	project, err := o.readyProject(ctx, a.Project)
	if err != nil {
		return ReadyOut{}, err
	}
	res, err := o.Client.ReadyTasks(ctx, client.ReadyQuery{Project: project, TreeID: a.TreeID, Limit: a.Limit, Briefs: a.Briefs}, c.Session)
	if err != nil {
		return ReadyOut{}, err
	}
	out := ReadyOut{Scope: res.Scope, Tasks: []ReadyRow{}}
	for _, t := range res.Tasks {
		out.Tasks = append(out.Tasks, ReadyRow{TaskRow: taskRow(t.Task), ReadySince: t.ReadySince, Brief: t.Brief})
	}
	return out, nil
}

// ClaimNextArgs is claim_next.
type ClaimNextArgs struct {
	CallerArgs
	ReadyScopeArgs
	ReporterArgs
	Exclusive *bool `json:"exclusive,omitempty" jsonschema:"hold the task for your session (default true); false shares the claim"`
}

// ClaimNextOut is claim_next: the claim (as claim_task) and the scope it
// used; task null with a message when nothing is ready.
type ClaimNextOut struct {
	client.ClaimNext
	Message string `json:"message,omitempty"`
}

func (o *Ops) ClaimNext(ctx context.Context, a ClaimNextArgs) (ClaimNextOut, error) {
	c, reporter, err := o.reportingCaller(ctx, a.CallerArgs, a.Reporter)
	if err != nil {
		return ClaimNextOut{}, err
	}
	project, err := o.readyProject(ctx, a.Project)
	if err != nil {
		return ClaimNextOut{}, err
	}
	res, err := o.Client.ClaimNext(ctx, client.ClaimNextInput{Project: project, TreeID: a.TreeID, Exclusive: exclusive(a.Exclusive), Reporter: reporter}, c.Session)
	if err != nil {
		return ClaimNextOut{}, err
	}
	out := ClaimNextOut{ClaimNext: res}
	if res.Task == nil {
		out.Message = "No ready task in scope: nothing to claim."
	}
	return out, nil
}

// ReportTaskArgs is report_task.
type ReportTaskArgs struct {
	CallerArgs
	ReporterArgs
	TaskID    int64     `json:"taskId" jsonschema:"claimed (or running) task to report on"`
	State     string    `json:"state" jsonschema:"completed | closed (the work will not be done; summary says why) | failed | needs_input (ask the user a question; the claim stays open)"`
	Summary   string    `json:"summary,omitempty" jsonschema:"completed: required markdown outcome (up to 16 KiB); becomes the accepted result dependents receive. closed: required reason the work will not be done"`
	Reason    string    `json:"reason,omitempty" jsonschema:"failed: required reason (up to 16 KiB)"`
	Branch    *string   `json:"branch,omitempty" jsonschema:"completed, closed, failed: branch the work is on; this and the next five fields are recorded as set_work_details does"`
	Worktree  *string   `json:"worktree,omitempty" jsonschema:"worktree path"`
	PRURL     *string   `json:"prUrl,omitempty" jsonschema:"pull request link (several: set_work_details)"`
	PRState   string    `json:"prState,omitempty" jsonschema:"prUrl's state now: draft | open | merged | closed"`
	Commit    *string   `json:"commit,omitempty" jsonschema:"commit the work is in"`
	Links     []LinkArg `json:"links,omitempty" jsonschema:"up to 20 labelled links (CI run, deploy, doc); with the summary and references they become the accepted result dependents receive"`
	Complete  *bool     `json:"complete,omitempty" jsonschema:"completed: complete the task and release dependents (default true); false leaves it for review"`
	RequestID string    `json:"requestId" jsonschema:"required idempotency key; reuse only when retrying identical content"`
	Question  string    `json:"question,omitempty" jsonschema:"needs_input: required question for the user (up to 16 KiB). No secrets. Stage records the answer."`
	Options   []string  `json:"options,omitempty" jsonschema:"needs_input: up to 10 suggested answers; the user may also type one"`
}

func (o *Ops) ReportTask(ctx context.Context, a ReportTaskArgs) (client.TaskReport, error) {
	c, reporter, err := o.reportingCaller(ctx, a.CallerArgs, a.Reporter)
	if err != nil {
		return client.TaskReport{}, err
	}
	links := reportLinks(a.Links)
	return o.Client.ReportTask(ctx, a.TaskID, contract.ReportInput{State: contract.TaskState(a.State), Summary: a.Summary, Reason: a.Reason,
		Branch: a.Branch, Worktree: a.Worktree, PRURL: a.PRURL, PRState: contract.PullRequestState(a.PRState), Commit: a.Commit, Links: links, Reporter: reporter,
		Complete: a.Complete, RequestID: a.RequestID, Question: a.Question, Options: a.Options}, c.Session)
}

// reportLinks is links for the API; nil (not given) stays nil.
func reportLinks(links []LinkArg) []contract.ReportLink {
	if links == nil {
		return nil
	}
	out := make([]contract.ReportLink, len(links))
	for i, l := range links {
		out[i] = contract.ReportLink(l)
	}
	return out
}

// PullRequestArg is a pull request set_work_details records.
type PullRequestArg struct {
	URL   string `json:"url" jsonschema:"full http(s) link"`
	State string `json:"state,omitempty" jsonschema:"its state now: draft | open | merged | closed (omit when unknown; a recorded state is kept)"`
}

// SetWorkDetailsArgs is set_work_details (ADR 0039).
type SetWorkDetailsArgs struct {
	CallerArgs
	TaskID       int64            `json:"taskId" jsonschema:"the task the work belongs to, in any state"`
	PullRequests []PullRequestArg `json:"pullRequests,omitempty" jsonschema:"pull requests, added or updated by url (up to 20)"`
	Branch       *string          `json:"branch,omitempty" jsonschema:"branch the work is on, not the checkout it started from; an empty string clears it"`
	Commit       *string          `json:"commit,omitempty" jsonschema:"commit the work is in (7 to 64 hex digits); an empty string clears it"`
	Worktree     *string          `json:"worktree,omitempty" jsonschema:"worktree path; an empty string clears it"`
	Links        []LinkArg        `json:"links,omitempty" jsonschema:"labelled links (preview, CI run, issue, doc, release), added or updated by label (up to 20)"`
	Replace      bool             `json:"replace,omitempty" jsonschema:"make pullRequests and links, each where given, exactly these lists: removes the others"`
}

func (o *Ops) SetWorkDetails(ctx context.Context, a SetWorkDetailsArgs) (contract.WorkDetails, error) {
	c, err := o.caller(ctx, a.CallerArgs)
	if err != nil {
		return contract.WorkDetails{}, err
	}
	in := contract.WorkDetailsInput{Branch: a.Branch, Commit: a.Commit, Worktree: a.Worktree, Links: reportLinks(a.Links), Replace: a.Replace}
	if a.PullRequests != nil {
		in.PullRequests = make([]contract.PullRequest, len(a.PullRequests))
		for i, p := range a.PullRequests {
			in.PullRequests[i] = contract.PullRequest{URL: p.URL, State: contract.PullRequestState(p.State)}
		}
	}
	return o.Client.SetWorkDetails(ctx, a.TaskID, in, c.Session)
}

// ReleaseTaskArgs is release_task.
type ReleaseTaskArgs struct {
	CallerArgs
	TaskID int64 `json:"taskId" jsonschema:"claimed task to hand back (returns to backlog)"`
}

func (o *Ops) ReleaseTask(ctx context.Context, a ReleaseTaskArgs) (client.Task, error) {
	c, err := o.caller(ctx, a.CallerArgs)
	if err != nil {
		return client.Task{}, err
	}
	return o.Client.ReleaseTask(ctx, a.TaskID, c.Session)
}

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
