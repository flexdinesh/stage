# Notify

One page per [capability](README.md). Shared REST conventions are in [api.md](../api.md).

One thing an agent tells the user now, from the task it works on. It is a notification, and the agent does not wait for an answer.

## When to use it

- The user asked to be told ("tell me when staging is up").
- Something the user would want to be interrupted for.

It is optional and rare. Not for:

- anything that needs a reply: [ask](ask.md);
- progress or a finding: the [journal](journal.md);
- finishing or failing: the [report](../api/agent-run.md#post-apitasksidreport) already notifies;
- steps the user does later: a [note](note.md).

## What it owns

The message. It is an `agent_message` entry of the [inbox](../api/notifications.md), which has the person's side: reading, push, the stream and turning the event off. The task's state does not change, and a message is never a request for input.

## Who may call it

- The session of the task's current run, or the holder of its open claim. It is an agent route, also through a worker's [agent gateway](../runtime.md#agent-gateway).
- Readers: who sees the task. A private task's messages reach only its owner.
- The runner profile lists the tool.

## Where it runs

On the server. The CLI and MCP send REST requests from any machine.

## Operations

| CLI | MCP | REST | Effect | Runner |
| --- | --- | --- | --- | --- |
| `stage notify user TEXT\|-` | `notify_user` | `POST /api/tasks/:id/notify` | write | yes |

- The task is the one the caller session works. `--task ID` (MCP `taskId`) names another, and is required without a caller session.
- MCP requires `requestId`. The CLI makes one per call; `--request-id KEY` retries the same message.

## Wire shapes

`POST /api/tasks/:id/notify` `{ "text": string, "requestId": string }` (strict) → 200 `{ "notified": boolean, "message"?: string }`.

- `text` is plain text, at most 500 characters. Line breaks and runs of whitespace become one space. It is shown as written, never as markdown or a link. Never put a secret in it.
- `requestId` is at most 200 bytes. A retry with the same one answers as the first did and notifies nobody again.
- `notified` is false when the user turned the event off in personal mode: nothing is stored and `message` says so. On a shared server the entry is stored and each member's filter decides who is alerted.

**Limits**, counted from the stored messages of the task: 3 in 10 minutes and 20 in 24 hours. Retries do not count.

## States

None. A message is stored once and never changes.

## Errors

| Status | When |
| --- | --- |
| 400 | blank, too long or not UTF-8; control characters or ones that change text direction; no `requestId`; unknown fields |
| 404 | no such task, or not visible to the caller |
| 409 `session_unavailable` | the caller is not the session of the current run or the claim's holder |
| 409 | `requestId` already used with different text |
| 429 `rate_limited` | over a limit. Nothing is stored; `Retry-After` says in how many seconds the next one fits |

## Examples

```sh
stage notify user "Staging is up with the new build."
```

MCP `notify_user`:
```json
{ "text": "Staging is up with the new build.", "requestId": "staging-up-1" }
```
