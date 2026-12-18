# ADR 0035. Separate Stage and Stage Worker installations

Accepted on 2026-12-18. Amends [machines and workers](0002-machines-and-workers.md)
and [worker updates](0015-worker-updates.md).

## Context

The combined CLI gave every worker the server, embedded web app, database
drivers and migrations. The desktop launcher had to manage worker pairing
and switching roles. Agents on a worker still need the same CLI and MCP
commands they use on the server.

## Decision

Each installation identity owns one CLI and one product.

- `scripts/install.sh` installs Stage. The desktop and headless modes use
  `cmd/stage`. Stage runs locally, manages remote machines and can operate
  without any workers. Desktop can still open saved servers.
- `scripts/install-worker.sh` installs the `cmd/stage-worker` archive.
  It runs the worker, its harnesses and the local agent gateway. A fresh
  install waits for explicit enrollment and startup.

Both entry points share the agent CLI, MCP, setup, installer verification
and service infrastructure. Shared API values live in `internal/contract`.
The worker imports neither storage nor server orchestration. Stage keeps
the worker channel and can detect a legacy worker through `workerstate`.
The build dependency test in `cmd/stage-worker` checks both directions.

## Consequences

Both products use the same release version, command name and install
lock. Updates stay within the recorded product. A missing worker archive
fails the update. The server can continue talking to compatible older
workers, but cannot upgrade a combined installation into a dedicated worker.

Changing products requires an explicit uninstall. This keeps data, service
configuration and worker pairing so a worker can resume with its original
machine ID. See [migration](../install.md#move-an-existing-worker).
