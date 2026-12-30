# ADR 0037. Goals

Accepted on 2026-12-27. Superseded by [ADR 0043](0043-notes.md): goals became
notes.

## Context

Tasks, trees and schedules are work a harness or an agent runs. They need a
prompt, carry states and are finished by accepting a result. People also
keep a list of larger things they want done ("checkout verified live") that
no single session delivers and that only they can call finished. Putting
those in the backlog mixes them with runnable work, and agents may claim
them.

## Decision

A **goal** is something a person wants done, ticked by hand. It has a title,
an optional note, an optional project and one level of checklist items, each
a title and a tick. A goal with items is the group; there is no other
grouping.

- **No execution.** A goal has no harness, model, session, machine or
  state. It is never ready, claimable or launched, sends no notification and
  stays off the Dashboard.
- **Nothing finishes by itself.** When every item is ticked the app offers
  to finish the goal. Finishing a goal leaves its items as they are. A done
  goal accepts no change until it is reopened.
- **People and agents manage goals** through the app, CLI, MCP and HTTP,
  like the other primitives. A tick records who made it, a person or an
  agent. An agent cannot untick, rename or delete what a person ticked. An
  agent touches goals when the user asks, not as a record of its own work.
- **The CLI says when an agent runs it.** A personal server has no
  credentials to tell a person's command from an agent's. For goal writes
  the CLI sends the agent's transport header when it runs in an agent's
  session, detected as for harness actions.
- **Teams.** A goal is Team or Private like other work, and moves with its
  project when projects merge.

Left out: due dates, priorities, statuses, a board, nested items, manual
order, and links from a goal to tasks or trees. A pasted Stage link in a
title or note shows as a chip.

## Consequences

The backlog stays runnable work. Progress on a goal is only as true as its
ticks, since no task result feeds it. Linking work to goals can be added
later without changing what a goal is.

An agent that hides its session variables looks like a person on a personal
server, so there the rule guards against mistakes, not against intent.
