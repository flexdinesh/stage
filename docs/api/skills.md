# Shared skills

One library per person of skills from public GitHub repositories, and the machines each one is on ([ADR 0052](../adr/0052-shared-instructions.md), [folders](../install.md#shared-skills)). Conventions: [../api.md](../api.md).

People only: an agent gets 403 `principal_forbidden` on every route, and there is no CLI command or MCP tool. Every answer is `Cache-Control: private, no-store`. The library is the caller's own: another person's skill is 404. The machine routes are its owner's: 403 `resource_forbidden` for anyone else who sees it, 404 for the rest.

Only find, add, check, changes and apply ask GitHub, without credentials. They share these errors: 409 `github_unavailable` (no answer, or not the one expected), 429 `rate_limited` with `Retry-After` and a message that says when GitHub's hourly limit for this server ends, 400 when the repository is too large (64 MB to download, 512 MB unpacked, 50,000 files) or its archive has a path that leaves it.

## `GET /api/skills`
200 `{ "skills": Skill[] }`, by name. Never the files.

## `POST /api/skills/find`
Body (strict) `{ "source": string, "ref"?: string, "folder"?: string }`. `source` is `owner/name` or a github.com link, also one to a branch, folder or file. `ref` is a branch, tag or commit, the default branch when absent. `folder` limits the list to it and what is below.

```json
{
  "repository": "acme/skills",
  "branch": "main",              // what was asked for: a branch, tag or commit
  "commit": "…",                 // all 40 characters
  "skills": [{
    "folder": "skills/review",   // "" is the repository itself
    "name": "review",
    "description": "…",
    "files": 3,
    "size": 5120,                // bytes
    "problem": "larger than 5 MB" // why it can't be added; absent when it can
  }]
}
```

Every folder with a valid `SKILL.md` is listed: front matter with a `description` and a `name` of 1 to 64 lower-case letters, digits and single hyphens. It can't be added over 5 MB or 1,000 files, with a link or device in it, with a path over 256 characters, with two names that are one on a disk that ignores case, or named `stage` or `stage-dev`.

Errors: 400 not a public GitHub repository, or no such `ref`.

## `POST /api/skills`
Body (strict) `{ "repository": string, "branch": string, "commit": string, "folders": string[] }`, as find answered. Adds 1 to 100 folders at exactly that commit, 50 MB together, all or none. 201 the whole library as above. A new skill is on no machine.

Errors: 400 more than 200 skills in the library; 409 `skill_not_addable` (no valid skill there, or find's `problem`), `skill_exists` (the name is taken).

## `POST /api/skills/check`
No body. Compares each skill with its branch's latest commit, only when asked. 200 `{ "updates": [{ "id": 4, "commit"?: string, "problem"?: string }] }`, one for every skill. `commit` is there when the skill's files differ at that commit. `problem` says why this one can't be checked or updated. Nothing is stored.

## `GET /api/skills/{id}/changes?commit=`
What applying `commit` would change.

```json
{
  "id": 4,
  "name": "review",
  "from": "…",                   // the commit in the library
  "to": "…",
  "changes": [{
    "path": "SKILL.md",
    "change": "changed",         // added, removed, changed
    "before": { "size": 90, "executable": false }, // null when added
    "after": { "size": 95, "executable": false },  // null when removed
    "binary": false,             // not text: diff is ""
    "tooLarge": false,           // text over 512 KiB: diff is ""
    "added": 2, "removed": 1,    // lines
    "diff": "@@ -1,4 +1,5 @@\n…" // unified, without file names; "" when only executable differs
  }]
}
```

Errors: 409 `skill_not_addable` (gone, renamed, or find's `problem`), `skill_changed` (it was updated meanwhile).

## `POST /api/skills/{id}/apply`
Body (strict) `{ "from": string, "commit": string }`: `from` and `to` of the changes the person read. Exactly that commit is applied, wherever the branch is now. 200 `{ "skill": Skill, "machines": MachineSkills[] }`, the second for each machine that has it. The update stands whatever they answer, and a machine that missed it catches up. Each gets up to 15 s.

Errors: as for the changes; `skill_changed` also when the skill is not at `from` any more.

## `DELETE /api/skills/{id}`
Removes it from the library and from every machine. 200 `{ "machines": MachineSkills[] }`.

## `GET /api/machines/{id}/skills`
200 `MachineSkills`.

## `PUT /api/machines/{id}/skills/{skill}`
No body. Puts the skill on the machine, and again where its folder was deleted. Saved even when the machine is away. 200 `MachineSkills` after the machine answered, or after 15 s, when a slow delivery goes on.

## `DELETE /api/machines/{id}/skills/{skill}`
Takes it off the machine. 200 `MachineSkills`.

## `POST /api/machines/{id}/skills/{skill}/use`
Body (strict) `{ "agent": string }`, one of a folder's `agents`. Puts the shared skill there in place of the person's own, edited or deleted one, which moves to its `aside` first. 200 `MachineSkills`.

Errors: 409 `skill_not_on_machine`, `agent_not_found`, `machine_offline`, `machine_setup_starting`, `operation_unavailable` (an older worker); 504 `lost_reply`.

## `Skill`
```json
{
  "id": 4,
  "name": "review",
  "description": "…",
  "repository": "acme/skills",
  "folder": "skills/review",
  "branch": "main",
  "commit": "…",
  "files": 3,
  "size": 5120,
  "updatedAt": "…",
  "machines": [{ "id": 2, "label": "devbox" }]
}
```

## `MachineSkills`
```json
{
  "machineId": 2,
  "label": "devbox",
  "skills": [{ "id": 4, "name": "review" }], // what its owner added
  "status": "updated",
  "reason": "…",                 // only when failed and no folder says why
  "folders": [{
    "name": "review",
    "agents": ["codex", "opencode"], // harness kinds of the agents that read it
    "path": "~/.agents/skills/review",
    "status": "current",
    "backup": "~/.local/share/stage/own-skills/agents/review", // the person's own, while it is aside
    "aside": "…",                // own or edited: where `use` would move it
    "problem": { "summary": "…", "message": "…", "command": "…" } // command when one fixes it
  }]
}
```

`status` is as in [`MachineInstructions`](instructions.md#machineinstructions). While it is `offline`, `folders` is what it last answered, empty if it has not since the server started.

| Folder `status` | Meaning |
|---|---|
| `current` | has the shared skill |
| `waiting` | its files are on the way; `problem` when getting them failed |
| `own` | the person's own folder, or a link, or added files in the way of the skill's; `use` replaces it |
| `edited` | a file Stage wrote changed, or an added one is in the way of an update; `use` replaces it |
| `removed` | deleted after Stage wrote it; adding the skill again or `use` writes it |
| `failed` | see `problem` |
| `left` | the skill was removed, but the folder had changed, so it stayed; `backup` is the person's own |
