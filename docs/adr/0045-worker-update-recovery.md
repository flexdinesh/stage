# ADR 0045: Worker updates that recover or ask

Status: accepted (2026-12-31), Stage task #1359. Amends
[ADR 0015](0015-worker-updates.md): its default policy, and its rule that a
failed update is never retried.

## Context

Auto sent each target once. A dropped connection or a full disk left the
worker behind until someone read its log, and the log said `exit 1`. Notify
was the default, so most workers waited for a person on every release.

Patterns considered: retry with backoff and a last known good version
(Teleport, Tailscale, GitHub Actions runners), a health check that rolls back
(Kubernetes, balenaOS), staged rollouts (Teleport, Elastic Fleet) and binaries
served by the control plane (Coder).

## Decision

1. **Every failure has a reason and a next step.** The installer writes its
   result to the file `STAGE_INSTALL_RESULT` names, and the worker reports its
   message and fix. A worker that cannot update says why before it is asked: a
   missing tool, no permission, a full disk, a foreground run.
2. **The exit code decides who acts.**

   | Failure | Stage |
   | --- | --- |
   | network, another install running, damaged download, interrupted | tries again after 1, 5, 15, 30 and 60 minutes, then asks |
   | missing requirement, disk, permission, file conflict | asks at once |
   | the new version did not start | keeps the old version, asks, waits for the next target |
   | anything else, such as a failed source build | tries once more, then asks with the log |

3. **A fixed blocker needs no click.** The worker looks again every minute and
   reports when it can update. A new connection also tries again a failure
   older than an hour, except a version that did not start.
4. **Only Auto acts by itself.** Off and Notify never retry. An update the user
   started still shows its reason and fix.
5. **Auto is the default for new machines.** Existing machines and enrollment
   keys keep what they had.
6. **One notification per version.** `update_blocked` tells the machine's owner
   when an Auto worker needs them, and opens the machine's settings. The
   machine row records the target it was sent for, so a restart does not
   repeat it.

Not taken: staged rollouts (few workers, and each rolls back by itself) and
builds served by the main server (releases download without a toolchain; only
Stage Dev builds from source).

## Consequences

- Migration 0106 ([storage.md](../storage.md)).
- Retry timers live in memory. A restart of the main server starts the retries
  of the current target again.
- An older worker reports only its exit code: it gets the retries and a general
  reason, without the installer's fix.
- An older main server ignores the new fields.
