#!/usr/bin/env bash
# Print the native release target (host), check the development toolchain
# (tools), or print the Linux platform for the active Docker daemon (docker).
set -euo pipefail

fail() { echo "platform: $*" >&2; exit 1; }

case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin)
    os=darwin
    if [ "$(sysctl -in sysctl.proc_translated)" = 1 ]; then
      fail "running under Rosetta. Open a native arm64 terminal and retry."
    fi
    ;;
  *) fail "unsupported OS $(uname -s)" ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 node_arch=x64 ;;
  aarch64 | arm64) arch=arm64 node_arch=arm64 ;;
  *) fail "unsupported CPU $(uname -m), expected amd64 or arm64" ;;
esac

case "${1:-}" in
  host | tools)
    # Cross-compilation is scoped to individual builds in release.sh.
    if [ "$(go env GOHOSTARCH)" != "$arch" ] || [ "$(go env GOOS)" != "$os" ] || [ "$(go env GOARCH)" != "$arch" ]; then
      fail "expected native Go for $os/$arch. Check GOOS, GOARCH and your mise installation."
    fi
    if [ "$1" = tools ]; then
      actual=$(node -p process.arch)
      [ "$actual" = "$node_arch" ] || fail "Node is $actual. Install native $node_arch Node with mise."
    fi
    echo "$os-$arch"
    ;;
  docker)
    platform="linux/$arch"
    actual=$(docker version --format '{{.Server.Os}}/{{.Server.Arch}}') ||
      fail "Docker unavailable. Start Docker and check the active context."
    [ "$actual" = "$platform" ] ||
      fail "Docker daemon is $actual. Select a native $platform daemon."
    echo "$platform"
    ;;
  *) fail "usage: $0 host|tools|docker" ;;
esac
