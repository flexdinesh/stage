# Projects and workspaces

Part of the [REST API reference](../api.md): read its conventions, enums and shared shapes too. Its section index finds a section named in quotes.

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
- `POST /api/projects` takes only `{title}` and returns 201 Project. The trimmed title is required. The old `bindings` field returns 400. To add a workspace, preview and confirm a separate [membership edit](#logical-project-groups).
- `GET /api/projects/:id` returns Project or 404.
- `PATCH /api/projects/:id` takes `{title?, archived?}` and returns Project. An omitted field keeps its value; a present `title` must be nonblank.
- Scoped agent callers get the project summary from create and update.

Scoped agent reads return project summaries and the scoped destination
projection. Human callers get the same projection with
`GET /api/projects?view=destinations`. It includes `destinations`, an array
of `{connectionId, workspaceId, title, connectionLabel, machineLabel,
discriminator?, groupProjectId?, available, reason?}`. Use the exact
pair of an available destination for selection. A listed workspace its harness
will not launch in (for example, a folder not trusted in Claude Code) has
`available: false` and `reason` in the harness's words. A short discriminator distinguishes repeated display
labels. The projection includes eligible rows without historical bindings
and omits paths, native IDs, evidence and discovery diagnostics. Project
summaries include identity and aliases. Human project history retains
recorded binding fields for provenance.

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
| `GET /api/projects/:id/events` | Latest project identity events | 200 `{events: [{id, type, text, createdAt, createdBy, actor, cause, sourceMachineId}]}`, newest first, up to 100. `type` is `workspace_moved`, `project_merged`, `project_split` or `workspace_added`. `actor` and `cause` follow [work attribution](access.md#work-attribution); events recorded before migration 0049 have a null actor and cause. |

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

### Add a workspace

`POST /api/connections/:connectionId/workspaces` asks the connection's
harness to add a workspace ([ADR 0012](../adr/0012-harness-workspace-add.md)).
Humans and scoped agents may call it. The body is
`{sourceId, input?, requestId, projectId?, confirmed?}`:

- `sourceId` names one of the connection's `workspaceSources` from
  [capabilities](capabilities.md#get-apiconnectionsconnectionidcapabilities). Each source is
  `{id, label, help?, input: Field[], confirm?, availability}`, where a field
  uses the declared action field shape and may have kind `path`.
- `input` is an object validated against the source's fields (omitted or
  null: `{}`).
- `requestId` (required, at most 256 bytes) is the caller's retry key.
  Reuse it to retry the same request.
- `projectId` moves the added workspace into that project with the same
  membership edit as `POST /api/project-groups/membership`.
- `confirmed: true` is required when the source has `confirm` text.

Stage checks the request before the harness sees it:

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
- Scoped agent group reads return the shared `id`, `title`,
  `archivedAt` and `aliases`. The destination response on
  `GET /api/projects?view=destinations` and MCP `list_projects` includes
  these summaries in `groups`. Destination summaries and human catalog
  rows include `groupProjectId`, the workspace's project. Destination
  summaries omit the legacy binding's project, which a membership edit
  leaves behind. Human catalog rows keep it as `projectId`.
- `POST /api/project-groups/membership` lets an active member or a
  scoped agent preview an edit with `{connectionId, workspaceId, targetProjectId}`.
  Supply an existing project ID to group the row there. Use null to
  separate the row into a new project. The preview names the source and
  target (or suggested new title) and returns a `previewToken`. Repeat the
  same request with that token to apply atomically. A 409
  `preview_changed` includes the updated preview. A successful edit
  returns `applied: true` and both project IDs. Agent responses omit the
  workspace `path`, also in the 409 preview.

Task and schedule filters and snippet scopes use the project IDs on their
records. Group edits operate on one catalog row at a time. Existing project
IDs, aliases and recorded work stay addressable.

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
`stage projects ls --json` or MCP `list_projects`, then pass
`--connection ID --workspace-id ID` in the CLI or
`{connectionId, workspaceId}` in MCP. Capabilities take `workspaceId`
on that connection. Review the saved repair reason and explicitly choose
a replacement if an older saved destination is unresolved. Task detail
retains historical workspace fields, including the frozen location on a
claimed attempt.
