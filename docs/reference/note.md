# Note

One page per [capability](README.md). Shared REST conventions are in [api.md](../api.md).

A note is markdown that the user and their agents keep: a title and a text, with an optional project and task ([ADR 0043](../adr/0043-notes.md)). A line `- [ ] step` is a checklist item the user ticks in Stage.

## When to use it

- The user asks to write, read, change or put away a note or checklist.
- The task you work on needs steps only a person can do (a secret, a DNS change, an approval, a check on a real device). Add them to the task's open note, or create one with its `taskId`.

Not for:

- what happened on a task: the journal;
- work an agent will run: a task;
- your own to-do list, plan or report.

An agent edits, archives or deletes a note the user wrote only when asked.

## What it owns

Title, text, checklist, links to a project and a task, pin and archive. The checklist is in the text: there are no item records.

It does not own the work. A note has no harness, session or state, is never ready, claimed or launched, sends no notification, and its open items never hold the linked task back.

## Who may call it

Every person and agent that may see the note: on a server with teams, its [visibility](../api/shared-work.md#visibility) decides. All routes are agent routes, and the runner profile lists the operations marked below.

On a personal server a request is an agent's when it carries `Stage-Tool-Transport: mcp`. MCP always sends it, the CLI on note writes from an agent's session.

## Where it runs

On the server. The CLI and MCP send REST requests from any machine, a worker's through its [agent gateway](../runtime.md#agent-gateway).

## Operations

| CLI | MCP | REST | Effect | Runner |
| --- | --- | --- | --- | --- |
| `stage note list` (`ls`, or no verb) | `note_list` | `GET /api/notes` | read | yes |
| `stage note show ID` (`get`) | `note_show` | `GET /api/notes/:id` | read | yes |
| `stage note create` (`add`, `new`) | `note_create` | `POST /api/notes` | write | yes |
| `stage note edit ID` (`update`) | `note_edit` | `PATCH /api/notes/:id` | write | yes |
| `stage note tick ID ITEM...` | `note_tick` | `POST /api/notes/:id/tick` | write | no |
| `stage note archive ID` | `note_archive` | `PATCH /api/notes/:id` | write | no |
| `stage note delete ID` (`rm`) | `note_delete` | `DELETE /api/notes/:id` | destructive | no |

CLI only, over the same operations: `append`, `pin` and `unpin` (edit), `untick` (tick), `restore` (archive). Flags: `stage note --help`. Text comes from `--body`, `--body-file` or stdin (`-`); an argument that starts with `- ` is text, not a flag. `note show --raw` prints only the markdown.

MCP inputs: `stage tools NAME`. Every tool returns the note, except `note_list` (`{notes}`, without their text) and `note_delete` (`{deleted, id}`).

Former tool names `list_notes`, `get_note`, `create_note`, `edit_note`, `tick_note_items`, `archive_note` and `delete_note` still work, unlisted, for one minor release.

## Wire shapes

`Note`:
```json
{
  "id": 3,
  "title": "Before card payments go live",
  "body": "These need your account.\n\n- [x] Create the live keys\n- [ ] Add `STRIPE_KEY` to the production secrets",
  "projectId": 2,
  "projectTitle": "app",
  "taskId": 12,
  "taskTitle": "Add card payments",
  "pinned": false,
  "archivedAt": null,
  "items": [
    { "n": 1, "line": 3, "text": "Create the live keys", "done": true },
    { "n": 2, "line": 4, "text": "Add `STRIPE_KEY` to the production secrets", "done": false }
  ],
  "unticked": 1,
  "revision": 4,
  "createdBy": 1,
  "createdAt": "2026-12-31T09:00:00Z",
  "updatedAt": "2026-12-31T10:00:00Z",
  "updatedBy": "agent"
}
```
Plus the attribution and scope fields other work carries, and outside lists `stageLink` ([Stage links](../api/desktop.md#stage-links)). Lists leave out `body`.

- `projectId` null = no project, `taskId` null = no task, or one the caller may not see.
- `items` are the checklist lines of the text (`- [ ] step`, any list marker, not in code blocks), numbered from 1 in reading order; `line` counts from 1. `unticked` counts the open ones.
- `revision` counts changes to the title, text, project and task; `updatedAt` and `updatedBy` (`user` or `agent`) are the last one's. Pinning and archiving count none.

Routes:

- `GET /api/notes?status=open|archived|all&project=ID&task=ID&q=TEXT&unticked=true` → 200 `{ "notes": Note[] }`, pinned first, then last changed. `status` defaults to `open`; `q` matches the title or text in any case; `unticked=true` keeps notes with open items.
- `POST /api/notes` body `{ "title": string, "body"?: string, "projectId"?: number|null, "taskId"?: number|null, "pinned"?: boolean, "visibility"?: "team"|"private" }` → 201 `Note`. Without `projectId` it takes its task's project.
- `GET /api/notes/:id` → 200 `Note`.
- `PATCH /api/notes/:id` body any of `title body edits append projectId taskId pinned archived revision` → 200 `Note`.
  - `edits: [{ "old", "new" }]` replaces passages in order; each `old` must be in the text exactly once, else 400 and nothing changes. `append` adds markdown at the end; list lines join a list that ends the note. Both work on the text as it is now, so they need no `revision`.
  - `body` replaces the whole text and needs `revision`, the one it was read at; not with `edits` or `append`.
  - `archived: true` takes it out of the default list, `false` restores it.
- `POST /api/notes/:id/tick` body `{ "items": number[], "done": boolean, "revision"?: number }` → 200 `Note`. `items` are numbers (`n`). Ticking a ticked item changes nothing.
- `DELETE /api/notes/:id` → 204, for good.

## States

A note is open or archived (`archivedAt`). An archived note keeps its text and can still be edited, ticked and restored. With every item ticked it stays open until someone archives it.

Notes replaced goals and kept their ids: `/goals/:id` links open the note. The `/api/goals` routes are gone.

## Errors

| Status | When |
| --- | --- |
| 400 | a blank title, an unknown project or task, an unknown field, an `old` that is not in the text exactly once, `body` without `revision`, an item number the note lacks |
| 404 | no such note, or not the caller's to see |
| 409 `note_changed` | the write names a `revision` that is no longer the note's. Nothing changed: read it again |

## Limits

A title holds 500 characters, a text 64 KiB. An overwritten text is not kept.

## Composes with

- **Task**: `taskId` links a note to it. Its open items show on the task and the Dashboard as steps for the user, and a [task brief](../api/agent-run.md) tells agents to leave such steps in a note.
- **Project**: `projectId` files it.
- **Context**: `context_read` and `stage show` open a `/notes/:id` link.

An agent can use notes alone: no other capability is needed.
