# Capability reference

What agents and the CLI can do with Stage, one page per capability ([ADR 0049](../adr/0049-capability-modules.md)). A capability is a top-level noun that owns its operations, its `stage` subcommand, its MCP tools and its REST contract. Each one is optional: use the ones the work needs.

| Capability | For | Reference |
| --- | --- | --- |
| context | your session, project and task; what a Stage link names | [context](context.md) |
| task | saved work, its run, report and session | [task](task.md); its routes: [tasks](../api/tasks.md), [agent-run work](../api/agent-run.md), [sessions](../api/sessions.md), [completion](../api/completion.md) |
| tree | tasks that wait for each other | [tree](tree.md) |
| schedule | recurring work | [schedule](schedule.md) |
| journal | what happened on a task or tree | [journal](journal.md) |
| note | markdown and checklists for the user | [note](note.md) |
| ask | a question to the user | [ask](ask.md) |
| notify | something the user should know now | [notify](notify.md), [the user's side](../api/notifications.md) |
| secret | a private value used without seeing it | [secret](secret.md), [the owner's side](../api/secret-requests.md) |
| exec | a command the user approves | [exec](exec.md) |
| project | projects, groups and workspaces | [project](project.md) |
| machine | where work runs and what has room | [machine](machine.md) |
| harness | connections, models and actions | [harness](harness.md) |
| snippet | saved prompt text | [snippet](snippet.md) |

Context, tree, schedule, journal, note, ask, notify, secret, exec, snippet, project, machine and harness have moved to this shape. Task is moving: planning has, working a task and its run have not. Server administration (`serve`, `service`, `worker`, `install`, `update`, `auth`, `setup`, `skill`) is CLI only and not a capability. `stage machine` and `stage harness` hold both: the verbs on the capability's page, and a person's administration.

## Names

Operation = capability + verb: `stage note create`, `note_create`. Common verbs are `list`, `show`, `create`, `edit`, `delete` and `archive`. A verb on a part of the noun is two words: `stage project group list`, `project_group_list`. Older spellings stay as CLI aliases, and a renamed tool keeps its old name, unlisted, for one minor release. When the new tool takes other arguments, declare `FormerInput`, so a call by the old name keeps its old meaning.

## Add or move a capability

1. Write `server/internal/capabilities/NAME`: the declaration and typed functions in `NAME.go`, the command and its help in `cli.go`. Copy `note`. Shared parts are in `server/internal/capability` (`runconfig`: the run configuration a task and a schedule take). Never import another capability.
2. Add it to the list in `capabilities.go`.
3. Moving one: delete its operations from `agenttools` (functions, `add` calls, names in `RunnerTools`) and its case, command file and usage lines from `cli`.
4. Write `docs/reference/NAME.md` from the template, delete the page it replaces, and fix its links and its row here.
5. Update every text that names a renamed tool: the guide, the runner instructions, launch and claim briefs and the website's CLI and MCP pages.
6. Write one contract test over MCP and the CLI, on the server `capability/captest` starts. The declaration itself is checked by `TestDeclaredOperations`.

## Page template

```md
# Name

What it is, in one or two sentences.

## When to use it            when, and when not
## What it owns              and what it does not
## Who may call it           people, agents, teams, the runner profile
## Where it runs             server, worker, the caller's machine
## Operations                | CLI | MCP | REST | Effect | Runner |
## Wire shapes               JSON and routes
## States
## Errors
## Limits
## Composes with             through ids, the caller session and the server
```
