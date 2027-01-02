package task

import (
	"context"
	"io"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
)

const help = `stage task: saved work, its run, report and session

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
  stage task close ID --reason TEXT|- [reporter] [--request-id KEY]
                                      the work will not be done (dependents stay blocked; a person's
                                      review holds an agent's close)
  stage task delete ID                only a task with no recorded work
  stage task attachment delete ID     delete a staged upload or a backlog task's image

Work a task yourself:
  stage task next [--project P | --all] [--tree ID] [--limit N]
                                      the work you may take, oldest ready first: backlog tasks run by
                                      agent whose needs are completed, unclaimed (default: your
                                      session's project)
  stage task claim next [--shared] [reporter] [--project P | --all] [--tree ID]
                                      claim the next ready task in one atomic step and print its brief
  stage task claim ID [--shared] [reporter]
                                      Stage marks it running, launches nothing and prints its brief
                                      (prompt, accepted needs, how to report). The claim is exclusive
                                      to your session (--shared lets other sessions claim it)
  stage task attach ID [reporter]     list yourself (a subagent or another session) on a claimed task
  stage task details ID [--pr URL [--pr-state S]]... [--branch B] [--commit SHA] [--worktree W]
                        [--link LABEL=URL]... [--replace]
                                      record where the work lives, at any time, finished tasks included:
                                      pull requests (S: draft, open, merged or closed), branch, commit,
                                      worktree and links, added to the recorded ones (--replace: only the
                                      given ones; an empty value clears a field); no flag prints them
  stage task complete ID --summary TEXT|- | --summary-file F [details] [reporter] [--no-complete]
                         [--request-id KEY]
                                      report it completed, your own included (claimed, running, done for
                                      review or ended); --no-complete leaves it for review
  stage task fail ID --reason TEXT|- [details] [reporter] [--request-id KEY]
                                      report a claimed, running or done task failed
  stage task report ID --state completed|closed|failed ...
                                      the same report by state: --summary for completed and closed,
                                      --reason for failed
  stage task release ID               hand a claimed task back unfinished (back to backlog)
  stage task reopen ID [--revision N] [--request-id KEY]
                                      reopen a completed or closed task, your own included

Run and session:
  stage task start ID                 launch a new harness session (needs completed first)
  stage task pause ID [--now]         pause once the agent's turn ends (--now interrupts it; so does stop)
  stage task resume ID                continue a paused task's session, or withdraw a pending pause
  stage task stop ID
  stage task discard ID [--no-stop] [--prompt TEXT|-] [--attempt N]
                                      discard its run: back to backlog, held until started again
  stage task wait ID [--until S,..] [--timeout 10m] [--question QID] [--message-after N]
                                      exit 3 on timeout; --question waits for its answer and
                                      --message-after for a new user message (agent-run)
  stage task requests ID              what its session waits on (the user answers in Stage)
  stage task activity ID [--attempt N] [--limit N]
                                      recent session activity
  stage task queue ID                 messages queued in its session

Under task, on their own help: journal (stage journal --help), ask (stage ask --help),
request-secret, run-with-secret and secret-status (stage secret --help).

config: [--prompt TEXT|- | --prompt-file PATH] [--image PATH]... [--project P]
        [--connection ID --workspace-id ID] from project list; without them the task is backlog
        any agent can claim, and start needs both. Edit: --no-connection removes the harness,
        --workspace-id "" clears the workspace. [--execution-config JSON] harness models shows
        the choices, launch options such as a worktree, its base ref or branch included; null
        clears it on edit. edit also takes --title.
details: [--pr URL [--pr-state S]] [--branch B] [--commit SHA] [--worktree W] [--link LABEL=URL]...,
        recorded as task details does.
reporter: [--as LABEL] [--harness NAME] [--session-url URL], who you are, shown on the task (your
        harness's name and session id when omitted and it has no Stage connection).
Needs: joining a tree without --needs makes a parallel root; --needs ID runs it after that task
       (joining its tree). A tree member follows its tree (tree edit --run-by); --run-by is for a
       standalone task.
create, next, claims and reports take --caller-connection ID --caller-session ID.
ls, get, add, new, update, dup, rm and discard-run are list, show, create, edit, duplicate,
delete and discard; stage next is stage task next, with --claim stage task claim next.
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
	if sub, more := capability.Verb(rest, ""); v == "attachment" || v == "claim" && sub == "next" {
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
	case "task close":
		return c.close(ctx)
	case "task delete", "task rm":
		return c.delete(ctx)
	case "task attachment delete", "task attachment rm":
		return c.deleteAttachment(ctx)
	case "task duplicate", "task dup":
		return c.onTask(ctx, Duplicate)
	case "task start":
		return c.onTask(ctx, Start)
	case "task resume":
		return c.onTask(ctx, Resume)
	case "task stop":
		return c.onTask(ctx, Stop)
	case "task pause":
		return c.pause(ctx)
	case "task discard", "task discard-run":
		return c.discard(ctx)
	case "task wait":
		return c.wait(ctx)
	case "task requests":
		return c.requests(ctx)
	case "task activity":
		return c.activity(ctx)
	case "task queue":
		return c.queue(ctx)
	case "task next":
		return c.next(ctx, false)
	case "task claim next":
		return c.next(ctx, true)
	case "task claim":
		return c.claim(ctx)
	case "task attach":
		return c.attach(ctx)
	case "task details":
		return c.details(ctx)
	case "task complete", "task fail", "task report":
		return c.report(ctx)
	case "task release":
		return c.release(ctx)
	case "task reopen":
		return c.reopen(ctx)
	case "task attachment":
		if _, err := c.Parse(rest); err != nil {
			return err
		}
		return capability.Usagef("task attachment: want delete")
	case "task preview", "task done":
		return capability.Usagef("task %s was removed: report your work with `task complete ID --summary TEXT`, which completes it; people complete tasks in the app", v)
	case "task respond", "task send":
		return capability.Usagef("task %s was removed: the user answers and messages sessions in Stage or the harness; read them with `task requests|activity|queue ID`", v)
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
