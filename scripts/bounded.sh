#!/usr/bin/env bash
# bounded.sh COMMAND [ARGS...]: run a test or check command under Stage's
# CPU budget (docs/development.md#bounded-checks). mise runs every test and
# check task through it.
#
# Budget: STAGE_CHECK_CPUS cores (positive integer), default a quarter of
# this machine's cores (at least 1).
# - systemd mode (Linux, systemd user manager with the cpu controller): the
#   command runs in its own scope under stagechecks.slice. The slice has one
#   CPUQuota (budget x 100%) shared by every bounded run in every worktree,
#   and CPUWeight=20, so checks yield to interactive work. Set with
#   `systemctl --user set-property --runtime` (gone on reboot); the last run
#   to start sets the quota.
# - fallback mode (macOS, containers, no user manager): per-run caps only.
# Both modes export GOMAXPROCS, GOFLAGS -p, PNPM_CONFIG_WORKSPACE_CONCURRENCY
# and STAGE_CHECK_JOBS (node --test concurrency) set to the budget, and run
# the command with nice 10 and the lowest best-effort I/O priority.
# STAGE_CHECK_UNBOUNDED=1 runs the command unchanged. A command already
# under a bounded run (STAGE_CHECK_JOBS set) runs as is, in its parent's
# budget. STAGE_CHECK_DRY_RUN=1 prints the mode, budget and command instead
# of running it (and changes nothing).
set -euo pipefail

slice=stagechecks.slice

if [ $# -eq 0 ]; then
  echo "usage: $0 COMMAND [ARGS...]" >&2
  exit 2
fi

dry() {
  printf 'mode %s\n' "$1"
  [ -z "${2:-}" ] || printf 'jobs %s\n' "$2"
  shift 2
  printf 'run %s\n' "$*"
  exit 0
}

if [ "${STAGE_CHECK_UNBOUNDED:-}" = 1 ]; then
  [ "${STAGE_CHECK_DRY_RUN:-}" != 1 ] || dry unbounded "" "$@"
  exec "$@"
fi

if [ -n "${STAGE_CHECK_JOBS:-}" ]; then
  [ "${STAGE_CHECK_DRY_RUN:-}" != 1 ] || dry nested "$STAGE_CHECK_JOBS" "$@"
  exec "$@"
fi

if [ -n "${STAGE_CHECK_CPUS:-}" ]; then
  case $STAGE_CHECK_CPUS in
    *[!0-9]* | 0*)
      echo "bounded: STAGE_CHECK_CPUS must be a positive integer, got '$STAGE_CHECK_CPUS'" >&2
      exit 2
      ;;
  esac
  jobs=$STAGE_CHECK_CPUS
else
  # The machine's online cores, not nproc: coreutils nproc counts a cgroup
  # quota, so it would shrink the budget inside a bounded run.
  cores=$(getconf _NPROCESSORS_ONLN 2>/dev/null || sysctl -n hw.logicalcpu 2>/dev/null || echo 4)
  jobs=$((cores / 4))
  [ "$jobs" -ge 1 ] || jobs=1
fi

export STAGE_CHECK_JOBS=$jobs GOMAXPROCS=$jobs PNPM_CONFIG_WORKSPACE_CONCURRENCY=$jobs
export GOFLAGS="${GOFLAGS:+$GOFLAGS }-p=$jobs"

# The user manager's cgroup must have the cpu controller, or a quota on the
# slice would do nothing.
systemd_ok() {
  command -v systemd-run >/dev/null 2>&1 || return 1
  local cg
  cg=$(systemctl --user show -P ControlGroup 2>/dev/null) || return 1
  [ -n "$cg" ] || return 1
  grep -qw cpu "/sys/fs/cgroup${cg%/}/cgroup.controllers" 2>/dev/null
}

lower=(nice -n 10)
if command -v ionice >/dev/null 2>&1; then
  lower+=(ionice -c 2 -n 7)
fi

if systemd_ok; then
  [ "${STAGE_CHECK_DRY_RUN:-}" != 1 ] || dry "systemd $slice CPUQuota=$((jobs * 100))% CPUWeight=20" "$jobs" "$@"
  systemctl --user set-property --runtime "$slice" "CPUQuota=$((jobs * 100))%" CPUWeight=20
  exec systemd-run --user --scope --quiet --collect --slice="$slice" -- "${lower[@]}" "$@"
fi

[ "${STAGE_CHECK_DRY_RUN:-}" != 1 ] || dry fallback "$jobs" "$@"
exec "${lower[@]}" "$@"
