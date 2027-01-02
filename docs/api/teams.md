# Teams and sharing

Part of the [REST API reference](../api.md): read its conventions, enums and shared shapes too. Its section index finds a section named in quotes.

## Teams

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
takes an optional `{teamId}` (without it, the sole-team rule in [team selection](access.md#team-selection)) and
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

## Machine and connection sharing

Shared servers only (#893, [ADR 0033](../adr/0033-teams-v1.md)):
personal mode has no sharing routes (`404`) and no `access` fields. Every machine registration has one owner and starts
private to it. Migrated machines keep their legacy team-wide grant, so
every default team member keeps prior access until the owner revokes it.

- A **machine grant** (to a member or the whole team) permits using every
  current and future connection of the registration, listing its
  connections, harness setup and adding connections.
  It also permits [running commands](../reference/exec.md#who-may-call-it)
  there, as the machine's user or, with that user's password, as root.
- A **connection grant** permits using that connection only: no machine
  grant, no siblings, no configuration, no resharing.
- Team admin and instance admin roles confer nothing here.
- Access is read from current grants on every request, never from cached
  defaults, and never depends on whether a machine is online.

Sharing routes take the team from the verified request scope
(`Stage-Team-Id`, [team selection](access.md#team-selection)). Any team member may
call them: a registration of another team is `404`. They admit only
people, the owner in person; an agent credential gets
`403 principal_forbidden`, a worker gateway `403 gateway_forbidden`.

| Request | Result |
| --- | --- |
| `GET /api/machines/{id}/grants`, `GET /api/connections/{id}/grants` | `{resource: {kind, id}, grants: [Grant]}`, by ID. A machine's grants never include its connections' grants. |
| `PUT /api/machines/{id}/grants`, `PUT /api/connections/{id}/grants` | `{subject: {"kind": "team"}}` or `{subject: {"kind": "member", "userId": N}}`. `201 Grant` when added, `200 Grant` when an identical grant exists. The member must be another active member of the registration's team; a connection must be active (`409 connection_retired`). |
| `GET /api/machines/{id}/grants/{grantId}/impact`, `GET /api/connections/{id}/grants/{grantId}/impact` | What revoking would do now (#900): `{impactRevision, affectedRuns, runs: [{handle, connectionId}], accessLoss}`. Runs are opaque [run handles](shared-work.md#machine-runs), never their work. Changes no grant. |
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
pending [run stop](shared-work.md#machine-runs), which fences new interaction (`409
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
and `capabilities` and `resolve` ([starts](shared-work.md#starts), #898):

- `GET /api/machines` and `GET /api/machines/{id}` list only machines the
  caller owns or holds a grant on, each with
  `access: {use, addConnections, share, sources}`. A machine reached only
  through connection grants appears minimally as `{id, label, color,
  icon, formFactor, kind, online, status, load, connections, access}`, with
  only the granted connections and only `level` in `load`. This view includes the effective color, icon and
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
    /api/machines/{id}/update` and `/skill`, every
    `/api/machines/{id}/instructions` and `/skills` route
    ([instructions](instructions.md), [skills](skills.md)), `DELETE /api/connections/{id}` (forget or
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

**Shared app (#906).** Machines and project workspace rows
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
[machine runs](shared-work.md#machine-runs) and stops them by handle without reading the
session or the task; work the owner cannot see reads "Private run".

## Worker registrations

Shared servers only (#894, [ADR 0033](../adr/0033-teams-v1.md) "One
device, many teams"). Personal mode pairs and joins as in
[Machines](machines.md#machines). Keep four things distinct: the physical **device**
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
  registrations; see [runtime](../runtime.md#one-device-several-teams) for the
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
  upgraded ([API v10 changes](changes.md#api-v10-changes)); its token still names one
  registration, so scope is unambiguous after the update. A host that should join another team needs a separate worker
  (see runtime); `stage worker join` on an already joined worker directory
  uses no code.

## Team catalog

Teams v1 ([ADR 0033](../adr/0033-teams-v1.md), #895,
[storage](../storage.md#team-catalog)). Personal mode has one implicit team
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
  by work, notes, schedules or snippets, plus groups that hold a workspace the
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
