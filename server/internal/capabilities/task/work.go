package task

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// Agent-run work (ADR 0016): an agent claims a task, runs it however it likes
// and reports the outcome. The caller session goes with every write and is
// recorded on the claim.

var workOperations = []capability.Operation{
	{
		Verb: "next", Effect: capability.Read, Runner: true,
		Route: "GET /api/tasks/ready", Formerly: []string{"list_ready"}, Handler: capability.Handle(Next),
		Description: "List the work you may take, oldest ready first: backlog tasks run by agent (standalone, or members of a tree run by agent whose needs are completed) with no open claim. Scope: project (id, title or all; omitted = your session's project) or treeId; a caller with neither gets project_required. briefs=true adds each task's brief.",
	},
	{
		Verb: "claim next", Effect: capability.Write, Runner: true,
		Route: "POST /api/tasks/claim-next", Formerly: []string{"claim_next"}, Handler: capability.Handle(ClaimNext),
		Description: "Take the next ready task (as task_next, oldest first) and claim it for your session in one atomic step, so two agents never get the same task. Returns the task_claim result and the scope used; task null when nothing is ready. Claims are exclusive by default.",
	},
	{
		Verb: "claim", Effect: capability.Write, Runner: true,
		Route: "POST /api/tasks/{id}/claim", Formerly: []string{"claim_task"}, Handler: capability.Handle(Claim),
		Description: "Claim a task to work it yourself (this session, others or subagents): Stage marks it running and launches nothing. Returns brief: the prompt, accepted results of its needs and how to report. The claim is exclusive by default: another session's claim gets 409 claim_held naming the holder (exclusive=false shares it). Also takes over a Stage-launched running or needs-input task whose work continues elsewhere. Needs must be completed; a backlog member of a tree run by Stage is refused: set the tree to run by agent first (tree_edit). A done task needs no claim: report it. Report with task_report.",
	},
	{
		Verb: "attach", Effect: capability.Write,
		Route: "POST /api/tasks/{id}/claim/sessions", Formerly: []string{"attach_session"}, Handler: capability.Handle(Attach),
		Description: "List yourself on a claimed task another session claimed: a subagent or another session working it. Sends your caller session and reporter (label, harness, url; at least one of the two); the task lists every session working it. Anyone may attach, an exclusive claim included; a repeat updates your reporter. Needs an open claim.",
	},
	{
		Verb: "details", Effect: capability.Write, Runner: true,
		Route: "PATCH /api/tasks/{id}/work", Formerly: []string{"set_work_details"}, Handler: capability.Handle(Details),
		Description: "Record where a task's work lives, so the user can find it: pull requests with their state, branch, commit, worktree, labelled links (preview, CI run, issue, doc, release). Optional, at any time and in any task state, finished included. Omitted fields keep their value; pull requests merge by url and links by label (replace=true makes the given lists exact). Leave out what does not apply and never guess. Update them before you finish: accepted results and dependents carry them. Changes no task state.",
	},
	{
		Verb: "report", Effect: capability.Write, Runner: true,
		Route: "POST /api/tasks/{id}/report", Formerly: []string{"report_task"}, Handler: capability.Handle(Report),
		Description: "Finish a task, your own included: state completed with summary (and branch, worktree, prUrl, commit, links) completes it with your summary as its accepted result and releases dependents, unless complete=false or the task's review is required (then it stays done for a person to review: reviewRequired and message say so); state closed with summary saying why the work will not be done closes it (dependents stay blocked); state failed with reason. Takes a claimed task, a running or needs-input task, ended work, or a done task awaiting review. From the task's own launched session it keeps that session followed; from anywhere else it takes the session over. To ask the user use ask_user (state needs_input with question and options does the same; never ask for secrets). reporter says who reports (listed on the claim when not yet). requestId replays exactly.",
	},
	{
		Verb: "close", Effect: capability.Write,
		Route: "POST /api/tasks/{id}/close", Formerly: []string{"close_task"}, Handler: capability.Handle(Close),
		Description: "Close a task: the work will not be done (reason required). Not while launching, running or needing input; a completed task must be reopened first; a claimed one is reported closed (task_report) or released. A closed task accepts no changes and never releases its dependents. With review required your close is proposed in a note and held for a person (held: true).",
	},
	{
		Verb: "release", Effect: capability.Write, Runner: true,
		Route: "POST /api/tasks/{id}/release", Formerly: []string{"release_task"}, Handler: capability.Handle(Release),
		Description: "Hand a claimed task back unfinished: it returns to backlog (ready again where its needs allow).",
	},
	{
		Verb: "reopen", Effect: capability.Write,
		Route: "POST /api/tasks/{id}/reopen", Formerly: []string{"reopen_task"}, Handler: capability.Handle(Reopen),
		Description: "Reopen a completed task, your own included: its accepted result stays in history and unclaimed dependents wait for acceptance again. requestId is an idempotency key.",
	},
}

