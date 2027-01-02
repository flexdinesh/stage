# ADR 0020: Remove the one-shot start

Accepted on 2026-12-04. Recurring schedules stay. The schedule runner of
[ADR 0004](0004-queue-port.md) stays a reconciler over domain rows; it no
longer reads `tasks.start_at`.

**Amended on 2026-12-04 by [ADR 0024](0024-schedule-run-by.md):**
decision 3 covers schedules run by Stage. A fire of a schedule run by
agent records a `ready` run, which the launch pass does not read, and
launches nothing.
[Current contract](../reference/schedule.md#schedule-rules)

## Context

A backlog task could carry a one-shot start: a wall time and an IANA zone
(`startLocal` and `startTz` on HTTP and MCP, `--start-at` and `--tz` on the
CLI, "At time" under Start in the task drawer). The scheduler launched it
at that time, or late after downtime. Nobody used it. It cost a pair of
columns and a check, a validation rule set on every surface (zone, future
time, never with needs, a destination before saving), a fourth Start
option and its label, a row chip, a Scheduled group mixing tasks with
schedules, and a tree rule (a task with a start time was never ready).

Schedules reused it. A fire spawned a backlog task with
`start_at = fire_at`, and the one-shot pass launched it. That made the
launch crash-safe: a crash between spawn and launch left a due task the
next pass launched. Removing the one-shot start needs another crash-safe
mark.

## Decision

1. **No one-shot start.** A task starts now, waits in backlog, or a tree
   starts it. Recurring work is a schedule.
2. **Removed in step on every surface:**
   - HTTP: `startLocal` and `startTz` on task create or update (and on
     schedules, which share the task config body) are 400 `<field> was
     removed in API v9; tasks have no one-shot start (start it, or create a
     schedule for recurring work)`. Task JSON drops `startAt` and
     `startTz`. Breaking, inside the v9 series
     ([API v9 changes](../api/changes.md#api-v9-changes)).
   - MCP: `create_task` and `update_task` drop both arguments.
   - CLI: `task add` and `task edit` reject `--start-at` and `--tz`,
     naming the removal.
   - App: Start offers Now, Backlog and Repeat; an edit has no Start
     control. The row chip, the task detail "Starts" line and the timed
     tasks in the Scheduled group go; Scheduled lists the schedules due in
     24 hours.
3. **Spawned tasks launch from a derived mark.** A fire spawns a backlog
   task and records a `started` schedule run for it in one transaction.
   The scheduler then launches every task with a `started` run that is
   still `backlog`, unaccepted, never launched (`launch_attempt = 0`), not
   held and not closed, oldest fire first. A crash between spawn and launch
   leaves the same rows, so the next pass launches it. No new column. The
   `launching` detail reads `scheduled start, late by 12m` from the run's
   `fire_at`. A held task (destination or connection refused) still skips
   fires until it is started by hand or repaired. Run now's task (a
   `manual` run) is started by its request, never by the scheduler.
4. **Storage contract.** Paired migration 0063 `drop_start_at` journals a
   task event on each task with a user's pending one-shot start (a start
   time without a `started` run): it no longer starts at that time. Then it
   drops `tasks_due_start_idx`, `tasks_start_pair` and `tasks.start_at` and
   `start_tz` ([Storage](../storage.md#migrations)).

## Consequences and risks

- A pending one-shot start does not run. The journal event names the time
  so its owner can start the task by hand.
- Deleting a schedule deletes its runs. A task it spawned and had not
  launched yet stays in backlog instead of launching.
- A client that sends `startLocal` or `startTz` gets a 400 naming the
  removal. Old v9 clients that read `startAt` find it missing; the app and
  CLI ship with the server.
- Work attribution of a scheduled launch derives from the spawned task's
  creation event only; the `start_time` cause is gone.
