# Server runtime contract

How one Stage server process listens, owns its data, reports readiness and
version, and which requests it accepts. Desktop, the CLI, stdio and HTTP MCP,
the PWA and OS services all rely on this. Code: `server/internal/{serve,listen,instance,filelock,guard,buildinfo,config}`.

## One process, many listeners

`stage serve` serves one handler set, store and background runtime
(sync, links, schedules, notifications, the T3 connection) on every
configured listener. The listeners are not separate instances.

Personal is the default, including desktop and trusted home LANs with
workers. Anyone who can reach a personal product listener has implicit
operator access. Shared access adds named accounts in isolated teams: Team
or Private work, machines owned by whoever paired them and shared
deliberately, and live sessions private to whoever started the run
([ADR 0033](adr/0033-teams-v1.md)). Every installation has a default
team; the setup claimant becomes instance admin and its admin. Members
run code wherever the machines they may use permit. Use separate OS
accounts or hosts when work requires stronger process isolation. The
installation owner's OS account protects secrets and recovery. See
[ADR 0009](adr/0009-shared-access.md).

Set `STAGE_MULTI_USER=1` (`true` also works) or pass `stage serve --multi-user`
to opt in. An explicit foreground flag takes precedence over the environment.
The per-user service reads `STAGE_MULTI_USER` from `service.env` and rejects
the flag with `--managed`. Use the environment for container deployments.

Migration 0040 introduces a durable installation ID distinct from the
process `instanceId` and the build identity (`stage` or `stage-dev`). Stage
resolves the database's mode after migration and before starting the
runtime. Shared state is sticky across restarts, including when the opt-in is
omitted. Explicit `0`, `false` or `--multi-user=false` fails with exit 78
against shared data. Remove the false setting or enable shared access to start
again. Claiming a personal database keeps user 1, existing work and paired
workers. Shared startup serves static files, setup, health
and authenticated worker liveness while the first admin claim is pending.
Product requests return `403 setup_pending`. Work-producing observation,
discovery, release, and schedule runners start after claim. Recurring fires
due before the claim are recorded as missed. Tasks a fire spawned and did
not launch yet, and dependent work, resume through their existing claim and
launch fences.

`STAGE_LISTEN` takes a comma list; `--listen` can be repeated (or take a
comma list), and when given it replaces `STAGE_LISTEN` entirely. Each item is:

| Item | Meaning |
| --- | --- |
| `host:port` | TCP. An empty host means all interfaces. |
| `unix:/abs/path.sock` | An explicit Unix socket, mode `0660`. `unix:///abs/path.sock` also works. |
| `unix` | The private default socket for this data dir (below), mode `0600`. |

With nothing configured the listener is `127.0.0.1:7380`, as before. Single
values keep their old meaning. Empty items and duplicates are errors.

| Profile | Listeners |
| --- | --- |
| Foreground / compose (unchanged) | `127.0.0.1:7380` (compose: `0.0.0.0:7380` inside the container) |
| Per-user service ([service.md](service.md)) | `stage serve --managed`: listeners from `service.env` `STAGE_LISTEN`, default `unix`, which is required (TCP is opt-in: `unix,127.0.0.1:7380`) |

### Shared setup and owner recovery

Set `STAGE_PUBLIC_URL` to the origin people use in their browser. Use an
HTTPS proxy for access from other machines. Bind Stage to loopback TCP or
give the proxy access to a protected Stage product socket. Shared startup
rejects non-loopback TCP listeners, including wildcard binds. For a
container using loopback, the proxy needs access to the same network
namespace. Override the image's default listener with
`STAGE_LISTEN=127.0.0.1:7380` and publish only the proxy's HTTPS port. The
bundled personal Compose configuration fixes a wildcard listener inside
the container and needs a topology change before it can run in shared mode.
For a reused Docker volume or bind mount, ensure the mounted data directory
is owned by the Stage runtime user (UID 65532 in the image) and has mode
`0700` before enabling shared access.
Preserve the canonical public `Host` and browser `Origin` at the
proxy, including the port when it is non-default. Forwarding headers carry
no authority. For local HTTP testing, set
`STAGE_PUBLIC_URL=http://127.0.0.1:7380` and include `127.0.0.1:7380` in
`STAGE_LISTEN`. A personal server on a private socket needs no browser URL.

On the first shared start, Stage issues a first-admin setup link valid for
30 minutes and prints it once to the operator's terminal. Managed, container,
and redirected foreground runs write it to `<data dir>/owner/bootstrap.txt`
with mode `0600`. Normal logs identify the file, and service status and Copy
Diagnostics never include its contents. Stage removes the file on shutdown,
restart, setup reissue or successful claim. On a pending restart, Stage prints the reissue
command and keeps any valid link until the owner replaces it.

Run `stage owner reissue-setup` on the server as the installation owner to
replace the setup link. After claim, use
`stage owner recover-admin --email EMAIL` to issue a 30-minute reset link for
an active admin. The command prints the link for private delivery.
Recovery follows the instance role only (Teams v1, ADR 0033): it never
resets an account that only administers a team, and
team admins have no reset or disable power. Stage refuses to remove,
demote or disable a team's last active admin. If that admin is
unreachable, an instance admin can still issue a member password reset
for the account but cannot join the team, take it over or reopen its
first-admin invitation. No owner command recovers team administration;
that is a separate proposal. Set
`STAGE_DATA_DIR` to the server's data dir if it differs from the default.
Commands connect to `<data dir>/owner/control.sock`, a separate `0600` Unix
socket in an owner-only directory. Shared startup requires the data directory
to be owned by the Stage process user with mode `0700`. Keep the owner paths
private when configuring volumes or proxies. Product Unix and TCP listeners
do not carry owner control.

Shared browser login and redemption use the exact configured origin. A
browser session uses a host-only `stage_session` cookie with `HttpOnly`,
`SameSite=Lax` and `Path=/`. The cookie is `Secure` for an HTTPS public
origin, including when the protected upstream hop uses HTTP. Cookie-based
writes, including logout, require the same exact origin. Production
proxies must expose only the HTTPS browser origin.

On the Docker image, run the commands through `docker exec CONTAINER /stage
owner …` as the container's Stage user. Read the first setup link privately
on the Docker host with `docker cp CONTAINER:/data/owner/bootstrap.txt - |
tar -xO`, using the configured data directory if it differs from `/data`.

## Machine profile and hosted harnesses

