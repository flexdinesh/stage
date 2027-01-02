# Snippet

One page per [capability](README.md). Shared REST conventions are in [api.md](../api.md).

Saved prompt text with a name, global or for one project. In the app a person types `/` in a task prompt or journal entry to insert one.

## When to use it

- The user asks to save, change, list or remove text they reuse in prompts.
- You write a task prompt and the user names a snippet to use: read it and put its text in the prompt.

Not for:

- text about one piece of work: a [note](note.md) or the task's prompt;
- what happened on a task: the [journal](journal.md).

An agent creates, edits or deletes snippets only when asked.

## What it owns

A name, a text and an optional project. Inserting copies the text: a later edit changes no prompt, and nothing records where a snippet was used. It holds text only. Images belong to tasks and schedules ([images](../api/tasks.md#images)).

## Who may call it

Every person and agent. On a server with teams, snippets are the team's ([team catalog](../api/teams.md#team-catalog)). All routes are agent routes; the runner profile lists none.

## Where it runs

On the server. The CLI and MCP send REST requests from any machine, a worker's through its [agent gateway](../runtime.md#agent-gateway).

## Operations

| CLI | MCP | REST | Effect | Runner |
| --- | --- | --- | --- | --- |
| `stage snippet list` (`ls`, or no verb) | `snippet_list` | `GET /api/snippets` | read | no |
| `stage snippet show ID` (`get`) | `snippet_show` | `GET /api/snippets/:id` | read | no |
| `stage snippet create` (`add`, `new`) | `snippet_create` | `POST /api/snippets` | write | no |
| `stage snippet edit ID` (`update`) | `snippet_edit` | `PATCH /api/snippets/:id` | write | no |
| `stage snippet delete ID` (`rm`) | `snippet_delete` | `DELETE /api/snippets/:id` | destructive | no |

Flags: `stage snippet --help`. Text comes from `--body`, `--body-file` or stdin (`-`). `--no-project` makes a snippet global.

MCP inputs: `stage tools NAME`. Every tool returns the snippet, except `snippet_list` (`{snippets}`) and `snippet_delete` (`{deleted, id}`).

Former tool names `list_snippets`, `get_snippet`, `create_snippet`, `update_snippet` and `delete_snippet` still work, unlisted, for one minor release.

## Wire shapes

`Snippet`:
```json
{
  "id": 1,
  "name": "plan-first",
  "body": "Before editing, write a plan and wait for approval.",
  "projectId": null,
  "createdAt": "2026-11-08T10:00:00Z",
  "updatedAt": "2026-11-08T10:00:00Z"
}
```
`projectId` null = global: offered in every project. Set = offered only in that project's tasks.

Routes:

- `GET /api/snippets` → 200 `{ "snippets": Snippet[] }`: global first, then by project title, then name.
- `POST /api/snippets` body `{ "name": string, "body": string, "projectId"?: number|null }` → 201 `Snippet`. Spaces around `name` are dropped.
- `GET /api/snippets/:id` → 200 `Snippet`.
- `PATCH /api/snippets/:id` any of the POST fields → 200 `Snippet`; `projectId: null` makes it global.
- `DELETE /api/snippets/:id` → 204, for good.

## States

None.

## Errors

| Status | When |
| --- | --- |
| 400 | a blank name or text, an unknown project |
| 404 | no such snippet, or another team's |
| 409 | the name is taken. Names are unique across every project, on a server with teams within the team |

## Composes with

- **Project**: `projectId` scopes it.
- **Task**: put its text in a prompt yourself; `/` works only in the app.

An agent can use snippets alone: no other capability is needed.
