# Releases

One release is one version and one commit for everything Stage ships: the
desktop app (`desktop/app`), the CLI/server bundled inside it and the
headless CLI/server for remote machines, with the web UI embedded in every
CLI/server binary. There are no separate desktop and server release
schedules. A release is built from an exact revision with the pinned
toolchain (`mise.toml`: Go, Node, pnpm, shellcheck; MyGo is a Go tool in
`desktop/app/go.mod`), then verified. Nothing in the repository uploads or
tags; installing and updating (`scripts/install.sh`, `stage update`,
`scripts/install-dev.sh`: [install.md](install.md)) read the contract below.

## Modes

| Command | What | Identity, version | Source | Output |
| --- | --- | --- | --- | --- |
| `mise run dist` | developer build | `stage-dev`, `0.0.0-dev.<branch>` (`0.0.0-dev.g<sha12>` detached); commit `-dirty` when the tree is | the working tree | `STAGE_DIST_OUT`, default `.scratch/dist/<version>` |
| `mise run release` | release build | `stage`, `X.Y.Z` from `mise run release:next` ([Versions](#versions)) | `git archive HEAD` in a temp dir (tracked files only), HEAD must have no uncommitted changes and no release tag | `STAGE_RELEASE_OUT`, default `.scratch/release/v<version>` |
| `mise run release:verify DIR=<dir>` | verify an asset directory | as built | | |

- `dist` builds this machine's targets (`TARGETS=host`, the default: `linux-<arch>`, or both darwin CLIs and `darwin-universal` on a Mac) or every target (`TARGETS=all`, which replaced `desktop:package`). It skips the DMG. An earlier `dist` in the same directory is replaced; any other non-empty directory is refused. It prints `version <v>` and `out <dir>` last. Pass the variables before the command (`TARGETS=all mise run dist`): `mise run dist TARGETS=all` builds only the host.
- `release` builds every CLI target and every desktop target. The macOS desktop is cross-built unsigned off a Mac (ad hoc on a Mac) and has no DMG; the installer signs it on the user's Mac ([macOS](#macos)).
- Releases are `X.Y.Z` only: no pre-releases, no build metadata. Developer versions (`0.0.0-dev.<branch>`) use lowercase letters, digits and dots, so package formats need no escaping.
- Both run `scripts/release.sh`, which builds, then `tools/release assemble` and `tools/release verify -smoke`. `scripts/release.sh` and `tools/release` (Go standard library only) are the whole implementation.

Both builds embed the web UI: `apps/web/dist` (`pnpm --filter @stage/web build`) is built once and copied into `server/internal/webui/dist` before the CLI/server is compiled (`CGO_ENABLED=0 -trimpath -ldflags "-s -w -X ..."`) for each target. The desktop's bundled CLI is the same file as the headless one for that target (byte for byte; a universal macOS CLI's two slices are the darwin binaries, apart from the code signature: on a Mac, MyGo ad-hoc signs the bundled CLI, which re-signs both slices, and verification ignores only `LC_CODE_SIGNATURE`, its blob and `__LINKEDIT`'s sizes).

## Versions

`mise run release:next` (`scripts/release.sh next`) prints the next release version, and `mise run release` builds that version; neither takes a version.

- `MAJOR.MINOR` comes from the `VERSION` file at the root (`0.1`). Bumping major or minor is a commit to that file.
- The patch comes from the tags: `X.Y.0` when no `vX.Y.*` tag exists, otherwise [svu](https://github.com/caarlos0/svu) (pinned in `mise.toml`) `svu patch --tag.pattern 'vX.Y.*'`, the highest such tag on any branch plus one.
- It refuses a `VERSION` below the latest `vX.Y.Z` tag and a HEAD that already has one (a commit is released once).

## Targets

| Target | Desktop | Headless | Built on |
| --- | --- | --- | --- |
| linux-amd64 | tar.gz (+ `install.sh`), deb, rpm, PKGBUILD | tar.gz | any machine |
| linux-arm64 | same | tar.gz | any machine (cross-compiled) |
| darwin-arm64, darwin-amd64 | (universal) | tar.gz | any machine (cross-compiled) |
| darwin-universal | tar.gz of the `.app` | | anywhere (unsigned off a Mac, ad hoc on a Mac) |

Linux desktop: glibc, GTK 3 and WebKitGTK 4.1 (the packages depend on them). macOS 12.0 or later. The headless CLI/server needs nothing (static, no GTK or WebKit). Windows is out of scope ([ADR 0001](adr/0001-desktop-shell.md)).

**A cross-compiled artifact is not natively validated.** Verification checks its contents, names, hashes and build stamp, but only the host's own targets are run.

## Assets

`<id>` is the identity (`stage` or `stage-dev`), `<slug>` is `<id>-desktop`, `<v>` the version, `<debv>`/`<rpmv>` the version with `-` as `~`.

| Asset | Kind | Bundled CLI (`cli.path`) |
| --- | --- | --- |
| `<id>-<v>-<os>-<arch>.tar.gz` | headless CLI/server: `<id>-<v>-<os>-<arch>/{stage,LICENSE,README.md}` | `<id>-<v>-<os>-<arch>/stage` |
| `<slug>-<v>-linux-<arch>.tar.gz` | desktop (MyGo's archive: the app executable, `bin/stage`, `LICENSE`, `.desktop` file) | `bin/stage` (next to the executable) |
| `<slug>_<debv>_<arch>.deb`, `<slug>-<rpmv>-1.<x86_64\|aarch64>.rpm` | desktop, installs to `/opt/<slug>` | `/opt/<slug>/bin/stage` |
| `<slug>-<v>-linux-<arch>.PKGBUILD` | desktop for Arch (`makepkg -si` next to the tarball and the two icons, renamed to `PKGBUILD`) | |
| `<slug>-256x256.png`, `<slug>-512x512.png` | the app icon at the sizes the PKGBUILD installs (`format: png`, linux, any arch, one copy per release) | |
| `<slug>-install.sh` | MyGo's per-user installer for the Linux tarball (`~/.local/<slug>.app`); not used by Stage's installer, which refuses to overwrite its desktop entry ([install.md](install.md#layout)) | |
| `<slug>-<v>-darwin-universal.tar.gz` | desktop: `<Name>.app` | `<Name>.app/Contents/Resources/bin/stage` |
| `<slug>-<v>.dmg` | desktop (signed, notarized releases only) | |
| `stage-release.json` | the manifest | |
| `checksums.txt` | `shasum -a 256` lines for every artifact | |

These names are the installer contract: change them only together with the installers. The desktop finds its CLI at `App.Path(PathResources)/bin/stage` (`Contents/Resources` on macOS, the executable's directory on Linux).

## Manifest

`stage-release.json` (schema 1):

```json
{
  "schema": 1,
  "name": "stage",
  "version": "0.1.0",
  "commit": "<40 hex, -dirty only for dev>",
  "date": "<commit date, RFC 3339>",
  "identity": "stage",
  "channel": "stable",
  "compatibility": {
    "apiVersion": 1,
    "macos": {"minimum": "12.0"},
    "linux": {"libc": "glibc", "desktopDepends": ["libgtk-3-0", "libwebkit2gtk-4.1-0"]},
    "note": "The desktop app and its bundled CLI are one build. Clients accept a server with the same apiVersion; another version shows a skew banner."
  },
  "artifacts": [
    {"name": "stage-0.1.0-linux-amd64.tar.gz", "kind": "cli", "format": "tar.gz", "os": "linux", "arch": "amd64",
     "size": 123, "sha256": "...", "cli": {"path": "stage-0.1.0-linux-amd64/stage", "sha256": "..."}}
  ],
  "omitted": [{"kind": "desktop", "os": "darwin", "arch": "universal", "reason": "needs a Mac with Developer ID signing and notarization (...)"}]
}
```

- `kind`: `cli`, `desktop` or `installer`; `format`: `tar.gz`, `deb`, `rpm`, `pkgbuild`, `png`, `dmg` or `sh`; `arch`: `amd64`, `arm64`, `universal`, or absent for any.
- `channel` is `stable` (identity `stage`, never dirty) or `dev` (identity `stage-dev`).
- `apiVersion` comes from running this machine's CLI (`stage version --json`); every binary of a build shares it.
- `cli.sha256` pins the bundled CLI, so an installer can check what it puts on `PATH` matches the headless binary.

## Build stamp

Go leaves `-ldflags` out of the build info under `-trimpath`, so release builds link a stamp into every CLI/server (`buildinfo.Stamp`) and desktop executable (`main.appBuild`):

```
stage-build/1 identity=<id> version=<v> commit=<sha>;
```

Verification reads it from binaries it cannot run (other architectures, each slice of a universal binary). `stage version --json` reports it as `build`, and the desktop's selfcheck does too. Unstamped builds (`go build`, `mise run build`) have none.

## Verification

`tools/release verify [-smoke] DIR` (run by `dist` and `release`):

- the manifest is valid, `checksums.txt` and the directory list exactly its artifacts, and every size and SHA-256 matches;
- every name is the one the contract above derives;
- every CLI/server and desktop executable carries this build's stamp; each bundled CLI is the headless binary for its target (universal: both slices, signature aside);
- deb control (`Package`, `Version`, `Architecture`), PKGBUILD (`pkgver`, source, checksum) and `Info.plist` (`CFBundleShortVersionString`, `CFBundleVersion`) carry the version;
- every tar.gz and the deb payload hold `LICENSE` and no denied path: `.env*`, `*.db`, `*.db-wal`, `*.db-shm`, `*.sqlite*`, `*.key`, `*.pem`, `*.p12`, `*.pfx`, SSH keys, `service.env`, `.netrc`, `.npmrc`, or anything under `.scratch`, `.git`, `node_modules`, `.mygo`. The rpm packs the same staged files as the tarball and deb and is checked by name and hash only;
- `-smoke`, for this machine's targets: the headless `stage version --json`; `stage serve` on a temp socket with a temp `HOME`, XDG dirs and data dir and fake T3 (`/api/health` identity, version, commit, apiVersion, and `/` serving the embedded web app); and the desktop app with `STAGE_DESKTOP_SELFCHECK=1`, which resolves `<resources>/bin/stage` as the launcher does, runs it and exits before any window, lock or service (it needs no display).

Release builds also exclude local state by construction: they build from `git archive HEAD`, so `.env`, `.env.dev`, `.scratch` (dev databases), build outputs and keys never reach the build tree.

### Developer vs release builds

| | `dist` | `release` |
| --- | --- | --- |
| Layout, names, checksums, stamps, bundled CLI, denylist, licenses | verified | verified |
| Identity | `stage-dev` (own app id, CLI identity, service, socket, data dir) | `stage` |
| Exact clean revision | no (working tree, `-dirty` marked) | yes (`git archive HEAD`) |
| macOS signing, notarization, DMG | ad hoc on a Mac; unsigned when cross-built; no DMG | same; the installer signs ad hoc ([macOS](#macos)) |
| Run natively | host targets only | host targets only (the workflow: linux-amd64) |
| Signatures | none | none |

## Integrity and updates

Releases are not signed. `checksums.txt` and the manifest's hashes catch a corrupted download, not a tampered release: trust rests on the GitHub account and HTTPS (as Zero does). Updates are explicit: `stage update` (or the install script again) verifies the release and runs its own `stage install` ([install.md](install.md)). MyGo's signed self-update (`updates` in `mygo.config.ts`, an Ed25519 key) is deliberately not configured; turning it on later needs a key the maintainer owns, and apps installed before then reinstall once.

The repository is public: release assets download anonymously.

## macOS

There is no Developer ID yet. Releases ship the macOS desktop unsigned (`<slug>-<v>-darwin-universal.tar.gz`, no DMG), and `stage install` signs it ad hoc on the user's Mac: after verifying the staged app and before its selfcheck, it runs `/usr/bin/codesign --force --sign -` on the outer bundle (not `--deep`, so the bundled CLI keeps its Go linker signature and the manifest's sha256), then `codesign --verify --strict`. A signing failure stops the install with nothing changed. It skips signing when `codesign -dv` reports a Team ID, so a Developer ID-signed release later needs no installer change.

The only supported Mac channels are `scripts/install.sh` and `stage update` (also `--from` a directory): curl and the installer's own unpacking set no quarantine attribute, so Gatekeeper never assesses the app. A browser download of the tarball, or the app copied to another Mac, is quarantined and blocked; reinstall with the script instead. The ad hoc signature changes every build, so macOS may ask again for permissions (notifications, login item) after an update, and managed Macs that allow only identified developers block the app.

With a Developer ID later (an organization's): sign the app and its `bin/stage` with the hardened runtime and notarize in CI (for example `rcodesign` on the Linux runner), add a DMG, and drop the ad hoc wording here. Credentials stay in CI secrets or a keychain, never in the repository.

## Publishing (manual)

The maintainer creates releases. Two equivalent ways:

1. **GitHub Actions**, `release` workflow (`.github/workflows/release.yml`), Run workflow on `main`; its one optional input, `commit`, is a SHA (7 to 40 lowercase hex digits) of a commit on `main` to release, and empty releases the head of `main`. It refuses a SHA that is unknown, ambiguous, not an ancestor of `main`, or not a descendant of the latest `vX.Y.Z` tag (no rollback under a new version), and checks the commit out before installing tools, so the build uses that commit's `mise.toml` and scripts. The run is titled `release <commit>` (the input, or `main`'s SHA; a dispatch carries no commit message), and its summary shows the version, short SHA and commit subject. It computes the version ([Versions](#versions)), refuses an existing tag or release, builds that exact commit with `mise run release` on ubuntu-24.04 (Linux desktop + every headless CLI; the linux-amd64 smoke runs there), and **publishes** release `v<version>` (latest) targeting the commit with every asset and generated notes; publishing creates the tag. Runs are serialized (`concurrency`), and a failed run creates no tag, so it reserves no version. It needs no secrets. It has no other triggers.
2. **Locally**, from a clean `main`: `mise run release` (prints `version <v>`), then `gh release create v<v> --latest --target "$(git rev-parse HEAD)" --generate-notes .scratch/release/v<v>/*`.

Never rebuild a published version: publish a new patch instead.

## For successors

- The installer ([install.md](install.md)) reads `stage-release.json` and `checksums.txt` (exactly the manifest's artifacts), picks the headless archive or this platform's desktop tar.gz, and checks the unpacked CLI against `cli.path`/`cli.sha256`. `scripts/install.sh` derives the asset names above and the CLI member (`<id>-<v>-<os>-<arch>/stage`, `bin/stage`, `Stage.app/Contents/Resources/bin/stage`). `scripts/install-dev.sh` uses `STAGE_DIST_OUT`.
- In-app updates, if wanted later, call the same authority (`stage update`); MyGo's own updater stays off (it would swap the bundle without restarting the service). Signing needs a key and a signature check in `stage install`. Workers already update through it when their main server asks ([ADR 0015](adr/0015-worker-updates.md)).
- The macOS desktop is cross-built and never run natively by a release; installs on a Mac validate it (`codesign --verify`, then the selfcheck).
