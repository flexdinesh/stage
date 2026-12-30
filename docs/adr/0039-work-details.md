# ADR 0039: Work details

Status: accepted (2026-12-28)

## Context

A finished task should say where its work went: which pull request, which
branch, which commit. Reports could already carry `prUrl`, `branch`,
`commit` and links, but agents rarely filled them: of 28 accepted results
sampled, all named a pull request or a merge in their prose and 3 set
`prUrl`. Reports also hold one pull request, land once, and say nothing
when a pull request merges later. The branch Stage did show was usually the
checkout the session started in (`main` in 16 of 19), not the branch
worked on.

## Decision

- **Work details** are a task's recorded pull requests (URL and state),
  branch, commit, worktree and labelled links. Every field is optional.
- They are the task's own, latest wins: one row per task, not one per
  attempt or report. An agent or a person may change them at any time, in
  any state, finished tasks included. A change moves no task state and
  never rewrites an accepted result.
- **Omitted keeps, empty clears.** Pull requests are added or updated by
  URL and links by label; `replace` makes each given list the whole list.
- **The agent reports the pull request's state** (`draft`, `open`,
  `merged`, `closed`, or none). Stage never asks a forge and shows the
  details as recorded. It runs no git for them ([ADR
  0007](0007-harness-boundary.md)).
- **Reports record them too.** Every final report, failed and held ones
  included, records the references it names. A report that leaves one out
  takes it from the task's details, so the accepted result and its handoff
  are complete.
- **Launch and claim instructions ask for them**: record as they appear,
  and before finishing check that each is still true. That check covers the
  details only, never tests or the work itself.
- **Shown on the task page and the tree side panel only.** Task lists stay
  as they are: they are dense enough. Search finds a task by its branch or
  pull request.
  Stats counts and lists the pull requests
  ([stats](../api/stats.md)), across tasks and read only.
- **Teams.** Everyone who sees the task reads the details, the branch
  included, and dependents get the branch in their handoff. This revises
  [ADR 0033](0033-teams-v1.md) for a branch someone recorded; the checkout
  a harness observes stays private. A worktree path is shown only to the
  account that recorded it, and links must be ones others can open.
- Tasks finished before this read their details from the newest published
  or accepted result. Nothing is guessed from a summary's text.

## Consequences

- A pull request's state can go stale: it is what was last recorded.
- Two writers may race; the last one wins per field.
- A checkout the harness reports is never shown as the task's branch in
  Work, so an unreported branch reads as not reported.
