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
# notes' footer tells people to verify with, must be the same file, and
# the release goes public only once it's attached (#38).
footer=$(yq '.release.footer' .goreleaser.yaml)
for want in 'gh attestation verify <archive>.tar.gz --repo arinpro/cwdi' \
  '  --bundle cwdi_{{ .Version }}.intoto.jsonl'; do
  if grep -qxF -- "$want" < <(printf '%s\n' "$footer"); then pass "footer has \"$want\""; else fail "footer" "no line \"$want\""; fi
done
if [ "$(yq '.release.draft' .goreleaser.yaml)" = true ]; then pass "GoReleaser creates a draft"; else fail ".goreleaser.yaml" "release.draft isn't true: the release would be public before its provenance"; fi

steps=.github/workflows/release.yml
attach='.jobs.goreleaser.steps[] | select(.name == "Attach the provenance to the release")'
if [ "$(yq "$attach | .[\"env\"][\"BUNDLE\"]" "$steps")" = '${{ steps.attest.outputs.bundle-path }}' ]; then pass "the attached file is the attest step's bundle"; else fail "$steps" "the attach step's BUNDLE isn't the attest step's bundle-path"; fi
run=$(yq "$attach | .run" "$steps")
for want in 'file="dist/cwdi_${TAG#v}.intoto.jsonl"' 'gh release upload "$TAG" "$file"'; do
  if grep -qxF -- "$want" < <(printf '%s\n' "$run"); then pass "attach step runs $want"; else fail "$steps" "the attach step doesn't run $want"; fi
done
last=$(yq '.jobs.goreleaser.steps[-1].run' "$steps")
if grep -qxF 'gh release edit "$TAG" --draft=false' < <(printf '%s\n' "$last"); then pass "the last step publishes the draft"; else fail "$steps" "the last step doesn't publish the draft"; fi

if [ "$failures" -gt 0 ]; then
  echo "RELEASE NOTES FAIL: $failures"
  exit 1
fi
echo "RELEASE NOTES OK"
