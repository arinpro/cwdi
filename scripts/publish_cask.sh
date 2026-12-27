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

# The file's current sha, which the API needs to replace it, and the
# version its cask names. Only a 404 means there is none yet; any other
# failure stops here. gh's own notices go to stderr, kept apart.
err=$(mktemp "${TMPDIR:-/tmp}/publish_cask.XXXXXX") # macOS ignores TMPDIR without a template
trap 'rm -f "$err"' EXIT
sha= current=
if out=$(gh api "$api" --jq '[.sha, (first(.content | @base64d | capture("version \"(?<v>[^\"]+)\"") | .v) // "")] | @tsv' 2>"$err"); then
  IFS=$'\t' read -r sha current < <(printf '%s\n' "$out")
elif ! grep -qF "HTTP 404" "$err"; then
  echo "can't read the tap: $(cat "$err")" >&2
  exit 1
fi

# Never move brew users back: a patch on an older line leaves a newer
# cask alone. The same version is rewritten, so a re-run is harmless.
new=${tag#v}
if [ -n "$current" ] && [ "$current" != "$new" ] &&
  [ "$(printf '%s\n%s\n' "$current" "$new" | sort -V | tail -1)" = "$current" ]; then
  echo "arinpro/homebrew-tap: Casks/cwdi.rb is at $current, newer than $tag: left as it is"
  exit 0
fi

args=(-X PUT "$api" -f "message=cwdi $tag" -f "content=$(base64 < "$cask" | tr -d '\n')")
[ -z "$sha" ] || args+=(-f "sha=$sha")
gh api "${args[@]}" --silent
echo "arinpro/homebrew-tap: Casks/cwdi.rb is now $tag"
