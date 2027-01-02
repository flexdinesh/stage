# Harness

One page per [capability](README.md). Shared REST conventions are in [api.md](../api.md).

A harness runs agent sessions. A connection is one instance of it on a machine: where tasks launch. This capability reads what each harness declares (its models, launch options and actions) and runs those actions. It knows no harness by name.

## When to use it

- Choose a model or a launch option for a task: `harness models`.
- Run something a harness offers on a session, workspace or connection, when the user asks: `harness action`.
- Find out why work cannot launch: `harness status`, `harness connections`.

Not for answering or messaging a session: the user does that. Not for finding a destination: [project](project.md).

## What it owns

The connection records and the default connection. The [harness](../execution.md#ownership-stage-and-the-harness) owns its sessions, models, settings and what an action does.

Setting a connection up (settings, pairing, disconnecting, forgetting) and its new-task defaults are a person's: [harness connections](../api/connections.md), [setup of each harness](../api/connection-setup.md), `stage harness KIND` on the server.

## Who may call it

Every person and agent. On a server with teams: `list` and `status` need the machine's owner or a grant to add connections there, `models` and actions a connection the caller may use, and `connections` lists those it may see ([sharing](../api/teams.md#machine-and-connection-sharing)). No operation is in the runner profile.

MCP always acts as an agent: it lists and runs only the actions that allow agents. The CLI is an agent in an agent's session, else a person.

## Where it runs

On the server. The CLI and MCP send REST requests from any machine, a worker's through its [agent gateway](../runtime.md#agent-gateway), where setup refuses. An action runs in the harness, on the connection's machine.

## Operations

| CLI | MCP | REST | Effect | Runner |
| --- | --- | --- | --- | --- |
| `stage harness list` (`ls`, or no verb) | `harness_list` | `GET /api/harnesses` | read | no |
| `stage harness status KIND` | `harness_status` | `GET /api/harnesses/:kind/status` | read | no |
| `stage harness connections` | `harness_connections` | `GET /api/connections` | read | no |
| `stage harness models` | `harness_models` | `GET /api/connections/:connectionId/capabilities` | read | no |
| `stage harness action list` (`ls`) | `harness_action_list` | `GET /api/connections/:id/actions` | read | no |
| `stage harness action run ACTION` | `harness_action_run` | `POST /api/connections/:id/actions/:action` | write | no |
| `stage harness preferences` | `harness_preferences` | `GET /api/preferences` | read | no |

- `list` and `status` take a machine (`--machine ID`, `machineId`) and then read `/api/machines/:id/harnesses...`. Default: the server's own.
- `stage harness KIND` and `stage harness KIND status` are the setup command: the same data with the harness's own panel.
- `stage models` is `stage harness models`, and `stage action VERB` is `stage harness action VERB`.
- An action's target is a connection, a task or a project's workspace, each with its own [route](#declared-actions-and-facts).

Flags: `stage harness --help`. MCP inputs: `stage tools NAME`. `harness_models` returns `{capabilities}` and `harness_action_list` `{actions}`; `harness action list --json` prints the array itself.

Former tool names `list_harnesses`, `get_harness_status`, `list_connections`, `list_models`, `list_actions`, `run_action` and `get_preferences` still work, unlisted, for one minor release.

## Wire shapes

### Harness kinds

- `GET /api/harnesses`: the harness kinds this server knows and what this machine can run: `{machine: {id, label, createdBy, profile: {kind, localProcesses}}, harnesses: [{kind, name, localProcesses, sessions, stateReasons, closures: [{signal, provenance, setting, completed, via}], linkSchemes, webAddress?, unlistedRequests?, setup: {fields, actions, disconnect}, attribution: {metaKeys, env?, precedence?: {owns?, yields?}, origin?: {env?}}, launch, wraps?: {origins}, available, reason?, connectable, localSetup?: {available, reason?}}]}`. `setup` and `connectable`: see [harness connections](../api/connections.md#harness-connections-api-v6). `launch`: `reserved` or `correlated`, how a launch learns its session identity ([launch identity](../execution.md#launch-identity)). `attribution`: how the harness names an agent's session: `metaKeys` are MCP `_meta` keys it sends per call, `env` the variable it sets to the session id in agent processes, which the CLI and stdio MCP read (see [Agent interface](../api/agent-interface.md#agent-interface)). `precedence` ranks `env` when several harness variables are set: `owns` and `yields` are `[{env, value?}]` conditions (`value` absent: any non-empty value). `origin`: the harness records the client that started each session, so another harness may wrap it; `env` is the variable holding that origin in its agents (Claude Code `CLAUDE_CODE_ENTRYPOINT`). `wraps`: the harness runs other harnesses' sessions and leaves these `origins` in them (T3: `t3-code`, `T3 Code`); Stage refuses to track such a session on the wrapped harness (409 `session_refused`, "Stage follows it through T3."), and when the wrapper's `env` is set (or a wrapped harness's origin variable holds one of its origins) the wrapped harness's `env` yields to it ([module policies](../execution.md#modules-and-the-registry)). `profile.kind`: `desktop` (a managed per-user service: the server's, or on a remote machine the worker service), `server` (foreground `stage serve` or `stage worker run`) or `container` (the Docker image). `localProcesses` says whether the module requires a profile that permits local processes. `sessions` says whether its sessions live on a machine or in the cloud, independently of process requirements. `stateReasons` lists the reasons the module may report with observations. A remote machine reports its worker's last advertised profile and returns the worker's fix when setup is unavailable. Before the worker advertises its profile, setup replies can return 503 `machine_offline` or `machine_setup_starting`. `closures`: the closure signals the harness reports and the copy for each: `setting` labels its auto-complete toggle, `completed` and `via` describe an inferred completion with that `provenance`. `linkSchemes`: the harness's own native URL schemes, an empty array when it declares none. The registry requires unique lower-case scheme names without a colon matching `^[a-z][a-z0-9+.-]*$` and reserves `http`, `https`, `ftp`, `ftps`, `mailto`, `tel`, `javascript`, `data`, `vbscript`, `file`, `blob`, `about`, `stage` and all `stage-` prefixes. T3 declares `t3code`. `webAddress` is true when a session link can need a browser address in connection settings. `unlistedRequests`: the harness can wait on requests Stage can't list (its `respond` lists only some kinds), so a needs-input session with none listed waits on one of those, not on a reply; the value says where to answer them (T3: "Approve permission requests in T3."), and the app shows it instead of a Reply composer. Clients use the descriptor for closure copy and for rendering harness links in replies. See [descriptor policies](../execution.md#descriptor-policies).
  - `localSetup` reports whether automatic pairing is available on the selected machine, including a worker. It applies to available, connectable network harnesses with a visible primary setup action and no configured connection. T3 checks for a loopback URL and its CLI. OpenCode checks its registered local service. These checks share a three-second budget. A container profile disables local setup without probing. A failed check disables the shortcut with a reason, unless the machine reports a package for the harness that needs a step first: the shortcut then opens those steps. Manual pairing remains available through Add harness.

### Connection status

`GET /api/harnesses/:kind/status` → 200 `HarnessStatus`:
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
  "details": { "...": "the harness's own setup state" }
}
```
- `connectionId`, `configured`, `connected`, `lastError`: as in health, from the same connector (`lastError` and `reason` are omitted when empty). `state` is a harness-defined word (Codex: `connected`, `not_connected`, `signed_out`, `unreachable`, `not_installed`; OpenCode: `unconfigured`, `connected`, `unavailable`, `rejected`; T3: T3State). `reason`: why it is not connected.
- `phase` is `disconnected`, `needs_setup`, `connecting`, `connected`, `degraded` or `unavailable`. Optional `facts` carry display values. Optional `fix` carries `{text, command?}`. Stage displays the fix and offers to copy its command.
- `fields`: each setting's current value (`source`: `saved` or `default`). No environment variable sets a field. A secret's `value` is always `""`; `set` says whether one is stored.
- `actions` reports current setup action availability with a reason and optional error code for an unavailable action.
- `sync`: Stage’s last setup error, last successful full sync and current full sync progress. The error and timestamps can be null.
- `details`: the harness's [setup panel state](../api/connection-setup.md). Generic clients ignore it.
- Refreshes a stale probe first (bounded, T3: 3s; OpenCode health check: 4s; Codex: the daemon CLI's 20s). Codex reuses a probe for 5s; `?refresh=1` forces one.

### Connections

- `GET /api/connections`: `{connections: [{id, machineId, harness, configured, autoComplete, active, label, retiredAt, forgottenAt, tasks, bindings, newTaskConfig}]}`, active first. `machineId`: the main machine or worker that runs the instance. A connection records one harness instance. At most one per kind is active on a machine. Use the returned IDs. A replacement gets its own ID and a revived connection keeps its old ID. `autoComplete` (default true): a closure in this harness may complete a done task (see ["Inferred completion"](../api/completion.md#user-acceptance-api-v4)). `label`: the instance's name (T3 label, OpenCode address). `retiredAt`: when another instance replaced it (null while active); a retired connection keeps its tasks, sessions and bindings as history, is never polled, linked or launched on, and is `configured: false`. `forgottenAt`: set by DELETE. `tasks`, `bindings`: tasks and active bindings it holds. `newTaskConfig`: the model and options [new tasks start with](../api/connections.md#harness-and-connection-records), null for the harness default. On a shared server a row also has the caller's `access`, and one they may use but not configure leaves out `autoComplete`, `forgottenAt`, `tasks`, `bindings` and `newTaskConfig`.

### Models and launch options

`GET /api/connections/:connectionId/capabilities`: Stage-owned operation availability/reasons, models/options, permissions,
interaction modes and launch options. `operations` maps every operation
(`launch`, `stop`, `reply`, `attention`, `images`,
`respond`, `send`, `steer`, `queue`, `queueManage`, `queueEdit`, `queueReorder`, `activity`, `sessionRename`, `workspaceAdd`,
`directoryBrowse`, `sessionList`) to `{available, reason?}`. An unavailable operation says why.
When the selected folder resolves to a different native project, a workspace
scope can disable `launch` and return `replacementExternalId`. Match that
external ID and the exact folder in the same connection's refreshed workspace
inventory. Confirm the replacement before [updating the task](../api/tasks.md#patch-apitasksid).
`workspaceSources`, when present, lists the sources for
[adding a workspace](project.md#add-a-workspace).
An option (harness-wide in `options`, or a model's) is `{id, kind?, label?,
values, default, fixed?, valueNotes?, unavailableValues?, dependsOn?}`: `kind` `choice` (one of `values`),
`boolean` (`true` or `false`) or `text` (a non-empty string; `values`
empty; leave it out for the harness default); an option without `kind`
(an older harness) is `boolean` when every value is a boolean, else
`choice`. `dependsOn` `{option, value}`: the option applies only when that
option (set, or by default) has that value; otherwise it is 400. Clients
render options by `kind` and `label` and never name one. Task/schedule `executionConfig` is
`{model,options,permission,mode}`; model IDs are opaque catalog keys. A model's
`permissions: null` (not reported) inherits the top-level `permissions`.
Legacy T3 request fields remain supported through translation. Create requests
cannot combine neutral config with legacy model/permission fields.

Pass `workspaceId` to scope capabilities to a catalog workspace on that
connection. With no selector the route returns connection-wide capabilities.
The `projectId` and `bindingId` queries are rejected with 400.

The optional string `modelListEmptyReason` explains why a harness that
supports model selection currently offers no models. Clients can show the
reason and retry the same scoped request. An empty model ID still requests
the harness default. Keep explicit selections until the user changes them.

`actions`, when present, advertises session and project action declarations
allowed to the caller. To check availability and run an action, select its
actual target through the routes below.

Choice launch options may supply `valueLabels`, keyed by their string values. The client shows these labels and submits the original value. An omitted Boolean follows the harness default and an explicit `false` overrides it.

`fixed: true` marks an option the harness has no setting for: an omitted option means `default`, so clients show the default selected and offer no "Harness default" (picking the default omits the option). `valueNotes` (keyed by a choice's string values) is a note the client shows while that value applies. `unavailableValues` (keyed the same way) lists values the option can't take now with the reason: the client lists them disabled with it, and a launch selecting one is 400 with the reason.

MCP and the CLI also leave out the actions only a person may run.

### Declared actions and facts

| Target | List with GET | Run with POST |
| --- | --- | --- |
| Connection | `/api/connections/{id}/actions` | `/api/connections/{id}/actions/{action}` |
| Session linked to a task | `/api/tasks/{id}/actions` | `/api/tasks/{id}/actions/{action}` |
| Project workspace | `/api/projects/{id}/actions?connectionId=ID&workspaceId=ID` | `/api/projects/{id}/actions/{action}?connectionId=ID&workspaceId=ID` |

The task ID resolves to its linked session on its actual connection.
Both project action routes require the exact workspace on the named
connection and check its current membership in the project. A workspace
that no longer belongs to the project returns 404. A listed workspace its
harness will not launch in (`blockedReason`) still takes project actions,
since one may fix it, and so does one its harness archived
(`catalogState: "archived"`), so it can be restored. A project action that
succeeds, or ends uncertain (502), refreshes the connection's inventory. The selected
workspace determines the action's capabilities and target. Lists return
an array of declarations, including unavailable actions with their reasons.

An action carries `{id, label, target, input?, primary?, confirm?, destructive, callers,
availability: {available, reason?}}`. Targets are `connection`, `session`
and `project`. `primary` asks the UI to emphasize the action. Callers are `["user"]` or `["user", "agent"]`. Input fields
carry `{id, label, kind, help?, required?, choices?}`. Kinds are `text`,
`url`, `secret`, `bool` and `choice`. Choices carry
`{id, label}` and the input supplies a choice ID.

POST takes the input object directly, including `{}` for no input. Unknown
or duplicate fields, wrong types, missing required values and invalid choices
return 400. A boolean field can explicitly be `false`. The owner validates
the opaque input against its own rules. An undeclared action, unknown target
or task without a linked session returns 404. A disallowed agent receives
403 `action_forbidden`. Unavailable or busy operations return 409
(`operation_unavailable`, `action_busy` or the connector's conflict code).

MCP and the worker agent gateway always use agent policy. A caller session
header or `Stage-Action-Agent: 1` restricts a direct request to agent policy.
The app and ordinary CLI use user policy on Stage's trusted deployment
boundary. Caller or permission fields in action input grant no rights.
User-only destructive actions require confirmation. The CLI uses
`--confirm` and a confirmed client sends `Stage-Action-Confirmed: 1`.
The owner receives that confirmation for every action and may require
it: Claude Code's project action `trust` answers 400 without it, from
people and agents alike (MCP `confirmed`). A session's own
state can require one too (its `confirm`, below).

Success returns `{message, facts?, link?, replaced?, journalError?}`.
`replaced` is the retired connection ID when applicable. A successful
session action adds a `session_action` event naming the action, target and
caller, with caller session provenance when available. The event excludes
input and the raw result. `journalError` means the action succeeded and
Stage could not record it. An offline worker before dispatch returns
503 `machine_offline`. A lost reply after dispatch returns
502 `action_outcome_unknown`. Check the harness before retrying.

A fact carries `{id, label, value, tone?, link?, copyable?}`. Tone is
`neutral`, `ok`, `warn` or `bad`. Labels and values are plain text.
Links may use HTTP, HTTPS or a native scheme the harness registers.
Observations can carry `facts`, which are also available on task detail.

An observation can carry `operations`: `{ "send"|"steer"|"queue": {available, reason?} }`,
the session's own availability of the message operations when it can't
take one now although the connection can (Claude Code once a session
continues in Claude Desktop, or while it moves there). Task detail serves
the current session's as `sessionOperations`.

An observation can also carry `actions`: `[{id, available, reason?, confirm?}]`, the
session's own availability of its declared session actions (for example
`archive` once the session is archived). `confirm` on an available state
is the confirmation the action needs for this session now, replacing the
declared `confirm` (Claude Code's `openDesktop` while a turn runs, since
it interrupts the turn). `GET /api/tasks/{id}/actions`
applies them from the last stored observation; `POST` applies them from
the fresh observation it reads before dispatch and returns 409
`operation_unavailable` with the harness's reason, or 400 ("Confirm
before running <label>: <confirm>") when the state carries a `confirm`
and the request has no `Stage-Action-Confirmed: 1`. A state never makes an
unavailable declaration available. A session action whose caller session
(`Stage-Caller-Session`) owns the task returns 403
`{"code": "self_action_forbidden"}` ([ADR 0011](../adr/0011-agent-operation-parity.md#never-on-its-own-work)).
The session archive actions per harness are in
[execution.md](../execution.md#actions-and-facts).

### Preferences

`harness_preferences` returns `{defaultConnectionId, notifyEvents}`: [`GET /api/preferences`](../api/notifications.md#preferences). On a shared server an agent reads an empty `notifyEvents`.

## States

A connection is active, or replaced by another instance (`retiredAt`) and then history: nothing launches on it. Its setup has a `state` in the harness's words and a `phase` every harness shares.

## Errors

| Status | When |
| --- | --- |
| 400 | a `projectId` or `bindingId` query on capabilities, action input its declaration does not allow, a missing confirmation |
| 403 `action_forbidden`, `self_action_forbidden` | an action only people may run, or an agent's action on its own task |
| 404 | an unknown kind, machine, connection, action or target |
| 409 `harness_unavailable`, `operation_unavailable`, `action_busy` | the machine or the harness cannot do it now. The message says why |
| 502 `action_outcome_unknown` | the action may have run: check the harness before retrying |
| 403 `resource_forbidden` | a machine or connection the caller may not use this way |
| 503 `machine_offline`, `machine_needs_update`, `machine_setup_starting` | the connection's machine cannot answer |

## Limits

A status read probes the harness only when its last probe is stale, for a few seconds at most. Stage checks an action's input against its declared fields; the harness checks what it means.

## Composes with

- **Task and schedule**: `connectionId`, and in `executionConfig` a model and options from `models`. A `taskId` is an action's target.
- **Project**: `connectionId` and `workspaceId` of a destination narrow `models` and target project actions. Workspace sources come from the same capabilities.
- **Machine**: its id selects whose harnesses to read.

An agent can use harnesses alone: no other capability is needed.
