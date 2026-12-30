package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// itemFlags collects repeated --item values (a title may hold commas).
type itemFlags []string

func (f *itemFlags) String() string { return strings.Join(*f, ", ") }

func (f *itemFlags) Set(v string) error {
	*f = append(*f, v)
	return nil
}

// goalOps are the ops for a goal write. A goal records whether a person or
// an agent ticked it, and a personal server takes a plain request for the
// person's: from an agent's session, send it as the agent's.
func (c *cmd) goalOps(ctx context.Context) (*agenttools.Ops, error) {
	ops := c.ops()
	caller, err := ops.ActionCaller(ctx, agenttools.CallerArgs{})
	if err != nil {
		return nil, err
	}
	if caller.Agent {
		ops.Client = ops.Client.AsToolTransport()
	}
	return ops, nil
}

func runGoal(ctx context.Context, env Env, args []string) error {
	v, rest := verb(args, "ls")
	if v == "item" || v == "items" {
		return runGoalItem(ctx, env, rest)
	}
	c := newCmd(env, "goal "+v)
	printOut := func(g contract.Goal, err error) error {
		if err != nil {
			return err
		}
		return c.out(g, func(w io.Writer) { printGoal(w, g) })
	}
	switch v {
	case "ls", "list":
		var a agenttools.ListGoalsArgs
		c.fs.StringVar(&a.Status, "status", "", "open|done|all (default open)")
		c.fs.StringVar(&a.Project, "project", "", "project")
		if err := c.parse(rest); err != nil {
			return err
		}
		res, err := c.ops().ListGoals(ctx, a)
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { printGoalRows(w, res) })
	case "show", "get":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		return printOut(c.ops().GetGoal(ctx, agenttools.GoalIDArgs{ID: id}))
	case "add", "new", "create":
		var a agenttools.CreateGoalArgs
		var project int64
		c.fs.StringVar(&a.Title, "title", "", "goal title")
		c.fs.StringVar(&a.Note, "note", "", "note")
		c.fs.Int64Var(&project, "project", 0, "project id (default: no project)")
		c.fs.Var((*itemFlags)(&a.Items), "item", "checklist item (repeatable)")
		c.fs.StringVar(&a.Visibility, "visibility", "", "team|private")
		if err := c.parse(rest); err != nil {
			return err
		}
		if strings.TrimSpace(a.Title) == "" || len(c.pos) > 0 {
			return Usagef("goal add: want --title")
		}
		a.ProjectID = int64Flag(c, "project", project)
		ops, err := c.goalOps(ctx)
		if err != nil {
			return err
		}
		return printOut(ops.CreateGoal(ctx, a))
	case "edit", "update":
		var title, note string
		var project int64
		var noProject bool
		c.fs.StringVar(&title, "title", "", "goal title")
		c.fs.StringVar(&note, "note", "", "note (\"\" clears it)")
		c.fs.Int64Var(&project, "project", 0, "move to project id")
		c.fs.BoolVar(&noProject, "no-project", false, "take it out of its project")
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		a := agenttools.UpdateGoalArgs{ID: id, Title: strFlag(c, "title", title), Note: strFlag(c, "note", note)}
		switch {
		case noProject && c.set("project"):
			return Usagef("goal edit: choose --project or --no-project")
		case noProject:
			a.ProjectID = contract.Optional[int64]{Set: true, Null: true}
		case c.set("project"):
			a.ProjectID = contract.Optional[int64]{Set: true, V: project}
		}
		if a.Title == nil && a.Note == nil && !a.ProjectID.Set {
			return Usagef("goal edit: want --title, --note, --project or --no-project")
		}
		ops, err := c.goalOps(ctx)
		if err != nil {
			return err
		}
		return printOut(ops.UpdateGoal(ctx, a))
	case "done", "reopen":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		done := v == "done"
		ops, err := c.goalOps(ctx)
		if err != nil {
			return err
		}
		return printOut(ops.UpdateGoal(ctx, agenttools.UpdateGoalArgs{ID: id, Done: &done}))
	case "rm", "delete":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		ops, err := c.goalOps(ctx)
		if err != nil {
			return err
		}
		res, err := ops.DeleteGoal(ctx, agenttools.GoalIDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { Success(w, "Deleted goal %d", id) })
	}
	return missingf("goal %s: unknown", v)
}

