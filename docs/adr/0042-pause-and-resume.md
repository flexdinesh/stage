# ADR 0042: Pause and resume

Status: accepted (2026-12-30), Stage task #1351

## Context

A run could be started and stopped, not held. Stop interrupted the agent and
left the task `interrupted`, which reads failed; the only way on was a new
session, or a message typed into the old one. A tree could not be held at
all: stopping its tasks one by one left the rest launching as needs were met.

Airflow, Buildkite, Argo Workflows and Temporal split the same two questions:
does running work finish or stop, and does anything new start.

## Decision

- **Pause replaces Stop.** A task pauses **after this turn** (the agent
  finishes what it is doing) or **now** (Stage interrupts it). Resume
  continues the same session. `POST /api/tasks/:id/stop`, `stop_task` and
  `stage task stop` stay, and mean pause now.
- **Pausing a tree starts nothing new.** Running tasks finish by default;
  the other choice pauses them too. Start and claim of a member are refused
  (`tree_paused`), by people and agents alike. Resume starts ready work again
  and continues the tasks the pause interrupted. A task paused on its own
  stays paused.
- **A Stage primitive.** Stage stores the pause and applies it. It asks a
  harness only for what every harness already declares: stop a session, and
  send it a message ([ADR 0007](0007-harness-boundary.md)). No adapter knows
  about pauses, so all of them pause and resume the same way.
- **On Stage's surfaces.** Pause and Resume are on the task and tree pages,
  their rows, the CLI and MCP. The Session tab has no pause and no Stop: it
  shows what the harness does.
- **A pause is not a state.** Execution state stays what the harness did
  (`done` or `interrupted`). `status` adds `paused` over it
  ([ADR 0030](0030-one-task-status.md)): closed, completed, paused, then the
  state. A requested pause leaves the status alone until the run stops for
  it.
- **Finishing beats pausing.** A task reported completed before its turn ends
  completes. A turn that ends without a report reads paused, not to review;
  it can still be completed.
- **One turn means one turn.** A message waiting in the harness's queue can
  start another turn as the paused one ends. Stage interrupts that turn.
- **Working again ends the pause.** A message to a paused session, or a turn
  started in the harness itself, resumes the task. A paused tree stays paused
  until someone resumes it.
- **Agents may do all of it**, for any task or tree they can see, including
  resuming what a person paused. Resume sends one fixed message
  (`Continue where you left off.`). It is the one exception to
  [ADR 0021](0021-agent-session-reads.md): an agent chooses
  whether the session continues, never what it is told. The agent
  instructions say which words mean which call.
- **Offline machines.** Pause now keeps the stop and sends it when the
  machine is back ([ADR 0041](0041-events-commands-and-many-servers.md)). The
  task reads running until its session stopped.

## Not included

- Pausing a project, a machine or everything.
- A pause that ends by itself at a time.
- Pausing work an agent claimed: Stage has no run to stop there
  (`not_running`). Its tree can be paused.

## Consequences

- `interrupted` now means a run ended from outside Stage, or by a machine
  owner stopping someone else's run.
- Tests that a pause holds need a live harness: a session that goes on after
  its turn is the failure that matters.
