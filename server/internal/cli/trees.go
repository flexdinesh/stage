package cli

import (
	"context"
	"io"
	"strings"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/client"
)

// treeMember parses a `tree new` member: ID or ID:NEED,NEED.
func treeMember(s string) (agenttools.TreeTaskArgs, error) {
	idPart, needPart, hasNeeds := strings.Cut(s, ":")
	id, err := parseID(strings.TrimPrefix(idPart, "#"))
	if err != nil {
		return agenttools.TreeTaskArgs{}, err
	}
	m := agenttools.TreeTaskArgs{ID: id}
	if hasNeeds {
		if m.Needs, err = parseIDs(csv(needPart)); err != nil {
			return agenttools.TreeTaskArgs{}, err
		}
	}
	return m, nil
}

func runTree(ctx context.Context, env Env, args []string) error {
	v, rest := verb(args, "ls")
	c := newCmd(env, "tree "+v)
	printTreeOut := func(res any) error { return c.out(res, func(w io.Writer) { printAnyTree(w, res) }) }
	switch v {
	case "journal", "notes": // notes: its name before Notes (ADR 0043)
		return runJournal(ctx, env, "tree", rest)
	case "ls", "list":
		var a agenttools.ListTreesArgs
		c.fs.BoolVar(&a.All, "all", false, "every tree (default: active)")
		c.fs.StringVar(&a.Status, "status", "", "active|done|archived|all (default active)")
		c.fs.StringVar(&a.Project, "project", "", "project")
		c.fs.StringVar(&a.CompletedFrom, "completed-from", "", "with active: also trees completed since (ISO date or datetime, UTC)")
		if err := c.parse(rest); err != nil {
			return err
		}
		res, err := c.ops().ListTrees(ctx, a)
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { printTreeRows(w, res) })
	case "next":
		return runTreeNext(ctx, c, rest)
	case "show", "get":
		var brief bool
		c.fs.BoolVar(&brief, "brief", false, "also print the agent brief: order, prompts and accepted results for running it yourself")
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		res, err := c.ops().GetTree(ctx, agenttools.GetTreeArgs{ID: id, Brief: brief})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { printTreeBrief(w, res) })
	case "new", "create":
		var a agenttools.CreateTreeArgs
		c.fs.StringVar(&a.Title, "title", "", "tree title")
		c.fs.StringVar(&a.RunBy, "run-by", "", "stage|agent (default stage): who runs its members")
		c.fs.StringVar(&a.Review, "review", "", "optional|required (default optional): required leaves members' done reports for a person to complete")
		if err := c.parse(rest); err != nil {
			return err
		}
		if strings.TrimSpace(a.Title) == "" || len(c.pos) == 0 {
			return Usagef("tree new: want --title and task ids (ID or ID:NEED,NEED)")
		}
		for _, p := range c.pos {
			m, err := treeMember(p)
			if err != nil {
				return err
			}
			a.Tasks = append(a.Tasks, m)
		}
		res, err := c.ops().CreateTree(ctx, a)
		if err != nil {
			return err
		}
		return printTreeOut(res)
	case "add":
		var needs string
		c.fs.StringVar(&needs, "needs", "", "task ids (tree members) it runs after, comma-separated; omitted: a parallel root (a member keeps its needs)")
		if err := c.parse(rest); err != nil {
			return err
		}
		if len(c.pos) != 2 {
			return Usagef("tree add: want TREE_ID TASK_ID")
		}
		tree, err := parseID(c.pos[0])
		if err != nil {
			return err
		}
		task, err := parseID(c.pos[1])
		if err != nil {
			return err
		}
		a := agenttools.AddToTreeArgs{TreeID: tree, TaskID: task}
		if c.set("needs") {
			ids, err := parseIDs(csv(needs))
			if err != nil {
				return err
			}
			a.Needs = append([]int64{}, ids...)
		}
		res, err := c.ops().AddToTree(ctx, a)
		if err != nil {
			return err
		}
		return printTreeOut(res)
	case "rm", "remove":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		res, err := c.ops().RemoveFromTree(ctx, agenttools.TaskIDArgs{TaskID: id})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { Success(w, "Removed task %d from tree %d", res.TaskID, res.TreeID) })
	case "edit", "update":
		var title, runBy, review string
		c.fs.StringVar(&title, "title", "", "tree title")
		c.fs.StringVar(&runBy, "run-by", "", "stage|agent: who runs its members")
		c.fs.StringVar(&review, "review", "", "optional|required")
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		a := agenttools.UpdateTreeArgs{ID: id, Title: strFlag(c, "title", title), RunBy: strFlag(c, "run-by", runBy), Review: strFlag(c, "review", review)}
		res, err := c.ops().UpdateTree(ctx, a)
		if err != nil {
			return err
		}
		return printTreeOut(res)
	case "start":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		res, err := c.ops().StartTree(ctx, agenttools.TreeIDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { printTreeStart(w, res) })
	case "pause":
		var now bool
		c.fs.BoolVar(&now, "now", false, "also interrupt its running tasks (resume continues them)")
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		a := agenttools.PauseTreeArgs{ID: id}
		if now {
			a.Running = "now"
		}
		res, err := c.ops().PauseTree(ctx, a)
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { printTreePause(w, res, "Paused") })
	case "resume":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		res, err := c.ops().ResumeTree(ctx, agenttools.TreeIDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { printTreePause(w, res, "Resumed") })
	case "target":
		var machine, harness, model, effort string
		c.fs.StringVar(&machine, "machine", "", "machine id or label: each member keeps its harness there; auto lets Stage pick each member's machine when it starts")
		c.fs.StringVar(&harness, "harness", "", "harness kind: each member keeps its machine")
		c.fs.StringVar(&model, "model", "", "model id (\"\" = the harness default)")
		c.fs.StringVar(&effort, "effort", "", "a value of the model's effort option (\"\" = the harness default)")
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		a := agenttools.SetTreeTargetArgs{ID: id, Harness: strFlag(c, "harness", harness), Model: strFlag(c, "model", model), Effort: strFlag(c, "effort", effort)}
		if c.set("machine") && strings.EqualFold(strings.TrimSpace(machine), "auto") {
			a.AutoMachine = new(true)
		} else if c.set("machine") {
			m, err := treeTargetMachine(ctx, c, machine)
			if err != nil {
				return err
			}
			a.MachineID = &m
		}
		if a.MachineID == nil && a.AutoMachine == nil && a.Harness == nil && a.Model == nil && a.Effort == nil {
			return Usagef("tree target: want --machine, --harness, --model or --effort")
		}
		res, err := c.ops().SetTreeTarget(ctx, a)
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { printTreeTarget(w, res) })
	case "complete", "close":
		var reason, requestID string
		c.fs.StringVar(&reason, "reason", "", "why (required to close)")
		c.fs.StringVar(&requestID, "request-id", "", "idempotency key")
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		a := agenttools.FinishTreeArgs{ID: id, Reason: reason, RequestID: requestID}
		var res client.TreeDetail
		if v == "complete" {
			res, err = c.ops().CompleteTree(ctx, a)
		} else {
			res, err = c.ops().CloseTree(ctx, a)
		}
		if err != nil {
			return err
		}
		return printTreeOut(res)
	case "reopen":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		res, err := c.ops().ReopenTree(ctx, agenttools.TreeIDArgs{ID: id})
		if err != nil {
			return err
		}
		return printTreeOut(res)
	case "archive":
		var undo bool
		c.fs.BoolVar(&undo, "undo", false, "unarchive")
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		archived := !undo
		res, err := c.ops().UpdateTree(ctx, agenttools.UpdateTreeArgs{ID: id, Archived: &archived})
		if err != nil {
			return err
		}
		return printTreeOut(res)
	case "done":
		return Usagef("tree done was removed: finish a tree with `tree complete ID` or `tree close ID --reason TEXT`")
	case "rm-tree":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		res, err := c.ops().DeleteTree(ctx, agenttools.TreeIDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { Success(w, "Deleted tree %d and its tasks", id) })
	case "dissolve":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		res, err := c.ops().DissolveTree(ctx, agenttools.TreeIDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { Success(w, "Dissolved tree %d: its tasks are standalone, the tree is archived", id) })
	}
	return missingf("tree %s: unknown", v)
}

// treeTargetMachine resolves a --machine value: an id, else a label.
func treeTargetMachine(ctx context.Context, c *cmd, v string) (int64, error) {
	v = strings.TrimSpace(v)
	if id, err := parseID(v); err == nil {
		return id, nil
	}
	res, err := c.ops().ListMachines(ctx, struct{}{})
	if err != nil {
		return 0, err
	}
	var found []int64
	for _, m := range res.Machines {
		if strings.EqualFold(m.Label, v) {
			found = append(found, m.ID)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return 0, Usagef("tree target: no machine %q (stage machine ls)", v)
	}
	return 0, Usagef("tree target: %d machines are labeled %q: pass its id", len(found), v)
}
