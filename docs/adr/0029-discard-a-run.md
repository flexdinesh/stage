# ADR 0029: Discard a run

Accepted on 2026-12-04 (task 638). This ADR adds a person's way back to
backlog for work that ran, amends the takeover rule of
[ADR 0016](0016-agent-run-tasks.md#self-report) for sessions of earlier
attempts, and respects [ADR 0007](0007-harness-boundary.md): Stage stops
following a session and deletes, archives or names nothing in the harness.
[Current contract](../api/agent-run.md#post-apitasksiddiscard-run)

## Context

Stage keeps attempts: Start from failed, interrupted or cancelled begins
attempt N+1, and earlier attempts stay readable under Session attempts.
Work that finished (to review), runs or waits for input had no way back:

- A person who loses track of a run, or wants a better prompt, could only
  complete it, or duplicate it into a new task with another id, which
  drops its notes, tree position and dependents.
- Prompt and settings are editable only in backlog, so a rerun with a
  change needed a new task too.
- Moving a task back to backlog has side effects nobody would expect from
  "start over": a backlog member of a tree run by Stage whose needs are
  accepted relaunches within seconds, and in a tree run by agent it reads
  ready and notifies.
- A report from an earlier attempt's session took a newer attempt over and
  could complete it.

## Decision

### The move

- The State picker offers **backlog** for a task whose run can be
  discarded: done (not completed), failed, interrupted, cancelled, running
  or needs input, with no open claim. Its detail reads "discard this run",
  or "stop and discard this run" while it runs. Not offered: backlog (no
  run), launch unconfirmed (link or reconcile it), a claimed task (Release
  it), completed work (change its state back first).
- The confirm drawer says plainly what happens: the run is discarded, Stage
  stops following its session (the harness keeps it), the attempt stays
  readable, prompt and settings unlock, notes, tree position and dependents
  stay, a late report from that session is kept as a note, and nothing
  starts until the person presses Start. The prompt for the next run can be
  edited there; other settings through Edit afterwards.
- While the run is active the drawer offers **Stop the {harness} session**,
  on by default, when the harness declares stop. A failed stop changes
  nothing and offers "Discard without stopping". Unchecked, or with no stop,
  the session keeps running unwatched, and the drawer says it can still
  change files.

### Held until started

- The task is held while `run_discarded_at` is set: Stage launches none of
  it on its own (tree release), and it never reads ready (no Ready list, no
  ready notification, no tree Start ready). An unaccepted need still reads
  blocked.
- Any transition out of backlog clears the hold: Start (the person, or
  `start_task`), or an explicit claim.

### Unfollowed session

- The move clears the task's current session; the attempt keeps its
  recorded session, so it reads as a past attempt and the current Session
  shows none. Observations of a backlog task change nothing, as before.
- A report from a session recorded on the task that is not its current
  session (an earlier attempt, or the discarded one) is kept as a note,
  "Report from attempt N, which Stage no longer follows", and changes no
  state or claim. The response says `superseded`. This replaces the old
  takeover by such a session.

### Interfaces

- HTTP `POST /api/tasks/{id}/discard-run` `{attempt, stop, prompt?}`;
  `attempt` is the attempt the caller saw: a repeat for an attempt already
  discarded replays, another attempt is 409. MCP `discard_run` and CLI
  `stage task discard-run ID [--no-stop] [--prompt TEXT|-] [--attempt N]`
  ([ADR 0011](0011-agent-operation-parity.md) parity). A caller session
  that owns the task gets 403 `self_action_forbidden`: a session never
  discards its own run.
- The timeline records "run discarded by you; back to backlog", with
  "session stopped", "session left running" and "prompt edited" when they
  apply.

## Consequences and risks

- Rerunning is two steps (discard, then Start). The person chose this over
  a one-click Run again: backlog is the honest state between runs and
  unlocks editing.
- A session left running is unwatched and may still change files; the
  drawer says so.
- Migration 0073 adds `tasks.run_discarded_at` on both engines, expand
  only.
- MCP lists 69 tools.