// ScopeArgs scope ready work (ADR 0025).
type ScopeArgs struct {
	Project string `json:"project,omitempty" jsonschema:"project id or title, or all for every project; omitted = your session's project (with treeId: any project)"`
	TreeID  *int64 `json:"treeId,omitempty" jsonschema:"only this tree's ready members"`
}

// scopeProject is the REST project scope: an id, all, or "" (the caller
// session's project).
func scopeProject(ctx context.Context, api *capability.API, project string) (string, error) {
	switch project = strings.TrimSpace(project); project {
	case "", "all":
		return project, nil
	}
	p, _, err := agentctx.ResolveProject(ctx, api.Client, agentctx.Caller{}, project)
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(p.ID, 10), nil
}

// NextArgs is task_next.
type NextArgs struct {
	capability.CallerArgs
	ScopeArgs
	Limit  int  `json:"limit,omitempty" jsonschema:"max tasks (default 20, at most 100)"`
	Briefs bool `json:"briefs,omitempty" jsonschema:"add each task's brief: prompt, accepted results of its needs and how to claim it"`
}

// NextRow is a ready task: the task_list row, when it became ready and,
// with briefs, its brief.
type NextRow struct {
	Row
	ReadySince time.Time `json:"readySince"`
	Brief      string    `json:"brief,omitempty"`
}

// NextOut is task_next.
type NextOut struct {
	Scope client.ReadyScope `json:"scope"`
	Tasks []NextRow         `json:"tasks"`
}

func Next(ctx context.Context, api *capability.API, a NextArgs) (NextOut, error) {
	c, _, err := api.ResolveCaller(ctx, a.CallerArgs)
	if err != nil {
		return NextOut{}, err
	}
	project, err := scopeProject(ctx, api, a.Project)
	if err != nil {
		return NextOut{}, err
	}
	res, err := api.Client.ReadyTasks(ctx, client.ReadyQuery{Project: project, TreeID: a.TreeID, Limit: a.Limit, Briefs: a.Briefs}, c.Session)
	if err != nil {
		return NextOut{}, err
	}
	out := NextOut{Scope: res.Scope, Tasks: []NextRow{}}
	for _, t := range res.Tasks {
		out.Tasks = append(out.Tasks, NextRow{Row: row(t.Task), ReadySince: t.ReadySince, Brief: t.Brief})
	}
	return out, nil
}

// ClaimNextArgs is task_claim_next.
type ClaimNextArgs struct {
	capability.CallerArgs
	ScopeArgs
	capability.ReporterArgs
	Exclusive *bool `json:"exclusive,omitempty" jsonschema:"hold the task for your session (default true); false shares the claim"`
}

// ClaimNextOut is task_claim_next: the claim (as task_claim) and the scope it
// used; task null with a message when nothing is ready.
type ClaimNextOut struct {
	client.ClaimNext
	Message string `json:"message,omitempty"`
}

func ClaimNext(ctx context.Context, api *capability.API, a ClaimNextArgs) (ClaimNextOut, error) {
	c, reporter, err := api.ReportingCaller(ctx, a.CallerArgs, a.Reporter)
	if err != nil {
		return ClaimNextOut{}, err
	}
	project, err := scopeProject(ctx, api, a.Project)
	if err != nil {
		return ClaimNextOut{}, err
	}
	res, err := api.Client.ClaimNext(ctx, client.ClaimNextInput{Project: project, TreeID: a.TreeID, Exclusive: exclusive(a.Exclusive), Reporter: reporter}, c.Session)
	if err != nil {
		return ClaimNextOut{}, err
	}
	out := ClaimNextOut{ClaimNext: res}
	if res.Task == nil {
		out.Message = "No ready task in scope: nothing to claim."
	}
	return out, nil
}

