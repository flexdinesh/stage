package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/capabilities/ask"
	"github.com/flexdinesh/stage/server/internal/capabilities/secret"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/capability/runconfig"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// list is a repeatable string flag.
type list []string

func (l *list) String() string { return strings.Join(*l, ",") }
func (l *list) Set(v string) error {
	*l = append(*l, v)
	return nil
}

// removeStartFlags rejects the one-shot start flags removed with ADR 0020.
func removeStartFlags(c *cmd) {
	for _, name := range []string{"start-at", "tz"} {
		c.fs.Func(name, "removed", func(string) error {
			return fmt.Errorf("--%s was removed: tasks have no one-shot start; start the task, or use schedule add for recurring work", name)
		})
	}
}

func strFlag(c *cmd, name, v string) *string { return capability.IfGiven(c.Command, name, v) }

// oneID parses exactly one positional id.
func (c *cmd) oneID() (int64, error) { return c.OneID(c.pos) }

// waitFlags are the tree, needs and start flags of task add.
type waitFlags struct {
	needs string
	tree  int64
	runBy string
}

func (w *waitFlags) register(c *cmd) {
	c.fs.StringVar(&w.needs, "needs", "", "task ids this task runs after (comma-separated; joins their tree): eligible once all needs are completed in Stage")
	c.fs.Int64Var(&w.tree, "tree", 0, "join this tree (a parallel root unless --needs)")
	c.fs.StringVar(&w.runBy, "run-by", "", "stage (default)|agent; standalone tasks only (a tree member follows its tree: tree edit --run-by)")
	runconfig.RemovedWorkspaceFlags(c.Command, "base-task")
	removeStartFlags(c)
}

// needIDs parses --needs.
func (w *waitFlags) needIDs() ([]int64, error) { return parseIDs(csv(w.needs)) }

// int64Flag is v when flag name was given, else nil.
func int64Flag(c *cmd, name string, v int64) *int64 { return capability.IfGiven(c.Command, name, v) }