The way the server runs decides which harnesses it may run
([execution.md](execution.md#modules-and-the-registry)). Connected harnesses (a
service Stage connects to: OpenCode, T3) run on every profile. Hosted
harnesses run as processes on this machine and need a profile that allows
local processes. Claude Code is one ([execution.md](execution.md#claude-code-adapter)): its
background sessions belong to Claude's per-user daemon, which a launch from
the managed service starts in its own systemd user scope (Linux), so
restarting Stage leaves them running. Sessions Stage launches post
[Claude Code hooks](#claude-code-hooks) to a private loopback listener.
Codex is another
([runtime](#codex-connection)): its app-server daemon outlives Stage too.
A worker hosts both on its machine under the same rule.

| Profile | When | Local processes |
| --- | --- | --- |
| `desktop` | `stage serve --managed` (the per-user service the desktop app ensures), or `stage worker run --managed` (the worker service) | yes |
| `server` | foreground `stage serve` or `stage worker run` | only with `--local-harnesses` or `STAGE_LOCAL_HARNESSES=1` (desktop dev, tests, a worker in a terminal) |
| `container` | `STAGE_MACHINE_PROFILE=container`, set by the Docker image | never, whatever else is set |

`GET /api/harnesses` reports the profile and, per harness, whether it is
available here with the reason when not. A harness that is not available
is refused with that reason everywhere: its setup routes answer 409
`harness_unavailable` without starting anything, the server composes no
setup or adapter for it, and a task on a connection of that kind (one a
desktop run left in the same data dir) cannot start (409
`connection_unavailable`). A remote machine follows its worker's profile:
the worker reports it over the channel, and its unavailable reason names the
worker's fix (`stage worker run --local-harnesses`, or the worker service);
until the worker described it since the server started, every kind is
listed and setup answers that the machine is offline or still starting
([execution.md](execution.md#remote-machines)). The profile is not stored: it is
computed at each start. Every connection belongs to a machine
(`harness_connections.machine_id`); one local machine (`machines` id 1)
exists until workers do. While its label is unset (migration 0022 unsets the
old `This computer` seed), each start names it from where the server runs:
the host of `STAGE_PUBLIC_URL` in the `container` profile (a container's
hostname is a random id), the hostname otherwise, else `Stage server`. A
rename is never replaced.

## Identity and paths

The installation identity (`buildinfo.Identity`, default `stage`) is fixed at
build time:

```sh
go build -ldflags "-X github.com/flexdinesh/stage/server/internal/buildinfo.Identity=stage-dev" ./cmd/stage
```

A developer installation built this way can never use the stable paths.
Release builds use `stage`, developer builds (`mise run dist`) `stage-dev`
([release.md](release.md)). The identity derives:

| What | Path |
| --- | --- |
| Default data dir | `$XDG_DATA_HOME/<id>`, else `~/.local/share/<id>` (macOS: `~/Library/Application Support/<id>`). `STAGE_DATA_DIR` overrides it. |
| Shared socket dir | Linux: `$XDG_RUNTIME_DIR/<id>/`. macOS: `~/Library/Application Support/<id>/run/`. |
| Default socket | `<shared>/stage.sock` for the identity's default data dir; `<shared>/stage-<8 hex of sha256(data dir)>.sock` for any other data dir. On Linux without `XDG_RUNTIME_DIR`: `<data dir>/run/stage.sock`. |
| T3 client name | `<id>`, plus ` dev` with `STAGE_ENV=dev` |
| Service unit / label | `<id>.service`; launchd label `buildinfo.ServiceLabel`, default `io.github.flexdinesh.<id>` |
| Service config, definition, logs | see [service.md](service.md#paths-per-identity) |

The data dir is canonical: symlinks are resolved after the directory is
created, so one directory has one identity however it is spelled.

The managed server claims an armed [startup trace](service.md#startup-trace)
before loading `service.env` and acquiring the data-dir lock. The report is
scoped to installation identity and stored outside the data directory, so it
can record a stalled data-directory check. Foreground servers do not claim it.

The data dir is required on both storage engines: it holds `stage.lock`,
the `<data dir>/run` sockets and logs, and on SQLite `stage.db` and
`backups/`. `STAGE_DATABASE_URL` selects the engine: unset is SQLite at
`<data dir>/stage.db`; `postgres://` or `postgresql://` is Postgres, only in
a binary built with the `postgres` tag (the Docker image; example:
`examples/postgres/`); any other value,
or a Postgres URL in a binary without the tag, exits 78 before the data dir
is touched. The per-user service, and so the desktop app, is SQLite only
([service.md](service.md#serviceenv), [storage.md](storage.md#engines-and-selection)).
No log line or error prints the URL.

Socket paths over the OS limit (107 bytes on Linux, 103 on macOS) are
rejected with an error at parse time instead of failing at bind. The fix is a
shorter explicit `unix:/path`.

## Permissions

- Data dir: created `0700`. On SQLite an existing looser one logs a warning,
  and `stage.db` is kept `0600` ([storage.md](storage.md#sqlite)).
- Default socket: its directory is created `0700`. It must be a real
  directory (not a symlink), owned by this user, with no group or other bits;
  otherwise the server refuses to start. The socket is `0600` and its lock
  `0600`.
- Explicit sockets: `0660`, as before (a proxy in the socket's group can reach
  it). Their directory is the operator's responsibility.

## Ownership and locks

Ownership is proven by `flock(2)` locks that the process holds for its whole
lifetime. The kernel releases them when the process dies, so neither a PID
file nor a socket probe is ever the proof.

| Lock | Guards | Holder record |
| --- | --- | --- |
| `<data dir>/stage.lock` | One server per data dir, on any listen addresses: no duplicate scheduler or sync on one `stage.db`. | JSON: pid, instanceId, identity, version, commit, startedAt, listener URLs, and for `--managed` `managed`, `manager` (`systemd`/`launchd`) and `service` (unit or label). Informational (error messages, `stage service status`). |
| `<socket>.lock` | One server per socket path. A live lock also tells clients a server owns the socket. | none |

Startup order:

1. **Lock the data dir.** If it is held, exit at once (status 75) with `data dir … is in use by another stage server (pid N, version V, listening on …)`, plus a hint to run `stage service stop` when the holder is the managed service. The server does not wait. It also starts nothing and binds nothing.
2. **Open every listener in order.** For a socket, take its lock. Under the lock, an existing socket file that refuses connections is stale (its owner died) and is replaced. A regular file is refused. So is a socket that answers (a server predating the lock) or one that cannot be probed. If any bind fails, the listeners already opened are closed, their sockets removed and their locks released. The database has not been touched yet.
3. Record the holder in `stage.lock`.
4. Open the database and guard its schema ([below](#schema-and-backups)). The startup log names the engine (`database engine=sqlite path=…` or `database engine=postgres`), never the URL. On Postgres, connecting and taking the database's ownership lock ([storage.md](storage.md#single-owner)) are bounded at 30 s (unreachable: exit 1, for the restart policy to retry; held by another server: exit 75). A schema newer than this binary exits 78; pending migrations on a non-empty database are preceded by a backup (a failed backup exits 1, unmigrated). Log one warning naming any removed harness environment variable still set (`T3_URL`, `T3_PUBLIC_URL`, `T3_ADMIN_TOKEN`, `OPENCODE_URL`, `OPENCODE_PUBLIC_URL`, `OPENCODE_WEB_URL`, `OPENCODE_USERNAME`, `OPENCODE_PASSWORD`: no longer read; set the connection up in Machines). Migrate, start T3 (its URL: the one saved with the T3 `url` setting (`PUT /api/harnesses/t3/settings` or `stage harness t3 set url=URL`), else `http://127.0.0.1:3773`; an unpaired T3 is never contacted in the background), recover launching tasks (`RecoverLaunching`, so a restart relaunches nothing), and start the background loops.
5. Serve all listeners, then send `READY=1` to systemd.

`filelock.Acquire` retries for up to 500 ms. A client briefly probing a
socket lock (below) therefore cannot fail a server that is starting. A real
second owner is still refused within that time.

Locks need a local filesystem; `flock` is unreliable on some network
filesystems. Lock files are never deleted, because deleting them would let
two owners lock different inodes.

## Cleanup ownership

| Artifact | Created by | Removed by |
| --- | --- | --- |
| Socket file | the server | the server on shutdown. After a crash, the next server removes it under the socket lock. |
| `*.lock` files | the server | never (they are empty or informational) |
| Default socket dir, data dir | the server | never |
| `<data dir>/backups/stage-schema*.db` | the server, before a migration | the server, keeping the newest 3 |
| `<data dir>/claude/hooks-settings-v1.json`, earlier hooks settings files, and `delivery-v1-<session UUID>` markers (worker: `<worker dir>/claude/`) | the server (or worker) with its Claude Code adapter | kept for sessions that wake again ([Claude Code hooks](#claude-code-hooks)) |
| `<data dir>/claude/images/stage-<requestId>/` (worker: `<worker dir>/claude/images/`) | a Claude Code launch with images ([execution.md](execution.md#claude-code-adapter)) | a rejected launch (its own folder); any launch with images, for folders older than 30 days |

## Shutdown

On SIGINT or SIGTERM:

1. Send `STOPPING=1` to systemd.
2. Background loops and transcript (SSE) streams end, so open streams do not delay shutdown. A [background job](#background-jobs) in progress is canceled and goes back to the queue. One that already finished its work saves that first (at most 5 s), so it does not repeat.
3. The HTTP server stops accepting connections and drains in-flight requests for up to 100 s. In-flight launches are bounded at 90 s, the background ones of [Start ready](execution.md#launch-batches) included: the server waits for those and leaves queued ones for its next start. Service stop timeouts must exceed 100 s: compose `stop_grace_period: 2m`, systemd `TimeoutStopSec=110s`, launchd `ExitTimeOut 110`.
4. T3 and the database close, sockets are removed and their locks released.
5. The data-dir lock is released last.

An explicit desktop Quit does not stop the server.

## Exit status

| Status | Meaning |
| --- | --- |
| 0 | clean shutdown (SIGINT/SIGTERM) |
| 1 | any other failure (bind error, database, shutdown timeout, database ownership lost while running) |
| 2 | bad command line (for example `--managed` with `--listen`) |
| 75 | the data dir is held by another server, or (Postgres) the database's ownership lock is ([storage.md](storage.md#single-owner)) |
| 78 | invalid configuration (`STAGE_*`/`T3_*` values, `service.env`, socket path; a `STAGE_DATABASE_URL` that is not `postgres://`/`postgresql://`, or a Postgres URL in a binary built without the `postgres` tag), or a database schema newer than this binary |

systemd does not restart on 75 or 78 (`RestartPreventExitStatus`). launchd
cannot exclude exit codes, so a `--managed` server on macOS logs the reason
and exits 0 for those two.

## Schema and backups

Migrations are goose versions per engine (`server/internal/db/sqlite/migrations`,
`server/internal/db/postgres/migrations`, same version numbers, tracked in
`goose_db_version`). In `stage version --json`, `product` identifies the
binary as `stage` or `worker`. Stage Worker omits database metadata.
On Stage, `schema` is the highest this
binary knows and `engines` the engines built in (`["sqlite"]`, or
`["sqlite","postgres"]` with the `postgres` tag); `/api/health` `schema` is
the database's and `engine` the running engine. The backups below are
SQLite's; Postgres backups are the operator's ([storage.md](storage.md#backups)).

- Database newer than the binary (a downgrade): refused, exit 78,
  `database schema N is newer than this Stage (knows M): install a newer
  Stage or restore a backup (docs/install.md#recovery)`. Nothing is written.
- Older and non-empty: `VACUUM INTO
  <data dir>/backups/stage-schema<N>-<UTC yyyymmddThhmmssZ>.db` (dir `0700`,
  file `0600`, logged), then migrate. SQLite keeps the newest 3 backups.
  If pruning fails, the adapter logs a warning and migration continues.
  If backup creation fails (for example a full disk), the server exits 1 with the
  database untouched and no partial backup.
- Fresh or up to date: no backup.

## Background jobs

`internal/jobs` runs the [Queue](storage.md#queue) ([ADR 0004](adr/0004-queue-port.md)).
`serve` owns its one `Runner`: it starts with the other background loops, once
the access gate opens, and stops with them. It holds no business rules. Each
kind has a handler with its attempts, timeout and backoff; Web Push delivery
([notifications.md](api/notifications.md#push-delivery)) and
[run stops](execution.md#run-stop) use it.

- **Waking.** A producer kicks the runner after its commit. Otherwise it wakes
  when the next known job is due, and at least every 30 s.
- **Machine jobs.** A job for a machine is claimed only while that machine is
  online (`Runner.Machines`), so an offline one spends no attempts. A worker's
  ready snapshot kicks the runner.
- **Concurrency.** Up to 16 jobs at once. A handler that shares a slow
  dependency limits itself (Web Push: 4 requests per push service).
- **Outcome.** A run ends done, retried later, released (no attempt spent) or
  discarded. A handler's own writes commit with its completion. Retry delays
  double up to a cap, give or take a quarter. A panic fails the run, not the
  server.
- **Crash.** A job runs under a lease longer than its timeout (65 s). After a crash it runs again when the lease ends, or at the next start
  if that is later. Handlers therefore tolerate a repeat.
- **Prune.** Ended jobs are deleted hourly, 24 hours after they ended.

## Readiness and discovery

- **systemd:** with `NOTIFY_SOCKET` set (`Type=notify`), the server sends `READY=1` once every listener serves and `STOPPING=1` when shutdown begins. Without it, nothing is sent (foreground, launchd).
- **Polling:** connections that arrive during startup wait in the listen backlog until serving starts. `stage status --wait DUR` polls `/api/health` until it answers 200. `stage service start --wait DUR` waits for the service the same way and also checks that the data-dir holder is the service's own process.
- **Client resolution** (CLI, `stage mcp`, and `stage status`):
  1. `--url`
  2. `STAGE_AGENT_URL` for agent commands, then `STAGE_URL`
  3. The shared local agent socket for agent commands, then the ordinary default socket. Both derive from `STAGE_DATA_DIR` (or the identity default) and require a held `.lock`. A stale socket file left by a crash is skipped.
  4. `http://127.0.0.1:7380`

  `stage auth` and CLI commands with `--human` use the product address.
  Resolution is read-only. Agent commands never start a server.
- **`stage service`** ignores `--url`/`STAGE_URL`: it targets this
  installation's service and its socket only ([service.md](service.md)).
- **`stage setup mcp`** (and `stage setup --mcp`) pins the verified private
  shared agent socket or the selected network address with
  `--credential-file FILE`. The MCP config carries the path and loads the
  current file at runtime. Personal setup still uses the explicit
  `STAGE_URL` or the stdio server's own resolution. For direct HTTP MCP on
  shared Stage, add the bearer in the MCP client's secret settings.
  `stage setup --check` reports the server, API version and caller detection.

## Health and version

`GET /api/health` (contract in [api/health.md](api/health.md#health)):

- It answers 200 whenever the server and its database work. Personal and
  authenticated human requests receive build and instance metadata.
- A harness being offline is still 200 (`harnesses[].connected: false`).
  "Stage is live and ready" is therefore separate from "a harness is
  reachable".
- It never calls a harness, so it answers at once while T3 hangs (desktop
  polls it every 5s). `harnesses` reads each connector's memory-only summary
  (T3: a valid token T3 has not rejected). T3's reachability (a 10s-cached probe of
  `{T3 URL}/.well-known/t3/environment`), the setup state and auto-pair are
  `GET /api/harnesses/t3/status` ([api/connection-setup.md](api/connection-setup.md#t3-details)), which refreshes a
  stale probe for at most 3s.
- 503 means the database query failed.
- Detailed responses show `engine` as `sqlite` or `postgres`. `stage status`
  shows the engine next to the database state when available.
- It does not expose paths, the pid or the database URL.
- Shared public health reports database readiness, service and API versions,
  and whether setup is pending. The local service probe on the product Unix
  socket also receives `instanceId` to match the data-dir holder. Active
  human sessions receive the detailed fields, including harness status.
  Only active members of the default team receive them, because the
  harness summaries describe the main machine, a default team machine.
  Instance admins without that membership and members of other teams get
  the public subset. Health takes no team selector.

Every `/api` response carries `Stage-Api-Version: <n>` (`buildinfo.APIVersion`,
currently 10). Health reports the same value in `apiVersion`. Upgrade
servers, workers, the CLI and desktop together for the [API v10
changes](api/changes.md#api-v10-changes) (Teams v1, worker channel protocol 4).

API v2 replaces mutable task notes with append-only task/tree journals and
`initialNote` on task creation/adoption. Old task notes are discarded; existing
task events stay. Historical tree recording begins at rollout. Schedule notes
remain templates for each spawned task. Upgrade clients and server together.

- The Go client (CLI, stdio MCP) refuses any response whose version differs:
  `stage server at … speaks API vN, this client vM`. A response without the
  header (a server older than this contract) is accepted.
- A different build `version` is not an error. `stage status` reports it, and
  desktop shows a non-blocking banner for it (ADR 0001).
- `stage status [--wait DUR] [--json]` exits 0 when ready (T3 offline
  included), 1 when unreachable, unhealthy or on another API version, and 3
  when `--wait` expires.

Version stamping: `mise run build` sets `Version` (from `git describe`) and
`Commit`. Other builds report `version: "dev"`, with the commit taken from
Go's embedded VCS info when it is available. The Docker image reports `dev`.

## Request origin policy

`/api/` and `/mcp` pass through `guard.Policy`. Static UI routes do not,
nor do the app icon files the server draws (`/manifest.webmanifest`,
`/favicon.ico`, `/favicon.svg`, `/favicon-need.svg`, `/icons/*.png`; `internal/appicon`):
browsers fetch them without credentials, so they are public on every
listener, shared ones included, and name the local machine while its icon
is customized ([DESIGN.md](../DESIGN.md) "Brand mark").
The policy checks Host and browser origin. Reaching a personal listener
grants full control. Keep personal listeners on a trusted network or use
an authenticating HTTPS reverse proxy with a private upstream. Shared
listeners also enforce [principal and credential policy](api/access.md#shared-access-transport).

Checks, in order:

1. **Host (anti DNS rebinding).** Allowed:
   - IP literals (a rebound name never produces one);
   - `localhost`;
   - hostnames from `STAGE_ALLOWED_ORIGINS`;
   - the hostname of `STAGE_PUBLIC_URL`;
   - on Unix listeners only, `stage` (the Go client) and `stage.invalid` (desktop bridge B). Single-label `stage` can be spoofed on a LAN, so it is refused over TCP.

   Any other host gets `403 host "…" not allowed: add its origin to STAGE_ALLOWED_ORIGINS …`, and the server logs it once per host. The port is ignored.
2. **Fetch metadata.** A request with `Sec-Fetch-Site: cross-site` or `same-site` gets 403 unless its `Origin` is trusted. This applies to GET too, so other sites cannot embed `/api` images or streams.
3. **Unsafe methods.** POST, PUT, PATCH and DELETE go through Go's `http.CrossOriginProtection`. The trusted origins are the allowed origins, plus `mygo://localhost` (the desktop webview) on Unix listeners only. Failure: 403.
4. **Body type.** A non-empty body on an unsafe method must be `application/json` or `multipart/form-data`, else 415. This closes the `text/plain` and form-encoded CSRF vectors.

Trusted origins are `STAGE_ALLOWED_ORIGINS` (a comma list of
`http(s)://host[:port]`; invalid entries stop startup) plus the origin of
`STAGE_PUBLIC_URL`. `X-Forwarded-*` headers carry no authority. A personal
proxy can rewrite Host to loopback when the browser's Origin is trusted.
Shared browser requests must use the canonical public Host and Origin.

| Client | Why it passes |
| --- | --- |
| CLI / stdio MCP over a socket | Host `stage` on a Unix listener; no Origin |
| CLI over TCP, HTTP MCP clients | no browser Origin. Personal `/mcp` keeps the MCP SDK's localhost check. Shared `/mcp` accepts its canonical proxy Host with an agent credential. |
| Browser / PWA, same origin | `Sec-Fetch-Site: same-origin` |
| Vite dev proxy | Host `localhost:5173`; same origin |
| Desktop webview (bridge B), this machine | Host `stage.invalid` on the socket; the bridge strips `Origin` and `Sec-Fetch-*` after checking them itself (a cross-site request or another page origin never reaches the server) |
| Desktop webview (bridge B), remote server | the saved URL's Host over TCP, no `Origin` or `Sec-Fetch-*` (stripped as above): passes when that host is an IP literal, `localhost`, in `STAGE_ALLOWED_ORIGINS` or `STAGE_PUBLIC_URL`'s; otherwise 403, which the desktop explains ([desktop.md](desktop.md#servers)) |
| Tailscale serve / Caddy | its origin is `STAGE_PUBLIC_URL` or listed in `STAGE_ALLOWED_ORIGINS` |

**Upgrade note:** a proxied hostname that is neither `STAGE_PUBLIC_URL`'s host
nor listed in `STAGE_ALLOWED_ORIGINS` now gets 403. Add it before upgrading.

## One-time input

[One-time requests](reference/secret.md) are off without an explicit
trusted [local](#enable-a-local-consumer) or [worker](#enable-a-worker-consumer)
policy. Startup runs [receipt recovery](storage.md#one-time-decisions)
under database ownership before accepting requests. The server never
forwards owner input to an agent, gateway or harness session.

- Shared review requires the owning account's browser cookie on the
  configured canonical Host through the normal protected upstream. Keep
  the exact Origin on writes and check it on reads when present. The
  existing HTTPS proxy or direct local browser rules apply. No CLI bearer,
  agent socket or worker authority. A shared desktop uses its bound browser
  session. Disable proxy request-body logging, buffering to disk, tracing
  and retries before opting in.
- Personal activation requires every product listener to be private Unix
  or loopback TCP. A wildcard, LAN or group socket disables the provider.
  For the desktop bridge, require the configured owner-only Unix socket,
  Host `stage.invalid` and its `Stage-Desktop` scheme marker. The bridge
  validates the page and strips Origin. The marker is public. For direct
  HTTP require a loopback peer and local address, matching IP or localhost
  and port, same-origin fetch metadata and exact Origin on writes. Do not
  expose these listeners through a proxy. Local processes can reproduce
  these requests. Opt in only on a trusted single-user host.
- Keep all private responses out of caches. Do not retry a decision after
  disconnect. Held input and dispatch are checked for loss of authorization
  at use and periodically while active. Cancellation is cooperative and
  cannot undo effects already started.

### Enable a local consumer

Leave `STAGE_SECRET_CONSUMER` unset to disable local delivery. Set it only on
a trusted host where the account and the **entire consumer** are trusted,
including libraries, configuration and working directory. Anyone with the
same OS account can impersonate the local user or modify their files.
This is the [trusted-host path](adr/0046-one-time-secrets.md#trusted-host-product-path).
It requires no additional service, registration or Docker.

| Deployment | Support |
| --- | --- |
| Linux or macOS desktop service | Set the single line below in [service.env](service.md#serviceenv), mode 0600, then restart the service. Inherited values are ignored. |
| Foreground Linux or macOS | Set the variable in the server environment and use `stage serve --local-harnesses`. This also permits local harness processes. |
| Personal | Use the private desktop bridge or a direct same-origin loopback browser. All listeners must meet the restrictions above. Omit team and account IDs. |
| Shared | Also pin positive numeric `teamId` and `accountId` in the top-level object. Use the initiating account's browser session and a team-bound account credential for the proposing agent. A machine credential alone cannot propose. |
| Worker, container profile, root, personal LAN or group bind, scheduled or agent-claimed task | Disabled for this policy. No elevation or fallback. |

1. Choose a single project ID and a dedicated native program that accepts
   one UTF-8 line on stdin and works with an empty environment. Use absolute
   paths outside workspaces. The program, directory and parents must belong
   to root or the Stage user, with no symlinks or group/other write bits.
   A root-owned sticky ancestor such as `/tmp` may contain a private directory.
   No set-ID bits, Linux file capabilities or scripts. Never configure a
   shell, interpreter, general runner or program that logs or stores input,
   loads untrusted code or detaches children. Stage cannot verify what the
   program does. Disable crash dumps and request body capture on the host.
2. Verify the installed binary and calculate its lowercase SHA-256 with
   `sha256sum /opt/consume` on Linux or `shasum -a 256 /opt/consume` on macOS.
   Replace the placeholder, project ID, program, ordered arguments and
   directory below. Use `[]` for no arguments. This is **public configuration**.
   Never put a private value in it.

```text
STAGE_SECRET_CONSUMER={"projectId":7,"command":{"executable":"/opt/consume","args":["check"],"dir":"/"},"sha256":"REPLACE_WITH_64_LOWERCASE_HEX_DIGITS","timeoutSeconds":30}
```

3. Restart with the new configuration. A bad pin leaves delivery off and
   writes a short reason to the startup log. Start a Stage task in that
   project on the main machine. The [connected adapter](harnesses.md#trusted-host-proposals)
   must confirm an active top-level session. Check `stage context --json` or
   `context_show` from its session. If support is false, check the reason,
   account, project, listeners, permissions and installed binary. Give the
   agent only the public command from the policy.
4. Follow the [CLI or MCP example](reference/secret.md#operations).
   In the task's Session tab, compare scope, target and literal command.
   The target ID is the SHA-256 of the exact configuration string.
   Use only synthetic input for a trial. A deferred proposal needs a fresh
   approval after supply. Deny anything unexpected.

Stage pins the executable and directory identities at startup and rechecks
the executable digest before dispatch. It runs the configured argv directly
as the Stage user, with a private pipe and both output streams discarded.
`timeoutSeconds` is optional, 1 to 60 seconds, default 30, capped by request
expiry. Timeout or loss of authority stops the process group and can leave
an unknown result. Success means exit zero, with no guarantee about external
effects. Never retry an uncertain action. To revoke, remove the setting and
restart. Verify and update the pin before restarting after a program change.

For a disposable end-to-end check, run `mise run check` as a non-root user.
`TestSecretConsumer` starts a temporary loopback server, launches a synthetic
task, calls CLI and HTTP MCP, and drives the owner HTTP decisions with a
controlled native program. It checks noisy output, denial, replay, failure,
timeout, descendant cleanup and executable replacement. The separate
`mise run check:secret-use` isolation proof uses Docker.

### Enable a worker consumer

Optional, off by default. Use **shared access** with a canonical HTTPS
origin and the existing trusted proxy on a private upstream. Trust the
server, proxy, worker OS account, machine credential, harness installation
and consumer. A process with the worker credential can impersonate that
registration. This feature provides no isolation against such a process.

1. Use a current Stage server and worker. Join the worker over verified
   HTTPS with a machine fingerprint. Keep the worker URL identical to
   `STAGE_PUBLIC_URL` (origin only, no trailing slash). Forward the
   [worker routes](api/worker.md) including `POST /api/worker/consume`.
   Preserve Authorization, Host and Stage headers. Disable body capture,
   disk buffering, caching, redirects and retries at the proxy.
2. Choose a native Linux or macOS worker running as an unprivileged user.
   Use its worker service or foreground `stage worker run --local-harnesses`.
   Apply the [program and directory requirements](#enable-a-local-consumer)
   on that worker. The server needs no copy of the program.
3. Pin the numeric machine, initiating account, team and project. For
   `registration`, compute the lowercase SHA-256 of the complete machine
   token, without a newline. From the protected worker directory this
   prints only the public fingerprint. Never copy or display the token.

   ```sh
   python3 -c 'import hashlib,json; print(hashlib.sha256(json.load(open("worker.json"))["token"].encode()).hexdigest())'
   ```

4. Replace both digest placeholders and the example details below. Set
   **the identical single line** in the server's `service.env` and the
   selected worker's `worker.env` (0600), or their respective foreground
   environments. Only public configuration belongs here. Restart both.

```text
STAGE_WORKER_CONSUMER={"origin":"https://stage.example.org","machineId":2,"registration":"REGISTRATION_DIGEST","teamId":1,"accountId":3,"projectId":7,"command":{"executable":"/opt/consume","args":["check"],"dir":"/"},"sha256":"PROGRAM_DIGEST","timeoutSeconds":30}
```

5. Launch a task on that exact worker. Check support with the account's
   team-bound agent credential. Review in the owning Stage browser. Match
   the machine and target (SHA-256 of the exact JSON string), then check
   the command and directory. Use synthetic input for a trial.

The server pins one worker policy independently of any local policy.
The worker verifies the TLS chain and origin on the channel and private
response. It checks the active adapter and program again before running.
The server rechecks authorization and spends the receiver permit before
sending the [encrypted reply](api/worker.md#post-apiworkerconsume).
A different worker, changed token, missing capability, stale attachment
or changed target cannot take over a review. Re-enrollment or rotation
requires explicit reconfiguration. Remove either policy and restart to
disable. Personal servers, HTTP (including tailnet URLs), unverified TLS,
container workers and remote saved use are unsupported. No rerouting.
Loss of contact after dispatch can leave effects and an unknown result.
Check status and do not replay.

### Enable saved input

Optional, off by default. First enable the [local consumer](#enable-a-local-consumer).
The same transport, listener, deployment and account restrictions apply.
One catalog belongs to that installation and exact policy. The owner
[API](api/secret-requests.md#saved-input) supports **Settings > Vault** and
optional saving or reuse on direct requests. Input defaults to one use.

1. On a trusted local filesystem provision a separate **0700** directory
   owned by the Stage OS account, outside workspaces and the data directory.
   Use a canonical absolute path, with the same ancestor restrictions as
   the program. Keep it out of data backups, sync tools and agent inputs.
   Linux and macOS use the same files. No user keychain changes.
2. In that directory provision `key.1` as exactly 32 fresh random binary
   bytes, mode **0400**. Use the operator's secure randomness or credential
   provisioning tool with direct file output. Never paste a key or put it
   in environment variables, argv, logs or a repository. For a **new**
   catalog only, create `head` containing the ASCII word `new` followed by
   one LF, mode **0600**. Both must be regular files owned by the Stage
   account with no links. Leave room for Stage to lock and update the head.
3. Set this public policy alongside `STAGE_SECRET_CONSUMER` in the server
   environment or [service.env](service.md#serviceenv), then restart.

```text
STAGE_SECRET_VAULT={"directory":"/var/lib/example-keys","keyVersion":1}
```

In **Settings > Vault**, choose an eligible live task to check the
[owner metadata and approval workflow](api/secret-requests.md#manage-saved-values).
Test with
synthetic input first. An unsafe configuration disables saved operations.
A missing or invalid catalog never falls back to an ad hoc submission.
Ordinary one-time approval remains a separate explicit choice. Removing
the vault setting and restarting disables all saved operations.

### Rotate or recover saved input

- **Replace or remove one value** with its latest owner metadata. This
  invalidates that version for future dispatch. Revoke compromised values
  at their issuer too. Neither deletion nor rotation erases old backups.
- **Rotate the wrapping key** by provisioning a fresh `key.2` alongside
  `key.1` with the same protections and increasing `keyVersion` to 2.
  Restart. The first authorized vault access re-encrypts the entire catalog
  and advances every entry version. Verify the new head and metadata,
  back up the new ciphertext, then retire the old key. Repeat with higher
  versions. Never reuse keys. Rotate well before 2^32 seals per key,
  including retries, values and indexes.
- **Back up** the current [encrypted snapshot](storage.md#trusted-host)
  while stopped. Protect the latest operator head and matching key
  separately. To recover, stop Stage and restore only the exact snapshot
  named by the current head under the same installation and consumer
  policy. Restart and verify metadata. Never reset the head to `new`,
  select an older snapshot, or overwrite a missing key. If the latest
  head, key, scope or snapshot cannot be established, disable reuse,
  revoke affected credentials, set aside the old files and start with a
  fresh directory, empty snapshot location, fresh key and new values.
  Restart also invalidates pending reviews. Check receipts before deciding
  whether an interrupted command took effect.

## Team request scope

Teams v1 ([ADR 0033](adr/0033-teams-v1.md), #892, #911). Every shared
server applies it; personal mode resolves every scoped route to its
implicit default team and ignores selectors. Wire rules:
[api/access.md](api/access.md#team-selection).

- **Order.** After the origin policy and credential admission (401), the
  route's audience check (403 `principal_forbidden`), then the team: a
  malformed, repeated or disagreeing selector is 400 `invalid_team`, an
  ambiguous request 400 `team_required`, anything else denied 403
  `team_forbidden`. Setup pending, worker routes, owner control and hook
  authentication are unchanged.
- **Route classes.** Every authorized route declares an audience and,
  separately, a team class (`internal/api` `routeTeam`): account and
  instance routes ignore selection, team administration takes its path's
  team, product REST takes `Stage-Team-Id`, and three enumerated GETs also
  take `?teamId=`. An unclassified route is denied. A product route that
  does not scope its own data (unconverted) admits only the default team.
  The work, evidence, start, automation and live session routes (#896 to
  #900), machine and connection sharing routes (#893), the team catalog
  routes (#895, [api/teams.md](api/teams.md#team-catalog)), worker registration,
  pairing, enrollment key and harness setup routes (#894) and the inbox,
  badge and push routes (#903) are converted. All of them filter by the
  caller's access
  ([api/teams.md](api/teams.md#machine-and-connection-sharing),
  [worker registrations](api/teams.md#worker-registrations)).
- **Who decides the team.** A person's credential (browser, CLI, or MCP
  from a browser): the selector, else the sole active membership of an
  account never removed from a team. A team-bound agent credential: its
  binding at the current membership generation; a selector cannot change
  it, and an unbound (legacy) agent credential has no team. A machine agent
  (worker gateway, owner-private agent socket): its registration's team
  (#894), refused when the registration's owner no longer has an active
  account and membership there; it names only its own connections' sessions
  as caller or source (`403 session_forbidden`). A team-bound agent
  credential presented on that private socket (`Stage-Agent-Credential`,
  [agent credentials on private sockets](#agent-credentials-on-private-sockets),
  #902) acts as its account's agent in its bound team, which must be the
  registration's team. Personal mode: the implicit default
  team. Background work (schedules, follow-ups, releases) carries its
  stored team and authorizer, never a launcher's selection (#899).
- **Immutable per request.** The verified team is fixed once admitted. MCP
  pins one team for its tool calls; nested in-process requests and the
  agent gateway reuse it and recheck membership, and a disagreeing nested
  selector is refused. The server stores no current team: two tabs under
  one cookie, a stream and an agent each keep their own.
- **Long-lived access.** Streams and MCP recheck the credential and, on a
  shared server, the pinned team's membership every second without
  extending browser idle time; removal ends them. A membership change also
  revokes the team's agent credentials in its commit, so rejoining never
  revives them.

### Agent credentials on private sockets

Shared servers (#902, [api/access.md](api/access.md#team-selection)). Without a
credential, the owner-private agent socket and a worker's private gateway
act as their machine in its registration's team: Team work only, no
starts, private work or live session reads. A machine may not read the
server's harness list, so on the bare owner-private socket a harness's
session variable names no caller: agents pass `callerSession`, set
`STAGE_CALLER_SESSION` or use `--caller-connection` and `--caller-session`
([agent interface](api/agent-interface.md#agent-interface)). No harness declares a way to
hand a launched session a per-run delegation, so an agent that must act
as a person uses that person's explicit team-bound agent credential:

- **Channel.** `Stage-Agent-Credential: stage_agent_...`, never
  `Authorization` (both sockets still refuse it). `GET /api/auth/status`
  on such a socket reports `agentCredentials: true`; clients send the
  credential only after that probe on the same connection shows an agent
  socket of the credential's installation.
- **Both proofs.** The local socket keeps its OS access; the gateway keeps
  the machine token and private gateway proof (missing proof: `403
  private_gateway_required`, credential or not). The server authenticates
  the agent credential, resolves its team binding and requires it to equal
  the machine's registration team (`403 agent_credential_team`). The
  request then acts as that account's agent (destination rights, private
  work, its own sessions) with the machine as provenance. Nested MCP calls
  and streams recheck the credential, the membership and the machine token.
- **No fallback.** A repeated, malformed, unbound, revoked or expired
  credential is `401`; nothing downgrades to the machine agent. Personal
  mode reports no `agentCredentials`.
- **Shared machines.** A credential file acts as its person for any agent
  that can read it. Issue one only for agents you run, never on a machine
  whose agents other people launch.

## Worker routes

`/api/worker/*` uses independent worker credentials
([ADR 0002](adr/0002-machines-and-workers.md#5-security-model),
[api/worker.md](api/worker.md#worker-routes-apiworker)). A remote machine's `stage worker`
calls it: join with a one-time pairing code or a reusable enrollment key
([ADR 0034](adr/0034-unattended-workers.md)), then every other route with its
machine token. Account sign-in and sign-out do not affect a paired worker.

Order for a worker request:

1. **`guard.Policy`**, unchanged. A worker dials `STAGE_PUBLIC_URL`, so its
   Host is that URL's host (always allowed), and as a non-browser client it
   sends no `Origin` or `Sec-Fetch-*` and a JSON body. A DNS-rebinding Host or
   a cross-site browser request is still refused with 403 before any
   credential is read.
2. **API version for product requests.** Join, leave, machine status and
   gateway requests require the server's `Stage-Api-Version` (409
   `api_version_mismatch`). The SSE stream and its POST route use the
   independent channel handshake below.
3. **Credential.** Join takes only the code or key in its body (an
   `Authorization` header is 400). Other worker routes need `Authorization: Bearer
   stage_mt_...`; the machine id it names is the request's principal (a
   machine, never a user). 401 otherwise.

Machine tokens are refused everywhere else: a Bearer value starting with
`stage_mt_` on any other `/api` route or on `/mcp` is 401, after the origin
policy. Agents on a worker's machine reach `/api` and `/mcp` only through
the worker route `/api/worker/gateway/...` ([Agent gateway](#agent-gateway)),
so the proxy bypass stays the one prefix. Personal mode passes other
`Authorization` values through for proxies that forward their own
credentials. Pairing codes, enrollment keys and tokens are stored only as
SHA-256 (high-entropy secrets need no slow hash) and compared in constant
time; the id prefix selects the row.

**Personal behind an authenticating reverse proxy:** the proxy keeps user auth on the
UI, `/api` and `/mcp`, and passes `/api/worker/*` through without it,
forwarding the `Authorization` header unchanged. Creating a pairing code
(`POST /api/machines/pairings`) or an enrollment key
(`POST /api/machines/enrollment-keys`) stays behind user auth. In shared
access, Stage requires an active human for pairing and key creation. Both modes require
`STAGE_PUBLIC_URL` (409 `public_url_required`), the address workers reach.
The full proxy rules: [Remote main server and workers](#remote-main-server-and-workers).
On a personal server, any process that reaches the product listener has
operator access. Shared servers require the appropriate Stage principal on
every endpoint, including over Unix.

## Worker channel

A worker dials out; the main server never dials a worker. One channel per
machine: an SSE stream down (`GET /api/worker/channel`) and one POST per
message up (`POST /api/worker/channel`), both worker routes
([api/worker.md](api/worker.md#get-apiworkerchannel), [ADR 0002](adr/0002-machines-and-workers.md)).
`server/internal/workerchan` owns protocol and transport.
`server/internal/api` serves the routes and authenticates callers.
`server/internal/worker` runs the client and `server/internal/remote`
proxies remote machine calls. Each worker runs observation beside its
adapters and delivers batches to the main server.
[Remote machines](execution.md#remote-machines) · [Observation](execution.md#observation)

- **Handshake.** The authenticated opening GET carries the inclusive
  `Stage-Channel-Protocol-Min` and `Stage-Channel-Protocol-Max` integer
  headers. The server uses the highest shared version and advertises its
  `protocolRange` (`min`, `max`),
  `protocolVersion`, harness `kinds` and accepted `channelKinds` in
  `hello`. Malformed ranges get 400 `invalid_channel_protocol`.
  Disjoint ranges or a legacy worker with no range get 409
  `channel_protocol_mismatch`, naming the side to update.
- **Session and ready.** POSTs carry `hello.session` in
  `Stage-Channel-Session`. While negotiating, the worker composes setup
  with the server's advertised kinds and setup ports. Only liveness and
  composition messages may run in this phase. The worker then POSTs
  `kind: ready` with `body: {kinds, channelKinds, connections, details}`,
  where connections hold `{connectionId, traits}`. The server publishes
  the entire snapshot before waking sync and launch scheduling. Further
  ready messages replace the snapshot after setup changes. Duplicate
  snapshots have no effect. A newer stream replaces its predecessor and
  clears its capabilities. Old advertisements and results are discarded
  with 409 `channel_replaced`.
- **Harness actions.** Workers advertise `adapter.act` in `channelKinds`
  and `actor` for the connections that implement it. Scoped setup actions
  use the existing connector channel with the expected connection ID.
  A worker that did not advertise `adapter.act` cannot receive scoped setup
  calls. Stage sends an action once and reports a lost reply as uncertain.
- **Liveness.** The server writes a `: keepalive` comment every 15s and the
  worker POSTs a heartbeat every 15s, carrying a sample of its machine's
  load ([ADR 0038](adr/0038-machine-load.md)). Either side treats 45s of silence as a
  dead channel: the server closes the session, the worker reconnects.
- **RPC.** The hub sends a call as an `rpc` event with an absolute deadline
  (the caller's context deadline, else 45s) and waits for the `result` by id.
  When the caller's context ends first the hub sends `cancel` (best effort)
  and returns. Outcomes: a body, the worker's typed error, offline (no live
  channel when called) or lost reply (deadline passed or the channel dropped
  in flight: unknown outcome, never failure). Results after that are dropped.
  Calls: `ping` (`POST /api/machines/{id}/ping`, `stage machine ping ID`)
  and the remote machine's adapter, ops and connector calls. An absent
  request kind or trait answers `operation_unavailable` before dispatch.
- **Worker-initiated calls.** An up POST may carry a call; its result is the
  POST's response. A callback names the waiting request (`call`) and runs
  only while that request waits (`checkpoint.save`, `launch.image`); after
  that it gets `call_ended`. A callback still running when its request stops
  waiting is cancelled, and the request returns after it ends. An up message
  is at most 32 MiB (launch images travel down one per `launch.image` reply).
  `hello.channelKinds` includes `setup.snapshot`, `setup.settings.get`,
  `setup.settings.save` and `setup.status.error`. `setup.snapshot` supplies
  public settings and active connection identities for the kinds selected
  by the worker. Setup reads needed by composition may run before ready.
- **Observation.** The main advertises `observe.batch` in
  `hello.channelKinds`. The worker advertises `observe.watch` in
  `ready.channelKinds` and `observe.batch` in `ready.upKinds`. Remote observation requires both. The main sends the
  full watch set when the worker attaches and as the set changes. The
  worker acknowledges it with its durable producer ID and any released
  cursor. Batches go up on the authenticated channel independently of
  command requests. A reconnect establishes a new channel session and
  keeps the producer and queued cursors. Update the main server and its
  workers together for this channel change.
  [Observation wire format](api/worker.md#worker-observation)
- **Presence.** The server reports `negotiating` until ready is accepted,
  then `online` while the session remains live. A refusal appears as
  `needs_update` with `statusReason` in Machines until compatible
  negotiation begins. Presence and capabilities are process-local.
  `machines.last_seen_at` and `version` are written on connect, on
  disconnect and at most once a minute while connected (never moved back);
  `machines.cli` (the `Stage-Worker-CLI` header) on connect and disconnect,
  so Settings names an offline worker's CLI in the commands that restart it.
- **Shutdown.** Server shutdown closes every stream; workers reconnect to the
  next instance with backoff.

## Worker process

[Stage Worker](install.md#join-a-worker) (`server/cmd/stage-worker`) installs
its own `stage` CLI. Use `stage worker` on the worker, and administer
machines with `stage machine` on the main server. CLI and MCP agent commands on the worker reach the
main server through its [agent gateway](#agent-gateway).

| Command | Does |
| --- | --- |
| `stage worker join <link> [--label L]` | Redeems the pairing link's code (`POST /api/worker/join`) and writes the worker config. It sends the host fingerprint ([ADR 0032](adr/0032-machine-identity.md)), so a host that left gets its removed machine back ("Rejoined … as machine N"); a host still joined is refused (`machine_active`). Idempotent ([ADR 0034](adr/0034-unattended-workers.md)): already joined to the same server with a working token, it exits 0 without using the code ("Already joined"; unverified with a warning when the server does not answer); a revoked token drops the local config and joins again; joined to another server, it refuses (`stage worker leave` first). Refuses before redeeming the code while this identity's server service is installed (exit 7, `stage service uninstall` first: the worker service could not start, [service.md](service.md#worker-service)). Plain `http://` links are accepted (LAN and loopback mains); outside loopback and Tailscale (`100.64.0.0/10`, `fd7a:115c:a1e0::/48`, `*.ts.net`) a successful join says on stderr that the connection is not encrypted ([ADR 0002](adr/0002-machines-and-workers.md#5-security-model)). |
| `stage worker join <server-url> --key-file F [--id ID] [--wait D] [--label L]` | The same with an [enrollment key](api/machines.md#enrollment-keys) read from a file (never argv), for init scripts and container start commands; `STAGE_JOIN_URL`, `STAGE_JOIN_KEY_FILE` and `STAGE_WORKER_ID` stand in for the URL and flags. The fingerprint comes from `--id` (a pod name, an instance id: the id alone names the machine), else the OS machine id, else the worker dir's `host-id` file. A key join may rotate the token of a joined machine whose worker channel is not live (`rotated`); while it is live, the join retries `machine_active` with backoff for up to `--wait` (default 90s), then fails. |
| `stage worker run [--listen ADDR] [--local-harnesses]` | The foreground worker: holds the worker dir, serves the [agent gateway](#agent-gateway), connects the channel and reconnects until stopped. Over the channel it serves this machine's adapters, fs/process work and connection setup (`remote.Host`, `workersetup`; harness credentials by kind and key in schema-2 `credentials.json` beside the config, `0600`; known schema-1 entries upgrade atomically on first use). Its [machine profile](#machine-profile-and-hosted-harnesses) decides whether hosted harnesses (Claude Code, Codex) may run here: the worker service always, a foreground worker with `--local-harnesses` or `STAGE_LOCAL_HARNESSES=1`, a container never; it logs `machine profile` with `localHarnesses=on|off` at start. Harness options (`T3_FAKE`, `T3_FAKE_SEED`, `T3_BIN`) come from its environment: the managed worker reads them only from `worker.env`. Connections are set up in Machines, or on the machine with `stage worker harness`; the T3 admin token, like the T3 token, stays in `credentials.json`. |
| `stage worker status` | Config, the server's view of this machine, the running process and, when the last update failed, why, its fix and the retry command, with the same plain `http://` warning as `join` (not in `--json`, which has the URL). Exit 0 the server says online, 1 not online (or unreachable, or an invalid config), 4 not joined, 7 revoked. |
| `stage worker leave [--local]` | Removes this machine on the main server (`POST /api/worker/leave`), then deletes the local config and state, and turns [shared instructions and skills](#worker-agent-files) off here. A revoked token counts as already removed. `--local` only deletes locally. |
| `stage worker harness [list] \| KIND status\|set\|run\|disconnect [--wait D]` | This machine's own harness setup with its machine token (`/api/worker/harnesses...`, [ADR 0034](adr/0034-unattended-workers.md)), the same fields and actions as `stage harness`: a boot script connects harnesses after `join`. `--wait` retries `machine_offline` and `machine_setup_starting` with backoff (1s to 10s); `run --if-disconnected` skips a connected harness; `FIELD=@FILE` reads a value from a file. |
| `stage worker update [--to VERSION\|SHA] [--check]` | Updates this worker's installation ([worker updates](#worker-updates)). Stable: `stage update --version` (default the latest release). Stage Dev: fetches `scripts/install-dev.sh` at the commit and runs it in this install's mode (default `main`'s newest commit; `--check` runs `mise run check` first). Records the run in `update.json`. Exits with the installer's codes ([install.md](install.md#exit-codes)); 3 while another update runs. |
| `stage worker service ...` | The worker service ([service.md](service.md#worker-service)). |

All take `--config PATH` and `--json`. Worker commands never use
`--url`/`STAGE_URL`: the main server's URL comes from the config.

- **Worker dir:** `<data dir>/worker` (the identity's data dir, runtime
  defaults above; `STAGE_DATA_DIR` moves it), mode `0700`. Config path:
  `--config`, else `STAGE_WORKER_CONFIG`, else `<worker dir>/worker.json`;
  the dir is the config's dir.
- **`worker.json`** (`0600`; group or other bits are refused):
  `{schema, url, machineId, label, token, joinedAt}`. The token never leaves
  this file and the `Authorization` header.
- **`host-id`** (`0600`): a random id the first join writes when the host has
  no OS machine id and no `--id` is passed; the fingerprint is keyed by it.
  Leave keeps it, so a worker dir that persists (a container volume) joins
  again as the same machine ([ADR 0034](adr/0034-unattended-workers.md)).
- **`worker.lock`:** flock held for the process lifetime plus a holder record
  (`pid, version, managed, startedAt`). A second worker on the dir exits 75
  and names the holder (the worker service: `stage worker service stop`).
- **`worker.state.json`:** the channel state the process last reached
  (`connecting`, `online`, `needs_update`, `revoked`, `stopped`), its last
  error and when, and its gateway listener URLs (`gateway`; the service's
  readiness and status read it). `stage worker
  status` shows it while a process holds the lock, and asks the main server
  (`GET /api/worker/machine`) whether this machine is online or revoked.
- **Reconnect:** exponential backoff 1s to 60s with jitter, reset after a
  stream that stayed up 30s. `channel_protocol_mismatch` waits the maximum
  interval. 401 (the machine was removed) ends the run as revoked, without
  a retry loop.
- **Exit status:** 0 on SIGINT/SIGTERM; 75 the worker dir or a gateway
  socket is held; 78 not joined, invalid config (including the gateway
  listen list) or revoked; 1 otherwise. Managed on macOS, 75 and
  78 exit 0 (launchd cannot exclude exit codes). Managed, it sends
  `READY=1` once it holds the dir and `STOPPING=1` on shutdown; readiness
  does not wait for the channel.
- Each account installs one product per identity. Switching products
  requires an [uninstall](install.md#uninstall) first. Joining and leaving
  change only the worker's registration.

### One device, several teams

On a shared server (#894, [api/teams.md](api/teams.md#worker-registrations)) one
worker is one team registration: its token, credentials, channel, agent
gateway and connections belong to one team. A host that serves two teams
runs two independent workers, each joined with its own team's code.

**Supported: one OS account per team.** Run each team's worker under its
own OS user (for example `stage-red` and `stage-blue`), installed and
joined as that user, managed or foreground. Each account then has its own:

- data dir, worker dir and `worker.lock`, so `worker.json`, `credentials.json`,
  `worker.state.json`, `settings-cache.json`, `watch.json`, the observation
  `outbox/` and the Claude hook state (`<worker dir>/claude/`) never mix;
- private agent gateway socket (`$XDG_RUNTIME_DIR/<identity>/stage.sock`),
  so a session reaches only its own team's gateway;
- harness homes and logins (`~/.claude`, `CODEX_HOME`, OpenCode state, T3
  pairing), so each team's connections, sessions and workspaces are its own
  even with identical kinds and native IDs;
- per-user service unit and `worker.env`.

The OS user boundary is what isolates the two: Stage rows alone never
separate processes that share an OS user's privileges, files and harness
logins.

**Not isolated.** Two workers under one OS user (two `--config` paths or
`STAGE_WORKER_CONFIG` values, two data dirs, or the stable and dev
identities) share that user's harness homes and logins, can read each
other's files, and agents may reach either gateway. Changing
`STAGE_WORKER_CONFIG` alone also leaves the gateway socket shared (the
second worker exits 75). Use them for development, never to separate
teams.

**Joining.** `stage worker join` in a worker directory that already joined
the server uses no code ("Already joined") and points to a separate OS
account. The host fingerprint covers the identity and the worker directory,
and the server matches it only within the code's team, so the second
account's join adds a new registration instead of reviving or refusing the
first. Leave and rejoin in the same account and team restores the same
registration (owner only). Removing one team's registration revokes only
its token and closes only its channel.

**Offline restore and queued events** are keyed to the current join (server
URL, machine, token, join time): a cache, watch or outbox from another join
is never reused, so one team's secrets or queued observations cannot reach
the other.

### Worker updates

[ADR 0015](adr/0015-worker-updates.md) and
[ADR 0045](adr/0045-worker-update-recovery.md). The worker reports its build in
every `ready` (`build`: `identity`, `version`, `commit`, `channel`,
`mode`, `updatable`, `reason`, `blocker`, `lastUpdate`) and advertises
`worker.update`. Only an installer install run by the worker service is
`updatable`; a Stage Dev one also needs `git` and `mise`, searched like
harness CLIs: the service's `PATH`, the login shell's, then common install
dirs. The updater runs with that same `PATH`. The install root must be
writable and its disk have 128 MiB free (512 MiB for a source build).
Otherwise `reason` says why, and `blocker` (`{summary, message, fix,
command}`) adds how to fix it. A live channel looks again every minute and
sends a new `ready` when the answer changes.

The main server suppresses the update capability of legacy workers that
report `desktop` or `headless`. Their installers would fetch the full
Stage build. They stay connected and report [manual migration
instructions](install.md#move-an-existing-worker) until they run Stage Worker.

- **`worker.update`** (`{to, check?}`, `to` X.Y.Z on stable, a 40-hex
  commit on dev) answers `{target}` once `stage worker update --to X
  --detached` started outside the worker: in a transient `systemd-run
  --user --scope` on Linux when it works, else in its own session, with
  output in `update.log`. The installer restarts the worker service, so a
  child of it would die. Errors: `update_unavailable` (with `reason`),
  `invalid_update_target`, `update_running`.
- **`update.json`** (`0600`, worker dir): `{target, channel, state, check,
  startedAt, finishedAt, exit, message, fix, logTail, pid}`; `state` is
  `running`, `succeeded`, `failed` (any other exit) or `rolled_back` (exit
  12). `message` and `fix` come from the installer's result
  ([install.md](install.md#exit-codes)). A running record whose process is gone, or that recorded no
  process within 2 minutes, reads as failed. A live channel checks it
  every 5s and sends a new `ready` when it changes, so the main server
  sees the result after the restart. Until that first report (at most 30s)
  the main server reads an update the worker accepted as `running`.
- **Main server.** `server/internal/updates` compares each worker's
  build with the main server's own (fixed for the process: nothing polls)
  when it becomes ready, when its policy changes and when machines are
  read, and sends `worker.update` under the `auto` policy
  ([api/machines.md](api/machines.md#machines)). `plan.go` decides what
  follows a failure by its exit code: exits 3, 10 and 11 and an interrupted
  run are tried again after 1, 5, 15, 30 and 60 minutes, an unknown one once
  after a minute, the rest not. What is left for the user raises
  `update_blocked`. Retries are kept in memory and start again with the
  process. Release and commit lookups use GitHub's API
  anonymously (`GH_TOKEN` or `GITHUB_TOKEN` when set); a failure reads as
  `unknown`. Containers know their commit only when built with the
  `STAGE_COMMIT` build arg (`mise run up` passes it).

### Worker skill

[ADR 0047](adr/0047-agent-skill.md) and [folders](install.md#agent-skill). The
worker writes the Stage skill of its machine's agents when it connects and every
minute, and reports it in every `ready` (`skill`: `{status, places}`; absent
when its binary is not the installed one). A change sends a new `ready`.

- **`worker.skill`** (`{action}`, `install` or `remove`) answers `{skill}`, the
  new state. Error: `skill_unmanaged`.

The main server writes its own machine's skill at start and every minute.

### Worker packages

[ADR 0051](adr/0051-machine-packages.md), route in
[api/machines.md](api/machines.md#get-apimachinesidpackages).
`internal/packages` checks the machine it runs on, the same on the main one and
on a worker.

- **`worker.packages`** (no body) answers `{packages}`: each package's state and
  the commands of its steps on this machine. Each part of a check has 10s, the
  whole answer 35s.

### Worker agent files

[ADR 0052](adr/0052-shared-instructions.md), routes in
[api/instructions.md](api/instructions.md) and [api/skills.md](api/skills.md),
files in [install.md](install.md#shared-instructions). `internal/agentfiles` keeps
the owner's shared instructions and skills on one machine, the same on the main
one and on a worker. `internal/instructions` and `internal/skills` on the main
server decide what each machine should have and bring it there, both through
`internal/delivery`.

- **`worker.agent_files`** carries the whole wanted state:
  `{instructions: {on, text, use?}}`. `text` is the finished file. `use` names an
  agent whose own, edited or deleted file makes way. The worker applies it and
  answers `{instructions: {wanted, files}}`: a digest of what it was asked, and
  each file. A missing part is left as it is. Error: `agent_not_found`.
- **`skills`** is the other part of that message: `{skills: [{name, hash, added}],
  use?: {name, agent}}`, answered with `{wanted, folders}`. A worker that takes it
  lists the kind `worker.agent_files.skills`, which is no message of its own.
- **`agent_files.skill`** (worker to main server, only while that message runs)
  gets a skill's packed files by hash, from `offset` on, at most 512 KiB at a
  time: `{data, size}`. The worker asks only for what it does not have, and the
  main server answers only for a skill that machine uses. In parts, because a
  channel that is silent for 45 seconds counts as lost. A delivery has 5 minutes.
- **`worker.agent_files.read`** answers `{instructions: [{agent, path, text,
  tooLarge}]}`, the files there now, 64 KiB each at most.
- **`ready`** has the same answer as `agentFiles`. After a restart a part is
  absent until the main server said what it wants, unless Stage has written
  nothing of it here. The worker looks at the files
  again every 5 seconds and sends a new `ready` when one changed.

The main server sends on every change, when a worker becomes ready and every
minute, one delivery per machine at a time, and only when the digest differs.
Its own machine is looked at every minute.

A worker whose machine was removed turns both off as it stops.
`stage worker leave` does it when no worker runs.

### Elevated commands

[ADR 0048](adr/0048-elevated-commands.md), routes in
[reference/exec.md](reference/exec.md). `internal/elevate` runs commands on the
machine, the same on the main one and on a worker. `internal/elevated` on the
main server holds the requests, follows each run and tells its session.

- **`elevated.support`** answers `{available, root, reason, user, home}`.
- **`elevated.open`** (`{id, argv, root, dir}`) makes a run and its key. Nothing
  runs yet. An opened run nobody starts is forgotten after 2 minutes.
- **`elevated.send`** (`{id, seq, hidden, sealed}`) carries one line, sealed to
  that key. The first starts the run (the password, or empty); each later one
  answers it. A repeated `seq` is refused, so a retry can't answer twice.
- **`elevated.status`** (`{id, cursor, revision, waitMs}`) waits up to 25 s for
  a change and answers the state, the question and the output since `cursor`.
- **`elevated.stop`** ends the command's process group, then kills it.

A machine runs at most 4 at once. `sudo` is taken from fixed system paths and
must belong to root with its setuid bit, never from `PATH`. A worker refuses
`worker.update` with `update_running` while a command runs, and a command ends
with its worker. Needs Linux or macOS.

### Worker observation files

The worker keeps public compose inputs in `settings-cache.json`, its last
accepted snapshot in `watch.json`, and pending observations under `outbox/`, beside
the worker config. The files are private (`0600`, under `0700` directories),
atomically replaced and scoped to the current join. The settings cache
carries a schema and join identity, harness kinds, connection identities and
public settings. Harness credentials remain in `credentials.json`. Join
and leave discard the previous join's observation state.

A restarted worker can compose its adapters and resume observation from a
valid cache and watch before the main server is reachable. A first start
without a cache waits for setup. Invalid or mismatched cache data is logged
and recovered through the next successful channel attachment. Worker status
reports `waiting_for_setup`, `waiting_for_watch`, `recovery_needed`,
`sampling` or `degraded` under `process.observation`. On reconnect,
the worker reconciles public settings and connection changes with the main
and applies its fresh watch. Queued records keep their original identity.
Setup mutations and task commands still need the main server.

The outbox keeps the latest redundant sample per scoped session and
preserves distinct entries into `needs_input`, `done` and `failed`, including
an intervening state when needed to distinguish repeated entries. Samples
keep their observed times. Cursors are assigned when a batch is sealed.
Only one sealed batch is in flight at a time. Retries and restarts keep its
IDs and records intact. A partial acknowledgement advances the confirmed
cursor, and the sealed batch remains intact until fully acknowledged.
The watch reply advertises only the cursor through records already removed.
If the main database is restored behind that cursor, the main records the
missing range and requests a fresh sample. The worker can then deliver the
remaining batches under the same producer.

The persisted queue holds at most 16 MiB and 10,000 records, including the sealed
batch. Atomic writes use a temporary file before replacing the queue file.
A normal batch holds at most 100 records and 256 KiB. One larger
record may go alone within both the queue limit and the 32 MiB transport
limit. Under pressure the queue reclaims redundant samples first. If it
cannot retain all records, it accounts for the loss with a durable gap
count and time range. The main requests a fresh sample after ingesting a
gap. Resampling repairs the current view. The gap records the loss of
history that a later read cannot recover. Worker status reports the
producer's cumulative count in `process.observationLost`. A fresh
resample watch clears the degraded state and retains that count.

## Agent gateway

Shared Stage opens a local agent socket on the main machine, even if the
product only listens on TCP. It takes the installation's default socket
name with `-agent.sock` in place of `.sock`, with mode `0600` in the same
owner-private `0700` directory. This listener serves scoped `/api/` and
`/mcp` under the local machine's agent principal. The product listener and
the owner-control socket keep their existing access rules. The launch
journal names the local socket, or the worker's private socket for remote
work. A network integration can use its own scoped, revocable agent bearer.

A worker serves agents on its machine the main server's `/api` and `/mcp`
([ADR 0002](adr/0002-machines-and-workers.md#8-mcp-and-the-agent-gateway)),
so `stage`, `stage mcp` and HTTP MCP clients there can report work. Code:
`server/internal/worker/gateway.go` (worker), `server/internal/api/handlers_worker_gateway.go`
(main).

- **Listeners.** `stage worker run --listen ADDR` (repeatable or a comma
  list), else `STAGE_WORKER_LISTEN`; the worker service reads only
  `worker.env`'s `STAGE_WORKER_LISTEN` ([service.md](service.md#worker-service))
  and refuses `--listen`. Same syntax as `STAGE_LISTEN`. Default `unix`, and
  `unix` is required: the private default socket of this identity's data dir
  (`STAGE_DATA_DIR` or the default, [Identity and paths](#identity-and-paths)),
  `0600` in a `0700` dir, locked like a server's socket. Client resolution
  finds it because its lock is held. TCP is opt-in
  (`unix,127.0.0.1:7381`) for HTTP MCP clients; a wildcard host is reachable
  from the network with full agent access in personal mode, so prefer
  loopback. A bad list exits 78.
- **Startup.** The listeners open after the worker dir is locked and before
  readiness and the channel, and stay open while the channel reconnects or
  the main server is down (requests then get 502). A socket held by another
  process (the main server or another worker of this identity) exits 75
  naming it; one identity runs the main server or a worker. They
  close on shutdown and when the worker stops as revoked.
- **Origin policy.** Each request first passes `guard.Policy` as on a
  server listener, with no extra trusted origins: Host `stage` on the socket,
  an IP literal or `localhost` over TCP; cross-site browser requests and
  form-encodable bodies are refused. Only `/api/...` and `/mcp` are
  forwarded; other paths are 404.
- **Forwarding.** To `<worker config url>/api/worker/gateway<path>`, query
  and body unchanged, with `Authorization: Bearer <machine token>`,
  `Stage-Api-Version` and `Stage-Version`, the main server's Host, and
  without `Origin`, `Referer`, `Cookie`, `Sec-Fetch-*` or the caller's own
  `Authorization`. `Stage-Caller-Session` passes. Responses stream through
  unbuffered (SSE, streamable MCP). Main unreachable: 502 `{error, code:
  "gateway_unreachable"}`. The main server's answers (including 401
  `machine_token_invalid` after removal and 409 `api_version_mismatch`)
  pass through.
- **Shared access.** Use the worker's owner-private default Unix socket.
  Updated workers strip caller-supplied attestation and generate
  `Stage-Private-Worker-Gateway` only on that listener. The main server
  verifies its MAC using the authenticated machine credential. A legacy
  worker or an explicit TCP or Unix gateway receives
  `403 private_gateway_required`. Paired workers keep channel negotiation,
  heartbeats and status while setup is pending and when gateway support is
  unavailable. The general-purpose product socket requires authentication.
- **Agent credentials (shared servers, #902).** The worker forwards a caller's
  `Stage-Agent-Credential` only from its owner-private default socket,
  beside the machine token and the private gateway proof; other listeners
  drop it. See [agent credentials on private sockets](#agent-credentials-on-private-sockets).
- **Main server.** The worker route `/api/worker/gateway/{api/...|mcp}`
  checks the API version and the token, then serves the inner path with the
  same `/api` router or MCP handler as a direct request, with the machine
  on the request context (`db.WithMachine`): writes record it as
  `source_machine_id` ([architecture.md](architecture.md#users)). The outer
  request already passed `guard.Policy`; the MCP SDK's loopback Host check
  is skipped for it (a proxy on the same host forwards the public Host).
  In both access modes it admits only routes registered for agents
  (`routeScope` in `server/internal/api/access.go`). Human, admin and
  unclassified routes are 403 `gateway_forbidden`, so a new route is refused
  until it is registered as an agent route. Exceptions (`gatewayAdmits`):
  `GET /api/health` and `GET /api/auth/status` pass, because the CLI reads
  them.
  The gateway also forbids pushing observations
  (`POST /api/connections/{id}/observations`) for another machine's
  connection; `/api/worker/*`
  and other paths 404 ([api/worker.md](api/worker.md#apiworkergatewayapi-and-apiworkergatewaymcp)).
- **Reported addresses.** The worker sends its listener URLs in the channel
  connect's `Stage-Worker-Gateway` header; the main server keeps them in
  memory for that session and names them in the launch instructions of
  sessions on that machine instead of `STAGE_PUBLIC_URL`
  ([api/agent-interface.md](api/agent-interface.md#agent-interface)). `stage worker status` shows them.
  The `Stage-Worker-CLI` header names the Stage CLI on the machine's
  `PATH` (`stage-dev` for a Stage Dev install); launch instructions and
  briefs for agents there name it instead of the main server's CLI
  ([ADR 0028](adr/0028-agent-surface.md)).
- **Trust.** A machine token grants agent-level API access through the
  gateway. Without a proxy this matches direct access; behind one it is the
  only way past user auth, which is why every person-only route is refused.
  Removing the machine revokes it at once.

## Remote main server and workers

The distributed deployment: one main server on a host or cluster behind an
authenticating HTTPS proxy, and workers on the machines that run harnesses
([ADR 0002](adr/0002-machines-and-workers.md)). Examples:
`examples/kubernetes/` (SQLite), `examples/postgres/` (compose, Postgres),
`examples/worker/` (unattended workers with an enrollment key).
User guide: website `/docs/guides/machines` (Multiple machines).

**Main server.**

- **Engine.** SQLite in the data dir by default; Postgres when the Docker
  image gets `STAGE_DATABASE_URL` ([Identity and paths](#identity-and-paths),
  [storage.md](storage.md#engines-and-selection)).
- **One replica.** One server owns one data dir ([Ownership and
  locks](#ownership-and-locks)); a second server on the same volume exits 75.
  On Postgres one server also owns the database: a second server on it exits
  75 whatever its data dir ([storage.md](storage.md#single-owner)).
  Under an orchestrator: one replica, stop the old instance before starting
  the new one (Kubernetes `strategy: Recreate`), no autoscaling.
- **Local volume (SQLite).** `stage.db`, its backups and `stage.lock` live on
  a local (block-backed) filesystem. `flock` and SQLite locking are unreliable
  on NFS and other network filesystems, so they are not supported. On
  Postgres the data dir holds process locks, sockets and any pending private
  setup output. The operator backs up Postgres. [Storage](storage.md#backups)
- **Shutdown.** Allow more than the 100s drain ([Shutdown](#shutdown)) before
  a forced kill (Kubernetes `terminationGracePeriodSeconds: 120`, compose
  `stop_grace_period: 2m`).
- **Probes.** `GET /api/health` ([Health and version](#health-and-version)):
  200 while the server and its database work, whatever harnesses or workers
  do. A probe that sends the pod IP as Host passes the origin policy. Pending
  migrations (with a backup first) run before serving, so a startup probe
  needs room for them.
- **`STAGE_PUBLIC_URL`** is the proxy's HTTPS URL. It is required for pairing
  (409 `public_url_required`): pairing links are built from it and workers
  dial it.
- **Image.** The Docker image sets `STAGE_MACHINE_PROFILE=container`: the main
  server's own machine never runs local-process harnesses
  ([Machine profile](#machine-profile-and-hosted-harnesses)). It reports
  build version `dev`. Workers need a compatible channel protocol for the
  channel and the same API version for the remaining worker routes.

**Proxy.** Use a private upstream for both deployment modes:

- For personal access through an authenticating proxy, protect the UI,
  `/api` and `/mcp`, including `POST /api/machines/pairings`. Pass only
  `/api/worker/*` through without proxy user authentication, preserving its
  `Authorization` header. A trusted personal LAN can connect directly.
- For shared access, preserve the canonical Host, browser Origin, cookie
  and Authorization headers so Stage can admit people, agents and workers.
  See [Shared setup and owner recovery](#shared-setup-and-owner-recovery).
- No response buffering on `GET /api/worker/channel` and
  `/api/notifications/stream` (both send `X-Accel-Buffering: no`), and an
  idle timeout above 15s: the channel's keepalive and heartbeat run every
  15s and 45s of silence ends it ([Worker channel](#worker-channel)).
- Request bodies of at least 32 MiB on `POST /api/worker/channel` (the
  largest up message).

**Workers.** On the remote machine [install Stage Worker](install.md#join-a-worker),
join with `stage worker join <link>` and start the [worker service](service.md#worker-service).
Its agents use the [agent gateway](#agent-gateway).

## OpenCode connection

Settings connect OpenCode three ways: the service on the Stage server's machine (Settings or `stage harness opencode run connect-local`), a remote service through a link from `opencode pair` on its host (`stage harness opencode run pair link=LINK`), or an address with optional HTTP Basic credentials. `stage harness opencode disconnect` (or Disconnect in Settings) forgets the address and credentials; tasks and history stay.

- Local: Stage reads the service's registration file, `$XDG_STATE_HOME/opencode/service.json`, else `~/.local/state/opencode/service.json` (macOS too), in the Stage server's environment. It uses the file's `url` and authenticates as `opencode` with its `password`, which is never stored. Each health check re-reads the file and rebuilds the connection when the password or address changed; a new address passes the same continuity check as an edited one.
- Paired: the link's code is redeemed once for a 30-day session token, stored like a password. Stage renews it after 7 days through the service (`POST /api/pair`); a failed renewal keeps the old token, logs a warning and retries after an hour. A server password change on the OpenCode host revokes the token (state `rejected`): pair again.

No environment variable sets the connection: it lives in Settings only. Browser links omit credentials. Stage readiness and project planning are independent of either harness.

## Claude Code hooks

Where Claude Code runs (the main server, or a worker that allows local
harnesses), its setup opens a hook receiver with the first Claude Code
adapter and keeps it until shutdown ([execution.md](execution.md#claude-code-adapter)).
It is not one of the [listeners](#one-process-many-listeners): it serves
only `POST /hooks` on `127.0.0.1` (never another interface), requires
`Authorization: Bearer <token>` (constant-time compare; 401 otherwise),
reads at most 1 MiB, and never logs or stores a hook's body. Observation
hooks get 204. Tool and Stop hooks receive a JSON delivery decision when
they take a pending message, or 204 when they pass through. A
`PermissionRequest` naming a tool stays open (Claude waits up to 3600 s; Stage lifts the
listener's 10 s read and write bounds for it) as a request the user can
answer in Stage, with its tool input in memory only, until answered (200
with Claude's decision) or released (204: answered in Claude, superseded,
the session stopped waiting, or shutdown); Claude shows its own prompt
meanwhile ([execution.md](execution.md#claude-code-adapter)).
`<state dir>/hooks-settings-v1.json` (dir `0700`, file `0600`, written atomically when its content changes) is the Claude
settings file every launch passes with `--settings`: one HTTP hook per
event, all with that URL and token (timeout 5 s, `PermissionRequest`
3600 s). It also allows `Read(//<state dir>/images/**)` so sessions
read their launch images without a prompt. The earlier `hooks-settings.json`
and `hooks-settings-head.json` files keep their original event set and
are updated when they exist. A private `delivery-v1-<session UUID>` marker
records eligibility across restarts. Pending deliveries are held in memory
and lost on restart. Claude saves the file's path with each
session and reads it again when it wakes the session, so the file always
names the current listener. A restart keeps the token and binds the port
the file names when it is free; otherwise it takes a free port and
rewrites the file, and sessions launched before reach the new port when
they next wake. While no listener answers (Stage stopped), Claude records a
non-blocking hook error in the session and the turn goes on; polling
catches up. When the receiver cannot open (no state dir, the folder or
port), launches carry no hooks. Approvals, steering and queueing take place
in Claude Code, and the setup status says why.

## Codex connection

When Stage starts from a GUI or service manager, its initial `PATH` can
omit package-manager installations. On the machine that hosts Codex, Stage
searches its process `PATH`, the user's login-shell `PATH`, then common
install directories. A daemon started by Stage inherits that combined
`PATH` with the selected CLI's directory first, so a pnpm shim can run Node.

Codex is hosted ([ADR 0006](adr/0006-codex-app-server-harness.md)): the server talks to the Codex app-server daemon on this machine, over WebSocket on the daemon's unix control socket (`codex app-server daemon version` reports its path). Connect (Settings or `stage harness codex run connect`) starts the daemon when it is down, reads the Codex login and connects the Codex home as the connection. Stage starts the daemon on demand (at most once every 30 s) and never stops, restarts or updates it: it outlives Stage, keeps running turns across Stage restarts and serves `codex resume` and Codex Desktop. The CLI runs with the server's environment minus caller session variables (`CODEX_THREAD_ID`, `STAGE_CALLER_SESSION`, Claude and T3 session variables), so its threads are never attributed to the server's own caller. The module’s settings keep the CLI path (`stage harness codex set binary=PATH`; empty: `codex` on PATH) and whether this machine connected, so a restart reinstalls the adapter without contacting the daemon until first use. Stage stores no Codex credentials: log in with `codex login`. `stage harness codex disconnect` stops tracking; the daemon and its threads stay. On a worker that allows local harnesses the same setup runs on the worker's machine (its `codex`, login and daemon), with that machine's public settings kept on the main server (`setup.settings.get`/`save`, [execution.md](execution.md#remote-machines)); no Codex credentials cross the channel, and the worker never stops its daemon either.
