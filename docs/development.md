# Development

Run Stage from a checkout, or install Stage Dev, a persistent build of one
commit that runs beside stable Stage.

## Day-to-day development

Run `mise install` once. Common tasks (`mise tasks` lists them all):

| Task | Purpose |
| --- | --- |
| `mise run dev` | Server on `127.0.0.1:7390` and the web app on Vite |
| `mise run desktop:dev` | Desktop app with a foreground dev server ([desktop.md](desktop.md)) |
| `mise run website:dev` | Marketing and docs site on `:5175` ([website.md](website.md)) |
| `mise run test` | Product tests, typecheck and lint |
| `mise run check` | Everything to run before a PR. Run `git fetch origin` first; needs Docker when db code changed ([storage.md](storage.md#checks)) |
| `mise run build` | `bin/stage` with the web app embedded |
| `mise run dist` | Stage Dev packages in `.scratch/dist` ([release.md](release.md)). `STAGE_DIST_WORKER_ONLY=1` builds only the worker |
| `mise run readme:cover` | README cover images. Edit the scene in `apps/website/src/components/demos/readme-cover/` and re-record; never edit the images |

Run one test file with `node --test packages/app/tests/<name>.test.mjs`.

Each branch has its own database in `.scratch/dev/<branch>/`. A new one has no
connections: pair T3 in **Settings > Connections**, or use the fake. Only
`mise run up` and `mise run down` touch the deployed compose stack.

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
   then open **Settings > Connections > Add machine** and copy the pairing link.
3. On the worker, join and start the service (installing does not start it):

   ```sh
   stage-dev worker join <LINK>
   stage-dev worker service start
   stage-dev worker status
   ```

Update with `stage-dev worker update [--to SHA]`, or rerun the installer.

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
Stage Dev's database, backups, config, pairing, logs and preferences. Stable
Stage is never touched.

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
**Settings > Connections**, or run `stage-dev harness t3 run auto-pair` when T3
is on the same machine.

## Troubleshooting

- **`git fetch origin failed`**: check the network. Private origins need git credentials, or `gh auth login` for piped installs.
- **`origin has no commit`**: push the commit and pass its full hash.
- **`installed in ... mode`**: [uninstall](#uninstall) before switching modes.
- **`build failed`**: read the output above it. Stage Dev was not changed.
- **Other exit codes**: [install.md](install.md#exit-codes).

Never test installer changes in your real home. Use `mise run check` and
`mise run install:smoke` ([install.md](install.md#verification)).
