package task

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/capability/runconfig"
)

func (c command) list(ctx context.Context) error {
	var a ListArgs
	origin := c.SessionFlags("origin")
	var states string
	var schedule int64
	c.Flags.StringVar(&a.Project, "project", "", "project")
	c.Flags.Int64Var(&schedule, "schedule", 0, "only tasks this schedule spawned")
	c.Flags.StringVar(&states, "state", "", "states")
	c.Flags.StringVar(&a.Query, "q", "", "search")
	c.Flags.StringVar(&a.From, "from", "", "created at or after (ISO date or datetime, UTC)")
	c.Flags.StringVar(&a.To, "to", "", "created before (ISO date or datetime, UTC)")
	c.Flags.StringVar(&a.CompletedFrom, "completed-from", "", "completed (accepted) at or after (ISO date or datetime, UTC)")
	c.Flags.StringVar(&a.Finished, "finished", "", "false (default: work left, not archived) | true (completed or closed) | all")
	c.Flags.StringVar(&a.Readiness, "readiness", "", "ready|blocked: backlog tasks with this readiness")
	c.Flags.IntVar(&a.Limit, "limit", 50, "max rows")
	_, err := c.Parse(c.args)
	if err != nil {
		return err
	}
	if a.OriginSession, err = origin(); err != nil {
		return err
	}
	a.States = capability.CSV(states)
	a.ScheduleID = capability.IfGiven(c.Command, "schedule", schedule)
	res, err := List(ctx, c.API(), a)
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) { printRows(w, res) })
}

func (c command) show(ctx context.Context) error {
	var a ShowArgs
	c.Flags.BoolVar(&a.Brief, "brief", false, "also print the pickup brief: prompt, accepted handoffs and how to claim or report it from its state")
	var err error
	if a.ID, err = c.parseID(); err != nil {
		return err
	}
	res, err := Show(ctx, c.API(), a)
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) {
		PrintDetail(w, res)
		if res.Brief != "" {
			fmt.Fprintln(w)
			fmt.Fprintln(w, res.Brief)
		}
	})
}

// removedStartFlags rejects the one-shot start flags removed with ADR 0020.
func (c command) removedStartFlags() {
	for _, name := range []string{"start-at", "tz"} {
		c.Flags.Func(name, "removed", func(string) error {
			return fmt.Errorf("--%s was removed: tasks have no one-shot start; start the task, or use schedule add for recurring work", name)
		})
	}
}

func (c command) create(ctx context.Context) error {
	var a CreateArgs
	var f runconfig.Flags
	var needs string
	var tree int64
	var shared bool
	caller := c.callerFlags()
	reporter := c.ReporterFlags()
	f.Register(c.Command)
	c.Flags.StringVar(&needs, "needs", "", "task ids this task runs after (comma-separated; joins their tree): eligible once all needs are completed in Stage")
	c.Flags.Int64Var(&tree, "tree", 0, "join this tree (a parallel root unless --needs)")
	c.Flags.StringVar(&a.RunBy, "run-by", "", "stage (default)|agent; standalone tasks only (a tree member follows its tree: tree edit --run-by)")
	runconfig.RemovedWorkspaceFlags(c.Command, "base-task")
	c.removedStartFlags()
	c.Flags.StringVar(&a.InitialNote, "initial-note", "", "initial journal note")
	c.Flags.BoolVar(&a.Start, "start", false, "start now")
	c.Flags.BoolVar(&a.AutoMachine, "auto", false, "Stage picks the machine when it starts; --connection and --workspace-id give its harness, model and project")
	c.Flags.BoolVar(&a.Claim, "claim", false, "create it and claim it for yourself: running, no launch; prints its brief")
	c.Flags.BoolVar(&shared, "shared", false, "with --claim: share the claim (default: exclusive to your session)")
	c.Flags.StringVar(&a.Review, "review", "", "inherit (default: the tree's, else optional)|optional|required: required leaves an agent's done report for a person to complete")
	_, err := c.Parse(c.args)
	if err != nil {
		return err
	}
	if a.Args, err = f.Create(c.Command); err != nil {
		return err
	}
	if a.Needs, err = capability.ParseIDs(capability.CSV(needs)); err != nil {
		return err
	}
	if a.CallerArgs, err = caller(); err != nil {
		return err
	}
	a.TreeID = capability.IfGiven(c.Command, "tree", tree)
	a.Reporter = reporter()
	if !a.Claim {
		if shared {
			return capability.Usagef("task %s: --shared applies with --claim", c.verb)
		}
		if a.Reporter != nil {
			return capability.Usagef("task %s: --as, --harness and --session-url apply with --claim", c.verb)
		}
		return c.printTask(Create(ctx, c.API(), a))
	}
	a.Exclusive = new(!shared)
	res, err := CreateClaimed(ctx, c.API(), a)
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) {
		capability.Success(w, "Created and claimed task %d", res.Task.ID)
		capability.PrintStageLink(w, res.Task.StageLink)
		fmt.Fprintln(w, res.Brief)
	})
}

func (c command) edit(ctx context.Context) error {
	var f runconfig.Flags
	var runBy, review string
	var auto bool
	f.Register(c.Command)
	c.removedStartFlags()
	c.Flags.BoolVar(&auto, "auto", false, "Stage picks the machine when it starts (--auto=false pins it to its connection)")
	c.Flags.StringVar(&runBy, "run-by", "", "stage|agent; standalone backlog task only")
	c.Flags.StringVar(&review, "review", "", "optional|required|inherit (any state)")
	runconfig.RemovedWorkspaceFlags(c.Command, "base-task")
	id, err := c.parseID()
	if err != nil {
		return err
	}
	e, err := f.Edit(c.Command, id)
	if err != nil {
		return err
	}
	return c.printTask(Edit(ctx, c.API(), EditArgs{
		Edit: e, AutoMachine: capability.IfGiven(c.Command, "auto", auto),
		RunBy: capability.IfGiven(c.Command, "run-by", runBy), Review: capability.IfGiven(c.Command, "review", review),
	}))
}

func (c command) needs(ctx context.Context) error {
	pos, err := c.Parse(c.args)
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return capability.Usagef("task needs: want a task id, then the ids it needs (none clears them)")
	}
	var a NeedsArgs
	if a.TaskID, err = capability.ParseID(pos[0]); err != nil {
		return err
	}
	if a.Needs, err = capability.ParseIDs(capability.CSV(strings.Join(pos[1:], ","))); err != nil {
		return err
	}
	return c.printTask(Needs(ctx, c.API(), a))
}

func (c command) archive(ctx context.Context) error {
	var undo bool
	c.Flags.BoolVar(&undo, "undo", false, "unarchive")
	id, err := c.parseID()
	if err != nil {
		return err
	}
	return c.printTask(Archive(ctx, c.API(), ArchiveArgs{ID: id, Archived: new(!undo)}))
}

func (c command) delete(ctx context.Context) error {
	id, err := c.parseID()
	if err != nil {
		return err
	}
	res, err := Delete(ctx, c.API(), IDArgs{ID: id})
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) { capability.Success(w, "Deleted task %d", id) })
}

func (c command) deleteAttachment(ctx context.Context) error {
	id, err := c.parseID()
	if err != nil {
		return err
	}
	res, err := DeleteAttachment(ctx, c.API(), AttachmentArgs{ID: id})
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) { capability.Success(w, "Deleted attachment %d", id) })
}
