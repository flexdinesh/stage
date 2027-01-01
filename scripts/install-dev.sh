#!/bin/sh
# Installs Stage Dev (identity stage-dev) built from an exact commit
# (docs/development.md). With no SHA it fetches origin and builds the
# latest origin/main; a SHA must be a full 40-hex commit that origin has.
# The commit is built in a temporary detached git worktree (this checkout
# is never changed) with `mise run dist`, then the built stage-dev CLI runs
# `stage-dev install --from` on it, exactly as a release install does.
# --working-tree builds this checkout's working tree instead (dirty marked).
# Piped (curl ... | sh), with no checkout, it builds from a cached bare
# clone of $STAGE_DEV_REPO (default the GitHub repository, with gh's
# credentials when gh is logged in). Stage Dev has its own app, CLI,
# service, socket and data dir, and never touches the stable install.
# Rerun it to update.
#
#   scripts/install-dev.sh [--headless | --worker] [--no-service] [--cli-name NAME] [--check] [--force] [--working-tree | SHA]
#   curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install-dev.sh | sh -s -- [options] [SHA]
set -eu

usage() {
  cat <<'EOF'
Installs Stage Dev built from an exact commit (docs/development.md).

  scripts/install-dev.sh [--headless | --worker] [--no-service] [--cli-name NAME] [--check] [--force] [--working-tree | SHA]
  curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install-dev.sh | sh -s -- [options] [SHA]

  SHA             full 40-character commit origin has (default: origin/main)
  --headless      CLI/server only (no desktop app)
  --worker        worker and agent CLI only (no server or desktop app)
  --no-service    headless: a first install does not start the server service
  --cli-name NAME the CLI's name in ~/.local/bin (default stage-dev)
  --check         run mise run check before building
  --force         rebuild even if that commit is installed
  --working-tree  build this checkout's working tree (checkout runs only)

Piped, it builds from a cached clone of $STAGE_DEV_REPO
(default https://github.com/flexdinesh/stage.git).
EOF
}

# fail MESSAGE [CODE [FIX]]: report and exit. A worker update reads the reason
# from $STAGE_INSTALL_RESULT (docs/install.md "Exit codes").
fail() {
  printf 'install-dev: %s\n' "$1" >&2
  if [ -n "${STAGE_INSTALL_RESULT:-}" ]; then
    printf '{"ok":false,"code":%s,"message":"%s","fix":"%s"}\n' "${2:-1}" "$(json "$1")" "$(json "${3:-}")" >"$STAGE_INSTALL_RESULT" || true
  fi
  exit "${2:-1}"
}
# json TEXT: TEXT as the inside of a JSON string.
json() { printf '%s' "$1" | tr '\n\t' '  ' | sed 's/[\\"]/\\&/g'; }
say() { printf 'install-dev: %s\n' "$1"; }

MODE=desktop CLI_NAME='' CHECK=0 FORCE=0 WORKING_TREE=0 SHA='' NO_SERVICE=0
while [ $# -gt 0 ]; do
  case "$1" in
    --headless | --worker)
      [ "$MODE" = desktop ] || fail "choose one installation mode" 2
      MODE=${1#--}
      ;;
    --no-service) NO_SERVICE=1 ;;
    --cli-name)
      [ $# -ge 2 ] || fail "--cli-name needs a value" 2
      CLI_NAME=$2
      shift
      ;;
    --check) CHECK=1 ;;
    --force) FORCE=1 ;;
    --working-tree) WORKING_TREE=1 ;;
    -h | --help)
      usage
      exit 0
      ;;
    -*) fail "unknown option $1" 2 ;;
    *)
      [ -z "$SHA" ] || fail "only one SHA" 2
      SHA=$1
      ;;
  esac
  shift
done

if [ "$MODE" = worker ] && [ "$NO_SERVICE" = 1 ]; then
  fail "--no-service applies only to a headless server" 2
