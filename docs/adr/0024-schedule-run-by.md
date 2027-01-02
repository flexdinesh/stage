# ADR 0024: Schedules run by Stage or agent

Accepted on 2026-12-04. Stage task #613 in tree #219 ("Agent-run
consolidation"). This ADR extends the `runBy` of
[ADR 0023](0023-run-by.md) to schedules. It amends decision 5 of
[ADR 0019](0019-tasks-without-a-connection.md) (a schedule with no
connection is a paused draft) and decision 3 of
[ADR 0020](0020-remove-one-shot-start.md) (every fire's task is launched).
[ADR 0025](0025-ready-work-and-exclusive-claims.md) amends
[Out of scope](#out-of-scope): a spawned task run by agent reads ready and
lists in ready work (`list_ready`, `claim_next`).
[Current contract](../reference/schedule.md#schedule-rules)

## Context

A schedule always spawned a task and launched it into a harness connection,
so it needed a connection and workspace, and one without them could only
be a paused draft. Stage now runs work two ways: Stage launches and
observes a session, or an agent pulls the work through the CLI, MCP or
HTTP, claims it and reports. Recurring work for an agent (a nightly triage
an agent picks up in its own harness, a weekly review a person hands to
whichever agent is free) had no schedule: a person had to create the task
by hand each time.

## Decision

### One setting

Schedules gain `runBy`, `stage` (default) or `agent`, as trees and
standalone tasks have it.

- **Run by Stage** is today's schedule: each fire spawns a task and the
  scheduler launches it. It needs a connection and workspace; without them
  it is a paused draft (ADR 0019).
- **Run by agent:** each fire spawns a standalone backlog task run by agent
  and launches nothing. It needs no connection or workspace and saves
  unpaused without them. A schedule that names a connection still needs its
  workspace (all or nothing), and the spawned task carries both, so a
  person can still Start it. A pin that no longer resolves skips the fire
  with the repair reason, as run by Stage.
- `runBy` changes at any time. Spawned tasks keep theirs. Switching an
  unpaused schedule with no connection to Stage is 409
  `destination_required` unless the same request pauses it.

### Fires and Run now

- A fire of a schedule run by agent records the new run outcome `ready`
  (task spawned for an agent to pick up) instead of `started`. The
  scheduler's launch pass reads only `started` runs, so nothing launches a
  `ready` task, and the history says what happened.
- Run now spawns the task and records a `manual` run in both modes; run by
  Stage the request starts it, run by agent it does not.

### Overlap

A fire is skipped while the previous spawned task is still active. Besides
a pending launch, `launching`, `running` and `needs_input`, a spawned task
run by agent that is `backlog`, unaccepted and not archived counts: it is
waiting for an agent (`#41 still waiting for an agent`). A claimed task is
`running`; one that asked the user is `needs_input`. Done (awaiting
review), failed, interrupted, cancelled and archived tasks do not block.

### Notifications

A fire of a schedule run by agent, and its Run now, notify `ready` on the
spawned task ("Ready to start", opening the task), on by default: work is
waiting for pickup. `schedule_started` stays for fires run by Stage, and
Run now run by Stage still notifies nothing. Skipped and missed fires
notify `schedule_skipped` in both modes.

### Runners

The per-connection schedule runners fire only schedules run by Stage. One
connection-independent runner fires schedules run by agent, with or without
a connection, and has no launch pass.

### Surfaces

| Surface | Change |
| --- | --- |
| HTTP | `runBy` on `POST /api/schedules` and `PATCH /api/schedules/:id` (invalid: 400); Schedule JSON `runBy`; ScheduleRun `outcome` adds `ready` |
| MCP | `create_schedule` and `update_schedule` take `runBy`; `run_schedule` describes both modes. Tool count unchanged |
| CLI | `schedule add|edit --run-by stage|agent`; `schedule ls` and `show` print run by; `schedule run` says when the task is ready for an agent |
| App | Run by (Stage, Agent) in the schedule form; the schedule header meta and row mark run by agent; Config shows Run by; Run now copy and result per mode; runs show `ready` |

Additive: the API version stays 9 ([API v9 changes](../api/changes.md#api-v9-changes)).

### Storage

Paired migration 0068 `schedule_run_by` expands: it adds `schedules.run_by`
(text, default `stage`, checked `stage` or `agent`) and widens the
`schedule_runs.outcome` check to allow `ready`. Every existing schedule
keeps launching. SQLite rebuilds `schedule_runs` (ids, sequence and index
kept); Postgres replaces the check.
[Storage](../storage.md#migrations)

### Out of scope

- ~~Readiness and the Ready group for standalone tasks run by agent, and
  pulling the next ready task (task #610). A spawned task reads as backlog
  run by agent until then; `claim_task` already takes it.~~ Done by
  [ADR 0025](0025-ready-work-and-exclusive-claims.md).
- A schedule that spawns a tree.

## Considered and dropped

- **Reuse `started` for agent fires.** No table rebuild, but the history
  would say "started" for a task nothing started, and the launch pass would
  have to filter on the task's `run_by`, launching a spawned task a person
  later switched to Stage.
- **Notify `schedule_started` for agent fires.** It is off by default and
  opens the schedule, not the work.
- **Clear the connection when switching to agent.** The connection lets a
  person start a spawned task; keeping it optional costs nothing.

## Relationships

- [ADR 0023](0023-run-by.md): extended to schedules. Its "Schedules take no
  run by" no longer holds.
- [ADR 0019](0019-tasks-without-a-connection.md): amended. A schedule with
  no connection is a draft only while run by Stage.
- [ADR 0020](0020-remove-one-shot-start.md): amended. The derived launch
  mark (a `started` run) covers fires run by Stage; fires run by agent
  record `ready` and launch nothing.
- [ADR 0016](0016-agent-run-tasks.md): spawned tasks are claimed and
  reported like any task run by agent.
- [ADR 0007](0007-harness-boundary.md): respected. Run by agent touches no
  harness.

## Consequences and risks

- An agent schedule nobody picks up skips every fire after the first; the
  skipped runs and `schedule_skipped` notifications show it.
- Clients that switch on run outcomes must handle `ready`; the app, CLI and
  MCP ship with the server.
- Rollback is not possible: migrations roll forward only.
