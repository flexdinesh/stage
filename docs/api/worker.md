# Worker routes (`/api/worker/*`)

Part of the [REST API reference](../api.md): read its conventions, enums and shared shapes too. Its section index finds a section named in quotes.

Called by `stage worker` on a remote machine, never by the UI. They are the only routes an authenticating reverse proxy passes through without user auth: the pairing code or enrollment key (join) or machine token is their auth ([runtime.md](../runtime.md#worker-routes)). They still pass the request origin policy. Every worker route:

- except the channel GET and POST, requires `Stage-Api-Version` equal to the server's `apiVersion`; missing or different: 409 `{error, code: "api_version_mismatch"}`;
- except join, requires `Authorization: Bearer <machine token>`. Missing: 401 `machine_token_required` with `WWW-Authenticate: Bearer realm="stage-worker"`. Malformed, wrong, or its machine removed: 401 `machine_token_invalid` with `error="invalid_token"`. An unknown worker path needs a token before it gets 404.

A machine token (`stage_mt_<id>_<secret>`, 256 random bits) identifies a machine principal. The server stores its SHA-256 and compares in constant time. Using it on a non-worker `/api` route or `/mcp` gets 401 `machine_token_not_accepted`. Personal mode passes other authorization schemes through for authenticating proxies.

## `POST /api/worker/join`
Redeem a pairing code or an enrollment key. Body (strict) `{ "code"?: string, "key"?: string, "label"?: string, "version"?: string }`, exactly one of `code` and `key` (both: 400; `label`: the worker's suggested name, used when the pairing has none; `version`: its build). Header `Stage-Machine-Fingerprint` (optional): the worker's fingerprint, 64 lowercase hex: an HMAC-SHA256 keyed by the identity the user passes (`--id`), else the OS machine id, else the worker dir's `host-id` file, over the Stage identity (and, unless keyed by `--id`, the worker directory); the raw id never leaves the host ([ADR 0032](../adr/0032-machine-identity.md), [ADR 0034](../adr/0034-unattended-workers.md)); malformed is 400. No `Authorization` header (400 if sent). 201, `Cache-Control: no-store`:
```json
{ "machineId": 2, "label": "desk", "token": "stage_mt_5_x7m...", "restored": false, "rotated": false }
```
With a `key` (see [Enrollment keys](machines.md#enrollment-keys)):
- A fingerprint held by a removed machine restores it (`restored: true`), as below.
- A fingerprint held by a machine still joined whose worker channel is not live (no session heard from within the channel timeout) gives it a new token (`rotated: true`): its old tokens are deleted and a leftover session closes; it keeps its id, label and active connections. While its channel is live: 409 `machine_active` (the worker retries until that channel times out).
- Otherwise it creates the machine, created by the key's creator, with the key's update policy, and counts one use. 409 `enrollment_key_used_up` when the key added as many machines as it allows (restores and rotations still work).
- 401 `enrollment_key_invalid` when the key is malformed, unknown, wrong, revoked or expired (indistinguishable).

With a `code`:
- A code with a `machineId` restores that machine. Otherwise a fingerprint held by a removed machine restores it (`restored: true`): it keeps its id and label (the code's label renames it), gets a new token, and its retired connections revive when the same harness instance reconnects there. A fingerprint held by a machine still joined is 409 `machine_active` ("This host is already joined as …": remove it, or run `stage worker leave` there, then join again); the code stays unused.
- Otherwise it creates the machine (`lastSeenAt` now, `version` as sent, the fingerprint kept) and its token; the token appears only here. 401 `pairing_code_invalid` when the code is malformed, wrong, already used or expired (indistinguishable; a failed attempt does not use the code up). Concurrent redeems of one code: exactly one succeeds.

## `GET /api/worker/machine`
The machine the token names: 200 `Machine`. A worker uses it to check its token (401 `machine_token_invalid` means revoked).

## `POST /api/worker/leave`
The machine removes itself (`stage worker leave`): 204, with the effects of `DELETE /api/machines/{id}` (token revoked, open channel closed, connections retired).

## `/api/worker/harnesses...`
The token's own machine's harness setup (`stage worker harness`, [ADR 0034](../adr/0034-unattended-workers.md)): `GET /api/worker/harnesses`, `GET .../{kind}/status`, `PUT .../{kind}/settings`, `POST .../{kind}/actions/{action}` and `DELETE .../{kind}/connection` are the [per machine routes](connections.md#per-machine-apimachinesidharnesses) for the machine the token names, with the same bodies, answers and errors (503 `machine_offline` or `machine_setup_starting` while its worker cannot answer). The token holder acts as that machine's operator: setup actions a user may run are listed and allowed (the agent gateway refuses setup changes).

## `GET /api/worker/channel`
The worker channel's down half is a `text/event-stream` ([runtime.md](../runtime.md#worker-channel)). Send inclusive integer bounds in `Stage-Channel-Protocol-Min` and `Stage-Channel-Protocol-Max`, with min at least 1 and max at least min. Invalid bounds return 400 `invalid_channel_protocol`. A disjoint range or a legacy worker with no range returns 409 `channel_protocol_mismatch` after token authentication. `Stage-Version` identifies the worker build. `Stage-Worker-Gateway` lists its agent gateway listener URLs, comma-separated. `Stage-Worker-CLI` names the Stage CLI on the worker machine's `PATH` (for example `stage-dev`); launch instructions and briefs for that machine name it ([ADR 0028](../adr/0028-agent-surface.md)). An older worker sends none, and the server's own CLI name is used.

- `hello`: `{session, machineId, protocolRange: {min, max}, protocolVersion, kinds, channelKinds, heartbeatSec, timeoutSec}`. The version is the highest shared version. The server advertises `observe.batch` in `channelKinds`.
- `rpc`: an envelope `{ "id", "kind", "deadline"?, "connectionId"?, "call"?, "body"?, "error"? }`. Calls include `ping`, the worker's advertised `adapter.*`, `ops.*` and `connector.*`, and `cancel` for a caller that stopped waiting. [Request bodies and errors](../execution.md#remote-machines).
- `: keepalive` comments every 15s.

A newer stream replaces the old session. Removing the machine closes it.

## `POST /api/worker/channel`
The up half takes one envelope (at most 32 MiB), with `Stage-Channel-Session: <hello.session>`. `ready` carries `body: {kinds, channelKinds, upKinds?, connections: [{connectionId, traits}], details?, build?, os?, formFactor?, distro?}` (`os`: `macos`, `linux` or `other`, stored as the machine's `os`; an older worker omits it; `distro`: a Linux machine's os-release ID). It publishes or replaces capabilities after composition (204). `heartbeat` (every 15s, `body: {load?: {cpu?, memory?, disk?}}` in the shapes of [Machine load](machines.md#machine-load); an older worker sends no body) and `result` (reply by id) also return 204. A worker-initiated call gets a `result` envelope (200). Launch callbacks name the waiting request in `call`. When it stops waiting they get `call_ended`. A replaced or ended session returns 409 `channel_replaced`.

## `POST /api/worker/consume`

Private response to one outstanding `consumer.use` on the authenticated
attachment. Requires [matching policies](../runtime.md#enable-a-worker-consumer),
shared access, API version, machine bearer and `Stage-Channel-Session`.
The worker advertises `consumer.probe` and `consumer.use` in `ready.channelKinds`
only for an enabled target. The probe carries the canonical connection and
session, harness kind, channel and target digest. Its reply pins the live
adapter and execution. The use adds the source digest, task, attempt,
review revision and one-time execution ID. Only coarse status returns on
the channel. Neither RPC carries input, ciphertext or process output.

The worker POSTs JSON `{call,execution,key}` with the waiting call ID,
execution UUID and fresh base64 X25519 public key. A 200 response is a
private, no-store octet stream containing a single HPKE ciphertext
(DHKEM X25519, HKDF-SHA256, AES-256-GCM). The context binds the exact
[use message](../../server/internal/machine/program/delivery.go).
The worker opens it in memory for the pinned stdin consumer only. No
retries or general worker callbacks. Invalid route inputs or personal
mode get 403. Unmatched, spent or unavailable calls get 409. Normal
worker authentication and version errors apply. Never use the gateway.

## Worker observation

Both directions must be advertised for observation. The worker advertises
`observe.watch` in `ready.channelKinds` and `observe.batch` in
`ready.upKinds`. The main sends `observe.watch`
down, and the worker replies with its producer ID and optional
`releasedCursor`. The authenticated machine determines the scope of
both messages.

This watch follows two sessions on connection 8.

```json
{
  "epoch": "main-epoch",
  "generation": 12,
  "connections": [
    {"id": 8, "attention": true, "sessions": [{"id": "s1"}, {"id": "s2", "stale": true}]}
  ]
}
```

```json
{"producer": "worker-producer", "releasedCursor": 40}
```

Each watch replaces the complete set. An empty `connections` array clears
it. A generation orders snapshots within the server epoch. An identical
generation can be replayed. A session is fast by default, or stale with
`stale: true`. `attention` enables attention discovery for a connection or
marks a session already followed for attention.
The main includes `resample: true` to request an immediate full sample
after a gap, even when the set is unchanged.
The released cursor is the last cursor the worker has durably acknowledged
and removed from the outbox. It excludes records still in a sealed batch.
An absent cursor is zero. When a database restore leaves the main behind
this cursor, it records the missing range, catches up and requests resampling.

The worker POSTs `observe.batch` after attachment without a `call` field.
The batch `cursor` is its highest included record cursor. Cursors are
contiguous within the producer. A record carries the source `observedAt`
and an observation, a status change or a gap. An observation record scopes
the adapter's `Observation` by `connectionId` and `externalSessionId`.
Status records can signal an unavailable read or a stream error. An empty
`streamError` clears the previous error. `attention` marks an attention
sample, and `quiet` suppresses attention notifications during seeding. A gap
carries the count and time range of lost samples.

This batch reports a gap before the next observation.

```json
{
  "producer": "worker-producer",
  "cursor": 42,
  "records": [
    {
      "cursor": 41,
      "observedAt": "2026-11-27T02:31:00Z",
      "gap": {"from": "2026-11-27T02:30:00Z", "to": "2026-11-27T02:31:00Z", "count": 3}
    },
    {
      "cursor": 42,
      "connectionId": 8,
      "externalSessionId": "s1",
      "observedAt": "2026-11-27T02:32:00Z",
      "observation": {
        "session": {"connectionId": 8, "externalSessionId": "s1"},
        "project": "workspace-1",
        "state": "done",
        "active": false,
        "updatedAt": "2026-11-27T02:31:58Z",
        "executionId": "run-1"
      }
    }
  ]
}
```

```json
{"cursor": 42, "resample": true}
```

The acknowledgement returns the durable contiguous cursor, which may cover
only a prefix if a write fails. The worker retries the sealed records until
acknowledged. Stale or permanently rejected records are consumed, including
records for retired connections. The main rejects an unbound or fenced
producer, or a batch that names another machine's connection. A retry after
a lost acknowledgement returns the committed cursor. `resample` reports
that the main has requested a fresh watch sample after a gap.
[Batch and outbox limits](../runtime.md#worker-observation-files)

## `/api/worker/gateway/api/...` and `/api/worker/gateway/mcp`
A worker's agent gateway forwards the local `/api/...` and `/mcp` requests of agents on its machine here ([runtime.md](../runtime.md#agent-gateway)), any method, with the machine token and `Stage-Api-Version` (the worker route checks above apply first). The server serves the rest of the path as that same request on its own `/api` or `/mcp`, with the same handlers, bodies, statuses and streams, and with the token's machine as the forwarding machine: writes record it as `sourceMachineId` ([Users](access.md#users)). The `Authorization` header is dropped before the inner request; `Stage-Caller-Session` and body caller fields (`callerSession`, `sourceSession`, `originSession`) pass unchanged.

- Only agent routes are served, in both access modes. Every other registered route returns 403 `gateway_forbidden`, as does `POST /api/project-groups/membership`. `GET /api/health` and `GET /api/auth/status` are served; unknown paths and wrong methods keep their usual answer.
- Shared gateway requests require a valid private-socket attestation in
  `Stage-Private-Worker-Gateway` along with the machine token. See
  [Agent gateway](../runtime.md#agent-gateway).
- `POST /api/connections/:connectionId/observations` pushes only for the forwarding machine's own connections; another machine's is 403 `gateway_forbidden`.
- `/api/worker/*` and any path that is neither `/api/...` nor `/mcp`: 404.
