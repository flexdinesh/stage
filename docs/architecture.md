# Architecture: ownership and UI hosts

Stage is one Go server plus one React application that more than one host
can render: the browser (PWA) and the MyGo desktop app
([ADR 0001](adr/0001-desktop-shell.md), [desktop.md](desktop.md)).

Execution contracts and adapter responsibilities: [execution.md](execution.md).
Machines, the worker process and the main/worker split:
[ADR 0002](adr/0002-machines-and-workers.md) and
[ADR 0035](adr/0035-worker-installation.md) (separate installations).
Storage engines, ports and adapters: [ADR 0003](adr/0003-storage-adapters.md),
[storage.md](storage.md).
Claude Code harness (background sessions, spike evidence):
[ADR 0005](adr/0005-claude-code-harness.md).
The Stage and harness boundary (what Stage owns, what a harness owns,
declared capabilities, project identity):
[ADR 0007](adr/0007-harness-boundary.md).
The harness foundation target and its delivery layers:
[ADR 0008](adr/0008-harness-foundation.md),
[workspace inventory and grouping](discovery.md),
[harness authoring](harnesses.md).

## Ownership

Stage owns logical projects, grouping decisions and durable work history.
Each harness connection owns its workspace catalog and sessions.
[ADR 0010](adr/0010-harness-workspaces-and-logical-projects.md) defines exact
destinations and logical project membership.

