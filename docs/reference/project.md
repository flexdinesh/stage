# Project

One page per [capability](README.md). Shared REST conventions are in [api.md](../api.md).

A project groups the workspaces that belong together. A workspace is one folder or native project in a harness, named by `connectionId` and `workspaceId`: the exact destination a task or schedule launches in ([ADR 0010](../adr/0010-harness-workspaces-and-logical-projects.md)).

## When to use it

- Find where to launch: `project list`.
- Create, rename or archive a project, move a workspace between projects, or have a harness add a workspace, when the user asks.

Not for:

- which machine has room for the work: [machine](machine.md);
- models and launch options: [harness](harness.md);
- a folder in the project you already work in: your own shell.

## What it owns

Project ids, titles, archive state, the merged ids that still resolve (`aliases`), and which workspace belongs to which project. Creating a project needs no harness. [Discovery](../discovery.md) groups new workspaces by evidence, and a person or an agent can move one.

The harness owns the workspaces. Stage lists them, and asks for a new one only on an explicit request ([ADR 0012](../adr/0012-harness-workspace-add.md)). Icons, the raw workspace inventory and folder browsing are the app's: [projects and workspaces](../api/projects.md).

## Who may call it

Every person and agent. Adding a workspace also needs the right to configure its connection, on a server with teams ([sharing](../api/teams.md#machine-and-connection-sharing)). No operation is in the runner profile.

MCP and the CLI ask for the agent's view: project summaries and destinations, without paths, native ids or evidence. Only `workspace add` in a person's CLI also shows the path and the harness's message. What the app reads is in [projects and workspaces](../api/projects.md#projects).

## Where it runs

On the server. The CLI and MCP send REST requests from any machine, a worker's through its [agent gateway](../runtime.md#agent-gateway). Adding a workspace runs in the harness, on the connection's machine.

## Operations

| CLI | MCP | REST | Effect | Runner |
| --- | --- | --- | --- | --- |
| `stage project list` (`ls`, or no verb) | `project_list` | `GET /api/projects` | read | no |
| `stage project show ID` (`get`) | `project_show` | `GET /api/projects/:id` | read | no |
| `stage project create` (`add`, `new`) | `project_create` | `POST /api/projects` | write | no |
| `stage project edit ID` (`update`) | `project_edit` | `PATCH /api/projects/:id` | write | no |
| `stage project events ID` | `project_events` | `GET /api/projects/:id/events` | read | no |
| `stage project group list` (`ls`) | `project_group_list` | `GET /api/project-groups` | read | no |
| `stage project group show ID` (`get`) | `project_group_show` | `GET /api/project-groups/:id` | read | no |
| `stage project membership preview` | `project_membership_preview` | `POST /api/project-groups/membership` | read | no |
| `stage project membership set` | `project_membership_set` | `POST /api/project-groups/membership` | write | no |
| `stage project workspace sources` | `project_workspace_sources` | `GET /api/connections/:connectionId/capabilities` | read | no |
| `stage project workspace add` | `project_workspace_add` | `POST /api/connections/:connectionId/workspaces` | write | no |

`stage projects` is the same command, and `stage workspaces VERB` is `stage project workspace VERB`. Flags: `stage project --help`. MCP inputs: `stage tools NAME`. `--json` prints what the tool returns.

Former tool names `list_projects`, `get_project`, `create_project`, `update_project`, `get_project_events`, `list_project_groups`, `get_project_group`, `preview_membership`, `set_membership`, `list_workspace_sources` and `add_workspace` still work, unlisted, for one minor release.

## Wire shapes

A project, and a project group, is `{id, title, archivedAt, aliases: [{id, title, mergedAt}]}`. Ids in paths, bodies and filters also accept a merged id. Answers use the surviving one.

`project_list`:

```json
{
  "connections": [{ "id": 1, "machineId": 1, "harness": "t3", "label": "T3", "active": true, "configured": true }],
  "projects": [{ "id": 2, "title": "app", "archivedAt": null, "aliases": [] }],
  "groups": [{ "id": 2, "title": "app", "archivedAt": null, "aliases": [] }],
  "destinations": [{
    "connectionId": 1, "workspaceId": "ws_…", "title": "app",
    "connectionLabel": "T3", "machineLabel": "devbox",
    "groupProjectId": 2, "available": true
  }]
}
```

`connections` comes from `GET /api/connections`, the rest from `GET /api/projects?view=destinations`.

- Launch with the exact `connectionId` and `workspaceId` of a destination that is `available`. One its harness will not launch in (for example, a folder not trusted in Claude Code) is `false` with the harness's `reason`.
- `groupProjectId` is the workspace's project. `discriminator`, when present, tells apart workspaces with the same labels.
- `archived` is `false` (default), `true` or `all`, for `groups` and `projects`.

Create takes `{title}`, edit `{title?, archived?}` with at least one. A title is trimmed and must not be blank. Each returns the project.

`project_events` returns `{events: [{id, type, text, createdAt, createdBy, actor, cause, sourceMachineId}]}`, newest first, up to 100. `type` is `workspace_moved`, `project_merged`, `project_split` or `workspace_added`. `actor` and `cause` follow [work attribution](../api/access.md#work-attribution).

### Move a workspace

Preview, then set. Both send `{connectionId, workspaceId, targetProjectId, previewToken?}`. Without a target the workspace gets a project of its own, titled after it.

The preview changes nothing and returns `{applied: false, workspace, source, target, newTitle?, blocked, previewToken}`: `source` and `target` are `{id, title}`, and `blocked` is null or `{code, reason}`. Set takes the same inputs with that `previewToken` and returns `applied: true`. One workspace moves at a time. Tasks, schedules and history stay with the project they are on.

### Add a workspace

`project_workspace_sources` returns `{availability, sources}` from the connection's capabilities: whether its harness adds workspaces, and the ways it does. The CLI derives `requestId` from the connection, source, input and project, so the same command retries the same request; `--request-id` sets it.

`POST /api/connections/:connectionId/workspaces` asks the connection's
harness to add a workspace ([ADR 0012](../adr/0012-harness-workspace-add.md)).
Humans and scoped agents may call it. The body is
`{sourceId, input?, requestId, projectId?, confirmed?}`:

- `sourceId` names one of the connection's `workspaceSources` from
  [capabilities](harness.md#models-and-launch-options). Each source is
  `{id, label, help?, input: Field[], confirm?, availability}`, where a field
  uses the declared action field shape and may have kind `path`.
- `input` is an object validated against the source's fields (omitted or
  null: `{}`).
- `requestId` (required, at most 256 bytes) is the caller's retry key.
  Reuse it to retry the same request.
- `projectId` moves the added workspace into that project with the same
  membership edit as `POST /api/project-groups/membership`.
- `confirmed: true` is required when the source has `confirm` text.

Errors, most of them before the harness sees the request:

| Status | When |
| --- | --- |
| 400 | missing `requestId` or `sourceId`, invalid input, missing confirmation, or a harness validation error |
| 404 | unknown or forgotten connection, unknown source, or unknown `projectId` |
| 409 | retired or unavailable connection, `workspaceAdd` or the source unavailable (`operation_unavailable` with the reason), `harness_busy` (the harness changed nothing, for example Claude Code holding its state lock; retry), or `membership_failed` |
| 502 | harness failure, or `workspace_not_listed` when the next inventory refresh does not list the returned workspace |
| 504 | `outcome_uncertain`: a lost worker reply, the 5-minute deadline, or the harness could not confirm |

After the harness answers, Stage refreshes the connection's inventory,
resolves the row by native ID and root, and groups it like any discovered
workspace. 201 returns `{workspace, group: {id, title}, existing,
message?, facts?}`. `workspace` is the destination projection
(`connectionId`, `workspaceId`, `title`, `connectionLabel`,
`machineLabel`, `groupProjectId?`, `available`) plus `path`
for humans. `existing` is true when the harness already had the target.
Agent responses omit `path`, `message` and `facts`.

Each success records a `workspace_added` project event on the group with
the actor and a `workspace_add` cause carrying `requestId` and the caller
session. A `membership_failed` 409 means the workspace was added but not
moved; retrying with the same `requestId` is safe. T3 adds folders, clones
and new projects ([T3 workspace sources](../execution.md#t3-workspace-sources)).
OpenCode adds existing folders ([source `folder`](../execution.md#adding-folders)).
Codex trusts folders ([source `trust`](../execution.md#codex-adapter)). Claude
Code trusts folders ([source `trust`](../execution.md#claude-code-adapter)).

## Task and schedule workspace selection

Send `connectionId` and `workspaceId` from
`GET /api/projects?view=destinations` or the connection inventory. The
exact pair is required for immediate start and an unpaused
schedule. A backlog task can provide `projectId` with or without
`connectionId` for planning and omit the workspace; with neither it has no
harness until one is chosen. With an exact pair, an optional
`projectId` organizes the work. When omitted, Stage resolves the
workspace's project context. Task and schedule reads return `workspaceId`
when a pin is present.

On update, omitting both selectors and keeping the same connection preserves
the pin. For an untimed backlog task, `workspaceId: null` clears the pin.
Send the new workspace and execution configuration when changing
connections. `connectionId: null` removes the harness and the pin. Duplication copies the saved workspace. Each schedule fire
uses its template's pair. A cron fire with an unavailable pin records a
skipped run and its reason.

Older clients should replace `bindingId` and project-only launch requests
with an exact pair selected from the destination summary. A project-only
request still translates the project's primary legacy binding on that
connection, unless its workspace now belongs to another project's group: a
moved workspace is never pinned through the binding it left. Use
`stage project list --json` or MCP `project_list`, then pass
`--connection ID --workspace-id ID` in the CLI or
`{connectionId, workspaceId}` in MCP. Capabilities take `workspaceId`
on that connection. Review the saved repair reason and explicitly choose
a replacement if an older saved destination is unresolved. Task detail
retains historical workspace fields, including the frozen location on a
claimed attempt.

## States

A project is open or archived (`archivedAt`). Archiving hides it from lists and changes no work. A merged project is gone as a record, and its id keeps resolving.

## Errors

| Status | When |
| --- | --- |
| 400 | a blank title, nothing to change, an `archived` other than `false`, `true` or `all` |
| 404 | no such project |
| 409 `preview_changed` | the workspace or its projects changed since the preview. Nothing moved: the answer has the new preview |

MCP and the CLI refuse a membership set without a `previewToken`. Errors of adding a workspace are [above](#add-a-workspace).

## Limits

Events go back 100. A project's merge and split are retired: move one workspace at a time.

## Composes with

- **Task and schedule**: `connectionId` and `workspaceId` of a destination are where they launch, `projectId` files one without a destination.
- **Machine**: `machine capacity` with a project names the destinations that have room.
- **Harness**: `harness models` with the same pair lists what can run there; project actions take it too.
- **Note**: `projectId` files a note.

An agent can use projects alone: no other capability is needed.
