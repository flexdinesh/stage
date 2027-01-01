package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// list is a repeatable string flag.
type list []string

func (l *list) String() string { return strings.Join(*l, ",") }
func (l *list) Set(v string) error {
	*l = append(*l, v)
	return nil
}

// csv splits comma-separated values.
func csv(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// configFlags are the task configuration flags (task add/edit, schedule
// add/edit).
type configFlags struct {
	connection                         int64
	workspace                          string
	executionConfig                    *agenttools.ConfigInput
	project, title, prompt, promptFile string
	images                             list
	clearConfig                        bool // --execution-config null (edit only)
	noConnection                       bool // --no-connection (edit only)
}

// removedConfigFlags are the T3 model flags removed with API v8.
var removedConfigFlags = []string{"provider", "model", "effort", "option", "runtime", "mode"}

// removedWorkspaceFlags are the Stage worktree flags removed with API v8:
// a worktree, its base ref and branch are harness launch options.
var removedWorkspaceFlags = []string{"workspace", "base-ref", "branch", "base", "base-task"}

// removeWorkspaceFlags registers names as flags that fail naming the
// replacement.
func removeWorkspaceFlags(c *cmd, names ...string) {
	for _, name := range names {
		c.fs.Func(name, "removed", func(string) error {
			return fmt.Errorf("--%s was removed; set the harness's launch options (worktree, baseRef, branch where it declares them) in --execution-config; models ls --connection ID shows them", name)
		})
	}
}

// removeStartFlags rejects the one-shot start flags removed with ADR 0020.
func removeStartFlags(c *cmd) {
	for _, name := range []string{"start-at", "tz"} {
		c.fs.Func(name, "removed", func(string) error {
			return fmt.Errorf("--%s was removed: tasks have no one-shot start; start the task, or use schedule add for recurring work", name)
		})
	}
}

func (f *configFlags) configInputFlag(c *cmd) {
	c.fs.Func("execution-config", "harness configuration as JSON (null clears it on edit)", func(raw string) error {
		if strings.TrimSpace(raw) == "null" {
			f.executionConfig, f.clearConfig = nil, true
			return nil
		}
		var cfg agenttools.ConfigInput
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&cfg); err != nil {
			return err
		}
		if !json.Valid([]byte(raw)) {
			return fmt.Errorf("expected one configuration object")
		}
		f.executionConfig, f.clearConfig = &cfg, false
		return nil
	})
}
func (f *configFlags) register(c *cmd) {
	f.configInputFlag(c)
	c.fs.Int64Var(&f.connection, "connection", 0, "destination connection ID (omit to plan backlog with no harness)")
	c.fs.StringVar(&f.workspace, "workspace-id", "", "exact workspace ID from projects ls (empty clears it on edit)")
	c.fs.BoolVar(&f.noConnection, "no-connection", false, "edit: remove the harness, its workspace and execution config (a schedule must be paused)")
	retireDestinationFlag(c, "binding")
	c.fs.StringVar(&f.project, "project", "", "project id or title")
	c.fs.StringVar(&f.title, "title", "", "title")
	c.fs.StringVar(&f.prompt, "prompt", "", "prompt text (- = stdin)")
	c.fs.StringVar(&f.promptFile, "prompt-file", "", "read the prompt from a file")
	c.fs.Var(&f.images, "image", "image file (repeatable; on edit, added to the current images)")
	removeWorkspaceFlags(c, removedWorkspaceFlags[:4]...)
	for _, name := range removedConfigFlags {
		c.fs.Func(name, "removed", func(string) error {
			return fmt.Errorf("--%s was removed; use --connection ID --execution-config JSON", name)
		})
	}
}

// readPrompt resolves --prompt (- = stdin) and --prompt-file.
func (f *configFlags) readPrompt(c *cmd) (string, bool, error) {
	switch {
	case c.set("prompt-file"):
		b, err := os.ReadFile(f.promptFile)
		return string(b), true, err
	case c.set("prompt") && f.prompt == "-":
		b, err := io.ReadAll(c.env.Stdin)
		return string(b), true, err
	case c.set("prompt"):
		return f.prompt, true, nil
	}
	return "", false, nil
}

func (f *configFlags) create(c *cmd) (agenttools.ConfigArgs, error) {
	prompt, _, err := f.readPrompt(c)
	if err != nil {
		return agenttools.ConfigArgs{}, err
	}
	if strings.TrimSpace(f.title) == "" {
		return agenttools.ConfigArgs{}, Usagef("--title is required")
	}
	if f.noConnection {
		return agenttools.ConfigArgs{}, Usagef("--no-connection removes a harness on edit; omit --connection here to plan with no harness")
	}
	if f.clearConfig {
		return agenttools.ConfigArgs{}, Usagef("--execution-config null clears a configuration on edit; omit it here for the defaults")
	}
	if c.set("workspace-id") && f.workspace == "" {
		return agenttools.ConfigArgs{}, Usagef("--workspace-id requires a workspace ID from projects ls")
	}
	return agenttools.ConfigArgs{
		ConnectionID: f.connection, WorkspaceID: strFlag(c, "workspace-id", f.workspace), ExecutionConfig: f.executionConfig, Project: f.project, Title: f.title, Prompt: prompt,
		ImagePaths: f.images,
	}, nil
}

