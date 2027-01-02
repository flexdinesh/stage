# Shared instructions

One text per person for all their coding agents, kept in the agents' files on the machines they turned it on for ([ADR 0052](../adr/0052-shared-instructions.md), [files](../install.md#shared-instructions)). Conventions: [../api.md](../api.md).

People only: an agent gets 403 `principal_forbidden` on every route, and there is no CLI command or MCP tool. Every answer is `Cache-Control: private, no-store`. The machine routes are its owner's: 403 `resource_forbidden` for anyone else who sees it, 404 for the rest.

## `GET /api/instructions`
200 `{ "text": "…", "revision": 3, "updatedAt": "…", "machines": [] }`: the caller's own text, and a [`MachineInstructions`](#machineinstructions) for each of their machines that has it on. Before the first save `text` is `""`, `revision` 0 and `updatedAt` null. On a shared server this is per account, whatever team is selected.

## `PUT /api/instructions`
Body (strict) `{ "text": string, "revision": number }`, both required. `revision` is the one you read (0: none yet). Line ends become `\n` and white space at the end goes. The same text counts no revision.

200 as above, `machines` after they answered. The save stands whatever they answer, and a machine that missed it catches up. Each gets up to 15 s.

Errors: 400 not UTF-8, or over 64 KiB; 409 `instructions_changed` (someone saved since; read again).

## `GET /api/machines/{id}/instructions`
200 `MachineInstructions`.

## `PATCH /api/machines/{id}/instructions`
Body (strict) `{ "on"?: boolean, "extra"?: string }`, at least one. `extra` is added at the end of the text on this machine, 64 KiB at most. Saved even when the machine is away. 200 `MachineInstructions` after the machine answered.

## `POST /api/machines/{id}/instructions/use`
Body (strict) `{ "agent": string }`, a file's `agent`. Puts the shared text in that file, in place of the person's own, edited or deleted one, which moves to its `aside` first. 200 `MachineInstructions`.

Errors: 409 `instructions_off` (off, or no text yet), `agent_not_found`, `machine_offline`, `machine_setup_starting`, `operation_unavailable` (an older worker); 504 `lost_reply`.

## `GET /api/machines/{id}/instructions/files`
200 `{ "files": [{ "agent": "claude", "path": "~/.claude/CLAUDE.md", "text": "…", "tooLarge": false }] }`: the files that are there now, links followed, to start the text from. Empty files are left out. Over 64 KiB, `text` is `""` and `tooLarge` true. Errors as for `use`, without the first two.

## `MachineInstructions`
```json
{
  "machineId": 2,
  "label": "devbox",
  "on": true,
  "extra": "",
  "status": "updated",
  "reason": "…",                 // only when failed and no file says why
  "files": [{
    "agent": "claude",           // harness kind of the agent that reads it
    "path": "~/.claude/CLAUDE.md",
    "status": "current",
    "backup": "~/.claude/CLAUDE.md.before-stage", // the original, while it is aside
    "aside": "~/.claude/CLAUDE.md.before-stage",  // own or edited: where `use` would move it
    "hiddenBy": "~/.codex/AGENTS.override.md",    // Codex reads this one instead
    "problem": { "summary": "…", "message": "…", "command": "…" } // failed; command when one fixes it
  }]
}
```

| `status` | Meaning |
|---|---|
| `updated` | the machine did what was asked; `files` says which ones it leaves alone |
| `pending` | connected, has not answered yet |
| `failed` | a file could not be written, or the machine did not answer |
| `offline` | catches up when it is back; `files` is what it last answered, empty if it has not since the server started |
| `worker_outdated` | its Stage is older than this; update it first |

| File `status` | Meaning |
|---|---|
| `current` | holds the shared text |
| `own` | the person's own file, or a link; `use` replaces it |
| `edited` | changed after Stage wrote it; `use` replaces it |
| `removed` | deleted after Stage wrote it; `use` writes it again |
| `empty` | there is no text yet |
| `failed` | see `problem` |
| `left` | off, but the file had changed, so it stayed; `backup` is the original |

While on, `files` has one entry per agent found on the machine. While off, only the files that stayed.
