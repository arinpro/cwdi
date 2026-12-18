#!/usr/bin/env bash
# Writes THIRD_PARTY_NOTICES: every third-party package the linux release
# binary links, its licence and full text, then every NOTICE file of those
# modules (Apache-2.0 4(d); ADR 0003).
# GoReleaser runs it before each release. Usage: scripts/notices.sh [out]
set -euo pipefail
cd "$(dirname "$0")/.."
out=${1:-THIRD_PARTY_NOTICES}
tmp=$(mktemp -d "${TMPDIR:-/tmp}/notices.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

# Built for this machine; GOOS=linux below applies to the analysis only.
go build -modfile="$PWD/tools/go.mod" -o "$tmp/go-licenses" github.com/google/go-licenses/v2
report() { GOOS=linux GOARCH=amd64 CGO_ENABLED=0 "$tmp/go-licenses" report "$@" ./cmd/cwdi 2>"$tmp/err"; }
report --template tools/notices.tpl >"$tmp/notices" || { cat "$tmp/err" >&2; exit 1; }
report >"$tmp/csv" || { cat "$tmp/err" >&2; exit 1; }

# Every third-party row must appear, each with a licence text.
own=$(go list -m)
want=$(grep -cvE "^${own//./\\.}(/[^,]*)?," "$tmp/csv" || true)
got=$(grep -c '^Licence: ' "$tmp/notices" || true)
# A standard-library-only binary has nothing to list, which is valid; the
# report must still name our own module, or go-licenses produced nothing.
if [ "$want" -eq 0 ] && [ "$got" -eq 0 ] && grep -q "^${own//./\\.}" "$tmp/csv"; then
  printf 'cwdi links no third-party packages.\n' >"$out"
  echo "wrote $out: no third-party packages"
  exit 0
fi
[ "$want" -gt 0 ] && [ "$got" -eq "$want" ] ||
  { echo "notices: $got entries, want $want (one per third-party package and licence)" >&2; exit 1; }
if grep -q NOTICES-MISSING-LICENCE-TEXT "$tmp/notices"; then
  echo "notices: an entry has no licence text" >&2; exit 1
fi
# Apache-2.0 4(d): each shipped module's NOTICE file travels too.
# go list writes to a file first so its failure stops the script.
own_dir=$(go list -m -f '{{.Dir}}')
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go list -deps -f '{{with .Module}}{{.Path}}|{{.Dir}}{{end}}' ./cmd/cwdi >"$tmp/deps"
sort -u "$tmp/deps" | grep -v -e '^$' -e "|$own_dir\$" >"$tmp/modules" || true
[ -s "$tmp/modules" ] || { echo "notices: found no third-party modules in ./cmd/cwdi" >&2; exit 1; }

# Count the NOTICE files on disk, append them, then count what was written.
want_notices=0
while IFS='|' read -r mod dir; do
  for f in "$dir"/NOTICE*; do
    [ -f "$f" ] || continue
    want_notices=$((want_notices + 1))
    printf '\n%s\n%s (%s)\n%s\n' "$(printf '=%.0s' {1..80})" "$mod" "${f##*/}" "$(printf -- '-%.0s' {1..80})"
    cat "$f"
  done
done <"$tmp/modules" >>"$tmp/notices"
got_notices=$(grep -cE '^[^ ]+ \(NOTICE[^)]*\)$' "$tmp/notices" || true)
[ "$got_notices" -eq "$want_notices" ] ||
  { echo "notices: $got_notices NOTICE files written, want $want_notices" >&2; exit 1; }
mv "$tmp/notices" "$out"
echo "wrote $out: $got entries"