// ClaimArgs is task_claim.
type ClaimArgs struct {
	capability.CallerArgs
	capability.ReporterArgs
	TaskID    int64 `json:"taskId" jsonschema:"task to claim and work yourself"`
	Exclusive *bool `json:"exclusive,omitempty" jsonschema:"hold the task for your session (default true): another session's claim is refused (409 claim_held, naming the holder) until you report or release it; false shares the claim"`
}

func Claim(ctx context.Context, api *capability.API, a ClaimArgs) (client.TaskClaim, error) {
	c, reporter, err := api.ReportingCaller(ctx, a.CallerArgs, a.Reporter)
	if err != nil {
		return client.TaskClaim{}, err
	}
	return api.Client.ClaimTask(ctx, a.TaskID, client.ClaimInput{Exclusive: exclusive(a.Exclusive), Reporter: reporter}, c.Session)
}

// AttachArgs is task_attach.
type AttachArgs struct {
	capability.CallerArgs
	capability.ReporterArgs
	TaskID int64 `json:"taskId" jsonschema:"claimed task you (a subagent or another session) work on too"`
}

func Attach(ctx context.Context, api *capability.API, a AttachArgs) (client.Task, error) {
	c, reporter, err := api.ReportingCaller(ctx, a.CallerArgs, a.Reporter)
	if err != nil {
		return client.Task{}, err
	}
	return api.Client.AttachSession(ctx, a.TaskID, reporter, c.Session)
}

// Link is a labelled link a report names.
type Link struct {
	Label string `json:"label" jsonschema:"what it is, e.g. CI run, deploy, design doc (up to 200 bytes)"`
	URL   string `json:"url" jsonschema:"where it is (up to 2 KiB)"`
}

// PullRequest is a pull request task_details records.
type PullRequest struct {
	URL   string `json:"url" jsonschema:"full http(s) link"`
	State string `json:"state,omitempty" jsonschema:"its state now: draft | open | merged | closed (omit when unknown; a recorded state is kept)"`
}

// DetailsArgs is task_details (ADR 0039).
type DetailsArgs struct {
	capability.CallerArgs
	TaskID       int64         `json:"taskId" jsonschema:"the task the work belongs to, in any state"`
	PullRequests []PullRequest `json:"pullRequests,omitempty" jsonschema:"pull requests, added or updated by url (up to 20)"`
	Branch       *string       `json:"branch,omitempty" jsonschema:"branch the work is on, not the checkout it started from; an empty string clears it"`
	Commit       *string       `json:"commit,omitempty" jsonschema:"commit the work is in (7 to 64 hex digits); an empty string clears it"`
	Worktree     *string       `json:"worktree,omitempty" jsonschema:"worktree path; an empty string clears it"`
	Links        []Link        `json:"links,omitempty" jsonschema:"labelled links (preview, CI run, issue, doc, release), added or updated by label (up to 20)"`
	Replace      bool          `json:"replace,omitempty" jsonschema:"make pullRequests and links, each where given, exactly these lists: removes the others"`
}

func Details(ctx context.Context, api *capability.API, a DetailsArgs) (contract.WorkDetails, error) {
	c, _, err := api.ResolveCaller(ctx, a.CallerArgs)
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
	return api.Client.SetWorkDetails(ctx, a.TaskID, in, c.Session)
}

