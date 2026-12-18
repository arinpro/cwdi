#!/usr/bin/env bash
# Checks the last GoReleaser run (dist/) ships THIRD_PARTY_NOTICES in every
# binary archive (ADR 0003). Usage: scripts/release_contents.sh
set -euo pipefail
cd "$(dirname "$0")/.."
[ -f dist/artifacts.json ] || { echo "no dist/artifacts.json (run make release-check)" >&2; exit 1; }
failures=0
pass() { echo "ok    $1"; }
fail() { echo "FAIL  $1: $2"; failures=$((failures + 1)); }

archives=0
while IFS= read -r a; do
  archives=$((archives + 1))
  if grep -qx THIRD_PARTY_NOTICES < <(tar tzf "$a"); then pass "$a has THIRD_PARTY_NOTICES"; else fail "$a" "no THIRD_PARTY_NOTICES"; fi
done < <(yq -p json -oy '.[] | select(.type == "Archive") | .path' dist/artifacts.json)
[ "$archives" -gt 0 ] || fail "archives" "none in dist/artifacts.json"

if [ "$failures" -gt 0 ]; then
  echo "RELEASE CONTENTS FAIL: $failures"
  exit 1
fi
echo "RELEASE CONTENTS OK"
