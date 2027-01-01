# Per-user service

`stage service` installs and drives an OS per-user service that supervises
the Stage server: a systemd user unit on Linux, a launchd LaunchAgent on
macOS. The server stays an ordinary foreground process (`stage serve
--managed`). Stage adds no supervisor of its own: restarts, logs and login
startup belong to the OS manager. The service runs as you, never root.

The desktop app ensures the service through this CLI. The service keeps
running when the desktop window closes or the app quits.
Foreground `stage serve`, compose, and remote `--url`/`STAGE_URL` use are
unchanged. Code: `server/internal/service`, `server/internal/cli/service.go`,
`server/cmd/stage` (`--managed`).

## Commands

| Command | Does |
| --- | --- |
| `stage service start [--exe PATH] [--wait 30s] [--no-login-startup]` | Registers or updates the definition, creates `service.env` if missing, starts the service if it is not running, and waits for readiness. It never restarts a running server; a changed definition is reported as `pendingRestart`. `--wait 0` returns once the start is requested. The first registration (no definition yet) turns login startup on unless `--no-login-startup`; an existing definition's login startup is never changed ([below](#sessions-logout-and-login-startup)). |
| `stage service restart [--exe PATH] [--wait 150s] [--no-login-startup]` | `start`, and restarts a running server (new instance). |
| `stage service stop [--wait 2m]` | Stops it through the manager and waits until the server exited (the data-dir lock is free). |
| `stage service status` | State, definition, process, data-dir holder, Stage health, T3, log location and problems with fixes. |
| `stage service logs [-f] [-n 100]` | Recent log lines (journald on Linux, the log file on macOS). |
| `stage service trace arm\|cancel\|show` | Arm or cancel a trace of the next managed server startup, or print the latest capture. Works while the service is unavailable. |
| `stage service enable` / `disable` | Login startup on/off. Neither starts nor stops it. |
| `stage service linger on\|off` | Linux: systemd lingering for your user (`loginctl enable-linger\|disable-linger`), so user services with login startup on start at boot before login and keep running after logout. Opt-in; touches no service. Exit 6 on macOS. |
| `stage service uninstall [--wait 2m]` | Stops it, turns login startup off and removes the definition. Keeps the data dir, `service.env` and logs. |
| `stage version [--json]` | The product (`stage` or `worker`), installation identity, version, commit, API version, unit and label. Stage also reports built-in engines and the highest supported schema version. [Shared schema metadata](storage.md#layout-and-ownership) provides the version without opening a database. Stamped builds include the [release build stamp](release.md#build-stamp). |
| `stage licenses` | The licenses of the bundled third-party software ([release.md](release.md#third-party-notices)). |

Every command but `logs`, `trace` and `licenses` takes `--json`. Service commands always target this
installation's local service: `--url` is refused and `STAGE_URL` is ignored.
Agent commands (`stage task ...`, `stage mcp`) never start anything; when
nothing answers, their error suggests `stage service start`.

Concurrent commands (two terminals, CLI and desktop) are serialized by a
lock in the config dir (`service.lock`); a second `start` joins the first and
both report the same server.

## Desktop contract

The desktop runs its bundled CLI by absolute path:

```sh
<bundled>/stage service start --exe <bundled>/stage --wait 30s --json
<bundled>/stage service status --json
```

`--json` prints exactly one JSON document on stdout, even on failure.
Without it the report is text: `✓ message` and notes on stdout; warnings
(`! …`), `✗ error: …`, its `fix:` and recent log lines on stderr. Status
leads with a ✓/!/✗ heading, then aligned rows. Color marks state only and
appears on a terminal; pipes, `TERM=dumb` and `NO_COLOR` get the same text
without it (`CLICOLOR_FORCE=1` forces it, unless `NO_COLOR` is set).
Mutating commands print a report:

```json
{"schema": 1, "command": "start", "ok": true, "code": 0, "message": "stage 1.2.0 ready (pid 4242) at unix:///run/user/1000/stage/stage.sock",
 "fix": "", "warnings": [], "notes": [], "logTail": [],
 "changes": {"definitionWritten": true, "definitionRemoved": false, "managerReloaded": true, "serviceEnvCreated": true,
             "started": true, "stopped": false, "pendingRestart": false, "loginStartup": true},
 "status": { ... }}
```

`changes.loginStartup` is set when the command turned login startup on or
off (`enable`, `disable`, or a first registration by `start`/`restart`);
`changes.linger` is set by `linger`.

`status` (also embedded in reports) is:

```json
{"schema": 1, "identity": "stage", "state": "running", "ready": true,
 "manager": {"kind": "systemd", "reachable": true, "version": "262.2-1-arch", "linger": true},
 "definition": {"name": "stage.service", "path": "...", "present": true, "generated": true, "schema": 1, "current": true,
                "exe": "/usr/bin/stage", "exeExists": true, "loadedFrom": "...", "needsReload": false, "loginStartup": false},
 "process": {"pid": 4242, "restarts": 0, "lastExitStatus": null, "result": "success"},
 "dataDir": "...", "serviceEnv": {"path": "...", "present": true},
 "socket": {"path": "...", "exists": true, "locked": true},
 "lock": {"held": true, "holder": {"pid": 4242, "instanceId": "...", "managed": true, "manager": "systemd", "...": "..."}, "ownedByService": true},
 "stage": {"url": "unix://...", "reachable": true, "ready": true, "version": "1.2.0", "apiVersion": 1, "instanceId": "...", "db": "ok"},
 "harnesses": [{"kind": "t3", "configured": true, "connected": false, "lastError": "..."}],
 "logs": {"kind": "journald", "unit": "stage.service"},
 "cli": {"version": "1.2.0", "apiVersion": 1, "exe": "...", "agentResolvesService": true},
 "problems": [{"code": "harness_offline", "message": "...", "fix": "..."}]}
```

`state` is `not-installed`, `stopped`, `starting`, `running`, `stopping`,
`failed` or `unknown` (manager unreachable); a crash loop (the manager
waiting to restart the process) is `failed`. `ready` means running, healthy
on the socket, and the data-dir holder is the service's own process (not a
foreground server). Problem codes: `manager_unavailable`,
`definition_foreign`, `definition_stale`, `definition_shadowed`,
`needs_reload`, `unit_masked`, `start_limit_hit`, `exe_missing`,
`exe_differs`, `env_mismatch`, `service_env_invalid`, `foreground_holder`,
`version_differs`, `api_mismatch`, `harness_offline`, `linger_off`,
`login_startup_off`,
`agent_socket_mismatch`.

| Exit | Meaning |
| --- | --- |
| 0 | ok (status: running and ready) |
| 1 | failed: the server exited or failed, or a manager command failed (status: failed or unhealthy) |
| 2 | usage |
| 3 | `--wait` expired, or another `stage service` command held the lock too long (status: starting or stopping) |
| 4 | status only: not running or not installed |
| 5 | conflict: another (foreground) server holds the data dir |
| 6 | no usable service manager |
| 7 | invalid configuration: refused executable, invalid `service.env`, foreign or shadowed definition, masked unit, run as root |

**Harnesses are separate.** Stage being ready and its harnesses being
reachable are reported apart (`stage`, `harnesses` from health, one
`harness_offline` problem per harness that is set up but not connected;
`harnesses` is null while Stage is not reachable). A missing or offline
harness never fails `start`; it adds a note. Stage does not start or manage
connected harnesses (OpenCode, T3). Codex (hosted) needs the desktop profile
this service runs with: Stage starts the Codex app-server daemon on demand
and never stops it, so the daemon outlives the service
([runtime.md](runtime.md#codex-connection)).

For a shared installation, the service checks readiness without a human
credential and receives the process instance ID through its private product
socket. Setup or sign-in does not block service readiness. The owner setup
link is separate from the logs and status report.

## Paths per identity

The installation identity (`buildinfo.Identity`, [runtime.md](runtime.md))
separates stable and developer installs on every axis.

| What | Linux | macOS |
| --- | --- | --- |
| Definition | `<user unit dir>/<id>.service`: the persistent `systemd/user` dir under `$HOME` in the manager's `UnitPath` (its own `$XDG_CONFIG_HOME/systemd/user`, usually `~/.config/systemd/user`) | `~/Library/Application Support/<id>/<label>.plist` (canonical, bootstrapped on start) |
| Login startup | `systemctl --user enable` (`WantedBy=default.target`) | copy at `~/Library/LaunchAgents/<label>.plist` |
| Name | unit `<id>.service` | label `buildinfo.ServiceLabel`, default `io.github.flexdinesh.<id>` (packaging may set it with `-ldflags -X`) |
| Config | `$XDG_CONFIG_HOME/<id>/service.env`, else `~/.config/<id>/service.env` | `~/Library/Application Support/<id>/service.env` |
| Command lock | `<config dir>/service.lock` | same |
| Data dir | the identity default (runtime.md), always | same |
| Socket | the data dir's private default socket (runtime.md) | same |
| Logs | journald (`journalctl --user -u <id>.service`) | `~/Library/Logs/<id>/stage.log` (+ `.1`, `.2`), `launchd.stderr.log` |

**Pinned environment.** On first registration, the shell's absolute
`XDG_DATA_HOME` and `XDG_CONFIG_HOME` are written into the definition when
they differ from the manager's environment (launchd agents never have
`XDG_*`; the systemd user manager has only its own). The service then
resolves the same data and config dirs as the shell that registered it,
and every `stage service` command derives paths from the definition plus
the manager's environment, not the current shell. A later shell with other
values gets an `env_mismatch` warning; to rebind, `uninstall` then `start`.

## service.env

The service's only configuration: a `0600` `KEY=VALUE` file (comments with
`#`, values optionally quoted). `stage service start` creates it from a
template (`STAGE_LISTEN=unix`) and never overwrites it. Apply edits with
`stage service restart`.

- `service.env` accepts `STAGE_LISTEN`, `STAGE_MULTI_USER`, `STAGE_PUBLIC_URL`, `STAGE_ALLOWED_ORIGINS`,
  `STAGE_CLAIM_STALE_AFTER` (when an agent claim reads stale, a Go duration, default `2h`;
  [ADR 0025](adr/0025-ready-work-and-exclusive-claims.md)),
  `STAGE_SECRET_CONSUMER` ([opt-in local consumer](runtime.md#enable-a-local-consumer), public policy only),
  `STAGE_WORKER_CONSUMER` ([shared HTTPS worker policy](runtime.md#enable-a-worker-consumer)),
  `STAGE_SECRET_VAULT` ([optional key directory and version](runtime.md#enable-saved-input), never key bytes)
  and options declared by the built-in harnesses (`T3_FAKE`, `T3_FAKE_SEED`,
  `T3_BIN`). `T3_BIN` sets the CLI that auto-pair runs. Unknown keys, `STAGE_DATA_DIR`,
  `STAGE_ENV` and `STAGE_DATABASE_URL` are errors (the service is SQLite
  only, in its data dir: [storage.md](storage.md#engines-and-selection)). So are the removed harness keys (`T3_URL`,
  `T3_PUBLIC_URL`, `T3_ADMIN_TOKEN`, `OPENCODE_URL`, `OPENCODE_PUBLIC_URL`,
  `OPENCODE_WEB_URL`, `OPENCODE_USERNAME`, `OPENCODE_PASSWORD`): the error
  says to remove the line and set the connection up under
  Machines.
- `STAGE_LISTEN` must include `unix` (the socket desktop and CLI use); add
  TCP for a browser with `unix,127.0.0.1:7380`.
- To enable shared access, set `STAGE_MULTI_USER=1` in `service.env`. For
  browser access behind an HTTPS proxy, set `STAGE_PUBLIC_URL`
  to its browser origin and route the proxy to a protected Stage product
  listener. For local HTTP testing, use `STAGE_LISTEN=unix,127.0.0.1:7380`
  with `STAGE_PUBLIC_URL=http://127.0.0.1:7380`. See
  [shared setup and owner recovery](runtime.md#shared-setup-and-owner-recovery).
  After restarting, read the first-admin link privately from
  `<data dir>/owner/bootstrap.txt`. The server keeps shared mode in the
  database after claim and across restarts. An explicit false setting
  prevents startup on shared data. Use the installation owner's account to
  reissue setup or recover an admin while the server is running.
- A file readable or writable by group or others is refused (it may hold
  secrets).
- `--managed` ignores those keys, `STAGE_DATA_DIR`, `STAGE_ENV` and
  `STAGE_DATABASE_URL` in the inherited environment (`systemctl --user import-environment`,
  `launchctl setenv` can leak them), so the service never depends on a shell
  or on webview storage. A missing file means the template defaults.
- T3 credentials: pairing (Settings, `stage harness t3 run auto-pair`, or a
  `t3 pair` code: `stage harness t3 run pair code=CODE`) stores Stage's T3
  token in `stage.db`, so a service needs nothing else. The T3 URL, Browser
  URL and optional admin token (auto-renew) saved in Settings (or `stage
  harness t3 set`) are stored there too.
- OpenCode credentials: an `opencode pair` token (Settings, `stage harness
  opencode run pair link=LINK`) or entered credentials are stored in
  `stage.db`. A local connection (`stage harness opencode run connect-local`)
  reads the OpenCode registration file
  under the service's `XDG_STATE_HOME` (else `~/.local/state`) each time.
- The Codex daemon manages its own credentials and uses the login for the
  service's `CODEX_HOME` (default `~/.codex`). To select a specific executable, use
  `stage harness codex set binary=/absolute/path/to/codex`.
- Codex, Claude Code and T3 CLI lookup starts with the service's `PATH`,
  then searches the user's interactive login-shell `PATH` and common install
  directories, including `~/Library/pnpm/bin` on macOS. Local workers use
  their own machine's paths. Stage passes the tool directories to the CLIs
  it launches so package-manager shims can also find their runtimes.
- A Linux service usually starts before the graphical session exports
  `DISPLAY`/`WAYLAND_DISPLAY` to the systemd user manager. Claude Desktop
  handoff then reads them from `systemctl --user show-environment`
  (read-only; [execution.md](execution.md), Claude Desktop), so the unit
  passes no display and needs no restart after login.
- `stage service start` validates the file before starting, so a bad file is
  an error there (exit 7) instead of a restart loop.

## Definitions

Linux unit (generated; local overrides belong in a drop-in, `systemctl
--user edit <id>.service`, which rewrites never touch):

```ini
[Unit]
Description=Stage server (stage)
StartLimitIntervalSec=5min
StartLimitBurst=10

[Service]
Type=notify
ExecStart=/usr/bin/stage serve --managed
SyslogIdentifier=stage
Restart=on-failure
RestartSec=2s
RestartSteps=5
RestartMaxDelaySec=60s
RestartPreventExitStatus=75 78
TimeoutStartSec=120s
TimeoutStopSec=110s

[Install]
WantedBy=default.target

[X-Stage]
Generator=stage-service
Schema=1
Exe=/usr/bin/stage
```

macOS plist: `ProgramArguments` `<exe> serve --managed`, `RunAtLoad`,
`KeepAlive {SuccessfulExit: false}`, `ThrottleInterval 10`, `ExitTimeOut
110`, stdout and stderr to `launchd.stderr.log`, `EnvironmentVariables`
with `STAGE_SERVICE_SCHEMA` and any pinned variables, plus a generator
comment. Golden copies: `server/internal/service/testdata/`.

**Rewrites.** A definition without the generator marker is never modified
or removed (exit 7). Neither is a unit or plist with this name that the
manager loaded from another file (packaged or hand-written): `start`,
`stop`, `disable` and `uninstall` refuse it (exit 7, problem
`definition_shadowed`). Every command re-reads the definition after taking
the command lock. Ours is written when missing; rewritten when it differs
and runs the same executable, or when `--exe` is given; kept with a warning
when it runs another executable. On systemd a write is followed by
`daemon-reload`, and `start` refuses a unit loaded from another file
(shadowed) or masked. On macOS a rewrite also refreshes the login copy.

**Executable.** The definition records a stable absolute path: `os.Args[0]`
when it is the same file as the running binary (so `/usr/bin/stage` or a
Homebrew-style link is kept across upgrades; Linux's `os.Executable` is
already resolved), else `os.Executable()`. `--exe` overrides it and must
report the same product and identity through `<exe> version --json`. For
rollback to a release before the split, a binary that reports a database
schema and no product is accepted for the server only. Relative paths,
temporary and build-cache locations (`go run`), macOS App Translocation and
the Trash are refused. It never depends on the caller's cwd or `PATH`; the
manager tools are found by absolute path (`/bin/launchctl`, `systemctl` via
`PATH` then the system dirs). A server version different from the CLI is a
note only; `stage update` coordinates restarts.

**Updates** ([install.md](install.md#update)). An installer install keeps
the service's executable at a stable path (the app's `bin/stage`, or the
`~/.local/bin` link when `stage service start` ran from it). `stage update`
swaps the app at that path and, only when the service ran this install,
runs `restart --exe <app>/bin/stage` and checks that the new server reports
the new version; a stopped or not-installed service is left so. `stage
uninstall` runs `uninstall` first. Neither touches a service that runs
another executable.

## Lifecycle

- **Start twice gives one server:** the manager runs one instance and the
  data-dir lock (runtime.md) refuses a second process. `start` treats the
  service as ready only when `/api/health` answers on the socket and the
  lock holder record names the service's own pid and the health's instance.
- **Managed vs foreground:** both take the same data-dir lock. `start`
  refuses (exit 5) when a foreground server holds it, naming its pid; a
  foreground `stage serve` against the service exits 75 and says to run
  `stage service stop`. `stop` never touches a foreground server.
- **Crash restart:** systemd restarts after 2s, backing off to 60s
  (`RestartSteps`, systemd 254+); `StartLimitBurst` gives up after 10 starts
  in 5 minutes (with backoff this is reached only on systemd < 254, which
  ignores `RestartSteps`/`RestartMaxDelaySec` with a warning and retries
  every 2s, so the unit fails after about 25s; `start` runs `reset-failed`
  first). launchd respawns no sooner than every 10s.
- **Exits that a restart cannot fix** are not retried: 75 (data dir held by
  another server) and 78 (invalid configuration) via
  `RestartPreventExitStatus`. launchd cannot exclude exit codes, so on macOS
  the managed server logs the reason and exits 0 instead.
- **Fail fast:** if the server exits while `start` waits, `start` fails at
  once with the last log lines (systemd keeps retrying until stopped).
- **Stop** goes through the manager only (`systemctl --user stop`,
  `launchctl bootout`), never a pid signal; the server drains for up to
  100s and the manager kills it at 110s.
- **Client exit:** the service is independent of the CLI or desktop that
  started it.

## Sessions, logout and login startup

Login startup is separate from the running state, and on by default.

- **Default on.** The `start` or `restart` that first registers the
  definition (none on disk) turns login startup on, and its report notes it
  with the `disable` command. `--no-login-startup` keeps it off for that
  registration. A later `start` or `restart` never changes it, so `disable`
  sticks; `uninstall` turns it off and removes the definition, so the next
  `start` is a first registration again. A failure to turn it on is a
  warning: the service still starts. Existing definitions are left as they
  are; while login startup is off, `status` reports `login_startup_off`
  with `stage service enable`. The installer and the desktop reach the
  default through `start`.
- **Linux:** the user manager runs while you have a session. Without
  lingering it stops at your last logout, taking the service with it. With
  lingering a started service survives logout, and an enabled one also
  starts at boot, before you log in. Stage changes lingering only when asked:
  `stage service linger on|off` (also `stage worker service linger`) runs
  `loginctl enable-linger|disable-linger` for your user. It applies to every
  user service of that user, not only Stage's (the report warns), touches
  no Stage service, and is a no-op when already in that state. polkit may
  refuse it (exit 1, fix: run `loginctl enable-linger $USER` yourself, which
  may need administrator authentication). `status` reports lingering, and
  `linger_off` while it is off. Every report that leaves login startup on
  while lingering is off (`start` on first registration, `enable`) notes
  that the service starts at login and stops at logout, and that
  `stage service linger on` starts it at boot.
- **No user manager** (no logind session, WSL without systemd, containers,
  `su`/ssh without pam_systemd): `stage service` exits 6 with the cause and
  remedies (log in through a pam_systemd session, or enable lingering and
  set `XDG_RUNTIME_DIR`, or run `stage serve --listen unix` in the
  foreground or under your own supervisor). There is no fallback
  supervision. Without `XDG_RUNTIME_DIR` in the CLI's environment it retries
  with `/run/user/<uid>`.
- **macOS:** LaunchAgents run in your GUI session (`gui/<uid>`) and stop at
  logout; without a GUI login `stage service` exits 6. Login startup (the
  default, or `enable`) makes the agent load at login; macOS 13+ shows a
  Background Items notice and lets you block it in System Settings >
  General > Login Items & Extensions. There is no lingering: `linger` exits 6.
- **Agent socket:** if a shell lacks `XDG_RUNTIME_DIR` (`su`, some ssh),
  agent commands look for the socket under the data dir and miss the
  service; `status` reports `agent_socket_mismatch` with the fix.

Surviving a desktop Quit is not a promise to run while logged out.

## Worker service

Only the [worker installation](install.md) provides this command. It
shares the service manager code with Stage. Both read configuration and
process records through `internal/workerstate` so the full installation can
detect an older worker without embedding the worker runtime.

`stage worker service start|stop|restart|status|logs|enable|disable|linger|uninstall`
supervises the worker (`stage worker run --managed`, [runtime.md](runtime.md#worker-process))
the same way: same flags, `--json`, command lock, pinned environment,
executable rules, shadowing and rewrite rules, exits and manager handling as
above, including login startup on at first registration (`--no-login-startup`)
and `linger`. What differs:

| What | Linux | macOS |
| --- | --- | --- |
| Definition | `<user unit dir>/<id>-worker.service` | `~/Library/Application Support/<id>/<label>.worker.plist`, label `<label>.worker` |
| Config | `<config dir>/worker.env` | same |
| Command | `<exe> worker run --managed` | same |
| Stop | `TimeoutStopSec=30s` | `ExitTimeOut 30` |
| Logs | journald, `SyslogIdentifier=<id>-worker` | `~/Library/Logs/<id>/worker.log` (+ `.1`, `.2`), `worker.launchd.stderr.log` |

The unit adds `[X-Stage] Role=worker`. Golden copies:
`server/internal/service/testdata/stage-worker.*`.

- **Local harnesses.** The worker service runs with the `desktop` profile,
  so hosted harnesses (Claude Code) may run on this machine, as under the
  server service ([runtime.md](runtime.md#machine-profile-and-hosted-harnesses));
  nothing in `worker.env` turns that off, and a harness still runs only
  once it is connected under Machines. Claude Code uses the
  `claude` command, login and config directory the service's environment
  sees; a launch starts Claude's daemon in its own systemd user scope
  (Linux), so restarting the worker leaves sessions running.
- **Harness CLIs.** Harness options come from `worker.env` alone, but
  harness CLIs (`t3`, `claude`, `codex`) are found through the service's
  own `HOME`, `PATH` and login shell `PATH`, plus the usual install
  directories (`~/.local/bin` and others), as under the server service.
- **Join first.** `start` refuses (exit 7) until `stage worker join` wrote
  the config the service will use, and validates `worker.env` before
  starting.
- **worker.env:** `0600` `KEY=VALUE`, created from a template on first
  `start`, never overwritten. Allowed keys: `STAGE_WORKER_CONFIG` (an
  absolute path to another worker config; default: `worker/worker.json` in
  the identity's default data dir) and `STAGE_WORKER_LISTEN` (the agent
  gateway's listeners, default `unix`, which is required; add a loopback
  `host:port` for HTTP MCP clients;
  [runtime.md](runtime.md#agent-gateway)), optional `STAGE_WORKER_CONSUMER`
  ([public policy](runtime.md#enable-a-worker-consumer)), plus the harness options the
  server's `service.env` takes (`T3_FAKE`, `T3_FAKE_SEED`, `T3_BIN`). Harnesses
  can add comments for their options to the generated worker template. The
  removed harness keys are errors, as in `service.env`; connections are set
  up under Machines ([execution.md](execution.md#remote-machines)).
  `--managed` ignores `STAGE_DATA_DIR`, `STAGE_WORKER_CONFIG`,
  `STAGE_WORKER_LISTEN`, `STAGE_WORKER_CONSUMER` and the harness options in the inherited
  environment, like the server, and refuses `--listen`.
- **One role per identity.** `start` and `restart` refuse (exit 7) while the
  other role's generated definition exists; `status` reports
  `role_conflict`. Uninstall one first. `stage worker join` refuses the
  same way (exit 7) before it redeems the pairing code, so a machine never
  joins without being able to run its worker. Switching products requires
  uninstalling the current product first. Its data and configuration stay
  on disk, including the worker pairing. A worker can be restarted after
  reinstalling it without joining again.
- **Readiness:** the service is running and the holder record of
  `worker.lock` names its pid (the worker locked its dir and loaded its
  config, then sent `READY=1`). The channel being offline does not fail
  `start`: it is a note, and `status` shows `worker_offline`.
- **Offline observation.** A restart with valid saved settings and a watch
  resumes local observation while the main server is unreachable. The
  worker keeps samples in its bounded outbox until the main acknowledges
  them. The next successful attachment refreshes setup and the full watch.
  [Worker observation files](runtime.md#worker-observation-files)
- **Managed vs foreground:** both take `worker.lock`. `start` refuses
  (exit 5) when a foreground `stage worker run` holds it; a foreground
  worker against the service exits 75 and says `stage worker service stop`.
- **Status problems:** `worker_not_joined`, `worker_config_invalid`,
  `foreground_holder`, `worker_revoked` (the machine was removed: leave
  `--local`, join again), `api_mismatch`, `worker_offline`,
  `version_differs`, `role_conflict`, `service_env_invalid`.
- **Exits** 75 and 78 are not restarted (`RestartPreventExitStatus`); a
  revoked token is 78, so a removed machine's worker stops instead of
  looping, and a gateway socket held by another process is 75. On macOS they exit 0.
- **Self-update.** The main server can ask the worker service to update
  (`worker.update`, [runtime.md](runtime.md#worker-updates)); it runs
  `stage worker update` outside the unit (a transient user scope on
  Linux), so the restart below does not stop it. A foreground worker
  reports `updatable: false`.
- `stage update` restarts a running worker service it owns and rolls back
  when the new worker does not become ready; `stage uninstall` removes it
  ([install.md](install.md#update)). `uninstall` keeps the worker config and
  `worker.env`. `stage worker leave` removes the machine and clears the
  worker's saved setup and observation state.

## Logs

- Linux: journald, rotated by journald. `stage service logs` runs
  `journalctl --user -u <id>.service`.
- macOS: the managed server writes its own log to
  `~/Library/Logs/<id>/stage.log`, rotated at 10 MiB keeping two old files,
  opened only after it holds the data-dir lock (a losing process never
  rotates the live log). launchd's stdout/stderr (panics only) go to
  `launchd.stderr.log`, which the server truncates at start when over 1 MiB.
- The first shared setup link goes to the private `owner/bootstrap.txt`
  file under the service's data dir. Only the file location appears in
  managed output. Setup and recovery links stay out of journald, launchd
  logs, service status and desktop Copy Diagnostics.

### Startup trace

For startup or update problems, run `stage service trace arm` before the next
managed server start. Arming leaves the running server alone. The next
managed start consumes the request, which expires after 24 hours. Cancel an
unused request with `stage service trace cancel`. Foreground servers and
worker services leave the request available for the managed server.

`stage service trace show` prints the latest capture as JSON Lines, including
while it is being written. Stage records a startup header with the build and
PID, and pairs attempts and results by `id`. Each attempt is written before
the operation, so a filesystem call waiting on a permission dialog is
visible immediately. Capture stops after 60 seconds, at 1 MiB, or when the
process exits. The next capture replaces the latest one. Capture failures
leave service startup free to continue.

The private trace directory is `~/Library/Logs/<id>/startup-trace` on macOS
and `~/.local/state/<id>/startup-trace` on Linux. These paths are based on the
same home directory for the CLI and service, independent of their XDG
settings. Reports include local paths and stay out of the regular service
log and Copy Diagnostics. Review those paths before sharing a capture.

Use OS tracing when a Stage event identifies an operation but cannot expose
its underlying filesystem call. On macOS, `sudo fs_usage -w -f filesys stage`
can show the Stage process's filesystem calls during the next reproduction.
The macOS privacy log can help correlate the prompt by time and PID.

## Verification

- `mise run check` covers the definitions (golden files), path resolution,
  executable rules, `service.env`, and the controller against stateful
  fakes of systemd and launchd (fresh start, concurrent starts, foreground
  conflict, exit 75 and crash loops, timeouts, no manager, definition rules,
  masked units, stop/restart, enable/disable/uninstall, pins, T3 offline,
  launchd bootstrap quirks and login copy; login startup on at first
  registration for both roles and both managers, `disable` sticking across
  start and restart, `--no-login-startup`, the linger note, `linger on|off`
  incl. no-op, polkit refusal, macOS and root refusal, `login_startup_off`),
  plus `serve --managed` exit codes and data-dir ownership in subprocesses.
- `mise run service:smoke` drives the real systemd user manager with the
  isolated identity `stage-svctest` for the separately built Stage and
  worker binaries (data and config under `.scratch/svctest`, only its
  own marked units in `$HOME`, removed after):
  concurrent starts give one pid, SIGKILL is restarted, foreground and
  managed cannot double-own, restart, stop twice, a foreground holder makes
  `start` exit 5 and a direct `systemctl start` fail with 75 and no restarts,
  the first start (server and worker) enabling login startup, enable/disable,
  disable sticking across stop, start and restart, logs,
  `systemd-analyze verify`, uninstall keeps data. It never runs `linger`.
  Passed on Linux (systemd 262).
- **Not verified:** launchd on a real Mac (`launchctl print` output and error
  codes are parsed defensively from documented behavior; capture fixtures
  on macOS 13+ and extend the smoke check), systemd < 254, Linux without
  lingering across a real logout, a real reboot, and `loginctl
  enable-linger|disable-linger` against a real logind and polkit.