func strFlag(c *cmd, name, v string) *string {
	if !c.set(name) {
		return nil
	}
	return &v
}

func (f *configFlags) update(c *cmd, id int64) (agenttools.UpdateArgs, error) {
	prompt, promptSet, err := f.readPrompt(c)
	if err != nil {
		return agenttools.UpdateArgs{}, err
	}
	if f.noConnection && c.set("connection") {
		return agenttools.UpdateArgs{}, Usagef("choose --connection or --no-connection")
	}
	a := agenttools.UpdateArgs{
		ID: id, Project: strFlag(c, "project", f.project), Title: strFlag(c, "title", f.title),
		ImagePaths: f.images,
	}
	switch {
	case f.noConnection:
		a.ConnectionID = contract.Optional[int64]{Set: true, Null: true}
	case c.set("connection"):
		a.ConnectionID = contract.Optional[int64]{Set: true, V: f.connection}
	}
	if f.clearConfig {
		a.ExecutionConfig = contract.Optional[agenttools.ConfigInput]{Set: true, Null: true}
	} else if f.executionConfig != nil {
		a.ExecutionConfig = contract.Optional[agenttools.ConfigInput]{Set: true, V: *f.executionConfig}
	}
	if c.set("workspace-id") {
		a.WorkspaceID = contract.Optional[string]{Set: true, Null: f.workspace == "", V: f.workspace}
	}
	if promptSet {
		a.Prompt = &prompt
	}
	return a, nil
}

func parseID(s string) (int64, error) {
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id <= 0 {
		return 0, Usagef("invalid id %q", s)
	}
	return id, nil
}

// oneID parses exactly one positional id.
func (c *cmd) oneID() (int64, error) {
	if len(c.pos) != 1 {
		return 0, Usagef("%s: want one id", c.fs.Name())
	}
	return parseID(c.pos[0])
}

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
	removeWorkspaceFlags(c, "base-task")
	removeStartFlags(c)
}

// needIDs parses --needs.
func (w *waitFlags) needIDs() ([]int64, error) { return parseIDs(csv(w.needs)) }

