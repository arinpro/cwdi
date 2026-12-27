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
# at <name>: the step's index in the release job, or nothing.
at() { yq ".jobs.goreleaser.steps | to_entries | .[] | select(.value.name == \"$1\") | .key" "$steps"; }
publish=$(at "Publish the release")
if [ -n "$publish" ] && [ "$publish" -gt "$(at "Attach the provenance to the release")" ] &&
  grep -qxF 'gh release edit "$TAG" --draft=false' < <(yq ".jobs.goreleaser.steps[$publish].run" "$steps"); then
  pass "the draft is published after the provenance is attached"
else
  fail "$steps" "no \"Publish the release\" step after the provenance is attached"
fi

# The Homebrew cask goes to the tap only once the release is public, and
# never for a pre-release (#36). GoReleaser renders it but doesn't push it.
cask=".homebrew_casks[0]"
if [ "$(yq "$cask.skip_upload" .goreleaser.yaml)" = true ]; then pass "GoReleaser doesn't push the cask"; else fail ".goreleaser.yaml" "$cask.skip_upload isn't true: the tap would point at a draft"; fi
if [ "$(yq "$cask.repository.owner + \"/\" + $cask.repository.name" .goreleaser.yaml)" = arinpro/homebrew-tap ] &&
  grep -qF 'api=repos/arinpro/homebrew-tap/' scripts/publish_cask.sh; then
  pass "the cask and scripts/publish_cask.sh name the same tap"
else
  fail "tap" "$cask.repository and scripts/publish_cask.sh don't both name arinpro/homebrew-tap"
fi
update=$(at "Update the Homebrew cask")
if [ -n "$update" ] && [ -n "$publish" ] && [ "$update" -gt "$publish" ]; then pass "the cask is updated after the release is published"; else fail "$steps" "no \"Update the Homebrew cask\" step after \"Publish the release\""; fi
step=".jobs.goreleaser.steps[${update:-0}]"
if [ "$(yq "$step.if" "$steps")" = "\${{ !contains(github.ref_name, '-') }}" ]; then pass "pre-releases don't update the cask"; else fail "$steps" "the cask step isn't skipped for pre-release tags"; fi
if [ "$(yq "$step.run" "$steps")" = 'scripts/publish_cask.sh "$TAG"' ] &&
  [ "$(yq "$step | .[\"env\"][\"GH_TOKEN\"]" "$steps")" = '${{ secrets.HOMEBREW_TAP_TOKEN }}' ]; then
  pass "the cask step runs publish_cask.sh with the tap's token"
else
  fail "$steps" "the cask step doesn't run scripts/publish_cask.sh \"\$TAG\" with secrets.HOMEBREW_TAP_TOKEN"
fi
keep=".jobs.goreleaser.steps[${at_keep:=$(at "Keep the rendered cask")}]"
if [ -n "$at_keep" ] && [ "$(yq "$keep.if" "$steps")" = "\${{ !cancelled() && steps.publish.outcome == 'success' }}" ] &&
  [ "$(yq ".jobs.goreleaser.steps[$publish].id" "$steps")" = publish ]; then
  pass "the rendered cask is kept only once the release is public"
else
  fail "$steps" "\"Keep the rendered cask\" isn't limited to a published release"
fi
others=$(grep -oE 'secrets\.[A-Za-z_]+' "$steps" | sort -u | grep -vxF secrets.HOMEBREW_TAP_TOKEN || true)
if [ -z "$others" ]; then pass "the release uses no secret but the tap's token"; else fail "$steps" "other secrets: $others"; fi

if [ "$failures" -gt 0 ]; then
  echo "RELEASE NOTES FAIL: $failures"
  exit 1
fi
echo "RELEASE NOTES OK"
