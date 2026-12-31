# ADR 0015: Worker updates

Accepted on 2026-11-29. Planned in Stage task #570. It amends the
"updates are explicit" rule of [install.md](../install.md#update) for
workers only: the main server can recommend and start a worker's update.
The main server itself still updates only when someone runs it.

Amended by [ADR 0035](0035-worker-installation.md) for separate worker builds and upgrades,
and by [ADR 0045](0045-worker-update-recovery.md): Auto is the default for new
machines, and a failed update is retried or explained.

## Context

Main and workers ship together: a channel protocol change needs both
sides updated ([runtime.md](../runtime.md#worker-channel)). The main
server is updated often (every merge on Stage Dev), and each worker had
to be updated by hand on its machine. Workers run either channel:

- **stable** (`stage`): GitHub releases, `stage update --version X`.
- **dev** (`stage-dev`): commits of `main`, built from source by
  `scripts/install-dev.sh <sha>` ([development.md](../development.md)).

Patterns considered: the control plane serving the agent binary (Coder,
Jenkins), a desired version the agent converges to (Teleport managed
updates, Tailscale), a push that the agent answers with a detached
updater (GitHub Actions runners), and external rollout (package managers,
Kubernetes skew policy).

## Decision

1. **Workers track main's build.** The main server knows its own build at
   start, so the target needs no polling:

   | Worker | Main | Target |
   | --- | --- | --- |
   | dev | any build with a commit | main's commit |
   | stable | stable | main's version |
   | stable | dev | the newest stable release whose tag is main's commit or an ancestor of it |
   | any | no commit stamp | none (`unknown`) |

   A worker never runs ahead of main, so an update cannot cause a protocol
   mismatch. A merge reaches workers once main runs it.
2. **The worker reports its build.** `ready.build` carries identity,
   version, commit, channel, mode, whether it can update itself (and why
   not) and its last update ([runtime.md](../runtime.md#worker-channel)).
   Only an installer install run by the worker service updates itself; a
   Stage Dev worker also needs `git` and `mise`, found on the service's or
   the login shell's `PATH` or in the usual install dirs.
3. **Status on connect.** The main server compares each worker with the
   target when it becomes ready: `up_to_date`, `behind`, `ahead`,
   `diverged`, `unsupported` or `unknown`. Stable versions compare
   locally; dev commits through GitHub's compare API, cached per commit
   pair. The repository is public: no token is needed (one in the
   environment is used). GitHub failures read as `unknown`, never an
   error.
4. **Policy per machine**, stored on the main server: `off`, `notify`
   (default) or `auto`. Under `auto` a `behind` worker is sent
   `worker.update` with the exact target; a target is sent at most once
   per machine and main process, and a failed one is not retried
   automatically. Auto never moves a worker backward. A manual request
   (UI, `stage machine update`) may name any release or any commit of
   `main`, also an older one. Updates do not wait for idle machines: a
   worker restart keeps sessions running and launches recover from their
   checkpoints.
5. **The worker installs.** `worker.update` starts `stage worker update
   --to X` detached (Linux: a transient `systemd-run --user --scope`,
   else its own session), because the installer restarts the worker
   service, which would kill a child of it. Stable runs `stage update
   --version X`; dev fetches `install-dev.sh` at X and runs it without
   `--check` unless asked. The installer's rollback applies. The run is
   recorded in `<worker dir>/update.json` and reported in the next ready.
6. **Docker builds are stamped.** The image takes `STAGE_VERSION` and
   `STAGE_COMMIT` build args (`compose.yaml`, `mise run up`), so a
   containerized main can be the reference.

## Consequences

- One migration: `machines.update_policy` ([storage.md](../storage.md)).
- Old workers lack `ready.build` and `worker.update`: they show
  `unsupported` until updated by hand once.
- Stage Dev updates take minutes (a source build) and need the toolchain
  on the worker.
- Not verified: the macOS detach (launchd), a real GitHub download.