// ReportArgs is task_report.
type ReportArgs struct {
	capability.CallerArgs
	capability.ReporterArgs
	TaskID    int64    `json:"taskId" jsonschema:"claimed (or running) task to report on"`
	State     string   `json:"state" jsonschema:"completed | closed (the work will not be done; summary says why) | failed | needs_input (what ask_user does; the claim stays open)"`
	Summary   string   `json:"summary,omitempty" jsonschema:"completed: required markdown outcome (up to 16 KiB); becomes the accepted result dependents receive. closed: required reason the work will not be done"`
	Reason    string   `json:"reason,omitempty" jsonschema:"failed: required reason (up to 16 KiB)"`
	Branch    *string  `json:"branch,omitempty" jsonschema:"completed, closed, failed: branch the work is on; this and the next five fields are recorded as task_details does"`
	Worktree  *string  `json:"worktree,omitempty" jsonschema:"worktree path"`
	PRURL     *string  `json:"prUrl,omitempty" jsonschema:"pull request link (several: task_details)"`
	PRState   string   `json:"prState,omitempty" jsonschema:"prUrl's state now: draft | open | merged | closed"`
	Commit    *string  `json:"commit,omitempty" jsonschema:"commit the work is in"`
	Links     []Link   `json:"links,omitempty" jsonschema:"up to 20 labelled links (CI run, deploy, doc); with the summary and references they become the accepted result dependents receive"`
	Complete  *bool    `json:"complete,omitempty" jsonschema:"completed: complete the task and release dependents (default true); false leaves it for review"`
	RequestID string   `json:"requestId" jsonschema:"required idempotency key; reuse only when retrying identical content"`
	Question  string   `json:"question,omitempty" jsonschema:"needs_input: required question for the user (up to 16 KiB). No secrets. Stage records the answer."`
	Options   []string `json:"options,omitempty" jsonschema:"needs_input: up to 10 suggested answers; the user may also type one"`
}

func Report(ctx context.Context, api *capability.API, a ReportArgs) (client.TaskReport, error) {
	c, reporter, err := api.ReportingCaller(ctx, a.CallerArgs, a.Reporter)
	if err != nil {
		return client.TaskReport{}, err
	}
	links := reportLinks(a.Links)
	return api.Client.ReportTask(ctx, a.TaskID, contract.ReportInput{State: contract.TaskState(a.State), Summary: a.Summary, Reason: a.Reason,
		Branch: a.Branch, Worktree: a.Worktree, PRURL: a.PRURL, PRState: contract.PullRequestState(a.PRState), Commit: a.Commit, Links: links, Reporter: reporter,
		Complete: a.Complete, RequestID: a.RequestID, Question: a.Question, Options: a.Options}, c.Session)
}

// reportLinks is links for the API; nil (not given) stays nil.
func reportLinks(links []Link) []contract.ReportLink {
	if links == nil {
		return nil
	}
	out := make([]contract.ReportLink, len(links))
	for i, l := range links {
		out[i] = contract.ReportLink(l)
	}
	return out
}

// CloseArgs is task_close (ADR 0031).
type CloseArgs struct {
	ID        int64  `json:"id" jsonschema:"task id"`
	Reason    string `json:"reason" jsonschema:"required: why the work will not be done (up to 16 KiB)"`
	RequestID string `json:"requestId,omitempty" jsonschema:"idempotency key"`
}

func Close(ctx context.Context, api *capability.API, a CloseArgs) (client.TaskClose, error) {
	return api.Client.CloseTask(ctx, a.ID, contract.CloseRequest{RequestID: a.RequestID, Reason: a.Reason})
}

// ReleaseArgs is task_release.
type ReleaseArgs struct {
	capability.CallerArgs
	TaskID int64 `json:"taskId" jsonschema:"claimed task to hand back (returns to backlog)"`
}

func Release(ctx context.Context, api *capability.API, a ReleaseArgs) (client.Task, error) {
	c, _, err := api.ResolveCaller(ctx, a.CallerArgs)
	if err != nil {
		return client.Task{}, err
	}
	return api.Client.ReleaseTask(ctx, a.TaskID, c.Session)
}

// ReopenArgs is task_reopen.
type ReopenArgs struct {
	capability.CallerArgs
	TaskID int64 `json:"taskId" jsonschema:"task to reopen"`
	// Revision guards a reopen; omitted, Stage reopens the current result.
	Revision  int64  `json:"revision,omitempty" jsonschema:"acceptanceRevision from task_show to refuse the reopen if the task's acceptance changed since; omit to reopen the current result"`
	RequestID string `json:"requestId" jsonschema:"required idempotency key; reuse only when retrying identical content"`
}

func Reopen(ctx context.Context, api *capability.API, a ReopenArgs) (contract.AcceptanceResult, error) {
	c, _, err := api.ResolveCaller(ctx, a.CallerArgs)
	if err != nil {
		return contract.AcceptanceResult{}, err
	}
	return api.Client.ReopenTask(ctx, a.TaskID, contract.AcceptanceRequest{RequestID: a.RequestID, Revision: a.Revision}, c.Session)
}
