# ADR 0052: Shared instructions and skills

Status: accepted (2027-01-02). Shared instructions are built, Stage task #1415,
and the server side of shared skills, Stage task #1417. Amends
[ADR 0047](0047-agent-skill.md) decision 8: Stage writes an agent's
instructions file, but only on a machine where its owner turned that on.

## Context

People keep the same instructions for every coding agent and every machine, in
`~/.claude/CLAUDE.md`, `~/.codex/AGENTS.md` and `~/.config/opencode/AGENTS.md`,
and copy each change by hand. The same goes for the skills they use. Stage
already reaches every machine, so it can carry both.

These files are the person's own work. The feature is only worth having if
turning it on can never lose one.

## Decision: who and where

1. **One text per person**, in Markdown, for all their agents, with an optional
   extra text per machine added at its end. Each is at most 64 KiB. A save names
   the revision it read, as notes do ([ADR 0043](0043-notes.md)).
2. **A machine uses its owner's text**, and only its owner sees or changes how.
   It is off until they turn it on. Another owner, or removing the machine, turns
   it off.
3. **Only people change any of this.** Agents get no route, MCP tool or command,
   not even to read it: what steers every agent is not for one agent to write.
4. **One way, from Stage to the machine.** Stage never reads a file back into the
   text. A person can start the text from a file a machine has.

## Decision: files

5. **A file is the person's until Stage can prove it wrote it.** Stage writes
   where there is no file or an empty one. A file that already holds the same
   text is taken over. Every other file, and every link, stays and reads `own`.
   The proof is a record in Stage's data folder on that machine: the path, the
   SHA-256 of what Stage wrote, and where the original is. The file itself
   carries no marker, since every line of it is read by an agent.
6. **Using the shared text instead is an action per file.** The original moves to
   `<name>.before-stage`, then `-2` and so on. A backup is never overwritten. A
   link moves as a link and its target stays as it is.
7. **Changes on the machine win.** A file someone changed reads `edited` and is
   left alone, and a deleted one stays away, until the person asks for the
   shared text again.
8. **Turning it off puts everything back.** Stage removes the file when it is
   exactly what Stage wrote, and the original returns to its name. Otherwise both
   stay, and Stage says so. `stage uninstall`, `stage worker leave` and removing
   the machine do the same.
9. **A stop halfway loses nothing.** Stage saves what it is about to do, writes
   to a temporary file and renames. The original is always under one of its two
   names, and the next look finishes or undoes the step. A lost record is rebuilt
   from the text and the backup beside it.
10. **Each data folder has its own record**, not each installation
    ([ADR 0047](0047-agent-skill.md) decision 5). A development server on the
    same machine knows nothing of files the installed one wrote, and sees them
    as the person's.

## Decision: delivery

11. **The whole wanted state, every time.** `worker.agent_files` carries the
    finished text, and the answer says how each file is. The worker reports the
    same in `ready` with a digest of what it answers, so the main server sends
    only what a machine does not have: on a change, when a worker connects, and
    every minute. A machine that was away needs only the latest.
12. **The main server's own machine runs the same code.**
13. **Skills are one more field** in that message and its answer.

## Decision: skills

14. **Skills come from public GitHub repositories only**, pinned to a commit. Stage
    asks three GitHub hosts, also after a redirect, and sends no credentials. Each
    person has one library, and a name is in it once. `stage` and `stage-dev` stay
    the names of Stage's own skill ([ADR 0047](0047-agent-skill.md)), which this
    does not change.
15. **Stage keeps the bytes** and sends them to each machine. A machine never
    downloads a skill itself. It gets names and hashes, and asks for the files of
    a hash it does not have.
16. **An update is applied only after the person reviewed the difference.** Stage
    looks for updates only when asked. Applying names both commits that were
    compared: the new one is applied even if the branch moved on, and refused if
    the library did.
17. **A skill goes on a machine only when its owner chose it there.**
18. **A folder Stage did not write is never overwritten silently.** It reads `own`,
    also when it holds the same files. Using the shared skill there is an action
    per folder.
19. **A download is untrusted.** It is read as a stream and never unpacked on the
    server. Size, number of files, path length and time are bounded. Paths that
    leave the folder, links, devices and names that clash on a disk that ignores
    case are refused. Only the executable bit is kept. Stage never runs anything
    of a skill.
20. **Only the files Stage wrote count.** A folder is as Stage wrote it while each
    of them is unchanged, whatever else is in it. Agents and systems leave caches
    and the like, and a list of their names would never be complete. Added files
    move along with an update and are never deleted. When an update has a file of
    that name, the folder reads `edited`. What they leave in a folder without a
    `SKILL.md` and without Stage's files is no skill of the person's: a skill is
    written into it the same way, and reads `own` only when a name clashes.
21. **The person's own folder moves into Stage's data folder** (`own-skills/`), not
    beside its old place, where agents would read it as another skill. It comes
    back when the shared skill goes.
22. **A folder deleted on the machine stays away** until the skill is added to the
    machine again. Each time it is added counts up, so a machine that was away can
    tell.

## Consequences

- While it is on, `AGENTS.override.md` still hides `~/.codex/AGENTS.md` from
  Codex. Stage reports it and leaves it.
- T3 Code needs nothing of its own: it runs agents that read these files.
- A repository's own `CLAUDE.md` or `AGENTS.md` is not touched and still adds to
  the shared text.
- The text leaves the main server for every machine that uses it. It is no place
  for passwords or tokens.
- An agent follows a skill and may run its scripts. Stage shows where it is from
  and what changes, and the person decides to trust it.
- A skill that is renamed or moved in its repository has no updates. The person
  adds the new one.
- A skills folder on another disk than Stage's data folder can't make way for a
  shared skill. Stage says so and leaves it.

## Considered and dropped

- **A marked block inside the person's file.** It mixes two authors in one file,
  and every later edit has to be told apart.
- **A link to one file Stage owns.** Editors and dotfile managers replace links,
  and an edit would change the text for every agent unseen.
- **Syncing edits back.** Two machines edited at once would need merging, and an
  agent could change the instructions of every other one.
- **Turning it on for new machines.** Nothing but the Stage skill happens on a
  new machine by itself.
- **Updating skills by themselves.** Whoever can push to the branch would then
  steer every agent of the person.
