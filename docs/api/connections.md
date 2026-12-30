# Harness connections and records

Part of the [REST API reference](../api.md): read its conventions, enums and shared shapes too. Its section index finds a section named in quotes.

## Harness connections (API v6)

The descriptor's `setup` defines settings `fields`, connection `actions` and a boolean `disconnect`. Settings and actions share the [field schema](capabilities.md#declared-actions-and-facts). A harness can provide its own setup panel. An unknown kind is 404. When the machine disallows the kind, these routes return 409 `harness_unavailable` with the machine's reason. A kind without a connector on the machine also returns 409. Pairing or connecting can create the first connection.

### `GET /api/harnesses/{kind}/status`
200 `HarnessStatus`:
```json
{
  "kind": "t3",
  "name": "T3",
  "connectionId": 1,
  "configured": true,
  "connected": true,
  "lastError": "",
  "state": "connected",
  "phase": "connected",
  "reason": "",
  "fields": [{ "id": "url", "value": "http://127.0.0.1:3773", "set": false, "source": "default" }],
  "actions": [{ "id": "pair", "available": true }, { "id": "auto-pair", "available": false, "reason": "The t3 CLI was not found on this machine." }],
  "facts": [{ "id": "publicUrl", "label": "Browser URL", "value": "http://127.0.0.1:3773", "link": "http://127.0.0.1:3773", "copyable": true }],
  "sync": { "lastError": null, "lastFullSyncAt": "2026-11-08T10:00:00Z", "running": false, "startedAt": null, "projects": 0, "sessions": 0 },
  "details": { "...": "the harness's own setup state, below" }
}
```
- `connectionId`, `configured`, `connected`, `lastError`: as in health, from the same connector (`lastError` and `reason` are omitted when empty). `state` is a harness-defined word (Codex: `connected`, `not_connected`, `signed_out`, `unreachable`, `not_installed`; OpenCode: `unconfigured`, `connected`, `unavailable`, `rejected`; T3: T3State). `reason`: why it is not connected.
- `phase` is `disconnected`, `needs_setup`, `connecting`, `connected`, `degraded` or `unavailable`. Optional `facts` carry display values. Optional `fix` carries `{text, command?}`. Stage displays the fix and offers to copy its command.
- `GET /api/connections/{id}/facts` returns `{facts: []}` or the last saved connected status facts. The read works while the worker is offline and returns 404 for forgotten connections.
- `fields`: each setting's current value (`source`: `saved` or `default`). No environment variable sets a field. A secret's `value` is always `""`; `set` says whether one is stored.
- `actions` reports current setup action availability with a reason and optional error code for an unavailable action.
- `sync`: Stage’s last setup error, last successful full sync and current full sync progress. The error and timestamps can be null.
- `details`: the harness's setup panel state (T3: the T3 details; OpenCode: the OpenCode details; Codex: the Codex details). Generic clients ignore it.
- Refreshes a stale probe first (bounded, T3: 3s; OpenCode health check: 4s; Codex: the daemon CLI's 20s). Codex reuses a probe for 5s; `?refresh=1` forces one.

### `PUT /api/harnesses/{kind}/settings`
Body: one strict JSON object keyed by setup field id; `null` resets a setting to its default. 200 `HarnessStatus` (freshly probed), plus `replaced` (the retired connection, as in `GET /api/connections`) when the change retired the active connection. 400 invalid or unknown field. 409 the harness's own conflicts (below).

### `POST /api/harnesses/{kind}/actions/{action}`
Use this route for setup before a connection ID exists. The request body is the action input object. An empty body means `{}`. Success returns the existing `HarnessStatus` with the action message, optional link and the replaced connection record when applicable. For an existing connection, the scoped route below returns the action result directly.

### `DELETE /api/harnesses/{kind}/connection`
Forget the connection's credentials; the connection keeps its identity, tasks and history. 200 `HarnessStatus`. 409 when the descriptor's `setup.disconnect` is false.

### Per machine (`/api/machines/{id}/harnesses...`)
`GET /api/machines/{id}/harnesses`, `GET .../{kind}/status`, `PUT .../{kind}/settings`, `POST .../{kind}/actions/{action}` and `DELETE .../{kind}/connection` are the routes above for machine `{id}`; `/api/harnesses...` is machine 1 (this server). Unknown or removed machine: 404. A remote machine's setup runs on its worker ([execution.md](../execution.md#remote-machines)): credentials stay there. When its worker cannot answer: 503 `{error, code}` with `machine_offline` (not connected, or no reply in time), `machine_needs_update` (another API version, or a worker without this harness's setup) or `machine_setup_starting` (connected, still composing its setup; retry). Health and `GET /api/harnesses` report an offline remote connection as not connected with the offline reason as `lastError`. A remote machine's connection is created by its first pairing or connect.

