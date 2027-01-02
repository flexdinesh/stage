# Schedule

One page per [capability](README.md). Shared REST conventions are in [api.md](../api.md); its section index finds a section named in quotes.

A schedule is a recurring task template: on each cron fire it spawns a new task (`scheduleId` set) with its config and images. Run by Stage it starts the task; run by agent the task waits in backlog for an agent to claim ([ADR 0024](../adr/0024-schedule-run-by.md)).

## When to use it

- The user asks for the same work again and again: a nightly check, a weekly update.

Not for:

- work that starts once: a [task](../api/tasks.md). Stage has no one-shot start time ([ADR 0020](../adr/0020-remove-one-shot-start.md));
- steps that wait for each other: a [tree](tree.md). Spawned tasks are standalone.

## What it owns

The template (title, prompt, images, run configuration, initial note), cron and zone, pause, who runs the tasks (`runBy`), and its run history.

It does not own the tasks it spawned: editing the schedule does not change them, and deleting it keeps them.

## Who may call it

Every person and agent that may see the schedule: on a server with teams, its [visibility](../api/shared-work.md#visibility) decides, and runs need an authorizer ([Automation](../api/shared-work.md#automation)). All routes are agent routes. The runner profile lists none of its tools.

`create` records the caller's session as `originSession`; spawned tasks inherit it. The CLI takes it from the harness session or `--caller-connection` and `--caller-session`, MCP from `callerSession` or the transport.

## Where it runs

The server keeps the clock and spawns the tasks; each runs where its connection is. `imagePaths` and `--image` read files on the caller's machine, so HTTP MCP refuses them: send `images`.

## Operations

| CLI | MCP | REST | Effect | Runner |
| --- | --- | --- | --- | --- |
| `stage schedule list` (`ls`, or no verb) | `schedule_list` | `GET /api/schedules` | read | no |
| `stage schedule show ID` (`get`) | `schedule_show` | `GET /api/schedules/:id` | read | no |
| `stage schedule create` (`add`, `new`) | `schedule_create` | `POST /api/schedules` | write | no |
| `stage schedule edit ID` (`update`) | `schedule_edit` | `PATCH /api/schedules/:id` | write | no |
| `stage schedule delete ID` (`rm`) | `schedule_delete` | `DELETE /api/schedules/:id` | destructive | no |
| `stage schedule run ID` | `schedule_run` | `POST /api/schedules/:id/run` | write | no |
| `stage schedule preview` | `schedule_preview` | `POST /api/schedules/preview` | read | no |

CLI only: `pause ID` and `resume ID`, which are `schedule_edit` with `paused`. Flags: `stage schedule --help`. MCP inputs: `stage tools NAME`.

The run configuration (connection, workspace, `executionConfig`, images, project) is the one tasks take, with the same flags and inputs. On edit, `imagePaths`, `images` and `--image` add to the images it has; `attachmentIds` alone sets the exact set; a null `executionConfig` (`--execution-config null`) clears it.

Results: `schedule_list` `{schedules}`, `schedule_show` the schedule with its `runs`, `schedule_run` the spawned task, `schedule_preview` `{next}`, `schedule_delete` `{deleted, id}`; the others return the schedule.

Former tool names `list_schedules`, `get_schedule`, `create_schedule`, `update_schedule`, `delete_schedule`, `run_schedule` and `preview_schedule` still work, unlisted, for one minor release.

## Wire shapes

`Schedule`:
```json
{
  "id": 3,
  "projectId": 1,
  "projectTitle": "stage",
  "title": "Nightly deps bump",
  "prompt": "bump deps, run tests",
  "connectionId": 1,
  "workspaceId": "ws_...",
  "executionConfig": { "model": "[\"claude\",\"claude-sonnet-5-5\"]", "options": [{ "id": "worktree", "value": true }, { "id": "baseRef", "value": "origin/main" }], "permission": "full-access", "mode": "" },
  "notes": "",
  "attachments": [],
  "cron": "0 2 * * *",
  "tz": "America/New_York",
  "paused": false,
  "runBy": "stage",
  "nextRunAt": "2026-11-11T20:30:00Z",
  "lastRunAt": "2026-11-10T20:30:00Z",
  "lastTaskId": 41,
  "lastTaskState": "done",
  "originSession": null,
  "createdAt": "2026-11-08T09:59:00Z",
  "stageLink": "https://stage.example.com/schedules/3",  // opens it in Stage; omitted in lists (docs/api.md "Stage links")
  "createdBy": 1,
  "sourceMachineId": null,
  "updatedAt": "2026-11-08T10:00:00Z"
}
```

- `createdBy`: the schedule's creator. Every task it spawns (cron fire or run now) and that task's initial notes are attributed to this user, not the caller.
- `cron`: standard 5-field expression (minute hour day-of-month month day-of-week; `@hourly|@daily|@weekly|@monthly|@yearly` also accepted). `@every` and `CRON_TZ=`/`TZ=` prefixes are rejected (400). Evaluated in `tz` (IANA), so DST is handled by the zone.
- `runBy`: `stage` (default; each run launches its task on the schedule's connection and workspace) or `agent` (each run spawns a standalone backlog task run by agent and launches nothing; no connection needed). Spawned tasks take it as their own `runBy`.
- `nextRunAt`: next fire (UTC); null while `paused`. `lastRunAt`: fire time of the newest run row (any outcome); null before the first.
- `lastTaskId` / `lastTaskState`: newest task this schedule spawned (null before the first).
- `originSession`: the session that created the schedule (agent provenance; set on create only). Spawned tasks inherit it as their `originSession`.
- `automation` (shared servers, run by Stage): who authorizes its runs and whether they are paused ([Automation](../api/shared-work.md#automation)). Omitted in personal mode.

`ScheduleRun`:
```json
{ "id": 9, "scheduleId": 3, "fireAt": "2026-11-10T20:30:00Z", "outcome": "started", "taskId": 41, "detail": "", "at": "2026-11-10T20:30:04Z", "task": null }
```

- `outcome`: `started` (task spawned and launched by the scheduler; launch result lives on the task), `ready` (run by agent: task spawned for an agent to pick up, nothing launches it), `skipped` (previous run still active, or, on Teams v1, automation paused; `detail` says which), `missed` (server was down across the fire time; one row per outage), `manual` (Run now).
- `task`: the spawned `Task` on detail reads, else null.

`ScheduleDetail` = `Schedule` + `{ "runs": ScheduleRun[] }` (newest first, at most 50, each with `task`).

### `GET /api/schedules`
Query (optional): `project` (project id), `dueWithin` (Go duration, e.g. `24h`: only unpaused schedules with `nextRunAt <= now + dueWithin`).
200 `{ "schedules": Schedule[] }` ordered by `nextRunAt` asc (paused last), then id.

### `POST /api/schedules`
Body `CreateScheduleRequest`: shared task config (`projectId connectionId workspaceId title prompt executionConfig attachmentIds originSession`), `notes` (initial-note template for each spawned task), required `cron` and `tz`, optional `paused` (default false) and `runBy` (`stage` default, or `agent`; else 400) and, on a shared server, `visibility`. Example: `"cron": "0 2 * * *", "tz": "America/New_York"`. `initialNote`, `treeId`, `needs`, `needsSession`, `review` and `start` are 400 (`startLocal` and `startTz` as removed inputs); spawned tasks are standalone and take the schedule's `runBy`.
`autoMachine` is 400: a schedule names its machine ([ADR 0040](../adr/0040-auto-machine.md)). `connectionId` and `workspaceId` are required together, or both omitted: run by agent ([ADR 0024](../adr/0024-schedule-run-by.md)), or run by Stage for a draft saved with `paused: true` ([ADR 0019](../adr/0019-tasks-without-a-connection.md)). 201 `Schedule` (`connectionId` null without a destination). 400 (invalid cron, zone or `runBy`, plus task field rules). 404 project. A missing destination on an unpaused schedule run by Stage, or a connection without a workspace, returns 409 `destination_required`.

### `GET /api/schedules/:id`
200 `ScheduleDetail`. 404.

### `PATCH /api/schedules/:id`
Body: any of the create fields (`attachmentIds` is the exact image set, as for tasks). `bindingId` is rejected with 400. A different `workspaceId` without `projectId` moves the schedule to that workspace's project, as for tasks. A null `workspaceId` returns 409 `destination_required`, except with `connectionId: null`, which removes the harness, its workspace and `executionConfig`. A schedule run by Stage with no connection stays paused: `paused: false`, removing the connection without `paused: true`, or switching `runBy` to `stage` without a connection or `paused: true` is 409 `destination_required`. `runBy` changes at any time (invalid: 400). Changing `cron`, `tz` or `paused` recomputes `nextRunAt` from now (resuming never fires a missed time). Spawned tasks are not changed. On Teams v1 an execution change re-authorizes or pauses automation ([Automation](../api/shared-work.md#automation)); `nextRunAt` stays null while it is paused.
200 `Schedule`. 400. 404.

### `DELETE /api/schedules/:id`
204. Spawned tasks are kept (their `scheduleId` becomes null). 404.

### `POST /api/schedules/:id/run`
Run now: spawn a task, ignoring `paused` and the overlap rule (on a shared server the caller needs Start, else `403 destination_unavailable` with nothing spawned); records a `manual` run; `nextRunAt` unchanged. Run by Stage it starts the task immediately; launch errors land on the task (`failed` + `lastError`). Run by agent it starts nothing: the task stays `backlog`, run by agent, and notifies `ready`.
201 `Task`. 404. A missing or unavailable destination (run by Stage, or a connection run by agent whose workspace no longer resolves) returns 409 with repair guidance.

### `POST /api/schedules/preview`
Body `{ "cron": "0 2 * * 1-5", "tz": "America/New_York" }`. 200 `{ "next": [ISO, ISO, ISO] }` (up to three next fires, UTC). 400 with the parse error message.

### `POST /api/schedules/:id/resume-automation`
Shared servers: confirms paused automation ([Automation](../api/shared-work.md#automation)). No tool or CLI verb.

## Schedule rules

- The scheduler ticks every 15s (and on start).
- One schedule runner per active connection fires schedules run by Stage on it; one connection-independent runner fires schedules run by agent and launches nothing.
- A schedule run by Stage with no connection is always paused, so it never fires; Run now is 409 `destination_required`. A schedule run by agent needs no connection.
- Recurring, per unpaused schedule with `nextRunAt <= now`, in one transaction (holds the database write lock):
  - `now - nextRunAt > 2m` (server was down): record one `missed` run (`detail`: `missed N fires`), advance `nextRunAt` to the first fire after now. Nothing starts.
  - A previous spawned task still pending (spawned by a fire and not launched yet, or held), waiting for an agent (`backlog`, run by agent, unaccepted, not archived), `launching`, `running` (a claimed task included) or `needs_input`: record `skipped` (`detail`: `#41 still running`, `#41 still waiting for an agent`), advance. A task in `done` does not block a schedule, even while awaiting acceptance.
  - A missing or unavailable workspace pin records a `skipped` run with the repair reason and advances `nextRunAt`.
  - Else spawn a `backlog` task (config + images copied, `scheduleId`, the schedule's `runBy`), record `started` with the task (run by Stage) or `ready` (run by agent), advance.
- Then the scheduler launches every task a fire spawned (a `started` run) that is still `backlog`, never launched and not held, oldest fire first. A crash between spawn and launch still launches it on restart. The `launching` event detail reads `scheduled start`, or `scheduled start, late by 12m` when more than a minute after the fire (the server was down). A launch that fails before its claim sets the task's [`launchBlock`](../api/tasks.md). A refusal someone has to repair (its destination, connection, harness operation, model or options) holds the task (`launchBlock.retryAt` null, `lastError` repeats the reason; start it manually): a later repair never starts old work as a surprise. A failed read of the harness's settings or of Stage's storage can pass on its own, so it is retried with backoff for up to an hour, then held. A blocked or held task still skips fires. Archived tasks wait. Run now's task is started by the request, never by the scheduler. Deleting the schedule drops its runs, so a spawned task not launched yet stays in backlog.
- Fires are computed in the schedule's `tz`; a fire is never run twice (`nextRunAt` advances in the same transaction).
- A cron fire that spawns a task run by Stage notifies `schedule_started` ("Schedule started"); a fire recorded `skipped` or `missed` notifies `schedule_skipped` ("Schedule skipped"). Both use group `schedule:<id>`, tag `schedule-<id>` and `url` `/schedules/<id>`. A failed launch notifies as usual (`failed`). A fire recorded `ready`, and Run now of a schedule run by agent, notify `ready` on the spawned task ("Ready to start", group `task:<id>`, `url` `/tasks/<id>`): work is waiting for pickup. Run now of a schedule run by Stage never notifies.

## States

A schedule is active or `paused`, by hand or as a draft with nowhere to launch. On a shared server automation can be paused separately. Each run has an `outcome`.

## Errors

| Status | When |
| --- | --- |
| 400 | a blank title, a bad cron, zone, `runBy` or `dueWithin`, a field schedules do not take, a retired one (`bindingId`) |
| 403 `destination_unavailable` | Run now on a shared server without Start on its connection |
| 404 | no such schedule or project, or not the caller's to see |
| 409 `destination_required` | run by Stage and unpaused without a connection and workspace, or only one of the two |
| 409 `destination_unavailable` | the chosen workspace is gone from its connection |

## Limits

`notes` holds 16 KiB. At most 8 images. `ScheduleDetail` carries the 50 newest runs.

## Composes with

- **Task**: each fire spawns one, with `scheduleId`; `list_tasks` filters by it.
- **Project, harness**: `connectionId` and `workspaceId` come from `project_list`, the model and options from `harness_models`.
- **Journal**: `notes` is the first note of each spawned task.
- **Notify**: fires and skips notify as in [Schedule rules](#schedule-rules).
- **Context**: `context_read` and `stage show` open a `/schedules/:id` link.
