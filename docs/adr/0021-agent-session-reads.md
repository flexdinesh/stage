# ADR 0021: Agents read sessions, people write

Accepted on 2026-12-04. Stage task #602 in tree #219 ("Agent-run
consolidation"). This ADR amends the session interaction row and the
self-action guard of [ADR 0011](0011-agent-operation-parity.md), the
agent surfaces of [ADR 0014](0014-session-surface.md), the remaining
guards of [ADR 0016](0016-agent-run-tasks.md#one-way-to-finish) and first
answer wins in [ADR 0018](0018-remove-tree-steering.md#first-answer-wins).
[Current contract](../api/sessions.md#session-interaction-api-v6)

Superseded in part by [ADR 0033](0033-teams-v1.md#supersession-at-cutover)
(Teams v1), effective with its cutover (#911): on a shared server the agent
reads below narrow to work the agent's account can see, and live session
reads to the initiator's agents.

Amended by [ADR 0042](0042-pause-and-resume.md): an agent may resume a paused
session, which sends it one fixed message.

## Context

ADR 0011 let agents answer another task's pending requests, message its
session and, later, cancel, steer, edit and reorder its native queue. The
use was steering: one agent driving another's session. ADR 0018 removed
tree steering, and [ADR 0016](0016-agent-run-tasks.md) gave agents a
simpler way to run work: claim it, do it, report it. An agent that runs a
tree now runs each member itself rather than steering another session.

The write tools stayed: `respond_request`, `send_message` and the write
actions of `queued_messages`, their CLI commands and a self-action guard
for each. They widened what an agent could do to sessions it did not own
and carried a guard that only protected them.

## Decision

### Reads stay agent operations

`list_requests`, `get_session_activity` and `queued_messages` (now list
only) stay, on any task's session, the caller's own included. Since the
Teams v1 cutover (#911) [ADR 0033](0033-teams-v1.md#supersession-at-cutover)
narrows them in shared mode to sessions of work the agent's account can
see, and live session reads to the initiator's agents. CLI `task
requests`, `task activity` and `task queue` stay. `GET
/api/tasks/{id}/requests|queue|activity` stay agent routes.

### Writes are a person's

- MCP drops `respond_request` and `send_message`. `queued_messages` takes
  `{taskId}` and lists; its `action`, `id`, `text`, `before` and
  `callerSession` are gone (an extra property fails schema validation).
- The CLI drops `task respond` and `task send` (each now prints where the
  user answers, as `task preview|complete` do since ADR 0016) and `task
  queue --cancel|--steer|--edit|--move`, and `--expect-revision` with
  them.
- `POST /api/tasks/{id}/requests/{rid}`, `POST /api/tasks/{id}/messages`,
  `DELETE /api/tasks/{id}/queue/{qid}`, `POST
  /api/tasks/{id}/queue/{qid}/steer|move` and `PATCH
  /api/tasks/{id}/queue/{qid}` move from agent policy to human policy. In
  shared access an agent credential gets 403 `principal_forbidden`. In
  personal mode, where human routes admit any local caller, the handlers
  also refuse agent principals (a worker's agent gateway, the shared agent
  socket) and requests the CLI or MCP mark (`Stage-Tool-Transport: mcp`),
  as session search and folder browsing do. A plain local request still
  passes: best effort, like those routes.
- The app is unchanged: Requests, the composer and the queue under it
  keep their routes and behavior.
- Their journal events record the target task in `cause.taskId` and no
  caller session: human routes do not resolve `Stage-Caller-Session`.
  Stored events keep theirs.

### Self-action guard

`self_action_forbidden` now covers session actions (`run_action` with a
`taskId`) only: [ADR 0016](0016-agent-run-tasks.md#one-way-to-finish)
already dropped it on complete and reopen. The respond, send and queue
branches go with their agent callers, and the API's `selfAction` helper
with them.

### Session actions stay

`run_action` with a `taskId` (archive, settle) stays an agent operation
with its guard: it acts on a session's lifecycle in its harness, which an
orchestrating agent tidies after it reports, not on the conversation.

### First answer wins

Unchanged for people: the app's Requests and its Send while waiting for
input pass `expectedStateRevision`, and the HTTP routes keep it. Agents no
longer answer, so nothing on the agent surface carries it.

### API

Breaking for agents, still API v9 ([API v9 changes](../api/changes.md#api-v9-changes)).
No schema change and no migration. MCP lists 69 tools.

## Considered and dropped

- Keeping `queued_messages` with an `action` enum of only `list`: a field
  with one value carries no choice, and agents read the schema each
  session.
- Plain human routes without the personal-mode handler check: personal
  mode is the default, and there a worker's agent gateway would still
  reach the writes.
- Removing `run_action` for session actions: it is not steering, and its
  guard already keeps an agent off its own session.

## Consequences and risks

- An agent that waits on another session's question must leave it to the
  user. A notification and the needs-input row already ask the user.
- In personal mode a raw HTTP request to the product socket without the
  CLI or MCP marker still writes. Treat the check as a guard against
  mistakes, as ADR 0011 treats the self-action guard.
- Agents that called the removed tools get an unknown-tool error; the
  guide, the skill and the CLI help no longer name them.