| Path | Owns | Must not |
| --- | --- | --- |
| `server/` (Go module `github.com/flexdinesh/stage/server`) | REST API, `/mcp`, CLI, stdio MCP, storage (SQLite by default, Postgres in Docker builds: [storage.md](storage.md)), harness connections, scheduling, business rules; embeds the browser host build (`internal/webui`) | Be imported by another module's `internal` path (promote a small public package instead, per ADR 0001) |
| `packages/app/` (`@stage/app`) | The whole UI: routes, pages, components, query/state logic, API client and types (`src/api/types.ts` mirrors the [REST reference](api.md)), design tokens (`src/index.css`), the platform contract (`src/platform/index.ts`), the prerendered startup skeleton (`boot/`), and the per-harness slot registry (`src/harnesses/`: each kind's setup panel, connection row, live status and typed calls, with a generic fallback) | Use browser globals at a platform boundary, import a host or MyGo, branch on the platform, or name a harness kind outside `src/harnesses/` (ADR 0007 decision 4) |
| `apps/web/` (`@stage/web`) | Browser host: `index.html`, `src/main.tsx` (mount, service worker registration), `src/sw.ts`, `public/` (manifest, icons, favicons), Vite config, browser adapters (`src/platform/`) | Hold product UI or business logic |
| `desktop/app/` | Desktop host: Go module `github.com/flexdinesh/stage/desktop/app` (MyGo shell, bridge B, launcher, URL policy) and `desktop/app/ui` (`@stage/desktop`, workspace package: mount and desktop adapters) | Import `server/internal` or the fixture; open `stage.db`; hold business logic |
| `apps/website/` (`@stage/website`) | Static marketing site and public user guides on vocs (`renderStrategy: 'full-static'`), one illustrative example tree drawn by its own components (`src/components/scene/`), its own `PRODUCT.md`, `DESIGN.md` and `.impeccable/`, and the Cloudflare Workers static-assets config (`wrangler.jsonc`, worker `stage-website`, deployed by Workers Builds from `main`: [website.md](website.md)). Tasks: `mise run website:dev` (:5175), `website:build`, `website:check` (also in `mise run check`), `website:preview` (wrangler dev, :8787) | Import `@stage/*` or product UI/runtime internals; be needed by a product build or release (they install with `--filter` and never build it); deploy with product releases |
| `desktop/fixture/` | MyGo proof (ADR 0001). Separate Go module and its own pnpm lockfile, outside the workspace | Be imported by anything |
| `examples/kubernetes/` | A minimal Kubernetes example for a remote main server (Deployment, Service, PVC, NetworkPolicy, README), per [runtime.md](runtime.md#remote-main-server-and-workers). Documentation only: no build, check or release uses it | Become a supported chart; run more than one replica |
| `examples/worker/` | Unattended worker examples (a worker image and entrypoint, a Kubernetes StatefulSet, cloud-init, README) that join with an enrollment key on every boot, per [ADR 0034](adr/0034-unattended-workers.md). Documentation only: no build, check or release uses it | Become a published image |
| `examples/postgres/` | A compose example for a main server on Postgres (Stage image + Postgres on `STAGE_PG_IMAGE`, README), per [storage.md](storage.md#docker-image-and-compose-example). Only `check:storage` reads it (the image pin) | Replace the self-hosting `compose.yaml`; pin a Postgres tag other than `STAGE_PG_IMAGE` |
| `tools/release/`, `scripts/release.sh` | Release builds ([release.md](release.md)): one version and commit for the desktop, its bundled CLI, the headless CLI and Stage Worker; the manifest, checksums and verification. `tools/release` is its own Go module (standard library only) | Upload, tag, install or hold product logic |

One pnpm workspace (`pnpm-workspace.yaml`: `apps/web`, `apps/website`, `packages/app`, `desktop/app/ui`) with one lockfile at
the root; it also holds the install-script policy (`allowBuilds`). `@stage/app` ships TypeScript source; the host's Vite build compiles
it. Its exports: `@stage/app` (`StageApp`, `createApi`, `ApiError`, API types),
`@stage/app/platform` (contract types), `@stage/app/index.css` (styles; Tailwind
scans `packages/app/src` only).

## Documentation ownership

Two homes, no shared or generated content between them:

- **Repository docs** (`docs/*.md`, `docs/reference/*.md`, `docs/api/*.md`) are the engineering contracts: exact behavior, states, paths, exit codes, wire shapes. The REST reference lives only here: [api.md](api.md) holds the shared conventions, enums and section index, and each resource has one file in `docs/api/`. Read and update only the matching file, not the whole reference. A new resource gets its own file and a row in both `api.md` tables. A capability that moved has one page for its CLI, MCP tools and REST routes instead, [docs/reference/](reference/README.md).
- **Website user guides** (`apps/website/src/pages/docs`) explain how to install and use stage. Every claim traces to a contract or the code; nothing is described that the product does not do. Landing copy (`apps/website/src/components/landing/copy.ts`) and the example scene (`apps/website/src/components/scene/tree.ts`) follow the same rule.
- **README** is a lean entry point: what stage is, the quick start, status and security, the top points with links, license. Everything else is on the website. Its notifications bullet keeps the `https-and-push-notifications` anchor, because Settings in older installed apps links to it.

Each fact has one page on the website; other pages link to it. **Concepts** say what a thing is, each led by a diagram (`apps/website/src/components/diagrams/`). **Guides** say how to do something. **Reference** lists commands, tools and settings. The web address, its security and workers are explained only in `/docs/guides/machines`.

| Contract | Website page |
| --- | --- |
| [runtime.md](runtime.md) (server, workers), this file | `/docs`, `/docs/concepts/architecture`, `/docs/concepts/machines` |
| [discovery.md](discovery.md) (inventory, membership, and exact workspace selection) | `/docs/concepts/projects` |
| [tasks](api/tasks.md), [journals](reference/journal.md), [completion and handoff](api/completion.md), [trees](reference/tree.md) | `/docs/concepts/tasks`, `/docs/concepts/trees`, `/docs/guides/backlog`, `/docs/guides/trees` |
| [execution.md](execution.md), [harnesses.md](harnesses.md), [connections](api/connections.md), [harness setup](api/connection-setup.md), [harness](reference/harness.md) | `/docs/guides/harnesses` |
| [install.md](install.md), [release.md](release.md), [desktop.md](desktop.md) | `/docs/quick-start`, `/docs/guides/self-hosting` |
| [runtime.md](runtime.md) (browser access, origin policy, workers), [machine](reference/machine.md), [machine administration](api/machines.md), [ADR 0038](adr/0038-machine-load.md), [ADR 0040](adr/0040-auto-machine.md) | `/docs/guides/machines` |
| [service.md](service.md), [runtime.md](runtime.md) (shared setup, container), [deployment examples](../examples/) | `/docs/guides/self-hosting` |
| [notifications](api/notifications.md), [sessions](api/sessions.md) | `/docs/guides/phone` |
| [agent-run work](api/agent-run.md), [agent interface](api/agent-interface.md) | `/docs/guides/agents` |
| [schedules](reference/schedule.md) | `/docs/guides/schedules` |
| [capability reference](reference/README.md) | `/docs/reference/cli`, `/docs/reference/mcp` |
| [service.md](service.md), [runtime.md](runtime.md), [storage.md](storage.md), `.env.example` | `/docs/reference/configuration` |
| CLI (`server/internal/cli`, `server/internal/capabilities`), [agent interface](api/agent-interface.md) | `/docs/reference/cli` |
| MCP tools (`server/internal/agenttools`, `server/internal/capabilities`), [agent interface](api/agent-interface.md) | `/docs/reference/mcp` |

A change that alters user-visible behavior updates its contract and the mapped
website page in the same PR (and the README only when its install command or a
point it lists changes). A change that touches only internals updates the
contract alone. Website-only changes (copy, layout) need no contract change but
must not add claims the contracts do not support. Removing or renaming a
website page or heading breaks inbound links: update every internal link and
`apps/website/scripts/check-build.mjs`. A moved page keeps its old URL with a
301 in `apps/website/public/_redirects` (Workers static assets); other old
URLs 404.

## Platform contract

A host renders `<StageApp platform={...} />`. Product code reaches the host
only through `usePlatform()` and `useApi()` (`packages/app/src/platform/context.tsx`).
Optional parts are capabilities: product code checks for them, never for a
platform.
`packages/app/tests/boundaries.test.mjs` fails if product code uses the browser APIs
below directly or imports MyGo, and if code outside `src/harnesses/` names a harness kind,
compares a harness display name, or imports a harness's files past `src/harnesses/index.ts`.

| Contract | Boundary | Browser adapter (`apps/web/src/platform/`) | Desktop adapter (`desktop/app/ui/src/platform/`) |
| --- | --- | --- | --- |
| `transport.request(path, init)` | API requests. Paths are API-relative (`/tasks/1`); `createApi` maps non-2xx to `ApiError` (status, server message, code) | `transport.ts`: relative `fetch("/api" + path)` | `transport.ts`: the same, over bridge B |
| `transport.subscribe(path, handlers)` | Server-sent events (notification inbox). `close()` cancels the request; no handler runs after it. The host owns reconnect and `Last-Event-ID` | `transport.ts`: native `EventSource` | same (the bridge aborts dropped streams as network errors, so they retry) |
| `transport.assetUrl(path)` | Image/attachment URLs for `<img>` and links | `transport.ts`: `/api` + path | same |
| `clipboard.writeText` | Copy link / reference copying | `clipboard.ts`: Clipboard API, `execCommand` fallback over plain HTTP | `clipboard.ts`: the shell's system clipboard |
| `links.onServerMachine()` | Whether this device is the Stage server's own machine: Open in {harness} shows only then, for a harness on that machine ([execution.md](execution.md#the-snapshot)) | `links.ts`: the page is at a loopback address | `links.ts`: the active server is This machine |
| `links.stageLink(path)` | The copyable Stage link for an app path (`/tasks/12`) | `links.ts`: `window.location.origin` + path | `links.ts`: `STAGE_PUBLIC_URL` + path, else `stage://tasks/12` |
| `links.openExternal` / `openApp` | Programmatic opens of web and native app links. Anchors stay native `<a>` and the desktop host routes them by navigation policy | `links.ts`: `window.open` / `location.assign` | the shell's URL policy |
| `notifications?` | System notification delivery: `channel` (`web-push` when absent, `native`), state, enable/disable/test, close shown, cross-device sync, `onDelivered`, `openSystemSettings?`. Absent: Settings shows only the global event filter | `webPush.ts`: service worker + Web Push | `notifications.ts`: `channel: "native"` over the generated MyGo client; the Go process shows OS notifications from the server's notification stream ([desktop.md](desktop.md#notifications)) |
| `attention.setNeedsInput` | Needs-input signal outside the page | `attention.ts`: tab favicon + Badging API | no-op: the Go process owns the Dock/launcher badge |
| `storage` | Per-device preferences (theme, projects sort). Never throws. `DEVICE_PREFERENCES` (theme, sidebar width, startup frame) hold for every server and account, under their own names | `storage.ts`: `localStorage` | `storage.ts`: the webview's `localStorage` |
| `appUpdates?` | Whether the server has a newer build of the app than this page runs; drives the "A new version of Stage is ready" card | `appUpdates.ts`: compares the page's hashed `/assets/` files with those of a fresh `/`, on return to the app, every minute while visible and when a lazy page's file is gone | absent: the desktop app ships its own UI |
| `sessionLifecycle?` | Signals shared-session changes across views and suspension or resumption. Clears host-owned private state when the app discards a view | `sessionLifecycle.ts`: same-origin tab signals, page lifecycle events and push session cleanup | Absent in the personal desktop host |
| `hostHistoryControls?` | The host shows its own back and forward, so the laptop sidebar hides its arrows. Absent or false: the arrows show | `historyControls.ts`: true in a tab or a `minimal-ui` window (`display-mode`), false in the installed standalone window | absent: the webview has no browser chrome |
| `host?` | Native shell services: connection state and actions (`HostState`, retry/start/restart, diagnostics), saved servers and switching, login startup, navigation requests (deep links). Drives `HostGate`, `HostBanner` and the desktop controls in General settings. | absent | `host.ts` over the generated MyGo client |

Not part of the contract: plain DOM and layout (`document` visibility,
`matchMedia`, `history`, `document.title`, reload). A webview provides them as a browser does.

## Data flow

- Browser: page and `/api` on the same origin over TCP; `apps/web/vite.config.ts`
  proxies `/api` in dev (to TCP or a `unix:` socket).
- App access gate: public mode discovery and human session verification run
  before protected work. A shared session owns the query client, open API
  streams and private device preferences. Losing or switching identity
  disposes that scope. `DEVICE_PREFERENCES` remain.
  See [shared access transport](api/access.md#shared-access-transport).
- Desktop: the shell serves the desktop host build on `mygo://localhost` and
  forwards `/api` to the server's Unix socket (ADR 0001, bridge B), so the
  transport is the browser's. It ensures the per-user service first
  ([desktop.md](desktop.md)).
- Server side: one `stage serve` process serves every listener (TCP and/or
  Unix sockets) with one store and runtime, owns its data dir through a lock,
  and applies the request origin policy to `/api` and `/mcp`. Access mode
  belongs to the installation, covering every project, worker and harness.
  In shared mode the server admits human, agent and machine credentials
  through one transport policy. Internal automation and the private OS
  owner control path have separate principals
  ([runtime.md](runtime.md)). On a desktop machine an OS per-user service
  (systemd `--user`, launchd) supervises it (`stage service`,
  [service.md](service.md)).
- Storage: every package reaches the database through `db.Store`; below it,
  ports and one adapter per engine (SQLite by default, Postgres selected by
  `STAGE_DATABASE_URL` in Docker builds). One server owns one database on
  either engine ([storage.md](storage.md),
  [ADR 0003](adr/0003-storage-adapters.md)).

## Builds and legacy paths

- `mise run build`: frozen install filtered to `@stage/web...`, `pnpm --filter @stage/web build`,
  copy `apps/web/dist` into `server/internal/webui/dist`, `go build`.
- `apps/web/dist` is a fixed path: `mise run build`, `scripts/release.sh`, the
  `Dockerfile` (`COPY --from=web /src/apps/web/dist/`), and the fixture e2e
  (`desktop/fixture/e2e`, `../../../apps/web/dist`) read it. Moving it breaks all four.
- The `Dockerfile` (used by the compose stack) copies the root workspace
  manifests and lockfile, `packages/app/` and `apps/web/`, and `desktop/app/ui/package.json`
  (manifest only), then runs a frozen install filtered to `@stage/web...`. A
  workspace package the browser host does not depend on (`apps/website`) needs
  no `COPY` and stays in `.dockerignore`.
- Product builds (`mise run build`, `scripts/release.sh`, the `Dockerfile`,
  `desktop:e2e`) install only product packages with `--filter`; website output
  (`apps/website/dist`) never reaches `server/internal/webui/dist` or a release asset.
- `desktop/app/dist` is the desktop UI build (`pnpm --filter @stage/desktop build`), embedded by the desktop app; it keeps a tracked `.gitkeep`.
- The theme key `stage-theme` is read before first paint in
  `web/index.html` and `desktop/app/ui/public/theme.js`; keep both in step with `app/src/lib/theme.ts`.
- The startup skeleton in `index.html` is built, not written: `packages/app/boot/plugin.ts` (both hosts' Vite configs)
  renders `BootScreen`'s frames, so they are the real layout and pages, and puts them with `boot/start.ts` at the
  `<!--stage-boot-->` marker. The script fills `#root` from `DEVICE_PREFERENCES` before the app loads, and React
  replaces it with the same frame. The desktop build loads it as `boot.js` (no inline scripts there). Vite's dev server
  serves the page without it. Anything `BootScreen` renders must render without a DOM.

`internal/engine` composes the execution services on the main server. `coordinator` owns launch, handoff and applying observations to tasks. `observe` plans watches and ingests observations. Both products use `sampling` to poll and subscribe beside adapters. Workers queue samples in `observe/outbox` and send them to the server. `discovery` owns the workspace reader and full sync. `machine.Connections` resolves adapters and their roles for local and worker connections. The server adapts storage to harness setup in `machine/storeports`, so workers can reuse the same connectors without a storage dependency. The `workevent` package owns shared task and session transition events, and `notify` delivers them. Retired and legacy-only database columns were dropped in #417 (migrations 0027 and 0028). A historical row keeps its meaning through its session identity or `execution_config`, with its original journal text and accepted snapshot evidence. The list is in [storage.md](storage.md#legacy-columns-and-compatibility-triggers).

The agent interface is built from capabilities ([ADR 0049](adr/0049-capability-modules.md), [reference](reference/README.md)): top-level nouns that own their operations, CLI subcommand, MCP tools, REST contract and page. `internal/capability` holds the declaration and what they share (API client and caller, MCP registration, flags, output), `internal/capabilities/<name>` one package each, and `internal/capabilities` lists them for the server, the CLI and the worker. They call the REST API, hold no policy or state and never import each other. `internal/agenttools` assembles the MCP server from that list, with its profiles, the guide and setup.

Stage owns task acceptance separately from observed execution. Both storage engines persist immutable accepted evidence and idempotent acceptance requests. A launch claim atomically checks current acceptance and pins its inputs. The release runner consumes these claims, and handoff reads only Stage snapshots. See [task acceptance](api/completion.md#user-acceptance-api-v4).

## Users

Stage users are people. One installation owns a shared namespace of machines,
harness connections and sessions ([ADR 0002](adr/0002-machines-and-workers.md#6-identity)).
Migration 0017 seeds `users` with ID 1 (`db.DefaultUser`) and adds
`identities(user_id, provider, subject)`, unique by `(provider, subject)`.
Migration 0040 adds the durable access mode, installation ID, account and local
credential fields, sessions and grants specified in [ADR 0009](adr/0009-shared-access.md).
[ADR 0033](adr/0033-teams-v1.md) (Teams v1) refines it: isolated teams with
explicit memberships, Team or Private work and owned, shared machines. Every
shared server runs it since the cutover (#911); `serve.Run` is the only
startup path.

Personal startup uses the implicit user 1 and existing listener defaults,
and runs the same request path on an implicit default team (user 1 its
admin); the app shows no team UI there. Shared opt-in is sticky. A
successful setup claim attaches the first admin's credentials to user 1 in
place and makes them instance admin and default team admin. Shared startup
gates requests and pauses work-producing runners until claim.

`GET /api/me` reports the acting user. Projects, tasks, trees, journal entries,
schedules, notes and machines expose their durable `created_by_user_id` as `createdBy`.
Authenticated writes with a known person set `db.WithUser`. Operations with no
known person still use the legacy creator default. The request principal
controls authorization independently of `db.ActingUser`. Scheduled tasks and
their initial notes keep the schedule creator on cron and Run now. Work events
carry actor and cause in the transaction that recorded them.
Teams v1 keeps actor separate from authorization: team scope comes from the
selected team and the work's own team, never from attribution
([ADR 0033](adr/0033-teams-v1.md#authorization-context)). Its pure policy
lives in `server/internal/principal/teams.go`
([policy](adr/0033-teams-v1.md#policy-889)).
[Work attribution](api/access.md#work-attribution) · [Journal events](storage.md#journal-events)

Migration 0021 adds `source_machine_id` on projects, tasks, trees, journal
entries and schedules. The worker gateway sets the forwarding machine from its
token through `db.WithMachine`. `db.ActingMachine(ctx)` supplies it for writes,
and the API exposes it as `sourceMachineId`. Project import and schedule
spawns keep their existing ownership fields. Machine tokens identify machines.
The shared-access actor contract records people, agents, machines and automation
independently of these provenance fields. Existing creator IDs and historical
evidence carry forward. See [agent gateway](runtime.md#agent-gateway) and
[ADR 0009 actor policy](adr/0009-shared-access.md#principals-and-endpoint-policy).

## Project and session identity

Stage project IDs and metadata are independent of harness data. Migration 0008
adds harness connection slots, versioned workspace bindings, scoped session
identities and immutable launch destinations. Existing IDs, journal bytes,
accepted snapshot JSON and T3 credentials survive. The legacy columns were
migration data only; migration 0028 dropped them per
[storage.md](storage.md#legacy-columns-and-compatibility-triggers).

A harness connection is one harness instance: a Codex home (identity: the home directory its daemon serves; Codex is hosted, [ADR 0006](adr/0006-codex-app-server-harness.md)), an OpenCode service (identity: its verified address, plus continuity proof that it serves the connection's stored workspaces and sessions) or a T3 environment (identity: its environment id). Migration 0012 stamps existing connections in place, so single-instance data keeps its IDs. Migration 0015 adds machines: every connection belongs to one (`machine_id`; the local machine, or a remote machine served by a thin worker, per [ADR 0002](adr/0002-machines-and-workers.md)), harness kinds are free text validated by the server's harness registry ([execution.md](execution.md#modules-and-the-registry)), and the active and identity indexes are per machine. At most one connection per harness kind is active on a machine, and every "active connection of a kind" lookup names its machine (`db.Store.ActiveID(machine, kind)`, `SwitchInstance(ctx, machine, ...)`; a retired connection revives only on its own machine). Harness setup is per machine too: migration 0018 keys `t3_connection` (T3 token, URL, sync bookkeeping) and `opencode_settings` by `machine_id`, moving the former single rows to machine 1 in place; setup code uses `db.Store.OnMachine(id)` and `harness.Connectors` holds one connector per machine and kind. A remote machine's setup runs on its worker and its harness credentials stay in the worker's `credentials.json`; its `t3_connection` and `opencode_settings` rows hold only the non-secret record ([execution.md](execution.md#remote-machines)). Each machine hosts one adapter per active connection (`machine.Local.Install` moves it when the instance changes; a remote machine's adapters are proxies over its worker channel that the worker answers with its own adapters, [execution.md](execution.md#remote-machines); [execution.md](execution.md#the-machine-seam)) and runs one release and one schedule runner per active connection. Replacing an instance retires its connection: tasks, sessions and bindings stay on it as history, never polled, linked or launched on, and Stage refuses new work there (409 `connection_retired`). Backlog tasks and schedules keep their saved destination. Edit them to select an exact workspace on a replacement connection. Project groups organize workspaces through evidence and explicit membership edits. The same instance again revives its connection; Remove connection clears a retired connection's identity (or deletes it when unreferenced). `db/connections.go` owns these rules (`SwitchInstance`, `ForgetConnection`). Migration 0020 adds remote machines: a one-time pairing code (10 minutes, single use) is redeemed for a new machine and its machine token, the worker's credential on `/api/worker/*` only; both are stored as SHA-256 and compared in constant time (`db/machineauth.go`; [api/machines.md](api/machines.md#machines), [runtime.md](runtime.md#worker-routes)). Removing a remote machine revokes its token, retires its active connections under the replaced-instance rules (deleting unreferenced ones) and hides its row, which history keeps for its label; machine 1 cannot be removed.

### Workspace inventory and project groups

Each active connection refreshes inventory on startup, every five minutes
and on Sync now. Failed inventories keep the last good snapshot and task
polling continues. `machine.Ops.Inventory` reads Git metadata on the
attested file host, in process or on its worker. Network services may
supply repository origin and subpath themselves.

Discovery organizes new catalog rows by strong evidence. Stage keeps
explicit membership edits, old project IDs and aliases. Identity writes
serialize across connections on both storage engines. Membership only
organizes the catalog and existing history. [Workspace discovery and grouping](discovery.md)

Tasks and schedules store an exact connection and workspace for future
launches. Launch claims freeze the verified destination and intent
atomically with the attempt. Unknown outcomes keep the same destination
and request ID on retry. Connection-scoped session IDs own task lookup,
provenance, notification groups and accepted evidence.

There is no default harness ([ADR 0007](adr/0007-harness-boundary.md) decision 12): no connection is seeded (migration 0032 removes the never-configured seed), nothing outside a harness's adapter and setup branches on its kind (`harness/boundary_test.go`), and a bare session id names no connection (migration 0027 backfilled stored bare IDs onto the then-active T3 connection, and 0028 dropped the legacy-id triggers). The engine runs independent observation loops for each configured connection. Release and scheduling workers also isolate their launches by connection.
