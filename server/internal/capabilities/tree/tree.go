// Package tree is the tree capability (docs/reference/tree.md): tasks that
// wait for each other.
package tree

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// Capability declares tree.
var Capability = capability.Capability{
	Name:    "tree",
	Aliases: []string{"trees"},
	Summary: "tasks that wait for each other, run by Stage or by an agent",
	Help:    help,
	Run:     run,
	Operations: []capability.Operation{
		{
			Verb: "list", Effect: capability.Read,
			Route: "GET /api/trees", Formerly: []string{"list_trees"}, Handler: capability.Handle(List),
			Description: "List trees (compact rows: member counts by status, levels, projects, status); default active trees (status completed|closed|archived|finished|all for others).",
		},
		{
			Verb: "show", Effect: capability.Read, Runner: true,
			Route: "GET /api/trees/{id}", Formerly: []string{"get_tree"}, Handler: capability.Handle(Show),
			Description: "Read a tree: members (with needs, dependents, readiness, agentRun), edges and levels (task ids per level, roots first; members on one level may run in parallel). brief=true adds a text plan for running it yourself.",
		},
		{
			Verb: "create", Effect: capability.Write,
			Route: "POST /api/trees", Formerly: []string{"create_tree"}, Handler: capability.Handle(Create),
			Description: "Create a tree from existing tasks with the needs between them (a task in another tree moves).",
		},
		{
			Verb: "edit", Effect: capability.Write,
			Route: "PATCH /api/trees/{id}", Formerly: []string{"update_tree"}, Handler: capability.Handle(Edit),
			Description: "Rename a tree, set who runs it (runBy stage: Stage launches members once their needs are completed; agent: Stage launches none on its own, members whose needs are completed read ready; members follow it), its review (optional | required: whether members' completed reports complete them or wait for a person; a member may set its own), or archived (true hides it from default lists; false unarchives). Finish a tree with tree_complete or tree_close.",
		},
		{
			Verb: "complete", Effect: capability.Write,
			Route: "POST /api/trees/{id}/complete", Formerly: []string{"complete_tree"}, Handler: capability.Handle(Complete),
			Description: "Complete a tree: its members not completed or closed are closed with it (reason optional). Not while a member is launching, running or needs input. A completed tree and its members accept no changes until reopened.",
		},
		{
			Verb: "close", Effect: capability.Write,
			Route: "POST /api/trees/{id}/close", Formerly: []string{"close_tree"}, Handler: capability.Handle(Close),
			Description: "Close a tree: the remaining work will not be done (reason required); its members not completed or closed are closed with it. Not while a member is launching, running or needs input. A closed tree and its members accept no changes until reopened.",
		},
		{
			Verb: "reopen", Effect: capability.Write,
			Route: "POST /api/trees/{id}/reopen", Formerly: []string{"reopen_tree"}, Handler: capability.Handle(Reopen),
			Description: "Reopen a completed or closed tree and the members closed with it (members closed on their own stay closed). Not a tree a person finished (403 reopen_forbidden).",
		},
		{
			Verb: "delete", Effect: capability.Destructive,
			Route: "DELETE /api/trees/{id}", Formerly: []string{"delete_tree"}, Handler: capability.Handle(Delete),
			Description: "Delete a tree and all its tasks only when no recorded work is protected, including work from former members; otherwise archive it.",
		},
		{
			Verb: "dissolve", Effect: capability.Write,
			Route: "POST /api/trees/{id}/dissolve", Formerly: []string{"dissolve_tree"}, Handler: capability.Handle(Dissolve),
			Description: "Dissolve a tree: detach every member (each becomes standalone and its needs go) and archive the tree. Tasks, the tree's identity and its journal stay readable.",
		},
		{
			Verb: "add", Effect: capability.Write,
			Route: "POST /api/trees/{id}/tasks", Formerly: []string{"add_to_tree"}, Handler: capability.Handle(Add),
			Description: "Add a task to a tree: without needs it is a parallel root; with needs it runs after those members (a task in another tree moves).",
		},
		{
			Verb: "remove", Effect: capability.Write,
			Route: "DELETE /api/trees/{id}/tasks/{taskId}", Formerly: []string{"remove_from_tree"}, Handler: capability.Handle(Remove),
			Description: "Take a task out of its tree; its dependents take over its needs. The task stays.",
		},
		{
			Verb: "start", Effect: capability.Write,
			Route: "POST /api/trees/{id}/start", Formerly: []string{"start_tree"}, Handler: capability.Handle(Start),
			Description: "Start every ready member of a tree (members of a tree run by agent, ready roots). Answers once they are claimed (state launching): their sessions start in the background, a few at a time per connection. errors lists the ones that did not start.",
		},
		{
			Verb: "pause", Effect: capability.Write,
			Route: "POST /api/trees/{id}/pause", Formerly: []string{"pause_tree"}, Handler: capability.Handle(Pause),
			Description: "Pause a tree: Stage starts nothing new of it and agents claim none of its members. running finish (default) lets running members finish; now interrupts them too, and tasks lists them. errors lists members that could not be paused.",
		},
		{
			Verb: "resume", Effect: capability.Write,
			Route: "POST /api/trees/{id}/resume", Formerly: []string{"resume_tree"}, Handler: capability.Handle(Resume),
			Description: "Resume a paused tree: work that is ready starts again and the members its pause interrupted continue in their sessions (tasks). Members paused on their own stay paused. errors lists members that could not continue: restart those with start_task.",
		},
		{
			Verb: "target", Effect: capability.Write,
			Route: "POST /api/trees/{id}/target", Formerly: []string{"set_tree_target"}, Handler: capability.Handle(Target),
			Description: "Change where a tree's unstarted (backlog) members run, one dimension at a time: machineId (or autoMachine), harness, model or effort (\"\" = the harness default). Each member keeps the other dimensions while the new target takes them (other options, permission and mode too). A new connection pins the project's one eligible workspace there. Returns updated, unchanged and skipped [{taskId, field (machine | harness | workspace | model | effort | state), reason, draft}]: a skipped member is left as it was, draft is the partial target to finish with update_task.",
		},
	},
}

