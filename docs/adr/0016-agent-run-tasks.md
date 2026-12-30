# ADR 0016: Agent-run tasks

Accepted on 2026-12-03. This ADR amends the self-action guard of
[ADR 0011](0011-agent-operation-parity.md#never-on-its-own-work) for
agent-run tasks. Everything else in ADR 0011 stays. It respects
[ADR 0007](0007-harness-boundary.md) and sat beside
[ADR 0013](0013-tree-steering.md): a tree had a steerer or an agent claim,
never both.
[ADR 0017](0017-handoff-always-on.md) amends [Task claim](#task-claim): the
brief carries each accepted need's handoff for every task.

**Amended on 2026-12-03 by [ADR 0018](0018-remove-tree-steering.md):**
tree steering is removed, so the steering exclusions below (struck
through) no longer apply. An agent that claims a tree replaces a steerer.

**Amended on 2026-12-04 by [One way to finish](#one-way-to-finish):** a
report is the one way an agent finishes a task, its own included, and it
also takes done work. Agents lose the two-step preview and complete;
complete and reopen lose the self-action guard. It supersedes
[Self-completion](#self-completion).

**Amended on 2026-12-04 by [ADR 0021](0021-agent-session-reads.md):**
agents no longer respond, send or change a queue, so of the guards below
only session actions remain.

**Amended on 2026-12-04 by [ADR 0022](0022-claim-replaces-adoption.md):**
session adoption is removed. A session tracks its own work by creating and
claiming a task in one call (`create_task` with `claim: true`); the adopted
refusal below (struck through) no longer applies. MCP lists 67 tools.

**Amended on 2026-12-04 by [ADR 0023](0023-run-by.md):** a tree's `runBy`
(stage or agent), chosen when planning, replaces start mode and tree
claims. [Tree claim](#tree-claim), the [auto tree gate](#task-claim) and
the tree claim rows below (struck through) no longer apply: an agent sets
the tree to run by agent instead, and `claim_task` refuses every backlog
member of a tree run by Stage (`tree_run_by_stage`). MCP lists 65 tools.

**Amended on 2026-12-04 by [Self-report](#self-report):** a report from
the task's own current session no longer takes that session over. Stage
records the outcome and keeps following the session; only observations of
the execution it reported in are held. It narrows [Takeover](#takeover).

**Amended on 2026-12-04 by [Agent questions](#agent-questions):** a
report also takes `needs_input`, a question to the user that keeps the
claim open; people answer in Stage and leave the agent messages as notes.

**Amended on 2026-12-04 by [ADR 0025](0025-ready-work-and-exclusive-claims.md):**
a claim is exclusive by default: another session's claim on a held task
is refused (`claim_held`, naming the holder), and `exclusive: false`
keeps the shared claim below. Reports and release stay open to anyone. A
claim with no note or report for `STAGE_CLAIM_STALE_AFTER` (default 2h)
reads stale; nothing expires it. Agents find and take ready work with
`list_ready` and `claim_next`. MCP lists 67 tools.

**Amended on 2026-12-04 by [ADR 0026](0026-review-policy.md):** a done
report completes the task only when its review policy is optional; with
review required an agent's report leaves it done for a person, and so does
inferred completion.

**Amended on 2026-12-04 by [ADR 0027](0027-agent-run-work-in-the-app.md):**
the app's "Copy for agent" becomes "Hand to agent" (run by agent where
needed, then the pickup text or the full brief, `get_task {brief: true}`);
`agentRun` gains `lastNote` (a row's preview), `agentInbox` gains `notes`
(the agent's own), and the Agent tab also covers a reported claim.

**Amended on 2026-12-04 by [ADR 0028](0028-agent-surface.md):** launch
blocks and briefs name the CLI the agent's machine has (its worker
reports it), the claim brief adds the HTTP routes, the tree brief opens
with how to reach Stage, and the pickup brief (`GET
/api/tasks/:id?brief=1`) does too, so it is self-contained for any agent.

**Amended on 2026-12-04 by [Reporters, sessions and evidence](#reporters-sessions-and-evidence):**
claims and reports take a free-form reporter (label, harness name,
session URL); an open claim lists every session working it (`attach_session`,
and any claim or report from someone not yet listed); reports add a
commit and labelled links to the accepted evidence and the handoff. MCP
lists 68 tools.
[Current contract](../api/agent-run.md#agent-run-tasks)

## Context

Stage ran work one way: Start, Start ready or an auto tree launched a
task into a new harness session, and Stage observed that session until a
person or agent completed the task. Agents that do the work themselves
had no place in that loop: an agent that runs a tree with subagents, a
task split over several sessions, a harness Stage has no connection for,
or an app such as Claude Desktop. They could read a prompt, but Stage
could not record that someone was on it. An auto tree launched the same
members again, and the outcome came back only as a note and a manual
completion.

A Stage-launched session whose work continued elsewhere (another session,
another app) left its task in running or needs input, driven by a session
nobody used any more.

## Decision

### Two ways to use Stage

1. **Stage launches.** Start, Start ready or an auto tree launches each
   task into a harness connection and observes the session. Unchanged.
2. **Stage is the data source.** An agent (any harness, any number of
   sessions or subagents, or an app outside Stage) reads the task or tree
   through the CLI, MCP or HTTP, claims it, does the work itself and
   reports the outcome. Stage launches nothing and watches no session for
   it.

An agent-run task's status is what its agent reports. The claim records
the caller session as provenance only. It is not exclusive: claiming an
already claimed task returns the open claim, and any caller may report on
it or release it. It is not required: a claim or report that names no
caller session is valid, which is how a person reports.

### Task claim

- `claim_task` opens a claim and moves the task to running without a
  launch. It returns the brief a launch would have sent: the prompt, each
  accepted need's handoff (always, [ADR 0017](0017-handoff-always-on.md)) and how to report. An open
  claim is returned as is (`created: false`).
- It claims from backlog, failed, interrupted, cancelled, running or
  needs input. It refuses ~~adopted,~~ completed (reopen first), launching and
  done tasks (review and complete instead), ~~a task that steers a
  tree,~~ a backlog task whose needs lack acceptance and a member of a
  done or archived tree.
- ~~**Auto tree gate.** A backlog member with needs whose effective start
  mode is auto, in a tree without an agent claim, gets 409
  `tree_claim_required`: Stage would launch it on its own, and its
  dependents once it completes. Claim the tree first. Roots and members
  that already ran (failed, interrupted, cancelled, running, needs input)
  are claimable without it.~~ *Replaced by ADR 0023: 409
  `tree_run_by_stage` for every backlog member of a tree run by Stage.*
- `release_task` ends the claim and returns the task to backlog, where it
  reads ready again if its needs allow.
- A note on the task refreshes the claim's `reportedAt`. Stage enforces no
  lease or timeout.

### Report

- `report_task` records `done` with a summary (and optional branch,
  worktree and pull request link) or `failed` with a reason, and ends the
  claim. The summary or reason is also a task note (`outcome` or
  `blocker`).
- `done` completes the task by default. The summary becomes the accepted
  result, and the reported references replace the observed ones. It runs
  the acceptance transaction a person's completion runs (provenance
  `user`, the caller's actor) and releases dependents. `complete: false`
  leaves the task done for review.
- `requestId` is required. The same key and content replay; the same key
  with other content is 409.
- **Implicit takeover.** With no open claim, a report on a running, needs
  input, failed, interrupted or cancelled task claims it first. Agents and
  people alike (the app's "Finished elsewhere" is a person's report). A
  backlog task must be claimed first. The ~~auto tree~~ run-by gate does
  not apply.

### Takeover

*Narrowed by [Self-report](#self-report):* a report from the task's own
current session is not a takeover.

- Claiming a Stage-launched task that is running or needs input, or
  reporting on it from another session or with no caller session, takes
  its session over (`tookOver`).
- Once an attempt has an agent claim, open or ended by a report, Stage
  still stores that session's observations, but they no longer change the
  task's state or infer its completion, and a session that last read
  active no longer blocks completing it. A later Start begins a new
  attempt that the claim does not cover. A released claim no longer
  covers the attempt; the task is then in backlog, which observations do
  not move.
- Every launch's journal block tells the session to report the task from
  there when it finishes (Stage keeps following it, see
  [Self-report](#self-report)), and from the other session or app when the
  work continues there (Stage then stops following it).

### Tree claim

*Superseded by [ADR 0023](0023-run-by.md): a tree run by agent replaces a
claimed tree, and `claim_tree` and `release_tree` are removed.*

- `claim_tree` makes a tree agent-run: Stage launches none of its members
  on its own until `release_tree`. It is idempotent and returns the tree
  brief.
- While claimed, a backlog member whose needs are completed reads `ready`
  in either start mode, and gets the readiness episode and `ready`
  notification of a manual member. A person or agent can still Start it.
- ~~A claimed tree refuses a steerer, and a steered tree refuses a
  claim.~~ *Removed by ADR 0018.*
- Release resumes automatic starts: auto members whose needs are completed
  launch on the next reconcile. Member claims stay open.
- A done or archived tree cannot be claimed.

### Tree brief

`get_tree` with `brief` ~~and `claim_tree`~~ returns a text plan for running
the tree outside Stage: the ~~start mode~~ run by (ADR 0023) and status, whether Stage still
launches members, the ordering rules (members on one level may run in
parallel; a member may start once every need is completed in Stage), then
each member by level with its state or readiness, needs, prompt and, once
completed, its branch, pull request and accepted result (600 characters).

### Self-completion

*Superseded by [One way to finish](#one-way-to-finish).* ADR 0011 refuses
complete on the caller's own task. For an agent-run
task (a claim on its current attempt, open or reported), complete skips
that guard: the report decides the task, so the session that worked it,
a Stage-launched one included, completes it by report or with
`complete_task`. Reopen, respond, send and session actions on the
caller's own task keep the guard, and so does complete on Stage-observed
work.

### Surfaces

| Operation | HTTP | MCP | CLI |
| --- | --- | --- | --- |
| Claim a task | `POST /api/tasks/{id}/claim` | `claim_task` | `stage task claim` |
| Report | `POST /api/tasks/{id}/report {state, summary\|reason, branch?, worktree?, prUrl?, complete?, requestId}` | `report_task` | `stage task done\|fail` |
| Release a task | `POST /api/tasks/{id}/release` | `release_task` | `stage task release` |
| ~~Claim a tree~~ | ~~`POST /api/trees/{id}/claim`~~ | ~~`claim_tree`~~ | ~~`stage tree claim`~~ |
| ~~Release a tree~~ | ~~`POST /api/trees/{id}/release`~~ | ~~`release_tree`~~ | ~~`stage tree release`~~ |
| Tree brief | `GET /api/trees/{id}?brief=1` | `get_tree {brief: true}` | `stage tree show --brief` |

Task JSON gains `agentRun`, Tree JSON gains `agentRun` (replaced by
`runBy`, ADR 0023), and accepted
evidence gains `prUrl` and `reportedBy`. The changes are additive; the
API version stays 9. The routes are agent routes, so people and agents
call them alike.

### Storage

Paired migration 0059 `agent_claims` adds `agent_claims` (one open claim
per task, bound to the launch attempt it was made in, with `took_over`
and the report's request key and digest) and `tree_agent_claims` (one open
claim per tree; dropped by 0066, ADR 0023). New tables, expand only, no
backfill.
[Storage](../storage.md#agent-run-tasks)

### Considered and dropped

- Refusing a claim when the task's project group has no destination for
  the caller. The caller's session grants no launch destination, and the
  agent works wherever it is.
- Refusing a claim from a session that already owns another task. A
  session may run several tasks, or a whole tree.

### Relationships

- [ADR 0007](0007-harness-boundary.md): Stage records what the agent
  reports (branch, worktree, pull request) and verifies none of it. No git
  in core.
- [ADR 0011](0011-agent-operation-parity.md): agent completion by report
  runs the same transaction and attribution; the self-action guard no
  longer covers complete on agent-run tasks.
- ~~[ADR 0013](0013-tree-steering.md): steering and a tree claim exclude
  each other; a steerer task cannot be claimed.~~ ADR 0013 is superseded by
  [ADR 0018](0018-remove-tree-steering.md); a tree claim has no steering
  exclusion.

## One way to finish

Amendment, 2026-12-04. An agent had two ways to finish work: a report for
agent-run work, and a preview then complete (`get_completion_preview`,
`complete_task`, CLI `task preview|complete`) for anything else, refused
on its own Stage-observed task. A Stage-launched session that finished
its work could neither complete it nor report it once it read done
("Review and complete it instead").

- **Report is the verb.** `report_task` (CLI `task done|fail`, `POST
  /api/tasks/{id}/report`) is the one way an agent finishes a task, its
  own included, whether Stage launched it or an agent claimed it.
- **Report takes done work.** With no open claim, a report also takes a
  `done` task that is not completed: one its session finished, or one
  reported with `complete: false`. It claims the task for its current
  attempt without a state change, records the summary or reason and ends
  the claim. `done` completes it (unless `complete: false`); `failed`
  moves it to failed. `claim_task` still refuses done work and points to
  the report. A completed task is reopened first.
- **No agent preview or complete.** MCP `get_completion_preview` and
  `complete_task`, and CLI `task preview|complete`, are removed. `GET
  /api/tasks/{id}/completion-preview` and `POST /api/tasks/{id}/complete`
  become human routes: people review evidence and complete in the app;
  with shared access an agent credential or worker gateway gets 403
  `principal_forbidden`. A person's completion and a report's completion
  run one transaction (`completeTx`).
- **No self-action guard on complete or reopen.** A session may reopen
  its own task (`reopen_task`, CLI `task reopen`). ~~Respond, send, queue
  writes and~~ Session actions keep the guard
  ([ADR 0011](0011-agent-operation-parity.md#never-on-its-own-work));
  respond, send and queue writes are a person's since
  [ADR 0021](0021-agent-session-reads.md).
- **Reopen without a handshake.** `revision` is optional on reopen: sent,
  a changed revision is 409; omitted (or 0), Stage reopens the current
  result. `requestId` still replays. Safe because reopen only clears an
  acceptance, which stays in history; the worst race reopens a newer
  completion, which a person or agent can complete again. Complete keeps
  its revision and evidence version: a person confirms what they saw.

No schema change: claims allow several per attempt, and the latest one
decides `agentRun`. MCP now lists 71 tools.

Whether a report completes the task or waits for review is the review
policy of [ADR 0026](0026-review-policy.md).

## Self-report

Amendment, 2026-12-04. Any report on a Stage-launched task took its
session over, so the session that simply finished and reported its own
task stopped being followed: a follow-up turn there no longer moved the
task, and its activity no longer counted. Takeover is right when the work
moved elsewhere, wrong when the same session reported.

- **What a self-report is.** A report whose caller session is the task's
  current session, with no open claim and no claim on the current attempt
  (an attempt taken over stays taken over). Any other caller, or none,
  keeps the takeover. `claim_task` from the task's own session still takes
  it over: an explicit claim says Stage watches no session for it.
- **Recorded, not claimed.** The report gates, note, transition, review
  rule and completion are a report's. Stage stores an ended claim row with
  `self_report` for `requestId` replay; it never reads as `agentRun`, so
  the task stays Stage-observed: session, link, usage and activity stay,
  and an accepted result keeps the observed session link and run.
- **Hold the reporting execution.** The row keeps the session's
  `executionId` from its stored observation. Observations of that
  execution are stored only: the rest of the reporting turn neither moves
  the task back to running nor infers a completion that a
  `complete: false` report left for review. A new execution, such as a
  follow-up turn after done, moves the task as usual and may infer
  completion. Best effort: a stale stored observation holds nothing.
- **No double completion.** `InferCompletion` locks the task row as the
  report does, and inference needs an uncompleted task. ~~A `done`
  self-report on a completed task (inferred from the session's closure,
  or by a person) appends its summary as a note and the event `reported
  done by agent|you; already completed`, changes no acceptance and
  returns `acceptanceId: null`~~; `failed` is still 409. *Amended by
  [ADR 0030](0030-one-task-status.md):* completion is terminal, so a
  follow-up turn no longer moves a completed task, and a `done` report on
  it replaces the accepted result as a new revision.

Storage: paired migration 0067 `self_reports` adds
`agent_claims.self_report` and `agent_claims.execution_id`, expand only,
no backfill. The API version stays 9.

Considered and dropped: exposing `agentRun.selfReport` (an agent-run task
is one Stage does not follow; a self-reported one is still followed), and
letting every observation after the report move the task (the reporting
turn's tail flickered the task back to running, notified done twice and
could infer a completion the report left for review).

## Agent questions

Accepted on 2026-12-04 (#611). An agent working a claimed task had no way
to stop and ask the user through Stage: a launched session that needs
input notifies and shows its request, an agent-run task could only finish.

- **Ask.** `report_task` takes `state: "needs_input"` with `question`,
  optional `options` (up to 10, unique) and `requestId`; summary, reason,
  refs and complete are refused. It claims or takes over like any report,
  records the question as a task note, keeps the claim open and moves the
  task to `needs_input`, so the user gets the usual needs-input
  notification and dashboard row. CLI: `task ask ID --question TEXT
  [--option O]... [--wait]`. A done task refuses it.
- **One at a time.** A task has at most one pending question
  (`question_pending`); a retry with the same `requestId` replays.
- **Reuse the session request shape.** The question is served as a
  `question` request (`q<id>`, one question with the options and a free
  answer) through the same `requests` and respond routes, so the app's
  Requests panel, rows, notifications and `list_requests` need no second
  shape. A new shape would duplicate the UI and the respond guard.
- **People answer.** Per [ADR 0021](0021-agent-session-reads.md) the
  respond route is a human route; agents read the question, they do not
  answer it. The task's state revision keeps the first answer. The answer
  is a task note and moves the task back to `running`.
- **Read the answer.** `get_task` returns `agentInbox` (the claim's
  questions and messages); `wait_task` with `question` returns once it is
  answered or withdrawn, and with `messageAfter` on a newer message.
- **Messages.** A person leaves a message as a task note; the inbox lists
  notes people wrote since the claim, not the question or answer notes.
  Messages never go through `send_message`, which stays a session action.
- **Not from the launched session.** The session Stage launched for a
  task, reporting as a [self-report](#self-report) would, is refused
  (`self_session_question`): Stage keeps following it, so it asks through
  its harness and Stage shows that request. Claiming the task first takes
  it over, and then it may ask.
- **Withdraw.** A done or failed report, or a release, closes a pending
  question (`reported`, `released`).

Paired migration 0069 adds `agent_questions`. No new MCP tool.

## Reporters, sessions and evidence

Accepted on 2026-12-04 (#612). An agent-run task showed who worked it
only as its claim's caller session: an agent whose harness has no Stage
connection (Claude Desktop, a harness Stage does not support, a machine
without one) read "no session", subagents and other sessions working the
same claim were invisible, and a report's evidence stopped at branch,
worktree and pull request.

- **Reporter.** Claims (`claim_task`, `claim_next`, `create_task` with
  `claim`) and reports take `reporter {label?, harness?, url?}`: what to
  call the worker, its harness's name and a link to its session. At least
  one field; label up to 200 bytes, harness 100, url 2 KiB; trimmed.
  Stage stores it as given and verifies none of it
  ([ADR 0007](0007-harness-boundary.md)); the app links the url only when
  it is http or https. It sits beside the caller session, never replaces
  it: the caller session stays the attribution and provenance.
- **Filled in for unconnected harnesses.** With no reporter and no caller
  session, the CLI and stdio MCP send the reporter a detected harness
  session variable gives when that harness has no connection on the
  machine: the descriptor's name and the session id. No harness branches
  in core: it reads the descriptor's `attribution.env`, as caller
  detection does. HTTP MCP reads no environment.
- **Claim sessions.** An open claim lists the sessions working it besides
  the claimant: `attach_session` (`POST /api/tasks/{id}/claim/sessions`,
  CLI `task attach`) lists the caller, and so does a claim on an open
  claim it shares or holds and any report (done, failed or a question)
  from a caller not yet listed. One row per caller session (a repeat
  takes a new nonempty reporter), or per exact reporter with no session.
  Anyone may attach, an exclusive claim included: exclusivity refuses
  claims, not helpers. A listed session counts as working the task: its
  context resolves the task, and its claim on an exclusive claim is its
  own. Only the claimant makes a shared claim exclusive. Nothing detaches; the list ends with the claim. `agentRun` adds
  `reporter` and `sessions`.
- **More evidence.** A done report takes `commit` (up to 2 KiB) and
  `links` (up to 20 `{label, url}`), beside branch, worktree and pull
  request. Accepted evidence adds `commit`, `links` and `reporter` (the
  report's, else the one listed for the caller), and the handoff to
  dependents carries them (`Commit:`, `Links:`, `Reported by:`). A
  question refuses commit and links.
- **Replays stay stable.** The new report fields are omitted when unset,
  so a retried report from before the change keeps its digest.

Storage: paired migration 0072 `claim_reporters` adds the reporter
columns to `agent_claims` and the `agent_claim_sessions` table. Expand
only, no backfill. The API version stays 9; the changes are additive.

Considered and dropped: rejecting non-http(s) URLs on the server (a
reporter or link is a note, not a link Stage follows; the app decides what
to link); listing the claimant in `sessions` (it already has `session`
and `reporter`); a detach call (nothing depends on the list being
current, and it ends with the claim).

## Out of scope

- Leases, heartbeats or expiry of claims.
- ~~Exclusive claims, or binding a claim to one session.~~ In scope since
  [ADR 0025](0025-ready-work-and-exclusive-claims.md).
- Verifying a reported branch, worktree, pull request, commit, link or
  reporter.
- Moving a taken-over session back under observation for the same
  attempt.

## Consequences and risks

- An agent's report completes work and releases dependents with no person
  in the loop, now also on its own task. Reopen, the journal event
  ("Completed by agent from a report") and `reportedBy` keep it visible
  and reversible.
- A forgotten claim keeps a task running~~, and a forgotten tree claim
  stops the tree's automatic starts~~. Anyone can release ~~either~~ it;
  the app shows ~~both~~ it. *A tree run by agent replaces the tree claim
  (ADR 0023); the tree header shows and switches it.*
- Takeover is one way for an attempt: the original session may keep
  running in its harness, unobserved by Stage. A self-report needs the
  caller session; a report without one (bare HTTP) falls back to a
  takeover.
- MCP now lists 77 tools (73 after ADR 0018, 71 after One way to finish, 65 after ADR 0023).
