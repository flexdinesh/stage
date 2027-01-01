# Health

Part of the [REST API reference](../api.md): read its conventions, enums and shared shapes too. Its section index finds a section named in quotes.

## `GET /api/health`
200 / 503 `Health`:
```json
{
  "status": "ok",
  "db": "ok",
  "service": "stage",
  "identity": "stage",
  "version": "v1.4.0",
  "commit": "4202029f...",
  "apiVersion": 10,
  "instanceId": "9f2c4e1a7b3d5c60",
  "cli": "stage",
  "startedAt": "2026-11-16T09:00:00Z",
  "schema": 35,
  "engine": "sqlite",
  "publicUrl": "https://stage.example.ts.net",
  "harnesses": [
    { "kind": "t3", "connectionId": 1, "configured": true, "connected": false, "lastError": "dial tcp 127.0.0.1:3773: connection refused" },
    { "kind": "opencode", "connectionId": 2, "configured": false, "connected": false, "lastError": null }
  ]
}
```
- A live Stage server answers 200 whenever its database works; a harness being offline is still 200. `harnesses` lists each connectable harness in registry order with its connector's last known state from memory: `configured` (setup done: OpenCode saved settings; T3 paired, with a stored token or a saved admin token), `connected` (OpenCode: an adapter installed without a known problem; T3: a valid token T3 has not rejected). Health never calls a harness (reachability and the setup state are in `GET /api/harnesses/{kind}/status`).
- 503: the DB query failed (`status` and `db` are `"error"`, `schema` is `0`; the other fields are still present).
- `service` is always `"stage"`, so a client can tell a Stage server from anything else on an address. `identity` is the installation identity, `version` the build (`"dev"` when unstamped), `commit` may be `""`. `cli` is the Stage CLI on the server machine's `PATH` (the install's `--cli-name`, else the identity; launch instructions name the same). `instanceId` and `startedAt` identify the running process (`startedAt` is `null` only outside a real server). `schema` is the database's migration version ([runtime.md](../runtime.md#schema-and-backups)). `engine` is the storage engine, `"sqlite"` or `"postgres"` ([storage.md](../storage.md#engines-and-selection)); never the database URL. `publicUrl` is `STAGE_PUBLIC_URL` without a trailing slash, `null` when unset; the desktop uses it for copied links. `harnesses[].lastError` is nullable.
- `apiVersion` equals the `Stage-Api-Version` header. See [runtime.md](../runtime.md#health-and-version) for readiness and compatibility rules.
- Shared public health limits the body to `status`, `db`, `service`, `version`, `apiVersion`, `sharedAccess`, and `setupPending`. The local service probe on Unix also receives `instanceId`. Active human sessions receive detailed health.

## `GET /api/agent-setup`
200 `AgentSetup`: the optional parts of setting up coding agents, naming the server machine's CLI. `stage setup` prints the same text, and Settings > General > Agents shows it. Stage installs its skill by itself ([install.md](../install.md#agent-skill)) and none of this.
```json
{
  "cli": "stage",
  "skillCommand": "npx skills add flexdinesh/stage -g",
  "skillUpdateCommand": "npx skills update",
  "snippet": "## Stage (tasks for future sessions)\n\nStage holds tasks for future work: ...",
  "instructionFiles": ["~/.claude/CLAUDE.md", "~/.codex/AGENTS.md"],
  "mcpCommand": "stage setup --mcp",
  "opencodeMcpCommand": "opencode mcp add stage -- stage mcp"
}
```
- `skillCommand` installs `skills/stage/SKILL.md` from the public repository with `npx skills`, globally; without `-g` it installs for one project. It is for agents and machines where Stage does not install the skill itself.
- `snippet` names no command, only the skill, which has the CLI's name.
- Human route.
