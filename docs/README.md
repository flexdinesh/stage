# Docs

How Stage works inside: contracts, development and decisions. To install and use Stage, read the [user guides](https://stage.hoplabs.dev/docs).

## Start here

- [architecture.md](architecture.md): what each part of the repository owns, and where docs go
- [development.md](development.md): run Stage from a checkout, tests and checks, Stage Dev installs
- [features.md](features.md): detailed behavior of each feature

## Server and data

- [runtime.md](runtime.md): listeners, paths, health, request origin policy, workers
- [storage.md](storage.md): SQLite and Postgres, migrations, backups
- [reference/](reference/README.md): what agents and the CLI can do, one page per capability
- [api.md](api.md): REST conventions and an index of [api/](api/), one file per resource, with the MCP tools and CLI

## Harnesses

- [execution.md](execution.md): how Stage launches and follows work
- [harnesses.md](harnesses.md): add a harness
- [discovery.md](discovery.md): workspaces and project identity

## Install and release

- [install.md](install.md): install, update and uninstall
- [service.md](service.md): the per-user background service
- [desktop.md](desktop.md): the desktop app
- [release.md](release.md): how releases are built
- [website.md](website.md): how the site is deployed

## Records

- [adr/](adr/README.md): architecture decisions
- [teams-acceptance.md](teams-acceptance.md): evidence that teams stay isolated
