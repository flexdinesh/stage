# ADR 0049: Capability modules

Status: accepted (2027-01-02). Amends the profile lists of
[ADR 0028](0028-agent-surface.md#mcp-tool-profiles) and the tool names of
[ADR 0011](0011-agent-operation-parity.md).

## Context

The CLI and MCP share typed operations over the REST API. That boundary works
and stays. But nothing in the code is one capability: the operations are one
struct with about 110 methods, the MCP tools one list, the runner profile a
second list of names, and the commands one switch with a 230-line help text
that every `--help` prints. Names differ too: `stage note add` is
`create_note`.

## Decision

1. **A capability is a top-level noun.** It owns its operations, its CLI
   subcommand, its MCP tools, its REST contract and one page,
   `docs/reference/<capability>.md`.
2. **The set** is context, task, tree, schedule, journal, note, ask, notify,
   secret, exec, project, machine, harness and snippet. Reading a task's session
   stays in task. Permission is not a capability. Server administration (serve,
   service, worker, install, update, auth, setup, skill) is CLI only.
3. **One naming rule:** operation = capability + verb. `stage note create`,
   `note_create`. Common verbs are list, show, create, edit, delete, archive.
   A verb on a part of the noun is two words: `stage project group list`,
   `project_group_list`.
   Older CLI spellings stay as aliases. CLI conveniences (`append`, `pin`, a
   bare `stage note`) call the same operations.
4. **Old tool names keep working**, unlisted, for one minor release, over stdio
   MCP, HTTP MCP and `stage call`.
5. **An operation is declared once:** verb, description, typed input and output,
   effect (read, write, destructive), REST route, old names, and whether the
   runner profile lists it. Tools, annotations, profiles and aliases come from
   that. CLI flags and help are written by hand beside it.
6. **Capabilities never import each other.** They compose through ids, the
   caller session and the server. Each is optional for an agent, and its text
   says when not to use it.
7. **Policy and state stay on the server.** No plugins, dynamic loading, CLI
   library, storage ports or separate binaries.

`capability` holds the declaration and what every capability needs,
`capabilities/<name>` one package each, and `capabilities` the list, as
`harness` and `harnesses` do. Note moved first, the others one at a time, and
task last: `agenttools` now only assembles the MCP server, its profiles, the
guide and setup.

## Consequences

- Adding an operation to a capability touches its package and its page.
- A brief names current tools. An agent whose MCP server is an older CLI does
  not list them; it finds the same tools under the old names.
- A client that allows tools by name asks again for a renamed one.
- The guide, runner instructions and briefs still name tools by hand. Tests
  check that the guide's names exist.

## Considered and dropped

- **Generated CLI flags and help.** They read worse than written ones, and the
  CLI's conveniences do not map to one operation.
- **Renaming everything at once.** One large change, and every agent learns
  ninety new names on one day.