// runGoalItem runs `goal item add GOAL TITLE...` and
// `goal item edit|done|reopen|rm GOAL ITEM`.
func runGoalItem(ctx context.Context, env Env, args []string) error {
	v, rest := verb(args, "")
	c := newCmd(env, "goal item "+v)
	var title string
	switch v {
	case "add", "done", "reopen", "rm", "delete":
	case "edit", "update":
		c.fs.StringVar(&title, "title", "", "item title")
	case "":
		return Usagef("goal item: want add, edit, done, reopen or rm")
	default:
		return missingf("goal item %s: unknown", v)
	}
	if err := c.parse(rest); err != nil {
		return err
	}
	if len(c.pos) < 2 {
		return Usagef("%s: want GOAL_ID and an item", c.fs.Name())
	}
	goal, err := parseID(c.pos[0])
	if err != nil {
		return err
	}
	ops, err := c.goalOps(ctx)
	if err != nil {
		return err
	}
	var g contract.Goal
	if v == "add" {
		g, err = ops.AddGoalItems(ctx, agenttools.AddGoalItemsArgs{ID: goal, Items: c.pos[1:]})
	} else {
		var item int64
		if len(c.pos) != 2 {
			return Usagef("%s: want GOAL_ID ITEM_ID", c.fs.Name())
		}
		if item, err = parseID(c.pos[1]); err != nil {
			return err
		}
		ref := agenttools.GoalItemArgs{ID: goal, ItemID: item}
		done := v == "done"
		switch v {
		case "rm", "delete":
			g, err = ops.DeleteGoalItem(ctx, ref)
		case "edit", "update":
			if !c.set("title") {
				return Usagef("goal item edit: want --title")
			}
			g, err = ops.UpdateGoalItem(ctx, agenttools.UpdateGoalItemArgs{GoalItemArgs: ref, Title: &title})
		default:
			g, err = ops.UpdateGoalItem(ctx, agenttools.UpdateGoalItemArgs{GoalItemArgs: ref, Done: &done})
		}
	}
	if err != nil {
		return err
	}
	return c.out(g, func(w io.Writer) { printGoal(w, g) })
}

func goalProgress(g contract.Goal) string {
	if len(g.Items) == 0 {
		return "-"
	}
	done := 0
	for _, it := range g.Items {
		if it.DoneAt != nil {
			done++
		}
	}
	return fmt.Sprintf("%d of %d", done, len(g.Items))
}

func goalStatus(g contract.Goal) string {
	if g.DoneAt != nil {
		return "done"
	}
	return "open"
}

func goalProject(g contract.Goal) string {
	if g.ProjectTitle == nil {
		return "-"
	}
	return *g.ProjectTitle
}

func printGoalRows(w io.Writer, res agenttools.GoalsOut) {
	if len(res.Goals) == 0 {
		fmt.Fprintln(w, "no goals")
		return
	}
	table(w, "ID\tSTATUS\tITEMS\tPROJECT\tTITLE", func(tw io.Writer) {
		for _, g := range res.Goals {
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", g.ID, goalStatus(g), goalProgress(g), goalProject(g), g.Title)
		}
	})
}

// printGoal prints a goal and its checklist with item ids.
func printGoal(w io.Writer, g contract.Goal) {
	status := goalStatus(g)
	if g.DoneBy != nil {
		status += " by " + string(*g.DoneBy)
	}
	fmt.Fprintf(w, "goal %d  %s  (%s)  project %s\n", g.ID, g.Title, status, goalProject(g))
	printStageLink(w, g.StageLink)
	if g.Note != "" {
		fmt.Fprintf(w, "\n%s\n\n", g.Note)
	}
	for _, it := range g.Items {
		tick := " "
		if it.DoneAt != nil {
			tick = "x"
		}
		fmt.Fprintf(w, "  [%s] %d  %s\n", tick, it.ID, it.Title)
	}
}
