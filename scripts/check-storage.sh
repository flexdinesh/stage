#!/usr/bin/env bash
# check:storage (mise run check): the Postgres pin. The image in
# examples/postgres/compose.yaml must be STAGE_PG_IMAGE (mise.toml [env]),
# the tag check:postgres runs. The storage suites run in check:go.
#
# Run from the repository root (mise does).
set -euo pipefail

cd "$(dirname "$0")/.."

: "${STAGE_PG_IMAGE:?STAGE_PG_IMAGE is unset (defined in mise.toml [env]; run via mise)}"
compose=examples/postgres/compose.yaml
images=$(sed -n -E 's/^[[:space:]]+image:[[:space:]]*["'\'']?([^"'\''[:space:]#]+).*/\1/p' "$compose")
if [ "$images" != "$STAGE_PG_IMAGE" ]; then
  echo "check:storage: $compose must use exactly one image, STAGE_PG_IMAGE ($STAGE_PG_IMAGE); found: ${images:-none}" >&2
  exit 1
fi
echo "check:storage: Postgres pin: $compose uses $STAGE_PG_IMAGE"
