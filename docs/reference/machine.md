# Machine

One page per [capability](README.md). Shared REST conventions are in [api.md](../api.md).

A machine runs harnesses ([ADR 0002](../adr/0002-machines-and-workers.md)). Machine 1 is the local machine, inside this server's process. A remote machine runs `stage worker`.

## When to use it

- Plan tasks or a tree across machines, or start a batch: `machine capacity`, before each batch.
- See which machines are on, what they run and how loaded they are: `machine list`.

Not for your own machine's state (your shell has it), or for picking a machine for one task: leave the destination to the user, or set the task to Auto ([execution](../execution.md#auto-machine)).

## What it owns

Each machine's record, presence, load and run limit. It does not own the sessions there: a harness does.

Adding, renaming, updating and removing a machine is a person's: [machine administration](../api/machines.md), in `stage machine` on the server and on the Machines page.

## Who may call it

Every person and agent that may see the machine: on a server with teams, its [sharing](../api/teams.md#machine-and-connection-sharing) decides. No operation is in the runner profile.

## Where it runs

On the server. The CLI and MCP send REST requests from any machine, a worker's through its [agent gateway](../runtime.md#agent-gateway). Administration refuses there.

## Operations

| CLI | MCP | REST | Effect | Runner |
| --- | --- | --- | --- | --- |
| `stage machine list` (`ls`, or no verb) | `machine_list` | `GET /api/machines` | read | no |
| `stage machine show ID` (`get`) | `machine_show` | `GET /api/machines/:id` | read | no |
| `stage machine capacity` | `machine_capacity` | `GET /api/capacity` | read | no |

CLI only: `machine list --removed` lists the machines a person can [add again](../api/machines.md#get-apimachinesremoved), and refuses through a worker. `stage capacity` is `stage machine capacity`.

MCP inputs: `stage tools NAME`. `machine_list` returns `{machines}`; `machine list --json` prints the array itself. Both leave out what only the app shows: color, icon, `cli` and `skill`.

Former tool names `list_machines`, `get_machine` and `get_capacity` still work, unlisted, for one minor release.

## Wire shapes

```jsonc
// Machine
{
  "id": 2,
  "label": "work laptop",
  "color": "berry",              // effective preset (PATCH below lists them)
  "colorOverride": "berry",      // owner-selected preset, omitted for automatic color
  "icon": "arch",                // macos | arch | debian | ubuntu | windows | laptop | desktop | server: the owner's choice, else its OS when it has an icon, else its form factor; null unknown
  "iconOverride": "arch",        // owner's choice, omitted for automatic
  "formFactor": "laptop",        // laptop | desktop | server: the owner's choice, else the one the machine detected (local: at server start; remote: in its ready snapshot); null unknown (an older worker)
  "formFactorOverride": "laptop", // iconOverride when it is a form factor, else omitted
  "kind": "remote",              // local (id 1) | remote
  "online": false,               // local: always true; remote: live, ready worker channel
  "status": "offline",           // online | offline | negotiating | needs_update
  // statusReason, when present, explains negotiation or identifies which side to update
  "lastSeenAt": "2026-11-22T10:00:00Z",  // null for the local machine; remote: last worker contact (join, channel connect and disconnect, at most once a minute while connected)
  "version": "v1.5.0",           // the build it runs: the server's for local; null when unknown
  "os": "macos",                 // macos | linux | other, as the machine reports it (local: at server start; remote: in its ready snapshot); null unknown (an older worker)
  "distro": null,                // a Linux machine's os-release ID ("arch", "fedora"), reported like os; null unknown, not Linux or in a container
  "cli": "stage",                // the Stage CLI on its PATH: the server's own (local); the name its worker last reported (Stage-Worker-CLI); else inferred from version (stage-dev for a dev build, stage otherwise; the server's identity when no version)
  "cliInferred": false,          // true: cli is that guess (its worker never reported one); Settings says so beside the commands it names
  "createdBy": 1,                // the user who created its pairing code
  "createdAt": "2026-11-22T10:00:00Z",
  "connections": [{ "id": 7, "harness": "t3", "label": "env a" }],  // its active harness connections
  // the build it runs: the server's own for local (mode "", updatable false);
  // what a connected worker reports in ready; null while offline or for a worker that does not report it
  "build": { "identity": "stage-dev", "version": "0.0.0-dev.g1a2b3c4d5e6f", "commit": "<40 hex>", "channel": "dev",  // stable | dev
             "mode": "worker", "updatable": true },   // earlier workers can report headless or desktop
  // worker updates (ADR 0015, ADR 0045); null for the local machine
  "update": {
    "policy": "auto",            // off | notify | auto (default for a new machine)
    "status": "behind",          // up_to_date | behind | ahead | diverged | unsupported | unknown (offline, GitHub unreachable, unstamped main)
    "target": "<40 hex>",        // what it should run: main's commit (dev); main's version, or under a dev main the newest release main's commit contains (stable); null unknown
    "reason": "",                // why, for unsupported, unknown, ahead and diverged
    "last": null,                // the worker's latest run: {target, channel, state: running|succeeded|failed|rolled_back, check, startedAt, finishedAt, exit, message, fix, logTail}
    // what keeps a behind worker from its target; absent when nothing is known.
    // command: run it on that machine, fix leads into it. log: true: only last.logTail explains it
    "problem": { "summary": "not enough disk space", "message": "90 MiB are free on this machine's disk and an update needs 128 MiB.", "fix": "Free some disk space" },
    // Stage's next own try, counting the first one; absent beside problem: the user has to act
    "retry": { "at": "2026-12-31T10:05:00Z", "attempt": 2, "attempts": 6 }
  },
  // the Stage skill of its agents (ADR 0047); null while offline and when its Stage was not installed by its installer.
  // status, the worst of places: failed | edited | current | removed | none (no agents there) | worker_outdated (it has no worker.skill)
  "skill": {
    "status": "failed",
    "places": [{ "dir": "~/.claude/skills/stage", "agents": ["claude"], "status": "failed",   // agents: harness kinds found there, [] only others
                 "problem": { "summary": "no permission to write", "message": "Your user doesn't own ~/.claude/skills. Take it back with:", "command": "sudo chown …" } }]
  },
  "load": { "level": "ok", … },  // how loaded it is ("Machine load")
  "runLimit": null,              // runs that hold back Auto starts there ("Capacity"); null no limit; its owner's reads only
  "busy": null                   // why it is busy, at its run limit or by its load ("5 of 5 runs", "memory low, 1.2 GB free"); null not busy; "busy" alone for anyone but its owner
}
```

- `GET /api/machines` → 200 `{ "machines": [Machine] }`, machines not removed, by id (local first).
- `GET /api/machines/:id` → 200 `Machine`.

### Load

Whether a machine has room for work ([ADR 0038](../adr/0038-machine-load.md)): sampled every 15 seconds and judged by this server.

```jsonc
// Machine.load
{
  "level": "overloaded",         // ok (room) | busy (full, keeping up) | overloaded | unknown (never treat as room)
  "unknownReason": "offline",    // only with unknown: offline | collecting (under a minute of readings) | unsupported (an older worker, or not Linux or macOS)
  "reasons": [                   // every resource above ok, worst first
    { "resource": "memory", "level": "overloaded", "message": "memory low, 1.2 GB free", "since": "…" }  // cpu | memory | disk
  ],
  "sampledAt": "…",              // this and the readings are omitted without a current one
  "cpu": { "usedPercent": 61, "cores": 14, "loadPerCore": 0.8, "stallPercent": 0 },
  "memory": { "totalBytes": 0, "availableBytes": 0, "limited": true, "stallPercent": 0, "pressure": "normal" },
  "disk": { "totalBytes": 0, "freeBytes": 0 },  // the fullest of the filesystems that hold its home and Stage's data
  "activeRuns": 3                // runs that hold the machine; its owner's reads only
}
```

`stallPercent` is the share of time all work waited (Linux), `limited` says a container limit sets the total, `pressure` is macOS's (`normal`, `warn`, `critical`); each is omitted where the system has none.

### Capacity

What each machine can take now ([ADR 0040](../adr/0040-auto-machine.md)), for planning work across machines. A machine is **busy** at its run limit or at load level `busy` or `overloaded`. Busy holds back only Stage's own starts of Auto tasks ([execution](../execution.md#auto-machine)); any other start goes ahead.

`GET /api/capacity?projectId=ID`: with a project, only where it can run. MCP and the CLI take its id or title (`project`, `--project`).

```jsonc
{
  "project": { "id": 7, "title": "stage" },  // with projectId
  "waiting": 1,                  // Auto tasks waiting for a machine that is not busy; omitted on a shared server
  "machines": [{
    "id": 2, "label": "studio", "os": "linux", "distro": "arch",
    "here": true,                // the machine the request came from
    "online": true,
    "usable": true,              // online, a harness set up and, with projectId, a workspace of it
    "unusable": "",              // why not: "offline", "no workspace of stage", "no harness set up"; omitted when usable
    "busy": true, "busyReason": "5 of 5 runs",
    "load": "ok",
    "runs": 5, "runLimit": 5,    // runLimit omitted without one; both omitted on someone else's machine
    "harnesses": [{ "connectionId": 4, "harness": "t3", "name": "T3 Code",
      "workspaces": [{ "workspaceId": "ws_…", "path": "/home/me/stage" }] }],  // with projectId: destinations to create tasks on
    "projects": [{ "id": 7, "title": "stage" }]  // without projectId: projects with a workspace there
  }]
}
```

Only machines and connections the caller can see. 400 a bad `projectId`. 404 unknown project.

## States

`status` is `online`, `offline`, `negotiating` or `needs_update`. `statusReason` explains the last two.

## Errors

| Status | When |
| --- | --- |
| 400 | a bad `projectId` |
| 404 | no such machine or project, or a removed machine |

## Limits

Load and presence are what the server last heard. A full machine still takes any start but Auto's.

## Composes with

- **Task and schedule**: a capacity `workspaces` entry with its `connectionId` is a destination. `autoMachine` leaves the choice to Stage.
- **Tree**: `tree_target` moves a tree's unstarted tasks to a machine.
- **Harness**: `harness list` and `harness status` take a machine's id.
- **Context**: `context_show` names the other machines that can run your project.

An agent can use machines alone: no other capability is needed.
