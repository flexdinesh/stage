# ADR 0040: Auto machine and capacity

Status: accepted (2026-12-28)

## Context

Stage runs work on several machines ([ADR 0002](0002-machines-and-workers.md))
and knows how loaded each one is ([ADR 0038](0038-machine-load.md)), but
every task names one machine when it is planned. An agent that plans a tree
could not see which machines have the project, or how busy they are, and
often did not know there was more than one. Batch systems (Slurm,
Kubernetes, Nomad, Buildkite) split this the same way: a read of what each
node can take, and an optional rule that picks one at start.

## Decision

- **Opt in.** A task runs on the machine chosen for it, as before. **Auto**
  is a choice a person makes in the machine box, or an agent makes when the
  user asks for it. Nothing defaults to it.
- **Auto picks the machine, nothing else.** The harness, model, options and
  project stay the task's. The task keeps a connection and workspace, which
  give those, and is `autoMachine` beside them.
- **Picked at start.** Stage takes an online machine that runs the harness,
  has one workspace of the project the task can start in, and accepts its
  model and options. Not busy comes first, then the fewest runs. The task is
  then on that machine for good: started work never moves.
- **Busy** means at the machine's run limit, or load level `busy` or
  `overloaded`. One word and one rule for people, agents and Auto.
  `unknown` load is not busy: an older worker still takes work.
- **Run limit.** Per machine, optional, no limit by default. Every run there
  counts, but only Auto starts wait for it: work placed on a machine by hand
  is the owner's decision.
- **All busy: wait.** Stage's own start of an Auto task waits, says which
  machines are busy and why (`launchBlock` `machines_busy`), and tries again
  when a run ends, a limit changes, and every 10 seconds. Picks are made one
  at a time per server, so parallel starts never pass a limit.
- **A person can always start.** Start is never refused for a busy machine.
  The app asks first, for pinned tasks too, and an Auto task goes to the
  machine with the fewest runs. Start ready asks once.
- **Capacity is a read** (`GET /api/capacity`, `stage capacity`, MCP
  `get_capacity`): each machine's OS, runs, limit, busy with why, harness
  connections and projects, or, for a project, the workspaces to create
  tasks with. Any machine can ask, a worker included.
- **Agents are told.** The launch text, `get_context` and the guide say when
  more than one machine can run the project. Agents may start and place
  unstarted Auto tasks as capacity changes. They leave pinned tasks where
  they are and never move started work.
- **Teams.** Someone who reaches a machine through a connection sees that it
  is busy, not its numbers. Launch text and block reasons on a shared server
  name no machines.

## Left out

Requirements such as "needs macOS" on a task: an agent reads the OS and
places the task itself. Weights, reservations, moving running work, queues
per machine, and Auto for schedules.

## Consequences

- Thresholds that were only warnings now hold back Auto starts. A wrong one
  delays such a task until someone presses Start.
- An Auto task waits on its own connection's release runner. If that
  connection is retired, Stage does not start the task until it is given
  another one.
- Sibling tasks may run on different checkouts, so work passes between them
  as pushed branches ([handoff](../execution.md)).
