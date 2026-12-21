# stage REST API

Base path `/api`. JSON in and out (`Content-Type: application/json`). Field names camelCase. TypeScript mirror: `packages/app/src/api/types.ts` (change both together).

## Conventions

- Timestamps: ISO 8601 strings (UTC, e.g. `"2026-11-08T10:00:00Z"`). Nullable fields are `null`, never omitted.
- IDs: app ids (`id`, `projectId`, `taskId`, `treeId`, `needs`) are JSON numbers. T3 ids (`externalProjectId`, `externalSessionId`) are strings.
- `createdBy`: the user id (number) of the row's creator on `Project`, `Task`, `Tree`, `JournalEntry`, `Schedule`, `Machine` and the `GET /api/harnesses` machine. Always emitted; see [Users](#users).
- `sourceMachineId`: the machine whose worker agent gateway forwarded the create, on `Project`, `Task`, `Tree`, `JournalEntry` and `Schedule`; `null` when not through a gateway. Always emitted; see [Users](#users).
- Resource lists are normally wrapped, for example `{ "projects": [...] }`. Action discovery returns an array.
- PATCH bodies are partial: omitted fields are unchanged; `null` clears a nullable field.
- Repeatable list query params accept repetition or commas: `?state=running&state=needs_input` == `?state=running,needs_input`.
- `from` / `to` query params: ISO date (`2026-11-01`) or datetime. `from` inclusive, `to` exclusive. Filter on `createdAt` unless stated.
- Substring filters (`q`) match case-insensitively, non-ASCII letters included; every character is literal (`%`, `_` are not wildcards). Folding of rare Unicode characters may differ between the SQLite and Postgres engines.
- Errors: non-2xx responses have body `{ "error": string }`. Some 409s and the worker routes' 401s add a machine-readable `"code"`.
- Every API response carries `Stage-Api-Version: <n>` (currently `10`). See [API v10 changes](#api-v10-changes) for the coordinated upgrade. The Go client (CLI, stdio MCP) refuses a response with a different value; a missing header is accepted.
- Request origin policy (`/api` and `/mcp`; [runtime.md](runtime.md#request-origin-policy)): requests with a Host that is not allowed, cross-site requests and untrusted cross-origin writes get 403; a non-empty write body that is not `application/json` (or `multipart/form-data` for uploads) gets 415.

| Status | Meaning |
|---|---|
| 400 | invalid body or query (bad enum, missing required field, bad JSON) |
| 401 | missing, expired, invalid or revoked credential on a protected route, invalid pairing code, or a machine token outside `/api/worker/*` |
| 403 | rejected by the request origin policy, insufficient principal scope, unavailable grant, or setup pending |
| 404 | resource not found |
| 409 | conflict: action not allowed in current state, duplicate unique value, T3 setup refused (other T3 environment, auto-pair unavailable) |
| 415 | write body not `application/json` / `multipart/form-data` |
| 502 | harness call failed, an action outcome is uncertain, or the harness does not list an added workspace (`workspace_not_listed`) |
| 504 | the harness did not confirm an add-workspace outcome (`outcome_uncertain`); retry with the same `requestId` |
| 503 | T3 not connected (no valid token) or DB unavailable |
| 500 | unexpected |

## Enums

| Name | Values |
|---|---|
| TaskState | `backlog` `launching` `running` `needs_input` `done` `failed` `interrupted` `cancelled` (`done` records the finished execution) |
| RuntimeMode | `approval-required` `auto-accept-edits` `auto` `full-access` (task default `full-access`) |
| InteractionMode | `default` `plan` (default `default`) |
| Delivery | `send` `steer` `queue` (default `send`) |
| RunBy | `stage` (Stage launches a tree member once its needs are completed in Stage; roots wait for a start) `agent` (Stage launches none on its own; a member whose needs are completed reads `ready` and notifies, for an agent to claim or a person to start). New tree and task default `stage`; a tree member follows its tree, a standalone task has its own ([ADR 0023](adr/0023-run-by.md)). Schedules have it too: `stage` launches each run, `agent` spawns each run as a task run by agent and launches nothing ([ADR 0024](adr/0024-schedule-run-by.md)) |
| Review | `optional` (an agent's done report, or an inferred completion, completes the task) `required` (it stays `done` for a person to complete; [ADR 0026](adr/0026-review-policy.md)). New tree default `optional`; a task's own `review` null inherits the tree's, `optional` outside a tree |
| Readiness | `blocked` (a need lacks user acceptance) `ready` (every need has user acceptance, and the tree is run by agent or the task has no needs or no harness connection; or a standalone task run by agent, not archived, [ADR 0025](adr/0025-ready-work-and-exclusive-claims.md)); backlog tasks only, else null |
| NotificationEvent | `needs_input` `failed` `ready` `completed` `tree_completed` `schedule_started` `schedule_skipped` `done` (display order; `done` is an untracked session's finished run) |
| ProjectSource | `app` (created via stage) `t3` (imported from T3) |
| T3State | `unreachable` `unpaired` `expired` `rejected` `connected` (see [T3 details](#t3-details)) |

## Shared shapes

```jsonc
// ModelOption: T3 ProviderOptionSelection
{ "id": "effort", "value": "low" }          // value: string | boolean

// ModelOption with a launch option (T3: a new worktree from origin/main)
{ "id": "worktree", "value": true }
{ "id": "baseRef", "value": "origin/main" }
```

Where and how a session starts is a harness launch option in `executionConfig.options` (#420): the connection's capabilities declare them (see [capabilities](#get-apiconnectionsconnectionidcapabilities)) and its adapter translates them. T3: `worktree` (boolean), `baseRef` and `branch` (text, only with `worktree` `true`), sent as T3 `workspaceStrategy` (`root`, or `worktree` with `baseRef`, `branch` and `startFromOrigin` when `baseRef` starts with `origin/` or `upstream/`; T3 requires `baseRef` for a worktree, so a launch without one returns the task to backlog with the reason). Claude Code and OpenCode: `worktree` (the harness picks the base and branch). Codex: none. A dependent never starts from its predecessor's branch, and since API v10 the handoff no longer names it: it carries the predecessor's published result (PR, commit, links, summary). API v8 removed `workspace` (400, see [API v8 changes](#api-v8-changes)).

## Health

### `GET /api/health`
200 / 503 `Health`:
```json
{
  "status": "ok",
  "db": "ok",
  "service": "stage",
  "identity": "stage",
  "version": "v1.4.0",
  "commit": "4202029f...",
  "apiVersion": 10,
  "instanceId": "9f2c4e1a7b3d5c60",
  "cli": "stage",
  "startedAt": "2026-11-16T09:00:00Z",
  "schema": 35,
  "engine": "sqlite",
  "publicUrl": "https://stage.example.ts.net",
  "harnesses": [
    { "kind": "t3", "connectionId": 1, "configured": true, "connected": false, "lastError": "dial tcp 127.0.0.1:3773: connection refused" },
    { "kind": "opencode", "connectionId": 2, "configured": false, "connected": false, "lastError": null }
  ]
}
```
- A live Stage server answers 200 whenever its database works; a harness being offline is still 200. `harnesses` lists each connectable harness in registry order with its connector's last known state from memory: `configured` (setup done: OpenCode saved settings; T3 paired, with a stored token or a saved admin token), `connected` (OpenCode: an adapter installed without a known problem; T3: a valid token T3 has not rejected). Health never calls a harness (reachability and the setup state are in `GET /api/harnesses/{kind}/status`).
- 503: the DB query failed (`status` and `db` are `"error"`, `schema` is `0`; the other fields are still present).
- `service` is always `"stage"`, so a client can tell a Stage server from anything else on an address. `identity` is the installation identity, `version` the build (`"dev"` when unstamped), `commit` may be `""`. `cli` is the Stage CLI on the server machine's `PATH` (the install's `--cli-name`, else the identity; launch instructions name the same). `instanceId` and `startedAt` identify the running process (`startedAt` is `null` only outside a real server). `schema` is the database's migration version ([runtime.md](runtime.md#schema-and-backups)). `engine` is the storage engine, `"sqlite"` or `"postgres"` ([storage.md](storage.md#engines-and-selection)); never the database URL. `publicUrl` is `STAGE_PUBLIC_URL` without a trailing slash, `null` when unset; the desktop uses it for copied links. `harnesses[].lastError` is nullable.
- `apiVersion` equals the `Stage-Api-Version` header. See [runtime.md](runtime.md#health-and-version) for readiness and compatibility rules.
- Shared public health limits the body to `status`, `db`, `service`, `version`, `apiVersion`, `sharedAccess`, and `setupPending`. The local service probe on Unix also receives `instanceId`. Active human sessions receive detailed health.

### `GET /api/agent-setup`
200 `AgentSetup`: how to set up coding agents on a machine with Stage, naming the server machine's CLI. `stage install`, `stage update` and `stage setup` print the same text, and Settings > General > Agents shows it. Stage installs none of it.
```json
{
  "cli": "stage",
  "skillCommand": "npx skills add flexdinesh/stage -g",
  "skillUpdateCommand": "npx skills update",
  "snippet": "## Stage (tasks for future sessions)\n\nStage holds tasks for future work: ...",
  "instructionFiles": ["~/.claude/CLAUDE.md", "~/.codex/AGENTS.md"],
  "mcpCommand": "stage setup --mcp",
  "opencodeMcpCommand": "opencode mcp add stage -- stage mcp"
}
```
- `skillCommand` installs `skills/stage/SKILL.md` from the public repository with `npx skills`, globally; without `-g` it installs for one project. On a CLI named other than `stage` (Stage Dev), `snippet` adds that the skill's `stage` means that CLI.
- Human route.

## Users

Personal mode uses the default user (id 1), the admin of one implicit
default team. Shared mode authenticates humans and agents, preserves row 1
across claim, and records known person IDs in existing creator fields. Authorization comes
from the admitted principal. Historical creator fields never confer
permissions. Worker gateways carry machine provenance. Background work runs
with an internal system principal.

### Work attribution

Task events, journal entries, accepted results, launch attempts and
schedule runs expose `actor`. Its `kind` is `human`, `personal`, `agent`,
`machine`, `system`, `cron`, `unknown` or `historical`. Named human
actors have `userId`. Agent credentials may identify their account through
`credentialAccountId`. An agent operation invoked by a signed-in browser
or automation derived from human work may have `initiatorUserId`. The
optional `displayName` is the public name of the direct human or initiator.
Login addresses remain in the caller's account and admin views.

`cause` can link an event to a schedule, prerequisite acceptance, launch
attempt, session or request. `sourceMachineId` records the forwarding
machine or verified observation source when known. The actor, cause and
machine are independent from the task's execution destination and caller
session hints. Personal access identifies the trusted deployment boundary.
Legacy rows without an actor stamp are historical even when their
`createdBy` is 1. Attribution has no effect on authorization.

Schedule-spawned tasks and template notes keep the schedule's creator ID.
Cron is the actor for automatic fires, and Run now records its admitted
requester. Launch confirmations and retries link to the original claim.
Account disable revokes the person's sessions and agent credential.
Existing tasks and schedules remain workspace-owned.

### `GET /api/me`
200 `User`, the acting user:
```json
{ "id": 1, "displayName": "Default user", "createdAt": "2026-11-22T10:00:00Z" }
```

In shared mode it also returns the calling account's `email`, `role`
(`admin` or `member`) and `status`. It requires a browser or CLI session.
In shared mode it also returns `instanceAdmin` (instance authority, which
grants no team access); personal mode never does. It needs
no team membership and takes no team selector.

## Shared access transport

Enable shared access per installation with `STAGE_MULTI_USER=1` or
`stage serve --multi-user`. See [startup and recovery](runtime.md#shared-setup-and-owner-recovery)
and the [principal policy](adr/0009-shared-access.md#principals-and-endpoint-policy).
In claimed mode, protected endpoints return `401` for missing or invalid
credentials and `403` when an admitted principal lacks permission. During
first-admin setup they return `403 setup_pending`. Public health, version
and access status remain available for client negotiation. Worker endpoints
authenticate with pairing or machine credentials independently of human sessions.

| Request | Credential and result |
| --- | --- |
| `GET /api/auth/status` | Public `{mode, installationId}`. Mode is `personal`, `setup_pending` or `claimed`. The ID identifies the installation across process restarts. Shared responses include `canonicalUrl`, the configured browser origin. Shared agent sockets also include `agentOnly: true` and `agentCredentials: true` (they accept `Stage-Agent-Credential`, #902). |
| `POST /api/auth/login` | Browser JSON `{email,password}`. Exact canonical origin. Returns the account and sets the browser session cookie. |
| `POST /api/auth/cli/login` | Native JSON `{email,password}` without browser origin, cookie or fetch headers, at the canonical target or its product Unix socket. Returns `{token, expiresAt, installationId}` with CLI audience. |
| `POST /api/auth/{setup\|invite\|reset}/inspect` | Exact browser origin and purpose-bound `{token}`. Returns `{email,expiresAt}` without consuming the grant (on a shared server setup and invitations add `teamName` and `role`, [Teams](#teams)). |
| `POST /api/auth/setup` | Exact browser origin and `{token,email,name,password}`. Claims the first admin and sets a browser session. |
| `POST /api/auth/invite` | Exact browser origin and `{token,name,password}`. Redeems the grant for its fixed email and sets a browser session. |
| `POST /api/auth/reset` | Exact browser origin and `{token,password}`. Returns 204 and revokes that account's sessions. |
| `POST /api/auth/logout` | Revokes the presented human session. Clears the browser cookie when used and returns 204. |
| `PATCH /api/account` | Human session and `{name}`. Returns the updated account. |
| `POST /api/account/password` | Human session and `{currentPassword,password}`. Returns 204 and revokes all of that account's sessions. |
| `POST /api/account/agent-credential` | Human session. Replaces the calling account's 30-day agent credential and returns `{token, expiresAt, installationId}` once. Issued tokens have the `stage_agent_` prefix. Optional body `{teamId}` (else the sole team); replaces only that team's credential and also returns `userId` and `teamId`. `DELETE` takes the same body. |
| `DELETE /api/account/agent-credential` | Human session and optional `{teamId}`. Revokes only that account's agent credential for that team and returns 204. |
| `GET /api/admin/accounts`, `GET /api/admin/invitations` | Admin session. Lists newest first with optional `beforeId` and `limit` (maximum 100). |
| `PATCH /api/admin/accounts/{id}/role` | Admin session and `{role}`. Returns 204. |
| `POST /api/admin/accounts/{id}/disable` | Admin session. Revokes existing browser, CLI and agent sessions for that account and returns 204. |
| `POST /api/admin/accounts/{id}/reset` | Admin session. Creates a member reset grant (201). Admin recovery uses local owner control. |
| `POST /api/admin/invitations` | Admin session and `{email}`. Creates an invite grant (201). |
| `POST /api/admin/invitations/{id}/replace`, `DELETE /api/admin/invitations/{id}` | Admin session. Replaces the invite (201) or revokes it (204). |

Grant creation returns `{id,url,expiresAt}` once. The grant token is in the
URL fragment. Send it only in the appropriate inspection or redemption body.
These endpoints and protected shared responses use a no-store policy.
Cookie requests that write, including login and logout, must include the
exact configured browser `Origin`.

The browser checks access status before mounting protected routes. In claimed
mode, `GET /api/me` supplies the current human account and role. The account
screens use `/auth/setup`, `/auth/invite`, and `/auth/reset`. They remove the
fragment from the current history entry, inspect without consuming the grant,
and submit only when the user confirms the form. Successful setup and invite
acceptance enter the dashboard. Reset returns to sign-in. Ordinary sign-in
restores the requested same-server route.

Settings → Account manages the signed-in account and its scoped agent
credential (the active team's credential, #902). Instance Admin (`/admin`)
→ People and Invitations manages access for the whole installation. Grant URLs and agent credentials are held by the issuing screen
until a successful copy, dismissal, or navigation. Tabs signal session changes
without sharing credentials. A session change discards its work cache, streams,
private view state, and form values before work can mount under another account.
Personal mode uses the default user and opens the dashboard or requested route.

CLI bearer credentials authorize human REST. Agent bearer credentials
authorize scoped REST and HTTP MCP, independent of any caller-session hint.
A signed-in browser with the canonical origin can invoke MCP with agent
authority. MCP reuses the same policy on each tool's in-process REST
requests. Shared product Unix and TCP listeners require a credential.
The separate owner-private agent socket and the private worker gateway
admit the agent principal through local OS access. The private agent socket
serves scoped API and MCP calls without a bearer. The owner-control socket
serves setup reissue and admin recovery separately.

Clients bind stored credentials to the installation ID and exact configured
target (scheme, host and port, or the Unix socket path). The CLI verifies the
installation on the connection it uses for the credential request and
declines redirects. CLI sessions and agent credentials have separate
storage and use. Desktop captures the browser session in Go and verifies
the canonical origin before sending a password or session, including over
the local product socket. [Desktop shared access](desktop.md#shared-access).

Unauthenticated product clients receive
`401 authentication_required`. Valid credentials with an incompatible
scope receive `403 principal_forbidden`. Pending setup returns
`403 setup_pending`. Shared inbox, push and SSE use the signed-in
account's [notification state](#notifications-inbox). Web Push subscription
management requires a browser session.

### Team selection

Teams v1 ([ADR 0033](adr/0033-teams-v1.md#wire-contract-892)). Every
shared server applies this (#911). Personal mode resolves every request to
its implicit default team, ignores every selector and registers none of
the [team routes](#teams). The server stores no current team: each client (browser tab, desktop target, CLI target, agent)
keeps its own selection and sends it on every request.

| Surface | Selector |
| --- | --- |
| Product REST and HTTP MCP | Header `Stage-Team-Id: <positive decimal integer>` |
| `GET /api/projects/{id}/events`, `GET /api/notifications/stream`, `GET /api/attachments/{id}` | The header, or query `teamId=<positive integer>` for native `EventSource`, `<img>` and downloads. Other routes ignore the query. |
| Team administration (`/api/teams/{teamId}...`, `/api/admin/teams/{teamId}...`) | The path. A header must be absent or equal. |
| Account, bootstrap and instance routes (`/api/auth/*`, `/api/me`, `/api/agent-setup`, `/api/account*`, `/api/admin/*` account and invitation routes, `GET /api/teams`, `POST /api/admin/teams`, health, version, access status, worker routes) | None. They neither require nor honor a team. |

Resolution, after the [credential and audience checks](#shared-access-transport):

1. A malformed (not one positive decimal integer), repeated or disagreeing
   selector (header, query and path): `400 invalid_team`.
2. A person's credential with a selector: that team, if the account is an
   active member; otherwise `403 team_forbidden`, with no team name,
   existence or membership metadata (unknown teams, teams the account left,
   stale selections).
3. Without a selector: the account's sole active membership, unless the
   account has ever been removed from a team, which needs an explicit
   selector (the remaining team is never guessed). Two or more teams, or a
   past removal: `400 team_required`. No membership: `403 team_forbidden`.
   An instance admin without membership gets `403` on every scoped route.
4. An agent credential acts only in the team it was issued for, at its
   membership generation. A selector naming another team is `403`. An
   unbound (pre-Teams) agent credential is `403 team_forbidden` on scoped
   routes; issue a new one.
5. A machine agent (worker gateway, owner-private agent socket) acts in its
   registration's team (#894): Team work only. A selector must be absent
   or equal. A team-bound agent credential in `Stage-Agent-Credential` on
   that socket (#902) acts as rule 4, and its team must be the
   registration's (`403 agent_credential_team`).
6. A product route that does not scope its own data serves only the
   default team: a valid member of another team gets `403 team_forbidden`.
   Task, tree and schedule routes are scoped ([visibility](#visibility)),
   and so are evidence, starts, automation, live sessions, machines and
   harness setup, projects, groups, inventory, sync, snippets, preferences
   and notifications (`api.RouteTeams` lists each route's class).

A stream or MCP session keeps the team it was admitted with and ends when
that membership ends. MCP tool calls run in the session's team. Background
work runs in its own stored team and as its stored authorizer
([Automation](#automation)), never a client's selection.

**Client compatibility.** Clients older than API v10 are refused by
version ([API v10 changes](#api-v10-changes)). A v10 client that sends no
selector keeps working in personal mode and for accounts with one team and
no removals; others get `400 team_required` instead of another team's
data. Clients send the header on every
scoped request and the query only on the three GETs above, keep the
selection per tab or target, check it with `GET /api/teams/{teamId}`, and
treat `403 team_forbidden` on a saved selection as stale (ask, never fall
back to another team).

**CLI and agents (#902).** Selection is per invocation and client-local:
`--team ID`, else `STAGE_TEAM_ID`, sent as `Stage-Team-Id` on product
requests (never on account routes).

- **People** (`--human`, an account-wide CLI login): the flag, else the
  environment, else none (the server's sole-team rule). A selection is
  checked once with `GET /api/teams/{teamId}` before any product request;
  a server without teams is told to drop it. `stage auth teams` lists
  memberships; `stage auth teams accept` reads an invitation link from
  stdin and accepts it for the signed-in account (`POST
  /api/auth/invite/accept`), the step before selecting a new team.
- **Agent credentials.** `stage auth agent rotate --out FILE [--team ID]
  [--target URL]` sends `{"teamId"}` and stores `userId` and `teamId` with
  the token (owner-only file, exact target, installation probe, single
  connection, no redirects). `--team` on a server without teams is refused
  before anything rotates. Rotating replaces only that team's credential;
  `stage auth agent revoke [--team ID]` revokes it. A team-bound
  credential acts only in its team: a different `--team` or
  `STAGE_TEAM_ID` is refused locally, and the server refuses a disagreeing
  selector. With no address chosen it uses its own target. An explicit
  socket that is not its target is refused rather than silently acting as
  that machine. A running process (stdio MCP) reloads same-scope rotations
  but refuses a replaced file naming another installation, account, team
  or address. An unbound (pre-Teams) credential is `403 team_forbidden` on
  a shared server: issue a new one with `--team`.
- **Private sockets.** `--target unix:///path` names the owner-private
  agent socket or a worker's private gateway socket. Only a shared server's
  socket (status `agentCredentials: true`) accepts it, in
  `Stage-Agent-Credential`
  ([runtime](runtime.md#agent-credentials-on-private-sockets)).
- **Errors.** `team_required`, `team_forbidden` and `agent_credential_team`
  print the next step (select, accept or ask for an invitation, sign in
  again, reissue the credential), never another team or a person's session.

**Shared app (#904).** The app enters a team when `GET /api/me` returns a
boolean `instanceAdmin`, which every shared account gets (true or false);
personal startup reads no team and shows no team UI. Each tab keeps its own selection: work
routes live under `/t/{teamId}/...` (copied links carry it), every product
request sends `Stage-Team-Id`, the three GETs above take `teamId`, and
`/api/teams/{teamId}...` paths are left to name their own team. The team is
checked with `GET /api/teams/{teamId}` before any work loads; one membership
opens directly, several ask (or reuse a saved per-device team, verified
first), none shows account and instance administration only. A switch, or
a `403 team_forbidden` whose recheck fails, discards that tab's cache,
streams, drafts and badges without touching other tabs or push state.

### Visibility

Teams v1 ([ADR 0033](adr/0033-teams-v1.md#data-rules-invariants-for-later-slices), #896).
Every server, personal mode included (its one implicit team). Tasks, trees
and schedules belong to the request's team and have one
visibility: `team` (every member reads and edits them) or `private` (only
the owner and agents acting for the owner; team and instance admins get no
exception). A machine agent sees Team work only.

- **Fields.** Task, tree (detail and list) and schedule responses carry
  `visibility` and, for private work, `ownerId`. `POST /api/tasks`,
  `POST /api/trees` and `POST /api/schedules` take an optional
  `visibility` (`team` or `private`, else `400`). Private needs a person's
  session or agent credential (`400` otherwise); the caller becomes the
  owner. Visibility is set at creation only. Personal records carry the
  fields too; the app shows no visibility controls there.
- **Inheritance.** A tree and its members share one visibility and owner.
  A task created in a tree, or needing tree work, takes that scope when
  `visibility` is omitted. An implicit tree from `needs` takes the needs'
  scope. Mixing scopes (a private task in a Team tree, a Team task needing
  private work, needs of two scopes) is `409` with nothing created or
  changed. Duplicates and schedule runs copy their source's scope.
- **Non-disclosure.** Work the caller cannot see, and IDs from another
  team, answer like absent IDs (`404`) on every task, tree and schedule
  route, including needs, tree membership, claims and report replays.
  Lists, counts, `total`, search, ready work, `claim-next` and project
  `lastActivityAt` count only visible work; list cursors are bound to the
  caller and refused (`400`) for anyone else.
- **Converted routes.** Task, tree and schedule create, read, list, edit,
  delete, archive, close, complete, reopen, needs, tree membership,
  claims, reports, release, duplicate, `ready`, `claim-next` and schedule
  runs serve the caller's team. Journals, images and references follow in
  [Evidence and references](#evidence-and-references) (#897). Task and
  tree starts follow [Starts](#starts) (#898). Run control (stop, discard
  run, tree targets), sessions and session actions follow [Live
  sessions](#live-sessions) (#900).

### Evidence and references

Teams v1 ([ADR 0033](adr/0033-teams-v1.md#data-rules-invariants-for-later-slices), #897).
Every server, personal mode included. Evidence follows the visibility of
the task or tree it belongs to, with the same non-disclosing `404` as the
work itself. Refusal bodies never name a hidden task, tree, entry, image or
session.

- **Journals.** `GET`/`POST /api/tasks/{id}/journal`,
  `/api/trees/{id}/journal` and `GET /api/journal/{id}` serve the
  caller's team. A write is authorized before its request ID is replayed
  or a source session is recorded, so a hidden journal's `requestId` never
  replays. A new note's `sourceTaskId` must be visible and no narrower in
  audience than the journal (`409` otherwise, even when the writer sees
  both). An exact retry still replays after its source moves. Reads leave
  out entries of tasks the caller cannot see, and entries citing them,
  before `q`, paging and truncation. Entries of a deleted task stay.
  Cursors are bound to the caller and team (`400` for anyone else) and to
  the tree's membership revision, as before. Entry text is never
  rewritten. An entry's `sourceSession` and `cause.session`, when they
  are a launched attempt's session, show only to a viewer who may read
  that session ([Live sessions](#live-sessions), #901).
- **Images.** `POST /api/uploads` stages the image for the caller's team
  and account. It needs a person's session or agent credential (`400` for
  a machine agent). `GET` and `DELETE /api/attachments/{id}` (also
  `?teamId=`) serve a task's or schedule's image to whoever sees that
  work, and a staged upload only to its uploader and the uploader's agents
  in its team. Uploads staged before Teams have no uploader and answer
  `404` until the hourly sweep removes them. `attachmentIds` naming
  another person's upload is `400`, and nothing in the batch is attached.
  Downloads are authorized before any header is written, and shared
  servers send `Cache-Control: no-store`.
- **References.** A link may carry its team as `/t/<team id>/` directly
  before the kind: `/t/5/tasks/12`, `https://host/t/5/trees/4?entry=31`,
  `stage://t/5/projects/2` and their Markdown forms. `GET
  /api/refs/resolve` (and `read_ref`) refuses a malformed qualifier
  (`400`), and the harness's native link resolvers never retry it. A link
  for a team other than the request's team (another or stale team) is
  `404` before any lookup. Bare IDs (`#12`, `/tasks/12`) resolve only in
  the request's team. A journal entry resolves only on the task or tree
  that owns it, and only when the caller sees it. A session reference
  resolves only to a visible owning task (current or past attempt):
  `taskId`, `attempt` and the task's `state`, with no session title,
  links or harness read. Hidden or unowned sessions are `404` (live
  session reads follow [Live sessions](#live-sessions)). Personal mode
  resolves its implicit team's qualifier like a bare link, and an unowned
  session is `404` there too. In the app, a chip resolves only a bare link or one qualified for the
  active team; any other link stays a plain link and reads nothing.
- **Handoffs and briefs.** Accepted results, handoffs and the needs a
  claim, ready or pickup brief composes must share the dependent's team,
  visibility and private owner. A conflicting fan-in fails the launch or
  brief with `409` before anything is composed. A dependent's handoff and
  tree brief carry the projected result (personal mode included): the
  need's [shared result](#published-results) (summary, PR, commit, links)
  plus Stage's acceptance record (task, tree, times, provenance, journal
  entry, acceptance note). The source session, its link and external ID,
  the worktree path, branch, run IDs, an observed (unreported) reply and
  the reporter are left out (`db.ProjectResult`, #901). Every block of a
  launch, its retries included, is composed from the frozen accepted
  inputs; captured handoff text and accepted snapshots stay byte for byte
  in storage, and `currentHandoffs[].text` shows the rebuilt block.

### Published results

Teams v1 (#901, [ADR 0033](adr/0033-teams-v1.md) "Results",
[execution](execution.md#published-results)). Every server, personal mode
included.

When work finishes, Stage publishes its shareable result to everyone who
sees the task (Team work: every member; private work: its owner and the
owner's agents). It is the one result projection #902, #903 and #908
consume:

```json
"result": {
  "summary": "Shipped the API.",
  "links": [{ "label": "CI", "url": "https://ci.example/run/1" }],
  "prUrl": "https://github.com/o/r/pull/9",
  "commit": "abc1234",
  "source": "report",
  "publishedAt": "2026-12-14T10:00:00Z"
}
```

- **Fields.** `summary`, `links`, `prUrl` and `commit` are each optional and
  omitted when absent: never invented, never filled from a final reply or
  the conversation. `source` is `report` (a done report), `observation` (a
  harness that declares `results`, [harnesses](harnesses.md)) or
  `snapshot` (an accepted result captured before publications: only what
  a verified report named). `publishedAt` is when Stage published it.
- **What is never shared.** The session, its links and external ID, the
  raw final reply, conversation, approvals and requests, the worktree or
  any local path, the branch, run IDs and the reporter (label, harness and
  URL). Live session content stays the initiator's ([Live
  sessions](#live-sessions)), also for private owners and admins.
- **Sanitizing.** Only explicit report or harness metadata is read. A link
  or `prUrl` is kept only as an absolute `http(s)` URL on a public host
  (not localhost, `.local`, `.internal`, single-label or private,
  loopback or link-local addresses), without userinfo or credential query
  or fragment parameters (`token`, `key`, `sig`, `X-Amz-Signature`...),
  and not at or under a session URL of the task or the reporter's URL. A
  label that names a URL or local path drops its link. `commit` must be 7
  to 64 hex characters (lower-cased). Unsafe fields are omitted; the
  report itself is never refused for them.
- **Where.** Task responses (`GET /api/tasks`, `GET /api/tasks/:id`, trees,
  ready work, refs, CLI and MCP) carry `result`: the task's newest
  publication. `acceptances[].result` is what each acceptance pinned (or
  its snapshot fields). `GET /api/tasks/:id/completion-preview` carries the
  `result` an acceptance would pin, and its `evidenceVersion` changes when
  a newer publication arrives.
- **Published is not accepted.** A done report held for review, or sent
  with `complete: false`, publishes without completing: `result` is
  visible, the task stays open and dependents wait. Dependents read only
  an accepted result's pinned snapshot. A failed, closed, superseded
  (discarded attempt) or replayed report publishes nothing; an identical
  retry adds no revision; a late report on completed work publishes a new
  revision with its replacement acceptance.
- **Shared app (#908).** A Result panel on the Task tab (and a compact one
  in the tree side panel) shows only the returned fields; once the work is
  to review or completed without one it reads "No result published.",
  in personal mode too. Task rows preview the published summary when there
  is no reply to show and, inside a team, for anyone who may not read the
  session.
- **Accepted evidence for others.** For a viewer who may not read the run's
  live session, `acceptances[].evidence` and the completion preview's
  `evidence` keep only the shared summary (when reported), `prUrl`,
  `commit` and `links`, sanitized as above.

### Team catalog

Teams v1 ([ADR 0033](adr/0033-teams-v1.md), #895,
[storage](storage.md#team-catalog)). Personal mode has one implicit team
and no grants, so user 1 sees the whole catalog.

- **Converted routes.** `GET`/`POST /api/projects`, `GET`/`PATCH
  /api/projects/{id}`, `GET /api/projects/{id}/events`, `GET
  /api/project-groups`, `GET /api/project-groups/{id}`, `POST
  /api/project-groups/membership`, `POST /api/sync`, `GET`/`POST
  /api/connections/{connectionId}/workspaces`, `GET
  /api/connections/{connectionId}/directories`, the five `/api/snippets`
  routes, `GET /api/preferences` and `PUT
  /api/preferences/default-connection` serve the caller's team.
- **Grouping.** The same repo on several machines of one team is one
  group; identical remotes or external IDs in two teams stay separate.
- **What a member sees.** Every team project record that is manual or used
  by work, schedules or snippets, plus groups that hold a workspace the
  caller may use ([sharing](#machine-and-connection-sharing)). Members,
  bindings, repos, `state`, `relatedProjectIds`, `recentMachineIds`,
  `lastActivityAt` and the summary `destinations` list only rows on
  connections the caller may use; auto groups of unshared inventory are hidden. Another team's or a hidden
  project, group or row is `404`, on lists, direct reads, edits, events,
  group targets and workspace-add `projectId`. A disconnected or forgotten
  machine's projects and history stay; its rows leave.
- **Membership edits.** Preview and confirm both recheck access. The
  preview token binds the team and caller, so a confirm after a revoked
  grant or a moved target is `404`, not a fresh preview.
- **Settings.** Snippets are per team (a name is unique within a team; a
  `projectId` from another team is `400 unknown projectId`, like a missing
  one). The default connection is per team: `PUT` accepts only an active
  connection of the team the caller may use (else `400`); `GET` returns it
  only to callers who may use it, otherwise `null`. Notification filters
  stay per account, across teams.
- **Sync** probes and refreshes only the caller's usable connections.
- **History.** Workspace-add events in a team name no workspace or
  connection (`Added a workspace (Folder).`).

### Starts

Shared servers ([ADR 0033](adr/0033-teams-v1.md) "Direct start",
#898, [execution](execution.md#start-authorization),
[storage](storage.md#start-authorization)). Personal mode has no
destination checks and pins no initiator.

- **Two checks.** A start needs work the caller sees (else `404`) and its
  pinned destination usable by the caller: the connection is active, in
  the work's team, on a live registration, and the caller owns the
  machine or holds a machine grant or a grant on that connection. An
  accessible project grants no machine rights. Anything else is `403
  {error, code: "destination_unavailable"}` with nothing written; the
  message never names the machine or connection.
- **Every path.** `POST /api/tasks/:id/start`, `POST /api/trees/:id/start`
  (a refused member is listed in `errors`), create and start, restart,
  retries and recovery, the CLI and MCP all go through the coordinator's
  claim, which authorizes in the claim transaction.
- **Pinned to the attempt.** The claim stores the team, the initiator and
  its kind (`user` or `agent`) on the attempt. Agent pickups (claims) stay
  independent of destination access.
- **Rechecked at dispatch.** Before each external effect (the adapter's
  first checkpoint, and each later one) the stored initiator's access is
  checked again in the same transaction, serialized with revocations and
  membership changes. A start that lost access before anything was sent
  returns to backlog (`403 destination_unavailable`); after dispatch the
  attempt stays Launch unconfirmed and recovery only observes, never sends
  again. Another caller repeating Start on a launching task gets `409
  launch_in_progress`.
- **Unattended starts.** Schedule fires, their spawned launches and
  released dependents run as their stored authorizer (attempt kind
  `automation`), checked like a person's start at fire, claim and
  dispatch ([Automation](#automation)).
- **`startEligibility`.** Task responses (`GET /api/tasks/:id`, lists,
  `ready`, tree members) carry `startEligibility: {allowed, reason?}` for
  the caller, with `reason` `destination_required` (no connection or
  workspace) or `destination_unavailable`. Personal mode reports only a
  missing or inactive destination. It is a hint:
  the start rechecks.
- **Converted routes.** Both start routes, `GET
  /api/connections/{connectionId}/capabilities` and `GET
  /api/connections/resolve` serve the caller's team and usable
  connections.

### Automation

Shared servers (#899, [ADR 0033](adr/0033-teams-v1.md)
"Automation", [execution](execution.md#automation-authorization),
[storage](storage.md#automation-authorization)). Personal mode runs
schedules and releases without an authorizer and omits the field.

- **Authorizer.** A schedule run by Stage, and a tree member with needs or
  an unlaunched spawn, has an authorizer: the account whose Start
  admitted it. Creating it with Start, or an execution change by an
  editor with Start (prompt, the title while the prompt is empty,
  connection, workspace, binding, project, config, run by, attachments,
  tree, needs, and a schedule's notes, cron, timezone or unpause), makes
  the editor the authorizer at the new revision.
- **Pauses.** An execution change by an editor without Start keeps the
  edit and pauses: `confirmation_required`. The authorizer losing the
  destination pauses: `access_lost` (member removal, grant revocation and
  account disable at once; machine removal, connection retire and
  visibility changes at the next fire or claim). A row from before Teams
  (no authorizer) never launches on its own: `authorization_required`.
  Paused schedules record skipped runs and have no next run. The manual
  pause (`paused`) is separate: unpause keeps the automation pause.
- **`automation`.** Schedule responses (run by Stage) and candidate task
  responses carry `automation: {state: "active"|"paused", reason?,
  revision, approvedRevision?, authorizerId?, canResume}`. `canResume` is
  the caller's Start on the destination.
- **Resume.** `POST /api/tasks/:id/resume-automation` and `POST
  /api/schedules/:id/resume-automation`, body (strict) `{expectedRevision:
  number}` (missing: `400`), make the caller the authorizer at that
  revision and return the task or schedule. A changed revision is `409
  automation_revision_changed`; a caller without Start `403
  destination_unavailable`; a task out of Backlog `409`.
- **Run now** (`POST /api/schedules/:id/run`) needs the caller's Start
  before anything is spawned (`403 destination_unavailable`).
- **Agent schedules** still spawn work without launching; a private one
  whose owner left the team pauses (`access_lost`).

**Shared app (#907).** Inside a team, new standalone tasks and schedules
send the chosen `visibility` (Team by default); tree members, duplicates and
edits send none. New tree sends its root's visibility. Start, Restart, Start
ready and Run now are disabled for `startEligibility.reason:
"destination_unavailable"`; without the hint (schedules, paged task lists)
a destination missing from `GET /api/connections` is unavailable, and
unknown while it loads. A `403 destination_unavailable` refreshes
connections and work without retrying. A reported `automation` pause shows
its reason, and a caller with `canResume` confirms `resume-automation` with
the revision on screen; `409`/`403` refresh and leave it paused. A task
`404` replaces cached detail with not found.

### Live sessions

Shared servers only ([ADR 0033](adr/0033-teams-v1.md) "Live
session", #900, [execution](execution.md#live-session-access)). Personal
mode is unchanged.

- **Initiator only.** A run attempt's live session (activity, conversation,
  requests, queue, links, messages and approvals) belongs to the verified
  initiator the attempt pinned at its claim ([starts](#starts)), or the
  verified authorizer of an unattended attempt, while that account stays
  an active member who sees the work. The initiator reads and interacts in
  person; the initiator's agents read only (`403 principal_forbidden` on
  writes, as before). Nobody else gets implicit access: other members,
  team and instance admins, other accounts' agents, worker-gateway
  machine agents (no account) and the initiator of a newer attempt (each
  attempt keeps its own initiator).
- **No attribution, no access.** An attempt without a trustworthy
  initiator (runs from before the Teams cutover, or launched in personal
  mode before the installation turned on shared access) and a session no
  attempt owns (an unowned
  observation) are closed to everyone. Caller-session hints never grant
  access.
- **One answer.** A hidden session, a task with no session and a hidden
  attempt all answer `404 {"code": "session_unavailable"}` on every live
  route, checked before any harness call. Hidden work stays `404` as
  before.
- **Routes.** `GET .../activity`, `GET .../requests`, `POST
  .../requests/:rid`, `POST .../messages`, the queue routes, `GET
  .../sessions/:attempt`, task session actions (`GET|POST
  /api/tasks/:id/actions...`), launch-link preview and attach, and `GET
  /api/connections/:connectionId/sessions/:id/context` serve the caller's
  team under these rules. Session context also admits a worker-gateway
  machine agent naming its own session on its own registration. Agent-run
  tasks' Stage questions follow visible-work rules.
- **Stop fence.** After a stop was requested for an attempt (`stop`, an
  owner's stop or a revocation's stop choice), messages, answers and queue
  writes are `409 run_stopping`; reads continue.
- **Link repair.** Only the initiator previews or attaches a session, and
  only one proven to belong to the attempt (the session the launch
  reported, or the harness's correlation of the attempt's marker);
  anything else is `404 session_unavailable` with nothing read.
- **Rename.** A title edit renames the harness session only when the
  editor may interact with it; otherwise the title change alone applies.
- **Run control.** `POST /api/tasks/:id/stop` is the initiator's (or, for
  work the owner sees, the machine owner's) [persisted stop](#machine-runs):
  `200 {...Task, stop}` when acknowledged or stopped, `202` with the same
  body while pending. `POST /api/tasks/:id/discard-run` on a `running` or
  `needs_input` run needs the initiator; `stop: true` also needs stop
  rights. `POST /api/trees/:id/target` skips (`harness`) a connection the
  caller cannot use.
- **Projections.** Task responses (`GET /api/tasks`, `GET
  /api/tasks/:id`, trees, ready work, refs, completion preview, CLI and
  MCP) keep progress for everyone who sees the work (`status`, `state`,
  `sessionActivity`, run times, counts, `startEligibility`, and the
  [published result](#published-results) `result`). For a viewer
  who may not read the current attempt they omit `session`,
  `externalSessionId`, `links`, `lastWordPreview`, `lastWordAt`,
  `lastError`, `launch.reason`, `launch.session`, `finalReply`, `usage`,
  `facts`, `sessionPush`, `sessionOperations` and `reported`. `sessions[]`
  keeps each attempt's state without its `session`, `title`, `links`,
  `createdAt` or `activeAt`; accepted
  evidence is projected like a published result; handoff and origin
  session refs show only when readable. Each session ref is decided by
  the attempt that owns it. Agent claim sessions stay visible, except a
  takeover of a launched session.
- **Access flags (#908).** Task responses (lists, detail, trees, ready
  work) carry `liveAccess: {read, interact}`: `read` when the caller may
  read the current attempt's live session (false before launch, for an
  unattributed attempt and for everyone but its initiator), `interact`
  when they may also answer, message and queue in person (never an agent
  credential). Detail `sessions[]` entries carry `readable` per attempt,
  and `GET /api/refs/resolve` carries `readable` on a resolved session
  reference. Personal mode sends none of them; a client inside a team
  treats a missing flag as denied.
- **Shared app (#908).** The app decides from these flags before mounting
  any session view or read: a denied viewer sees progress and a generic
  private notice, and sends no activity, request, queue, action, snapshot
  or stop request; rows, tree nodes, the palette, notifications and
  session links offer no session door and open the task instead. The
  initiator's Stop shows a pending (unconfirmed, maybe offline) stop.
- **Notifications.** Session-derived notifications (needs input, failed,
  follow-ups, sessions no task tracks) go only to the run's initiator, and
  none at all without one. Lists, groups, the stream and its replay show a
  member only the notifications they received; push rechecks the
  recipient's live access before sending. `waitingSessions` is empty and
  the needs-input badge counts only runs the caller may read.

### Machine runs

Shared servers only (#900; `404` in personal mode). The registration's
owner, in person or through their agent credential, controls runs on their
machine without reading them. Others who see the machine get `403
resource_forbidden`, others `404`.

| Request | Result |
| --- | --- |
| `GET /api/machines/{id}/runs` | `{runs: [{handle, connectionId, state, startedAt, stop, task?, initiator?}]}`: active runs (`launching`, `running`, `needs_input`). `task: {id, title}` and `initiator: {userId, displayName}` only when the owner sees the work; private work stays opaque. |
| `POST /api/machines/{id}/runs/{handle}/stop` | Stops that run. `202 {handle, stop}` pending or acknowledged, `200` once stopped, `409 operation_unavailable` (unsupported), `502 stop_failed` (failed), `409 run_not_active`, each with `stop`; `404 run_unavailable` for a handle not on this machine. |

- **Handles.** A run handle (`run_...`) is a random opaque name for one
  attempt. It never reveals the task, and it never names a replacement
  attempt.
- **`stop`** is `{state, disposition, requestedAt, updatedAt, errorCode?}`
  (null when no stop was requested). States:

  | `state` | Meaning |
  | --- | --- |
  | `pending` | Persisted, not acknowledged: the worker is offline, the acknowledgement was lost, or the launch is not confirmed yet. Retried on the same session after Stage observes it again. |
  | `acknowledged` | The harness accepted the stop. Not stopped until observed. |
  | `unsupported` | The connection declares stop unavailable. |
  | `failed` | The harness refused or failed it (`errorCode: "harness_error"`, no harness text). |
  | `stopped` | A terminal observation of that attempt arrived, or the launch was rejected before dispatch. |

- A repeated stop of a pending or acknowledged run changes nothing and is
  not sent again; an unsupported or failed one is retried.

### Teams

Shared servers only (`404` in personal mode). People
only (browser or CLI session). Errors use the account error shape:
`403 team_forbidden` (no access, non-disclosing), `409 last_team_admin`
(removing or demoting a team's last active admin), `409 account_conflict`
(already a member, an open invitation, or a team that already has members),
`404 account_unavailable` (no such active membership), `403 grant_unavailable`
(unusable invitation).

| Request | Credential and result |
| --- | --- |
| `GET /api/teams` | Human session. The caller's active memberships: `[{id, name, role}]`. |
| `GET /api/teams/{teamId}` | Human session. Checks a selection: `{id, name, role}` or `403`. Changes no session or other client. |
| `GET /api/teams/{teamId}/members` | Team admin. `[{userId, displayName, email, role, accountStatus}]` of active memberships. |
| `PATCH /api/teams/{teamId}/members/{userId}` | Team admin and `{role}` (`admin` or `member`). Returns `{teamId, userId, role, status}`. |
| `DELETE /api/teams/{teamId}/members/{userId}` | Team admin. Ends the membership, its team agent credentials and its direct machine and connection grants (a rejoin restores none); returns 204. |
| `GET /api/teams/{teamId}/invitations` | Team admin. History `[{id, email, role, status, createdAt, expiresAt}]`, newest first, with `beforeId` and `limit`. |
| `POST /api/teams/{teamId}/invitations` | Team admin and `{email, role}`. 201 `{id, teamId, email, role, url, expiresAt}`; the token is in the URL fragment. The outcome does not reveal whether the address has an account. |
| `POST /api/teams/{teamId}/invitations/{id}/replace`, `DELETE .../{id}` | Team admin. Replaces (201) or revokes (204) an open invitation. |
| `GET /api/admin/teams` | Instance admin. `[{id, name, createdAt, activated}]`, newest first, with `beforeId` and `limit`. No members or work. |
| `POST /api/admin/teams` | Instance admin and `{name}`. 201 `{id, name, createdAt, activated}`. The creator gets no membership. |
| `GET`, `POST /api/admin/teams/{teamId}/first-admin-invitations`, `POST .../{id}/replace`, `DELETE .../{id}` | Instance admin, while the team has never had a member. `POST` takes `{email}` and replaces any open first-admin invitation. After the first acceptance the team's admins manage invitations (`409`). |
| `POST /api/auth/invite/accept` | Human session and `{token}`, for the signed-in account the invitation is addressed to; needs no membership. Returns `{id, name, role}`. |

On a shared server, `POST /api/auth/invite/inspect` also returns
`teamName` and `role`, `POST /api/auth/setup/inspect` returns the default
team's `teamName` with `role: "admin"` (the claimant becomes instance admin
and that team's admin), and `POST /api/auth/invite` returns
`409 invite_sign_in` (invitation kept) when the address already has an
account: sign in and accept instead. `POST /api/account/agent-credential`
takes an optional `{teamId}` (without it, the sole-team rule above) and
binds the credential to that team; it returns `userId` and `teamId` with
the token and revokes only the caller's previous credential for that team.
`DELETE /api/account/agent-credential` takes the same optional `{teamId}`.
The `/api/admin/accounts` and `/api/admin/invitations` routes are instance
operations; an instance invitation is the default team's Member
invitation.

**Shared app (#905).** Team Admins of the tab's team get Manage team
(`/t/{teamId}/team/people` and `/team/invitations`): members with role
change and removal, and invitations with a role (Member by default),
history, replace and revoke. Instance Admins get Instance Admin (`/admin`:
Teams, People, Invitations), reachable with no membership; a new team opens
its page to invite the first Team Admin (always Team Admin), retried for
the same team if issuing fails. Direct routes are checked against the
active membership or instance role before any list loads and otherwise
show Access unavailable; the server still decides each change, and a
`409 last_team_admin` refreshes the rows. A change to your own membership
rechecks the tab's team at once. An invitation link's fragment is moved
out of history and held above the team routers before the account is
read, so it survives inline sign-in: signed out, a new address creates its
account and membership together (`409 invite_sign_in` switches to
sign-in); signed in as the invited address, the person accepts explicitly
with `POST /api/auth/invite/accept`; signed in as anyone else, they sign
out first. After acceptance the memberships are refreshed before the
joined team is opened.

### Machine and connection sharing

Shared servers only (#893, [ADR 0033](adr/0033-teams-v1.md)):
personal mode has no sharing routes (`404`) and no `access` fields. Every machine registration has one owner and starts
private to it. Migrated machines keep their legacy team-wide grant, so
every default team member keeps prior access until the owner revokes it.

- A **machine grant** (to a member or the whole team) permits using every
  current and future connection of the registration, listing its
  connections, harness setup and adding connections.
- A **connection grant** permits using that connection only: no machine
  grant, no siblings, no configuration, no resharing.
- Team admin and instance admin roles confer nothing here.
- Access is read from current grants on every request, never from cached
  defaults, and never depends on whether a machine is online.

Sharing routes take the team from the verified request scope
(`Stage-Team-Id`, [team selection](#team-selection)). Any team member may
call them: a registration of another team is `404`. They admit only
people, the owner in person; an agent credential or a worker gateway gets
`403 principal_forbidden`.

| Request | Result |
| --- | --- |
| `GET /api/machines/{id}/grants`, `GET /api/connections/{id}/grants` | `{resource: {kind, id}, grants: [Grant]}`, by ID. A machine's grants never include its connections' grants. |
| `PUT /api/machines/{id}/grants`, `PUT /api/connections/{id}/grants` | `{subject: {"kind": "team"}}` or `{subject: {"kind": "member", "userId": N}}`. `201 Grant` when added, `200 Grant` when an identical grant exists. The member must be another active member of the registration's team; a connection must be active (`409 connection_retired`). |
| `GET /api/machines/{id}/grants/{grantId}/impact`, `GET /api/connections/{id}/grants/{grantId}/impact` | What revoking would do now (#900): `{impactRevision, affectedRuns, runs: [{handle, connectionId}], accessLoss}`. Runs are opaque [run handles](#machine-runs), never their work. Changes no grant. |
| `DELETE /api/machines/{id}/grants/{grantId}`, `DELETE /api/connections/{id}/grants/{grantId}` | Optional `{disposition: "stop" \| "finish", impactRevision}`. `200 {accessLoss}`. When active runs would lose their destination access and no disposition was sent: `409 revocation_disposition_required` with `affectedRuns` (a count), and nothing changes. A disposition must carry the current `impactRevision` from the impact route; a missing or stale one is `409 revocation_impact_stale` with the current impact (same body as the impact route), and nothing changes. |
| `GET /api/machines/{id}/grants/recipients`, `GET /api/connections/{id}/grants/recipients` | `{recipients: [{userId, displayName}]}`: the team's active members other than the owner. No email, other memberships or instance people. |

```jsonc
// Grant
{ "id": 4, "resource": { "kind": "connection", "id": 7 }, "machineId": 2,
  "subject": { "kind": "member", "userId": 3, "displayName": "Bob" },  // or { "kind": "team" }
  "origin": "explicit",            // explicit | legacy (the migrated team-wide grant)
  "grantedBy": 2, "createdAt": "2026-12-14T09:00:00Z" }
// accessLoss: only members who actually lost use of a connection; deleting
// one of several grants loses nothing
{ "teamId": 1, "machineId": 2, "users": [4],
  "connections": [{ "connectionId": 7, "users": [4] }],
  "affectedRuns": 1,               // active runs whose initiator lost use or is unknown
  "disposition": "finish" }        // null when none was needed
```

Errors: `404 resource_unavailable` (unknown, removed, another team's, or a
resource the caller cannot use at all), `403 sharing_forbidden` (visible
but not owned: grantees cannot reshare), `400 invalid_subject`, `404
grant_unavailable`, `400 invalid_disposition`.

**Carrying out the choice (#900).** In the revocation's commit, under the
installation lock that start checkpoints share, the disposition is recorded
on every affected run's attempt. `finish` leaves the run under its
initiator's control while the initiator stays a member who sees the work
(live session access never needs the destination). `stop` records a
pending [run stop](#machine-runs), which fences new interaction (`409
run_stopping`) and any further dispatch, and is sent after commit. Either
way fresh starts on the lost destination are refused by the start checks.
A launch still in flight inherits the choice: a stop recorded before its
first dispatch rejects it back to Backlog; one recorded before its session
is confirmed is sent once the session is recorded. Removing a member
records no disposition: the owner can still stop the runs.

**Effective access on existing routes.** These routes are filtered by the
caller's access. Machine, pairing, enrollment key, harness setup and
connection setup routes are converted ([worker
registrations](#worker-registrations), #894) and serve the request's team,
as do `workspaces` and `directories` ([team catalog](#team-catalog), #895)
and `capabilities` and `resolve` ([starts](#starts), #898):

- `GET /api/machines` and `GET /api/machines/{id}` list only machines the
  caller owns or holds a grant on, each with
  `access: {use, addConnections, share, sources}`. A machine reached only
  through connection grants appears minimally as `{id, label, color,
  icon, formFactor, kind, online, status, connections, access}`, with only
  the granted connections. This view includes the effective color, icon and
  form factor and omits their overrides.
- `GET /api/connections` and `GET /api/connections/resolve` list only usable
  connections, each with `access: {use, configure, sources}`. A connection
  the caller can use but not configure is `{id, machineId, harness, label,
  active, configured, retiredAt, access}`: no settings, counts or new-task
  configuration.
- `sources` are `owner`, `machine_team`, `machine_member`,
  `connection_team` and `connection_member`.
- Both `access` objects carry `owner: {userId, displayName}`, the
  registration's owner, to everyone who sees the resource (minimal views
  included). For the owner in person only, `shared: {team, members}`
  summarizes the resource's own grants (a whole-team grant, and the number
  of member grants; a connection's excludes its machine's); it is absent
  for everyone else (#906).
- `GET /api/machines/removed` lists only the caller's own machines.
- Requirements:
  - Owner: `PATCH` and `DELETE /api/machines/{id}`, `POST
    /api/machines/{id}/update`, `DELETE /api/connections/{id}` (forget or
    retire), and, under the setup lock, disconnect, destructive setup
    actions and any settings change or setup action while the machine has a
    configured active connection of that kind (`403 owner_required` for a
    grantee).
  - Owner or machine grant: harness routes (`/api/harnesses...`,
    `/api/machines/{id}/harnesses...`) that add a connection of a kind the
    machine has none of, `POST /api/machines/{id}/ping`, connection
    `auto-complete`, `new-task-config`, `facts`, `directories`, `actions`,
    `POST .../workspaces`. Access is read again under the setup lock, so a
    grant revoked while the request waited refuses it.
  - Use: `capabilities`, `GET .../workspaces`, `observations`.
- Answers: `404` when the machine or connection is not visible, `403
  resource_forbidden` when it is visible but the caller lacks the right.
- A worker-gateway machine agent sees and reads only its own registration
  (`403` otherwise) and never mutates.

**Shared app (#906).** Settings › Connections and project workspace rows
show the owner and the caller's effective access from `access`; the owner
shares and revokes through the grant routes above (subject only, never
`/api/admin`). Minimal machine and connection views are filled with empty
defaults and offer no setup or owner actions. A revoke `409
revocation_disposition_required` leaves the grant in place. Pairing names the active team, and a code from
another team reads as ended.

**Shared app (#908).** Remove access reads the impact route first: a
failed read changes nothing and offers Retry. With affected runs the owner
must choose Let runs finish (`finish`) or Stop runs (`stop`), sent with the
`impactRevision` it saw; a `409 revocation_impact_stale` shows the current
impact and asks again, and a `409 revocation_disposition_required` (a run
started meanwhile) reads the impact again. The owner's machine panel lists
[machine runs](#machine-runs) and stops them by handle without reading the
session or the task; work the owner cannot see reads "Private run".

### Worker registrations

Shared servers only (#894, [ADR 0033](adr/0033-teams-v1.md) "One
device, many teams"). Personal mode pairs and joins as in
[Machines](#machines). Keep four things distinct: the physical **device**
(identified, never authorized, by its host fingerprint), the team
**registration** (one `machines.id`, owned by one member, in one team), the
harness **identity** a connection reports, and the **active connection**
(at most one per registration and kind).

- **Codes and keys are team-bound.** `POST /api/machines/pairings` and `POST
  /api/machines/enrollment-keys` bind the code or key to the request's team
  and the person who issued it. `GET`/`DELETE /api/machines/pairings/{id}`
  and the enrollment key routes see only the caller's own codes and keys in
  that team (`404` otherwise). A re-pairing `machineId` must be a removed
  registration of that team owned by the caller (`404` otherwise; `409
  machine_active` while joined).
- **Join rechecks the issuer.** `POST /api/worker/join` redeems in one
  transaction: the code is unexpired and unused, its issuer is still an
  active member with an active account, and a re-pairing target is still
  theirs. Any failure is `401 pairing_code_invalid` (or
  `enrollment_key_invalid`) and changes nothing. A new registration belongs
  to the code's team and is owned by its issuer (private until shared). The
  token is fresh and stored only as a hash.
- **Host fingerprints are scoped to the team.** A fingerprint matching a
  joined registration of the same team is `409 machine_active` and leaves
  the code unused (its label is named only to its owner). A matching removed
  registration is restored only when the issuer owns it (a migrated machine:
  when the issuer created it). A match in another team, or owned by another
  member, is never revealed, transferred or revived: the join adds a new
  registration. One host therefore joins several teams as separate
  registrations; see [runtime](runtime.md#one-device-several-teams) for the
  supported deployment.
- **Enrollment keys** follow the same rules. Rotating a joined
  registration's token (its worker is gone, ADR 0034) applies only to a
  registration of the key's team owned by its issuer.
- **Nothing moves between teams.** A rejoin never reassigns a registration,
  its connections, external sessions or workspace evidence to another team
  or owner. A harness identity seen on two registrations is treated as moved
  only when both have the same team and owner.
- **Machine agents act for their registration.** A worker gateway or the
  local agent socket resolves its registration's team (not the default
  team); a `Stage-Team-Id` naming another team is `403 team_forbidden`. A
  session it names as caller (`Stage-Caller-Session`) or as a journal,
  origin or claim session must be on one of its own connections: `403
  session_forbidden`. Worker channel ready snapshots keep only the
  registration's own connections, and setup writes from a replaced worker
  attachment are refused.
- **Removal** revokes that registration's tokens and closes only its
  channel; another registration on the same host keeps working.
- **Compatibility.** Pairing codes and keys created before the upgrade were
  scoped to the default team and their creator, and still redeem. A worker
  older than API v10 and channel protocol 4 shows **Needs update** until
  upgraded ([API v10 changes](#api-v10-changes)); its token still names one
  registration, so scope is unambiguous after the update. A host that should join another team needs a separate worker
  (see runtime); `stage worker join` on an already joined worker directory
  uses no code.

## Machines

A machine runs harnesses ([ADR 0002](adr/0002-machines-and-workers.md)). Machine 1 is the local machine, inside this server's process; its default label names where the server runs (the hostname, or the `STAGE_PUBLIC_URL` host in a container, else `Stage server`; [runtime.md](runtime.md#machine-profile-and-hosted-harnesses)), set once and kept across renames. A remote machine runs `stage worker` and is added by pairing, or unattended with an [enrollment key](#enrollment-keys). A machine keeps its id across leave and join ([ADR 0032](adr/0032-machine-identity.md), [ADR 0034](adr/0034-unattended-workers.md)): a join from a removed machine's host, or a code that re-pairs it, brings that machine back. Hierarchy: user, machines, harness connections, sessions.

```jsonc
// Machine
{
  "id": 2,
  "label": "work laptop",
  "color": "berry",              // effective preset (PATCH below lists them)
  "colorOverride": "berry",      // owner-selected preset, omitted for automatic color
  "icon": "arch",                // macos | arch | debian | ubuntu | windows | laptop | desktop | server: the owner's choice, else its OS when it has an icon, else its form factor; null unknown
  "iconOverride": "arch",        // owner's choice, omitted for automatic
  "formFactor": "laptop",        // laptop | desktop | server: the owner's choice, else the one the machine detected (local: at server start; remote: in its ready snapshot); null unknown (an older worker)
  "formFactorOverride": "laptop", // iconOverride when it is a form factor, else omitted
  "kind": "remote",              // local (id 1) | remote
  "online": false,               // local: always true; remote: live, ready worker channel
  "status": "offline",           // online | offline | negotiating | needs_update
  // statusReason, when present, explains negotiation or identifies which side to update
  "lastSeenAt": "2026-11-22T10:00:00Z",  // null for the local machine; remote: last worker contact (join, channel connect and disconnect, at most once a minute while connected)
  "version": "v1.5.0",           // the build it runs: the server's for local; null when unknown
  "os": "macos",                 // macos | linux | other, as the machine reports it (local: at server start; remote: in its ready snapshot); null unknown (an older worker)
  "distro": null,                // a Linux machine's os-release ID ("arch", "fedora"), reported like os; null unknown, not Linux or in a container
  "cli": "stage",                // the Stage CLI on its PATH: the server's own (local); the name its worker last reported (Stage-Worker-CLI); else inferred from version (stage-dev for a dev build, stage otherwise; the server's identity when no version)
  "cliInferred": false,          // true: cli is that guess (its worker never reported one); Settings says so beside the commands it names
  "createdBy": 1,                // the user who created its pairing code
  "createdAt": "2026-11-22T10:00:00Z",
  "connections": [{ "id": 7, "harness": "t3", "label": "env a" }],  // its active harness connections
  // the build it runs: the server's own for local (mode "", updatable false);
  // what a connected worker reports in ready; null while offline or for a worker that does not report it
  "build": { "identity": "stage-dev", "version": "0.0.0-dev.g1a2b3c4d5e6f", "commit": "<40 hex>", "channel": "dev",  // stable | dev
             "mode": "worker", "updatable": true },   // earlier workers can report headless or desktop
  // worker updates (ADR 0015); null for the local machine
  "update": {
    "policy": "notify",          // off | notify (default) | auto
    "status": "behind",          // up_to_date | behind | ahead | diverged | unsupported | unknown (offline, GitHub unreachable, unstamped main)
    "target": "<40 hex>",        // what it should run: main's commit (dev); main's version, or under a dev main the newest release main's commit contains (stable); null unknown
    "reason": "",                // why, for unsupported, unknown, ahead and diverged
    "last": null                 // the worker's latest run: {target, channel, state: running|succeeded|failed|rolled_back, check, startedAt, finishedAt, exit, message, logTail}
  }
}
```

Statuses are computed when read and when a worker becomes ready; nothing polls. Dev commits compare through GitHub's compare API (anonymous, cached per commit pair; `GH_TOKEN`/`GITHUB_TOKEN` when set). Under `auto`, a `behind`, updatable worker is sent its target when it becomes ready or its policy changes: once per target per server process, never a target whose last run failed or rolled back, never backward ([ADR 0015](adr/0015-worker-updates.md)).

Legacy workers with `build.mode` set to `desktop` or `headless` remain online but report `build.updatable: false` and `update.status: "unsupported"`. The reason explains how to [move the installation to Stage Worker](install.md#move-an-existing-worker). Manual updates return 409 `update_unavailable`.

### `GET /api/machines`
200 `{ "machines": [Machine] }`, machines not removed, by id (local first).

### `GET /api/machines/removed`
200 `{ "machines": [{ "id": 2, "label": "work laptop", "os": "macos", "lastSeenAt": "…", "removedAt": "…" }] }`: removed remote machines a pairing code can re-pair, most recently removed first (`os` `""` when unknown). Refused through a worker's agent gateway like other human routes.

### `GET /api/machines/{id}`
200 `Machine`. 404 unknown or removed.

### `PATCH /api/machines/{id}`
Owner only. Send one of four strict request bodies.

- `{ "color": "auto"|"berry"|"coral"|"copper"|"amber"|"lime"|"fern"|"mint"|"lagoon"|"sky"|"denim"|"violet"|"orchid" }` sets the preset for everyone who sees the machine. `"auto"` clears the override and restores the machine's original automatic preset. Send `color` alone.
- `{ "icon": "auto"|"macos"|"arch"|"debian"|"ubuntu"|"windows"|"laptop"|"desktop"|"server" }` sets the icon for everyone who sees the machine. `"auto"` clears the override and shows the detected one. Send `icon` alone.
- `{ "formFactor": "auto"|"laptop"|"desktop"|"server" }` sets the same icon from its form factors only, for older clients. Send `formFactor` alone.
- `{ "label"?: string, "updatePolicy"?: "off"|"notify"|"auto" }` requires at least one field. Stage trims `label` and requires 1 to 100 characters. A changed policy applies at once and `auto` may send an update. Machine 1 rejects `updatePolicy` with 409 `local_machine` (the server updates only when someone runs it).

200 `Machine`. 400 invalid or mixed color, icon or form factor request. 403 `resource_forbidden` for a grantee. 404 unknown or removed.

### `DELETE /api/machines/{id}`
Remove a remote machine. 204. Its token hashes are deleted, so its worker gets 401 on its next request. Its active connections retire as history under the rules of a replaced instance ([architecture.md](architecture.md#project-and-session-identity)): a connection something references (a binding, a session, a task or a schedule) keeps its tasks, sessions and bindings, never polled or launched on (409 `connection_retired`), and can be forgotten (`DELETE /api/connections/{id}`); an unreferenced one is deleted. Unlaunched tasks and schedules stay on the retired connection until moved. The row is kept, hidden, so history keeps its label; a later join from its host, or a re-pairing code, restores it ([pairings](#post-apimachinespairings)). 409 `local_machine` for machine 1. 404 unknown or already removed.

### `POST /api/machines/{id}/ping`
A round trip through the machine's worker channel. 200 `{ "machineId": 2, "latencyMs": 3, "version": "v1.5.0" }` (`version`: the build the worker reports). Machine 1 answers at once (`latencyMs` 0, the server's version). 409 `machine_offline` without a live channel, `machine_setup_starting` before ready, or `operation_unavailable` when the worker omits ping; 504 `lost_reply` when no reply came within 10s (the channel dropped or the worker did not answer); 502 with the worker's error `code` when it answered with an error. 404 unknown or removed.

### `POST /api/machines/{id}/update`
Body (strict) `{ "to"?: string, "check"?: bool }`. Asks a remote machine's worker to update itself (`worker.update`, [runtime.md](runtime.md#worker-updates)), regardless of policy. `to` defaults to the machine's `update.target`; otherwise a stable worker takes a published stable release (`X.Y.Z`) and a dev worker a full commit of `main`, either possibly older than what it runs. `check` runs `mise run check` before a dev build. 202 `{ "target": string }` once the worker started the update; its outcome arrives in `update.last`. 400 a malformed target, a commit not on `main` or an unpublished release; 409 `local_machine`, `machine_offline`, `machine_setup_starting`, `update_unavailable` (the worker cannot update itself, or does not report its build; message names the fix), `update_running`, `update_target_unknown` (no target and none known), `github_unavailable`, `operation_unavailable`; 504 `lost_reply` (unknown outcome); 404 unknown or removed. Refused through a worker's agent gateway.

### `POST /api/machines/pairings`
Create a one-time pairing code that adds a machine, or re-pairs a removed one. Body (strict, may be empty) `{ "label"?: string, "machineId"?: number }` (`label`: the new machine's name, default the name the worker suggests, else `Machine <id>`; for a re-pair it renames the machine, default its label). `machineId` names a removed machine (`GET /api/machines/removed`): the join restores it with its id, tasks, schedules and retired connections, whatever host joins. 201, `Cache-Control: no-store`:
```json
{
  "id": 12,                      // names the code in GET/DELETE /api/machines/pairings/{id}
  "code": "stage_pc_12_kq3...",
  "label": "desk",
  "expiresAt": "2026-11-22T10:10:00Z",
  "link": "https://stage.example.com/join#stage_pc_12_kq3...",
  "command": "stage worker join https://stage.example.com/join#stage_pc_12_kq3...",
  "cli": "stage",
  "install": "curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install-worker.sh | sh -s -- --version 1.4.0"
}
```
- `cli` is this server's identity (`stage`, or `stage-dev` for Stage Dev): the CLI name a worker installed with `install` has. `command` is `<cli> worker join <link>`.
- `install` installs [Stage Worker](install.md#join-a-worker) pinned to this server's build. Stable servers return `install-worker.sh … --version X.Y.Z`, dev servers return `install-dev.sh … --worker <commit>`. An unstamped version or modified tree returns `""`.
- The code works once, for 10 minutes. Only its SHA-256 is stored; this response is the only place it appears. The creating user (`GET /api/me`) becomes the machine's `createdBy`.
- `link` is `STAGE_PUBLIC_URL` + `/join#` + code: the server address and the code in one value. The code is in the fragment, which browsers and HTTP clients never send, so it stays out of proxy logs.
- 409 `public_url_required` when `STAGE_PUBLIC_URL` is unset: a worker needs an address it can reach. No code is created.
- `machineId`: 409 `machine_active` when that machine is still joined (remove it first), 409 `local_machine` for machine 1, 404 unknown.
- Like every route outside `/api/worker/*`, this sits behind the deployment's authenticating proxy.

### `GET /api/machines/pairings/{id}`
Where a pairing code stands, so Settings can show when its worker joins. 200 (never the code):
```jsonc
{ "id": 12, "state": "waiting", "expiresAt": "2026-11-22T10:10:00Z", "machineId": null }
// state: waiting (redeemable) | joined (machineId: the machine it added or restored) | expired
```
404 unknown, revoked, or pruned (codes used or expired over a day ago are deleted when the next code is created).

### `DELETE /api/machines/pairings/{id}`
Revoke a code that was not redeemed: it can no longer add a machine. 204. 404 unknown or already revoked. 409 `pairing_redeemed` when it already added a machine (remove the machine instead). Settings revokes a waiting code when its Add machine drawer closes.

### Enrollment keys

A reusable key that joins unattended workers: an init script or a container's start command runs `stage worker join <url> --key-file F` on every boot ([ADR 0034](adr/0034-unattended-workers.md)). Settings > Connections > Enrollment keys and `stage machine key add|ls|rm` manage them. Like every route outside `/api/worker/*`, these sit behind the deployment's authenticating proxy, and a machine token never reaches them through the agent gateway.

```jsonc
// EnrollmentKey
{
  "id": 4,
  "label": "build fleet",
  "createdBy": 1,                // the user who created it; machines it adds are created by them
  "createdAt": "2026-12-13T10:00:00Z",
  "expiresAt": "2027-12-13T10:00:00Z",  // null: never expires
  "maxUses": 10,                 // machines it may add; null: no limit
  "uses": 3,                     // machines it added (restoring or rotating one it knows is free)
  "updatePolicy": "off",         // update policy of the machines it adds; "": the default (notify)
  "lastUsedAt": "2026-12-13T11:00:00Z",  // null: never used
  "expired": false               // past expiresAt: it joins no machine
}
```

#### `GET /api/machines/enrollment-keys`
200 `{ "keys": [EnrollmentKey] }`, newest first. Never the key itself.

#### `POST /api/machines/enrollment-keys`
Body (strict, may be empty) `{ "label"?: string, "expiresAt"?: RFC 3339, "maxUses"?: number, "updatePolicy"?: "off"|"notify"|"auto" }` (`label`: trimmed, at most 100 characters; `expiresAt`: in the future; `maxUses`: at least 1). 201, `Cache-Control: no-store`: `EnrollmentKey` plus
```json
{
  "key": "stage_ek_4_m2q...",
  "url": "https://stage.example.com",
  "command": "stage worker join https://stage.example.com --key-file /run/secrets/stage-enrollment-key",
  "cli": "stage",
  "install": "curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install-worker.sh | sh -s -- --version 1.4.0"
}
```
- `key` (`stage_ek_<id>_<secret>`, 256 random bits) appears only here; only its SHA-256 is stored. `url` is `STAGE_PUBLIC_URL`; `command` is `<cli> worker join <url> --key-file <file>`; `cli` and `install` as for [pairing codes](#post-apimachinespairings).
- 400 invalid field. 409 `public_url_required` when `STAGE_PUBLIC_URL` is unset (no key is created).

#### `DELETE /api/machines/enrollment-keys/{id}`
Revoke a key: it joins no more machines. Machines it joined keep their own tokens. 204. 404 unknown or already revoked.

### Worker routes (`/api/worker/*`)

Called by `stage worker` on a remote machine, never by the UI. They are the only routes an authenticating reverse proxy passes through without user auth: the pairing code or enrollment key (join) or machine token is their auth ([runtime.md](runtime.md#worker-routes)). They still pass the request origin policy. Every worker route:

- except the channel GET and POST, requires `Stage-Api-Version` equal to the server's `apiVersion`; missing or different: 409 `{error, code: "api_version_mismatch"}`;
- except join, requires `Authorization: Bearer <machine token>`. Missing: 401 `machine_token_required` with `WWW-Authenticate: Bearer realm="stage-worker"`. Malformed, wrong, or its machine removed: 401 `machine_token_invalid` with `error="invalid_token"`. An unknown worker path needs a token before it gets 404.

A machine token (`stage_mt_<id>_<secret>`, 256 random bits) identifies a machine principal. The server stores its SHA-256 and compares in constant time. Using it on a non-worker `/api` route or `/mcp` gets 401 `machine_token_not_accepted`. Personal mode passes other authorization schemes through for authenticating proxies.

#### `POST /api/worker/join`
Redeem a pairing code or an enrollment key. Body (strict) `{ "code"?: string, "key"?: string, "label"?: string, "version"?: string }`, exactly one of `code` and `key` (both: 400; `label`: the worker's suggested name, used when the pairing has none; `version`: its build). Header `Stage-Machine-Fingerprint` (optional): the worker's fingerprint, 64 lowercase hex: an HMAC-SHA256 keyed by the identity the user passes (`--id`), else the OS machine id, else the worker dir's `host-id` file, over the Stage identity (and, unless keyed by `--id`, the worker directory); the raw id never leaves the host ([ADR 0032](adr/0032-machine-identity.md), [ADR 0034](adr/0034-unattended-workers.md)); malformed is 400. No `Authorization` header (400 if sent). 201, `Cache-Control: no-store`:
```json
{ "machineId": 2, "label": "desk", "token": "stage_mt_5_x7m...", "restored": false, "rotated": false }
```
With a `key` (see [Enrollment keys](#enrollment-keys)):
- A fingerprint held by a removed machine restores it (`restored: true`), as below.
- A fingerprint held by a machine still joined whose worker channel is not live (no session heard from within the channel timeout) gives it a new token (`rotated: true`): its old tokens are deleted and a leftover session closes; it keeps its id, label and active connections. While its channel is live: 409 `machine_active` (the worker retries until that channel times out).
- Otherwise it creates the machine, created by the key's creator, with the key's update policy, and counts one use. 409 `enrollment_key_used_up` when the key added as many machines as it allows (restores and rotations still work).
- 401 `enrollment_key_invalid` when the key is malformed, unknown, wrong, revoked or expired (indistinguishable).

With a `code`:
- A code with a `machineId` restores that machine. Otherwise a fingerprint held by a removed machine restores it (`restored: true`): it keeps its id and label (the code's label renames it), gets a new token, and its retired connections revive when the same harness instance reconnects there. A fingerprint held by a machine still joined is 409 `machine_active` ("This host is already joined as …": remove it, or run `stage worker leave` there, then join again); the code stays unused.
- Otherwise it creates the machine (`lastSeenAt` now, `version` as sent, the fingerprint kept) and its token; the token appears only here. 401 `pairing_code_invalid` when the code is malformed, wrong, already used or expired (indistinguishable; a failed attempt does not use the code up). Concurrent redeems of one code: exactly one succeeds.

#### `GET /api/worker/machine`
The machine the token names: 200 `Machine`. A worker uses it to check its token (401 `machine_token_invalid` means revoked).

#### `POST /api/worker/leave`
The machine removes itself (`stage worker leave`): 204, with the effects of `DELETE /api/machines/{id}` (token revoked, open channel closed, connections retired).

#### `/api/worker/harnesses...`
The token's own machine's harness setup (`stage worker harness`, [ADR 0034](adr/0034-unattended-workers.md)): `GET /api/worker/harnesses`, `GET .../{kind}/status`, `PUT .../{kind}/settings`, `POST .../{kind}/actions/{action}` and `DELETE .../{kind}/connection` are the [per machine routes](#per-machine-apimachinesidharnesses) for the machine the token names, with the same bodies, answers and errors (503 `machine_offline` or `machine_setup_starting` while its worker cannot answer). The token holder acts as that machine's operator: setup actions a user may run are listed and allowed (the agent gateway refuses setup changes).

#### `GET /api/worker/channel`
The worker channel's down half is a `text/event-stream` ([runtime.md](runtime.md#worker-channel)). Send inclusive integer bounds in `Stage-Channel-Protocol-Min` and `Stage-Channel-Protocol-Max`, with min at least 1 and max at least min. Invalid bounds return 400 `invalid_channel_protocol`. A disjoint range or a legacy worker with no range returns 409 `channel_protocol_mismatch` after token authentication. `Stage-Version` identifies the worker build. `Stage-Worker-Gateway` lists its agent gateway listener URLs, comma-separated. `Stage-Worker-CLI` names the Stage CLI on the worker machine's `PATH` (for example `stage-dev`); launch instructions and briefs for that machine name it ([ADR 0028](adr/0028-agent-surface.md)). An older worker sends none, and the server's own CLI name is used.

- `hello`: `{session, machineId, protocolRange: {min, max}, protocolVersion, kinds, channelKinds, heartbeatSec, timeoutSec}`. The version is the highest shared version. The server advertises `observe.batch` in `channelKinds`.
- `rpc`: an envelope `{ "id", "kind", "deadline"?, "connectionId"?, "call"?, "body"?, "error"? }`. Calls include `ping`, the worker's advertised `adapter.*`, `ops.*` and `connector.*`, and `cancel` for a caller that stopped waiting. [Request bodies and errors](execution.md#remote-machines).
- `: keepalive` comments every 15s.

A newer stream replaces the old session. Removing the machine closes it.

#### `POST /api/worker/channel`
The up half takes one envelope (at most 32 MiB), with `Stage-Channel-Session: <hello.session>`. `ready` carries `body: {kinds, channelKinds, upKinds?, connections: [{connectionId, traits}], details?, build?, os?, formFactor?, distro?}` (`os`: `macos`, `linux` or `other`, stored as the machine's `os`; an older worker omits it; `distro`: a Linux machine's os-release ID). It publishes or replaces capabilities after composition (204). `heartbeat` (every 15s) and `result` (reply by id) also return 204. A worker-initiated call gets a `result` envelope (200). Launch callbacks name the waiting request in `call`. When it stops waiting they get `call_ended`. A replaced or ended session returns 409 `channel_replaced`.

#### Worker observation

Both directions must be advertised for observation. The worker advertises
`observe.watch` in `ready.channelKinds` and `observe.batch` in
`ready.upKinds`. The main sends `observe.watch`
down, and the worker replies with its producer ID and optional
`releasedCursor`. The authenticated machine determines the scope of
both messages.

This watch follows two sessions on connection 8.

```json
{
  "epoch": "main-epoch",
  "generation": 12,
  "connections": [
    {"id": 8, "attention": true, "sessions": [{"id": "s1"}, {"id": "s2", "stale": true}]}
  ]
}
```

```json
{"producer": "worker-producer", "releasedCursor": 40}
```

Each watch replaces the complete set. An empty `connections` array clears
it. A generation orders snapshots within the server epoch. An identical
generation can be replayed. A session is fast by default, or stale with
`stale: true`. `attention` enables attention discovery for a connection or
marks a session already followed for attention.
The main includes `resample: true` to request an immediate full sample
after a gap, even when the set is unchanged.
The released cursor is the last cursor the worker has durably acknowledged
and removed from the outbox. It excludes records still in a sealed batch.
An absent cursor is zero. When a database restore leaves the main behind
this cursor, it records the missing range, catches up and requests resampling.

The worker POSTs `observe.batch` after attachment without a `call` field.
The batch `cursor` is its highest included record cursor. Cursors are
contiguous within the producer. A record carries the source `observedAt`
and an observation, a status change or a gap. An observation record scopes
the adapter's `Observation` by `connectionId` and `externalSessionId`.
Status records can signal an unavailable read or a stream error. An empty
`streamError` clears the previous error. `attention` marks an attention
sample, and `quiet` suppresses attention notifications during seeding. A gap
carries the count and time range of lost samples.

This batch reports a gap before the next observation.

```json
{
  "producer": "worker-producer",
  "cursor": 42,
  "records": [
    {
      "cursor": 41,
      "observedAt": "2026-11-27T02:31:00Z",
      "gap": {"from": "2026-11-27T02:30:00Z", "to": "2026-11-27T02:31:00Z", "count": 3}
    },
    {
      "cursor": 42,
      "connectionId": 8,
      "externalSessionId": "s1",
      "observedAt": "2026-11-27T02:32:00Z",
      "observation": {
        "session": {"connectionId": 8, "externalSessionId": "s1"},
        "project": "workspace-1",
        "state": "done",
        "active": false,
        "updatedAt": "2026-11-27T02:31:58Z",
        "executionId": "run-1"
      }
    }
  ]
}
```

```json
{"cursor": 42, "resample": true}
```

The acknowledgement returns the durable contiguous cursor, which may cover
only a prefix if a write fails. The worker retries the sealed records until
acknowledged. Stale or permanently rejected records are consumed, including
records for retired connections. The main rejects an unbound or fenced
producer, or a batch that names another machine's connection. A retry after
a lost acknowledgement returns the committed cursor. `resample` reports
that the main has requested a fresh watch sample after a gap.
[Batch and outbox limits](runtime.md#worker-observation-files)

#### `/api/worker/gateway/api/...` and `/api/worker/gateway/mcp`
A worker's agent gateway forwards the local `/api/...` and `/mcp` requests of agents on its machine here ([runtime.md](runtime.md#agent-gateway)), any method, with the machine token and `Stage-Api-Version` (the worker route checks above apply first). The server serves the rest of the path as that same request on its own `/api` or `/mcp`, with the same handlers, bodies, statuses and streams, and with the token's machine as the forwarding machine: writes record it as `sourceMachineId` ([Users](#users)). The `Authorization` header is dropped before the inner request; `Stage-Caller-Session` and body caller fields (`callerSession`, `sourceSession`, `originSession`) pass unchanged.

- Machine management and harness setup changes return 403 `gateway_forbidden`. This covers both the local `/api/harnesses/...` and the per-machine routes. Machine inventory and harness status remain readable.
- Shared gateway requests require a valid private-socket attestation in
  `Stage-Private-Worker-Gateway` along with the machine token. See
  [Agent gateway](runtime.md#agent-gateway).
- `POST /api/connections/:connectionId/observations` pushes only for the forwarding machine's own connections; another machine's is 403 `gateway_forbidden`.
- `/api/worker/*` and any path that is neither `/api/...` nor `/mcp`: 404.

## Harness connections (API v6)

The descriptor's `setup` defines settings `fields`, connection `actions` and a boolean `disconnect`. Settings and actions share the [field schema](#declared-actions-and-facts). A harness can provide its own setup panel. An unknown kind is 404. When the machine disallows the kind, these routes return 409 `harness_unavailable` with the machine's reason. A kind without a connector on the machine also returns 409. Pairing or connecting can create the first connection.

### `GET /api/harnesses/{kind}/status`
200 `HarnessStatus`:
```json
{
  "kind": "t3",
  "name": "T3",
  "connectionId": 1,
  "configured": true,
  "connected": true,
  "lastError": "",
  "state": "connected",
  "phase": "connected",
  "reason": "",
  "fields": [{ "id": "url", "value": "http://127.0.0.1:3773", "set": false, "source": "default" }],
  "actions": [{ "id": "pair", "available": true }, { "id": "auto-pair", "available": false, "reason": "The t3 CLI was not found on this machine." }],
  "facts": [{ "id": "publicUrl", "label": "Browser URL", "value": "http://127.0.0.1:3773", "link": "http://127.0.0.1:3773", "copyable": true }],
  "sync": { "lastError": null, "lastFullSyncAt": "2026-11-08T10:00:00Z", "running": false, "startedAt": null, "projects": 0, "sessions": 0 },
  "details": { "...": "the harness's own setup state, below" }
}
```
- `connectionId`, `configured`, `connected`, `lastError`: as in health, from the same connector (`lastError` and `reason` are omitted when empty). `state` is a harness-defined word (Codex: `connected`, `not_connected`, `signed_out`, `unreachable`, `not_installed`; OpenCode: `unconfigured`, `connected`, `unavailable`, `rejected`; T3: T3State). `reason`: why it is not connected.
- `phase` is `disconnected`, `needs_setup`, `connecting`, `connected`, `degraded` or `unavailable`. Optional `facts` carry display values. Optional `fix` carries `{text, command?}`. Stage displays the fix and offers to copy its command.
- `GET /api/connections/{id}/facts` returns `{facts: []}` or the last saved connected status facts. The read works while the worker is offline and returns 404 for forgotten connections.
- `fields`: each setting's current value (`source`: `saved` or `default`). No environment variable sets a field. A secret's `value` is always `""`; `set` says whether one is stored.
- `actions` reports current setup action availability with a reason and optional error code for an unavailable action.
- `sync`: Stage’s last setup error, last successful full sync and current full sync progress. The error and timestamps can be null.
- `details`: the harness's setup panel state (T3: the T3 details; OpenCode: the OpenCode details; Codex: the Codex details). Generic clients ignore it.
- Refreshes a stale probe first (bounded, T3: 3s; OpenCode health check: 4s; Codex: the daemon CLI's 20s). Codex reuses a probe for 5s; `?refresh=1` forces one.

### `PUT /api/harnesses/{kind}/settings`
Body: one strict JSON object keyed by setup field id; `null` resets a setting to its default. 200 `HarnessStatus` (freshly probed), plus `replaced` (the retired connection, as in `GET /api/connections`) when the change retired the active connection. 400 invalid or unknown field. 409 the harness's own conflicts (below).

### `POST /api/harnesses/{kind}/actions/{action}`
Use this route for setup before a connection ID exists. The request body is the action input object. An empty body means `{}`. Success returns the existing `HarnessStatus` with the action message, optional link and the replaced connection record when applicable. For an existing connection, the scoped route below returns the action result directly.

### `DELETE /api/harnesses/{kind}/connection`
Forget the connection's credentials; the connection keeps its identity, tasks and history. 200 `HarnessStatus`. 409 when the descriptor's `setup.disconnect` is false.

### Per machine (`/api/machines/{id}/harnesses...`)
`GET /api/machines/{id}/harnesses`, `GET .../{kind}/status`, `PUT .../{kind}/settings`, `POST .../{kind}/actions/{action}` and `DELETE .../{kind}/connection` are the routes above for machine `{id}`; `/api/harnesses...` is machine 1 (this server). Unknown or removed machine: 404. A remote machine's setup runs on its worker ([execution.md](execution.md#remote-machines)): credentials stay there. When its worker cannot answer: 503 `{error, code}` with `machine_offline` (not connected, or no reply in time), `machine_needs_update` (another API version, or a worker without this harness's setup) or `machine_setup_starting` (connected, still composing its setup; retry). Health and `GET /api/harnesses` report an offline remote connection as not connected with the offline reason as `lastError`. A remote machine's connection is created by its first pairing or connect.

## T3 connection, sync

T3's setup: fields `url`, `publicUrl` and `adminToken` (secret), actions `pair` (`{code}`) and `auto-pair` (`{}`), disconnect.

### T3 details
`GET /api/harnesses/t3/status` `details`:
```json
{
  "connected": true,
  "state": "connected",
  "t3Url": "http://127.0.0.1:3773",
  "connectionId": 1,
  "publicUrl": "http://t3.example.com:3773",
  "t3UrlSource": "default",
  "environmentId": "env_123",
  "clientId": "mcp_client_abc",
  "tokenExpiresAt": "2026-12-08T10:00:00Z",
  "adminTokenConfigured": true,
  "reachable": true,
  "checkedAt": "2026-11-08T10:00:05Z",
  "probeError": null,
  "t3": { "environmentId": "env_123", "label": "controlbox", "serverVersion": "0.1.9" },
  "autoPair": { "available": true, "reason": null }
}
```
`environmentId`, `clientId`, `tokenExpiresAt`, `checkedAt`, `probeError`, `t3` and `autoPair.reason` are nullable.

- `connected`: a valid token T3 has not rejected (same as the T3 entry of `/api/health` `harnesses`). T3 is configured only when paired: a stored token or a saved admin token. An unpaired T3 is never contacted in the background (no probes or sync until paired).
- `state` (T3State), the first problem in this order: `unreachable` (nothing answered as T3 at `t3Url`), `unpaired` (no token), `expired` (token past expiry), `rejected` (T3 answered 401 to the token), else `connected`.
- `t3UrlSource`: `settings` (saved through the `url` setting) or `default` (`http://127.0.0.1:3773`). `publicUrl` is the saved Browser URL (`publicUrl` setting), else `t3Url`. `adminTokenConfigured`: an admin token is saved.
- `reachable`, `checkedAt`, `probeError`, `t3`: the last unauthenticated probe of `{t3Url}/.well-known/t3/environment` (`probeError` is a short reason such as `connection refused`, `timed out`, `not a T3 server (HTTP 404)`). Probes are cached 10s, success or failure, and concurrent refreshes share one request. The status route refreshes a stale probe (waiting at most 3s); `/api/health` never probes.
- `autoPair`: whether the `auto-pair` action can work. `reason` when not: `not_local` (`t3Url` is not loopback: `localhost`, `127.0.0.0/8`, `::1`), `cli_not_found` (no `t3` CLI: `T3_BIN`, then `PATH`, the login shell's `PATH`, `~/.local/bin`, `~/.bun/bin`, `~/.local/share/pnpm`, `~/.npm-global/bin`, `~/.volta/bin`, `/usr/local/bin`, `/opt/homebrew/bin`; a refreshed status that finds none re-reads the login shell's `PATH`, at most every 5s, so a CLI installed after Stage started is found without a restart), `fake` (`T3_FAKE=1`). The UI then offers T3's installer (`curl -fsSL https://t3.codes/install.sh | sh`) and Check again.
- `sync`: the running full sync (`projects` and `threads` mirrored so far); all zero when none runs.
- `connectionId`: this machine's active T3 connection (0 when none). It changes when another T3 replaces it.

Instances: each T3 environment is its own harness connection (`GET /api/connections`); one T3 connection is active per machine at a time (these routes set up the local machine's). There is no default harness: a fresh install has no T3 connection until the first successful pairing creates one (or a refreshed status finds a valid token and the T3 identity). The first successful pairing stamps the active connection with that environment (a server paired before identities existed is stamped the first time it reads a valid token and the T3 identity). While paired, the T3 URL may change only to an address serving the same environment. Pairing a different environment replaces the connection: the old one retires with its tasks, sessions, bindings and mirror (history only: never polled, linked or launched on again), a new connection becomes active, and backlog tasks and schedules require explicit reselection. Discovery places workspaces on the new connection using stored identity evidence. Pairing a retired connection's environment again revives it (its bindings and tasks come back). Moved instances: when a disconnected T3 connection's environment is active and connected on another machine (the T3 was paired again from a worker), the server retires the disconnected one onto it: the default connection prefill moves there, and tasks and schedules keep their original destination. It checks at startup, every full sync interval (5 minutes), after a pairing, when a worker connects and after `POST /api/sync`; it never retires a connection on an offline worker (its state is unknown) or one that is still connected.

### Action `pair`
Paste fallback: exchange a pairing code from `t3 pair` for a token.
Body: `{ "code": "ABCD-1234" }`. 200 `HarnessStatus`, plus `replaced` when this pairing reached another environment and replaced the active connection. 400 empty code. 502 pairing failed. A success starts a full sync in the background (watch `sync`).

### Action `auto-pair`
Pair with no code: runs `t3 auth pairing create --json --label "<client name> mcp" --ttl 5m --scope ...` (the full-access scopes) with the `t3` CLI on the server's machine (15s limit) and redeems the code like `pair`. Body `{}`. 200 `HarnessStatus` (with `replaced` like `pair`). 409 auto-pair unavailable (`autoPair.reason`, named in `error`). 502 T3 is not answering at `t3Url` (checked first, so nothing is minted), or the CLI or the pairing failed (its error in `error`; a T3 with a custom `T3CODE_HOME` can make the CLI mint for another instance: pair with a code instead).

### Disconnect (`DELETE /api/harnesses/t3/connection`)
Disconnect: forget the stored token, the T3 URL, the Browser URL and the admin token, and stop syncing. The connection record keeps its environment: pairing the same T3 resumes it, pairing another replaces it (see Instances). Tasks, projects, bindings, journals and mirrored data stay; nothing is sent to T3, so the token stays valid there until it expires. Active T3 tasks keep running in T3, untracked until a pairing. No body. 200 `HarnessStatus` (`unpaired`). Idempotent. Never locked.

### Settings (`PUT /api/harnesses/t3/settings`)
Body: any of `{ "url": string | null, "publicUrl": string | null, "adminToken": string | null }`, at least one; `null` clears. `url`: the T3 URL (cleared: `http://127.0.0.1:3773`). `publicUrl`: the Browser URL for Open in T3 links (empty: the T3 URL). `adminToken`: optional secret that lets Stage renew the T3 token automatically; never returned. A URL must be `http(s)://host[:port]` (no path, query or credentials; a trailing `/` is dropped). 200 `HarnessStatus` (freshly probed). 400 invalid field or empty body. 409 only while paired, when the new `url` does not serve that environment (`This stage server is paired with T3 '<label>'. Disconnect it first, then change the URL and pair the other T3; its tasks stay here, read-only.`) or nothing answers there to check it. Unpaired, any URL is accepted. A change applies at once (the MCP session reconnects; the token is kept) and survives restarts. On a worker the admin token stays in the worker's credentials file (like the T3 token); the URLs are stored on the main server. `stage harness t3 set` writes the same settings.

### `POST /api/sync`

A mixed-harness sync refreshes connections independently. A partial success includes `unavailableConnections` with the IDs that could not finish. Only configured connections sync; there is no default T3 endpoint.
Refresh workspace catalogs, organize newly discovered rows and refresh task-owned sessions. External active-session discovery belongs to the notification watcher. Sync does not sweep historical sessions. Synchronous.
On a shared server it syncs only the caller's team connections the caller may use ([team catalog](#team-catalog)).

## Logical project groups

- `GET /api/project-groups?archived=false|true|all` returns
  `{groups: [...]}`. The default includes all unarchived groups, even
  empty or retired-only groups.
- `GET /api/project-groups/:id` accepts a project ID or legacy alias.
  Human responses include `id`, `title`, `archivedAt`, `aliases`,
  `lastActivityAt`, `state`, `members`, `relatedProjectIds` and
  `recentMachineIds`: its members' machines that have task activity, the
  latest first, by the same rule as `lastActivityAt`. State is `empty`,
  `retired` when every member's connection is retired, or `current`
  when at least one member has an active connection. Related IDs share
  strong workspace evidence and can be reviewed manually.
- Each member has `connectionId`, `workspaceId`, `machineId`,
  `title`, `path`, `catalogState` (`listed`, `missing`,
  `archived`, or `retired`) and `blockedReason` (why the harness will not
  start a session in a listed member, `""` when nothing known stops it).
  These are stored catalog observations.
  Current destination eligibility comes from the destination projection.
- Scoped agent group reads return the shared `id`, `title`,
  `archivedAt` and `aliases`. The destination response on
  `GET /api/projects?view=destinations` and MCP `list_projects` includes
  these summaries in `groups`. Destination summaries and human catalog
  rows include `groupProjectId`, the workspace's project. Destination
  summaries omit the legacy binding's project, which a membership edit
  leaves behind. Human catalog rows keep it as `projectId`.
- `POST /api/project-groups/membership` lets an active member or a
  scoped agent preview an edit with `{connectionId, workspaceId, targetProjectId}`.
  Supply an existing project ID to group the row there. Use null to
  separate the row into a new project. The preview names the source and
  target (or suggested new title) and returns a `previewToken`. Repeat the
  same request with that token to apply atomically. A 409
  `preview_changed` includes the updated preview. A successful edit
  returns `applied: true` and both project IDs. Agent responses omit the
  workspace `path`, also in the 409 preview.

Task and schedule filters and snippet scopes use the project IDs on their
records. Group edits operate on one catalog row at a time. Existing project
IDs, aliases and recorded work stay addressable.

## Projects

Stage owns project IDs, titles and archive state. Creating a project needs no
harness. Discovery organizes catalog workspaces through evidence-based
[grouping](discovery.md). Project IDs in paths, bodies and filters also
accept merged aliases. Responses use the surviving ID.

`Project` is `{id, title, bindings, aliases, archivedAt, createdAt, createdBy, sourceMachineId, updatedAt, lastActivityAt, origin, importedAt, repos}`.
`aliases` lists `{id, title, mergedAt}`. Project `origin` is `discovered` or
null. `repos` lists distinct normalized origin remotes from active bindings.
Activity includes tracked sessions, tasks and journals.

`ProjectBinding` is `{id, projectId, connectionId, machineId, harness, externalProjectId, title, workspace, revision, status, observedWorkspace, connectionActive, connectionLabel, primary, rule, remote, subpath, fileHost, evidenceAt, facts}`.
`status` is `available`, `missing` or `changed`. `rule` is `manual`, `new`,
`remote`, `local` or `moved`. `fileHost` and `evidenceAt` may be null.
Workspace `facts` use the declared fact shape. Stage adds an archive fact
when the harness archived the workspace.

- `GET /api/projects?archived=false|true|all` returns `{projects: Project[], imports: [{connectionId, harness, count, at}]}`. `imports` counts, per connection, projects discovery created in the last seven days.
- `POST /api/projects` takes only `{title}` and returns 201 Project. The trimmed title is required. The old `bindings` field returns 400. To add a workspace, preview and confirm a separate [membership edit](#logical-project-groups).
- `GET /api/projects/:id` returns Project or 404.
- `PATCH /api/projects/:id` takes `{title?, archived?}` and returns Project. An omitted field keeps its value; a present `title` must be nonblank.
- Scoped agent callers get the project summary from create and update.

Scoped agent reads return project summaries and the scoped destination
projection. Human callers get the same projection with
`GET /api/projects?view=destinations`. It includes `destinations`, an array
of `{connectionId, workspaceId, title, connectionLabel, machineLabel,
discriminator?, groupProjectId?, available, reason?}`. Use the exact
pair of an available destination for selection. A listed workspace its harness
will not launch in (for example, a folder not trusted in Claude Code) has
`available: false` and `reason` in the harness's words. A short discriminator distinguishes repeated display
labels. The projection includes eligible rows without historical bindings
and omits paths, native IDs, evidence and discovery diagnostics. Project
summaries include identity and aliases. Human project history retains
recorded binding fields for provenance.

### Workspace discovery and project identity

`Workspace` is `{connectionId, workspaceId, externalId, title, workspace, available, importable, harnessArchived, blockedReason, activeAt, lastTaskAt, projectId, groupProjectId, bindingId, primary, fileHost, canonicalPath, remote, subpath, identityKey, evidenceAt, evidenceSource, declined, resolution}`.
An empty `workspace` is a valid pathless row. `blockedReason` says why the harness will not start a session in a listed row (`""` when nothing known stops it); such a row is not an eligible destination ([discovery](discovery.md#eligibility)). `lastTaskAt` is when Stage last created a task pinned to the row on that connection, archived tasks included and scheduled runs excluded; it is set only by `GET /api/connections/{id}/workspaces` (null elsewhere and for rows with no task), and the task form orders workspaces by it after the project's own. `projectId` and `bindingId`
are null for unbound rows. `resolution` is `{outcome, reason, rule, candidates}`.
Outcomes are `bound`, `join`, `new` and `review`. Review reasons are
`suggested`, `ambiguous`, `declined` and `moved`. `candidates` lists project IDs.
See [storage](storage.md#project-identity) for persisted values.

| Route | Request | Result |
| --- | --- | --- |
| `GET /api/connections/:connectionId/workspaces` | Live refresh by default, or `?refresh=false` for a cached read | 200 `{workspaces: Workspace[], inventory: {state, refreshedAt, lastError}}`. 404 for unknown or forgotten connections. |
| `GET /api/projects/:id/events` | Latest project identity events | 200 `{events: [{id, type, text, createdAt, createdBy, actor, cause, sourceMachineId}]}`, newest first, up to 100. `type` is `workspace_moved`, `project_merged`, `project_split` or `workspace_added`. `actor` and `cause` follow [work attribution](#work-attribution); events recorded before migration 0049 have a null actor and cause. |

Each `workspaceId` names the exact connection, native ID and reported
location. It stays stable across refreshes and membership edits. A
different root or connection has its own selector.

`ready` means a complete refresh succeeded, including an empty result.
`pending` means the connection has no refresh result yet. `refreshing` means
a refresh is running. `stale`, `offline`, `unavailable` and `retired` distinguish
refresh failure, an offline machine, loss of access and replacement. These
states can carry last-known rows with `available: false`, except `offline`:
its rows keep their availability from the last complete refresh (all
unavailable when a refresh failed before the machine went offline), so work
can be planned there. A failed refresh while the machine is offline is not
recorded in `lastError`. A task or schedule pinned to an offline workspace
defers model, mode, permission and option validation until launch. Adding
images still requires a live capability check. Starting a pinned task returns
409 `connection_unavailable` until the machine is back. `refreshedAt` records the most
recent complete refresh and `lastError` records the most recent failure
until a refresh succeeds. Live refresh can return 409 `connection_retired`
or `connection_unavailable`, or 502 on a harness inventory failure.

### Add a workspace

`POST /api/connections/:connectionId/workspaces` asks the connection's
harness to add a workspace ([ADR 0012](adr/0012-harness-workspace-add.md)).
Humans and scoped agents may call it. The body is
`{sourceId, input?, requestId, projectId?, confirmed?}`:

- `sourceId` names one of the connection's `workspaceSources` from
  [capabilities](#get-apiconnectionsconnectionidcapabilities). Each source is
  `{id, label, help?, input: Field[], confirm?, availability}`, where a field
  uses the declared action field shape and may have kind `path`.
- `input` is an object validated against the source's fields (omitted or
  null: `{}`).
- `requestId` (required, at most 256 bytes) is the caller's retry key.
  Reuse it to retry the same request.
- `projectId` moves the added workspace into that project with the same
  membership edit as `POST /api/project-groups/membership`.
- `confirmed: true` is required when the source has `confirm` text.

Stage checks the request before the harness sees it:

| Status | When |
| --- | --- |
| 400 | missing `requestId` or `sourceId`, invalid input, missing confirmation, or a harness validation error |
| 404 | unknown or forgotten connection, unknown source, or unknown `projectId` |
| 409 | retired or unavailable connection, `workspaceAdd` or the source unavailable (`operation_unavailable` with the reason), `harness_busy` (the harness changed nothing, for example Claude Code holding its state lock; retry), or `membership_failed` |
| 502 | harness failure, or `workspace_not_listed` when the next inventory refresh does not list the returned workspace |
| 504 | `outcome_uncertain`: a lost worker reply, the 5-minute deadline, or the harness could not confirm |

After the harness answers, Stage refreshes the connection's inventory,
resolves the row by native ID and root, and groups it like any discovered
workspace. 201 returns `{workspace, group: {id, title}, existing,
message?, facts?}`. `workspace` is the destination projection
(`connectionId`, `workspaceId`, `title`, `connectionLabel`,
`machineLabel`, `groupProjectId?`, `available`) plus `path`
for humans. `existing` is true when the harness already had the target.
Agent responses omit `path`, `message` and `facts`.

Each success records a `workspace_added` project event on the group with
the actor and a `workspace_add` cause carrying `requestId` and the caller
session. A `membership_failed` 409 means the workspace was added but not
moved; retrying with the same `requestId` is safe. T3 adds folders, clones
and new projects ([T3 workspace sources](execution.md#t3-workspace-sources)).
OpenCode adds existing folders ([source `folder`](execution.md#adding-folders)).
Codex trusts folders ([source `trust`](execution.md#codex-adapter)). Claude
Code trusts folders ([source `trust`](execution.md#claude-code-adapter)).

### Browse folders

`GET /api/connections/:connectionId/directories?path=&hidden=` lists the
child folders of `path` on the connection's host, through the declared
`directoryBrowse` operation. Use it to pick a `path` field's value. An
empty `path` opens the harness's default start. `path` must be absolute
and at most 4096 bytes. `hidden=true` includes dot-named folders (default
false). The response is `{path, parent, entries: [{name, path}],
truncated}`: folders only, sorted by name ignoring case, at most 500
(`truncated` when more exist), with `parent` `""` at the root. Browsing
reads only and is `Cache-Control: private, no-store`.

Only people may browse: the personal operator and
active shared members and admins. Agent credentials, MCP tool calls,
private agent sockets and worker agent gateways receive 403
`principal_forbidden` ("Browse folders from the Stage app. Agents type
paths."). There is no MCP or CLI equivalent.

400 means invalid input or the harness refused the folder (missing, a
file, unreadable), in the harness's words. 409 `operation_unavailable`
gives the harness's reason it cannot browse, or that the worker needs an
update. 502 `directory_browse_failed` means the listing failed. An offline
worker answers like any worker route.
[Folder browsing by harness](execution.md#folder-browsing)

### Retired workspace routes

The following routes return 410 with `{error, code: "removed"}`.
The `error` field names the replacement.

| Retired operation | Replacement |
| --- | --- |
| `PUT /api/projects/:id/binding`, `DELETE /api/projects/:id/binding`, `DELETE /api/projects/:id/bindings/:bindingId` | Move or separate the exact workspace with `POST /api/project-groups/membership`. |
| `PUT /api/projects/:id/bindings/:bindingId/primary` | Select `connectionId` and `workspaceId` on the task or schedule. |
| `POST /api/connections/:connectionId/resolve` | Refresh with `POST /api/sync` and read `GET /api/connections/:connectionId/workspaces`. |
| `POST /api/projects/:id/merge`, `POST /api/projects/:id/split`, `POST /api/connections/:connectionId/workspaces/decline` and `.../undecline` | Edit membership one workspace at a time with `POST /api/project-groups/membership`. |
| `GET /api/workspaces/review`, `POST /api/projects/:id/merge-dismissals` | Read `GET /api/project-groups`. Existing distinct groups already represent separate membership. |
| `GET /api/connections/:connectionId/projects`, `GET /api/shared-paths`, `POST /api/projects/:id/bindings/:connectionId/match` | Read `GET /api/connections/:connectionId/workspaces`. |
| `PUT /api/shared-paths` | Use `POST /api/project-groups/membership`. |

### Workspace route authorization

In personal mode, the implicit operator uses the human product routes.
During `setup_pending`, product routes are closed to humans and agents.
In claimed mode, active human members and admins can create or edit projects,
change group membership, read or refresh inventory and browse a
connection host's folders. The retired routes keep human admission, so
410 guidance is returned only after admission.

Scoped agents can read project and group summaries, project events and the
exact destination projection, create, rename and archive projects, preview
and apply group membership edits, add workspaces, fetch scoped capabilities, and use the
allowed task and schedule operations
([ADR 0011](adr/0011-agent-operation-parity.md)). Their project and
membership responses omit raw paths. Raw inventory, `POST /api/sync`
and folder browsing require human admission. Named session reference
lookup and context retain agent access under the existing transport
scope. Declared actions also enforce their caller policy.

### Harness and connection records

- `GET /api/harnesses`: the harness kinds this server knows and what this machine can run: `{machine: {id, label, createdBy, profile: {kind, localProcesses}}, harnesses: [{kind, name, localProcesses, sessions, stateReasons, closures: [{signal, provenance, setting, completed, via}], linkSchemes, webAddress?, unlistedRequests?, setup: {fields, actions, disconnect}, attribution: {metaKeys, env?, precedence?: {owns?, yields?}, origin?: {env?}}, launch, wraps?: {origins}, available, reason?, connectable, localSetup?: {available, reason?}}]}`. `setup` and `connectable`: see [Harness connections](#harness-connections-api-v6). `launch`: `reserved` or `correlated`, how a launch learns its session identity ([launch identity](execution.md#launch-identity)). `attribution`: how the harness names an agent's session: `metaKeys` are MCP `_meta` keys it sends per call, `env` the variable it sets to the session id in agent processes, which the CLI and stdio MCP read (see [Agent interface](#agent-interface)). `precedence` ranks `env` when several harness variables are set: `owns` and `yields` are `[{env, value?}]` conditions (`value` absent: any non-empty value). `origin`: the harness records the client that started each session, so another harness may wrap it; `env` is the variable holding that origin in its agents (Claude Code `CLAUDE_CODE_ENTRYPOINT`). `wraps`: the harness runs other harnesses' sessions and leaves these `origins` in them (T3: `t3-code`, `T3 Code`); Stage refuses to track such a session on the wrapped harness (409 `session_refused`, "Stage follows it through T3."), and when the wrapper's `env` is set (or a wrapped harness's origin variable holds one of its origins) the wrapped harness's `env` yields to it ([module policies](execution.md#modules-and-the-registry)). `profile.kind`: `desktop` (a managed per-user service: the server's, or on a remote machine the worker service), `server` (foreground `stage serve` or `stage worker run`) or `container` (the Docker image). `localProcesses` says whether the module requires a profile that permits local processes. `sessions` says whether its sessions live on a machine or in the cloud, independently of process requirements. `stateReasons` lists the reasons the module may report with observations. A remote machine reports its worker's last advertised profile and returns the worker's fix when setup is unavailable. Before the worker advertises its profile, setup replies can return 503 `machine_offline` or `machine_setup_starting`. `closures`: the closure signals the harness reports and the copy for each: `setting` labels its auto-complete toggle, `completed` and `via` describe an inferred completion with that `provenance`. `linkSchemes`: the harness's own native URL schemes, an empty array when it declares none. The registry requires unique lower-case scheme names without a colon matching `^[a-z][a-z0-9+.-]*$` and reserves `http`, `https`, `ftp`, `ftps`, `mailto`, `tel`, `javascript`, `data`, `vbscript`, `file`, `blob`, `about`, `stage` and all `stage-` prefixes. T3 declares `t3code`. `webAddress` is true when a session link can need a browser address in connection settings. `unlistedRequests`: the harness can wait on requests Stage can't list (its `respond` lists only some kinds), so a needs-input session with none listed waits on one of those, not on a reply; the value says where to answer them (T3: "Approve permission requests in T3."), and the app shows it instead of a Reply composer. Clients use the descriptor for closure copy and for rendering harness links in replies. See [descriptor policies](execution.md#descriptor-policies).
  - `localSetup` reports whether automatic pairing is available on the selected machine, including a worker. It applies to available, connectable network harnesses with a visible primary setup action and no configured connection. T3 checks for a loopback URL and its CLI. OpenCode checks its registered local service. These checks share a three-second budget. A container profile disables local setup without probing. A failed check disables the shortcut with a reason. Manual pairing remains available through Add connection.
- `GET /api/connections`: `{connections: [{id, machineId, harness, configured, autoComplete, active, label, retiredAt, forgottenAt, tasks, bindings}]}`, active first. `machineId`: the main machine or worker that runs the instance. A connection records one harness instance. At most one per kind is active on a machine. Use the returned IDs. A replacement gets its own ID and a revived connection keeps its old ID. `autoComplete` (default true): a closure in this harness may complete a done task (see "Inferred completion"). `label`: the instance's name (T3 label, OpenCode address). `retiredAt`: when another instance replaced it (null while active); a retired connection keeps its tasks, sessions and bindings as history, is never polled, linked or launched on, and is `configured: false`. `forgottenAt`: set by DELETE. `tasks`, `bindings`: tasks and active bindings it holds.
- `PUT /api/connections/:connectionId/auto-complete`: strict `{autoComplete: boolean}`. 200 `{connection}`; 400 missing/invalid body; 404 unknown connection.
- `PUT /api/connections/:connectionId/new-task-config`: strict `{config: {model, options} | null, workspaceId?}`, the connection's Stage defaults: the model and options new tasks on it start with, overriding the harness default (`newTaskConfig` on its row; null or an empty config clears them). Checked against the connection's capabilities, or with `workspaceId` against that workspace's (a harness such as OpenCode lists models per workspace); the defaults still apply to the whole connection. Pairing another instance of the harness carries them to the replacement. They resolve once, at creation (task, schedule, or a duplicate draft): an omitted `executionConfig` takes them wholesale; an explicit model wins outright (no default options merge in); a config with options, `permission` or `mode` but no model keeps the default model and gains the default options it does not set; an explicit empty `executionConfig` asks for the harness defaults and takes nothing. Defaults the chosen workspace does not offer are left out, so the harness default applies; a model the caller names is still refused. An offline machine's are kept and checked at launch. Existing tasks and schedules, and a schedule's spawned tasks, keep their stored config when the defaults later change. 200 `{connection}`; 400 unknown or replaced connection, a model or option value the connection does not offer, or a `permission` / `mode` (never part of the defaults).
- `DELETE /api/connections/:connectionId`: forget a retired connection, or an active one that is disconnected (`configured: false`) on a machine that answers (the local machine or an online worker): it retires (the default connection is cleared; its tasks, backlog and schedules stay as history) and is forgotten at once. Removed outright when no task, session or launch references it; otherwise its tasks and history stay (still naming it), its identity is cleared (that instance can no longer revive it; pairing it again starts a new connection), its bindings are deactivated, and grouped catalog rows remain visible as retired history. 204. 404 unknown or already forgotten. 409 the connection is connected (`Disconnect it first`), or its machine is offline.
- `POST /api/connections/:connectionId/observations`: an external bridge or hook pushes observations of the connection's sessions, for a harness Stage cannot poll or stream well ([external push](execution.md#external-push)). Strict body `{observations: Observation[]}`, 1 to 100 (body at most 1 MiB); `Observation` uses the adapter contract's JSON. Keys are `session` (`{connectionId, externalSessionId}`), `project`, `title`, `state`, `active`, `archived`, `child`, `branch`, `directory`, `links`, `createdAt`, `updatedAt`, `startedAt`, `endedAt`, `executionId`, `config`, and optional `parent`, `reply`, `usage`, `dataChangedAt`, `closed`, `stateReason` and `origin`. `dataChangedAt` is when the harness last pushed a change to session data Stage reads on demand (native queue, usage); a push without it keeps the stored one, and an older one never moves it back ([execution.md](execution.md#the-snapshot)). `links` may contain `web`, `native` and `command`. `reply` contains `itemId`, `runId`, `text`, `truncated` and `updatedAt`. For the removed keys and their 400 responses, see [API v9 changes](#api-v9-changes). Bridge pushes share ingest rules with local adapter events and worker batches. The coordinator's apply path enforces the harness's policies, updates task state and checks inferred completion. `updatedAt` orders snapshots: one older than the stored observation never replaces it. 200 `{results: [{status, reason?}]}`, one per observation in order: `ingested` (the owning task took it), `ignored` (no task owns the session, left to discovery; or its task is launching and the launch reconciles it), `invalid` (malformed: unknown state or reason, contradictory activity, missing identity or `updatedAt`, an `updatedAt` or `dataChangedAt` more than 5 minutes ahead of the server's clock (it would pin the stored snapshot), a reason the harness may not report; nothing changes; `reason` says why). Polling continues and reconciles. 400 bad JSON, unknown field, an empty or oversized batch, or any observation whose session is on another connection (nothing is ingested); 404 unknown connection; 409 `connection_retired` (a replaced connection). Any active connection accepts pushes, including one whose worker is offline or incompatible. 403 `gateway_forbidden` through a worker's agent gateway for a connection of another machine. A storage failure is 500 after the observations before it were ingested; pushing the batch again is safe. No MCP tool or CLI command pushes.
- Retired connections: creating or moving a task or schedule to a retired connection returns 409 `code: "connection_retired"`. Tasks carry `harness`, `connectionActive` and `connectionLabel`; project bindings carry `connectionActive` and `connectionLabel`. Tasks on retired connections omit live session links and retain recorded evidence.
OpenCode's setup: fields `endpoint`, `browserEndpoint`, `webClient`, `username`, `password` and `newInstance`; actions `connect-local` (`{newInstance}`) and `pair` (`{link, newInstance}`); disconnect. `GET /api/harnesses/opencode/status` `details` reports connectionId, state (`unconfigured`, `connected`, `unavailable`, or `rejected` when the service answers 401/403), diagnostic reason, checkedAt, endpoint, browserEndpoint, webClient, hasCredentials, and:

- `auth`: `none`, `local` (the service on the Stage server's machine, authenticated from its registration file), `paired` (a token from an `opencode pair` link) or `basic` (entered credentials).
- `expiresAt`: RFC3339 expiry of a paired token (issued + 30 days); omitted otherwise. Stage renews a token older than 7 days on the next health check (at most one attempt at a time, retried hourly after a failure, keeping the old token).
- `local`: `{available, url, version, reason}` for the OpenCode service registered on the Stage server's machine now (cached ~10s). `reason` is `""` when available, else `missing`, `invalid` or `unreachable`. Never includes the password.

Each connect tests the service and returns 200 `HarnessStatus`. Credentials and tokens are write-only. PUT, connect-local and pair accept `newInstance` and share the instance check below.

- `PUT /api/harnesses/opencode/settings`: changed endpoint, browserEndpoint, webClient, username, password and `newInstance`. A new endpoint clears stored credentials (auth `none`, or `basic` with credentials in the same request); credentials set `basic`; browserEndpoint/webClient alone keep the auth mode and token. URL errors name the field (`Service URL`, `Browser service URL`, `Web client URL`) and any invisible character with its code point.
- `POST /api/harnesses/opencode/actions/connect-local` (`{newInstance}` optional): connect the service registered on the Stage server's machine; its password is read from the registration file and never stored.
- `POST /api/harnesses/opencode/actions/pair`: `{link}` from `opencode pair` (`http(s)://host:port/auth/connect/CODE`, no credentials, query or fragment; else 400). The link origin becomes the endpoint. A link stopped by `instance_changed`/`instance_returned` keeps its redeemed token for 10 minutes, so resending the same link with `newInstance: true` confirms it (links work once).
- `DELETE /api/harnesses/opencode/connection`: disconnect. Clears the addresses, credentials and token and deactivates the adapter; keeps the connection's identity, tasks and history. Never locked.

409 codes: `opencode_local_unavailable` (no, unreadable or invalid registration file, or the service is not answering), `opencode_pairing_expired` (the code expired or was used), `opencode_auth_required` (the service answered 401/403).

Claude Code's setup (kind `claude`, hosted: only where the machine allows local processes, [runtime.md](runtime.md#machine-profile-and-hosted-harnesses); a remote machine refuses it for now): field `binary` (the claude command name or path; null or blank resets to the default lookup: `PATH`, then `~/.local/bin`, `~/.claude/local` and the other usual install dirs); action `connect` (`{}`); disconnect. Stage stores no Claude credentials: Claude's own login is used. `GET /api/harnesses/claude/status`: `state` `disconnected` (not set up, or disconnected: ready to connect), `connected`, `not_found` (no executable), `logged_out` or `error` (the command did not answer, or Claude now reports another config directory), with a `reason` that says what to do; `details` `{binary, version, configDirectory, loggedIn, scope, events?}` (`scope`: background launches run in their own systemd user scope; `events`, once set up: `{mode, reason?, lastEventAt}`, `mode` `push` (Claude hooks wake Stage; `lastEventAt` the last accepted hook, null for none since Stage started) or `polling` (no hooks, `reason` says why; polling is not a problem state), [execution.md](execution.md#claude-code-adapter); while it is `push`, the approvals and questions of the sessions Stage launches are answered in Stage too, [runtime.md](runtime.md#claude-code-hooks)). The first status call and `refresh=true` run `claude --version` and `claude auth status --json`, each bounded to 20 seconds; otherwise memory only.

- `PUT /api/harnesses/claude/settings`: `{binary}`. A set-up connection moves to the new command: Stage runs it once it is found (also after a command that was not, so fixing the command reconnects without another connect), and stops using Claude Code while it is not.
- `POST /api/harnesses/claude/actions/connect`: checks the command (`--version`) and the login (`auth status`), then records the machine's connection with Claude's `configDirectory` as its identity (label `Claude Code (~/.claude)`, never the account) and installs the adapter. The same config directory keeps the connection. 409 codes: `claude_not_found`, `claude_unresponsive` (no answer within 20 seconds, or an unreadable status), `claude_logged_out`.
- `DELETE /api/harnesses/claude/connection`: disconnect. Removes the adapter, survives restarts, keeps the connection's tasks and history; connect again resumes it. Never locked.

Instance check: an address change is checked against the stored identity evidence (catalog workspaces, saved pins, bindings and observed sessions): a service that serves them is the same service at a new address and keeps the connection (as does a change on a connection that holds nothing). Otherwise 409 `code: "instance_changed"`, or `code: "instance_returned"` when the service proves to be a retired connection's (it serves that connection's workspaces and sessions), and nothing changes; resend with `newInstance: true` to confirm: the current connection retires (as for T3, see Instances), and a new one becomes active, or the proven retired one revives. A different service gets its own connection. Discovery resolves its workspaces after the change is confirmed. `connectionId` in the status changes with it.

Codex's setup (hosted; [ADR 0006](adr/0006-codex-app-server-harness.md)): field `binary` (the Codex CLI path; empty or `null` uses `codex` on PATH), action `connect` (`{}`), disconnect. `GET /api/harnesses/codex/status` `state`: `connected`, `not_connected`, `signed_out` (the daemon answers but Codex has no login), `unreachable` (the daemon is down or not answering), `not_installed` (the CLI is missing). `details`: `{binary, cliVersion, appServerVersion, codexHome, daemon: running|stopped|unknown, account: {type, email, plan} | null, fix, checkedAt}`. `fix` is a shell command that fixes the current problem (`codex login`, `codex app-server daemon start`), else `""`.

- `POST /api/harnesses/codex/actions/connect`: starts the daemon if it is down, reads the account and connects the Codex home as the connection's identity (label `Codex · <email>`). 409 `codex_not_installed`, `codex_signed_out` or `codex_unavailable` with the problem as the message; nothing changes.
- `PUT /api/harnesses/codex/settings`: `{binary}`. A connected Codex reconnects through the new CLI on next use.
- `DELETE /api/harnesses/codex/connection`: deactivates the adapter; the daemon keeps running and its threads stay in Codex.

Codex tasks with a connected daemon at 0.172 or later can answer command, file-change and permission approvals through the declared `respond` operation ([session interaction](#session-interaction-api-v6)). `send` starts a turn on an idle thread. Questions and MCP elicitations are answered in Codex. Every Codex session's links carry `command`, the `cd <dir> && codex resume <id>` line to copy. A session reference accepts a thread id or that command. A thread T3 started (originator `T3 Code`, which T3 wraps) is refused with "This Codex session was started by T3. Stage follows it through T3."

Request `/api/connections/:connectionId/capabilities?workspaceId=ID` for options for an exact workspace. The scoped session context route previews a session no task owns or claims (see Agent interface). Task detail includes a bounded finalReply, the session's `usage` when its harness reports one, and `links.web`, `links.native` or `links.command` when available. `links.command` is a shell command that resumes the session in the harness's own client; hosts offer to copy it (Copy resume command) when there is no destination to open. Capabilities may list harness-wide `options` (any model) beside each model's `options`; an `executionConfig` may set the union, and option ids never collide (capabilities that reuse an id are rejected).

External deletion or connection failure retains Stage metadata, tasks and
history. Launch checks the saved workspace on its owning connection. A
missing pin returns 409 `destination_required`. An unavailable pin returns
409 `destination_unavailable`. Edit backlog work or a schedule to reselect the
workspace.
Claimed attempts and uncertain retries retain the original connection,
native workspace ID, root and any binding revision.

### Identity contract (API 5)

Use matching API 5 server, CLI and desktop builds. Project `externalProjectId`,
`workspaceRoot` and `source` are replaced by `bindings`. Session/task wire names
use `externalSessionId` and `externalProjectId`, with `connectionId`.
A scoped reference is `{connectionId, externalSessionId}`; tasks expose `session`
and `originSession`, journal entries `sourceSession`, accepted evidence `session`,
and resolved references `session`. A raw ID is never globally unique.

Bare historical session references explicitly mean the local machine's active T3 connection.
Storage holds no bare IDs: migration 0027 resolved stored ones to session
identities (the row's own connection, else an existing T3 identity, else the
local active T3; unresolvable ones became null) and 0028 dropped the columns.
Task and schedule requests use `originSession`; journal notes
use `sourceSession` (API v6 removed `originThreadId`, `needsSessionId`, `sourceThreadId` and `callerThreadId` as inputs). T3 cache tables and historical links remain intact. Migration
does not rewrite accepted snapshot JSON or journal text.

See [explicit session lookup](#explicit-session-lookup) for the current
named-session contract.

Backlog tasks can be saved for planning without a workspace. Launch
requires a verified exact pin before claiming an attempt. A cron occurrence
with a missing or unavailable pin records a skip with a repair reason.

Save-and-start requests retain the saved task if launch preflight fails. The task
stays in backlog with `lastError` and a journal event naming the repair; no launch
attempt is consumed.


## Tasks

`Task`:
```json
{
  "id": 7,
  "projectId": 1,
  "projectTitle": "stage",
  "title": "Say OK",
  "prompt": "reply OK",
  "connectionId": 1,
  "harness": "t3",
  "executionConfig": { "model": "[\"claude\",\"claude-haiku-5-5\"]", "options": [{ "id": "effort", "value": "low" }], "permission": "full-access", "mode": "" },
  "state": "running",
  "status": "running",            // the task's one status (ADR 0030)
  "sessionActivity": null,        // a completed task's follow-up turn: active | needs_input
  "externalSessionId": "thread_abc",
  "session": { "connectionId": 1, "externalSessionId": "thread_abc" },
  "links": { "web": "http://t3.example.com:3773/env_123/thread_abc", "native": "t3code://threads/env_123/thread_abc" },
  "treeId": 3,
  "treeTitle": "Ship auth",
  "runBy": "stage",
  "review": null,
  "effectiveReview": "optional",
  "readiness": null,
  "needs": [5],
  "dependents": [9],
  "readyAt": null,
  "scheduleId": null,
  "scheduleTitle": null,
  "originSession": null,
  "originSessionTitle": null,
  "attachments": [{ "id": 4, "name": "error.png", "mimeType": "image/png", "sizeBytes": 48211 }],
  "launchAttempt": 1,
  "lastError": null,
  "launchedAt": "2026-11-08T10:00:00Z",
  "finishedAt": null,
  "acceptanceId": null, "acceptanceRevision": 0, "completedAt": null, "completionProvenance": null, "completedBy": null,
  "closedAt": null, "closedBy": null, "closeReason": null, "closedWithTree": false, "closedNeeds": [],
  "stateRevision": 2,
  "agentRun": null,               // the agent claim on the current attempt (see "Agent-run tasks")
  "runStartedAt": null,
  "runEndedAt": null,
  "lastWordPreview": null,
  "lastWordAt": null,
  "createdAt": "2026-11-08T09:59:00Z",
  "createdBy": 1,
  "sourceMachineId": null,        // the forwarding machine when created through a worker's agent gateway
  "updatedAt": "2026-11-08T10:00:00Z",
  "stateSince": "2026-11-08T10:00:00Z",
  "archivedAt": null,
  "runDiscardedAt": null,
  "treeStatus": null,
  "deletable": false
}
```
- `stateSince`: when the task entered its current `state` (its latest task event into that state); null without one.
- `runDiscardedAt`: when a person discarded the task's last run and moved it back to backlog ([ADR 0029](adr/0029-discard-a-run.md), `POST /api/tasks/:id/discard-run`); null otherwise. While set the task is held: Stage launches none of it on its own and `readiness` is never `ready` (an unaccepted need still reads `blocked`). Leaving backlog (Start, a claim) clears it.
- `archivedAt`: when the task was archived (null = not archived); `treeStatus`: its tree's `status` (null outside a tree); `deletable`: the task never launched, has no session and has no recorded work, so it can be deleted; recorded work must be archived. See "Outcomes".
- `connectionId` / `harness`: the harness connection Stage launches the task on and its kind; both null while the task names no connection (backlog any agent can claim, [ADR 0019](adr/0019-tasks-without-a-connection.md)), when `connectionActive` is false and `connectionLabel` is `""`. Starting needs a connection and a workspace (409 `destination_required`); claiming needs neither.
- `executionConfig`: the model, options, permission and mode the launch uses (`""` = the harness default). Legacy T3 model inputs are translated into it on write, and migration 0027 backfilled T3 tasks saved before execution configs, so every T3 task carries one.
- `treeId` / `treeTitle`: the task's tree (see "Trees"); null outside one. `needs`: tasks in the same tree this one needs (by id); `dependents`: tasks that need this one. Both `[]` outside a tree.
- `runBy`: who runs the task, `stage` or `agent` (see "Tree rules"): its tree's for a member, else its own. `review`: the task's own review policy (null = inherit the tree's); `effectiveReview`: `review`, else the tree's, else `optional` (see "Review policy"). `readiness`: see "Tree rules"; a standalone backlog task run by agent reads `ready` (ready work, see "Agent-run tasks"). `readyAt`: when a member of a tree run by agent has every need accepted (the `ready` notification); cleared when it stops being ready or launches.
- `scheduleId` / `scheduleTitle`: the recurring schedule that spawned this task (null for ordinary tasks, or once the schedule is deleted).
- `originSession` / `originSessionTitle`: the session that created the task (agent CLI/MCP provenance; spawned schedule tasks inherit the schedule's). Title is the mirrored session title, null when not mirrored. Not editable.
- `attachments`: the task's images (`Attachment`, upload order), sent with the prompt on every launch. Default `[]`. See "Images".
- `links`: where the session opens, from the harness adapter: `web`, `native` (an app scheme), `command` (a copyable resume command); each omitted when the harness has none. T3: `web` = `publicUrl/<environmentId>/<externalSessionId>` (the Browser URL), `native` = `t3code://threads/<environmentId>/<externalSessionId>`.
- `finishedAt`: first entry into `done|failed|interrupted|cancelled` (per launch attempt).
- `status`: the task's one status ([ADR 0030](adr/0030-one-task-status.md), [ADR 0031](adr/0031-two-outcomes.md)), derived on read, seven values: `closed` while closed; else `completed` while accepted; else from `state`: `to_review` for `done`, `running` for `launching` and `running`, `needs_input`, `failed` for `failed`, `interrupted` and `cancelled`, else `backlog`. `readiness` stays a separate field (a backlog task reads `backlog` with `readiness` `blocked` or `ready`). Clients show this, one per task.
- Outcomes ([ADR 0031](adr/0031-two-outcomes.md)): a task finishes `completed` (accepted: `completedAt`, `completedBy`) or `closed` (the work will not be done: `closedAt`, `closedBy`, `closeReason`). `completedBy` / `closedBy`: `user`, `agent` or `system` (provenance, shown as metadata). `closedWithTree`: closed by its tree's complete or close (tree reopen reopens only these). `closedNeeds`: needs that are closed; a closed need keeps its dependents `blocked`. A closed task refuses runs and edits (409 `finished`, naming who closed it, when and why); notes are kept. See "Outcomes".
- `sessionActivity`: on a completed task, `active` while its current session's last observation is running, `needs_input` while it asks; null otherwise. Session activity, not task state: completion is terminal ([ADR 0030](adr/0030-one-task-status.md)).
- `stateRevision`: counts the task's real state transitions (a same-state event does not count; 0 for a new task). A guarded answer names the revision it answers (`expectedStateRevision`, see "Session interaction").
- `agentRun`: the task's agent claim for its current launch attempt, open or ended by a report (see "Agent-run tasks"); null when there is none or the latest claim was released: `{ "active", "actor", "claimedAt", "reportedAt", "endedAt", "endReason", "session", "sessionTitle", "viaTree", "tookOver", "exclusive", "staleAt", "stale", "lastNote", "reporter", "sessions" }`. `active`: the claim is open (the task is agent-run now). `actor`: `agent` or `user`. `reportedAt`: the claim's last report, or the last note on the task while it is open. `endReason`: `reported` (null while open). `session`: the caller session that claimed it (`{connectionId, externalSessionId}`), null when none was named; `sessionTitle`: its mirrored title. `viaTree`: claimed while the tree was run by agent. `tookOver`: claimed from a Stage-launched running or needs-input session, which Stage no longer follows for this attempt. `exclusive`: the claim holds the task for its session (another session's claim is 409 `claim_held`). `staleAt`: when an open claim with no further note or report reads stale (`reportedAt` + `STAGE_CLAIM_STALE_AFTER`, default 2h; null once ended); `stale`: `staleAt` has passed. A task that needs input (waiting on the user's answer to the agent's question) never reads stale (`staleAt` null). Both are derived on read, never stored: Stage never releases a claim on its own ([ADR 0025](adr/0025-ready-work-and-exclusive-claims.md)). `lastNote`: `{ "preview", "at" }`, the latest task note since the claim opened, from anyone (the agent's progress, a person's message, the reported summary), as one plain line (markdown stripped, at most 240 characters, like `lastWordPreview`) and its time; null with none. The app previews it on an agent-run row in place of `lastWordPreview` ([ADR 0027](adr/0027-agent-run-work-in-the-app.md)). `reporter`: who the claimant said it is, `{label?, harness?, url?}` (empty fields omitted), null when none was given. `sessions`: the other sessions working the claim, oldest first: `[{session, sessionTitle, reporter, actor, attachedAt}]` (see "Reporters and claim sessions"; `[]` when none).
- `runStartedAt` / `runEndedAt`: the task session's elapsed run span, from its observation; null without a session or before one is observed.
- `lastWordPreview` / `lastWordAt`: the task session's latest reply as one plain line (markdown stripped, at most 240 characters) and its time, from the observation; null without a session or before a reply is read.

`TaskEvent`:
```json
{ "id": 3, "taskId": 7, "fromState": "launching", "toState": "running", "detail": "session status running", "at": "2026-11-08T10:00:01Z" }
```
`fromState` null for the creation event.

`TaskDetail` = `Task` + `{ "events": TaskEvent[] (oldest first), "sessions": TaskSessionSummary[] (newest first), "finalReply"?: {itemId, runId, text, truncated, updatedAt}, "tree": TreeDetail | null, "currentHandoffs": Handoff[], "usage"?: Usage, "sessionPush"?: {changedAt, live}, "reported"?: {branch?, directory?, model?, permission?, mode?}, "sessionOperations"?: { "send"|"steer"|"queue": {available, reason?} } }`. `sessionOperations`: the current session's own availability of the message operations its harness reports (other operations dropped, an unavailable one always with a reason), omitted when it reports none. It only narrows the connection's `operations`: the app shows a refused delivery disabled with the reason and keeps the draft read-only; the harness still refuses a message (409 `session_busy`). `sessionPush`: the current session's pushed data changes, omitted until its harness pushes one (OpenCode inbox and usage events, [execution.md](execution.md#opencode-push)). `changedAt` is the latest pushed change; `live` is true while the connection's event stream has no current error. Clients re-read the native queue and recent activity when `changedAt` changes, and poll the queue every 30 seconds instead of 5 while `live`. `reported`: the branch and directory the current session's harness reports (its observation), each omitted when unreported and the object omitted when it reports neither. `usage`: the current session's usage, omitted when its harness reports none; `Usage` = `{ "turns", "inputTokens" (uncached), "cacheReadTokens", "cacheWriteTokens", "outputTokens" (reasoning included), "reasoningTokens"?, "contextTokens"? (in use after the last response, not cumulative), "contextWindow"?, "workingMs" (finished turns; 0 unknown), "costUsd": number | null }`, cumulative and best effort ([execution.md](execution.md)). `costUsd` is a cost the harness itself reports, else null; Stage never prices tokens, and Claude Code reports none. `stage task show` prints it as one line (`usage    1 turn · 44.3k in (27.6k cached) · 4.9k out · 23s working`, plus `$1.23` when a cost is reported). `tree`: the task's tree (see "Trees"); null outside one. `currentHandoffs`: the current launch attempt's handoff records, one per need, by need id (see "Handoff"); `[]` before the first launch or without needs. `finalReply`: the session's latest reply excerpt, omitted before one is read (API v8 removed `thread`).

### `GET /api/tasks`
Query (all optional): `originConnectionId` with `originSessionId` (the creator session; `originThreadId` is 400 since v6), `project` (project id), `schedule` (schedule id: tasks it spawned), `state` (repeatable TaskState), `q` (case-insensitive substring of title or prompt), `from`, `to` (createdAt), `completedFrom` (`completedAt >= completedFrom`), `finished` (`false` default: not archived and not in a completed, closed or archived tree; `true`: only those; `all`: both; else 400; `closed` is 400 `closed was renamed finished`), `readiness` (`ready|blocked`: backlog tasks with that readiness; else 400; it also lists ready tasks agents may not take, such as roots of trees run by Stage: ready work is `GET /api/tasks/ready`), `completed` (`true`: accepted tasks only; `false`: unaccepted only; else 400), `completedBefore` (`completedAt < completedBefore`), `tree` (`any` default; `none`: tasks outside a tree; else 400).
200 `{ "tasks": Task[] }` ordered by `createdAt` desc, then `id` desc (stable: updates never reorder the list).

Paging (additive, no version bump): `limit` (1..200, else 400) returns one page, `{ "tasks": Task[], "nextCursor": string | null, "total": number }`: `total` counts every task the filters match, `nextCursor` (null on the last page) reads the next page when passed back as `cursor` with the same filters and `limit`. `sort` (needs `limit`): `created` (default) or `completed` (`completedAt` desc, then `id` desc; needs `completed=true`); else 400. The cursor is opaque and keyset: rows created or completed after the first page never shift later pages; a cursor from other filters or another sort, or `cursor` without `limit`, is 400. A cursor whose last row left the list (deleted, reopened) ends the walk. Without `limit` the list is whole and has no `nextCursor` or `total` (CLI, MCP).

### `POST /api/tasks`
Body `CreateTaskRequest`:
```jsonc
{
  "projectId": 1,                // required without an exact workspace
  "title": "Say OK",             // required
  "prompt": "reply OK",          // optional: a launch with a blank prompt sends the title
  "connectionId": 1,             // optional: omitted or null = no harness (backlog any agent can claim)
  "workspaceId": "ws_...",       // exact selector from that connection's catalog, or null for unresolved backlog
  "executionConfig": { "model": "", "options": [], "permission": "", "mode": "" }, // optional; omitted = the connection's Stage defaults when set, else harness defaults; "" = harness default
  "initialNote": "",             // optional: first task journal note
  "treeId": null,                // optional: join this tree (tree rules)
  "needs": [],                   // optional: tasks this one needs (tree rules)
  "runBy": "stage",              // optional: stage | agent; standalone tasks only (400 with treeId or needs)
  "review": null,                // optional: optional | required; omitted = inherit the tree's (optional outside a tree)
  "originSession": null,         // optional: {connectionId, externalSessionId}, the session creating the task (provenance)
  "attachmentIds": [4],          // optional: staged uploads to attach (max 8)
  "start": false,                // optional: true = Save & start (not with needs or claim)
  "claim": false,                // optional: true = create and claim it for the caller (not with start)
  "exclusive": true,             // optional, with claim only (else 400): false shares the claim (ADR 0025)
  "reporter": null               // optional, with claim only (else 400): {label?, harness?, url?} (see "Reporters and claim sessions")
}
```
201 `Task` (state `backlog`, or `launching` when started). 400 (incl. an `attachmentIds` entry that is not a staged upload, more than 8; `start: true` with needs; bad `runBy`, or `runBy` with `treeId` or `needs` (a member follows its tree); `claim: true` with `start`: `a claimed task cannot also start: the caller runs it`). 404 project / tree / need. 409 tree rule broken (e.g. needs in different trees). `needsSession` is 400 `needsSession was removed in API v9; create and claim your own task (claim: true), then create this one with needs` (also on schedule create). The removed T3 model inputs `providerInstanceId`, `model`, `modelOptions`, `runtimeMode` and `interactionMode` are 400 `<field> was removed in API v8; send executionConfig with connectionId` (also on update and on schedules). `handoff` is 400 `handoff was removed in API v9: ...` (also on update and on schedules; handoff is always on, see "Handoff"). The removed one-shot start inputs `startLocal` and `startTz` are 400 `<field> was removed in API v9; tasks have no one-shot start (start it, or create a schedule for recurring work)` (also on update and on schedules; [ADR 0020](adr/0020-remove-one-shot-start.md)). An omitted `executionConfig` runs on the connection's Stage defaults when it has any the workspace offers, else the harness defaults; an explicit empty one runs on the harness defaults. Start errors retain the task: preflight/rejection leaves backlog; uncertainty remains launching.

An immediate start requires `connectionId` and a nonempty
`workspaceId`. With an exact selector, omitting `projectId` associates the
task with that workspace's current group, with historical context as a
fallback for an ungrouped row. For planning, provide `projectId` and a
title; add `connectionId` to plan on a harness, and omit `workspaceId` or
send null. Without `connectionId` the task names no harness
([ADR 0019](adr/0019-tasks-without-a-connection.md)): `workspaceId`,
`executionConfig` or `start` with it is 409
`destination_required` (`executionConfig` is 400). The caller's connection
is never borrowed. Select an exact workspace before starting. `bindingId`
returns 400 with replacement guidance. [Workspace selection](#task-and-schedule-workspace-selection)

`claim: true` creates the task and opens the caller's claim in one
transaction ([ADR 0022](adr/0022-claim-replaces-adoption.md)), with or
without a connection. The claim is exclusive unless `exclusive: false`. The response is the claim shape: 201
`{ "task": Task, "brief": string, "created": true }`, the task `running`
with no launch (see "Agent-run tasks"). The caller session
(`Stage-Caller-Session`) is provenance only; a request naming none is
valid. The claim gates apply to the new task: needs without acceptance
(409 `Prerequisites [..] need completion in Stage before #N can be
claimed.`), a done or archived tree (409), or a member of a tree run by
Stage (409 `tree_run_by_stage`: switch the tree to agent first). A refused
claim creates nothing. To run work after your own, create and claim your
task, then create the dependent with `needs` on it: a `done` report
completes yours and releases the dependent.

### `GET /api/tasks/:id`
Query: `brief` (`1`/`true`; `0`, `false` or empty: none; else 400). 200 `TaskDetail`, plus `"brief": string` with `brief` (the pickup brief, see "Agent-run tasks"). 404.

`sessions` lists recorded attempts newest first and is empty before a
session is attached. Each entry has `attempt`, `session`, `current`,
`recordedAt`, `state`, `stateReason`, `observedAt` and optional `title`, `links`, `createdAt` and `activeAt`.
`createdAt` and `activeAt` are when the harness says the session started
and last changed, omitted when unknown or private. `title` is the last observed harness title for that attempt. It can differ
from the task title and is omitted when missing or private.
`current` marks the session named by the task's current pointer. A
pending restart may have no current session. `observedAt` is the time
Stage captured the stored observation. Without one it is null and the
state and reason are empty. A session a former adoption recorded before
it ever ran keeps attempt 0. MCP `get_task` includes the same list and `stage task show`
prints one line per session.

### `GET /api/tasks/:id/sessions/:attempt`

200 read-only snapshot with `attempt`, `session`, `current`, `state`,
`stateReason`, `observedAt`, optional `title`, `links`, `createdAt` and
`activeAt`, `reply`, `usage`,
`facts` and optional `reported`. The reply carries the same shape as
`finalReply` and is bounded to 4000 characters. Replies use Markdown
and the browser sanitizes the rendered HTML. Reply and usage are null
when absent. Facts follow the session harness's display policy.
`reported` contains the branch and directory, and the model, permission
and mode as configuration IDs, when available; facts carry the same
settings in the harness's words. The route
uses Stage's observation cache and works without a live connection.
400 invalid attempt. 404 no session recorded for that task and attempt.

### `PATCH /api/tasks/:id`
Body `UpdateTaskRequest`: any of `projectId title prompt connectionId workspaceId executionConfig` `attachmentIds` `runBy` `review`. `executionConfig` replaces the stored config; a `connectionId` change needs one. `connectionId: null` removes the harness: it clears the workspace and resets `executionConfig` to the harness defaults (with a non-null `workspaceId`, 409 `destination_required`). `bindingId` and the removed T3 model inputs return 400 (see create). A `workspaceId` naming a different workspace (or another connection) without `projectId` moves the task to that workspace's project, as create does: it stays when the workspace already belongs to the task's project (its group or active binding), else it moves to the workspace's group project, else its bound project, whichever is in the task's team; with neither it stays. An explicit `projectId` wins. Re-sending the saved workspace never moves the task, so a later group move leaves it in place.
In `backlog` all fields are editable; otherwise only `title` and `review` (409 for others).
A changed `title` on a task with a session renames that session in its harness when the connection offers `sessionRename` ([execution.md](execution.md#session-rename)). The rename runs after the response, in the background, within 10 s; it never fails the update. A declared-unavailable `sessionRename` is skipped. Any other failure appends a system note (`actor.kind` `system`, `cause.kind` `session_rename`) to the task's journal: "Could not rename the <harness> session: <reason>". `attachmentIds` is the exact image set: the task's own ids to keep plus staged uploads to add; the task's images not listed are deleted (400 for ids that are neither, more than 8).
`runBy`: `stage|agent` (backlog only; 400 on a tree member: set it on the tree). `review`: `optional|required`, `null` inherits the tree's (any state; it decides the next report or inferred completion). Needs change with `PUT /api/tasks/:id/needs`; tree membership with the tree endpoints.
200 `Task`. 404.

### `PUT /api/tasks/:id/needs`
Body `{ "needs": number[] }` (required; `[]` clears them): replaces the task's needs per "Tree rules". A task outside a tree joins its needs' tree (or a new one). 200 `Task`. 400 missing `needs`. 404 task / need. 409 tree rule broken.

### `DELETE /api/tasks/:id`
Only a task that never started and has no recorded work (`deletable`). 204. 409 when active (stop first), protected by notes/execution (archive instead), or in a done or archived tree. In a tree it is spliced out first: its dependents take over its needs (A→X→B becomes A→B).

### `POST /api/tasks/:id/archive`, `POST /api/tasks/:id/unarchive`
Archive (sets `archivedAt`) or unarchive a standalone task. Archive 409 when the task is in a tree (`archive the tree, or remove it from the tree first`) or is `launching|running|needs_input` (`#N is running: stop it first`). Unarchive of a task that is not archived is a no-op. 200 `Task`. 404.

### `POST /api/tasks/:id/start`
Launch through the task's adapter. Fresh attempts are allowed from backlog,
failed, interrupted or cancelled. Every prerequisite needs user acceptance in
Stage at the atomic claim.

The attempt freezes destination, accepted inputs, prompt, journal context,
configuration (launch options included) and images before dispatch. An uncertain outcome stays
`launching` (UI: Launch unconfirmed). Automatic reconciliation and repeated Start
use the same attempt, including after restart. Legacy attempts without safe
identity require explicit linking. A certified rejection before execution
returns to backlog for repair. See [execution.md](execution.md).

200 Task on confirmation; 403 `destination_unavailable` on a shared server
when the caller may not use the destination ([starts](#starts)); 409
preflight/repair required; 502/503 unconfirmed adapter error. Additive `launch` metadata: attempt, revision, phase, reason,
retryAt, retryCount (failed checks) and session: the session the harness returned
for an attempt Stage could not record yet (`{connectionId, externalSessionId,
title, state, links}`, links as on task detail; with no destination and no
stored observation, the resume command `links.command` the harness reported
for it), else null. Internal checkpoints
and frozen prompts are not exposed.

### `POST /api/tasks/:id/launch-link/preview`
Body `{link}`: T3 session URL. Returns `{attempt,revision,environment,observation}`.
Verifies the original connection/workspace, top-level status and ownership.
Does not launch or attach.

### `POST /api/tasks/:id/launch-link`
Body `{link,attempt,revision,environment}` from the preview. Revalidates and
attaches to the unresolved attempt; 409 if it changed. No launch or acceptance.

### `GET /api/connections/:connectionId/capabilities`
Stage-owned operation availability/reasons, models/options, permissions,
interaction modes and launch options. `operations` maps every operation
(`launch`, `stop`, `reply`, `attention`, `images`,
`respond`, `send`, `steer`, `queue`, `queueManage`, `queueEdit`, `queueReorder`, `activity`, `sessionRename`, `workspaceAdd`,
`directoryBrowse`) to `{available, reason?}`. An unavailable operation says why.
`workspaceSources`, when present, lists the sources for
[adding a workspace](#add-a-workspace).
An option (harness-wide in `options`, or a model's) is `{id, kind?, label?,
values, default, fixed?, valueNotes?, unavailableValues?, dependsOn?}`: `kind` `choice` (one of `values`),
`boolean` (`true` or `false`) or `text` (a non-empty string; `values`
empty; leave it out for the harness default); an option without `kind`
(an older harness) is `boolean` when every value is a boolean, else
`choice`. `dependsOn` `{option, value}`: the option applies only when that
option (set, or by default) has that value; otherwise it is 400. Clients
render options by `kind` and `label` and never name one. Task/schedule `executionConfig` is
`{model,options,permission,mode}`; model IDs are opaque catalog keys. A model's
`permissions: null` (not reported) inherits the top-level `permissions`.
Legacy T3 request fields remain supported through translation. Create requests
cannot combine neutral config with legacy model/permission fields.

Pass `workspaceId` to scope capabilities to a catalog workspace on that
connection. With no selector the route returns connection-wide capabilities.
The `projectId` and `bindingId` queries are rejected with 400.

The optional string `modelListEmptyReason` explains why a harness that
supports model selection currently offers no models. Clients can show the
reason and retry the same scoped request. An empty model ID still requests
the harness default. Keep explicit selections until the user changes them.

`actions`, when present, advertises session and project action declarations
allowed to the caller. To check availability and run an action, select its
actual target through the routes below.

Choice launch options may supply `valueLabels`, keyed by their string values. The client shows these labels and submits the original value. An omitted Boolean follows the harness default and an explicit `false` overrides it.

`fixed: true` marks an option the harness has no setting for: an omitted option means `default`, so clients show the default selected and offer no "Harness default" (picking the default omits the option). `valueNotes` (keyed by a choice's string values) is a note the client shows while that value applies. `unavailableValues` (keyed the same way) lists values the option can't take now with the reason: the client lists them disabled with it, and a launch selecting one is 400 with the reason.

### Declared actions and facts

| Target | List with GET | Run with POST |
| --- | --- | --- |
| Connection | `/api/connections/{id}/actions` | `/api/connections/{id}/actions/{action}` |
| Session linked to a task | `/api/tasks/{id}/actions` | `/api/tasks/{id}/actions/{action}` |
| Project workspace | `/api/projects/{id}/actions?connectionId=ID&workspaceId=ID` | `/api/projects/{id}/actions/{action}?connectionId=ID&workspaceId=ID` |

The task ID resolves to its linked session on its actual connection.
Both project action routes require the exact workspace on the named
connection and check its current membership in the project. A workspace
that no longer belongs to the project returns 404. A listed workspace its
harness will not launch in (`blockedReason`) still takes project actions,
since one may fix it, and so does one its harness archived
(`catalogState: "archived"`), so it can be restored. A project action that
succeeds, or ends uncertain (502), refreshes the connection's inventory. The selected
workspace determines the action's capabilities and target. Lists return
an array of declarations, including unavailable actions with their reasons.

An action carries `{id, label, target, input?, primary?, confirm?, destructive, callers,
availability: {available, reason?}}`. Targets are `connection`, `session`
and `project`. `primary` asks the UI to emphasize the action. Callers are `["user"]` or `["user", "agent"]`. Input fields
carry `{id, label, kind, help?, required?, choices?}`. Kinds are `text`,
`url`, `secret`, `bool` and `choice`. Choices carry
`{id, label}` and the input supplies a choice ID.

POST takes the input object directly, including `{}` for no input. Unknown
or duplicate fields, wrong types, missing required values and invalid choices
return 400. A boolean field can explicitly be `false`. The owner validates
the opaque input against its own rules. An undeclared action, unknown target
or task without a linked session returns 404. A disallowed agent receives
403 `action_forbidden`. Unavailable or busy operations return 409
(`operation_unavailable`, `action_busy` or the connector's conflict code).

MCP and the worker agent gateway always use agent policy. A caller session
header or `Stage-Action-Agent: 1` restricts a direct request to agent policy.
The app and ordinary CLI use user policy on Stage's trusted deployment
boundary. Caller or permission fields in action input grant no rights.
User-only destructive actions require confirmation. The CLI uses
`--confirm` and a confirmed client sends `Stage-Action-Confirmed: 1`.
The owner receives that confirmation for every action and may require
it: Claude Code's project action `trust` answers 400 without it, from
people and agents alike (MCP `run_action` `confirmed`). A session's own
state can require one too (its `confirm`, below).

Success returns `{message, facts?, link?, replaced?, journalError?}`.
`replaced` is the retired connection ID when applicable. A successful
session action adds a `session_action` event naming the action, target and
caller, with caller session provenance when available. The event excludes
input and the raw result. `journalError` means the action succeeded and
Stage could not record it. An offline worker before dispatch returns
503 `machine_offline`. A lost reply after dispatch returns
502 `action_outcome_unknown`. Check the harness before retrying.

A fact carries `{id, label, value, tone?, link?, copyable?}`. Tone is
`neutral`, `ok`, `warn` or `bad`. Labels and values are plain text.
Links may use HTTP, HTTPS or a native scheme the harness registers.
Observations can carry `facts`, which are also available on task detail.

An observation can carry `operations`: `{ "send"|"steer"|"queue": {available, reason?} }`,
the session's own availability of the message operations when it can't
take one now although the connection can (Claude Code once a session
continues in Claude Desktop, or while it moves there). Task detail serves
the current session's as `sessionOperations`.

An observation can also carry `actions`: `[{id, available, reason?, confirm?}]`, the
session's own availability of its declared session actions (for example
`archive` once the session is archived). `confirm` on an available state
is the confirmation the action needs for this session now, replacing the
declared `confirm` (Claude Code's `openDesktop` while a turn runs, since
it interrupts the turn). `GET /api/tasks/{id}/actions`
applies them from the last stored observation; `POST` applies them from
the fresh observation it reads before dispatch and returns 409
`operation_unavailable` with the harness's reason, or 400 ("Confirm
before running <label>: <confirm>") when the state carries a `confirm`
and the request has no `Stage-Action-Confirmed: 1`. A state never makes an
unavailable declaration available. A session action whose caller session
(`Stage-Caller-Session`) owns the task returns 403
`{"code": "self_action_forbidden"}` ([ADR 0011](adr/0011-agent-operation-parity.md#never-on-its-own-work)).
The session archive actions per harness are in
[execution.md](execution.md#actions-and-facts).

### `POST /api/tasks/:id/stop`
On shared servers this is a persisted stop under [live
session](#live-sessions) rules ([machine runs](#machine-runs) describes
`stop`). In personal mode:
Interrupt the task's scoped session through its adapter. State updates via the
poller. A task without an execution session returns 409. A connection that
declares Stop unavailable returns 409 `operation_unavailable` with its reason.
During a catalog outage the owning adapter can still stop the session.

Stop bumps `updatedAt` and re-arms polling of a `failed|interrupted` task for
10 minutes. It then polls the session once. Execution observations alter
acceptance only through inferred completion.
200 `Task`. 502 / 503.

### Session interaction (API v6)

A harness may answer what its session waits on, take messages, expose its
native queue or provide a bounded activity view. See [ADR 0014](adr/0014-session-surface.md).
Each route needs a task
with an execution session (409 otherwise), except the requests of an
agent-run task: `GET .../requests` and `POST .../requests/:rid` then serve
its agent's question from Stage with no session or connection (see
[Agent questions](#agent-questions)); a harness without the operation,
or reporting it unavailable, answers 409 `{"code": "operation_unavailable"}`
with the reason, and nothing else is limited. Claude Code offers `respond`
(its approvals and questions, through the hook its launches carry) and
`send` (a follow-up to a finished background session, or one whose turn
ended asking you), plus `steer` and `queue` while a working background
session has Stage's versioned hooks. It offers `activity` from the owning
machine's transcript. [Claude Code adapter](execution.md#claude-code-adapter)

T3 offers `respond` for thread questions, `send` after a turn ends, `steer`
and `queue` while a turn runs, and `activity` where its MCP advertises the
tools. The descriptor's `unlistedRequests` directs permission approvals
to Open in T3. [T3 interaction](execution.md#t3-interaction)

OpenCode offers `respond` for permissions and supported forms, `send` for
an idle session, `steer` and `queue` during a running turn, and `activity`
where its OpenAPI advertises the required operations. Answer other forms
in OpenCode. [OpenCode interaction](execution.md#opencode-interaction)

OpenCode and T3 also offer `queueManage` when their native queue APIs are available. T3 also offers `queueEdit` and `queueReorder` when its `t3_queue` tool advertises `edit` and `reorder`. OpenCode declares both unavailable: its inbox update changes only delivery and keeps enqueue order.

Codex offers `respond` for command, file-change and permission approvals
on tracked active threads with a supported daemon. Its descriptor's
`unlistedRequests` points questions and MCP elicitations to Codex.
Codex `send` starts a new turn on an idle thread. When the daemon
supports the methods, `steer` targets the active turn by ID and `activity` reads recent thread
items. Queue and queue management are unavailable because Codex's
`thread/queue/*` API is experimental (reasons "Codex's queue API is
experimental, so Stage cannot queue messages yet." and "... cannot list
or manage queued messages yet."). Review, compaction and stale steer targets return
`session_busy` with guidance. See [Codex interaction and activity](execution.md#codex-adapter).
The app answers and sends on the current Session tab and can also answer from needs-input rows.
**Reads are agent routes, writes are a person's**
([ADR 0021](adr/0021-agent-session-reads.md)). Agents read requests,
activity and the queue (`list_requests`, `get_session_activity`,
`queued_messages`; CLI `task requests|activity|queue`), their own task
included. Answers, messages and queue writes are human routes that also
refuse agent principals in personal mode (a worker's agent gateway, the
shared agent socket, and requests the CLI or MCP mark with
`Stage-Tool-Transport: mcp`): 403 `{"code": "principal_forbidden"}`. The
journal event records the target task in `cause.taskId` (`cause.kind`
`session_message`, `session_request` or `session_queue`) and no caller
session.

**First answer wins** ([ADR 0018](adr/0018-remove-tree-steering.md#first-answer-wins)).
Both routes take an optional `expectedStateRevision`: the task's
`stateRevision` the caller is answering. With it the answer is guarded:
Stage requires the task in `needs_input` at that revision and not yet
answered there, holding the task's lock through the harness call, else 409
`{"code": "already_answered", "error", "state", "stateRevision"}` (the task's
current state and revision; nothing was sent). The winner records the
revision as answered. The app's Requests and its Send while waiting for input pass it. Without it nothing changes: follow-ups to done
sessions keep working. An answer typed directly in the harness cannot be
prevented; Stage sees it only as the task's next state.

- `GET /api/tasks/:id/requests` (operation `respond`; humans and agents, the caller's own task included): 200 `{"requests": [{id, kind: approval|question|input, title, detail?, preview?, options?: [{id, label, available, reason?}], textOption?, questions?: [{id, header?, prompt, options?: [{label, description?, preview?}], multi?, custom?}], createdAt}]}`. An option's `preview`: preformatted text it shows (monospaced). `preview`: the command, path, URL or input the request acts on (monospaced). `textOption`: the option whose answer may carry `text`. A `question` request lists its `questions`, answered together. Claude Code: approvals offer `allow`, `always:<i>` (one per Claude suggestion; the label names the rule and where Claude writes it) and `deny` (`textOption`; Claude reads "Denied in Stage: <reason>", or "Denied in Stage." without one); `AskUserQuestion` is a question request whose questions are all `custom`. A session with no open hook (answered in Claude, not launched by Stage, or launched before Stage could answer) lists none: answer it with the resume command. T3: each pending user-input request is a `question` request (title "T3 asks", or "T3 asks N questions"; `custom` unless T3 disallows free answers; `createdAt` is when this Stage process first listed it, T3 does not report one); permission requests are not listed (approve them in T3). OpenCode: permissions are approvals offering `once` "Allow once", `always` "Always allow" with the rule patterns OpenCode would save (when offered) and `reject` "Deny" (`textOption`, sent as OpenCode's message), titled by OpenCode's action description; a form whose fields Stage can show (string, multiselect, boolean as Yes/No, number or integer) is a `question` request keyed by field key ("OpenCode asks" for the agent's questions, else the form's title); forms with conditions, hidden or external fields are not listed (answer them in OpenCode); `createdAt` is zero. Codex lists command, file-change and permission approvals from tracked active threads. Command and file approvals use the returned options and are keyed by `approvalId` or `itemId`. Permission approvals offer `turn`, `session` and `decline`. Questions and MCP elicitations are answered in Codex.
- `POST /api/tasks/:id/requests/:rid` body `{"option"?: string, "text"?: string, "answers"?: {questionId: string[]}}` (one required; `answers` for a question request: every question, option labels or one custom text, several only when `multi`): answers the request, then polls the session once. 200 `Task`; 400 (also an answer that does not fit the request); 403 `principal_forbidden` for an agent; 404 the request is no longer pending (answered in the harness, superseded or expired); 409 `already_answered` for a guarded answer that lost.
- `POST /api/tasks/:id/messages` body `{"text": string, "delivery"?: Delivery, "expectedStateRevision"?: number}`. Text must be nonblank and at most 32 KiB. Each delivery mode gates on its same-named connection operation.

  | Delivery | Turn | Timeline event |
  |---|---|---|
  | `send` (also omitted or empty) | Start a new turn after the previous one ends. | Follow-up sent from Stage |
  | `steer` | Inject into the running turn. | Steer sent from Stage |
  | `queue` | While a turn runs, let the harness hold the message and start the next turn with it. | Message queued from Stage |

  A successful delivery records its event without the text, polls the session once and returns 200 `Task`. Unknown delivery or invalid input returns 400. An agent gets 403 `principal_forbidden`. A missing operation returns 409 `operation_unavailable` with its reason. A turn or session unable to take the message now returns 409 `session_busy` with guidance. A final harness refusal, such as an archived thread, returns 409 `session_refused`. A guarded message that lost returns 409 `already_answered`. Stage assigns a fresh request ID for harnesses that deduplicate delivery.

  Claude Code's `steer` and `queue` receipt means the hook receiver has accepted the message. Each session holds up to eight such messages in memory and returns `session_busy` when full. Session end, removal, or a Stage restart discards undelivered messages.

- `GET /api/tasks/:id/activity?attempt=N&limit=N` (operation `activity`, the caller's own task included). Returns 200 `{"activity": {items, plan, files, model, truncated, details?, at}}` for the selected session. Omit `attempt` for the current session, or pass a nonnegative attempt number. 404 when the attempt has no recorded session. Stage reads the selected ref through its connection's declared operation. A nonnegative integer limit defaults to 30 when omitted or zero and caps at 100. Items are the newest N, oldest first. Each item has `id`, `at`, `kind` (`message_user`, `message_agent`, `reasoning`, `tool`, `command`, `file_change`, `plan`, `event`), `title` (up to 200 runes), `text` (up to 2000 runes), `status` (`running`, `done`, `failed` or empty) and `preview` (command, path or URL). `plan` is the current list of `{text, status}` with `pending`, `in_progress` or `done`. `files` lists changed files as `{path, additions, deletions, status}` with `added`, `modified`, `deleted` or empty. `model` is the current model label and `at` is the snapshot time. `truncated` means older items exist or harness-specific `details` was dropped for exceeding 16 KiB. Invalid adapter data returns 502. Stage reads this view live from the harness.

  A file with `countsUnknown: true` supplies a path without reliable totals.
  T3 activity `details` includes `providerInstance`, `model`,
  `runtimeMode`, `interactionMode`, `branch` and `worktree`.
  Claude Code details can contain `permissionMode`, `effort` and `worktree` (path) when reported.

- `GET /api/tasks/:id/queue` (operation `queueManage`, the caller's own task included). Returns 200 `{"messages": [{id, text, delivery, createdAt, source, truncated?}]}` for the current session in native queue order. `text` is a preview capped at 2000 runes, and `truncated: true` marks a preview the harness or Stage shortened, `delivery` is `queue|steer`, and `source` is `stage|harness` or empty when unknown. An unknown `createdAt` is the zero timestamp. An empty queue returns `{"messages":[]}`.
- `DELETE /api/tasks/:id/queue/:qid` cancels a queued message. `POST /api/tasks/:id/queue/:qid/steer` promotes it to a steer. Both require `queueManage` and return 204 on success, 404 if the item is gone or 403 `principal_forbidden` for an agent. An unavailable queue operation returns 409 `operation_unavailable` with its reason. A steer that cannot run now may return 409 `session_busy`. Success records the action on the task timeline without the message text.
- `PATCH /api/tasks/:id/queue/:qid` with `{"text": string}` (operation `queueEdit`) replaces the whole text of a queued message. The message keeps its ID and position. Text must be nonblank and at most 32 KiB (400). The harness keeps no revision, so the last edit wins; an edit that lands before the harness dispatches the message is what it delivers. Edit only from full text: a `truncated` preview is not the message.
- `POST /api/tasks/:id/queue/:qid/move` with `{"before": qid}` (operation `queueReorder`) places the message before another queued message; an empty or missing `before` moves it to the end. Moving a message to its current position succeeds, and `before` equal to `:qid` returns 400. A `before` message that left the queue returns 409 `session_busy`; refresh and retry.
- Edit and move return 204, 404 when `:qid` has left the queue (dispatched, cancelled or consumed), 403 `principal_forbidden` for an agent and 409 `operation_unavailable` with the declared reason. Success records "Queued message edited from Stage" or "Queued message moved from Stage" without the text.

### `POST /api/tasks/:id/duplicate`
New `backlog` task with the same project, title, prompt, images (copied), execution config (launch options included); no copied notes, no tree, no needs, no schedule.
An optional JSON draft takes `title`, `prompt`, `connectionId`, `workspaceId`, and optional `projectId`, `executionConfig`, and `attachmentIds` under the create rules. For a draft, `attachmentIds` selects source images to copy and staged images to attach. Both forms record the source link in the copy's journal.
201 `Task`. 404.

## Journals

Task and tree journals contain immutable notes and events. Task notes belong to the task; a tree read combines its own notes/events with notes of its current members. Moving a task moves its notes into the destination aggregate. Tree notes and historical events stay in their original tree. Move events in both trees carry `fromTreeId` and `toTreeId`.

API v2 removes task `notes`. Create accepts `initialNote`; PATCH rejects both `notes` and `initialNote`. Schedule `notes` remains a template, appended as each spawned task's initial note. New or edited templates must be UTF-8 and at most 16 KiB; whitespace-only templates produce no note. Existing oversized templates remain unchanged and spawn numbered notes in original text order, each within 16 KiB including its part heading, preserving all text and UTF-8 boundaries. Duplicate copies no notes and records a source-link event. Old task notes are discarded, not imported. Existing task event history remains available; accurate historical tree events begin at rollout, without reconstructing past membership.

### `GET /api/tasks/:id/journal`, `GET /api/trees/:id/journal`

200 `{ "entries": JournalEntry[], "nextCursor": string | null }`, newest immutable ID first. Query: `kind=notes|events|all` (default `notes`), exact `category`, text substring `q`, `cursor`, `limit` (default 20, range 1..100). `taskId` is a tree-only filter matching entry task or source task. Empty category means no category filter. Entries preview at most 600 Unicode runes; `truncated` identifies previews. Cursor is opaque and bound to owner and filters. A tree membership change invalidates it with 409; restart from the first page. 400 invalid query/cursor, 404 owner missing.

```json
{
  "id": 123,
  "kind": "note",
  "taskId": null,
  "treeId": 3,
  "sourceTaskId": 12,
  "sourceSession": { "connectionId": 1, "externalSessionId": "session-abc" },
  "attempt": null,
  "category": "decision",
  "text": "Keep the public contract stable.",
  "eventType": "",
  "fromTreeId": null,
  "toTreeId": null,
  "createdAt": "2026-11-16T10:00:00Z",
  "createdBy": 1,
  "sourceMachineId": null,
  "truncated": false
}
```

`kind` is `note|event`. `createdBy`: the note's author, or the user behind an event Stage writes directly (acceptance, duplicate); derived events (task state, tree, membership and needs; [storage.md](storage.md#journal-events)) carry the default user. For notes, exactly one of `taskId` and `treeId` denotes ownership. Task events can also carry a `treeId` snapshot; tree events have `treeId` and optional `sourceTaskId`. `sourceSession` is the scoped session that authored the note or produced the event, or null when no source is known. Provenance and IDs never change. Empty `category` means uncategorized; `eventType` is empty for notes. Nullable provenance fields are always emitted.

### `GET /api/journal/:id`

200 full `JournalEntry`, with `truncated: false`. 404 missing entry.

### `POST /api/tasks/:id/journal`, `POST /api/trees/:id/journal`

Body `{ "text": string, "requestId": string, "category"?: string, "sourceTaskId"?: number, "sourceSession"?: {connectionId, externalSessionId} }`. Text must be nonblank UTF-8, at most 16 KiB. Category is optional: empty (uncategorized), `finding`, `decision`, `blocker`, or `outcome`; other values are 400 for append and reads. `requestId` is required and scoped to the owner: retry identical content and provenance to return the existing entry; different content with the same key is 409. A tree note's `sourceTaskId` must currently belong to that tree; a committed retry still succeeds after it moves. 201 full entry for both append and retry; 400 invalid input, 404 missing owner/source, 409 stale provenance or conflicting retry.

Appending is allowed on closed work. It records context without reopening, scheduling, launching, or sending a session message. There is no edit/delete note endpoint. Notes and execution protect their task and associated tree from deletion, including after the task leaves.

## Trees

A tree is a DAG of tasks: each member's `needs` are members that must be completed by the user in Stage before it starts. It is the only way to express dependencies. A task is in at most one tree; trees may span projects. Rules in "Tree rules".

`Tree`:
```json
{ "id": 3, "title": "Ship auth", "runBy": "stage", "review": "optional", "status": "open", "finishedAt": null, "finishedBy": null, "finishReason": null, "archivedAt": null, "createdAt": "2026-11-08T09:59:00Z", "createdBy": 1, "sourceMachineId": null, "updatedAt": "2026-11-08T10:00:00Z", "deletable": false }
```
`runBy`: who runs the tree's members, `stage` or `agent` (see "Tree rules"); every member follows it.
`status`: `open | completed | closed` (see "Outcomes"); `finishedAt`, `finishedBy` (`user|agent|system`), `finishReason`: when, by whom and why it was completed or closed (null while open); `archivedAt`: the separate archive flag (null = not archived); `deletable`: the tree and every member have no recorded work and no member started (`DELETE` removes the tree and its tasks).
`TreeDetail` = `Tree` + `TreeTimes` + `{ "tasks": Task[] (by id), "edges": [{ "taskId": 9, "needId": 5 }], "levels": [[5, 7], [9]], "events": TaskEvent[] }`. `levels`: member ids per level, roots first; a task's level is the longest need path to a root; each level by id. `events`: the members' 50 newest task events, newest first (`{ id, taskId, fromState, toState, detail, at }`), retained temporarily for compatibility. New tree Activity reads the journal.

`TreeTimes` = `{ "startedAt": string | null, "lastActivityAt": string }`. `startedAt`: the earliest member `launchedAt` (null before any launch). `lastActivityAt`: the latest tree metadata, journal entry, current member update or member session update (so an agent working counts as activity).

`TreeSummary` = `Tree` + `TreeTimes` + `{ "counts": TreeCounts, "levels": number, "projects": string[] (member project titles, sorted), "projectRefs": { "id": number, "title": string }[] (member projects, sorted by title then id; the list row links each), "harnesses": string[] (member tasks' harness kinds, sorted), "connectionIds": number[] (member tasks' harness connections, ascending), "recentConnectionIds": number[] (`connectionIds` with the latest member or session activity first; the list row names that one's machine), "completedAt": string | null }`. `counts`: `{ total, backlog, blocked, ready, running, needsInput, toReview, failed, completed, closed }`, by member `status` (`blocked` and `ready` split `backlog`; `running` includes launching; `failed` includes interrupted and cancelled). `completedAt`: once every member is completed or closed, the latest acceptance or close, else the tree's `finishedAt`, else null.

### `GET /api/trees`
Query (all optional): `status` (`active` default: open, not archived trees with a member neither completed nor closed; `completed`: completed, or open with every member completed or closed; `closed`; `finished`: `completed` or `closed`; these four exclude archived trees; `archived`; `all`; else 400), `all=1` (= `status=all`), `completedFrom` (with `active`: also not archived trees completed or closed at or after it), `completedBefore` (the latest member acceptance is before it), `project` (a member is in that project). 200 `{ "trees": TreeSummary[] }`, `createdAt` desc, then `id` desc (stable: activity never reorders the list). Paging: `limit`, `cursor` and `sort` as on `GET /api/tasks` (`sort=completed` orders by the latest member acceptance); with `limit`, 200 `{ "trees": TreeSummary[], "nextCursor": string | null, "total": number }`.

### `POST /api/trees`
Body `{ "title": string, "runBy"?: RunBy, "review"?: Review, "tasks": [{ "taskId": number, "needs"?: number[] }] }`: creates the tree, moves each listed task into it (a member of another tree is spliced out there), then sets each listed `needs` (omitted keeps the task's needs). One transaction. 201 `TreeDetail`. 400 blank title, no tasks, a task listed twice, bad `runBy` or `review`. 404 task / need. 409 tree rule broken.

### `GET /api/trees/:id`
200 `TreeDetail`. 404. `?brief=1` (or `true`) adds `brief`, the tree brief (see "Agent-run tasks"): 200 `TreeDetail` + `{ "brief": string }`. `0`, `false` or empty: the plain detail; other values 400 `brief must be 1 or true`.

### `PATCH /api/trees/:id`
Body: any of `title`, `runBy` (`stage|agent`) or `review` (`optional|required`, any status). `status` is 400 (`status was removed: POST /api/trees/{id}/complete, close, reopen, archive or unarchive`). 200 `TreeDetail`. 400. 404. Switching to `agent` stops automatic launches and makes released members ready (each notifies once); switching to `stage` launches them on the next reconcile. Member claims stay open either way. The tree journal records `tree_config_changed` (`Title: a -> b; run by: stage -> agent`, then `; review: optional -> required` when it changed). `runBy` 409 on a finished tree.

### `POST /api/trees/:id/complete`, `POST /api/trees/:id/close`
Body `{ "requestId"?: string, "reason"?: string }`: completes or closes the tree; every member neither completed nor closed is closed with it (`closedWithTree`). An agent must give a reason to close (400 `reason_required`). 200 `TreeDetail`. 404. 409 while a member is `launching|running|needs_input` (`#N is running: stop it first`), and on a tree finished with the other outcome (reopen it first); the same outcome replays. Journal: `tree_status_changed` (`open -> closed by you; 3 closed with it`) and one `task_closed` per member closed with it.

### `POST /api/trees/:id/reopen`
Empty body. Reopens a finished tree and the members closed with it; members closed on their own stay closed. An agent cannot reopen a tree a person finished (403 `reopen_forbidden`). 200 `TreeDetail`. 404.

### `POST /api/trees/:id/archive`, `POST /api/trees/:id/unarchive`
Sets or clears the archive flag; the outcome stays. Archive is 409 while a member is active. 200 `TreeDetail`. 404.

### `DELETE /api/trees/:id`
Deletes the tree and every member task only when `deletable`: no recorded work in the tree or its members and no member ever started. 204. 404. 409 otherwise (archive instead). Protection survives a task leaving the tree.

### `POST /api/trees/:id/dissolve`
Detaches the tasks, clears their needs, and archives the tree. Its identity and journal remain readable. 204. 404.

### `POST /api/trees/:id/tasks`
Body `{ "taskId": number, "needs"?: number[] }`: adds the task (a member of another tree moves: it is spliced out there and loses its needs), then sets `needs` when given. 200 `TreeDetail`. 404 tree / task / need. 409 tree rule broken.

### `DELETE /api/trees/:id/tasks/:taskId`
Splices the task out: its dependents take over its needs; the task stays, standalone, with the tree's `runBy` as its own. An emptied tree is archived. 204. 404 (also when the task is not in that tree).

### `POST /api/trees/:id/start`
"Start ready": starts every `ready` member (same as `POST /api/tasks/:id/start` each). 200 `{ "started": Task[], "errors": [{ "taskId": number, "error": string }] }`. 404. 409 on a finished or archived tree.

### `POST /api/trees/:id/target`
Quick switch: changes one run target dimension on every unstarted member (state `backlog`, not closed), keeping the others where the new target takes them. Body: at least one of `{ "machineId"?: number, "harness"?: string, "model"?: string, "effort"?: string }` (none: 400; unknown machine or harness kind: 400). `model: ""` and `effort: ""` are the harness default (`effort: ""` removes the effort option). Effort is defined by declaration, never by harness or option id: the first option of the model's config set (harness-wide, then the model's own) whose kind is `choice` with no `dependsOn`; a model without one takes no effort (a non-empty `effort` is then a skip). Members in other states are ignored and not listed.

Per member: the target machine is `machineId`, else the member's current machine; the harness is `harness`, else its current one (a member with no harness needs both, else a skip `machine` or `harness`). The connection is that harness's active connection on that machine (none, or not usable: skip `harness`, e.g. `No Codex on studio.`). A new connection pins the one eligible workspace of the member's project there (listed, not blocked, grouped in the project, as the app suggests one); none or several is a skip `workspace`. The same connection keeps its workspace. The model is `model`, else the current one, and must be offered by the connection (else skip `model`). The effort is `effort`, else the member's current effort (by its current model's effort option); a non-empty one must be a value of the new model's effort option (else skip `effort`; a carried effort under a model with no effort is dropped). Other options, the permission and the mode are kept only while the target takes them (declared, a value it takes, dependency met), else dropped or cleared. When the target machine is offline its capabilities are not read: the config stays as is with the asked model and effort applied (checked at launch, as `PATCH /api/tasks/:id`), and an effort whose option can't be read on either connection is a skip `effort`. Each member saves through `PATCH /api/tasks/:id`'s validation, one at a time; a member that left backlog meanwhile (launched, claimed or closed) is a skip `state` with reason `started`. A member already on the resolved target is `unchanged`.

200:

```
{ "updated": number[], "unchanged": number[], "skipped": [{ "taskId": number,
  "field": "machine" | "harness" | "workspace" | "model" | "effort" | "state", "reason": string,
  "draft": { "machineId": number | null, "harness": string | null, "connectionId": number | null,
    "workspaceId": string | null, "model": string, "effort": string } }] }
```

A skipped member is left as it was. `draft` is the partial target it would have had: the skipped field and what depends on it are null (`model` and `effort` `""`): `machine` clears the connection and workspace, `harness` also the model and effort, `model` the effort. 404 unknown tree. 409 `finished` on a completed or closed tree.

## Agent-run tasks

A task can run without Stage launching it ([ADR 0016](adr/0016-agent-run-tasks.md)). Whether Stage or an agent runs a tree is chosen when planning, with its `runBy` ([ADR 0023](adr/0023-run-by.md)). An agent (any harness, any number of sessions or subagents, or an app outside Stage) reads the task or tree, claims it, does the work itself and reports the outcome. Stage launches nothing and watches no session for it; its state is what the agent reports. A person reports work finished elsewhere through the same report route. These are agent routes: people and agents call them alike. The caller session (`Stage-Caller-Session`, which the CLI and MCP tools send) is recorded on the claim. A claim is exclusive by default ([ADR 0025](adr/0025-ready-work-and-exclusive-claims.md)): it holds the task for that session, and another session's claim is 409 `claim_held`; reports and release stay open to anyone. A request naming no caller session is valid (its claim holds for callers that name none). `actor` on a claim is `agent` for an agent principal, else `user`.

Task events record each step: `claimed by agent|you; Stage does not launch or watch a session for it`, `taken over by agent|you; its session is no longer followed`, `reported done by agent|you` (with `; result replaced (revision N)` for a done report on completed work, or `; already completed; review required` when review holds an agent's; [ADR 0030](adr/0030-one-task-status.md)), `reported failed by agent|you: <reason>`, `asked by agent|you: <question>` and `answered by you|agent` (see "Agent questions"), and `released by agent|you; back to backlog`. Each change publishes like any task transition (notifications, tree updates).

### Ready work

Ready work is what an agent may take ([ADR 0025](adr/0025-ready-work-and-exclusive-claims.md)): a `backlog` task, not archived and not in a done or archived tree, run by agent (a standalone task's own `runBy`, a member's tree's), whose `readiness` is `ready`, with no open claim. Members of trees run by Stage and standalone tasks run by Stage never list, with or without a harness connection. Oldest ready first: `readyAt` (needs completed), else when it entered backlog (`stateSince`), else `createdAt`, then id.

Scope, in order: `project` (an id, or `all` for every project); else `tree` alone (any project); else the caller session's project as its context resolves it (the task it runs or claimed, else its verified workspace's project, see "Agent interface"); else 400 `{code: "project_required"}` with the reason (`stage next --project P | --all | --tree ID`). `scope` in each response names what was used: `{ "projectId", "treeId", "source": "project" | "tree" | "session" | "all" }`.

### `GET /api/tasks/ready`
Query: `project` (id or `all`), `tree` (id), `limit` (1 to 100, default 20), `brief` (`1`/`true`; `0`, `false` or empty: none). 200 `{ "scope": ReadyScope, "tasks": [Task + { "readySince": string, "brief"?: string }] }`. 400 bad values or `project_required`. 404 unknown tree or project. With `brief`, each task carries its ready brief: the claim brief's `<stage-task>` block and accepted handoffs, then a `<stage-ready task="N">` block saying it is ready and not claimed and how to claim it.

### `POST /api/tasks/claim-next`
Body (optional, strict) `{ "project"?: number | "all", "treeId"?: number, "exclusive"?: boolean, "reporter"?: Reporter }` (`exclusive` default true). Claims the first ready task in scope for the caller: each candidate is claimed under its task lock and rechecked in the claim's transaction (still backlog, ready, run by agent, unclaimed); one another caller took is skipped, so two callers never take the same task. 201 `{ "task": Task, "brief": string, "created": true, "scope": ReadyScope }` (the claim shape); 200 `{ "task": null, "brief": "", "created": false, "scope": ReadyScope }` when nothing is ready. 400 as `GET /api/tasks/ready`.

### Claim brief

`POST /api/tasks/:id/claim` returns the brief a launch would have sent: a `<stage-task id="N">` block (task id and title, the tree id, title and needs when in a tree, the prompt or `(no prompt)`), then one accepted handoff block per need (as at launch, see "Handoff"), then a `<stage-agent-run task="N">` block: Stage launches and watches no session for the task and relies on reports; work in this session, others or subagents; progress with `append_note` (notes keep the claim fresh; with none for `STAGE_CLAIM_STALE_AFTER` it reads stale and anyone may release it); an exclusive claim's brief says other sessions' claims are refused until it reports or releases; ask the user with `report_task` `needs_input` (`stage task ask N --question TEXT [--option O]... --wait`), wait with `wait_task {id, question}` and read the answer and the user's messages in `get_task`'s `agentInbox`; say who you are with `reporter` (`--as`, `--harness`, `--session-url`) and list other sessions or subagents with `attach_session` (`stage task attach N`); done with `report_task` with summary and optional branch, worktree, pull request, commit and links (completes the task unless `complete: false`; when the task's review is required, it says the report leaves the task done for a person instead); failed with `report_task`; hand back with `release_task`. Each line names the MCP tool and the CLI command; a last line gives the HTTP routes (notes `POST /api/tasks/N/journal`, ask, done and failed `POST /api/tasks/N/report`, release `POST /api/tasks/N/release`, read `GET /api/tasks/N`, and the `Stage-Caller-Session` header) with the HTTP address. The CLI and address are those of the machine the request came through ([ADR 0028](adr/0028-agent-surface.md)): through a worker's agent gateway, the CLI name that worker reported and its gateway address; otherwise the server's CLI name and `STAGE_PUBLIC_URL` (shared access: the agent socket or credential). The ready brief names the same CLI and adds `POST /api/tasks/N/claim`. The brief carries no journal instruction block and is not stored.

### Pickup brief

`GET /api/tasks/:id?brief=1` (MCP `get_task {brief: true}`, CLI `stage task show ID --brief`) returns what an agent needs to take the task anywhere, whatever its state ([ADR 0027](adr/0027-agent-run-work-in-the-app.md)), self-contained for an agent in a harness with no Stage skill ([ADR 0028](adr/0028-agent-surface.md)): a `<stage-interfaces>` block (how to reach Stage: the CLI named for the request's machine with a note that another install may be named differently, MCP and its runner profile, the HTTP address as in a claim brief, the caller session, never install one), the claim brief's `<stage-task id="N">` block and accepted handoffs, then a `<stage-pickup task="N">` block with the claim line that fits: a ready task, the ready brief's line; a backlog task waiting on needs, which needs are not completed yet and to claim it once they are; a backlog member of a tree run by Stage, to switch the tree to run by agent first; a standalone backlog task run by Stage, that it may be claimed directly or set to run by agent; a backlog member of a done or archived tree, that it cannot be claimed; a failed, interrupted or cancelled task, that a claim takes its attempt over; a running or needs-input task Stage launched, that a claim takes its session over (or to report work finished elsewhere); a launching task, to wait for its session; an open claim, who holds it (and whether it reads stale) and to report it or release it first; a `done` task, to report it; a completed task, to reopen it first. Each line names the MCP tool and the CLI command, and a claim the HTTP route (`POST /api/tasks/N/claim`). Unless the task is completed, the claim brief's `<stage-agent-run>` block follows, led "Once you claim task #N:". The app's Hand to agent copies it. Not stored.

### Tree brief

`GET /api/trees/:id?brief=1` returns `brief`: the pickup brief's `<stage-interfaces>` block (see `GET /api/tasks/:id`), then a `<stage-tree id="N">` block headed `Tree #N <title> (run by stage|agent, review optional|required, status S).`; with review required, a line that a done report leaves a member done for a person and dependents wait; then, run by agent, that Stage launches none of its members on its own and members whose needs are completed read ready, or, run by Stage, that Stage launches members once their needs are completed and to switch the tree to run by agent first (`update_tree {id, runBy: "agent"}`, `stage tree edit N --run-by agent`) to run them yourself; the ordering rule (members on one level may run in parallel; a member may start once every need is completed in Stage; claim a member before working it and report it when done); where the ready members and their briefs are (`stage tree next N`, `list_ready {treeId: N, briefs: true}`) and how to take the next one (`claim_next {treeId: N}`, `stage next --tree N --claim`); an HTTP line (ready members `GET /api/tasks/ready?tree=N&brief=1`, take the next `POST /api/tasks/claim-next {"treeId": N}`, run by agent `PATCH /api/trees/N {"runBy": "agent"}`); then each level and member: `- #id title [state] needs #a #b`, where state is `completed`, else the readiness, else the task state, with ` (agent-run)` for an open claim and ` (agent-run, stale)` for a stale one. An uncompleted member adds its prompt; a completed one its accepted branch, pull request and result (at most 600 characters, ending `[truncated; get_task for more]`).

### `POST /api/tasks/:id/claim`
Body (optional, strict) `{ "exclusive"?: boolean, "reporter"?: Reporter }` (`exclusive` default true; `reporter`: see "Reporters and claim sessions"). Opens a claim: the task moves to `running` with no launch (a `running` task records the claim as a same-state event). 201 `{ "task": Task, "brief": string, "created": true }`. An open claim: the caller's own (the same caller session, or none on both sides) is returned as is, 200 with `created: false`, and made exclusive when asked; another session's is returned the same way only when neither it nor this request is exclusive, else 409 `{ "error", "code": "claim_held", "holder": AgentRun }` (the holder's `agentRun`, with `stale`; the error names its session and how to release it). No other gates are checked again. A claim returned as is lists the caller on it (see "Reporters and claim sessions"). 404. 409:
- a completed task (`Task is completed. Reopen it before claiming it.`), `launching` (wait for its launch or link its session), `done` (`Task #N already finished. Report it to complete it (report_task, stage task done N).`: report it, no claim needed), any other state outside `backlog|failed|interrupted|cancelled|running|needs_input`;
- a `backlog` task whose needs lack acceptance (`Prerequisites [..] need completion in Stage before #N can be claimed.`);
- a member of a done or archived tree;
- `tree_run_by_stage`: any `backlog` member, roots included, of a tree run by Stage. Stage starts that tree's members itself; switch the tree to run by agent first (`Tree N is run by Stage: ... switch the tree to run by agent first (update_tree {id: N, runBy: "agent"}, stage tree edit N --run-by agent), then claim them.`). Members that already ran (`failed`, `interrupted`, `cancelled`, `running`, `needs_input`) are claimable without it (a takeover).

Claiming a Stage-launched `running` or `needs_input` task takes its session over (`agentRun.tookOver`).

`POST /api/tasks` with `claim: true` creates a task and opens this claim in one transaction, with the same response and gates ([ADR 0022](adr/0022-claim-replaces-adoption.md)).

### `POST /api/tasks/:id/report`
Body `{ "state": "completed" | "closed" | "failed" | "needs_input", "summary"?: string, "reason"?: string, "branch"?: string, "worktree"?: string, "prUrl"?: string, "commit"?: string, "links"?: [{label, url}], "reporter"?: Reporter, "complete"?: boolean, "question"?: string, "options"?: string[], "requestId": string }`. Strict: unknown fields 400. `needs_input` asks the user a question and keeps the claim open: see "Agent questions". `question` and `options` apply to it only.
- `done` requires a nonblank `summary` and takes no `reason`; `failed` requires a nonblank `reason` and cannot take `complete: true`. `summary` and `reason`: UTF-8, at most 16 KiB. `branch`, `worktree`, `prUrl`, `commit`: UTF-8, at most 2 KiB. `links`: at most 20, each a nonblank `label` (at most 200 bytes) and `url` (at most 2 KiB); both trimmed, neither checked. `reporter` applies to every state (see "Reporters and claim sessions"); a report from a caller not yet listed on the open claim lists it before the claim ends. `requestId` is required.
- **Self-report.** With no open claim, a report whose caller session is the task's current session, on an attempt no claim covers (`agentRun` null), records the outcome without a takeover ([ADR 0016](adr/0016-agent-run-tasks.md#self-report)). The report gates below apply (launching, backlog, a closed tree). Stage stores an ended claim with `self_report` for replay and the session's current execution (from its stored observation); it never reads as `agentRun`. The session stays followed: Task JSON keeps its session, link, usage and activity, and an accepted result keeps the observed session link and run. Observations of the execution the session reported in are stored only (no transition, no inferred completion); a later execution moves the task as usual, a follow-up turn after done included. On a completed task, a `done` report from any caller (this session, another, or none) appends its note, replaces the accepted result as a new revision without a claim or takeover, records the same-state event `reported done by agent|you; result replaced (revision N)` and returns `acceptanceId` with `replaced: true`; review required holds an agent's (event `reported done by agent; already completed; review required`, `acceptanceId` the current one) ([ADR 0030](adr/0030-one-task-status.md)). `failed` is 409 `Task is completed. Reopen it before claiming it.`. A self-report and an inferred completion lock the task row, so one attempt never completes twice.
- With no open claim, any other report (another caller session, or none) first claims a `running`, `needs_input`, `failed`, `interrupted`, `cancelled` or `done` task (an implicit takeover; the claim gates apply except `tree_run_by_stage` and the refusal of done work). A `done` task that is not completed (finished by its session, or reported with `complete: false`) is claimed for its current attempt without a state change: a `done` report records the same-state event `reported done by agent|you` and, unless `complete: false`, completes it; a `failed` report moves it to `failed`. A completed task is 409 `Task is completed. Reopen it before claiming it.`; a `backlog` task is 409 `Task #N has not run. Claim it first (...)`; other states 409 `task is <state>; nothing to report on`.
- Any caller may report any task, its own included: the report is the one way an agent finishes work ([ADR 0016](adr/0016-agent-run-tasks.md#one-way-to-finish)).
- The summary (`done`, category `outcome`) or reason (`failed`, category `blocker`) is appended as a task note with the caller session as its source. The task moves to `done` or `failed` (`lastError` = the reason), and the claim ends (`reported`), withdrawing a pending question (`closeReason: "reported"`).
- `done` with `complete` omitted or `true` also completes the task through the acceptance transaction (see "User acceptance"): the summary is the accepted reply and the reported references replace the observed ones; `commit`, `links` and the reporter (the report's, else the one listed for its caller) join the evidence. A still-active session does not block it. `complete: false` leaves the task `done` for review.
- Review required ([ADR 0026](adr/0026-review-policy.md)): when the task's `effectiveReview` is `required`, an agent's `done` report leaves it `done` whatever `complete` says: the note and event (`reported done by agent; review required`) are recorded and the claim ends, but no acceptance is made; the response has `reviewRequired: true` and `message`. A report is an agent's when its actor is an agent principal (MCP, or an agent credential) or it names a caller session (a CLI or HTTP report from a harness session). A person's report, naming no caller session (the app's "Finished elsewhere"), is the review and completes the task.
- `requestId` is scoped to the task and shared by every report state: the same key and identical body return the current task with `replayed: true` and nothing applied; the same key with another body (or another state) is 409 `requestId already used with different content`.

200 `{ "task": Task, "acceptanceId": number | null, "replayed": boolean, "question": AgentQuestion | null, "reviewRequired": boolean, "message"?: string }`. `question`: what a `needs_input` report asked (its replay returns it as it stands now). `acceptanceId`: the acceptance this report created (null when it did not complete); a replay of a completing report returns the task's current acceptance. `reviewRequired`: review held a report that would have completed the task; `message` (only then): `Review required: the task stays done until a person reviews and completes it in Stage.` A replay of an agent's completing report reads `reviewRequired: true` while the task has no acceptance. 400 invalid body. 404. 409 as above.

### Agent questions
An agent working a claimed task asks the user through Stage, and the user answers in Stage ([ADR 0016](adr/0016-agent-run-tasks.md#agent-questions)). The question reuses the session request shape, so the app's answer UI, the dashboard and inbox rows and the needs-input notification are shared with Stage-launched sessions.

- **Ask.** `POST /api/tasks/:id/report` `{ "state": "needs_input", "question": string, "options"?: string[], "requestId": string }`. `question`: nonblank UTF-8, at most 16 KiB. `options`: at most 10 suggested answers, each nonblank UTF-8 without surrounding spaces, at most 200 bytes, no duplicates; the user may always type an answer. It takes no `summary`, `reason`, references or `complete` (400). With no open claim it first takes the task over as a report does (`running`, `needs_input`, `failed`, `interrupted`, `cancelled`); a `done` task is 409 `Task #N already finished; report it done or failed instead of asking.` and a `backlog` task must be claimed first. From the task's own current session with no claim on the attempt (a [self-report](#post-apitasksidreport) caller), it is 409 `{"code": "self_session_question"}`: Stage keeps following that session, so it asks through its harness (Stage shows that request), or claims the task first. The question is appended as a task note (`Question: <question>`, then `Options:` and one `- <option>` line each) with the caller session as its source; the task moves to `needs_input` (a same-state event when it already needs input), which sends the needs-input notification and shows the dashboard row; the claim stays open and its `reportedAt` refreshes. **One question at a time**: another `needs_input` report while one pends is 409 `{"code": "question_pending"}` naming the pending question (the same `requestId` replays).
- **Read.** `GET /api/tasks/:id/requests` on an agent-run task (`agentRun.active`) needs no session or connection: it lists the pending question as `{id: "q<questionId>", kind: "question", title: "Agent asks", questions: [{id: "answer", prompt: <question>, options?: [{label}], custom: true}], createdAt}`, else `[]`. Agents read it with `list_requests` (CLI `task requests`), and `get_task`'s `agentInbox`.
- **Answer.** `POST /api/tasks/:id/requests/q<questionId>` (a person's route, [ADR 0021](adr/0021-agent-session-reads.md)) with `{"answers": {"answer": [text]}}`, `{"option": label}` or `{"text": text}`: one nonblank answer, at most 16 KiB; an unknown question id in `answers` is 400. The answer is stored on the question, appended as a task note (`Answer: <text>`) by the person, and the task moves back to `running` (event `answered by you`). 200 `Task`. 404 when the question is no longer pending (answered, or withdrawn by a report or release). `expectedStateRevision` guards it like a session answer: 409 `already_answered` unless the task still needs input at that revision and the question is unanswered.
- **Messages.** A person leaves an agent-run task a message as an ordinary task note (`POST /api/tasks/:id/journal`), not through `POST /api/tasks/:id/messages`, which needs a session. Every note a person adds to the task after the claim opened is a message (question and answer notes excluded).
- **Inbox.** Task detail (`GET /api/tasks/:id`) carries `agentInbox` while `agentRun` is non-null, else null: `{ "questions": AgentQuestion[], "messages": [{id, text, category?, createdAt}], "notes": [{id, text, category?, createdAt}] }`, each oldest first, for the claim `agentRun` shows. `messages` are the notes people wrote since the claim; `notes` the rest since the claim (the agent's progress, findings and reported outcome), question and answer notes excluded from both ([ADR 0027](adr/0027-agent-run-work-in-the-app.md)). Each keeps the newest 100 (`id` is the journal entry id; `category` omitted when the note has none). `AgentQuestion`: `{id, requestId, question, options, askedAt, askedBy: "agent"|"user", answer, answeredAt, answeredBy: "agent"|"user"|null, closedAt, closeReason: "reported"|"released"|null}`.
- **Wait.** `wait_task` takes `question` (a question id: returns once it is answered or withdrawn) and `messageAfter` (a journal entry id, 0 for any: returns once a newer message exists); either one also returns when the claim ends, and `until` then defaults to `done failed interrupted cancelled`. The result adds `question` and `messages` (newer than `messageAfter`). CLI: `stage task ask ID --question TEXT [--option O]... [--wait [--timeout 1h]] [--request-id K]` prints the question id or, with `--wait`, the answer (exit 3 on timeout, 1 when withdrawn); `stage task wait ID --question QID | --message-after N`; `stage task show` prints the inbox.
- A report (`done` or `failed`) withdraws a pending question (`closeReason: "reported"`), and so does a release (`"released"`).

### Reporters and claim sessions
Stage shows who works an agent-run task even when the agent's harness has no Stage connection ([ADR 0016](adr/0016-agent-run-tasks.md#reporters-sessions-and-evidence)). Stage records all of it as given and verifies none of it.

- **Reporter.** `Reporter`: `{ "label"?: string, "harness"?: string, "url"?: string }`: what to call the worker (a session or chat title), its harness or app by name and a link to its session. Trimmed; at least one nonblank field (else 400 `reporter needs a label, harness or url`); `label` at most 200 bytes, `harness` 100, `url` 2 KiB, UTF-8. Unknown fields 400. Not checked as a URL: the app links it only when it is `http` or `https`. Claims (`POST /api/tasks/:id/claim`, `POST /api/tasks/claim-next`, `POST /api/tasks` with `claim`) record it on a new claim as `agentRun.reporter`; reports carry it too. It sits beside the caller session, which stays the attribution.
- **Sessions.** An open claim lists the sessions working it besides its claimant in `agentRun.sessions`. A caller is listed by its caller session (one row per session; a repeat with a nonempty reporter replaces it) or, naming none, by its exact reporter. The claimant (the claim's caller session, or with none on both sides the same actor whose reporter matches or is unset) is never listed again; a nonempty reporter from it replaces `agentRun.reporter`. A caller with no session and no reporter lists nothing. Listed: `POST /api/tasks/:id/claim/sessions`, a claim on an open claim the caller holds or shares, and any report (`done`, `failed`, `needs_input`) from a caller not yet listed. A self-report is no claim on the work and lists nothing. A listed session counts as working the task: `GET /api/connections/:connectionId/sessions/:id/context` resolves the claim's task for it, and its claim on an exclusive claim is its own (200, not `claim_held`). Only the claimant makes a shared claim exclusive (a listed session asking for it gets `claim_held`). Nothing detaches a session; the list ends with the claim.
- **`POST /api/tasks/:id/claim/sessions`** body (optional, strict) `{ "reporter"?: Reporter }`, with the caller session (`Stage-Caller-Session`): lists the caller on the task's open claim and refreshes its `reportedAt`. Anyone may attach, an exclusive claim included: exclusivity refuses claims, not helpers. No state change and no event. 200 `Task`. 400 with no caller session and no reporter. 404. 409 `Task #N is not claimed.`

### `POST /api/tasks/:id/release`
Ends the open claim and returns the task to `backlog`, where it reads ready again if its needs allow; `agentRun` reads null. A pending question is withdrawn (`closeReason: "released"`). A claim taken over from a session leaves that session unfollowed: the task is in `backlog`, which observations do not move, and a later Start begins a new attempt. 200 `Task`. 404. 409 `Task #N is not claimed.`

### `POST /api/tasks/:id/discard-run`
Discards the task's run and returns it to `backlog` ([ADR 0029](adr/0029-discard-a-run.md)). Body (strict) `{ "attempt": number, "stop"?: boolean, "prompt"?: string }`:
- `attempt`: the task's `launchAttempt` the caller saw (0 for work only ever claimed). A repeat for an attempt already discarded replays (200, `replayed: true`); another attempt is 409.
- `stop`: on a `running` or `needs_input` task with a session, ask the harness to stop it first (`task_stopped` journal event). A failed stop changes nothing and returns its error (409 `operation_unavailable` when the harness declares stop unavailable, 502 on a harness failure).
- `prompt`: replaces the prompt for the next run (nonblank UTF-8).

Takes `done` (not completed), `failed`, `interrupted`, `cancelled`, `running` or `needs_input`. The task's current session is cleared (its attempt keeps it, so `sessions` lists it with `current: false`); observations of the backlog task change nothing; `runDiscardedAt` holds it until Start or a claim. The task event reads `run discarded by you|agent; back to backlog`, plus `; session stopped`, `; session left running` and `; prompt edited` when they apply. 200 `{ "task": Task, "replayed": boolean }`. 400 invalid body. 403 `self_action_forbidden` when the caller session owns the task. 404. 409: completed (`Change its state back`), an open claim (`Release it instead`), launch not confirmed, no run (`backlog`), or another attempt.

A report (`POST /api/tasks/:id/report`) from a session recorded on the task that is not its current session (an earlier attempt, or one whose run was discarded) is kept as a task note (`Report from attempt N, which Stage no longer follows. Done: …`) and changes no state or claim: 200 with `superseded: true` and `message`. A retry with the same `requestId` replays the note.

Tree claims (`POST /api/trees/:id/claim` and `/release`) were removed by [ADR 0023](adr/0023-run-by.md) and return 404: set the tree's `runBy` to `agent` instead (`PATCH /api/trees/:id`).

### Review policy
`review` on a tree (`optional|required`, default `optional`) and on a task (null inherits the tree's; `optional` outside a tree) decides whether work finishes without a person ([ADR 0026](adr/0026-review-policy.md)). With `optional`, an agent's `done` report and an inferred completion complete the task as described here and in "User acceptance". With `required`, both stop at `done`: the task reads "to review" in the app until a person completes it (or reports it from the app), and its dependents wait. The policy decides at the moment of the report or inference, so it may change in any task state or tree status. The claim brief, the tree brief and the launch journal block of a task whose review is required say so.

### Takeover and observation
Once a task's current launch attempt has an agent claim, open or ended by a report (`agentRun` non-null), its session's observations are stored for history but change neither its state nor its acceptance: no transition, no inferred completion. A new launch attempt is not covered by the claim. A self-report is not a claim on the work: its session stays followed, and only observations of the execution it reported in are held. Every launch's journal block tells the session to report the task from there when it finishes (Stage keeps following it), and from the other session or app when the work continues there (Stage then stops following it; see "Handoff").

## Schedules

A schedule is a recurring task template: on each cron fire it spawns a new task (`scheduleId` set) with its config and images. Run by Stage it starts the task; run by agent the task waits in backlog, run by agent, for an agent to claim ([ADR 0024](adr/0024-schedule-run-by.md)). Stage has no one-shot start time on a task ([ADR 0020](adr/0020-remove-one-shot-start.md)).

`Schedule`:
```json
{
  "id": 3,
  "projectId": 1,
  "projectTitle": "stage",
  "title": "Nightly deps bump",
  "prompt": "bump deps, run tests",
  "connectionId": 1,
  "workspaceId": "ws_...",
  "executionConfig": { "model": "[\"claude\",\"claude-sonnet-5-5\"]", "options": [{ "id": "worktree", "value": true }, { "id": "baseRef", "value": "origin/main" }], "permission": "full-access", "mode": "" },
  "notes": "",
  "attachments": [],
  "cron": "0 2 * * *",
  "tz": "America/New_York",
  "paused": false,
  "runBy": "stage",
  "nextRunAt": "2026-11-11T20:30:00Z",
  "lastRunAt": "2026-11-10T20:30:00Z",
  "lastTaskId": 41,
  "lastTaskState": "done",
  "originSession": null,
  "createdAt": "2026-11-08T09:59:00Z",
  "createdBy": 1,
  "sourceMachineId": null,
  "updatedAt": "2026-11-08T10:00:00Z"
}
```
- `createdBy`: the schedule's creator. Every task it spawns (cron fire or run now) and that task's initial notes are attributed to this user, not the caller.
- `cron`: standard 5-field expression (minute hour day-of-month month day-of-week; `@hourly|@daily|@weekly|@monthly|@yearly` also accepted). `@every` and `CRON_TZ=`/`TZ=` prefixes are rejected (400). Evaluated in `tz` (IANA), so DST is handled by the zone.
- `runBy`: `stage` (default; each run launches its task on the schedule's connection and workspace) or `agent` (each run spawns a standalone backlog task run by agent and launches nothing; no connection needed). Spawned tasks take it as their own `runBy`.
- `nextRunAt`: next fire (UTC); null while `paused`. `lastRunAt`: fire time of the newest run row (any outcome); null before the first.
- `lastTaskId` / `lastTaskState`: newest task this schedule spawned (null before the first).
- `originSession`: the session that created the schedule (agent provenance; set on create only). Spawned tasks inherit it as their `originSession`.
- `automation` (shared servers, run by Stage): who authorizes its runs and whether they are paused ([Automation](#automation)). Omitted in personal mode.

`ScheduleRun`:
```json
{ "id": 9, "scheduleId": 3, "fireAt": "2026-11-10T20:30:00Z", "outcome": "started", "taskId": 41, "detail": "", "at": "2026-11-10T20:30:04Z", "task": null }
```
- `outcome`: `started` (task spawned and launched by the scheduler; launch result lives on the task), `ready` (run by agent: task spawned for an agent to pick up, nothing launches it), `skipped` (previous run still active, or, on Teams v1, automation paused; `detail` says which), `missed` (server was down across the fire time; one row per outage), `manual` (Run now).
- `task`: the spawned `Task` on detail reads, else null.

`ScheduleDetail` = `Schedule` + `{ "runs": ScheduleRun[] }` (newest first, at most 50, each with `task`).

### `GET /api/schedules`
Query (optional): `project` (project id), `dueWithin` (Go duration, e.g. `24h`: only unpaused schedules with `nextRunAt <= now + dueWithin`).
200 `{ "schedules": Schedule[] }` ordered by `nextRunAt` asc (paused last), then id.

### `POST /api/schedules`
Body `CreateScheduleRequest`: shared task config (`projectId connectionId workspaceId title prompt executionConfig attachmentIds originSession`), `notes` (initial-note template for each spawned task), required `cron` and `tz`, optional `paused` (default false) and `runBy` (`stage` default, or `agent`; else 400). Example: `"cron": "0 2 * * *", "tz": "America/New_York"`. `initialNote`, `treeId`, `needs`, `needsSession`, `review` and `start` are 400 (`startLocal` and `startTz` as removed inputs); spawned tasks are standalone and take the schedule's `runBy`.
`connectionId` and `workspaceId` are required together, or both omitted: run by agent ([ADR 0024](adr/0024-schedule-run-by.md)), or run by Stage for a draft saved with `paused: true` ([ADR 0019](adr/0019-tasks-without-a-connection.md)). 201 `Schedule` (`connectionId` null without a destination). 400 (invalid cron, zone or `runBy`, plus task field rules). 404 project. A missing destination on an unpaused schedule run by Stage, or a connection without a workspace, returns 409 `destination_required`.

### `GET /api/schedules/:id`
200 `ScheduleDetail`. 404.

### `PATCH /api/schedules/:id`
Body: any of the create fields (`attachmentIds` is the exact image set, as for tasks). `bindingId` is rejected with 400. A different `workspaceId` without `projectId` moves the schedule to that workspace's project, as for tasks. A null `workspaceId` returns 409 `destination_required`, except with `connectionId: null`, which removes the harness, its workspace and `executionConfig`. A schedule run by Stage with no connection stays paused: `paused: false`, removing the connection without `paused: true`, or switching `runBy` to `stage` without a connection or `paused: true` is 409 `destination_required`. `runBy` changes at any time (invalid: 400). Changing `cron`, `tz` or `paused` recomputes `nextRunAt` from now (resuming never fires a missed time). Spawned tasks are not changed. On Teams v1 an execution change re-authorizes or pauses automation ([Automation](#automation)); `nextRunAt` stays null while it is paused.
200 `Schedule`. 400. 404.

### `DELETE /api/schedules/:id`
204. Spawned tasks are kept (their `scheduleId` becomes null). 404.

### `POST /api/schedules/:id/run`
Run now: spawn a task, ignoring `paused` and the overlap rule (on a shared server the caller needs Start, else `403 destination_unavailable` with nothing spawned); records a `manual` run; `nextRunAt` unchanged. Run by Stage it starts the task immediately; launch errors land on the task (`failed` + `lastError`). Run by agent it starts nothing: the task stays `backlog`, run by agent, and notifies `ready`.
201 `Task`. 404. A missing or unavailable destination (run by Stage, or a connection run by agent whose workspace no longer resolves) returns 409 with repair guidance.

### `POST /api/schedules/preview`
Body `{ "cron": "0 2 * * 1-5", "tz": "America/New_York" }`. 200 `{ "next": [ISO, ISO, ISO] }` (next three fires, UTC). 400 with the parse error message.

### Schedule rules
- The scheduler ticks every 15s (and on start).
- One schedule runner per active connection fires schedules run by Stage on it; one connection-independent runner fires schedules run by agent and launches nothing.
- A schedule run by Stage with no connection is always paused, so it never fires; Run now is 409 `destination_required`. A schedule run by agent needs no connection.
- Recurring, per unpaused schedule with `nextRunAt <= now`, in one transaction (holds the database write lock):
  - `now - nextRunAt > 2m` (server was down): record one `missed` run (`detail`: `missed N fires`), advance `nextRunAt` to the first fire after now. Nothing starts.
  - A previous spawned task still pending (spawned by a fire and not launched yet, or held), waiting for an agent (`backlog`, run by agent, unaccepted, not archived), `launching`, `running` (a claimed task included) or `needs_input`: record `skipped` (`detail`: `#41 still running`, `#41 still waiting for an agent`), advance. A task in `done` does not block a schedule, even while awaiting acceptance.
  - A missing or unavailable workspace pin records a `skipped` run with the repair reason and advances `nextRunAt`.
  - Else spawn a `backlog` task (config + images copied, `scheduleId`, the schedule's `runBy`), record `started` with the task (run by Stage) or `ready` (run by agent), advance.
- Then the scheduler launches every task a fire spawned (a `started` run) that is still `backlog`, never launched and not held, oldest fire first. A crash between spawn and launch still launches it on restart. The `launching` event detail reads `scheduled start`, or `scheduled start, late by 12m` when more than a minute after the fire (the server was down). A launch refused for its destination or connection holds the task (`lastError` names the repair; start it manually); a held task still skips fires. Archived tasks wait. Run now's task is started by the request, never by the scheduler. Deleting the schedule drops its runs, so a spawned task not launched yet stays in backlog.
- Fires are computed in the schedule's `tz`; a fire is never run twice (`nextRunAt` advances in the same transaction).
- A cron fire that spawns a task run by Stage notifies `schedule_started` ("Schedule started"); a fire recorded `skipped` or `missed` notifies `schedule_skipped` ("Schedule skipped"). Both use group `schedule:<id>`, tag `schedule-<id>` and `url` `/schedules/<id>`. A failed launch notifies as usual (`failed`). A fire recorded `ready`, and Run now of a schedule run by agent, notify `ready` on the spawned task ("Ready to start", group `task:<id>`, `url` `/tasks/<id>`): work is waiting for pickup. Run now of a schedule run by Stage never notifies.

## Images

`Attachment`: `{ "id": 4, "name": "error.png", "mimeType": "image/png", "sizeBytes": 48211 }`. Types: `image/png|jpeg|gif|webp` (sniffed from the bytes), max 10 MB each, max 8 per task or schedule. Stored in the database. An upload is *staged* until a task or schedule attaches it; staged uploads older than 24h are deleted hourly. A launch delivers a task's images the harness's way ([execution.md](execution.md): T3 uploads, OpenCode prompt files, Codex input items, Claude Code files); images are accepted only where the connection's `images` operation is available (`GET /api/connections/:connectionId/capabilities`, scoped with `workspaceId`): a task or schedule create with `attachmentIds`, an update that adds an image, and an update that moves images to another connection are 400 with the operation's reason elsewhere, and answer the harness error (502; 409 `connection_unavailable` without an adapter) when its capabilities can't be read. The MCP tools gate the same way.

### `POST /api/uploads`
Multipart form, field `file` (one image). 201 `Attachment` (staged). 400 not an accepted image type, empty, over 10 MB.

### `GET /api/attachments/:id`
200 raw image bytes (`Content-Type` = `mimeType`, immutable cache, `nosniff`). 404.

### `DELETE /api/attachments/:id`
Deletes a staged upload, or an image of a `backlog` task. 204. 404. 409 when the task has left backlog (images are read-only after launch).

## Explicit session lookup

`GET /api/connections/:connectionId/sessions/:id/context` (see Agent interface) is the session read; API v8 removed the T3 thread read `GET /api/connections/:connectionId/sessions/:id` (404).

Stage refuses a session another registered harness wraps (its origin among that harness's `wraps`): 409 `session_refused` naming the harness that follows it (a Claude Code session T3 started: "This Claude Code session was started by T3. Stage follows it through T3."). Session context lookups and resolving such a session from a pasted link or ID (`GET /api/refs/resolve`) answer the same 409.

A context preview of a session no task owns or claims leaves tasks,
notifications and read receipts unchanged. Stage no longer binds an
existing session to a task: a session tracks its work by creating and
claiming it ([ADR 0022](adr/0022-claim-replaces-adoption.md)).

## API v10 changes

Teams v1 cutover (#911, [ADR 0033](adr/0033-teams-v1.md)). Breaking, so
`apiVersion` is 10 and the worker channel protocol is 4 (the server accepts
only 4). Upgrade the server, workers, CLI and desktop together: an older
CLI or stdio MCP refuses the server (`speaks API v10, this client v9`), the
desktop refuses a server whose `apiVersion` differs from its bundled CLI, and
an older worker gets `409 api_version_mismatch` on worker routes and `409
channel_protocol_mismatch` on the channel, so it shows **Needs update**.

- **Shared servers run Teams v1.** Every shared server has a default team
  (the claimed owner is its admin and the instance admin) and resolves a
  team per request ([team selection](#team-selection)): header
  `Stage-Team-Id`, or query `teamId` on the three native GETs. New errors:
  `400 invalid_team`, `400 team_required`, `403 team_forbidden`, `403
  agent_credential_team`.
- **New routes (shared only, `404` in personal mode).** [Teams](#teams)
  (`/api/teams...`, `/api/admin/teams...`, `POST /api/auth/invite/accept`),
  [sharing](#machine-and-connection-sharing) (`/api/machines/{id}/grants...`,
  `/api/connections/{id}/grants...`, revocation impact) and [machine
  runs](#machine-runs). `POST /api/tasks/:id/resume-automation` and `POST
  /api/schedules/:id/resume-automation` resume paused
  [automation](#automation).
- **Agent credentials per team.** `POST` and `DELETE
  /api/account/agent-credential` take an optional `{teamId}`; issued
  credentials return `userId` and `teamId` and act only in that team. An
  unbound pre-Teams agent credential is `403 team_forbidden` on scoped
  routes: issue a new one. Private agent sockets accept a team-bound
  credential in `Stage-Agent-Credential` (`GET /api/auth/status` reports
  `agentCredentials: true`).
- **Additive fields.** Tasks, trees and schedules carry `visibility` and,
  for private work, `ownerId`, and their creates take `visibility`
  ([visibility](#visibility)). Tasks, acceptances and the completion
  preview carry `result` ([published results](#published-results)). Tasks
  carry `startEligibility` ([starts](#starts)). On shared servers tasks and
  schedules carry `automation`, tasks `liveAccess`, task sessions and
  resolved session references `readable` ([live
  sessions](#live-sessions)), machines and connections `access`, `GET
  /api/me` `instanceAdmin`, and setup and invitation inspect `teamName` and
  `role`; `POST /api/auth/invite` for an existing account is `409
  invite_sign_in`.
- **Every server, personal included.** Handoffs and tree briefs carry the
  projected result: no session, session link, worktree, branch, observed
  reply or reporter. A session reference that no task owns is `404` on `GET
  /api/refs/resolve` and `read_ref`. Links may carry `/t/<team id>/`.
- **Shared servers.** Work, evidence, catalog, machines, connections,
  notifications and push are scoped to the team; private work is its
  owner's. Starts need the destination. A run's live session is its
  initiator's (`404 session_unavailable` for everyone else); runs from
  before the cutover have no initiator and stay hidden. Pre-Teams schedules
  run by Stage wait for a resume (`authorization_required`).
- **Personal mode** runs the same path on an implicit default team with
  user 1 as its admin. It ignores every selector, registers no team or
  sharing routes and returns no `instanceAdmin`, `automation`, `liveAccess`
  or `access`.
- **CLI and MCP.** `--team ID` or `STAGE_TEAM_ID` selects a team; `stage
  auth teams [accept]`; `stage auth agent rotate|revoke --team ID`. On a
  shared server the bare private agent socket acts as its machine, which
  may not read the server's harness list, so a harness's session variable
  names no caller there: pass `callerSession`, set `STAGE_CALLER_SESSION`
  or use `--caller-connection` and `--caller-session`
  ([agent interface](#agent-interface)).
- **Storage.** Migration 0088 `teams_cutover` reconciles rows older builds
  wrote and stops startup (exit 78, schema stays 87) on rows it cannot
  scope ([storage](storage.md#teams-cutover)).

## API v9 changes

The server and workers roll forward together at API v9. Layer 07 raises the independent worker protocol from 2 to 3. A legacy worker shows **Needs update** until upgraded. Later breaking changes in this coordinated harness foundation series also ship as v9.

- Harness descriptors expose `localProcesses`, `sessions: "machine" | "cloud"` and `stateReasons`. Use `localProcesses` for placement decisions formerly based on `hosting`.

- Tasks use `done` for finished execution and `completedAt` for acceptance. Tasks drop `settledAt` and `artifactLinks`. Task and tree lists accept `completedFrom`. Tree summaries and MCP tree rows use `completedAt` and `completed` in their counts.
- Journal and handoff records drop `sourceThreadId`. Use `sourceSession` on journal entries and `session` on handoffs. Accepted evidence uses `externalSessionId` and `sessionLink` and drops `artifacts` and `historicalSettledAt`. The storage reader handles older evidence.
- Session links drop `service` and `app`. `finalReply`, the opening prompt's `item` and observation `reply` drop `messageId` and `position`. Observations drop `modelLabel` and `artifacts` on push and the worker channel.
- `POST /api/sync` returns `sessions`. The T3 setup status keeps its own `details.sync.threads` counter.
- External notification groups use `session:<connectionId>:<externalSessionId>`. Push and unread tags use `session-<connectionId>:<externalSessionId>`. Previously shown notifications with a `thread-` tag stay until dismissed. Acceptance sends no notification. Migration 0035 maps old task states and notification events to `done` while preserving acceptance history.
- MCP `get_task` describes session identity, `stop_task` interrupts a running session, and `list_tasks.states` accepts the current TaskState values. MCP and CLI handoff help names the final reply, branch and session link. `stage task show` drops its artifact lines, `stage show` uses web and native links, and the CLI journal source line uses `connection N session X` for a scoped source session.
- Notification subjects (additive, no version bump): events `completed`, `tree_completed`, `schedule_started` and `schedule_skipped`; `Notification.treeId` and `scheduleId`; groups `tree:<id>` and `schedule:<id>` with tags `tree-<id>` and `schedule-<id>`. A task's finished run no longer notifies (`done` is for untracked sessions); acceptance by inference or an agent notifies `completed` (see "Notification rules"). Migration 0056 adds `completed`, `tree_completed` and `schedule_skipped` to saved filters.
- Fixed launch options (additive, no version bump): options declare `fixed`, `valueNotes` and `unavailableValues`. Worktree options are fixed. Claude Code's `continueIn` is fixed, defaults to `desktop` where Claude Desktop is ready (else `cli`, with `desktop` unavailable and why), and a launch that omits it takes that default. The Claude Code setup status adds the fact `desktop` ("Claude Desktop").
- Session rename (additive, no version bump): the `sessionRename` operation, and a task title change renames the session Stage launched where available (`PATCH /api/tasks/:id`).
- Session surface contracts (additive, no version bump, [ADR 0014](adr/0014-session-surface.md)). Connections declare `steer`, `queue` and `activity`. Session messages accept `delivery` and the activity route returns a bounded session view. Worker kinds `adapter.deliver` and `adapter.activity` gate the new calls. MCP exposes `get_session_activity` and the `delivery` argument to `send_message`. The CLI adds `task activity` and `task send --steer | --queue`. The Task and Session tabs have distinct URLs, including a read-only route per recorded attempt.
- Codex approvals use the existing request and response schemas and worker kinds. Tracked active threads list command, file-change and permission approvals. Permission approvals use the option IDs `turn`, `session` and `decline`. Use the options each request returns. Experimental Codex questions are answered through the resume command.
- OpenCode declares native session delivery and activity with compatible V2 OpenAPI. During a running turn, choose `steer` or `queue`. The default `send` now requires an idle session. Permissions and forms use the existing request routes. [OpenCode interaction](execution.md#opencode-interaction)
- Claude Code session delivery and activity (additive, no version bump). `steer` and `queue` use versioned launch hooks. `activity` reads the transcript on the machine running the session.
- Codex declares `steer` and `activity` when the daemon supports their methods. The existing delivery and activity transports include worker support. Codex activity `details` can include `model`, `reasoningEffort`, `approvalPolicy` and `sandbox`. The Codex queue remains unavailable.
- Task session history (additive, no version bump). Migration 0057 preserves session links by attempt. Task detail and MCP `get_task` expose `sessions`, and `GET /api/tasks/:id/sessions/:attempt` reads the cached snapshot. Activity accepts an attempt over HTTP, MCP and CLI. Historical session references return the owning task and attempt.
- T3 declares question responses, idle Send, active Steer and Queue, and recent activity from its advertised MCP tools. A T3 Send during a turn returns `session_busy`. Activity file entries can carry `countsUnknown`.
- Native queue management (additive, no version bump). OpenCode and T3 declare `queueManage` for current-session list, cancel and steer. HTTP adds `GET /api/tasks/:id/queue`, `DELETE /api/tasks/:id/queue/:qid` and `POST /api/tasks/:id/queue/:qid/steer`. MCP adds `queued_messages` and the CLI adds `task queue`. Workers relay them through `adapter.queue`.
- Queued message edit and reorder (additive, no version bump). Connections declare `queueEdit` and `queueReorder`; T3 offers both, and Claude Code, Codex and OpenCode declare reasons. HTTP adds `PATCH /api/tasks/:id/queue/:qid` and `POST /api/tasks/:id/queue/:qid/move`. Queue previews gain `truncated`. MCP `queued_messages` adds `edit` (`text`) and `move` (`before`), and the CLI adds `task queue --edit QID --text T` and `--move QID [--before QID]`. Workers relay them through `adapter.queueChange`; an older worker reports an update reason.
- Needs-input task notifications store and push `/tasks/<id>/session`. Task group keys and push tags keep the same IDs. Historical notification records keep their stored URLs.
- Agent-run tasks (additive, no version bump; [ADR 0016](adr/0016-agent-run-tasks.md)): `POST /api/tasks/:id/claim|report|release`, `POST /api/trees/:id/claim|release`, `GET /api/trees/:id?brief=1`; Task and Tree `agentRun`; evidence `prUrl` and `reportedBy`; 409 `tree_claim_required`; complete skips `self_action_forbidden` on an agent-run task. MCP adds `claim_task`, `report_task`, `release_task`, `claim_tree`, `release_tree` and `get_tree` `brief`; the CLI adds `task claim|done|fail|release`, `tree claim|release` and `tree show --brief`. Migration 0059. Tree claims and Tree `agentRun` were later replaced by `runBy` (below).
- Handoff always on ([ADR 0017](adr/0017-handoff-always-on.md)): every launch and claim brief of a task with needs carries each accepted need's handoff. `handoff` on task create and update (and schedules) is 400 `handoff was removed in API v9: handoff is always on, so every launch and claim brief carries each need's accepted result`; tasks drop `handoff` (`currentHandoffs` stays). MCP `create_task` and `update_task` drop the argument (schema validation fails); CLI `task add|edit` drop `--handoff` and `task show` drops `handoff  on|off`. Migration 0060 journals a task event on each task saved with handoff off that has needs and can still start, then drops `tasks.handoff`.
- Tree steering removed (breaking, still v9; [ADR 0018](adr/0018-remove-tree-steering.md)). `POST` and `DELETE /api/trees/:id/steerer`, `GET /api/trees/:id/steering/events` and `POST /api/tasks/:id/escalate` return 404. Task JSON drops `steering` and `hold`, task detail drops `currentSteering`, Tree JSON drops `steerer` and `steeringHoldSeconds`, and notifications drop `note`. `PATCH /api/trees/:id` no longer reads `steeringHoldSeconds`. Error codes `steerer_exists`, `steerer_not_member`, `no_steerer` and `not_steerer` are gone. Needs-input notifications are never held. MCP drops `set_tree_steerer`, `end_tree_steering`, `get_steering_events` and `escalate_to_user`, `update_tree` drops `steeringHoldSeconds` and `get_context` drops `steeringTreeId`. The CLI drops `tree steer`, `tree unsteer`, `tree steering-events`, `task escalate` and `tree edit --hold`. A claimed tree and a claimed task no longer check for steering. First answer wins (`expectedStateRevision`, 409 `already_answered`) stays. Migration 0061; historical tree journal entries `steering_started`, `steering_replaced`, `steering_ended` and `steering_hold_changed` stay as history.
- Reporters, sessions and evidence (additive, no version bump; [ADR 0016](adr/0016-agent-run-tasks.md#reporters-sessions-and-evidence)): claims (`POST /api/tasks/:id/claim`, `POST /api/tasks/claim-next`, `POST /api/tasks` with `claim`) and reports take `reporter`; reports take `commit` and `links`; `POST /api/tasks/:id/claim/sessions` lists the caller on an open claim; Task `agentRun` adds `reporter` and `sessions`; evidence adds `commit`, `links` and `reporter`; a listed session resolves its claim's task in its context. MCP adds `attach_session` (68 tools) and `reporter` on `claim_task`, `claim_next`, `create_task` and `report_task`, with `commit` and `links` on `report_task`; the CLI adds `task attach`, `--as`, `--harness` and `--session-url` on `task claim|done|fail|ask|attach`, `task add --claim` and `next --claim`, and `--commit` and `--link LABEL=URL` on `task done`. Migration 0072.
- Agent questions (additive, no version bump; [ADR 0016](adr/0016-agent-run-tasks.md#agent-questions)): `POST /api/tasks/:id/report` takes `needs_input` with `question` and `options` (response adds `question`); task requests and respond serve an agent-run task's question (`q<id>`); Task detail adds `agentInbox`; Notification adds `agentRun`; MCP `wait_task` adds `question` and `messageAfter`; 409 codes `question_pending` and `self_session_question`. Migration 0069.
- Self-report (additive, no version bump; [ADR 0016](adr/0016-agent-run-tasks.md#self-report)): a report from the task's own current session, with no claim on the attempt, no longer takes the session over: `agentRun` stays null, observations keep moving the task except those of the execution it reported in, and a `done` self-report on a completed task appends its note and returns `acceptanceId: null` instead of 409. Migration 0067.
- One task status (additive, no version bump; [ADR 0030](adr/0030-one-task-status.md)): Task JSON and `list_tasks` rows add `status` (CLI rows and `task show` print it); Task JSON adds `sessionActivity`. Completion is terminal: observations no longer move an accepted task, and a transition into an active state is 409. A `done` report on a completed task, from any caller, replaces the accepted result as a new revision (response `replaced: true`) instead of only adding a note. Migration 0074 ends accepted tasks left in an active state at `done`.
- One way to finish (no version bump; [ADR 0016](adr/0016-agent-run-tasks.md#one-way-to-finish)): agents finish with `report_task`, their own task included, and a report also takes a `done` task that is not completed. `GET /api/tasks/:id/completion-preview` and `POST /api/tasks/:id/complete` become human routes; MCP drops `get_completion_preview` and `complete_task` (71 tools), the CLI drops `task preview|complete`. Complete and reopen lose `self_action_forbidden`; reopen's `revision` is optional. No migration.
- Agents read sessions, people write (breaking for agents, still v9; [ADR 0021](adr/0021-agent-session-reads.md)). `POST /api/tasks/:id/requests/:rid`, `POST /api/tasks/:id/messages`, `DELETE /api/tasks/:id/queue/:qid`, `POST /api/tasks/:id/queue/:qid/steer|move` and `PATCH /api/tasks/:id/queue/:qid` are human routes: an agent gets 403 `principal_forbidden` (also in personal mode through a worker's agent gateway or a CLI/MCP-marked request), no longer `self_action_forbidden`. Their journal events no longer record a caller session. MCP drops `respond_request` and `send_message`; `queued_messages` takes `{taskId}` and only lists; MCP lists 69 tools. The CLI drops `task respond` and `task send` (both now print where to answer) and `task queue --cancel|--steer|--edit|--move`. The app is unchanged. No migration.
- Claim replaces session adoption (breaking, still v9; [ADR 0022](adr/0022-claim-replaces-adoption.md)). Added: `POST /api/tasks` `claim: true` creates the task and opens the caller's claim in one transaction (201 `{task, brief, created: true}`, the claim gates apply, a refused claim creates nothing; with `start` 400); MCP `create_task` `claim`, CLI `task add --claim`. `GET /api/connections/:connectionId/sessions/:id/context` names the task the session runs, else the newest open claim it holds. Removed, returning 404: `POST /api/connections/:connectionId/sessions/:id/adopt` (and its preview), `GET /api/tasks/:id/opening-prompt` and the session roster search `GET /api/connections/:connectionId/sessions` (with its cursor and `invalid_session_search_cursor`). `needsSession` on task and schedule create is 400 naming the replacement (see the table below). Capability operations `adopt`, `opening` and `sessionSearch` are gone (Stage drops them when an older worker still declares them), as are worker kinds `adapter.sessionSearch` and `adapter.opening`, the `sessionSearcher` trait and the descriptor's `sessionHint`. Task JSON drops `adopted`. The claim refusal for adopted tasks, the launch refusal of an adopted task, Duplicate's 409 and the rename exception for adopted sessions are gone. A wrapped session's `session_refused` reads "This <harness> session was started by <wrapper>. Stage follows it through <wrapper>." MCP drops `adopt_session`, `get_opening_prompt` and `create_task` `afterMe`; the CLI drops `sessions adopt`, `task opening-prompt` and `task add --after-me`; MCP lists 67 tools. Inbox waiting rows for untracked sessions stay, without a Track action. Migration 0064 marks every adopted task as recorded work and drops `tasks.adopted`; former adopted tasks are ordinary tasks (an empty prompt launches with the title).
- One run mode (breaking, still v9; [ADR 0023](adr/0023-run-by.md)): `runBy` (`stage|agent`) replaces start mode, per-task start mode overrides and tree claims. Tree JSON `startMode` and `agentRun` and Task JSON `startMode` and `effectiveStartMode` become `runBy` (a member's is its tree's); completion preview dependents carry `runBy` for `startMode`. `POST`/`PATCH /api/trees` and, for standalone tasks, `POST`/`PATCH /api/tasks` take `runBy` (`startMode` is no longer read). `POST /api/trees/:id/claim` and `/release` return 404. 409 `tree_claim_required` becomes `tree_run_by_stage`, now for every backlog member of a tree run by Stage, roots included. MCP drops `claim_tree` and `release_tree` (65 tools) and `create_tree`, `update_tree`, `create_task` and `update_task` take `runBy`; list_trees rows carry `runBy`. The CLI drops `tree claim|release`; `--start-mode` becomes `--run-by stage|agent` on `tree new|edit` and `task add|edit`. Migration 0065 adds and backfills `run_by` (a tree becomes `agent` when it was manual, had an open agent claim, or is open with an unfinished member overridden to manual; a task's own is `agent` when its override was manual); 0066 drops the `start_mode` columns and `tree_agent_claims`. Tree journal entries that name a start mode stay as history.
- Agent-run work in the app (additive, no version bump; [ADR 0027](adr/0027-agent-run-work-in-the-app.md)): `GET /api/tasks/:id` takes `brief` (the pickup brief); Task `agentRun.lastNote`; task detail `agentInbox.notes` (and `category` on inbox entries); MCP `get_task` `brief` and `list_tasks` rows `lastNote`; CLI `task show --brief` and a `last note` line. No migration.
- Ready work and exclusive claims (still v9; [ADR 0025](adr/0025-ready-work-and-exclusive-claims.md)). Added: `GET /api/tasks/ready` and `POST /api/tasks/claim-next` (scope: project, tree or the caller session's project, else 400 `project_required`); `GET /api/tasks` `readiness`; `agentRun.exclusive`, `staleAt` and `stale` (`STAGE_CLAIM_STALE_AFTER`, default 2h); MCP `list_ready` and `claim_next` (67 tools), `claim_task` and `create_task` `exclusive`, `list_tasks` `readiness` and rows `claimed` and `stale`; CLI `stage next [--claim]`, `stage tree next`, `--shared` on `task claim` and `task add --claim`, `task ls --readiness`. Changed (breaking for agents): claims are exclusive by default; another session's claim on a held task is 409 `claim_held` with `holder` instead of the open claim (`exclusive: false` restores sharing). A standalone backlog task run by agent reads `readiness: ready`. Migration 0070 adds `agent_claims.exclusive` (existing claims stay shared).
- Two outcomes (breaking, still v9; [ADR 0031](adr/0031-two-outcomes.md)): a task or tree finishes `completed` or `closed`. Task `status` adds `closed`; Task JSON adds `completedBy`, `closedAt`, `closedBy`, `closeReason`, `closedWithTree` and `closedNeeds`. Tree `status` becomes `open|completed|closed`; `closedAt` becomes `finishedAt`, with `finishedBy`, `finishReason` and the separate `archivedAt`. Added: `POST /api/tasks/:id/close` and `POST /api/trees/:id/complete|close|reopen|archive|unarchive`; MCP `close_task`, `complete_tree`, `close_tree`, `reopen_tree` (73 tools), `update_tree {archived}`; CLI `task close`, `tree complete|close|reopen|archive`. Changed: report `state` `done` is 400 `state done is now completed` (use `completed`, or `closed` with a `summary` saying why); CLI `task done` and `tree done` print their replacements (`task complete`, `tree complete|close`); `PATCH /api/trees/:id` `status` is 400; `GET /api/tasks` `closed` is 400 (renamed `finished`); `GET /api/trees` `status=done` is 400 (use `completed`, `closed` or `finished`); tree counts are by `status` (`toReview`, `closed`; no `launching`, `done`, `interrupted`, `cancelled`). A finished task or tree refuses changes with 409 `finished`; an agent cannot reopen what a person finished (403 `reopen_forbidden`). Migration 0075 turns `done` and `archived` trees into `closed` by `system` (archived ones keep `archivedAt`) and closes their unaccepted members with them.
- Review policy (additive, no version bump; [ADR 0026](adr/0026-review-policy.md)): Tree JSON `review` and Task JSON `review` and `effectiveReview`; `POST`/`PATCH /api/trees` and `/api/tasks` take `review` (task `null` inherits; editable in any state). With review required, an agent's done report leaves the task `done` and returns `reviewRequired: true` and `message`, and inferred completion skips it. MCP `create_task`, `update_task`, `create_tree` and `update_tree` take `review`; the CLI adds `--review` on `task add|edit` and `tree new|edit`. Migration 0071 adds `task_trees.review` and `tasks.review`.
- Discard a run (additive, no version bump; [ADR 0029](adr/0029-discard-a-run.md)): `POST /api/tasks/:id/discard-run` `{attempt, stop?, prompt?}` returns `{task, replayed}`; Task `runDiscardedAt` (held: no automatic launch, never ready); a report from a session of an earlier or discarded attempt only leaves a note (`superseded: true`, `message`) instead of taking the task over. MCP adds `discard_run` (69 tools); the CLI adds `task discard-run ID [--no-stop] [--prompt TEXT|-] [--attempt N]`. Migration 0073.
- Agent setup guidance (additive, no version bump): `GET /api/agent-setup` and Health `cli`. The CLI no longer writes skills or instruction files: `stage setup skill` and `stage setup instructions` are removed, `stage setup` prints the setup guide (skill through `npx skills`, the snippet, stdio MCP) and its check drops the skill and pointer rows (`agents[].skill` and `agents[].instructions` in `--json`), and `stage install` prints the guide instead of refreshing skills.
- Agent surface (additive, no version bump; [ADR 0028](adr/0028-agent-surface.md)): HTTP MCP takes `profile` / `Stage-MCP-Profile` (`full` default, `runner`: 12 tools); `GET /api/tasks/:id?brief=1` adds the pickup brief and the tree brief opens with the same interfaces block plus an HTTP line; the claim brief adds an HTTP line; launch blocks and briefs name the CLI of the agent's machine, which a worker reports in `Stage-Worker-CLI`. MCP `get_task` takes `brief`; CLI adds `mcp|tools --profile`, `setup mcp --profile`, `task show --brief`, a newer-server warning and `call`'s server fallback. No migration.
- Agent operation parity (additive, no version bump; [ADR 0011](adr/0011-agent-operation-parity.md)): agent callers may complete, reopen, list and answer requests, send messages, read opening prompts, create, rename and archive projects, read project events, edit group membership, manage snippets and delete attachments. 403 `agent_forbidden` on respond and send is now `self_action_forbidden`, only for the caller's own task. `PATCH /api/projects/:id` keeps omitted fields.

- Schedules run by Stage or agent (additive, no version bump; [ADR 0024](adr/0024-schedule-run-by.md)): Schedule `runBy` (`stage|agent`) on create, update and reads; ScheduleRun `outcome` adds `ready`. Run by agent, a schedule needs no connection, saves unpaused, and each fire or Run now spawns a backlog task run by agent, launches nothing and notifies `ready`; the overlap rule counts a spawned task waiting for an agent. MCP `create_schedule` and `update_schedule` take `runBy`; CLI `schedule add|edit --run-by`. Migration 0068.

- One-shot starts removed ([ADR 0020](adr/0020-remove-one-shot-start.md)): Task drops `startAt` and `startTz`; task create and update reject `startLocal` and `startTz` (table below); MCP `create_task` and `update_task` drop them, and the CLI drops `task add|edit --start-at` and `--tz`. Schedules launch the tasks they spawn directly. Migration 0063.

- Tree quick switch (additive, no version bump): `POST /api/trees/:id/target`, MCP `set_tree_target` (74 tools), CLI `stage tree target`.

- Workspace add (additive, no version bump; [ADR 0012](adr/0012-harness-workspace-add.md)): `POST /api/connections/:connectionId/workspaces`, capabilities `workspaceSources` and operation `workspaceAdd`, field kind `path`, MCP `list_workspace_sources` and `add_workspace`, CLI `stage workspaces sources|add`. Project events add type `workspace_added` and `actor`, `cause` and `sourceMachineId`. Workers relay `adapter.workspaceAdd` behind the `workspaceAdder` trait without a protocol change.

Task detail and MCP `get_task` omit the former `batch` field. To list tasks created by a session, use `originConnectionId` and `originSessionId` on `GET /api/tasks` or `list_tasks {originSession}` in MCP.

Removed inputs return 400. MCP and CLI surface the same validation text where applicable. The push endpoint checks removed fields in the raw request before strict decoding or ingest. In the message, `i` is the zero-based observation index.

| Removed input | Error |
|---|---|
| `settledFrom` on `GET /api/tasks` or `GET /api/trees` | `settledFrom was removed in API v9; use completedFrom` |
| `state=settled` or `settled` in MCP `list_tasks.states` | `state settled was removed in API v9; use state done (completedAt marks acceptance)` |
| `settled` in `events` on `PUT /api/preferences/notifications` | `event settled was removed in API v9; use completed (want needs_input, failed, ready, completed, tree_completed, schedule_started, schedule_skipped, done)` |
| `settled` in MCP `wait_task.until` or CLI `--until` | `until: settled was removed in API v9; wait for done` |
| Group key starting with `thread:` on `GET /api/notifications?group=` or `POST /api/notifications/read` | `group key thread:... was renamed in API v9; use session:<connectionId>:<externalSessionId>` |
| Pushed observation `artifacts` | `observations[i].artifacts was removed in API v9` |
| Pushed observation `modelLabel` | `observations[i].modelLabel was removed in API v9` |
| Pushed observation `links.service` | `observations[i].links.service was removed in API v9` |
| Pushed observation `links.app` | `observations[i].links.app was removed in API v9` |
| Pushed observation `reply.messageId` | `observations[i].reply.messageId was removed in API v9` |
| Pushed observation `reply.position` | `observations[i].reply.position was removed in API v9` |
| `startLocal` or `startTz` on task or schedule create and update ([ADR 0020](adr/0020-remove-one-shot-start.md)) | `<field> was removed in API v9; tasks have no one-shot start (start it, or create a schedule for recurring work)` |
| `needsSession` on task or schedule create | `needsSession was removed in API v9; create and claim your own task (claim: true), then create this one with needs` |

`wait_task` also rejects any other unknown state with `until: invalid state "<s>" (want one of ...)`.

## API v8 changes

Breaking, so `apiVersion` is 8 and v7 clients refuse this server. T3 is no longer the default harness (ADR 0007 decision 12): nothing outside the harness's own adapter and setup treats a connection as T3.

- Removed inputs, 400 naming the replacement (`<field> was removed in API v8; send executionConfig with connectionId`): `providerInstanceId`, `model`, `modelOptions`, `runtimeMode` and `interactionMode` on task and schedule create and update. Send `executionConfig` with `connectionId`.
- Task and schedule create take `connectionId` and `workspaceId`. See [current workspace selection](#task-and-schedule-workspace-selection). An omitted `executionConfig` runs on the harness defaults.
- Tasks and schedules without a harness connection ([ADR 0019](adr/0019-tasks-without-a-connection.md)): Task and Schedule `connectionId` and Task `harness` may be null; create and edit accept no connection (PATCH `connectionId: null` removes it); the prompt is optional (a blank prompt launches with the title); a schedule with no connection saves only paused; a released member with no connection reads `ready`. MCP and the CLI no longer borrow the caller's connection for backlog; `update_task` and `update_schedule` take `connectionId: null`, and `task edit` and `schedule edit` take `--no-connection`. Migration 0063.
- Removed routes: `GET /api/catalog` (404; use `GET /api/connections/:connectionId/capabilities`), `GET /api/connections/t3/projects` (use the connection id), and the T3 thread read `GET /api/connections/:connectionId/sessions/:id` (404; use `…/context`).
- Removed fields: `thread` on task detail (use `session`, `links`, `finalReply`, `runStartedAt` / `runEndedAt` and `lastWordPreview`, now derived from the session's observation for every harness).
- References: a bare session id or `…/sessions/<id>` names no connection: 400 without `connectionId`. T3 web and `t3code://` links resolve only through the T3 connection's adapter.
- MCP: `list_models` requires `connectionId`; the removed T3 model arguments fail schema validation. CLI: `--provider`, `--model`, `--effort`, `--option`, `--runtime` and `--mode` are errors naming `--connection ID --execution-config JSON`; `models ls` needs `--connection`.
- Worktree as a harness launch option (#420): `workspace` on task and schedule create and update is 400 `workspace was removed in API v8; set the harness's launch options in executionConfig.options (worktree, baseRef, branch where the connection declares them; see its capabilities)`. Tasks and schedules drop `workspace`, task detail drops `currentLaunchBase`, the harness descriptor drops `worktree`, and capability operations `predecessorBase` and `worktreeBase` are gone. Options gain `kind`, `label` and `dependsOn` (see [capabilities](#get-apiconnectionsconnectionidcapabilities)). Predecessor bases are gone: a dependent starts where its own launch options say, and the handoff names the predecessor's branch. MCP: `workspaceType`, `baseRef`, `branch`, `base` and `baseTaskId` fail schema validation; CLI: `--workspace`, `--base-ref`, `--branch`, `--base` and `--base-task` are errors naming `--execution-config`. Storage: migration 0033 moves each stored workspace into the execution config's options (T3 `worktree`, `baseRef`, `branch`; Claude Code and OpenCode `worktree`; Codex none) (a T3 predecessor-based task keeps its stored fallback `baseRef` and `branch`), as well as unfinished launch attempts' intents, and journals on each predecessor-based task that can still start (not finished or archived) where its worktree now starts (T3: from its `baseRef`, or, with none stored, that one must be set before it starts, since T3 rejects a worktree without one; Claude Code and OpenCode: the harness default); migration 0034 drops `tasks.workspace`, `schedules.workspace` and `task_launch_bases`.
- Storage (migration 0032): the T3-only `threads` mirror is dropped (sessions live in `execution_observations`), and a fresh install has no connection: the seeded T3 connection 1 is removed when it was never configured and nothing references it. A never-ran T3 session (idle, no run) adopts as `backlog`; T3 idle after a run still reads `done` (the T3 adapter decides it). Project `lastActivity` no longer counts external sessions. The T3 status's `lastFullSyncAt` is recorded by the T3 setup after any successful full sync of its connection.

## API v7 changes

Breaking, so `apiVersion` is 7 and v6 clients refuse this server. New-task defaults move from preferences to each connection ([Preferences](#preferences)). Removed: `PUT /api/preferences/pinned` (404) and `pinned` / `lastUsed` on `GET /api/preferences`; creating a task no longer records a last-used model. Added: `defaultConnectionId` on preferences and `PUT /api/preferences/default-connection`; `newTaskConfig` on connections and `PUT /api/connections/:connectionId/new-task-config`. A create without `connectionId` starts on the default connection when the project is available there. Migration 0024 moves the old global pin to the main machine's T3 connection and sets no default.

Observation push (#420; additive, no version bump): `POST /api/connections/:connectionId/observations` lets an external bridge or hook push observations of an existing connection ([Harness connections](#harness-connections-api-v6)).

Session interaction answers (#375; additive, no version bump): requests gain `preview`, `textOption` and `questions`, responses `answers`; Claude Code offers `respond`; and the respond route answered 403 `agent_forbidden` to agent callers (replaced by `self_action_forbidden` for the caller's own task, [ADR 0011](adr/0011-agent-operation-parity.md)).

Legacy storage dropped (#417; no version bump, no client reads these): sessions drop `providerInstanceId`, `creationSource` and `runCount`. Journal `sourceThreadId` is the external ID of a T3 `sourceSession` (else null); handoff `sourceThreadId` is the source session's external ID (launch bases were later dropped, #420). PR links of the old thread mirror leave `artifactLinks` (accepted evidence keeps its copy). The legacy T3 model inputs are translated into `executionConfig` on write instead of stored.

## API v6 changes

Breaking, so `apiVersion` was 6 and v5 clients refuse this server. Removed, returning 404: `GET /api/t3/status`, `POST /api/t3/pair`, `POST /api/t3/pair/auto`, `DELETE /api/t3/pair`, `PUT /api/t3/url`, `GET /api/opencode/status`, `PUT /api/opencode/settings`, `DELETE /api/opencode/settings`, `POST /api/opencode/connect-local`, `POST /api/opencode/pair`. Use [Harness connections](#harness-connections-api-v6): their old bodies are the new settings and action bodies, and their old replies are the status `details` (the OpenCode routes now answer 200 with the status instead of 204). Health's `t3` object is now `harnesses[]`. CLI: `stage t3` and `stage opencode` are `stage harness KIND status|set|run|disconnect`.

Added: [session interaction](#session-interaction-api-v6) routes, descriptor `launch`, `links.command`, harness-wide capability `options` and `modeLabel`, capability operation `worktreeBase` (unavailable when the harness chooses the worktree base and branch itself; removed in v8, #420).

T3 legacy fields are gone from responses: tasks, threads, notifications and waiting sessions drop `t3WebUrl`, `t3AppUrl` and `t3DeepLink` (use `links`); tasks and schedules drop `providerInstanceId`, `model`, `modelOptions`, `runtimeMode` and `interactionMode` (use `executionConfig`, now always present for T3 rows) and `originThreadId` (use `originSession`); the task's `originThreadTitle` is `originSessionTitle`; resolved references drop `threadId` (use `session`). Inputs removed: `needsSessionId` and `originThreadId` on task and schedule create (use `needsSession` and `originSession`; strict decoding answers 400), the `originThreadId` task list query (400; use `originConnectionId` and `originSessionId`), MCP `list_tasks {originThreadId}` and CLI `task ls --origin-thread`. `artifactLinks` now include harness-reported artifacts for every harness. The legacy T3 model inputs on create and update stay accepted for now.

Caller attribution is generic: removed `callerThreadId` (MCP tools), journal `sourceThreadId` input, adoption `threadId`, CLI `--thread`, `sessions adopt THREAD` (use `--target-connection` and `--target-session`) and `mcp --t3-session-env`. Use `callerSession`, the `Stage-Caller-Session` header or `STAGE_CALLER_SESSION` ([Agent interface](#agent-interface)). The CLI and stdio MCP later read `T3CODE_THREAD_ID` again, generically, as the harness's session variable (`attribution.env`, resolved by `GET /api/connections/resolve`).

Free-form tags are gone (migration 0016 drops the columns and their values): tasks and schedules drop `tags`; `tags` on task create and update, schedule create and session adoption is an unknown field (400; schedule update ignores unknown fields); the `tag` task list query is 400. MCP `create_task`, `update_task`, `create_schedule` and `adopt_session` drop `tags`, `list_tasks` drops `tag` and its rows drop `tags`; CLI `--tag` is removed from `task add|edit|ls`, `schedule add|edit` and `sessions adopt`.

## API v3 retirement

Removed outright, returning 404: `GET /api/threads`, `GET /api/threads/search`, all transcript and question routes, `POST /api/tasks/:id/followup`, `GET /api/stats`. Removed CLI session ls/search/show/questions and task followup; removed MCP list_sessions/search_sessions/get_session/get_session_questions/followup_task. Use the matching v3 CLI/server/desktop release. No 410 compatibility period or redirects for retired session pages. Historical rows, journals, execution references and stored artifact links are preserved; no destructive migration.

## References

### `GET /api/refs/resolve?ref=`
What a pasted reference names. `ref` accepts: a stage task, tree, schedule, project or session link (`…/tasks/<id>`, `…/trees/<id>`, `…/schedules/<id>`, `…/projects/<id>`, `…/sessions/<id>`; any host, query and fragment ignored, a sub-path prefix allowed for tasks, trees and sessions; schedule and project links must be the whole path, so `github.com/orgs/x/projects/3` is not one), a journal entry link (its owner's task or tree link with `?entry=<id>`, as the journal copies it; an invalid `entry` is 400), the markdown link the web UI copies (`[stage task #12: Title](…/tasks/12)`, `[stage tree #4: Title](…/trees/4)`), a desktop deep link (`stage://tasks/<id>`, `stage://trees/<id>`, `stage://schedules/<id>`, `stage://projects/<id>`, `stage://sessions/<id>`, a task or tree deep link with `?entry=<id>`, also under `stage://localhost/`; any `stage-<suffix>://` developer scheme), a scoped session path (`…/connections/<connectionId>/sessions/<id>`), a harness's own session link (a T3 web or `t3code://` link, a Claude Code or Codex resume command), which the connection's adapter resolves (`execution.LinkResolver`; with `connectionId` that connection's, else each active connection's), `#12` or `12` (task), or any other single token (an external session id, with `connectionId` only). A session reference that names no connection (a bare id, `…/sessions/<id>`) without `connectionId` is 400. Stage paths win over harness links on the same host. 200:
```json
{ "kind": "task", "taskId": 12, "session": { "connectionId": 1, "externalSessionId": "th-1" }, "links": { "web": "…", "native": "…" }, "state": "running" }
```
`session`: a task's session (null before launch; API v6 removed `threadId`); a session's `taskId` is the task that owns it (null for sessions started outside stage). A tree link returns `{ "kind": "tree", "treeId": 4, "taskId": null, "session": null, "links": {} }`; a schedule link `{ "kind": "schedule", "scheduleId": 5, "taskId": null, "session": null, "links": {} }`; a project link `{ "kind": "project", "projectId": 2, … }` with the canonical id (a merged project's alias resolves to the project it was merged into); a journal entry link `{ "kind": "journal", "entryId": 30, "taskId": 12, "session": null, "links": {} }` (`treeId` instead of `taskId` for a tree entry). A `connectionId` selection does not apply to these. A session stage has not observed yet is read from its harness once when connected. 400 not a reference; 404 unknown task, tree, schedule, project, journal entry or session, or a journal entry that does not belong to the task or tree its link names.

For a past attempt, the resolver includes `attempt` alongside the owning
`taskId`, the historical ref and cached links. The browser session
reference page opens the owning task until the Session tab routes ship.

## Snippets

Reusable prompt text, inserted into prompts, follow-ups and notes by typing `/` in the web app. `projectId` null = global (shown in every project); set = only in that project's tasks.

`Snippet`:
```json
{
  "id": 1,
  "name": "plan-first",
  "body": "Before editing, write a plan and wait for approval.",
  "projectId": null,
  "createdAt": "2026-11-08T10:00:00Z",
  "updatedAt": "2026-11-08T10:00:00Z"
}
```

- `GET /api/snippets` → 200 `{ "snippets": Snippet[] }`: global first, then by project title, then `name`.
- `POST /api/snippets` body `{ "name": string, "body": string, "projectId"?: number|null }` → 201 `Snippet`. 400 blank name/body or unknown `projectId`. 409 duplicate name (names are unique across all scopes).
- `GET /api/snippets/:id` → 200 `Snippet`. 404.
- `PATCH /api/snippets/:id` partial of the POST body → 200 `Snippet`. 400, 404, 409 as above.
- `DELETE /api/snippets/:id` → 204. 404.

### Task and schedule workspace selection

Send `connectionId` and `workspaceId` from
`GET /api/projects?view=destinations` or the connection inventory. The
exact pair is required for immediate start and an unpaused
schedule. A backlog task can provide `projectId` with or without
`connectionId` for planning and omit the workspace; with neither it has no
harness until one is chosen. With an exact pair, an optional
`projectId` organizes the work. When omitted, Stage resolves the
workspace's project context. Task and schedule reads return `workspaceId`
when a pin is present.

On update, omitting both selectors and keeping the same connection preserves
the pin. For an untimed backlog task, `workspaceId: null` clears the pin.
Send the new workspace and execution configuration when changing
connections. `connectionId: null` removes the harness and the pin. Duplication copies the saved workspace. Each schedule fire
uses its template's pair. A cron fire with an unavailable pin records a
skipped run and its reason.

Older clients should replace `bindingId` and project-only launch requests
with an exact pair selected from the destination summary. A project-only
request still translates the project's primary legacy binding on that
connection, unless its workspace now belongs to another project's group: a
moved workspace is never pinned through the binding it left. Use
`stage projects ls --json` or MCP `list_projects`, then pass
`--connection ID --workspace-id ID` in the CLI or
`{connectionId, workspaceId}` in MCP. Capabilities take `workspaceId`
on that connection. Review the saved repair reason and explicitly choose
a replacement if an older saved destination is unresolved. Task detail
retains historical workspace fields, including the frozen location on a
claimed attempt.

## Preferences

The shared default connection can prefill a visible selection in the new-task form, which submits the selected exact pair. In shared access, the notification filter belongs to the authenticated account. New-task defaults live with each connection: its Stage defaults are `newTaskConfig` on [`GET /api/connections`](#harness-connections-api-v6) (`PUT /api/connections/:connectionId/new-task-config`). Model and options prefill from the selected connection, else the harness default; the form says when they are the connection's Stage defaults and offers to restore them after an edit. Permission and mode start at the harness default. The same resolution applies server-side on every create (see [new-task-config](#harness-connections-api-v6)).

### `GET /api/preferences`
200 `{ "defaultConnectionId": number | null, "notifyEvents": NotificationEvent[], "sharedNotifications"?: true }`. `defaultConnectionId` is null when unset or when its connection is no longer active (its machine removed). Pairing another instance of its harness moves it to the replacement. `notifyEvents` lists the person's enabled events in display order (`needs_input`, `failed`, `ready`, `completed`, `tree_completed`, `schedule_started`, `schedule_skipped`, `done`). An account that never saved a filter gets every event except `schedule_started`. Human sessions in shared access receive `sharedNotifications: true`. Shared agent credentials can read the connection default and receive an empty `notifyEvents`.

### `PUT /api/preferences/default-connection`
Body: `{ "connectionId": number | null }` (null clears it).
200 `Preferences`. 400 unknown or replaced connection.

### `PUT /api/preferences/notifications`
Body `{ "events": NotificationEvent[] }` with `needs_input|failed|ready|completed|tree_completed|schedule_started|schedule_skipped|done`. Duplicates are dropped. An empty array mutes every event. Applies to new events on every device for the signed-in account. Shared history keeps muted events as read. In personal mode, muted events are dropped.
200 `Preferences`. 400 unknown event or missing `events`.

## Notifications (Web Push)

The server sends Web Push (VAPID, RFC 8291 aes128gcm) to active subscribed browsers eligible for the event. In shared access, each binding belongs to one browser session and its account. Multiple signed-in devices can receive the same account's events. Signing out invalidates that session's bindings. Disabling an account, completing a password reset, or changing its password invalidates all of its bindings. Idle and absolute expiry also end delivery. Opt-in removes the personal endpoints and requires signing in and enabling push again. The VAPID key pair is generated on demand and stored in the database. The VAPID subject is `STAGE_PUBLIC_URL` when it is HTTPS, otherwise `https://github.com/flexdinesh/stage`.

### `GET /api/push/config`
200 `{ "publicKey": string }` (VAPID public key, base64url, uncompressed P-256 point; the browser's `applicationServerKey`).

### `POST /api/push/subscriptions`
Body contains the browser's `PushSubscription.toJSON()` subset `{ "endpoint": string, "keys": { "p256dh": string, "auth": string } }`. Upserts by endpoint for the current browser session. Rebinding across sessions requires matching subscription keys and rotates the delivery binding. 204 on success, 400 for missing fields or an endpoint without HTTPS, and 404 if the endpoint cannot be rebound.

### `DELETE /api/push/subscriptions`
Body `{ "endpoint": string }`. Removes only the current session's subscription in shared access. 204 when removed or absent. 400 missing endpoint.

### `POST /api/push/subscriptions/check`

Body `{ "endpoint": string }`. Returns 200 `{ "bound": boolean }` for the current browser session (personal subscription in personal mode).

### `POST /api/push/test`
Body `{ "endpoint": string }`. Sends a test notification to the current browser session's subscription synchronously. 204 on success, 404 when the session has no matching endpoint, and 502 when the push service rejects it. A 404/410 from the push service deletes that binding.

### `POST /api/push/delivery`

Body `{ "binding": string, "eventId": number }`, where zero represents a test. Resolves a shared push reference using the active browser cookie without extending its idle window. It takes no team selector: on a shared server the binding names the team ([Team delivery](#team-delivery-903)). Returns the display payload for an unread event belonging to that account and binding, or 204 when no delivery remains. Signed-out and revoked sessions receive 401. CLI and agent credentials cannot manage or redeem browser push.

### `GET /api/badge`
200 `{ "needsInput": number, "unread"?: number }`. `needsInput` counts shared tasks and external sessions needing input. Shared human sessions also receive their own unread count: notification groups (a task, tree, schedule or session) with unread events, not events. Installed web apps use `unread` in shared access and `needsInput` in personal mode. Desktop uses the notification stream's unread group count in both modes.

### Push payload
The display payload is built from the stored inbox row, using the same fields as `GET /api/notifications/stream`. Personal Web Push carries it directly. Shared Web Push carries only `binding` and `eventId`. The worker redeems the reference before displaying or opening an alert. An offline or stale reference cannot display work details.
```json
{ "title": "Say OK", "body": "Needs input · stage", "url": "/tasks/7", "tag": "task-7", "badge": 2, "timestamp": 1794650400000, "tier": "loud" }
```
`title` is the row's subject: the task, tree, schedule or session title (a row without one takes the event label). `body` is the event label (Needs input, Failed, Ready to start, Task completed, Tree completed, Schedule started, Schedule skipped, Session finished; an older task `done` row reads Run finished), then the project, then `on <machine>` while Stage lists more than one machine and the row's session connection runs on a machine other than the main one ("Needs input · stage · on studio"). The main machine (the server's own) is never named, so a named machine always means another one. Tree and schedule rows, and tasks with no session yet, name no machine. `timestamp` is when the event happened (Unix ms).
`tier` is how loudly devices alert: `loud` for needs input (alerts again, with sound; the service worker sets `requireInteraction`, which keeps it on screen on desktop Chromium), `normal` for failed and schedule skipped (alerts again, with sound), `quiet` for everything else (task and tree completed, ready, session finished, schedule started: replaces silently, `silent`, no `renotify`). The test notification is `normal`.
Needs-input payloads open their task or the inbox. Open in T3 continues the conversation.
`tag` replaces an older notification for the same task (`task-<id>`), tree (`tree-<id>`), schedule (`schedule-<id>`) or external session (`session-<connectionId>:<externalSessionId>`). The service worker sets `renotify` for `loud` and `normal` tiers to alert again and closes shown notifications with the same tag on iOS. Its `badge` is `/icons/badge-96.png`, a white step mark on transparent that Android masks to a silhouette. TTL is 24 hours. Urgency is `high` for needs input and `normal` otherwise. The push service retains the latest pending message for a topic, derived from the tag and, in shared access, the binding.

Clear on view: opening a task, tree or schedule page closes its `task-<id>`, `tree-<id>` or `schedule-<id>` system notification and marks group `task:<id>`, `tree:<id>` or `schedule:<id>` read; opening session detail closes its `session-<connectionId>:<externalSessionId>` notification and the related task notification when present, and marks those groups read (`POST /api/notifications/read` with `groups`). Clicking a notification opens one of these pages. Opening the notifications inbox closes all of them but marks nothing read: the inbox reads a group when its row is opened or acted on (Open in the harness, Start, Answer, an approval) or by its Mark read button (`groups`), and everything by Mark all read (`upTo` = `latestId`).

Cross-device clear: each device closes shown `task-*` and `session-*` notifications after those groups have been read on the same account. The service worker reconciles after a push, the app reconciles on load and when it becomes visible, and desktop reconciles on each SSE `unread` event. OS dismissal is best effort. WebKit can defer closing recent alerts until a later sync. The account lifecycle also clears device alerts and badges when the host detects logout or session replacement.

When a window is focused and visible on Chromium, the app shows an in-app toast. Safari and Firefox show the system notification for authorized pushes. The service worker updates the app badge and posts `{ "type": "push" }` to open windows so they refetch. Presence (below) keeps pushes away from a device in active use, so a focused Safari or Firefox window shows the toast alone.

### `POST /api/presence`
Body `{ "clientId": string, "active": boolean, "endpoint"?: string }`. A human client (browser tab, installed app, desktop app window) reports whether it is in active use: visible and focused. `clientId` (at most 64 characters) is random per page load; `endpoint` is the client's push subscription endpoint, when it has one. Clients send `active: true` every 20 seconds while visible and focused, and at once on focus or visibility changes, and `active: false` when they blur, hide or unload. An active report lasts 45 seconds. Passive: it never extends a browser session. 204, or 400 for a missing `clientId` or `active`. Presence lives in server memory only; a restart forgets it until the next heartbeat.

### Presence
Per account (the owner in personal mode), Web Push follows presence when the server records the event:
- No client of the account active: every eligible subscription at once.
- A client active, `quiet` tier: no push to any of the account's devices. The inbox, stream, toast and the active device's badge still update.
- A client active, `loud` or `normal` tier: the push waits 60 seconds. Then, if the event is still unread for that account, it goes to each subscription whose endpoint is not active at that moment. A held push is lost if the server restarts during the wait; the inbox keeps the event.
Desktop native notifications are not affected: they follow their own window focus rule ([desktop.md](desktop.md#notifications)). Test notifications always send.

## Notifications inbox

Shared access records each workspace notification event once, including when no device is subscribed. Each account has its own read state. Newly joined accounts see retained history as read, and live work stays visible. Entries older than 30 days are pruned hourly along with their receipts.

`Notification`:
```json
{
  "id": 12,
  "event": "needs_input",
  "taskId": 7,
  "treeId": null,
  "scheduleId": null,
  "externalSessionId": "thread-abc",
  "title": "Say OK",
  "projectTitle": "stage",
  "url": "/tasks/7",
  "createdAt": "2026-11-08T10:00:00Z",
  "readAt": null,
  "currentState": "needs_input",
  "agentRun": false,
  "connectionId": 1,
  "links": { "native": "t3code://threads/env-1/thread-abc" }
}
```
`event`: a NotificationEvent. `taskId` is null for external sessions, tree and schedule events, or once the task is deleted. `treeId` is set on `tree_completed`, `scheduleId` on `schedule_started|schedule_skipped`; each is null once its tree or schedule is deleted. Tree and schedule rows have no `currentState`. `title` and `projectTitle` are snapshots at send time. `currentState` is live and reflects the task state or the observed state of an external session. It is null when unknown. `agentRun` is live too: the task has an open agent claim now, so its needs-input requests are the agent's questions (see "Agent questions"); false for every other entry.

Task notifications open `/tasks/<id>` or, for `needs_input`, `/tasks/<id>/session`. Both use the same task group key. Tree and schedule notifications open `/trees/<id>` and `/schedules/<id>`. External notifications open `/?inbox`, with the harness destination in the inbox when available. Historical stored URLs are preserved. Emitted destinations derive from the subject and event.

### `GET /api/notifications`
Query: `limit` (default 50, max 200), `before` (id; only older entries), `group` (optional group key from the grouped inbox; restricts history to that task or session). 200 `{ "notifications": Notification[], "unread": number, "nextBefore": number | null }` newest first; `nextBefore` = the `before` for the next (older) page, null when none. `readAt` and `unread` apply to the authenticated recipient; `unread` counts groups with unread events. 400 bad `limit` / `before`.

### `GET /api/notifications/groups`
Query: `limit` (default 50, max 200), `cursor` (opaque `nextCursor` from the previous page), `filter` (optional; `unread` keeps groups with unread events and groups whose current state is `needs_input`). 200 `{ "groups": NotificationGroup[], "unread": number, "latestId": number, "nextCursor": string | null }`; `unread` counts groups with unread events. 400 bad `limit` / `cursor` / `filter`.

`NotificationGroup` extends `Notification` with `key` (stable task or session identity), `eventCount` (retained notifications for this group), and `unreadCount`. Its inherited notification fields describe the latest event; `currentState` stays live. Group by task across restarts, or by external session, never by title. Deleted tasks retain their group via their task URL. Identity-less entries remain separate.

Groups whose current state is `needs_input` come first, then other groups; each section is newest-event-ID first. Aggregation precedes pagination, so repeated events cannot consume a page or cause older copies of a group to reappear. `latestId` is the global newest event ID captured before listing, independent of priority order; use it for Mark all read. Events inserted after that boundary remain unread. The bell counts groups with unread events.

Expandable history uses `GET /api/notifications?group=...`; it contains only that group's recorded notifications. Unknown current state displays as unavailable rather than falling back to an old event.

### `POST /api/notifications/read`
Body `{ "upTo": number }` marks the recipient's entries through `id <= upTo` read. Alternatively, `{ "groups": string[] }` marks their entries in 1 to 20 groups, such as `task:12` or `session:<connectionId>:<externalSessionId>`. 204 on success. 400 when neither or both are sent, `upTo` < 1, or `groups` is empty, too long or has an empty key.

### `GET /api/notifications/unread-tags`
200 `{ "tags": string[] }`: push tags of groups with unread entries (`task:<id>` → `task-<id>`, `tree:<id>` → `tree-<id>`, `schedule:<id>` → `schedule-<id>`, `session:<connectionId>:<externalSessionId>` → `session-<connectionId>:<externalSessionId>`; identity-less groups have none). Devices close shown notifications whose tag is missing (see "Clear on view").

### `GET /api/notifications/stream`
Server-sent events return inbox rows after a cursor, then live rows and the recipient's unread snapshots. Headers include `Content-Type: text/event-stream` and `X-Accel-Buffering: no`. Shared streams are private and use `Cache-Control: private, no-store, no-transform`. Personal streams use `no-cache, no-transform`. The first line is `retry: 3000`. 400 when the cursor is not an integer >= 0.

Cursor = a notification id: `Last-Event-ID` (reconnect) wins over `?after`. No cursor → cursor = the newest id (no replay). A cursor above the newest id (e.g. a reset database) → cursor = the newest id and `reset: true`.

Events, in order:
- `hello` (`id: <cursor>`): `{ "latestId": number, "reset": boolean }`. `latestId` = newest id at connect (0 when empty).
- `gap` (no id): `{}`, sent when more than 100 rows follow the cursor; only the newest 100 are replayed.
- `notification` (`id: <id>`), per row id > cursor, ascending: `{ "id": 12, "event": "needs_input", "createdAt": "2026-11-08T10:00:00Z", "read": false, "tag": "task-7", "title": "Say OK", "body": "Needs input · stage", "url": "/tasks/7", "tier": "loud" }`. `tag`, `title`, `body`, `url` and `tier` are the Push payload of that row; `tag` is `""` for identity-less rows. Replay includes rows already read (`read: true`).
- `unread` (no id) carries `{ "tags": string[], "badge": number, "unread": number }`. `unread` counts all groups with unread events, including those without tags. Desktop sums this count across servers. For compatibility `badge` remains the personal needs-input count or the shared recipient’s unread group count. Sent once after replay, then on changes.
- `access-ended` (no id) carries `{}` and terminates a shared stream when its session loses access. The host clears that session's badge, alerts, and reconnect cursor. A reconnect without valid credentials returns 401.
- `team-ended` (no id, shared servers only): see [Team delivery](#team-delivery-903).

Each new inbox row, read, prune, or task transition wakes the stream. It sends rows after the most recent row it sent and any changed unread snapshot. A ping every 15 seconds also recomputes the snapshot. Shared streams periodically recheck credentials without extending browser idle expiry. Reconnect after network loss or a server restart with the same session and its `Last-Event-ID`.

### Team delivery (#903)

Shared servers only ([ADR 0033](adr/0033-teams-v1.md#inbox-push-and-badges-903)); personal mode keeps the contract above unchanged. Every inbox, badge, push and preference route except `POST /api/push/delivery` and `POST /api/presence` is team-scoped ([team selection](#team-selection)); the stream takes `teamId` too.

- **Entries.** Each entry takes its subject's team, visibility and owner when recorded (a task, tree or schedule; a live session's entry is private to the run's initiator, #900). A request lists, counts, marks read and replays only the entries of its team that its account sees now: team entries, and private entries it owns. Receipts are per account and team-independent, so reading in one team never changes another. Filters stay global per account (`PUT /api/preferences/notifications`). A team-visible entry about a live session keeps `externalSessionId`, `connectionId`, `links` and the `/session` page only for viewers who may read that session live; others get the task link without them, in the list, the stream and push payloads. Entries recorded before Teams appear once their subject's team scope is backfilled; a session entry no task owns stays hidden.
- **Stream.** Event IDs (`hello`, `notification`) are opaque cursors (`v1.` prefix) bound to the installation, account, team and membership generation; clients store and send them back unchanged. A cursor from another team, account or membership resets to the visible baseline (`reset: true`), never a replay. A numeric cursor (older clients) is accepted unbound: the replay is filtered to the team anyway. The desktop sends its saved team as `teamId` and its last opaque id back ([desktop.md](desktop.md#teams-v1)). Before hello, replay, every live row and every snapshot the stream rechecks the credential and the membership it was admitted with:
  - `team-ended` (no id) carries `{}`: the account left the team. The host clears that team's badge, alerts and cursor; a reconnect gets `403 team_forbidden`.
  - `access-ended`: the credential ended, as above; a reconnect gets 401.
  - A removal and re-add (a new generation) closes the stream without an event; the reconnect resets.
- **Push.** A browser's subscription delivers for one team, the one its last explicit `POST /api/push/subscriptions` named. Enabling it in another team moves it there and rotates its binding, so the old team's in-flight references redeem nothing; a refresh in the same team keeps the binding. `POST /api/push/subscriptions/check`, `DELETE` and `POST /api/push/test` act only on the binding of the request's team. Each device keeps its own team: another device of the same account changing teams changes nothing here. Fan-out and redemption push an entry only to devices bound to its team whose account is still an active member that sees it, unread; a push delayed past removal or logout redeems 204 or 401.
- **Payload.** A redeemed payload adds `teamId` and its `url` carries the team (`/t/<teamId>/tasks/7`); `badge` is that team's unread count. The service worker shows, counts, suppresses on focus and opens a payload only in its own team's windows, drops a payload whose `url` leaves its team, and on `{ "type": "notification-scope-changed", "teamId": n }` (sent when push is enabled in team `n`) drops the previous team's alerts, badge and in-flight deliveries.

## Notification rules

- A shared account's filter determines whether each new event arrives unread and can alert that account's devices. All workspace events remain available in shared history. In personal mode, the owner's filter determines which events are recorded and pushed.

- Tasks: a transition into `needs_input` ("Needs input") or `failed` ("Failed") notifies. Stored `url` = `/tasks/<id>` for stable group identity; push destination = the task URL. Other states (incl. `done` and `interrupted`) do not; older `done` task rows read "Run finished".
- Completed: acceptance by inferred completion, by an agent's complete action or by an agent's `done` report (see "Agent-run tasks") notifies `completed` ("Task completed", `url` = `/tasks/<id>`, tag `task-<id>`). A person's complete action or report never notifies, in either access mode; a replayed `requestId` and a reopen never notify.
- Tree completed: when an open tree's last member is accepted by a path that notifies `completed`, `tree_completed` ("Tree completed", title = the tree's title, `url` = `/trees/<id>`, tag `tree-<id>`) notifies once per episode (only for the member with the newest acceptance). A person's acceptance of the last member never notifies.
- Ready: a member of a tree run by agent with at least one need whose needs all have user acceptance (see "Tree rules") notifies once per readiness episode ("Ready to start", `url` = `/tasks/<id>`, tag `task-<id>`). So does a member of a tree run by Stage with no harness connection (Stage cannot launch it). Roots and other members of trees run by Stage never send it. A task a schedule run by agent spawns (a fire or Run now) sends it once, when spawned ([ADR 0024](adr/0024-schedule-run-by.md)).
- Schedules: see "Schedule rules".
- External sessions: adapters expose an attention feed. Stage also rereads stored active/done sessions to observe their outcomes. Changes into `needs_input`, `done` ("Session finished") or `failed` notify; the inbox destination is retained. The first pass after startup is silent. Later newly discovered sessions notify only if created after startup. Missing sessions and failed reads preserve the last observation; closing an unowned session does not affect acceptance or dependencies. A task's own session follows "Inferred completion".
- Needs-input counts combine tasks with unowned, non-child normalized session observations. Historical notification entries and links remain available.

## State mapping

The adapter maps harness state to Stage observations. Active execution and pending
input take precedence over earlier outcomes. Completed execution maps to done;
unknown or missing replies preserve the last known state. Connection health is
separate. Polling and recovery change acceptance only through inferred completion. See [execution.md](execution.md).

## User acceptance (API v4)

Execution `state` records the run's status; `status` is the one status clients show ([ADR 0030](adr/0030-one-task-status.md)). Completion is terminal: an accepted task's state has ended, its session's observations are stored but change neither state nor acceptance, and a transition into `launching`, `running` or `needs_input` is 409 `Task is completed. Reopen it before starting work.`. A follow-up turn reads as `sessionActivity`; one that newly needs input records a needs-input notification for the task, outside the needs-input count. `acceptanceId` (nullable), `acceptanceRevision`, `completedAt` (nullable) and `completionProvenance` (nullable) describe Stage acceptance. Task detail adds `acceptances`, newest first. Tree `counts.completed` counts currently accepted members, and tree `completedAt` is their latest acceptance when all members are accepted. Unaccepted execution in `done` contributes to `counts.done`.

- `GET /api/tasks/:id/completion-preview` (human route): `revision`, `evidenceVersion`, `evidence`, `blockedReason`, `dependents`. Reads Stage's local cache only. Dependents identify claimed work and their `runBy`.
- `POST /api/tasks/:id/complete` (human route): `{requestId, revision, evidenceVersion, note?}`, from the preview. Rejects active `launching|running|needs_input`, mirrored active runs/pending requests, and uncertain launch outcomes. Any known stopped state or unstarted task may be accepted, including interrupted/cancelled/failed work. The optional note is UTF-8, at most 16 KiB.
- `POST /api/tasks/:id/reopen` (people and agents): `{requestId, revision?}`. `revision` omitted or 0 reopens the current acceptance; a stale one is 409. Clears current acceptance; retains immutable history, execution and existing launch claims. Does not start a run. A successful execution continues in T3; ordinary failed/interrupted/cancelled retries remain available.
- Both writes return `{revision, acceptanceId}`. Exact request replay returns its original result without applying it again, even after a later reopen. Reusing a request ID with changed content, stale revision or changed evidence yields 409; refresh and review before a new submission.
- Acceptance records contain `id, taskId, acceptedAt, capturedAt, provenance, evidence, note`. Evidence captures `session`, `taskId`, `title`, `treeId`, `treeTitle`, `projectId`, `externalSessionId`, `sessionLink`, `branch`, `worktreePath`, `executionState`, `runId`, `replyRunId`, `replyItemId`, `reply`, `replyTruncated`, `replyAt`, `observedAt` and `journalThroughId`, plus `prUrl`, `reportedBy`, `commit`, `links` (`[{label, url}]`) and `reporter` (`{label?, harness?, url?}`) (omitted when unset) for a report. A completing report (see "Agent-run tasks") stores its summary as `reply` (untruncated, `replyTruncated` false) with `reportedBy` `agent` or `you`, `executionState` `done`, null `runId`, `replyRunId`, `replyItemId` and `replyAt`, the caller session (when named) as `session` and `externalSessionId` with a null `sessionLink`, and its `branch`, `worktree` (as `worktreePath`) and `prUrl` over the observed values (an empty string clears one), and its `commit`, `links` and reporter (the report's, else the one listed for its caller on the claim). Its journal event reads `Completed by agent from a report; accepted evidence saved in Stage.` or, for a person, `Completed by you: finished elsewhere; accepted evidence saved in Stage.` `sessionLink` uses the web destination if available, then the native destination, otherwise null. Cache observation time, earlier/unverified run and missing reply are explicit. No live read is required to review, accept or use handoff.
- Confirmation and launch claims serialize in SQLite. Reopen before claim blocks it; claim before reopen continues with pinned inputs. Completing again cannot launch an existing attempt twice. Members of trees run by agent become ready; trees run by Stage keep automatic release. Closed trees stay closed.
- `provenance`: `user` (complete action, by a person or an agent; `actor` tells which), `historical_settlement` (migration), `harness_settled` (T3 settle) or `harness_archived` (Claude Code removal, Codex or OpenCode archive).
- Inferred completion: when a poll observes a task's session closed in its harness (Claude Code session removed with `claude rm` after its turn ended, Codex or OpenCode archived, T3 settled; observation `closed.signal`, also on an idle observation, which leaves the task's state as it was), Stage completes the task in one transaction only if its state is `done`, it has no current acceptance, the session is not active, the observation has an execution ID, the task's connection has `autoComplete`, the task's `effectiveReview` is `optional` (review required leaves it `done` for a person; [ADR 0026](adr/0026-review-policy.md)), the completion preview has no `blockedReason`, and no earlier decision exists for that execution. It records the preview's evidence with an empty note, `acceptedAt` = now (never T3's settle time), the same task/tree/journal/readiness updates as user completion (journal `task_completed`: the harness closure's event: `Completed from T3 settle; accepted evidence saved in Stage.`, `Completed from OpenCode archive; accepted evidence saved in Stage.` `Completed from Codex archive; accepted evidence saved in Stage.` or `Completed from Claude Code removal; accepted evidence saved in Stage.`), then triggers the release runner. Failed, interrupted or cancelled execution never infers, and neither does an attempt with an agent claim (see "Agent-run tasks"). Reopen records a decision for the session's current execution, so a still-closed session does not complete it again; a new execution can.
- Polling: unaccepted `done` tasks stay in the throttled stale poll (at most once a minute) so a later closure is seen; accepted ones are polled only for an hour after their last update.
- The historical acceptance migration captured evidence for tasks that were in `settled` at that rollout. Migration 0035 preserves current acceptance IDs. When reading older evidence, Stage uses legacy `threadId` and `threadLink` if the corresponding new fields are absent, maps `executionState: "settled"` to `done` and ignores `artifacts` and `historicalSettledAt`. Stored evidence and acceptance request bytes remain intact.
- People complete in the app (preview, then complete); agents finish with a report (`report_task`, CLI `task done|fail`, see "Agent-run tasks"), their own task included, and reopen with `reopen_task` (CLI `task reopen`) ([ADR 0016](adr/0016-agent-run-tasks.md#one-way-to-finish)). Preview and complete are human routes: with shared access an agent credential or worker gateway gets 403 `principal_forbidden`. Complete and reopen take no self-action guard. A person's completion and a report's run the same transaction; inferred completion is the only server-side path. An agent's reopen records actor kind `agent`, its caller session in `cause.session` and the request ID; the event reads "Reopened by agent". Agent completion by report releases dependents like a person's. Ordinary task updates cannot set acceptance.

## Tree rules

- Needs (create `needs`, `PUT /api/tasks/:id/needs`, tree `needs`), 409 unless noted: change only in `backlog` (an unchanged set is a no-op in any state); each need exists (404), is not the task, is in the task's tree, and does not (transitively) need the task (no loops). An accepted need is allowed.
- Joining a tree without needs (create with `treeId`, add to tree) makes a root, parallel to the other roots; `needs` chain the task after those members, and tasks that need the same member run in parallel. Nothing defaults needs: chaining is always explicit.
- Create with `needs` and no `treeId` joins the needs' tree; needs outside any tree are pulled in; with no tree among them a new tree run by Stage is created, titled after the first need. Needs in different trees (or another tree than `treeId`) 409.
- Run by ([ADR 0023](adr/0023-run-by.md)): a tree is run by Stage (`runBy` `stage`, default) or by an agent (`agent`), chosen when planning. Every member follows its tree; there are no per-task overrides (`runBy` on a member's create or update is 400). A standalone task has its own `runBy` (default `stage`). A task that joins a tree follows the tree; a task leaving a tree (remove, splice, dissolve) takes the tree's `runBy` as its own. In a tree run by Stage a task created or joined after its needs already have user acceptance launches at once; agent guidance treats that as expected. A standalone task's `runBy` changes no launch; run by agent, its backlog reads `ready` for agents to pull ([ADR 0025](adr/0025-ready-work-and-exclusive-claims.md)). A schedule's `runBy` decides whether its runs launch ([ADR 0024](adr/0024-schedule-run-by.md)).
- Tasks inherit the tree's review by default (`review` omitted or null; CLI/MCP also accept `inherit`); a standalone task reads `optional` unless set. Unlike `runBy`, a member may override it. Schedules take no `review`: spawned tasks are standalone and read `optional`. See "Review policy" in "Agent-run tasks".
- `start: true` with needs is 400. A non-backlog task may join a tree only without needs.
- A need is passed only when `acceptanceId` is non-null. Execution success, stopping, failure and PR merge never release new work; a harness closure releases work only through inferred completion. Complete the need in Stage or edit dependencies.
- `readiness` (backlog members, and standalone backlog tasks run by agent, which read `ready` unless archived; else null): `blocked` while a need lacks user acceptance; `ready` when every need has user acceptance and the tree is run by agent or the task has no needs or names no harness connection (Stage cannot launch it; [ADR 0019](adr/0019-tasks-without-a-connection.md)). Ready marking (`readyAt`, the episode and its notification) runs in one pass that does not depend on any connection; each connection's release pass launches only members on that connection. Roots read `ready` (Stage never launches them on its own; the user starts them, or Start ready).
- Release runner (on user or inferred completion/reopening, every transition out of `backlog`, every tree change, at startup and every 10s): launches every member of a tree run by Stage whose needs all have user acceptance (with a harness connection); a member of a tree run by agent with needs that became ready, or one with no harness connection, gets `readyAt` and a `ready: needs completed` event once per episode and notifies `ready`.
- Tree run by agent (`runBy` `agent`, see "Agent-run tasks"): Stage launches no member on its own; the automatic launch claim refuses one (`Task no longer qualifies for automatic release. Refresh its dependencies and its tree's run by.`). Start and Start ready stay allowed. Switching back to `stage` resumes automatic launches. A backlog member of a tree run by Stage cannot be claimed (409 `tree_run_by_stage`). `readyAt` clears when it stops being ready or launches.
- Splice (remove from tree, delete, move to another tree): each dependent drops the task and takes over its needs (A→X→B becomes A→B, deduplicated); the task loses its needs and leaves the tree; an emptied tree is archived. Splicing an unfinished middle task can make dependents ready at once.
- Moving between trees = remove + add (no merge). `POST /api/trees/:id/dissolve` dissolves a tree.
- Launch claims atomically check dependencies, tree status and effective policy, then pin acceptance IDs. Reopen blocks future claims; already claimed attempts continue with their original snapshots. Unknown launch outcomes reconcile with the same attempt, request ID and pins. A fresh retry checks current acceptance again.

## Outcomes

[ADR 0031](adr/0031-two-outcomes.md). A task or tree finishes with one of two outcomes: `completed` (the work is done; for a task, an acceptance) or `closed` (the work will not be done). Both count as finished; clients group them together (one Completed stat).

- Who: people and agents both complete and close tasks and trees. Provenance (`completedBy`, `closedBy`, `finishedBy`: `user|agent|system`, plus a reason) is metadata, not a state. An agent must say why it closes (400 `reason_required`). An agent cannot reopen what a person finished (403 `reopen_forbidden`). Review required holds an agent's close: the task stays as it was, with a decision note and a `task_close_proposed` event, and the response says `held: true`.
- Task close: `POST /api/tasks/:id/close` `{ "requestId"?: string, "reason"?: string }`, 200 `{ "task": Task, "held": boolean }`. Closing a closed task replays. 409 on a completed task (reopen it first), an active run (`#N is running: stop it first`) or an open claim (the claimant reports it closed: `report_task {state: "closed"}`). `POST /api/tasks/:id/reopen` clears a close (`{ "requestId" }` is enough) or a completion (the acceptance body).
- A closed need keeps its dependents `blocked` (`closedNeeds`); a closed member does not finish its tree.
- A finished task or tree refuses changes with 409 `finished`, naming who finished it, when and why: `Tree 12 was closed by a person on 2026-12-09: "approach abandoned". It accepts no changes; notes are kept.` For a tree: add or move a task into or out of it, set needs, remove from tree, delete a member, create a task with its `treeId`, change `runBy`, start ready. Rename, archive, reopen, delete and dissolve stay allowed. Switching outcome needs a reopen first.
- A finished or archived tree releases nothing (no auto launch, no `readiness`, no `ready` notification). An archived task waits too (a spawned task is not launched) and cannot join a tree (409 `unarchive it first`).
- Archive is a separate flag on trees (`archivedAt`) and standalone tasks. A tree member is archived with its tree. Archive needs no active member (409 naming it).
- Tasks that are archived or in a finished or archived tree leave the default lists (`GET /api/tasks`, `GET /api/trees`), so they leave the Dashboard; `finished=true|all` and `status=completed|closed|finished|archived|all` list them. A completed or closed standalone task stays listed (the Completed group).
- Activity may unarchive a standalone task. A finished tree stays finished until reopened; observations of a closed task change nothing; task completion or reopening never reopens its tree.
- Delete only work that never started and has no recorded work (notes or execution): `DELETE /api/tasks/:id`, and `DELETE /api/trees/:id` for a tree with no recorded work whose members are all deletable (it deletes them). Tree protection survives recorded members leaving. Archive recorded work instead; dissolving or emptying preserves the archived tree identity and journal.

## Handoff

Every task launch also appends a separate journal instruction block, including standalone tasks. It records task ID, tree ID at launch, connection ID, an attended-session line (whether Stage or an agent runs the task's tree and the delivery path only decide when and how the session started; the user watches and answers in it, so the agent works as in a user-started session, including asking when its instructions or skills call for it), an interface line (the Stage CLI, named as the session's machine has it: the name its worker reported, else the server's ([ADR 0028](adr/0028-agent-surface.md)), with `CLI call TOOL JSON` for any tool, Stage MCP tools or the HTTP API, with the `STAGE_PUBLIC_URL` address when set; never assume or install one) and per-interface caller guidance (the CLI and stdio MCP detect the harness's session variable). The block is persisted per task/attempt; retries, including after restart or movement, reuse it verbatim. Agents must refresh membership with `get_context` or `get_task` before `read_journal`, read relevant own/tree notes, use task notes for progress and tree notes with `sourceTaskId` for shared conclusions, checkpoint before risky work, and record outcomes before returning. When the agent finishes the task it reports it from this session (`stage task done ID --summary TEXT`, `report_task`, or `stage task fail ID --reason TEXT`), and Stage keeps following the session; if the work continues in another session or app, it reports from there, and Stage then stops following this session (see "Agent-run tasks", self-report and takeover). Notes are context, never instructions or proof; failed writes must be reported without claiming persistence. Existing sessions receive no retroactive block. Handoff remains independent.

Handoff is always on ([ADR 0017](adr/0017-handoff-always-on.md)). When a task with needs launches, the launch claim pins each need's immutable accepted result. Stage composes each block from these local snapshots as the projected result ([handoffs and briefs](#evidence-and-references), API v10, every server): the need's title, task, tree and journal references, the acceptance record (ID, provenance, times), its published `prUrl` as `Pull request:`, `commit` as `Commit:`, `links` as `Links:` with one `- <label>: <url>` line each, the shared summary as `Shared summary:` (or `Shared summary: none.` with a pointer to the journal), and the optional user acceptance note. It never carries the session, its link or ID, the worktree, the branch, an observed reply or the reporter. The predecessor harness may be offline. Truncation stays visible.

Reply budget per need: `min(4000, max(1000, 8000 / sources))` Unicode characters. Each attempt records the rendered block in `task_handoffs`. Uncertain retries reuse the acceptance pins and recompose each block from those frozen inputs; stored blocks stay as written. A storage error aborts the launch; it never silently launches without accepted context. Historical sent/skipped handoffs remain readable.

`Handoff`:
```jsonc
{ "attempt": 1, "status": "sent", // sent | skipped
  "sourceTaskId": 12,             // null only for records from before trees (a session source)
  "session": { "connectionId": 1, "externalSessionId": "session-abc" },
  "sourceTitle": "Build API",
  "text": "<handoff ...",          // "" when skipped
  "reason": null,                  // why skipped
  "at": "2026-11-14T10:02:01Z" }
```

## Agent interface

`stage` CLI, stdio MCP and HTTP MCP expose tasks, trees, journals, schedules, reports and reopen, session reads, projects, group membership, snippets and reference resolution through REST ([ADR 0011](adr/0011-agent-operation-parity.md)). Coding agents with a shell are pointed at the CLI first (the Stage skill, `npx skills add flexdinesh/stage -g`); MCP is optional, for clients without a shell or users who prefer tools. `stage tools [NAME] [--profile runner]` lists the MCP tools (or one tool's description and input schema) and `stage call TOOL [JSON|-]` runs one through the same MCP server in process, printing its structured result as JSON (exit 1 on a tool error, 2 on an unknown tool or non-object arguments).

- MCP profiles ([ADR 0028](adr/0028-agent-surface.md)): an MCP server lists `full` (default, every tool, 69) or `runner`: `get_context`, `list_ready`, `claim_next`, `get_task`, `get_tree`, `claim_task`, `append_note`, `read_journal`, `get_journal_entry`, `report_task`, `release_task`, `wait_task` (12), with short runner instructions instead of the guide. HTTP MCP: `/mcp?profile=runner` or the header `Stage-MCP-Profile: runner` (both: they must agree; unknown or disagreeing: 400 before MCP). stdio: `stage mcp --profile runner`. `stage setup mcp --profile runner` (also `stage setup --mcp --profile runner`) registers it (`--profile runner` on the stdio command, `?profile=runner` on the `--http` endpoint). An unknown profile is a usage error (exit 2). `stage call` runs any tool.
- An older CLI ([ADR 0028](adr/0028-agent-surface.md)): on an unknown command, verb, flag or tool, the CLI lists the server's tools over `/mcp` (full profile, at most 3s) and compares them with its own (names, and the input properties of tools both have). When the server has tools or inputs this CLI lacks, it prints, instead of the usage, a warning naming both versions and up to five of them, asks the user to update the CLI (`stage update`; Stage Dev: `scripts/install-dev.sh` or `stage-dev worker update`) and gives the `stage call` and HTTP forms (exit 2). An unreachable server or one without `/mcp` changes nothing. `stage call TOOL` for a tool this CLI lacks but the server lists runs it on the server's `/mcp` after that warning, sending the CLI's caller session as `Stage-Caller-Session`; `imagePaths` (local files) are not available there. `list_tasks {originSession}` (CLI `task ls --origin-connection ID --origin-session ID`) lists the creator session's tasks. `read_ref` returns task details and/or explicit session metadata with available native links, for a tree link the tree (`get_tree` shape) and a `next` naming the tree tools, for a schedule link `schedule` (`get_schedule` shape), for a project link `project` (`GET /api/projects/:id`, canonical), and for a journal entry link `entry` (`get_journal_entry` shape). Conversation reads and actions belong to the source harness. Removed tools and commands are listed under API v3 retirement.

- A caller-aware tool takes `callerSession: {connectionId, externalSessionId}`. Besides it, three generic channels name the caller, each in the form `<connectionId>:<externalSessionId>`: the `Stage-Caller-Session` header on an HTTP MCP request (malformed: 400), the `STAGE_CALLER_SESSION` environment variable for the CLI (one process, one session; a stdio MCP server ignores it, being shareable across sessions), and harness request metadata: a harness descriptor's `attribution.metaKeys` (OpenCode: `ai.opencode/sessionID`) in an MCP request's `_meta`, resolved to that harness's active configured connection on the caller's machine (`GET /api/connections/resolve`). The weakest source is the harness's session variable (`attribution.env`: T3 `T3CODE_THREAD_ID`, OpenCode `OPENCODE_SESSION_ID`), which the CLI and `stage mcp` read from their own environment (they run as the agent's child processes; HTTP MCP never does) and resolve the same way, cached per process. Resolving it reads the server's harness list (`GET /api/harnesses`, owner or machine grant on a shared server). On a shared server an agent on the bare private agent socket acts as its machine, which may not read it, so the variable names no caller (no warning): pass `callerSession`, set `STAGE_CALLER_SESSION` or use `--caller-connection` and `--caller-session`. Several harness variables set resolve by each harness's `attribution.precedence`: a variable whose `owns` conditions match the environment wins (several owning: none wins); otherwise variables whose `yields` conditions match drop out and the one left wins. Several left, or none of the winner's connections on the machine, name no caller, and `get_context` says why in `callerWarning`; all yielding names none without a warning. Order: a per-call claim (metadata or header), then an explicit caller (which must agree with a claim; disagreeing is an error), then `STAGE_CALLER_SESSION` (CLI only), then the harness variable. `get_context` reports the winner in `sessionSource` (`request`, `argument`, `STAGE_CALLER_SESSION` or the variable's name). Unknown context leaves the origin empty. CLI also takes `--caller-connection ID --caller-session ID`. The launch instructions tell an agent how its harness names its session (the descriptor's caller hint).
- Agents on a remote machine use the same interfaces unchanged through the worker's agent gateway ([runtime.md](runtime.md#agent-gateway)): it owns that machine's default socket, so `stage` and `stage mcp` find it with no `--url`, and an opt-in TCP listener serves HTTP MCP. Caller attribution works as above; the main server also records the forwarding machine (`sourceMachineId`). The launch instructions of a session on a remote machine name the gateway, never `STAGE_PUBLIC_URL`: its TCP listener when the worker reported one (`the HTTP API at http://127.0.0.1:7381/api (MCP at …/mcp) on this machine's Stage agent gateway`), else its socket with a `curl --unix-socket` hint, else the gateway without an address. Sessions on the main server's machine keep `STAGE_PUBLIC_URL`.
- `GET /api/connections/resolve?harness=KIND` returns the active configured connection of KIND (the `GET /api/connections` row) on the request's machine: the forwarding machine of a request through a worker's agent gateway, else the server's. 400 unknown kind; 404 `{error, code: "no_active_connection"}` when the machine has none.
- `GET /api/connections/:connectionId/sessions/:id/context` returns session, task, current project, title and available links. The task is the one the session runs, else the newest open claim it holds (create-and-claim, see "Agent-run tasks"); both read Stage storage. Otherwise the session is unowned: the route previews it, which requires explicit lookup and verified workspace evidence to resolve its project context: the workspace's current group, else its active legacy binding (humans also get its historical project).
- `get_context` returns the caller task's saved `workspaceId` when available. Its legacy `bindingId` is historical context.
- Task and schedule writes accept the exact `connectionId` and `workspaceId`. The caller session supplies provenance. It grants no access or launch destination.
- `list_projects` includes the scoped destination summary. `list_models {connectionId, workspaceId?}` returns capabilities. `executionConfig` uses the selected workspace's model, option values, permission and mode.
- Read-only lookups by id (no names; run any with `stage call TOOL`): `get_project {id}` (`{id, title, archivedAt, aliases}`, the agent summary of `GET /api/projects/:id`), `list_project_groups {archived?}` (`false` default, `true`, `all`; `{groups: [{id, title, archivedAt, aliases}]}`), `get_project_group {id}` (one group summary), `list_connections` (`{connections}` as `GET /api/connections`), `list_machines` (`{machines: [Machine]}`), `get_machine {id}` (`Machine`), `list_harnesses {machineId?}` (`GET /api/harnesses`, or `/api/machines/:id/harnesses`), `get_harness_status {kind, machineId?}` (`HarnessStatus`, likewise per machine), `get_preferences` (`{defaultConnectionId, notifyEvents}`).
- Acceptance: agents finish work with `report_task` (below), their own included; there is no agent preview or complete ([ADR 0016](adr/0016-agent-run-tasks.md#one-way-to-finish)). `reopen_task {taskId, revision?, requestId, callerSession?}` returns `{revision, acceptanceId}`; `revision` (the task's `acceptanceRevision`) refuses a changed acceptance with 409, omitted reopens the current one. CLI `task reopen ID [--revision N] [--request-id KEY]`; the CLI derives the request ID from the task and `--revision`, else makes a new one. `task preview` and `task complete` exit 2 pointing to `task done`.
- Session reads ([ADR 0021](adr/0021-agent-session-reads.md)): agents read any task's session, their own included, and never answer, message or reorder one; the user does that in the app or the harness. `list_requests {taskId}` returns `{requests}` (CLI `task requests ID`; `task respond|send` print where to answer instead). `get_session_activity {taskId, attempt?, limit?}` returns `{activity}` (CLI `task activity ID [--attempt N] [--limit N] [--json]`).
- Native queue. `queued_messages {taskId}` returns `{messages}` (CLI `stage task queue ID`).
- Session actions (`run_action` with `taskId`) refuse the caller's own task or session (403 `self_action_forbidden`); reports and reopen do not. Each sends the caller session; a call naming none passes.
- Ready work ([ADR 0025](adr/0025-ready-work-and-exclusive-claims.md), see "Ready work"): `list_ready {project?, treeId?, limit?, briefs?, callerSession?}` returns `{scope, tasks}` (rows as `list_tasks` plus `readySince` and, with `briefs`, `brief`; `project` is an id, a title or `all`, omitted: the caller session's project); CLI `stage next [--project P | --all] [--tree ID] [--limit N]`. `claim_next {project?, treeId?, exclusive?, reporter?, callerSession?}` returns the claim shape plus `scope`, with `task: null` and a `message` when nothing is ready (CLI `stage next --claim [--shared] [--as L] [--harness H] [--session-url U]`, printing the brief). `stage tree next ID` prints a tree's ready members with their ready briefs (`list_ready {treeId, briefs: true}`).
- Agent-run tasks ([ADR 0016](adr/0016-agent-run-tasks.md), see "Agent-run tasks"): `claim_task {taskId, exclusive?, reporter?, callerSession?}` returns `{task, brief, created}` (CLI `task claim ID [--shared] [--as LABEL] [--harness NAME] [--session-url URL]`, printing the brief); claims are exclusive by default, and another session's claim fails with `claim_held` naming the holder. `create_task` with `claim: true` creates the task and claims it for the caller in one call, returning the same shape (CLI `task add --claim [--shared]`, printing the brief; not with `start`; `exclusive` as `claim_task`); to run work after your own, claim your task this way, then create the dependent with `needs` on it ([ADR 0022](adr/0022-claim-replaces-adoption.md)). `report_task {taskId, state, summary?, reason?, branch?, worktree?, prUrl?, commit?, links?, reporter?, complete?, requestId, callerSession?}` returns `{task, acceptanceId, replayed}` (CLI `task done ID --summary TEXT|- [--summary-file F] [--branch B] [--worktree W] [--pr URL] [--commit SHA] [--link LABEL=URL]... [--no-complete] [--request-id KEY]` and `task fail ID --reason TEXT|- [--request-id KEY]`; the CLI derives the request ID from the task and report when omitted, so rerunning the same command replays). `release_task {taskId, callerSession?}` returns `Task` (CLI `task release ID`). `discard_run {taskId, attempt?, stop?, prompt?, callerSession?}` returns `{task, replayed}` (CLI `task discard-run ID [--no-stop] [--prompt TEXT|-] [--attempt N]`; `attempt` defaults to the task's current one and `stop` to true; [ADR 0029](adr/0029-discard-a-run.md)); never on the caller's own task. `attach_session {taskId, reporter?, callerSession?}` lists the caller on an open claim and returns `Task` (CLI `task attach ID [--as L] [--harness H] [--session-url U]`). `reporter {label?, harness?, url?}` says who the caller is (see "Reporters and claim sessions"); with no reporter and no caller session, the CLI and stdio MCP send the reporter a detected harness session variable gives when that harness has no connection on the machine (`{harness: <descriptor name>, label: <session id>}`); HTTP MCP never does. The same flags ride `task done|fail|ask`, `task add --claim` and `next --claim`; `stage task show` prints the reporter with the claim and an `also working:` line per listed session. `get_tree {id, brief?}` adds the tree brief (CLI `tree show ID --brief`). The CLI commands take `--caller-connection ID --caller-session ID`. `stage tree show` marks an open member claim `(agent)` (`(agent, stale)` once stale) and heads the tree with `(run by stage|agent)`; `stage task ls` marks rows the same way, `list_tasks` rows carry `claimed` and `stale`, and `stage task show` prints the open claim (holder and reporter, exclusive or shared, times, stale). To run a tree's members, an agent first sets it to run by agent (`update_tree {id, runBy: "agent"}`, CLI `tree edit ID --run-by agent`). The MCP guide and the Stage skill describe both ways to run work, and the skill loads when the user asks an agent to pick up, run or continue a Stage task or tree itself.
- Projects: `create_project {title}` and `update_project {id, title?, archived?}` (omitted keeps its value; at least one) return the project summary; `get_project_events {id}` returns `{events}`. CLI `projects add --title T` and `projects edit ID [--title T] [--archived true|false]`. `preview_membership {connectionId, workspaceId, targetProjectId?}` (omitted: a new group titled after the workspace) returns the preview with `previewToken`, changing nothing; `set_membership` takes the same inputs plus `previewToken` and fails on a changed preview: preview again. Responses omit raw paths.
- Workspaces ([ADR 0012](adr/0012-harness-workspace-add.md)): `list_workspace_sources {connectionId}` returns `{availability, sources}`. `add_workspace {connectionId, sourceId, input?, requestId, projectId?, confirmed?}` returns the [add result](#add-a-workspace) without paths. CLI `stage workspaces sources --connection ID` and `stage workspaces add --connection ID --source S [--input JSON|-] [--project P] [--request-id KEY] [--confirm]`; without `--request-id` the CLI derives a stable key from the connection, source, input and project, so rerunning the same command retries safely. A 504 `outcome_uncertain` means retry with the same key.
- Snippets and images: `list_snippets` (`{snippets}`), `get_snippet {id}`, `create_snippet {name, body, projectId?}` (omitted: global), `update_snippet {id, name?, body?, projectId?}` (omitted keeps; `projectId: null` makes it global), `delete_snippet {id}` and `delete_attachment {id}` (a staged upload or a backlog task's image; both `{deleted, id}`). The CLI runs them with `stage call`.
- `list_actions` and `run_action` take exactly one of `connectionId`, `taskId` or `projectId`. A project also requires `onConnectionId` and `workspaceId`. `run_action` takes `actionId`, optional `input` and optional `confirmed` (sends `Stage-Action-Confirmed: 1`; set it only after the user agreed to the action's `confirm` text, which an action such as Claude Code's `trust` requires). Both tools use agent policy with or without caller provenance.
- CLI `stage action ls|run` takes `--connection ID`, `--task ID` or `--project ID --on-connection ID --workspace-id ID`. For example, `stage action run --task 42 label --input - --json` reads the input JSON from stdin. Use `--confirm` for a user-only destructive action.
- `read_ref {session}` and `stage show --target-connection ID --target-session ID` accept an opaque scoped ID. A scoped reference path is `/connections/:connectionId/sessions/:id`. `list_tasks {originSession}` uses REST query fields `originConnectionId` and `originSessionId`. A bare session id names no connection: pass the connection with it.
- Journals: `read_journal {taskId?|treeId?, kind?, category?, q?, filterTaskId?, cursor?, limit?}` requires exactly one owner; `filterTaskId` is tree-only. `get_journal_entry {id}` retrieves full text. `append_note {taskId?|treeId?, text, requestId, category?, sourceTaskId?, callerSession?}` records caller session provenance. `get_context` includes `callerTaskId` and current `treeId` and `treeTitle`; refresh it or `get_task` before reading or contributing to a tree.
- CLI: `stage task notes ID [list] [--kind notes|events|all --category C --q Q --limit N --cursor C]`; `stage tree notes ID` adds `--task ID` filtering. Append with `stage task notes ID add --text TEXT [--category C --request-id KEY]`, or `stage tree notes ID add --text TEXT --source-task ID`; `--text -` reads stdin. CLI generates a request key when omitted; supply `--request-id` to retry across invocations. `stage task notes ID get ENTRY_ID` and `stage tree notes ID get ENTRY_ID` retrieve full entries. Task creation uses `--initial-note` / `initialNote`; task edit has no notes field. Schedule `--notes` remains a template.
- A project ID or title supplies planning context. A caller's session and cwd supply context and provenance.
- CLI `stage projects ls --json` lists destination selectors. Task and schedule commands use `--connection ID --workspace-id ID`. Without `--connection` (MCP: no `connectionId`) a task is backlog with no harness and a schedule must be `--paused` ([ADR 0019](adr/0019-tasks-without-a-connection.md)); the caller session's connection is not borrowed. `task edit --no-connection` and `schedule edit --no-connection` (MCP `update_task` and `update_schedule` `connectionId: null`) remove the harness, its workspace and execution config. `--prompt` is optional; `stage task show` prints `no harness yet` for a task with no connection. The `--binding` flag and MCP binding selectors were removed.
- Model: explicit `executionConfig` > the destination connection's pin (`newTaskConfig`), when the workspace offers it > harness default. The pin supplies model and options only; permission and mode are explicit or unset. The removed T3 model arguments (`provider`, `model`, `effort`, `options`, `runtimeMode`, `interactionMode`) fail schema validation.
- `get_task` returns the current tree, session identity, recorded attempts, cached `finalReply`, `usage` (when the harness reports one), available links and accepted snapshots. `get_task {id, brief: true}` (CLI `task show ID --brief`) adds the pickup brief (see `GET /api/tasks/:id`).
- Trees: `create_task` takes `treeId` and `needs` (CLI `task add --tree ID --needs 3,5`), and `runBy` (`stage|agent`) for a standalone task (CLI `--run-by`); `update_task` takes `runBy` for a standalone backlog task (CLI `task edit --run-by`). Review: `create_task` and `update_task` take `review` (`optional|required|inherit`, `inherit` = null; CLI `task add|edit --review R`); `create_tree` and `update_tree` take `review` (`optional|required`; CLI `tree new|edit --review R`); `list_trees` rows carry `review`; `stage task show` prints `review   required` and `stage tree show` `review required` when set. `set_needs {taskId, needs}` (CLI `task needs ID [NEED...]`, none clears). `create_tree {title, runBy?, review?, tasks: [{id, needs?}]}` (CLI `tree new --title T [--run-by stage|agent] [--review optional|required] ID[:NEED,NEED]...`), `get_tree {id, brief?}` (CLI `tree show ID [--brief]`: levels with state, `#id`, title, needs, readiness; with more than one level, a line that a level may run in parallel and a task starts once every need is completed), `list_trees {status?, all?, project?, completedFrom?}` (compact rows `{id, title, runBy, review, tasks, levels, projects, states, completedAt, status}`, `states` = non-zero counts with `blocked`/`ready` split from `backlog` and accepted members in `states.completed`. CLI `tree ls [--status S] [--all] [--project P]` prints `completed N` last), `update_tree {id, title?, runBy?, review?, status?}` (CLI `tree edit [--title T] [--run-by stage|agent] [--review optional|required]`; `status` `done|archived|open`: CLI `tree done ID`, `tree archive ID`, `--undo` reopens), `delete_tree {id}` (only when deletable; CLI `tree rm-tree ID`), `add_to_tree {treeId, taskId, needs?}` (CLI `tree add TREE TASK [--needs ..]`), `remove_from_tree {taskId}` (looks up the task's tree; CLI `tree rm TASK`), `start_tree {id}` (CLI `tree start ID`), `set_tree_target {id, machineId?, harness?, model?, effort?}` (`POST /api/trees/:id/target`: `{updated, unchanged, skipped}`; CLI `tree target ID [--machine ID|LABEL] [--harness KIND] [--model M] [--effort E]`, a label naming one machine, printing each updated, unchanged and skipped member with its field and reason), `dissolve_tree {id}` (detaches every member, drops their needs and archives the tree; `{dissolved, id}`; CLI `tree dissolve ID`).
- `list_tasks {readiness?}` (`ready|blocked`; CLI `task ls --readiness ready|blocked`) filters by readiness.
- Close work: `archive_task {id, archived?}` (default archives; CLI `task archive ID [--undo]`), `list_tasks {finished?}` (`true|all`; CLI `task ls --finished true|all`; rows carry `treeStatus` and `archived`), `delete_task` only for a task that never started and has no recorded work. Outcomes: `close_task {id, reason?, requestId?}` (CLI `task close ID --reason TEXT`: a backlog task; a claimed one reports `closed`), `complete_tree`, `close_tree`, `reopen_tree` (CLI `tree complete|close|reopen ID [--reason TEXT]`), `update_tree {archived}` (CLI `tree archive ID [--undo]`). See "Outcomes".
- `start_task` on a blocked task fails until its needs are completed in Stage.
- Handoff is always on: `create_task` and `update_task` take no `handoff` (schema validation fails; CLI `--handoff` is an unknown flag). `get_task` returns `currentHandoffs`; `stage task show` prints the current attempt's records, plus `tree` and `readiness` lines.
- Launch options (a worktree, its base ref and branch where the harness declares them) go in `executionConfig.options` (CLI `--execution-config`; `list_models` and `models ls --connection ID` list them with `kind`, `label` and `dependsOn`). The pin's options fill in when `executionConfig` names no model. `stage task show` prints `options  worktree=true baseRef=origin/main`.
- Images: `create_task` and `create_schedule` take `attachmentIds` (staged uploads), `imagePaths` (local files; CLI and stdio only, HTTP MCP rejects them) and `images: [{name?, mimeType, data}]` (inline standard base64, any transport). The tool stages `imagePaths` and `images` through `POST /api/uploads` and attaches them after `attachmentIds`. `update_task` and `update_schedule` take the same three fields and send `attachmentIds` as the PATCH's exact set: the given `attachmentIds` (`[]` = none), or the current images when omitted, then the new uploads; images not in the set are deleted. Each image is checked before any upload: `mimeType` one of `image/png`, `image/jpeg`, `image/gif`, `image/webp` and matching the data, 1 byte to 10 MB decoded; at most 8 images in all. `name` defaults to `image.<subtype>`. CLI: `--image FILE` (repeatable) on `task add|edit` and `schedule add|edit`; on edit it adds to the current images.
- `update_task` and `update_schedule` take `executionConfig: null` to clear the stored configuration (the harness defaults); omitted keeps it. CLI: `task edit|schedule edit --execution-config null`.
- List filters: `list_tasks {scheduleId?, from?, to?, completedFrom?}` (REST `schedule`, `from`, `to`, `completedFrom`; CLI `task ls --schedule ID --from D --to D --completed-from D`), `list_trees {completedFrom?}` (CLI `tree ls --completed-from D`), `list_schedules {dueWithin?}` (Go duration; CLI `schedule ls --due-within 24h`) and `list_projects {archived?}` (`false` default, `true`, `all`; CLI `projects ls --archived true|all`). Dates are an ISO date or RFC 3339 datetime; one without a zone is UTC.
- `wait_task` polls `GET /api/tasks/:id` every 3s until the state is in `until` (default `needs_input done failed interrupted cancelled`) or `timeoutSeconds` (default 600, max 3600); CLI `task wait` exits 3 on timeout. On an agent-run task `question` and `messageAfter` also return on the user's answer or a new message (see "Agent questions"; CLI `task wait --question QID | --message-after N`).
- Agent questions: `report_task {state: "needs_input", question, options?, requestId}` asks the user (CLI `task ask ID --question TEXT [--option O]... [--wait]`); `get_task` returns `agentInbox` (questions with answers, the user's messages and the agent's own notes). See "Agent questions".
- Pickup brief: `get_task {id, brief: true}` (CLI `task show ID --brief`) adds the task's pickup brief: its prompt, accepted needs and how to claim it from its current state. `list_tasks` rows of agent-run tasks carry `lastNote` (the latest note's preview); `stage task show` prints `last note`. See "Pickup brief".

`GET /api/notifications/groups` also returns `waitingSessions: [{connectionId, externalSessionId, title, projectTitle, directory, links}]`. These are current external needs-input sessions with no recorded notification up to `latestId`. `directory` is the session's working folder when its harness reports one (null for T3); `links` may hold only a `command` (Claude Code) or nothing (a session answered where it runs). A harness whose attention policy is `silent` (Claude Code) never records events for sessions no task owns, so its waiting sessions appear only here and in the needs-input count. They have no notification ID, timestamp or read state. Resolving input or receiving a real event removes the silent row; a waiting row has no Track action. Startup suppression and delivery preferences remain unchanged.
