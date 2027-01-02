package cli

import (
	"context"
	"io"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/capabilities/ask"
	"github.com/flexdinesh/stage/server/internal/capabilities/secret"
	"github.com/flexdinesh/stage/server/internal/capabilities/task"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// list is a repeatable string flag.
type list []string

func (l *list) String() string { return strings.Join(*l, ",") }
func (l *list) Set(v string) error {
	*l = append(*l, v)
	return nil
}

// oneID parses exactly one positional id.
func (c *cmd) oneID() (int64, error) { return c.OneID(c.pos) }

// int64Flag is v when flag name was given, else nil.
func int64Flag(c *cmd, name string, v int64) *int64 { return capability.IfGiven(c.Command, name, v) }

func runTask(ctx context.Context, env Env, args []string) error {
	v, rest := verb(args, "list")
	c := newCmd(env, "task "+v)
	o := func() *agenttools.Ops { return c.ops() }
	printTask := func(t any) error { return c.out(t, func(w io.Writer) { printAnyTask(w, t) }) }
	switch v {
	case "request-secret", "run-with-secret", "secret-status":
		return secret.RunTask(ctx, c.Command, v, rest)
	case "journal", "notes": // notes: its name before Notes (ADR 0043)
		return runJournal(ctx, env, "task", rest)
	case "ask":
		return ask.RunTask(ctx, env.command, rest)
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
	case "start", "stop", "resume":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		ops := o()
		fn := map[string]func(context.Context, agenttools.IDArgs) (any, error){
			"start":  wrap(ops.StartTask),
			"stop":   wrap(ops.StopTask),
			"resume": wrap(ops.ResumeTask),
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
	// The moved operations.
	return task.Capability.Run(ctx, env.command, args)
}

// wrap adapts a typed op for dispatch tables.
func wrap[In, Out any](op func(context.Context, In) (Out, error)) func(context.Context, In) (any, error) {
	return func(ctx context.Context, in In) (any, error) { return op(ctx, in) }
}
