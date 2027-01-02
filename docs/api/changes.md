# API changes: v10 and v9

Part of the [REST API reference](../api.md): read its conventions, enums and shared shapes too. Its section index finds a section named in quotes.

## API v10 changes

Teams v1 cutover (#911, [ADR 0033](../adr/0033-teams-v1.md)). Breaking, so
`apiVersion` is 10 and the worker channel protocol is 4 (the server accepts
only 4). Upgrade the server, workers, CLI and desktop together: an older
CLI or stdio MCP refuses the server (`speaks API v10, this client v9`), the
desktop refuses a server whose `apiVersion` differs from its bundled CLI, and
an older worker gets `409 api_version_mismatch` on worker routes and `409
channel_protocol_mismatch` on the channel, so it shows **Needs update**.

- **Shared servers run Teams v1.** Every shared server has a default team
  (the claimed owner is its admin and the instance admin) and resolves a
  team per request ([team selection](access.md#team-selection)): header
  `Stage-Team-Id`, or query `teamId` on the three native GETs. New errors:
  `400 invalid_team`, `400 team_required`, `403 team_forbidden`, `403
  agent_credential_team`.
- **New routes (shared only, `404` in personal mode).** [Teams](teams.md#teams)
  (`/api/teams...`, `/api/admin/teams...`, `POST /api/auth/invite/accept`),
  [sharing](teams.md#machine-and-connection-sharing) (`/api/machines/{id}/grants...`,
  `/api/connections/{id}/grants...`, revocation impact) and [machine
  runs](shared-work.md#machine-runs). `POST /api/tasks/:id/resume-automation` and `POST
  /api/schedules/:id/resume-automation` resume paused
  [automation](shared-work.md#automation).
- **Agent credentials per team.** `POST` and `DELETE
  /api/account/agent-credential` take an optional `{teamId}`; issued
  credentials return `userId` and `teamId` and act only in that team. An
  unbound pre-Teams agent credential is `403 team_forbidden` on scoped
  routes: issue a new one. Private agent sockets accept a team-bound
  credential in `Stage-Agent-Credential` (`GET /api/auth/status` reports
  `agentCredentials: true`).
- **Additive fields.** Tasks, trees and schedules carry `visibility` and,
  for private work, `ownerId`, and their creates take `visibility`
  ([visibility](shared-work.md#visibility)). Tasks, acceptances and the completion
  preview carry `result` ([published results](shared-work.md#published-results)). Tasks
  carry `startEligibility` ([starts](shared-work.md#starts)). On shared servers tasks and
  schedules carry `automation`, tasks `liveAccess`, task sessions and
  resolved session references `readable` ([live
  sessions](shared-work.md#live-sessions)), machines and connections `access`, `GET
  /api/me` `instanceAdmin`, and setup and invitation inspect `teamName` and
  `role`; `POST /api/auth/invite` for an existing account is `409
  invite_sign_in`.
- **Every server, personal included.** Handoffs and tree briefs carry the
  projected result: no session, session link, worktree, branch, observed
  reply or reporter. A session reference that no task owns is `404` on `GET
  /api/refs/resolve` and `read_ref`. Links may carry `/t/<team id>/`.
- **Shared servers.** Work, evidence, catalog, machines, connections,
  notifications and push are scoped to the team; private work is its
  owner's. Starts need the destination. A run's live session is its
  initiator's (`404 session_unavailable` for everyone else); runs from
  before the cutover have no initiator and stay hidden. Pre-Teams schedules
  run by Stage wait for a resume (`authorization_required`).
- **Personal mode** runs the same path on an implicit default team with
  user 1 as its admin. It ignores every selector, registers no team or
  sharing routes and returns no `instanceAdmin`, `automation`, `liveAccess`
  or `access`.
- **CLI and MCP.** `--team ID` or `STAGE_TEAM_ID` selects a team; `stage
  auth teams [accept]`; `stage auth agent rotate|revoke --team ID`. On a
  shared server the bare private agent socket acts as its machine, which
  may not read the server's harness list, so a harness's session variable
  names no caller there: pass `callerSession`, set `STAGE_CALLER_SESSION`
  or use `--caller-connection` and `--caller-session`
  ([agent interface](agent-interface.md#agent-interface)).
- **Storage.** Migration 0088 `teams_cutover` reconciles rows older builds
  wrote and stops startup (exit 78, schema stays 87) on rows it cannot
  scope ([storage](../storage.md#teams-cutover)).
- **Lists follow the outcome (still v10; [ADR 0031](../adr/0031-two-outcomes.md)).**
  `GET /api/tasks` without `finished` lists only work left: completed and
  closed tasks are no longer in it. `finished=true` lists completed and
  closed tasks, archived or not, instead of archived tasks and members of
  finished trees; it is the default with `completed=true`, `completedFrom`
  or `completedBefore`. Archived work with no outcome is only in
  `finished=all`. `GET /api/trees?status=finished` follows the same rule, and
  `completedAt` of a finished tree without members is its `finishedAt`. CLI
  `task ls` and MCP `list_tasks` behave the same.

- On a shared server a machine grant permits [commands](../reference/exec.md#who-may-call-it)
  on the machine, which only its owner could run before (no version bump;
  [ADR 0050](../adr/0050-exec-beyond-one-machine.md)). A machine's commands
  gained `by` and `private`.
- `POST /api/elevated`, `exec_run` and `stage exec run --machine` take a
  [`machineId`](../reference/exec.md#where-it-runs), and a command carries
  `machineId` and `machineLabel` (additive, no version bump).
- [Elevated commands](../reference/exec.md) are additive: `/api/elevated`,
  `/api/tasks/:id/elevated` and `/api/machines/:id/elevated`, a machine's
  `elevated`, a task's `commandId`, worker kinds `elevated.*`, tools
  `request_elevated_command` and `get_elevated_command`, and `stage sudo`.
- [One-time requests](../reference/secret.md) are additive.
  Both profiles add `request_secret`, `run_with_secret` and `get_secret_request`.
  CLI adds `task request-secret`, `task run-with-secret` and `task secret-status`.
  `get_context` adds `launchAttempt`, `secretRequestsAvailable` and optional `secretRequestsReason`.
  The [owner vault](secret-requests.md#saved-input) adds run scope and
  `lastUsedAt` to the list response. The entry pin stays unchanged.
  [Owner reviews](secret-requests.md#owner-routes) add `worker` and
  `vaultEnabled`. Offer saved input only for a direct local review with
  explicit support and matching owner metadata.
- `PATCH /api/tasks/:id` and `PATCH /api/schedules/:id` refuse an unknown field
  inside `executionConfig` (400), as create does. They used to drop it.

## API v9 changes

The server and workers roll forward together at API v9. Layer 07 raises the independent worker protocol from 2 to 3. A legacy worker shows **Needs update** until upgraded. Later breaking changes in this coordinated harness foundation series also ship as v9.

- Harness descriptors expose `localProcesses`, `sessions: "machine" | "cloud"` and `stateReasons`. Use `localProcesses` for placement decisions formerly based on `hosting`.

- Tasks use `done` for finished execution and `completedAt` for acceptance. Tasks drop `settledAt` and `artifactLinks`. Task and tree lists accept `completedFrom`. Tree summaries and MCP tree rows use `completedAt` and `completed` in their counts.
- Journal and handoff records drop `sourceThreadId`. Use `sourceSession` on journal entries and `session` on handoffs. Accepted evidence uses `externalSessionId` and `sessionLink` and drops `artifacts` and `historicalSettledAt`. The storage reader handles older evidence.
- Session links drop `service` and `app`. `finalReply`, the opening prompt's `item` and observation `reply` drop `messageId` and `position`. Observations drop `modelLabel` and `artifacts` on push and the worker channel.
- `POST /api/sync` returns `sessions`. The T3 setup status keeps its own `details.sync.threads` counter.
- External notification groups use `session:<connectionId>:<externalSessionId>`. Push and unread tags use `session-<connectionId>:<externalSessionId>`. Previously shown notifications with a `thread-` tag stay until dismissed. Acceptance sends no notification. Migration 0035 maps old task states and notification events to `done` while preserving acceptance history.
- MCP `get_task` describes session identity, `stop_task` interrupts a running session, and `list_tasks.states` accepts the current TaskState values. MCP and CLI handoff help names the final reply, branch and session link. `stage task show` drops its artifact lines, `stage show` uses web and native links, and the CLI journal source line uses `connection N session X` for a scoped source session.
- Notification subjects (additive, no version bump): events `completed`, `tree_completed`, `schedule_started` and `schedule_skipped`; `Notification.treeId` and `scheduleId`; groups `tree:<id>` and `schedule:<id>` with tags `tree-<id>` and `schedule-<id>`. A task's finished run no longer notifies (`done` is for untracked sessions); acceptance by inference or an agent notifies `completed` (see ["Notification rules"](notifications.md#notification-rules)). Migration 0056 adds `completed`, `tree_completed` and `schedule_skipped` to saved filters.
- Fixed launch options (additive, no version bump): options declare `fixed`, `valueNotes` and `unavailableValues`. Worktree options are fixed. Claude Code's `continueIn` is fixed, defaults to `desktop` where Claude Desktop is ready (else `cli`, with `desktop` unavailable and why), and a launch that omits it takes that default. The Claude Code setup status adds the fact `desktop` ("Claude Desktop").
- Session rename (additive, no version bump): the `sessionRename` operation, and a task title change renames the session Stage launched where available (`PATCH /api/tasks/:id`).
- Session surface contracts (additive, no version bump, [ADR 0014](../adr/0014-session-surface.md)). Connections declare `steer`, `queue` and `activity`. Session messages accept `delivery` and the activity route returns a bounded session view. Worker kinds `adapter.deliver` and `adapter.activity` gate the new calls. MCP exposes `get_session_activity` and the `delivery` argument to `send_message`. The CLI adds `task activity` and `task send --steer | --queue`. The Task and Session tabs have distinct URLs, including a read-only route per recorded attempt.
- Codex approvals use the existing request and response schemas and worker kinds. Tracked active threads list command, file-change and permission approvals. Permission approvals use the option IDs `turn`, `session` and `decline`. Use the options each request returns. Experimental Codex questions are answered through the resume command.
- OpenCode declares native session delivery and activity with compatible V2 OpenAPI. During a running turn, choose `steer` or `queue`. The default `send` now requires an idle session. Permissions and forms use the existing request routes. [OpenCode interaction](../execution.md#opencode-interaction)
- Claude Code session delivery and activity (additive, no version bump). `steer` and `queue` use versioned launch hooks. `activity` reads the transcript on the machine running the session.
- Codex declares `steer` and `activity` when the daemon supports their methods. The existing delivery and activity transports include worker support. Codex activity `details` can include `model`, `reasoningEffort`, `approvalPolicy` and `sandbox`. The Codex queue remains unavailable.
- Task session history (additive, no version bump). Migration 0057 preserves session links by attempt. Task detail and MCP `get_task` expose `sessions`, and `GET /api/tasks/:id/sessions/:attempt` reads the cached snapshot. Activity accepts an attempt over HTTP, MCP and CLI. Historical session references return the owning task and attempt.
- T3 declares question responses, idle Send, active Steer and Queue, and recent activity from its advertised MCP tools. A T3 Send during a turn returns `session_busy`. Activity file entries can carry `countsUnknown`.
- Native queue management (additive, no version bump). OpenCode and T3 declare `queueManage` for current-session list, cancel and steer. HTTP adds `GET /api/tasks/:id/queue`, `DELETE /api/tasks/:id/queue/:qid` and `POST /api/tasks/:id/queue/:qid/steer`. MCP adds `queued_messages` and the CLI adds `task queue`. Workers relay them through `adapter.queue`.
- Queued message edit and reorder (additive, no version bump). Connections declare `queueEdit` and `queueReorder`; T3 offers both, and Claude Code, Codex and OpenCode declare reasons. HTTP adds `PATCH /api/tasks/:id/queue/:qid` and `POST /api/tasks/:id/queue/:qid/move`. Queue previews gain `truncated`. MCP `queued_messages` adds `edit` (`text`) and `move` (`before`), and the CLI adds `task queue --edit QID --text T` and `--move QID [--before QID]`. Workers relay them through `adapter.queueChange`; an older worker reports an update reason.
- Needs-input task notifications store and push `/tasks/<id>/session`. Task group keys and push tags keep the same IDs. Historical notification records keep their stored URLs.
- Agent-run tasks (additive, no version bump; [ADR 0016](../adr/0016-agent-run-tasks.md)): `POST /api/tasks/:id/claim|report|release`, `POST /api/trees/:id/claim|release`, `GET /api/trees/:id?brief=1`; Task and Tree `agentRun`; evidence `prUrl` and `reportedBy`; 409 `tree_claim_required`; complete skips `self_action_forbidden` on an agent-run task. MCP adds `claim_task`, `report_task`, `release_task`, `claim_tree`, `release_tree` and `get_tree` `brief`; the CLI adds `task claim|done|fail|release`, `tree claim|release` and `tree show --brief`. Migration 0059. Tree claims and Tree `agentRun` were later replaced by `runBy` (below).
- Handoff always on ([ADR 0017](../adr/0017-handoff-always-on.md)): every launch and claim brief of a task with needs carries each accepted need's handoff. `handoff` on task create and update (and schedules) is 400 `handoff was removed in API v9: handoff is always on, so every launch and claim brief carries each need's accepted result`; tasks drop `handoff` (`currentHandoffs` stays). MCP `create_task` and `update_task` drop the argument (schema validation fails); CLI `task add|edit` drop `--handoff` and `task show` drops `handoff  on|off`. Migration 0060 journals a task event on each task saved with handoff off that has needs and can still start, then drops `tasks.handoff`.
- Tree steering removed (breaking, still v9; [ADR 0018](../adr/0018-remove-tree-steering.md)). `POST` and `DELETE /api/trees/:id/steerer`, `GET /api/trees/:id/steering/events` and `POST /api/tasks/:id/escalate` return 404. Task JSON drops `steering` and `hold`, task detail drops `currentSteering`, Tree JSON drops `steerer` and `steeringHoldSeconds`, and notifications drop `note`. `PATCH /api/trees/:id` no longer reads `steeringHoldSeconds`. Error codes `steerer_exists`, `steerer_not_member`, `no_steerer` and `not_steerer` are gone. Needs-input notifications are never held. MCP drops `set_tree_steerer`, `end_tree_steering`, `get_steering_events` and `escalate_to_user`, `update_tree` drops `steeringHoldSeconds` and `get_context` drops `steeringTreeId`. The CLI drops `tree steer`, `tree unsteer`, `tree steering-events`, `task escalate` and `tree edit --hold`. A claimed tree and a claimed task no longer check for steering. First answer wins (`expectedStateRevision`, 409 `already_answered`) stays. Migration 0061; historical tree journal entries `steering_started`, `steering_replaced`, `steering_ended` and `steering_hold_changed` stay as history.
- Reporters, sessions and evidence (additive, no version bump; [ADR 0016](../adr/0016-agent-run-tasks.md#reporters-sessions-and-evidence)): claims (`POST /api/tasks/:id/claim`, `POST /api/tasks/claim-next`, `POST /api/tasks` with `claim`) and reports take `reporter`; reports take `commit` and `links`; `POST /api/tasks/:id/claim/sessions` lists the caller on an open claim; Task `agentRun` adds `reporter` and `sessions`; evidence adds `commit`, `links` and `reporter`; a listed session resolves its claim's task in its context. MCP adds `attach_session` (68 tools) and `reporter` on `claim_task`, `claim_next`, `create_task` and `report_task`, with `commit` and `links` on `report_task`; the CLI adds `task attach`, `--as`, `--harness` and `--session-url` on `task claim|done|fail|ask|attach`, `task add --claim` and `next --claim`, and `--commit` and `--link LABEL=URL` on `task done`. Migration 0072.
- Agent questions (additive, no version bump; [ADR 0016](../adr/0016-agent-run-tasks.md#agent-questions)): `POST /api/tasks/:id/report` takes `needs_input` with `question` and `options` (response adds `question`); task requests and respond serve an agent-run task's question (`q<id>`); Task detail adds `agentInbox`; Notification adds `agentRun`; MCP `wait_task` adds `question` and `messageAfter`; 409 codes `question_pending` and `self_session_question`. Migration 0069.
- Self-report (additive, no version bump; [ADR 0016](../adr/0016-agent-run-tasks.md#self-report)): a report from the task's own current session, with no claim on the attempt, no longer takes the session over: `agentRun` stays null, observations keep moving the task except those of the execution it reported in, and a `done` self-report on a completed task appends its note and returns `acceptanceId: null` instead of 409. Migration 0067.
- One task status (additive, no version bump; [ADR 0030](../adr/0030-one-task-status.md)): Task JSON and `list_tasks` rows add `status` (CLI rows and `task show` print it); Task JSON adds `sessionActivity`. Completion is terminal: observations no longer move an accepted task, and a transition into an active state is 409. A `done` report on a completed task, from any caller, replaces the accepted result as a new revision (response `replaced: true`) instead of only adding a note. Migration 0074 ends accepted tasks left in an active state at `done`.
- One way to finish (no version bump; [ADR 0016](../adr/0016-agent-run-tasks.md#one-way-to-finish)): agents finish with `report_task`, their own task included, and a report also takes a `done` task that is not completed. `GET /api/tasks/:id/completion-preview` and `POST /api/tasks/:id/complete` become human routes; MCP drops `get_completion_preview` and `complete_task` (71 tools), the CLI drops `task preview|complete`. Complete and reopen lose `self_action_forbidden`; reopen's `revision` is optional. No migration.
- Agents read sessions, people write (breaking for agents, still v9; [ADR 0021](../adr/0021-agent-session-reads.md)). `POST /api/tasks/:id/requests/:rid`, `POST /api/tasks/:id/messages`, `DELETE /api/tasks/:id/queue/:qid`, `POST /api/tasks/:id/queue/:qid/steer|move` and `PATCH /api/tasks/:id/queue/:qid` are human routes: an agent gets 403 `principal_forbidden` (also in personal mode through a worker's agent gateway or a CLI/MCP-marked request), no longer `self_action_forbidden`. Their journal events no longer record a caller session. MCP drops `respond_request` and `send_message`; `queued_messages` takes `{taskId}` and only lists; MCP lists 69 tools. The CLI drops `task respond` and `task send` (both now print where to answer) and `task queue --cancel|--steer|--edit|--move`. The app is unchanged. No migration.
- Claim replaces session adoption (breaking, still v9; [ADR 0022](../adr/0022-claim-replaces-adoption.md)). Added: `POST /api/tasks` `claim: true` creates the task and opens the caller's claim in one transaction (201 `{task, brief, created: true}`, the claim gates apply, a refused claim creates nothing; with `start` 400); MCP `create_task` `claim`, CLI `task add --claim`. `GET /api/connections/:connectionId/sessions/:id/context` names the task the session runs, else the newest open claim it holds. Removed, returning 404: `POST /api/connections/:connectionId/sessions/:id/adopt` (and its preview), `GET /api/tasks/:id/opening-prompt` and the session roster search `GET /api/connections/:connectionId/sessions` (with its cursor and `invalid_session_search_cursor`). `needsSession` on task and schedule create is 400 naming the replacement (see the table below). Capability operations `adopt`, `opening` and `sessionSearch` are gone (Stage drops them when an older worker still declares them), as are worker kinds `adapter.sessionSearch` and `adapter.opening`, the `sessionSearcher` trait and the descriptor's `sessionHint`. Task JSON drops `adopted`. The claim refusal for adopted tasks, the launch refusal of an adopted task, Duplicate's 409 and the rename exception for adopted sessions are gone. A wrapped session's `session_refused` reads "This <harness> session was started by <wrapper>. Stage follows it through <wrapper>." MCP drops `adopt_session`, `get_opening_prompt` and `create_task` `afterMe`; the CLI drops `sessions adopt`, `task opening-prompt` and `task add --after-me`; MCP lists 67 tools. Inbox waiting rows for untracked sessions stay, without a Track action. Migration 0064 marks every adopted task as recorded work and drops `tasks.adopted`; former adopted tasks are ordinary tasks (an empty prompt launches with the title).
- One run mode (breaking, still v9; [ADR 0023](../adr/0023-run-by.md)): `runBy` (`stage|agent`) replaces start mode, per-task start mode overrides and tree claims. Tree JSON `startMode` and `agentRun` and Task JSON `startMode` and `effectiveStartMode` become `runBy` (a member's is its tree's); completion preview dependents carry `runBy` for `startMode`. `POST`/`PATCH /api/trees` and, for standalone tasks, `POST`/`PATCH /api/tasks` take `runBy` (`startMode` is no longer read). `POST /api/trees/:id/claim` and `/release` return 404. 409 `tree_claim_required` becomes `tree_run_by_stage`, now for every backlog member of a tree run by Stage, roots included. MCP drops `claim_tree` and `release_tree` (65 tools) and `create_tree`, `update_tree`, `create_task` and `update_task` take `runBy`; list_trees rows carry `runBy`. The CLI drops `tree claim|release`; `--start-mode` becomes `--run-by stage|agent` on `tree new|edit` and `task add|edit`. Migration 0065 adds and backfills `run_by` (a tree becomes `agent` when it was manual, had an open agent claim, or is open with an unfinished member overridden to manual; a task's own is `agent` when its override was manual); 0066 drops the `start_mode` columns and `tree_agent_claims`. Tree journal entries that name a start mode stay as history.
- Agent-run work in the app (additive, no version bump; [ADR 0027](../adr/0027-agent-run-work-in-the-app.md)): `GET /api/tasks/:id` takes `brief` (the pickup brief); Task `agentRun.lastNote`; task detail `agentInbox.notes` (and `category` on inbox entries); MCP `get_task` `brief` and `list_tasks` rows `lastNote`; CLI `task show --brief` and a `last note` line. No migration.
- Ready work and exclusive claims (still v9; [ADR 0025](../adr/0025-ready-work-and-exclusive-claims.md)). Added: `GET /api/tasks/ready` and `POST /api/tasks/claim-next` (scope: project, tree or the caller session's project, else 400 `project_required`); `GET /api/tasks` `readiness`; `agentRun.exclusive`, `staleAt` and `stale` (`STAGE_CLAIM_STALE_AFTER`, default 2h); MCP `list_ready` and `claim_next` (67 tools), `claim_task` and `create_task` `exclusive`, `list_tasks` `readiness` and rows `claimed` and `stale`; CLI `stage next [--claim]`, `stage tree next`, `--shared` on `task claim` and `task add --claim`, `task ls --readiness`. Changed (breaking for agents): claims are exclusive by default; another session's claim on a held task is 409 `claim_held` with `holder` instead of the open claim (`exclusive: false` restores sharing). A standalone backlog task run by agent reads `readiness: ready`. Migration 0070 adds `agent_claims.exclusive` (existing claims stay shared).
- Two outcomes (breaking, still v9; [ADR 0031](../adr/0031-two-outcomes.md)): a task or tree finishes `completed` or `closed`. Task `status` adds `closed`; Task JSON adds `completedBy`, `closedAt`, `closedBy`, `closeReason`, `closedWithTree` and `closedNeeds`. Tree `status` becomes `open|completed|closed`; `closedAt` becomes `finishedAt`, with `finishedBy`, `finishReason` and the separate `archivedAt`. Added: `POST /api/tasks/:id/close` and `POST /api/trees/:id/complete|close|reopen|archive|unarchive`; MCP `close_task`, `complete_tree`, `close_tree`, `reopen_tree` (73 tools), `update_tree {archived}`; CLI `task close`, `tree complete|close|reopen|archive`. Changed: report `state` `done` is 400 `state done is now completed` (use `completed`, or `closed` with a `summary` saying why); CLI `task done` and `tree done` print their replacements (`task complete`, `tree complete|close`); `PATCH /api/trees/:id` `status` is 400; `GET /api/tasks` `closed` is 400 (renamed `finished`); `GET /api/trees` `status=done` is 400 (use `completed`, `closed` or `finished`); tree counts are by `status` (`toReview`, `closed`; no `launching`, `done`, `interrupted`, `cancelled`). A finished task or tree refuses changes with 409 `finished`; an agent cannot reopen what a person finished (403 `reopen_forbidden`). Migration 0075 turns `done` and `archived` trees into `closed` by `system` (archived ones keep `archivedAt`) and closes their unaccepted members with them.
- Review policy (additive, no version bump; [ADR 0026](../adr/0026-review-policy.md)): Tree JSON `review` and Task JSON `review` and `effectiveReview`; `POST`/`PATCH /api/trees` and `/api/tasks` take `review` (task `null` inherits; editable in any state). With review required, an agent's done report leaves the task `done` and returns `reviewRequired: true` and `message`, and inferred completion skips it. MCP `create_task`, `update_task`, `create_tree` and `update_tree` take `review`; the CLI adds `--review` on `task add|edit` and `tree new|edit`. Migration 0071 adds `task_trees.review` and `tasks.review`.
- Discard a run (additive, no version bump; [ADR 0029](../adr/0029-discard-a-run.md)): `POST /api/tasks/:id/discard-run` `{attempt, stop?, prompt?}` returns `{task, replayed}`; Task `runDiscardedAt` (held: no automatic launch, never ready); a report from a session of an earlier or discarded attempt only leaves a note (`superseded: true`, `message`) instead of taking the task over. MCP adds `discard_run` (69 tools); the CLI adds `task discard-run ID [--no-stop] [--prompt TEXT|-] [--attempt N]`. Migration 0073.
- Agent setup guidance (additive, no version bump): `GET /api/agent-setup` and Health `cli`. The CLI no longer writes skills or instruction files: `stage setup skill` and `stage setup instructions` are removed, `stage setup` prints the setup guide (skill through `npx skills`, the snippet, stdio MCP) and its check drops the skill and pointer rows (`agents[].skill` and `agents[].instructions` in `--json`), and `stage install` prints the guide instead of refreshing skills.
- Agent surface (additive, no version bump; [ADR 0028](../adr/0028-agent-surface.md)): HTTP MCP takes `profile` / `Stage-MCP-Profile` (`full` default, `runner`: 12 tools); `GET /api/tasks/:id?brief=1` adds the pickup brief and the tree brief opens with the same interfaces block plus an HTTP line; the claim brief adds an HTTP line; launch blocks and briefs name the CLI of the agent's machine, which a worker reports in `Stage-Worker-CLI`. MCP `get_task` takes `brief`; CLI adds `mcp|tools --profile`, `setup mcp --profile`, `task show --brief`, a newer-server warning and `call`'s server fallback. No migration.
- Agent operation parity (additive, no version bump; [ADR 0011](../adr/0011-agent-operation-parity.md)): agent callers may complete, reopen, list and answer requests, send messages, read opening prompts, create, rename and archive projects, read project events, edit group membership, manage snippets and delete attachments. 403 `agent_forbidden` on respond and send is now `self_action_forbidden`, only for the caller's own task. `PATCH /api/projects/:id` keeps omitted fields.

- Schedules run by Stage or agent (additive, no version bump; [ADR 0024](../adr/0024-schedule-run-by.md)): Schedule `runBy` (`stage|agent`) on create, update and reads; ScheduleRun `outcome` adds `ready`. Run by agent, a schedule needs no connection, saves unpaused, and each fire or Run now spawns a backlog task run by agent, launches nothing and notifies `ready`; the overlap rule counts a spawned task waiting for an agent. MCP `create_schedule` and `update_schedule` take `runBy`; CLI `schedule add|edit --run-by`. Migration 0068.

- Secret and exec tools renamed (no version bump; [ADR 0049](../adr/0049-capability-modules.md)): MCP `secret_request`, `secret_run` and `secret_status` replace `request_secret`, `run_with_secret` and `get_secret_request`, and take the task and attempt from the caller session when they are left out. `exec_run` and `exec_status` replace `request_elevated_command` and `get_elevated_command`. `exec_run` takes `root` (default false: as the user) instead of `asUser`. The old names still work, unlisted, for one minor release, with their old input: `request_elevated_command` still runs as root unless `asUser`. New CLI: `stage secret request|run|status` ([secret](../reference/secret.md)) and `stage exec run|status` ([exec](../reference/exec.md)). `stage task request-secret|run-with-secret|secret-status` and `stage sudo` are unchanged. The REST routes are unchanged.

- Context tools renamed (no version bump; [ADR 0049](../adr/0049-capability-modules.md)): MCP `context_show` and `context_read` replace `get_context` and `read_ref`, which still work, unlisted, for one minor release. New CLI: `stage context show`, the same as `stage context`, and `stage context read REF`, the same as `stage show REF` ([context](../reference/context.md)). `stage context --help` prints only its own help and an unexpected word after `stage context` is a usage error. `stage show` prints a journal entry's text once, not twice.

- Journal and snippet tools renamed (no version bump; [ADR 0049](../adr/0049-capability-modules.md)): MCP `journal_list`, `journal_show` and `journal_add` replace `read_journal`, `get_journal_entry` and `append_journal` (and `append_note`); `snippet_list`, `snippet_show`, `snippet_create`, `snippet_edit` and `snippet_delete` replace `list_snippets`, `get_snippet`, `create_snippet`, `update_snippet` and `delete_snippet`. The old names still work, unlisted, for one minor release. New CLI: `stage journal list|show|add` ([journal](../reference/journal.md)), with `stage task|tree journal ID` unchanged, and `stage snippet` ([snippet](../reference/snippet.md)).

- Tree and schedule tools renamed (no version bump; [ADR 0049](../adr/0049-capability-modules.md)): MCP `tree_list`, `tree_show`, `tree_create`, `tree_edit`, `tree_complete`, `tree_close`, `tree_reopen`, `tree_delete`, `tree_dissolve`, `tree_add`, `tree_remove`, `tree_start`, `tree_pause`, `tree_resume` and `tree_target`, and `schedule_list`, `schedule_show`, `schedule_create`, `schedule_edit`, `schedule_delete`, `schedule_run` and `schedule_preview`, replace the verb-first names ([tree](../reference/tree.md#operations), [schedule](../reference/schedule.md#operations)), which still work, unlisted, for one minor release. CLI: `list`, `create`, `remove` and `delete` are the documented spellings; the others stay, and `stage tree rm` still takes a task out of its tree. `stage tree --help` and `stage schedule --help` print only their own help.

- Notify (additive, no version bump; [ADR 0049](../adr/0049-capability-modules.md)): `POST /api/tasks/:id/notify`, MCP `notify_user`, CLI `stage notify user`; NotificationEvent `agent_message`, on by default and added to saved filters; Notification `text`; push tag `task-<id>-message`. Migration 0109. See [notify](../reference/notify.md).

- Ask (additive, no version bump; [ADR 0049](../adr/0049-capability-modules.md)): MCP `ask_user` and `ask_wait`, CLI `stage ask user|wait`. `report_task` with `needs_input`, `wait_task` with `question` and `stage task ask` work as before. See [ask](../reference/ask.md).

- Note tools renamed (no version bump; [ADR 0049](../adr/0049-capability-modules.md)): MCP `note_list`, `note_show`, `note_create`, `note_edit`, `note_tick`, `note_archive` and `note_delete` replace `list_notes`, `get_note`, `create_note`, `edit_note`, `tick_note_items`, `archive_note` and `delete_note`, which still work, unlisted, for one minor release. CLI: `stage note create`, `list` and `delete` are the documented spellings; `add`, `ls` and `rm` stay. `stage note --help` prints only the note help.
- Project, machine and harness tools renamed (no version bump; [ADR 0049](../adr/0049-capability-modules.md)): MCP `project_*`, `machine_*` and `harness_*` replace the 21 older names, which still work, unlisted, for one minor release. The pages list each: [project](../reference/project.md#operations), [machine](../reference/machine.md#operations), [harness](../reference/harness.md#operations). CLI: `stage project`, `stage machine` and `stage harness` gain `show`, `events`, `group`, `membership`, `connections` and `preferences` where they apply, and `stage harness status KIND`. `stage projects`, `models`, `capacity`, `workspaces` and `action` stay as shortcuts.

- Notes replace goals ([ADR 0043](../adr/0043-notes.md); no version bump): the `/api/notes` routes ([Notes](../reference/note.md)), ref kind `note` with `noteId`, `notes` in a project merge's moves, seven MCP tools and CLI `stage note`. The `/api/goals` routes, goal tools and `stage goal` are removed; a goal is the note with its id and `/goals/:id` links open it. MCP `append_journal` and CLI `stage task|tree journal` replace `append_note` and `notes`, which still work. Migrations 0103 to 0105.

- Pause and resume (additive, no version bump; [ADR 0042](../adr/0042-pause-and-resume.md)): `POST /api/tasks/:id/pause` and `resume`, `POST /api/trees/:id/pause` and `resume`; Task `pause`, `treePaused` and `status` `paused`; Tree `pausedAt`, `pausedBy` and `counts.paused`; conflict codes `not_running`, `not_paused` and `tree_paused`. `POST /api/tasks/:id/stop` now pauses: the task reads `paused`, not `failed`, once its session stopped. MCP `pause_task`, `resume_task`, `pause_tree`, `resume_tree` (88 tools) and the same CLI commands. Migration 0102.

- Load history (additive, no version bump; [ADR 0038](../adr/0038-machine-load.md)): `GET /api/machines/{id}/load/history` groups up to 7 days of stored load, with the runs beside it. Migration 0101.

- Machine load (additive, no version bump; [ADR 0038](../adr/0038-machine-load.md)): Machine `load`, `GET /api/machines/{id}/load`, and a `load` sample in the worker heartbeat's body.

- Stops kept for an offline machine (additive, no version bump; [ADR 0041](../adr/0041-events-commands-and-many-servers.md)): in personal mode `POST /api/tasks/:id/stop` answers 202 with `stop` `pending` instead of 502 or 503 when the machine or harness cannot be reached, and Stage sends it once they are back. Pending stops on shared servers are sent again the same way. CLI `stage task stop` and MCP `stop_task` report it. Migration 0100.
- Auto machine and capacity (additive, no version bump; [ADR 0040](../adr/0040-auto-machine.md)): `GET /api/capacity`, MCP `get_capacity` (84 tools) and CLI `stage capacity`; Task `autoMachine` on create, update, duplicate and reads, and on `POST /api/trees/:id/target`; `launchBlock` codes `machines_busy` and `no_machine`; Machine `runLimit` (settable) and `busy`. Launch text and `get_context` say when more than one machine can run the project. Migration 0098.

- Stats (additive, no version bump): `GET /api/stats` and `GET /api/stats/pull-requests` ([Stats](stats.md)). No CLI command or MCP tool. No migration.

- Work details (additive, no version bump; [ADR 0039](../adr/0039-work-details.md)): `PATCH /api/tasks/:id/work`, `work` on task detail and tree members, `prState` on reports, MCP `set_work_details` (also in the runner profile, 13 tools) and CLI `stage task details`. Task search (`q`) also matches a recorded branch or pull request. Migration 0096.

- Stage links (additive, no version bump; ["Stage links"](desktop.md#stage-links)): `stageLink` on a task, tree, schedule or note created, read or changed on its own; deep links name their server (`?server=<installationId>`) and `GET /api/refs/resolve` refuses another server's with 400; the `/api/desktop` routes and the `Stage-Desktop` request header.

- Goals (additive, no version bump; [ADR 0037](../adr/0037-goals.md)): the `/api/goals` routes ("Goals"), ref kind `goal` with `goalId`, `goals` in a project merge's moves, eight MCP tools and CLI `stage goal`. Migration 0094. Replaced by notes (below).

- One-shot starts removed ([ADR 0020](../adr/0020-remove-one-shot-start.md)): Task drops `startAt` and `startTz`; task create and update reject `startLocal` and `startTz` (table below); MCP `create_task` and `update_task` drop them, and the CLI drops `task add|edit --start-at` and `--tz`. Schedules launch the tasks they spawn directly. Migration 0063.

- Tree quick switch (additive, no version bump): `POST /api/trees/:id/target`, MCP `set_tree_target` (74 tools), CLI `stage tree target`.

- Workspace add (additive, no version bump; [ADR 0012](../adr/0012-harness-workspace-add.md)): `POST /api/connections/:connectionId/workspaces`, capabilities `workspaceSources` and operation `workspaceAdd`, field kind `path`, MCP `list_workspace_sources` and `add_workspace`, CLI `stage workspaces sources|add`. Project events add type `workspace_added` and `actor`, `cause` and `sourceMachineId`. Workers relay `adapter.workspaceAdd` behind the `workspaceAdder` trait without a protocol change.

- Agent skill (additive, no version bump; [ADR 0047](../adr/0047-agent-skill.md)): `Machine.skill` and `POST /api/machines/{id}/skill`. Stage installs its skill itself. `stage skill` and `stage guide TOPIC|--all` are new, and `GET /api/agent-setup` `snippet` no longer names commands.

- Shared instructions (additive, no version bump; [ADR 0052](../adr/0052-shared-instructions.md)): `/api/instructions` and `/api/machines/{id}/instructions` ([instructions.md](instructions.md)). People only: no CLI command or MCP tool. Migration 0110.

- Shared skills (additive, no version bump; [ADR 0052](../adr/0052-shared-instructions.md)): `/api/skills` and `/api/machines/{id}/skills` ([skills.md](skills.md)). People only: no CLI command or MCP tool. Workers that take them list `worker.agent_files.skills`. Migration 0111.

- Worker update recovery (additive, no version bump; [ADR 0045](../adr/0045-worker-update-recovery.md)): `Machine.update` adds `problem` and `retry`, `update.last` adds `fix`; event `update_blocked`, group `machine:<id>`, tag `machine-<id>`. New machines default to the `auto` policy. `POST /api/machines/{id}/update` asks a worker that said it cannot update itself again, instead of refusing at once. Migration 0106.

- Machine packages (additive, no version bump; [ADR 0051](../adr/0051-machine-packages.md)): `GET /api/machines/{id}/packages`, for people only. Workers answer `worker.packages`.

Task detail and MCP `get_task` omit the former `batch` field. To list tasks created by a session, use `originConnectionId` and `originSessionId` on `GET /api/tasks` or `list_tasks {originSession}` in MCP.

Removed inputs return 400. MCP and CLI surface the same validation text where applicable. The push endpoint checks removed fields in the raw request before strict decoding or ingest. In the message, `i` is the zero-based observation index.

| Removed input | Error |
|---|---|
| `settledFrom` on `GET /api/tasks` or `GET /api/trees` | `settledFrom was removed in API v9; use completedFrom` |
| `state=settled` or `settled` in MCP `list_tasks.states` | `state settled was removed in API v9; use state done (completedAt marks acceptance)` |
| `settled` in `events` on `PUT /api/preferences/notifications` | `event settled was removed in API v9; use completed (want needs_input, failed, ready, completed, tree_completed, schedule_started, schedule_skipped, done, update_blocked)` |
| `settled` in MCP `wait_task.until` or CLI `--until` | `until: settled was removed in API v9; wait for done` |
| Group key starting with `thread:` on `GET /api/notifications?group=` or `POST /api/notifications/read` | `group key thread:... was renamed in API v9; use session:<connectionId>:<externalSessionId>` |
| Pushed observation `artifacts` | `observations[i].artifacts was removed in API v9` |
| Pushed observation `modelLabel` | `observations[i].modelLabel was removed in API v9` |
| Pushed observation `links.service` | `observations[i].links.service was removed in API v9` |
| Pushed observation `links.app` | `observations[i].links.app was removed in API v9` |
| Pushed observation `reply.messageId` | `observations[i].reply.messageId was removed in API v9` |
| Pushed observation `reply.position` | `observations[i].reply.position was removed in API v9` |
| `startLocal` or `startTz` on task or schedule create and update ([ADR 0020](../adr/0020-remove-one-shot-start.md)) | `<field> was removed in API v9; tasks have no one-shot start (start it, or create a schedule for recurring work)` |
| `needsSession` on task or schedule create | `needsSession was removed in API v9; create and claim your own task (claim: true), then create this one with needs` |

`wait_task` also rejects any other unknown state with `until: invalid state "<s>" (want one of ...)`.
