package tree

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

const help = `stage tree: tasks that wait for each other

A task starts once every task it needs is completed in Stage. Run by Stage
(default): roots wait for a start, other members launch once their needs are
completed. Run by agent: Stage launches none on its own, and members whose needs
are completed read ready to claim. Members follow their tree.

Usage:
  stage tree list [--status active|completed|closed|archived|finished|all] [--all] [--project P]
                  [--completed-from D]
  stage tree show ID [--brief]        levels, states, needs, readiness; --brief adds the plan for
                                      running it yourself (order, prompts, accepted results)
  stage tree next ID                  the tree's ready members with their briefs (claim one to work it)
  stage tree create --title T [--run-by stage|agent] [--review optional|required] ID[:NEED,..]...
  stage tree add TREE_ID TASK_ID [--needs ID,..]
                                      a task in another tree moves; without --needs it is a parallel
                                      root (a member keeps its needs)
  stage tree remove TASK_ID           take a task out of its tree (dependents take its needs)
  stage tree edit ID [--title T] [--run-by stage|agent] [--review optional|required]
  stage tree start ID                 start every ready member (they launch in the background)
  stage tree pause ID [--now]         start nothing new; running tasks finish (--now interrupts them)
  stage tree resume ID                start work again and continue what the pause interrupted
  stage tree target ID [--machine ID|LABEL|auto] [--harness KIND] [--model M] [--effort E]
                                      change where unstarted members run, one dimension at a time
                                      (others kept where valid; "" = harness default); prints
                                      updated, unchanged and skipped members
  stage tree complete|close ID [--reason TEXT] [--request-id KEY]
                                      finish a tree; members not completed or closed are closed with
                                      it (an agent gives a reason to close)
  stage tree reopen ID                reopen a finished tree and the members closed with it
  stage tree archive ID [--undo]      archive (hide) a tree (--undo unarchives)
  stage tree delete ID                delete a tree and its tasks (none started)
  stage tree dissolve ID              detach every task (needs go) and archive the tree
  stage tree journal ID [list|add|get ENTRY_ID]
                                      its journal; flags: stage journal --help

ls, new, rm and rm-tree are short for list, create, remove and delete: rm takes a
TASK_ID out of its tree and never deletes one. Without a verb: list.
Global flags (--url, --json, --human, --team): stage help.
`

// parseMember parses a tree create member: ID or ID:NEED,NEED.
func parseMember(s string) (Member, error) {
	idPart, needPart, hasNeeds := strings.Cut(s, ":")
	id, err := capability.ParseID(strings.TrimPrefix(idPart, "#"))
	if err != nil {
		return Member{}, err
	}
	m := Member{ID: id}
	if hasNeeds {
		if m.Needs, err = capability.ParseIDs(capability.CSV(needPart)); err != nil {
			return Member{}, err
		}
	}
	return m, nil
}

