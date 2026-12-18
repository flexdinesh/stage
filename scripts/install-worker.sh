#!/bin/sh
# Install the worker CLI. Use the full installer's release verification
# path, pinned to the same tag when a version is requested. Download the
# complete script before running it, including when this file is piped.
set -eu

fail() {
  printf 'stage worker install: %s\n' "$1" >&2
  exit "${2:-2}"
}

cli='' version=''
while [ $# -gt 0 ]; do
  case "$1" in
    --version)
      [ $# -ge 2 ] && [ -n "$2" ] || fail "--version needs a value"
      version=$2
      shift
      ;;
    --version=) fail "--version needs a value" ;;
    --version=*) version=${1#--version=} ;;
    --cli-name)
      [ $# -ge 2 ] || fail "--cli-name needs a value"
      cli=$2
      shift
      ;;
    --cli-name=*) cli=${1#--cli-name=} ;;
    -h | --help)
      printf '%s\n' 'Install Stage Worker for this user.' \
        '  sh install-worker.sh [--version X.Y.Z] [--cli-name NAME]' \
        'Then run stage worker join LINK and stage worker service start.'
      exit 0
      ;;
    *) fail "unknown option $1 (see install-worker.sh --help)" ;;
  esac
  shift
done

[ "$(id -u)" != 0 ] || fail "do not run the installer as root" 7
ref=main
set -- --worker
if [ -n "$version" ]; then
  version=${version#v}
  case "$version" in
    *[!0-9a-z.-]* | '') fail "invalid version '$version'" ;;
  esac
  ref=refs/tags/v$version
  set -- "$@" --version "$version"
fi
if [ -n "$cli" ]; then set -- "$@" --cli-name "$cli"; fi

repo=${STAGE_INSTALL_REPO:-flexdinesh/stage}
url="${STAGE_INSTALL_RAW:-https://raw.githubusercontent.com}/$repo/$ref/scripts/install.sh"
tmp=$(mktemp -d "${TMPDIR:-/tmp}/stage-worker-install.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
trap 'exit 130' INT TERM
if [ -z "${STAGE_INSTALL_NO_GH:-}" ] && command -v gh >/dev/null 2>&1 && gh auth status >/dev/null 2>&1; then
  gh api "repos/$repo/contents/scripts/install.sh?ref=$ref" -H 'Accept: application/vnd.github.raw' >"$tmp/install.sh" ||
    fail "could not download $url" 10
elif command -v curl >/dev/null 2>&1; then
  curl -fsSL --retry 2 --connect-timeout 15 -o "$tmp/install.sh" "$url" || fail "could not download $url" 10
elif command -v wget >/dev/null 2>&1; then
  wget -q -O "$tmp/install.sh" "$url" || fail "could not download $url" 10
else
  fail "curl, wget or gh is required" 7
fi
[ -s "$tmp/install.sh" ] || fail "empty installer at $url" 10
grep -qF -- '--worker' "$tmp/install.sh" || fail "this release predates Stage Worker. Choose a newer release." 7
sh "$tmp/install.sh" "$@"
