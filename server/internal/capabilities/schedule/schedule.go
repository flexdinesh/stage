// Package schedule is the schedule capability (docs/reference/schedule.md):
// recurring work.
package schedule

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/capability/runconfig"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// Capability declares schedule.
var Capability = capability.Capability{
	Name:    "schedule",
	Aliases: []string{"schedules"},
	Summary: "recurring work: a task created on every cron fire",
	Help:    help,
	Run:     run,
	Operations: []capability.Operation{
		{
			Verb: "list", Effect: capability.Read,
			Route: "GET /api/schedules", Formerly: []string{"list_schedules"}, Handler: capability.Handle(List),
			Description: "List recurring schedules (next fire first).",
		},
		{
			Verb: "show", Effect: capability.Read,
			Route: "GET /api/schedules/{id}", Formerly: []string{"get_schedule"}, Handler: capability.Handle(Show),
			Description: "Read a schedule with its recent runs.",
		},
		{
			Verb: "create", Effect: capability.Write,
			Route: "POST /api/schedules", Formerly: []string{"create_schedule"}, Handler: capability.Handle(Create),
			Description: "Create a recurring schedule. runBy stage (default): each cron fire spawns and starts a task on connectionId and workspaceId from list_projects; without both it is saved only paused (a draft). runBy agent: each fire spawns a ready task run by agent for an agent to claim (claim_task) and report, launches nothing and needs no connection; the next fire skips while that task waits, is claimed or needs input.",
		},
		{
			Verb: "edit", Effect: capability.Write,
			Route: "PATCH /api/schedules/{id}", Formerly: []string{"update_schedule"}, Handler: capability.Handle(Edit, runconfig.Schemas),
			Description: "Edit a schedule, switch its runBy (stage | agent), or pause/resume it (paused).",
		},
		{
			Verb: "delete", Effect: capability.Destructive,
			Route: "DELETE /api/schedules/{id}", Formerly: []string{"delete_schedule"}, Handler: capability.Handle(Delete),
			Description: "Delete a schedule (spawned tasks stay).",
		},
		{
			Verb: "run", Effect: capability.Write,
			Route: "POST /api/schedules/{id}/run", Formerly: []string{"run_schedule"}, Handler: capability.Handle(Run),
			Description: "Run a schedule now: spawn its task and start it (run by Stage), or spawn it ready for an agent to claim (run by agent).",
		},
		{
			Verb: "preview", Effect: capability.Read,
			Route: "POST /api/schedules/preview", Formerly: []string{"preview_schedule"}, Handler: capability.Handle(Preview),
			Description: "Next three fire times of a cron in a zone.",
		},
	},
}

// ListArgs is schedule_list.
type ListArgs struct {
	Project   string `json:"project,omitempty" jsonschema:"project id or title; omitted = all projects"`
	DueWithin string `json:"dueWithin,omitempty" jsonschema:"Go duration, e.g. 24h: only unpaused schedules whose next run is within it"`
}

// ListOut is schedule_list.
type ListOut struct {
	Schedules []contract.Schedule `json:"schedules"`
}

func List(ctx context.Context, api *capability.API, a ListArgs) (ListOut, error) {
	var pid *int64
	if a.Project != "" {
		p, _, err := agentctx.ResolveProject(ctx, api.Client, agentctx.Caller{}, a.Project)
		if err != nil {
			return ListOut{}, err
		}
		pid = &p.ID
	}
	ss, err := api.Client.Schedules(ctx, pid, a.DueWithin)
	return ListOut{Schedules: ss}, err
}

// IDArgs names one schedule.
type IDArgs struct {
	ID int64 `json:"id" jsonschema:"schedule id"`
}

func Show(ctx context.Context, api *capability.API, a IDArgs) (client.ScheduleDetail, error) {
	return api.Client.Schedule(ctx, a.ID)
}

