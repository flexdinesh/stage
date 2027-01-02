package task

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/capability/runconfig"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// Planning: saved tasks, before and around a run.

var backlogOperations = []capability.Operation{
	{
		Verb: "list", Effect: capability.Read,
		Route: "GET /api/tasks", Formerly: []string{"list_tasks"}, Handler: capability.Handle(List),
		Description: "List tasks (compact rows, newest created first); open tasks by default (work left, not archived); finished=true lists completed and closed tasks, all lists everything.",
	},
	{
		Verb: "show", Effect: capability.Read, Runner: true,
		Route: "GET /api/tasks/{id}", Formerly: []string{"get_task"}, Handler: capability.Handle(Show),
		Description: "Read a task with its events, session attempts (newest first), final reply, tree (members, edges, levels), currentHandoffs (what its launch appended, one per need) and, for an agent-run task, agentInbox (your questions with the user's answers, and the user's messages). brief: true adds brief, the pickup text for working it yourself from its current state, self-contained for an agent without the Stage skill (how to reach Stage over MCP, the CLI or HTTP).",
	},
	{
		Verb: "create", Effect: capability.Write,
		Route: "POST /api/tasks", Formerly: []string{"create_task"}, Handler: capability.Handle(createTool),
		Description: "Create a task: saved to backlog by default, with no harness when connectionId is omitted (any agent can claim it); start=true launches it now using an explicit connectionId and workspaceId; needs put it in a tree and wait for user completion of those tasks in Stage (in a tree run by Stage it then launches, at once if they are already completed; in a tree run by agent it reads ready). A tree member follows its tree's runBy; runBy (stage | agent) applies to a standalone task. review (optional | required) inherits the tree's (optional outside a tree): omit it unless the user wants to review results. At launch (and in a claim brief) each need's saved accepted result and available references are appended (handoff, always on); treeId joins a tree. Recurring work is schedule_create. claim=true creates it and claims it for you in one call (returns {task, brief, created} like claim_task). The result's stageLink opens it: give it to the user.",
	},
	{
		Verb: "edit", Effect: capability.Write,
		Route: "PATCH /api/tasks/{id}", Formerly: []string{"update_task"}, Handler: capability.Handle(Edit, runconfig.Schemas),
		Description: "Edit a task (incl. runBy for a standalone task, review, executionConfig with its launch options; connectionId null removes the harness). Outside backlog only the title and review change; a new title renames the Stage-launched harness session where supported. Needs change with task_needs.",
	},
	{
		Verb: "needs", Effect: capability.Write,
		Route: "PUT /api/tasks/{id}/needs", Formerly: []string{"set_needs"}, Handler: capability.Handle(Needs),
		Description: "Replace a backlog task's needs ([] clears them); a task outside a tree joins the needs' tree.",
	},
	{
		Verb: "duplicate", Effect: capability.Write,
		Route: "POST /api/tasks/{id}/duplicate", Formerly: []string{"duplicate_task"}, Handler: capability.Handle(Duplicate),
		Description: "Copy a task into a new backlog task.",
	},
	{
		Verb: "archive", Effect: capability.Write,
		Route: "POST /api/tasks/{id}/archive", Formerly: []string{"archive_task"}, Handler: capability.Handle(Archive),
		Description: "Archive a standalone task (archived=false unarchives); not while launching, running or needing input. It leaves the default lists; activity on it unarchives it. A tree member is archived with its tree (tree_edit archived).",
	},
	{
		Verb: "delete", Effect: capability.Destructive,
		Route: "DELETE /api/tasks/{id}", Formerly: []string{"delete_task"}, Handler: capability.Handle(Delete),
		Description: "Delete a task only when deletable (no recorded work); otherwise archive it. In a tree, its dependents take over its needs.",
	},
	{
		Verb: "attachment delete", Effect: capability.Destructive,
		Route: "DELETE /api/attachments/{id}", Formerly: []string{"delete_attachment"}, Handler: capability.Handle(DeleteAttachment),
		Description: "Delete an image attachment: a staged upload or an image on a backlog task.",
	},
}

