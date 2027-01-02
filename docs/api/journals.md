# Journals and references

Part of the [REST API reference](../api.md): read its conventions, enums and shared shapes too. Its section index finds a section named in quotes.

## Journals

Task and tree journals contain immutable notes and events. Task notes belong to the task; a tree read combines its own notes/events with notes of its current members. Moving a task moves its notes into the destination aggregate. Tree notes and historical events stay in their original tree. Move events in both trees carry `fromTreeId` and `toTreeId`.

An entry someone wrote is a note in this API (`kind=notes`, `lastNote`), apart from the [Notes](../reference/note.md) people keep. API v2 removes task `notes`. Create accepts `initialNote`; PATCH rejects both `notes` and `initialNote`. Schedule `notes` remains a template, appended as each spawned task's initial note. New or edited templates must be UTF-8 and at most 16 KiB; whitespace-only templates produce no note. Existing oversized templates remain unchanged and spawn numbered notes in original text order, each within 16 KiB including its part heading, preserving all text and UTF-8 boundaries. Duplicate copies no notes and records a source-link event. Old task notes are discarded, not imported. Existing task event history remains available; accurate historical tree events begin at rollout, without reconstructing past membership.

### `GET /api/tasks/:id/journal`, `GET /api/trees/:id/journal`

200 `{ "entries": JournalEntry[], "nextCursor": string | null }`, newest immutable ID first. Query: `kind=notes|events|all` (default `notes`), exact `category`, text substring `q`, `cursor`, `limit` (default 20, range 1..100). `taskId` is a tree-only filter matching entry task or source task. Empty category means no category filter. Entries preview at most 600 Unicode runes; `truncated` identifies previews. Cursor is opaque and bound to owner and filters. A tree membership change invalidates it with 409; restart from the first page. 400 invalid query/cursor, 404 owner missing.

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

`kind` is `note|event`. `createdBy`: the note's author, or the user behind an event Stage writes directly (acceptance, duplicate); derived events (task state, tree, membership and needs; [storage.md](../storage.md#journal-events)) carry the default user. For notes, exactly one of `taskId` and `treeId` denotes ownership. Task events can also carry a `treeId` snapshot; tree events have `treeId` and optional `sourceTaskId`. `sourceSession` is the scoped session that authored the note or produced the event, or null when no source is known. Provenance and IDs never change. Empty `category` means uncategorized; `eventType` is empty for notes. Nullable provenance fields are always emitted.

### `GET /api/journal/:id`

200 full `JournalEntry`, with `truncated: false`. 404 missing entry.

### `POST /api/tasks/:id/journal`, `POST /api/trees/:id/journal`

Body `{ "text": string, "requestId": string, "category"?: string, "sourceTaskId"?: number, "sourceSession"?: {connectionId, externalSessionId} }`. Text must be nonblank UTF-8, at most 16 KiB. Category is optional: empty (uncategorized), `finding`, `decision`, `blocker`, or `outcome`; other values are 400 for append and reads. `requestId` is required and scoped to the owner: retry identical content and provenance to return the existing entry; different content with the same key is 409. A tree note's `sourceTaskId` must currently belong to that tree; a committed retry still succeeds after it moves. 201 full entry for both append and retry; 400 invalid input, 404 missing owner/source, 409 stale provenance or conflicting retry.

Appending is allowed on closed work. It records context without reopening, scheduling, launching, or sending a session message. There is no edit/delete note endpoint. Notes and execution protect their task and associated tree from deletion, including after the task leaves.

## References

### `GET /api/refs/resolve?ref=`
What a pasted reference names. `ref` accepts: a stage task, tree, schedule, project or session link (`…/tasks/<id>`, `…/trees/<id>`, `…/schedules/<id>`, `…/projects/<id>`, `…/sessions/<id>`; any host, query and fragment ignored, a sub-path prefix allowed for tasks, trees and sessions; schedule and project links must be the whole path, so `github.com/orgs/x/projects/3` is not one), a journal entry link (its owner's task or tree link with `?entry=<id>`, as the journal copies it; an invalid `entry` is 400), the markdown link the web UI copies (`[stage task #12: Title](…/tasks/12)`, `[stage tree #4: Title](…/trees/4)`), a desktop deep link (`stage://tasks/<id>`, `stage://trees/<id>`, `stage://schedules/<id>`, `stage://projects/<id>`, `stage://sessions/<id>`, a task or tree deep link with `?entry=<id>`, also under `stage://localhost/`; any `stage-<suffix>://` developer scheme), a scoped session path (`…/connections/<connectionId>/sessions/<id>`), a harness's own session link (a T3 web or `t3code://` link, a Claude Code or Codex resume command), which the connection's adapter resolves (`execution.LinkResolver`; with `connectionId` that connection's, else each active connection's), `#12` or `12` (task), or any other single token (an external session id, with `connectionId` only). A session reference that names no connection (a bare id, `…/sessions/<id>`) without `connectionId` is 400. A deep link that names another server (`?server=<installationId>`) is 400: its record is not here. Stage paths win over harness links on the same host. 200:
```json
{ "kind": "task", "taskId": 12, "session": { "connectionId": 1, "externalSessionId": "th-1" }, "links": { "web": "…", "native": "…" }, "state": "running" }
```
`session`: a task's session (null before launch; API v6 removed `threadId`); a session's `taskId` is the task that owns it (null for sessions started outside stage). A tree link returns `{ "kind": "tree", "treeId": 4, "taskId": null, "session": null, "links": {} }`; a schedule link `{ "kind": "schedule", "scheduleId": 5, "taskId": null, "session": null, "links": {} }`; a note link `{ "kind": "note", "noteId": 3, … }` (an old `/goals/3` link too); a project link `{ "kind": "project", "projectId": 2, … }` with the canonical id (a merged project's alias resolves to the project it was merged into); a journal entry link `{ "kind": "journal", "entryId": 30, "taskId": 12, "session": null, "links": {} }` (`treeId` instead of `taskId` for a tree entry). A `connectionId` selection does not apply to these. A session stage has not observed yet is read from its harness once when connected. 400 not a reference; 404 unknown task, tree, schedule, note, project, journal entry or session, or a journal entry that does not belong to the task or tree its link names.

For a past attempt, the resolver includes `attempt` alongside the owning
`taskId`, the historical ref and cached links. The browser session
reference page opens the owning task until the Session tab routes ship.
