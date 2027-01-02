# Architecture decision records

An ADR records one decision about how Stage is built: the context, what was decided, and what it costs. Each keeps its number. A later ADR can amend or supersede an earlier one, and the earlier one usually links to it, so follow those links before relying on an old record. For how Stage works today, read the [docs](../README.md).

A bare `#NNN` in the docs, code comments and these records is a maintainer's Stage task number, not an issue or pull request in this repository. Where the text says tree, journal or PR, it is that instead. These numbers have no public page, and numbers in worked examples are made up.

## Index

- [0001](0001-desktop-shell.md): Desktop shell on MyGo, UI over a Unix socket (provisional)
- [0002](0002-machines-and-workers.md): Machines and workers
- [0003](0003-storage-adapters.md): Storage adapters (SQLite and Postgres)
- [0004](0004-queue-port.md): Queue port (River evaluated, not adopted)
- [0005](0005-claude-code-harness.md): Claude Code harness (background sessions)
- [0006](0006-codex-app-server-harness.md): Codex harness over the app-server daemon
- [0007](0007-harness-boundary.md): The Stage and harness boundary
- [0008](0008-harness-foundation.md): Harness foundation v2
- [0009](0009-shared-access.md): Shared access
- [0010](0010-harness-workspaces-and-logical-projects.md): Harness workspaces and logical projects
- [0011](0011-agent-operation-parity.md): Agent operation parity
- [0012](0012-harness-workspace-add.md): Adding harness workspaces from Stage
- [0013](0013-tree-steering.md): Tree steering (superseded by [0018](0018-remove-tree-steering.md))
- [0014](0014-session-surface.md): Session surface
- [0015](0015-worker-updates.md): Worker updates
- [0016](0016-agent-run-tasks.md): Agent-run tasks
- [0017](0017-handoff-always-on.md): Handoff always on
- [0018](0018-remove-tree-steering.md): Remove tree steering
- [0019](0019-tasks-without-a-connection.md): Tasks and schedules without a harness connection
- [0020](0020-remove-one-shot-start.md): Remove the one-shot start
- [0021](0021-agent-session-reads.md): Agents read sessions, people write
- [0022](0022-claim-replaces-adoption.md): Claim replaces session adoption
- [0023](0023-run-by.md): Run by Stage or agent
- [0024](0024-schedule-run-by.md): Schedules run by Stage or agent
- [0025](0025-ready-work-and-exclusive-claims.md): Ready work and exclusive claims
- [0026](0026-review-policy.md): Review policy for reported work
- [0027](0027-agent-run-work-in-the-app.md): Agent-run work in the app
- [0028](0028-agent-surface.md): Agent surface: runner profile, the machine's CLI, self-contained brief
- [0029](0029-discard-a-run.md): Discard a run
- [0030](0030-one-task-status.md): One task status
- [0031](0031-two-outcomes.md): Two outcomes
- [0032](0032-machine-identity.md): Machine identity
- [0033](0033-teams-v1.md): Teams v1
- [0034](0034-unattended-workers.md): Unattended workers
- [0035](0035-worker-installation.md): Separate Stage and Stage Worker installations
- [0036](0036-native-tooling.md): Native development and local release builds
- [0037](0037-goals.md): Goals (superseded by 0043)
- [0038](0038-machine-load.md): Machine load
- [0039](0039-work-details.md): Work details
- [0040](0040-auto-machine.md): Auto machine and capacity
- [0041](0041-events-commands-and-many-servers.md): Events, machine commands and many servers
- [0042](0042-pause-and-resume.md): Pause and resume
- [0043](0043-notes.md): Notes
- [0044](0044-machines-pages.md): Machines pages and sessions started outside Stage
- [0045](0045-worker-update-recovery.md): Worker updates that recover or ask
- [0046](0046-one-time-secrets.md): One-time secret use and isolation proof
- [0047](0047-agent-skill.md): Stage installs and updates its agent skill
- [0048](0048-elevated-commands.md): Elevated commands
- [0049](0049-capability-modules.md): Capability modules
- [0050](0050-exec-beyond-one-machine.md): Commands on other machines, and without a person waiting (stage 1 accepted)
- [0051](0051-machine-packages.md): Packages on a machine
- [0052](0052-shared-instructions.md): Shared instructions and skills