// CreateArgs is schedule_create.
type CreateArgs struct {
	Notes string `json:"notes,omitempty"`
	runconfig.Args
	capability.CallerArgs
	Cron   string `json:"cron" jsonschema:"5-field cron (minute hour day-of-month month day-of-week) or @hourly|@daily|@weekly|@monthly"`
	Tz     string `json:"tz" jsonschema:"IANA zone the cron is evaluated in, e.g. America/New_York"`
	Paused bool   `json:"paused,omitempty"`
	RunBy  string `json:"runBy,omitempty" jsonschema:"stage (default: each fire spawns and launches a task on connectionId and workspaceId) | agent (each fire spawns a task run by agent for an agent to claim and report; no connection needed)"`
}

func Create(ctx context.Context, api *capability.API, a CreateArgs) (contract.Schedule, error) {
	c, _, err := api.ResolveCaller(ctx, a.CallerArgs)
	if err != nil {
		return contract.Schedule{}, err
	}
	by, err := capability.ParseRunBy(a.RunBy)
	if err != nil {
		return contract.Schedule{}, err
	}
	// A schedule names a connection and workspace, or neither: run by agent,
	// or paused while run by Stage.
	agent := by != nil && *by == contract.RunByAgent
	rc, err := runconfig.Resolve(ctx, api, a.Args, c, !a.Paused && !agent || a.ConnectionID != 0)
	if err != nil {
		return contract.Schedule{}, err
	}
	in := client.CreateSchedule{
		ConnectionID: rc.ConnectionID, WorkspaceID: rc.WorkspaceID, ExecutionConfig: rc.Config, ProjectID: rc.ProjectID, Title: a.Title, Prompt: a.Prompt,
		AttachmentIDs: rc.AttachmentIDs, OriginSession: c.Session,
		Cron: a.Cron, Tz: a.Tz, Paused: a.Paused, RunBy: by,
	}
	if notes := strings.TrimSpace(a.Notes); notes != "" {
		in.Notes = &notes
	}
	return api.Client.CreateSchedule(ctx, in)
}

// EditArgs is schedule_edit.
type EditArgs struct {
	Notes *string `json:"notes,omitempty"`
	runconfig.Edit
	Cron   *string `json:"cron,omitempty"`
	Tz     *string `json:"tz,omitempty"`
	Paused *bool   `json:"paused,omitempty" jsonschema:"true pauses, false resumes"`
	RunBy  *string `json:"runBy,omitempty" jsonschema:"stage | agent; spawned tasks keep theirs. Switching to stage needs a connection and workspace, or paused: true"`
}

func Edit(ctx context.Context, api *capability.API, a EditArgs) (contract.Schedule, error) {
	p, err := runconfig.Patch(ctx, api, a.Edit, func() ([]contract.Attachment, error) {
		sc, err := api.Client.Schedule(ctx, a.ID)
		return sc.Attachments, err
	})
	if err != nil {
		return contract.Schedule{}, err
	}
	if a.Notes != nil {
		p["notes"] = *a.Notes
	}
	if a.Cron != nil {
		p["cron"] = *a.Cron
	}
	if a.Tz != nil {
		p["tz"] = *a.Tz
	}
	if a.Paused != nil {
		p["paused"] = *a.Paused
	}
	if a.RunBy != nil {
		by, err := capability.ParseRunBy(*a.RunBy)
		if err != nil {
			return contract.Schedule{}, err
		}
		if by == nil {
			return contract.Schedule{}, errors.New("runBy must be stage or agent")
		}
		p["runBy"] = *by
	}
	return api.Client.UpdateSchedule(ctx, a.ID, p)
}

func Delete(ctx context.Context, api *capability.API, a IDArgs) (capability.Deleted, error) {
	err := api.Client.DeleteSchedule(ctx, a.ID)
	return capability.Deleted{Deleted: err == nil, ID: a.ID}, err
}

func Run(ctx context.Context, api *capability.API, a IDArgs) (client.Task, error) {
	return api.Client.RunSchedule(ctx, a.ID)
}

// PreviewArgs is schedule_preview.
type PreviewArgs struct {
	Cron string `json:"cron"`
	Tz   string `json:"tz"`
}

// PreviewOut is schedule_preview.
type PreviewOut struct {
	Next []time.Time `json:"next"`
}

func Preview(ctx context.Context, api *capability.API, a PreviewArgs) (PreviewOut, error) {
	next, err := api.Client.PreviewSchedule(ctx, a.Cron, a.Tz)
	return PreviewOut{Next: next}, err
}
