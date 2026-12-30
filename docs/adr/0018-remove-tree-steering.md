# ADR 0018: Remove tree steering

Accepted on 2026-12-03. Stage task #601 in tree #219 ("Agent-run
consolidation"). This ADR supersedes [ADR 0013](0013-tree-steering.md)
and amends [ADR 0016](0016-agent-run-tasks.md). It keeps first answer wins
from ADR 0013, which now lives here.
[ADR 0021](0021-agent-session-reads.md) amends
[First answer wins](#first-answer-wins): only people answer.
[Current contract](../api/changes.md#api-v9-changes)

## Context

ADR 0013 gave a tree one steerer: a standalone task bound to the tree that
received digests of member changes, answered and accepted members, held
the user's needs-input notifications for a while and was completed by
Stage when the tree finished. It has no use in practice. It added a
binding, an outbox, a dispatcher, a notification hold, a launch brief and
a playbook snippet, four MCP tools and five CLI commands, and every member
change paid for an enqueue.

[ADR 0016](0016-agent-run-tasks.md) covers the same need more simply. An
agent that runs a tree claims it (`claim_tree`), reads the tree brief,
claims and works each member and reports the outcome. Stage launches
nothing for a claimed tree, so no digests or holds are needed: the agent
already knows what it is doing.

## Decision

### What goes

Everything ADR 0013 added except first answer wins:

- The steerer binding, the steering brief (with the `steering-playbook`
  snippet and `currentSteering`), the steering events outbox, its feed and
  digest delivery, and tree finish auto-completing the steerer.
- The notification hold (`steeringHoldSeconds`, `hold` on Task JSON,
  `notifications.note`, the held chip) and `escalate_to_user`.
- The acceptance actor "steerer #N".
- Routes `POST` and `DELETE /api/trees/{id}/steerer`,
  `GET /api/trees/{id}/steering/events` and `POST /api/tasks/{id}/escalate`
  (now 404), and `steeringHoldSeconds` on `PATCH /api/trees/{id}`.
- MCP tools `set_tree_steerer`, `end_tree_steering`, `get_steering_events`
  and `escalate_to_user`; `update_tree` loses `steeringHoldSeconds` and
  `get_context` loses `steeringTreeId`. MCP lists 73 tools.
- CLI `stage tree steer`, `stage tree unsteer`, `stage tree
  steering-events`, `stage task escalate` and `stage tree edit --hold`.
- Task JSON `steering` and `hold`; Tree JSON `steerer` and
  `steeringHoldSeconds`; error codes `steerer_exists`,
  `steerer_not_member`, `no_steerer` and `not_steerer`.
- ADR 0016's exclusions: a claimed tree no longer refuses a steerer, a
  tree claim no longer checks for one, and a task claim no longer refuses
  a task that steers a tree.

Needs-input notifications go straight to the user again, with no hold.

### First answer wins

Kept from [ADR 0013](0013-tree-steering.md#first-answer-wins), unchanged
except that the steerer is gone. The user and any agent can answer a task
that needs input; the first answer through Stage wins.

- `tasks.state_revision` is bumped on every real state transition;
  `tasks.answered_revision` records the revision last answered.
- `send` and `respond` take an optional `expectedStateRevision`. With it,
  the coordinator takes a per-task lock and requires `needs_input`, a
  matching revision and no answer at that revision, else 409
  `already_answered {state, stateRevision}`. Success sets
  `answered_revision`.
- The app's Reply and Requests pass it. ~~Agents pass it through
  `send_message` and `respond_request` (CLI `--expect-revision`).~~
  Removed by [ADR 0021](0021-agent-session-reads.md).
- Answers typed directly inside a harness cannot be prevented. Stage sees
  them only as the task's next state.

### API

The API version stays 9: later breaking changes in this coordinated
series ship as v9 ([API v9 changes](../api/changes.md#api-v9-changes)).

### Storage

Paired migration 0061 `drop_tree_steering` contracts both engines: it
drops `notification_holds`, `steering_events`, `steering_launch_context`,
`tree_steerers`, `task_trees.steering_hold_seconds` and
`notifications.note`, and deletes the snippet named `steering-playbook`.
`tasks.state_revision` and `answered_revision` stay. Tree journal rows of
type `steering_started`, `steering_replaced`, `steering_ended` and
`steering_hold_changed` stay as plain history.
[Storage](../storage.md#tree-steering-removed)

### Relationships

- [ADR 0013](0013-tree-steering.md): superseded. Its body stays as
  history; first answer wins moves here.
- [ADR 0016](0016-agent-run-tasks.md): amended. Its steering exclusions
  are gone; an agent that claims a tree replaces a steerer.
- [ADR 0005 decision 18](0005-claude-code-harness.md) and
  [ADR 0006 decision 7](0006-codex-app-server-harness.md): their ADR 0013
  amendments no longer apply to steering, since Stage sends no steering
  digests. Agent sends under [ADR 0011](0011-agent-operation-parity.md)
  remain, and so do Codex respond and send.
- [ADR 0014](0014-session-surface.md): unrelated. Session Steer, Queue and
  promote to steer stay.

## Consequences and risks

- A tree member's needs input always reaches the user at once. A tree an
  agent runs gets no Stage-pushed updates; the agent polls with
  `get_tree`, `wait_task` or the tree brief.
- Existing steerer bindings, their events and held notifications are
  dropped with their tables. A notification held at upgrade time is never
  recorded; its task still reads needs input.
- A former steerer task stays an ordinary standalone task with its
  history.
- Rollback is not possible: migrations roll forward only, and the dropped
  data is gone.
- Fewer tables, four fewer MCP tools, no dispatcher or hold release loop.
