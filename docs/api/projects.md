# Projects and workspaces for people

Part of the [REST API reference](../api.md): read its conventions, enums and shared shapes too. Its section index finds a section named in quotes.

What the app reads and only a person may do. The operations agents and the CLI use, destinations, [moving](../reference/project.md#move-a-workspace) and [adding](../reference/project.md#add-a-workspace) a workspace and [choosing one](../reference/project.md#task-and-schedule-workspace-selection) for a task are in [project](../reference/project.md).

## Projects

Stage owns project IDs, titles, icon overrides and archive state. Creating a project needs no
harness. Discovery organizes catalog workspaces through evidence-based
[grouping](../discovery.md). Project IDs in paths, bodies and filters also
accept merged aliases. Responses use the surviving ID.

`Project` is `{id, title, bindings, aliases, archivedAt, createdAt, createdBy, sourceMachineId, updatedAt, lastActivityAt, origin, importedAt, repos}`.
`aliases` lists `{id, title, mergedAt}`. Project `origin` is `discovered` or
null. `repos` lists distinct normalized origin remotes from active bindings.
Activity includes tracked sessions, tasks and journals.

`ProjectBinding` is `{id, projectId, connectionId, machineId, harness, externalProjectId, title, workspace, revision, status, observedWorkspace, connectionActive, connectionLabel, primary, rule, remote, subpath, fileHost, evidenceAt, facts}`.
`status` is `available`, `missing` or `changed`. `rule` is `manual`, `new`,
`remote`, `local` or `moved`. `fileHost` and `evidenceAt` may be null.
Workspace `facts` use the declared fact shape. Stage adds an archive fact
when the harness archived the workspace.

- `GET /api/projects?archived=false|true|all` returns `{projects: Project[], imports: [{connectionId, harness, count, at}]}`. `imports` counts, per connection, projects discovery created in the last seven days.
- `GET /api/projects/:id` returns Project or 404. `POST /api/projects` and `PATCH /api/projects/:id` return Project and take what [project](../reference/project.md#wire-shapes) says. The old `bindings` field returns 400.

Agents get the project summary from these routes instead, and the scoped
destinations from the list. People get the same with
`?view=destinations`. Human project history retains recorded binding
fields for provenance.

### Project icons

Human [group reads](#logical-project-groups) include `icon` (the shared
override) and `automaticIcon` (the viewer's current source), each nullable.
Each has an `imageKey` or a `color` with optional `initials`. Automatic
icons also name their `connectionId`. Display the override first, then
the automatic icon, then a stable colored initial from the project name.
Only listed members on usable active connections contribute. Images take
precedence over monograms, with ties ordered by connection ID, external
ID and workspace path. Stage accepts embedded OpenCode artwork or color
and T3 monograms from inventory. It never follows a file path or remote URL.

These routes require human access to the project:

- `PUT /api/projects/:id/icon` returns 204. Send JSON `{"automatic":true}`
  to clear the override, `{"initials":"ST","color":"teal"}` for one or two
  visible characters (`slate`, `cobalt`, `violet`, `rose`, `ember`, `moss`,
  `teal`), or multipart `file` for a PNG, JPEG or WebP up to 5 MiB and
  4096 pixels per side. Stage stores a static PNG up to 96 pixels per side.
- `GET /api/projects/:id/icon/:key` returns `{image}` (a data URL for an
  image element) for either current `imageKey`. A stale key or inaccessible
  source returns 404. Use the usual authenticated request with team headers.
- `GET /api/projects/:id/icon.png` returns the displayed icon as a 192 pixel
  `image/png` for system notifications: the image fitted on white, or the
  initials on their color. Artwork the server cannot decode (SVG, ICO) shows
  as initials. 404 when the initials have no glyph in its fonts.

### Workspace discovery and project identity

`Workspace` is `{connectionId, workspaceId, externalId, title, workspace, available, importable, harnessArchived, blockedReason, activeAt, lastTaskAt, projectId, groupProjectId, bindingId, primary, fileHost, canonicalPath, remote, subpath, identityKey, evidenceAt, evidenceSource, declined, resolution}`.
An empty `workspace` is a valid pathless row. `blockedReason` says why the harness will not start a session in a listed row (`""` when nothing known stops it); such a row is not an eligible destination ([discovery](../discovery.md#eligibility)). `lastTaskAt` is when Stage last created a task pinned to the row on that connection, archived tasks included and scheduled runs excluded; it is set only by `GET /api/connections/{id}/workspaces` (null elsewhere and for rows with no task), and the task form orders workspaces by it after the project's own. `projectId` and `bindingId`
are null for unbound rows. `resolution` is `{outcome, reason, rule, candidates}`.
Outcomes are `bound`, `join`, `new` and `review`. Review reasons are
`suggested`, `ambiguous`, `declined` and `moved`. `candidates` lists project IDs.
See [storage](../storage.md#project-identity) for persisted values.

| Route | Request | Result |
| --- | --- | --- |
| `GET /api/connections/:connectionId/workspaces` | Live refresh by default, or `?refresh=false` for a cached read | 200 `{workspaces: Workspace[], inventory: {state, refreshedAt, lastError}}`. 404 for unknown or forgotten connections. |

Each `workspaceId` names the exact connection, native ID and reported
location. It stays stable across refreshes and membership edits. A
different root or connection has its own selector.

`ready` means a complete refresh succeeded, including an empty result.
`pending` means the connection has no refresh result yet. `refreshing` means
a refresh is running. `stale`, `offline`, `unavailable` and `retired` distinguish
refresh failure, an offline machine, loss of access and replacement. These
states can carry last-known rows with `available: false`, except `offline`:
its rows keep their availability from the last complete refresh (all
unavailable when a refresh failed before the machine went offline), so work
can be planned there. A failed refresh while the machine is offline is not
recorded in `lastError`. A task or schedule pinned to an offline workspace
defers model, mode, permission and option validation until launch. Adding
images still requires a live capability check. Starting a pinned task returns
409 `connection_unavailable` until the machine is back. `refreshedAt` records the most
recent complete refresh and `lastError` records the most recent failure
until a refresh succeeds. Live refresh can return 409 `connection_retired`
or `connection_unavailable`, or 502 on a harness inventory failure.

### Browse folders

`GET /api/connections/:connectionId/directories?path=&hidden=` lists the
child folders of `path` on the connection's host, through the declared
`directoryBrowse` operation. Use it to pick a `path` field's value. An
empty `path` opens the harness's default start. `path` must be absolute
and at most 4096 bytes. `hidden=true` includes dot-named folders (default
false). The response is `{path, parent, entries: [{name, path}],
truncated}`: folders only, sorted by name ignoring case, at most 500
(`truncated` when more exist), with `parent` `""` at the root. Browsing
reads only and is `Cache-Control: private, no-store`.

Only people may browse: the personal operator and
active shared members and admins. Agent credentials, MCP tool calls and
private agent sockets receive 403 `principal_forbidden` ("Browse folders
from the Stage app. Agents type paths."), worker agent gateways 403
`gateway_forbidden`. There is no MCP or CLI equivalent.

400 means invalid input or the harness refused the folder (missing, a
file, unreadable), in the harness's words. 409 `operation_unavailable`
gives the harness's reason it cannot browse, or that the worker needs an
update. 502 `directory_browse_failed` means the listing failed. An offline
worker answers like any worker route.
[Folder browsing by harness](../execution.md#folder-browsing)

### Retired workspace routes

The following routes return 410 with `{error, code: "removed"}`.
The `error` field names the replacement.

| Retired operation | Replacement |
| --- | --- |
| `PUT /api/projects/:id/binding`, `DELETE /api/projects/:id/binding`, `DELETE /api/projects/:id/bindings/:bindingId` | Move or separate the exact workspace with `POST /api/project-groups/membership`. |
| `PUT /api/projects/:id/bindings/:bindingId/primary` | Select `connectionId` and `workspaceId` on the task or schedule. |
| `POST /api/connections/:connectionId/resolve` | Refresh with `POST /api/sync` and read `GET /api/connections/:connectionId/workspaces`. |
| `POST /api/projects/:id/merge`, `POST /api/projects/:id/split`, `POST /api/connections/:connectionId/workspaces/decline` and `.../undecline` | Edit membership one workspace at a time with `POST /api/project-groups/membership`. |
| `GET /api/workspaces/review`, `POST /api/projects/:id/merge-dismissals` | Read `GET /api/project-groups`. Existing distinct groups already represent separate membership. |
| `GET /api/connections/:connectionId/projects`, `GET /api/shared-paths`, `POST /api/projects/:id/bindings/:connectionId/match` | Read `GET /api/connections/:connectionId/workspaces`. |
| `PUT /api/shared-paths` | Use `POST /api/project-groups/membership`. |

### Workspace route authorization

In personal mode, the implicit operator uses the human product routes.
During `setup_pending`, product routes are closed to humans and agents.
In claimed mode, active human members and admins can create or edit projects,
change group membership, read or refresh inventory and browse a
connection host's folders. The retired routes keep human admission, so
410 guidance is returned only after admission.

Scoped agents can read project and group summaries, project events and the
exact destination projection, create, rename and archive projects, preview
and apply group membership edits, add workspaces, fetch scoped capabilities, and use the
allowed task and schedule operations
([ADR 0011](../adr/0011-agent-operation-parity.md)). Their project and
membership responses omit raw paths. Raw inventory, `POST /api/sync`
and folder browsing require human admission. Named session reference
lookup and context retain agent access under the existing transport
scope. Declared actions also enforce their caller policy.

## Logical project groups

- `GET /api/project-groups?archived=false|true|all` returns
  `{groups: [...]}`. The default includes all unarchived groups, even
  empty or retired-only groups.
- `GET /api/project-groups/:id` accepts a project ID or legacy alias.
  Human responses include `id`, `title`, `archivedAt`, `aliases`,
  `lastActivityAt`, `state`, `members`, `icon`, `automaticIcon`, `relatedProjectIds` and
  `recentMachineIds`: its members' machines that have task activity, the
  latest first, by the same rule as `lastActivityAt`. State is `empty`,
  `retired` when every member's connection is retired, or `current`
  when at least one member has an active connection. Related IDs share
  strong workspace evidence and can be reviewed manually.
- Each member has `connectionId`, `workspaceId`, `machineId`,
  `title`, `path`, `catalogState` (`listed`, `missing`,
  `archived`, or `retired`) and `blockedReason` (why the harness will not
  start a session in a listed member, `""` when nothing known stops it).
  These are stored catalog observations.
  Current destination eligibility comes from the destination projection.
- Agents get the [group summary](../reference/project.md#wire-shapes) from both.
  Human catalog rows include `groupProjectId`, the workspace's project, and
  keep the legacy binding's project, which a membership edit leaves behind,
  as `projectId`.
- `POST /api/project-groups/membership` is [Move a workspace](../reference/project.md#move-a-workspace).
  Human answers also carry the workspace `path`.

Task and schedule filters and snippet scopes use the project IDs on their
records. Group edits operate on one catalog row at a time. Existing project
IDs, aliases and recorded work stay addressable.
