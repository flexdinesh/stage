# ADR 0044: Machines pages and sessions started outside Stage

Status: accepted (2026-12-31), Stage task #1355. Amends
[ADR 0038](0038-machine-load.md) (it left out a Machines page and a weekly
view) and [ADR 0022](0022-claim-replaces-adoption.md) (it removed every way
to list a harness's sessions).

## Context

Machines lived in Settings > Connections, each a folding panel with its
harness connections inside and its load in a drawer behind them. The page
answered "is this connection set up?". People ask about the machine: is it
on, is it full, what is it doing, when does it have time.

What a machine is doing is also more than Stage's runs. A machine at 90% cpu
with nothing from Stage on it reads as a mistake while a person's own
sessions run there.

## Decision

1. **The machine is the primitive.** `/machines` lists them and
   `/machines/:id` is one, with Overview, Harnesses and Settings. A
   connection is one thing a machine offers. Settings keeps what is Stage's
   or this device's.
2. **The work comes first in the navigation.** Dashboard, Tasks, Trees and
   Schedules always show; Machines, Snippets, Notes and Stats sit under
   More, folded until opened on that device. More carries a mark while a
   machine needs attention, so folding hides nothing that asks for a person.
3. **Harnesses list their active sessions, if they can.** The operation
   `sessionList` and the trait `SessionLister` return the active top-level
   sessions of a connection: id, title, folder, times, links and whether it
   waits for its user. No messages. A harness that cannot declares why, and
   the page repeats it ([ADR 0008](0008-harness-foundation.md#p2)).
4. **Read when looked at.** `GET /api/machines/{id}/sessions` asks the
   machine's harnesses, drops the sessions a task owns and returns the rest
   with one source per connection. Nothing is stored, followed, notified or
   counted elsewhere. Stage links to the session; it cannot stop it, answer
   it or turn it into a task.
5. **Off until asked.** Active now shows Stage's runs. A `Stage | All`
   switch, remembered on the device, adds the others under their own
   heading, so nobody mistakes one for the other.
6. **People only.** No MCP tool or CLI command. On a shared server only the
   machine's owner sees them: they are the owner's own work.

| Harness | `sessionList` |
| --- | --- |
| OpenCode | Sessions running or waiting for an answer |
| T3 | Threads with a run in progress. Its list has neither the worktree nor open questions, so the folder is the project's and a waiting thread reads as working |
| Claude Code, Codex | Unavailable: neither reports sessions Stage did not start |

## Left out

A switch that stops new Auto tasks on a machine (a run limit is the nearest
today), following or adopting an outside session, and figures per process,
for network or for GPU.

## Consequences

A worker lists its sessions once it runs this version; until then its
source says to update it. A session list is as slow as the slowest harness
on the machine, bounded by one worker call, so the page shows Stage's runs
first and never waits for it.
