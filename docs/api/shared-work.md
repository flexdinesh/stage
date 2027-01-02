# Work on shared servers

Part of the [REST API reference](../api.md): read its conventions, enums and shared shapes too. Its section index finds a section named in quotes.

## Visibility

Teams v1 ([ADR 0033](../adr/0033-teams-v1.md#data-rules-invariants-for-later-slices), #896).
Every server, personal mode included (its one implicit team). Tasks, trees
and schedules belong to the request's team and have one
visibility: `team` (every member reads and edits them) or `private` (only
the owner and agents acting for the owner; team and instance admins get no
exception). A machine agent sees Team work only.

- **Fields.** Task, tree (detail and list) and schedule responses carry
  `visibility` and, for private work, `ownerId`. `POST /api/tasks`,
  `POST /api/trees` and `POST /api/schedules` take an optional
  `visibility` (`team` or `private`, else `400`). Private needs a person's
  session or agent credential (`400` otherwise); the caller becomes the
  owner. Visibility is set at creation only. Personal records carry the
  fields too; the app shows no visibility controls there.
- **Inheritance.** A tree and its members share one visibility and owner.
  A task created in a tree, or needing tree work, takes that scope when
  `visibility` is omitted. An implicit tree from `needs` takes the needs'
  scope. Mixing scopes (a private task in a Team tree, a Team task needing
  private work, needs of two scopes) is `409` with nothing created or
  changed. Duplicates and schedule runs copy their source's scope.
- **Non-disclosure.** Work the caller cannot see, and IDs from another
  team, answer like absent IDs (`404`) on every task, tree and schedule
  route, including needs, tree membership, claims and report replays.
  Lists, counts, `total`, search, ready work, `claim-next` and project
  `lastActivityAt` count only visible work; list cursors are bound to the
  caller and refused (`400`) for anyone else.
- **Converted routes.** Task, tree and schedule create, read, list, edit,
  delete, archive, close, complete, reopen, needs, tree membership,
  claims, reports, release, duplicate, `ready`, `claim-next` and schedule
  runs serve the caller's team. Journals, images and references follow in
  [Evidence and references](#evidence-and-references) (#897). Task and
  tree starts follow [Starts](#starts) (#898). Run control (stop, discard
  run, tree targets), sessions and session actions follow [Live
  sessions](#live-sessions) (#900).

## Evidence and references

Teams v1 ([ADR 0033](../adr/0033-teams-v1.md#data-rules-invariants-for-later-slices), #897).
Every server, personal mode included. Evidence follows the visibility of
the task or tree it belongs to, with the same non-disclosing `404` as the
work itself. Refusal bodies never name a hidden task, tree, entry, image or
session.

- **Journals.** `GET`/`POST /api/tasks/{id}/journal`,
  `/api/trees/{id}/journal` and `GET /api/journal/{id}` serve the
  caller's team. A write is authorized before its request ID is replayed
  or a source session is recorded, so a hidden journal's `requestId` never
  replays. A new note's `sourceTaskId` must be visible and no narrower in
  audience than the journal (`409` otherwise, even when the writer sees
  both). An exact retry still replays after its source moves. Reads leave
  out entries of tasks the caller cannot see, and entries citing them,
  before `q`, paging and truncation. Entries of a deleted task stay.
  Cursors are bound to the caller and team (`400` for anyone else) and to
  the tree's membership revision, as before. Entry text is never
  rewritten. An entry's `sourceSession` and `cause.session`, when they
  are a launched attempt's session, show only to a viewer who may read
  that session ([Live sessions](#live-sessions), #901).
- **Images.** `POST /api/uploads` stages the image for the caller's team
  and account. It needs a person's session or agent credential (`400` for
  a machine agent). `GET` and `DELETE /api/attachments/{id}` (also
  `?teamId=`) serve a task's or schedule's image to whoever sees that
  work, and a staged upload only to its uploader and the uploader's agents
  in its team. Uploads staged before Teams have no uploader and answer
  `404` until the hourly sweep removes them. `attachmentIds` naming
  another person's upload is `400`, and nothing in the batch is attached.
  Downloads are authorized before any header is written, and shared
  servers send `Cache-Control: no-store`.
- **References.** A link may carry its team as `/t/<team id>/` directly
  before the kind: `/t/5/tasks/12`, `https://host/t/5/trees/4?entry=31`,
  `stage://t/5/projects/2` and their Markdown forms. `GET
  /api/refs/resolve` (and `context_read`) refuses a malformed qualifier
  (`400`), and the harness's native link resolvers never retry it. A link
  for a team other than the request's team (another or stale team) is
  `404` before any lookup. Bare IDs (`#12`, `/tasks/12`) resolve only in
  the request's team. A journal entry resolves only on the task or tree
  that owns it, and only when the caller sees it. A session reference
  resolves only to a visible owning task (current or past attempt):
  `taskId`, `attempt` and the task's `state`, with no session title,
  links or harness read. Hidden or unowned sessions are `404` (live
  session reads follow [Live sessions](#live-sessions)). Personal mode
  resolves its implicit team's qualifier like a bare link, and an unowned
  session is `404` there too. In the app, a chip resolves only a bare link or one qualified for the
  active team; any other link stays a plain link and reads nothing.
- **Handoffs and briefs.** Accepted results, handoffs and the needs a
  claim, ready or pickup brief composes must share the dependent's team,
  visibility and private owner. A conflicting fan-in fails the launch or
  brief with `409` before anything is composed. A dependent's handoff and
  tree brief carry the projected result (personal mode included): the
  need's [shared result](#published-results) (summary, PR, commit, links)
  and recorded branch, plus Stage's acceptance record (task, tree, times, provenance, journal
  entry, acceptance note). The source session, its link and external ID,
  the worktree path, the harness's own branch, run IDs, an observed (unreported) reply and
  the reporter are left out (`db.ProjectResult`, #901). Every block of a
  launch, its retries included, is composed from the frozen accepted
  inputs; captured handoff text and accepted snapshots stay byte for byte
  in storage, and `currentHandoffs[].text` shows the rebuilt block.

## Published results

Teams v1 (#901, [ADR 0033](../adr/0033-teams-v1.md) "Results",
[execution](../execution.md#published-results)). Every server, personal mode
included.

When work finishes, Stage publishes its shareable result to everyone who
sees the task (Team work: every member; private work: its owner and the
owner's agents). It is the one result projection #902, #903 and #908
consume:

```json
"result": {
  "summary": "Shipped the API.",
  "links": [{ "label": "CI", "url": "https://ci.example/run/1" }],
  "prUrl": "https://github.com/o/r/pull/9",
  "commit": "abc1234",
  "source": "report",
  "publishedAt": "2026-12-14T10:00:00Z"
}
```

- **Fields.** `summary`, `links`, `prUrl` and `commit` are each optional and
  omitted when absent: never invented, never filled from a final reply or
  the conversation. `source` is `report` (a done report), `observation` (a
  harness that declares `results`, [harnesses](../harnesses.md)) or
  `snapshot` (an accepted result captured before publications: only what
  a verified report named). `publishedAt` is when Stage published it.
- **What is never shared.** The session, its links and external ID, the
  raw final reply, conversation, approvals and requests, the worktree or
  any local path, a branch the harness observed, run IDs and the reporter
  (label, harness and URL). A branch someone recorded is in the task's
  [work details](agent-run.md#patch-apitasksidwork), not in `result`. Live session content stays the initiator's ([Live
  sessions](#live-sessions)), also for private owners and admins.
- **Sanitizing.** Only explicit report or harness metadata is read. A link
  or `prUrl` is kept only as an absolute `http(s)` URL on a public host
  (not localhost, `.local`, `.internal`, single-label or private,
  loopback, link-local or carrier-grade NAT addresses), without userinfo or credential query
  or fragment parameters (`token`, `key`, `sig`, `X-Amz-Signature`...),
  and not at or under a session URL of the task or the reporter's URL. A
  label that names a URL or local path drops its link. `commit` must be 7
  to 64 hex characters (lower-cased). Unsafe fields are omitted; the
  report itself is never refused for them.
- **Where.** Task responses (`GET /api/tasks`, `GET /api/tasks/:id`, trees,
  ready work, refs, CLI and MCP) carry `result`: the task's newest
  publication. `acceptances[].result` is what each acceptance pinned (or
  its snapshot fields). `GET /api/tasks/:id/completion-preview` carries the
  `result` an acceptance would pin, and its `evidenceVersion` changes when
  a newer publication arrives.
- **Published is not accepted.** A done report held for review, or sent
  with `complete: false`, publishes without completing: `result` is
  visible, the task stays open and dependents wait. Dependents read only
  an accepted result's pinned snapshot. A failed, closed, superseded
  (discarded attempt) or replayed report publishes nothing; an identical
  retry adds no revision; a late report on completed work publishes a new
  revision with its replacement acceptance.
- **Shared app (#908).** A Result panel on the Task tab (and a compact one
  in the tree side panel) shows only the summary; the pull request, commit
  and links show in Work. Once the work is
  to review or completed without one it reads "No result published.",
  in personal mode too. Task rows preview the published summary when there
  is no reply to show and, inside a team, for anyone who may not read the
  session.
- **Accepted evidence for others.** For a viewer who may not read the run's
  live session, `acceptances[].evidence` and the completion preview's
  `evidence` keep only the shared summary (when reported), `prUrl`,
  `commit` and `links`, sanitized as above.

## Starts

Shared servers ([ADR 0033](../adr/0033-teams-v1.md) "Direct start",
#898, [execution](../execution.md#start-authorization),
[storage](../storage.md#start-authorization)). Personal mode has no
destination checks and pins no initiator.

- **Two checks.** A start needs work the caller sees (else `404`) and its
  pinned destination usable by the caller: the connection is active, in
  the work's team, on a live registration, and the caller owns the
  machine or holds a machine grant or a grant on that connection. An
  accessible project grants no machine rights. Anything else is `403
  {error, code: "destination_unavailable"}` with nothing written; the
  message never names the machine or connection.
- **Every path.** `POST /api/tasks/:id/start`, `POST /api/trees/:id/start`
  (a refused member is listed in `errors`), create and start, restart,
  retries and recovery, the CLI and MCP all go through the coordinator's
  claim, which authorizes in the claim transaction.
- **Pinned to the attempt.** The claim stores the team, the initiator and
  its kind (`user` or `agent`) on the attempt. Agent pickups (claims) stay
  independent of destination access.
- **Rechecked at dispatch.** Before each external effect (the adapter's
  first checkpoint, and each later one) the stored initiator's access is
  checked again in the same transaction, serialized with revocations and
  membership changes. A start that lost access before anything was sent
  returns to backlog (`403 destination_unavailable`); after dispatch the
  attempt stays Launch unconfirmed and recovery only observes, never sends
  again. Another caller repeating Start on a launching task gets `409
  launch_in_progress`.
- **Unattended starts.** Schedule fires, their spawned launches and
  released dependents run as their stored authorizer (attempt kind
  `automation`), checked like a person's start at fire, claim and
  dispatch ([Automation](#automation)).
- **`startEligibility`.** Task responses (`GET /api/tasks/:id`, lists,
  `ready`, tree members, schedule run tasks) carry `startEligibility: {allowed, reason?}` for
  the caller, with `reason` `destination_required` (no connection or
  workspace) or `destination_unavailable`. Personal mode reports only a
  missing or inactive destination. It is a hint:
  the start rechecks.
- **`launchBlock`.** A caller whose `startEligibility.reason` is
  `destination_unavailable` reads that Stage could not start the task
  (`since`, `retryAt`) with `code` `restricted` and a generic `reason`. Its
  task events name a general cause, never the destination. A paused
  [automation](#automation) is reported there only, with `launchBlock`
  null.
- **Converted routes.** Both start routes, `GET
  /api/connections/{connectionId}/capabilities` and `GET
  /api/connections/resolve` serve the caller's team and usable
  connections.

## Automation

Shared servers (#899, [ADR 0033](../adr/0033-teams-v1.md)
"Automation", [execution](../execution.md#automation-authorization),
[storage](../storage.md#automation-authorization)). Personal mode runs
schedules and releases without an authorizer and omits the field.

- **Authorizer.** A schedule run by Stage, and a tree member with needs or
  an unlaunched spawn, has an authorizer: the account whose Start
  admitted it. Creating it with Start, or an execution change by an
  editor with Start (prompt, the title while the prompt is empty,
  connection, workspace, binding, project, config, run by, attachments,
  tree, needs, and a schedule's notes, cron, timezone or unpause), makes
  the editor the authorizer at the new revision.
- **Pauses.** An execution change by an editor without Start keeps the
  edit and pauses: `confirmation_required`. The authorizer losing the
  destination pauses: `access_lost` (member removal, grant revocation and
  account disable at once; machine removal, connection retire and
  visibility changes at the next fire or claim). A row from before Teams
  (no authorizer) never launches on its own: `authorization_required`.
  Paused schedules record skipped runs and have no next run. The manual
  pause (`paused`) is separate: unpause keeps the automation pause.
- **`automation`.** Schedule responses (run by Stage) and candidate task
  responses carry `automation: {state: "active"|"paused", reason?,
  revision, approvedRevision?, authorizerId?, canResume}`. `canResume` is
  the caller's Start on the destination.
- **Resume.** `POST /api/tasks/:id/resume-automation` and `POST
  /api/schedules/:id/resume-automation`, body (strict) `{expectedRevision:
  number}` (missing: `400`), make the caller the authorizer at that
  revision and return the task or schedule. A changed revision is `409
  automation_revision_changed`; a caller without Start `403
  destination_unavailable`; a task out of Backlog `409`.
- **Run now** (`POST /api/schedules/:id/run`) needs the caller's Start
  before anything is spawned (`403 destination_unavailable`).
- **Agent schedules** still spawn work without launching; a private one
  whose owner left the team pauses (`access_lost`).

**Shared app (#907).** Inside a team, new standalone tasks and schedules
send the chosen `visibility` (Team by default); tree members, duplicates and
edits send none. New tree sends its root's visibility. Start, Restart, Start
ready and Run now are disabled for `startEligibility.reason:
"destination_unavailable"`; without the hint (schedules)
a destination missing from `GET /api/connections` is unavailable, and
unknown while it loads. A `403 destination_unavailable` refreshes
connections and work without retrying. A reported `automation` pause shows
its reason, and a caller with `canResume` confirms `resume-automation` with
the revision on screen; `409`/`403` refresh and leave it paused. A task
`404` replaces cached detail with not found.

## Live sessions

Shared servers only ([ADR 0033](../adr/0033-teams-v1.md) "Live
session", #900, [execution](../execution.md#live-session-access)). Personal
mode is unchanged.

- **Initiator only.** A run attempt's live session (activity, conversation,
  requests, queue, links, messages and approvals) belongs to the verified
  initiator the attempt pinned at its claim ([starts](#starts)), or the
  verified authorizer of an unattended attempt, while that account stays
  an active member who sees the work. The initiator reads and interacts in
  person; the initiator's agents read only (`403 principal_forbidden` on
  writes, as before). Nobody else gets implicit access: other members,
  team and instance admins, other accounts' agents, worker-gateway
  machine agents (no account) and the initiator of a newer attempt (each
  attempt keeps its own initiator).
- **No attribution, no access.** An attempt without a trustworthy
  initiator (runs from before the Teams cutover, or launched in personal
  mode before the installation turned on shared access) and a session no
  attempt owns (an unowned
  observation) are closed to everyone. Caller-session hints never grant
  access.
- **One answer.** A hidden session, a task with no session and a hidden
  attempt all answer `404 {"code": "session_unavailable"}` on every live
  route, checked before any harness call. Hidden work stays `404` as
  before.
- **Routes.** `GET .../activity`, `GET .../requests`, `POST
  .../requests/:rid`, `POST .../messages`, the queue routes, `GET
  .../sessions/:attempt`, task session actions (`GET|POST
  /api/tasks/:id/actions...`), launch-link preview and attach, and `GET
  /api/connections/:connectionId/sessions/:id/context` serve the caller's
  team under these rules. Session context also admits a worker-gateway
  machine agent naming its own session on its own registration. Agent-run
  tasks' Stage questions follow visible-work rules.
- **Stop fence.** After a stop was requested for an attempt (`stop`, an
  owner's stop or a revocation's stop choice), messages, answers and queue
  writes are `409 run_stopping`; reads continue. Resuming a paused run lifts
  the fence of its own stop.
- **Link repair.** Only the initiator previews or attaches a session, and
  only one proven to belong to the attempt (the session the launch
  reported, or the harness's correlation of the attempt's marker);
  anything else is `404 session_unavailable` with nothing read.
- **Rename.** A title edit renames the harness session only when the
  editor may interact with it; otherwise the title change alone applies.
- **Run control.** `POST /api/tasks/:id/pause` and `resume` are for whoever
  may interact with the live session. `POST /api/tasks/:id/stop` is the
  initiator's (or, for work the owner sees, the machine owner's, without a
  pause) [persisted stop](#machine-runs):
  `200 {...Task, stop}` when acknowledged or stopped, `202` with the same
  body while pending. `POST /api/tasks/:id/discard-run` on a `running` or
  `needs_input` run needs the initiator; `stop: true` also needs stop
  rights. `POST /api/trees/:id/target` skips (`harness`) a connection the
  caller cannot use.
- **Projections.** Task responses (`GET /api/tasks`, `GET
  /api/tasks/:id`, trees, ready work, refs, completion preview, CLI and
  MCP) keep progress for everyone who sees the work (`status`, `state`,
  `sessionActivity`, run times, counts, `startEligibility`, and the
  [published result](#published-results) `result`). For a viewer
  who may not read the current attempt they omit `session`,
  `externalSessionId`, `links`, `lastWordPreview`, `lastWordAt`,
  `lastError`, `launch.reason`, `launch.session`, `finalReply`, `usage`,
  `facts`, `sessionPush`, `sessionOperations` and `reported`. `sessions[]`
  keeps each attempt's state without its `session`, `title`, `links`,
  `createdAt` or `activeAt`; accepted
  evidence is projected like a published result; handoff and origin
  session refs show only when readable. Each session ref is decided by
  the attempt that owns it. Agent claim sessions stay visible, except a
  takeover of a launched session.
- **Access flags (#908).** Task responses (lists, detail, trees, ready
  work) carry `liveAccess: {read, interact}`: `read` when the caller may
  read the current attempt's live session (false before launch, for an
  unattributed attempt and for everyone but its initiator), `interact`
  when they may also answer, message and queue in person (never an agent
  credential). Detail `sessions[]` entries carry `readable` per attempt,
  and `GET /api/refs/resolve` carries `readable` on a resolved session
  reference. Personal mode sends none of them; a client inside a team
  treats a missing flag as denied.
- **Shared app (#908).** The app decides from these flags before mounting
  any session view or read: a denied viewer sees progress and a generic
  private notice, and sends no activity, request, queue, action, snapshot
  or stop request; rows, tree nodes, the palette, notifications and
  session links offer no session door and open the task instead. The
  initiator's Stop shows a pending (unconfirmed, maybe offline) stop.
- **Notifications.** Session-derived notifications (needs input, failed,
  follow-ups, sessions no task tracks) go only to the run's initiator, and
  none at all without one. Lists, groups, the stream and its replay show a
  member only the notifications they received; push rechecks the
  recipient's live access before sending. `waitingSessions` is empty and
  the needs-input badge counts only runs the caller may read.

## Machine runs

Shared servers only (#900; `404` in personal mode). The registration's
owner, in person or through their agent credential, controls runs on their
machine without reading them. Others who see the machine get `403
resource_forbidden`, others `404`.

| Request | Result |
| --- | --- |
| `GET /api/machines/{id}/runs` | `{runs: [{handle, connectionId, state, startedAt, stop, task?, initiator?}]}`: active runs (`launching`, `running`, `needs_input`). `task: {id, title}` and `initiator: {userId, displayName}` only when the owner sees the work; private work stays opaque. |
| `POST /api/machines/{id}/runs/{handle}/stop` | Stops that run. `202 {handle, stop}` pending or acknowledged, `200` once stopped, `409 operation_unavailable` (unsupported), `502 stop_failed` (failed), `409 run_not_active`, each with `stop`; `404 run_unavailable` for a handle not on this machine. |

- **Handles.** A run handle (`run_...`) is a random opaque name for one
  attempt. It never reveals the task, and it never names a replacement
  attempt.
- **`stop`** is `{state, disposition, requestedAt, updatedAt, errorCode?}`
  (null when no stop was requested). States:

  | `state` | Meaning |
  | --- | --- |
  | `pending` | Persisted, not acknowledged: the worker is offline, the acknowledgement was lost, or the launch is not confirmed yet. Sent again to the same session until the harness answers, once its machine is online. |
  | `acknowledged` | The harness accepted the stop. Not stopped until observed. |
  | `unsupported` | The connection declares stop unavailable. |
  | `failed` | The harness refused or failed it (`errorCode: "harness_error"`, no harness text). |
  | `stopped` | A terminal observation of that attempt arrived, or the launch was rejected before dispatch. |

- A repeated stop of a pending or acknowledged run changes nothing and is
  not sent again; an unsupported or failed one is retried.
