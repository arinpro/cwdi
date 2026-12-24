#!/usr/bin/env bash
# Checks the hand-written release notes in docs/releases/: each file is
# named for a semver tag (vX.Y.Z.md) and starts with "# cwdi <tag>". The
# release workflow passes the tag's file to GoReleaser as the release
# notes, and GoReleaser appends the config's footer (how to verify).
# Usage: scripts/release_notes.sh
set -euo pipefail
cd "$(dirname "$0")/.."
failures=0
pass() { echo "ok    $1"; }
fail() { echo "FAIL  $1: $2"; failures=$((failures + 1)); }

shopt -s nullglob
for f in docs/releases/*.md; do
  tag=$(basename "$f" .md)
  if ! [[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    fail "$f" "not named for a vX.Y.Z tag"
    continue
  fi
  if [ "$(head -n 1 "$f")" = "# cwdi $tag" ]; then pass "$f"; else fail "$f" "first line isn't \"# cwdi $tag\""; fi
done

if [ "$failures" -gt 0 ]; then
  echo "RELEASE NOTES FAIL: $failures"
  exit 1
fi
echo "RELEASE NOTES OK"
