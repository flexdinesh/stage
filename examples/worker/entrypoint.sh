#!/bin/sh
# Start a Stage worker on every boot (ADR 0034):
#   1. join with the enrollment key: a no-op once joined; a removed or rebuilt
#      machine with the same identity comes back as the same machine;
#   2. run the worker in the foreground;
#   3. connect the harnesses in STAGE_CONNECT, skipping connected ones.
#
# Environment:
#   STAGE_JOIN_URL         the main server (its STAGE_PUBLIC_URL), required
#   STAGE_JOIN_KEY_FILE    the enrollment key file (a mounted secret)
#   STAGE_WORKER_ID        optional stable identity (a pod name, an instance
#                          id); needed when the data dir is not a volume
#   STAGE_WORKER_LABEL     optional machine name (default: the host name)
#   STAGE_LOCAL_HARNESSES  1 lets Claude Code and Codex run here
#   STAGE_CONNECT          optional setup actions, ";"-separated, each
#                          "KIND ACTION [FIELD=VALUE|FIELD=@FILE ...]", e.g.
#                          "opencode connect-local; t3 pair code=@/run/secrets/t3-code"
set -eu

: "${STAGE_JOIN_URL:?set STAGE_JOIN_URL to the main server URL}"

if [ -n "${STAGE_WORKER_LABEL:-}" ]; then
  stage worker join --label "$STAGE_WORKER_LABEL"
else
  stage worker join
fi

stage worker run &
worker=$!
trap 'kill -TERM "$worker" 2>/dev/null || true' TERM INT

if [ -n "${STAGE_CONNECT:-}" ]; then
  old_ifs=$IFS
  IFS=';'
  for step in $STAGE_CONNECT; do
    IFS=$old_ifs
    # shellcheck disable=SC2086 # split the step into KIND ACTION FIELDS
    set -- $step
    if [ $# -ge 2 ]; then
      kind=$1
      shift
      stage worker harness "$kind" run "$@" --if-disconnected --wait 3m ||
        echo "stage-worker: could not run '$step'; set it up in Settings > Connections" >&2
    fi
    IFS=';'
  done
  IFS=$old_ifs
fi

# Stay up with the worker; a stop signal reaches it through the trap.
status=0
wait "$worker" || status=$?
# wait returns early when the trap fires: collect the worker's own exit.
if kill -0 "$worker" 2>/dev/null; then
  wait "$worker" || status=$?
fi
exit "$status"
