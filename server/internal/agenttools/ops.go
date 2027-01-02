// Package agenttools is the agent interface to stage: operations over the
// REST client, exposed as MCP tools (stdio `stage mcp`, HTTP /mcp) and as
// CLI commands. Inputs and outputs are the tool schemas.
package agenttools

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/capability/runconfig"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Ops runs the agent operations that have not moved to a capability yet
// (ADR 0049).
type Ops struct {
	capability.API
	// PollEvery is wait_task's poll interval (default 3s).
	PollEvery time.Duration
	// CLI is the installed CLI's name the guidance names (default "stage").
	CLI string
	// Profile selects the tools NewServer lists ("" is full, ADR 0028).
	Profile Profile
}

func (o *Ops) cli() string {
	if o.CLI == "" {
		return "stage"
	}
	return o.CLI
}

// CallerArgs override the environment's caller.
type CallerArgs = capability.CallerArgs

func (o *Ops) caller(ctx context.Context, a CallerArgs) (agentctx.Caller, error) {
	c, _, err := o.ResolveCaller(ctx, a)
	return c, err
}

// reportingCaller is the caller and the reporter to send: the one given,
// else, when the harness session variable is set but its harness has no
// Stage connection here, that harness's name and the session id (ADR 0016
// "Reporters, sessions and evidence").
func (o *Ops) reportingCaller(ctx context.Context, a CallerArgs, given *ReporterArg) (agentctx.Caller, *contract.Reporter, error) {
	c, h, err := o.ResolveCaller(ctx, a)
	if err != nil {
		return c, nil, err
	}
	if given != nil {
		r := contract.Reporter(*given)
		return c, &r, nil
	}
	if c.Session == nil {
		return c, h.Unconnected, nil
	}
	return c, nil, nil
}

// IDArgs names one task.
type IDArgs struct {
	ID int64 `json:"id" jsonschema:"task id"`
}

// ---- context, projects, models ----

// ContextOut is get_context.
type ContextOut struct {
	Session       *contract.SessionRef `json:"session"`
	Cwd           string               `json:"cwd"`
	Project       *contract.Project    `json:"project"`
	ProjectSource string               `json:"projectSource"` // session | "" (unresolved)
	ProjectError  string               `json:"projectError,omitempty"`
	// CallerTaskID: the stage task that owns the caller's session.
	CallerTaskID            *int64  `json:"callerTaskId"`
	LaunchAttempt           int     `json:"launchAttempt,omitempty"`
	SecretRequestsAvailable bool    `json:"secretRequestsAvailable"`
	SecretRequestsReason    string  `json:"secretRequestsReason,omitempty"`
	BindingID               *int64  `json:"bindingId"`
	WorkspaceID             string  `json:"workspaceId,omitempty"`
	TreeID                  *int64  `json:"treeId"`
	TreeTitle               *string `json:"treeTitle"`
	APIURL                  string  `json:"apiUrl"`
	// SessionSource: where session came from (request, argument,
	// STAGE_CALLER_SESSION or a harness variable such as T3CODE_THREAD_ID).
	SessionSource string `json:"sessionSource,omitempty"`
	// CallerWarning: why a harness session variable named no caller.
	CallerWarning string `json:"callerWarning,omitempty"`
	// Machines says that more than one machine can run Project, and how to
	// see what each can take ("": at most one can).
	Machines string `json:"machines,omitempty"`
}

// CapacityArgs is get_capacity.
type CapacityArgs struct {
	Project string `json:"project,omitempty" jsonschema:"project id or title: only machines that can run it are usable, with the connectionId and workspaceId to create tasks there; omitted = every machine with its projects"`
}

// Capacity is what each machine can take now.
func (o *Ops) Capacity(ctx context.Context, a CapacityArgs) (contract.Capacity, error) {
	var project int64
	if strings.TrimSpace(a.Project) != "" {
		p, _, err := agentctx.ResolveProject(ctx, o.Client, agentctx.Caller{}, a.Project)
		if err != nil {
			return contract.Capacity{}, err
		}
		project = p.ID
	}
	return o.Client.Capacity(ctx, project)
}