// Row is a compact tree for lists.
type Row struct {
	ID       int64           `json:"id"`
	Title    string          `json:"title"`
	RunBy    contract.RunBy  `json:"runBy"`
	Review   contract.Review `json:"review"`
	Tasks    int             `json:"tasks"`
	Levels   int             `json:"levels"`
	Projects []string        `json:"projects"`
	// States counts members by status (blocked and ready split backlog);
	// zero counts are left out.
	States      map[string]int      `json:"states"`
	CompletedAt *time.Time          `json:"completedAt,omitempty"`
	Status      contract.TreeStatus `json:"status"` // open | completed | closed
	Archived    bool                `json:"archived,omitempty"`
	Paused      bool                `json:"paused,omitempty"` // nothing new starts until tree_resume
}

func row(t contract.TreeSummary) Row {
	c := t.Counts
	states := map[string]int{}
	for k, v := range map[string]int{
		"blocked": c.Blocked, "ready": c.Ready, "running": c.Running, "needs_input": c.NeedsInput,
		"to_review": c.ToReview, "failed": c.Failed, "paused": c.Paused, "completed": c.Completed, "closed": c.Closed,
		"backlog": c.Backlog - c.Blocked - c.Ready,
	} {
		if v > 0 {
			states[k] = v
		}
	}
	return Row{
		ID: t.ID, Title: t.Title, RunBy: t.RunBy, Review: t.Review, Tasks: c.Total, Levels: t.Levels,
		Projects: t.Projects, States: states, CompletedAt: t.CompletedAt, Status: t.Status, Archived: t.ArchivedAt != nil, Paused: t.PausedAt != nil,
	}
}

