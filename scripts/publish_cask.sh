#!/usr/bin/env bash
# Puts the Homebrew cask GoReleaser rendered into the tap, once the
# release is public (#36). GoReleaser only renders it (skip_upload): its
# releases are drafts until the workflow's last step, and a cask pointing
# at a draft's downloads would break `brew upgrade`.
# Usage: GH_TOKEN=<token that can write the tap> scripts/publish_cask.sh <tag> [cask]
set -euo pipefail
cd "$(dirname "$0")/.."
tag=${1:?usage: scripts/publish_cask.sh <tag> [cask]}
cask=${2:-dist/homebrew/Casks/cwdi.rb}
api=repos/arinpro/homebrew-tap/contents/Casks/cwdi.rb

[ -f "$cask" ] || { echo "no $cask: GoReleaser renders it" >&2; exit 1; }

# The file's current sha, which the API needs to replace it. Only a 404
# means there is none yet; any other failure stops here.
sha=
if ! out=$(gh api "$api" --jq .sha 2>&1); then
  grep -qF "HTTP 404" < <(printf '%s\n' "$out") || { echo "can't read the tap: $out" >&2; exit 1; }
else
  sha=$out
fi

args=(-X PUT "$api" -f "message=cwdi $tag" -f "content=$(base64 < "$cask" | tr -d '\n')")
[ -z "$sha" ] || args+=(-f "sha=$sha")
gh api "${args[@]}" --silent
echo "arinpro/homebrew-tap: Casks/cwdi.rb is now $tag"
