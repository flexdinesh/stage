# Tree

One page per [capability](README.md). Shared REST conventions are in [api.md](../api.md); its section index finds a section named in quotes.

A tree is a DAG of tasks: each member's `needs` are members that must be completed in Stage before it starts. It is the only way to express dependencies. A task is in at most one tree; trees may span projects.

## When to use it

- Work splits into tasks where one needs another's result, or several can run in parallel before one that joins them.
- You run such a plan yourself: read it with `tree_show` and `brief`, then claim its ready members.

Not for:

- one piece of work: a task;
- recurring work: a [schedule](schedule.md);
- grouping tasks that do not depend on each other: a project.

## What it owns

Title, members, the needs between them, who runs them (`runBy`), the review they inherit, outcome, pause and archive.

It does not own the tasks: prompt, run, session and report are the [task](../api/tasks.md)'s, and removing a member or dissolving the tree keeps them. What happened is in the tree's [journal](journal.md).

## Who may call it

Every person and agent that may see the tree: on a server with teams, its [visibility](../api/shared-work.md#visibility) decides. All routes are agent routes. The runner profile lists only `tree_show`. An agent cannot reopen a tree a person finished, and gives a reason to close one.

## Where it runs

On the server. Starting, pausing and resuming members reaches their harness through the member's connection. The CLI and MCP send REST requests from any machine, a worker's through its [agent gateway](../runtime.md#agent-gateway).

## Operations

| CLI | MCP | REST | Effect | Runner |
| --- | --- | --- | --- | --- |
| `stage tree list` (`ls`, or no verb) | `tree_list` | `GET /api/trees` | read | no |
| `stage tree show ID` (`get`) | `tree_show` | `GET /api/trees/:id` | read | yes |
| `stage tree create ID[:NEED,..]...` (`new`) | `tree_create` | `POST /api/trees` | write | no |
| `stage tree edit ID` (`update`) | `tree_edit` | `PATCH /api/trees/:id` | write | no |
| `stage tree complete ID` | `tree_complete` | `POST /api/trees/:id/complete` | write | no |
| `stage tree close ID` | `tree_close` | `POST /api/trees/:id/close` | write | no |
| `stage tree reopen ID` | `tree_reopen` | `POST /api/trees/:id/reopen` | write | no |
| `stage tree delete ID` (`rm-tree`) | `tree_delete` | `DELETE /api/trees/:id` | destructive | no |
| `stage tree dissolve ID` | `tree_dissolve` | `POST /api/trees/:id/dissolve` | write | no |
| `stage tree add TREE_ID TASK_ID` | `tree_add` | `POST /api/trees/:id/tasks` | write | no |
| `stage tree remove TASK_ID` (`rm`) | `tree_remove` | `DELETE /api/trees/:id/tasks/:taskId` | write | no |
| `stage tree start ID` | `tree_start` | `POST /api/trees/:id/start` | write | no |
| `stage tree pause ID` | `tree_pause` | `POST /api/trees/:id/pause` | write | no |
| `stage tree resume ID` | `tree_resume` | `POST /api/trees/:id/resume` | write | no |
| `stage tree target ID` | `tree_target` | `POST /api/trees/:id/target` | write | no |

- **`rm` takes a task, not a tree.** `stage tree rm TASK_ID` is `remove`: the task leaves its tree and stays. Deleting a tree and its tasks is `delete`, or its older spelling `rm-tree`.
- `complete` and `close` are two outcomes with the same flags (`--reason`, `--request-id`). `done` was removed: it exits 2 and names both.
- CLI only: `archive ID [--undo]`, which is `tree_edit` with `archived` (`POST /api/trees/:id/archive` and `unarchive`).
- `stage tree journal` belongs to the [journal](journal.md), and `stage tree next` and `stage task needs` (`set_needs`) to the [task](../api/agent-run.md).
- `tree_remove` takes only `taskId`: it finds the tree itself.

Flags: `stage tree --help`. MCP inputs: `stage tools NAME`.

Results: `tree_list` `{trees}` with compact rows (`states` counts members by status, without zeros); `tree_delete` `{deleted, id}`; `tree_dissolve` `{dissolved, id}`; `tree_remove` `{removed, taskId, treeId}`; `tree_start`, `tree_pause`, `tree_resume` and `tree_target` answer as their routes; the others return the tree, without `events` and `TreeTimes`.

Former tool names `list_trees`, `get_tree`, `create_tree`, `update_tree`, `complete_tree`, `close_tree`, `reopen_tree`, `delete_tree`, `dissolve_tree`, `add_to_tree`, `remove_from_tree`, `start_tree`, `pause_tree`, `resume_tree` and `set_tree_target` still work, unlisted, for one minor release.

## Wire shapes

`Tree`:
```json
{ "id": 3, "title": "Ship auth", "runBy": "stage", "review": "optional", "status": "open", "finishedAt": null, "finishedBy": null, "finishReason": null, "archivedAt": null, "pausedAt": null, "pausedBy": null, "createdAt": "2026-11-08T09:59:00Z", "createdBy": 1, "sourceMachineId": null, "updatedAt": "2026-11-08T10:00:00Z", "deletable": false }
```
`runBy`: who runs the tree's members, `stage` or `agent` (see "Tree rules"); every member follows it.

`status`: `open | completed | closed` (see ["Outcomes"](../api/completion.md#outcomes)); `finishedAt`, `finishedBy` (`user|agent|system`), `finishReason`: when, by whom and why it was completed or closed (null while open); `archivedAt`: the separate archive flag (null = not archived); `pausedAt`, `pausedBy` (`user|agent|system`): since when and by whom it is paused (null while not); `deletable`: the tree and every member have no recorded work and no member started (`DELETE` removes the tree and its tasks). Plus the scope fields other work carries on a shared server.

`TreeDetail` = `Tree` + `TreeTimes` + `{ "stageLink": string (docs/api.md "Stage links"), "tasks": Task[] (by id), "edges": [{ "taskId": 9, "needId": 5 }], "levels": [[5, 7], [9]], "events": TaskEvent[] }`. `levels`: member ids per level, roots first; a task's level is the longest need path to a root; each level by id. `events`: the members' 50 newest task events, newest first (`{ id, taskId, fromState, toState, detail, at }`), retained temporarily for compatibility. New tree Activity reads the journal.

`TreeTimes` = `{ "startedAt": string | null, "lastActivityAt": string }`. `startedAt`: the earliest member `launchedAt` (null before any launch). `lastActivityAt`: the latest tree metadata, journal entry, current member update or member session update (so an agent working counts as activity).

`TreeSummary` = `Tree` + `TreeTimes` + `{ "counts": TreeCounts, "levels": number, "projects": string[] (member project titles, sorted), "projectRefs": { "id": number, "title": string }[] (member projects, sorted by title then id; the list row links each), "harnesses": string[] (member tasks' harness kinds, sorted), "connectionIds": number[] (member tasks' harness connections, ascending), "recentConnectionIds": number[] (`connectionIds` with the latest member or session activity first; the list row names that one's machine), "completedAt": string | null }`. `counts`: `{ total, backlog, blocked, ready, running, needsInput, paused, toReview, failed, completed, closed }`, by member `status` (`blocked` and `ready` split `backlog`; `running` includes launching; `failed` includes interrupted and cancelled). `completedAt`: once every member is completed or closed, the latest acceptance or close, else the tree's `finishedAt`, else null.

### `GET /api/trees`
Query (all optional): `status` (`active` default: open, not archived trees with a member neither completed nor closed; `completed`: completed, or open with every member completed or closed; `closed`; these three exclude archived trees; `finished`: `completed` or `closed`, archived or not; `archived`; `all`; else 400), `all=1` (= `status=all`), `completedFrom` (with `active`: also not archived trees completed or closed at or after it), `completedBefore` (`completedAt` is before it), `project` (a member is in that project). 200 `{ "trees": TreeSummary[] }`, `createdAt` desc, then `id` desc (stable: activity never reorders the list). Paging: `limit`, `cursor` and `sort` as on `GET /api/tasks` (`sort=completed` orders by `completedAt`); with `limit`, 200 `{ "trees": TreeSummary[], "nextCursor": string | null, "total": number }`.

### `POST /api/trees`
Body `{ "title": string, "runBy"?: RunBy, "review"?: Review, "tasks": [{ "taskId": number, "needs"?: number[] }], "visibility"?: "team"|"private" }`: creates the tree, moves each listed task into it (a member of another tree is spliced out there), then sets each listed `needs` (omitted keeps the task's needs). One transaction. 201 `TreeDetail`. 400 blank title, no tasks, a task listed twice, bad `runBy` or `review`. 404 task / need. 409 tree rule broken.

### `GET /api/trees/:id`
200 `TreeDetail`. 404. `?brief=1` (or `true`) adds `brief`, the tree brief (see ["Agent-run tasks"](../api/agent-run.md#agent-run-tasks)): 200 `TreeDetail` + `{ "brief": string }`. `0`, `false` or empty: the plain detail; other values 400 `brief must be 1 or true`.

### `PATCH /api/trees/:id`
Body: any of `title`, `runBy` (`stage|agent`) or `review` (`optional|required`, any status). `status` is 400 (`status was removed: POST /api/trees/{id}/complete, close, reopen, archive or unarchive`). 200 `TreeDetail`. 400. 404. Switching to `agent` stops automatic launches and makes released members ready (each notifies once); switching to `stage` launches them on the next reconcile. Member claims stay open either way. The tree journal records `tree_config_changed` (`Title: a -> b; run by: stage -> agent`, then `; review: optional -> required` when it changed). `runBy` 409 on a finished or archived tree.

### `POST /api/trees/:id/complete`, `POST /api/trees/:id/close`
Body `{ "requestId"?: string, "reason"?: string }`: completes or closes the tree; every member neither completed nor closed is closed with it (`closedWithTree`). An agent must give a reason to close (400 `reason_required`). 200 `TreeDetail`. 404. 409 while a member is `launching|running|needs_input` (`#N is running: stop it first`), and on a tree finished with the other outcome (reopen it first); the same outcome replays. Journal: `tree_status_changed` (`open -> closed by you; 3 closed with it`) and one `task_closed` per member closed with it.

### `POST /api/trees/:id/reopen`
Empty body. Reopens a finished tree (an open one is left as it is) and the members closed with it; members closed on their own stay closed. An agent cannot reopen a tree a person finished (403 `reopen_forbidden`). 200 `TreeDetail`. 404.

### `POST /api/trees/:id/archive`, `POST /api/trees/:id/unarchive`
Sets or clears the archive flag; the outcome stays. Archive is 409 while a member is active. 200 `TreeDetail`. 404.

### `DELETE /api/trees/:id`
Deletes the tree and every member task only when `deletable`: no recorded work in the tree or its members and no member ever started. 204. 404. 409 otherwise (archive instead). Protection survives a task leaving the tree.

### `POST /api/trees/:id/dissolve`
Detaches the tasks, clears their needs, and archives the tree. Its identity and journal remain readable. 204. 404.

### `POST /api/trees/:id/tasks`
Body `{ "taskId": number, "needs"?: number[] }`: adds the task (a member of another tree moves: it is spliced out there and loses its needs), then sets `needs` when given. 200 `TreeDetail`. 404 tree / task / need. 409 tree rule broken.

### `DELETE /api/trees/:id/tasks/:taskId`
Splices the task out: its dependents take over its needs; the task stays, standalone, with the tree's `runBy` as its own. An emptied tree is archived. 204. 404 (also when the task is not in that tree).

### `POST /api/trees/:id/start`
"Start ready": starts every `ready` member. Body (optional) `{ "taskIds"?: number[] }`: only these members; one that is not ready is listed in `errors`. 200 `{ "started": Task[], "errors": [{ "taskId": number, "error": string, "code"?: string }] }`; `code` is the one `POST /api/tasks/:id/start` answers. 404. 409 on a finished or archived tree, and `tree_paused` on a paused one.

It answers once each member is claimed, so `started` tasks read `launching`, not `running`. Stage then sends them to their harness in the background, up to 4 at once per connection ([launch batches](../execution.md#launch-batches)); read the task for its session or `lastError`. One member's error never stops the others.

### `POST /api/trees/:id/pause`
Body (optional) `{ "running"?: "finish" | "now" }`: pauses the tree ([ADR 0042](../adr/0042-pause-and-resume.md)). Nothing new starts: no release, Start, Start ready or claim of a member (409 `tree_paused`). `finish` (default) lets running members finish; `now` also pauses each run Stage follows (`pause.withTree`), up to 4 at once. A repeat with `now` pauses what still runs. 200 `{ "tree": Tree, "tasks": Task[], "errors": [{ "taskId", "error", "code"? }] }`: the members it paused and the ones it could not. 400. 404. 409 on a finished or archived tree.

### `POST /api/trees/:id/resume`
Empty body. Ends the pause, continues the members it interrupted in their sessions and lets ready members start again. Members paused on their own stay paused. Same shape as pause; a member whose session refused is in `errors` and stays paused. 404. 409 `not_paused`, or a finished or archived tree.

### `POST /api/trees/:id/target`
Quick switch: changes one run target dimension on every unstarted member (state `backlog`, not closed), keeping the others where the new target takes them. Body: at least one of `{ "machineId"?: number, "autoMachine"?: boolean, "harness"?: string, "model"?: string, "effort"?: string }` (none: 400; unknown machine or harness kind: 400). `model: ""` and `effort: ""` are the harness default (`effort: ""` removes the effort option). Effort is defined by declaration, never by harness or option id: the first option of the model's config set (harness-wide, then the model's own) whose kind is `choice` with no `dependsOn`; a model without one takes no effort (a non-empty `effort` is then a skip). Members in other states are ignored and not listed.

`autoMachine: true` lets Stage pick each member's machine at start ([ADR 0040](../adr/0040-auto-machine.md)); it needs the member's connection and workspace (else a skip `machine`), and 400 with `machineId`. `machineId` or `autoMachine: false` ends it. A harness, model or effort change keeps it and may use any machine that offers the value: the member then takes that machine's connection until it starts.

Per member: the target machine is `machineId`, else the member's current machine; the harness is `harness`, else its current one (a member with no harness needs both, else a skip `machine` or `harness`). The connection is that harness's active connection on that machine (none, or not usable: skip `harness`, e.g. `No Codex on studio.`). A new connection pins the one eligible workspace of the member's project there (listed, not blocked, grouped in the project, as the app suggests one); none or several is a skip `workspace`. The same connection keeps its workspace. The model is `model`, else the current one, and must be offered by the connection (else skip `model`). The effort is `effort`, else the member's current effort (by its current model's effort option); a non-empty one must be a value of the new model's effort option (else skip `effort`; a carried effort under a model with no effort is dropped). Other options, the permission and the mode are kept only while the target takes them (declared, a value it takes, dependency met), else dropped or cleared. When the target machine is offline its capabilities are not read: the config stays as is with the asked model and effort applied (checked at launch, as `PATCH /api/tasks/:id`), and an effort whose option can't be read on either connection is a skip `effort`. Each member saves through `PATCH /api/tasks/:id`'s validation, one at a time; a member that left backlog meanwhile (launched, claimed or closed) is a skip `state` with reason `started`. A member already on the resolved target is `unchanged`.

200:

```
{ "updated": number[], "unchanged": number[], "skipped": [{ "taskId": number,
  "field": "machine" | "harness" | "workspace" | "model" | "effort" | "state", "reason": string,
  "draft": { "machineId": number | null, "harness": string | null, "connectionId": number | null,
    "workspaceId": string | null, "model": string, "effort": string } }] }
```

A skipped member is left as it was. `draft` is the partial target it would have had: the skipped field and what depends on it are null (`model` and `effort` `""`): `machine` clears the connection and workspace, `harness` also the model and effort, `model` the effort. 404 unknown tree. 409 `finished` on a completed or closed tree.

## Tree rules

- Needs (create `needs`, `PUT /api/tasks/:id/needs`, tree `needs`), 409 unless noted: change only in `backlog` (an unchanged set is a no-op in any state); each need exists (404), is not the task, is in the task's tree, and does not (transitively) need the task (no loops). An accepted need is allowed.
- Joining a tree without needs (create with `treeId`, add to tree) makes a root, parallel to the other roots; `needs` chain the task after those members, and tasks that need the same member run in parallel. Nothing defaults needs: chaining is always explicit.
- Create with `needs` and no `treeId` joins the needs' tree; needs outside any tree are pulled in; with no tree among them a new tree run by Stage is created, titled after the first need. Needs in different trees (or another tree than `treeId`) 409.
- Run by ([ADR 0023](../adr/0023-run-by.md)): a tree is run by Stage (`runBy` `stage`, default) or by an agent (`agent`), chosen when planning. Every member follows its tree; there are no per-task overrides (`runBy` on a member's create or update is 400). A standalone task has its own `runBy` (default `stage`). A task that joins a tree follows the tree; a task leaving a tree (remove, splice, dissolve) takes the tree's `runBy` as its own. In a tree run by Stage a task created or joined after its needs already have user acceptance launches at once; agent guidance treats that as expected. A standalone task's `runBy` changes no launch; run by agent, its backlog reads `ready` for agents to pull ([ADR 0025](../adr/0025-ready-work-and-exclusive-claims.md)). A schedule's `runBy` decides whether its runs launch ([ADR 0024](../adr/0024-schedule-run-by.md)).
- Tasks inherit the tree's review by default (`review` omitted or null; CLI/MCP also accept `inherit`); a standalone task reads `optional` unless set. Unlike `runBy`, a member may override it. Schedules take no `review`: spawned tasks are standalone and read `optional`. See "Review policy" in "Agent-run tasks".
- `start: true` with needs is 400. A non-backlog task may join a tree only without needs.
- A need is passed only when `acceptanceId` is non-null. Execution success, stopping, failure and PR merge never release new work; a harness closure releases work only through inferred completion. Complete the need in Stage or edit dependencies.
- `readiness` (backlog members, and standalone backlog tasks run by agent, which read `ready` unless archived; else null): `blocked` while a need lacks user acceptance; `ready` when every need has user acceptance and the tree is run by agent or the task has no needs or names no harness connection (Stage cannot launch it; [ADR 0019](../adr/0019-tasks-without-a-connection.md)). Ready marking (`readyAt`, the episode and its notification) runs in one pass that does not depend on any connection; each connection's release pass launches only members on that connection. Roots read `ready` (Stage never launches them on its own; the user starts them, or Start ready).
- Release runner (on user or inferred completion/reopening, every transition out of `backlog`, every tree change, at startup and every 10s): launches every member of a tree run by Stage whose needs all have user acceptance (with a harness connection); a member of a tree run by agent with needs that became ready, or one with no harness connection, gets `readyAt` and a `ready: needs completed` event once per episode and notifies `ready`. A launch that fails before its claim leaves the member in backlog with [`launchBlock`](../api/tasks.md) and is retried with backoff (30s doubling to 10m), or at once when the task or its needs are edited or its connection comes back. One the harness refuses after its claim (`launch_rejected`) waits out the same backoff. A pass launches up to 4 members at once per connection. A member set to Auto is first given a machine ([execution](../execution.md#auto-machine)).
- Tree run by agent (`runBy` `agent`, see ["Agent-run tasks"](../api/agent-run.md#agent-run-tasks)): Stage launches no member on its own; the automatic launch claim refuses one (`Task no longer qualifies for automatic release. Refresh its dependencies and its tree's run by.`). Start and Start ready stay allowed. Switching back to `stage` resumes automatic launches. A backlog member of a tree run by Stage cannot be claimed (409 `tree_run_by_stage`). `readyAt` clears when it stops being ready or launches.
- Paused tree: the release runner skips it, and a claim or start of a member is 409 `tree_paused`. Ready work for agents leaves its members out, and a member whose needs complete meanwhile notifies `ready` once the tree resumes. Completing, closing and editing members works as usual.
- Splice (remove from tree, delete, move to another tree): each dependent drops the task and takes over its needs (A→X→B becomes A→B, deduplicated); the task loses its needs and leaves the tree; an emptied tree is archived. Splicing an unfinished middle task can make dependents ready at once.
- Moving between trees = remove + add (no merge). `POST /api/trees/:id/dissolve` dissolves a tree.
- Launch claims atomically check dependencies, tree status and effective policy, then pin acceptance IDs. Reopen blocks future claims; already claimed attempts continue with their original snapshots. Unknown launch outcomes reconcile with the same attempt, request ID and pins. A fresh retry checks current acceptance again.

## States

`status` is `open`, `completed` or `closed` (["Outcomes"](../api/completion.md#outcomes)); archived (`archivedAt`) and paused (`pausedAt`) are separate flags. A finished tree and its members accept no changes until it is reopened, except a title, review or archive change and dissolving it. An emptied or dissolved tree is archived and keeps its journal.

## Errors

| Status | When |
| --- | --- |
| 400 | a blank title, no or repeated tasks, a bad `runBy`, `review`, `status`, `running` or target; `reason_required` when an agent closes without a reason |
| 403 `reopen_forbidden` | an agent reopens a tree a person finished |
| 404 | no such tree, task or need, or not the caller's to see |
| 409 | a [tree rule](#tree-rules) is broken, a member is active, or the tree has recorded work (delete) |
| 409 `finished`, `tree_paused`, `not_paused` | the tree's state does not allow it |

`start`, `pause` and `resume` list a member's own failure in `errors` and still answer 200; `target` lists it in `skipped`.

## Limits

A `reason` holds 16 KiB. Members launch at most 4 at once per connection. `TreeDetail` carries the 50 newest task events.

## Composes with

- **Task**: a member is an ordinary task. `create_task` takes `treeId` and `needs`, and a [launch or claim brief](../api/agent-run.md) carries each need's accepted result.
- **Journal**: `treeId` names the tree's journal.
- **Machine, harness**: ids for `tree_target` come from `machine_list`, `harness_list` and `harness_models`.
- **Context**: `context_read` and `stage show` open a `/trees/:id` link.
