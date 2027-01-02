# Machines

Part of the [REST API reference](../api.md): read its conventions, enums and shared shapes too. Its section index finds a section named in quotes.

Administration and what the Machines page shows. What agents and the CLI read, the [`Machine` shape](../reference/machine.md#wire-shapes), [load](../reference/machine.md#load) and [capacity](../reference/machine.md#capacity), is in [machine](../reference/machine.md).

A machine runs harnesses ([ADR 0002](../adr/0002-machines-and-workers.md)). Machine 1 is the local machine, inside this server's process; its default label names where the server runs (the hostname, or the `STAGE_PUBLIC_URL` host in a container, else `Stage server`; [runtime.md](../runtime.md#machine-profile-and-hosted-harnesses)), set once and kept across renames. A remote machine runs `stage worker` and is added by pairing, or unattended with an [enrollment key](#enrollment-keys). A machine keeps its id across leave and join ([ADR 0032](../adr/0032-machine-identity.md), [ADR 0034](../adr/0034-unattended-workers.md)): a join from a removed machine's host, or a code that re-pairs it, brings that machine back. Hierarchy: user, machines, harness connections, sessions.

Statuses are computed when read and when a worker becomes ready; nothing polls. Dev commits compare through GitHub's compare API (anonymous, cached per commit pair; `GH_TOKEN`/`GITHUB_TOKEN` when set). Under `auto`, a `behind`, updatable worker is sent its target when it becomes ready or its policy changes, never backward ([ADR 0015](../adr/0015-worker-updates.md)). A failure that may pass by itself is tried again with `retry`, a blocker is tried again once the worker reports it gone, and a version that did not start is not tried again. When only the user can help, the machine's owner gets one `update_blocked` notification per target ([ADR 0045](../adr/0045-worker-update-recovery.md)).

Legacy workers with `build.mode` set to `desktop` or `headless` remain online but report `build.updatable: false` and `update.status: "unsupported"`. The reason explains how to [move the installation to Stage Worker](../install.md#move-an-existing-worker). Manual updates return 409 `update_unavailable`.

## Machine load
The readings behind a machine's [load](../reference/machine.md#load), for its page.

## `GET /api/machines/{id}/load`
200 `{ "points": [{ "at": "…", "cpuPercent": 61.2, "memoryPercent": 96.8, "cpuLevel": "ok", "memoryLevel": "overloaded" }] }`: the last hour, oldest first, a percent `null` when that sample lacked it. Kept in memory, so a server restart starts over. 403 `resource_forbidden` for someone who reaches the machine only through a connection. 404 unknown or removed.

## `GET /api/machines/{id}/load/history?from=&step=`
200, load grouped into equal steps from `from` until now, oldest first, steps without readings included:

```jsonc
{
  "step": 30,                    // minutes
  "buckets": [
    { "at": "…",                 // the step's start
      "cpuPercent": 61.2, "cpuPeak": 98,       // average and highest reading; null without readings
      "memoryPercent": 38.5, "memoryPeak": 41,
      "runs": 3 }                // the most tasks that ran there at once, of those the caller sees; not those waiting for input
  ]
}
```

`from` (ISO, cut to the minute; default 24 hours ago) and `step` (minutes, default 30) set where steps fall, so a client lines them up with its own clock. At most 500 steps, and `from` in the past, else 400. Load is kept 7 days and outlives restarts. 403 and 404 as above.

## Sessions started outside Stage
### `GET /api/machines/{id}/sessions`
200, the machine's active harness sessions that no task owns, latest update first per connection ([ADR 0044](../adr/0044-machines-pages.md)):

```jsonc
{
  "sessions": [
    { "connectionId": 2, "id": "ses_…",
      "title": "Explore cache invalidation",   // "" when the harness has none
      "needsInput": false,                     // it waits for its user, where the harness's list says so
      "directory": "/home/user/app",           // its folder, or its project's; "" when unknown
      "links": { "web": "https://…" },         // as a task's
      "createdAt": "…", "updatedAt": "…" }
  ],
  "sources": [                                 // one per active connection of the machine
    { "connectionId": 2, "available": true, "truncated": true },   // truncated: more are active than listed (200 at most)
    { "connectionId": 3, "available": false, "reason": "Codex does not report sessions started outside Stage." }
  ],
  "checkedAt": "…"
}
```

Read from the harnesses on each request (`sessionList`, [capabilities](../reference/harness.md#models-and-launch-options)) and never stored. A connection that fails or cannot list is a source with a `reason`; the others still answer. People only: 403 for agents. On a shared server only the machine's owner, else 403 `resource_forbidden`. 404 unknown or removed.

## `GET /api/machines/removed`
200 `{ "machines": [{ "id": 2, "label": "work laptop", "os": "macos", "lastSeenAt": "…", "removedAt": "…" }] }`: removed remote machines a pairing code can re-pair, most recently removed first (`os` `""` when unknown). Refused through a worker's agent gateway like other human routes.

## `PATCH /api/machines/{id}`
Owner only. Send one of six strict request bodies.

- `{ "color": "auto"|"berry"|"coral"|"copper"|"amber"|"lime"|"fern"|"mint"|"lagoon"|"sky"|"denim"|"violet"|"orchid" }` sets the preset for everyone who sees the machine. `"auto"` clears the override and restores the machine's original automatic preset. Send `color` alone.
- `{ "icon": "auto"|"macos"|"arch"|"debian"|"ubuntu"|"windows"|"laptop"|"desktop"|"server" }` sets the icon for everyone who sees the machine. `"auto"` clears the override and shows the detected one. Send `icon` alone.
- `{ "formFactor": "auto"|"laptop"|"desktop"|"server" }` sets the same icon from its form factors only, for older clients. Send `formFactor` alone.
- `{ "label"?: string, "updatePolicy"?: "off"|"notify"|"auto" }` requires at least one field. Stage trims `label` and requires 1 to 100 characters. A changed policy applies at once and `auto` may send an update. Machine 1 rejects `updatePolicy` with 409 `local_machine` (the server updates only when someone runs it).
- `{ "runLimit": number|null }` (1 to 1000) sets how many runs hold back Auto starts there; `null` is no limit. Waiting Auto tasks are tried at once. Send `runLimit` alone.
- `{ "elevated": "ask"|"off" }` sets whether [commands](../reference/exec.md) can be requested there (default `ask`). `off` leaves a running one alone. Send `elevated` alone.

200 `Machine`. 400 invalid or mixed color, icon, form factor, run limit or elevated request. 403 `resource_forbidden` for a grantee. 404 unknown or removed.

## `DELETE /api/machines/{id}`
Remove a remote machine. 204. Its token hashes are deleted, so its worker gets 401 on its next request. Its active connections retire as history under the rules of a replaced instance ([architecture.md](../architecture.md#project-and-session-identity)): a connection something references (a binding, a session, a task or a schedule) keeps its tasks, sessions and bindings, never polled or launched on (409 `connection_retired`), and can be forgotten (`DELETE /api/connections/{id}`); an unreferenced one is deleted. Unlaunched tasks and schedules stay on the retired connection until moved. The row is kept, hidden, so history keeps its label; a later join from its host, or a re-pairing code, restores it ([pairings](#post-apimachinespairings)). 409 `local_machine` for machine 1. 404 unknown or already removed.

## `POST /api/machines/{id}/ping`
A round trip through the machine's worker channel. 200 `{ "machineId": 2, "latencyMs": 3, "version": "v1.5.0" }` (`version`: the build the worker reports). Machine 1 answers at once (`latencyMs` 0, the server's version). 409 `machine_offline` without a live channel, `machine_setup_starting` before ready, or `operation_unavailable` when the worker omits ping; 504 `lost_reply` when no reply came within 10s (the channel dropped or the worker did not answer); 502 with the worker's error `code` when it answered with an error. 404 unknown or removed.

## `POST /api/machines/{id}/update`
Body (strict) `{ "to"?: string, "check"?: bool }`. Asks a remote machine's worker to update itself (`worker.update`, [runtime.md](../runtime.md#worker-updates)), regardless of policy. `to` defaults to the machine's `update.target`; otherwise a stable worker takes a published stable release (`X.Y.Z`) and a dev worker a full commit of `main`, either possibly older than what it runs. `check` runs `mise run check` before a dev build. 202 `{ "target": string }` once the worker started the update; `update.last` reads `running` from then on, and its outcome arrives there. 400 a malformed target, a commit not on `main` or an unpublished release; 409 `local_machine`, `machine_offline`, `machine_setup_starting`, `update_unavailable` (the worker looked again and still cannot update itself, or does not report its build; the message says why), `update_running`, `update_target_unknown` (no target and none known), `github_unavailable`, `operation_unavailable`; 504 `lost_reply` (unknown outcome); 404 unknown or removed. Refused through a worker's agent gateway.

## `POST /api/machines/{id}/skill`
Body (strict) `{ "action": "install"|"remove" }`. Installs the Stage skill for the machine's agents, or removes it and keeps it away ([ADR 0047](../adr/0047-agent-skill.md)). Both keep an edited copy beside it as `SKILL.md.edited`. 200 `{ "skill": … }`, the new [`skill`](../reference/machine.md#wire-shapes), which says `failed` when a folder could not be written. On a remote machine the worker does it (`worker.skill`). Human route, the owner's only.

Errors: 400 another action; 404 unknown machine; 409 `skill_unmanaged` (that Stage was not installed by its installer), `machine_offline`, `machine_setup_starting`, `operation_unavailable` (an older worker: update it first); 504 `lost_reply`.

## `GET /api/machines/{id}/packages`
What a person can install on the machine, and the state of each package there now ([ADR 0051](../adr/0051-machine-packages.md)): the harness CLIs and the GitHub CLI, always in the same order. The machine checks when asked, which takes a second or two and at most about 35. On a remote machine the worker does it (`worker.packages`).

Human route, for whoever may use the machine: its owner and people with a grant on it, as for [commands](../reference/exec.md). Agents get 403 `principal_forbidden`. `Cache-Control: private, no-store`.

```jsonc
// 200
{ "packages": [
  {
    "id": "codex",
    "name": "Codex",
    "maker": "OpenAI",
    "kind": "codex",             // the harness it brings; "": none
    "note": "Installs for this user only, no root. …",
    "state": "signed_out",       // missing | stopped | signed_out | ready | unknown
    "problem": "",               // why the state is unknown: found, but the check failed
    "path": "/home/user/.local/bin/codex",  // "" while missing
    "version": "0.180.0",        // "" while missing or not read
    "steps": {
      "install": { "command": "curl -fsSL https://chatgpt.com/codex/install.sh | CODEX_NON_INTERACTIVE=1 sh" },
      "update": { "command": "curl -fsSL …" },  // null while missing, and for a copy its install step did not make
      "start": null,             // { "command": … } when it has a service
      "signIn": {                // null: not from Stage
        "command": "/home/user/.local/bin/codex login --device-auth",
        "how": "device",         // device: enter the printed code on host | paste: paste a code from host into the command
        "host": "auth.openai.com",
        "code": "\\b[A-Z0-9]{4}-[A-Z0-9]{5}\\b"  // matches the code in the output; "" for paste
      }
    }
  }
] }
```
- `state` names the next step: `missing` install, `stopped` start, `signed_out` sign in, `ready` none. A package with both a service and a sign-in reads `stopped` first.
- `start` and `signIn` are there while the package is `missing`, with `command` `""`: they name the binary by its full path.
- To run a step, send its `command` to [`POST /api/machines/{id}/elevated`](../reference/exec.md#wire-shapes) with `root` false, then read the packages again. The state says whether it worked; the command's exit code does not.

Errors: 404 unknown machine, or one you may not use; 409 `machine_offline`, `machine_setup_starting`, `operation_unavailable` (an older worker: update it first); 504 `lost_reply`.

## `POST /api/machines/pairings`
Create a one-time pairing code that adds a machine, or re-pairs a removed one. Body (strict, may be empty) `{ "label"?: string, "machineId"?: number }` (`label`: the new machine's name, default the name the worker suggests, else `Machine <id>`; for a re-pair it renames the machine, default its label). `machineId` names a removed machine (`GET /api/machines/removed`): the join restores it with its id, tasks, schedules and retired connections, whatever host joins. 201, `Cache-Control: no-store`:
```json
{
  "id": 12,                      // names the code in GET/DELETE /api/machines/pairings/{id}
  "code": "stage_pc_12_kq3...",
  "label": "desk",
  "expiresAt": "2026-11-22T10:10:00Z",
  "link": "https://stage.example.com/join#stage_pc_12_kq3...",
  "command": "stage worker join https://stage.example.com/join#stage_pc_12_kq3...",
  "cli": "stage",
  "install": "curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install-worker.sh | sh -s -- --version 1.4.0"
}
```
- `cli` is this server's identity (`stage`, or `stage-dev` for Stage Dev): the CLI name a worker installed with `install` has. `command` is `<cli> worker join <link>`.
- `install` installs [Stage Worker](../install.md#join-a-worker) pinned to this server's build. Stable servers return `install-worker.sh … --version X.Y.Z`, dev servers return `install-dev.sh … --worker <commit>`. An unstamped version or modified tree returns `""`.
- The code works once, for 10 minutes. Only its SHA-256 is stored; this response is the only place it appears. The creating user (`GET /api/me`) becomes the machine's `createdBy`.
- `link` is `STAGE_PUBLIC_URL` + `/join#` + code: the server address and the code in one value. The code is in the fragment, which browsers and HTTP clients never send, so it stays out of proxy logs.
- 409 `public_url_required` when `STAGE_PUBLIC_URL` is unset: a worker needs an address it can reach. No code is created.
- `machineId`: 409 `machine_active` when that machine is still joined (remove it first), 409 `local_machine` for machine 1, 404 unknown.
- Like every route outside `/api/worker/*`, this sits behind the deployment's authenticating proxy.

## `GET /api/machines/pairings/{id}`
Where a pairing code stands, so Settings can show when its worker joins. 200 (never the code):
```jsonc
{ "id": 12, "state": "waiting", "expiresAt": "2026-11-22T10:10:00Z", "machineId": null }
// state: waiting (redeemable) | joined (machineId: the machine it added or restored) | expired
```
404 unknown, revoked, or pruned (codes used or expired over a day ago are deleted when the next code is created).

## `DELETE /api/machines/pairings/{id}`
Revoke a code that was not redeemed: it can no longer add a machine. 204. 404 unknown or already revoked. 409 `pairing_redeemed` when it already added a machine (remove the machine instead). Settings revokes a waiting code when its Add machine drawer closes.

## Enrollment keys

A reusable key that joins unattended workers: an init script or a container's start command runs `stage worker join <url> --key-file F` on every boot ([ADR 0034](../adr/0034-unattended-workers.md)). Machines > Enrollment keys and `stage machine key add|ls|rm` manage them. Like every route outside `/api/worker/*`, these sit behind the deployment's authenticating proxy, and a machine token never reaches them through the agent gateway.

```jsonc
// EnrollmentKey
{
  "id": 4,
  "label": "build fleet",
  "createdBy": 1,                // the user who created it; machines it adds are created by them
  "createdAt": "2026-12-13T10:00:00Z",
  "expiresAt": "2027-12-13T10:00:00Z",  // null: never expires
  "maxUses": 10,                 // machines it may add; null: no limit
  "uses": 3,                     // machines it added (restoring or rotating one it knows is free)
  "updatePolicy": "off",         // update policy of the machines it adds; "": the default (auto)
  "lastUsedAt": "2026-12-13T11:00:00Z",  // null: never used
  "expired": false               // past expiresAt: it joins no machine
}
```

### `GET /api/machines/enrollment-keys`
200 `{ "keys": [EnrollmentKey] }`, newest first. Never the key itself.

### `POST /api/machines/enrollment-keys`
Body (strict, may be empty) `{ "label"?: string, "expiresAt"?: RFC 3339, "maxUses"?: number, "updatePolicy"?: "off"|"notify"|"auto" }` (`label`: trimmed, at most 100 characters; `expiresAt`: in the future; `maxUses`: at least 1). 201, `Cache-Control: no-store`: `EnrollmentKey` plus
```json
{
  "key": "stage_ek_4_m2q...",
  "url": "https://stage.example.com",
  "command": "stage worker join https://stage.example.com --key-file /run/secrets/stage-enrollment-key",
  "cli": "stage",
  "install": "curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install-worker.sh | sh -s -- --version 1.4.0"
}
```
- `key` (`stage_ek_<id>_<secret>`, 256 random bits) appears only here; only its SHA-256 is stored. `url` is `STAGE_PUBLIC_URL`; `command` is `<cli> worker join <url> --key-file <file>`; `cli` and `install` as for [pairing codes](#post-apimachinespairings).
- 400 invalid field. 409 `public_url_required` when `STAGE_PUBLIC_URL` is unset (no key is created).

### `DELETE /api/machines/enrollment-keys/{id}`
Revoke a key: it joins no more machines. Machines it joined keep their own tokens. 204. 404 unknown or already revoked.
