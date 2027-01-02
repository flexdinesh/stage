# stage REST API

Base path `/api`. JSON in and out (`Content-Type: application/json`). Field names camelCase. TypeScript mirror: `packages/app/src/api/types.ts` (change both together).

This file holds what every route shares. Each resource has its own file in `docs/api/`, or in [reference/](reference/README.md) once its capability has a page there: read and update only the one you work on, not the whole reference.

| File | Covers |
| --- | --- |
| [health.md](api/health.md) | Health and version body, `GET /api/agent-setup` |
| [access.md](api/access.md) | Users, attribution, `/api/me`, login and account routes, credentials, team selection per request |
| [teams.md](api/teams.md) | Teams, members, team catalog, sharing a machine or connection, team-bound worker registrations |
| [shared-work.md](api/shared-work.md) | Who sees, starts, automates and controls work on a Teams server: visibility, evidence, published results, starts, automation, live sessions, machine runs |
| [machines.md](api/machines.md) | Machine administration: load history, sessions started outside Stage, updates, pairing, enrollment keys. Records, load and capacity: [machine](reference/machine.md) |
| [instructions.md](api/instructions.md) | Shared instructions: a person's text, and the machines that use it |
| [skills.md](api/skills.md) | Shared skills: a person's library from public GitHub repositories, and the machines each one is on |
| [worker.md](api/worker.md) | `/api/worker/*`: join, channel, observation, agent gateway |
| [connections.md](api/connections.md) | Connection settings and setup routes, session identity, state mapping, session context lookup. Kinds, status, connections, models, launch options and actions: [harness](reference/harness.md) |
| [connection-setup.md](api/connection-setup.md) | Setup, status details and disconnect for T3, OpenCode, Claude Code and Codex; `POST /api/sync` |
| [projects.md](api/projects.md) | What the app reads of projects and groups, icons, workspace discovery, folder browsing, route authorization. Destinations, moving, adding and choosing a workspace: [project](reference/project.md) |
| [task.md](reference/task.md) | The task's CLI and MCP tools, and which of the next files has each route |
| [tasks.md](api/tasks.md) | `Task`, list, create, read, update, start, launch links, pause, resume, stop, archive, duplicate, images (`/api/uploads`, `/api/attachments`) |
| [secret.md](reference/secret.md) | One-time secrets: agent routes, states and errors, with their CLI and MCP tools |
| [secret-requests.md](api/secret-requests.md) | One-time secrets, the owner's side: reviews, decisions, private saved entries |
| [exec.md](reference/exec.md) | Commands an agent or a person runs on a machine with approval, as root or as the user (`/api/elevated`), with their CLI and MCP tools |
| [sessions.md](api/sessions.md) | A task's session: requests, messages, queue, activity, past attempts |
| [completion.md](api/completion.md) | Accepting, completing, closing and reopening work; what a dependent task receives |
| [tree.md](reference/tree.md) | Tree routes, targets, needs, `runBy` and readiness rules, with the CLI and MCP tools |
| [agent-run.md](api/agent-run.md) | Ready work, briefs, claim, release, report, review policy, discarding a run |
| [notify.md](reference/notify.md) | What an agent tells the user without waiting, with the CLI and MCP tools |
| [ask.md](reference/ask.md) | Questions an agent asks the user, their answers and `agentInbox`, with the CLI and MCP tools |
| [agent-interface.md](api/agent-interface.md) | What every CLI command and MCP tool shares: profiles, older CLIs, caller identity |
| [context.md](reference/context.md) | The caller's session, project and task, `GET /api/refs/resolve`, with their CLI and MCP tools |
| [schedule.md](reference/schedule.md) | Schedule routes, preview, fire rules, with the CLI and MCP tools |
| [note.md](reference/note.md) | `/api/notes`, with its CLI and MCP tools |
| [stats.md](api/stats.md) | `/api/stats`: work done in a date range, by project, model, machine and harness, and its pull requests |
| [snippet.md](reference/snippet.md) | `/api/snippets`, with its CLI and MCP tools |
| [notifications.md](api/notifications.md) | Inbox, stream, event rules, Web Push, presence, preferences |
| [journal.md](reference/journal.md) | Task and tree journals, with their CLI and MCP tools |
| [desktop.md](api/desktop.md) | `stageLink`, opening a page in the desktop app (`/api/desktop`) |
| [changes.md](api/changes.md) | What each version changed, removed inputs and their errors; additive changes too |
| [changes-v8.md](api/changes-v8.md) | The same for v8, v7, v6 and v3 |