func run(ctx context.Context, cli capability.CLI, args []string) error {
	v, rest := capability.Verb(args, "list")
	c := cli("tree " + v)
	// parseID parses the flags and the tree (or task) id, the only
	// positional arg.
	parseID := func() (int64, error) {
		pos, err := c.Parse(rest)
		if err != nil {
			return 0, err
		}
		return c.OneID(pos)
	}
	printTree := func(t client.TreeDetail, err error) error {
		if err != nil {
			return err
		}
		return c.Out(t, func(w io.Writer) { Print(w, t) })
	}
	switch v {
	case "list", "ls":
		var a ListArgs
		c.Flags.BoolVar(&a.All, "all", false, "every tree (default: active)")
		c.Flags.StringVar(&a.Status, "status", "", "active|completed|closed|archived|finished|all (default active)")
		c.Flags.StringVar(&a.Project, "project", "", "project")
		c.Flags.StringVar(&a.CompletedFrom, "completed-from", "", "with active: also trees completed since (ISO date or datetime, UTC)")
		if _, err := c.Parse(rest); err != nil {
			return err
		}
		res, err := List(ctx, c.API(), a)
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) { printRows(w, res) })
	case "show", "get":
		var brief bool
		c.Flags.BoolVar(&brief, "brief", false, "also print the agent brief: order, prompts and accepted results for running it yourself")
		id, err := parseID()
		if err != nil {
			return err
		}
		res, err := Show(ctx, c.API(), ShowArgs{ID: id, Brief: brief})
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) {
			Print(w, res.TreeDetail)
			if res.Brief != "" {
				fmt.Fprintln(w)
				fmt.Fprintln(w, res.Brief)
			}
		})
	case "create", "new":
		var a CreateArgs
		c.Flags.StringVar(&a.Title, "title", "", "tree title")
		c.Flags.StringVar(&a.RunBy, "run-by", "", "stage|agent (default stage): who runs its members")
		c.Flags.StringVar(&a.Review, "review", "", "optional|required (default optional): required leaves members' done reports for a person to complete")
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		if strings.TrimSpace(a.Title) == "" || len(pos) == 0 {
			return capability.Usagef("tree %s: want --title and task ids (ID or ID:NEED,NEED)", v)
		}
		for _, p := range pos {
			m, err := parseMember(p)
			if err != nil {
				return err
			}
			a.Tasks = append(a.Tasks, m)
		}
		return printTree(Create(ctx, c.API(), a))
	case "add":
		var needs string
		c.Flags.StringVar(&needs, "needs", "", "task ids (tree members) it runs after, comma-separated; omitted: a parallel root (a member keeps its needs)")
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		if len(pos) != 2 {
			return capability.Usagef("tree add: want TREE_ID TASK_ID")
		}
		var a AddArgs
		if a.TreeID, err = capability.ParseID(pos[0]); err != nil {
			return err
		}
		if a.TaskID, err = capability.ParseID(pos[1]); err != nil {
			return err
		}
		if c.Given("needs") {
			ids, err := capability.ParseIDs(capability.CSV(needs))
			if err != nil {
				return err
			}
			a.Needs = append([]int64{}, ids...)
		}
		return printTree(Add(ctx, c.API(), a))
	case "remove", "rm":
		id, err := parseID()
		if err != nil {
			return err
		}
		res, err := Remove(ctx, c.API(), RemoveArgs{TaskID: id})
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) { capability.Success(w, "Removed task %d from tree %d", res.TaskID, res.TreeID) })
	case "edit", "update":
		var title, runBy, review string
		c.Flags.StringVar(&title, "title", "", "tree title")
		c.Flags.StringVar(&runBy, "run-by", "", "stage|agent: who runs its members")
		c.Flags.StringVar(&review, "review", "", "optional|required")
		id, err := parseID()
		if err != nil {
			return err
		}
		return printTree(Edit(ctx, c.API(), EditArgs{
			ID: id, Title: capability.IfGiven(c, "title", title),
			RunBy: capability.IfGiven(c, "run-by", runBy), Review: capability.IfGiven(c, "review", review),
		}))
	case "start":
		id, err := parseID()
		if err != nil {
			return err
		}
		res, err := Start(ctx, c.API(), IDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) { printStart(w, res) })
	case "pause":
		var now bool
		c.Flags.BoolVar(&now, "now", false, "also interrupt its running tasks (resume continues them)")
		id, err := parseID()
		if err != nil {
			return err
		}
		a := PauseArgs{ID: id}
		if now {
			a.Running = "now"
		}
		res, err := Pause(ctx, c.API(), a)
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) { printPause(w, res, "Paused") })
	case "resume":
		id, err := parseID()
		if err != nil {
			return err
		}
		res, err := Resume(ctx, c.API(), IDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) { printPause(w, res, "Resumed") })
	case "target":
		return runTarget(ctx, c, parseID)
	case "complete", "close":
		var a FinishArgs
		c.Flags.StringVar(&a.Reason, "reason", "", "why (required to close)")
		c.Flags.StringVar(&a.RequestID, "request-id", "", "idempotency key")
		var err error
		if a.ID, err = parseID(); err != nil {
			return err
		}
		if v == "complete" {
			return printTree(Complete(ctx, c.API(), a))
		}
		return printTree(Close(ctx, c.API(), a))
	case "reopen":
		id, err := parseID()
		if err != nil {
			return err
		}
		return printTree(Reopen(ctx, c.API(), IDArgs{ID: id}))
	case "archive":
		var undo bool
		c.Flags.BoolVar(&undo, "undo", false, "unarchive")
		id, err := parseID()
		if err != nil {
			return err
		}
		archived := !undo
		return printTree(Edit(ctx, c.API(), EditArgs{ID: id, Archived: &archived}))
	case "done":
		return capability.Usagef("tree done was removed: finish a tree with `tree complete ID` or `tree close ID --reason TEXT`")
	case "delete", "rm-tree":
		id, err := parseID()
		if err != nil {
			return err
		}
		res, err := Delete(ctx, c.API(), IDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) { capability.Success(w, "Deleted tree %d and its tasks", id) })
	case "dissolve":
		id, err := parseID()
		if err != nil {
			return err
		}
		res, err := Dissolve(ctx, c.API(), IDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) {
			capability.Success(w, "Dissolved tree %d: its tasks are standalone, the tree is archived", id)
		})
	}
	return capability.Missingf("tree %s: unknown", v)
}