// ListArgs is tree_list.
type ListArgs struct {
	All     bool   `json:"all,omitempty" jsonschema:"every tree (status all)"`
	Status  string `json:"status,omitempty" jsonschema:"active (default: open with a member neither completed nor closed) | completed (completed, or every member completed or closed) | closed | archived | finished (completed or closed, archived or not) | all"`
	Project string `json:"project,omitempty" jsonschema:"project id or title: trees with a member there; omitted = all projects"`
	// CompletedFrom widens status active (REST completedFrom).
	CompletedFrom string `json:"completedFrom,omitempty" jsonschema:"with status active: also open trees whose latest acceptance is at or after it; ISO date or RFC 3339 datetime (no zone = UTC)"`
}

// ListOut is tree_list.
type ListOut struct {
	Trees []Row `json:"trees"`
}

func List(ctx context.Context, api *capability.API, a ListArgs) (ListOut, error) {
	q := client.TreeQuery{All: a.All, Status: a.Status}
	var err error
	if q.CompletedFrom, err = capability.ParseTime("completedFrom", a.CompletedFrom); err != nil {
		return ListOut{}, err
	}
	if a.Project != "" {
		p, _, err := agentctx.ResolveProject(ctx, api.Client, agentctx.Caller{}, a.Project)
		if err != nil {
			return ListOut{}, err
		}
		q.ProjectID = &p.ID
	}
	ts, err := api.Client.Trees(ctx, q)
	if err != nil {
		return ListOut{}, err
	}
	out := ListOut{Trees: []Row{}}
	for _, t := range ts {
		out.Trees = append(out.Trees, row(t))
	}
	return out, nil
}

// IDArgs names one tree.
type IDArgs struct {
	ID int64 `json:"id" jsonschema:"tree id"`
}

// ShowArgs is tree_show.
type ShowArgs struct {
	ID    int64 `json:"id" jsonschema:"tree id"`
	Brief bool  `json:"brief,omitempty" jsonschema:"also return brief: a text plan for running the tree yourself (order, prompts, accepted results)"`
}

func Show(ctx context.Context, api *capability.API, a ShowArgs) (client.TreeBrief, error) {
	if a.Brief {
		return api.Client.TreeWithBrief(ctx, a.ID)
	}
	d, err := api.Client.Tree(ctx, a.ID)
	return client.TreeBrief{TreeDetail: d}, err
}

// Member is a tree_create member.
type Member struct {
	ID    int64   `json:"id" jsonschema:"task id"`
	Needs []int64 `json:"needs,omitempty" jsonschema:"task ids (members of this tree) it runs after; omitted = keep its needs (none: a parallel root)"`
}

// CreateArgs is tree_create.
type CreateArgs struct {
	Title  string   `json:"title" jsonschema:"tree title"`
	RunBy  string   `json:"runBy,omitempty" jsonschema:"stage (default: roots wait for a start, other members launch once their needs are completed) | agent (you or another agent run the members: Stage launches none on its own; members whose needs are completed read ready)"`
	Review string   `json:"review,omitempty" jsonschema:"optional (default: an agent's done report completes a member) | required (a done report leaves members done for a person to review and complete)"`
	Tasks  []Member `json:"tasks" jsonschema:"existing tasks to put in the tree, with the needs between them"`
}

func Create(ctx context.Context, api *capability.API, a CreateArgs) (client.TreeDetail, error) {
	by, err := capability.ParseRunBy(a.RunBy)
	if err != nil {
		return client.TreeDetail{}, err
	}
	rv, err := review(a.Review)
	if err != nil {
		return client.TreeDetail{}, err
	}
	in := client.NewTree{Title: a.Title, RunBy: by, Review: rv, Tasks: make([]contract.TreeMember, len(a.Tasks))}
	for i, t := range a.Tasks {
		in.Tasks[i] = contract.TreeMember{TaskID: t.ID, Needs: t.Needs}
	}
	return api.Client.CreateTree(ctx, in)
}

