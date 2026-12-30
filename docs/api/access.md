# Users and shared access

Part of the [REST API reference](../api.md): read its conventions, enums and shared shapes too. Its section index finds a section named in quotes.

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
`stage serve --multi-user`. See [startup and recovery](../runtime.md#shared-setup-and-owner-recovery)
and the [principal policy](../adr/0009-shared-access.md#principals-and-endpoint-policy).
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
| `POST /api/auth/{setup\|invite\|reset}/inspect` | Exact browser origin and purpose-bound `{token}`. Returns `{email,expiresAt}` without consuming the grant (on a shared server setup and invitations add `teamName` and `role`, [Teams](teams.md#teams)). |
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
the local product socket. [Desktop shared access](../desktop.md#shared-access).

Unauthenticated product clients receive
`401 authentication_required`. Valid credentials with an incompatible
scope receive `403 principal_forbidden`. Pending setup returns
`403 setup_pending`. Shared inbox, push and SSE use the signed-in
account's [notification state](notifications.md#notifications-inbox). Web Push subscription
management requires a browser session.

### Team selection

Teams v1 ([ADR 0033](../adr/0033-teams-v1.md#wire-contract-892)). Every
shared server applies this (#911). Personal mode resolves every request to
its implicit default team, ignores every selector and registers none of
the [team routes](teams.md#teams). The server stores no current team: each client (browser tab, desktop target, CLI target, agent)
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
   Task, tree and schedule routes are scoped ([visibility](shared-work.md#visibility)),
   and so are evidence, starts, automation, live sessions, machines and
   harness setup, projects, groups, inventory, sync, snippets, preferences
   and notifications (`api.RouteTeams` lists each route's class).

A stream or MCP session keeps the team it was admitted with and ends when
that membership ends. MCP tool calls run in the session's team. Background
work runs in its own stored team and as its stored authorizer
([Automation](shared-work.md#automation)), never a client's selection.

**Client compatibility.** Clients older than API v10 are refused by
version ([API v10 changes](changes.md#api-v10-changes)). A v10 client that sends no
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
  ([runtime](../runtime.md#agent-credentials-on-private-sockets)).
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
