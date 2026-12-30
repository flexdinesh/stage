# ADR 0025: Ready work and exclusive claims

Accepted on 2026-12-04. Stage task #610 in tree #219 ("Agent-run
consolidation"). This ADR amends [ADR 0016](0016-agent-run-tasks.md)
(claims become exclusive by default and a quiet claim reads stale; its
out-of-scope exclusivity is now in scope), [ADR 0023](0023-run-by.md)
(a standalone task's `runBy` now decides its readiness) and the agent-run
row of [ADR 0011](0011-agent-operation-parity.md#decision).

**Amended on 2026-12-04 by [ADR 0027](0027-agent-run-work-in-the-app.md):**
the Dashboard lists ready work run by agent under Ready for pickup (not
counted as needing the user) and stale claims, tree members included,
under their own Stale claims group with Release.
[Current contract](../api/agent-run.md#agent-run-tasks)

## Context

An agent that runs work for Stage ([ADR 0023](0023-run-by.md): a task or
tree run by agent) had no way to ask what to work on. It read a tree
brief or listed tasks and picked one, and two agents could pick and claim
the same task: a claim was provenance only, and claiming a claimed task
returned the open claim to anyone. A standalone task run by agent read
no readiness, so it was invisible to anything that looked for ready work.
A forgotten claim kept a task running with nothing to tell it from one an
agent was still working.

## Decision

### Ready work

Ready work is what an agent may take: a `backlog` task, not archived and
not in a done or archived tree, run by agent (a standalone task's own
`runBy`, a member's tree's), whose `readiness` is `ready`, with no open
claim. Members of trees run by Stage never list (Stage starts them, and
`claim_task` refuses them, `tree_run_by_stage`), and neither do
standalone tasks run by Stage, with or without a harness connection: run
by agent is the one opt-in.

- A standalone backlog task run by agent now reads `readiness: ready`. It
  has no needs, so it sends no `ready` notification and gets no
  `readyAt`, like a root.
- Order: oldest ready first, by `readyAt` (its needs completed), else when
  it entered backlog (`stateSince`), else its creation, then id. Each row
  carries `readySince`.
- Scope: a `project` (id, or `all`), else a `treeId` alone (any project),
  else the caller session's project as its context resolves it (the task
  it runs or claimed, else its verified workspace's project). A caller
  with none of these gets 400 `project_required`: Stage never hands an
  agent another repository's work by accident.
- `list_tasks` takes a `readiness` filter (`ready|blocked`), which also
  lists ready tasks agents may not take (roots of trees run by Stage).

### Atomic take

`claim_next` claims the first ready task in scope and returns the claim
brief. Each candidate is claimed under its task lock and rechecked in the
claim's transaction (still backlog, ready, run by agent, unclaimed); a
candidate another caller took is skipped. Two callers never take the same
task. Nothing ready answers `task: null`.

### Exclusive claims

A claim is exclusive by default: `claim_task`, `create_task` with
`claim` and `claim_next` hold the task for the caller's session.

- Another session's claim on an exclusively held task, and an exclusive
  claim on a task another session holds shared, are 409 `claim_held` with
  `holder` (the open claim's `agentRun`: actor, session, title, claimed
  and reported times, stale).
- The holder's own claim is returned as is (`created: false`), and made
  exclusive when it was shared. The same session, or no session on both
  sides, is the holder.
- `exclusive: false` (CLI `--shared`) keeps the ADR 0016 shared claim:
  another shared claim returns it.
- Reports and release stay open to anyone, as before: a person's
  "Finished elsewhere", a takeover report, or a release of an abandoned
  claim. A report's implicit claim is not exclusive: it ends at once.

### Stale, no leases

An open claim with no note or report for `STAGE_CLAIM_STALE_AFTER`
(Go duration, default `2h`) reads stale: `agentRun.staleAt` and
`agentRun.stale`, derived when the task is read and never stored. Lists
(MCP `list_tasks` rows, `stage task ls`), `stage task show`, the tree brief
(`(agent-run, stale)`) and the app (`stale · reported 3h ago` in the
waiting tone, with Release) show it. Stage never releases a claim on its
own: a person or agent decides. A claim whose task needs input (the
agent asked the user, [ADR 0016](0016-agent-run-tasks.md#agent-questions))
never reads stale: it waits on the user, not the agent.

### Surfaces

| Operation | HTTP | MCP | CLI |
| --- | --- | --- | --- |
| Ready work | `GET /api/tasks/ready?project=ID\|all&tree=ID&limit=N&brief=1` | `list_ready {project?, treeId?, limit?, briefs?}` | `stage next [--project P\|--all] [--tree ID] [--limit N]` |
| Take the next | `POST /api/tasks/claim-next {project?, treeId?, exclusive?}` | `claim_next` | `stage next --claim [--shared]` |
| A tree's ready members with briefs | `GET /api/tasks/ready?tree=ID&brief=1` | `list_ready {treeId, briefs: true}` | `stage tree next ID` |
| Claim | `POST /api/tasks/{id}/claim {exclusive?}` | `claim_task {exclusive?}` | `stage task claim ID [--shared]` |
| Create and claim | `POST /api/tasks {claim: true, exclusive?}` | `create_task {claim, exclusive?}` | `stage task add --claim [--shared]` |
| Readiness filter | `GET /api/tasks?readiness=ready\|blocked` | `list_tasks {readiness}` | `stage task ls --readiness` |

A ready brief (`brief=1`) is the claim brief's task block and accepted
handoffs, then how to claim it. MCP lists 67 tools. The changes ship in
API v9 ([API v9 changes](../api/changes.md#api-v9-changes)).

### Storage

Paired migration 0070 `exclusive_claims` adds
`agent_claims.exclusive` (default false: claims opened before it were
shared). Expand only.
[Storage](../storage.md#agent-run-tasks)

### Relationships

- [ADR 0024](0024-schedule-run-by.md): completes its out-of-scope item. A
  task a schedule run by agent spawns is a standalone backlog task run by
  agent, so it reads ready and lists in ready work for `claim_next`.
- [ADR 0016](0016-agent-run-tasks.md): amended. Claims are exclusive by
  default; its "Exclusive claims, or binding a claim to one session" is no
  longer out of scope. Leases, heartbeats and expiry stay out: the stale
  marker releases nothing.
- [ADR 0023](0023-run-by.md): amended. A standalone task's `runBy` now
  decides its readiness (run by agent reads ready); it still decides no
  launch.
- [ADR 0011](0011-agent-operation-parity.md): amended. The agent-run row
  adds `list_ready` and `claim_next`.
- [ADR 0007](0007-harness-boundary.md): respected. Stage scopes work by
  its own projects and trees; the session's project comes from Stage
  storage or the verified workspace evidence its context already uses.

## Consequences and risks

- A session that continues another session's claimed task must report it
  or release the claim first; `--shared` keeps the old behaviour for
  subagents in other sessions.
- An agent with no detectable session and no project gets
  `project_required` from `stage next`; it passes `--project` or `--all`.
- Standalone tasks run by agent now show in the Dashboard's Ready group.
- A stale marker can mislabel a long silent run; it is advice, and Release
  stays a person's or agent's choice.
- Rollback: the column is additive; a server without this change ignores
  it and treats every claim as shared.
