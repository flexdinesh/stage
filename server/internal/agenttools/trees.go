package agenttools

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// ---- trees ----

// TreeRow is a compact tree for lists.
type TreeRow struct {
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
	Paused      bool                `json:"paused,omitempty"` // nothing new starts until resume_tree
}

func treeRow(t contract.TreeSummary) TreeRow {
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
	return TreeRow{
		ID: t.ID, Title: t.Title, RunBy: t.RunBy, Review: t.Review, Tasks: c.Total, Levels: t.Levels,
		Projects: t.Projects, States: states, CompletedAt: t.CompletedAt, Status: t.Status, Archived: t.ArchivedAt != nil, Paused: t.PausedAt != nil,
	}
}

// ListTreesArgs is list_trees.
type ListTreesArgs struct {
	All     bool   `json:"all,omitempty" jsonschema:"every tree (status all)"`
	Status  string `json:"status,omitempty" jsonschema:"active (default: open with a member neither completed nor closed) | completed (completed, or every member completed or closed) | closed | archived | finished (completed or closed, archived or not) | all"`
	Project string `json:"project,omitempty" jsonschema:"project id or title: trees with a member there; omitted = all projects"`
	// CompletedFrom widens status active (REST completedFrom).
	CompletedFrom string `json:"completedFrom,omitempty" jsonschema:"with status active: also open trees whose latest acceptance is at or after it; ISO date or RFC 3339 datetime (no zone = UTC)"`
}

// TreesOut is list_trees.
type TreesOut struct {
	Trees []TreeRow `json:"trees"`
}

func (o *Ops) ListTrees(ctx context.Context, a ListTreesArgs) (TreesOut, error) {
	q := client.TreeQuery{All: a.All, Status: a.Status}
	var err error
	if q.CompletedFrom, err = parseTime("completedFrom", a.CompletedFrom); err != nil {
		return TreesOut{}, err
	}
	if a.Project != "" {
		p, _, err := agentctx.ResolveProject(ctx, o.Client, agentctx.Caller{}, a.Project)
		if err != nil {
			return TreesOut{}, err
		}
		q.ProjectID = &p.ID
	}
	ts, err := o.Client.Trees(ctx, q)
	if err != nil {
		return TreesOut{}, err
	}
	out := TreesOut{Trees: []TreeRow{}}
	for _, t := range ts {
		out.Trees = append(out.Trees, treeRow(t))
	}
	return out, nil
}

// TreeIDArgs names one tree.
type TreeIDArgs struct {
	ID int64 `json:"id" jsonschema:"tree id"`
}

// GetTreeArgs is get_tree.
type GetTreeArgs struct {
	ID    int64 `json:"id" jsonschema:"tree id"`
	Brief bool  `json:"brief,omitempty" jsonschema:"also return brief: a text plan for running the tree yourself (order, prompts, accepted results)"`
}

func (o *Ops) GetTree(ctx context.Context, a GetTreeArgs) (client.TreeBrief, error) {
	if a.Brief {
		return o.Client.TreeWithBrief(ctx, a.ID)
	}
	d, err := o.Client.Tree(ctx, a.ID)
	return client.TreeBrief{TreeDetail: d}, err
}

// TreeTaskArgs is a create_tree member.
type TreeTaskArgs struct {
	ID    int64   `json:"id" jsonschema:"task id"`
	Needs []int64 `json:"needs,omitempty" jsonschema:"task ids (members of this tree) it runs after; omitted = keep its needs (none: a parallel root)"`
}

// CreateTreeArgs is create_tree.
type CreateTreeArgs struct {
	Title  string         `json:"title" jsonschema:"tree title"`
	RunBy  string         `json:"runBy,omitempty" jsonschema:"stage (default: roots wait for a start, other members launch once their needs are completed) | agent (you or another agent run the members: Stage launches none on its own; members whose needs are completed read ready)"`
	Review string         `json:"review,omitempty" jsonschema:"optional (default: an agent's done report completes a member) | required (a done report leaves members done for a person to review and complete)"`
	Tasks  []TreeTaskArgs `json:"tasks" jsonschema:"existing tasks to put in the tree, with the needs between them"`
}

