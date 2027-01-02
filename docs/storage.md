# Storage contract

How the Go server stores its data: the engines, the layer below `db.Store`,
and the rules every storage change follows. Decision record:
[ADR 0003](adr/0003-storage-adapters.md). Runtime ownership, startup and exit
codes: [runtime.md](runtime.md). Agents: `AGENTS.md` (storage rule).

This is the target contract. The parts below land task by task (Stage tree
201); a task that lands a part updates its row and the section, and a change
that disagrees with this file updates it in the same PR.

| Part | Today | Task |
| --- | --- | --- |
| [Engines and selection](#engines-and-selection) | as described (#405); the Docker image is built with the `postgres` tag (#407) | |
| [Layout](#layout-and-ownership) and [ports](#ports) | as described, including the Postgres adapter `internal/db/postgres` (#403) and its composition in `internal/serve` (#405) | |
| [Transactions and locking](#transactions-and-locking) | as described on both engines; the `storetest` concurrency cases pass on Postgres (#403) | |
| [Single owner](#single-owner) | as described on both engines (#403, in `serve` #405) | |
| [Encodings](#encodings) and [errors](#errors) | as described on both engines (#403) | |
| [Search](#search) | as described on both engines (#404): SQLite FTS5 trigram (0029), Postgres `pg_trgm` GIN (0029) | |
| [Migrations](#migrations) | per-engine dirs and Go backfills as described (#401): SQLite `server/internal/db/sqlite/migrations` head 111; Postgres `server/internal/db/postgres/migrations` from the baseline `0028_baseline.sql` (#403), head 111, with the Go backfills (0030 `claude_settings`, #372; 0031 `codex_settings`, #384; 0032 `no_default_harness`, #420; 0033 `launch_options` and 0034 `drop_workspaces`, #420; 0035 `drop_settled`; 0036 `harness_setup`; 0037 `connection_facts`; later paired migrations under [Migrations](#migrations), up to 0082 `enrollment_keys`, 0083 `access_audit_team`, 0084 `team_scopes`, 0086 `attempt_team`, 0087 `run_stop`, 0089 `machine_colors`, 0091 `machine_form_factor`, 0092 `machine_color_presets`, 0093 `machine_icon`, 0094 `goals`, 0095 `launch_blocks`, 0096 `work_details`, 0097 `jobs`, 0098 `auto_machine`, 0099 `project_icons`, 0100 `machine_jobs`, 0103 `notes`, 0106 `update_alerts`, 0107 `secret_uses`, 0108 `elevated_commands`, 0109 `agent_messages`, 0110 `instructions` and 0111 `skills`); Go backfills 0081 `default_team` ([Teams](#teams)), 0085 `team_scopes` ([Team scopes](#team-scopes)), 0088 `teams_cutover` ([Teams cutover](#teams-cutover)), 0090 `assign_machine_colors` and 0104 `goals_to_notes`; #417's 0027 is SQL: SQLite-only history below the baseline; [journal events](#journal-events) written by Go (#399) | |
| [Backups](#backups) | as described on both engines (#403) | |
| [Checks](#checks) | as described (#185, #398, #400, #401); `check:postgres` runs the Postgres schema parity, step-wise, adapter and `storetest` suites on Postgres (#403) and `serve` on Postgres (#405) | |
| [Teams](#teams) | storage, backfill and one-time reconciliation (migration 0088, [Teams cutover](#teams-cutover), #911) as described (#888, [ADR 0033](adr/0033-teams-v1.md)); team account operations and team audit (#891); [team catalog](#team-catalog) partitioning, visibility and team settings (#895) | resources: #890 |
| [Data copy and cutover](#data-copy-and-cutover) | as described (#406): `stage db copy` (`internal/db/datacopy` over the copy ports), cutover and rollback runbook | |
| [Docker image and compose example](#docker-image-and-compose-example) | as described (#407) | |
| [Legacy columns](#legacy-columns-and-compatibility-triggers) | audited (#402); load-bearing trigger logic in Go and those triggers dropped (#399, 0026); every other Drop row dropped from SQLite (#417: 0027 backfill, 0028 contract); the Postgres baseline omits them (#403); the `threads` mirror dropped on both engines (0032, #420); task and schedule `workspace` and `task_launch_bases` dropped (0034, #420); `tasks.settled_at` dropped (0035) | |
| [Queue](#queue) | as described on both engines ([ADR 0004](adr/0004-queue-port.md), 0097; machine jobs 0100); consumers: Web Push delivery, run stops | |
| [Design only](#design-only-events-leases) | not built | Events, Leases: #409 |

## Engines and selection

One engine per process, chosen at startup.

| | SQLite | Postgres |
| --- | --- | --- |
| Built into | every build | only builds with `-tags postgres`: the `Dockerfile` ([below](#docker-image-and-compose-example)). Desktop, CLI, installer and release binaries never contain it (no pgx) |
| Selected by | `STAGE_DATABASE_URL` unset | `STAGE_DATABASE_URL=postgres://...` or `postgresql://...` |
| Database | `<data dir>/stage.db` | the database the URL names |
| Used by | desktop and headless servers, dev servers, the default compose stack, tests | a main server run from the Docker image, such as `examples/postgres` |

- `config.ParseDatabase` reads it: the prefixes match exactly (lowercase;
  pgx reads anything else as a keyword/value string). Any other
  `STAGE_DATABASE_URL` value is invalid configuration (exit 78).
- A Postgres URL in a binary built without the tag exits 78 with an error
  that says the binary has no Postgres support and to use the Docker image,
  before the data dir is locked (`config.PostgresBuilt`, set by the tag).
- `internal/serve` (`engine.go`) composes the engine, its Ownership and
  Backup ports and the migration guard. On Postgres, opening and taking
  ownership are bounded at 30 s; an unreachable database exits 1
  ([runtime.md](runtime.md#ownership-and-locks)).
- The data dir stays required on both engines for `stage.lock`, sockets,
  logs and pending private setup output. On SQLite it also holds `stage.db`
  and `backups/`.
- Detailed health (`engine`), `stage status` and startup logs report the running
  engine (`sqlite` or `postgres`). Shared public health omits it.
  `stage version` reports the engines built
  in (`engines`). Never the URL or its password: `config.DatabaseURL` prints
  `[redacted]` (fmt, slog, JSON), and no log line or error prints the URL.
  pgx connection errors may name the user, database and host.
- The desktop app, the installer and `stage service` are SQLite only:
  `serve --managed` ignores an inherited `STAGE_DATABASE_URL` and
  `service.env` refuses it ([service.md](service.md#serviceenv)).
- Tests read `STAGE_TEST_DATABASE_URL` only under `-tags postgres`, set only
  by `check:postgres` (see [Checks](#checks)).

### Docker image and compose example

- The `Dockerfile` is the only build with `-tags postgres`. The image runs on
  SQLite in `/data` by default and on Postgres when `STAGE_DATABASE_URL` is
  set. `scripts/release.sh` (CLI, installer and desktop binaries) never passes
  the tag.
- The root `compose.yaml` (self-hosting) stays on SQLite.
- `examples/postgres/compose.yaml` (project `stage-postgres`, with a README)
  runs the image against Postgres:
  - a `postgres` service on `STAGE_PG_IMAGE` (`check:storage` fails if the
    tag differs), initialized with the builtin `C.UTF-8` locale
    ([Search](#search)), a `pg_isready` healthcheck, the named volume
    `pgdata`, no published port;
  - an `app` service started once Postgres is healthy, with
    `STAGE_DATABASE_URL` from the required `STAGE_PG_PASSWORD`, a
    `/stage status` healthcheck and no Stage data volume. Postgres
    holds the durable data.
- Backups in the example are the operator's ([Backups](#backups)).

## Layout and ownership

The server composes its engine in `internal/serve` and exposes `db.Store`
as the storage facade. The worker, agent CLI and MCP share API types with
the server through `internal/contract`. They can build without the database
packages, migrations or drivers. The storage ports alias the shared types.
Both adapters use `store.AttributionColumn` to encode and scan attribution
while keeping the public type independent of SQL.

| Path | Owns | Must not |
| --- | --- | --- |
| `internal/contract` | Shared wire types, validation and errors (`ErrNotFound`, `ConflictError`, `InvalidError`) | Import storage, drivers or server implementation packages |
| `internal/db` | `db.Store`, domain types and business rules (`SwitchInstance`, `ForgetConnection`, tree rules, acceptance, launch claims, journal events) | Import a driver or hold SQL |
| `internal/db/backfill` | Shared Go backfills: the step list (`backfill.Steps`, version and name), each backfill's logic and the query port it declares | Hold SQL; import a driver or an adapter |
| `internal/db/store` | Ports: the unit of work, repositories, capability ports, and the Go types they exchange | Import a driver, `internal/db/sqlite` or `internal/db/postgres` |
| `internal/db/schema` | The highest schema version supported by the build, from the embedded SQL catalog and `backfill.Steps` | Open a database or import a driver or concrete adapter |
| `internal/db/sqlite` | Every SQLite statement, `modernc.org/sqlite`, pragmas, `stage_now`, `VACUUM INTO`, FTS5, SQLite error codes, the SQLite migrations dir | Hold business rules; import pgx |
| `internal/db/postgres` (build tag `postgres`) | Every Postgres statement, pgx v5 (`database/sql` only where goose needs it), the advisory lock, SQLSTATE mapping, the Postgres migrations dir; `postgres/pgtest` opens test engines on the `check:postgres` server | Hold business rules; import modernc; be needed by code built without the tag |
| `internal/db/storetest` | The adapter-agnostic contract suite: `Run(t, Factory)` runs every case through `db.Store` and the ports on engines from the factory ([Contract suite](#contract-suite)) | Depend on one engine's SQL; import an adapter |
| `internal/db/dbtest` | Test helpers; opens engines and stores (`Engine`, `DB.Reset`): a temp SQLite file, or under `check:postgres` (`Engine` only) a fresh Postgres database from `postgres/pgtest` | Open a database any other way |

Code outside the Postgres adapter compiles without the tag.
`TestDriverImportBoundary` (`internal/db/boundary_test.go`, run by
`check:go`) scans every Go file of the server module: a driver import
(`modernc.org/sqlite`, pgx, `lib/pq`) outside its adapter fails, tests
included; a `database/sql` import or a SQL statement in a string literal
outside the adapters fails in non-test files. Tests may still query a
database directly (through the `*sqlite.DB` that `dbtest` and the adapter
return).

The same test checks concrete adapter imports across build tags. Outside
the adapters and test infrastructure, only these files may import them:

| File | Import and purpose |
| --- | --- |
| `internal/serve/engine.go`, `internal/serve/engine_postgres.go` | Open SQLite and Postgres respectively |
| `internal/serve/restore.go` | Check the restored SQLite file before opening it |
| `cmd/stage/db.go`, `cmd/stage/db_postgres.go` | Open the SQLite copy source and Postgres destination respectively |

Production code cannot import storage test helpers. The only additional
dependency is from `internal/db/schema/schema.go` to the driver-free
`internal/db/sqlite/migrations` catalog. Every build embeds this catalog.
SQLite runs the SQL files and schema reporting reads their version numbers.
Parity tests check the reported version against both engines' migration heads.

## Ports

Port signatures use Go types only: `time.Time`, `[]byte`, typed structs and
slices, `json.RawMessage` for opaque JSON. Never an engine encoding (no
timestamp strings, no JSON text for lists, no `sql.Null*` in a port).

**Unit of work.** `Read(ctx, fn)` and `Write(ctx, fn)` run `fn` with a
transaction handle (`store.Tx`); every repository is reached through it
(`tx.Tasks()`, `tx.Trees()`, ...), so every repository call runs in that unit
of work. Each `db.Store` method that writes runs one `Write`, its rules and
repository calls inside it; nothing writes outside a `Write`. A `Read` is a
read-only transaction on both engines: every statement in it sees the
snapshot its first statement took, so a list page's total matches its rows,
and a write inside it fails. It never blocks a `Write`. Keep it short: no
harness or network call and no streaming inside one, because an open snapshot
holds back WAL checkpoints (vacuum on Postgres), and no nested `Read` or
`Write`, whose commits it would not see.

After a rejected launch, backlog reads show the task's editable workspace
pin. The rejected attempt's frozen destination remains in its history. Confirming a workspace repair
updates the pin and clears `last_error` atomically on both engines.

**Repositories**, one per aggregate, in `internal/db/store`: `Tasks` (task
rows and events), `Attempts` (launch attempts and checkpoints, claims, pinned
destinations and inputs, handoffs), `Observations` (normalized
execution observations), `Trees` (trees, membership, needs), `Journal`,
`Acceptances`, `Schedules` (and runs), `Projects` (bindings, external
workspaces, identity and imports), `Connections` (harness connections),
`HarnessSetup` (settings, secrets and sync status), `Machines` (pairing codes,
machine tokens), `ObservationProducers` (producer cursors and dispositions),
`Notifications`, `Sessions` (session identities), `Attachments`,
`Users`, `Preferences`, `Push` (VAPID keys, subscriptions), `Snippets`,
`Notes`, `SecretUses` ([one-time decisions](#one-time-decisions)), `Stats` (reads only, see [Stats](#stats)),
`Jobs` (the [Queue](#queue)) and `MachineLoad` ([Machine load](#machine-load)).
Repository methods are named queries: they hold no rules, return engine
errors unchanged and `store.ErrNotFound` for a missing row; `internal/db`
classifies errors through the `ErrorClassifier`. `Machines`, `Connections`,
`Trees`, `Tasks`, `Schedules` and `Notes` also have `Lock`: the rules call it first
in a read-check-write use case ([Transactions and
locking](#transactions-and-locking)); a no-op on SQLite.

Task creator attribution uses the stored `origin_session_id`. The task list
can filter by the creator's scoped session identity.

**Capability ports**

| Port | SQLite | Postgres |
| --- | --- | --- |
| Ownership | `flock` on `<data dir>/stage.lock`, taken by `internal/serve` with the data dir before the engine opens ([runtime.md](runtime.md#ownership-and-locks)); the port's `Acquire` holds nothing more and its lease is never lost | session advisory lock on a dedicated connection; the lease reports loss ([Single owner](#single-owner)) |
| Backup | `VACUUM INTO` before migrating ([Backups](#backups)) | none: logs a warning before migrating |
| Migrator | goose `sqlite3` dialect over the SQLite dir | goose `postgres` dialect with its session locker over the Postgres dir |
| ErrorClassifier | SQLite extended codes ([Errors](#errors)) | SQLSTATE |
| Search | FTS5 trigram, `LIKE` for short queries ([Search](#search)) | `pg_trgm` GIN with `ILIKE` |

Repositories have one implementation per engine with engine-native SQL. Where
they differ in more than syntax:

| Repository | SQLite | Postgres |
| --- | --- | --- |
| tasks | claims rely on the single writer | the claim locks the task row (`Tasks().Lock`) |
| connections | single writer keeps one active connection per machine and kind | partial unique index plus a lock on the machine row (`Machines().Lock`) |
| journal, acceptance, agent claims | `requestId` idempotency under the single writer | the owner row's lock (`Tasks().Lock`, `Trees().Lock`) serializes appends and changes, then read, compare, insert; the unique keys stay as a backstop (agent claims: the open-claim partial unique indexes) |
| attachments, machine tokens | `BLOB` | `bytea` |

The `harness_connections` snapshot cache stays in `db.Store`. A write that
changes a cached column (id, machine, harness, active) drops it after its
commit, and a read that overlaps a drop is never cached. When a reload fails,
the last known rows still name a connection's machine and harness, which never
change, and list connections for display and routing. Callers that start work
or act on a missing connection get the error instead
(`CurrentActiveConnections`, `CurrentActiveID`, `ConnectionActive`), so a
failed read never counts as a retired connection. The cache assumes one
process ([Design only](#design-only-events-leases)).

## Notification receipts

`notifications` retains one event per occurrence. The event, its scope, its
unread `notification_recipients` rows and its push job ([Queue](#queue))
commit in the transaction of the change they notify, so a committed change
never lacks its inbox entry or its push.

- **One path.** Each producer makes its change in a unit of work
  (`Store.WriteUnit`: every method of the scoped Store joins one transaction)
  and hands its notices to a `workevent.Recorder`. `notify.Notifier.Record` is
  the only recorder. It decides events, filters and recipients, and
  `internal/db` stays unaware of it.
- **After commit** the producer runs the returned callback once: it signals
  the inbox hub and wakes the job runner. A crash there delays the push
  ([delivery](api/notifications.md#push-delivery)).
- **Reruns.** Postgres can rerun a unit of work, so a recorder only reads and
  writes its scoped Store. It does no network, harness or push work.
- **Identity.** Entries are written as the server (`db.ServerWork`), not as
  the caller whose request made the change.

| Producer | Unit of work | Entries | An entry that cannot be saved |
| --- | --- | --- | --- |
| Agent report (`coordinator.ReportTask`) | `ReportTask` | `needs_input`, `failed`, `completed`, `tree_completed` | fails the report; the agent repeats it with its `requestId` |
| Agent message (`coordinator.NotifyUser`) | `AdmitAgentMessage` | `agent_message` | fails the request; the agent repeats it with its `requestId` |
| Launch outcome (`coordinator.resume`) | `FinishAttempt` | `needs_input`, `failed` | the outcome commits without the entry and an error is logged: the harness already runs the session |
| Session refresh (`coordinator.Apply`) | the observation | `needs_input`, `failed`, `completed`, `tree_completed` | fails the observation; the next sample applies it |
| Observation ingest (`observe`) | the observation and its cursor | as above, and untracked sessions' `needs_input`, `failed`, `done` | the record is not acknowledged; it is resampled or replayed |
| Readiness (`release.Runner`) | `MarkReady` | `ready` | the episode stays unrecorded; the next pass (10 s) records it |
| Schedule fire (`schedule.Runner`) | `FireScheduleAuthorized` | `schedule_started`, `schedule_skipped`, `ready` | the fire rolls back and stays due; the next pass (15 s) fires it, or records it missed after the grace period |
| Run now (`POST /api/schedules/{id}/run`) | `RunScheduleNow` | `ready` | fails the request |
| Worker update (`updates.Service`) | `SetMachineUpdateAlert` | `update_blocked` | an error is logged; the worker's next report records it |

An [agent message](reference/notify.md) keeps its `text` and `request_id` on
the entry. A partial unique index on `(task_id, request_id)` makes a retry the
same entry, and its limits count these rows under the task's lock, so nothing
else is stored and a restart forgets nothing.

In shared mode, the recipient insert selects active human accounts whose
current notification filter allows the event. Personal mode adds one unread receipt for user 1
after the notifier applies the owner's filter. Pruning an event deletes its
receipts through the foreign key. PostgreSQL serializes event ID allocation
until commit so a stream cursor cannot skip a late commit with a lower ID.

Inbox history and stream replay include retained events for every account.
Task notification URLs with or without a trailing `/session` resolve to the
same task group key when the task ID is absent from the record.
Each account sees its own receipt timestamp. An event without a receipt reads
as of its creation time. Read actions update that account's unread receipts.
Delivery requires an unread receipt. Joining or changing a filter affects
future receipts. `notification_preferences` stores each user's filter. A user with no row
gets every event except `schedule_started` (`DefaultNotifyEvents`; the
shared recipient insert applies the same default in SQL). The default connection remains
an installation-wide setting in `preferences`.

On a shared server (#903) the event and its
`notification_scopes` row (team, visibility, owner) commit together: the
scope comes from the task, tree or schedule's team scope, or the live
session's initiator (private). `InsertTeamRecipients` then adds unread
receipts for active members of that team who see the entry (any member for
team visibility, the owner for private) and whose global filter allows it.
An entry with no resolvable scope gets no receipts and stays hidden. Every
inbox read and write filters by the viewer's team and account in SQL
(`inboxVisibleSQL`), rechecking the subject's current scope, so a
visibility change or removal applies at once; a session entry without a
task is visible only when private to the viewer. Receipts carry no team,
so read state survives upgrade and is never shared across accounts.
Pre-Teams rows get scopes from the team-scope backfill. A push
subscription's team is its `push_subscription_teams` row (0085 backfilled
the default team): an upsert naming another team replaces that row and
rotates the binding; one naming the same team keeps it. Delivery to a
subscription rechecks its team, the account's active membership, the
entry's visibility and an unread receipt.

In shared access, browser push subscriptions reference an active browser
session. Soft revocation deletes the affected bindings in the same
transaction. Expired sessions are excluded immediately and their bindings
are pruned. Deleting sessions on explicit restore cascades to their
subscriptions. Database copy preserves receipts, filters, VAPID keys, and
personal subscriptions and their team bindings. It skips session-bound
subscriptions and their team bindings together with the transient
credentials.

## Tree steering (removed)

Tree steering ([ADR 0013](adr/0013-tree-steering.md)) is removed
([ADR 0018](adr/0018-remove-tree-steering.md)). Paired migration 0061
`drop_tree_steering` drops its tables (`tree_steerers`, `steering_events`,
`steering_launch_context`, `notification_holds`), its columns
(`task_trees.steering_hold_seconds`, `notifications.note`) and the snippet
named `steering-playbook`. Tree journal rows of type `steering_started`,
`steering_replaced`, `steering_ended` and `steering_hold_changed` stay as
plain history; nothing writes them now. `tasks.state_revision` and
`answered_revision` (0051) stay for first answer wins.

## Agent-run tasks

`agent_claims` records agent claims on tasks
([ADR 0016](adr/0016-agent-run-tasks.md)): a partial unique index allows
one open claim (`ended_at` null) per task. `launch_attempt` is the task's
attempt when claimed; Task JSON's `agentRun` reads the latest claim for the
current attempt that is open or ended by a report (`end_reason`
`reported`), so a released claim or a later launch attempt ends its
effect. `actor` is `agent` or `user` (a person's "Finished elsewhere");
`session_id` is the caller session (`session_identities`, null when none
was named); `via_tree` records a claim made while the task's tree was run
by agent;
`took_over` a claim made from a Stage-launched running or needs-input
session. `self_report` (0067) marks a report from the task's own current
session with no claim on the attempt
([ADR 0016](adr/0016-agent-run-tasks.md#self-report)): the row is inserted
and ended in the report's `Write`, never reads as `agentRun` (the
`agentRun` pick skips it), and keeps `execution_id`, the session's
execution from its stored observation when it reported (null when
unknown); observations of that execution change nothing
(`SelfReportExecution`, the latest self-report on the attempt).
`exclusive` (0070, default false) marks a claim that holds the task for
its session ([ADR 0025](adr/0025-ready-work-and-exclusive-claims.md)):
another session's claim is refused while it is open. Whether a claim reads
stale is derived from `reported_at` on read (`STAGE_CLAIM_STALE_AFTER`),
never stored. A report on a `done` task with no open claim inserts a claim for
the current attempt and ends it in the same `Write`
([ADR 0016](adr/0016-agent-run-tasks.md#one-way-to-finish)); an attempt
may hold several ended claims, and the latest that is not a self-report
decides `agentRun`. `reported_at` is the latest report: the claim, a note on the task
while it is open (`Touch`), or its end. A report ends the claim
(`reported`) and stores its `report_request_id` and `report_digest` (a
SHA-256 of the report body) in the same `Write` as its note, transition
and acceptance, so a retry with the same key replays and different content
is refused. A release ends it (`released`) with no request. Rows cascade
with their task.
`account_user_id` and `team_id` (0084, set together) bind a claim to the
verified account and team it was made for (#902): claims, takeovers,
self-reports and late reports write the request's work viewer when it acts
for an account; machine agents and internal work write NULL, as do claims
from before #902. Owning a claim, working it as a listed session and being
its claimant (whose reporter a report records, rather than being listed
as another session) need the same binding (NULL matches only NULL), so an
identical or absent session hint never makes another account the claimant
or lets it take an exclusive claim; a refused claim names none of
another account's sessions or reporters (`ClaimHeldError.Redacted`).
Claims opened before the binding stay NULL and are owned only by unbound
callers.

`reporter_label`, `reporter_harness` and `reporter_url` (0072, `''` when
unset) hold the claimant's free-form reporter
([ADR 0016](adr/0016-agent-run-tasks.md#reporters-sessions-and-evidence));
`agentRun.reporter` is null when all three are empty. `agent_claim_sessions`
lists the other sessions working a claim: `claim_id` (cascades with the
claim), `session_id` (`session_identities`, null for a session-less
reporter), `label`, `harness`, `url` (`''` when unset), `actor` and
`attached_at`. A partial unique index on `(claim_id, session_id)` where
`session_id` is set keeps one row per session; a repeat upserts it,
replacing the reporter only with a nonempty one. A session-less row is
inserted only when no row on the claim has the same three fields. Rows are
written in the claim's or report's `Write`; `agentRun.sessions` reads them
oldest first, and `OpenBySession` matches a claim's `session_id` or a
listed session. Reports keep their digests stable: the new report fields
are omitted from the body digest when unset.

`agent_questions` records what an agent asks the user on a claimed task
([ADR 0016](adr/0016-agent-run-tasks.md#agent-questions)): `claim_id` is
the claim it was asked under, `question` and `options` (a JSON array of
strings, `[]` when none) what it asks, `asked_by` `agent` or `user`. A
partial unique index allows one pending question (`answered_at` and
`closed_at` null) per task; `(task_id, request_id)` is unique and `digest`
(a SHA-256 of the report body) makes an ask replayable, sharing the
report's request key space (a key used by an ask is refused for a report
and the reverse). `note_id` and `answer_note_id` are the task notes that
record the question and the answer (`ON DELETE SET NULL`); the answer
sets `answer`, `answered_by` and `answered_at` with a conditional update,
so a second answer finds none pending. A report or release of the claim
closes a pending question (`closed_at`, `close_reason` `reported` or
`released`) in the same `Write`. Task detail's `agentInbox` reads the
claim's questions and, as messages, the task notes whose attribution
actor is a person (`personal` or `human`) written since the claim's
`claimed_at`, excluding the question and answer notes. Rows cascade with
their task and claim.

## Run by

`task_trees.run_by` and `tasks.run_by` (text, `stage` or `agent`, default
`stage`) record who runs a tree or task ([ADR 0023](adr/0023-run-by.md)).
A member's effective value is its tree's (`COALESCE(tr.run_by, t.run_by)`,
`runBySQL` in each adapter); `tasks.run_by` applies while the task is
standalone. `SetMembership` copies the tree's value into `tasks.run_by`
when a task leaves its tree. The release runner's launchable query and the
automatic launch claim take members of trees run by `stage` that name a
harness connection; readiness and readiness episodes (`ready_at`) take
released members of trees run by `agent`, and those with no connection
([ADR 0019](adr/0019-tasks-without-a-connection.md)). A standalone backlog
task run by `agent`, not archived, reads ready with no episode; ready work
(`Ready`, [ADR 0025](adr/0025-ready-work-and-exclusive-claims.md)) takes
those and ready members of trees run by `agent` with no open claim, oldest
by `ready_at`, else when the task entered its state, else `created_at`. Migration 0065 added
and backfilled both columns; 0066 dropped
`tasks.start_mode`, `task_trees.start_mode` and `tree_agent_claims`, which
held tree claims until then.

`schedules.run_by` (same values and default, [ADR
0024](adr/0024-schedule-run-by.md), migration 0068) is copied to each task
a schedule spawns. Per-connection schedule runners pick due schedules run by
`stage` (`Due` filters `run_by`); one connection-independent runner picks
those run by `agent`. A fire of a schedule run by agent records the run
outcome `ready`, which `PendingLaunches` (only `started` runs) never
launches. `PendingTask` also counts a spawned task run by agent that is
`backlog`, unaccepted and not archived.

## Review policy

`task_trees.review` (`optional|required`, default `optional`) and nullable
`tasks.review` (null inherits the tree's). Adapters read a task's effective
review as `COALESCE(t.review, tr.review, 'optional')` (`effectiveReviewSQL`)
in the task select and in `InferenceEligible`, which skips a task whose
review is required. `ReportTask` reads it from the locked task inside the
report's `Write` ([ADR 0026](adr/0026-review-policy.md)).

## Journal events

Rows derived from a change are written by Go in `internal/db`
(`journal_events.go`), in the same `Write` as the change, so they commit and
roll back with it on either engine. SQLite triggers wrote them until
migration 0026 (#399).

| Cause (helper) | Derived rows |
| --- | --- |
| Task event (`addTaskEvent`) | event `task_created` (no from state), `task_state_changed` (detail plus ` (from -> to)`) or `task_event` (same state), on the task and its tree, at the task event's time, with the task's session and launch attempt; the task records work when launched or entering launching, running, needs input, done, failed or interrupted, and a task with recorded work protects its tree |
| Task edit (`UpdateTask`) | `task_edited` and timeline event in the edit transaction. A start-time edit records the source of a later scheduled launch. |
| Successful harness action on a linked session (`RecordSessionAction`, `RecordTaskOperation`) | `session_action`, `session_response` or `task_stopped` on the task and its tree. Session responses retain the request ID. Dispatch occurs outside the database transaction. |
| Note (`insertNote`) | protects its task and tree; the tree's `updated_at` becomes the note's time |
| Tree created, config, outcome, archive (`insertTree`, `updateTree`, `FinishTree`, `ReopenTree`, `SetTreeArchived`, `archiveDissolved`) | `tree_created` (title), `tree_config_changed` (`Title: a -> b; run by: x -> y`, only when either changed; rows before 0066 name the start mode), `tree_status_changed` (`open -> closed by you; 3 closed with it`, only on a change), `tree_archived` / `tree_unarchived` (`by you`, `dissolved`, `emptied`) |
| Membership (`setMembership`, `detachMembers`) | `task_moved` (task title, from and to tree) in the old and the new tree; both trees' membership revision + 1, `updated_at` now, recorded work carried over; an emptied old tree is archived, with its `tree_archived` event (`emptied`) |
| Needs (`addNeed`, `keepNeeds`, `inheritNeeds`, `dropNeeds`, `detachMembers`) | `needs_changed` (`Added` or `Removed need #N`) in the dependent's tree, by task then need; none for a standalone task |
| Close and reopen (`closeTaskTx`, `ReopenTask`, `reportClosedTx`) | `task_closed` (`Closed by you: reason`), `task_reopened`, `task_close_proposed` (an agent's close held by review required, with its decision note) on the task and its tree |
| Acceptance (`insertAcceptance`) | `task_acceptances.source_session_id` = the task's session |
| Handoff (`recordHandoff`) | source session: the evidence's session, else none (a bare legacy thread id names no connection, #420) |

- **Attribution:** new work records the admitted actor and known cause with
  each event in the same transaction. Existing creator IDs retain their
  semantics. Public names are resolved by stable user ID on reads.
  [Work attribution](api/access.md#work-attribution)
- **Changes from the triggers:** task events no longer copy the legacy
  `tasks.t3_thread_id` into `source_thread_id` (the API's `sourceThreadId`
  reads the source session's external id, for every harness); deleting an unstarted tree writes no
  `needs_changed` rows into the tree it deletes; no direct `INSERT` of a task
  into a tree exists, so `journal_member_created` has no replacement. Events
  from one bulk change are written in the orders above.
- **Tests:** `TestJournalEventRowsExact` pins every row;
  `TestDerivedWritesOnceAndRollBack` proves each helper writes once and rolls
  back with its `Write`; `TestDerivedWritesBoundary` fails when `internal/db`
  calls a raw repository write outside its helper. They read SQL or call the
  helpers, so they stay in `internal/db`, not `storetest`.

## Harness setup

`harness_settings` stores one public JSON object per machine and harness kind.
An absent settings row reads as `{}`. A save takes the machine lock and merges
top-level keys in one transaction. Omitted keys retain their values and an
explicit JSON null is persisted. Modules own defaults and validation.

`harness_secrets` stores an opaque JSON value per machine, kind and key. Reads
return an absent value separately from JSON null. The local store can merge a
settings patch and update or delete one secret atomically. Worker secrets stay
in the worker credential file. `harness_sync_status` stores nullable last
error and last successful full sync per machine and kind, independently of a
connection. Each status write updates only its own field.

## One-time decisions

[ADR 0046](adr/0046-one-time-secrets.md) defines two callers.
The [trusted-host API](api/secret-requests.md) uses `Store.HostSecrets`.
It resolves current local and shared worker launches, pins the account, membership
generation, attempt revision, project, session and registration, and
rechecks the snapshot on every receipt operation. Proposals require live
read. Decisions, receipt and finish require interaction. A stable UUID
namespace per installation, task and attempt fences request IDs across
restart. Request IDs are client UUIDs. Revisions are random and the
snapshot is process-local. A lost snapshot cannot be recreated by retry.
Invalidating a review clears held bytes. Where still authorized,
`ExpireHost` also closes the durable pending row. Otherwise it stays fenced
until expiry or recovery. Server startup runs recovery before serving even
with no provider configured.

A worker run requires an identified registration. Only `ReceiveWorker`
can spend its delivery permit. It locks the machine before the task and
rechecks the authenticated token row on the same registration in the
receipt transaction. [Worker delivery](runtime.md#enable-a-worker-consumer)
adds no stored payload, key, job or retry. Saved input stays local.

The isolation proof binds a fresh random channel ID to a verified launch
and immutable sandbox. Its broker
retains the exact public snapshots and one-time input in memory, checks
equality on retries and assigns random UUIDs to requests and immutable
revisions. Never accept a caller's assertion of equality or derive an ID
from a value, command or reason. No names, purpose, commands, input,
output, credentials, hashes or replay bodies enter this repository or a
journal. The only agent projection is `Ref`, `State` and `Expires`.

Use `s := dbStore.SecretUses(run, access)` with a trusted `db.SecretRun`,
the server's `StartAccess` and an owner work viewer in context. Every call
takes one write transaction, locks the task and holds installation access
for share. It checks the current confirmed attempt, revision, owner, team,
project, session, connection, registration, live interaction and start
rights. Missing or unauthorized requests read as absent. These checks
do not establish channel identity or fresh human verification. Both are
required for the isolation proof. Cancel the channel and clear held input on
revocation, reconnect, run end, target change or expiry.

- `s.Request(ctx, id, revision, deferred)` creates a review or returns the
  current receipt on an identical retry within the binding. A different
  initial revision or mode conflicts. One open row and 32 total per attempt,
  including across reconnects. No eviction. The deadline is ten minutes
  from creation. `s.Status(ctx, ref)` observes expiry without extending it.
- `s.Decide(ctx, ref, revision, decision, allow)` spends the current review
  exactly once. Denial closes it. A deferred grant becomes `ready` while
  the custodian holds the bytes. `s.Propose(ctx, ref, original, proposal)`
  freezes a distinct revision and issues a fresh decision. Only the first
  successful Decide returning `running` permits a send after commit.
- The receiver must call `s.Receive(ctx, ref, revision, executionID)`
  before any effect. Only `true, nil` permits execution. Recheck containment
  and bound execution independently. Never send or run in a transaction.
  `s.Finish(ctx, ref, executionID, state)` records `succeeded`, `failed`
  or `unknown` and accepts identical retries. An uncertain sender can
  record `unknown` even before receipt, fencing late delivery. On lost
  responses read status. Never repeat dispatch or execution.

**Retention and recovery.** Retain receipts and spent IDs with the
attempt, including after expiry. Purging the attempt cascades to them.
There is no independent deletion or time-based pruning. Backups and
database copies include these rows until the copies themselves expire.
On restart, restore or cutover, discard old channels and volatile input.
Before accepting traffic under exclusive ownership call
`dbStore.RecoverSecretUses(ctx)` and fail closed on error. This idempotent
transaction expires all unspent reviews and reservations and changes every
unresolved dispatch to terminal `unknown`, including crashes before send
or after receipt. Completed results stay final. A restored snapshot cannot
prove which later effects occurred. Never resume its channels or replay
an effect from it. A new use requires a fresh request and approval.

## Saved vault custody

### Trusted host

[Optional saved input](runtime.md#enable-saved-input) reuses the AES-256-GCM
catalog in `server/internal/secretuse/vault.go`. No SQL changes. Each value
and the entire index are separately sealed with Go's random-nonce GCM.
The authenticated scope binds the installation, team, initiating account,
membership generation, access mode, project, local machine, registration
identity, creation time and owner, target ID and exact command. A value also
binds the key version, name, UUID and entry version. The index binds the
key version and snapshot UUID. A changed policy or scope cannot open it.

One process holds an exclusive lock in the private operator directory.
The operator supplies a separate 32-byte key file per version. Stage opens
it anew on each catalog load. A synced immutable snapshot under
`<data-dir>/vault/<uuid>` precedes atomic replacement and directory sync of
the operator's `head`. The server compares that pointer to its in-memory
copy on each load and before publication. Only an explicit initial marker
with an empty directory starts a new catalog. Treat orphans as sensitive.
The host account protects both locations. An attacker who can roll back
the operator directory together with the data can resurrect deleted entries.
Never restore them together from an old backup.

[Private management and approvals](api/secret-requests.md#saved-input)
require live interaction on a current task. The host serializes changes
with the receiver permit. A deletion, replacement or key rotation ordered
before that permit prevents use of the old version. A later change cannot
undo a spent permit. After spending a saved-use permit, Stage commits the UTC
time inside the sealed index before releasing input. A failed commit stops
delivery. The timestamp records authorization, even if execution later fails.
It advances the catalog revision without changing the entry pin. Replacement
clears the time, key rotation preserves it and older records have no time.
One-time overrides and denials do not change the index.
A save commits before the decision and may survive a
lost response or a failed use. On authentication or key loss the catalog
locks until restart. For rotation, recovery and revocation see the
[operator procedure](runtime.md#rotate-or-recover-saved-input).

### Isolation proof

**Disabled on every deployment.** Stage has no independent
[owner enrollment](adr/0046-one-time-secrets.md#independent-owner-verification),
protected revision authority or verified separation of custodian and agent.
No installed system provisions the isolated provider. Neither SQL engine, data copy, harness settings nor
worker credentials participate. Never import an existing harness secret.

### Provider prerequisites

One custodian owns a scope exclusively. Build it from trusted installation,
team, initiating account, enrollment generation, project, machine row and
registration device. Losing exclusivity or any binding invalidates it.
The proof exercises the [systemd encrypted credential](https://systemd.io/CREDENTIALS/)
handoff with an in-memory filesystem. An eligible Linux host would need
the existing server isolated under a dedicated identity, a supervisor-owned
private read-only credential mount and independently verified
`LoadCredentialEncrypted=` provenance with host or TPM protection.
The 0400 file check alone cannot establish any of this. Reject null-key
encryption, inherited paths, same-user units, ordinary files and shared
mounts. No macOS or other provider is wired. Tests never access a user
keychain, real credential mount or live data directory.

Provision a fresh random 32-byte key per scope and positive key version.
`vaultScope.credential` names the credential by the SHA-256 of the JSON
scope and decimal version. No key in the workspace, server data directory,
database, backups, argv, logs, environment or worker. The independent
authority must enforce key uniqueness, revoke old versions and rotate
before [Go's AES-GCM limit](https://pkg.go.dev/crypto/cipher#NewGCMWithRandomNonce)
of 2^32 seals per key, including failed writes and index seals.

### Operations and invalidation

Only the owner side may list metadata. Each create, replace, remove and
use needs its own verified transaction and live access checks. Match
`ownerproof.Transaction` to the exact name, canonical entry UUID and
positive version for existing entries. Creation assigns a new UUID and
version 1. Replacement advances its version. Removal invalidates the ID
even if the name is reused. Saving grants no permission to execute.

For a direct command, `Owner.selectSaved` freezes the selection and
supersedes the ad hoc decision before review. Pass that selection and
new decision through owner verification. Require the committed
[one-time decision](#one-time-decisions) before use and a receiver permit
before execution. The isolated test substitutes its own owner and consumer.
`vault.use` checks the current scope, selection, request and decision under
lock. Only the existing private stdin path receives a value. There is no
raw read, deferred reservation, export or retry on uncertain execution.

### Snapshots and recovery

The custodian keeps up to 128 entries in a private directory outside Stage.
Each value and the complete catalog use AES-256-GCM with a fresh random
nonce per seal. Associated data binds the format, scope and key version,
plus entry UUID, name and version for a value or snapshot UUID for the
catalog. Each mutation syncs a new immutable file and its directory before
conditionally advancing the protected head (key version and snapshot UUID).
Only independent enrollment can assign the initial empty head. Missing
state never means empty. An uncertain advance locks the instance. Keep both
files until the authority confirms the winner. Removal of obsolete files is
best effort. Treat backups and orphan files as sensitive until expired.

- On lock, restart or provider loss discard the instance, revoke pending
  reviews and recover receipts. Reopen only under fresh authorization.
  Restore only the exact current ciphertext with its matching external
  key and rollback-resistant head. Never restore the head from the backup
  or search old snapshots for one that opens.
- Rotation requires the old and fresh higher-version keys together.
  Re-encrypt all entries, bump every version and publish once. Retire the
  old credential after confirming the new head. Revoke prior selections
  and approvals. Do not retry an ambiguous publication.
- If the current key, head or snapshot cannot be recovered independently,
  existing entries are unavailable. Revoke the old enrollment, advance
  the protected generation, re-enroll and supply new values. Never
  regenerate a missing key in place or roll the generation back.

## Worker observation receipts

`observation_producers` records the committed cursor per machine and
producer. One producer is active per machine, and superseded producer IDs
stay recorded to fence replay. A record's effects and cursor commit in one
write. A rejected record, such as one for a retired connection, advances
the cursor with a code in `observation_dispositions`. A gap disposition
also records the time range and the loss count as decimal text to preserve
the full unsigned range. Dispositions store metadata only. A failed write
stops advancement at the last committed record. A retry after a lost reply
returns the committed cursor and skips applied records. A record's inbox
entries and their push jobs commit with it
([Notification receipts](#notification-receipts)).

The worker's outbox and cached compose inputs live under its own config
directory. The database copy carries the server's observation receipts
and task effects, so the server can recognize replay after a cutover.
If a restored receipt is behind the worker's released cursor, the main
advances it and writes a `receipt_rollback` disposition in the same
transaction. The disposition records the exact count of unavailable
records through the released cursor. The main requests a resample.
[Worker observation files](runtime.md#worker-observation-files)

## Queue

`jobs` holds one-shot background jobs ([ADR 0004](adr/0004-queue-port.md)).
Rules enqueue through a scoped Store, so a job commits with the change it
follows; `internal/jobs` claims and runs it
([runtime](runtime.md#background-jobs)). Web Push delivery and
[run stops](#run-stop) use it.

- **Arguments are ids.** Titles, endpoints and keys are read when the job runs,
  and `last_error` names no endpoint.
- **States:** `available`, `running` (with `lease_until`), `done`,
  `discarded`. Live means the first two.
- **Claim** takes due jobs of the asked kinds, oldest `run_at` first:
  available ones, and running ones whose lease ended. Each claim increments
  `attempt`.
- **Fencing:** complete, fail and release match `(id, attempt)` on a running
  job, else `ErrJobLost`, and the caller's transaction rolls back.
- **`machine_id`** makes it a machine job
  ([ADR 0041](adr/0041-events-commands-and-many-servers.md)): claims and
  `NextDue` skip it unless the caller names that machine. Null: anyone runs it.
- **`unique_key`** allows one live job per kind and key (partial unique index).
- **`expires_at`** is when the job stops being worth running; the runner
  discards it then.
- **Times** come from the caller, never the engine's clock.
- A [data copy](#data-copy-and-cutover) takes the jobs along: pushes still
  waiting at the cutover go out from the target, within their maximum age.

## Machine load

`machine_load` holds each machine's readings by the minute
([ADR 0038](adr/0038-machine-load.md)): per resource the sum, count and peak
in percent used, so minutes add up to any longer step and the average counts
readings, not minutes.

- The server collects readings in memory (`machineload.Tracker`) and `Add`s
  them every 5 minutes and at shutdown. `Add` adds to a stored minute, so one
  that a restart split stays whole. A crash loses at most 5 minutes.
- Rows older than 7 days (`db.LoadKeep`) go hourly. A removed machine's rows
  age out the same way.
- `Store.MachineLoadHistory` groups minutes, with those not stored yet, into
  steps. The runs beside them come from the same spans as [Stats](#stats),
  narrowed to the viewer's visible work; they are not stored.

## Transactions and locking

### SQLite

- Every `Write` is `BEGIN IMMEDIATE` (`_txlock=immediate`): it takes the
  database write lock at its first statement, so writes run one at a time.
  Read-check-write code is atomic because of it (tree rules say so).
- WAL, `synchronous(NORMAL)`, `foreign_keys(1)`, `busy_timeout` 10 s: a writer
  that waits longer gets `SQLITE_BUSY`, an internal error.
- `Write` rolls back on error or panic, so the lock is never left held.
- `Read` is a deferred transaction on its own pool of `query_only`
  connections (`_txlock=deferred`). It takes no write lock and never blocks a
  writer (WAL); a write inside it fails (`SQLITE_READONLY`). The pool keeps 8
  idle connections, so concurrent readers do not reopen them.
- **File modes.** Opening creates a missing `stage.db` as `0600` and drops
  group and other access from an existing `stage.db`, `-wal` and `-shm`
  owned by this user (SQLite creates the last two with the database's mode).
  A file it cannot tighten (another owner, a volume that refuses `chmod`) logs
  a warning and the server starts. A symlinked `stage.db` is opened, but its
  target's mode is left alone and a loose one is logged. The read-only
  `stage db copy` source is never changed. Another account or container user
  that reads `stage.db` through its group loses that access at the next start.
- The server logs one warning when the data dir has group or other bits. It
  does not refuse: Docker and Kubernetes volumes often have them. Shared
  access still requires `0700`
  ([runtime.md](runtime.md#shared-setup-and-owner-recovery)).

### Postgres

- Every `Write` is READ COMMITTED. There is no global lock: no table lock,
  no advisory lock per write.
- Each use case that reads, checks and writes takes the lock or constraint
  that makes it atomic, below. Locks are explicit: the rule calls the
  repository's `Lock` (`Machines`, `Connections`, `Trees`, `Tasks`,
  `Schedules`) before its first checked read. The adapter takes
  `SELECT ... FOR NO KEY UPDATE` in ascending id, which serializes writers
  of the row without blocking foreign-key checks on it (inserting an event
  or a need never waits on it). A new use case of this kind adds its row to
  the table and a concurrency case to `storetest`.
- **Lock order** (prevents deadlocks): machine, connection, tree, task
  (ascending id), schedule. A use case that needs several takes them in this
  order. Derived writes can still update a row out of order (a task's
  transition marks its tree's recorded work after the task lock); a deadlock
  that causes is detected and retried.
- **Retry:** `Write` reruns `fn` after a serialization failure (`40001`) or
  deadlock (`40P01`), up to 3 runs in all with a short jittered backoff, then
  returns the error. `fn` has no effects outside the transaction (external
  effects already go through launch checkpoints), and every `Write` closure
  in `internal/db` resets the results it captures at its start, so a rerun
  starts from scratch. Other errors never rerun.
- `Read` is a `REPEATABLE READ READ ONLY` transaction: one snapshot across
  its statements, and a write inside it fails (`25006`). It is never retried:
  a transaction that only reads cannot fail to serialize at this level.

| Use case | Store entry (today) | Invariant | Postgres | `storetest` case |
| --- | --- | --- | --- | --- |
| Launch claim | `TransitionTask` (begin attempt) | one attempt begins per task and attempt number; current acceptance checked and inputs pinned atomically | task row lock; unique `(task_id, attempt)` | `ConcurrentLaunchClaim` |
| Launch blocks | `BlockLaunch`, `HoldScheduled`, `RejectAttempt` | recorded only on a backlog task unchanged since the launch read it; one event per reason; a manual claim or confirmed launch deletes the row, an automatic claim keeps it | task row lock | `LaunchBlockBackoffAndEvents`, `LaunchBlockAfterRejection`, `LaunchBlockEndsWithEligibility` |
| Release and schedule runner picks | `LaunchableForConnection`, `DueForConnection` | each item launches once | the launch claim's row lock decides; the runners stay reconcilers under Leases (#409), not Queue jobs ([ADR 0004](adr/0004-queue-port.md#loops)) | `ConcurrentLaunchClaim` (the claim decides) |
| Acceptance | `ChangeAcceptance`, `ReportTask` (both complete through `completeTx`; reopen without a revision acts on the current one) | one revision sequence per task; idempotent `requestId` | task row lock before the request lookup; unique request key as a backstop | `ConcurrentAcceptance`, `ConcurrentAcceptanceRequestID` |
| Tree mutations | `CreateTree`, `UpdateTree`, `SetTreeStatus`, `DeleteTree`, `DissolveTree`, `AddToTree`, `RemoveFromTree`, `SetNeeds` | no cycles; a task in at most one tree; needs within the tree | `lockTreeWork`: the named trees and the trees of the tasks involved, then the tasks (the task, its needs, the members joining), before any check; a task that moved meanwhile gets its new tree locked too | `ConcurrentNeedsSerialize`, `ConcurrentNeedsCycle`, `ConcurrentTreeMembership`, `ConcurrentNeedsAndRemoval`, `JournalMoveAndAppendSerialize` |
| Tree completion | `FinishedTree`, in the unit of work of a completion that notifies | of concurrent last completions, exactly one finishes the tree (`tree_completed`) | tree row lock before the members are read. The acceptance already holds it: it marks the tree's recorded work | `ConcurrentTreeCompletion` |
| Schedule fire | `FireSchedule` | one spawn per fire time | schedule row lock; next fire advanced in the same transaction | `ConcurrentScheduleFire` |
| Job claims | `ClaimJobs` | a due job goes to one worker; a stale worker's outcome counts for nothing | `FOR UPDATE SKIP LOCKED` in the claim; outcomes match `(id, attempt)` on a running job | `ConcurrentJobClaims`, `JobsLease` |
| Note edits | `UpdateNote`, `TickNote`, `DeleteNote` | a write that names an older revision is refused (409 `note_changed`); edits, appends and ticks apply to the text as it is | note row lock before the read | `ConcurrentNoteAppend` |
| Machine color assignment | `RedeemJoin` (new pairing or enrollment) | concurrent registrations use the least-used effective preset in their team | `Machines().ColorsForUpdate` locks the team row before reading colors | `ConcurrentMachineColors` |
| Connection switch | `SwitchInstance`, `RetireConnection`, `ForgetConnection`, `RetireAndForget` | at most one active connection per machine and kind; identity unique per machine | the machine row lock; partial unique indexes | `ConcurrentConnectionSwitch` |
| Journal append | `AppendNote` | `requestId` idempotent per owner; same key with other content is 409 | the owner's row lock (task or tree), then read, compare, insert; unique `(owner, request_id)` as a backstop | `JournalConcurrentRetryAndPagination`, `ConcurrentNoteRequestIDConflict` |
| Pairing redeem | `RedeemPairing` | a code redeems once, before expiry | `RedeemablePairing` locks the live code with `FOR NO KEY UPDATE` before checking host identity. Concurrent losers see a spent code. | `RedeemPairingConcurrentSingleWinner`, `TeamJoinConcurrentSingleWinner` |
| One-time decisions | `SecretUseStore` | one review spend and receiver permit | task row lock, unique open attempt and execution ID, conditional update | `SecretUseReplay` |
| Launch checkpoint | `SaveCheckpoint` | checkpoints of one attempt apply in order | one `UPDATE ... WHERE revision = $expected`: a stale writer updates no row (409) | none yet |
| Teams reconciliation | migration 0088 (`backfill.Cutover`) | the default team and scope mappings run once; the marker commits with them | goose's Postgres session lock (one migrator), the installation row lock, then the marker read | `TestTeamsCutoverConcurrentStartups` (Postgres) |
| Team accounts | `auth` claim, team invitations, acceptance, redemption, role changes, removal, disable | one claim; a team invitation used once; a team keeps an active admin; a first-admin invitation is useless after activation | `InstallationForUpdate` before every check | `auth` `TestTeams*` races (both engines) |
| Project identity | inventory refresh, resolve/apply, bind/unbind, primary, decline, merge, split and dismissals | placement sees all connections and serializes with evidence and binding changes | `Projects().LockIdentity` first. SQLite single writer, Postgres transaction advisory lock | `ConcurrentImportAcrossConnections` |

Each row's lock was checked to matter: with it removed (for tree completion,
with the recorded-work update removed too), its `storetest` case fails on
Postgres. On SQLite the single writer keeps every invariant,
so these cases pass there by construction; they bite on an engine without a
global lock. The Postgres test engine opens its whole pool before a case
runs, so racers overlap instead of waiting on connection dials.

## Single owner

One server owns one database, on either engine. A second owner would run
duplicate schedulers, sync and launches.

- **SQLite:** the data-dir `stage.lock` ([runtime.md](runtime.md#ownership-and-locks)).
  `stage.db` must sit on a local filesystem.
- **Postgres:** a session advisory lock (`pg_try_advisory_lock` on one fixed
  64-bit key, `ownerLockKey` in `ownership.go`) on a dedicated connection held
  for the process lifetime, taken right after the data-dir lock and before
  migrating. Held by another session: `Acquire` returns `store.OwnedError`
  naming the holder's `application_name` (`stage <instanceId>`, from
  `postgres.Options`), and the server exits 75, like a held data dir. The
  lease pings its connection every 5 s; a failed ping closes `Lost()`, and
  `serve` stops with `store.ErrOwnershipLost` (exit 1) rather than keep
  running unowned.
- Two servers with different data dirs on one Postgres database: the second
  exits 75. "One replica" ([ADR 0002](adr/0002-machines-and-workers.md),
  [runtime.md](runtime.md#remote-main-server-and-workers)) holds on both
  engines.

## Encodings

| Value | SQLite | Postgres |
| --- | --- | --- |
| Timestamps | TEXT, fixed-width UTC `2006-01-02T15:04:05.000000Z` (lexical order is time order); Go clock via `stage_now()`, schema defaults `strftime` (ms) | `timestamptz`; Go-supplied values; adapter stamps `clock_timestamp()` (advances within a transaction, like `stage_now()`); defaults `now()` |
| Precision | microseconds | microseconds |
| JSON (queried) | TEXT, read with `json_each` / `json_extract` | `jsonb` |
| JSON (evidence: bytes must survive) | TEXT | `text`, never `jsonb` (it reorders keys and drops whitespace) |
| Booleans | INTEGER 0/1 | `boolean` |
| Integer IDs | `INTEGER PRIMARY KEY AUTOINCREMENT` (never reused) | `bigint GENERATED BY DEFAULT AS IDENTITY` (BY DEFAULT so the copy keeps IDs) |
| Seeded IDs | default user 1, local machine 1 | the same rows and IDs |
| Go-generated UUIDs, request keys | TEXT | `text` (`uuid` only for a column that holds nothing but Go UUIDs) |
| Blobs | `BLOB` (attachments and shared skills up to 10 MiB, 32-byte secret hashes) | `bytea` with the same `CHECK`s |

- The port boundary truncates `time.Time` to microseconds in UTC, so a
  value round-trips equal on both engines.
- Which JSON columns are evidence and which are queried is decided per column
  under [JSON columns](#json-columns) (#402; the #403 baseline follows it).
- Business rules never depend on the SQL clock; time comes from Go.
- `jsonb` keeps values, not bytes: keys come back reordered and whitespace
  normalized. Queried columns decode to the same values; only the evidence
  columns (`text`) keep bytes.
- A port field that carries a time as text (`HarnessConnection.RetiredAt`,
  `ForgottenAt`) reads in the SQLite format on both engines.

## Errors

The adapter maps engine errors to `db` errors; rules map those to
`ConflictError` or `InvalidError` with their messages, as today.

| Condition | SQLite | Postgres | Result |
| --- | --- | --- | --- |
| Unique violation | `SQLITE_CONSTRAINT_UNIQUE`, `SQLITE_CONSTRAINT_PRIMARYKEY` | `23505` | unique violation (the rule decides the 409) |
| Foreign-key violation | `SQLITE_CONSTRAINT_FOREIGNKEY` | `23503` | foreign-key violation (the rule decides 404 or 409) |
| No row | `sql.ErrNoRows` | `pgx.ErrNoRows` | `ErrNotFound` |
| Lock wait exhausted | `SQLITE_BUSY` | | internal error |
| Serialization failure, deadlock | | `40001`, `40P01` | retry policy ([Postgres](#postgres)), then internal error |
| Context ended | context error | `57014` or context error | the context's error |
| Anything else | | | internal error, unchanged |

## Search

Two searches, through `TaskFilter.Q` (tasks: title or prompt) and
`JournalQuery.Q` (journal: text). There is no separate port object: the `Q`
fields are the Search capability, and each adapter builds the predicate in
its `search.go`, inside the same query as the other filters, the ordering
and paging. (Thread search was removed with API v3.)

- **Fixed on both engines:** the filters, the ordering (tasks
  `created_at DESC, id DESC`, or `accepted_at DESC, id DESC` with
  `Sort: completed`; journal `id DESC` with its cursor), paging (task and
  tree lists by keyset on the sort key and id, `TaskFilter.After`/`Limit`
  and `TreeFilter.After`/`Limit`, with `Count` for the total; contract tests
  `storetest` `ListTaskPages`, `ListTreePages`),
  substring matching, every character matched literally (`%`, `_`, `\`,
  `"`), and case-insensitive matching, non-ASCII included. Nothing ranks.
- **May differ:** relevance, if a search ever ranks (ties always break by
  id, so ordering stays deterministic), and case folding at the edges of
  Unicode (FTS5's folding, Go's `strings.ToLower` and the Postgres ctype
  disagree on rare characters).
- **SQLite:** FTS5 external-content tables with the trigram tokenizer
  (`case_sensitive 0`, no diacritic removal): `tasks_fts(title, prompt)` over
  `tasks` and `journal_fts(text)` over `journal_entries` (migration 0029). A
  query of 3 or more characters is one FTS5 phrase (`MATCH '"..."'`, `"`
  doubled), which the trigram tokenizer matches as a substring. Shorter
  queries cannot form a trigram: they fall back to
  `stage_lower(col) LIKE stage_lower(?) ESCAPE '\'`, where `stage_lower` is a
  registered Go function (Unicode `strings.ToLower`; SQLite's `lower()` folds
  ASCII only), and scan.
- **SQLite index upkeep: triggers.** `AFTER INSERT`, `AFTER DELETE` and
  `AFTER UPDATE OF` the searched columns keep the FTS tables in step with
  every write path (repositories, imports, cascades, SQL migrations). They
  maintain a derived index, not a business rule, so they stay in SQL (unlike
  [journal events](#journal-events)). A migration that rebuilds `tasks` or
  `journal_entries` must recreate the six `*_fts_*` triggers and run
  `INSERT INTO x(x) VALUES ('rebuild')`; `TestSearchIndexFollowsWrites`
  checks the triggers and FTS5's `integrity-check` at the head.
- **Postgres:** the `pg_trgm` extension and GIN `gin_trgm_ops` indexes on
  `tasks.title`, `tasks.prompt` and `journal_entries.text` (migration 0029);
  `ILIKE ... ESCAPE '\'` substring matching, which the indexes serve for
  queries of 3 or more characters (shorter ones scan). `pg_trgm` is a
  trusted extension: the migrating role needs to own the database or hold
  `CREATE` on it.
- **Postgres locale:** `ILIKE` and `pg_trgm` fold case with the database's
  ctype. Non-ASCII case-insensitivity needs a UTF-8 ctype with Unicode case
  mapping: the builtin `C.UTF-8` provider, ICU, or a libc UTF-8 locale. A
  database with ctype `C` or `POSIX` folds ASCII only; nothing checks this
  at startup. Test databases use the builtin `C.UTF-8` provider
  (`pgtest.Locale`).
- **Contract tests** (`storetest` `Search*`): substring hits in title and
  prompt, ASCII and non-ASCII case-insensitivity, literal metacharacters and
  quotes, 1 and 2 character queries, other filters still applying, the
  ordering, journal paging by cursor, and edits and deletes changing what
  matches.

## Migrations

- **Tool:** goose, migrations embedded per engine:
  `internal/db/sqlite/migrations` and `internal/db/postgres/migrations`, both
  tracked in `goose_db_version`.
- **Shared versions:** a schema change adds `NNNN_name.sql` (or a Go
  migration) with the same version and name in both dirs.
  `TestMigrationVersionParity` fails otherwise.
- **Postgres baseline:** one migration at the SQLite head when the Postgres
  adapter landed: `0028_baseline.sql` (#403). It creates the current schema
  natively (`timestamptz`, `jsonb`, `bytea`, identity, partial and expression
  indexes, `CHECK`s), with SQLite's seeded rows and IDs, without the legacy
  columns and compatibility triggers
  [#402](#legacy-columns-and-compatibility-triggers) drops; #417 drops them
  from SQLite first, so the two heads match. Versions below it are
  SQLite-only history; the parity test compares versions from the baseline
  up.
- **Shared migrations since the baseline:** 0029 search indexes (#404);
  0030 `claude_settings` (#372): each machine's Claude Code setup
  (`binary_path`, the claude command name or path, `''` for the default
  lookup, not `binary`, a reserved word on Postgres; `config_dir`, the
  config directory Claude reported at the last connect, the connection's
  identity that health checks; `disconnected`; `updated_at`). No row reads the defaults and the first save inserts one,
  so neither engine seeds it. 0031 `codex_settings` (#384): each machine's
  Codex setup (`binary_path`, the Codex CLI, `''` for `codex` on PATH;
  `connected`, set by connect and cleared by disconnect; `updated_at`),
  unseeded the same way. 0032 `no_default_harness` (#420, contract, ADR 0007
  decision 12): drops the T3-only `threads` mirror (every harness's observed
  state is in `execution_observations`; run span, origin title, last-word
  preview and tree activity derive from it) and deletes the seeded T3
  connection 1 when it was never configured (no identity, no T3 token,
  default settings, not the default connection) and no row references it
  (tasks, schedules, session identities, bindings, external
  projects, imports, launch destinations). A fresh install therefore has no
  connection: the first pairing or connect creates one. A paired or used
  connection 1 stays. Its `t3_connection` row (keyed by machine) stays for
  the next pairing. Tests: the step-wise scenarios on both engines (unused
  connection removed; paired, stamped, default, referenced and bound kept)
  and `TestFreshInstallHasNoConnection` (`dbtest.FreshEngine`, both
  engines); `dbtest.Reset`/`Engine` seed connection 1 for the suites that
  need a T3 connection.
  0033 `launch_options` (#420, expand): a worktree becomes a harness launch
  option. Each task's and schedule's `workspace` of type `worktree` adds
  `{"id":"worktree","value":true}` to its `execution_config` options on a
  Claude Code, OpenCode or T3 connection (Codex has none); on T3 it also
  adds its non-empty `baseRef` and `branch` as text options, a
  predecessor-based workspace's stored fallback included. Unfinished launch attempts (`prepared`, `unconfirmed`)
  get the same options in their intent's config, so recovery keeps the
  worktree. An option already set is kept. Each predecessor-based task
  that can still start (backlog, failed, interrupted or cancelled, not
  archived; finished history gets none) gets one `task_event` journal entry naming where its worktree now
  starts, and that the handoff carries the predecessor's branch: T3 from
  its `baseRef`; a T3 task with no stored `baseRef` (it carries `worktree`
  without one, which T3 rejects at launch) that a base ref must be set
  before it starts; Claude Code and OpenCode the harness default. 0034
  `drop_workspaces` (#420, contract): drops `tasks.workspace`,
  `schedules.workspace` and `task_launch_bases`. Tests: the step-wise
  scenarios on both engines (each harness kind, root and worktree, T3
  predecessor tasks with and without a stored base ref and their journal
  text, attempts, schedules; columns and table gone).
  0035 `drop_settled` (API v9, contract): converts task state `settled` to
  `done`, using `settled_at` only when `finished_at` is null. Current acceptance
  IDs stay as recorded, so accepted tasks stay completed and reopened tasks
  remain unaccepted. Task event state columns and notification events map to
  `done`, while event details, journal text and stored acceptance evidence
  and request bytes stay intact. Both engines remove the `settled` preference
  entry, preserving the order of the rest and allowing an empty array.
  Both remove `settled` from the task and notification CHECK constraints and
  drop `tasks.settled_at`. Postgres uses a new preference column default
  `["needs_input","failed","done"]`. SQLite keeps its original default literal
  `["needs_input","failed","done","settled"]`. The preferences singleton already
  exists, and reads filter by `NotificationEvents`. SQLite rebuilds tasks and
  notifications with their ID sequences and indexes, restores the task FTS
  triggers and rebuilds the FTS index. Paired migration tests seed 0034 data
  and check normalization, retained acceptance, preference ordering and
  identical evidence bytes. SQLite also checks title search, foreign keys and
  subsequent ID allocation.
  0036 `harness_setup` moves public settings, opaque secrets and sync status
  into generic machine-and-kind tables. Both engines copy and compare row counts
  and values before dropping `t3_connection`, `opencode_settings`,
  `claude_settings` and `codex_settings` in the same transaction. Settings data,
  sync timestamps and partial credentials survive even without an active
  connection. The unconfigured local baseline documents become empty objects,
  with defaults supplied by their modules. Connection rows and references are
  untouched. The additive 0037 `connection_facts` migration adds nullable
  `last_known_facts` to each connection. The server saves sanitized display
  facts from a connected status response and can read them without contacting
  the worker. Older connections begin without a snapshot. A replacement starts
  its own snapshot, and a forgotten connection's snapshot is excluded from reads.
  Paired migration 0038 `project_identity` backfills the new shape before
  dropping the superseded columns and table in the coordinated layer 07
  upgrade. See [Project identity](#project-identity).
  Paired migration 0039 `observation_producers` adds durable worker observation
  receipts on SQLite and Postgres. Existing task and observation data is
  retained. The receipts are included in `db copy`. Update the main server
  and workers together.
  See [Worker observation receipts](#worker-observation-receipts).
  Paired migration 0040 adds durable installation and shared account state.
  Existing installations start personal unless opted in. First-admin claim
  binds a local identity to user 1 and keeps existing creator references,
  accepted evidence and worker pairings. The persisted mode advances from
  personal through setup pending to claimed.
  Paired migration 0041 `access_audit` adds durable access-management events
  on SQLite and Postgres. An event records an action, the account or local
  installation owner who performed it, the affected account or grant ID
  when applicable, and its time. The account service writes the event in
  the same transaction as the change. Audit rows carry no addresses or
  credential material. Grant IDs survive copy as historical references.
  Since 0083 a team action also records its team ID.
  The migration also enforces a single unconsumed, unrevoked password
  reset per account. Reissuing revokes the outstanding row, including an
  expired one, before inserting the replacement.
  Paired migration 0043 `notification_recipients` adds account receipts,
  notification filters, and browser session bindings on SQLite and Postgres.
  It copies existing read times and the saved filter to user 1 and removes
  unclaimed push endpoints from already opted-in installations. The legacy
  columns stay available during the expansion.
  See [Notification receipts](#notification-receipts).
  Paired migration 0044 `work_attribution` adds nullable attribution
  columns to task events, journal entries, acceptances, execution attempts
  and schedule runs. The text columns carry a structured actor and separate
  cause and machine provenance. A null stamp reads as historical. Existing
  creator IDs, journal text and acceptance evidence bytes are preserved.
  Database copies preserve actor stamps and the user IDs they reference.
  Paired migration 0045 `workspace_refresh` adds nullable last-success
  and failure fields to each harness connection. A complete snapshot and
  its success time commit together. An unsuccessful read updates only the
  failure field. Existing inventory remains available as last-known data
  until the next successful refresh supplies a timestamp.
  Paired migration 0048 `project_groups` adds catalog membership, a
  membership revision and an attribution stamp to each external workspace.
  It seeds exact manual and original import bindings and automatic joins
  corroborated by a strong key on an anchor of the same project. Existing
  exact historical associations can seed other rows. The
  revision and stamp belong to membership. Catalog-created project IDs
  support the same history, aliases and snippet scopes as other projects.
  Copies carry the membership columns and project IDs without a transform.
  Paired migration 0049 `project_event_attribution` adds a nullable
  `attribution` stamp to `project_events` and allows type
  `workspace_added`. SQLite rebuilds the table to change its CHECK,
  preserving IDs and the sequence. Existing events keep a null stamp.
  Paired migration 0050 `workspace_blocked_reason` adds
  `external_projects.blocked_reason` (text, default `''`): why the harness
  will not start a session in a listed workspace, from the latest complete
  inventory. Each complete refresh rewrites it, so existing rows need no
  backfill and copies carry it unchanged.
  Paired migration 0051 `task_state_revision` adds
  `tasks.state_revision` (integer, default 0) and nullable
  `tasks.answered_revision` for first answer wins
  ([ADR 0013](adr/0013-tree-steering.md#first-answer-wins), now
  [ADR 0018](adr/0018-remove-tree-steering.md#first-answer-wins)). Every real
  state transition bumps `state_revision` in its journal write
  (`addTaskEventType`, from != to); a guarded send or respond (the app's, [ADR 0021](adr/0021-agent-session-reads.md)) sets
  `answered_revision` in the same write as its event. Existing rows start
  at 0 and unanswered; copies carry both unchanged.
  Paired migration 0052 `tree_steering` adds `tree_steerers` and
  `steering_events` ([Tree steering](#tree-steering-removed); dropped by 0061). New tables, no
  backfill; copies carry both with their id sequences.
  Paired migration 0054 `notification_holds` adds `notification_holds`,
  `task_trees.steering_hold_seconds` (integer, default 300, checked 0 to
  3600) and nullable `notifications.note` ([Tree steering](#tree-steering-removed);
  dropped by 0061).
  Existing trees take the default; no backfill; copies carry them.
  Paired migration 0055 `steering_finish` adds nullable
  `tree_steerers.finish_event_id`, `final_state_revision` and `completion`
  (`completed` or `skipped`) for tree finish ([Tree steering](#tree-steering-removed);
  dropped with the table by 0061).
  Existing bindings start null (unfinished, undecided); copies carry them.
  Paired migration 0056 `notification_subjects` widens the
  `notifications.event` check to `needs_input`, `failed`, `ready`,
  `completed`, `tree_completed`, `schedule_started`, `schedule_skipped` and
  `done`, and adds nullable `notifications.tree_id` (`task_trees`) and
  `schedule_id` (`schedules`), both `ON DELETE SET NULL`. SQLite rebuilds
  the table (rows, 0054's `note`, id sequence and indexes kept); Postgres swaps the
  constraint. Each saved `notification_preferences.notify_events` gains
  `completed`, `tree_completed` and `schedule_skipped` where missing
  (appended in SQL, order kept). Keys and tags add `tree:<id>`/`tree-<id>`
  and `schedule:<id>`/`schedule-<id>`, with `/trees/<id>` and
  `/schedules/<id>` URL fallbacks once the subject is deleted.
  Paired migration 0057 `task_sessions` records a scoped session per task
  attempt. The primary key is `(task_id, attempt)` and `session_id` is
  unique across current and past attempts. The migration backfills each
  current link using its existing `launch_attempt` and
  `COALESCE(launched_at, created_at)`. Earlier links already superseded
  before the migration may be unavailable. Task confirmation and linking
  update history in the same transaction as the current pointer. Deleting a task cascades to its history. Database copies
  preserve the rows and timestamps.
  Paired migration 0058 `machine_update_policy` adds
  `machines.update_policy` (text, default `notify`, checked `off`,
  `notify` or `auto`): the worker update policy of each machine, set by
  `SetMachineUpdatePolicy` (a machine not removed). Existing machines take
  the default; no backfill; copies carry it.
  Paired migration 0059 `agent_claims` adds `agent_claims` and
  `tree_agent_claims` ([Agent-run tasks](#agent-run-tasks)). New tables,
  no backfill; copies carry both with their id sequences
  (`tree_agent_claims` dropped by 0066).
  0060 `handoff_always_on` (API v9, contract, [ADR
  0017](adr/0017-handoff-always-on.md)): handoff is always on. Each task
  saved with `handoff` off that has needs and can still start (backlog,
  failed, interrupted or cancelled, not archived) gets one `task_event`
  journal entry saying its next launch or claim brief carries each need's
  accepted result; then `tasks.handoff` is dropped. Nothing replaces the
  column, so one migration stops its reads and drops it, as 0034 did.
  Tests: the step-wise scenarios on both engines (each state, archived,
  without needs, handoff on; column gone).
  Paired migration 0061 `drop_tree_steering` contracts tree steering
  ([ADR 0018](adr/0018-remove-tree-steering.md)): it drops
  `notification_holds`, `steering_events`, `steering_launch_context` and
  `tree_steerers`, the columns `task_trees.steering_hold_seconds` and
  `notifications.note`, and deletes the snippet named `steering-playbook`.
  Historical `steering_*` tree journal rows stay. Roll forward only; the
  dropped data is gone.
  Paired migration 0062 `optional_connection` makes `tasks.connection_id`
  and `schedules.connection_id` nullable with no default
  ([ADR 0019](adr/0019-tasks-without-a-connection.md)): a task or schedule
  may name no harness connection. Expand only: existing rows keep their
  connection, and copies carry nulls unchanged. SQLite rebuilds both tables
  (ids, sequences, indexes, the task search triggers and the FTS index
  kept); Postgres drops the constraint and default. Task reads left-join
  the connection (`harness` null, `connectionActive` false). Tests: the
  step-wise scenarios on both engines (rows kept, null inserts, foreign key
  kept, SQLite search) and the `NoConnection*` contract cases.
  Paired migration 0063 `drop_start_at` (API v9, contract, [ADR
  0020](adr/0020-remove-one-shot-start.md)): one-shot starts are gone.
  Each task with `start_at` set and no `started` schedule run (a user's
  one-shot start) gets one `task_event` journal entry naming the time it
  no longer starts at, in UTC; a task a fire spawned keeps its run and the
  scheduler still launches it (a pending launch is derived from
  `schedule_runs`, no new column). Then `tasks_due_start_idx`, the
  `tasks_start_pair` check and `tasks.start_at` and `start_tz` go.
  Postgres drops them in place; SQLite rebuilds `tasks` (the check is part
  of the table, as in 0035) and restores its indexes, FTS triggers and id
  sequence. Tests: the step-wise scenarios on both engines (a one-shot
  tree member noted, a spawned task kept and not noted, FTS and the
  sequence intact).
  Paired migration 0064 `drop_adopted` contracts session adoption
  ([ADR 0022](adr/0022-claim-replaces-adoption.md)): it sets
  `recorded_work` on every adopted task, then drops `tasks.adopted`.
  Former adopted tasks keep their session, history, journal and
  acceptance and read as ordinary tasks (empty prompt). No claims are
  fabricated. Roll forward only. Tests: the step-wise scenarios on both
  engines (a done tree member and a backlog task; column gone).
  Paired migration 0065 `run_by` (API v9, expand, [ADR
  0023](adr/0023-run-by.md)) adds `task_trees.run_by` and `tasks.run_by`
  (text, default `stage`, checked `stage` or `agent`) and backfills them in
  SQL, as 0035 and 0060 converted data: a tree becomes `agent` when its
  `start_mode` was `manual`, it had an open `tree_agent_claims` row, or it
  is open with a member overridden to `manual` that is neither completed
  nor archived (so nothing launches after the upgrade that would not have
  launched before); a task's own becomes `agent` when its `start_mode` was
  `manual`. Paired migration 0066 `drop_start_mode` contracts: it drops
  `tasks.start_mode`, `task_trees.start_mode` and `tree_agent_claims`.
  `agent_claims.via_tree` stays. Tree journal rows naming a start mode stay
  as history. Tests: the step-wise scenarios on both engines (the backfill
  rules; columns and table gone).
  Paired migration 0067 `self_reports` adds `agent_claims.self_report`
  (boolean, default false) and `agent_claims.execution_id` (text, null)
  ([Agent-run tasks](#agent-run-tasks),
  [ADR 0016](adr/0016-agent-run-tasks.md#self-report)). Expand only, no
  backfill: existing claims are takeovers; copies carry both columns.
  Tests: the step-wise scenarios on both engines (an existing claim reads
  as a takeover; a self-report row keeps its execution) and the
  `AgentSelfReport` contract case.
  Paired migration 0068 `schedule_run_by` (API v9, expand, [ADR
  0024](adr/0024-schedule-run-by.md)) adds `schedules.run_by` (text,
  default `stage`, checked `stage` or `agent`; every existing schedule
  keeps launching) and widens the `schedule_runs.outcome` check to allow
  `ready`. SQLite rebuilds `schedule_runs` (ids, sequence, attribution and
  `schedule_runs_schedule_idx` kept); Postgres replaces
  `schedule_runs_outcome_check`. Tests: the step-wise scenarios on both
  engines (runs kept, `ready` accepted, other values refused) and the
  `ScheduleRunByAgent*` contract cases.
  Paired migration 0069 `agent_questions` (API v9, expand, [ADR
  0016](adr/0016-agent-run-tasks.md#agent-questions)) adds
  `agent_questions` ([Agent-run tasks](#agent-run-tasks)). A new table, no
  backfill. Tests: the step-wise scenario (one pending per task, checks,
  cascade) and the storetest contract cases on both engines.
  Paired migration 0070 `exclusive_claims` ([ADR
  0025](adr/0025-ready-work-and-exclusive-claims.md)) adds
  `agent_claims.exclusive` (boolean, default false): claims opened before it
  stay shared; new claims are exclusive unless asked otherwise. Expand
  only, no backfill; copies carry it. Tests: the step-wise scenarios on
  both engines.
  Paired migration 0071 `review_policy` (expand, [ADR
  0026](adr/0026-review-policy.md)) adds `task_trees.review` (text, not
  null, default `optional`, checked `optional` or `required`) and nullable
  `tasks.review` (same check; null inherits the tree's). Existing trees
  take `optional` and tasks inherit, today's behavior; no backfill. Tests:
  the step-wise scenarios on both engines (defaults, checks) and the
  `Review*` contract cases.
  Paired migration 0072 `claim_reporters` ([ADR
  0016](adr/0016-agent-run-tasks.md#reporters-sessions-and-evidence)) adds
  `agent_claims.reporter_label`, `reporter_harness` and `reporter_url`
  (text, default `''`) and the `agent_claim_sessions` table. Expand only,
  no backfill: existing claims read no reporter and no sessions. Tests:
  the step-wise scenarios (defaults, one row per session, actor check,
  cascade) on both engines, the copy round trip, and the
  `AgentClaimReporterAndSessions`, `AgentReportEvidence` and
  `AgentReporterValidation` contract cases.
  Paired migration 0073 `run_discarded` (expand, [ADR
  0029](adr/0029-discard-a-run.md)) adds nullable `tasks.run_discarded_at`
  (when a person discarded the task's run and moved it back to backlog).
  While set, `readinessSQL` reads no `ready` (an unaccepted need still
  reads `blocked`) and `releasedSQL` excludes the task, so tree release,
  ready marks and the Ready list hold it; `ApplyTransition` clears it on
  any transition out of backlog. Existing tasks read null; no backfill.
  Tests: the step-wise scenarios on both engines and the `DiscardRun*`
  contract cases.
  Paired migration 0074 `completion_terminal` (data only, [ADR
  0030](adr/0030-one-task-status.md)) moves accepted tasks in
  `launching`, `running` or `needs_input` to `done`, bumps
  `state_revision`, sets a missing `finished_at` and records the system
  task event `completed; follow-up execution no longer moves state`
  first. No schema change. From then on `TransitionTask` refuses an
  accepted task into an active state. The task read adds the current
  session's observed state (derived `status` and `sessionActivity`, not
  stored). Tests: the step-wise scenario and the
  `ExecutionNeverAcceptsNewWork` and `AgentReportOnDoneWork` contract
  cases on both engines.
  Paired migration 0075 `two_outcomes` ([ADR
  0031](adr/0031-two-outcomes.md)) adds `tasks.closed_at`, `closed_by`
  (`user`, `agent` or `system`), `close_reason` and `closed_with_tree`
  (closed by its tree's complete or close; tree reopen clears only those).
  Trees: `status` becomes `open`, `completed` or `closed` (SQLite: add a
  checked column, drop the old one, rename; Postgres: replace the check);
  `closed_at` is renamed `finished_at`, with new `finished_by` and
  `finish_reason`; archive becomes the separate `archived_at` flag. Backfill:
  `done` and `archived` trees read `closed` by `system` (archived ones keep
  `archived_at`), and their unaccepted members are closed with the tree by
  `system`. It drops and replaces the tree status shape in one step: a
  deliberate break of expand-then-contract (no deployed users; ADR 0031).
  A closed task is not an acceptance, so `unacceptedNeedSQL` keeps its
  dependents blocked; `readinessSQL`, `releasedSQL` and schedule spawns
  exclude closed tasks and closed or archived trees. Tests: the step-wise
  scenario on both engines, the copy round trip and the `CloseTree*`,
  `ClosedTree*`, `CloseTaskAndReopen`, `ClosedNeedBlocksDependents`,
  `CompleteTreeClosesTheRest` and `AgentOutcomeRules` contract cases.
  Paired migration 0076 `machine_identity` ([ADR
  0032](adr/0032-machine-identity.md)) adds `machines.fingerprint` (text,
  default `''`, unique when not empty: the worker host's fingerprint),
  `machines.os` (text, default `''`, checked `''`, `macos`, `linux` or
  `other`) and nullable `pairing_codes.target_machine_id` (`machines`: the
  removed machine a code re-pairs). Expand only; existing machines read no
  fingerprint and an unknown OS until their worker joins or reports; copies
  carry them. `RedeemJoin` locks the restored machine row before
  `Restore`. Tests: the step-wise scenario on both engines and the
  `Join*`, `Repairing*`, `RestoredMachineRevivesConnection` and
  `SetMachineOS` contract cases.
  Paired migration 0077 `machine_cli` adds `machines.cli` (text, default
  `''`): the Stage CLI name a remote machine's worker last reported
  (`Stage-Worker-CLI`), written by `Touch` when not empty. Expand only;
  existing machines read `''` until their worker connects, and the API
  infers a name meanwhile. Tests: the step-wise scenario on both engines
  and the `PortTimeMicroseconds` contract case.
  Paired migration 0078 `app_icon` adds the installation's app icon to the
  singleton `preferences` row: `icon_style` (text, default `default`,
  checked `default`, `tile`, `badge` or `tile_badge`), `icon_color` (text,
  default `ink`; a palette id the API checks, so the palette can grow) and
  `icon_initials` (text, default `''`: derived from the local machine's
  label). Expand only; every installation keeps the stock icon; copies
  carry them. Tests: the step-wise scenario on both engines, the `AppIcon`
  contract case and the data copy round trip.
  Paired migration 0079 `app_name_suffix` adds `preferences.app_name_suffix`
  (text, default `''`): the optional app name suffix (`''` names the app
  `Stage`, `work` names it `Stage · work`; the API trims it and caps it at
  32 characters). Expand only; every installation, a customized icon
  included, reads no suffix; copies carry it. Tests: the step-wise scenario
  on both engines, the `AppNameSuffix` contract case and the data copy
  round trip.
  Paired migration 0080 `teams` ([Teams](#teams), #888) adds `teams`,
  the singleton `installation_teams` (the default team and the
  reconciliation marker), `team_memberships`, the invitation scope on
  `auth_grants` (`team_id`, `team_role`, `invitee_user_id`; the open
  invitation index splits into scoped and unscoped) and the team binding of
  agent credentials on `auth_sessions` (`team_id`,
  `membership_generation`). Expand only; every row stays unscoped until
  0081. Go backfill 0081 `default_team` (`backfill.DefaultTeam`) seeds the
  default team and memberships and binds invitations. Tests: the step-wise
  scenarios on both engines (constraint refusals at 0080; claimed with legacy
  account changes between 0080 and 0081, personal and pending at 0081),
  `TestDefaultTeamBackfillSeedsOnce` per adapter, the `Teams*`,
  `TeamInvites` and `TeamAgentSessions` contract cases and the data copy
  round trip.
  Paired migration 0082 `enrollment_keys` ([ADR
  0034](adr/0034-unattended-workers.md)) adds the `enrollment_keys` table:
  `secret_hash` (32 bytes: the key secret's SHA-256), `label`,
  `created_by_user_id` (`users`), `created_at`, nullable `expires_at`
  (never), nullable `max_uses` (no limit; at least 1), `uses` (machines the
  key added, at least 0), `update_policy` (`''`, `off`, `notify` or `auto`)
  and nullable `last_used_at`. Revoking deletes the row. Expand only; no key
  exists until one is created; copies carry them. A key join reads the key,
  then locks the machine its fingerprint names before restoring it or
  rotating its tokens (`DeleteTokens`, `InsertToken`) in the same `Write`;
  a new machine counts its use with a conditional update, so concurrent
  joins never exceed `max_uses`. Tests: the step-wise scenario on both
  engines, the `EnrollmentKey*` and `PairingCodeNeverRotates` contract
  cases, `TestEnrollmentKeyExpires` (SQLite) and the data copy round trip.
  Paired migration 0083 `access_audit_team` (#891) adds the nullable
  `access_audit.team_id` (references `teams`): the team a team access
  action concerns. Existing rows, instance and legacy actions stay null.
  Tests: the step-wise scenario on both engines (existing rows unscoped, an
  unknown team refused) and the `TeamInviteLookups` contract case.
  Paired migration 0084 `team_scopes` ([Team scopes](#team-scopes), #890)
  adds the scope side tables keyed by legacy IDs (enrollment keys
  included), team snippets, default
  connection and notification filters, `task_publications` with
  `task_acceptances.publication_id`, the run initiator and stop columns on
  `execution_attempts` and the verified account on `agent_claims`, plus the
  legacy `(id, link)` unique indexes its coupling keys reference. Expand
  only; every row stays unscoped until 0085. Go backfill 0085 `team_scopes`
  (`backfill.TeamScopes`) runs the scope mapping. Tests: the step-wise
  scenarios on both engines (constraint refusals, deferred tree changes and
  legacy cascades at 0084; a populated upgrade with workers, removed
  machines, codes, catalog evidence and a staged file, rerun unchanged, at
  0085), the legacy project upgrade, the `TeamScopes*` contract cases and
  the data copy round trip.
- **0086 `attempt_team`** (#898, [Start authorization](#start-authorization))
  adds nullable `execution_attempts.team_id` (FK `teams`). Expand only;
  existing attempts stay NULL. Tests: the step-wise scenario on both
  engines (NULL at upgrade, set with an initiator, FK refusal).
- **0087 `run_stop`** (#900, [Run stop](#run-stop)) adds nullable
  `execution_attempts.run_handle` (unique where set), `stop_state`
  (`pending`, `acknowledged`, `unsupported`, `failed`, `stopped`),
  `stop_error_code` and `stop_updated_at`. Expand only; existing attempts
  stay NULL. Tests: the step-wise scenario on both engines (NULL at
  upgrade, unique handles, closed `stop_state`, an automation authorizer
  row kept).
- **0088 `teams_cutover`** (#911, [Teams cutover](#teams-cutover)) is a Go
  backfill (`backfill.TeamsCutover`, no `.sql` file): the one-time Teams
  reconciliation, which stamps `installation_teams.reconciled_at` or stops
  the migration on blocking unscoped rows. No schema change. Tests: the
  step-wise scenarios on both engines (writes of intermediate builds; an
  already reconciled installation), the Teams upgrade tests,
  `TestTeamsCutoverConcurrentStartups` and `backfill.TestCutover`.
- **0089 `machine_colors`** adds checked text columns on `machines`.
  `auto_color` stores the original assignment (default `violet`).
  `color_override` stores an explicit preset or the empty string for automatic
  color. `SetMachineColor` accepts a preset or `auto`, which clears the override
  and restores the original assignment. Renaming, reconnecting, removing and
  restoring a machine preserve both values.
- **0090 `assign_machine_colors`** assigns existing machines a preset per team
  in repeating order `violet`, `copper`, `berry`, `denim`. Machines with active
  connections come first, then idle machines, then removed machines, each
  group in ascending machine ID order. New registrations count each
  nonremoved machine in the same team once by its effective color (override
  if set, otherwise automatic). They take the least-used preset. Among unused colors,
  choose the one farthest from its closest existing color across both themes
  (OKLab distance). Break ties in palette order. Personal registrations use
  the default team.
- **0091 `machine_form_factor`** adds checked text columns on `machines`
  ([ADR 0032](adr/0032-machine-identity.md#form-factor)). `form_factor` is
  what the machine detected, `form_factor_override` the owner's choice; each
  is `laptop`, `desktop`, `server` or the empty string (unknown, or no
  choice). Reads return the override, else the detected one.
  `SetMachineFormFactorOverride` takes a form factor or `auto`, which clears
  the override. Both survive renaming, reconnecting, removing and restoring.
- **0092 `machine_color_presets`** widens the 0089 checks from four presets to
  twelve (adds `coral`, `amber`, `lime`, `fern`, `mint`, `lagoon`, `sky`,
  `orchid`). Saved colors stay and 0090 keeps its four. Postgres replaces the
  constraints; SQLite copies each column into one with the wider check, drops
  the old one and renames, so `machines` is not rebuilt.
- **0093 `machine_icon`** adds text columns on `machines`
  ([ADR 0032](adr/0032-machine-identity.md#icon)). `distro` is the os-release
  ID a Linux machine reports, unchecked so new distributions need no
  migration. `icon_override` is the owner's icon, checked: an operating system
  (`macos`, `arch`, `debian`, `ubuntu`, `windows`), a form factor, or the empty
  string for automatic. It starts as a copy of `form_factor_override`, which
  is no longer read or written; a later migration drops it. `SetMachineIcon`
  takes an icon or `auto`; `SetMachineFormFactorOverride` writes the same
  column.
- **0094 `goals`** adds `goals` and `goal_items` ([ADR 0037](adr/0037-goals.md)).
  The tables are new, so team, visibility and private owner sit on the goal
  row instead of a side table, with the same foreign keys to memberships and
  `project_scopes`. Checks keep `done_at` and `done_by` (`user`, `agent`) set
  together. Items go with their goal; items keep insertion order (`id`).
  Dropped in 0105.
- **0095 `launch_blocks`** adds `task_launch_blocks`, one row per task Stage
  could not start on its own
  ([execution](execution.md#blocked-automatic-starts)): `code`, `reason`,
  `since`, `retry_at` (null: held) and `failures` (behind the backoff). It
  goes with its task. Task reads join it only while Stage would start the
  task (`automaticSQL`, the release and schedule picks' condition), and
  `MarkReady` sweeps the other rows, except a launching task's. No backfill: the next failed launch
  records it.
- **0096 `work_details`** adds `task_work_details` ([ADR 0039](adr/0039-work-details.md)),
  empty. Older tasks read theirs from their results; nothing is backfilled.
- **0097 `jobs`** adds `jobs`, the [Queue](#queue), empty. Only new inbox
  entries enqueue, so stored notifications are not pushed again.
- **0098 `auto_machine`** adds `tasks.auto_machine` (false) and nullable
  `machines.run_limit` (above 0; null no limit)
  ([ADR 0040](adr/0040-auto-machine.md)). Existing work stays on its machine.
- **0099 `project_icons`** adds `icon_key`, `icon_initials`, `icon_color`
  and `icon_image` to `projects` (manual override) and `external_projects`
  (inventory source). Empty values leave existing projects on Automatic.
  Refresh replaces only inventory data. Group reads choose among visible
  listed members and omit image bytes. A separate read checks membership
  and grants again before returning the data URL by its SHA-256 key.
  Uploaded PNG thumbnails are at most 96 pixels per side; inventory data
  URLs are capped at 64 KiB. See [project icons](api/projects.md#project-icons).
- **0100 `machine_jobs`** adds nullable `jobs.machine_id` and queues a
  `machine.stop` job for each stop still pending on a live run, which nothing
  sent again before. They go out once their machine is online.
- **0101 `machine_load`** adds `machine_load`, empty ([Machine load](#machine-load)).
- **0102 `pause`** adds nullable `tasks.pause_when`, `pause_by`,
  `pause_requested_at`, `paused_at`, `pause_with_tree` (0) and
  `task_trees.paused_at`, `paused_by` ([Pause](#pause)). Existing work is not
  paused.
- **0103 `notes`**, **0104 `goals_to_notes`** (Go) and **0105 `drop_goals`**
  replace goals with notes ([ADR 0043](adr/0043-notes.md)). `notes` keeps team,
  visibility and private owner on the row, as goals did; `task_id` clears when
  its task is deleted. `revision` counts changes to the title, text, project and
  task. Checklist items are lines of `body`, read in Go, never stored. 0104
  copies each goal to a note with its id: the goal's note, then its items as
  `- [ ]` lines. A done goal is archived at the time it was done. New ids start
  after the last goal ever added, so an old link never opens another note.
- **0106 `update_alerts`** ([ADR 0045](adr/0045-worker-update-recovery.md))
  adds `update_blocked` to the `notifications.event` check and to every saved
  filter (user and team), and `machines.update_alert`: the update target its
  owner was last notified about (`''` none), set with the notification. SQLite
  rebuilds `notifications`. New machines are inserted with `update_policy`
  `auto`. Existing machines keep theirs, and enrollment keys that named none
  take `notify`, the default they were made with. The event stores no machine
  id: its group is `machine:<id>`, read from the URL.
- **0107 `secret_uses`** adds an empty [one-time decision](#one-time-decisions)
  table keyed by public reference, with a foreign key to the attempt.
- **0108 `elevated_commands`** adds an empty table of
  [commands a person approves](adr/0048-elevated-commands.md), with a foreign
  key to the machine and, for one an agent asked for, to the attempt. A unique
  index allows one open command per attempt. It never holds what a command
  printed or was sent. Ended ones are removed after 90 days. Machines get
  `elevated`, `ask` (default) or `off`.
- **0109 `agent_messages`** adds `agent_message` to the `notifications.event`
  check and to the saved filters (user and team) that have an event other than
  `update_blocked`, so all off stays off, and nullable `text` and
  `request_id` with their [unique index](#notification-receipts). SQLite
  rebuilds `notifications`.
- **0110 `instructions`** adds two empty tables for
  [shared instructions](adr/0052-shared-instructions.md). `instructions` has one
  text per user, with a `revision` that counts its changes. `machine_instructions`
  has a row for each machine whose owner changed its use: `enabled` and `extra`.
  No row is off. Setting another owner for a machine and removing it delete the
  row in the same transaction, so neither a new owner nor a machine that comes
  back starts with it on. What a machine's files are is never stored here.
- **0111 `skills`** adds two empty tables for
  [shared skills](adr/0052-shared-instructions.md). `skills` has each person's
  library, a name once per user, with the repository, folder, branch and commit,
  the hash of the files and the files themselves: `pack`, a compressed tar of at
  most 10 MiB. Only the routes that compare or deliver a skill read `pack`, a
  delivery in parts of 512 KiB. `machine_skills` has a row for each skill on a
  machine. Its `id` is higher each time the skill is added there, so a machine can
  tell adding it again from what it did before. Deleting a skill, setting another
  owner for a machine and removing it delete the rows in the same transaction.
- **No business rules in triggers.** Journal events are written by Go in the
  same `Write` as their cause ([Journal events](#journal-events)). A trigger may only maintain
  engine-internal structures (for example FTS tables), on one engine.
- **Expand, then contract.** Add tables and nullable or defaulted columns;
  backfill; move reads and writes; drop the old shape in a later migration.
  One migration never both drops and replaces a shape that running code reads.
- **Backfills in Go.** Data backfills are goose Go migrations registered with
  the same version on both engines, with no `.sql` file at that version. The
  logic lives once in `internal/db/backfill` (adapters cannot import
  `internal/db`, whose tests import the SQLite adapter): a `backfill.Step`
  (version, name) plus a function over a small query port declared next to
  it. Each adapter implements the port with its SQL and registers a runner
  for exactly `backfill.Steps` in its `goMigrations` (a test per adapter
  checks it); goose runs it in the migration transaction. No backfill before
  the Postgres baseline: `TestMigrationVersionParity` refuses one, and every
  backfill is above the baseline. A backfill below it is SQLite-only history
  and is plain SQL (0027, the #417 legacy backfill).
- **Roll forward only.** No down migrations. A bad migration is fixed by a
  new one. A downgrade restores a backup.
- **Version guard,** per engine with the same numbers: a database newer than
  the binary exits 78 and writes nothing
  ([runtime.md](runtime.md#schema-and-backups)).
- **Locking:** Postgres migrations run under goose's session locker
  (`lock.NewPostgresSessionLocker`: an advisory lock on goose's default key,
  held on a dedicated connection while migrating; the ownership lock uses a
  different key), after the ownership lock. SQLite migrations run under the
  data-dir lock.

### Tests

- `TestMigrationVersionParity` (`internal/db`, `check:go`): reads both
  engine dirs and `backfill.Steps`; versions and names match from the
  Postgres baseline (its lowest version) up. An empty Postgres dir passes.
- `TestStepwiseMigrations`: for every version `v`, `UpTo(v-1)`, seed
  representative rows, `Up(v)`, assert the data. SQLite from version 1
  (`internal/db/stepwise_migration_test.go`, `check:go`); Postgres from
  the baseline (`internal/db/postgres/stepwise_test.go`, `check:postgres`).
  Each engine's `stepwiseMigrations` registry
  holds one or more scenarios per version, a seed and a check; a version
  without an entry fails. Checks query that version's schema directly; where
  a migration's result is also read through `db.Store`, a separate test
  reuses the seed and reads it at the head. The legacy project upgrade tests
  exercise a personal installation from 0046 through workspace pin and group
  backfill, then claim the owner and verify historical links, frozen attempts,
  unresolved work and the existing worker pairing on both engines.
- `TestSchemaParity` (`internal/db/postgres`, `check:postgres`): both engines
  migrated to their heads hold the same tables, columns, nullability,
  primary, foreign and unique keys, with types compared by class (`int`:
  SQLite INTEGER, Postgres integers and boolean; `text`: SQLite TEXT,
  Postgres text, timestamptz, jsonb; `bytes`; `real`). Partial and
  expression indexes are engine-native and not compared. Engine-only objects
  go in its `parityAllowlist`, each with why; an entry present on neither
  engine fails. `TestSchemaParityCompare` proves the comparator on
  hand-written schemas.
- Postgres tests each create and drop their own database on the
  `check:postgres` container; without `STAGE_TEST_DATABASE_URL` they fail.
  `postgres/pgtest` clones engine databases from a template migrated once
  per test process.

### Adding a migration

1. Pick the next version `N`: the highest in either dir or `backfill.Steps`,
   plus one.
2. Schema change: write `N_name.sql` (`-- +goose Up` only) in
   `internal/db/sqlite/migrations` and the same name in
   `internal/db/postgres/migrations`, each in its engine's native types.
3. Backfill: add `backfill.Step{N, "name"}`, its
   function and query port in `internal/db/backfill`, and a runner for `N`
   in each adapter's `goMigrations` implementing that port. No `.sql` file
   at `N`.
4. Keep it expand-only unless it is the contract step of an earlier expand.
5. Add `N` to each engine's `stepwiseMigrations`: seed the tables it touches
   at `N-1`, check the data and constraints after `N`. Reads of the result
   through `db.Store` go in a separate test that reuses the seed.
6. Engine-only tables or columns (for example an FTS table on SQLite): add
   them to `parityAllowlist` with why. A SQLite rebuild of `tasks` or
   `journal_entries` recreates the [search](#search) triggers and rebuilds
   the FTS index.
7. Never edit an applied migration; fix forward with a new one.
8. Run `mise run check` (`check:postgres` runs because db code changed).
9. Update this file when the change alters a rule here.

## Backups

- **SQLite (automatic):** before migrating a non-empty database, `VACUUM INTO
  <data dir>/backups/stage-schema<N>-<UTC time>.db` (0600 in a 0700 dir), keep
  the newest 3. A failed backup exits 1 with the database untouched.
  The SQLite adapter prunes only after a successful automatic backup.
  A cleanup failure logs a warning through the runtime logger and migration
  continues. Standalone copies leave existing backups alone
  ([runtime.md](runtime.md#schema-and-backups)).
- **Postgres (operator-owned):** the server takes no backup. Before applying
  pending migrations the Backup port logs a warning naming the current and
  target versions and that no backup was taken, then the server migrates. Backups, snapshots and
  point-in-time recovery are the operator's (managed service, `pg_dump`;
  `examples/postgres/README.md` shows one).

## Checks

All gates run in `mise run check`; there is no CI.

| Task | Runs | Covers |
| --- | --- | --- |
| `check:go` | always | `go vet` (plain, and with the `smoke` and `postgres` tags), `go test ./...` on SQLite, including `TestMigrationVersionParity`, `TestStepwiseMigrations`, `TestDriverImportBoundary` and the contract suite |
| `check:storage` (`scripts/check-storage.sh`) | always | the Postgres pin: the image in `examples/postgres/compose.yaml` is `STAGE_PG_IMAGE` |
| `check:postgres` (`scripts/check-postgres.sh`) | from `check` only when the branch changes `server/internal/db/**`, `server/internal/auth/**`, `server/internal/serve/engine*.go`, `server/internal/config/database*.go`, `server/cmd/stage/db*.go`, `docs/storage.md`, `server/go.mod` or `Dockerfile` vs the merge-base with `origin/main` (committed, uncommitted or untracked); always when run directly | a throwaway `stage-pgtest-<random>` container (`STAGE_PG_IMAGE`, random `127.0.0.1` port, tmpfs, always removed), `go test -tags postgres ./internal/db/... ./internal/auth/... ./internal/api/... ./internal/serve/... ./internal/config/... ./cmd/stage/...` with `STAGE_TEST_DATABASE_URL`: migrate up, schema parity, step-wise from the baseline, `storetest`, db, auth and api suites, `serve` on Postgres (engine reported, single owner across data dirs, newer schema refused, unreachable database), and the [data copy](#data-copy-and-cutover) round trip and command. Without Docker it fails, never skips |

- `STAGE_PG_IMAGE` in `mise.toml` is the one Postgres pin (latest major, one
  exact tag), shared with the compose example (`examples/postgres`);
  `check:storage` fails when they differ.
- Postgres tests use only the `stage-pgtest-*` containers; never another
  database, the self-hosted stack or the default data dir. The Docker daemon must
  match the host CPU. The check selects the native Linux image explicitly
  and caps its CPU quota at the smaller of the check budget and VM capacity.
- `storetest` runs on SQLite in `check:go` and on Postgres in
  `check:postgres` ([Contract suite](#contract-suite)).

### Contract suite

`internal/db/storetest` holds every test that needs only `db.Store` and the
ports: business rules, port contracts (unit of work, error classification,
ordering, microsecond time, JSON evidence bytes, blobs, Unicode) and the
concurrency cases of [Transactions and locking](#transactions-and-locking).
Tests that need SQL, a migration step or `internal/db` internals stay in
`internal/db` (or the adapter's package).

- **Shape:** `storetest.Run(t, Factory)` runs each registered case as a
  subtest, `TestContract/<Name>`, in name order. `Factory` opens a fresh,
  migrated, empty engine per call (closed when the test ends); engines from
  separate calls share nothing.
- **Engine:** `TestContract` (`storetest_test.go`) runs it with
  `dbtest.Engine`: a temp SQLite file. Under `-tags postgres` with
  `STAGE_TEST_DATABASE_URL` set (`check:postgres`), a fresh Postgres database
  per engine (`dbtest/engine_postgres.go`, `postgres/pgtest`). The other
  `internal/db` and `internal/api` tests use `dbtest.DB` and stay on SQLite
  under the tag: they hold SQLite SQL.
- **Run one case:** `go test ./internal/db/storetest -run 'TestContract/<Name>$'`.

Adding a case:

1. Put it in the `storetest` file for its aggregate (`concurrency.go` for a
   race, `ports.go` for a port contract), as
   `func caseName(t *testing.T, open Factory)`, and add
   `register("Name", caseName)` to that file's `init`. Names are unique
   (`register` panics on a duplicate).
2. Open engines with `open(t)` or a Store with `setup(t, open)`, and reach data
   only through `db.Store`, `store.Tx` repositories and the engine's capability
   ports. No SQL, no driver, no adapter import: `storetest` is non-test code
   to `TestDriverImportBoundary`.
3. A concurrency case releases its racers together with `race(n, fn)`, then
   asserts the invariant, not an ordering. A new read-check-write use case
   adds its row to the [Transactions and locking](#transactions-and-locking)
   table, naming the case.
4. Assert engine-neutral facts: compare times with `Equal` at microsecond
   precision, don't depend on collation beyond lowercase ASCII (the
   `Search*` cases are the exception: Unicode case-insensitivity is part of
   the [search](#search) contract), and give ordering a documented
   tiebreak.
5. Run `mise run check` (`check:go`; `check:postgres` runs because db
   code changed).

## Teams

Teams v1 storage ([ADR 0033](adr/0033-teams-v1.md), #888). Account storage
holds no policy: services (#889, #891) decide who may call what.

| Table or column | Holds |
| --- | --- |
| `teams` | `id`, `name` (presentation), `created_at` |
| `installation_teams` | one row (`id` 1, referencing `installation_access`, even while its `installation_id` is null): `default_team_id`, the durable key every pre-Teams record migrates into (#890 reads it through `Access.DefaultTeam`), and `reconciled_at`, the one-time reconciliation marker (stamped by migration 0088, so set on every database at head) |
| `team_memberships` | `(team_id, user_id)`: `role` (`admin`, `member`), `status` (`active`, `removed`), `generation` (grows on every role or status change), times |
| `auth_grants.team_id`, `team_role` | an invitation's scope, set together, only on invitations; setup and reset grants stay unscoped. Open invitations are unique per `(team_id, email_key)` and, for unscoped rows, per `email_key` |
| `auth_grants.invitee_user_id` | the known account an invitation is bound to (`target_user_id` stays reset-only: migration 0040 requires it null on invitations) |
| `auth_sessions.team_id`, `membership_generation` | an agent credential bound to one membership generation (#892), set together, agent audience only; browser and CLI sessions and legacy agent credentials are unbound |

- **Instance role.** `users.role` stays the instance role; there is no
  separate instance admin table. Team roles live only in
  `team_memberships`.
- **Effective membership.** `ActiveMembership`, `AccountMemberships`,
  `CountActiveTeamAdmins` and `ActiveTeamAgentSession` count only an active
  membership of an active account that can sign in: one with a login
  address, or user 1 in personal mode. A disabled account keeps its row (and
  role) and holds no authority; a pending installation's user 1 holds none
  until `ClaimInstallationTx` succeeds.
- **Backfill (0081).** Once per installation (no-op when the mapping
  exists), in the migration transaction: create team "Default" and map the
  installation to it; read every user directly (not `ListAccounts`, which
  skips the email-less user 1) and give each an active membership,
  instance admins as team admins and everyone else as members, disabled
  accounts included; bind every existing invitation to the default team as
  a member, keeping digests, expiry, consumption and revocation. It creates
  no login and consumes no grant. Personal: user 1 is the implicit team's
  admin. Pending: user 1's row exists and grants nothing before the claim.
- **Instance account paths.** Reads and writes of `users.role` (the
  instance role) and `status` stay authoritative and write no memberships.
  `InsertGrant` binds a new instance invitation to the default team as a
  member;
  `Grant`, `GrantByID`, `OpenGrant`, `ListInvites` and `ConsumeGrant` see
  only setup and reset grants and default team (or unscoped) invitations.
- **Teams operations** (`store.TeamAccess`, usable inside `WriteAccess`):
  teams, memberships (`PutMembership` changes one membership and leaves the
  account's others alone), `InsertTeamInvite` (rejects a missing team or
  role with `store.ErrUnscopedInvite`), `OpenTeamInvite`,
  `ConsumeTeamInvite` (once, unexpired, matching team and role),
  `ActiveTeamAgentSession` (matching team and current generation; unbound
  credentials never match) and `RevokeTeamSessions` (one account's
  credentials for one team). For invitation management (#891):
  `TeamInvite` and `TeamInviteByID` (any team's scoped invitation, never
  setup, reset or unscoped grants), `ListTeamInvites` (one team's history),
  `RevokeTeamInvites` (open invitations by team, issuer or both; both zero
  is `store.ErrUnscopedInvite`) and `ListTeams`. For request scoping
  (#892): `HasRemovedMembership` (whether an account has any removed
  membership row), which keeps a request without a team selector from
  resolving to a remaining team after a removal.
- **Account service (#891).** `internal/auth` composes this storage with
  the #889 policy under `InstallationForUpdate` on a shared server
  (personal mode has no team routes). The claim makes user 1 an active admin of the default team in
  its commit. A team is activated by its first membership row, which closes
  its first-admin invitation for good. A legacy `RedeemInvite` redeems the
  default team Member invitation through the team path and writes its
  membership (#911 removed the pre-Teams redemption). Membership changes bump the generation and revoke that
  team's credentials (`RevokeTeamSessions`) and, for an admin, the
  invitations they issued in that team, in the same commit. Audit rows
  carry `team_id`, actor, target and grant IDs, never secrets.
- **Reconciliation (0088, the Teams cutover).** Go migration 0088
  `teams_cutover` (`backfill.Cutover`) runs once, in the migration
  transaction, after locking the installation row (Postgres `FOR NO KEY
  UPDATE`, as `InstallationForUpdate`; SQLite is single-writer under the
  data-dir lock). With `reconciled_at` already set (a database a Teams v1
  preview server reconciled at startup) it only checks the default team
  exists. Otherwise it recomputes the default team memberships from the
  current `users.role` (claims, new members, promotions and demotions since
  0081), binds remaining unscoped invitations without creating memberships
  (an open unscoped invitation that would duplicate an open default team
  one is revoked), runs the [team scope](#team-scopes) mapping and stamps
  the marker in the same commit. A blocking unscoped row stops it instead
  ([Teams cutover](#teams-cutover)). Nothing reconciles at startup or
  later, so a membership removed afterwards is never recreated. The
  migration and 0081 share the mapping in `internal/db/backfill`
  (`MapDefaultTeam`) over each adapter's SQL, which reads only the 0080
  schema.
- **Upgrade order.** 0080 then 0081 run in one startup. Rows written by
  legacy paths of intermediate builds (0081 to 0087) keep working on the
  expanded schema and reach the default team at 0088.
- **Upgrade proof (#910, #911).** `TestTeamsUpgradeSQLite` and
  `TestTeamsUpgradePostgres` (`checkTeamsUpgrade`) start populated
  personal, setup-pending and claimed stores at 0079 and migrate one
  version at a time with legacy writes between steps through 0087. The
  claimed store's cutover first stops on mirrors it cannot scope (the
  error names `snippets 3`, the schema stays 0087, no row changed); after
  the fix it succeeds; a restart changes nothing; a membership removal, a
  revoked legacy grant and a deleted snippet mirror survive another
  restart. `TestStepwiseMigrations` 0088 (both engines) covers the writes
  of intermediate builds and an already reconciled installation;
  `TestTeamsCutoverConcurrentStartups` (Postgres) applies it once from
  concurrent startups; `backfill.TestCutover` covers the pass, tolerance
  and error rules. The `TeamsRestoreKeepsDurable` contract case and
  `TestRoundTrip` show `InvalidateRestoredAccess` dropping sessions, agent
  credentials and invitations while teams, memberships, registrations,
  grants and scopes stay. Map: [teams-acceptance.md](teams-acceptance.md).

### Teams cutover

Migration 0088 runs the [reconciliation](#teams) once, before machine color assignment.

1. **Back up first.** Stop the server and take your own backup before
   starting the new binary. SQLite also writes
   `<data dir>/backups/stage-schema<N>-<UTC time>.db` before migrating
   ([Backups](#backups)) but keeps only the newest 3, one per attempted
   start. Postgres takes no backup: run `pg_dump` (or your provider's
   snapshot) before upgrading.
2. **Start the new binary.** Pending migrations run in order, each in its
   own transaction. Concurrent Postgres starts serialize on
   goose's session lock; the second finds 0088 applied.
3. **If 0088 stops,** startup exits 78 (systemd does not restart it) with
   an error such as `migrate up: teams cutover (migration 0088) stopped:
   rows the default team mapping cannot scope: snippets 3; nothing was
   changed and the database stays at schema 87; see
   docs/storage.md#teams-cutover`. It names each blocking check and its row
   count, never row contents (`db.TeamsCutoverError`). 0088 rolled back
   whole and earlier migrations of that start stay applied, so no restore
   is needed. Each check is a query in `scopeCheckSQL`
   (`internal/db/<engine>/team_scopes_sql.go`); select the rows instead of
   counting them, fix or remove them (for example rename a global snippet
   whose new name another snippet's mirror still holds), and start again.
   If the rows are ordinary data, report the categories, counts and Stage
   version: a check that fires on them is a mapping bug. Legacy staged
   uploads (`staged_attachments`) never stop it: they name no uploader,
   stay invisible and expire. A journal entry or handoff whose task was
   deleted is not counted.
4. **Downgrade** only by restoring a backup at a schema the older binary
   knows (it refuses a newer schema with exit 78): stop the server, restore
   the backup, run the older binary's `stage db invalidate-access` (server
   stopped, `STAGE_DATA_DIR` set, and `STAGE_DATABASE_URL` for Postgres),
   then start the older binary. Run `stage db invalidate-access` after any
   restore; with the newer binary it applies pending migrations (0088
   included) first ([Data copy and cutover](#data-copy-and-cutover)).
5. **Owner access** is unchanged by the cutover. A pending installation
   keeps its setup link; `stage owner reissue-setup` on the running server
   replaces it. A claimed one recovers an active instance admin with
   `stage owner recover-admin --email EMAIL` (a 30-minute reset link). Both
   reach the running server over the owner control socket
   ([runtime](runtime.md#shared-setup-and-owner-recovery)).

## Team scopes

Team ownership, private work and resource grants ([ADR
0033](adr/0033-teams-v1.md), #890). Storage only (`store.TeamScopes`,
`tx.Scopes()`): services (#893 onward) decide who may call what; production
reads it since #911. Scope rows live in side tables
keyed by the stable legacy IDs, so no ID is renumbered and no legacy table
is rebuilt (SQLite cannot add composite foreign keys to one).

| Scope | Rows | Holds |
| --- | --- | --- |
| Root | `project_scopes` | a project's team |
| Root | `machine_registrations` | each `machines.id` as one registration of one team: `owner_user_id` (a member), `identity_key` (the team-scoped worker identity, unique per team when not `''`; `machines_fingerprint_idx` stays the legacy global index), `origin` (`legacy`, `registered`), `legacy_access_at` (when the legacy grant was issued) |
| Root | `tree_scopes` | `visibility` (`team`, `private`) and `owner_user_id`, set exactly when private, a member of the team |
| Root | `schedule_scopes`, `task_scopes` | the same, plus copies of the legacy links (`project_id`; a task's `tree_id`, `schedule_id`) and automation: `authorizer_user_id`, `automation_state` (`unknown`, `authorized`, `confirmation_required`, `access_lost`), `instruction_revision`, `approved_revision` |
| Root | `notes` | `team_id`, `visibility`, `owner_user_id` on the row itself (0103) |
| Root | `pairing_code_scopes` | an unredeemed code's team and issuer (an account: #894 checks membership at redemption) |
| Root | `enrollment_key_scopes` | an [enrollment key](adr/0034-unattended-workers.md)'s team and issuer, the same way |
| Root | `staged_attachment_scopes` | a staged file's team and uploader |
| Root | `notification_scopes` | delivery team, visibility and owner; receipts inherit it |
| Root | `push_subscription_teams` | a device's delivery binding to a team |
| Inherited | `connection_scopes` | its machine's registration team |
| Inherited | `task_need_scopes`, `handoff_scopes` | both ends in one team (needs also one visibility and owner) |
| Inherited | `binding_scopes`, `external_project_scopes`, `dismissal_scopes` | catalog evidence inside one team; workspace and session identities stay connection-local |
| Inherited | attached files, journals, acceptances, runs, claims, questions, schedule runs | their task's, tree's or schedule's scope, no rows |
| Grant | `machine_grants`, `connection_grants` | a NULL `grantee_user_id` is the whole team, otherwise a member; `origin` `legacy` (team-wide only) or `explicit`; one team-wide and one per member per resource |
| Team settings | `team_snippets`, `team_default_connections`, `team_notification_preferences` | per team beside the installation's global `snippets.name`, `preferences` singleton and per-user filters; `origin` `legacy` rows mirror the legacy row, `team` rows belong to the team |
| Results and runs | `task_publications`, `task_acceptances.publication_id` | versioned structured results (#901) apart from acceptance evidence; an acceptance pins the publication it saw |
| Results and runs | `execution_attempts.team_id` (0086), `initiator_user_id`, `initiator_kind`, `authorizer_user_id`, `stop_disposition`, `stop_requested_by_user_id`, `stop_requested_at` | run initiator and owner stop (#898, #900); NULL is a legacy unknown, never inferred; `run_handle`, `stop_state`, `stop_error_code`, `stop_updated_at` (0087, [Run stop](#run-stop)) |
| Results and runs | `agent_claims.account_user_id`, `team_id` | the verified account and team behind a claim, set together; written and enforced since #902 ([agent-run tasks](#agent-run-tasks)) |

- **Constraints, not code.** Coupling keys tie a scope's link copy to the
  legacy row (`(id, link)` unique indexes, `ON UPDATE CASCADE ON DELETE
  CASCADE`): a legacy move, merge or deletion carries the scope row.
  Matching keys tie scopes to each other (same team; a tree member's
  visibility and owner; both ends of a need), `DEFERRABLE INITIALLY
  DEFERRED`, so one transaction changes a tree and its members together and
  a mismatch fails at commit. A NULL link copy is unchecked: a legacy write
  of an intermediate build that linked an existing row (a task joining a
  tree) left it NULL; migration 0088 filled those, and since #911 every
  write sets it, background work included (`linkTask`, `scopeEdges`).
- **Teams joins (#894, [api/teams.md](api/teams.md#worker-registrations)).** On a
  shared server, creating a pairing code or enrollment key
  overwrites its scope row with the request's team and issuer. Redemption
  runs in one write transaction: it rechecks the issuer's active account and
  membership and a re-pairing target's team, owner and removed state, looks
  up the host fingerprint only as `(team_id, identity_key)`, never writes
  `machines.fingerprint`, and after inserting or restoring the machine calls
  `SetRegistration` (origin `registered`, legacy grant dropped) and sets
  `identity_key`. A removed registration of another owner in the team loses
  its `identity_key` instead of being revived; another team's rows are
  never read. `Moved` pairs connections only across registrations with the
  same team and owner. No migration: the 0084 columns carry it.
- **Default scope on insert.** Insert paths write the default scope in the
  same transaction, then apply the request's scope (a project goes to the
  request's team, `placeProject`; work takes the requested visibility and
  owner, `setCreatedScope`). Defaults: projects (the imported
  connection's team, else the default team), machines (a legacy
  registration of user 1 with its legacy grant), pairing codes, enrollment
  keys, connections,
  trees, schedules and tasks (Team work; a tree or schedule of the
  project's team gives the link and the tree's visibility).
- **Mapping (0085) and reconciliation (0088).** `backfill.MapTeamScopes`
  runs ordered set-based phases over each adapter's SQL (reading only the
  0084 schema): projects, registrations (legacy machines, removed and
  workers included, to user 1; the fingerprint as identity when free in
  the team), legacy grants, identities, connections, unredeemed codes,
  enrollment keys, trees, schedules, tasks, task links, needs, handoffs,
  bindings, external projects, dismissals, notifications, devices, then the
  team settings mirrors (snippets, default connection, notification
  filters). Every existing tree, task and schedule becomes Team work of the
  default team, automation `unknown`. Each phase skips rows already scoped,
  so a scope set later is never widened, and a registration's legacy grant
  is issued once (`legacy_access_at`): a revoked one is never restored.
  Evidence is never rewritten. 0085 runs it once; the Teams cutover (0088)
  runs it again for rows legacy paths wrote since, repeating the pass (at
  most 3) while one still changes rows and leaves blocking ones: each phase
  checks its guards against its statement's snapshot, so a key another row
  frees in the same pass (a fingerprint a legacy re-pair moved, swapped
  snippet names) is taken by the next.
- **Quarantine.** Rows the mapping cannot scope stay unscoped and are
  counted in `ScopeReport.Quarantined`: work, catalog evidence or needs
  across teams, a staged file (legacy uploads name no uploader), an
  external project or snippet whose project is in another team, a snippet
  mirror whose name another mirror holds, journals without a scoped owner.
  A journal entry or handoff whose task was deleted is not counted: it
  follows its tree or target ([Scoped evidence](#scoped-evidence)), or is
  unreachable. Services treat an unscoped row as invisible. At 0088 any
  non-zero check other than `staged_attachments` stops the migration
  ([Teams cutover](#teams-cutover)).
- **Personal mode** is the default team with user 1: nothing changes for
  it.
- **Resource access (#893).** `store.TeamScopes` adds bulk team reads
  (`TeamRegistrations` of machines not removed, `TeamConnections` not
  forgotten, `TeamMachineGrants`, `TeamConnectionGrants`),
  `DeleteMemberGrants` (a member's explicit grants on both tables; team-wide
  grants stay), `SetRegistration` (a verified owner, origin `registered`,
  the legacy grant deleted, so no mapping reissues it; moving to
  another team once connections or grants exist is
  `store.ErrRegistrationInUse`; #894 calls it at join) and `ActiveRuns`
  (launching, running or needs-input tasks on a machine's connections with
  their attempt's initiator). `db.Store.ReadResources`/`WriteResources`
  give a service Access, Scopes, Machines and Connections in one
  transaction. `internal/auth` evaluates them with the #889 policy on a
  shared server. Grant writes lock the installation, then the machine,
  then the connection. `RemoveMember` deletes the member's grants in its
  commit, so a rejoin restores none. Connection snapshots and default
  connection IDs are never authority.

### Visible work

Scoped routes read tasks, trees and schedules under a **work viewer**
(#896, [api](api/shared-work.md#visibility)): `db.WithWorkViewer` binds the request's
verified team, account (0 for a machine agent; user 1 in personal mode)
and, for an agent credential, its membership generation. Without a viewer
(background work) nothing is filtered and creators write the default
scope.

- **One lookup.** `db.VisibleWork(ctx, tx, kind, id)` (and
  `Store.VisibleWork`) returns the work's `WorkScope` if the viewer sees
  it. It rechecks the account and membership in the acting transaction
  (`principal.HumanScope`/`AgentScope`, an agent at its generation) and
  answers hidden or wrong-team work with `ErrNotFound`, a viewer without
  current access with `ErrNoTeamScope` (`403 team_forbidden`). Every
  per-ID store write and read calls it first inside its transaction
  (`guardWork`), so a refused call writes nothing. #897 and #898 reuse it.
- **Filters.** `TaskFilter`, `ReadyFilter`, `TreeFilter` and
  `ScheduleFilter` carry `Viewer *store.WorkViewer`; each adapter adds one
  `EXISTS` over the scope table (team, and Team or owned unless `System`),
  so lists, counts, search, page totals and ready work agree. Page cursors
  bind the viewer. `Projects.VisibleActivity` gives `lastActivityAt` over
  visible work only.
- **Writes.** Creation takes the viewer's team and the requested
  visibility (private: the viewer is owner) and refuses a project or
  connection of another team as absent. A tree's members and needs must
  share its visibility and owner: create, join, need edits and implicit
  trees compare scopes before writing (`409`), and the deferred matching
  keys refuse anything that slips through at commit. Joining a tree links
  the task's scope copy (`LinkTask`); a need scopes its edge (`ScopeNeed`).
  Duplicates and schedule spawns copy the source scope with or without a
  viewer.
- **Ports.** `TeamScopes` adds `PlaceProject` (moves a project without work
  to another team; tests and #895), `PlaceTree`, `LinkTask` and
  `ScopeNeed`; task, tree and schedule rows carry `WorkScopeFields`
  (`visibility`, `ownerId`; the team stays internal).

### Scoped evidence

Journals, images, accepted results and handoffs follow their parent's
scope (#897, [api](api/shared-work.md#evidence-and-references)). There is no schema
change: `staged_attachment_scopes` and `handoff_scopes` come from #890.

- **One reader.** `db.OpenEvidence(ctx, tx, kind, id)` resolves a task or
  tree and authorizes it (`VisibleWork` under a viewer; without one, the
  row must exist and its stored scope is read). `ScopedEvidence` then
  reads `Acceptances`, `Current`, `NeedAcceptances`, `LaunchInputs(attempt)`
  and `Handoffs(attempt)`. Each validates every source task with
  `CheckSource`: same team, visibility and private owner as the parent.
  A deleted source keeps the parent's captured history. An unscoped live
  source is refused under a viewer and allowed without one (rows written
  without a viewer). `Store.ScopedEvidence(ctx, kind, id, fn)` runs
  it in one read transaction: the single path for result publication
  (#901). `RecordHandoff` rechecks its source in its write.
  `LaunchHandoffs` fails on a conflicting source, while `GetHandoffs`
  (display) leaves the record out.
- **Projection.** Loading is separate from output. `db.ProjectResult` is an
  explicit allow list (`ResultEvidence`): task, tree, project, provenance,
  times, journal-through ID, note and the shared result
  (`db.SharedResult`, [Published results](#published-results)). It never
  includes the session, its link or external ID, the worktree path, the
  branch, run IDs, an observed reply or the reporter, so it is safe for a
  new audience even after the source harness is gone. Stored snapshots
  are never rewritten.
- **Journal.** `appendNote` authorizes the owner (`journalScope`) before the
  request replay and before `ensureSession`. A new note's source task must
  be visible and `withinAudience` of the journal. `GetJournalEntry` checks
  the owner and an existing source. `JournalQuery.Viewer` (set from the
  context, never by callers) adds two predicates per adapter: the entry's
  task and its `source_task_id` are null, deleted or visible (`visibleSQL`
  over `task_scopes`). They apply before search, paging and truncation.
  The cursor's scope hash includes the viewer.
- **Images.** `Attachments.Parent` returns the task (and state), schedule,
  or staged team and uploader. `ScopeStaged` binds a Teams upload.
  `authorizeAttachment` guards bytes, metadata and deletion.
  `checkStaged` runs before any write in `setOwned`,
  `attachDuplicateImages` (its in-transaction copies are exempt),
  `StagedAttachments` and `DeleteStagedAttachments`, so a mixed batch
  changes nothing. Unattributed staged rows are inaccessible to viewers
  until `SweepStaged` removes them; `CopyToTask` runs only under an
  already guarded parent.

### Work details

`task_work_details` (0096, [ADR 0039](adr/0039-work-details.md)) holds at
most one row per task, deleted with it: `pull_requests` and `links` as JSON
arrays, `branch`, `commit_sha`, `worktree` with the account that recorded it
(`worktree_user_id`), `updated_at` and `updated_by` (`user|agent`).
`Store.SetWorkDetails` merges a change into it and every final report does
the same in its own write; an unchanged write keeps the row. A task without
a row reads its details from its newest publication, else its current
acceptance. Acceptances and publications keep their own snapshots: a later
change never rewrites them. On a shared server the worktree is left out for
any other account. Task search matches the branch and pull requests here.

### Stats

`Store.Stats` and `Store.StatsPullRequests` ([Stats](api/stats.md)) only
read, in one transaction, what other repositories write, narrowed to the
viewer's visible work ([Visible work](#visible-work)). No table, column or
index exists for them.

- Completed: `task_acceptances.accepted_at` of the task's current acceptance.
- Sessions: `task_sessions.recorded_at`, one per attempt.
- Run time: each `task_events` move to `running` until the task's next event
  (`LEAD` over the task's events). Runs that migration 0074 closed long after
  they ended do not count: when they ended is unknown.
- Trees: the latest acceptance or close among members, when all have one.
- Pull requests: `task_work_details`, else the newest publication, else the
  current acceptance's evidence, as task details read them.
- What a run used: the session's connection gives the machine and harness; the
  model is its last observation's, else the task's `execution_config`.

SQL sums per run (project, model, machine, harness); `internal/db/stats.go`
clips run time to the range, merges overlaps into clock time and drops
repeated pull request URLs.

### Published results

`task_publications` (0084, #890) holds published results (#901,
[api](api/shared-work.md#published-results)), personal mode included since #911; no
new migration.

- **Rows.** One row per publication: `task_id`, `attempt` (the task's launch
  attempt, NULL before any), `revision` (per task, the next under the task
  lock; `UNIQUE (task_id, revision)`), `version` (the sanitizing rule set,
  1), `source` (`report` or `observation`), the optional `summary`,
  `pr_url`, `commit_sha` and `links` (JSON array, `[]` when none) and
  `created_at`. Rows hold sanitized metadata only, never a reply, path,
  branch, session or reporter.
- **One publisher.** `db.publishTx` runs in the reporting or observing
  write (`ReportTaskIn` with `teams`, `PublishObservedResult`). It
  collects the task's session links (every attempt's observation) and the
  reporter's URL as private, sanitizes, and writes nothing when nothing
  shareable remains, when the content equals the newest row of the same
  attempt and source (a retry), or when an observation follows a report of
  the same attempt. Report replays return before it.
- **Pinning.** `insertAcceptance` sets `task_acceptances.publication_id` to
  the task's newest publication when it belongs to the current attempt
  (`pinCandidate`); servers that never publish pin nothing. The
  completion preview adds that candidate's id to the hashed evidence, so
  `evidenceVersion` is unchanged where there is none and a newer
  publication refuses a stale confirmation. Evidence bytes stay as
  captured.
- **Reads.** `Publications.Latest`/`LatestFor` serve task responses;
  acceptance reads join the pinned row (`Acceptance.Published`, never
  serialized raw). `db.SharedResult` projects an acceptance: its pinned
  publication, else (a snapshot from before publications) the summary
  only with `reportedBy` provenance (set by `acceptReport`) and the links,
  PR and commit that pass today's rules; nothing is inferred and today's
  result never stands in for history. Teams handoffs are rebuilt from the
  frozen launch inputs on every read and retry; stored handoff text stays.
- **Tests.** The `PublishedResult*` contract cases (both engines),
  `TestShareableURL`/`TestSanitizeShareable`, the data copy round trip
  (a pinned publication) and the API `TestTeamsResult*` cases.

### Team catalog

Scoped routes read projects, groups, workspace evidence, snippets and
the default connection under the work viewer plus, on a shared server, a
**connection use** evaluator (#895, [api](api/teams.md#team-catalog)). `db.WithConnectionUse` binds
`auth.Service.ConnectionUse` (an account's effective #893 access) or
`auth.MachineConnectionUse` (a worker machine agent: its own registration's
connections). Without a viewer, or without an evaluator (personal mode),
nothing is filtered by access. No schema change: the #890 side tables carry it.

- **Partitioned identity.** `WorkspaceRows` and `IdentityBindings` carry
  the connection's team (`connection_scopes`, else the default team);
  `Project.TeamID` comes from `project_scopes`. Identity resolution
  (`loadIdentity`, `projectmatch`) runs per team: the same remote or
  external ID on two machines of one team joins one group, and identical
  evidence in two teams stays two groups. A refresh resolves only its
  connection's team inside the commit transaction, so background scans use
  the stored team, never a request's. New auto groups, historical
  projects, splits and separated rows are placed in the evidence's team
  (`PlaceProject`); a project created through the API takes the viewer's.
- **Catalog scope.** `loadCatalogScope` rechecks the viewer
  (`currentScope`) and evaluates connection use in the acting transaction.
  A row is visible when its connection is in the team, not forgotten, on a
  live registration and usable. A project is visible in its team when it
  is manual, referenced by work, notes, snippets or schedules, or holds a visible
  row or usable binding; an auto group (`catalog_group`) of unshared
  inventory stays hidden. Visible projects are trimmed to usable bindings
  and repos. Lists, direct lookups (`visibleProject`), group members,
  state, related IDs and activity use the same scope; another team's or a
  hidden project is `ErrNotFound`. Disconnected machines keep their
  projects, history and unconnected backlog work; only their rows leave.
- **Group edits.** A preview and its confirm both rerun the scope; the
  preview token also binds the team and viewer account, so a revoked grant
  or another team's target voids it (`404`, never a fresh preview).
- **Destinations.** `Store.ResolveTeamDestination(connection, selector,
  project)` resolves an exact selector the viewer may launch to: team,
  live registration, use, the row, then the project's group
  (`409 destination_outside_project`). `Store.TeamConnectionUse` lists the
  team's usable connections (sync, #906); starts use the
  [start authorization](#start-authorization) rule (#898).
- **Team settings.** With a viewer, snippets read and write
  `team_snippets` (name unique per team; a project of another team is
  `unknown projectId`); a `legacy` row writes through to its global
  `snippets` row. The default connection reads and writes
  `team_default_connections`, returned only when active, in the team and
  usable; the default team also writes the legacy preference.
  `FollowReplacement` and `ClearDefault` keep the team row in step.
  Notification filters stay per account, across teams.
- **Caches.** Discovery state stays per connection (`syncs`, `refreshes`)
  and harness settings per registration (`machine_id`, kind), so no cache
  crosses teams.

### Start authorization

Shared servers authorize every launch at its destination (#898,
[api](api/shared-work.md#starts), [execution](execution.md#start-authorization)).

- **Attempt identity.** Migration 0086 adds `execution_attempts.team_id`
  (FK `teams`), beside #890's `initiator_user_id` and `initiator_kind`.
  `Attempts.SetIdentity` writes all three once, on a `prepared` attempt
  with no intent, in the claim transaction; `Attempts.Get` returns them
  as `Attempt.Identity` (internal, never serialized) only when all three
  are set. NULL is a legacy or personal attempt, never inferred.
- **One rule.** `db/start.go` decides with one destination check:
  connection pinned and active, connection and work in the identity's
  team, live registration, and the connection in the `StartAccess`
  evaluator's usable set. `authorizeRequestStart` (claim, after
  `VisibleWork`) and `authorizeStoredStart` (checkpoints and resume, as
  the stored initiator, also matching the pinned destination to the
  intent) share it; any refusal is `ErrStartDenied` (`403
  destination_unavailable`). A personal installation is unrestricted.
- **Serialization.** `Access.InstallationForShare` (Postgres `FOR SHARE`;
  SQLite's write transaction already serializes) is taken by start
  checks and conflicts with `InstallationForUpdate` taken by revocations
  and membership changes.
- **Eligibility.** `markStartEligibility` fills `Task.StartEligibility`
  on viewer reads (`GetTask`, `ListTasks`, `ReadyTasks`, tree members),
  with per-transaction caches of connections, registrations and use.

### Automation authorization

Shared servers persist who authorized unattended launches (#899,
[api](api/shared-work.md#automation), [execution](execution.md#automation-authorization)).
No migration: #890's `task_scopes` and `schedule_scopes` columns hold it.

- **Ports.** `TeamScopes.Automations` (batch read), `SetAutomation` and
  `AuthorizedAutomation` (a team's authorized schedules and open backlog
  tasks, for eager pauses). `Attempts.SetIdentity` also sets
  `authorizer_user_id` for kind `automation`.
- **Revisions.** `db/automation.go` digests each row's launch inputs
  before and after a write (`inputGuard`); a changed digest bumps
  `instruction_revision`. With Start the editor becomes the authorizer
  (`authorized`, `approved_revision` = the new revision); without it an
  `authorized` row becomes `confirmation_required`, keeping its
  authorizer. Paused rows change only by resume. Journal notes are not
  launch inputs.
- **Legacy rows.** `unknown` (no authorizer) is never inferred from
  `created_by`: it reads as `authorization_required` and runs only after
  resume or an execution change by an editor with Start.
- **Resume.** `Store.ResumeAutomation` locks the row, compares the
  expected revision (`automation_revision_changed`) and checks the
  caller's Start before writing `authorized`.

### Live session access

Shared servers decide live session access in `db/live.go` (#900,
[api](api/shared-work.md#live-sessions), [execution](execution.md#live-session-access)).

- **Facts.** One transaction reads the session's owning attempt
  (`Tasks.SessionOwner`, past attempts included), its
  `Attempt.LiveIdentity()` (the pinned `Identity`; an unattended launch
  is pinned by #899 as kind `automation` with `initiator_user_id` set to
  its authorizer), the work scope, the viewer's
  current membership (`currentScope`) and the registration owner of the
  session's connection, and asks `principal.CanReadLive`,
  `CanInteractLive` or `CanStopRun`. Every refusal is
  `ErrSessionUnavailable` (`404 session_unavailable`).
- **Closed by default.** NULL attribution, an unowned session, a machine
  agent and another team's facts deny. No viewer (background work,
  observation ingestion) and personal mode are unrestricted.
- **Projections.** `LiveViewFor` and `LiveProjectionFor` decide every ref
  and attempt of one response in one read; `LiveNotificationRecipient`
  picks a session-private notification's single recipient, and
  `notification_recipients` filtered to the viewer (`own`) serve Teams
  inbox reads, the stream and its replay. The stream reads the latest ID,
  unread count and unread tags in one snapshot so a concurrent dismissal
  cannot pair old tags with the new count.

### Run stop

A stop is persisted before anything is sent (#900, [api](api/shared-work.md#machine-runs)).

- **Request.** `Store.RequestStop` authorizes `LiveStop` and records
  `stop_disposition` `stop` with `stop_requested_by_user_id`,
  `stop_requested_at` and `stop_state` `pending` in one write under
  `InstallationForShare`. A revocation's choice is recorded with
  `RecordRunDispositions` in the revocation's own commit (`finish` or
  `stop`; stop replaces finish, never the reverse). Both enqueue the
  attempt's `machine.stop` job (unique per attempt) in the same write. The
  job ends only when `StopPending`, read under the task's lock, says no stop
  waits: a stop asked again meanwhile found it live and queued no other.
- **States.** `Attempts.SetStopState` moves `stop_state` by compare and
  set: `acknowledged`, `unsupported` or `failed` (`stop_error_code`
  `harness_error`, never harness text) after dispatch; `SettleStop` marks
  `stopped` only after a non-active observation of that attempt's session
  is stored or the attempt was rejected before dispatch.
- **Fence.** `SaveCheckpoint` refuses (`ErrStartDenied`) when a stop is
  recorded, so a stopped launch never dispatches; `RejectAttempt` settles
  it.
- **Handles.** `run_handle` is a random `run_` value given lazily
  (`EnsureHandle`) and looked up with `ByHandle`.

### Pause

[ADR 0042](adr/0042-pause-and-resume.md). A task's pause is on its row:
requested once `pause_when` is set, in effect once `paused_at` is.

- **Tasks.** `RequestPause` takes the task's lock and needs an active run no
  agent claimed. Every state change settles the pause in its own write
  (`settlePause`), so no reader sees a run that ended for a pause as to
  review or failed. A new attempt clears it. A run that works again after a
  pause also clears its attempt's stop.
- **Trees.** `task_trees.paused_at` is read in the write that claims or
  starts a member (`treePaused`), under the tree's lock: a claim either
  commits before the pause or is refused. `ResumeTree` clears it and returns
  the members with `pause_with_tree`.
- **Events.** Requests, withdrawals and pauses in effect are task events
  naming who acted.

## Data copy and cutover

`stage db copy --from <sqlite path> --to <postgres url>` moves a SQLite
database into Postgres. It needs a binary with Postgres support, so it runs
from the Docker image; any other binary exits 78 before touching anything.

| Path | Owns |
| --- | --- |
| `cmd/stage` (`db.go`, `db_postgres.go`) | the command: flags, the data dir lock, opening both engines, output, exit codes |
| `internal/db/store` (`copy.go`) | the copy ports: `CopySource`, `CopyTarget`, `CopyLoad`, `CopyKind` |
| `internal/db/sqlite` (`copy.go`) | the read-only source and the SQLite-encoding conversions |
| `internal/db/postgres` (`copy.go`) | the target: state, schema in foreign-key order, the load transaction |
| `internal/db/datacopy` | the rules below and the checksums; no SQL, no driver |

- **Offline:** the command takes the source data dir's `stage.lock` (the
  directory holding the file) and holds it for the whole copy: a running
  server there exits it 75, and no server can start on the source meanwhile.
  It also holds the target's [ownership lock](#single-owner): a server on
  the target exits it 75, and none can start until the copy ends.
- **Source untouched:** opened read-only (`mode=ro`, `query_only`). Without a
  `stage.db-wal` (a cleanly stopped server leaves none) it opens
  `immutable`, so no `-wal` or `-shm` file appears; with one (a crashed
  server) it reads the WAL's commits and may create a `-shm` file. Nothing
  writes the database file.
- **Versions:** the source must be at this binary's schema head. Below it,
  start this image once on the SQLite database (it migrates, with its
  [backup](#backups)), stop it, then copy; above it, use a newer image. The
  target must be either fresh (no tables: the copy migrates it to the head) or
  at the head holding only default rows (user 1, machine 1, the
  default team 1, its mapping with the marker 0088 stamped and user 1's
  admin membership,
  machine 1's legacy registration and team-wide grant, user 1's default
  team notification filter,
  the preferences row, empty settings on machine 1, status rows with both
  fields unset, and the personal installation row). A previously started
  empty personal target takes the source installation ID. The copy refuses
  other versions, other rows, and tables
  without a Stage schema. Refusals write no rows; only a schema mismatch (below) is found
  after a fresh target was migrated.
- **Schemas:** both sides must hold the same tables and columns, apart from
  engine-internal tables (SQLite's `sqlite_*`, `goose_db_version`, the FTS5
  tables and their shadow tables: the Postgres trigram indexes build from
  the copied rows). The target's column types decide each value's encoding.
- **Copy:** one Postgres transaction: clear the seeded rows, copy every table
  in foreign-key order (parents first, from the target's catalog) with its
  IDs, converting TEXT time to `timestamptz` (UTC, microseconds), INTEGER
  0/1 to `boolean`, TEXT JSON to `jsonb` (queried) or `text` (evidence, bytes
  kept) per [Encodings](#encodings), `BLOB` to `bytea`. Text must be valid
  UTF-8 without NUL. A value that does not convert fails the copy, naming the
  table, column and row. Identity sequences restart past
  `max(sqlite_sequence, highest ID)`, so IDs SQLite issued and deleted are
  never reissued (`AUTOINCREMENT`'s rule). No legacy transforms: the source
  is at the head, where #417 has already dropped the
  [legacy columns](#legacy-columns-and-compatibility-triggers).
- **Auth material:** preserve account IDs, identity mappings, password
  verifiers, roles, account status, access audit records, the installation
  ID and sticky mode, teams, the default team mapping and its
  reconciliation marker, and memberships with their generations. Copy zero rows from `auth_sessions` and `auth_grants`.
  The target starts with interactive and agent credentials and setup, invite
  and reset links invalidated. Existing worker identity and pairing survive.
  Authentication matches the requested audience and a currently active
  account. Agent credential rotation revokes that account's previous
  agent sessions and creates the replacement in one locked transaction.
  Browser and CLI sessions keep their own lifetimes. Password replacement
  and account disable revoke all audiences for the affected account.
- **Verify:** inside the same transaction, before committing, compare
  durable rows with the source and confirm the two transient tables are
  empty. Verification uses row count and a checksum (sha256
  over the sorted sha256 of each row's canonical encoding, so engine row
  order and collation don't matter; times compare as UTC microseconds,
  queried JSON by value since `jsonb` reorders keys and normalizes numbers,
  everything else by bytes). Any error or mismatch rolls the transaction
  back: the target is left as it was (or migrated with only its seeds, when
  it was fresh), and rerunning is safe.
- **Output:** one line naming the source, schema, table and row counts, then
  one line per table (rows, checksum prefix, `ok`). Never the URL.
- **Exit:** 0 copied and verified; 2 usage; 75 the source data dir or the
  target is held by a server; 78 no Postgres support or an invalid `--to`;
  1 refused, failed or mismatched (the target rolled back).
- **Tests** (`check:postgres`): `datacopy/roundtrip_postgres_test.go` seeds
  every table of a SQLite database with edge values (and fails when a table
  has no rows, so a new table needs a seed), copies it into a fresh database,
  compares `db.Store` reads on both engines, checks evidence bytes, new IDs
  past the high-water mark, the refusals and the rollback, and that the
  source directory is unchanged; `cmd/stage` runs the command (held data
  dir, owned target, old source). Coordinator rules run against fakes in
  `check:go`.

Treat database backups and copies as secrets. After restoring a backup,
keep the server stopped and run `stage db invalidate-access` as the
installation owner. Set `STAGE_DATA_DIR` explicitly to the restored server's
data directory, including for a managed installation. For the Postgres
image, also set `STAGE_DATABASE_URL` to the restored database. The command
requires an existing database and applies pending supported migrations
under the usual backup policy. It clears restored browser, CLI and agent
sessions, session-bound push subscriptions and outstanding setup, invite
and reset links (team invitations and team-bound agent credentials
included). It preserves the installation ID, account identities,
passwords, roles, shared mode, teams, memberships and worker pairings. Resume service once
invalidation succeeds. A restored installation in `setup_pending` needs a
[fresh local-owner setup link](runtime.md#shared-setup-and-owner-recovery).
`stage db copy` invalidates transient credentials in the target during the
copy. Ordinary restart keeps valid credentials. See
[ADR 0009](adr/0009-shared-access.md).

### Cutover

Plan a short write outage: the server is down from step 1 to step 6.

1. **Stop the server** and keep it stopped (Kubernetes: scale to 0; compose:
   `docker compose stop <service>`). The copy refuses while it holds the data
   dir.
2. **Back up** `<data dir>/stage.db`, and `stage.db-wal` if present, while
   stopped (copy the files). The copy leaves them untouched; this is for
   anything else that goes wrong.
3. **Prepare the target:** an empty Postgres database the server's role owns
   (or holds `CREATE` on: migrations create `pg_trgm`), with a UTF-8 ctype
   ([Search](#search)). Use the same image version for every step below.
4. **Bring the source to this image's schema** if `stage db copy` reports it
   older: start the image once on SQLite (`STAGE_DATABASE_URL` unset, same data
   dir), wait for `/api/health`, stop it.
5. **Copy:** run the image with the data dir mounted:
   `stage db copy --from <data dir>/stage.db --to <url>`. Require exit 0 and
   `verified`. On a refusal or a failure, fix the cause and rerun: a failed
   copy leaves the target empty.
6. **Start on Postgres** with `STAGE_DATABASE_URL=<url>` and the same data
   dir. Check that `/api/health` reports `"engine": "postgres"` and the
   expected schema, and that `stage status` prints `database ok (postgres)`.
   Spot-check recent tasks and journals in the app.

**Rollback:** stop the server, unset `STAGE_DATABASE_URL`, start it: it runs
on the SQLite `stage.db` in the data dir, which the copy never wrote. Writes
made on Postgres after the cutover are not copied back (there is no reverse
copy); to retry the cutover later, drop and recreate the Postgres database
first, since a copy refuses a target holding data.

## Project identity

Migration 0038 is paired for SQLite and Postgres. It adds attested file host,
canonical path, Git common directory, inode hint, evidence time and source
to `external_projects`, alongside the remote and subpath. Evidence source
is empty, `harness` or `machine`. Existing rows keep legacy evidence until
refreshed. The migration lowercases the legacy remote and marks workspace
rows with active bindings as bound. It backfills active bindings as primary
and maps the former binding origin to `rule` (`imported` becomes `new`,
`path` becomes `local`). It preserves project IDs and archive state.

`workspace_binding_active` keeps one active owner for an exact workspace
tuple (connection, external ID, reported path). `project_binding_primary`
permits several active bindings on a project/connection and enforces at
most one active primary. The store assigns or promotes a primary when
there are active bindings. Tasks and schedule templates store a nullable
`binding_id`. A launch attempt stores its own pinned destination.

| Stored field | Values and use |
| --- | --- |
| `project_bindings.status` | `available`, `missing` or `changed`. An available binding matches a current workspace row. A changed binding has a different observed path for its external ID. A missing binding has no available workspace at the recorded path or a replacement path for that ID. |
| `project_bindings.rule` | `manual`, `new`, `remote`, `local`, `moved`. Records how the binding was made. |
| `external_projects.resolution` | Empty for unresolved legacy or unavailable unbound rows, otherwise `bound`, `join`, `new` or `review`. Derived from workspace evidence, bindings and declines. |
| `external_projects.resolution_reason` | Empty or `ambiguous`, `declined`, `moved`, `suggested`. The resolution also stores the resolver rule and candidate project IDs. |
| `external_projects.blocked_reason` | Empty, or why the harness will not start a session in this listed workspace (for example, not trusted in Claude Code). A blocked row is not an eligible destination. Paired migration 0050 adds it. |
| `external_projects.historical_project_id` | Nullable project used when a human tracks a session in this exact workspace without a current binding. Paired migration 0046 adds it. |

`workspace_declines` stores both the identity and external keys per
connection. The migration backfills older declines from external IDs and,
for rows with a path, any known remote and subpath. `project_aliases`
retains merged IDs and titles, `project_merge_dismissals` stores unordered
pairs by ascending project ID, and `project_events` records moves, merges,
splits and added workspaces with an attribution stamp. Data copy includes these four tables. Migration 0038 drops
`shared_paths`, `projects.archive_owner`, `project_bindings.origin` and
`external_projects.declined_at`.

The identity transaction lock is taken before row locks. On PostgreSQL it
is `pg_advisory_xact_lock`, scoped to one transaction and shared by identity
writes across all connections. SQLite relies on its single writer.
Automatic import reads the evidence, plans, applies and updates derived
resolutions in one write transaction. Confirmation recomputes the plan
under that lock. Task and schedule creation, edits, duplication and spawning
use the same lock to serialize the selected workspace with identity changes.
Session tracking uses the exact workspace's current project when bound.
Otherwise it reuses its recorded historical project. When recording that
association for the first time, it uses current group membership, a unique
strong match, or a new project. The recorded association survives workspace
refreshes and group membership edits. Task and schedule creation uses the
same association when the caller selects a workspace without naming a
project. The caller's exact workspace selection supplies the launch pin.

Explicitly unresolved backlog creates skip legacy pin selection. A duplicate
draft commits its new destination, copied or staged images, and source journal
link in the same transaction while keeping the source task intact.

Migration 0047 adds nullable `workspace_pin` to tasks and schedules on both
engines. With the owner's `connection_id`, its native ID and root identify one
catalog row. Legacy selections backfill when the recorded binding and catalog
prove the key. Prior claims provide the exact key for later retries. Other
work stays unresolved until edited. The database copy includes these fields
and the attempt rows.

Launch claims take the identity lock before the task lock, compare the
verified selection with the saved pin, and check its current catalog row.
Each attempt keeps its original connection, path, native workspace ID and
any binding revision. A nullable binding ID supports unbound destinations.
Task readers use the attempt's destination for launch history.

Replacement and retirement leave task and schedule pins on the previous
connection. Backlog work and schedule templates can be edited to select a
current destination. Forgetting a connection retains historical references
and deactivates its bindings.

Review reads the undismissed project pairs from the per-pair dismissal records.
See [workspace discovery](discovery.md) for rule priority
and [the API](api/projects.md#workspace-discovery-and-project-identity) for previews.

## Legacy columns and compatibility triggers

The #402 audit of the SQLite schema at head 25. It covers every legacy or
retired column and every compatibility trigger. Business-rule triggers
(`task_event_journal`, `journal_*`) are not listed: #399 moved them to Go
([Journal events](#journal-events)).

**Policy (decided in #402).** Anything whose only role is
legacy compatibility is dropped from **both** engines:

- **Dead:** nothing reads or writes it.
- **Fallback-only:** it is read only when the neutral column is empty on an
  old row. The neutral column is backfilled first, then the column goes.

Raw retired values are not preserved. A historical row keeps its meaning
through the neutral column: a session identity, `execution_config` or a
binding. Journal note and event text, accepted snapshot evidence and
`acceptance_requests` bytes are untouched. A legacy id the backfill cannot
resolve becomes NULL.

**Who does what:**

- The Postgres baseline (#403) omits every **Drop** row.
- SQLite dropped them in #417 (expand, backfill, contract) before #403, so
  the baseline equals the SQLite head and
  [Data copy](#data-copy-and-cutover) needs no legacy transforms. Migration
  0027 backfills the neutral columns in SQL (SQLite-only history below the
  baseline, so not a `backfill.Steps` Go migration); 0028 drops the columns,
  indexes, `question_responses` and triggers, and rebuilds `tasks`,
  `schedules`, `projects` and `threads` (`connection_id` on `tasks` and
  `schedules` is now a real foreign key).
- Load-bearing trigger logic moved to Go in #399, and migration 0026 dropped
  those triggers. #417 dropped the rest.

**Status (#417): every Drop row below is done.** The "Readers and writers"
column is the audit at head 25. How 0027 applied the backfills:

- A legacy id resolves to a connection: the row's own (a task's
  `connection_id`; a notification's task's), else an existing identity with
  that external id on a T3 connection (the local active T3 first, so a
  retired connection's id keeps its connection), else the local active T3
  (the old trigger rule), else none (NULL).
- `tasks.t3_thread_id`: "verify every row has `session_id`" became a
  backfill. A legacy id whose session another task already holds stays NULL
  (`task_session_identity` is unique).
- `execution_config` is filled only for T3-connection rows where it was NULL,
  with `store.LegacyT3Config`'s shape (the model key keeps Go's JSON
  escaping). New writes translate the legacy inputs there (create, update as a
  partial merge, duplicate, schedule spawn).

**Settled before this audit:** 0025 dropped `threads_parent_session_id_*`.

Readers and writers below are live code paths reachable from the server, API,
MCP or CLI. Test-only callers are noted where they are the only ones.

### Columns

| Item | Readers and writers today | Decision | Work first (#417 unless named) |
| --- | --- | --- | --- |
| `projects.t3_project_id` (NOT NULL UNIQUE) | Write-only inert marker (`"stage:"+uuid`, `projects.go`, `import.go`); no reader | Dropped (0028) | Remove the marker writes |
| `projects.workspace_root`, index `projects_workspace_root_idx` | Write-only `''`; no reader (0008 copied paths into bindings) | Dropped (0028) | Remove the writes |
| `projects.source` (`'app'`/`'t3'`) | Write-only `'app'`; no reader | Dropped (0028) | Remove the writes |
| `projects.t3_deleted_at` | None (read once by 0008) | Dropped (0028) | None |
| `projects.origin`, `imported_connection_id`, `imported_at`, `archive_owner` | Project import and archive-follow (`import.go`); API `origin`, `importedAt` | Keep | None |
| `tasks.t3_thread_id` | Written with `session_id` on T3 launch and adopt (`execution.go` `FinishAttempt`, `adopt.go`); read as a fallback for `externalSessionId`, as the "has started" marker (`trees.go` `unstartedSQL`, `acceptance.go`, the recorded-work rule in `journal_events.go`), and as evidence `threadId`; journal events no longer copy it (#399) | Fallback-only: Dropped (0027, 0028) | Verify every row has `session_id`; markers and evidence `threadId` read `session_id` |
| `tasks.origin_thread_id`, index `tasks_origin_thread_idx` | Insert column, but no caller sets `NewTask.OriginThreadID` (API v6 rejects it); read into a `json:"-"` field nothing uses | Dropped (0028) | `origin_session_id` already backfilled (0008) |
| `tasks.after_thread_id`, `after_task_id`, constraint `tasks_one_wait` | None; 0003 nulled both and dropped their indexes | Dropped (0028) | None (`tasks_start_pair` stayed until 0063) |
| `tasks.launch_reuse` | Always 0 outside tests (`ReuseAttempt` is test-only, `ReusesLaunch` has no caller); 0009 moved reuse into `execution_attempts` | Dropped (0028) | Remove the reads and `ReuseAttempt` |
| `tasks` and `schedules`: `provider_instance_id`, `model`, `model_options`, `runtime_mode`, `interaction_mode` | Primary storage for the legacy T3 model inputs: stored raw on create and update, copied by duplicate and schedule spawn, translated only on read (`LegacyModel`/`LegacyConfig` in `api/shapes.go`, `sync/service.go`) | Legacy storage: Dropped (0027, 0028) | Translate legacy inputs to `execution_config` on write; backfill `execution_config` where NULL. API inputs may stay, translated |
| `tasks.launch_request_id` | Launch intents | Keep | None |
| `tasks.handoff` | Per-task handoff toggle, task API | Dropped (0060) | Handoff always on ([ADR 0017](adr/0017-handoff-always-on.md)); journal startable tasks that had it off |
| `tasks.start_at`, `start_tz`, constraint `tasks_start_pair`, index `tasks_due_start_idx` | One-shot start of a backlog task; schedule spawns as `start_at = fire_at` | Dropped (0063) | One-shot starts removed ([ADR 0020](adr/0020-remove-one-shot-start.md)); journal the user's pending ones; spawned launches derive from `schedule_runs` |
| `tasks.state_revision`, `answered_revision` | First answer wins: transition journal writes, guarded send and respond (0051) | Keep | None |
| `tasks.settled_at` | Historical finish timestamp | Dropped (0035) | Backfill missing `finished_at` when converting state `settled` to `done` |
| `schedules.origin_thread_id` | Insert column, never set by a caller; `COALESCE` puts it first, into a `json:"-"` field | Dropped (0028) | `origin_session_id` already backfilled (0008) |
| `threads.t3_thread_id`, `t3_project_id`, `status`, `parent_thread_id` | The T3 mirror's key and live fields, written by `PutObservation` and read by the session API, push and binding lookup | Keep | None |
| `threads.provider_instance_id`, `creation_source`, `run_count` | No writer; old values still appear in session JSON | Dropped (0028) | Remove them from `threadSelect` and the session API shape |
| `threads.latest_run_status` | None | Dropped (0028) | None |
| `threads.recent_runs` | No writer; read only by `ThreadRuns`, which has no caller | Dropped (0028) | Remove `ThreadRuns` |
| `threads.pending_question_count` | No writer (`SetPendingQuestionCount` has no caller); read in `min()` into `json:"-"` fields | Dropped (0028) | Remove it from the `min()` reads |
| `threads.parent_session_id` | Written by `PutObservation` (0025); never read | Dropped (0028) | Remove the write (`parent_thread_id` stays the mirror's parent) |
| `threads.link`, `last_word_item_id` | Written by `PutObservation`; read only as acceptance-preview fallbacks that the observation overwrites | Fallback-only: Dropped (0027, 0028) | Evidence reads `execution_observations` only |
| `threads.pull_requests` | No writer (PRs arrive as observation artifacts); old values feed task `artifactLinks` and the acceptance-preview fallback | Fallback-only: Dropped (0027, 0028) | Old PR links leave `artifactLinks`; accepted evidence keeps its copy |
| Other `threads` columns (`title`, `execution_state`, `settled*`, `branch`, `worktree_path`, run ids and times, `last_word_*` except `item_id`, `model`/modes, `observed_state`, `session_id`, `stage_project_id`, ...) | `PutObservation`, `SetObservedState`; session API, push, acceptance | Keep | None |
| `threads` indexes `threads_status_idx`, `threads_updated_at_idx`, `threads_root_created_idx`, `threads_t3_project_id_idx` | Used only by `ListThreads` and `Stats`, which have no caller since `/api/threads` and `/api/stats` were removed | Dropped (0028) | Remove those store functions |
| `notifications.t3_thread_id` | Written beside `session_id` (`notify.go`); read as a fallback for the key and `externalSessionId` | Fallback-only: Dropped (0027, 0028) | Backfill `session_id`; the key reads `session_id` only |
| `task_handoffs.source_thread_id` (NOT NULL), `task_launch_bases.source_thread_id` | Written beside `source_session_id` (`sync/handoff.go`, `sync/service.go`); read for API `sourceThreadId` | Fallback-only: Dropped (0027, 0028) | Backfill `source_session_id`; `sourceThreadId` derives from it (T3 sessions) or leaves the API |
| `journal_entries.source_thread_id` | Old task events only (`task_event_journal` copied it until 0026; Go events write `source_session_id` only); the note input is unreachable; `COALESCE` puts it first for API `sourceThreadId` | Fallback-only: Dropped (0027, 0028) | Backfill `source_session_id`; derive `sourceThreadId`; note and event `text` unchanged |
| `task_acceptances.source_session_id` | Set by Go on insert from the task's session (#399; `acceptance_session_insert` until 0026); read as a fallback when evidence has no `session` | Keep | None |
| `question_responses` (table) | None (read once by 0008) | Dropped (0028) | None |
| `t3_connection`, `opencode_settings`, `claude_settings`, `codex_settings` | Legacy harness setup | Dropped (0036) | Copy settings, secrets and sync status into the generic tables |

### Triggers

The legacy-id triggers each fill a `*_session_id` column from a bare
`*_thread_id`, under the local machine's active T3. With no active local T3
their `session_identities` insert fails on NOT NULL `connection_id` and aborts
the write (the 0025 failure).

| Trigger | Today | Decision | Work first |
| --- | --- | --- | --- |
| `threads_session_id_insert/update` | Redundant: `PutObservation` always sets `session_id` | Dropped (0028) | None |
| `tasks_session_id_insert/update` (no guard) | Redundant live: launch and adopt set `session_id` with the same identity; only test-only `Transition{ThreadID}` relies on it | Dropped (0028) | Tests set `session_id` |
| `tasks_origin_session_id_*`, `schedules_origin_session_id_*` (no guard) | Fire only for `origin_thread_id`, which no live caller sets | Dropped (0028) | Drop with the columns |
| `notifications_session_id_*` | Redundant: Go resolves the session first | Dropped (0028) | None |
| `task_launch_bases_source_session_id_*` | Redundant for live writes | Dropped (0028) | None |
| `task_handoffs_source_session_id_*` | Was load-bearing for legacy evidence with `threadId` and no `session` (aborted the launch without a local T3) | Dropped (0026) | Done in #399: `recordHandoff` resolves the source session (evidence, else the legacy T3 rule, else none) |
| `journal_entries_source_session_id_*` | Redundant: notes resolve in Go; Go task events set `source_session_id` and no longer set `source_thread_id` | Dropped (0028) | None |
| `thread_project_insert` | Was load-bearing: the only writer of `threads.stage_project_id` (project activity reads it) | Dropped (0026) | Done in #399: `mirrorThread` sets `stage_project_id` (task's project, else the single active binding) |
| `acceptance_session_insert` | Was load-bearing for `task_acceptances.source_session_id` | Dropped (0026) | Done in #399: `insertAcceptance` sets it |
| `tasks_connection_insert/update`, `schedules_connection_insert/update` | Foreign-key substitute: 0008 added `connection_id` with `ALTER TABLE` and a default, which cannot carry `REFERENCES`. `schedules_connection_insert` is the only guard against an unknown schedule connection | Dropped (0028) | Postgres: a real foreign key. SQLite (#417): rebuild `tasks` and `schedules` with the foreign key |

### JSON columns

Go marshals every JSON value it writes, so key order and whitespace are
already Go's. **Evidence** means bytes are compared or must stay exactly as
recorded. It is `text` on Postgres. Everything else is **queried** (by SQL or
by Go decode) and is `jsonb`.

| Column | Class | Postgres |
| --- | --- | --- |
| `acceptance_requests.input` | Evidence: idempotency compares bytes (`previous != string(raw)`) | `text` |
| `task_acceptances.evidence` | Evidence: an immutable accepted snapshot (its `evidenceVersion` hash comes from the Go struct, not the stored bytes) | `text` |
| `acceptance_requests.result` | Queried: decoded for idempotent replay | `jsonb` |
| `execution_observations.observation` | Queried: `json_extract` in execution, acceptance, notifications, push, tasks | `jsonb` |
| `tasks`/`schedules.execution_config`, `harness_connections.new_task_config`, `notification_preferences.notify_events` | Queried (decoded) | `jsonb` |
| `harness_settings.settings`, `harness_secrets.value` | JSON objects and opaque values compared by value | `jsonb` |
| `steering_events.payload` | Dropped with its table (0061) | none |
| `execution_attempts.intent`, `checkpoint`, `observed_session` | Queried (decoded; the checkpoint is opaque adapter state) | `jsonb` |
| `tasks`/`schedules.model_options`, `threads.pull_requests`, `threads.recent_runs`, `question_responses.answers` | Dropped (see Columns) | none |
| `tasks.workspace`, `schedules.workspace` | Dropped (0034, #420; moved into `execution_config` options by 0033) | none |

Session links come from the latest observation in either placement. An
unconfirmed attempt retains its saved resume command when its observation
could not be stored. Existing attempt and acceptance evidence keep their
stored format.

`journal_entries.text` and `journal_launch_context.instructions` are plain
text, not JSON, and stay `text`.

`execution_observations.observation` carries the session's `usage` when the
harness reports one (#380, no migration: a new key in the JSON). Usage is
cumulative per session, so `PutObservation` keeps the stored usage when a
new observation has none.

The same JSON carries optional display `facts`. Old observations decode
without facts. These values require no schema migration on either engine.

Stage stores its sample capture time as `stageCapturedAt` in the stored
observation JSON to order snapshots with equal harness timestamps. Older
rows use the storage receipt time in `observed_at`. The adapter and API
observation payloads keep their existing format.

### Doc claims this audit corrects

- [execution.md](execution.md): `LegacyConfig` is not the only reader of the
  legacy model columns. Duplicate, schedule spawn and patch validation also
  read them.
- [api.md](api.md): legacy model inputs are stored as sent and translated on
  read, not on write.
- #417 rewrote both when it dropped the columns.

## Design only: Events, Leases

Not built. Each needs a port with a single-process SQLite fallback before a
multi-replica Postgres deployment exists. Until then "one replica" holds on
both engines.
[ADR 0041](adr/0041-events-commands-and-many-servers.md) designs both.

- **Events** (#409): publish and subscribe. Postgres `LISTEN/NOTIFY`
  carrying ids that subscribers re-read; SQLite in-process. Today's
  in-process users: the notification inbox stream and the connections cache
  invalidation.
- **Leases** (#409): one holder per named job across replicas (schedulers,
  per-machine runners, the worker channel owner). Postgres advisory-lock or
  lease-row leases with renewal; SQLite always the one holder.
