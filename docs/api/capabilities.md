# Capabilities and actions

Part of the [REST API reference](../api.md): read its conventions, enums and shared shapes too. Its section index finds a section named in quotes.

## `GET /api/connections/:connectionId/capabilities`
Stage-owned operation availability/reasons, models/options, permissions,
interaction modes and launch options. `operations` maps every operation
(`launch`, `stop`, `reply`, `attention`, `images`,
`respond`, `send`, `steer`, `queue`, `queueManage`, `queueEdit`, `queueReorder`, `activity`, `sessionRename`, `workspaceAdd`,
`directoryBrowse`, `sessionList`) to `{available, reason?}`. An unavailable operation says why.
When the selected folder resolves to a different native project, a workspace
scope can disable `launch` and return `replacementExternalId`. Match that
external ID and the exact folder in the same connection's refreshed workspace
inventory. Confirm the replacement before [updating the task](tasks.md#patch-apitasksid).
`workspaceSources`, when present, lists the sources for
[adding a workspace](projects.md#add-a-workspace).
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

## Declared actions and facts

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
people and agents alike (MCP `run_action` `confirmed`). A session's own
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
