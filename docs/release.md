# Releases

Each release builds Stage and Stage Worker from the same commit with the
same version. Stage bundles the CLI/server in the desktop app and ships it
separately for headless servers. Stage Worker ships its own CLI with the
worker runtime and agent tools. Both products install a command named
`stage`. The [installers](install.md) select the archive by product and
platform. The build uses the pinned toolchain in `mise.toml` and MyGo in
`desktop/app/go.mod`.

## Modes

| Command | What | Identity, version | Source | Output |
| --- | --- | --- | --- | --- |
| `mise run dist` | developer build | `stage-dev`, `0.0.0-dev.<branch>` (`0.0.0-dev.g<sha12>` detached); commit `-dirty` when the tree is | the working tree | `STAGE_DIST_OUT`, default `.scratch/dist/<version>` |
| `mise run release` | release build | `stage`, `X.Y.Z` from `mise run release:next` ([Versions](#versions)) | `git archive HEAD` in a temp dir (tracked files only), HEAD must have no uncommitted changes and no release tag | `STAGE_RELEASE_OUT`, default `.scratch/release/v<version>` |
| `mise run release:verify DIR=<dir>` | verify an asset directory | as built | | |

- `dist` builds this machine's targets (`TARGETS=host`, the default: `linux-<arch>`, or both darwin CLIs and `darwin-universal` on a Mac) or every target (`TARGETS=all`, which replaced `desktop:package`). It skips the DMG. An earlier `dist` in the same directory is replaced; any other non-empty directory is refused. It prints `version <v>` and `out <dir>` last. Pass the variables before the command (`TARGETS=all mise run dist`): `mise run dist TARGETS=all` builds only the host.
- `STAGE_DIST_WORKER_ONLY=1 mise run dist` builds and verifies just the worker for the host architecture, or all four worker targets with `TARGETS=all`. It skips pnpm, the web UI, server and desktop builds. The resulting manifest omits desktop dependencies.
- `release` builds every server, worker and desktop target. The macOS desktop is cross-built unsigned off a Mac (ad hoc on a Mac) and has no DMG. The installer signs it on the user's Mac ([macOS](#macos)).
- Releases are `X.Y.Z` only: no pre-releases, no build metadata. Developer versions (`0.0.0-dev.<branch>`) use lowercase letters, digits and dots, so package formats need no escaping.
- Both run `scripts/release.sh`, which builds, then `tools/release assemble` and `tools/release verify -smoke`. `scripts/release.sh` and `tools/release` (Go standard library only) are the whole implementation.

The worker builds from `server/cmd/stage-worker` with Go alone. For
`server/cmd/stage`, the script first builds `apps/web/dist` once and copies it
to `server/internal/webui/dist` for embedding. Both Go binaries use
`CGO_ENABLED=0`, `-trimpath` and `-ldflags "-s -w -X ..."`. The desktop
bundles the headless server binary for its target. On macOS MyGo also
signs the two slices of the universal CLI. Verification ignores only
`LC_CODE_SIGNATURE`, its blob and `__LINKEDIT`'s sizes.

## Versions

`mise run release:next` (`scripts/release.sh next`) prints the next release version, and `mise run release` builds that version; neither takes a version.

- `MAJOR.MINOR` comes from the `VERSION` file at the root (`0.1`). Bumping major or minor is a commit to that file.
- The patch comes from the tags: `X.Y.0` when no `vX.Y.*` tag exists, otherwise [svu](https://github.com/caarlos0/svu) (pinned in `mise.toml`) `svu patch --tag.pattern 'vX.Y.*'`, the highest such tag on any branch plus one.
- It refuses a `VERSION` below the latest `vX.Y.Z` tag and a HEAD that already has one (a commit is released once).

## Targets

| Target | Desktop | Headless server | Worker | Built on |
| --- | --- | --- | --- | --- |
| linux-amd64 | tar.gz (+ `install.sh`), deb, rpm, PKGBUILD | tar.gz | tar.gz | any machine |
| linux-arm64 | same | tar.gz | tar.gz | any machine |
| darwin-arm64, darwin-amd64 | (universal) | tar.gz | tar.gz | any machine |
| darwin-universal | tar.gz of the `.app` | | | anywhere (unsigned off a Mac, ad hoc on a Mac) |

Linux desktop: glibc, GTK 3 and WebKitGTK 4.1 (the packages depend on them). macOS 12.0 or later. The headless CLI/server needs nothing (static, no GTK or WebKit). Windows is out of scope ([ADR 0001](adr/0001-desktop-shell.md)).

**A cross-compiled artifact is not natively validated.** Verification checks its contents, names, hashes and build stamp, but only the host's own targets are run.

## Assets

`<id>` is the identity (`stage` or `stage-dev`), `<slug>` is `<id>-desktop`, `<v>` the version, `<debv>`/`<rpmv>` the version with `-` as `~`.

| Asset | Kind | Bundled CLI (`cli.path`) |
| --- | --- | --- |
| `<id>-<v>-<os>-<arch>.tar.gz` | headless CLI/server: `<id>-<v>-<os>-<arch>/{stage,LICENSE,README.md}` | `<id>-<v>-<os>-<arch>/stage` |
| `<id>-worker-<v>-<os>-<arch>.tar.gz` | worker CLI, LICENSE and README.md | `<id>-worker-<v>-<os>-<arch>/stage` |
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
     "size": 123, "sha256": "...", "cli": {"path": "stage-0.1.0-linux-amd64/stage", "sha256": "..."}},
    {"name": "stage-worker-0.1.0-linux-amd64.tar.gz", "kind": "worker", "format": "tar.gz", "os": "linux", "arch": "amd64",
     "size": 123, "sha256": "...", "cli": {"path": "stage-worker-0.1.0-linux-amd64/stage", "sha256": "..."}}
  ],
  "omitted": [{"kind": "desktop", "os": "darwin", "arch": "universal", "reason": "needs a Mac with Developer ID signing and notarization (...)"}]
}
```

- `kind` is `cli`, `worker`, `desktop` or `installer`. Formats include `tar.gz`, `deb`, `rpm`, `pkgbuild`, `png`, `dmg` and `sh`. The `arch` field is `amd64`, `arm64`, `universal`, or absent for any.
- `channel` is `stable` (identity `stage`, never dirty) or `dev` (identity `stage-dev`).
- `apiVersion` comes from `stage version --json` on each native CLI. The worker and server must agree.
- `cli.sha256` pins the executable inside each archive. The installer checks that the file it puts on `PATH` matches the selected product.

## Build stamp

Go leaves `-ldflags` out of the build info under `-trimpath`, so release builds link a stamp into every CLI (`buildinfo.Stamp`) and desktop executable (`main.appBuild`). The server and desktop use the first form. The worker uses the second.

```
stage-build/1 identity=<id> version=<v> commit=<sha>;
stage-build/1 identity=<id> version=<v> commit=<sha> product=worker;
```

Verification reads it from binaries it cannot run (other architectures, each slice of a universal binary). `stage version --json` reports it as `build`, and the desktop's selfcheck does too. Unstamped builds (`go build`, `mise run build`) have none.

## Verification

`tools/release verify [-smoke] DIR` (run by `dist` and `release`):

- the manifest is valid, `checksums.txt` and the directory list exactly its artifacts, and every size and SHA-256 matches;
- every name is the one the contract above derives;
- every executable carries the expected product stamp. Each desktop CLI matches its headless server for that target (both slices of a universal binary, signature aside).
- `-smoke` checks the native worker's version, product and API version. In an isolated home, `stage worker status --json` must report an unjoined worker and exit 4.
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

The maintainer normally releases locally on Linux or macOS. Both build
all targets and smoke-test the host's native packages. No second machine
or CI run is required ([ADR 0036](adr/0036-native-tooling.md)).

From a clean, up-to-date `main` with release tags, run `mise run release`.
Review the verification output and the printed version `<v>`. When ready
to publish, run `gh release create v<v> --latest --target "$(git rev-parse HEAD)" --generate-notes .scratch/release/v<v>/*`.

### Optional manual workflow

In GitHub Actions, run the `release` workflow (`.github/workflows/release.yml`) on `main`. Its optional `commit` is a SHA (7 to 40 lowercase hex digits) on `main`. An empty input releases the head of `main`. The workflow rejects unknown SHAs, commits outside `main` and commits older than the latest release tag. It checks out the revision before installing tools so the build uses that commit's `mise.toml` and scripts. The run title names the commit and the summary shows the version, short SHA and commit subject. After computing the [version](#versions) and refusing an existing tag or release, it runs `mise run release` on ubuntu-24.04. This builds every desktop, server and worker target and smoke-tests the linux-amd64 artifacts. It **publishes** `v<version>` (latest) targeting the commit with every asset and generated notes. Publishing creates the tag. Runs are serialized and a failed run reserves no version. The workflow needs no additional secrets and has no other triggers.

Never rebuild a published version: publish a new patch instead.

## For successors

- The [installers](install.md) read `stage-release.json` and `checksums.txt`, select the platform archive and check the unpacked CLI against `cli.path` and `cli.sha256`. `scripts/install-worker.sh` selects the worker archive through `scripts/install.sh`. `scripts/install-dev.sh` uses `STAGE_DIST_OUT`.
- In-app updates, if wanted later, call the same authority (`stage update`); MyGo's own updater stays off (it would swap the bundle without restarting the service). Signing needs a key and a signature check in `stage install`. Workers already update through it when their main server asks ([ADR 0015](adr/0015-worker-updates.md)).
- On macOS, release verification runs the universal desktop selfcheck on the host CPU. Linux builds verify the archive without running the app. Mac installs also validate it (`codesign --verify`, then the selfcheck).
