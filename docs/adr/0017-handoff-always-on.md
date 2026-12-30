# ADR 0017: Handoff always on

Accepted on 2026-12-03. This ADR amends the task claim brief of
[ADR 0016](0016-agent-run-tasks.md#task-claim): the brief carries each
accepted need's handoff for every task. Everything else in ADR 0016 stays.
[Current contract](../api/completion.md#handoff)

## Context

A task with needs appended one handoff block per accepted need to its
launch prompt: the need's accepted result, branch, worktree, journal
references and session link. A per-task `handoff` toggle (default on;
HTTP, MCP `create_task`/`update_task`, CLI `--handoff`, a "Hand off
context" checkbox in the app) could turn it off. Nobody turned it off.

Stage now runs work one of two ways: it launches a session, or an agent
claims the task and runs it ([ADR 0016](0016-agent-run-tasks.md)). Either
way the work needs its needs' results. A toggle that removes them is a
setting with no use, one more field on every surface, and a way for a
claim brief to arrive without the context its launch would have had.

## Decision

1. **Handoff is always on.** Every launch of a task with needs appends one
   handoff block per accepted need, and every claim brief carries the same
   blocks. The tree brief already lists each completed member's accepted
   result and is unchanged.
2. **The toggle is removed** from every surface, in step:
   - HTTP: `handoff` on task create or update (and on schedules, which
     shared the task config body) is 400 `handoff was removed in API v9`.
     Task JSON drops `handoff`. Breaking, inside the v9 series
     ([API v9 changes](../api/changes.md#api-v9-changes)).
   - MCP: `create_task` and `update_task` drop the argument; it fails
     schema validation.
   - CLI: `task add` and `task edit` drop `--handoff` (an unknown flag);
     `task show` drops its `handoff  on|off` line.
   - App: the "Hand off context" checkbox leaves the task drawer, the Tree
     panel and the tree view side panel. The Prompt panel's
     `+ on launch: handoff from #N` line shows for every backlog task with
     needs.
3. **Records stay.** `currentHandoffs` on task reads, `task_handoffs`, the
   sent and skipped history and `stage task show`'s per-need lines are
   unchanged.
4. **Storage contract.** Paired migration 0060 `handoff_always_on` journals
   a task event on each task saved with handoff off that has needs and can
   still start (backlog, failed, interrupted or cancelled, not archived),
   then drops `tasks.handoff`. Nothing replaces the column, so one
   migration both stops the reads and drops it, as 0034 did
   ([Storage](../storage.md#migrations)).

## Consequences and risks

- A task saved with handoff off launches with its needs' results. The
  journal event says so on every task that can still start.
- A client that sends `handoff` gets a 400 naming the removal rather than a
  silent change. Old v9 clients that read `handoff` from task JSON find it
  missing; the app and CLI ship with the server.
- A prompt can no longer opt out of the handoff's length. The per-need
  reply budget (`min(4000, max(1000, 8000 / sources))`) bounds it.
