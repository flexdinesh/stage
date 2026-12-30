# ADR 0027: Agent-run work in the app

Accepted on 2026-12-04. Stage task #616 in tree #219 ("Agent-run
consolidation"). This ADR amends [ADR 0016](0016-agent-run-tasks.md)
(its app surfaces, the claim's `agentRun` and `agentInbox`) and
[ADR 0025](0025-ready-work-and-exclusive-claims.md) (how the app shows
ready work and stale claims). Claims, reports, readiness and the stale
marker stay as those ADRs have them.

**Amended on 2026-12-04 by [ADR 0028](0028-agent-surface.md):** the
pickup brief opens with how to reach Stage (CLI named for the agent's
machine, MCP runner profile, HTTP), adds the HTTP claim route and, unless
the task is completed, ends with how to work, ask and report once claimed.
[Current contract](../api/agent-run.md#agent-run-tasks)

**Amended on 2026-12-04 by [Who runs it](#who-runs-it):** the Run by
control and Hand to agent merge into one "Who runs it" choice on the tree
and task pages. Copy for agent copies a short prompt; a tree's defers to
the Stage skill's Run a tree section (coordinate where the harness can
start sessions, else solo). Full brief keeps the self-contained brief.
It supersedes [Hand to agent](#hand-to-agent) below.

## Context

Stage runs work two ways ([ADR 0023](0023-run-by.md)): it launches a
harness session and observes it, or an agent pulls the work through the
CLI, MCP or HTTP, runs it and reports back. The app treated the second as
an afterthought:

- Start was a primary action; handing work to an agent was a "Copy for
  agent" sentence, and a member of a tree run by Stage could be copied
  though its claim would be refused (`tree_run_by_stage`).
- The Dashboard's Ready group mixed work waiting for Start with work an
  agent takes, and counted both as needing the user. A stale claim was a
  marker on a Running row, and a stale tree member did not show at all.
- An agent-run row had no preview line: a launched session previews its
  latest reply (`lastWordPreview`), an agent's notes showed nowhere but
  the journal.
- Once the agent reported, the Session tab fell back to an empty harness
  session view, and the agent's own notes never showed on the Agent tab.

## Decision

### Hand to agent

"Hand to agent" replaces "Copy for agent" beside Start (task detail, the
tree side panel) and on the open tree header. It is offered on open work
an agent could take: backlog, failed, interrupted or cancelled, not
agent-run, not completed, not archived, not in a closed tree.

- **Run by agent where needed.** A standalone backlog task run by Stage
  switches to run by agent as the drawer opens: low stakes, and it then
  waits in Ready for pickup (Start still works). A backlog member of a
  tree run by Stage has no `runBy` of its own, so the drawer asks to
  switch the whole tree first, naming what that changes (Stage stops
  launching its members). Work that already ran is claimed as is (a
  takeover). A tree run by Stage asks the same.
- **Two copies.** The pickup text (the link and the claim, work, report
  loop) suits an agent with Stage's CLI or MCP. The full brief suits any
  harness: the task's pickup brief or the tree brief. The copies wait
  until the work is run by agent.

### Pickup brief

`GET /api/tasks/{id}?brief=1` adds `brief` to task detail (MCP `get_task
{brief: true}`, CLI `stage task show ID --brief`), as the tree brief does
for trees. It is the claim brief's task block and accepted handoffs, then
a `<stage-pickup task="N">` block whose claim line fits the task's state:
ready (the ready brief's line), waiting on needs, a member of a tree run by
Stage (switch the tree first), a standalone task run by Stage, a run that
ended (claim it to take it over), a held claim, done work (report it) or
completed work (reopen first). The text itself is the claim brief's
concern; making it self-contained for harnesses without the Stage skill
is task #615's.

### Dashboard and Tasks view

- **Ready for pickup** (`pickup`): ready backlog run by agent, and an open
  tree in its ready step run by agent. It sits last and, like Running,
  does not count toward "N need you": an agent takes it. Ready becomes
  **Ready to start**: ready work Stage would start. The Tasks view and
  its stat strip gain the same split.
- **Stale claims** (`stale`, Dashboard only): open claims quiet past
  their stale time, read live against the clock, each with Release. It is
  the one group where a tree member (in an open tree) gets its own row,
  and those rows leave Running. It counts toward "N need you". The Tasks
  view keeps a stale claim under Running with its marker.
- **Needs input** already holds an agent's question
  ([ADR 0016](0016-agent-run-tasks.md#agent-questions)); unchanged.

### Rows

`agentRun.lastNote` is `{preview, at}`: the latest task note since the
claim, from anyone, as one plain line of at most 240 characters (as
`lastWordPreview`), or null. An agent-run row that is not completed
previews it in every state, running included; other rows keep
`lastWordPreview`. MCP `list_tasks` rows carry it as `lastNote`; `stage
task show` prints a `last note` line. Derived on read: no schema change.

### Agent tab

The Session tab is the Agent view whenever `agentRun` is set for the
current attempt, open or ended by a report. It says why there is no
session, lists a **Timeline** of the agent's notes, its questions and
people's messages, and an **Evidence** panel: once completed, the
accepted result's branch, worktree and pull request; before that, where
the run stands. Message shows only while the claim is open.
`agentInbox.notes` lists the notes since the claim that are not a
person's and not a question note (at most 100, the newest), beside
`messages`.

Evidence a `complete: false` report names (branch, worktree, pull request)
is not stored today; storing it, and more evidence, is task #612's.

### Surfaces

| Operation | HTTP | MCP | CLI |
| --- | --- | --- | --- |
| Pickup brief | `GET /api/tasks/{id}?brief=1` | `get_task {brief: true}` | `stage task show ID --brief` |
| Latest note | Task `agentRun.lastNote` | `list_tasks` row `lastNote`, `get_task` | `stage task show` (`last note`) |
| Agent's notes | Task detail `agentInbox.notes` | `get_task` | `stage task show` (inbox) |

The changes are additive and ship in API v9. MCP still lists 67 tools.

## Considered and dropped

- **Reusing `lastWordPreview` for the latest note.** No new field, but it
  would change a field documented as the session's reply, and a taken-over
  session still has one.
- **Stale claims staying in Running.** A stale tree member would not
  show at all, and the user is the one who decides to Release.
- **Ready for pickup counting as needing the user.** It waits on an
  agent; counting it would make a quiet Dashboard read busy.
- **Hand to agent only at tree level for members.** A person working from
  a member's panel would have to find the tree first; the confirm names
  the tree-wide effect instead.

## Relationships

- [ADR 0016](0016-agent-run-tasks.md): amended. Copy for agent is
  replaced by Hand to agent; `agentRun` gains `lastNote` and
  `agentInbox` gains `notes`; the Agent view covers reported claims.
- [ADR 0025](0025-ready-work-and-exclusive-claims.md): amended. Ready
  work run by agent lists under Ready for pickup, stale claims under their
  own Dashboard group.
- [ADR 0026](0026-review-policy.md): unchanged. Work held for review
  stays in Awaiting review.
- [ADR 0007](0007-harness-boundary.md): respected. Stage shows what the
  agent reports and verifies none of it.

## Consequences and risks

- A standalone task handed to an agent stops being run by Stage without a
  confirm. Start still works, and the task form switches it back.
- The latest-note subquery runs per claimed task on every task read
  (`journal_entries` by task).
- The pickup brief's wording will change with task #615; the route and
  the app stay.

## Who runs it

Amends this ADR on 2026-12-04 (Stage task #639). Two controls expressed
one decision: the tree header's Run by switch (Stage | Agent) gave no hint
that Agent means "Stage launches nothing, brief an agent", and Hand to
agent read as a one-off action that quietly switched Run by.

- **One choice, one strip.** An open tree shows "Who runs it" under its
  header, the same before and after any member starts: a Stage | My agent
  switch, the chosen path's steps in one line (pointing at or focusing
  the other choice previews its steps) and its actions: Start ready for
  Stage (secondary, "Start ready myself", when an agent runs it), Copy
  for agent and Full brief for the agent, whose prompt sits in a one-line
  row that expands. How they differ opens a drawer comparing the two side
  by side, the current choice lit: how work starts, where it runs, how
  status resolves, completion under the review policy, next tasks,
  stalls, questions and handoff. A standalone backlog task shows the same
  strip (Start stays in the action row); work that ended without a result
  offers "An agent can take it over"; a member's panel says who runs its
  tree, with Copy for agent when an agent does and How they differ. The
  header's Run by and Hand to agent go; the task and schedule form set no
  run by (the new-tree drawer does).
- **Switching.** To agent applies at once: nothing launches. Back to Stage
  asks first when it would launch members (backlog, with needs all
  completed, a harness and no open claim), naming them, since the next
  reconcile launches them ([ADR 0023](0023-run-by.md)).
- **Copy for agent.** One click copies a short prompt. A task's is the
  pickup line. A tree's is "Run Stage tree #N (link) with the Stage
  skill: coordinate it, one new session per ready task, if your harness
  can start sessions; otherwise work its tasks yourself in order." The
  skill's Run a tree section carries the loop (dispatch, wait, review,
  failures, solo); the MCP instructions summarize it in one line. Full
  brief opens the self-contained brief for an agent without the skill.
- **Skill freshness.** `stage install --from` (every update path) rewrites
  existing Stage skill files it wrote ([install.md](../install.md#update)),
  so a new Run a tree section reaches agents on update.

Consequences: the tree pickup text no longer lists the claim loop itself;
an agent without the skill uses Full brief. No API change.

Amends this section on 2026-12-20 (Stage task #1116). The strip gave the
choice a small switch and a line of steps that only hover could compare,
and wrapped badly on phones. It is now a panel with two choices, each
saying what it does. The page's main action follows the choice (Start or
Start ready, or Copy for agent) and sits in the bottom action bar on
phones. The steps line and its hover preview go; How they differ,
switching and the prompts are unchanged.