// ListArgs is task_list.
type ListArgs struct {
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

// ListOut is task_list.
type ListOut struct {
	Tasks []Row `json:"tasks"`
	Total int   `json:"total"`
}

func List(ctx context.Context, api *capability.API, a ListArgs) (ListOut, error) {
	if slices.Contains(a.States, "settled") {
		return ListOut{}, contract.Invalid("state settled was removed in API v9; use state done (completedAt marks acceptance)")
	}
	var q client.TaskQuery
	if a.Project != "" {
		p, _, err := agentctx.ResolveProject(ctx, api.Client, agentctx.Caller{}, a.Project)
		if err != nil {
			return ListOut{}, err
		}
		q.ProjectID = &p.ID
	}
	q.States, q.Q = a.States, a.Query
	q.OriginSession = a.OriginSession
	q.ScheduleID = a.ScheduleID
	var err error
	if q.From, err = capability.ParseTime("from", a.From); err != nil {
		return ListOut{}, err
	}
	if q.To, err = capability.ParseTime("to", a.To); err != nil {
		return ListOut{}, err
	}
	if q.CompletedFrom, err = capability.ParseTime("completedFrom", a.CompletedFrom); err != nil {
		return ListOut{}, err
	}
	switch a.Finished {
	case "", "false", "true", "all":
		q.Finished = a.Finished
	default:
		return ListOut{}, fmt.Errorf("invalid finished %q (want false|true|all)", a.Finished)
	}
	switch a.Readiness {
	case "", string(contract.ReadinessReady), string(contract.ReadinessBlocked):
		q.Readiness = a.Readiness
	default:
		return ListOut{}, fmt.Errorf("invalid readiness %q (want ready|blocked)", a.Readiness)
	}
	ts, err := api.Client.Tasks(ctx, q)
	if err != nil {
		return ListOut{}, err
	}
	limit := a.Limit
	if limit <= 0 {
		limit = 50
	}
	out := ListOut{Tasks: []Row{}, Total: len(ts)}
	for i, t := range ts {
		if i >= limit {
			break
		}
		out.Tasks = append(out.Tasks, row(t))
	}
	return out, nil
}

// ShowArgs is task_show.
type ShowArgs struct {
	ID    int64 `json:"id" jsonschema:"task id"`
	Brief bool  `json:"brief,omitempty" jsonschema:"also return brief: the pickup text for working the task yourself (prompt, accepted handoffs, and how to claim or report it from its current state, and how to reach Stage over MCP, the CLI or HTTP)"`
}

func Show(ctx context.Context, api *capability.API, a ShowArgs) (client.TaskDetail, error) {
	if a.Brief {
		return api.Client.TaskWithBrief(ctx, a.ID)
	}
	return api.Client.Task(ctx, a.ID)
}

// PlaceArgs are the tree and start options of task_create.
type PlaceArgs struct {
	TreeID *int64  `json:"treeId,omitempty" jsonschema:"join this tree as a parallel root unless needs are given (default: the needs' tree, else a new tree when there are needs)"`
	Needs  []int64 `json:"needs,omitempty" jsonschema:"task ids this task runs after (same tree): it starts once all of them are completed; tasks sharing a need run in parallel"`
	RunBy  string  `json:"runBy,omitempty" jsonschema:"standalone task only (a tree member follows its tree; set it there with tree_edit): stage (default) | agent (an agent pulls it through claim_task and report_task)"`
}

// CreateArgs is task_create.
type CreateArgs struct {
	InitialNote string `json:"initialNote,omitempty"`
	runconfig.Args
	PlaceArgs
	capability.CallerArgs
	capability.ReporterArgs
	Start       bool   `json:"start,omitempty" jsonschema:"start now (not with needs or claim); default: save to backlog"`
	Claim       bool   `json:"claim,omitempty" jsonschema:"create it and claim it for yourself in one call: Stage marks it running, launches nothing and returns the brief (the claim_task result). Not with start. To run work after your own: create and claim your task, then create the dependent with needs"`
	Exclusive   *bool  `json:"exclusive,omitempty" jsonschema:"with claim: hold the task for your session (default true); false shares the claim"`
	AutoMachine bool   `json:"autoMachine,omitempty" jsonschema:"true: Stage picks the machine when the task starts, one that has the project and is not busy; connectionId and workspaceId then give its harness, model and project. Set true only when the user asks for it (default: it runs on connectionId)"`
	Review      string `json:"review,omitempty" jsonschema:"inherit (default: the tree's, optional outside a tree; omit unless the user asks) | optional (an agent's done report completes it) | required (a done report leaves it done for a person to review and complete)"`
}

func Create(ctx context.Context, api *capability.API, a CreateArgs) (client.Task, error) {
	c, _, err := api.ResolveCaller(ctx, a.CallerArgs)
	if err != nil {
		return client.Task{}, err
	}
	if a.Claim {
		return client.Task{}, errors.New("claim: use CreateClaimed")
	}
	if a.Exclusive != nil {
		return client.Task{}, contract.Invalid("exclusive applies to a claim: send it with claim: true")
	}
	if a.Reporter != nil {
		return client.Task{}, contract.Invalid("reporter applies to a claim: send it with claim: true")
	}
	in, err := newTask(ctx, api, a, c)
	if err != nil {
		return client.Task{}, err
	}
	return api.Client.CreateTask(ctx, in)
}

// CreateClaimed is task_create with claim: the task is created and
// claimed for the caller in one call (ADR 0022).
func CreateClaimed(ctx context.Context, api *capability.API, a CreateArgs) (client.TaskClaim, error) {
	if a.Start {
		return client.TaskClaim{}, contract.Invalid("a claimed task cannot also start: the caller runs it")
	}
	c, reporter, err := api.ReportingCaller(ctx, a.CallerArgs, a.Reporter)
	if err != nil {
		return client.TaskClaim{}, err
	}
	in, err := newTask(ctx, api, a, c)
	if err != nil {
		return client.TaskClaim{}, err
	}
	in.Exclusive = new(exclusive(a.Exclusive))
	in.Reporter = reporter
	return api.Client.CreateClaimedTask(ctx, in, c.Session)
}

// createTool is the task_create tool: a claim returns the claim result
// ({task, brief, created}), otherwise the task.
func createTool(ctx context.Context, api *capability.API, a CreateArgs) (any, error) {
	if a.Claim {
		return CreateClaimed(ctx, api, a)
	}
	return Create(ctx, api, a)
}

func newTask(ctx context.Context, api *capability.API, a CreateArgs, c agentctx.Caller) (client.CreateTask, error) {
	by, err := capability.ParseRunBy(a.RunBy)
	if err != nil {
		return client.CreateTask{}, err
	}
	rv, err := review(a.Review)
	if err != nil {
		return client.CreateTask{}, err
	}
	rc, err := runconfig.Resolve(ctx, api, a.Args, c, a.Start)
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

func strPtr(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

// EditArgs is task_edit.
type EditArgs struct {
	runconfig.Edit
	AutoMachine *bool   `json:"autoMachine,omitempty" jsonschema:"true: Stage picks the machine when it starts, one that has the project and is not busy (only when the user asks for it); false pins it to its connection. Setting connectionId without this pins it there. Backlog only"`
	RunBy       *string `json:"runBy,omitempty" jsonschema:"stage | agent; standalone backlog task only (a tree member follows its tree: tree_edit)"`
	Review      *string `json:"review,omitempty" jsonschema:"optional (an agent's done report completes it) | required (it stays done for a person to review) | inherit (the tree's); any state, tree member included"`
}

func Edit(ctx context.Context, api *capability.API, a EditArgs) (client.Task, error) {
	p, err := runconfig.Patch(ctx, api, a.Edit, func() ([]contract.Attachment, error) {
		t, err := api.Client.Task(ctx, a.ID)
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
	return api.Client.UpdateTask(ctx, a.ID, p)
}

// NeedsArgs is task_needs.
type NeedsArgs struct {
	TaskID int64   `json:"taskId" jsonschema:"task id (backlog)"`
	Needs  []int64 `json:"needs" jsonschema:"task ids it needs (replaces its needs; [] clears them); a task outside a tree joins the needs' tree"`
}

func Needs(ctx context.Context, api *capability.API, a NeedsArgs) (client.Task, error) {
	return api.Client.SetNeeds(ctx, a.TaskID, a.Needs)
}

func Duplicate(ctx context.Context, api *capability.API, a IDArgs) (client.Task, error) {
	return api.Client.DuplicateTask(ctx, a.ID)
}

// ArchiveArgs is task_archive.
type ArchiveArgs struct {
	ID       int64 `json:"id" jsonschema:"task id (standalone; archive a tree member's tree instead)"`
	Archived *bool `json:"archived,omitempty" jsonschema:"true (default) archives; false unarchives"`
}

func Archive(ctx context.Context, api *capability.API, a ArchiveArgs) (client.Task, error) {
	return api.Client.ArchiveTask(ctx, a.ID, a.Archived == nil || *a.Archived)
}

func Delete(ctx context.Context, api *capability.API, a IDArgs) (capability.Deleted, error) {
	err := api.Client.DeleteTask(ctx, a.ID)
	return capability.Deleted{Deleted: err == nil, ID: a.ID}, err
}

// AttachmentArgs names one image attachment.
type AttachmentArgs struct {
	ID int64 `json:"id" jsonschema:"attachment id (task_show or schedule_show attachments, or a staged upload)"`
}

func DeleteAttachment(ctx context.Context, api *capability.API, a AttachmentArgs) (capability.Deleted, error) {
	err := api.Client.DeleteAttachment(ctx, a.ID)
	return capability.Deleted{Deleted: err == nil, ID: a.ID}, err
}

// exclusive: claims hold their task unless the caller shares (ADR 0025).
func exclusive(v *bool) bool { return v == nil || *v }