func runTarget(ctx context.Context, c *capability.Command, parseID func() (int64, error)) error {
	var machine, harness, model, effort string
	c.Flags.StringVar(&machine, "machine", "", "machine id or label: each member keeps its harness there; auto lets Stage pick each member's machine when it starts")
	c.Flags.StringVar(&harness, "harness", "", "harness kind: each member keeps its machine")
	c.Flags.StringVar(&model, "model", "", "model id (\"\" = the harness default)")
	c.Flags.StringVar(&effort, "effort", "", "a value of the model's effort option (\"\" = the harness default)")
	id, err := parseID()
	if err != nil {
		return err
	}
	a := TargetArgs{
		ID: id, Harness: capability.IfGiven(c, "harness", harness),
		Model: capability.IfGiven(c, "model", model), Effort: capability.IfGiven(c, "effort", effort),
	}
	if c.Given("machine") && strings.EqualFold(strings.TrimSpace(machine), "auto") {
		a.AutoMachine = new(true)
	} else if c.Given("machine") {
		m, err := targetMachine(ctx, c.API(), machine)
		if err != nil {
			return err
		}
		a.MachineID = &m
	}
	if a.MachineID == nil && a.AutoMachine == nil && a.Harness == nil && a.Model == nil && a.Effort == nil {
		return capability.Usagef("tree target: want --machine, --harness, --model or --effort")
	}
	res, err := Target(ctx, c.API(), a)
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) { printTarget(w, res) })
}

// targetMachine resolves a --machine value: an id, else a label.
func targetMachine(ctx context.Context, api *capability.API, v string) (int64, error) {
	v = strings.TrimSpace(v)
	if id, err := capability.ParseID(v); err == nil {
		return id, nil
	}
	machines, err := api.Client.Machines(ctx)
	if err != nil {
		return 0, err
	}
	var found []int64
	for _, m := range machines {
		if strings.EqualFold(m.Label, v) {
			found = append(found, m.ID)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return 0, capability.Usagef("tree target: no machine %q (stage machine list)", v)
	}
	return 0, capability.Usagef("tree target: %d machines are labeled %q: pass its id", len(found), v)
}

func printRows(w io.Writer, res ListOut) {
	if len(res.Trees) == 0 {
		fmt.Fprintln(w, "no trees")
		return
	}
	capability.Table(w, "ID\tRUN BY\tTASKS\tLEVELS\tSTATES\tPROJECTS\tTITLE", func(tw io.Writer) {
		for _, t := range res.Trees {
			fmt.Fprintf(tw, "%d\t%s\t%d\t%d\t%s\t%s\t%s\n", t.ID, t.RunBy, t.Tasks, t.Levels, stateCounts(t.States),
				strings.Join(t.Projects, ","), t.Title)
		}
	})
}

// stateCounts is "running 1, ready 2" in lifecycle order.
func stateCounts(m map[string]int) string {
	var parts []string
	for _, k := range []string{"needs_input", "ready", "running", "launching", "blocked", "backlog", "done", "failed", "interrupted", "cancelled", "completed"} {
		if n := m[k]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", k, n))
		}
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, ", ")
}

