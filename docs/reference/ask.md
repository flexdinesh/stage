# Ask

One page per [capability](README.md). Shared REST conventions are in [api.md](../api.md).

One question to the user about the task an agent works on. The user answers in Stage and the agent reads the answer ([ADR 0016](../adr/0016-agent-run-tasks.md#agent-questions)).

## When to use it

- You claimed a task and cannot go on, or would guess, without the user's answer.

Not for:

- a session Stage launched for the task: ask through its harness. Stage shows that request ([sessions](../api/sessions.md));
- passwords, tokens or other private values: Stage records questions and answers. Use [secret](secret.md) or [exec](exec.md), and follow the [guidance for sensitive steps](../execution.md#agent-questions);
- something the user should know but need not answer: [notify](notify.md);
- progress or a finding: the [journal](journal.md);
- steps the user does later, which do not hold the work up: a [note](note.md).

## What it owns

The question, its suggested answers and the answer. Both are also kept as task notes. It changes the task's state as a [report](../api/agent-run.md#post-apitasksidreport) does, but does not end the claim. Requests of a harness session are not questions of this kind.

## Who may call it

- **Ask**: agents and people who may report the task ([report](../api/agent-run.md#post-apitasksidreport)). It is an agent route. The task's own launched session is refused unless it claims the task first.
- **Answer**: a person, never an agent ([ADR 0021](../adr/0021-agent-session-reads.md)).
- The runner profile lists both tools.

## Where it runs

On the server. The CLI and MCP send REST requests from any machine, a worker's through its [agent gateway](../runtime.md#agent-gateway). `wait` polls the task every 3 seconds from where it runs.

## Operations

| CLI | MCP | REST | Effect | Runner |
| --- | --- | --- | --- | --- |
| `stage ask user --question TEXT\|-` | `ask_user` | `POST /api/tasks/:id/report` | write | yes |
| `stage ask wait QUESTION_ID` | `ask_wait` | `GET /api/tasks/:id` | read | yes |

- The task is the one the caller session works (`GET /api/connections/:connectionId/sessions/:id/context`). `--task ID` (MCP `taskId`) names another, and is required without a caller session.
- `ask user` takes `--option TEXT` up to 10 times and the reporter flags. It prints the question id. MCP `ask_user` requires `requestId`. The CLI derives it from the question, so the same command replays; `--request-id KEY` asks the same question again.
- `ask wait` prints the answer. `--wait D` gives up after that long (default 10m, at most 1h; MCP `timeoutSeconds`). Exit 3 on timeout, 1 when the question was withdrawn.
- `ask_user` returns the report response with `question`. `ask_wait` returns `{task, reached, timedOut, question?}`; `reached` without an answer means withdrawn, or no claim left.

These older forms do the same and stay: `task_report {state: "needs_input", question, options?, requestId}`, `wait_task {id, question}`, `stage task ask ID --question TEXT [--option O]... [--wait [--timeout 1h]] [--request-id K]` and `stage task wait ID --question QID` (exit 0 when withdrawn). An older CLI or MCP server has only these, so [briefs](../api/agent-run.md#claim-brief) name them too.

## Wire shapes

`AgentQuestion`:
```json
{
  "id": 3,
  "requestId": "ask-1",
  "question": "Which region?",
  "options": ["eu", "us"],
  "askedAt": "2026-11-16T10:00:00Z",
  "askedBy": "agent",
  "answer": null,
  "answeredAt": null,
  "answeredBy": null,
  "closedAt": null,
  "closeReason": null
}
```

`askedBy` and `answeredBy` are `agent` or `user`. `closeReason` is `reported` or `released` on a withdrawn question.

Routes:

- **Ask.** `POST /api/tasks/:id/report` `{ "state": "needs_input", "question": string, "options"?: string[], "reporter"?: Reporter, "requestId": string }` → 200 with `question: AgentQuestion`. It takes no `summary`, `reason`, references or `complete`. With no open claim it first takes the task over as a report does (`running`, `needs_input`, `failed`, `interrupted`, `cancelled`). The question is appended as a task note (`Question: <question>`, then `Options:` and one `- <option>` line each) with the caller session as its source. The task moves to `needs_input` (a same-state event when it already needs input), which sends the needs-input notification and shows the dashboard row. The claim stays open and its `reportedAt` refreshes.
- **Read.** `GET /api/tasks/:id/requests` on an agent-run task (`agentRun.active`) needs no session or connection. It lists the pending question in the session request shape, so the app answers both alike: `{id: "q<questionId>", kind: "question", title: "Agent asks", questions: [{id: "answer", prompt: <question>, options?: [{label}], custom: true}], createdAt}`, else `[]`. Agents read it with `list_requests` (CLI `task requests`) and `task_show`'s `agentInbox`.
- **Answer.** `POST /api/tasks/:id/requests/q<questionId>` (a person's route) with `{"answers": {"answer": [text]}}`, `{"option": label}` or `{"text": text}`: one nonblank answer → 200 `Task`. The answer is stored on the question and appended as a task note (`Answer: <text>`) by the person. The task moves back to `running` (event `answered by you`). `expectedStateRevision` guards it like a session answer.
- **Inbox.** Task detail (`GET /api/tasks/:id`) carries `agentInbox` while `agentRun` is non-null, else null: `{ "questions": AgentQuestion[], "messages": [{id, text, category?, createdAt}], "notes": [{id, text, category?, createdAt}] }`, each oldest first, for the claim `agentRun` shows. `messages` are the notes people wrote since the claim; `notes` the rest since the claim (the agent's progress, findings and reported outcome). Question and answer notes are in neither ([ADR 0027](../adr/0027-agent-run-work-in-the-app.md)). Each keeps the newest 100. `id` is the journal entry id; `category` is omitted when the note has none.

A person leaves the agent a message as an ordinary task note (`POST /api/tasks/:id/journal`), not through `POST /api/tasks/:id/messages`, which needs a session. `wait_task` with `messageAfter` (a journal entry id, 0 for any) returns once a newer one exists, and also when the claim ends.

## States

Pending, then answered, or withdrawn by a report that ends the claim (`reported`) or a release (`released`). One question pends per task.

## Errors

| Status | When |
| --- | --- |
| 400 | a blank or too long question, more than 10 options, a blank, repeated or too long option, a field of another report state, no `requestId`; an unknown question id in `answers` |
| 404 | no such task, or not the caller's to see; an answer to a question that no longer pends |
| 409 `question_pending` | another question pends; the error names it |
| 409 `self_session_question` | the task's own launched session, which asks through its harness or claims the task first |
| 409 `already_answered` | `expectedStateRevision`: the task no longer needs input at that revision, or the question is answered |
| 409 | the `requestId` was used with other content; a `done` task (`Task #N already finished; report it done or failed instead of asking.`); a `backlog` task: claim it first |

## Limits

A question and an answer are UTF-8, at most 16 KiB each. An option is at most 200 bytes, without surrounding spaces.

## Composes with

- **Task**: [claim](../api/agent-run.md#post-apitasksidclaim) it before asking; the answer puts it back to running.
- **Journal**: questions and answers are entries there.
- **Notify**: the needs-input [notification](../api/notifications.md) tells the user.
