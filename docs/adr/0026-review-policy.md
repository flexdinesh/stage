# ADR 0026: Review policy for reported work

Accepted on 2026-12-04. This ADR amends [Report](0016-agent-run-tasks.md#report)
and [One way to finish](0016-agent-run-tasks.md#one-way-to-finish) of
[ADR 0016](0016-agent-run-tasks.md): a done report completes a task only
when its review policy allows it. It also gates inferred completion
([execution](../execution.md#closures-and-inferred-completion)).
[Current contract](../api/agent-run.md#review-policy)

## Context

Stage decided who finishes work by who may call complete. ADR 0011 refused
complete on an agent's own task; ADR 0016 let a report complete agent-run
work; its One way to finish amendment made the report the one agent verb
and dropped the self-action guard. Each step answered "may this caller
complete?", never "does this work need a person to look at it first?". A
person who wanted to check results before dependents ran had only
`complete: false`, which the agent chooses, not the person. A
Stage-launched session whose connection auto-completes on closure had no
such choice at all.

## Decision

### The setting

- `review` on a tree: `optional` (default) or `required`.
- `review` on a task: `optional`, `required` or null (inherit the tree's).
  A standalone task reads `optional` unless set. `effectiveReview` is the
  task's, else its tree's, else `optional`.
- No project-level default: trees carry shared policy, as run by does
  ([ADR 0023](0023-run-by.md)).
- Editable in any task state and any tree status. It decides at the moment
  of a report or an inferred completion, so a person can require review on
  work already running.

### What it gates

- **Agent reports.** With review required, an agent's done report records
  its note and the event `reported done by agent; review required`, ends
  the claim and leaves the task done, whatever `complete` says. The result
  has `reviewRequired: true` and a `message`. With review optional, the
  report completes as before (`complete: false` still leaves it done).
- **Who is an agent.** A report is an agent's when its actor is an agent
  principal (MCP, an agent credential) or it names a caller session. In
  personal mode the CLI and plain HTTP read as a person, so the caller
  session is what marks a report from a harness session. A person's report
  names no caller session (the app's "Finished elsewhere"): it is the
  review and completes the task.
- A self-report ([ADR 0016](0016-agent-run-tasks.md#self-report)) names
  the task's own session, so review holds it too; Stage keeps following
  that session, and its later closure does not complete the task.
- **Inferred completion.** A closed session on an auto-complete connection
  completes a done task only when its review is optional.
- A person completing in the app is unchanged.

### Surfaces

| Operation | HTTP | MCP | CLI |
| --- | --- | --- | --- |
| Tree review | `POST /api/trees`, `PATCH /api/trees/{id}` `review` | `create_tree`, `update_tree` `review` | `stage tree new\|edit --review` |
| Task review | `POST /api/tasks`, `PATCH /api/tasks/{id}` `review` (null inherits) | `create_task`, `update_task` `review` (`inherit` = null) | `stage task add\|edit --review` |
| Held report | `POST /api/tasks/{id}/report` returns `reviewRequired`, `message` | `report_task` result | `stage task done` prints it |

Task JSON gains `review` and `effectiveReview`, Tree JSON `review`. The
claim brief, tree brief and launch journal block of a task whose review is
required say so. The app shows the setting on the tree header, the tree
side panel, the task form and task detail, keeps the "to review" chip and
Dashboard "Awaiting review" group, and marks held rows "review required".
Additive; the API version stays 9.

### Storage

Paired migration 0071 `review_policy`: `task_trees.review` (not null,
default `optional`) and nullable `tasks.review`, both checked. Expand only:
existing trees read optional, which is today's behavior.
[Storage](../storage.md#review-policy)

## Considered and dropped

- **A project-level default.** Trees already carry shared policy; a third
  level adds inheritance to explain before anyone asks for it.
- **Holding every report, a person's included.** A person reporting work
  finished elsewhere is the review; holding it would need a second click
  for nothing.
- **Agent principal only.** In personal mode an agent on the CLI reads as
  a person and would bypass the policy.
- **Backlog-only edits**, like run by. Review matters most once work
  is running.
- **No per-task override**, like run by. Run by is how a tree is driven,
  one answer for all members; review is about each piece of work, and one
  risky member of a trusted tree is the common case. A member's null
  inherits the tree's.
- **A new notification for held work.** The "to review" chip, the
  Dashboard group and the marker show it; agent-run attention belongs to
  the app work on agent-run tasks.

## Consequences and risks

- With review required, dependents wait for a person, as with any done
  task that is not completed.
- A report from a harness session in personal mode counts as an agent's
  even when a person typed it in that session's terminal; the app's
  "Finished elsewhere" or Complete is the person's path.
- Changing review to optional does not complete held work by itself; a
  later report, or an observation of a closed session not yet decided,
  can.
- Schedules carry no review: spawned tasks are standalone and read
  optional.
