# ADR 0038. Machine load

Accepted on 2026-12-28. [ADR 0044](0044-machines-pages.md) adds the Machines
pages and the week.

## Context

Stage starts work on one machine or many. Nothing said whether a machine had
room for more: a launch onto a machine out of memory looks like a slow or
broken harness. People want to see it, on workers and on an install with no
workers (the desktop app's server included). Later, Stage should be able to
start work only on a machine with room.

## Decision

Every machine is sampled every 15 seconds and the main server gives it one
**level**. Everything reads that level: the app, `stage machine ls`, MCP
`list_machines`, and a later launch rule.

| Level | Means |
| --- | --- |
| `ok` | Room for work |
| `busy` | Full, but keeping up |
| `overloaded` | Work is stalling, or memory or disk is nearly gone |
| `unknown` | No current reading: `offline`, `collecting` or `unsupported`. Never read as room |

- **Sampling.** The server samples its own machine. A worker sends its
  sample in the heartbeat it already posts. The channel protocol is
  unchanged: an older server ignores the body, and an older worker sends
  none and reads `unsupported`.
- **The server judges.** Workers send numbers, never a level, so changing a
  threshold needs no worker update. The server's clock stamps samples.
- **Per resource, worst wins.** Each reason carries its resource, level,
  words and start time.

| | `busy` | `overloaded` |
| --- | --- | --- |
| CPU | 90% used | and load per core at 2, or a container held by its CPU limit 40% of the time |
| Memory | available under 15% or 6 GiB, whichever is less; 5% of time stalled; macOS pressure `warn` | under 5% or 2 GiB; 10% stalled; macOS `critical` |
| Disk | free under 10% or 10 GiB, whichever is less | under 2% or 2 GiB |

- **A minute to move.** A level changes once the whole last minute agrees,
  in both directions, so a compile spike says nothing. A reading older than
  45 seconds, the channel's silence timeout, is `unknown`.
- **Linux** reads `/proc`, with the cgroup v2 CPU and memory limits when the
  process has them, so a container is judged by its own limits. **macOS**
  reads `ps` and sysctls. Other systems are `unsupported`.
- **A week, by the minute.** *Changed on 2026-12-29; before, an hour in
  memory.* History shows when a machine is busy and when it has time for more,
  so it has to outlive the restart every update brings. The server adds
  readings up by the minute, stores them every 5 minutes and at shutdown, and
  deletes them after 7 days ([storage](../storage.md#machine-load)). The app
  groups them: two hours for a week, half hours for a day, minutes for an hour. The last hour of
  single readings stays in memory for the level.
- **Color by use, not level.** A machine that never lacks room is `ok` all
  day, so levels alone would paint every hour alike. Charts color how much is
  used: medium, high and full start at 50, 80 and 90% for CPU and at 70, 85
  and 95% for memory, which sits high on a healthy machine. A full bar is not
  a warning; the level is.
- **Warn only.** No launch is refused, delayed or moved, and nothing is
  pushed. The app shows each machine's load under Machines, marks
  busy and overloaded machines in the connection picker, and puts an alert
  on the Dashboard for an overloaded one.
- **Teams.** Someone who reaches a machine only through a connection sees
  its level, not its numbers. The count of active runs is the owner's.

## Later: start only where there is room

Built for tasks set to Auto by [ADR 0040](0040-auto-machine.md): `busy` and
`overloaded` machines take none until they recover. `unknown` does not hold
work back. Work placed on a machine by hand still always starts.

## Left out

More than a week of history, per-process figures, network and GPU, thresholds as
settings, and notifications.

## Consequences

The level is about the machine, whatever is using it, not about Stage's
work. Thresholds are fixed and will be wrong for some machines. Since only
warnings depend on them, a wrong one costs attention, not work. A launch
rule would need them to be right, or adjustable.