// Context resolves the caller's session, directory and project.
func (o *Ops) Context(ctx context.Context, a CallerArgs) (ContextOut, error) {
	c, h, err := o.ResolveCaller(ctx, a)
	if err != nil {
		return ContextOut{}, err
	}
	out := ContextOut{Session: c.Session, Cwd: c.Cwd, APIURL: o.Client.BaseURL, SessionSource: c.Source}
	if c.Session == nil {
		out.CallerWarning = h.Warning
		out.ProjectError = "No caller session. Pass callerSession or specify a project on creation."
		return out, nil
	}
	d, err := o.Client.SessionContext(ctx, *c.Session)
	if err != nil {
		if client.IsStatus(err, 404) || client.IsStatus(err, 409) || client.IsStatus(err, 502) || client.IsStatus(err, 503) {
			out.ProjectError = err.Error() + ". Pass a project explicitly for backlog or choose an exact launch destination."
			return out, nil
		}
		return out, err
	}
	out.Project = d.Project
	if d.Project != nil {
		out.ProjectSource = "session"
		// An older server has no capacity: the line is left out.
		if c, err := o.Client.Capacity(ctx, d.Project.ID); err == nil {
			out.Machines = c.Discovery(o.cli())
		}
	} else {
		out.ProjectError = "No Stage project is recorded for this session. Choose a project explicitly for backlog."
	}
	if d.Task != nil {
		out.CallerTaskID = &d.Task.ID
		out.LaunchAttempt = d.Task.LaunchAttempt
		if out.LaunchAttempt > 0 {
			out.SecretRequestsAvailable, out.SecretRequestsReason = o.Client.SecretSupport(ctx, d.Task.ID, out.LaunchAttempt, c.Session)
		}
		out.BindingID = d.Task.BindingID
		out.WorkspaceID = d.Task.WorkspaceID
		if w := d.Task.Workspace; w != nil && w.Source == "pinned" && w.BindingID > 0 {
			out.BindingID = &w.BindingID
		}
		out.TreeID = d.Task.TreeID
		out.TreeTitle = d.Task.TreeTitle
	}
	return out, nil
}

// ProjectsOut is list_projects.
type ProjectsOut struct {
	Connections []contract.ConnectionSummary `json:"connections"`
	client.ProjectSummaries
}

// ListProjectsArgs is list_projects.
type ListProjectsArgs struct {
	Archived string `json:"archived,omitempty" jsonschema:"false (default: active projects) | true (archived only) | all"`
}

func (o *Ops) ListProjects(ctx context.Context, a ListProjectsArgs) (ProjectsOut, error) {
	ps, err := o.Client.ProjectSummariesArchived(ctx, a.Archived)
	if err != nil {
		return ProjectsOut{}, err
	}
	cs, err := o.Client.Connections(ctx)
	if err != nil {
		return ProjectsOut{}, err
	}
	connections := make([]contract.ConnectionSummary, 0, len(cs))
	for _, c := range cs {
		connections = append(connections, contract.SummarizeConnection(c, ""))
	}
	return ProjectsOut{ProjectSummaries: ps, Connections: connections}, nil
}

type ModelsArgs struct {
	ConnectionID int64   `json:"connectionId" jsonschema:"harness connection from list_projects"`
	WorkspaceID  *string `json:"workspaceId,omitempty" jsonschema:"exact workspace on the selected connection from list_projects"`
}
type ModelsOut struct {
	Capabilities *execution.Capabilities `json:"capabilities,omitempty"`
}

func (o *Ops) ListModels(ctx context.Context, a ModelsArgs) (ModelsOut, error) {
	if a.ConnectionID <= 0 {
		return ModelsOut{}, errors.New("connectionId is required: choose a harness connection from list_projects")
	}
	if err := runconfig.ValidateWorkspace(a.WorkspaceID); err != nil {
		return ModelsOut{}, err
	}
	c, err := runconfig.Capabilities(ctx, &o.API, a.ConnectionID, a.WorkspaceID)
	c.Actions = slices.DeleteFunc(c.Actions, func(a execution.Action) bool { return !a.Allows(execution.CallerAgent) })
	return ModelsOut{Capabilities: &c}, err
}