## Harness and connection records

- `GET /api/harnesses`: the harness kinds this server knows and what this machine can run: `{machine: {id, label, createdBy, profile: {kind, localProcesses}}, harnesses: [{kind, name, localProcesses, sessions, stateReasons, closures: [{signal, provenance, setting, completed, via}], linkSchemes, webAddress?, unlistedRequests?, setup: {fields, actions, disconnect}, attribution: {metaKeys, env?, precedence?: {owns?, yields?}, origin?: {env?}}, launch, wraps?: {origins}, available, reason?, connectable, localSetup?: {available, reason?}}]}`. `setup` and `connectable`: see [Harness connections](#harness-connections-api-v6). `launch`: `reserved` or `correlated`, how a launch learns its session identity ([launch identity](../execution.md#launch-identity)). `attribution`: how the harness names an agent's session: `metaKeys` are MCP `_meta` keys it sends per call, `env` the variable it sets to the session id in agent processes, which the CLI and stdio MCP read (see [Agent interface](agent-interface.md#agent-interface)). `precedence` ranks `env` when several harness variables are set: `owns` and `yields` are `[{env, value?}]` conditions (`value` absent: any non-empty value). `origin`: the harness records the client that started each session, so another harness may wrap it; `env` is the variable holding that origin in its agents (Claude Code `CLAUDE_CODE_ENTRYPOINT`). `wraps`: the harness runs other harnesses' sessions and leaves these `origins` in them (T3: `t3-code`, `T3 Code`); Stage refuses to track such a session on the wrapped harness (409 `session_refused`, "Stage follows it through T3."), and when the wrapper's `env` is set (or a wrapped harness's origin variable holds one of its origins) the wrapped harness's `env` yields to it ([module policies](../execution.md#modules-and-the-registry)). `profile.kind`: `desktop` (a managed per-user service: the server's, or on a remote machine the worker service), `server` (foreground `stage serve` or `stage worker run`) or `container` (the Docker image). `localProcesses` says whether the module requires a profile that permits local processes. `sessions` says whether its sessions live on a machine or in the cloud, independently of process requirements. `stateReasons` lists the reasons the module may report with observations. A remote machine reports its worker's last advertised profile and returns the worker's fix when setup is unavailable. Before the worker advertises its profile, setup replies can return 503 `machine_offline` or `machine_setup_starting`. `closures`: the closure signals the harness reports and the copy for each: `setting` labels its auto-complete toggle, `completed` and `via` describe an inferred completion with that `provenance`. `linkSchemes`: the harness's own native URL schemes, an empty array when it declares none. The registry requires unique lower-case scheme names without a colon matching `^[a-z][a-z0-9+.-]*$` and reserves `http`, `https`, `ftp`, `ftps`, `mailto`, `tel`, `javascript`, `data`, `vbscript`, `file`, `blob`, `about`, `stage` and all `stage-` prefixes. T3 declares `t3code`. `webAddress` is true when a session link can need a browser address in connection settings. `unlistedRequests`: the harness can wait on requests Stage can't list (its `respond` lists only some kinds), so a needs-input session with none listed waits on one of those, not on a reply; the value says where to answer them (T3: "Approve permission requests in T3."), and the app shows it instead of a Reply composer. Clients use the descriptor for closure copy and for rendering harness links in replies. See [descriptor policies](../execution.md#descriptor-policies).
  - `localSetup` reports whether automatic pairing is available on the selected machine, including a worker. It applies to available, connectable network harnesses with a visible primary setup action and no configured connection. T3 checks for a loopback URL and its CLI. OpenCode checks its registered local service. These checks share a three-second budget. A container profile disables local setup without probing. A failed check disables the shortcut with a reason. Manual pairing remains available through Add connection.
- `GET /api/connections`: `{connections: [{id, machineId, harness, configured, autoComplete, active, label, retiredAt, forgottenAt, tasks, bindings}]}`, active first. `machineId`: the main machine or worker that runs the instance. A connection records one harness instance. At most one per kind is active on a machine. Use the returned IDs. A replacement gets its own ID and a revived connection keeps its old ID. `autoComplete` (default true): a closure in this harness may complete a done task (see ["Inferred completion"](completion.md#user-acceptance-api-v4)). `label`: the instance's name (T3 label, OpenCode address). `retiredAt`: when another instance replaced it (null while active); a retired connection keeps its tasks, sessions and bindings as history, is never polled, linked or launched on, and is `configured: false`. `forgottenAt`: set by DELETE. `tasks`, `bindings`: tasks and active bindings it holds.
- `PUT /api/connections/:connectionId/auto-complete`: strict `{autoComplete: boolean}`. 200 `{connection}`; 400 missing/invalid body; 404 unknown connection.
- `PUT /api/connections/:connectionId/new-task-config`: strict `{config: {model, options} | null, workspaceId?}`, the connection's Stage defaults: the model and options new tasks on it start with, overriding the harness default (`newTaskConfig` on its row; null or an empty config clears them). Checked against the connection's capabilities, or with `workspaceId` against that workspace's (a harness such as OpenCode lists models per workspace); the defaults still apply to the whole connection. Pairing another instance of the harness carries them to the replacement. They resolve once, at creation (task, schedule, or a duplicate draft): an omitted `executionConfig` takes them wholesale; an explicit model wins outright (no default options merge in); a config with options, `permission` or `mode` but no model keeps the default model and gains the default options it does not set; an explicit empty `executionConfig` asks for the harness defaults and takes nothing. Defaults the chosen workspace does not offer are left out, so the harness default applies; a model the caller names is still refused. An offline machine's are kept and checked at launch. Existing tasks and schedules, and a schedule's spawned tasks, keep their stored config when the defaults later change. 200 `{connection}`; 400 unknown or replaced connection, a model or option value the connection does not offer, or a `permission` / `mode` (never part of the defaults).
- `DELETE /api/connections/:connectionId`: forget a retired connection, or an active one that is disconnected (`configured: false`) on a machine that answers (the local machine or an online worker): it retires (the default connection is cleared; its tasks, backlog and schedules stay as history) and is forgotten at once. Removed outright when no task, session or launch references it; otherwise its tasks and history stay (still naming it), its identity is cleared (that instance can no longer revive it; pairing it again starts a new connection), its bindings are deactivated, and grouped catalog rows remain visible as retired history. 204. 404 unknown or already forgotten. 409 the connection is connected (`Disconnect it first`), or its machine is offline.
- `POST /api/connections/:connectionId/observations`: an external bridge or hook pushes observations of the connection's sessions, for a harness Stage cannot poll or stream well ([external push](../execution.md#external-push)). Strict body `{observations: Observation[]}`, 1 to 100 (body at most 1 MiB); `Observation` uses the adapter contract's JSON. Keys are `session` (`{connectionId, externalSessionId}`), `project`, `title`, `state`, `active`, `archived`, `child`, `branch`, `directory`, `links`, `createdAt`, `updatedAt`, `startedAt`, `endedAt`, `executionId`, `config`, and optional `parent`, `reply`, `usage`, `dataChangedAt`, `closed`, `stateReason` and `origin`. `dataChangedAt` is when the harness last pushed a change to session data Stage reads on demand (native queue, usage); a push without it keeps the stored one, and an older one never moves it back ([execution.md](../execution.md#the-snapshot)). `links` may contain `web`, `native` and `command`. `reply` contains `itemId`, `runId`, `text`, `truncated` and `updatedAt`. For the removed keys and their 400 responses, see [API v9 changes](changes.md#api-v9-changes). Bridge pushes share ingest rules with local adapter events and worker batches. The coordinator's apply path enforces the harness's policies, updates task state and checks inferred completion. `updatedAt` orders snapshots: one older than the stored observation never replaces it. 200 `{results: [{status, reason?}]}`, one per observation in order: `ingested` (the owning task took it), `ignored` (no task owns the session, left to discovery; or its task is launching and the launch reconciles it), `invalid` (malformed: unknown state or reason, contradictory activity, missing identity or `updatedAt`, an `updatedAt` or `dataChangedAt` more than 5 minutes ahead of the server's clock (it would pin the stored snapshot), a reason the harness may not report; nothing changes; `reason` says why). Polling continues and reconciles. 400 bad JSON, unknown field, an empty or oversized batch, or any observation whose session is on another connection (nothing is ingested); 404 unknown connection; 409 `connection_retired` (a replaced connection). Any active connection accepts pushes, including one whose worker is offline or incompatible. 403 `gateway_forbidden` through a worker's agent gateway for a connection of another machine. A storage failure is 500 after the observations before it were ingested; pushing the batch again is safe. No MCP tool or CLI command pushes.
- Retired connections: creating or moving a task or schedule to a retired connection returns 409 `code: "connection_retired"`. Tasks carry `harness`, `connectionActive` and `connectionLabel`; project bindings carry `connectionActive` and `connectionLabel`. Tasks on retired connections omit live session links and retain recorded evidence.

Request `/api/connections/:connectionId/capabilities?workspaceId=ID` for options for an exact workspace. The scoped session context route previews a session no task owns or claims (see [Agent interface](agent-interface.md#agent-interface)). Task detail includes a bounded finalReply, the session's `usage` when its harness reports one, and `links.web`, `links.native` or `links.command` when available. `links.command` is a shell command that resumes the session in the harness's own client; hosts offer to copy it (Copy resume command) when there is no destination to open. Capabilities may list harness-wide `options` (any model) beside each model's `options`; an `executionConfig` may set the union, and option ids never collide (capabilities that reuse an id are rejected).

External deletion or connection failure retains Stage metadata, tasks and
history. Launch checks the saved workspace on its owning connection. A
missing pin returns 409 `destination_required`. An unavailable pin returns
409 `destination_unavailable`. Edit backlog work or a schedule to reselect the
workspace.
Claimed attempts and uncertain retries retain the original connection,
native workspace ID, root and any binding revision.

## Identity contract (API 5)

Use matching API 5 server, CLI and desktop builds. Project `externalProjectId`,
`workspaceRoot` and `source` are replaced by `bindings`. Session/task wire names
use `externalSessionId` and `externalProjectId`, with `connectionId`.
A scoped reference is `{connectionId, externalSessionId}`; tasks expose `session`
and `originSession`, journal entries `sourceSession`, accepted evidence `session`,
and resolved references `session`. A raw ID is never globally unique.

Bare historical session references explicitly mean the local machine's active T3 connection.
Storage holds no bare IDs: migration 0027 resolved stored ones to session
identities (the row's own connection, else an existing T3 identity, else the
local active T3; unresolvable ones became null) and 0028 dropped the columns.
Task and schedule requests use `originSession`; journal notes
use `sourceSession` (API v6 removed `originThreadId`, `needsSessionId`, `sourceThreadId` and `callerThreadId` as inputs). T3 cache tables and historical links remain intact. Migration
does not rewrite accepted snapshot JSON or journal text.

See [explicit session lookup](#explicit-session-lookup) for the current
named-session contract.

Backlog tasks can be saved for planning without a workspace. Launch
requires a verified exact pin before claiming an attempt. A cron occurrence
with a missing or unavailable pin records a skip with a repair reason.

Save-and-start requests retain the saved task if launch preflight fails. The task
stays in backlog with `lastError` and a journal event naming the repair; no launch
attempt is consumed.

## State mapping

The adapter maps harness state to Stage observations. Active execution and pending
input take precedence over earlier outcomes. Completed execution maps to done;
unknown or missing replies preserve the last known state. Connection health is
separate. Polling and recovery change acceptance only through inferred completion. See [execution.md](../execution.md).

## Explicit session lookup

`GET /api/connections/:connectionId/sessions/:id/context` (see [Agent interface](agent-interface.md#agent-interface)) is the session read; API v8 removed the T3 thread read `GET /api/connections/:connectionId/sessions/:id` (404).

Stage refuses a session another registered harness wraps (its origin among that harness's `wraps`): 409 `session_refused` naming the harness that follows it (a Claude Code session T3 started: "This Claude Code session was started by T3. Stage follows it through T3."). Session context lookups and resolving such a session from a pasted link or ID (`GET /api/refs/resolve`) answer the same 409.

A context preview of a session no task owns or claims leaves tasks,
notifications and read receipts unchanged. Stage no longer binds an
existing session to a task: a session tracks its work by creating and
claiming it ([ADR 0022](../adr/0022-claim-replaces-adoption.md)).