func (o *Ops) CreateTree(ctx context.Context, a CreateTreeArgs) (client.TreeDetail, error) {
	by, err := runBy(a.RunBy)
	if err != nil {
		return client.TreeDetail{}, err
	}
	rv, err := treeReview(a.Review)
	if err != nil {
		return client.TreeDetail{}, err
	}
	in := client.NewTree{Title: a.Title, RunBy: by, Review: rv, Tasks: make([]contract.TreeMember, len(a.Tasks))}
	for i, t := range a.Tasks {
		in.Tasks[i] = contract.TreeMember{TaskID: t.ID, Needs: t.Needs}
	}
	return o.Client.CreateTree(ctx, in)
}

// treeReview parses a tree review (optional | required; "" = omitted).
func treeReview(s string) (*contract.Review, error) {
	r, err := review(s)
	if err != nil || r.inherit {
		return nil, fmt.Errorf("invalid review %q (want optional|required)", s)
	}
	return r.review, nil
}

// UpdateTreeArgs is update_tree.
type UpdateTreeArgs struct {
	ID       int64   `json:"id" jsonschema:"tree id"`
	Title    *string `json:"title,omitempty"`
	RunBy    *string `json:"runBy,omitempty" jsonschema:"stage | agent (switch to agent before claiming members to run them yourself; back to stage resumes automatic starts)"`
	Review   *string `json:"review,omitempty" jsonschema:"optional | required (members' done reports wait for a person's review); inherited by members without their own"`
	Archived *bool   `json:"archived,omitempty" jsonschema:"true archives (hides from default lists), false unarchives; not while a member is launching, running or needs input"`
}

func (o *Ops) UpdateTree(ctx context.Context, a UpdateTreeArgs) (client.TreeDetail, error) {
	p := client.Patch{}
	if a.Title != nil {
		p["title"] = *a.Title
	}
	if a.RunBy != nil {
		by, err := runBy(*a.RunBy)
		if err != nil {
			return client.TreeDetail{}, err
		}
		if by == nil {
			return client.TreeDetail{}, errors.New("runBy must be stage or agent")
		}
		p["runBy"] = *by
	}
	if a.Review != nil {
		rv, err := treeReview(*a.Review)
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
			return o.Client.ArchiveTree(ctx, a.ID, *a.Archived)
		}
		if _, err := o.Client.ArchiveTree(ctx, a.ID, *a.Archived); err != nil {
			return client.TreeDetail{}, err
		}
	}
	return o.Client.UpdateTree(ctx, a.ID, p)
}

// FinishTreeArgs is complete_tree and close_tree (ADR 0031).
type FinishTreeArgs struct {
	ID        int64  `json:"id" jsonschema:"tree id"`
	Reason    string `json:"reason,omitempty" jsonschema:"why (required to close: why the remaining work will not be done; up to 16 KiB)"`
	RequestID string `json:"requestId,omitempty" jsonschema:"idempotency key"`
}

func (o *Ops) CompleteTree(ctx context.Context, a FinishTreeArgs) (client.TreeDetail, error) {
	return o.Client.FinishTree(ctx, a.ID, contract.TreeCompleted, contract.FinishRequest{RequestID: a.RequestID, Reason: a.Reason})
}

func (o *Ops) CloseTree(ctx context.Context, a FinishTreeArgs) (client.TreeDetail, error) {
	return o.Client.FinishTree(ctx, a.ID, contract.TreeClosed, contract.FinishRequest{RequestID: a.RequestID, Reason: a.Reason})
}

func (o *Ops) ReopenTree(ctx context.Context, a TreeIDArgs) (client.TreeDetail, error) {
	return o.Client.ReopenTree(ctx, a.ID)
}

// DeleteTree deletes an unstarted tree and every member task.
func (o *Ops) DeleteTree(ctx context.Context, a TreeIDArgs) (DeletedOut, error) {
	err := o.Client.DeleteTree(ctx, a.ID)
	return DeletedOut{Deleted: err == nil, ID: a.ID}, err
}

// AddToTreeArgs is add_to_tree.
type AddToTreeArgs struct {
	TreeID int64   `json:"treeId" jsonschema:"tree id"`
	TaskID int64   `json:"taskId" jsonschema:"task id (a task in another tree moves; its old edges go)"`
	Needs  []int64 `json:"needs,omitempty" jsonschema:"task ids (members of the tree) it runs after; omitted = a parallel root (a member keeps its needs; a task moving from another tree drops them)"`
}

