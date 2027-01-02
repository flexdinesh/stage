# Secret

One page per [capability](README.md). Shared REST conventions are in [api.md](../api.md).

A program uses a private value that the owner gives, and the agent never sees it ([ADR 0046](../adr/0046-one-time-secrets.md#trusted-host-product-path)). **Off by default**: an operator enables one exact command, [on the main machine](../runtime.md#enable-a-local-consumer) or [on a shared HTTPS worker](../runtime.md#enable-a-worker-consumer). The owner's side (reviews, decisions, saved values) is in [secret requests](../api/secret-requests.md).

## When to use it

- A program the task needs takes a password, token or other private value on its standard input, and `context_show` (`stage context`) reports `secretRequestsAvailable` for your launch.

Not for:

- a command that needs root or asks for a password: [exec](exec.md);
- an ordinary question: ask through the harness, or `report_task` on a claimed task;
- a value the user can set themselves, such as a production secret: a [note](note.md).

Never ask for a value in a prompt, chat, journal, note or argument.

## What it owns

Requests, their states and their single use. An agent proposes public metadata and reads a state. It can't supply a value, approve, list keys or read a value, the command's output, or whether a saved value exists. A `ref` is a lookup id and grants nothing.

## Who may call it

The session Stage launched for a task, for its current attempt only. The task runs or needs input, and is not stopped, paused, archived, closed, completed or spawned by a schedule. No external session, no claimed task, no worker run on a personal server. The harness must [confirm an active top-level session](../harnesses.md#trusted-host-proposals) on that machine.

On a shared server the caller also acts for the account that started the run, with its live access to the work; a machine credential alone has none. The caller session is a hint the server checks against the task. It never authenticates a person.

The runner profile lists all three tools.

## Where it runs

On the server. The approved command runs on the session's machine, with the value as one line on its standard input and its output discarded.

## Operations

| CLI | MCP | REST | Effect | Runner |
| --- | --- | --- | --- | --- |
| `stage secret request` | `secret_request` | `POST /api/tasks/:id/attempts/:attempt/secret-requests` | write | yes |
| `stage secret run` | `secret_run` | `POST /api/tasks/:id/attempts/:attempt/secret-requests/:ref/propose` | write | yes |
| `stage secret status` | `secret_status` | `GET /api/tasks/:id/attempts/:attempt/secret-requests/:ref` | read | yes |

```sh
stage secret request --request-id UUID --key LABEL --purpose TEXT [--dir DIR -- EXECUTABLE [ARG...]]
stage secret run --ref REF --dir DIR -- EXECUTABLE [ARG...]
stage secret status --ref REF [--wait-seconds 0..25]
```

- **Launch.** The task and attempt are the `callerTaskId` and `launchAttempt` that `context_show` reports for the caller session. Name them with `taskId` and `attempt` (`--task ID --attempt N`): the server checks them the same way. Without a current launch nothing is sent and the call fails with `session_unavailable`.
- **With the command**, one approval supplies the value and runs it. **Without it** the owner supplies the value first: wait for `ready`, then propose the command with `secret_run` for a second approval. Leave out `--dir` too.
- Everything after `--` is passed on literally, empty strings and flags included. It must equal the command the operator enabled.
- Make a fresh lowercase UUID for each request and keep it: an identical retry returns the same request.
- `stage task request-secret ID --attempt N`, `run-with-secret` and `secret-status` are the same commands for a named task.
- Exit 0 means the state was read, a denial or failure included. Look at `state`.

Former tool names `request_secret`, `run_with_secret` and `get_secret_request` still work, unlisted, for one minor release.

## Wire shapes

Agent routes need one `Stage-Caller-Session: connectionId:externalSessionId` header, for reads too. JSON has exact field names, no unknown or repeated fields, no nulls, and at most 64 KiB. MCP and `stage call` refuse the same under every tool name, before anything else reads the input, and never repeat what they refused.

`POST .../secret-requests`:

```json
{
  "requestId": "64b5877f-ee17-41e6-bb34-5d94b7d27778",
  "key": "example",
  "purpose": "Check the configured account",
  "command": { "executable": "/opt/consume", "args": ["check"], "dir": "/" }
}
```

`POST .../secret-requests/:ref/propose` takes `{command}`. Both return a status, as `GET .../:ref?waitSeconds=` does:

```json
{ "ref": "1d0c6d0e-7d1f-4c43-9f55-0d3f0a5b8a11", "state": "pending_input", "expires": "2026-11-16T10:10:00Z" }
```

A status wait (0 to 25 seconds, default 0) returns on a change, and at once for `ready` and final states.

`GET .../secret-requests/support` → `{"available": true, "code": ""}`. It backs `secretRequestsAvailable` in `context_show`, and `secretRequestsReason` when it is false. Codes: `secret_unavailable` (no trusted target for this run) and `secret_session_unavailable` (the harness or session could not confirm support). It grants nothing: each call is checked again.

## States

| State | Next |
| --- | --- |
| `pending_input` | the owner supplies the value: `running` with a command, else `ready` |
| `ready` | the value is held in memory: propose the command |
| `pending_approval` | the owner approves the proposed command: `running` |
| `running` | the command has the value |
| `denied`, `expired`, `succeeded`, `failed` | final |
| `unknown` | final: nobody knows whether it was used |

Stop on a denial. Never repeat a use after `unknown` or an uncertain error: read the status by `ref`. A restart expires open requests and marks running ones `unknown`.

## Errors

The CLI and MCP return only these codes, never what the server or network said.

| Code | Status | When |
| --- | --- | --- |
| `secret_invalid` | 400 | the body, an id or a wait is invalid |
| `session_unavailable` | 404 | no caller session, not the task's current launch, or a request that is not its own |
| `secret_unavailable` | 409 | the session or target is unavailable or changed |
| `secret_command_unavailable` | 409 | not the enabled command |
| `secret_busy` | 409 | an open request, or the attempt's limit |
| `secret_conflict` | 409 | a changed retry, or the wrong state |
| `secret_uncertain` | 503 | read the status before anything else |

## Limits

- One open request and 32 in total per attempt. A request ends ten minutes after it was made, `ready` included. A use takes at most a minute.
- `key` matches `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`. `purpose` is printable text up to 512 bytes.
- A command has an absolute `executable` and `dir`, and at most 64 arguments and 8192 bytes of printable text in total. No shell, expansion or path changes.

## Composes with

- **Context**: `context_show` says whether it is available.
- **Exec**: a command that asks for a password at a prompt.
- The **Vault** in Settings holds values the owner saved. Only the owner chooses one, in the [review](../api/secret-requests.md#saved-input).