## Conventions

- Timestamps: ISO 8601 strings (UTC, e.g. `"2026-11-08T10:00:00Z"`). Nullable fields are `null`, never omitted.
- IDs: app ids (`id`, `projectId`, `taskId`, `treeId`, `needs`) are JSON numbers. T3 ids (`externalProjectId`, `externalSessionId`) are strings.
- `createdBy`: the user id (number) of the row's creator on `Project`, `Task`, `Tree`, `JournalEntry`, `Schedule`, `Machine` and the `GET /api/harnesses` machine. Always emitted; see [Users](api/access.md#users).
- `sourceMachineId`: the machine whose worker agent gateway forwarded the create, on `Project`, `Task`, `Tree`, `JournalEntry` and `Schedule`; `null` when not through a gateway. Always emitted; see [Users](api/access.md#users).
- Resource lists are normally wrapped, for example `{ "projects": [...] }`. Action discovery returns an array.
- PATCH bodies are partial: omitted fields are unchanged; `null` clears a nullable field.
- Repeatable list query params accept repetition or commas: `?state=running&state=needs_input` == `?state=running,needs_input`.
- `from` / `to` query params: ISO date (`2026-11-01`) or datetime. `from` inclusive, `to` exclusive. Filter on `createdAt` unless stated.
- Substring filters (`q`) match case-insensitively, non-ASCII letters included; every character is literal (`%`, `_` are not wildcards). Folding of rare Unicode characters may differ between the SQLite and Postgres engines.
- Errors: non-2xx responses have body `{ "error": string }`. Some 409s and the worker routes' 401s add a machine-readable `"code"`.
- Every API response carries `Stage-Api-Version: <n>` (currently `10`). See [API v10 changes](api/changes.md#api-v10-changes) for the coordinated upgrade. The Go client (CLI, stdio MCP) refuses a response with a different value; a missing header is accepted.
- Request origin policy (`/api` and `/mcp`; [runtime.md](runtime.md#request-origin-policy)): requests with a Host that is not allowed, cross-site requests and untrusted cross-origin writes get 403; a non-empty write body that is not `application/json` (or `multipart/form-data` for uploads) gets 415.

| Status | Meaning |
|---|---|
| 400 | invalid body or query (bad enum, missing required field, bad JSON) |
| 401 | missing, expired, invalid or revoked credential on a protected route, invalid pairing code, or a machine token outside `/api/worker/*` |
| 403 | rejected by the request origin policy, insufficient principal scope, unavailable grant, or setup pending |
| 404 | resource not found |
| 409 | conflict: action not allowed in current state, duplicate unique value, T3 setup refused (other T3 environment, auto-pair unavailable) |
| 415 | write body not `application/json` / `multipart/form-data` |
| 502 | harness call failed, an action outcome is uncertain, or the harness does not list an added workspace (`workspace_not_listed`) |
| 504 | the harness did not confirm an add-workspace outcome (`outcome_uncertain`); retry with the same `requestId` |
| 503 | T3 not connected (no valid token) or DB unavailable |
| 500 | unexpected |

## Enums

| Name | Values |
|---|---|
| TaskState | `backlog` `launching` `running` `needs_input` `done` `failed` `interrupted` `cancelled` (`done` records the finished execution) |
| TaskStatus | `backlog` `running` `needs_input` `paused` `to_review` `failed` `completed` `closed` (derived, [tasks](api/tasks.md)) |
| PauseWhen | `turn` (once the agent's turn ends) `now` (interrupt it) |
| RuntimeMode | `approval-required` `auto-accept-edits` `auto` `full-access` (task default `full-access`) |
| InteractionMode | `default` `plan` (default `default`) |
| Delivery | `send` `steer` `queue` (default `send`) |
| RunBy | `stage` (Stage launches a tree member once its needs are completed in Stage; roots wait for a start) `agent` (Stage launches none on its own; a member whose needs are completed reads `ready` and notifies, for an agent to claim or a person to start). New tree and task default `stage`; a tree member follows its tree, a standalone task has its own ([ADR 0023](adr/0023-run-by.md)). Schedules have it too: `stage` launches each run, `agent` spawns each run as a task run by agent and launches nothing ([ADR 0024](adr/0024-schedule-run-by.md)) |
| Review | `optional` (an agent's done report, or an inferred completion, completes the task) `required` (it stays `done` for a person to complete; [ADR 0026](adr/0026-review-policy.md)). New tree default `optional`; a task's own `review` null inherits the tree's, `optional` outside a tree |
| Readiness | `blocked` (a need lacks user acceptance) `ready` (every need has user acceptance, and the tree is run by agent or the task has no needs or no harness connection; or a standalone task run by agent, not archived, [ADR 0025](adr/0025-ready-work-and-exclusive-claims.md)); backlog tasks only, else null |
| NotificationEvent | `needs_input` `failed` `ready` `completed` `agent_message` `tree_completed` `schedule_started` `schedule_skipped` `done` `update_blocked` (display order; `done` is an untracked session's finished run, `agent_message` what an [agent told the user](reference/notify.md), `update_blocked` a worker's update that needs its owner) |
| ProjectSource | `app` (created via stage) `t3` (imported from T3) |
| T3State | `unreachable` `unpaired` `expired` `rejected` `connected` (see [T3 details](api/connection-setup.md#t3-details)) |

## Shared shapes

```jsonc
// ModelOption: T3 ProviderOptionSelection
{ "id": "effort", "value": "low" }          // value: string | boolean

// ModelOption with a launch option (T3: a new worktree from origin/main)
{ "id": "worktree", "value": true }
{ "id": "baseRef", "value": "origin/main" }
```

Where and how a session starts is a harness launch option in `executionConfig.options` (#420): the connection's capabilities declare them (see [capabilities](reference/harness.md#models-and-launch-options)) and its adapter translates them. T3: `worktree` (boolean), `baseRef` and `branch` (text, only with `worktree` `true`), sent as T3 `workspaceStrategy` (`root`, or `worktree` with `baseRef`, `branch` and `startFromOrigin` when `baseRef` starts with `origin/` or `upstream/`; T3 requires `baseRef` for a worktree, so a launch without one returns the task to backlog with the reason). Claude Code and OpenCode: `worktree` (the harness picks the base and branch). Codex: none. A dependent never starts from its predecessor's branch, and since API v10 the handoff no longer names it: it carries the predecessor's published result (PR, commit, links, summary). API v8 removed `workspace` (400, see [API v8 changes](api/changes-v8.md#api-v8-changes)).

## Section index

Code comments, migrations and these docs name sections as `docs/api.md "Tree rules"`. This table finds them by name. Subsections and routes are in their section file unless linked elsewhere.

| Section | File | Subsections |
| --- | --- | --- |
| Conventions | [this file](#conventions) |  |
| Enums | [this file](#enums) |  |
| Shared shapes | [this file](#shared-shapes) |  |
| Health | [health.md](api/health.md#health) |  |
| Users | [access.md](api/access.md#users) | Work attribution |
| Shared access transport | [access.md](api/access.md#shared-access-transport) | Team selection, [Visibility](api/shared-work.md#visibility), [Evidence and references](api/shared-work.md#evidence-and-references), [Published results](api/shared-work.md#published-results), [Team catalog](api/teams.md#team-catalog), [Starts](api/shared-work.md#starts), [Automation](api/shared-work.md#automation), [Live sessions](api/shared-work.md#live-sessions), [Machine runs](api/shared-work.md#machine-runs), [Teams](api/teams.md#teams), [Machine and connection sharing](api/teams.md#machine-and-connection-sharing), [Worker registrations](api/teams.md#worker-registrations) |
| Machines | [machines.md](api/machines.md#machines) | [`Machine`](reference/machine.md#wire-shapes), [Load](reference/machine.md#load), [Capacity](reference/machine.md#capacity), Machine load, Sessions started outside Stage, Enrollment keys, [Worker routes (`/api/worker/*`)](api/worker.md#worker-routes-apiworker), [Worker observation](api/worker.md#worker-observation) |
| Harness connections (API v6) | [connections.md](api/connections.md#harness-connections-api-v6) | Per machine (`/api/machines/{id}/harnesses...`), [Harness kinds](reference/harness.md#harness-kinds), [Connection status](reference/harness.md#connection-status), [Connections](reference/harness.md#connections) |
| T3 connection, sync | [connection-setup.md](api/connection-setup.md#t3-connection-sync) | T3 details, Action `pair`, Action `auto-pair`, Disconnect (`DELETE /api/harnesses/t3/connection`), Settings (`PUT /api/harnesses/t3/settings`) |
| Logical project groups | [projects.md](api/projects.md#logical-project-groups) |  |
| Projects | [projects.md](api/projects.md#projects) | Workspace discovery and project identity, [Add a workspace](reference/project.md#add-a-workspace), [Move a workspace](reference/project.md#move-a-workspace), Browse folders, Retired workspace routes, Workspace route authorization, [Harness and connection records](api/connections.md#harness-and-connection-records), [Identity contract (API 5)](api/connections.md#identity-contract-api-5), [OpenCode, Claude Code and Codex setup](api/connection-setup.md#opencode-claude-code-and-codex-setup) |
| Tasks | [tasks.md](api/tasks.md#tasks) | [Operations](reference/task.md#operations), [`GET /api/tasks/:id/sessions/:attempt`](api/sessions.md#get-apitasksidsessionsattempt), [`GET /api/connections/:connectionId/capabilities`](reference/harness.md#models-and-launch-options), [Declared actions and facts](reference/harness.md#declared-actions-and-facts), [Session interaction (API v6)](api/sessions.md#session-interaction-api-v6) |
| One-time secret requests | [secret.md](reference/secret.md) | [Owner review and saved input](api/secret-requests.md) |
| Elevated commands | [exec.md](reference/exec.md) | [Agent routes](reference/exec.md#agent-routes), [person routes](reference/exec.md#person-routes) |
| Journals | [journal.md](reference/journal.md) |  |
| Trees | [tree.md](reference/tree.md) |  |
| Agent-run tasks | [agent-run.md](api/agent-run.md#agent-run-tasks) | Ready work, Claim brief, Pickup brief, Tree brief, [Agent questions](reference/ask.md), Reporters and claim sessions, Review policy, Takeover and observation |
| Schedules | [schedule.md](reference/schedule.md) | Schedule rules |
| Images | [tasks.md](api/tasks.md#images) |  |
| Explicit session lookup | [connections.md](api/connections.md#explicit-session-lookup) |  |
| API v10 changes | [changes.md](api/changes.md#api-v10-changes) |  |
| API v9 changes | [changes.md](api/changes.md#api-v9-changes) |  |
| API v8 changes | [changes-v8.md](api/changes-v8.md#api-v8-changes) |  |
| API v7 changes | [changes-v8.md](api/changes-v8.md#api-v7-changes) |  |
| API v6 changes | [changes-v8.md](api/changes-v8.md#api-v6-changes) |  |
| API v3 retirement | [changes-v8.md](api/changes-v8.md#api-v3-retirement) |  |
| References | [context.md](reference/context.md#references) |  |
| Stage links | [desktop.md](api/desktop.md#stage-links) | [Open in the desktop app](api/desktop.md#open-in-the-desktop-app) |
| Notes | [note.md](reference/note.md) |  |
| Snippets | [snippet.md](reference/snippet.md) | [Task and schedule workspace selection](reference/project.md#task-and-schedule-workspace-selection) |
| Preferences | [notifications.md](api/notifications.md#preferences) |  |
| Notifications (Web Push) | [notifications.md](api/notifications.md#notifications-web-push) | Push payload, Presence |
| Notifications inbox | [notifications.md](api/notifications.md#notifications-inbox) | Team delivery (#903) |
| Notification rules | [notifications.md](api/notifications.md#notification-rules) |  |
| State mapping | [connections.md](api/connections.md#state-mapping) |  |
| User acceptance (API v4) | [completion.md](api/completion.md#user-acceptance-api-v4) |  |
| Tree rules | [tree.md](reference/tree.md#tree-rules) |  |
| Outcomes | [completion.md](api/completion.md#outcomes) |  |
| Handoff | [completion.md](api/completion.md#handoff) |  |
| Agent interface | [agent-interface.md](api/agent-interface.md#agent-interface) |  |

Older section names that comments and migrations still use:

| Name | Now |
| --- | --- |
| Acceptance | [User acceptance (API v4)](api/completion.md#user-acceptance-api-v4) |
| Clear on view | [Push payload](api/notifications.md#push-payload) |
| Done, archive and delete | [Outcomes](api/completion.md#outcomes) |
| Pending questions | [Session interaction (API v6)](api/sessions.md#session-interaction-api-v6) |
| Predecessor base | removed; [Handoff](api/completion.md#handoff) carries the published result |
| Session batch | removed in v9; [API v9 changes](api/changes.md#api-v9-changes) names the replacement |
| T3 connection | [T3 connection, sync](api/connection-setup.md#t3-connection-sync) |
| Worker channel | [`GET /api/worker/channel`](api/worker.md#get-apiworkerchannel) |
