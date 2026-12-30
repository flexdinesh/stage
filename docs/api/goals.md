# Goals

Part of the [REST API reference](../api.md): read its conventions, enums and shared shapes too. Its section index finds a section named in quotes.

Things a person wants done, ticked by hand ([ADR 0037](../adr/0037-goals.md)). A goal has no harness, session or state, and nothing finishes it but a tick. `projectId` null = no project.

`Goal`:
```json
{
  "id": 3,
  "title": "Checkout verified live",
  "note": "",
  "projectId": 2,
  "projectTitle": "app",
  "doneAt": null,
  "doneBy": null,
  "items": [
    { "id": 7, "title": "Card payment with a live account", "doneAt": "2026-12-27T10:00:00Z", "doneBy": "user" },
    { "id": 8, "title": "Invoice payment", "doneAt": null, "doneBy": null }
  ],
  "createdBy": 1,
  "createdAt": "2026-12-27T09:00:00Z",
  "updatedAt": "2026-12-27T10:00:00Z"
}
```
Plus the attribution and scope fields other work carries, and outside lists `stageLink` (docs/api.md "Stage links"). `doneBy`: `user` or `agent`. `items` are in the order they were added.

- `GET /api/goals?status=open|done|all&project=ID` → 200 `{ "goals": Goal[] }`, newest first; `status` defaults to `open`, no `project` means every goal.
- `POST /api/goals` body `{ "title": string, "note"?: string, "projectId"?: number|null, "items"?: string[], "visibility"?: "team"|"private" }` → 201 `Goal`. 400 blank title or item, or unknown `projectId`.
- `GET /api/goals/:id` → 200 `Goal`. 404.
- `PATCH /api/goals/:id` body any of `title note projectId done` → 200 `Goal`. `done: true` ticks it and leaves its items; `done: false` reopens it.
- `DELETE /api/goals/:id` → 204, items included.
- `POST /api/goals/:id/items` body `{ "items": string[] }` → the `Goal` with the items appended.
- `PATCH /api/goals/:id/items/:itemId` body any of `title done`, `DELETE /api/goals/:id/items/:itemId` → 200 `Goal`.
- Bodies are strict. Titles hold 500 characters, a note 16 KiB, one call 100 items.
- A done goal and its items take no change until reopened: 409 `finished`. Ticking something already done changes nothing.
- An agent cannot reopen, untick, rename or delete what a person ticked: 403 `reopen_forbidden`. On a personal server a request is an agent's when it carries `Stage-Tool-Transport: mcp`: MCP always sends it, the CLI on goal writes from an agent's session.
