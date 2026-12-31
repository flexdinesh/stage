# ADR 0022: Claim replaces session adoption

Accepted on 2026-12-04. This ADR amends
[ADR 0016](0016-agent-run-tasks.md) (a claim is how a session tracks its
own work, and the adopted refusal is gone),
[ADR 0011](0011-agent-operation-parity.md) (the opening prompt and session
roster search rows), the session selection and tracking section of
[ADR 0010](0010-harness-workspaces-and-logical-projects.md#session-selection-and-tracking)
and the adopted-task prompt of [ADR 0014](0014-session-surface.md). It
respects [ADR 0007](0007-harness-boundary.md) and builds on
[ADR 0019](0019-tasks-without-a-connection.md): a create-and-claim needs
no harness connection, and on [ADR 0021](0021-agent-session-reads.md):
agents only read sessions. [ADR 0044](0044-machines-pages.md) lists a
machine's active sessions again, for people and read only; nothing here is
adopted or searched.
[Current contract](../api/agent-run.md#agent-run-tasks)

## Context

A session had two ways to get its work into Stage. Adoption bound an
existing session to a new task that Stage then observed; `afterMe` and
`needsSession` adopted the caller session implicitly so a dependent could
need it. A claim ([ADR 0016](0016-agent-run-tasks.md)) records that a
caller works a task and relies on its reports.

Two concepts served one goal. Adopted tasks had no prompt, so readiness,
edits, journals, acceptance, renames, claims and duplicates each carried
an adopted branch, and the opening-prompt read existed to show what the
session had been asked. An adopted task could not be claimed. The Track
session UI needed a roster search that every adapter and remote worker
had to implement for one picker.

## Decision

1. **Create and claim.** `create_task` with `claim: true` (CLI
   `task add --claim`, HTTP `POST /api/tasks` with `"claim": true`) creates
   the task and opens the caller's claim in one transaction, then returns
   the claim shape: 201 `{task, brief, created: true}`. The task runs
   without a launch and, as any backlog task, needs no connection. The claim gates of ADR 0016 apply; a refused claim
   creates nothing. It cannot also start (400). The
   caller session is provenance only; a request naming none is valid.
2. **Work after your own.** To run something after its own work, a session
   creates and claims its task, then creates the dependent with `needs` on
   it. `report_task` done completes the task, which releases the dependent. This replaces `afterMe`
   (CLI `--after-me`) and `needsSession`; `needsSession` is a 400 that
   names the replacement.
3. **Session context.** `get_context` resolves a session's task: the task
   it runs, else the newest open claim it holds.
4. **Removed.** `adopt_session` (CLI `sessions adopt`, HTTP
   `POST /api/connections/{c}/sessions/{id}/adopt`) and its preview; the
   opening-prompt read (`get_opening_prompt`, `task opening-prompt`,
   `GET /api/tasks/{id}/opening-prompt`); session roster search
   (`GET /api/connections/{c}/sessions?q=`, the `sessionSearch` operation,
   adapter search and the worker kinds); the `adopt`, `opening` and
   `sessionSearch` operation declarations; the Track session UI (connection
   rows, inbox waiting rows, the tree's add-session drawer, the session
   page's Adopt as task, the tracked-session chip). Stage drops those
   operations when an older worker still declares them. Inbox waiting rows
   for untracked sessions stay, without Track.
5. **History.** Migration 0064 marks every adopted task as recorded work
   and drops `tasks.adopted`. Former adopted tasks read as ordinary tasks
   with their session and journal; no code path refuses or special-cases
   them. Their prompt stays empty, which ADR 0019 allows: Start sends the
   title, Duplicate copies it and a title edit renames the session where
   the harness offers it.
6. **Wraps.** A harness that wraps another refuses its sessions without
   offering adoption: Stage follows them through the wrapping harness.

## Consequences

- One way to track work: a claim. Every claimable task can be tracked,
  and dependents use ordinary needs.
- Stage no longer binds an existing session as an observed task. A
  session's work is tracked by what it reports, not by observing it.
- Adapters and workers implement no session search or opening-prompt
  read.
- A former adopted task started again launches a new session with its
  title as the prompt; its first session stays in history.
