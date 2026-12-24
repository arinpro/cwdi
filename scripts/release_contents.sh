#!/usr/bin/env bash
# Checks the last GoReleaser run (dist/) ships THIRD_PARTY_NOTICES (ADR
# 0003), the README and the user guide it links to in every binary
# archive. Usage: scripts/release_contents.sh
set -euo pipefail
cd "$(dirname "$0")/.."
[ -f dist/artifacts.json ] || { echo "no dist/artifacts.json (run make release-check)" >&2; exit 1; }
failures=0
pass() { echo "ok    $1"; }
fail() { echo "FAIL  $1: $2"; failures=$((failures + 1)); }

archives=0
while IFS= read -r a; do
  archives=$((archives + 1))
  files=$(tar tzf "$a")
  for want in THIRD_PARTY_NOTICES README.md docs/usage.md; do
    if grep -qxF -- "$want" < <(printf '%s\n' "$files"); then pass "$a has $want"; else fail "$a" "no $want"; fi
  done
done < <(yq -p json -oy '.[] | select(.type == "Archive") | .path' dist/artifacts.json)
[ "$archives" -gt 0 ] || fail "archives" "none in dist/artifacts.json"

if [ "$failures" -gt 0 ]; then
  echo "RELEASE CONTENTS FAIL: $failures"
  exit 1
fi
echo "RELEASE CONTENTS OK"
