package agenttools

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ---- goals (ADR 0037) ----

func addGoalTools(s *mcp.Server, o *Ops, ro, del *mcp.ToolAnnotations) {
	add(s, o, "list_goals", "List goals: what the user wants done, ticked by hand, each with a checklist of items. Open ones by default (status done|all), newest first; project filters. Goals are the user's list, not work for you to pick up.", ro, o.ListGoals)
	add(s, o, "get_goal", "Read a goal by id: title, note, project, items and who ticked what.", ro, o.GetGoal)
	add(s, o, "create_goal", "Create a goal when the user asks for one: title, optional note, projectId (omitted = no project), items (checklist titles, in order) and visibility. For work an agent will run, create_task instead.", nil, o.CreateGoal)
	add(s, o, "update_goal", "Edit a goal's title, note or projectId (null = no project), or tick it (done true) or reopen it (done false). Tick only when the user asks; items stay as they are. A done goal accepts no changes until reopened, and one a person finished only a person reopens (403 reopen_forbidden).", nil, o.UpdateGoal)
	add(s, o, "delete_goal", "Delete a goal and its items. Not one a person finished or ticked an item of.", del, o.DeleteGoal)
	add(s, o, "add_goal_items", "Append items to an open goal's checklist.", nil, o.AddGoalItems)
	add(s, o, "update_goal_item", "Rename a goal's item (title), or tick (done true) or untick it (done false). One a person ticked only a person unticks or renames.", nil, o.UpdateGoalItem)
	add(s, o, "delete_goal_item", "Take an item off an open goal's checklist. Not one a person ticked.", del, o.DeleteGoalItem)
}

// GoalsOut is list_goals.
type GoalsOut struct {
	Goals []contract.Goal `json:"goals"`
}

// ListGoalsArgs is list_goals.
type ListGoalsArgs struct {
	Status  string `json:"status,omitempty" jsonschema:"open (default) | done | all"`
	Project string `json:"project,omitempty" jsonschema:"project id or title; omitted = every goal, with and without a project"`
}

func (o *Ops) ListGoals(ctx context.Context, a ListGoalsArgs) (GoalsOut, error) {
	var project *int64
	if a.Project != "" {
		p, _, err := agentctx.ResolveProject(ctx, o.Client, agentctx.Caller{}, a.Project)
		if err != nil {
			return GoalsOut{}, err
		}
		project = &p.ID
	}
	gs, err := o.Client.Goals(ctx, a.Status, project)
	if gs == nil {
		gs = []contract.Goal{}
	}
	return GoalsOut{Goals: gs}, err
}

// GoalIDArgs names one goal.
type GoalIDArgs struct {
	ID int64 `json:"id" jsonschema:"goal id from list_goals or a /goals/<id> link"`
}

func (o *Ops) GetGoal(ctx context.Context, a GoalIDArgs) (contract.Goal, error) {
	return o.Client.Goal(ctx, a.ID)
}

// CreateGoalArgs is create_goal.
type CreateGoalArgs struct {
	Title      string   `json:"title" jsonschema:"what should be true when it is done"`
	Note       string   `json:"note,omitempty" jsonschema:"optional context"`
	ProjectID  *int64   `json:"projectId,omitempty" jsonschema:"Stage project; omitted = no project"`
	Items      []string `json:"items,omitempty" jsonschema:"checklist titles, in order"`
	Visibility string   `json:"visibility,omitempty" jsonschema:"team | private, on a server with teams (default team)"`
}

func (o *Ops) CreateGoal(ctx context.Context, a CreateGoalArgs) (contract.Goal, error) {
	p := client.Patch{"title": a.Title, "note": a.Note}
	if a.ProjectID != nil {
		p["projectId"] = *a.ProjectID
	}
	if len(a.Items) > 0 {
		p["items"] = a.Items
	}
	if a.Visibility != "" {
		p["visibility"] = a.Visibility
	}
	return o.Client.CreateGoal(ctx, p)
}

// UpdateGoalArgs is update_goal (omitted = unchanged).
type UpdateGoalArgs struct {
	ID        int64                    `json:"id"`
	Title     *string                  `json:"title,omitempty"`
	Note      *string                  `json:"note,omitempty"`
	ProjectID contract.Optional[int64] `json:"projectId,omitzero" jsonschema:"move to a Stage project; null = no project"`
	Done      *bool                    `json:"done,omitempty" jsonschema:"true ticks the goal, false reopens it"`
}

func (o *Ops) UpdateGoal(ctx context.Context, a UpdateGoalArgs) (contract.Goal, error) {
	p := client.Patch{}
	if a.Title != nil {
		p["title"] = *a.Title
	}
	if a.Note != nil {
		p["note"] = *a.Note
	}
	if a.ProjectID.Set {
		p["projectId"] = a.ProjectID.Ptr()
	}
	if a.Done != nil {
		p["done"] = *a.Done
	}
	return o.Client.UpdateGoal(ctx, a.ID, p)
}

func (o *Ops) DeleteGoal(ctx context.Context, a GoalIDArgs) (DeletedOut, error) {
	err := o.Client.DeleteGoal(ctx, a.ID)
	return DeletedOut{Deleted: err == nil, ID: a.ID}, err
}

// AddGoalItemsArgs is add_goal_items.
type AddGoalItemsArgs struct {
	ID    int64    `json:"id" jsonschema:"goal id"`
	Items []string `json:"items" jsonschema:"titles to append, in order"`
}

func (o *Ops) AddGoalItems(ctx context.Context, a AddGoalItemsArgs) (contract.Goal, error) {
	return o.Client.AddGoalItems(ctx, a.ID, a.Items)
}

// GoalItemArgs names one item of a goal.
type GoalItemArgs struct {
	ID     int64 `json:"id" jsonschema:"goal id"`
	ItemID int64 `json:"itemId" jsonschema:"item id from the goal's items"`
}

// UpdateGoalItemArgs is update_goal_item (omitted = unchanged).
type UpdateGoalItemArgs struct {
	GoalItemArgs
	Title *string `json:"title,omitempty"`
	Done  *bool   `json:"done,omitempty" jsonschema:"true ticks the item, false unticks it"`
}

func (o *Ops) UpdateGoalItem(ctx context.Context, a UpdateGoalItemArgs) (contract.Goal, error) {
	p := client.Patch{}
	if a.Title != nil {
		p["title"] = *a.Title
	}
	if a.Done != nil {
		p["done"] = *a.Done
	}
	return o.Client.UpdateGoalItem(ctx, a.ID, a.ItemID, p)
}

func (o *Ops) DeleteGoalItem(ctx context.Context, a GoalItemArgs) (contract.Goal, error) {
	return o.Client.DeleteGoalItem(ctx, a.ID, a.ItemID)
}