// Print prints a tree's levels (roots first): each member's state, id,
// title, needs and readiness.
func Print(w io.Writer, t client.TreeDetail) {
	fmt.Fprintf(w, "tree %d  %s  (run by %s)  %d tasks, %d levels\n", t.ID, t.Title, t.RunBy, len(t.Tasks), len(t.Levels))
	capability.PrintStageLink(w, t.StageLink)
	if t.Review == contract.ReviewRequired {
		fmt.Fprintln(w, "review required: members' done reports wait for a person to complete them")
	}
	byID := make(map[int64]client.Task, len(t.Tasks))
	for _, m := range t.Tasks {
		byID[m.ID] = m
	}
	capability.Table(w, "  LEVEL\tID\tSTATE\tTITLE\tNEEDS\tREADINESS", func(tw io.Writer) {
		for lvl, ids := range t.Levels {
			for _, id := range ids {
				m, ok := byID[id]
				if !ok {
					continue
				}
				needs, ready := "-", "-"
				if len(m.Needs) > 0 {
					needs = capability.NeedLabels(m.Needs)
				}
				if m.Readiness != nil {
					ready = string(*m.Readiness)
				}
				state := string(m.State)
				if m.AgentRun != nil && m.AgentRun.Active {
					if m.AgentRun.Stale {
						state += " (agent, stale)"
					} else {
						state += " (agent)"
					}
				}
				fmt.Fprintf(tw, "  %d\t#%d\t%s\t%s\t%s\t%s\n", lvl, m.ID, state, m.Title, needs, ready)
			}
		}
	})
	if len(t.Levels) > 1 {
		fmt.Fprintln(w, capability.Dim("  Same LEVEL may run in parallel; a task starts once every NEED is completed."))
	}
}

func printStart(w io.Writer, res client.TreeStart) {
	if len(res.Started) == 0 && len(res.Errors) == 0 {
		capability.Warn(w, "No ready tasks")
	}
	for _, t := range res.Started {
		capability.Success(w, "Started #%d %s %s", t.ID, capability.Dim("["+string(t.State)+"]"), t.Title)
	}
	for _, e := range res.Errors {
		capability.Line(w, capability.ToneBad, "Failed #%d: %s", e.TaskID, e.Error)
	}
}

func printPause(w io.Writer, res client.TreePause, done string) {
	capability.Success(w, "%s tree %d %s", done, res.Tree.ID, res.Tree.Title)
	for _, t := range res.Tasks {
		capability.Success(w, "%s #%d %s %s", done, t.ID, capability.Dim("["+string(t.Status)+"]"), t.Title)
	}
	for _, e := range res.Errors {
		capability.Line(w, capability.ToneBad, "Failed #%d: %s", e.TaskID, e.Error)
	}
}

func printTarget(w io.Writer, res client.TreeTarget) {
	if len(res.Updated) == 0 && len(res.Unchanged) == 0 && len(res.Skipped) == 0 {
		capability.Warn(w, "No unstarted tasks")
	}
	for _, id := range res.Updated {
		capability.Success(w, "Updated #%d", id)
	}
	for _, id := range res.Unchanged {
		fmt.Fprintf(w, "%s Unchanged #%d\n", capability.Dim("-"), id)
	}
	for _, s := range res.Skipped {
		capability.Warn(w, "Skipped #%d (%s): %s", s.TaskID, s.Field, s.Reason)
	}
}
