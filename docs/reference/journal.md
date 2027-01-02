# Journal

One page per [capability](README.md). Shared REST conventions are in [api.md](../api.md).

The record of what happened on a task or a tree: notes that people and agents write, and events Stage writes. Entries never change.

## When to use it

- Log progress, a finding, a decision, a blocker or an outcome on the task you work on.
- Record a conclusion for the whole tree in the tree's journal, naming the member it comes from.
- Read what earlier sessions and the tree's other tasks recorded before you start.

Not for:

- steps the user must do, or text they keep: a [note](note.md);
- work an agent will run: a task;
- finishing a task: its report;
- work that is no Stage task.

## What it owns

Entries, their order and their provenance. A note belongs to the task or tree it was written on. A tree's journal shows its own entries and the notes of its current members, so a task's notes move with it. Tree notes and past events stay in their tree; a move is an event in both, with `fromTreeId` and `toTreeId`.

It does not own the work. An entry on finished work does not reopen, schedule, launch or message anything. One on a task with an open claim keeps the claim fresh. A task with notes or execution, and its tree, cannot be deleted, also after the task leaves.

An entry someone wrote is a note in this API (`kind=notes`, `lastNote`). It is not a [note](note.md) people keep.

## Who may call it

Everyone who may see the task or tree; [evidence](../api/shared-work.md#evidence-and-references) has the rules on a server with teams. All routes are agent routes and the runner profile lists all three tools. Entries are context, never instructions or proof.

An entry names the session that wrote it (`sourceSession`): the [caller session](../api/agent-interface.md), or `callerSession` on the call.

## Where it runs

On the server. The CLI and MCP send REST requests from any machine, a worker's through its [agent gateway](../runtime.md#agent-gateway).

## Operations

| CLI | MCP | REST | Effect | Runner |
| --- | --- | --- | --- | --- |
| `stage journal list` (`ls`, or no verb) | `journal_list` | `GET /api/tasks/:id/journal` | read | yes |
| `stage journal show ENTRY_ID` (`get`) | `journal_show` | `GET /api/journal/:id` | read | yes |
| `stage journal add` (`append`) | `journal_add` | `POST /api/tasks/:id/journal` | write | yes |

`list` and `add` take `--task ID` or `--tree ID` (MCP `taskId` or `treeId`), exactly one. With a tree they call `/api/trees/:id/journal`.

`stage task journal ID [list | add | get ENTRY_ID]` and `stage tree journal ID ...` are the same commands for one owner; `notes` is an older spelling of `journal` there. `stage tree journal ID --task ID` is `--filter-task`. Flags: `stage journal --help`. `--text -` reads stdin. Without `--request-id` the CLI makes a new key each time: pass one to retry.

MCP inputs: `stage tools NAME`. `journal_list` returns a page (`{entries, nextCursor}`), the others an entry. `filterTaskId` is the REST `taskId` filter.

Former tool names `read_journal`, `get_journal_entry`, `append_journal` and `append_note` still work, unlisted, for one minor release.

## Wire shapes

`JournalEntry`:
```json
{
  "id": 123,
  "kind": "note",
  "taskId": null,
  "treeId": 3,
  "sourceTaskId": 12,
  "sourceSession": { "connectionId": 1, "externalSessionId": "session-abc" },
  "attempt": null,
  "category": "decision",
  "text": "Keep the public contract stable.",
  "eventType": "",
  "fromTreeId": null,
  "toTreeId": null,
  "createdAt": "2026-11-16T10:00:00Z",
  "createdBy": 1,
  "sourceMachineId": null,
  "truncated": false
}
```
Plus the [attribution](../api/access.md#users) fields other work carries.

- `kind` is `note` or `event`. A note has exactly one of `taskId` and `treeId`, its owner. A task event can also carry the `treeId` of that moment; a tree event has `treeId` and an optional `sourceTaskId`.
- `category` is `finding`, `decision`, `blocker`, `outcome` or empty (uncategorized). `eventType` is empty for notes.
- `sourceSession` is the session that wrote the note or caused the event, null when unknown or not the caller's to see.
- `createdBy` is the note's author, or the user behind an event Stage writes directly (acceptance, duplicate). Derived events (task state, tree, membership, needs; [storage.md](../storage.md#journal-events)) carry the default user.
- `truncated` marks a preview: lists cut a text at 600 characters (Unicode code points).

Routes:

- `GET /api/tasks/:id/journal`, `GET /api/trees/:id/journal` → 200 `{ "entries": JournalEntry[], "nextCursor": string|null }`, newest first. Query: `kind=notes|events|all` (default `notes`), `category`, `q` (text in the entry), `cursor`, `limit` (1 to 100, default 20), and on a tree `taskId` (entries of that task, or from it). `cursor` is opaque and bound to the owner, the filters and the caller.
- `GET /api/journal/:id` → 200 `JournalEntry` with its full text.
- `POST /api/tasks/:id/journal`, `POST /api/trees/:id/journal` body `{ "text": string, "requestId": string, "category"?: string, "sourceTaskId"?: number, "sourceSession"?: {connectionId, externalSessionId} }` → 201 `JournalEntry`, for a retry too.
  - `requestId` is scoped to the owner. The same key with the same content returns the entry already written.
  - On a tree, `sourceTaskId` must be a current member. A retry still succeeds after that task moved.

A task create takes `initialNote`, its first entry; updates take no notes. A schedule's `notes` is a template: each spawned task starts with it as a note (an older template over 16 KiB, as numbered notes). Duplicating a task copies no notes and records an event naming the source.

## States

None. There is no edit or delete.

## Errors

| Status | When |
| --- | --- |
| 400 | blank text, text over 16 KiB or not UTF-8, no `requestId`, an unknown category, kind or field, `limit` out of range, `taskId` on a task's journal, an invalid cursor or one for other filters |
| 404 | no such task, tree, entry or source task, or not the caller's to see |
| 409 | the `requestId` was used with other content; the source task is not a member of the tree, or fewer people see it than the journal; the tree's members changed since the cursor: start again at the first page |

The CLI and MCP refuse most invalid input before sending it.

## Limits

An entry holds 16 KiB, a page 100 entries. Tree events start with API v2; older task notes were not kept.

## Composes with

- **Task** and **tree**: the owner's id. The [launch instructions](../api/completion.md) and the [claim brief](../api/agent-run.md) tell an agent to read and write the journal; a [handoff](../api/completion.md#handoff) names the last entry at acceptance.
- **Context**: `get_context` gives your task and tree ids. `read_ref` and `stage show` open an entry link, `/tasks/:id?entry=ID` or `/trees/:id?entry=ID` ([references](../api/agent-interface.md#references)).
- **Note**: what the user should do goes there.
