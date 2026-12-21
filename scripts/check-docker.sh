#!/usr/bin/env bash
# Exercise both Dockerfiles without a compose stack, credentials or enrollment.
set -euo pipefail
cd "$(dirname "$0")/.."

platform=$(scripts/platform.sh docker)
# Use docker build's context-local builder, even with a custom Buildx default.
unset BUILDX_BUILDER
tag="stage-check-$(LC_ALL=C tr -dc 'a-z0-9' </dev/urandom | head -c 10 || true)"
cleanup() { docker image rm "$tag-server" "$tag-worker" >/dev/null 2>&1 || true; }
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

smoke() {
  local image=$1 product=$2
  shift 2
  echo "check:docker: $product ($platform)"
  docker run --rm --network none --platform "$platform" "$@" "$image" version --json |
    node -e '
      const info = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
      if (info.product !== process.argv[1]) throw Error("Unexpected product: " + info.product);
      console.log(info.product, info.version);
    ' "$product"
}

docker build --platform "$platform" --load -t "$tag-server" .
smoke "$tag-server" stage

# The example installs a published release, independently of the checkout.
docker build --platform "$platform" --load -t "$tag-worker" \
  --build-arg "STAGE_VERSION=${STAGE_WORKER_VERSION:-0.1.19}" examples/worker
smoke "$tag-worker" worker --entrypoint stage