// parseIDs parses task ids.
func parseIDs(ss []string) ([]int64, error) {
	var ids []int64
	for _, p := range ss {
		id, err := parseID(strings.TrimPrefix(p, "#"))
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// int64Flag is v when flag name was given, else nil.
func int64Flag(c *cmd, name string, v int64) *int64 {
	if !c.set(name) {
		return nil
	}
	return &v
}

func runTask(ctx context.Context, env Env, args []string) error {
	v, rest := verb(args, "ls")
	c := newCmd(env, "task "+v)
	o := func() *agenttools.Ops { return c.ops() }
	printTask := func(t any) error { return c.out(t, func(w io.Writer) { printAnyTask(w, t) }) }
	switch v {
	case "request-secret", "run-with-secret", "secret-status":
		return runSecret(ctx, c, v, rest)
	case "journal", "notes": // notes: its name before Notes (ADR 0043)
		return runJournal(ctx, env, "task", rest)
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
		var f configFlags
		var wf waitFlags
		var initialNote, review string
		var start, claim, shared, auto bool
		var rf reporterFlags
		f.register(c)
		wf.register(c)
		rf.register(c)
		c.fs.StringVar(&initialNote, "initial-note", "", "initial journal note")
		c.fs.BoolVar(&start, "start", false, "start now")
		c.fs.BoolVar(&auto, "auto", false, "Stage picks the machine when it starts; --connection and --workspace-id give its harness, model and project")
		c.fs.BoolVar(&claim, "claim", false, "create it and claim it for yourself: running, no launch; prints its brief")
		c.fs.BoolVar(&shared, "shared", false, "with --claim: share the claim (default: exclusive to your session)")
		c.fs.StringVar(&review, "review", "", "inherit (default: the tree's, else optional)|optional|required: required leaves an agent's done report for a person to complete")
		if err := c.parse(rest); err != nil {
			return err
		}
		cfg, err := f.create(c)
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
			ConfigArgs: cfg, Start: start, Claim: claim, AutoMachine: auto, InitialNote: initialNote, Review: review,
			WaitArgs: agenttools.WaitArgs{
				TreeID: int64Flag(c, "tree", wf.tree), Needs: needs,
				RunBy: wf.runBy,
			},
		}
		if shared && !claim {
			return Usagef("task add: --shared applies with --claim")
		}
		if rf.arg(c) != nil && !claim {
			return Usagef("task add: --as, --harness and --session-url apply with --claim")
		}
		if claim {
			args.Exclusive = new(!shared)
			args.Reporter = rf.arg(c)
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
		var f configFlags
		var runBy, review string
		var auto bool
		f.register(c)
		removeStartFlags(c)
		c.fs.BoolVar(&auto, "auto", false, "Stage picks the machine when it starts (--auto=false pins it to its connection)")
		c.fs.StringVar(&runBy, "run-by", "", "stage|agent; standalone backlog task only")
		c.fs.StringVar(&review, "review", "", "optional|required|inherit (any state)")
		removeWorkspaceFlags(c, "base-task")
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		u, err := f.update(c, id)
		if err != nil {
			return err
		}
		a := agenttools.UpdateTaskArgs{
			UpdateArgs: u,
			RunBy:      strFlag(c, "run-by", runBy),
			Review:     strFlag(c, "review", review),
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
		a := agenttools.WaitTaskArgs{ID: id, Until: csv(until), TimeoutSeconds: int(timeout.Seconds()), Question: question}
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
	case "claim", "attach", "complete", "close", "fail", "release", "ask", "details", "discard-run":
		return runTaskAgentRun(ctx, c, v, rest)
	}
	return missingf("task %s: unknown", v)
}

// wrap adapts a typed op for dispatch tables.
func wrap[In, Out any](op func(context.Context, In) (Out, error)) func(context.Context, In) (any, error) {
	return func(ctx context.Context, in In) (any, error) { return op(ctx, in) }
}

func runSchedule(ctx context.Context, env Env, args []string) error {
	v, rest := verb(args, "ls")
	c := newCmd(env, "schedule "+v)
	printSchedule := func(s any) error { return c.out(s, func(w io.Writer) { printAnySchedule(w, s) }) }
	switch v {
	case "ls", "list":
		var a agenttools.ListSchedulesArgs
		c.fs.StringVar(&a.Project, "project", "", "project")
		c.fs.StringVar(&a.DueWithin, "due-within", "", "only unpaused schedules firing within this Go duration (e.g. 24h)")
		if err := c.parse(rest); err != nil {
			return err
		}
		res, err := c.ops().ListSchedules(ctx, a)
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { printSchedules(w, res.Schedules) })
	case "show", "get":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		res, err := c.ops().GetSchedule(ctx, agenttools.IDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { printScheduleDetail(w, res) })
	case "add", "create", "new":
		caller := c.sessionFlags("caller")
		var f configFlags
		var a agenttools.CreateScheduleArgs
		f.register(c)
		c.fs.StringVar(&a.Notes, "notes", "", "note template for spawned tasks")
		c.fs.StringVar(&a.Cron, "cron", "", "cron")
		c.fs.StringVar(&a.Tz, "tz", "", "zone")
		c.fs.BoolVar(&a.Paused, "paused", false, "create paused")
		c.fs.StringVar(&a.RunBy, "run-by", "", "stage (default: each run launches on --connection/--workspace)|agent (each run is a ready task for an agent to claim; no connection needed)")
		if err := c.parse(rest); err != nil {
			return err
		}
		cfg, err := f.create(c)
		if err != nil {
			return err
		}
		a.CallerSession, err = caller()
		if err != nil {
			return err
		}
		a.ConfigArgs = cfg
		res, err := c.ops().CreateSchedule(ctx, a)
		if err != nil {
			return err
		}
		return printSchedule(res)
	case "edit", "update":
		var f configFlags
		var cron, tz, notes, runBy string
		f.register(c)
		c.fs.StringVar(&notes, "notes", "", "note template for spawned tasks")
		c.fs.StringVar(&cron, "cron", "", "cron")
		c.fs.StringVar(&tz, "tz", "", "zone")
		c.fs.StringVar(&runBy, "run-by", "", "stage|agent: who runs the tasks it spawns")
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		u, err := f.update(c, id)
		if err != nil {
			return err
		}
		res, err := c.ops().UpdateSchedule(ctx, agenttools.UpdateScheduleArgs{UpdateArgs: u, Notes: strFlag(c, "notes", notes), Cron: strFlag(c, "cron", cron), Tz: strFlag(c, "tz", tz), RunBy: strFlag(c, "run-by", runBy)})
		if err != nil {
			return err
		}
		return printSchedule(res)
	case "pause", "resume":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		paused := v == "pause"
		res, err := c.ops().UpdateSchedule(ctx, agenttools.UpdateScheduleArgs{UpdateArgs: agenttools.UpdateArgs{ID: id}, Paused: &paused})
		if err != nil {
			return err
		}
		return printSchedule(res)
	case "rm", "delete":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		res, err := c.ops().DeleteSchedule(ctx, agenttools.IDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { Success(w, "Deleted schedule %d", id) })
	case "run":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		res, err := c.ops().RunSchedule(ctx, agenttools.IDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) {
			if res.RunBy == contract.RunByAgent && res.State == contract.StateBacklog {
				Success(w, "Task #%d is ready for an agent to claim (task claim %d)", res.ID, res.ID)
			}
			printAnyTask(w, res)
		})
	case "preview":
		var a agenttools.PreviewArgs
		c.fs.StringVar(&a.Cron, "cron", "", "cron")
		c.fs.StringVar(&a.Tz, "tz", "", "zone")
		if err := c.parse(rest); err != nil {
			return err
		}
		res, err := c.ops().PreviewSchedule(ctx, a)
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) {
			for _, t := range res.Next {
				fmt.Fprintln(w, t.Format(time.RFC3339))
			}
		})
	}
	return missingf("schedule %s: unknown", v)
}
