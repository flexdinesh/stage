# ADR 0032: Machine identity

Accepted on 2026-12-09. A machine keeps its id across leave and join, and
records its OS. This amends [ADR 0002](0002-machines-and-workers.md)
(machines and workers): a join no longer always adds a machine. It respects
[ADR 0007](0007-harness-boundary.md): machines are Stage's own record;
harness instances and their identities stay the harness's.
[Current contract](../api/machines.md#machines)

Amended by [ADR 0034](0034-unattended-workers.md) (unattended workers): a
host without a machine id fingerprints an id the user passes or a host id
file in its worker dir, and an enrollment key may give a joined machine whose
worker is gone a new token. Pairing codes keep the rules below.

## Context

Every `stage worker join` added a machine row, and `stage worker leave`
deleted the worker's config, token and credentials. A host that left and
joined again became a new machine. Its old connections stayed retired on the
removed row, so its tasks and schedules could not launch again, and anything
that named the machine (a label in history, a future binding to a machine)
pointed at a row nobody could bring back.

`SwitchInstance` already revives a retired connection when the same harness
instance (a stable identity) reconnects on the same machine. The only gap was
the machine.

Stage also did not know a machine's OS. Work that needs macOS or Linux could
not be placed or described.

## Decision

### Host fingerprint

- The worker computes a fingerprint at join: HMAC-SHA256 keyed by the OS
  machine id (`/etc/machine-id`, else `/var/lib/dbus/machine-id` on Linux;
  `IOPlatformUUID` on macOS) over the Stage identity and the absolute worker
  directory. The raw machine id never leaves the host.
- The identity and directory keep two workers on one host (stable and dev,
  or two worker directories) apart; leave and join in the same directory, or
  a reinstall to the default directory, give the same value.
- A host without a machine id (most containers) sends none and always joins
  as a new machine, unless re-paired.
- It travels in the `Stage-Machine-Fingerprint` header of
  `POST /api/worker/join`, so an older server ignores it. The server stores
  it on the machine (`machines.fingerprint`, unique when not empty).

### Join

In one transaction, after the code checks out:

1. A code that names a machine (re-pairing) restores that machine.
2. Otherwise a fingerprint held by a removed machine restores it.
3. A fingerprint held by a machine still joined is refused: 409
   `machine_active`. Remove the machine (Settings, `stage machine rm`, or
   `stage worker leave` on that host) and join again. There is no silent
   takeover: a valid pairing code plus a copied fingerprint cannot take a
   live machine.
4. Otherwise the join adds a machine, as before.

A restored machine keeps its id, label (a code's label renames it), creator
and update policy, gets a new token and version, and its row is no longer
removed. Its retired connections stay retired until their harness instance
reconnects there; `SwitchInstance` then revives them with their tasks,
schedules and bindings. A refused join leaves the code unused.

### Re-pairing

`POST /api/machines/pairings {machineId}` creates a code that restores that
removed machine, for hosts without a fingerprint or after a hardware change.
It is refused for a machine still joined (409 `machine_active`: remove it
first) and for the local machine. `GET /api/machines/removed` lists the
candidates. When a re-pairing join carries a fingerprint another removed
machine holds, the fingerprint moves to the re-paired machine.

### Machine OS

- `machines.os` is `macos`, `linux`, `other` or `''` (unknown).
- A worker reports it in its ready snapshot (`os`, from `runtime.GOOS`); the
  server stores it when the snapshot arrives. An older worker reports none
  and keeps the stored value.
- The local machine records the server's OS at start. A server in a
  container records `linux`, which is where its local harnesses run.
- Machine JSON, `stage machine ls` and MCP `list_machines` show it; Settings
  names it beside the machine.

### Distribution

- `machines.distro` is a Linux machine's os-release `ID` (`arch`, `fedora`) or
  `''` (unknown, or not Linux). Any well-formed ID is stored, so an icon added
  later needs no new worker. It picks the machine's icon and its OS name in
  Settings, and nothing else.
- Detection is read-only (`server/internal/distro`), once per process, from
  `/etc/os-release`, else `/usr/lib/os-release`. `ID_LIKE` is not read: a
  derivative is not its parent. A Docker, Podman or Kubernetes container
  reports none, because its os-release names the image (Stage's own is Debian)
  and not the machine.
- It travels like the OS: a worker sends it in its ready snapshot (`distro`),
  and one that sends none keeps the stored value.

### Form factor

- `machines.form_factor` is `laptop`, `desktop`, `server` or `''` (unknown).
  It can pick the machine's icon and nothing else: no behavior may depend on it.
- Detection is best effort and read-only (`server/internal/formfactor`), once
  per process. Linux: a container or virtual machine is a server; hardware
  goes by its SMBIOS chassis type, then by its own battery, else it is a
  server. macOS: by `hw.model`, then by battery. Other systems report none.
- It travels like the OS: a worker sends it in its ready snapshot
  (`formFactor`), an older worker sends none and keeps the stored value, and
  the local machine records the server's at start. The server ignores a value
  it does not know.

### Icon

- A machine shows the owner's choice, else the logo of its OS (macOS, Arch,
  Debian, Ubuntu), else its form factor, else a plain monitor.
- Detection cannot say how a machine is used (a laptop serving in a closet),
  so the owner can pick any of `macos`, `arch`, `debian`, `ubuntu`, `windows`,
  `laptop`, `desktop` or `server`. `machines.icon_override` holds that choice
  apart from the detected values, so Auto always returns to the latest
  detection. Windows can only be picked: Stage ships no Windows build.

## Consequences

- Leave and join no longer loses a machine's work: reconnecting the same
  harness instance there brings its tasks back.
- A machine's OS is the OS of the host its worker runs on. A harness reached
  over the network (a T3 server on another host) may run elsewhere; mapping
  harnesses to the machines they really run on is left for later.
- Copying a worker directory to another host with the same machine id (a
  cloned VM) gives the same fingerprint; the clone's join is refused while the
  original is joined.
