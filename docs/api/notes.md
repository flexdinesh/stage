# Notes

Part of the [REST API reference](../api.md): read its conventions, enums and shared shapes too. Its section index finds a section named in quotes.

Markdown that people and agents keep ([ADR 0043](../adr/0043-notes.md)). A note has no harness, session or state and is never work to run. `projectId` null = no project, `taskId` null = no task, or one the caller may not see.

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
Plus the attribution and scope fields other work carries, and outside lists `stageLink` (docs/api.md "Stage links"). Lists leave out `body`.

- `items` are the checklist lines of the text (`- [ ] step`, any list marker, not in code blocks), numbered from 1 in reading order; `line` counts from 1. `unticked` counts the open ones. They never hold the linked task back.
- `revision` counts changes to the title, text, project and task; `updatedAt` and `updatedBy` (`user` or `agent`) are the last one's. Pinning and archiving count none.

Routes:

- `GET /api/notes?status=open|archived|all&project=ID&task=ID&q=TEXT&unticked=true` → 200 `{ "notes": Note[] }`, pinned first, then last changed. `status` defaults to `open`; `q` matches the title or text in any case; `unticked=true` keeps notes with open items.
- `POST /api/notes` body `{ "title": string, "body"?: string, "projectId"?: number|null, "taskId"?: number|null, "pinned"?: boolean, "visibility"?: "team"|"private" }` → 201 `Note`. Without `projectId` it takes its task's project. 400 blank title, unknown project or task.
- `GET /api/notes/:id` → 200 `Note`. 404.
- `PATCH /api/notes/:id` body any of `title body edits append projectId taskId pinned archived revision` → 200 `Note`.
  - `edits: [{ "old", "new" }]` replaces passages in order; each `old` must be in the text exactly once, else 400 and nothing changes. `append` adds markdown at the end; list lines join a list that ends the note. Both work on the text as it is now, so they need no `revision`.
  - `body` replaces the whole text and needs `revision`, the one it was read at; not with `edits` or `append`.
  - `archived: true` takes it out of the default list, `false` restores it. An archived note can still be edited.
- `POST /api/notes/:id/tick` body `{ "items": number[], "done": boolean, "revision"?: number }` → 200 `Note`. `items` are numbers (`n`). Ticking a ticked item changes nothing.
- `DELETE /api/notes/:id` → 204, for good.
- A write naming a `revision` that is no longer the note's: 409 `note_changed`, nothing changed. Read it again.
- Bodies are strict. A title holds 500 characters, a text 64 KiB.
- On a personal server a request is an agent's when it carries `Stage-Tool-Transport: mcp`: MCP always sends it, the CLI on note writes from an agent's session.
- Notes replaced goals and kept their ids: `/goals/:id` links open the note. The `/api/goals` routes are gone.