fi
if [ "$WORKING_TREE" = 1 ] && [ -n "$SHA" ]; then
  fail "--working-tree builds this checkout and takes no SHA" 2
fi
# Only a full lowercase hex SHA ever reaches git: no refs, ranges or options.
if [ -n "$SHA" ]; then
  SHA=$(printf '%s' "$SHA" | tr 'ABCDEF' 'abcdef')
  case "$SHA" in
    *[!0-9a-f]*) fail "SHA must be a full 40-character commit hash, not $SHA" 2 ;;
  esac
  [ "${#SHA}" -eq 40 ] || fail "SHA must be a full 40-character commit hash, not $SHA" 2
fi

[ "$(id -u)" != 0 ] || fail "do not run as root" 7
command -v mise >/dev/null 2>&1 || fail "mise is required (https://mise.jdx.dev)" 7 "install mise with \`curl https://mise.run | sh\`"
command -v git >/dev/null 2>&1 || fail "git is required" 7 "install git with this machine's package manager"

case "$(uname -s)" in
  Linux) OS=linux ;;
  Darwin) OS=darwin ;;
  *) fail "unsupported OS $(uname -s)" 7 ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) ARCH=amd64 ;;
  aarch64 | arm64) ARCH=arm64 ;;
  *) fail "unsupported CPU $(uname -m)" 7 ;;
esac

BASE="${XDG_CACHE_HOME:-$HOME/.cache}/stage-install-dev"

# Checkout mode only when $0 is this script inside a git checkout. Piped,
# $0 is the shell, so the current directory's repository is never used.
REPO='' PIPED=1
case "$0" in
  install-dev.sh | */install-dev.sh)
    if [ -f "$0" ]; then
      SELF=$(cd "$(dirname "$0")/.." && pwd)
      if REPO=$(git -C "$SELF" rev-parse --show-toplevel 2>/dev/null); then PIPED=0; fi
    fi
    ;;
