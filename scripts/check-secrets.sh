#!/usr/bin/env bash
# check:secrets: gitleaks (mise.toml) over the tracked files as they are in the
# working tree, then over the branch's own commits, so a secret removed in a
# later commit still fails. Untracked and ignored files are not scanned.
# Findings print redacted. Rules and known false positives: .gitleaks.toml.
#
# Run from the repository root (mise does).
set -euo pipefail

cd "$(dirname "$0")/.."

config=$PWD/.gitleaks.toml
scan() { gitleaks "$@" --config "$config" --redact --verbose --no-banner --no-color; }

# gitleaks reads directories, not file lists: give it a copy of the tracked files.
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
git ls-files -z | while IFS= read -r -d '' file; do
  if [ -f "$file" ]; then printf '%s\0' "$file"; fi
done | COPYFILE_DISABLE=1 tar -cf - --null -T - | tar -xf - -C "$tmp"

status=0
echo "check:secrets: tracked files"
# From inside the copy, so paths match the allowlist and the repository.
(cd "$tmp" && scan dir .) || status=1

if base=$(git merge-base HEAD origin/main 2>/dev/null); then
  range="$base..HEAD"
  echo "check:secrets: commits since merge-base ${base:0:12} with origin/main"
else
  range=HEAD
  echo "check:secrets: no merge-base with origin/main (missing ref?): all commits"
fi
scan git . --log-opts "$range" || status=1

if [ "$status" -ne 0 ]; then
  echo "check:secrets: failed. Revoke a real secret and drop it from the branch's commits; allow a false positive in .gitleaks.toml by path and pattern" >&2
fi
exit "$status"
