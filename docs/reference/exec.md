# Exec

One page per [capability](README.md). Shared REST conventions are in [api.md](../api.md).

One exact command that a person approves and answers in Stage, as root or as the user ([ADR 0048](../adr/0048-elevated-commands.md)). The REST routes, the app and the notifications call it an elevated command.

## When to use it

- A command needs root: installing a package, editing a system file.
- A program asks for a password, or calls `sudo` itself (brew, yay, a script). Run it as the user.
- The user must approve the command.
- Any of these on another machine you may use, for example to set up a worker.

Not for:

- ordinary commands: run them in your own shell;
- a private value for a program: a [secret](secret.md);
- steps only a person can do: a [note](note.md).

Never run `sudo` yourself and never ask for the password.

## What it owns

The request, the person's decision and answers, and the result. Every command waits for a person, as root or not. The password is asked for every time and never kept. Agents never approve, reply or stop.

## Who may call it

Agents, from the session Stage launched for a task's current run. The caller is that [session](../api/agent-interface.md), or `callerSession` on the call. A claimed task has none. The runner profile lists both tools.

The person whose run asked answers on the task's session. Anyone who may use a machine can also run a command of their own on its page ([person routes](#person-routes)).

**Who may use a machine.** On a shared server its owner, and the people and teams its owner shared the whole machine with (a [machine grant](../api/teams.md#machine-and-connection-sharing)). A grant on one connection is not enough. It is checked when the agent asks, when a person decides, at every reply, and every 30 seconds in between. Losing it ends the command: a waiting one expires, a running one is stopped, and neither the person nor the agent reads more of it. That holds even where the owner lets the run itself finish. An offline machine stops it once it is back.

The machine's owner sees and can stop every command on it, and alone turns commands on or off.

## Where it runs

On the session's machine, or the one `machineId` names, in a pseudo-terminal of the user Stage runs as there. The account the run belongs to must be one that [may use that machine](#who-may-call-it). The ids are in `machine_list` (`stage machine list`).

The command still belongs to the run: it ends with it, counts as its one open command, and its result goes to its session. So commands on several machines go one after another, each with its own approval. Nothing is copied between machines, and the output leaves the machine for the asking agent.

That machine needs Linux or macOS, and `sudo` for root. A server in a container has none. A switch per machine turns it off.

## Operations

| CLI | MCP | REST | Effect | Runner |
| --- | --- | --- | --- | --- |
| `stage exec run [--root] [--machine ID\|LABEL] -- COMMAND [ARG...]` | `exec_run` | `POST /api/elevated` | write | yes |
| `stage exec status ID` | `exec_status` | `GET /api/elevated/:id` | read | yes |

`exec_run` takes `{command, machineId?, root?, dir?, reason, requestId?, waitSeconds?}`. `root` is false by default: the command runs as the user. `command` is the program and its arguments, without `sudo` and without a shell: for a pipe pass `sh`, `-c` and the script. `exec_status` takes `{id, waitSeconds?}`. Both return a [Command status](#agent-routes).

The CLI also takes `--reason TEXT`, `--dir DIR` (default: the current folder; over MCP the user's home) and `--wait DUR` on both commands. With `--machine` the default is that machine's user's home, and `--dir` must be an absolute path there. It prints the command's output alone to stdout and everything else to stderr. It waits 100 seconds by default and exits with

- the command's own exit code;
- 1 when the command did not run to its end, or Stage refused it;
- 3 when it has not ended yet.

`stage sudo [--as-me] ... -- COMMAND` is short for `stage exec run --root`, and with `--as-me` for `stage exec run`. `stage sudo status ID` is `stage exec status ID`.

Former tool names `request_elevated_command` and `get_elevated_command` still work, unlisted, for one minor release. `request_elevated_command` keeps its own input and meaning: as root unless `asUser` is true, on the session's machine only. `exec_run` refuses `asUser`, and the old name refuses `root`.

## Wire shapes

Responses are `Cache-Control: private, no-store`. Bodies are strict: no unknown or repeated fields, no nulls.

### Agent routes

`POST /api/elevated` asks, and notifies the task's owner. 200 `Command status`.

```json
{ "requestId": "0b9d…", "command": ["apt", "install", "-y", "ripgrep"], "root": true, "dir": "/home/user/app", "reason": "The search tests call rg." }
```

`requestId` is a fresh UUID. An identical retry returns the first request. `machineId` is optional: without it, the session's machine. A server from before it refuses the field with 400 instead of running on the wrong machine. `dir` is absolute (`""`: the user's home).

`GET /api/elevated/:id?waitSeconds=` → 200 `Command status`, after up to `waitSeconds` (0 to 25) for its state to change. Reading an ended command counts as being told.

```jsonc
// Command status
{
  "id": "79f1…",
  "state": "succeeded",
  "machineId": 2, "machineLabel": "devbox",   // where it runs
  "command": "sudo apt install -y ripgrep",
  "exitCode": 0,            // succeeded and failed only
  "output": "…",            // the last 64 KiB, hidden replies removed; "" once the server forgot it
  "expires": "…",           // when an unanswered request ends, 24 hours after it was made
  "message": "The command succeeded."
}
```

An ended command that the agent did not read is sent to its session as a message, within seconds and for up to 6 hours, if the run is still current.

### Person routes

Refused for agents and tokens (403 `principal_forbidden`) and worker gateways (403 `gateway_forbidden`). Decisions, replies and runs also need a page that keeps a password private (403 `elevated_insecure`): the signed-in browser on a shared server, else Stage's own page over HTTPS, on the computer it runs on, or in the desktop app. On a shared server the person started the run, or typed the command, and [may use the machine](#who-may-call-it), else 404 `session_unavailable`. The machine's owner may also stop any command on it.

| Route | Body | 200 |
| --- | --- | --- |
| `GET /api/tasks/{id}/elevated` | | `{commands, answerable}`: the current run's latest 20 on machines the person may use, newest first |
| `GET /api/machines/{id}/elevated` | | `{commands, answerable, support}`: the machine's latest 20, for its owner; else the latest 20 the person typed or approved, or whose run they started |
| `POST /api/machines/{id}/elevated` | `{"command": "apt install ripgrep", "root": true, "dir": "", "password": "…"}` | `Command`, running. `command` is a shell line |
| `POST /api/elevated/{id}/decision` | `{"allow": true, "password": "…"}`; `password` only for root | `Command`: running, or denied |
| `POST /api/elevated/{id}/reply` | `{"text": "y", "hidden": false}`, one line | `Command` |
| `POST /api/elevated/{id}/stop` | | `Command`: it ends within seconds |

`answerable` is false where this page's answers would be refused. `support` is `{available, root, reason?, user, home}`: what the machine can run now, and why not.

```jsonc
// Command
{
  "id": "79f1…", "taskId": 12, "machineId": 2, "machineLabel": "devbox",   // taskId null: a person ran it from the machine's page
  "command": "sudo apt install ripgrep",         // arguments quoted, hidden characters escaped
  "root": true, "user": "user", "dir": "/home/user/app", "reason": "…",
  "state": "asking",        // a state below, or screen: a full-screen program, which can only be stopped
  "prompt": { "text": "Do you want to continue? [Y/n]", "hidden": false, "confirm": true },  // or null
  "output": "…", "exitCode": null,
  "rejected": false,        // pending again after a wrong password; nothing ran
  "offline": false,         // the machine is away, so the state is the last known
  "overtime": false,        // Stage stopped it after 30 minutes of running
  "createdAt": "…", "expiresAt": "…", "startedAt": "…", "endedAt": null,
  "by": { "userId": 3, "displayName": "Sam" },   // a machine's list on a shared server: whose it is
  "private": true           // a machine's list: a run its owner does not see
}
```

Like a [machine run](../api/shared-work.md#machine-runs), a command of a run the machine's owner does not see names neither the task nor the person: `private` is true, `by` is absent, `taskId` and `prompt` are null, `reason` and `output` empty. The command itself, its folder and how it ended stay.

A machine's `elevated` is `ask` or `off` ([`PATCH /api/machines/{id}`](../api/machines.md#patch-apimachinesid)). A task's `commandId` and the notification's `#command-<uuid>` name the wait, not the command ([notifications](../api/notifications.md)).

## States

| State | Meaning |
| --- | --- |
| `pending` | waits for the approval |
| `running` | runs |
| `asking` | waits for the person's reply |
| `succeeded`, `failed` | ended by itself, with its exit code |
| `denied`, `expired` | never ran |
| `stopped` | ended by a person, the time limit or the end of its run |
| `lost` | the machine no longer knows the run, so nobody knows how far it got |

Do not repeat a denied or lost command unasked.

## Errors

| Status | When |
| --- | --- |
| 400 | an invalid command, `dir`, `reason` or `requestId`; a root command approved without a password |
| 404 | no such command, or not of the caller's current run; `session_unavailable`: the caller is not the task's current launched session |
| 404 `machine_unavailable` | `machineId` names no machine the run's account may use, whether or not it exists |
| 409 `session_unavailable` | no caller session, or one that belongs to no task |
| 409 `elevated_unavailable` | offline, a container, too old a worker, no `sudo`, or a machine the run's account [may not use](#who-may-call-it) |
| 409 `elevated_off` | turned off for the machine |
| 409 `elevated_busy` | the run already has an open command |
| 409 `elevated_conflict` | already answered or ended, or the `requestId` was used for another command |

`elevated_unavailable` and `elevated_off` are about the command's machine, and name it.

Without a caller session the CLI and MCP refuse before sending anything.

## Limits

One open command per run. A command has at most 256 arguments and 16 KiB, a reason 2000 bytes. A request waits 24 hours. A command runs for 30 minutes, not counting the time it waits for the person. Its output stays in the server's memory for an hour, its record for 90 days. More in [ADR 0048](../adr/0048-elevated-commands.md#limits).

## Composes with

- **Task**: the caller session names the run. End your turn while you wait: Stage messages the session.
- **Machine**: `machine_list` for the ids, the switch and the **Commands** tab.
- **Notify**: each wait for the person is a [notification](../api/notifications.md).
