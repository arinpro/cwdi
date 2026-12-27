#!/usr/bin/env bash
# Checks the hand-written release notes in docs/releases/: each file is
# named for a semver tag (vX.Y.Z.md) and starts with "# cwdi <tag>". The
# release workflow passes the tag's file to GoReleaser as the release
# notes, and GoReleaser appends the config's footer (how to verify). It
# also checks the footer and the workflow agree on the provenance file.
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

# The provenance bundle the release workflow attaches, and the name the
# notes' footer tells people to verify with, must be the same file (#38).
footer=$(yq '.release.footer' .goreleaser.yaml)
want='--bundle {{ .ProjectName }}_{{ .Version }}.intoto.jsonl'
if grep -qF -- "$want" < <(printf '%s\n' "$footer"); then pass "footer verifies with the attached provenance"; else fail "footer" "no \"$want\""; fi
upload=$(yq '.jobs.goreleaser.steps[] | select(.name == "Attach the provenance to the release")' .github/workflows/release.yml)
if grep -qF 'steps.attest.outputs.bundle-path' < <(printf '%s\n' "$upload") &&
  grep -qF 'cwdi_${TAG#v}.intoto.jsonl' < <(printf '%s\n' "$upload") &&
  grep -qF 'gh release upload' < <(printf '%s\n' "$upload"); then
  pass "release.yml attaches the provenance as cwdi_<version>.intoto.jsonl"
else
  fail "release.yml" "no step uploading the attest step's bundle as cwdi_\${TAG#v}.intoto.jsonl"
fi

if [ "$failures" -gt 0 ]; then
  echo "RELEASE NOTES FAIL: $failures"
  exit 1
fi
echo "RELEASE NOTES OK"