// review parses a tree's review (optional | required; "" = omitted).
func review(s string) (*contract.Review, error) {
	r := contract.Review(strings.TrimSpace(s))
	if r == "" {
		return nil, nil
	}
	if !r.Valid() {
		return nil, fmt.Errorf("invalid review %q (want optional|required)", s)
	}
	return &r, nil
}

// EditArgs is tree_edit.
type EditArgs struct {
	ID       int64   `json:"id" jsonschema:"tree id"`
	Title    *string `json:"title,omitempty"`
	RunBy    *string `json:"runBy,omitempty" jsonschema:"stage | agent (switch to agent before claiming members to run them yourself; back to stage resumes automatic starts)"`
	Review   *string `json:"review,omitempty" jsonschema:"optional | required (members' done reports wait for a person's review); inherited by members without their own"`
	Archived *bool   `json:"archived,omitempty" jsonschema:"true archives (hides from default lists), false unarchives; not while a member is launching, running or needs input"`
}

func Edit(ctx context.Context, api *capability.API, a EditArgs) (client.TreeDetail, error) {
	p := client.Patch{}
	if a.Title != nil {
		p["title"] = *a.Title
	}
	if a.RunBy != nil {
		by, err := capability.ParseRunBy(*a.RunBy)
		if err != nil {
			return client.TreeDetail{}, err
		}
		if by == nil {
			return client.TreeDetail{}, errors.New("runBy must be stage or agent")
		}
		p["runBy"] = *by
	}
	if a.Review != nil {
		rv, err := review(*a.Review)
		if err != nil {
			return client.TreeDetail{}, err
		}
		if rv == nil {
			return client.TreeDetail{}, errors.New("review must be optional or required")
		}
		p["review"] = *rv
	}
	if a.Archived != nil {
		if len(p) == 0 {
			return api.Client.ArchiveTree(ctx, a.ID, *a.Archived)
		}
		if _, err := api.Client.ArchiveTree(ctx, a.ID, *a.Archived); err != nil {
			return client.TreeDetail{}, err
		}
	}
	return api.Client.UpdateTree(ctx, a.ID, p)
}

// FinishArgs is tree_complete and tree_close (ADR 0031).
type FinishArgs struct {
	ID        int64  `json:"id" jsonschema:"tree id"`
	Reason    string `json:"reason,omitempty" jsonschema:"why (required to close: why the remaining work will not be done; up to 16 KiB)"`
	RequestID string `json:"requestId,omitempty" jsonschema:"idempotency key"`
}

func Complete(ctx context.Context, api *capability.API, a FinishArgs) (client.TreeDetail, error) {
	return api.Client.FinishTree(ctx, a.ID, contract.TreeCompleted, contract.FinishRequest{RequestID: a.RequestID, Reason: a.Reason})
}

func Close(ctx context.Context, api *capability.API, a FinishArgs) (client.TreeDetail, error) {
	return api.Client.FinishTree(ctx, a.ID, contract.TreeClosed, contract.FinishRequest{RequestID: a.RequestID, Reason: a.Reason})
}

func Reopen(ctx context.Context, api *capability.API, a IDArgs) (client.TreeDetail, error) {
	return api.Client.ReopenTree(ctx, a.ID)
}

// Delete deletes an unstarted tree and every member task.
func Delete(ctx context.Context, api *capability.API, a IDArgs) (capability.Deleted, error) {
	err := api.Client.DeleteTree(ctx, a.ID)
	return capability.Deleted{Deleted: err == nil, ID: a.ID}, err
}

// AddArgs is tree_add.
type AddArgs struct {
	TreeID int64   `json:"treeId" jsonschema:"tree id"`
	TaskID int64   `json:"taskId" jsonschema:"task id (a task in another tree moves; its old edges go)"`
	Needs  []int64 `json:"needs,omitempty" jsonschema:"task ids (members of the tree) it runs after; omitted = a parallel root (a member keeps its needs; a task moving from another tree drops them)"`
}

func Add(ctx context.Context, api *capability.API, a AddArgs) (client.TreeDetail, error) {
	var needs *[]int64
	if a.Needs != nil {
		needs = &a.Needs
	}
	return api.Client.AddToTree(ctx, a.TreeID, a.TaskID, needs)
}

