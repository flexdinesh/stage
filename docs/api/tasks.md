# Tasks

Part of the [REST API reference](../api.md): read its conventions, enums and shared shapes too. Its section index finds a section named in quotes. The CLI and MCP tools are on the [task](../reference/task.md) page.

`Task`:
```json
{
  "id": 7,
  "projectId": 1,
  "projectTitle": "stage",
  "title": "Say OK",
  "prompt": "reply OK",
  "connectionId": 1,
  "harness": "t3",
  "executionConfig": { "model": "[\"claude\",\"claude-haiku-5-5\"]", "options": [{ "id": "effort", "value": "low" }], "permission": "full-access", "mode": "" },
  "state": "running",
  "status": "running",            // the task's one status (ADR 0030)
  "sessionActivity": null,        // a completed task's follow-up turn: active | needs_input
  "externalSessionId": "thread_abc",
  "session": { "connectionId": 1, "externalSessionId": "thread_abc" },
  "links": { "web": "http://t3.example.com:3773/env_123/thread_abc", "native": "t3code://threads/env_123/thread_abc" },
  "treeId": 3,
  "treeTitle": "Ship auth",
  "runBy": "stage",
  "review": null,
  "effectiveReview": "optional",
  "readiness": null,
  "needs": [5],
  "dependents": [9],
  "readyAt": null,
  "scheduleId": null,
  "scheduleTitle": null,
  "originSession": null,
  "originSessionTitle": null,
  "attachments": [{ "id": 4, "name": "error.png", "mimeType": "image/png", "sizeBytes": 48211 }],
  "launchAttempt": 1,
  "lastError": null,
  "autoMachine": false,           // Stage picks the machine when it starts (below)
  "launchBlock": null,            // why Stage could not start it on its own (below)
  "launchedAt": "2026-11-08T10:00:00Z",
  "finishedAt": null,
  "acceptanceId": null, "acceptanceRevision": 0, "completedAt": null, "completionProvenance": null, "completedBy": null,
  "closedAt": null, "closedBy": null, "closeReason": null, "closedWithTree": false, "closedNeeds": [],
  "stateRevision": 2,
  "agentRun": null,               // the agent claim on the current attempt (see "Agent-run tasks")
  "runStartedAt": null,
  "runEndedAt": null,
  "lastWordPreview": null,
  "lastWordAt": null,
  "createdAt": "2026-11-08T09:59:00Z",
  "stageLink": "https://stage.example.com/tasks/7",  // opens it in Stage; omitted in lists (docs/api.md "Stage links")
  "createdBy": 1,
  "sourceMachineId": null,        // the forwarding machine when created through a worker's agent gateway
  "updatedAt": "2026-11-08T10:00:00Z",
  "stateSince": "2026-11-08T10:00:00Z",
  "archivedAt": null,
  "runDiscardedAt": null,
  "treeStatus": null,
  "deletable": false
}
```
- `stateSince`: when the task entered its current `state` (its latest task event into that state); null without one.
- `runDiscardedAt`: when a person discarded the task's last run and moved it back to backlog ([ADR 0029](../adr/0029-discard-a-run.md), `POST /api/tasks/:id/discard-run`); null otherwise. While set the task is held: Stage launches none of it on its own and `readiness` is never `ready` (an unaccepted need still reads `blocked`). Leaving backlog (Start, a claim) clears it.
- `autoMachine` ([ADR 0040](../adr/0040-auto-machine.md)): Stage picks the machine at start, one that is online, has the project and takes the task's harness, model and options. Until then `connectionId` and `workspaceId` say where those come from; the start changes them to the machine it picked, and the task stays there. It stays true after the start, as a record. How it picks: [execution](../execution.md#auto-machine).
- `launchBlock`: why Stage could not start the task on its own (nothing ran): `{ "code", "reason", "since", "retryAt" }`; null when not blocked. Only on a backlog task Stage would start (a member of a tree run by Stage whose needs are accepted, or a scheduled run not launched yet); the task's `state` and `status` do not change, and Start is never refused for it. `code`: a conflict code of the launch (`destination_unavailable`, `destination_required`, `binding_unavailable`, `connection_unavailable`, `connection_retired`, `operation_unavailable`, ...), `invalid_config` (a model or option the harness no longer offers), `harness_error` (its settings could not be read), `machines_busy` (an Auto task: every machine it can use is busy, named in `reason` with why except on a shared server; Stage tries every 10s) or `no_machine` (none can run it now), `launch_unavailable`, `launch_rejected` (the claimed attempt was refused before it ran), `internal`, or `restricted` ([shared servers](shared-work.md#starts)). `since`: when the block began, kept while the reason changes. `retryAt`: the next try (it can be slightly in the past); null: held until a person starts it (scheduled runs). One task event when a block begins, changes reason or is held, none per retry. Retries, what ends a block: [execution](../execution.md#blocked-automatic-starts).
- `archivedAt`: when the task was archived (null = not archived); `treeStatus`: its tree's `status` (null outside a tree); `deletable`: the task never launched, has no session and has no recorded work, so it can be deleted; recorded work must be archived. See "Outcomes".
- `connectionId` / `harness`: the harness connection Stage launches the task on and its kind; both null while the task names no connection (backlog any agent can claim, [ADR 0019](../adr/0019-tasks-without-a-connection.md)), when `connectionActive` is false and `connectionLabel` is `""`. Starting needs a connection and a workspace (409 `destination_required`); claiming needs neither.
- `executionConfig`: the model, options, permission and mode the launch uses (`""` = the harness default). Legacy T3 model inputs are translated into it on write, and migration 0027 backfilled T3 tasks saved before execution configs, so every T3 task carries one.
- `treeId` / `treeTitle`: the task's tree (see ["Trees"](../reference/tree.md)); null outside one. `needs`: tasks in the same tree this one needs (by id); `dependents`: tasks that need this one. Both `[]` outside a tree.
- `runBy`: who runs the task, `stage` or `agent` (see ["Tree rules"](../reference/tree.md#tree-rules)): its tree's for a member, else its own. `review`: the task's own review policy (null = inherit the tree's); `effectiveReview`: `review`, else the tree's, else `optional` (see ["Review policy"](agent-run.md#review-policy)). `readiness`: see ["Tree rules"](../reference/tree.md#tree-rules); a standalone backlog task run by agent reads `ready` (ready work, see ["Agent-run tasks"](agent-run.md#agent-run-tasks)). `readyAt`: when a member of a tree run by agent has every need accepted (the `ready` notification); cleared when it stops being ready or launches.
- `scheduleId` / `scheduleTitle`: the recurring schedule that spawned this task (null for ordinary tasks, or once the schedule is deleted).
- `originSession` / `originSessionTitle`: the session that created the task (agent CLI/MCP provenance; spawned schedule tasks inherit the schedule's). Title is the mirrored session title, null when not mirrored. Not editable.
- `attachments`: the task's images (`Attachment`, upload order), sent with the prompt on every launch. Default `[]`. See "Images".
- `links`: where the session opens, from the harness adapter: `web`, `native` (an app scheme), `command` (a copyable resume command); each omitted when the harness has none. T3: `web` = `publicUrl/<environmentId>/<externalSessionId>` (the Browser URL), `native` = `t3code://threads/<environmentId>/<externalSessionId>`.
- `finishedAt`: first entry into `done|failed|interrupted|cancelled` (per launch attempt).
- `status`: the task's one status ([ADR 0030](../adr/0030-one-task-status.md), [ADR 0031](../adr/0031-two-outcomes.md)), derived on read, eight values: `closed` while closed; else `completed` while accepted; else `paused` while its pause is in effect; else from `state`: `to_review` for `done`, `running` for `launching` and `running`, `needs_input`, `failed` for `failed`, `interrupted` and `cancelled`, else `backlog`. `readiness` stays a separate field (a backlog task reads `backlog` with `readiness` `blocked` or `ready`). Clients show this, one per task.
- `pause` ([ADR 0042](../adr/0042-pause-and-resume.md)): `{ "when", "by", "requestedAt", "pausedAt", "withTree" }`, null without one. `when`: `turn` (once the agent's turn ends) or `now` (interrupted). `by`: `user`, `agent` or `system`. `pausedAt`: when the run stopped for it; null while requested. `withTree`: its tree's pause asked, so resuming the tree continues it. `treePaused`: its tree is paused (false outside a tree).
- Outcomes ([ADR 0031](../adr/0031-two-outcomes.md)): a task finishes `completed` (accepted: `completedAt`, `completedBy`) or `closed` (the work will not be done: `closedAt`, `closedBy`, `closeReason`). `completedBy` / `closedBy`: `user`, `agent` or `system` (provenance, shown as metadata). `closedWithTree`: closed by its tree's complete or close (tree reopen reopens only these). `closedNeeds`: needs that are closed; a closed need keeps its dependents `blocked`. A closed task refuses runs and edits (409 `finished`, naming who closed it, when and why); notes are kept. See "Outcomes".
- `sessionActivity`: on a completed task, `active` while its current session's last observation is running, `needs_input` while it asks; null otherwise. Session activity, not task state: completion is terminal ([ADR 0030](../adr/0030-one-task-status.md)).
- `stateRevision`: counts the task's real state transitions (a same-state event does not count; 0 for a new task). A guarded answer names the revision it answers (`expectedStateRevision`, see ["Session interaction"](sessions.md#session-interaction-api-v6)).
- `reviewId`: optional public navigation marker for an actionable [one-time private request](secret-requests.md) on this attempt. Only the live owner sees the hint in the app. The task state, ordinary requests and harness capabilities are unchanged.
- `commandId`: the same for an [elevated command](../reference/exec.md) that waits for its approval or a reply.
- `agentRun`: the task's agent claim for its current launch attempt, open or ended by a report (see ["Agent-run tasks"](agent-run.md#agent-run-tasks)); null when there is none or the latest claim was released: `{ "active", "actor", "claimedAt", "reportedAt", "endedAt", "endReason", "session", "sessionTitle", "viaTree", "tookOver", "exclusive", "staleAt", "stale", "lastNote", "reporter", "sessions" }`. `active`: the claim is open (the task is agent-run now). `actor`: `agent` or `user`. `reportedAt`: the claim's last report, or the last note on the task while it is open. `endReason`: `reported` (null while open). `session`: the caller session that claimed it (`{connectionId, externalSessionId}`), null when none was named; `sessionTitle`: its mirrored title. `viaTree`: claimed while the tree was run by agent. `tookOver`: claimed from a Stage-launched running or needs-input session, which Stage no longer follows for this attempt. `exclusive`: the claim holds the task for its session (another session's claim is 409 `claim_held`). `staleAt`: when an open claim with no further note or report reads stale (`reportedAt` + `STAGE_CLAIM_STALE_AFTER`, default 2h; null once ended); `stale`: `staleAt` has passed. A task that needs input (waiting on the user's answer to the agent's question) never reads stale (`staleAt` null). Both are derived on read, never stored: Stage never releases a claim on its own ([ADR 0025](../adr/0025-ready-work-and-exclusive-claims.md)). `lastNote`: `{ "preview", "at" }`, the latest task note since the claim opened, from anyone (the agent's progress, a person's message, the reported summary), as one plain line (markdown stripped, at most 240 characters, like `lastWordPreview`) and its time; null with none. The app previews it on an agent-run row in place of `lastWordPreview` ([ADR 0027](../adr/0027-agent-run-work-in-the-app.md)). `reporter`: who the claimant said it is, `{label?, harness?, url?}` (empty fields omitted), null when none was given. `sessions`: the other sessions working the claim, oldest first: `[{session, sessionTitle, reporter, actor, attachedAt}]` (see ["Reporters and claim sessions"](agent-run.md#reporters-and-claim-sessions); `[]` when none).
- `runStartedAt` / `runEndedAt`: the task session's elapsed run span, from its observation; null without a session or before one is observed.
- `lastWordPreview` / `lastWordAt`: the task session's latest reply as one plain line (markdown stripped, at most 240 characters) and its time, from the observation; null without a session or before a reply is read.

`TaskEvent`:
```json
{ "id": 3, "taskId": 7, "fromState": "launching", "toState": "running", "detail": "session status running", "at": "2026-11-08T10:00:01Z" }
```
`fromState` null for the creation event.

`TaskDetail` = `Task` + `{ "events": TaskEvent[] (oldest first), "sessions": TaskSessionSummary[] (newest first), "finalReply"?: {itemId, runId, text, truncated, updatedAt}, "tree": TreeDetail | null, "currentHandoffs": Handoff[], "usage"?: Usage, "sessionPush"?: {changedAt, live}, "reported"?: {branch?, directory?, model?, permission?, mode?}, "sessionOperations"?: { "send"|"steer"|"queue": {available, reason?} } }`. `sessionOperations`: the current session's own availability of the message operations its harness reports (other operations dropped, an unavailable one always with a reason), omitted when it reports none. It only narrows the connection's `operations`: the app shows a refused delivery disabled with the reason and keeps the draft read-only; the harness still refuses a message (409 `session_busy`). `sessionPush`: the current session's pushed data changes, omitted until its harness pushes one (OpenCode inbox and usage events, [execution.md](../execution.md#opencode-push)). `changedAt` is the latest pushed change; `live` is true while the connection's event stream has no current error. Clients re-read the native queue and recent activity when `changedAt` changes, and poll the queue every 30 seconds instead of 5 while `live`. `reported`: the branch and directory the current session's harness reports (its observation), each omitted when unreported and the object omitted when it reports neither. `usage`: the current session's usage, omitted when its harness reports none; `Usage` = `{ "turns", "inputTokens" (uncached), "cacheReadTokens", "cacheWriteTokens", "outputTokens" (reasoning included), "reasoningTokens"?, "contextTokens"? (in use after the last response, not cumulative), "contextWindow"?, "workingMs" (finished turns; 0 unknown), "costUsd": number | null }`, cumulative and best effort ([execution.md](../execution.md)). `costUsd` is a cost the harness itself reports, else null; Stage never prices tokens, and Claude Code reports none. `stage task show` prints it as one line (`usage    1 turn · 44.3k in (27.6k cached) · 4.9k out · 23s working`, plus `$1.23` when a cost is reported). `tree`: the task's tree (see ["Trees"](../reference/tree.md)); null outside one. `currentHandoffs`: the current launch attempt's handoff records, one per need, by need id (see ["Handoff"](completion.md#handoff)); `[]` before the first launch or without needs. `finalReply`: the session's latest reply excerpt, omitted before one is read (API v8 removed `thread`).

## `GET /api/tasks`
Query (all optional): `originConnectionId` with `originSessionId` (the creator session; `originThreadId` is 400 since v6), `project` (project id), `schedule` (schedule id: tasks it spawned), `state` (repeatable TaskState), `q` (case-insensitive substring of title or prompt, or of a recorded branch; `9` or `#9` is pull request 9, and text with a `/` also matches a pull request URL), `from`, `to` (createdAt), `completedFrom` (`completedAt >= completedFrom`), `finished` (`false`: work left, neither completed nor closed, not archived and not in an archived tree; `true`: completed or closed, archived or not; `all`: everything, archived unfinished work included; else 400; default `false`, or `true` with `completed=true`, `completedFrom` or `completedBefore`; `closed` is 400 `closed was renamed finished`), `readiness` (`ready|blocked`: backlog tasks with that readiness; else 400; it also lists ready tasks agents may not take, such as roots of trees run by Stage: ready work is `GET /api/tasks/ready`), `completed` (`true`: completed or closed only; `false`: neither; else 400; prefer `finished`), `completedBefore` (`completedAt < completedBefore`), `tree` (`any` default; `none`: tasks outside a tree; else 400).
200 `{ "tasks": Task[] }` ordered by `createdAt` desc, then `id` desc (stable: updates never reorder the list).

Paging (additive, no version bump): `limit` (1..200, else 400) returns one page, `{ "tasks": Task[], "nextCursor": string | null, "total": number }`: `total` counts every task the filters match, `nextCursor` (null on the last page) reads the next page when passed back as `cursor` with the same filters and `limit`. `sort` (needs `limit`): `created` (default) or `completed` (`completedAt` desc, then `id` desc; needs `finished=true` or `completed=true`); else 400. The cursor is opaque and keyset: rows created or completed after the first page never shift later pages; a cursor from other filters or another sort, or `cursor` without `limit`, is 400. A cursor whose last row left the list (deleted, reopened) ends the walk. Without `limit` the list is whole and has no `nextCursor` or `total` (CLI, MCP).

## `POST /api/tasks`
Body `CreateTaskRequest`:
```jsonc
{
  "projectId": 1,                // required without an exact workspace
  "title": "Say OK",             // required
  "prompt": "reply OK",          // optional: a launch with a blank prompt sends the title
  "connectionId": 1,             // optional: omitted or null = no harness (backlog any agent can claim)
  "workspaceId": "ws_...",       // exact selector from that connection's catalog, or null for unresolved backlog
  "executionConfig": { "model": "", "options": [], "permission": "", "mode": "" }, // optional; omitted = the connection's Stage defaults when set, else harness defaults; "" = harness default
  "initialNote": "",             // optional: first task journal note
  "treeId": null,                // optional: join this tree (tree rules)
  "needs": [],                   // optional: tasks this one needs (tree rules)
  "runBy": "stage",              // optional: stage | agent; standalone tasks only (400 with treeId or needs)
  "review": null,                // optional: optional | required; omitted = inherit the tree's (optional outside a tree)
  "originSession": null,         // optional: {connectionId, externalSessionId}, the session creating the task (provenance)
  "attachmentIds": [4],          // optional: staged uploads to attach (max 8)
  "autoMachine": false,          // optional: true = Stage picks the machine at start; needs connectionId and workspaceId (400)
  "start": false,                // optional: true = Save & start (not with needs or claim)
  "claim": false,                // optional: true = create and claim it for the caller (not with start)
  "exclusive": true,             // optional, with claim only (else 400): false shares the claim (ADR 0025)
  "reporter": null               // optional, with claim only (else 400): {label?, harness?, url?} (see "Reporters and claim sessions")
}
```
201 `Task` (state `backlog`, or `launching` when started). 400 (incl. an `attachmentIds` entry that is not a staged upload, more than 8; `start: true` with needs; bad `runBy`, or `runBy` with `treeId` or `needs` (a member follows its tree); `claim: true` with `start`: `a claimed task cannot also start: the caller runs it`). 404 project / tree / need. 409 tree rule broken (e.g. needs in different trees). `needsSession` is 400 `needsSession was removed in API v9; create and claim your own task (claim: true), then create this one with needs` (also on schedule create). The removed T3 model inputs `providerInstanceId`, `model`, `modelOptions`, `runtimeMode` and `interactionMode` are 400 `<field> was removed in API v8; send executionConfig with connectionId` (also on update and on schedules). `handoff` is 400 `handoff was removed in API v9: ...` (also on update and on schedules; handoff is always on, see ["Handoff"](completion.md#handoff)). The removed one-shot start inputs `startLocal` and `startTz` are 400 `<field> was removed in API v9; tasks have no one-shot start (start it, or create a schedule for recurring work)` (also on update and on schedules; [ADR 0020](../adr/0020-remove-one-shot-start.md)). An omitted `executionConfig` runs on the connection's Stage defaults when it has any the workspace offers, else the harness defaults; an explicit empty one runs on the harness defaults. Start errors retain the task: preflight/rejection leaves backlog; uncertainty remains launching.

An immediate start requires `connectionId` and a nonempty
`workspaceId`. With an exact selector, omitting `projectId` associates the
task with that workspace's current group, with historical context as a
fallback for an ungrouped row. For planning, provide `projectId` and a
title; add `connectionId` to plan on a harness, and omit `workspaceId` or
send null. Without `connectionId` the task names no harness
([ADR 0019](../adr/0019-tasks-without-a-connection.md)): `workspaceId`,
`executionConfig` or `start` with it is 409
`destination_required` (`executionConfig` is 400). The caller's connection
is never borrowed. Select an exact workspace before starting. `bindingId`
returns 400 with replacement guidance. [Workspace selection](../reference/project.md#task-and-schedule-workspace-selection)

`claim: true` creates the task and opens the caller's claim in one
transaction ([ADR 0022](../adr/0022-claim-replaces-adoption.md)), with or
without a connection. The claim is exclusive unless `exclusive: false`. The response is the claim shape: 201
`{ "task": Task, "brief": string, "created": true }`, the task `running`
with no launch (see ["Agent-run tasks"](agent-run.md#agent-run-tasks)). The caller session
(`Stage-Caller-Session`) is provenance only; a request naming none is
valid. The claim gates apply to the new task: needs without acceptance
(409 `Prerequisites [..] need completion in Stage before #N can be
claimed.`), a done or archived tree (409), or a member of a tree run by
Stage (409 `tree_run_by_stage`: switch the tree to agent first). A refused
claim creates nothing. To run work after your own, create and claim your
task, then create the dependent with `needs` on it: a `done` report
completes yours and releases the dependent.

## `GET /api/tasks/:id`
Query: `brief` (`1`/`true`; `0`, `false` or empty: none; else 400). 200 `TaskDetail`, plus `"brief": string` with `brief` (the pickup brief, see ["Agent-run tasks"](agent-run.md#agent-run-tasks)). 404.

`sessions` lists recorded attempts newest first and is empty before a
session is attached. Each entry has `attempt`, `session`, `current`,
`recordedAt`, `state`, `stateReason`, `observedAt` and optional `title`, `links`, `createdAt` and `activeAt`.
`createdAt` and `activeAt` are when the harness says the session started
and last changed, omitted when unknown or private. `title` is the last observed harness title for that attempt. It can differ
from the task title and is omitted when missing or private.
`current` marks the session named by the task's current pointer. A
pending restart may have no current session. `observedAt` is the time
Stage captured the stored observation. Without one it is null and the
state and reason are empty. A session a former adoption recorded before
it ever ran keeps attempt 0. MCP `task_show` includes the same list and `stage task show`
prints one line per session.

## `PATCH /api/tasks/:id`
Body `UpdateTaskRequest`: any of `projectId title prompt connectionId workspaceId executionConfig` `attachmentIds` `runBy` `review` `autoMachine`. `executionConfig` replaces the stored config; a `connectionId` change needs one. `connectionId: null` removes the harness: it clears the workspace and resets `executionConfig` to the harness defaults (with a non-null `workspaceId`, 409 `destination_required`). `bindingId` and the removed T3 model inputs return 400 (see create). A `workspaceId` naming a different workspace (or another connection) without `projectId` moves the task to that workspace's project, as create does: it stays when the workspace already belongs to the task's project (its group or active binding), else it moves to the workspace's group project, else its bound project, whichever is in the task's team; with neither it stays. An explicit `projectId` wins. Re-sending the saved workspace never moves the task, so a later group move leaves it in place.
In `backlog` all fields are editable; otherwise only `title` and `review` (409 for others).

To confirm a changed workspace in backlog, send only `repairFromWorkspaceId`
(the saved selector) and `workspaceId` (the reviewed replacement). Requires
start access. Stage checks the saved selector, the harness's current resolution
on the same connection and path, and the replacement's launch support and
settings. A stale pair returns 409. This keeps the Stage project and all task
settings, clears the previous launch error and preserves attempt history.
Start is a separate request. Existing automation rules still apply.

A changed `title` on a task with a session renames that session in its harness when the connection offers `sessionRename` ([execution.md](../execution.md#session-rename)). The rename runs after the response, in the background, within 10 s; it never fails the update. A declared-unavailable `sessionRename` is skipped. Any other failure appends a system note (`actor.kind` `system`, `cause.kind` `session_rename`) to the task's journal: "Could not rename the <harness> session: <reason>". `attachmentIds` is the exact image set: the task's own ids to keep plus staged uploads to add; the task's images not listed are deleted (400 for ids that are neither, more than 8).
`autoMachine`: `true|false` (backlog only; null 400). `true` needs a connection and workspace, the task's or this request's (400). A `connectionId` without `autoMachine` places the task on that machine and ends Auto, and so does losing the connection or workspace.
`runBy`: `stage|agent` (backlog only; 400 on a tree member: set it on the tree). `review`: `optional|required`, `null` inherits the tree's (any state; it decides the next report or inferred completion). Needs change with `PUT /api/tasks/:id/needs`; tree membership with the tree endpoints.
200 `Task`. 404.

## `PUT /api/tasks/:id/needs`
Body `{ "needs": number[] }` (required; `[]` clears them): replaces the task's needs per "Tree rules". A task outside a tree joins its needs' tree (or a new one). 200 `Task`. 400 missing `needs`. 404 task / need. 409 tree rule broken.

## `DELETE /api/tasks/:id`
Only a task that never started and has no recorded work (`deletable`). 204. 409 when active (stop first), protected by notes/execution (archive instead), or in a done or archived tree. In a tree it is spliced out first: its dependents take over its needs (A→X→B becomes A→B).

## `POST /api/tasks/:id/archive`, `POST /api/tasks/:id/unarchive`
Archive (sets `archivedAt`) or unarchive a standalone task. Archive 409 when the task is in a tree (`archive the tree, or remove it from the tree first`) or is `launching|running|needs_input` (`#N is running: stop it first`). Unarchive of a task that is not archived is a no-op. 200 `Task`. 404.

## `POST /api/tasks/:id/start`
Launch through the task's adapter. Fresh attempts are allowed from backlog,
failed, interrupted or cancelled. Every prerequisite needs user acceptance in
Stage at the atomic claim. A member of a paused tree is 409 `tree_paused`.

The attempt freezes destination, accepted inputs, prompt, journal context,
configuration (launch options included) and images before dispatch. An uncertain outcome stays
`launching` (UI: Launch unconfirmed). A claimed attempt not sent yet (`launch.phase`
`prepared`, UI: Launching) also reads `launching`; `lastError` says why it could not
be sent. Starting one that waits in a [batch](../execution.md#launch-batches) is 409
`launch_in_progress`. Automatic reconciliation and repeated Start
use the same attempt, including after restart. Legacy attempts without safe
identity require explicit linking. A certified rejection before execution
returns to backlog for repair. See [execution.md](../execution.md).

200 Task on confirmation; 403 `destination_unavailable` on a shared server
when the caller may not use the destination ([starts](shared-work.md#starts)); 409
preflight/repair required; 502/503 unconfirmed adapter error. Additive `launch` metadata: attempt, revision, phase, reason,
retryAt, retryCount (failed checks) and session: the session the harness returned
for an attempt Stage could not record yet (`{connectionId, externalSessionId,
title, state, links}`, links as on task detail; with no destination and no
stored observation, the resume command `links.command` the harness reported
for it), else null. Internal checkpoints
and frozen prompts are not exposed.

## `POST /api/tasks/:id/launch-link/preview`
Body `{link}`: T3 session URL. Returns `{attempt,revision,environment,observation}`.
Verifies the original connection/workspace, top-level status and ownership.
Does not launch or attach.

## `POST /api/tasks/:id/launch-link`
Body `{link,attempt,revision,environment}` from the preview. Revalidates and
attaches to the unresolved attempt; 409 if it changed. No launch or acceptance.

## `POST /api/tasks/:id/pause`
Body `{ "when": "turn" | "now" }`: pauses the task's run
([ADR 0042](../adr/0042-pause-and-resume.md)). `turn`: the agent finishes its
current turn, then the task reads `paused`; a done report first completes it
as usual, and a further turn the harness starts from its queue is
interrupted. `now`: interrupts the session as [stop](#post-apitasksidstop)
does. A repeat changes nothing; the other `when` replaces a requested pause.
200 `Task`, or 202 `{...Task, stop}` while the interrupt waits for its
machine. 400 on another `when`. 404. 409 `not_running` (no active run Stage
follows, or an agent claimed the task). An interrupt that fails withdraws the
pause and answers as stop does.

## `POST /api/tasks/:id/resume`
Empty body. Withdraws a requested pause, or continues the paused session: it
gets "Continue where you left off." and the task reads `running`. A message to
the session does the same. 200 `Task`. 404. 409 `not_paused`, `tree_paused`
(resume its tree), `run_stopping` (still being interrupted), or the session's
own refusal of a message. `start` runs a paused task in a new session
instead.

## `POST /api/tasks/:id/stop`
Same as pause with `when` `now`. A session Stage no longer follows, or a run
a machine owner stops for someone else, is stopped without a pause.

On shared servers this is a persisted stop under [live
session](shared-work.md#live-sessions) rules ([machine runs](shared-work.md#machine-runs) describes
`stop`). In personal mode:
Interrupt the task's scoped session through its adapter. State updates via the
poller. A task without an execution session returns 409. A connection that
declares Stop unavailable returns 409 `operation_unavailable` with its reason.
During a catalog outage the owning adapter can still stop the session.

When the machine or its harness cannot be reached, Stage keeps the stop of a
`running` or `needs_input` run and answers 202 `{...Task, stop}` with
`stop.state` `pending` ([states](shared-work.md#machine-runs)). It sends the
stop once they are back, unless the run ended meanwhile. Until then messages
and answers return 409 `run_stopping`. A repeat changes nothing.

Stop bumps `updatedAt` and re-arms polling of a `failed|interrupted` task for
10 minutes. It then polls the session once. Execution observations alter
acceptance only through inferred completion.
200 `Task`, 202 kept. 502 / 503.

## `POST /api/tasks/:id/duplicate`
New `backlog` task with the same project, title, prompt, images (copied), execution config (launch options included); no copied notes, no tree, no needs, no schedule.
An optional JSON draft takes `title`, `prompt`, `connectionId`, `workspaceId`, and optional `projectId`, `executionConfig`, and `attachmentIds` under the create rules. For a draft, `attachmentIds` selects source images to copy and staged images to attach. Both forms record the source link in the copy's journal.
201 `Task`. 404.

## Images

`Attachment`: `{ "id": 4, "name": "error.png", "mimeType": "image/png", "sizeBytes": 48211 }`. Types: `image/png|jpeg|gif|webp` (sniffed from the bytes), max 10 MB each, max 8 per task or schedule. Stored in the database. An upload is *staged* until a task or schedule attaches it; staged uploads older than 24h are deleted hourly. A launch delivers a task's images the harness's way ([execution.md](../execution.md): T3 uploads, OpenCode prompt files, Codex input items, Claude Code files); images are accepted only where the connection's `images` operation is available (`GET /api/connections/:connectionId/capabilities`, scoped with `workspaceId`): a task or schedule create with `attachmentIds`, an update that adds an image, and an update that moves images to another connection are 400 with the operation's reason elsewhere, and answer the harness error (502; 409 `connection_unavailable` without an adapter) when its capabilities can't be read. The MCP tools gate the same way.

### `POST /api/uploads`
Multipart form, field `file` (one image). 201 `Attachment` (staged). 400 not an accepted image type, empty, over 10 MB.

### `GET /api/attachments/:id`
200 raw image bytes (`Content-Type` = `mimeType`, `nosniff`; cached as immutable, on a shared server `no-store`). 404.

### `DELETE /api/attachments/:id`
Deletes a staged upload, an image of a schedule, or an image of a `backlog` task. 204. 404. 409 when the task has left backlog (images are read-only after launch). MCP `task_attachment_delete {id}` returns `{deleted, id}`.