func runTask(ctx context.Context, env Env, args []string) error {
	v, rest := verb(args, "ls")
	c := newCmd(env, "task "+v)
	o := func() *agenttools.Ops { return c.ops() }
	printTask := func(t any) error { return c.out(t, func(w io.Writer) { printAnyTask(w, t) }) }
	switch v {
	case "request-secret", "run-with-secret", "secret-status":
		return secret.RunTask(ctx, c.Command, v, rest)
	case "journal", "notes": // notes: its name before Notes (ADR 0043)
		return runJournal(ctx, env, "task", rest)
	case "ask":
		return ask.RunTask(ctx, func(name string) *capability.Command { return newCmd(env, name).Command }, rest)
	case "ls", "list":
		var a agenttools.ListTasksArgs
		origin := c.sessionFlags("origin")
		var states string
		var schedule int64
		c.fs.StringVar(&a.Project, "project", "", "project")
		c.fs.Int64Var(&schedule, "schedule", 0, "only tasks this schedule spawned")
		c.fs.StringVar(&states, "state", "", "states")
		c.fs.StringVar(&a.Query, "q", "", "search")
		c.fs.StringVar(&a.From, "from", "", "created at or after (ISO date or datetime, UTC)")
		c.fs.StringVar(&a.To, "to", "", "created before (ISO date or datetime, UTC)")
		c.fs.StringVar(&a.CompletedFrom, "completed-from", "", "completed (accepted) at or after (ISO date or datetime, UTC)")
		c.fs.StringVar(&a.Finished, "finished", "", "false (default: work left, not archived) | true (completed or closed) | all")
		c.fs.StringVar(&a.Readiness, "readiness", "", "ready|blocked: backlog tasks with this readiness")
		c.fs.IntVar(&a.Limit, "limit", 50, "max rows")
		if err := c.parse(rest); err != nil {
			return err
		}
		var err error
		a.OriginSession, err = origin()
		if err != nil {
			return err
		}
		a.States = csv(states)
		a.ScheduleID = int64Flag(c, "schedule", schedule)
		res, err := o().ListTasks(ctx, a)
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { printTaskRows(w, res) })
	case "show", "get":
		var brief bool
		c.fs.BoolVar(&brief, "brief", false, "also print the pickup brief: prompt, accepted handoffs and how to claim or report it from its state")
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		res, err := o().GetTask(ctx, agenttools.GetTaskArgs{ID: id, Brief: brief})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) {
			printTaskDetail(w, res)
			if res.Brief != "" {
				fmt.Fprintln(w)
				fmt.Fprintln(w, res.Brief)
			}
		})
	case "add", "create", "new":
		caller := c.sessionFlags("caller")
		var f runconfig.Flags
		var wf waitFlags
		var initialNote, review string
		var start, claim, shared, auto bool
		reporter := c.ReporterFlags()
		f.Register(c.Command)
		wf.register(c)
		c.fs.StringVar(&initialNote, "initial-note", "", "initial journal note")
		c.fs.BoolVar(&start, "start", false, "start now")
		c.fs.BoolVar(&auto, "auto", false, "Stage picks the machine when it starts; --connection and --workspace-id give its harness, model and project")
		c.fs.BoolVar(&claim, "claim", false, "create it and claim it for yourself: running, no launch; prints its brief")
		c.fs.BoolVar(&shared, "shared", false, "with --claim: share the claim (default: exclusive to your session)")
		c.fs.StringVar(&review, "review", "", "inherit (default: the tree's, else optional)|optional|required: required leaves an agent's done report for a person to complete")
		if err := c.parse(rest); err != nil {
			return err
		}
		cfg, err := f.Create(c.Command)
		if err != nil {
			return err
		}
		needs, err := wf.needIDs()
		if err != nil {
			return err
		}
		ref, err := caller()
		if err != nil {
			return err
		}
		args := agenttools.CreateTaskArgs{
			CallerArgs: agenttools.CallerArgs{CallerSession: ref},
			Args:       cfg, Start: start, Claim: claim, AutoMachine: auto, InitialNote: initialNote, Review: review,
			WaitArgs: agenttools.WaitArgs{
				TreeID: int64Flag(c, "tree", wf.tree), Needs: needs,
				RunBy: wf.runBy,
			},
		}
		if shared && !claim {
			return Usagef("task add: --shared applies with --claim")
		}
		if reporter() != nil && !claim {
			return Usagef("task add: --as, --harness and --session-url apply with --claim")
		}
		if claim {
			args.Exclusive = new(!shared)
			args.Reporter = reporter()
			res, err := o().CreateClaimedTask(ctx, args)
			if err != nil {
				return err
			}
			return c.out(res, func(w io.Writer) {
				Success(w, "Created and claimed task %d", res.Task.ID)
				printStageLink(w, res.Task.StageLink)
				fmt.Fprintln(w, res.Brief)
			})
		}
		res, err := o().CreateTask(ctx, args)
		if err != nil {
			return err
		}
		return printTask(res)
	case "edit", "update":
		var f runconfig.Flags
		var runBy, review string
		var auto bool
		f.Register(c.Command)
		removeStartFlags(c)
		c.fs.BoolVar(&auto, "auto", false, "Stage picks the machine when it starts (--auto=false pins it to its connection)")
		c.fs.StringVar(&runBy, "run-by", "", "stage|agent; standalone backlog task only")
		c.fs.StringVar(&review, "review", "", "optional|required|inherit (any state)")
		runconfig.RemovedWorkspaceFlags(c.Command, "base-task")
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		u, err := f.Edit(c.Command, id)
		if err != nil {
			return err
		}
		a := agenttools.UpdateTaskArgs{
			Edit:   u,
			RunBy:  strFlag(c, "run-by", runBy),
			Review: strFlag(c, "review", review),
		}
		if c.set("auto") {
			a.AutoMachine = &auto
		}
		res, err := o().UpdateTask(ctx, a)
		if err != nil {
			return err
		}
		return printTask(res)
	case "needs":
		if err := c.parse(rest); err != nil {
			return err
		}
		if len(c.pos) == 0 {
			return Usagef("task needs: want a task id, then the ids it needs (none clears them)")
		}
		id, err := parseID(c.pos[0])
		if err != nil {
			return err
		}
		var parts []string
		for _, p := range c.pos[1:] {
			parts = append(parts, csv(p)...)
		}
		needs, err := parseIDs(parts)
		if err != nil {
			return err
		}
		res, err := o().SetNeeds(ctx, agenttools.SetNeedsArgs{TaskID: id, Needs: needs})
		if err != nil {
			return err
		}
		return printTask(res)
	case "rm", "delete":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		res, err := o().DeleteTask(ctx, agenttools.IDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { Success(w, "Deleted task %d", id) })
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
		res, err := o().ArchiveTask(ctx, agenttools.ArchiveTaskArgs{ID: id, Archived: &archived})
		if err != nil {
			return err
		}
		return printTask(res)
	case "pause":
		var now bool
		c.fs.BoolVar(&now, "now", false, "interrupt the agent instead of waiting for its turn to end")
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		a := agenttools.PauseTaskArgs{ID: id, When: contract.PauseTurn}
		if now {
			a.When = contract.PauseNow
		}
		res, err := o().PauseTask(ctx, a)
		if err != nil {
			return err
		}
		return printTask(res)
	case "start", "stop", "resume", "dup", "duplicate":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		ops := o()
		fn := map[string]func(context.Context, agenttools.IDArgs) (any, error){
			"start":     wrap(ops.StartTask),
			"stop":      wrap(ops.StopTask),
			"resume":    wrap(ops.ResumeTask),
			"dup":       wrap(ops.DuplicateTask),
			"duplicate": wrap(ops.DuplicateTask),
		}[v]
		res, err := fn(ctx, agenttools.IDArgs{ID: id})
		if err != nil {
			return err
		}
		return printTask(res)
	case "wait":
		var until string
		var timeout time.Duration
		var question, messageAfter int64
		c.fs.StringVar(&until, "until", "", "comma-separated states (default: needs_input,done,failed,interrupted,cancelled)")
		c.fs.DurationVar(&timeout, "timeout", 10*time.Minute, "timeout")
		c.fs.Int64Var(&question, "question", 0, "agent-run: also return once this question is answered or withdrawn")
		c.fs.Int64Var(&messageAfter, "message-after", 0, "agent-run: also return once the user leaves a message newer than this entry id")
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		a := capability.WaitTaskArgs{ID: id, Until: csv(until), TimeoutSeconds: int(timeout.Seconds()), Question: question}
		if c.set("message-after") {
			a.MessageAfter = &messageAfter
		}
		res, err := o().WaitTask(ctx, a)
		if err != nil {
			return err
		}
		if err := c.out(res, func(w io.Writer) {
			printAnyTask(w, res.Task)
			if res.Question != nil {
				printQuestion(w, *res.Question)
			}
			printMessages(w, res.Messages)
			if res.TimedOut {
				Warn(w, "Timed out")
			}
		}); err != nil {
			return err
		}
		if res.TimedOut {
			return errTimeout
		}
		return nil
	case "preview", "done":
		return Usagef("task %s was removed: report your work with `task complete ID --summary TEXT`, which completes it; people complete tasks in the app", v)
	case "respond", "send":
		return Usagef("task %s was removed: the user answers and messages sessions in Stage or the harness; read them with `task requests|activity|queue ID`", v)
	case "reopen", "requests", "activity", "queue":
		return runTaskWork(ctx, c, v, rest)
	case "claim", "attach", "complete", "close", "fail", "release", "details", "discard-run":
		return runTaskAgentRun(ctx, c, v, rest)
	}
	return missingf("task %s: unknown", v)
}

// wrap adapts a typed op for dispatch tables.
func wrap[In, Out any](op func(context.Context, In) (Out, error)) func(context.Context, In) (any, error) {
	return func(ctx context.Context, in In) (any, error) { return op(ctx, in) }
}
