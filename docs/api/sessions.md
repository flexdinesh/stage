# Task sessions

Part of the [REST API reference](../api.md): read its conventions, enums and shared shapes too. Its section index finds a section named in quotes. The CLI and MCP tools are on the [task](../reference/task.md) page.

## Session interaction (API v6)

A harness may answer what its session waits on, take messages, expose its
native queue or provide a bounded activity view. See [ADR 0014](../adr/0014-session-surface.md).
Each route needs a task
with an execution session (409 otherwise), except the requests of an
agent-run task: `GET .../requests` and `POST .../requests/:rid` then serve
its agent's question from Stage with no session or connection (see
[Agent questions](../reference/ask.md)); a harness without the operation,
or reporting it unavailable, answers 409 `{"code": "operation_unavailable"}`
with the reason, and nothing else is limited. Claude Code offers `respond`
(its approvals and questions, through the hook its launches carry) and
`send` (a follow-up to a finished background session, or one whose turn
ended asking you), plus `steer` and `queue` while a working background
session has Stage's versioned hooks. It offers `activity` from the owning
machine's transcript. [Claude Code adapter](../execution.md#claude-code-adapter)

T3 offers `respond` for thread questions, `send` after a turn ends, `steer`
and `queue` while a turn runs, and `activity` where its MCP advertises the
tools. The descriptor's `unlistedRequests` directs permission approvals
to Open in T3. [T3 interaction](../execution.md#t3-interaction)

OpenCode offers `respond` for permissions and supported forms, `send` for
an idle session, `steer` and `queue` during a running turn, and `activity`
where its OpenAPI advertises the required operations. Answer other forms
in OpenCode. [OpenCode interaction](../execution.md#opencode-interaction)

OpenCode and T3 also offer `queueManage` when their native queue APIs are available. T3 also offers `queueEdit` and `queueReorder` when its `t3_queue` tool advertises `edit` and `reorder`. OpenCode declares both unavailable: its inbox update changes only delivery and keeps enqueue order.

Codex offers `respond` for command, file-change and permission approvals
on tracked active threads with a supported daemon. Its descriptor's
`unlistedRequests` points questions and MCP elicitations to Codex.
Codex `send` starts a new turn on an idle thread. When the daemon
supports the methods, `steer` targets the active turn by ID and `activity` reads recent thread
items. Queue and queue management are unavailable because Codex's
`thread/queue/*` API is experimental (reasons "Codex's queue API is
experimental, so Stage cannot queue messages yet." and "... cannot list
or manage queued messages yet."). Review, compaction and stale steer targets return
`session_busy` with guidance. See [Codex interaction and activity](../execution.md#codex-adapter).
The app answers and sends on the current Session tab and can also answer from needs-input rows.
**Reads are agent routes, writes are a person's**
([ADR 0021](../adr/0021-agent-session-reads.md)). Agents read requests,
activity and the queue (`task_requests`, `task_activity`,
`task_queue`; CLI `task requests|activity|queue`), their own task
included. Answers, messages and queue writes are human routes that also
refuse agent principals in personal mode (the shared agent socket, and
requests the CLI or MCP mark with `Stage-Tool-Transport: mcp`): 403
`{"code": "principal_forbidden"}`. A worker's agent gateway answers 403
`gateway_forbidden`. The
journal event records the target task in `cause.taskId` (`cause.kind`
`session_message`, `session_request` or `session_queue`) and no caller
session.

**First answer wins** ([ADR 0018](../adr/0018-remove-tree-steering.md#first-answer-wins)).
Both routes take an optional `expectedStateRevision`: the task's
`stateRevision` the caller is answering. With it the answer is guarded:
Stage requires the task in `needs_input` at that revision and not yet
answered there, holding the task's lock through the harness call, else 409
`{"code": "already_answered", "error", "state", "stateRevision"}` (the task's
current state and revision; nothing was sent). The winner records the
revision as answered. The app's Requests and its Send while waiting for input pass it. Without it nothing changes: follow-ups to done
sessions keep working. An answer typed directly in the harness cannot be
prevented; Stage sees it only as the task's next state.

- `GET /api/tasks/:id/requests` (operation `respond`; humans and agents, the caller's own task included): 200 `{"requests": [{id, kind: approval|question|input, title, detail?, preview?, options?: [{id, label, available, reason?}], textOption?, questions?: [{id, header?, prompt, options?: [{label, description?, preview?}], multi?, custom?}], createdAt}]}`. An option's `preview`: preformatted text it shows (monospaced). `preview`: the command, path, URL or input the request acts on (monospaced). `textOption`: the option whose answer may carry `text`. A `question` request lists its `questions`, answered together. Claude Code: approvals offer `allow`, `always:<i>` (one per Claude suggestion; the label names the rule and where Claude writes it) and `deny` (`textOption`; Claude reads "Denied in Stage: <reason>", or "Denied in Stage." without one); `AskUserQuestion` is a question request whose questions are all `custom`. A session with no open hook (answered in Claude, not launched by Stage, or launched before Stage could answer) lists none: answer it with the resume command. T3: each pending user-input request is a `question` request (title "T3 asks", or "T3 asks N questions"; `custom` unless T3 disallows free answers; `createdAt` is when this Stage process first listed it, T3 does not report one); permission requests are not listed (approve them in T3). OpenCode: permissions are approvals offering `once` "Allow once", `always` "Always allow" with the rule patterns OpenCode would save (when offered) and `reject` "Deny" (`textOption`, sent as OpenCode's message), titled by OpenCode's action description; a form whose fields Stage can show (string, multiselect, boolean as Yes/No, number or integer) is a `question` request keyed by field key ("OpenCode asks" for the agent's questions, else the form's title); forms with conditions, hidden or external fields are not listed (answer them in OpenCode); `createdAt` is zero. Codex lists command, file-change and permission approvals from tracked active threads. Command and file approvals use the returned options and are keyed by `approvalId` or `itemId`. Permission approvals offer `turn`, `session` and `decline`. Questions and MCP elicitations are answered in Codex.
- `POST /api/tasks/:id/requests/:rid` body `{"option"?: string, "text"?: string, "answers"?: {questionId: string[]}}` (one required; `answers` for a question request: every question, option labels or one custom text, several only when `multi`): answers the request, then polls the session once. 200 `Task`; 400 (also an answer that does not fit the request); 403 `principal_forbidden` for an agent; 404 the request is no longer pending (answered in the harness, superseded or expired); 409 `already_answered` for a guarded answer that lost.
- `POST /api/tasks/:id/messages` body `{"text": string, "delivery"?: Delivery, "expectedStateRevision"?: number}`. Text must be nonblank and at most 32 KiB. Each delivery mode gates on its same-named connection operation.

  | Delivery | Turn | Timeline event |
  |---|---|---|
  | `send` (also omitted or empty) | Start a new turn after the previous one ends. | Follow-up sent from Stage |
  | `steer` | Inject into the running turn. | Steer sent from Stage |
  | `queue` | While a turn runs, let the harness hold the message and start the next turn with it. | Message queued from Stage |

  A successful delivery records its event without the text, polls the session once and returns 200 `Task`. Unknown delivery or invalid input returns 400. An agent gets 403 `principal_forbidden`. A missing operation returns 409 `operation_unavailable` with its reason. A turn or session unable to take the message now returns 409 `session_busy` with guidance. A final harness refusal, such as an archived thread, returns 409 `session_refused`. A guarded message that lost returns 409 `already_answered`. Stage assigns a fresh request ID for harnesses that deduplicate delivery.

  Claude Code's `steer` and `queue` receipt means the hook receiver has accepted the message. Each session holds up to eight such messages in memory and returns `session_busy` when full. Session end, removal, or a Stage restart discards undelivered messages.

- `GET /api/tasks/:id/activity?attempt=N&limit=N` (operation `activity`, the caller's own task included). Returns 200 `{"activity": {items, plan, files, model, truncated, details?, at}}` for the selected session. Omit `attempt` for the current session, or pass a nonnegative attempt number. 404 when the attempt has no recorded session. Stage reads the selected ref through its connection's declared operation. A nonnegative integer limit defaults to 30 when omitted or zero and caps at 100. Items are the newest N, oldest first. Each item has `id`, `at`, `kind` (`message_user`, `message_agent`, `reasoning`, `tool`, `command`, `file_change`, `plan`, `event`), `title` (up to 200 runes), `text` (up to 2000 runes), `status` (`running`, `done`, `failed` or empty) and `preview` (command, path or URL). `plan` is the current list of `{text, status}` with `pending`, `in_progress` or `done`. `files` lists changed files as `{path, additions, deletions, status}` with `added`, `modified`, `deleted` or empty. `model` is the current model label and `at` is the snapshot time. `truncated` means older items exist or harness-specific `details` was dropped for exceeding 16 KiB. Invalid adapter data returns 502. Stage reads this view live from the harness.

  A file with `countsUnknown: true` supplies a path without reliable totals.
  T3 activity `details` includes `providerInstance`, `model`,
  `runtimeMode`, `interactionMode`, `branch` and `worktree`.
  Claude Code details can contain `permissionMode`, `effort` and `worktree` (path) when reported.

- `GET /api/tasks/:id/queue` (operation `queueManage`, the caller's own task included). Returns 200 `{"messages": [{id, text, delivery, createdAt, source, truncated?}]}` for the current session in native queue order. `text` is a preview capped at 2000 runes, and `truncated: true` marks a preview the harness or Stage shortened, `delivery` is `queue|steer`, and `source` is `stage|harness` or empty when unknown. An unknown `createdAt` is the zero timestamp. An empty queue returns `{"messages":[]}`.
- `DELETE /api/tasks/:id/queue/:qid` cancels a queued message. `POST /api/tasks/:id/queue/:qid/steer` promotes it to a steer. Both require `queueManage` and return 204 on success, 404 if the item is gone or 403 `principal_forbidden` for an agent. An unavailable queue operation returns 409 `operation_unavailable` with its reason. A steer that cannot run now may return 409 `session_busy`. Success records the action on the task timeline without the message text.
- `PATCH /api/tasks/:id/queue/:qid` with `{"text": string}` (operation `queueEdit`) replaces the whole text of a queued message. The message keeps its ID and position. Text must be nonblank and at most 32 KiB (400). The harness keeps no revision, so the last edit wins; an edit that lands before the harness dispatches the message is what it delivers. Edit only from full text: a `truncated` preview is not the message.
- `POST /api/tasks/:id/queue/:qid/move` with `{"before": qid}` (operation `queueReorder`) places the message before another queued message; an empty or missing `before` moves it to the end. Moving a message to its current position succeeds, and `before` equal to `:qid` returns 400. A `before` message that left the queue returns 409 `session_busy`; refresh and retry.
- Edit and move return 204, 404 when `:qid` has left the queue (dispatched, cancelled or consumed), 403 `principal_forbidden` for an agent and 409 `operation_unavailable` with the declared reason. Success records "Queued message edited from Stage" or "Queued message moved from Stage" without the text.

## `GET /api/tasks/:id/sessions/:attempt`

200 read-only snapshot with `attempt`, `session`, `current`, `state`,
`stateReason`, `observedAt`, optional `title`, `links`, `createdAt` and
`activeAt`, `reply`, `usage`,
`facts` and optional `reported`. The reply carries the same shape as
`finalReply` and is bounded to 4000 characters. Replies use Markdown
and the browser sanitizes the rendered HTML. Reply and usage are null
when absent. Facts follow the session harness's display policy.
`reported` contains the branch and directory, and the model, permission
and mode as configuration IDs, when available; facts carry the same
settings in the harness's words. The route
uses Stage's observation cache and works without a live connection.
400 invalid attempt. 404 no session recorded for that task and attempt.
