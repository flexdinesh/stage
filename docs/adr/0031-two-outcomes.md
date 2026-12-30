# ADR 0031: Two outcomes

Accepted on 2026-12-09. This ADR gives tasks and trees two outcomes,
completed and closed, collapses a task's one status
([ADR 0030](0030-one-task-status.md)) from eleven values to seven and
replaces a tree's `done` and `archived` statuses. It respects
[ADR 0007](0007-harness-boundary.md): closing changes Stage's record only;
the harness keeps its sessions.
[Current contract](../api/completion.md#outcomes)

Amended on 2026-12-29: lists follow the outcome. `finished=true` lists
completed and closed tasks (it listed archived tasks and members of finished
trees, so a completed standalone task was missing from it), the default lists
only work left, and archived work without an outcome is only in `all`. Tree
`status=finished` follows the same rule. The app's segment reads Open |
Completed | All; closed work lists under Completed, and Open drops its
Completed (last 7 days) group.

## Context

Work ends in two ways: it was done, or a decision was made not to do it (or
to throw away what was done). Stage had one: completion. A person could
complete a cancelled or failed task, which then read completed in green and
handed its "result" to dependents. A tree's Mark done left its members in
backlog or failed, so they never reached Completed, and Archive was a third
end state that also meant "hide".

Eleven task statuses (`backlog`, `ready`, `blocked`, `launching`, `running`,
`needs_input`, `to_review`, `failed`, `interrupted`, `cancelled`,
`completed`) were more than a person needs to scan.

## Decision

### Task status: seven values

`status` is derived on read, in this order: `closed` while `closedAt` is
set; `completed` while accepted; `to_review` for an unaccepted `done` run;
`running` for `launching` and `running`; `failed` for `failed`,
`interrupted` and `cancelled`; `needs_input`; else `backlog`.

The stored execution `state` stays (it is the harness contract). The detail
the chip no longer carries is a tag: `ready`, `blocked`, `blocked · need #N
closed`, `launching`, `interrupted`, `cancelled`.

### Closed

- A task is closed by a person or an agent, from any status except
  `running` and `needs_input` (and `launching`): 409 `Stop it first`. An
  agent gives a reason; a person may. A completed task must be reopened
  first. Closing keeps its execution state, notes and tree position.
- Closed is not an acceptance. A closed need never releases its dependents:
  they read blocked, and `closedNeeds` names it. Remove the need or close
  the dependent.
- A closed task refuses state changes, claims, reports, edits and Start
  (409 `finished`); notes are kept.
- Provenance: `closedBy` and `completedBy` are `user`, `agent` or `system`
  (an inferred completion, or a member closed with its tree by a migration).
- Review required: an agent's close is held. Stage appends the note `Close
  proposed by agent: <reason>`, records the event, and leaves the status
  unchanged for a person.

### Trees: open, completed, closed

- `status` is `open`, `completed` or `closed`. Archive is a separate flag
  (`archivedAt`) that hides a tree from default lists; it changes nothing
  else.
- **Complete tree** and **Close tree** set the outcome. Every member not
  completed or closed is closed with it (`closedWithTree`). Refused while a
  member is launching, running or needs input.
- **Reopen tree** reopens the tree and the members closed with it; members
  closed on their own stay closed.
- A finished tree refuses changes to it and its members (409 `finished`),
  naming who finished it, when and why: `Tree 12 was closed by a person on
  2026-12-09: "approach abandoned". It accepts no changes; notes are kept.`
- An open tree whose every member is completed or closed still reads
  completed in lists.

### Who reopens

An agent cannot reopen a task or tree a person completed or closed
(403 `reopen_forbidden`). It may reopen what an agent or Stage finished.
Switching outcome means reopening first.

### Interfaces

- HTTP `POST /api/tasks/:id/close`, `POST /api/trees/:id/complete|close|
  reopen|archive|unarchive`. `PATCH /api/trees/:id` drops `status`.
- Reports: `state: "completed"` replaces `"done"`; `state: "closed"` closes
  with `summary` as the reason. MCP `close_task`, `complete_tree`,
  `close_tree`, `reopen_tree`, `update_tree.archived`; CLI `stage task
  complete|close`, `stage tree complete|close|reopen|archive`. No aliases:
  Stage has no users to migrate.
- Task lists: `finished` replaces `closed`. `completed=true` lists both
  outcomes; the completion time of a closed task is `closedAt`.
- Tree lists: `status` is `active`, `completed`, `closed`, `archived`,
  `finished` or `all`. Counts: `total`, `backlog`, `blocked`, `ready`,
  `running`, `needsInput`, `toReview`, `failed`, `completed`, `closed`.
- The app's Open | Closed | All segment reads Open | Finished | All.

### Storage

Paired migration 0075 `two_outcomes` adds `tasks.closed_at`, `closed_by`,
`close_reason` and `closed_with_tree`; replaces `task_trees.status` with
`open|completed|closed` (`done` and `archived` read `closed`), renames
`closed_at` to `finished_at`, and adds `archived_at`, `finished_by` and
`finish_reason`. Members of done or archived trees that were not completed
are closed with the tree, by `system`. Expand and contract ship together:
Stage has no users yet.

## Consequences

- Completed groups list both outcomes; a closed row is grey with a muted
  title, a completed one green. One Completed stat cell counts both.
- No notification is recorded for a close: a new notification event would
  rebuild the SQLite notifications table for little gain. A held close is
  read in the task's journal.
- The API stays v9: later breaking changes in this series ship as v9.

Considered and dropped:

- **Close as an acceptance outcome.** It reuses revisions, but every
  release query would have to tell outcomes apart; a closed task with no
  acceptance stays unmet for free.
- **A resolution field on completion (Jira).** Closed would read completed
  wherever the field was ignored.