// RemoveArgs is tree_remove.
type RemoveArgs struct {
	TaskID int64 `json:"taskId" jsonschema:"task id"`
}

// Removed confirms a removal from a tree.
type Removed struct {
	Removed bool  `json:"removed"`
	TaskID  int64 `json:"taskId"`
	TreeID  int64 `json:"treeId"`
}

// Remove splices the task out of its tree: its dependents take its
// needs. The task itself stays.
func Remove(ctx context.Context, api *capability.API, a RemoveArgs) (Removed, error) {
	t, err := api.Client.Task(ctx, a.TaskID)
	if err != nil {
		return Removed{}, err
	}
	if t.TreeID == nil {
		return Removed{}, fmt.Errorf("task %d is not in a tree", a.TaskID)
	}
	tree := *t.TreeID
	err = api.Client.RemoveFromTree(ctx, tree, a.TaskID)
	return Removed{Removed: err == nil, TaskID: a.TaskID, TreeID: tree}, err
}

func Start(ctx context.Context, api *capability.API, a IDArgs) (client.TreeStart, error) {
	return api.Client.StartTree(ctx, a.ID)
}

// PauseArgs is tree_pause.
type PauseArgs struct {
	ID      int64  `json:"id" jsonschema:"tree id"`
	Running string `json:"running,omitempty" jsonschema:"finish (default): running members finish | now: interrupt them too; tree_resume continues them"`
}

func Pause(ctx context.Context, api *capability.API, a PauseArgs) (client.TreePause, error) {
	if a.Running != "" && a.Running != "finish" && a.Running != "now" {
		return client.TreePause{}, errors.New("running must be finish or now")
	}
	return api.Client.PauseTree(ctx, a.ID, a.Running == "now")
}

func Resume(ctx context.Context, api *capability.API, a IDArgs) (client.TreePause, error) {
	return api.Client.ResumeTree(ctx, a.ID)
}

// TargetArgs is tree_target.
type TargetArgs struct {
	ID          int64   `json:"id" jsonschema:"tree id"`
	MachineID   *int64  `json:"machineId,omitempty" jsonschema:"machine id from machine_list: each member keeps its harness there"`
	AutoMachine *bool   `json:"autoMachine,omitempty" jsonschema:"true: Stage picks each member's machine when it starts, one that has the project and is not busy, keeping its harness and model; false pins each where it is planned. Set true only when the user asks for it; not with machineId"`
	Harness     *string `json:"harness,omitempty" jsonschema:"harness kind from harness_list: each member keeps its machine"`
	Model       *string `json:"model,omitempty" jsonschema:"model id from harness_models; empty = the harness default"`
	Effort      *string `json:"effort,omitempty" jsonschema:"a value of the model's effort option (its first choice option, as harness_models declares it); empty = the harness default"`
}

func Target(ctx context.Context, api *capability.API, a TargetArgs) (client.TreeTarget, error) {
	if a.MachineID == nil && a.AutoMachine == nil && a.Harness == nil && a.Model == nil && a.Effort == nil {
		return client.TreeTarget{}, errors.New("set machineId, autoMachine, harness, model or effort")
	}
	return api.Client.SetTreeTarget(ctx, a.ID, client.TreeTargetRequest{MachineID: a.MachineID, AutoMachine: a.AutoMachine, Harness: a.Harness, Model: a.Model, Effort: a.Effort})
}

// Dissolved confirms a dissolve.
type Dissolved struct {
	Dissolved bool  `json:"dissolved"`
	ID        int64 `json:"id"`
}

// Dissolve detaches every member (their needs go) and archives the tree.
func Dissolve(ctx context.Context, api *capability.API, a IDArgs) (Dissolved, error) {
	err := api.Client.DissolveTree(ctx, a.ID)
	return Dissolved{Dissolved: err == nil, ID: a.ID}, err
}
