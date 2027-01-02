# Development

Run Stage from a checkout, or install Stage Dev, a persistent build of one
commit that runs beside stable Stage.

## Day-to-day development

Install Git and mise in a native shell. Run `mise install` once per machine,
then `mise run check:platform`. Linux amd64 and Apple Silicon use the same
commands. Linux arm64 and Intel Macs use the same platform selection.
Keep each checkout's dependencies and build outputs local to that machine.
For desktop work install GTK 3 and WebKitGTK 4.1 on Linux or the Xcode
Command Line Tools on macOS.

Common tasks (`mise tasks` lists them all):

| Task | Purpose |
| --- | --- |
| `mise run dev` | Server on `127.0.0.1:7390` and the web app on Vite |
| `mise run desktop:dev` | Desktop app with a foreground dev server ([desktop.md](desktop.md)) |
| `mise run website:dev` | Marketing and docs site on `:5175` ([website.md](website.md)) |
| `mise run test` | Product tests, typecheck and lint |
| `mise run check` | Everything to run before a PR. Run `git fetch origin` first; needs Docker when db code changed ([storage.md](storage.md#checks)) |
| `mise run check:postgres` | Run the Postgres suites in a temporary native container |
| `mise run check:secrets` | Scan the tracked files and the branch's commits for secrets ([below](#secret-scan)) |
| `mise run check:vault` | Race-test [trusted-host delivery](vault.md) as a non-root user with disposable local and HTTPS worker consumers |
| `mise run check:secret-use` | Race-test the [one-time secret proof](adr/0046-one-time-secrets.md) with disposable input and native Docker |
| `mise run check:docker` | Build the server and example worker locally and smoke-test their CLIs |
| `mise run notices` | Regenerate the [third-party notices](release.md#third-party-notices). Run it after changing a dependency or the Go version and commit the result |
| `mise run build` | `bin/stage` with the web app embedded |
| `mise run dist` | Stage Dev packages in `.scratch/dist` ([release.md](release.md)). `STAGE_DIST_WORKER_ONLY=1` builds only the worker |
| `mise run website:capture` | README cover and `og.png`, captured from the landing. Edit the scene in `apps/website/src/components/scene/` and capture again; never edit the images |

Run one test file with `node --test packages/app/tests/<name>.test.mjs`.

For Vault release regressions, finish `mise run build` before `mise run check`
and keep the embedded assets stable until the tests finish. Run
`mise run check:vault` for the focused Go race suite. It checks disposable
owner sessions, CLI and MCP receipts, native stdin, saved value rotation
and revocation, and a TLS worker alongside a local Vault. Synthetic
markers must stay out of the simulated harness, public tool traffic,
inbox, journal, environment and logs. The fixture checks that no shell
history is created. It never reads the operator's history. Real providers,
proxies, push devices and production programs are outside this check.

### Native validation

Run the checks on the machine at hand ([ADR 0036](adr/0036-native-tooling.md)).
If the platform check fails, unset global `GOOS` and `GOARCH` overrides.
On Apple Silicon open a terminal outside Rosetta (`uname -m` should report
`arm64`) and ensure mise installed native Go and Node.

Docker is optional for everyday development. For container checks, use a
Linux Docker daemon on the host CPU, including a native VM on macOS.
`scripts/platform.sh docker` prints `linux/amd64` or `linux/arm64`.
If it reports a mismatch, check `docker context show`, `DOCKER_HOST` and the
VM architecture. A cached tag can still point at a foreign image. Both
checks pass the platform explicitly, overriding `DOCKER_DEFAULT_PLATFORM`.
To diagnose a cache mismatch, run `docker run --rm --platform linux/arm64 alpine uname -m`
on Apple Silicon (expect `aarch64`) or use `linux/amd64` on x86 (expect `x86_64`).

`check:docker` needs BuildKit and network access for uncached builds.
It builds the server from this checkout and the worker example from release
`0.2.0` (override with `STAGE_WORKER_VERSION`). It runs `version --json`
with networking off, checks the product and removes its temporary tags.
It never enrolls a worker or starts Compose. Use `TARGETS=all mise run dist`
to verify packages for every target from the checkout. Only native artifacts
get smoke-tested. No second host or CI job is required.

Each branch has its own database in `.scratch/dev/<branch>/`. A new one has no
connections: pair T3 under **Machines**, or use the fake. Only
`mise run up` and `mise run down` touch the self-hosted stack (`compose.yaml`).

To change dev settings, copy `.env.dev.example` to `.env.dev`:

| Variable | Purpose |
| --- | --- |
| `T3_FAKE=1` | Use an in-memory T3 |
| `T3_FAKE_SEED=1` | With `T3_FAKE=1`, add demo threads waiting on questions |

Code layout and ownership: [architecture.md](architecture.md). API:
[api.md](api.md).

### What to test

Every test and check must pass on Linux and macOS. Add one only when it catches
a critical failure: lost or corrupt data, a broken migration, install or update,
work started twice or in the wrong place, broken sign-in or team isolation, or a
broken server, worker or harness contract. Do not test wording, styling, layout
or removed features.

- Unix sockets: use `testdir.Short(t)`, because macOS limits socket paths to 103 bytes.
- Databases: use `dbtest`, which copies one migrated template.

### Bounded checks

Test and check tasks run through [`scripts/bounded.sh`](../scripts/bounded.sh)
so they leave CPU for other work. On Linux with systemd, all worktrees share
one budget. Elsewhere, including macOS, the limit is per run.

| Variable | Purpose |
| --- | --- |
| `STAGE_CHECK_CPUS=N` | Core budget (default: a quarter of the machine's cores) |
| `STAGE_CHECK_UNBOUNDED=1` | No limit |
| `STAGE_CHECK_DRY_RUN=1` | Print the budget and command without running it |

### Fuzzing

Go fuzz targets (`Fuzz*`) cover parsers of input Stage does not control. Their
seeds run in `go test`. `mise run fuzz` finds every target and fuzzes each for
`STAGE_FUZZ_TIME` (default `30s`). It is not part of `check`. Commit the input
of a bug it finds (`testdata/fuzz/`) with the fix.

### Secret scan

`check:secrets` (part of `check`) runs [gitleaks](https://github.com/gitleaks/gitleaks)
over the tracked files, uncommitted edits included, and over the branch's
commits since the merge-base with `origin/main`. Findings print redacted. If one
is real, revoke it and drop it from the commits. If it is a false positive, add
an entry to [`.gitleaks.toml`](../.gitleaks.toml) that names the file and the
pattern, never a whole directory.

## Install or update from a commit

Needs [mise](https://mise.jdx.dev) and git. The Linux desktop app also needs
GTK 3 and WebKitGTK 4.1. Do not run as root.

```sh
curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install-dev.sh | sh                  # desktop, latest main
curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install-dev.sh | sh -s -- --headless  # CLI and server
curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install-dev.sh | sh -s -- --worker    # worker only
```

From a checkout, run `scripts/install-dev.sh` with the same options. Rerun with
the same mode to update. A failed build leaves the current install unchanged.

| Option | Purpose |
| --- | --- |
| `SHA` | Install this commit: full 40-character hash, pushed to origin |
| `--headless` | CLI and server, no desktop app |
| `--worker` | [Worker only](#worker-only) |
| `--no-service` | With `--headless`, do not start the service on first install |
| `--cli-name NAME` | CLI name in `~/.local/bin` (default `stage-dev`) |
| `--check` | Run `mise run check` before building |
| `--force` | Rebuild a commit that is already installed |
| `--working-tree` | Build the checkout as it is, uncommitted changes included (checkout only) |

`stage-dev version` shows the installed commit.

### Worker only

A worker runs harnesses on this machine for a Stage server elsewhere. It has no
server, database or desktop app.

1. Install it with the `--worker` command above, or from a checkout:

   ```sh
   scripts/install-dev.sh --worker
   ```

2. On the server, set [`STAGE_PUBLIC_URL`](runtime.md#remote-main-server-and-workers),
   then open **Machines > Add machine** and copy the pairing link.
3. On the worker, join and start the service (installing does not start it):

   ```sh
   stage-dev worker join <LINK>
   stage-dev worker service start
   stage-dev worker status
   ```

The server updates a worker on Auto, the default for a new machine. To update by
hand, run `stage-dev worker update [--to SHA]` or rerun the installer.

**Switch from desktop or headless.** Each OS user can have only one Stage Dev
mode, so uninstall first. This removes the app and server but keeps their data:

```sh
scripts/uninstall-dev.sh        # no --purge: it deletes the pairing too
scripts/install-dev.sh --worker
```

If the machine was already paired as a worker, skip `join` and start the
service. Do not run `stage-dev worker leave`: it removes the pairing.

For a stable release, use [`scripts/install-worker.sh`](install.md#join-a-worker).

## Uninstall

```sh
curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/uninstall-dev.sh | sh                      # keep data
curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/uninstall-dev.sh | sh -s -- --purge --yes  # delete data too
```

From a checkout: `scripts/uninstall-dev.sh [--purge] [--yes]`. `--purge` deletes
Stage Dev's database, backups, config, pairing, logs and preferences. It keeps
`own-skills/` in the data dir: your own skill folders that a
[shared skill](install.md#shared-skills) took the place of. Stable Stage is never
touched.

## Stage Dev vs stable vs dev runs

| | Stable Stage | Stage Dev | `mise run dev` |
| --- | --- | --- | --- |
| CLI | `stage` | `stage-dev` | none |
| Service | `stage` | `stage-dev` | none (foreground) |
| Data (Linux) | `~/.local/share/stage` | `~/.local/share/stage-dev` | `.scratch/dev/<branch>` |
| Data (macOS) | `~/Library/Application Support/stage` | `~/Library/Application Support/stage-dev` | `.scratch/dev/<branch>` |

All paths: [runtime.md](runtime.md#identity-and-paths).

## T3

Stage Dev starts unpaired, even when stable Stage is connected. Pair it in
**Machines**, or run `stage-dev harness t3 run auto-pair` when T3
is on the same machine.

## Troubleshooting

- **`git fetch origin failed`**: check the network. Private origins need git credentials, or `gh auth login` for piped installs.
- **`origin has no commit`**: push the commit and pass its full hash.
- **`installed in ... mode`**: [uninstall](#uninstall) before switching modes.
- **`build failed`**: read the output above it. Stage Dev was not changed. The
  build uses mise's pinned Go, not one an activated mise or the system put on
  `PATH`.
- **Other exit codes**: [install.md](install.md#exit-codes).

Never test installer changes in your real home. Use `mise run check` and
`mise run install:smoke` ([install.md](install.md#verification)).
