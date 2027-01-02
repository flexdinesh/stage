# ADR 0047: Stage installs and updates its agent skill

Status: accepted (2027-01-02), Stage task #1397. Amends
[ADR 0028](0028-agent-surface.md#guide-and-skill), where the skill was a copy
of the guide and Stage installed nothing for agents. Decision 8 is amended by
[ADR 0052](0052-shared-instructions.md).

## Context

Agents learned Stage from a 26 KB skill that the user installed with `npx
skills`. Nobody updated it: `npx skills update` is a command to remember on
every machine, and it reads the repository's `main`, not the version that
runs there. The instructions snippet still taught `stage task done` long after
the CLI dropped it.

Other tools solve this in three ways: files the tool writes and overwrites on
each update, a skill stamped with the release that ships it, or a small skill
that sends the agent to the CLI for the rest. The last one cannot go stale,
because the text comes from the binary that runs the commands.

## Decision

1. **The skill is small and points at the CLI.** It says when to use Stage and
   to run `stage guide`. It names no other command, so an old copy still works.
   `stage guide` prints the basics and a list of topics, `stage guide TOPIC`
   one of them. The guide and the MCP server instructions come from the same
   text (`agenttools/guide.go`).
2. **Stage installs it without asking.** Claude Code reads
   `~/.claude/skills/stage`. Codex, OpenCode and others share
   `~/.agents/skills/stage`. Stage writes a folder only once one of its agents
   is there, and looks again every minute.
3. **Stage overwrites only what it can prove unchanged.** The file holds a
   SHA-256 of the rest of itself. Any copy with a matching hash is Stage's,
   whichever version or tool wrote it, so one from `npx skills` is taken over.
   The hashes of the four skills published before this are in the code. Any
   other copy is the user's: Stage says so and leaves it. Replacing it is the
   user's action and keeps theirs as `SKILL.md.edited`.
4. **A removal sticks.** Removing the skill, in the app, with `stage skill
   remove` or by deleting the folder, keeps it away until someone installs it.
5. **Only the installed release writes.** A process manages the skill when its
   binary is the one in the install record and the versions match. A
   development build, a container or a server still running during an update
   writes nothing.
6. **Each machine does its own.** A worker keeps its machine's skill, reports it
   in `ready` and takes `worker.skill` to install or remove it. The main server
   does the same for its own machine.
7. **The skill is named after the CLI.** Stage Dev installs `stage-dev` next to
   `stage`.
8. **The rest stays the user's.** MCP and a note for the agent's own
   instructions are optional, and Stage writes neither. The note names no
   command. Since [ADR 0052](0052-shared-instructions.md), Stage writes the
   instructions file when its owner turns that on for the machine.

A test runs every command, flag and tool that the guide, skill and note name.

An edited or failed skill asks for the user on the machine's settings and under
Settings > Agents. It is not a reason for the machine to need attention, and it
sends no notification: agents work without it.

## Consequences

- Stage writes two files in folders it does not own. `stage uninstall` removes
  the ones nobody edited.
- `npx skills add flexdinesh/stage` still works, for agents Stage does not know
  and for one project. It installs the same file, and a test keeps it equal.
- An agent makes one extra call before its first command.
- A tool that keeps those folders read-only (a dotfile manager) makes the
  install fail with that reason. `stage skill remove` stops Stage trying.

## Considered and dropped

- **The full guide in the skill.** Loads 26 KB into every session that touches
  Stage, and is wrong until the next update.
- **A skill per topic.** Each one's description is in every session, and agents
  have to pick.
- **Asking before the install.** A question on every machine for a file that
  does nothing until the user asks for Stage.
- **Writing the instructions file.** It is the user's own text, and the skill's
  description already tells agents when to load it. ADR 0052 writes the
  person's own shared text there, and nothing about Stage.
- **A Claude Code plugin.** One agent, a marketplace to keep, and its own update
  schedule.
