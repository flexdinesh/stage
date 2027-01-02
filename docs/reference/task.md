# Task

One page per [capability](README.md). Shared REST conventions are in [api.md](../api.md); its section index finds a section named in quotes.

A task is a saved prompt and its work: where it runs, its run and session, its report and its result. Stage launches it into a new harness session, or an agent claims it, works it and reports it.

## When to use it

- Work the user wants done later, by another session or by another agent.
- Work you take from Stage: find it, claim it, record where it lives, report it.
- Following a run: wait for it, read its activity, pause or stop it.

Not for:

- recurring work: a [schedule](schedule.md);
- work that needs other work first: a [tree](tree.md) of tasks;
- what happened along the way: the task's [journal](journal.md);
- a step for the user: a [note](note.md).

## What it owns

- **The plan**: title, prompt, images, project, destination and launch options, who runs it (`runBy`), its review and its needs.
- **The run**: claim, start, pause, stop, discard, attempts.
- **The result**: report, completion, close and reopen, and the [work details](../api/agent-run.md#patch-apitasksidwork).
- **Reading its session**: requests, activity and queue. Agents never answer, message or reorder a session: the user does that in Stage or the harness ([ADR 0021](../adr/0021-agent-session-reads.md)).

It does not own the conversation (the harness's), the order of a tree, journal entries or questions to the user.

## Who may call it

Every person and agent that may see the task: on a server with teams, its [visibility](../api/shared-work.md#visibility) decides, and starting and controlling a run follow [shared work](../api/shared-work.md). All routes below are agent routes. Completing another's work after review and answering a session are for people only.

- An agent finishes a task, its own included, only with a [report](../api/agent-run.md#post-apitasksidreport) ([ADR 0016](../adr/0016-agent-run-tasks.md#one-way-to-finish)). It cannot reopen what a person completed, or discard its own run.
- Claims are exclusive to a session unless shared ([ADR 0025](../adr/0025-ready-work-and-exclusive-claims.md)).
- `create`, `next`, `claim`, `claim next`, `attach`, `report`, `release`, `discard` and `reopen` send the [caller session](../api/agent-interface.md#agent-interface): provenance and the claim's holder, never access or a destination. It is `callerSession`, or `--caller-connection` and `--caller-session`, else the one Stage finds.
- The runner profile lists the operations marked below: what an agent working one task needs.

## Where it runs

On the server; a start, pause, stop or session read reaches the harness through the task's connection. The CLI and MCP send REST requests from any machine, a worker's through its [agent gateway](../runtime.md#agent-gateway). `imagePaths` and `--image` read files on the caller's machine, so HTTP MCP refuses them: send `images`.

## Operations

Plan:

| CLI | MCP | REST | Effect | Runner |
| --- | --- | --- | --- | --- |
| `stage task list` (`ls`, or no verb) | `task_list` | `GET /api/tasks` | read | no |
| `stage task show ID` (`get`) | `task_show` | `GET /api/tasks/:id` | read | yes |
| `stage task create` (`add`, `new`) | `task_create` | `POST /api/tasks` | write | no |
| `stage task edit ID` (`update`) | `task_edit` | `PATCH /api/tasks/:id` | write | no |
| `stage task needs ID [NEED...]` | `task_needs` | `PUT /api/tasks/:id/needs` | write | no |
| `stage task duplicate ID` (`dup`) | `task_duplicate` | `POST /api/tasks/:id/duplicate` | write | no |
| `stage task archive ID [--undo]` | `task_archive` | `POST /api/tasks/:id/archive` | write | no |
| `stage task delete ID` (`rm`) | `task_delete` | `DELETE /api/tasks/:id` | destructive | no |
| `stage task attachment delete ID` (`rm`) | `task_attachment_delete` | `DELETE /api/attachments/:id` | destructive | no |

Work it yourself:

| CLI | MCP | REST | Effect | Runner |
| --- | --- | --- | --- | --- |
| `stage task next` (`stage next`) | `task_next` | `GET /api/tasks/ready` | read | yes |
| `stage task claim next` (`stage next --claim`) | `task_claim_next` | `POST /api/tasks/claim-next` | write | yes |
| `stage task claim ID` | `task_claim` | `POST /api/tasks/:id/claim` | write | yes |
| `stage task attach ID` | `task_attach` | `POST /api/tasks/:id/claim/sessions` | write | no |
| `stage task details ID` | `task_details` | `PATCH /api/tasks/:id/work` | write | yes |
| `stage task report ID --state S` (`complete`, `fail`) | `task_report` | `POST /api/tasks/:id/report` | write | yes |
| `stage task close ID` | `task_close` | `POST /api/tasks/:id/close` | write | no |
| `stage task release ID` | `task_release` | `POST /api/tasks/:id/release` | write | yes |
| `stage task reopen ID` | `task_reopen` | `POST /api/tasks/:id/reopen` | write | no |

Run and session:

| CLI | MCP | REST | Effect | Runner |
| --- | --- | --- | --- | --- |
| `stage task start ID` | `task_start` | `POST /api/tasks/:id/start` | write | no |
| `stage task pause ID [--now]` | `task_pause` | `POST /api/tasks/:id/pause` | write | no |
| `stage task resume ID` | `task_resume` | `POST /api/tasks/:id/resume` | write | no |
| `stage task stop ID` | `task_stop` | `POST /api/tasks/:id/stop` | write | no |
| `stage task discard ID` (`discard-run`) | `task_discard` | `POST /api/tasks/:id/discard-run` | write | no |
| `stage task wait ID` | `task_wait` | `GET /api/tasks/:id` | read | yes |
| `stage task requests ID` | `task_requests` | `GET /api/tasks/:id/requests` | read | no |
| `stage task activity ID` | `task_activity` | `GET /api/tasks/:id/activity` | read | no |
| `stage task queue ID` | `task_queue` | `GET /api/tasks/:id/queue` | read | no |

Flags: `stage task --help`. MCP inputs: `stage tools NAME`. Some tools take the task as `id`, others as `taskId`: an unknown argument is refused.

- **Report.** `complete` and `fail` are `report` with the state given; `report` also takes `closed`. Ask the user with [ask](ask.md): `needs_input` over MCP stays for older agents.
- **Close.** `task_close` closes a backlog task. A claimed task's close is a report: `stage task close` picks the right one.
- **Retries.** The CLI derives the request id of a report, close and reopen from its content, so the same command replays. Over MCP send `requestId`.
- **Create and claim.** `claim: true` (`--claim`) creates your own task and claims it in one call, in place of `start`. To run work after yours, claim your task this way, then create the next with `needs` on it ([ADR 0022](../adr/0022-claim-replaces-adoption.md)).
- **Show.** `brief: true` (`--brief`) adds the [pickup brief](../api/agent-run.md#pickup-brief).
- **Wait** polls every 3 seconds until the state is in `until` (default `needs_input`, `done`, `failed`, `interrupted`, `cancelled`) or `timeoutSeconds` passes (default 600, at most 3600). `question` and `messageAfter` also return on the user's answer or a new message. The CLI exits 3 on a timeout.
- **Archive** with `archived: false` is `POST /api/tasks/:id/unarchive`.
- `stage task journal` belongs to the [journal](journal.md), `stage task ask` to [ask](ask.md), `request-secret`, `run-with-secret` and `secret-status` to [secret](secret.md), and `stage tree next ID` prints a tree's ready members with their briefs (`task_next {treeId, briefs: true}`).
- `stage task done` and `preview` were removed and name `complete`; `send` and `respond` were removed and name the reads. All exit 2.

Former tool names `list_tasks`, `get_task`, `create_task`, `update_task`, `set_needs`, `duplicate_task`, `archive_task`, `delete_task`, `delete_attachment`, `list_ready`, `claim_next`, `claim_task`, `attach_session`, `set_work_details`, `report_task`, `close_task`, `release_task`, `reopen_task`, `start_task`, `pause_task`, `resume_task`, `stop_task`, `discard_run`, `wait_task`, `list_requests`, `get_session_activity` and `queued_messages` still work, unlisted, for one minor release.

## Inputs

The run configuration is the one a [schedule](schedule.md) takes.

- **Destination.** `connectionId` and `workspaceId` come from `project_list`, and both are needed to start. Without `connectionId` the task is backlog that any agent may claim ([ADR 0019](../adr/0019-tasks-without-a-connection.md)); the caller's connection is not borrowed. `connectionId: null` on edit (`--no-connection`) removes the harness with its workspace and configuration. `autoMachine` (`--auto`) lets Stage pick the machine at start ([ADR 0040](../adr/0040-auto-machine.md)).
- **Project.** An id or a title. A named workspace decides it when omitted.
- **`executionConfig`** (`--execution-config JSON`): model, options, permission and mode; `harness_models` lists them, a worktree and its base ref included. With no model given, the connection's default for new tasks fills in model and options where the workspace offers it, never permission or mode. `null` on edit returns to the harness's defaults; omitted keeps what is stored.
- **Images.** `attachmentIds` (staged uploads), `imagePaths` (files on the caller's machine) and `images` (`[{name?, mimeType, data}]`, base64). On edit, new images are added and `attachmentIds` is the exact set to keep (`[]` removes all); images left out are deleted. Each is checked before any upload.
- **Needs and trees.** `needs` and `treeId` follow the [tree rules](tree.md#tree-rules). A member follows its tree's `runBy`; `review` may differ (`inherit` returns to the tree's).
- **Journal.** `initialNote` writes the first entry on create. Edit takes none: use the journal.
- **List filters.** `task_list` takes `states`, `finished` (`true`, `false` or `all`; default: work left), `readiness`, `query`, `project`, `scheduleId`, `originSession`, `from`, `to`, `completedFrom` and `limit` (default 50). A date is an ISO date or RFC 3339 time; without a zone it is UTC.
- **Scope of ready work.** `task_next` and `task_claim_next` take `project` (or `all`) or `treeId`; with neither, your session's project.
- **Reporter.** `reporter {label?, harness?, url?}` (`--as`, `--harness`, `--session-url`) says who works a claim ([reporters](../api/agent-run.md#reporters-and-claim-sessions)). When your harness has no connection, the CLI and stdio MCP send its name and session id; HTTP MCP never does.

## Wire shapes

| Shape | Where |
| --- | --- |
| `Task`, create, list, show, edit, needs, archive, delete | [tasks](../api/tasks.md) |
| start, pause, resume, stop, duplicate, images | [tasks](../api/tasks.md#post-apitasksidstart) |
| ready work, claim, attach, report, work details, release, discard, the briefs | [agent-run work](../api/agent-run.md) |
| requests, activity, queue, an attempt's session | [sessions](../api/sessions.md) |
| completing, closing, reopening, what a dependent receives | [completion](../api/completion.md) |

Results that differ from their route:

- `task_list` `{tasks, total}`: compact rows with `status`, `claimed`, `stale`, `readiness`, `treeStatus`, `lastNote`, `lastWordPreview`, `launchBlock` and `pause`. `task_next` `{scope, tasks}` adds `readySince` and `brief`.
- `task_claim_next` has `task: null` and a `message` when nothing is ready.
- `task_create` returns the task, or `{task, brief, created}` with `claim`.
- `task_delete` and `task_attachment_delete` `{deleted, id}`.
- `task_wait` `{task, reached, timedOut, question?, messages?}`.

Claim the next ready task in your project and finish it:

```bash
stage next --claim --as "Parser port"
stage task details 12 --branch feat/parser --pr https://github.com/acme/app/pull/9 --pr-state open
stage task complete 12 --summary "Ported the parser; tests pass." --commit abc1234
```

The same over MCP:

```
task_claim_next {"reporter": {"label": "Parser port"}}
task_details {"taskId": 12, "branch": "feat/parser", "pullRequests": [{"url": "https://github.com/acme/app/pull/9", "state": "open"}]}
task_report {"taskId": 12, "state": "completed", "summary": "Ported the parser; tests pass.", "commit": "abc1234", "requestId": "parser-done"}
```

## States

`state` is the run (`backlog`, `launching`, `running`, `needs_input`, `done`, `failed`, `interrupted`, `cancelled`). `status` is the one word people read: `backlog`, `running`, `needs_input`, `paused`, `to_review`, `failed`, `completed` or `closed` ([enums](../api.md#enums)). Archived is a separate flag.

- `done` is work that ended. Only `completed` ([user acceptance](../api/completion.md#user-acceptance-api-v4)) lets its dependents run.
- A report completes the task unless `complete` is false or its [review](../api/agent-run.md#review-policy) is required: then it waits `to_review` for a person.
- `readiness` (`blocked`, `ready`) is for backlog tree members and standalone work run by agent.
- A discarded or stopped task starts again only when someone starts or claims it.

## Errors

| Status | When |
| --- | --- |
| 400 | an unknown or malformed field, `executionConfig` included; `claim` with `start`; `project_required` when ready work has no scope |
| 403 `self_action_forbidden`, `reopen_forbidden` | an agent discards its own run, or reopens what a person completed |
| 404 | no such task, attempt or image, or not the caller's to see |
| 409 `claim_held` | another session holds the claim; the message names it |
| 409 `tree_run_by_stage`, `tree_paused` | its tree does not let it be claimed or started |
| 409 `destination_required` | a start without a connection and workspace |
| 409 | needs are not completed, the task is not in a state that allows it, `requestId` was used with other content, or the acceptance changed |

Exit codes: 1 for a server error, 2 for usage, 3 when `wait` times out.

## Limits

A summary or reason holds 16 KiB; `branch`, `worktree`, `prUrl` and `commit` 2 KiB each; 20 links. At most 8 images of 10 MB, `image/png`, `image/jpeg`, `image/gif` or `image/webp`. `task_next` returns at most 100 tasks.

## Composes with

- **Tree**: `needs` and `treeId` place the task; its accepted result reaches each dependent's brief.
- **Journal**: `taskId` names the task's journal; an entry keeps a claim fresh.
- **Ask, notify, secret, exec**: work on the task your session holds.
- **Project, harness, machine**: `project_list`, `harness_models` and `machine_capacity` give the ids and choices a run takes.
- **Context**: `context_show` names your own task; `context_read` opens a `/tasks/:id` link.
