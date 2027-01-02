# Install, update and uninstall

Choose one product per OS user and installation identity on Linux or macOS.
Both products install the `stage` CLI, including the agent commands and MCP.
The release's own `stage install` handles installs, reinstalls and updates
without root.

| Product | Installer | Mode | What runs here |
| --- | --- | --- | --- |
| Stage | `scripts/install.sh` | `desktop` | Desktop app and server |
| Stage | `scripts/install.sh --headless` | `headless` | Server with web UI |
| Stage Worker | `scripts/install-worker.sh` | `worker` | Harnesses and agent gateway for another server |

Stage hosts projects, tasks and schedules and manages remote machines.
Only Stage Worker runs `stage worker` commands. It has no local Stage
database, web UI or desktop app. [Move an existing worker](#move-an-existing-worker)
if it was set up with an older Stage installer.

See `server/internal/install` and [release.md](release.md).
Developer (Stage Dev) installs: [development.md](development.md).

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install.sh | sh             # desktop
curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install.sh | sh -s -- --headless
curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install-worker.sh | sh      # worker
```

With an authenticated [`gh`](https://cli.github.com) the script downloads
through `gh` (the repository is public, so it is optional):

```sh
gh api repos/flexdinesh/stage/contents/scripts/install.sh -H 'Accept: application/vnd.github.raw' | sh
gh api repos/flexdinesh/stage/contents/scripts/install.sh -H 'Accept: application/vnd.github.raw' | sh -s -- --headless
gh api repos/flexdinesh/stage/contents/scripts/install-worker.sh -H 'Accept: application/vnd.github.raw' | sh
```

| Flag | Meaning |
| --- | --- |
| `--headless` | Stage only. Install the CLI/server without the desktop app. |
| `--no-service` | Headless Stage only. Skip the first server [service](#service) start. |
| `--version X.Y.Z` | install that version (the only way to get a pre-release) |
| `--cli-name NAME` | the CLI's name in `~/.local/bin` (default `stage`) |

Both products accept `--version` and `--cli-name`. Changing the CLI name
leaves the install root and identity unchanged. To switch products or modes,
run `stage uninstall` with the installed CLI first.

The worker installer uses the shared download and verification path with
`--worker`. It selects only the `stage-worker-<version>-<os>-<arch>.tar.gz`
archive and fails if the release has no worker build.

The script detects the OS (Linux, macOS) and CPU (amd64, arm64), finds the
latest stable release (not a draft or pre-release: GitHub's
`releases/latest`), downloads `stage-release.json`, `checksums.txt` and the
one archive this machine needs into a temp dir, checks its sha256 and its
member paths, unpacks only the release's `stage`, and runs
`stage install --from <dir>`. That command:

1. checks the manifest (schema, identity `stage`, channel `stable`, version, this platform), that `checksums.txt` lists exactly the manifest's artifacts with the same hashes, the archive's size and sha256, and that it is itself that release's CLI;
2. takes the install lock, unpacks into a staging dir under the install root (beside the app when it is on another volume) (safe paths only: no absolute or `..` names, no links leaving the tree, no devices), checks the unpacked CLI against the manifest's `cli.sha256`, runs it (`version --json`) and, for the desktop, on macOS signs the staged app ad hoc unless it carries a Developer ID ([release.md](release.md#macos)), then runs the app's selfcheck (`STAGE_DESKTOP_SELFCHECK=1`);
3. refuses files it does not own (below) and, if the running server's database is newer than the release knows, refuses the release;
4. swaps in the new files, updates the CLI link, restarts this product's service if it was running this install, verifies its version and removes the previous files. Only desktop installs quit, register and reopen the app. A fresh headless Stage install starts the server [service](#service).
5. installs or updates the [Stage skill](#agent-skill) of this machine's agents and prints one line about it.

**Integrity.** Release assets are not signed ([release.md](release.md#integrity-and-updates)). The checks above catch corrupt, truncated or substituted downloads and wrong-platform or wrong-identity releases; trust in the release itself rests on the GitHub account and HTTPS. The release workflow also attests [build provenance](release.md#build-provenance); the installer and `stage update` do not verify it, but you can, with `gh attestation verify <file> --repo flexdinesh/stage`. Any failed check exits 11 with nothing written outside the staging dir.

**Requirements.** Linux desktop: glibc, GTK 3 and WebKitGTK 4.1. When they are missing the install stops (exit 7) and prints the command for your distribution (`apt-get`, `dnf`, `pacman`, `zypper`); it never installs packages itself. The headless CLI/server needs nothing. macOS 12 or later. The Mac desktop ships unsigned and the installer signs it ad hoc, so install and update it only with the script or `stage update`; a browser-downloaded tarball is blocked by Gatekeeper ([release.md](release.md#macos)).

## Agent skill

Stage keeps a small skill for the coding agents on its machine
([ADR 0047](adr/0047-agent-skill.md)). It says when to use Stage and sends the
agent to `stage guide`, which the installed version answers.

| Folder | Read by | Written once |
| --- | --- | --- |
| `~/.claude/skills/stage` | Claude Code | `claude` is on `PATH` or `~/.claude` exists |
| `~/.agents/skills/stage` | Codex, OpenCode and others | `codex` or `opencode` is on `PATH`, `~/.codex` or `~/.config/opencode` exists, or `~/.agents/skills` does |

The folder has the CLI's name, so a custom `--cli-name` or Stage Dev
(`stage-dev`) has its own.

- The installer, `stage update`, and the running server or worker (every
  minute) write it. A binary that is not the installed one, or not its version,
  never does.
- `SKILL.md` holds a SHA-256 of the rest of itself. Stage replaces a copy whose
  hash matches, including one from `npx skills`, and never one you edited.
- `stage skill` shows each folder. `stage skill install` replaces an edited copy
  and keeps yours as `SKILL.md.edited`. `stage skill remove`, or deleting the
  folder, keeps the skill away until you install it again.
- `~/.local/lib/stage/skill.json` records what Stage installed and what you
  removed.
- For another agent, or for one project, run `npx skills add flexdinesh/stage`
  (`-g` for every project). It installs the same file.

`stage setup` also prints the optional parts, which Stage never writes: MCP and a
note for `~/.claude/CLAUDE.md` or `~/.codex/AGENTS.md`.

## Shared instructions

Off until a machine's owner turns it on for that machine
([ADR 0052](adr/0052-shared-instructions.md)). Stage then keeps the owner's text
in the file each agent reads in every session:

| File | Read by | Written once |
| --- | --- | --- |
| `~/.claude/CLAUDE.md` | Claude Code | `claude` is on `PATH` or the folder exists |
| `~/.codex/AGENTS.md` | Codex | `codex` is on `PATH` or the folder exists |
| `~/.config/opencode/AGENTS.md` | OpenCode | `opencode` is on `PATH` or the folder exists |

`CLAUDE_CONFIG_DIR` and `CODEX_HOME` move the first two, when the server or
worker runs with them.

- Stage writes where there is no file or an empty one. Your own file or link
  stays until you choose to use the shared one there. It then moves to
  `<name>.before-stage`.
- A file you edit or delete stays that way until you ask for the shared one.
- Turning it off, `stage uninstall`, `stage worker leave` and removing the
  machine take Stage's files away and put yours back. A file that changed stays,
  with yours beside it, and Stage names both.
- `agent-files.json` in the data dir (a worker's: `worker/`) records what Stage
  wrote.

## Shared skills

Skills from public GitHub repositories, only on the machines their owner puts
them on ([ADR 0052](adr/0052-shared-instructions.md)). The
[Stage skill](#agent-skill) is separate.

| Folder | Read by | Written once |
| --- | --- | --- |
| `~/.claude/skills/<name>` | Claude Code | `claude` is on `PATH` or `~/.claude` exists |
| `~/.agents/skills/<name>` | Codex, OpenCode | `codex` or `opencode` is on `PATH`, or its folder exists |

`CLAUDE_CONFIG_DIR` moves the first one, as above. A skills folder that is a link
is followed.

- Your own folder or link of that name stays until you choose to use the shared
  one there. It then moves to `own-skills/` in the data dir, where no agent reads
  it, and comes back when the shared skill goes.
- A folder is edited when a file Stage wrote changed or is gone. Stage leaves it
  until you ask for the shared one. Files that you or an agent add (caches,
  `.DS_Store`) never count: they stay through an update and are never deleted.
  Left behind alone, they don't keep the skill from being added again.
- A folder you delete stays away until you add the skill to the machine again.
- Removing the skill, `stage uninstall`, `stage worker leave` and removing the
  machine take Stage's files away and put yours back. An edited folder stays, and
  Stage names it.
- `agent-skills.json` in the data dir (a worker's: `worker/`) records what Stage
  wrote.

## Join a worker

On the main server, set [`STAGE_PUBLIC_URL`](runtime.md#remote-main-server-and-workers)
and open **Machines > Add machine**. On the extra computer,
run the install command pinned to that server's build, then the generated
`stage worker join` command. A fresh worker installation starts no service.

```sh
stage worker service start
stage worker status
```

For foreground operation, use `stage worker run` instead of the service.
For automatic enrollment see [unattended workers](../examples/worker/README.md).

## Move an existing worker

For a worker previously installed with Stage (headless or desktop), first
check that your server's [release](https://github.com/flexdinesh/stage/releases)
includes a worker archive for your OS and CPU. An update cannot switch
products. Plan a short worker outage.

1. Use the same OS account. Note any custom CLI name, config path and login startup preference. Quit the desktop app and stop any foreground worker.
2. Run `stage uninstall` with the old CLI. It removes the old service and keeps the worker directory and `worker.env`. **Do not run `stage worker leave`** because it removes the pairing.
3. Run `scripts/install-worker.sh` as above, using `--version` for a pinned release and `--cli-name` for a custom name.
4. Restore the original config path if needed. Run `stage worker service start` or resume your foreground command. Restore any custom login setting. Check `stage worker status` and the machine ID on the server. A valid pairing needs no new code.

For Stage Dev, use `scripts/uninstall-dev.sh` without `--purge`, then
[`scripts/install-dev.sh --worker`](development.md#install-or-update-from-a-commit)
and the `stage-dev` CLI. For a container, rebuild the image with the worker
installer and keep the same worker volume and identity.

## Layout

| What | Linux | macOS |
| --- | --- | --- |
| Install root (record, lock, staging, previous version and headless or worker files) | `~/.local/lib/stage/` | same |
| Desktop app | `~/.local/lib/stage/app/` (`stage-desktop`, `bin/stage`, icon, `.desktop`) | `~/Applications/Stage.app` |
| Headless server or worker CLI | `~/.local/lib/stage/app/bin/stage` | same |
| Previous version (only while an update activates, for rollback) | `~/.local/lib/stage/app.prev` | same (`~/Applications/.stage-prev/Stage.app`, with staging beside the app, when `~/Applications` is on another volume) |
| CLI on `PATH` | `~/.local/bin/stage` -> the app's `bin/stage` | same |
| Desktop entry (launcher, icon, `stage://` handler) | `$XDG_DATA_HOME/applications/stage-desktop.desktop` (`Exec` and `Icon` are absolute paths into the app) | the bundle's `Info.plist` (registered with Launch Services) |
| Install record | `~/.local/lib/stage/install.json` (0600) | same |

The app's path never changes across updates, so the service definition,
the desktop's login item and the desktop entry keep working. Data, config,
`service.env`, logs, database backups and desktop preferences are never
under the install root ([runtime.md](runtime.md#identity-and-paths),
[service.md](service.md#paths-per-identity)) and nothing here removes them.

`install.json` records the product, identity, channel, mode, version, commit, CLI
name and the files outside the app the installer wrote (the CLI link and the
desktop entry) with their fingerprints. **Ownership:** an existing file at
one of those paths is replaced only when it is the recorded one, unchanged
(or the link already points at the app). Anything else (an old `stage`
from `mise run install-cli`, MyGo's `stage-desktop-install.sh` install, a
hand-edited entry) stops the install (exit 7) with the fix: remove it, or
pick another `--cli-name`.

Agent instructions (the launch `<stage-journal>` block, MCP server
instructions, `stage guide`, the agent setup guide and its snippet) name the CLI by the
recorded CLI name, else the identity, so agents run the CLI on `PATH`. The
server reads it at start; an install restarts the service, picking up a new
`--cli-name`.

## Update

```sh
stage update            # latest stable release, same product and mode
stage update --check    # installed, latest and (on Stage) running server versions
stage update --version 1.4.0      # a specific version, also a pre-release or an older one
stage update --from DIR           # a downloaded asset directory (offline)
```

Updates are explicit: nothing checks or updates in the background, except
that a main server can ask its workers to update ([ADR 0015](adr/0015-worker-updates.md):
`stage machine update`, or a machine's `auto` policy). `stage
update` refuses binaries the installer did not install (system packages:
use the package manager; development builds), and refuses Stage Dev, which
updates from source ([development.md](development.md)); a Stage Dev install
can never become stable, or the other way round. It downloads and verifies
the release into the install root's staging dir (with `gh`'s login or
`GH_TOKEN`/`GITHUB_TOKEN` through the GitHub API, else anonymously through
`releases/latest`, which has no API rate limit), unpacks that release's CLI,
and runs its `stage install --from` (above), so the new version's own logic
installs it, then reminds you to make sure your agents are set up (step 5).
Rerunning the install script does the same.
If no newer release is available, plain `stage update` prints the version
status and the same agent setup reminder. `--check` and `--json` omit the reminder.

**What restarts.** The service restarts only if it was running this
install's CLI (`stage service restart --exe <app>/bin/stage`, which drains
in-flight requests for up to 100 s; a restart relaunches no task,
`RecoverLaunching`). T3 and its running agents are never touched; agent
commands during the restart briefly see "nothing answers". A stopped or
uninstalled service stays so (the desktop starts it on launch; headless:
`stage service start`): only a fresh install starts it ([service](#service)). A foreground `stage serve` or a service running
another executable is left alone, with a note to restart it. A running
desktop app is quit with SIGTERM (a normal Quit: it flushes its notification
cursor) and reopened afterwards when this session has a display; otherwise
reopen it. The worker service ([service.md](service.md#worker-service))
follows the same rule: restarted only when it ran this install's CLI and
was running, then checked for the new version; when it does not come up,
the update rolls back (a worker has no database, so a schema change never
blocks that). Login startup (`stage service enable`, "Run Stage in the background at
login", "Open the app at login"), pairing and all data are untouched.

**Locking.** One install, update or uninstall runs at a time per identity
(`install.lock`, flock): a second one exits 3 at once. The desktop's own
`stage service start` is serialized with the restart by the service's lock.

**Reinstall** of the installed version with an intact app only repairs the
CLI link and desktop entry; a damaged app is replaced.

## Recovery

Updates migrate the database forward when the new server starts. Before it
applies migrations to an existing database, the server copies it to
`<data dir>/backups/stage-schema<N>-<UTC time>.db` (`VACUUM INTO`, mode
0600, newest 3 kept); if that copy fails (for example a full disk) it does
not migrate and exits. A server refuses to start (exit 78, not restarted by
systemd) on a database whose schema is newer than it knows, so an older
binary never runs against a migrated database ([runtime.md](runtime.md)).

If the new server does not come back after an update:

- **No new migrations** (the old and new versions know the same schema): the installer moves the previous version back, restarts it and exits 12 (rolled back). Nothing else to do; report the log lines it printed.
- **New migrations:** it keeps the new version (removing the previous one) and exits 13 with the log tail and the backup path. Rolling the binaries back would not help: the old server refuses the migrated database. Look at `stage service logs`, fix the cause (often `service.env`) and run `stage service restart`. To go back to the old version: `stage service stop`, copy the backup over `<data dir>/stage.db` (and delete `stage.db-wal` and `stage.db-shm` next to it), then `stage update --version <old>` (or the install script with `--version`) and `stage service start`. Writes made after the migration are lost that way.

An interrupted install (power loss, kill) is finished or undone by the next
install, update or uninstall, which reads the record's `activating` state.

## Diagnostics

`stage version --json` reports `product` (`stage` or `worker`), identity,
version, commit, API version and installation details. Only Stage reports
the database schema and engines. Use `stage service status` on Stage
and `stage worker service status` on Stage Worker.

## Uninstall

```sh
stage uninstall
```

Removes the installed product's service, the app and the previous version, the CLI link and desktop
entry (only if unchanged), MyGo's URL-handler and login entries that point
into the app, the [Stage skill](#agent-skill) where you did not edit it, [shared instructions](#shared-instructions) and [skills](#shared-skills) (your own files come back), and the install root. It keeps and lists the data dir (with a worker's
config, `worker/`), config (`service.env`, `worker.env`), logs, database backups and desktop preferences; delete
them yourself to remove everything. On macOS 13+, remove a leftover login
item in System Settings > General > Login Items.

## Service

The desktop app starts the per-user service itself. A fresh headless
install starts it too: `stage install` runs `stage service start --exe
<app>/bin/stage` (waiting for readiness), which registers the service with
login startup on, and reports `service: "started"` with the start's notes:
when login startup runs it and, on Linux with lingering off, the hint to
run `stage service linger on` so it starts at boot before login. It does
not start it:

- with `--no-service` (`install.sh`, `install-dev.sh` and `stage install` accept it).
- on an update or reinstall (an install record already exists): a stopped
  or uninstalled service stays so. After `stage uninstall` (which removes
  the record) an install is fresh again.

A start that fails is a warning, not an install failure: the files are
installed, the exit is 0, `service` is `start-failed`, and the warning
carries the reason and fix (with the log tail). Otherwise, or after
`--no-service`:

```sh
stage service start     # register and start (systemd --user / launchd), login startup on
stage service disable   # optional: no start at login
stage service linger on # Linux, optional: start at boot and keep running after logout
stage service status
```

See [service.md](service.md). Remote browsers reach the server over TCP
(`STAGE_LISTEN=unix,127.0.0.1:7380` in `service.env`, behind an
authenticating proxy: [runtime.md](runtime.md#request-origin-policy)).

## Exit codes

`stage install`, `update` and `uninstall`, plus both installer scripts, use these codes.

| Exit | Meaning |
| --- | --- |
| 0 | done, or already up to date |
| 1 | failed (disk full, permission denied, the desktop did not quit, ...; nothing changed unless said) |
| 2 | usage |
| 3 | another install, update or uninstall is running |
| 7 | unsupported: not an installer install, a file it does not own, wrong platform, missing requirements, root, a release older than the database |
| 10 | network: offline, GitHub rate limit, release or asset not found (a private repository needs `gh auth login`) |
| 11 | verification failed (corrupt, truncated or tampered asset, wrong identity or channel, unsafe archive); nothing written outside staging |
| 12 | the new version did not start; rolled back |
| 13 | the new version did not start; kept (migrated), see [recovery](#recovery) |

With `STAGE_INSTALL_RESULT=FILE` set, `stage install`, `stage update` and
`install-dev.sh` also write their result to `FILE` as JSON, on failure always
with `code`, `message` and `fix`. A worker update reads its reason there
([runtime.md](runtime.md#worker-updates)).

The three CLI commands accept `--json` and print one result document
(`{ok, code, message, fix, version, previous, mode, changed, service, workerService, desktop, cli, link, app, backup, notes, warnings, logTail, retained}`).
`service` is `restarted`, `started` or `start-failed` (fresh headless
install), `stopped`, `not-installed`, `foreign`, `unavailable`,
`rolled-back` or `failed` (uninstall: `removed`, `unavailable`, `foreign`,
`not-installed`). For Stage Worker, `workerService` reports the worker
service outcome and `service` is omitted.

## Verification

- `mise run check` runs installer and script tests with temporary homes, fixture releases and a fake GitHub. They cover all three install modes, service startup and restart, product conflicts, legacy worker detection, version pins, CLI ownership, safe extraction, integrity checks, lock contention, recovery and rollback, and data retention on uninstall.
- `mise run install:smoke` (Linux with a systemd user manager) exercises the isolated `stage-svctest` identity in a scratch home, including a headless server restart and rollback. With a real `mise run dist` build and a temporary home without a service manager it also installs, reinstalls and removes Stage and Stage Worker.
- Both installer smoke tests skip macOS. A temporary home and a stub for `systemctl` cannot isolate launchd or Launch Services. Use `mise run dist` to smoke-test the native packages without installing them.
