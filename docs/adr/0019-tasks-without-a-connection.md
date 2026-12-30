# ADR 0019: Tasks and schedules without a harness connection

Accepted on 2026-12-03. This ADR amends decision 12 of
[ADR 0007](0007-harness-boundary.md) ("No default harness"): `connectionId`
is no longer required to save a task or schedule. It builds on
[ADR 0016](0016-agent-run-tasks.md): claiming already needs no connection.

**Amended on 2026-12-04 by [ADR 0023](0023-run-by.md):** start mode is
replaced by run by. An auto tree below reads a tree run by Stage; a
connection-less member reads ready whoever runs its tree.

**Amended on 2026-12-04 by [ADR 0024](0024-schedule-run-by.md):**
decision 5 holds only for a schedule run by Stage. A schedule run by agent
needs no connection or workspace and saves unpaused; its fires spawn tasks
for an agent and launch nothing.
[Current contract](../api/tasks.md#tasks)

## Context

A task or schedule had to name a harness connection on create and edit
(400 `connectionId is required: choose a harness connection`). Stage is now
run two ways: Stage launches a task into a harness connection, or an agent
in any harness pulls the work through the CLI, MCP or HTTP, claims it and
reports. A backlog item for whichever agent picks it up has no connection
to name, and an install with no connection at all could not plan work.

Agent tools hid the requirement by borrowing the caller session's
connection for backlog, so an agent's plan was silently tied to its own
harness.

## Decision

1. **Optional connection.** Task and schedule create and edit accept no
   `connectionId` (omitted or `null`). A task then needs only a project and
   a title. Task JSON returns `connectionId: null`, `harness: null`,
   `connectionActive: false` and `connectionLabel: ""`; schedule JSON
   returns `connectionId: null`.
2. **No connection, no destination.** Without a connection there is no
   workspace, no binding, no one-shot start and an empty execution config.
   Sending any of them without a connection is 409 `destination_required`.
   PATCH `connectionId: null` (backlog only) clears the connection, its
   workspace and the execution config.
3. **Starting needs both.** Start, Start ready, an auto tree release and a
   schedule fire are Stage-run launches: they need a connection and a
   workspace and answer `destination_required` otherwise. Claim, report and
   release need neither.
4. **Prompt optional.** The prompt is optional on create and edit. A launch
   with a blank prompt sends the title; the claim brief prints
   `(no prompt)`.
5. **Schedules are all or nothing.** A schedule names a connection and a
   workspace, or neither. One with neither is a draft: it saves only paused,
   and resuming it or Run now is 409 `destination_required`. Clearing the
   connection of an unpaused schedule is 409 unless the same request pauses
   it.
6. **Ready without a harness.** Stage cannot launch a tree member with no
   connection, so once its needs are completed it reads `ready` in either
   start mode, with the readiness episode and `ready` notification, for a
   person or agent to pick up. Ready marking runs in one
   connection-independent pass (not inside each connection's release
   runner), so it works with zero connections. Each connection's release
   runner launches only members on that connection.
7. **No borrowed connection.** MCP `create_task`, `create_schedule` and the
   CLI no longer default a missing connection to the caller session's. MCP
   `update_task` and `update_schedule` take `connectionId: null`; the CLI
   adds `task edit --no-connection` and `schedule edit --no-connection`.
8. **Storage.** Paired migration 0062 `optional_connection` makes
   `tasks.connection_id` and `schedules.connection_id` nullable with no
   default. Expand only; existing rows keep their connection.

The API stays at v9: the series ships its breaking changes as v9
([API v9 changes](../api/changes.md#api-v9-changes)).

## Considered and dropped

- **Keep the caller fallback.** It ties an agent's plan to its own harness
  and hides that from the agent and the person.
- **Fire connection-less schedules as skipped runs.** A notification on
  every fire for a template nobody can run is noise, and it needs a
  connection-less schedule runner. Schedules that hand work to an agent are
  a separate decision.
- **Require a prompt.** A backlog item is often only a title until someone
  picks it up.

## Consequences and risks

- Clients that read `connectionId` or `harness` as always set must handle
  null. The app, CLI and MCP ship with this change.
- Agents that relied on inheriting their connection now create backlog with
  no harness. Starting it answers `destination_required` with the steps to
  choose a connection and workspace.
- A connection-less member of an auto tree waits as ready instead of
  launching. Choosing a harness and workspace lets Stage start it.
