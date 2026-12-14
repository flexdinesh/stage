# Teams v1 acceptance evidence (#910)

Evidence that the [ADR 0033](adr/0033-teams-v1.md) two-team matrix holds
before cutover (#911). Every test here runs the internal Teams path only:
`serve.RunTeams` (serve tests) or `newTeamsEnv` (API handler tests).
Production construction (`serve.Run`) stays legacy, and the paired controls
below prove it.

## Fixture identities

| Identity | `TestTeamsIsolation` (api, SQLite) | `TestTeamsMatrixAcrossTransports` (serve, SQLite and Postgres) |
| --- | --- | --- |
| Red | the default team; the claimed owner is its admin and the instance admin | same |
| Blue | created by Ivan through `POST /api/admin/teams` | created by the owner; Bob is its first admin |
| Alice | Red member; owns machine M (the local T3 machine) and private tree P | Red member; owns a private task and private tree P |
| Bob | Red member, then Blue first admin (explicit accept), one login | Blue first admin, then accepts a Red invitation |
| Charlie | Red member; winner of two concurrent redemptions of one invitation | Red member |
| Nora | invited to Red, then removed (no team) | same |
| Ivan | invited to Red, promoted to instance admin, then removed from Red | instance invitation, promoted, then removed from Red |

No supported path creates an account in zero teams, so Nora and Ivan get
there by removal and have a removal on record. With no membership they
get `403 team_forbidden` with or without a selector, as the matrix says.

## Matrix coverage

| Matrix row | REST, SSE, push (`TestTeamsIsolation` step) | CLI, MCP, native SSE (`TestTeamsMatrixAcrossTransports`) | Per-slice tests |
| --- | --- | --- | --- |
| See and edit Red team work | `matrix/see-and-edit-red-team-work` | REST, people CLI, agent CLI, stdio and HTTP MCP refusals for Nora and Ivan | `TestTeamsWorkVisibility` |
| See Blue team work | `matrix/see-blue-team-work` | Bob with Blue only; others 403 or exit 1 | `TestTeamsAgentBindingAcrossTransports` |
| No selector on scoped route | `matrix/no-selector-on-scoped-route` | Bob 400 `team_required`, CLI `--team ID` hint; Alice and Charlie sole team | `TestTeamsRequestScope` |
| Concurrent team contexts, one login | `selection/concurrent-team-contexts-one-login` | parallel agent CLI and `stage call` (in `TestTeamsAgentBindingAcrossTransports`) | `TestTeamsRequestScopeThroughHTTPSProxy` |
| See or claim private tree P | `matrix/see-or-claim-private-tree-P` (guessed task, attachment, journal and reference IDs are 404 with only `error` and `code`) | Alice on 6 surfaces; Bob and Charlie refused on 10 | `TestTeamsEvidence`, `TestTeamsStartPrivateWork` |
| Start Red task on M, no grant | `matrix/start-red-task-on-M-no-grant` | n/a (no destination in the process fixture) | `TestTeamsStartDeniedDestination` |
| Start after Alice grants Bob M | `matrix/start-with-connection-grant-only-that-connection`, `matrix/start-with-machine-grant-current-and-future-connections` | n/a | `TestTeamsStartRestartAndRevocation` |
| Revocation between enqueue and dispatch | `revocation/between-enqueue-and-dispatch` (zero adapter launches) | n/a | `TestTeamsStartRestartAndRevocation` |
| Use M for Blue work | `matrix/use-M-for-blue-only-through-blue-registration` (identical repository and workspace IDs stay separate) | n/a | `TestTeamsTwoRegistrationsOnOneDevice`, `TestTeamsCatalogAcrossTeams` |
| Agent claims visible Red task without destination | `matrix/agent-claims-visible-red-task-without-destination` | Bob's and Charlie's agents claim; refused on P, private and Blue work | `TestTeamsStartAgentClaimsNeedNoGrant`, `TestTeamsClaimBindsAccount` |
| See or steer Bob's live session | `matrix/see-or-steer-bobs-live-session` (reads `404 session_unavailable`, other agents' writes `403 principal_forbidden`, zero adapter calls) | n/a | `TestTeamsLiveOthersDenied` |
| Alice stops Bob's run on M | `matrix/alice-stops-bobs-run-on-M-without-reading-it` | n/a | `TestTeamsMachineRunsOwnerListAndStop` |
| Receive Bob's structured result | `matrix/receive-bobs-structured-result` (also after the adapter goes offline; raw replies stay private) | n/a | `TestTeamsResultPublishedToAudience`, `TestTeamsResultDependentAfterHarnessOffline` |
| Automation under the authorizer | `automation/execution-edit-pauses-resume-by-start-holder`, `automation/dependent-releases-under-bobs-authority` | n/a | `TestTeamsAutomationScheduleResume` |
| Manage Red memberships | `matrix/manage-red-memberships-if-red-admin` (Bob's role changes in Red only) | n/a | `TestTeamsRequestScope` |
| Create team, invite first admin | `matrix/create-team-invite-first-admin` | Ivan creates Gray and invites its first admin, then sees no team data | `TestTeamsRequestScope` |
| Remove Red's last admin | `matrix/remove-red-last-admin-refused` (also Blue and global disable) | n/a | auth `teams_test.go` |
| Invitations | `bootstrap/*` (explicit accept, revoked invitation, two concurrent redemptions: exactly one wins, replay refused) | people CLI `auth teams accept` | `TestTeamsAgentBindingAcrossTransports` |
| Counts, badges, stream replay | `inbox/counts-badges-and-replay-exact-per-team` | n/a | `TestTeamsInboxIsolatedPerTeam`, `TestTeamsNotificationStreamScopedCursors` |
| Removal from a team | `removal/bob-leaves-red-blue-keeps-working` (`team-ended`, Red push stops, Red agent credential `401`, Blue usable, his M grants gone) | Red stream `team-ended`, Blue stream and Blue CLI keep working | `TestTeamsPushBindingPerTeam` |

Every step scans the response bodies, headers, errors, SSE replays and
redeemed push payloads each actor receives for markers they are not
entitled to. Markers include private titles, prompts, notes, image bytes,
transcript replies, session links, report branches and `/private/alice/`
paths. Failures name the route, actor, team and marker, never the
payload. The scan was checked by temporarily weakening each rule: the
test failed every time.

## Upgrade and restore

| Case | Test | Engines |
| --- | --- | --- |
| Personal, setup-pending and claimed shared stores at 0079, migrated one version at a time to head with legacy writes between steps (members, demotion, invitation rotation, workers, default connection, schedules) | `TestTeamsUpgradeSQLite`, `TestTeamsUpgradePostgres` (`checkTeamsUpgrade`) | SQLite, Postgres |
| Injected reconciliation failure rolls back whole; retry; restart changes nothing, quarantines nothing | same | SQLite, Postgres |
| IDs, disabled status, admin mapping, legacy machine registration and grant, worker tokens, acceptance bytes, receipts, single schedule fire (`authorization_required` for pre-Teams Stage-run schedules) | same | SQLite, Postgres |
| Pending setup claim after upgrade makes user 1 instance admin and default team admin | same | SQLite, Postgres |
| Restore drops sessions, agent credentials and invitations, keeps durable Teams state | `TeamsRestoreKeepsDurable` (storetest `TestContract`), `TestRoundTrip` (datacopy) | SQLite and Postgres; copy SQLite to Postgres |

## Clients

| Surface | Tests |
| --- | --- |
| App, delayed answers across a switch (drafts and per-view state, query cache, attachment URLs with `teamId`, deep links) | `packages/app/tests/shared-access.test.mjs`: "a draft typed in A and A's late answers never reach B…", "attachment URLs carry their own view's team…", "a deep link to A opened in B asks first…", "a retired team's push delivery is bound to its own view…" |
| Web host, delayed push across a binding move | `apps/web/tests/sw.test.mjs` (three Red and Blue tests), `apps/web/tests/notification-sync.test.mjs` ("a late notification sync for Red…") |
| Desktop: local, two teams on one remote, a second remote, delayed responses, revocation, restart | `desktop/app/itest/teams_test.go` `TestDesktopTeamSessions` (#909) |

## Production controls

| Control | Test |
| --- | --- |
| `serve.Run` selects legacy | `TestRolloutPublicRunSelectsLegacy`, `TestRolloutSimultaneousSelectionsStayIndependent` |
| Personal startup on the private socket ignores `Stage-Team-Id` and `teamId`; Teams routes 404 | `TestTeamsMatrixProductionControls` |
| A legacy shared server keeps Teams routes closed and ignores selectors | `TestTeamsMatrixProductionControls`, `TestSharedInboxPreferencesAndReconnect`, `TestWorkerGatewayScope` |
| Sticky shared setup | `TestSharedDataNeverStartsPersonalRuntime`, `TestPostgresSharedDataNeverStartsPersonalRuntime`, `TestRolloutTeamsKeepsSharedBoot` |
| Pre-shared database boots legacy | `TestRolloutSeededDatabaseBootsLegacy` |
| Shared desktop | `TestDesktopSharedServer` |

## Commands

```sh
mise run check:storage
mise run check:postgres          # throwaway stage-pgtest-* container only
mise run check
mise run build
TARGETS=all mise run dist
mise run desktop:e2e             # needs a display and WebKitGTK 4.1, or macOS
```

Focused runs from `server/`: `go test ./internal/api -run 'TestTeamsIsolation'`,
`go test ./internal/serve -run 'TestTeamsMatrix'`,
`go test ./internal/db -run 'TestTeamsUpgrade'`. Postgres variants need
`-tags postgres` with `STAGE_TEST_DATABASE_URL` (what `check:postgres`
sets).

## Defects found

- `Store.ReconcileTeams` returned `true` together with the error when the
  reconciliation rolled back (marker or commit failure). It now returns
  `false` with any error. The only caller ignored the flag on error, so
  nothing broke in practice.

- On phones the task row's meta line is cut at its end, and the `private`
  mark came after the project name, so a private task looked like team
  work at 375px. The mark now comes before the project
  (`packages/app/tests/private-mark.test.mjs`; DESIGN.md "Phone task
  row").

No isolation case failed.

## Browser check

A scratch `serve.RunTeams` server (not committed) with the owner in
Default and Blue, team and private work in each. Checked at 1280 and
375 in light theme:

- the team chooser
- the switcher drawer
- Default and Blue task lists, which show only their own team's work and
  never Bob's private task
- the private mark on both widths
- no horizontal scroll

## Remaining gaps for #911

- The full REST matrix (`TestTeamsIsolation`) runs on SQLite only, because
  the API test package's database is SQLite. Postgres gets the process
  matrix, the store contract suite and the upgrade.
- The process matrix has no harness destination, so starts, run stop, live
  sessions and results run on SQLite at the handler level only.
- Push is checked at redemption (binding and event ID). Encrypted push
  bodies carry no work data, so there is nothing more to scan.
- App drafts live in per-view React state. They never cross teams, and
  they are not restored when switching back (a fresh view, as #904
  decided). The app tests have no renderer, so drafts are proven through
  per-view storage and caches.
- Tree rows in lists carry no `private` mark. Tree detail does, and so
  do the task rows of its members. This is a UI gap, not an isolation
  failure.
- The app turns Teams on only for instance admins until cutover (#904),
  so the browser check could only exercise multi-team switching as an
  instance admin.
- The service worker remembers the bound team in memory only. After a
  worker restart, dropping a stale team's push relies on the server's
  binding rotation (#903).
- The worker gateway and private agent socket cells are covered by
  `TestTeamsAgentBindingAcrossTransports`, `TestTeamsGatewayAgentCredential`
  and `TestTeamsAgentSocketCredential`, not by the integrated fixture.
- Desktop end-to-end (`desktop:e2e`) needs a display. Whether it ran, and
  which `dist` targets were cross-built rather than run, is recorded in
  the #910 handoff.
