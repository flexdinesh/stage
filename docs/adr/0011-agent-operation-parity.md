# ADR 0011: Agent operation parity

Accepted on 2026-11-27. This ADR supersedes the agent limits of
[ADR 0009](0009-shared-access.md#principals-and-endpoint-policy) and the
scoped-agent column of [ADR 0010](0010-harness-workspaces-and-logical-projects.md#access-and-attribution)
for the operations below. Everything else in both stays.
[ADR 0016](0016-agent-run-tasks.md#one-way-to-finish) (amended
2026-12-04) amends [Never on its own work](#never-on-its-own-work),
[Two-step acceptance](#two-step-acceptance) and the acceptance row:
agents finish work with a report, their own included, have no preview or
complete, and reopen any task, their own included.
[ADR 0021](0021-agent-session-reads.md) amends session interaction and
[Never on its own work](#never-on-its-own-work): agents only read
sessions; answering, messaging and queue writes are a person's.
[ADR 0022](0022-claim-replaces-adoption.md) removes the opening prompt row
and session roster search: a session tracks its own work by creating and
claiming a task.
[ADR 0023](0023-run-by.md) amends the agent-run row: tree claims are
removed; an agent sets a tree's `runBy` to `agent` (`update_tree`)
instead.
[ADR 0025](0025-ready-work-and-exclusive-claims.md) amends the agent-run
row: it adds `list_ready` and `claim_next`, and claims are exclusive by
default.
[ADR 0028](0028-agent-surface.md) amends the tool count consequence: an
MCP server lists the full profile (67 tools) by default or the runner
profile (12 tools for working tasks) when selected.
[Current agent interface](../api/agent-interface.md#agent-interface)

## Context

Agents drive Stage through MCP, the CLI and agent HTTP credentials. They
could plan, launch and report work, but not finish it: acceptance, session
answers and follow-ups, project lifecycle, group membership and snippets
were human routes. An orchestrating agent had to stop and ask the user for
each step, even when the user had asked it to run the whole tree.

MCP should cover most product operations. The primitives already exist and
keep their contracts: [acceptance](../api/completion.md#user-acceptance-api-v4),
[session interaction](../api/sessions.md#session-interaction-api-v6),
opening prompt (removed by ADR 0022),
[projects](../api/projects.md#projects), [group membership](../api/projects.md#logical-project-groups),
[snippets](../api/snippets.md#snippets) and [images](../api/snippets.md#images). This
decision changes who may call them, not what they do.

## Decision

Agents (MCP, CLI, an agent HTTP credential, a worker agent gateway) may:

| Area | Routes | MCP tools | CLI |
| --- | --- | --- | --- |
| Acceptance | `POST /api/tasks/{id}/reopen` (preview and complete are human routes since [ADR 0016](0016-agent-run-tasks.md#one-way-to-finish); agents finish by report) | `reopen_task` | `stage task reopen` |
| ~~Opening prompt~~ | ~~`GET /api/tasks/{id}/opening-prompt`~~ | ~~`get_opening_prompt`~~ | ~~`stage task opening-prompt`~~ (removed by ADR 0022) |
| Session interaction (reads only since [ADR 0021](0021-agent-session-reads.md)) | `GET /api/tasks/{id}/requests`, ~~`POST /api/tasks/{id}/requests/{rid}`, `POST /api/tasks/{id}/messages`~~ | `list_requests`, ~~`respond_request`, `send_message`~~ | `stage task requests`, ~~`respond\|send`~~ |
| Projects | `POST /api/projects`, `PATCH /api/projects/{id}`, `GET /api/projects/{id}/events` | `create_project`, `update_project`, `get_project_events` | `stage projects add\|edit` |
| Group membership | `POST /api/project-groups/membership` | `preview_membership`, `set_membership` | `stage call` |
| Workspace add ([ADR 0012](0012-harness-workspace-add.md)) | `GET /api/connections/{id}/capabilities` (`workspaceSources`), `POST /api/connections/{id}/workspaces` | `list_workspace_sources`, `add_workspace` | `stage workspaces sources\|add` |
| Snippets and attachments | `/api/snippets` CRUD, `DELETE /api/attachments/{id}` | `list_snippets`, `get_snippet`, `create_snippet`, `update_snippet`, `delete_snippet`, `delete_attachment` | `stage call` |
| Agent-run tasks ([ADR 0016](0016-agent-run-tasks.md), [ADR 0023](0023-run-by.md)) | `POST /api/tasks/{id}/claim\|report\|release`, `PATCH /api/trees/{id}` `runBy`, `GET /api/trees/{id}?brief=1` | `claim_task`, `report_task`, `release_task`, `update_tree {runBy}`, `get_tree {brief}` | `stage task claim\|done\|fail\|release`, `stage tree edit --run-by`, `stage tree show --brief` |
| Discard a run ([ADR 0029](0029-discard-a-run.md)) | `POST /api/tasks/{id}/discard-run` | `discard_run` | `stage task discard-run` |

Agent completion runs the same transaction as a person's: it saves the
evidence, updates the tree and releases dependents, which launch in trees
run by Stage.

### Never on its own work

A request whose caller session (`Stage-Caller-Session`, which the CLI and
MCP tools send) owns the target task gets 403 `self_action_forbidden` on
~~respond, send, queue writes~~ and declared session actions (closing a
session in its harness can infer completion). *Amended by
[ADR 0021](0021-agent-session-reads.md):* respond, send and queue writes
are a person's, so only session actions keep the guard. *Amended by
[ADR 0016](0016-agent-run-tasks.md#one-way-to-finish):* complete and
reopen are no longer guarded; an agent finishes its own task with a
report and may reopen it. The guard applies to
any principal that names a caller. It is best effort: a request naming no
caller session passes, and a caller session no task owns passes.

### Two-step acceptance

*Superseded for agents by
[ADR 0016](0016-agent-run-tasks.md#one-way-to-finish):* agents have no
preview or complete, and `reopen_task` takes an optional revision. The app
keeps the two steps for people. `complete_task` took the `revision` and `evidenceVersion` from
`get_completion_preview`, as the app does. A changed task or evidence is
409; the tool told the agent to preview again. `reopen_task` took the
revision. `requestId` is required and replays exactly. The CLI derives a
request ID from the task and revision when omitted.

### Attribution

The acceptance and its journal event record actor kind `agent`, the caller
session in `cause.session`, the request ID and the forwarding machine. The
event reads "Completed by agent" or "Reopened by agent". Acceptance
provenance stays `user` (the complete action); the actor tells person from
agent. Agent project and membership responses use the summary projection
without raw workspace paths, including the fresh preview in a 409
`preview_changed`.

### Still human

| Operation | Why |
| --- | --- |
| `POST /api/sync`, raw inventory | Reads harness catalogs and paths beyond the destination projection. |
| Connection writes: auto-complete, new-task config, forget | Policy that governs every agent's launches and inferred completion. |
| Harness management (settings, setup actions, disconnect), machine and pairing operations | Credentials and execution placement. |
| Preferences writes | Per-person defaults and delivery. |
| ~~Session roster search~~ | Removed for everyone by ADR 0022. |
| Launch-link | Attaches an unconfirmed launch to a session a person identified. |
| Answers, messages and queue writes ([ADR 0021](0021-agent-session-reads.md)) | Steering another session is gone; agents read requests, activity and the queue. |
| Account, admin, inbox, push and device bindings | Belong to a person ([ADR 0009](0009-shared-access.md#principals-and-endpoint-policy)). |

User-only declared actions keep their caller policy. An action an agent
may run can still require the confirmation a person gives: MCP
`run_action` relays it as `confirmed` (Claude Code's `trust`, [ADR
0012](0012-harness-workspace-add.md) decision 8).

## Consequences and risks

- An agent can release dependents with no person in the loop. Trees run
  by Stage then launch work on the agent's word. The guide tells agents to leave
  acceptance to the user unless asked. Reopen and the journal event make it
  visible and reversible before a claim.
- ~~One agent can approve another session's permission prompt or answer its
  question.~~ Removed by [ADR 0021](0021-agent-session-reads.md): only a
  person answers.
- The self-action guard needs a caller session. A bare HTTP request, or a
  caller the server cannot resolve to a task, is not refused. Treat it as a
  guard against mistakes, not an isolation boundary.
- [ADR 0009](0009-shared-access.md#principals-and-endpoint-policy) requires
  one policy across transports, so the shared agent credential gains the
  same powers over REST as over MCP.
- MCP now lists 69 tools (`discard_run`, [ADR 0029](0029-discard-a-run.md)). Each registered MCP server loads every schema
  into context; the CLI stays the default for agents with a shell.
  *Amended by [ADR 0028](0028-agent-surface.md):* the runner profile lists
  12 tools for an agent that only works claimed tasks.
