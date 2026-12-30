# ADR 0030: One task status

Accepted on 2026-12-05 (task 641). This ADR makes completion terminal,
gives every task one status, and amends the acceptance contract
([API v4](../api/completion.md#user-acceptance-api-v4)) and the
[self-report rule of ADR 0016](0016-agent-run-tasks.md#self-report). It
respects [ADR 0007](0007-harness-boundary.md): a session's follow-up turn
stays the harness's; Stage shows it and changes nothing in the harness.
[Current contract](../api/completion.md#user-acceptance-api-v4)

## Context

A task carried two statuses. Execution `state` recorded the run, and
`acceptanceId` recorded completion, and nothing kept them consistent: a
completed task's session could take a follow-up turn, observations moved
`state` back to `running`, and the app showed two chips ("completed" and
"running") on one row, listed under Running.

Task #626 showed where that ends. Its agent reported the plan done, which
completed the task. The user asked the same session to implement it, and
the follow-up turn moved the task back to running. When the agent reported
done again, the report hit the rule that a done self-report on completed
work only adds a note: the task stayed running. That report also held
every later observation of its execution, so the session's `done` was
stored and ignored, and the task read running indefinitely.

## Decision

- **Completion is terminal.** Once a task has a current acceptance, its
  session's observations are stored but change neither its state nor its
  acceptance, as for a task an agent claimed. `TransitionTask` refuses an
  accepted task into `launching`, `running` or `needs_input` (409 `Task is
  completed. Reopen it before starting work.`). Invariant: an accepted
  task's state has ended. To track new work in Stage, reopen.
- **One status.** Task JSON adds `status`, derived on read:
  `completed` while accepted; else `to_review` for `done`; else a backlog
  task's `readiness` (`ready`, `blocked`) when set; else `state`. Values:
  `backlog`, `ready`, `blocked`, `launching`, `running`, `needs_input`,
  `to_review`, `failed`, `interrupted`, `cancelled`, `completed`. The app
  shows one chip from it (a ready task its connection cannot launch still
  reads `backlog`, a client-side check); CLI rows and `list_tasks` rows
  print it. `state` and the acceptance fields stay for detail.
- **Follow-up turns are session activity.** Task JSON adds
  `sessionActivity`: on a completed task, `active` while its current
  session's last observation is running (or launching), `needs_input`
  while it asks; null otherwise. The app shows it as neutral metadata
  ("session active", "session needs input"): no chip, no hue. A follow-up
  turn that newly needs input records one needs-input notification for
  the task. It does not count in the needs-input badge or the Dashboard's
  Needs input group: the task's status stays completed.
- **A later done report replaces the result.** A `done` report on a
  completed task, from its own session, another session, an agent or a
  person, records a new acceptance revision with the report as its
  result: no claim on the work, no takeover, no state change. The event
  reads `reported done by agent|you; result replaced (revision N)`; the
  response sets `replaced: true` and `acceptanceId`. Review required holds
  an agent's: the note keeps its summary and the event reads `reported
  done by agent; already completed; review required`. A `failed` or
  `needs_input` report on a completed task is still 409.
- **Repair.** Paired migration 0074 `completion_terminal` moves accepted
  tasks in `launching`, `running` or `needs_input` to `done`, bumps their
  state revision, sets a missing `finished_at`, and records the system
  event `completed; follow-up execution no longer moves state`.

## Consequences

- A completed task never lists under Running or Needs input, and its row
  shows one chip.
- Work a session does after completion is not task state. Stage shows it
  as metadata and notifies a question; the harness keeps the session.
- The accepted result follows the latest done report. Revision history
  and the event keep every earlier result.
- Launched dependents keep the result pinned at their launch; unlaunched
  ones get the newest in their handoff.

Considered and dropped:

- **Display only.** Derive one chip in the app and keep both axes free.
  It left contradictory data (a completed task in `running`) for the CLI,
  MCP and the Dashboard groups.
- **A follow-up turn reopens the task.** Honest about new work, but a
  casual follow-up ("thanks") reopened completed work and held unlaunched
  dependents again.
- **One stored status column.** The cleanest model, but a large two-engine
  migration and a breaking API change for no behavior the derived field
  lacks.
