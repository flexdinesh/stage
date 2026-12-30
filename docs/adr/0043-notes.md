# ADR 0043: Notes

Status: accepted (2026-12-31), Stage task #1354. Supersedes [ADR 0037](0037-goals.md).

## Context

Goals ([ADR 0037](0037-goals.md)) were a title, a note and one level of
checklist items, each its own record. In use they held two things: ideas to
come back to, and lists agents write of the steps only a person can do for a
task to be complete. Neither is a goal. The steps need detail (where to click,
which command, how to tell it worked) that a one-line item cannot hold, and
the task they belong to was only a link in the text.

"Notes" was also the name of the task and tree journal, a different thing: an
append-only record of what happened.

## Decision

A **note** is a title and a markdown text, with an optional project and an
optional task. It replaces goals everywhere.

- **The checklist is in the text.** A `- [ ] step` line is an item. The server
  numbers items from the text, and the app, CLI and agents tick them by that
  number. Lines under an item are its detail. There are no item records.
- **No execution.** A note has no harness, session or state. It is never ready,
  claimable or launched, and sends no notification.
- **Steps for a task.** A note linked to a task shows on it. Its open items show
  on the Dashboard under Needs input as "Steps for you". They never hold the
  task back: it completes with items open, and finishing them finishes nothing.
- **Archive, not done.** An archived note leaves the default list and keeps its
  text. With every item ticked the app offers to archive and never does it.
- **People and agents edit the same text.** Agents replace exact passages or
  append, so they need not resend the text. Replacing the whole text needs the
  revision it was read at, and a stale one is refused (409 `note_changed`). The
  app saves only on Save and offers to keep yours or load theirs on a conflict.
- **When agents write one.** The guide asks agents to create a note unasked only
  for manual steps of the task they work, and to edit, archive or delete a
  person's note only when asked. It is guidance: goals refused an agent's change
  to a person's tick (403), but in one shared text there is no line to defend.
- **The journal is called the journal.** Its panel and tab say Journal,
  `append_journal` replaces `append_note` and `stage task|tree journal` replaces
  `notes`. The old tool and command names keep working, unlisted, because
  agents and installed instructions know them.
- **Goals become notes.** Migration 0104 copies each goal to a note with its
  id: its note, then its items as a checklist. A done goal is archived. Goal
  links open the note. The goal routes, tools and commands have no aliases.

Left out: version history, folders, tags, attachments, due dates, manual
order, autosave and editing together live.

## Consequences

An agent can hand over real instructions, and the person ticks them where they
work: on the task, the Dashboard or the note. Item numbers shift when lines are
added, so a tick made from an old reading is refused, not misplaced, when it
names its revision. An overwritten text is not recoverable.

Two people editing one note at once get a conflict, not a merge.
