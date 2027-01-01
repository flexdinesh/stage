# ADR 0028: Agent surface: runner profile, the machine's CLI, self-contained brief

Accepted on 2026-12-04 (#615). This ADR amends the pickup brief of
[ADR 0027](0027-agent-run-work-in-the-app.md), the tool count consequence
of [ADR 0011](0011-agent-operation-parity.md#consequences-and-risks) and
the brief and launch instructions of
[ADR 0016](0016-agent-run-tasks.md#task-claim). It respects
[ADR 0007](0007-harness-boundary.md): Stage records which CLI a worker
machine has, and installs or updates nothing there
([ADR 0047](0047-agent-skill.md) changes that for the Stage skill).
[Current contract](../api/agent-interface.md#agent-interface)

## Context

Stage runs work two ways: Stage launches a session and observes it, or an
agent in any harness pulls the work through the CLI, MCP or HTTP and
reports back. The second way only works when reaching Stage is cheap and
reliable from any harness, including one without the Stage skill.

- **MCP is expensive.** A registered MCP server loads every tool schema
  into every session: 67 tools. An agent that only works claimed tasks
  needs about a dozen.
- **The wrong CLI name.** Launch journal blocks and claim briefs named the
  main server's CLI (`stage`). On a worker machine whose binary is
  `stage-dev` the agent ran a command that does not exist.
- **An older CLI.** An installed CLI older than the server lacks newer
  commands, flags and tools. The agent saw only `unknown command` and
  usage, with nothing saying the server is newer or what to do.
- **The brief needs the skill.** The pickup brief of
  [ADR 0027](0027-agent-run-work-in-the-app.md) (Hand to agent, `get_task
  {brief: true}`) says how to claim the task by MCP tool and CLI command,
  but not how to reach Stage or how to report: a harness with no Stage
  skill has no idea.

## Decision

### MCP tool profiles

- An MCP server lists one of two profiles. **full** (the default) lists
  every tool. **runner** lists what a working agent needs: `get_context`,
  `list_ready`, `claim_next`, `get_task`, `get_tree`, `claim_task`,
  `append_note`, `read_journal`, `get_journal_entry`, `report_task`,
  `release_task`, `wait_task` (12; `set_work_details` since
  [ADR 0039](0039-work-details.md)). Asking the user is `report_task` with
  `needs_input`; `wait_task` waits for the answer and `get_journal_entry`
  reads a full note (`read_journal` previews 600 characters).
- The runner profile has its own short server instructions (claim, work,
  ask, report, release). Planning tools stay in the full profile.
- Selection: HTTP MCP takes the `profile` query parameter or the
  `Stage-MCP-Profile` header (both: they must agree; unknown or
  disagreeing: 400). stdio: `stage mcp --profile runner`. `stage setup mcp
  --profile runner` (and `stage setup --mcp --profile runner`) registers
  it: `--profile runner` on the stdio command, `?profile=runner` on the
  `--http` endpoint. `stage tools --profile runner` lists it.
- Full stays the default: existing registrations keep working, and an
  agent that plans (tasks, trees, schedules) needs the full set.
- `stage call` runs any tool, whatever the profile.

### The machine's CLI name

- A worker reports the CLI on its machine's `PATH` (`install.CLIName`) in
  the channel connect's `Stage-Worker-CLI` header. The main server keeps
  it in memory for that session, beside the gateway addresses.
- A launch journal block names the CLI of the session's machine: the
  worker's report, else the main server's. A claim brief, a ready brief
  and a tree brief name the CLI of the machine the request came through
  (its worker gateway), else the main server's.
- The claim brief's `<stage-agent-run>` block ends with an HTTP line (the
  journal, report and release routes, and the caller header), addressed
  like the launch block: the worker's gateway, else `STAGE_PUBLIC_URL`. An
  agent whose CLI is missing or misnamed still has a working form.
- An older worker sends no header; Stage names its own CLI, as before.

### An older CLI and a newer server

- On an unknown command, verb, flag or tool, the CLI lists the server's
  tools over the server's own HTTP MCP endpoint (full profile, 3 s bound)
  and compares them with its own: names, and the input properties of tools
  both have. When the server has any this CLI lacks, it prints a warning
  in place of the usage: both versions, what the server has, "ask the user
  to update the CLI" with this installation's update path (`stage update`;
  Stage Dev: `scripts/install-dev.sh` or `stage-dev worker update`), and
  the `stage call` and HTTP forms. Otherwise the usage error is unchanged.
  An unreachable server, or one without MCP, is no warning.
- `stage call TOOL` for a tool this CLI lacks runs it on the server's MCP
  endpoint, naming the CLI's caller session in `Stage-Caller-Session`,
  after the same warning. Local-file inputs (`imagePaths`) are not
  available there.
- Why tools and not versions: a release version compares, but a Stage Dev
  build (`0.0.0-dev.g<sha>`) or an unstamped server (`dev`) does not. The
  tool set is the agent interface itself, and the CLI's commands are built
  on it.

### Self-contained brief

- The pickup brief (`GET /api/tasks/:id?brief=1`, MCP `get_task {brief:
  true}`, CLI `stage task show ID --brief`, the app's Hand to agent full
  brief) opens with a `<stage-interfaces>` block (the CLI name with a note
  that another machine's install may differ, MCP with the runner profile,
  the HTTP address, the caller session, "never install one"). Its
  state-specific claim line adds the HTTP claim route, and unless the task
  is completed it ends with the claim brief's `<stage-agent-run>` block,
  led "Once you claim task #N:".
- The tree brief (`?brief=1`) opens with the same interfaces block and
  adds an HTTP line (ready members, claim next, run by agent).
- The app is unchanged: Hand to agent already offers the short pickup text
  (for an agent with the skill) and the full brief.

### Guide and skill

The guide (MCP instructions, `stage guide`, the Stage skill) is rewritten
around the consolidated model, in sections: reach Stage (interfaces, CLI
name, an older CLI, profiles, caller session); two ways to run work; pull
work (`list_ready`/`stage next`, `claim_next`, claims, asking); finish with
a report; plan work; notes and reads.

No schema change. The API version stays 9; the additions are optional.

## Considered and dropped

- **Runner as the default.** Cheaper everywhere, but a planning agent
  would lose its tools unless it opted in, and every registration would
  change under its user.
- **Comparing versions.** See above: dev and unstamped builds do not order.
- **Persisting the worker's CLI name.** A launch needs the worker online,
  and so does a request through its gateway; the live session is enough.
- **A brief composed in the app.** The server knows the handoffs, the
  address and the CLI; the app would duplicate the composition.
- **A separate copy menu.** Planned as "Copy for agent: pickup line | full
  brief"; Hand to agent (ADR 0027) landed first with the same two choices.

## Consequences and risks

- The tool comparison only runs on those error paths. A newer server whose
  change adds no tool or input reads as the same.
- The app's brief comes from a browser request, so it names the main
  server's CLI with a note; the HTTP form is always correct.
- `stage call`'s fallback runs on the server, without local files.
- MCP lists 67 tools in the full profile and 12 in the runner profile.
