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

# version_of <cask file>: the version the cask names.
version_of() { sed -nE 's/^  version "([^"]+)"$/\1/p' "$1" | head -n 1; }

# The cask must be this tag's: dist/ may hold a snapshot's, whose
# downloads don't exist.
new=$(version_of "$cask")
if [ "$new" != "${tag#v}" ]; then
  echo "$cask is for version ${new:-unknown}, not $tag" >&2
  exit 1
fi

# Only a public, stable release: a draft's downloads don't work yet, and
# `brew upgrade` would pick up a pre-release. A token that can't see the
# release (a draft, to the tap's token) stops here too.
state=$(gh release view "$tag" -R arinpro/cwdi --json isDraft,isPrerelease --jq '"\(.isDraft) \(.isPrerelease)"' 2>&1) ||
  { echo "can't see release $tag: $state" >&2; exit 1; }
if [ "$state" != "false false" ]; then
  echo "release $tag isn't public and stable (draft, pre-release: $state)" >&2
  exit 1
fi

# The file's current sha, which the API needs to replace it, and its
# content. Only a 404 means there is none yet; any other failure stops
# here. gh's own notices go to stderr, kept apart.
work=$(mktemp -d "${TMPDIR:-/tmp}/publish_cask.XXXXXX") # macOS ignores TMPDIR without a template
trap 'rm -r "$work"' EXIT
err=$work/stderr
sha= current=
if out=$(gh api "$api" --jq '.sha + "\t" + (.content | gsub("\n"; ""))' 2>"$err"); then
  IFS=$'\t' read -r sha content < <(printf '%s\n' "$out")
  printf '%s' "$content" | base64 -d > "$work/current.rb"
  current=$(version_of "$work/current.rb")
elif ! grep -qF "HTTP 404" "$err"; then
  echo "can't read the tap: $(cat "$err")" >&2
  exit 1
fi

# Never move brew users back: a patch on an older line leaves a newer
# cask alone. The same version is rewritten, so a re-run is harmless.
if [ -n "$current" ] && [ "$current" != "$new" ] &&
  [ "$(printf '%s\n%s\n' "$current" "$new" | sort -V | tail -1)" = "$current" ]; then
  echo "arinpro/homebrew-tap: Casks/cwdi.rb is at $current, newer than $tag: left as it is"
  exit 0
fi

args=(-X PUT "$api" -f "message=cwdi $tag" -f "content=$(base64 < "$cask" | tr -d '\n')")
[ -z "$sha" ] || args+=(-f "sha=$sha")
gh api "${args[@]}" --silent
echo "arinpro/homebrew-tap: Casks/cwdi.rb is now $tag"
