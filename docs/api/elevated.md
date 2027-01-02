# Elevated commands

Part of the [REST API reference](../api.md): read its conventions, enums and shared shapes too.

One exact command on a machine, as root or as the user, that a person approves
and answers ([ADR 0048](../adr/0048-elevated-commands.md)). Responses are
`Cache-Control: private, no-store`. Bodies are strict: no unknown or repeated
fields, no nulls.

## Agent routes

The caller is the session Stage launched for a task's current run
(`Stage-Caller-Session`). A claimed task has no such session: 409
`session_unavailable`.

### `POST /api/elevated`

```json
{ "requestId": "0b9d…", "command": ["apt", "install", "-y", "ripgrep"], "root": true, "dir": "/home/user/app", "reason": "The search tests call rg." }
```

Asks, and notifies the task's owner. `requestId` is a fresh UUID; a retry with
the same one returns the first request. `command` is the program and its
arguments, without `sudo` and without a shell. `dir` is absolute (`""`: the
user's home). `reason` is at most 2000 bytes. 200 `Command status`.

### `GET /api/elevated/{id}?waitSeconds=`

200 `Command status`, after up to `waitSeconds` (0 to 25) for its state to
change. Reading an ended command counts as being told.

```jsonc
// Command status
{
  "id": "79f1…",
  "state": "succeeded",     // pending (waits for the approval) | running | asking (waits for a reply)
                            // | succeeded | failed | denied | expired | stopped | lost
  "command": "sudo apt install -y ripgrep",
  "exitCode": 0,            // succeeded and failed only
  "output": "…",            // the last 64 KiB, hidden replies removed; "" once the server forgot it
  "expires": "…",           // when an unanswered request ends, 24 hours after it was made
  "message": "The command succeeded."
}
```

`lost`: the machine no longer knows the run, so nobody knows how far it got.

An ended command that the agent did not read is sent to its session as a
message, within seconds and for up to 6 hours, if the run is still current.

## Person routes

Refused for agents and tokens (403 `principal_forbidden`) and worker gateways
(403 `gateway_forbidden`).
Decisions, replies and runs also need a page that keeps a password private
(403 `elevated_insecure`): the signed-in browser on a shared server, else
Stage's own page over HTTPS, on the computer it runs on, or in the desktop app.
On a shared server the person started the run and owns its machine, else 404
`session_unavailable`. The machine's owner may also stop any command on it.

| Route | Body | 200 |
| --- | --- | --- |
| `GET /api/tasks/{id}/elevated` | | `{commands, answerable}`: the current run's latest 20, newest first |
| `GET /api/machines/{id}/elevated` | | `{commands, answerable, support}`: the machine's latest 20 |
| `POST /api/machines/{id}/elevated` | `{"command": "apt install ripgrep", "root": true, "dir": "", "password": "…"}` | `Command`, running. `command` is a shell line |
| `POST /api/elevated/{id}/decision` | `{"allow": true, "password": "…"}`; `password` only for root | `Command`: running, or denied |
| `POST /api/elevated/{id}/reply` | `{"text": "y", "hidden": false}`, one line | `Command` |
| `POST /api/elevated/{id}/stop` | | `Command`: it ends within seconds |

`answerable` is false where this page's answers would be refused. `support` is
`{available, root, reason?, user, home}`: what the machine can run now, and why
not.

```jsonc
// Command
{
  "id": "79f1…", "taskId": 12, "machineId": 2,   // taskId null: a person ran it from the machine's page
  "command": "sudo apt install ripgrep",         // arguments quoted, hidden characters escaped
  "root": true, "user": "user", "dir": "/home/user/app", "reason": "…",
  "state": "asking",        // as above, and screen: a full-screen program, which can only be stopped
  "prompt": { "text": "Do you want to continue? [Y/n]", "hidden": false, "confirm": true },  // or null
  "output": "…", "exitCode": null,
  "rejected": false,        // pending again after a wrong password; nothing ran
  "offline": false,         // the machine is away, so the state is the last known
  "overtime": false,        // Stage stopped it after 30 minutes of running
  "createdAt": "…", "expiresAt": "…", "startedAt": "…", "endedAt": null
}
```

Errors, 409 unless said: `elevated_unavailable` (offline, a container, too old
a worker, no `sudo`, or a machine the run's account does not own),
`elevated_off`, `elevated_busy` (one open command per run), `elevated_conflict`
(already answered or ended). 400 an invalid command, or a root command without
a password.

A machine's `elevated` is `ask` or `off`
([`PATCH /api/machines/{id}`](machines.md#patch-apimachinesid)).
A task's `commandId` and the notification's `#command-<uuid>` name the wait,
not the command ([notifications](notifications.md)).

## CLI and MCP

| Tool | CLI |
| --- | --- |
| `request_elevated_command` `{command, asUser?, dir?, reason, requestId?, waitSeconds?}` | `stage sudo [--reason TEXT] [--as-me] [--dir DIR] [--wait 100s] -- COMMAND [ARG...]` |
| `get_elevated_command` `{id, waitSeconds?}` | `stage sudo status ID [--wait 100s]` |

`stage sudo` prints the command's output to stdout and everything else to
stderr. It exits with the command's code, 1 when it did not run to its end, and
3 when it has not ended yet.