esac
GH_CRED=0
if [ "$PIPED" = 1 ]; then
  [ "$WORKING_TREE" = 0 ] || fail "--working-tree needs a checkout; run scripts/install-dev.sh from one" 2
  REPO="$BASE/repo.git"
  URL=${STAGE_DEV_REPO:-https://github.com/flexdinesh/stage.git}
  if command -v gh >/dev/null 2>&1 && gh auth status >/dev/null 2>&1; then GH_CRED=1; fi
fi

# cgit: git with gh's credentials in piped mode when gh is logged in (the
# repository may be private); plain git otherwise.
cgit() {
  if [ "$GH_CRED" = 1 ]; then
    git -c credential.helper= -c 'credential.helper=!gh auth git-credential' "$@"
  else
    git "$@"
  fi
}

RECORD="$HOME/.local/lib/stage-dev/install.json"
WANT_CLI=${CLI_NAME:-stage-dev}

# field NAME: a string field of the install record ("" when absent).
field() {
  [ -f "$RECORD" ] || return 0
  sed -n "s/^  \"$1\": \"\(.*\)\",\{0,1\}\$/\1/p" "$RECORD" | head -n1
}

# A mode switch is refused by the installer anyway; refuse before building.
if [ -f "$RECORD" ] && [ "$(field mode)" != "$MODE" ]; then
  fail "Stage Dev is installed in $(field mode) mode; run scripts/uninstall-dev.sh first, then install in $MODE mode" 7 "run \`scripts/uninstall-dev.sh\`, then install again"
fi

TMP='' WT=''
cleanup() {
  if [ -n "$WT" ] && [ -d "$WT" ]; then
    if ! git -C "$REPO" worktree remove --force "$WT" >/dev/null 2>&1; then
      rm -rf "$WT"
      git -C "$REPO" worktree prune >/dev/null 2>&1 || true
    fi
  fi
  if [ -n "$TMP" ]; then rm -rf "$TMP"; fi
}
trap cleanup EXIT
trap 'exit 130' INT TERM

mkdir -p "$BASE"
TMP=$(mktemp -d "$BASE/build.XXXXXX")

if [ "$PIPED" = 1 ]; then
  # A bare cache clone whose origin maps to refs/remotes/origin/*, so the
  # rest is the same as in a checkout. Reused (fetched) by later runs.
  [ -d "$REPO" ] || git init --quiet --bare "$REPO" || fail "could not create $REPO"
  if ! have=$(git -C "$REPO" remote get-url origin 2>/dev/null); then
    git -C "$REPO" remote add origin "$URL" || fail "could not set origin in $REPO"
  elif [ "$have" != "$URL" ]; then
    git -C "$REPO" remote set-url origin "$URL" || fail "could not set origin in $REPO"
  fi
fi

if [ "$WORKING_TREE" = 0 ]; then
  git -C "$REPO" remote get-url origin >/dev/null 2>&1 || fail "$REPO has no origin remote" 7
  cgit -C "$REPO" fetch --quiet origin ||
    fail "git fetch origin failed; nothing was built (local refs are never used instead)" 10 "check that this machine can reach GitHub; a private repository needs \`gh auth login\`"
  if [ -z "$SHA" ]; then
    SHA=$(git -C "$REPO" rev-parse --verify --quiet 'refs/remotes/origin/main^{commit}') ||
      fail "origin has no main branch" 10
  else
    # Origin must have it: an origin branch contains it, or origin serves it
    # to an empty repo (a fetch into this one is a no-op for objects it
    # already has, so it cannot tell a local-only commit apart).
    if ! git -C "$REPO" cat-file -e "$SHA^{commit}" 2>/dev/null ||
      [ -z "$(git -C "$REPO" for-each-ref --contains "$SHA" refs/remotes/origin 2>/dev/null)" ]; then
      git init --quiet "$TMP/probe" || fail "could not create $TMP/probe"
      cgit -C "$TMP/probe" fetch --quiet --depth=1 "$(git -C "$REPO" remote get-url origin)" "$SHA" 2>/dev/null ||
        fail "origin has no commit $SHA (push it first, or check the hash)" 10
      rm -rf "$TMP/probe"
      cgit -C "$REPO" fetch --quiet origin "$SHA" 2>/dev/null || fail "could not fetch $SHA from origin" 10
    fi
    git -C "$REPO" cat-file -e "$SHA^{commit}" 2>/dev/null || fail "$SHA is not a commit" 10
  fi
  say "commit $SHA"

  if [ "$FORCE" = 0 ] && [ "$(field commit)" = "$SHA" ] && [ "$(field cliName)" = "$WANT_CLI" ]; then
    say "Stage Dev $(field version) ($SHA) is already installed ($MODE mode); --force rebuilds it"
    exit 0
  fi

  # The build interface this script drives: mise run dist with
  # STAGE_DIST_OUT, and stage install --from.
  if ! git -C "$REPO" cat-file -e "$SHA:server/internal/install/install.go" 2>/dev/null ||
    ! git -C "$REPO" grep -q -F '[tasks.dist]' "$SHA" -- mise.toml 2>/dev/null ||
    ! git -C "$REPO" grep -q -F 'STAGE_DIST_OUT' "$SHA" -- scripts/release.sh 2>/dev/null; then
    fail "commit $SHA predates the dev-install build interface (mise run dist + stage install --from); pick a newer commit" 7
  fi
  # --no-service reaches the commit's CLI only when it knows the flag.
  if [ "$NO_SERVICE" = 1 ] && ! git -C "$REPO" grep -q -F '"no-service"' "$SHA" -- server/internal/cli/install.go 2>/dev/null; then
    fail "commit $SHA predates --no-service (its install never starts the service); rerun without it" 7
  fi
  if [ "$MODE" = worker ] && ! git -C "$REPO" grep -q -F STAGE_DIST_WORKER_ONLY "$SHA" -- scripts/release.sh 2>/dev/null; then
    fail "commit $SHA predates the dedicated worker build; pick a newer commit" 7
  fi
fi

OUT="$TMP/dist"
mkdir "$OUT" "$TMP/cli"

if [ "$WORKING_TREE" = 1 ]; then
  SRC=$REPO
else
  WT="$TMP/src"
  # No hooks: a checkout hook must not run in (or change) the build tree.
  git -C "$REPO" -c core.hooksPath=/dev/null worktree add --quiet --detach "$WT" "$SHA" ||
    fail "could not create a worktree at $SHA"
  SRC=$WT
fi

# A worker-only build needs Go. Only --check requests the full toolchain.
PREFIX=stage-dev WORKER_ONLY=0
if [ "$MODE" = worker ]; then PREFIX=stage-dev-worker WORKER_ONLY=1; fi

# without_mise_tools: PATH less mise's own directories: the tools of an
# activated mise and its shims. mise puts the pinned tools where it finds
# those, so a system Go ahead of them would run with the pinned Go's GOROOT
# and fail to compile; without them the pinned tools come first.
without_mise_tools() {
  (
    data="${MISE_DATA_DIR:-${XDG_DATA_HOME:-$HOME/.local/share}/mise}"
    out='' IFS=:
    set -f
    for dir in $PATH; do
      case "$dir" in
        "$data"/installs/* | "$data"/shims) ;;
        *) out="$out${out:+:}$dir" ;;
      esac
    done
    printf '%s' "$out"
  )
}

# Pinned toolchain, optional checks, then the build. The temp worktree is
# trusted for these commands only (no persistent mise trust). Chained with
# && because set -e does not apply inside a subshell tested with ||.
(
  PATH=$(without_mise_tools) && export PATH
  cd "$SRC" && export MISE_TRUSTED_CONFIG_PATHS="$SRC" &&
    if [ "$WORKER_ONLY" = 1 ] && [ "$CHECK" = 0 ]; then
      mise install go && STAGE_DIST_OUT="$OUT" STAGE_DIST_WORKER_ONLY=1 mise run --skip-tools dist
    else
      mise install &&
        { [ "$CHECK" = 0 ] || mise run check; } &&
        STAGE_DIST_OUT="$OUT" STAGE_DIST_WORKER_ONLY="$WORKER_ONLY" mise run dist
    fi
) || fail "build failed; Stage Dev was not changed"

VERSION=$(sed -n 's/^  "version": "\(.*\)",$/\1/p' "$OUT/stage-release.json" | head -n1)
COMMIT=$(sed -n 's/^  "commit": "\(.*\)",$/\1/p' "$OUT/stage-release.json" | head -n1)
[ -n "$VERSION" ] || fail "no version in $OUT/stage-release.json"
if [ "$WORKING_TREE" = 0 ] && [ "$COMMIT" != "$SHA" ]; then
  fail "the build is of $COMMIT, not $SHA (did the build change tracked files?); Stage Dev was not changed"
fi
TARBALL="$OUT/$PREFIX-$VERSION-$OS-$ARCH.tar.gz"
MEMBER="$PREFIX-$VERSION-$OS-$ARCH/stage"
[ -f "$TARBALL" ] || fail "dist built no $TARBALL"
tar -xzf "$TARBALL" -C "$TMP/cli" "$MEMBER" || fail "could not unpack $TARBALL"

set -- install --from "$OUT" "--$MODE"
if [ -n "$CLI_NAME" ]; then set -- "$@" --cli-name "$CLI_NAME"; fi
if [ "$NO_SERVICE" = 1 ]; then set -- "$@" --no-service; fi
rc=0
"$TMP/cli/$MEMBER" "$@" || rc=$?
[ "$rc" = 0 ] || exit "$rc"

if [ "$WORKING_TREE" = 0 ]; then
  [ "$(field commit)" = "$SHA" ] || fail "installed, but the install record names commit $(field commit), not $SHA"
  say "Stage Dev $VERSION ($SHA) installed"
fi