func (o *Ops) AddToTree(ctx context.Context, a AddToTreeArgs) (client.TreeDetail, error) {
	var needs *[]int64
	if a.Needs != nil {
		needs = &a.Needs
	}
	return o.Client.AddToTree(ctx, a.TreeID, a.TaskID, needs)
}

// TaskIDArgs names one task.
type TaskIDArgs struct {
	TaskID int64 `json:"taskId" jsonschema:"task id"`
}

// RemovedOut confirms a removal from a tree.
type RemovedOut struct {
	Removed bool  `json:"removed"`
	TaskID  int64 `json:"taskId"`
	TreeID  int64 `json:"treeId"`
}

// RemoveFromTree splices the task out of its tree: its dependents take its
// needs. The task itself stays.
func (o *Ops) RemoveFromTree(ctx context.Context, a TaskIDArgs) (RemovedOut, error) {
	t, err := o.Client.Task(ctx, a.TaskID)
	if err != nil {
		return RemovedOut{}, err
	}
	if t.TreeID == nil {
		return RemovedOut{}, fmt.Errorf("task %d is not in a tree", a.TaskID)
	}
	tree := *t.TreeID
	err = o.Client.RemoveFromTree(ctx, tree, a.TaskID)
	return RemovedOut{Removed: err == nil, TaskID: a.TaskID, TreeID: tree}, err
}

// SetNeedsArgs is set_needs.
type SetNeedsArgs struct {
	TaskID int64   `json:"taskId" jsonschema:"task id (backlog)"`
	Needs  []int64 `json:"needs" jsonschema:"task ids it needs (replaces its needs; [] clears them); a task outside a tree joins the needs' tree"`
}

func (o *Ops) SetNeeds(ctx context.Context, a SetNeedsArgs) (client.Task, error) {
	return o.Client.SetNeeds(ctx, a.TaskID, a.Needs)
}

func (o *Ops) StartTree(ctx context.Context, a TreeIDArgs) (client.TreeStart, error) {
	return o.Client.StartTree(ctx, a.ID)
}

// PauseTreeArgs is pause_tree.
type PauseTreeArgs struct {
	ID      int64  `json:"id" jsonschema:"tree id"`
	Running string `json:"running,omitempty" jsonschema:"finish (default): running members finish | now: interrupt them too; resume_tree continues them"`
}

func (o *Ops) PauseTree(ctx context.Context, a PauseTreeArgs) (client.TreePause, error) {
	if a.Running != "" && a.Running != "finish" && a.Running != "now" {
		return client.TreePause{}, errors.New("running must be finish or now")
	}
	return o.Client.PauseTree(ctx, a.ID, a.Running == "now")
}

func (o *Ops) ResumeTree(ctx context.Context, a TreeIDArgs) (client.TreePause, error) {
	return o.Client.ResumeTree(ctx, a.ID)
}

// SetTreeTargetArgs is set_tree_target.
type SetTreeTargetArgs struct {
	ID          int64   `json:"id" jsonschema:"tree id"`
	MachineID   *int64  `json:"machineId,omitempty" jsonschema:"machine id from list_machines: each member keeps its harness there"`
	AutoMachine *bool   `json:"autoMachine,omitempty" jsonschema:"true: Stage picks each member's machine when it starts, one that has the project and is not busy, keeping its harness and model; false pins each where it is planned. Set true only when the user asks for it; not with machineId"`
	Harness     *string `json:"harness,omitempty" jsonschema:"harness kind from list_harnesses: each member keeps its machine"`
	Model       *string `json:"model,omitempty" jsonschema:"model id from list_models; empty = the harness default"`
	Effort      *string `json:"effort,omitempty" jsonschema:"a value of the model's effort option (its first choice option, as list_models declares it); empty = the harness default"`
}

func (o *Ops) SetTreeTarget(ctx context.Context, a SetTreeTargetArgs) (client.TreeTarget, error) {
	if a.MachineID == nil && a.AutoMachine == nil && a.Harness == nil && a.Model == nil && a.Effort == nil {
		return client.TreeTarget{}, errors.New("set machineId, autoMachine, harness, model or effort")
	}
	return o.Client.SetTreeTarget(ctx, a.ID, client.TreeTargetRequest{MachineID: a.MachineID, AutoMachine: a.AutoMachine, Harness: a.Harness, Model: a.Model, Effort: a.Effort})
}
