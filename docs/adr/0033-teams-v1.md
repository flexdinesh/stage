# ADR 0033: Teams v1

Accepted on 2026-12-13. Stage task #887, the root of tree #233 ("Stage
Teams v1"). This ADR refines [ADR 0009](0009-shared-access.md) (shared
access): one shared installation holds several isolated teams. It narrows
the shared agent reads of [ADR 0021](0021-agent-session-reads.md). In
effect since the cutover (#911): every shared server runs it, and personal
mode runs the same path on an implicit default team. It keeps [ADR 0007](0007-harness-boundary.md) and
[ADR 0008](0008-harness-foundation.md): harnesses own sessions, workspaces,
worktrees, branches and their processes; Stage owns teams, people, grants
and work.

The **Landed in** notes below record each slice as it merged, before the
cutover: "Teams v1 servers only", "legacy servers" and "until cutover"
there describe the split that #911 removed ([Landed in
#911](#cutover-criteria-911)).

## Context

ADR 0009 made a shared installation one trusted workspace: every active
member sees and operates all projects, tasks, trees, schedules, machines and
harness connections, and members manage workers and harness settings.
Hosted and self-hosted installations now need several groups of people on
one server with data they cannot see across groups, private work inside a
group, and execution on machines people own and share deliberately.

## Decision

### Model

- **Installation.** One logical server (`installation_id`, ADR 0009). One
  instance login per person (`users.id`, the account ID). Personal mode is
  implicit: one default team with user 1 as its admin, and no team UI.
- **Team.** A named, isolated data scope inside the installation, with a
  stable positive integer `teamId`. All team data lives in the one shared
  database, with the same contract on SQLite and Postgres.
- **Membership.** An account's explicit, active role in one team: `admin`
  or `member`. An account may belong to any number of teams. Memberships
  are independent: changing one never changes another.
- **Instance role.** The existing `users.role` (`admin` or `member`) is
  the instance role. Instance admins create teams, invite each team's first
  admin and keep ADR 0009 account operations (instance invitations, disable,
  member reset, instance role). **Instance administration alone grants no
  team access.**
- **Team admin.** Manages that team's memberships only: invite, change
  team role, remove. No other powers over work, machines or settings.
- **No additional roles or approval flows.** Neither role grants access to
  private work.

### Data rules (invariants for later slices)

| Area | Rule | Owner |
| --- | --- | --- |
| Projects | Team-wide. Every member sees and edits every project of the team. | #890, #895 |
| Visibility | Tasks, trees and schedules have one visibility: `team` (default) or `private`. Team work is visible to and editable by every member. Private work is visible only to its owner and agents acting for the owner. Team admins and instance admins get no exception. | #890, #896 |
| Trees | A tree has one owner and one visibility. Members inherit them; a task joining a tree takes the tree's owner and visibility. Moving private work into a team tree is an explicit owner edit. | #896 |
| Evidence | Journals, attachments, accepted results, references and dependent handoffs follow the visibility of the work they belong to. Existing evidence bytes stay immutable. | #897 |
| Machines | Every machine has one owner account. A new machine starts private to its owner. The owner shares it with selected members or the whole team. A **machine grant** permits adding connections on it for that team and using all current and future connections of that team on it. | #893, #906 |
| Connections | Owned with their machine. A **connection grant** permits using only that connection. | #893 |
| One device, many teams | A physical device serves several teams through separate worker registrations, harness connections and workspaces per team. Nothing crosses teams through a shared connection or workspace. | #894 |
| Direct start | Needs visible work and an accessible destination (owned, or granted by machine or connection grant). | #898 |
| Agent pickup | An agent may claim visible work without destination access. Private work is claimable only by the owner's agents. | #896, #902 |
| Automation | Start access includes the automation the start sets up (schedules, follow-ups, dependent releases), run under its **authorizer** (the account whose access admitted it). Every fire revalidates the authorizer's current access. An edit to execution fields by an account without destination access pauses that automation until someone with access confirms it. Instruction edits by visible editors stay allowed. | #899 |
| Revocation | Blocks new launches and pauses affected automation. The machine owner chooses whether active runs stop or finish. The machine owner can stop any run on their machine. | #899, #900 |
| Live session | Only the initiator sees and interacts with the live session (activity, requests, queue, messages). | #900 |
| Results | On completion the task audience automatically receives a structured result: summary, selected links, PR and commit. No live session content. | #901 |

**Landed in #896** (Teams v1 servers only, [api/shared-work.md](../api/shared-work.md#visibility),
[storage](../storage.md#visible-work)): task, tree and schedule routes are
converted and read and change work under the request's **work viewer**
(team, account, agent generation). One lookup, `Store.VisibleWork` (and
`db.VisibleWork` inside a transaction), answers whether the viewer sees one
task, tree or schedule, rechecking membership in the acting transaction;
#897 and #898 reuse it. Hidden and wrong-team IDs read as absent (`404`)
everywhere: direct reads, lists, counts, pages, search, ready work,
claims, reports (replays included), tree and need edits, archive, reopen,
duplicate, delete and project activity. Visibility is chosen at creation
only (`visibility`: `team` default, `private` for a person or the person's
agent); a task joining a tree or needing tree work inherits its scope, and
mixing scopes in one tree is `409` with nothing written. Duplicates and
schedule spawns copy their source's scope. A machine agent sees Team work
only. Starts, run control (discard run, tree targets), journals, sessions
and actions keep the default-team boundary until #897, #898 and #900, behind
the same visibility guard. Legacy servers bind no viewer and reject
`visibility` as an unknown field.

**Landed in #897** (Teams v1 servers only, [api/shared-work.md](../api/shared-work.md#evidence-and-references),
[storage](../storage.md#scoped-evidence)): journals, images, accepted
results, handoffs and references follow their parent's visibility through
one scoped reader (`db.OpenEvidence`, `Store.ScopedEvidence`, the path
#901 publishes through) and one output projection (`db.ProjectResult`, no
session content). Journal, upload, attachment and reference routes are
converted. Staged uploads belong to their uploader in their team; legacy
unattributed uploads are closed until swept. Links carry their team as
`/t/<team id>/`; a mismatched or stale qualifier is `404`, a malformed one
`400`. On Teams, session references resolve to a visible owning task only.
A conflicting fan-in fails before a prompt is composed. Teams dependents
receive projected handoffs. Legacy servers are unchanged.

**Landed in #901** (Teams v1 servers only, [api/shared-work.md](../api/shared-work.md#published-results),
[execution](../execution.md#published-results),
[storage](../storage.md#published-results)): a done report, or a
declared harness's observation result, publishes the work's shareable
result (summary, links, PR, commit) through one sanitizing publisher into
`task_publications`, apart from acceptance. Task responses carry it as
`result` for the whole audience; each acceptance pins the publication it
saw, and `db.SharedResult` is the one projection for histories, previews,
handoffs, briefs and downstream prompts (#902, #903, #908 consume it).
Pending review results are visible without releasing dependents.
Projected handoffs and briefs no longer carry the branch or the reporter
(a change from #897). Teams handoffs are rebuilt from frozen inputs;
stored text and snapshots stay. Legacy servers write and show nothing new.

**Landed in #902** (Teams v1 servers only, [api/access.md](../api/access.md#team-selection),
[runtime](../runtime.md#agent-credentials-on-private-sockets),
[storage](../storage.md#agent-run-tasks)): the CLI selects a team per
invocation (`--team`, else `STAGE_TEAM_ID`; people check it once with
`GET /api/teams/{teamId}`, agents use their credential's binding and
refuse a different one). `stage auth teams [accept]` lists memberships and
accepts an invitation for the signed-in account. Agent credential files
carry `userId` and `teamId`; `auth agent rotate|revoke --team` issue and
revoke per team, and a running process pins installation, account, team
and address while reloading same-scope rotations. No harness declares a
private channel for per-run delegation, so an agent acting as a person
uses that person's explicit team-bound credential, now also on the
owner-private agent socket and a worker's private gateway socket
(`Stage-Agent-Credential`, beside the machine proof, its team equal to the
registration's). Without one, private sockets keep machine-only Team-work
pickup (no starts, private work or live reads). Claims record the verified
account and team (`agent_claims.account_user_id`, `team_id`), and claim
ownership and claimant checks require that account whatever the session
hints; conflicts redact another account's holder. Deviation:
`/api/agent-setup` fields are unchanged (no wire change before cutover);
the guidance moved to the agent guide, the skill and the docs.

### Authorization context

Every scoped decision takes exactly three IDs: `installationId`, `teamId`,
`accountId`. Authorization reads current memberships, visibility, ownership
and grants inside the transaction that acts.

**Actor is separate from authorization.** The admitted principal
(`principal.Actor`) says who acts; it never carries team permissions.
`createdBy`, `actor`, `cause`, `sourceMachineId` and caller-session hints
stay attribution only (ADR 0009, [work attribution](../api/access.md#work-attribution)).
Team scope comes from the selected `teamId`, checked against the account's
membership, and from the work's own team for agent and background work.

Credentials, jobs and streams are pinned when admitted. A browser tab
switching teams never changes another tab's selection, an open stream, a
CLI or agent credential, or a launched job. A launched job carries its
task's team and authorizer, not the launcher's current selection.

### Policy (#889)

`server/internal/principal/teams.go` states these rules as one pure, typed
policy over facts the caller loads in the acting transaction. It imports no
storage and changes no handler; production has used it since #911.
#891 supplies current account and membership facts, #892 resolves the
selected team per request, #893 loads registrations, connections and
grants.

- **Inputs.** Distinct ID types (installation, team, account, machine
  registration, connection) and closed values (instance role, team role,
  membership status, account status, visibility, audience, internal
  operation), each with an invalid zero value. Zero IDs, unknown values,
  facts from another installation, account, team or parent connection, a
  disabled account (stale credentials) and a removed membership (stale
  selection) deny.
- **Scopes.** `HumanScope` (browser or CLI credential), `AgentScope`
  (delegation proved only by the verified credential's account),
  `AutomationScope` (a named team operation under its authorizer's current
  account and membership), `MachineScope` (its own registration only).
  `InstanceAuthority` is a separate type for team creation and first-admin
  invitations; it is never a team scope.
- **Decisions.** `CanViewWork` is the one visibility rule for seeing,
  editing, agent pickup and results, with tree inheritance, and never reads
  destination access. `CanUseDestination` (owner, machine grant or that
  connection's grant), `CanManageConnections` (owner or machine grant: add,
  configure, list siblings), `CanShareMachine` (owner in person),
  `CanStart` (visibility plus destination, the same for direct starts and
  every automation fire), `EditWork` (pauses automation on an execution
  edit without destination access, keeping the edit), `CanReadLive`,
  `CanInteractLive`, `CanStopRun`, `CanActForRegistration`,
  `CanManageMembers`, `CanChangeMembership`, `CanCreateTeam`,
  `CanInviteFirstAdmin`. `CreationVisibility` defaults new work to `team`;
  a stored empty or unknown visibility denies.
- **Decided with the policy.** The initiator reads and interacts with a live
  session; agents the initiator delegated read it, never interact; other
  agents and automation do not read it. The initiator or the registration's
  owner (as an active member of its team), in person or through their
  agents, stops a run; the owner's stop discloses nothing. An agent starts
  work with its delegator's destination rights but never reshares or
  manages members. Worker-gateway agents carry no account, so they have no
  delegation under Teams; #902 lets a person's team-bound agent credential
  travel through the private gateway beside the machine proof instead.

### Resource access (#893)

**Landed in #893** (Teams v1 shared servers only,
[api/teams.md](../api/teams.md#machine-and-connection-sharing),
[storage](../storage.md#team-scopes)):

- **Service.** `internal/auth` evaluates current memberships,
  registrations, connections and grants in one transaction with the policy
  above.
  - `Inventory`, `MachineAccess` and `ConnectionAccess` return effective use,
    add-connections and share flags with grant sources, for #895, #898 and
    #906.
  - `ListGrants`, `PutGrant` (idempotent), `RevokeGrant` and
    `GrantRecipients` admit the owner in person.
  - `RevokeGrant` returns an `AccessLoss` with the members who actually lost
    use, per connection, and the affected active runs (initiator lost use or
    unknown).
  - Without a disposition while runs are affected, it refuses and changes
    nothing. #900 carries out the stop or finish choice (landed below).
- **Membership removal.** `RemoveMember` deletes the member's direct grants
  in its commit and returns their `AccessLoss`. It is never blocked by runs.
- **Routes.** Grant routes are converted, like the work routes (#896).
  Existing machine, harness and connection routes stay unconverted but
  filter by access:
  - owner only: rename, remove and update;
  - owner or machine grant: setup and configuration;
  - use: capabilities and workspaces;
  - connection-only recipients see a minimal machine;
  - worker-gateway machine agents see their own registration only.
- **Registrations.** `SetRegistration` gives a registration a verified owner
  and drops its legacy grant. #894 calls it at join.

### Worker registrations (#894)

**Landed in #894** (Teams v1 shared servers only,
[api/teams.md](../api/teams.md#worker-registrations),
[runtime](../runtime.md#one-device-several-teams)):

- **Device, registration, identity, connection stay distinct.** A pairing
  code or enrollment key is bound to its team and issuer. Join rechecks the
  issuer's membership and a re-pairing target's ownership in the redeeming
  transaction, then registers the machine in that team owned by the issuer.
  Host fingerprints match only within the team
  (`machine_registrations.identity_key`); `machines.fingerprint` stays the
  legacy global index and is not written by Teams joins. A removed
  registration is restored only for its owner; a match elsewhere is never
  revealed, transferred or revived.
- **One device, many teams** is supported as one OS account per team; two
  Stage rows never isolate processes sharing an OS user.
- **Machine agents** resolve their registration's team (#892's default-team
  interim is gone) and name only their own connections' sessions. Ready
  snapshots drop other machines' connections; setup writes from a replaced
  attachment are refused. Moved-instance detection pairs only registrations
  with the same team and owner. #898 dispatches by connection ID, whose
  registration and team never change on re-pairing; #902 gets the verified
  registration context.
- **Setup authority.** Machine grantees add a declared connection only
  while none of that kind is configured; replacing, disconnecting,
  destructive actions, forgetting and removal need the owner, rechecked
  under the setup lock.
- **Routes.** Machine, pairing, enrollment key, harness setup and
  connection setup routes are converted (workspaces by #895; capabilities
  and resolution by #898).

### Team catalog (#895)

**Landed in #895** (Teams v1 servers only,
[api/teams.md](../api/teams.md#team-catalog), [storage](../storage.md#team-catalog),
[discovery](../discovery.md#teams)): project, group, inventory, sync,
snippet and preference routes are converted. Identity resolution runs per
team, so one repo on two machines of a team is one group and identical
evidence in two teams stays separate; background refreshes use the
connection's stored team. A request binds a connection use evaluator
(account access, or a worker machine agent's own registration); members
see manual and used projects plus groups with a usable workspace, trimmed
to usable rows, and hidden or wrong-team IDs read as `404`. Group edit
previews bind team and caller and recheck on confirm. Snippets and the
default connection live in the team settings tables (legacy rows write
through); notification filters stay global until #911. #898 and #906
resolve launch destinations with `Store.ResolveTeamDestination` and list
usable connections with `Store.TeamConnectionUse`.

### Direct start (#898)

**Landed in #898** (Teams v1 servers only, [api/shared-work.md](../api/shared-work.md#starts),
[execution](../execution.md#start-authorization),
[storage](../storage.md#start-authorization)): every launch path (task and
tree start, create and start, restart, retries, CLI, HTTP, MCP) needs
visible work and the caller's use of the pinned connection (owner, machine
grant or connection grant), checked in the claim transaction; refusal is
`403 destination_unavailable` with nothing written. The claim pins team,
initiator and kind to the attempt (migration 0086 adds `team_id`); each
adapter checkpoint rechecks that identity, serialized with revocations, so
access lost before dispatch returns the task to backlog and after dispatch
leaves recovery observe-only. Task responses carry `startEligibility`.
Capabilities and resolve are converted. Tree target and discard run stay
unconverted for #900. #899 and #900 read `Attempt.Identity` and reuse
`Store.AuthorizeAttempt` with `auth.Service.StartAccess`.

**Landed in #899** ([api/shared-work.md](../api/shared-work.md#automation),
[execution](../execution.md#automation-authorization),
[storage](../storage.md#automation-authorization)): schedules run by
Stage, unlaunched spawns and tree members with needs store an authorizer,
the last editor with Start to change their launch inputs. Fires, claims,
dispatch and recovery check the authorizer (attempt kind `automation`).
An execution edit without Start keeps the edit and pauses
(`confirmation_required`); the authorizer losing access pauses
(`access_lost`). `POST .../resume-automation` with `expectedRevision`
resumes. Run now needs the requester's Start. Deviations: rows from
before Teams have no authorizer and wait for resume
(`authorization_required`), never inferred from the creator; member
removal, grant revocation and account disable pause at once, other access
loss (machine removal, connection retire, visibility) at the next fire or
claim; journal notes are not launch inputs; a spawn whose unattended
launch was refused after its claim returns to backlog and waits for a
person.

### Live sessions and run stop (#900)

**Landed in #900** (Teams v1 shared servers only, [api/shared-work.md](../api/shared-work.md#live-sessions),
[execution](../execution.md#live-session-access),
[storage](../storage.md#live-session-access)): live session reads and
writes (activity, requests, queue, messages, approvals, links, session
context, session actions, link repair, rename) go through
`principal.CanReadLive`, `CanInteractLive` and `CanStopRun` on the
attempt's pinned initiator (or a verified unattended authorizer) before
any adapter call; hidden and absent sessions are one `404
session_unavailable`. Task, tree, ref, completion preview, CLI and MCP
responses keep progress and omit live session content for everyone else;
session-private notifications reach only the initiator. The machine owner
lists runs (`GET /api/machines/{id}/runs`, opaque handles) and stops any
(`POST .../runs/{handle}/stop`); stops are persisted (migration 0087) and
report pending, acknowledged, unsupported, failed or stopped honestly. A
revocation's `disposition` needs the current `impactRevision` (`GET
.../grants/{grantId}/impact`, for #908) and is recorded on the affected
attempts in its commit. Deviations: the disposition keeps #893's
`disposition` field (no `activeRuns`); membership removal records no
disposition (the owner can still stop); worker-gateway machine agents
read no live session until #902; non-session inbox isolation stays #903's.

### Inbox, push and badges (#903)

**Landed in #903** (Teams v1 shared servers only, [api/notifications.md](../api/notifications.md#team-delivery-903),
[storage](../storage.md#notification-receipts)): the notifier records each
entry with its subject's team, visibility and owner (`notification_scopes`)
and team receipts for active members that see it, in one transaction; an
entry without a resolvable scope gets none. Inbox, groups, counts, tags,
read actions, badge and stream replay read the request's team as its
account sees it now; receipts stay per account, filters global. Session
details and the `/session` page follow live read rights. Stream IDs are
opaque cursors bound to installation, account, team and membership
generation (a foreign one resets, numeric ones stay accepted); the stream
ends with `team-ended` on removal. A browser's push subscription binds to
one team (`push_subscription_teams`); enabling it in another team moves it
and rotates the binding, and fan-out and redemption recheck the device's
team, membership, visibility and receipt. Payloads carry `teamId` and a
`/t/` URL; the service worker and the web host keep alerts, badges and
clicks in that team. Deviations: no migration (0084's tables suffice);
notification filters stay per account, not per team. Desktop native
alerts adopt the cursor contract in #909 (below).

### Desktop sessions (#909)

The desktop keeps one native credential per saved server and, for a
Teams sign-in, the team its page last selected and verified (installation,
account, membership), stored apart from the credential and bound to that
sign-in. The page selects through a typed host call that names the target
and account generation it belongs to and returns a view generation; the
bridge forwards scoped routes only for the current view and its team, and
a new view ends the old one's requests, streams and attachment windows.
Native streams follow the saved team with `teamId` and opaque cursors;
`team-ended` or a membership 403 ends that team, not the sign-in. Clicks
and `stage://t/<team>/` links recheck before opening and never dial a
host from the link. Personal desktop and pre-Teams servers never select.
[desktop.md](../desktop.md#teams-v1)

### Wire contract (#892)

One explicit contract for browser, desktop, CLI, MCP and agents.

| Surface | Selector |
| --- | --- |
| Scoped REST and HTTP MCP | Header `Stage-Team-Id: <positive integer>`. |
| Native streams explicitly listed as permitted (`GET /api/projects/{id}/events`, `GET /api/notifications/stream`) and attachment GETs (`GET /api/attachments/{id}`) | Query `teamId=<positive integer>`, because native `EventSource`, `<img>` and download requests cannot set headers. Other routes ignore the query. |
| Account and bootstrap routes (`/api/auth/*`, `/api/me`, `/api/account*`, health, version, access status, worker routes) | Independent of selection. They neither require nor honor a team. |
| `GET /api/teams/{teamId}` | Checks a selection (membership, team role, name) without changing any session or other tab. |
| CLI | Same header, from a client-local selection (flag or saved per target), never server-side state. |

Resolution:

1. A credential that is missing, invalid, expired or revoked: `401
   authentication_required`, as today.
2. A selector that is present but not a positive integer: `400
   invalid_team`.
3. No selector: personal mode resolves to the implicit team; an account
   with exactly one active membership resolves to it (sole-team
   compatibility for clients that predate the header), unless the account
   has ever been removed from a team (#892: the remaining team is never
   chosen after a revocation). An account with two or more, or with a
   removal: `400 team_required`. An account with none: `403 team_forbidden`.
4. A selector naming a team the account is not an active member of, an
   unknown team or a team the account has left (stale): `403
   team_forbidden`, with no team name, existence or membership metadata.
5. A valid team but a resource outside it or private to someone else: the
   same `403` or `404` the route already returns for absent resources,
   with no private metadata.

Selection is client-local: the server stores no "current team". Each client
keeps its own; ambiguous or stale selections are refused, never guessed.

**Landed in #892** (Teams v1 servers only, [api/access.md](../api/access.md#team-selection),
[runtime](../runtime.md#team-request-scope)): every authorized route
declares an audience and a team class (none, path, header, header or
query); unclassified routes deny. Product routes stay unconverted until
their slice: they admit only the default team, so a valid member of
another team gets `403 team_forbidden`. A malformed, repeated or
disagreeing selector (header, query, path) is `400 invalid_team`. The
verified team is immutable per request and reused by MCP tool calls,
nested dispatch and the agent gateway; streams and MCP recheck membership
every second without idle renewal. Agent credentials are issued per team
(`POST /api/account/agent-credential` with an optional body `teamId`,
since account routes ignore the header) and bound to the membership
generation; unbound agent credentials get `403` on scoped routes. Machine
agents derive the default team from their registration until #894.
Full health is limited to default-team members. Team and membership
routes: `/api/teams`, `/api/teams/{teamId}` (members, invitations),
`/api/admin/teams` (first-admin invitations) and
`POST /api/auth/invite/accept`. CLI selection is #902's.

**Landed in #904** (shared app, [api/access.md](../api/access.md#team-selection)): the
app enables Teams only when `/api/me` reports `instanceAdmin`, so production
clients are unchanged until cutover. Selection is per tab, in the URL
(`/t/{teamId}/...`, one router per team) with a per-device startup hint
verified before use and cleared on sign-out. Each entered team gets its own
session (query client, transport bound to the verified team, streams,
private preferences); switching retires it locally, never another tab, a
stream elsewhere or host push state. Links to a team the account is not in
are refused without reading it; another member team reached inside a tab
asks first. `useActiveTeam()` is the boundary later screens (#905-#908)
scope by.

### First boot and state transitions

These extend the `access_mode` transitions in ADR 0009 around
`db.ConfigureAccessTx`, `db.ClaimInstallationTx`, `auth.Service.Start` and
`auth.Service.ClaimSetup`.

| State | Teams v1 behavior |
| --- | --- |
| `personal` | User 1 is the only account and admin of one implicit default team. Personal desktop and personal servers hide teams: no switcher, no selector needed, no team UI. |
| `personal` to `setup_pending` | Unchanged and atomic: explicit opt-in persists pending and issues one private single-use setup grant in the same commit. |
| `setup_pending` | Unchanged: product and gateway work closed, health and setup open. |
| `setup_pending` to `claimed` | The claim consumes the grant and updates user 1 in place, as today, and in the same transaction makes user 1 instance admin and admin of the default team. |
| `claimed` | Sticky. An explicit false still fails startup. There is no path back to personal and no team-less shared mode. |

The default team is created once per installation (#888) and is the scope
every pre-Teams record migrates into. Its display name is presentation, not
identity.

### Invitations and membership (#891, #905)

- Team creation and first-admin invitation (instance admin) are separate
  from membership management (team admin).
- An invitation is bound to one team and one team role. Accepting it adds
  or updates only that membership; other memberships are untouched.
- Acceptance is explicit and requires the authenticated account whose
  identity matches the invitation, plus the invitation proof (the
  single-use secret). For an address with no account, redemption creates
  the account and the membership together (ADR 0009 invite form).
- For existing accounts the invitation is delivered privately and bound to
  that user; acceptance needs the matching signed-in identity. Stage never
  infers verified mailbox ownership from an address or from possession of
  an invite.
- An instance admin may invite themselves as a team's first admin. The
  explicit acceptance makes them a member like anyone else, and it is
  audited.
- Removing or demoting a team's last active admin is refused,
  transactionally, as with the instance's last admin.
- Recovery keeps the ADR 0009 local owner boundary: `stage owner
  reissue-setup` and `stage owner recover-admin` over `owner/control.sock`.
  A new operator command to recover an unreachable team admin is a separate
  proposal outside this rollout.
- **Landed in #891** (`internal/auth`, Teams v1 servers only): `ListMyTeams`,
  `ResolveMembership`, `ListTeams`, `CreateTeam`, `InviteFirstAdmin`,
  `ListTeamInvites`, `InviteMember`, `ReplaceTeamInvite`, `RevokeTeamInvite`,
  `InspectTeamInvite`, `AcceptTeamInvite`, `RedeemTeamInvite`, `ListMembers`,
  `SetMemberRole` and `RemoveMember` take the verified `auth.Actor` (account
  and audience) and explicit IDs. Decisions taken there: a team is
  activated by its first membership, after which its first-admin invitation
  stays closed; an invitation to a known address is pinned to that account
  ID, and issuance looks the same either way; acceptance needs a person's
  current credential rechecked in the accepting transaction, never a
  password prompt; the issuer's authority is rechecked at acceptance (a
  legacy instance invitation counts as the default team's Member invitation
  from an instance admin); a global disable refuses a team's last active
  admin, so an instance admin cannot disable a sole team admin until the
  team has another; team audit rows record the team (migration 0083).
- **Landed in #905** (shared app, [api/teams.md](../api/teams.md#teams)): Manage team
  (`/team/people`, `/team/invitations`) for the active team's admins and
  Instance Admin (`/admin`: Teams, People, Invitations) for instance
  admins, each guarded before any read and otherwise Access unavailable.
  Decisions taken there: setup inspect names the default team on a Teams
  server so the claimant sees what they will administer; the invitation
  secret is held above the per-team routers so inline sign-in keeps it;
  existing accounts accept explicitly after signing in as the invited
  address, and a different signed-in account signs out first; a sole
  active Team Admin's demote and remove controls are hidden, and the
  server's `last_team_admin` answer refreshes the rows; account reset and
  disable stay instance-only.

### Migration order and backfill ownership

Paired forward-only SQLite and Postgres migrations, expand then contract,
same versions on both engines ([storage](../storage.md)). Numbers are
taken at merge time above the freshly fetched head.

| Task | Migrations and backfill |
| --- | --- |
| #888 | One default team per installation; stable account IDs (`users.id` unchanged); memberships with team role and status; every existing account becomes an active default-team member; existing admins become instance admin and default-team admin; scoped invitations (team and role) beside existing instance invitations. Landed as 0080 `teams` and Go backfill 0081 `default_team`: the instance role stays `users.role` (no separate instance admin table); a disabled account keeps its membership row and holds no authority through its account status; a one-time reconciliation (`Store.ReconcileTeams`) ran at Teams startup, replaced at #911 by migration 0088 ([storage](../storage.md#teams)). |
| #890 | Team ownership on projects, tasks, trees, schedules and their evidence, backfilled to the default team; visibility backfilled to `team`; existing evidence preserved byte for byte; machines without an owner assigned to the initial admin (user 1) with a team grant that preserves every member's prior access. Landed as 0084 `team_scopes` and Go backfill 0085 `team_scopes`: scope side tables keyed by legacy IDs; legacy creators write the default scope in their transaction; rows legacy paths link or add without a scope (needs, handoffs, catalog evidence, notifications, a task joining a tree) reached it through the repeatable `Store.ReconcileTeamScopes`, which reported what it could not scope; #911 removed it, and migration 0088 runs the mapping once ([storage](../storage.md#team-scopes)). |
| #911 | Final reconciliation of rows written by older paths, and refusal by older binaries of the post-Teams schema. Landed as Go migration 0088 `teams_cutover` (no `.sql` file): in the migration transaction it maps the default team and team scopes once, stamps `installation_teams.reconciled_at`, and stops on rows it cannot scope ([storage](../storage.md#teams-cutover)). Older binaries refuse schema 88. |

Both #888 and #890 tolerated intermediate legacy writes: rows created by
the legacy paths after their migration, before cutover, got the default
team and `team` visibility (by column defaults or the write path), never a
null scope, and every production path kept working on the expanded schema
until #911. Migration 0088 maps what they wrote.

### Vocabulary for parallel slices

#888 (storage) and #889 (policy) share these names from this ADR, not each
other's new Go types: `installationId`, `teamId`, `accountId`,
`instance role` (`admin`, `member`), `team role` (`admin`, `member`),
`membership status` (`active`, `removed`), `visibility` (`team`,
`private`), `owner`, `authorizer`, `machine grant`, `connection grant`,
`grantee` (an account or the whole team), `default team`. #889 states its
policy over plain values in these terms; #891 composes both once they are
on main.

### Two-team acceptance matrix (#889, #910)

Teams **Red** and **Blue**. **Bob** is a member of both. **Alice** is a Red
member who owns machine **M** and a private Red tree **P**. **Charlie** is a
Red member only. **Nora** is an account in no team. **Ivan** is instance admin
and in no team.

| Action | Alice | Bob (Red, Blue) | Charlie (Red) | Nora | Ivan |
| --- | --- | --- | --- | --- | --- |
| See and edit Red team work | yes | yes, with `Stage-Team-Id` Red | yes | 403 | 403 |
| See Blue team work | 403 | yes, with Blue | 403 | 403 | 403 |
| No selector on scoped route | Red (sole team, never removed from one) | 400 `team_required` | Red (sole team, never removed from one) | 403 | 403 |
| See or claim private tree P | yes, and her agents | 403 or absent | 403 or absent | 403 | 403 |
| Start Red task on M, no grant | yes (owner) | 403 destination | 403 destination | 403 | 403 |
| Start Red task on M after Alice grants Bob M for Red | yes | yes, any current or future Red connection on M | 403 | 403 | 403 |
| Use M for Blue work | only through a separate Blue registration and connection | not through Red grant | 403 | 403 | 403 |
| Agent claims visible Red task without destination | yes | yes | yes | 403 | 403 |
| See or steer Bob's live session | no; can stop it on M | yes (initiator) | no | no | no |
| Receive Bob's structured result | yes | yes | yes | no | no |
| Manage Red memberships | if Red admin | if Red admin | if Red admin | no | no |
| Create team, invite first admin | no | no | no | no | yes |
| Remove Red's last admin | refused | refused | refused | refused | refused |

**Landed in #910** ([teams-acceptance.md](../teams-acceptance.md)): the
matrix above runs end to end with this cast. `TestTeamsIsolation` covers
REST, SSE and push, with adapter call counts. `TestTeamsMatrixAcrossTransports`
covers REST, CLI, both MCP transports and native SSE through the real
process, on SQLite and Postgres. `TestTeamsUpgrade*` upgrades populated
personal, setup-pending and shared databases from 0079 on both engines.
Production controls pinned `serve.Run` to legacy behavior (inverted at
#911 into production-default controls). The only defect
found were `ReconcileTeams` reporting success alongside a rolled-back
error, and the phone task row cutting off its `private` mark; both are
fixed. Nora and Ivan reach "no team" by removal, so they have
a removal on record; their cells are unchanged. The listed platform gaps
are #911's to close or accept.

### Preserved contracts

Personal startup on the private socket, exact browser origin checks,
credential audiences and target binding, local owner recovery, the ADR 0009
transport policy (401 and 403 semantics, worker routes, gateways) and the
Stage and harness boundary stay as they are. Teams add a scope check
after admission; they never widen what a principal kind may do.

### Supersession at cutover

Since #911:

- ADR 0009's single trusted workspace and global member powers (all active
  members operate all work, pair and manage workers, configure harness
  connections) are replaced by the team, visibility and grant rules here.
- ADR 0021's agent reads (`list_requests`, `get_session_activity`,
  `queued_messages` on any task's session) narrow to sessions of work the
  agent's account can see, and live session reads to the initiator's
  agents.

### Rollout boundary (removed at #911)

Until #911, `server/internal/rollout.Teams` was the per-server selection.
Its zero value was legacy. `serve.Run` always selected legacy; a private
`serve.run` took the selection, which only external serve tests reached
through `serve.RunTeams` in `export_test.go`. A boundary test rejected any
non-test caller of `rollout.EnableTeams`. The selection flowed by
composition (`api.Deps.Teams`, `engine.Options.Teams`) so slices gated
handlers and background work on it. There was no global state, environment
variable, flag, public setting, route or schema inference, and no public
toggle enabled incomplete isolation. #911 deleted the package, the
boundary test, the `run`/`RunTeams` split and every legacy arm: `serve.Run`
is the only path.

### API compatibility

- Before cutover there was no wire change: legacy paths ignored the
  selector.
- At cutover the API version became 10 and the worker channel protocol 4
  ([API v10 changes](../api/changes.md#api-v10-changes)), so older clients and
  workers are refused by version and upgrade together with the server. A
  v10 client that sends no selector keeps working where the scope is
  unambiguous (personal, or an account with one team and no removals);
  multi-team accounts need the selector and get `400 team_required`
  instead of another team's data.
- New fields (team, visibility, owner, grants) are additive in responses.

### Cutover criteria (#911)

- Every slice through #909 merged with its gates on `rollout.Teams`.
- #910 passes the matrix above end to end over REST, CLI, both MCP
  transports, SSE, attachments, push and both agent gateways, on SQLite and
  Postgres, including an upgrade from a populated pre-Teams personal and
  shared database.
- Reconciliation and older-binary refusal shipped.
- Personal desktop shows no team UI and boots unchanged.
- Then `serve.Run` selects Teams, the boundary test and legacy branches are
  removed, and operator and migration guides are published.

**Landed in #911.** Production runs Teams v1 on every shared server:
`internal/rollout` is deleted and `serve.Run` is the only path. The
public site covers setup in
[Self-hosting](https://stage.hoplabs.dev/docs/guides/self-hosting#enable-shared-access);
[runtime.md](../runtime.md#shared-setup-and-owner-recovery) covers owner
recovery, and upgrades are below.
Deviations and decisions:

- **Personal mode follows the Teams path.** It runs on its implicit default
  team (user 1 its admin) through the same handlers and storage. The app
  hides only team UX there (switcher, team names, visibility controls and
  private marks, sharing). Personal handoffs and briefs are the projected
  structured result (no branch, reply, reporter or session link), task
  responses carry `result`, `visibility` and `startEligibility`, and a
  session reference no task owns is `404`, as on a shared server.
- **API v10 and worker channel protocol 4** (accepted range 4 to 4), so
  pre-Teams CLIs, stdio MCP, desktops and workers are refused (Needs update)
  instead of meeting a changed contract.
- **Reconciliation is migration 0088.** A Go step in the migration
  transaction replaces the startup `ReconcileTeams`; `Store.ReconcileTeams`
  and `Store.ReconcileTeamScopes` are removed. It aborts the migration
  (schema stays 87, startup exits 78) when any quarantine check except
  legacy staged uploads is non-zero, naming categories and counts only.
- **Scope links and need scopes are written on every write**, background
  work included (`linkTask`, `scopeEdges`): nothing reconciles after the
  cutover.
- **Tree rows mark private work** on laptop and phone, closing the #910 UI
  gap.
- **Notification filters stay per account**, across teams.
- **Already shared servers** become Teams servers at upgrade, with no
  opt-in: every account is a default team member (admins its admins),
  migrated machines keep their legacy team-wide grant, live sessions of
  runs from before the cutover (no initiator) stay hidden, and Stage-run
  schedules from before Teams wait for a resume (`authorization_required`).
- **Opting in after the cutover.** An installation that turns on shared
  access later keeps its personal history in the default team, but runs
  launched in personal mode have no initiator, so their live sessions are
  hidden, and notifications recorded in personal mode are not in the team
  inbox.

[teams-acceptance.md](../teams-acceptance.md#911-verification) records the
verification.

## Considered and dropped

- **A server-side current team per session.** Tab switches would change
  other tabs, streams and jobs. Client-local selection keeps each request
  explicit.
- **Path-scoped routes (`/api/teams/{id}/...`).** Doubles every route and
  breaks existing clients at once; a header keeps routes stable.
- **Team admins with work or settings powers.** Out of scope; no new roles.
- **An environment variable or flag for early access.** It would expose
  incomplete isolation.

## Consequences and risks

- Until #911 every slice threaded the rollout selection and kept legacy
  behavior byte for byte.
- Sole-team inference is a compatibility convenience; an account joining a
  second team, or removed from one, turns old clients' requests into
  `400 team_required`.
- The matrix is the acceptance contract; slices that change a cell must
  update this ADR.