func strPtr(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

// parsedReview is a review argument: review nil = omitted (or inherit).
type parsedReview struct {
	review  *contract.Review
	inherit bool
}

// review parses optional | required | inherit ("" = omitted; ADR 0026).
func review(s string) (parsedReview, error) {
	switch v := strings.TrimSpace(s); v {
	case "":
		return parsedReview{}, nil
	case "inherit":
		return parsedReview{inherit: true}, nil
	default:
		r := contract.Review(v)
		if !r.Valid() {
			return parsedReview{}, fmt.Errorf("invalid review %q (want optional|required|inherit)", v)
		}
		return parsedReview{review: &r}, nil
	}
}

// ---- tasks ----

// TaskRow is a compact task for lists.
type TaskRow struct {
	ConnectionID *int64             `json:"connectionId"` // null: no harness yet
	WorkspaceID  string             `json:"workspaceId,omitempty"`
	ID           int64              `json:"id"`
	Title        string             `json:"title"`
	State        contract.TaskState `json:"state"`
	// Status is the task's one status (ADR 0031): backlog, running,
	// needs_input, paused, to_review, failed, completed or closed.
	Status            contract.TaskStatus `json:"status"`
	ProjectID         int64               `json:"projectId"`
	Project           string              `json:"project"`
	ExternalSessionID *string             `json:"externalSessionId,omitempty"`
	TreeID            *int64              `json:"treeId,omitempty"`
	Needs             []int64             `json:"needs,omitempty"`
	// Readiness: blocked | ready for a backlog tree member, ready for a
	// standalone backlog task run by agent.
	Readiness  *contract.Readiness  `json:"readiness,omitempty"`
	TreeStatus *contract.TreeStatus `json:"treeStatus,omitempty"` // its tree's status (open | completed | closed)
	TreePaused bool                 `json:"treePaused,omitempty"` // it starts only once tree_resume ran
	Archived   bool                 `json:"archived,omitempty"`
	ScheduleID *int64               `json:"scheduleId,omitempty"`
	// LastWordPreview is the session's latest assistant reply, one plain
	// line (get_task has the full finalReply).
	LastWordPreview *string   `json:"lastWordPreview,omitempty"`
	UpdatedAt       time.Time `json:"updatedAt"`
	// Claimed: an open agent claim; Stale: it has had no note or report for
	// the configured stale time (ADR 0025).
	Claimed bool `json:"claimed,omitempty"`
	Stale   bool `json:"stale,omitempty"`
	// LastNote: an agent-run task's newest note since the claim, one plain
	// line (agentRun.lastNote).
	LastNote *string `json:"lastNote,omitempty"`
	// LaunchBlock: why Stage could not start it on its own, and when it
	// tries again (retryAt null: held until started manually).
	LaunchBlock *contract.LaunchBlock `json:"launchBlock,omitempty"`
	// Pause: requested, or in effect once pausedAt is set (status paused).
	Pause *contract.TaskPause `json:"pause,omitempty"`
}

func taskRow(t client.Task) TaskRow {
	var lastNote *string
	if t.AgentRun != nil && t.AgentRun.LastNote != nil {
		lastNote = &t.AgentRun.LastNote.Preview
	}
	return TaskRow{
		LastNote:     lastNote,
		LaunchBlock:  t.LaunchBlock,
		Pause:        t.Pause,
		ConnectionID: t.ConnectionID,
		WorkspaceID:  t.WorkspaceID,
		ID:           t.ID, Title: t.Title, State: t.State, Status: t.Status, ProjectID: t.ProjectID, Project: t.ProjectTitle,
		ExternalSessionID: t.ExternalSessionID, TreeID: t.TreeID, Needs: t.Needs, Readiness: t.Readiness, TreeStatus: t.TreeStatus, TreePaused: t.TreePaused,
		Archived:   t.ArchivedAt != nil,
		ScheduleID: t.ScheduleID, LastWordPreview: t.LastWordPreview,
		UpdatedAt: t.UpdatedAt,
		Claimed:   t.AgentRun != nil && t.AgentRun.Active,
		Stale:     t.AgentRun != nil && t.AgentRun.Stale,
	}
}

// ListTasksArgs is list_tasks.
type ListTasksArgs struct {
	OriginSession *contract.SessionRef `json:"originSession,omitempty"`
	Project       string               `json:"project,omitempty" jsonschema:"project id or title; omitted = all projects"`
	States        []string             `json:"states,omitempty" jsonschema:"backlog|launching|running|needs_input|done|failed|interrupted|cancelled"`
	Query         string               `json:"query,omitempty" jsonschema:"substring of title or prompt"`
	ScheduleID    *int64               `json:"scheduleId,omitempty" jsonschema:"only tasks this schedule spawned"`
	From          string               `json:"from,omitempty" jsonschema:"createdAt >= from: ISO date or RFC 3339 datetime (no zone = UTC)"`
	To            string               `json:"to,omitempty" jsonschema:"createdAt < to: ISO date or RFC 3339 datetime (no zone = UTC)"`
	CompletedFrom string               `json:"completedFrom,omitempty" jsonschema:"completedAt (user acceptance) >= completedFrom: ISO date or RFC 3339 datetime (no zone = UTC)"`
	Finished      string               `json:"finished,omitempty" jsonschema:"false (default: work left, not archived) | true (completed or closed; the default with completedFrom) | all (archived unfinished work too)"`
	Readiness     string               `json:"readiness,omitempty" jsonschema:"ready | blocked: backlog tasks with this readiness (list_ready lists only work you may take)"`
	Limit         int                  `json:"limit,omitempty" jsonschema:"max rows (default 50)"`
}

// TasksOut is list_tasks.
type TasksOut struct {
	Tasks []TaskRow `json:"tasks"`
	Total int       `json:"total"`
}

func (o *Ops) ListTasks(ctx context.Context, a ListTasksArgs) (TasksOut, error) {
	if slices.Contains(a.States, "settled") {
		return TasksOut{}, contract.Invalid("state settled was removed in API v9; use state done (completedAt marks acceptance)")
	}
	var q client.TaskQuery
	if a.Project != "" {
		p, _, err := agentctx.ResolveProject(ctx, o.Client, agentctx.Caller{}, a.Project)
		if err != nil {
			return TasksOut{}, err
		}
		q.ProjectID = &p.ID
	}
	q.States, q.Q = a.States, a.Query
	q.OriginSession = a.OriginSession
	q.ScheduleID = a.ScheduleID
	var err error
	if q.From, err = capability.ParseTime("from", a.From); err != nil {
		return TasksOut{}, err
	}
	if q.To, err = capability.ParseTime("to", a.To); err != nil {
		return TasksOut{}, err
	}
	if q.CompletedFrom, err = capability.ParseTime("completedFrom", a.CompletedFrom); err != nil {
		return TasksOut{}, err
	}
	switch a.Finished {
	case "", "false", "true", "all":
		q.Finished = a.Finished
	default:
		return TasksOut{}, fmt.Errorf("invalid finished %q (want false|true|all)", a.Finished)
	}
	switch a.Readiness {
	case "", string(contract.ReadinessReady), string(contract.ReadinessBlocked):
		q.Readiness = a.Readiness
	default:
		return TasksOut{}, fmt.Errorf("invalid readiness %q (want ready|blocked)", a.Readiness)
	}
	ts, err := o.Client.Tasks(ctx, q)
	if err != nil {
		return TasksOut{}, err
	}
	limit := a.Limit
	if limit <= 0 {
		limit = 50
	}
	out := TasksOut{Tasks: []TaskRow{}, Total: len(ts)}
	for i, t := range ts {
		if i >= limit {
			break
		}
		out.Tasks = append(out.Tasks, taskRow(t))
	}
	return out, nil
}

// GetTaskArgs is get_task.
type GetTaskArgs struct {
	ID    int64 `json:"id" jsonschema:"task id"`
	Brief bool  `json:"brief,omitempty" jsonschema:"also return brief: the pickup text for working the task yourself (prompt, accepted handoffs, and how to claim or report it from its current state, and how to reach Stage over MCP, the CLI or HTTP)"`
}

func (o *Ops) GetTask(ctx context.Context, a GetTaskArgs) (client.TaskDetail, error) {
	if a.Brief {
		return o.Client.TaskWithBrief(ctx, a.ID)
	}
	return o.Client.Task(ctx, a.ID)
}

// WaitArgs are the tree and start options of create_task.
type WaitArgs struct {
	TreeID *int64  `json:"treeId,omitempty" jsonschema:"join this tree as a parallel root unless needs are given (default: the needs' tree, else a new tree when there are needs)"`
	Needs  []int64 `json:"needs,omitempty" jsonschema:"task ids this task runs after (same tree): it starts once all of them are completed; tasks sharing a need run in parallel"`
	RunBy  string  `json:"runBy,omitempty" jsonschema:"standalone task only (a tree member follows its tree; set it there with tree_edit): stage (default) | agent (an agent pulls it through claim_task and report_task)"`
}

// CreateTaskArgs is create_task.
type CreateTaskArgs struct {
	InitialNote string `json:"initialNote,omitempty"`
	runconfig.Args
	WaitArgs
	CallerArgs
	ReporterArgs
	Start       bool   `json:"start,omitempty" jsonschema:"start now (not with needs or claim); default: save to backlog"`
	Claim       bool   `json:"claim,omitempty" jsonschema:"create it and claim it for yourself in one call: Stage marks it running, launches nothing and returns the brief (the claim_task result). Not with start. To run work after your own: create and claim your task, then create the dependent with needs"`
	Exclusive   *bool  `json:"exclusive,omitempty" jsonschema:"with claim: hold the task for your session (default true); false shares the claim"`
	AutoMachine bool   `json:"autoMachine,omitempty" jsonschema:"true: Stage picks the machine when the task starts, one that has the project and is not busy; connectionId and workspaceId then give its harness, model and project. Set true only when the user asks for it (default: it runs on connectionId)"`
	Review      string `json:"review,omitempty" jsonschema:"inherit (default: the tree's, optional outside a tree; omit unless the user asks) | optional (an agent's done report completes it) | required (a done report leaves it done for a person to review and complete)"`
}

func (o *Ops) CreateTask(ctx context.Context, a CreateTaskArgs) (client.Task, error) {
	c, err := o.caller(ctx, a.CallerArgs)
	if err != nil {
		return client.Task{}, err
	}
	if a.Claim {
		return client.Task{}, errors.New("claim: use CreateClaimedTask")
	}
	if a.Exclusive != nil {
		return client.Task{}, contract.Invalid("exclusive applies to a claim: send it with claim: true")
	}
	if a.Reporter != nil {
		return client.Task{}, contract.Invalid("reporter applies to a claim: send it with claim: true")
	}
	in, err := o.createTask(ctx, a, c)
	if err != nil {
		return client.Task{}, err
	}
	return o.Client.CreateTask(ctx, in)
}

// CreateClaimedTask is create_task with claim: the task is created and
// claimed for the caller in one call (ADR 0022).
func (o *Ops) CreateClaimedTask(ctx context.Context, a CreateTaskArgs) (client.TaskClaim, error) {
	if a.Start {
		return client.TaskClaim{}, contract.Invalid("a claimed task cannot also start: the caller runs it")
	}
	c, reporter, err := o.reportingCaller(ctx, a.CallerArgs, a.Reporter)
	if err != nil {
		return client.TaskClaim{}, err
	}
	in, err := o.createTask(ctx, a, c)
	if err != nil {
		return client.TaskClaim{}, err
	}
	in.Exclusive = new(exclusive(a.Exclusive))
	in.Reporter = reporter
	return o.Client.CreateClaimedTask(ctx, in, c.Session)
}

// CreateTaskTool is the create_task tool: a claim returns the claim result
// ({task, brief, created}), otherwise the task.
func (o *Ops) CreateTaskTool(ctx context.Context, a CreateTaskArgs) (any, error) {
	if a.Claim {
		return o.CreateClaimedTask(ctx, a)
	}
	return o.CreateTask(ctx, a)
}

func (o *Ops) createTask(ctx context.Context, a CreateTaskArgs, c agentctx.Caller) (client.CreateTask, error) {
	by, err := capability.ParseRunBy(a.RunBy)
	if err != nil {
		return client.CreateTask{}, err
	}
	rv, err := review(a.Review)
	if err != nil {
		return client.CreateTask{}, err
	}
	rc, err := runconfig.Resolve(ctx, &o.API, a.Args, c, a.Start)
	if err != nil {
		return client.CreateTask{}, err
	}
	return client.CreateTask{
		ConnectionID: rc.ConnectionID, WorkspaceID: rc.WorkspaceID, ExecutionConfig: rc.Config, ProjectID: rc.ProjectID, Title: a.Title, Prompt: a.Prompt,
		InitialNote: strPtr(a.InitialNote), AttachmentIDs: rc.AttachmentIDs,
		TreeID: a.TreeID, Needs: a.Needs, RunBy: by, Review: rv.review, OriginSession: c.Session,
		Start: a.Start, AutoMachine: a.AutoMachine,
	}, nil
}

// UpdateTaskArgs is update_task.
type UpdateTaskArgs struct {
	runconfig.Edit
	AutoMachine *bool   `json:"autoMachine,omitempty" jsonschema:"true: Stage picks the machine when it starts, one that has the project and is not busy (only when the user asks for it); false pins it to its connection. Setting connectionId without this pins it there. Backlog only"`
	RunBy       *string `json:"runBy,omitempty" jsonschema:"stage | agent; standalone backlog task only (a tree member follows its tree: tree_edit)"`
	Review      *string `json:"review,omitempty" jsonschema:"optional (an agent's done report completes it) | required (it stays done for a person to review) | inherit (the tree's); any state, tree member included"`
}

func (o *Ops) UpdateTask(ctx context.Context, a UpdateTaskArgs) (client.Task, error) {
	p, err := runconfig.Patch(ctx, &o.API, a.Edit, func() ([]contract.Attachment, error) {
		t, err := o.Client.Task(ctx, a.ID)
		return t.Attachments, err
	})
	if err != nil {
		return client.Task{}, err
	}
	if a.AutoMachine != nil {
		p["autoMachine"] = *a.AutoMachine
	}
	if a.RunBy != nil {
		by, err := capability.ParseRunBy(*a.RunBy)
		if err != nil {
			return client.Task{}, err
		}
		if by == nil {
			return client.Task{}, errors.New("runBy must be stage or agent")
		}
		p["runBy"] = *by
	}
	if a.Review != nil {
		rv, err := review(*a.Review)
		if err != nil {
			return client.Task{}, err
		}
		if rv.inherit || rv.review == nil {
			p["review"] = nil
		} else {
			p["review"] = *rv.review
		}
	}
	return o.Client.UpdateTask(ctx, a.ID, p)
}

// TaskIDArgs names one task.
type TaskIDArgs struct {
	TaskID int64 `json:"taskId" jsonschema:"task id"`
}

// SetNeedsArgs is set_needs.
type SetNeedsArgs struct {
	TaskID int64   `json:"taskId" jsonschema:"task id (backlog)"`
	Needs  []int64 `json:"needs" jsonschema:"task ids it needs (replaces its needs; [] clears them); a task outside a tree joins the needs' tree"`
}

func (o *Ops) SetNeeds(ctx context.Context, a SetNeedsArgs) (client.Task, error) {
	return o.Client.SetNeeds(ctx, a.TaskID, a.Needs)
}

// DeletedOut confirms a delete.
type DeletedOut = capability.Deleted

func (o *Ops) DeleteTask(ctx context.Context, a IDArgs) (DeletedOut, error) {
	err := o.Client.DeleteTask(ctx, a.ID)
	return DeletedOut{Deleted: err == nil, ID: a.ID}, err
}

// ArchiveTaskArgs is archive_task.
type ArchiveTaskArgs struct {
	ID       int64 `json:"id" jsonschema:"task id (standalone; archive a tree member's tree instead)"`
	Archived *bool `json:"archived,omitempty" jsonschema:"true (default) archives; false unarchives"`
}

func (o *Ops) ArchiveTask(ctx context.Context, a ArchiveTaskArgs) (client.Task, error) {
	return o.Client.ArchiveTask(ctx, a.ID, a.Archived == nil || *a.Archived)
}

// CloseTaskArgs is close_task (ADR 0031).
type CloseTaskArgs struct {
	ID        int64  `json:"id" jsonschema:"task id"`
	Reason    string `json:"reason" jsonschema:"required: why the work will not be done (up to 16 KiB)"`
	RequestID string `json:"requestId,omitempty" jsonschema:"idempotency key"`
}

func (o *Ops) CloseTask(ctx context.Context, a CloseTaskArgs) (client.TaskClose, error) {
	return o.Client.CloseTask(ctx, a.ID, contract.CloseRequest{RequestID: a.RequestID, Reason: a.Reason})
}

func (o *Ops) StartTask(ctx context.Context, a IDArgs) (client.Task, error) {
	return o.Client.StartTask(ctx, a.ID)
}

func (o *Ops) StopTask(ctx context.Context, a IDArgs) (client.Task, error) {
	return o.Client.StopTask(ctx, a.ID)
}

// PauseTaskArgs is pause_task.
type PauseTaskArgs struct {
	ID   int64              `json:"id" jsonschema:"task id"`
	When contract.PauseWhen `json:"when,omitempty" jsonschema:"turn (default): once the agent's current turn ends | now: interrupt it"`
}

func (o *Ops) PauseTask(ctx context.Context, a PauseTaskArgs) (client.Task, error) {
	if a.When == "" {
		a.When = contract.PauseTurn
	}
	return o.Client.PauseTask(ctx, a.ID, a.When)
}

func (o *Ops) ResumeTask(ctx context.Context, a IDArgs) (client.Task, error) {
	return o.Client.ResumeTask(ctx, a.ID)
}

func (o *Ops) DuplicateTask(ctx context.Context, a IDArgs) (client.Task, error) {
	return o.Client.DuplicateTask(ctx, a.ID)
}

// WaitTaskArgs is wait_task.
type WaitTaskArgs struct {
	ID             int64    `json:"id"`
	Until          []string `json:"until,omitempty" jsonschema:"states to wait for (default: needs_input done failed interrupted cancelled; with question or messageAfter: done failed interrupted cancelled)"`
	TimeoutSeconds int      `json:"timeoutSeconds,omitempty" jsonschema:"give up after this many seconds (default 600, max 3600)"`
	Question       int64    `json:"question,omitempty" jsonschema:"agent-run task: also return once this question (report_task needs_input's question.id) is answered or withdrawn"`
	MessageAfter   *int64   `json:"messageAfter,omitempty" jsonschema:"agent-run task: also return once the user leaves a message (a note) newer than this journal entry id (0: any message under the claim)"`
}

// WaitOut is wait_task.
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

func (o *Ops) WaitTask(ctx context.Context, a WaitTaskArgs) (WaitOut, error) {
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
	every := o.PollEvery
	if every <= 0 {
		every = 3 * time.Second
	}
	deadline := time.Now().Add(timeout)
	for {
		d, err := o.Client.Task(ctx, a.ID)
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

// ---- sessions ----

// RefArgs accepts one pasted reference or a connection-scoped session.
type RefArgs struct {
	Session *contract.SessionRef `json:"session,omitempty" jsonschema:"explicit scoped session instead of ref"`
	Ref     string               `json:"ref,omitempty" jsonschema:"what the user pasted: a stage task, tree, schedule, note, project, journal entry or session link (any host; markdown link ok), a harness session link, #<task id> or a session id with connectionId in session"`
}

// RefOut is read_ref: the task, tree, schedule, note, project, journal entry and/or
// session a reference names. A task reference includes its session (once
// launched); a session reference includes the task that owns it (if any); a
// tree, schedule, note, project or journal reference carries only what it names.
type RefOut struct {
	SessionRef   *contract.SessionRef   `json:"sessionRef,omitempty"`
	Links        execution.Links        `json:"links"`
	SessionTitle string                 `json:"sessionTitle,omitempty"`
	Kind         string                 `json:"kind"` // task | tree | schedule | note | project | journal | session
	Task         *client.TaskDetail     `json:"task"`
	Attempt      *int                   `json:"attempt,omitempty"`
	Tree         *client.TreeDetail     `json:"tree,omitempty"`
	Schedule     *client.ScheduleDetail `json:"schedule,omitempty"`
	Note         *contract.Note         `json:"note,omitempty"`
	Project      *contract.Project      `json:"project,omitempty"`
	Entry        *contract.JournalEntry `json:"entry,omitempty"`
	Session      *client.SessionContext `json:"session"`
	// Next: how to read the full conversation.
	Next string `json:"next,omitempty"`
}

// ReadRef resolves a pasted reference and reads what it names.
func (o *Ops) ReadRef(ctx context.Context, a RefArgs) (RefOut, error) {
	if a.Session != nil {
		if a.Ref != "" || a.Session.ConnectionID <= 0 || strings.TrimSpace(a.Session.ExternalSessionID) == "" {
			return RefOut{}, errors.New("pass a reference or a session with connectionId and externalSessionId")
		}
		a.Ref = fmt.Sprintf("/connections/%d/sessions/%s", a.Session.ConnectionID, url.PathEscape(a.Session.ExternalSessionID))
	}
	r, err := o.Client.ResolveRef(ctx, a.Ref)
	if err != nil {
		return RefOut{}, err
	}
	out := RefOut{Kind: r.Kind, SessionRef: r.Session, SessionTitle: r.SessionTitle, Links: r.Links, Attempt: r.Attempt}
	switch {
	case r.EntryID != nil:
		e, err := o.Client.GetJournalEntry(ctx, *r.EntryID)
		if err != nil {
			return out, err
		}
		out.Entry = &e
		return out, nil
	case r.ScheduleID != nil:
		sc, err := o.Client.Schedule(ctx, *r.ScheduleID)
		if err != nil {
			return out, err
		}
		out.Schedule = &sc
		return out, nil
	case r.NoteID != nil:
		n, err := o.Client.Note(ctx, *r.NoteID)
		if err != nil {
			return out, err
		}
		out.Note = &n
		return out, nil
	case r.ProjectID != nil:
		p, err := o.Client.Project(ctx, *r.ProjectID)
		if err != nil {
			return out, err
		}
		out.Project = &p
		return out, nil
	}
	if r.TreeID != nil {
		t, err := o.Client.Tree(ctx, *r.TreeID)
		if err != nil {
			return out, err
		}
		out.Tree = &t
		out.Next = fmt.Sprintf("Edit tree %d with create_task or tree_add (treeId %d), tree_edit or tree_start (id %d), set_needs or tree_remove.", t.ID, t.ID, t.ID)
		return out, nil
	}
	if r.TaskID != nil {
		t, err := o.Client.Task(ctx, *r.TaskID)
		if err != nil {
			return out, err
		}
		out.Task = &t
		if r.Attempt == nil {
			out.Links = t.Links
		}
	}
	if r.Session == nil {
		out.Next = "Not launched yet: no session or conversation."
		return out, nil
	}
	if out.Task == nil {
		d, err := o.Client.SessionContext(ctx, *r.Session)
		if err != nil {
			return out, err
		}
		out.Session = &d
	}
	out.Next = "Open the session in its native harness."
	return out, nil
}
