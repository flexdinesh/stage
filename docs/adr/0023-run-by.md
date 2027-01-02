# ADR 0023: Run by Stage or agent

Accepted on 2026-12-04. Stage task #607 in tree #219 ("Agent-run
consolidation"). This ADR supersedes the [Tree claim](0016-agent-run-tasks.md#tree-claim)
section and the auto tree gate of [ADR 0016](0016-agent-run-tasks.md),
and amends the agent-run row of
[ADR 0011](0011-agent-operation-parity.md#decision). Task claims, reports
and releases stay as ADR 0016 has them.

**Amended on 2026-12-04 by [ADR 0024](0024-schedule-run-by.md):**
schedules have `runBy` too. Each fire of a schedule run by agent spawns a
backlog task run by agent and launches nothing; spawned tasks are no
longer always run by Stage.

**Amended on 2026-12-04 by [ADR 0025](0025-ready-work-and-exclusive-claims.md):**
a standalone backlog task run by agent now reads `ready` (it still
decides no launch), and agents pull ready work run by agent with
`list_ready` and `claim_next`.
[Current contract](../reference/tree.md#tree-rules)

## Context

Three overlapping concepts decided whether Stage launched a tree's
members on its own:

- **Auto start mode.** Roots waited for a start; other members launched
  once their needs were completed.
- **Manual start mode.** Members whose needs were completed read ready and
  notified; a person started them. Each task could override its tree's
  mode.
- **Tree agent claim** ([ADR 0016](0016-agent-run-tasks.md#tree-claim)).
  `claim_tree` stopped automatic launches until `release_tree`; members
  read ready as if manual. A backlog member with needs in an unclaimed
  auto tree refused a task claim (`tree_claim_required`).

Manual and a claimed tree behaved the same, a claim was a runtime toggle
rather than a planning choice, and a per-task override let one member of
an auto tree wait while its siblings launched. Stage is moving to one
model: a task or tree is run either by Stage (it launches a harness
session and observes it) or by an agent (any harness pulls the work
through the CLI, MCP or HTTP, runs it and reports back).

## Decision

### One setting

`runBy` is `stage` or `agent`, chosen when planning.

- **Trees** have `runBy` (default `stage`). Every member follows its tree;
  there are no per-task overrides.
- **Standalone tasks** have their own `runBy` (default `stage`). A task
  that joins a tree follows the tree; a task that leaves one (remove,
  splice, dissolve) takes the tree's value as its own. `runBy` on the
  create or update of a task in a tree is 400: set it on the tree.
- **Run by Stage** is the old auto: roots wait for a start, other members
  launch once their needs are completed in Stage.
- **Run by agent** is the old claimed tree: Stage launches nothing on its
  own. A member whose needs are completed reads `ready`, with the
  readiness episode and `ready` notification. A person can still Start
  one, and Start ready still works.
- A member with no harness connection
  ([ADR 0019](0019-tasks-without-a-connection.md)) reads `ready` once its
  needs are completed whoever runs its tree: Stage cannot launch it.
- Switching a tree back to Stage launches members whose needs are
  completed on the next reconcile. Member claims stay open. `runBy`
  changes only while the tree is open, and the tree journal records it
  (`tree_config_changed`, `run by: stage -> agent`).
- A standalone task's `runBy` is stored and shown only in this change. It
  changes no launch or readiness; pulling ready standalone work is a
  separate task (#610, [ADR 0025](0025-ready-work-and-exclusive-claims.md):
  run by agent, it reads ready).

### Claim gate

`claim_task` on any `backlog` member of a tree run by Stage, roots
included, is 409 `tree_run_by_stage`, with the instruction to switch the
tree to run by agent first (`update_tree {id, runBy: "agent"}`, `stage
tree edit ID --run-by agent`). Stage starts that tree's members itself, so
a claim beside it would race its launches. Claims that take over a
launched attempt (failed, interrupted, cancelled, running, needs input)
and reports (implicit takeover) are unchanged. Standalone tasks are
claimable whatever their `runBy`. `agent_claims.via_tree` records a claim
made while the task's tree was run by agent.

### What goes

- Start modes `auto` and `manual`, Task `startMode` and
  `effectiveStartMode`, Tree `startMode`, completion preview dependents'
  `startMode` (now `runBy`).
- Tree claims: `POST /api/trees/{id}/claim` and `/release` (404), MCP
  `claim_tree` and `release_tree`, CLI `stage tree claim|release`, Tree
  JSON `agentRun`, the tree's Agent-run strip in the app.
- 409 `tree_claim_required`, replaced by `tree_run_by_stage`.
- `--start-mode` on the CLI, replaced by `--run-by stage|agent` on `tree
  new|edit` and `task add|edit`.

### Briefs and guidance

The tree brief heads `Tree #N title (run by X, status Y).` and then says
either that Stage launches none of its members on its own, or that Stage
launches members once their needs are completed and how to switch the
tree to run by agent. The launch journal block's attended-session line no
longer names a start mode. The agent guide and the Stage skill tell agents
to choose `runBy` when planning and to switch a tree before claiming its
members.

### App

The tree header carries a Run by control (Stage | Agent) in place of
Auto | Manual, and the tree meta line names it. The new-tree drawer asks
the same. A member's panel shows its tree's value; the task form and the
task panel set a standalone task's. Task rows mark only tasks run by
agent, since Stage is the default.

### API

The API version stays 9: breaking changes in this coordinated series ship
as v9 ([API v9 changes](../api/changes.md#api-v9-changes)). MCP lists 65 tools.

### Storage

Paired migration 0065 `run_by` expands: it adds `task_trees.run_by` and
`tasks.run_by` (text, default `stage`, checked `stage` or `agent`) and
backfills them in SQL, as 0035 and 0060 converted data. Nothing launches
after the upgrade that would not have launched before:

- A tree becomes `agent` when its start mode was `manual`, it had an open
  tree agent claim, or it is open with a member overridden to `manual`
  that is neither completed nor archived (the manual override wins).
- A task's own `run_by` becomes `agent` when its start mode was `manual`.

Paired migration 0066 `drop_start_mode` contracts: it drops
`tasks.start_mode`, `task_trees.start_mode` and `tree_agent_claims`. Tree
journal rows that name a start mode stay as history.
[Storage](../storage.md#run-by)

### Relationships

- [ADR 0016](0016-agent-run-tasks.md): amended. Its Tree claim section,
  auto tree gate and tree claim surfaces are superseded here; task claims,
  reports, releases, takeover, the tree brief and self-completion stay.
- [ADR 0011](0011-agent-operation-parity.md): amended. The agent-run row
  lists `update_tree {runBy}` in place of `claim_tree` and
  `release_tree`.
- [ADR 0018](0018-remove-tree-steering.md): unchanged. An agent that runs
  a tree sets it to run by agent, where it used to claim it.
- [ADR 0007](0007-harness-boundary.md): respected. `runBy` decides only
  whether Stage launches; the harness still owns the sessions it starts.

## Consequences and risks

- An upgrade can make some members of an auto tree agent-run (the tree
  had one unfinished manual override): they stop launching on their own
  and read ready instead. A person switches the tree back to Stage if
  that was not wanted.
- An auto member overridden in a manual tree waits now too: the tree is
  run by agent.
- Breaking v9 fields (`startMode`, `effectiveStartMode`, Tree `agentRun`)
  and removed routes and tools: clients and agents built on them must
  move to `runBy`.
- A forgotten switch to agent stops a tree's automatic starts, as a
  forgotten tree claim did. The tree header shows it and switches it
  back.
- Rollback is not possible: migrations roll forward only, and
  `tree_agent_claims` history is gone.
