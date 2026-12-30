# ADR 0036. Native development and local release builds

Accepted on 2026-12-21.

**Amended on 2026-12-30:** releases are published only by the manually
dispatched `release` workflow in GitHub Actions, no longer from a local
machine, so that the write token stays out of the build and every asset gets
build provenance ([Publishing](../release.md#publishing)). Development and
checks still need no CI. `mise run release` still builds and verifies every
target locally, but only as a check.

## Context

Developers switch between Linux amd64 and Apple Silicon. Either machine
must support the full development cycle. Even a native Docker daemon can
reuse a cached image for another CPU and run it under emulation.

## Decision

Run the pinned toolchain directly on the host. Keep the same mise tasks on
Linux and macOS, for amd64 and arm64. Repository scripts use
`scripts/platform.sh` to check the host and select the native Linux platform
for Docker validation. Keep standalone installers self-contained.

Run checks locally on the available machine. Keep image checks manual and
the Postgres suite conditional in `mise run check`. Preserve OS-specific
tests where the integration itself is OS-specific.

Build release packages for every target locally. Verify all packages and
smoke-test only those the host can execute natively.

## Consequences

Neither an emulator nor a second machine is a prerequisite. A remote Docker
daemon with a different CPU cannot be used for native validation. A
cross-build verifies packaging but leaves runtime behavior on that target
untested until someone runs the checks there.
