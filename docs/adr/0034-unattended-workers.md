# ADR 0034: Unattended workers

Accepted on 2026-12-13. Stage task #929. A machine that boots from an init
script or a container image joins as a worker with one command that is safe
on every boot, and sets up its harness connections without a person present.
This amends [ADR 0032](0032-machine-identity.md) (machine identity): a host
without an OS machine id gets an identity, and an enrollment key may give a
joined machine whose worker is gone a new token. It keeps
[ADR 0002](0002-machines-and-workers.md) (thin worker, pairing as the trust
step) and [ADR 0007](0007-harness-boundary.md): machines and their
credentials are Stage's; harness instances stay the harness's.
[Current contract](../api/machines.md#enrollment-keys)

## Context

A worker joined only through a pairing code: one use, ten minutes, created
by a signed-in person. An image, an AMI or a cloud-init script cannot hold
one. `stage worker join` also refused when the worker dir already held a
config, so a boot script could not run it unconditionally.

ADR 0032 gave a machine its id back when its host joined again, keyed by
the OS machine id. Most containers have none, so every container boot added
a new machine and retired the old one's connections. A container without a
volume also loses its worker dir, and with it the token, on every rebuild.

## Decision

### Enrollment keys

- A reusable credential, `stage_ek_<id>_<secret>` (256 random bits), created
  by a signed-in person (`POST /api/machines/enrollment-keys`, Settings >
  Connections > Enrollment keys, `stage machine key add`). The key is shown
  once; only its SHA-256 is stored and compared in constant time. It needs
  `STAGE_PUBLIC_URL`, like a pairing code.
- Options: a label, an expiry (optional; none by default, Settings suggests
  a year), a machine limit (`maxUses`, optional) and the update policy of the
  machines it adds (default `notify`).
- `uses` counts the machines a key added. Restoring or rotating a machine it
  knows is free, so a fleet that reboots never uses a key up.
- Revoking deletes the key. Expiry and revocation stop new joins only:
  machines it joined keep their own tokens.
- `POST /api/worker/join` takes `{key}` instead of `{code}`. A key the server
  cannot use (malformed, unknown, wrong, revoked or expired) is 401
  `enrollment_key_invalid`; a used up key adding a new machine is 409
  `enrollment_key_used_up`.
- Machines a key adds are created by the key's creator (`createdBy`), which
  is the machine owner under [ADR 0033](0033-teams-v1.md).
- A machine token never manages keys through the agent gateway.

### Identity

The worker sends a fingerprint from the first identity available:

1. `--id` / `STAGE_WORKER_ID`, an identity the user passes (a StatefulSet pod
   name, a cloud instance id): HMAC-SHA256 keyed by the id over the Stage
   identity, without the worker directory, so the id alone names the
   machine.
2. The OS machine id (ADR 0032).
3. A random `host-id` file the worker creates in its worker dir (0600) and
   keeps on leave, so a worker whose dir persists (a container volume) joins
   again as the same machine.

The server stores only the fingerprint (`machines.fingerprint`); the raw
id never leaves the host. A container with neither a volume nor an id still
joins as a new machine on every boot.

### Idempotent join

`stage worker join` is safe to run on every boot:

- The worker dir already joined the same server and its token works: exit 0,
  nothing sent, no code or key used. The server cannot be reached: exit 0
  with a warning (`worker run` reports what follows).
- Its token was revoked (the machine was removed): the local config is
  dropped and the worker joins again (restoring the machine through its
  fingerprint).
- It joined another server: refused, as before (`stage worker leave` first).

### Token rotation

A key join whose fingerprint names a machine that is still joined:

- Its worker channel is not live (no session heard from within the channel
  timeout, 45s): the server deletes its tokens, issues a new one and keeps
  the machine, its label and its active connections. Nothing retires.
  The response says `rotated: true`; a leftover session closes.
- Its worker channel is live: 409 `machine_active`. `stage worker join`
  retries with backoff for up to `--wait` (default 90s, enough for a
  crashed worker's channel to time out), then fails. Two live workers with
  one identity therefore cannot keep revoking each other.

Pairing codes keep ADR 0032's rule: a code never takes over a joined
machine, whatever its channel.

### Connections

- `stage worker harness [list] | KIND status|set|run|disconnect`, run on
  the worker host, sets up its own machine's harnesses with the token from
  `worker.json`, so a boot script connects harnesses after `join`. It takes
  the same declared fields and actions as `stage harness` (no harness logic
  in the CLI or the routes, ADR 0007).
- Routes: `/api/worker/harnesses...`, the per-machine setup routes for the
  token's own machine. The token holder is that machine's operator: it may
  run the setup actions a user may (pairing, connecting). The agent gateway,
  which any local process reaches without the token, still refuses setup
  changes; the token file is `0600`.
- `--wait D` retries while the machine is offline or still composing its
  setup (the request never reached the worker); `run --if-disconnected`
  skips a harness already connected, so the step is safe on every boot;
  `FIELD=@FILE` reads a value (a pairing code, an admin token) from a file.
- A secret given this way travels to the main server and back to the worker
  in the setup call, as from Settings; only the worker stores it.

## Consequences

- One boot command, `stage worker join <url> --key-file F [--id ID] && stage
  worker run`, joins a fresh machine, keeps a joined one, and brings back a
  removed or rebuilt one with its id and connections.
- A key is a long-lived secret that adds machines. It is listed with its use
  and last use, can be revoked at once, and may expire. Store it as a secret
  file (never argv: the CLI reads it only from a file).
- Anyone holding a key and a machine's `--id` can rotate that machine's token
  while its worker is offline, and so take its place. Keys are created by
  signed-in people for exactly this, and the live-channel check stops a
  takeover while the real worker is connected.
- Ids are not shown: Settings and `machine ls` show the label. Pass
  `--label` (for example the pod name) to recognize a machine.
- Ephemeral machines (removed when their worker stops) are left for later;
  `stage worker leave` on shutdown covers throwaway workers meanwhile.
