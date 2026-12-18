#!/usr/bin/env bash
# Checks the last GoReleaser run (dist/) ships THIRD_PARTY_NOTICES in every
# binary archive and every image (ADR 0003). Usage: scripts/release_contents.sh
set -euo pipefail
cd "$(dirname "$0")/.."
[ -f dist/artifacts.json ] || { echo "no dist/artifacts.json (run make release-check)" >&2; exit 1; }
err=$(mktemp "${TMPDIR:-/tmp}/release-contents.XXXXXX")
trap 'rm -f "$err"' EXIT
failures=0
pass() { echo "ok    $1"; }
fail() { echo "FAIL  $1: $2"; failures=$((failures + 1)); }

archives=0
while IFS= read -r a; do
  archives=$((archives + 1))
  if grep -qx THIRD_PARTY_NOTICES < <(tar tzf "$a"); then pass "$a has THIRD_PARTY_NOTICES"; else fail "$a" "no THIRD_PARTY_NOTICES"; fi
done < <(yq -p json -oy '.[] | select(.type == "Archive") | .path' dist/artifacts.json)
[ "$archives" -gt 0 ] || fail "archives" "none in dist/artifacts.json"

images=0
while IFS= read -r img; do
  images=$((images + 1))
  # stderr apart: docker create warns on stderr (e.g. a platform mismatch),
  # and only the container ID may land in c.
  if ! c=$(docker create "$img" 2>"$err"); then
    fail "$img" "could not create a container: $(cat "$err")"
    continue
  fi
  if docker cp "$c:/THIRD_PARTY_NOTICES" - >/dev/null 2>&1; then pass "$img has /THIRD_PARTY_NOTICES"; else fail "$img" "no /THIRD_PARTY_NOTICES"; fi
  docker rm "$c" >/dev/null
done < <(yq -p json -oy '.[] | select(.type == "Docker Image") | .name' dist/artifacts.json | grep -v ':latest')
[ "$images" -gt 0 ] || fail "images" "none in dist/artifacts.json"

if [ "$failures" -gt 0 ]; then
  echo "RELEASE CONTENTS FAIL: $failures"
  exit 1
fi
echo "RELEASE CONTENTS OK"
