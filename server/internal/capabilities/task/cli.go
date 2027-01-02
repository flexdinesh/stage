package task

import (
	"context"
	"io"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
)

const help = `stage task: saved work

A task is a saved prompt. Stage launches it into a new harness session, or an
agent claims it, works it and reports it.

Plan:
  stage task list [--project P] [--state S,..] [--readiness ready|blocked] [-q TEXT]
                  [--finished true|all] [--schedule ID] [--from D] [--to D] [--completed-from D]
                  [--origin-connection ID --origin-session ID] [--limit N]
                                      work left, newest first; --finished true: completed or closed
  stage task show ID [--brief]        --brief adds the pickup text: how to reach Stage, the prompt,
                                      accepted handoffs and how to claim or report it from its state
  stage task create --title T [config] [--needs ID,..] [--tree ID] [--run-by stage|agent]
                    [--review inherit|optional|required] [--auto] [--initial-note TEXT]
                    [--start | --claim [--shared] [reporter]]
                                      saved to backlog, or --start: launch it now. --claim: create it
                                      and claim it for yourself (prints its brief); to run work after
                                      yours, claim your task, then create the next with --needs
  stage task edit ID [config] [--run-by stage|agent] [--review optional|required|inherit] [--auto[=false]]
                                      --auto: Stage picks the machine when it starts, one that has the
                                      project and is not busy
  stage task needs ID [NEED...]       replace a backlog task's needs (none clears them)
  stage task duplicate ID             copy it to a new backlog task
  stage task archive ID [--undo]      archive a standalone task (--undo unarchives)
  stage task delete ID                only a task with no recorded work
  stage task attachment delete ID     delete a staged upload or a backlog task's image

Claims, reports, runs and session reads (claim, complete, start, wait, requests): stage help.

Under task, on their own help: journal (stage journal --help), ask (stage ask --help),
request-secret, run-with-secret and secret-status (stage secret --help).

config: [--prompt TEXT|- | --prompt-file PATH] [--image PATH]... [--project P]
        [--connection ID --workspace-id ID] from project list; without them the task is backlog
        any agent can claim, and start needs both. Edit: --no-connection removes the harness,
        --workspace-id "" clears the workspace. [--execution-config JSON] harness models shows
        the choices, launch options such as a worktree, its base ref or branch included; null
        clears it on edit. edit also takes --title.
reporter: [--as LABEL] [--harness NAME] [--session-url URL], who you are, shown on the task (your
        harness's name and session id when omitted and it has no Stage connection).
Needs: joining a tree without --needs makes a parallel root; --needs ID runs it after that task
       (joining its tree). A tree member follows its tree (tree edit --run-by); --run-by is for a
       standalone task.
create takes --caller-connection ID --caller-session ID.
ls, get, add, new, update, dup and rm are list, show, create, edit, duplicate and delete.
Without a verb: list. Global flags (--url, --json, --human, --team): stage help.
`

// command is one `stage task VERB`.
type command struct {
	*capability.Command
	// verb is as typed: an alias keeps its name in messages.
	verb string
	args []string
}

func run(ctx context.Context, cli capability.CLI, args []string) error {
	v, rest := capability.Verb(args, "list")
	name := "task " + v
	if sub, more := capability.Verb(rest, ""); v == "attachment" {
		if sub != "" {
			name += " " + sub
		}
		rest = more
	}
	c := command{Command: cli(name), verb: v, args: rest}
	switch name {
	case "task list", "task ls":
		return c.list(ctx)
	case "task show", "task get":
		return c.show(ctx)
	case "task create", "task add", "task new":
		return c.create(ctx)
	case "task edit", "task update":
		return c.edit(ctx)
	case "task needs":
		return c.needs(ctx)
	case "task archive":
		return c.archive(ctx)
	case "task delete", "task rm":
		return c.delete(ctx)
	case "task attachment delete", "task attachment rm":
		return c.deleteAttachment(ctx)
	case "task duplicate", "task dup":
		return c.onTask(ctx, Duplicate)
	case "task attachment":
		if _, err := c.Parse(rest); err != nil {
			return err
		}
		return capability.Usagef("task attachment: want delete")
	}
	return capability.Missingf("%s: unknown", name)
}

// parseID parses the flags and the task id, the only positional arg.
func (c command) parseID() (int64, error) {
	pos, err := c.Parse(c.args)
	if err != nil {
		return 0, err
	}
	return c.OneID(pos)
}

// callerFlags register --caller-connection and --caller-session.
func (c command) callerFlags() func() (capability.CallerArgs, error) {
	caller := c.SessionFlags("caller")
	return func() (capability.CallerArgs, error) {
		ref, err := caller()
		return capability.CallerArgs{CallerSession: ref}, err
	}
}

// onTask runs an operation that takes only the task and returns it.
func (c command) onTask(ctx context.Context, op func(context.Context, *capability.API, IDArgs) (client.Task, error)) error {
	id, err := c.parseID()
	if err != nil {
		return err
	}
	return c.printTask(op(ctx, c.API(), IDArgs{ID: id}))
}

func (c command) printTask(t client.Task, err error) error {
	if err != nil {
		return err
	}
	return c.Out(t, func(w io.Writer) { capability.PrintTask(w, t) })
}
