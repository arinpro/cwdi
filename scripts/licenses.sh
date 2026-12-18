#!/usr/bin/env bash
# Licence policy (ADR 0003).
#   - Shipped (compiled into cmd/cwdi): every licence must be in the
#     allowlist, or covered by a valid exception in licenses/exceptions.yaml.
#     Unknown licences fail.
#   - Test-only and tool dependencies: reported; only AGPL, SSPL and BUSL
#     fail.
#   - Exceptions need module, licence, reason, approver, date and review_by,
#     dated no later than today, with review_by at most 12 months after date
#     and not yet passed.
# Reports come from go-licenses (pinned in tools/go.mod). Tests inject them
# with LICENSES_SHIPPED, LICENSES_TESTONLY, LICENSES_TOOLS (CSV:
# package,url,licence), plus LICENSES_EXCEPTIONS, OWN_MODULE and TODAY.
# Usage: scripts/licenses.sh
set -euo pipefail
cd "$(dirname "$0")/.."

allowed=" MIT BSD-2-Clause BSD-3-Clause Apache-2.0 ISC MPL-2.0 "
forbidden_everywhere='^(AGPL|SSPL|BUSL)'
today=${TODAY:-$(date -u +%Y-%m-%d)}
exceptions=${LICENSES_EXCEPTIONS:-licenses/exceptions.yaml}
own=${OWN_MODULE:-$(go list -m)}
failures=0
fail() { echo "FAIL  $1"; failures=$((failures + 1)); }

tmp=$(mktemp -d "${TMPDIR:-/tmp}/licenses.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
# Build go-licenses for this machine first: the GOOS=linux below is for the
# analysis, and would otherwise make `go tool` build a linux binary.
bin=$tmp/go-licenses
go build -modfile="$PWD/tools/go.mod" -o "$bin" github.com/google/go-licenses/v2
golicenses() { "$bin" report "$@" 2>"$tmp/err"; }

# Reports. The release binary is linux and CGO-free; report what it links.
shipped=${LICENSES_SHIPPED:-}
if [ -z "$shipped" ]; then
  shipped=$tmp/shipped.csv
  GOOS=linux GOARCH=amd64 CGO_ENABLED=0 golicenses ./cmd/cwdi >"$shipped" ||
    { cat "$tmp/err" >&2; echo "go-licenses failed on ./cmd/cwdi" >&2; exit 1; }
fi
testonly=${LICENSES_TESTONLY:-}
if [ -z "$testonly" ]; then
  testonly=$tmp/testonly.csv
  GOOS=linux CGO_ENABLED=0 go list -deps ./cmd/cwdi >"$tmp/shipped.pkgs"
  # -tags integration: test/integration's own dependencies count too.
  pkgs=$(GOOS=linux CGO_ENABLED=0 go list -tags integration -deps -test -f '{{if not .Standard}}{{.ImportPath}}{{end}}' ./... |
    grep -v ' \[' | grep -vE '\.test$' | grep -vE "^${own//./\\.}(/|$)" | grep -vxF -f "$tmp/shipped.pkgs" || true)
  : >"$testonly"
  # shellcheck disable=SC2086 # one argument per package
  [ -z "$pkgs" ] || golicenses $pkgs >"$testonly" ||
    { cat "$tmp/err" >&2; echo "go-licenses failed on test-only packages" >&2; exit 1; }
fi
tools=${LICENSES_TOOLS:-}
if [ -z "$tools" ]; then
  tools=$tmp/tools.csv
  toolpkgs=$(go mod edit -json tools/go.mod | yq -p json -oy '.Tool[].Path')
  # shellcheck disable=SC2086 # one argument per package
  (cd tools && "$bin" report $toolpkgs 2>"$tmp/err") >"$tools" ||
    { cat "$tmp/err" >&2; echo "go-licenses failed on tools/go.mod" >&2; exit 1; }
fi

# Exceptions: validate each, keep the valid ones.
# "-" for a missing or empty field: tab is whitespace to read, so an empty
# field would shift the next one into its place.
yq '.exceptions[] | [.module, .licence, .reason, .approver, .date, .review_by] | map(((. // "") | tostring | select(. != "")) // "-") | @tsv' "$exceptions" >"$tmp/exc.tsv"
: >"$tmp/valid.tsv"
while IFS=$'\t' read -r module licence reason approver date review; do
  [ -n "$module" ] || continue # yq prints a blank line for an empty list
  bad=""
  for field in module licence reason approver date review_by; do
    case $field in
      module) v=$module ;; licence) v=$licence ;; reason) v=$reason ;;
      approver) v=$approver ;; date) v=$date ;; review_by) v=$review ;;
    esac
    [ "$v" != - ] && [ -n "$v" ] || { bad="missing $field"; break; }
  done
  if [ -z "$bad" ]; then
    for v in "$date" "$review"; do
      [[ "$v" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]] || bad="date '$v' is not YYYY-MM-DD"
    done
  fi
  if [ -z "$bad" ]; then
    limit="$((${date%%-*} + 1))-${date#*-}"
    if [[ "$date" > "$today" ]]; then
      bad="date $date is in the future"
    elif [[ "$review" < "$today" ]]; then
      bad="expired on $review"
    elif [[ "$review" > "$limit" ]]; then
      bad="review_by $review is more than 12 months after $date"
    fi
  fi
  if [ -n "$bad" ]; then
    fail "exception $module ($licence): $bad"
  else
    printf '%s\t%s\n' "$module" "$licence" >>"$tmp/valid.tsv"
  fi
done <"$tmp/exc.tsv"

covered() { # covered <package> <licence>: a valid exception applies
  local module licence
  while IFS=$'\t' read -r module licence; do
    if [ "$licence" = "$2" ] && { [ "$1" = "$module" ] || [[ "$1" == "$module/"* ]]; }; then return 0; fi
  done <"$tmp/valid.tsv"
  return 1
}

# Shipped: allowlist or exception.
n_shipped=0
while IFS=, read -r pkg _ licence; do
  [ -n "$pkg" ] || continue
  [ "$pkg" = "$own" ] || [[ "$pkg" == "$own/"* ]] && continue
  n_shipped=$((n_shipped + 1))
  if [[ "$licence" =~ $forbidden_everywhere ]]; then
    fail "$pkg: $licence is not allowed anywhere, even with an exception"
    continue
  fi
  if [[ "$allowed" == *" $licence "* ]]; then continue; fi
  if covered "$pkg" "$licence"; then echo "note  $pkg: $licence allowed by exception"; continue; fi
  fail "$pkg: $licence is not allowed in shipped code (add an exception in $exceptions, or replace it)"
done <"$shipped"

# Test-only and tools: report; fail only on licences forbidden everywhere.
report_group() { # report_group <name> <csv>
  local pkg licence n=0
  while IFS=, read -r pkg _ licence; do
    [ -n "$pkg" ] || continue
    n=$((n + 1))
    if [[ "$licence" =~ $forbidden_everywhere ]]; then
      fail "$pkg: $licence is not allowed anywhere, including $1 dependencies"
    elif [[ "$allowed" != *" $licence "* ]]; then
      echo "note  $1 $pkg: $licence (allowed outside shipped code)"
    fi
  done <"$2"
  echo "$1: $n packages"
}

# Exceptions that match nothing shipped are stale.
while IFS=$'\t' read -r module licence; do
  grep -qE "^${module//./\\.}(/|,)" "$shipped" ||
    echo "warning: exception for $module ($licence) matches nothing shipped; remove it"
done <"$tmp/valid.tsv"

echo "shipped: $n_shipped packages"
report_group test-only "$testonly"
report_group tools "$tools"

# ADR 0003: all three groups are listed in the CI summary.
if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
  for group in "shipped:$shipped" "test-only:$testonly" "tools:$tools"; do
    echo "### Licences: ${group%%:*}"
    echo '| Licence | Packages |'
    echo '|---|---|'
    cut -d, -f3 "${group#*:}" | sort | uniq -c | awk '{print "| " $2 " | " $1 " |"}'
  done >>"$GITHUB_STEP_SUMMARY"
fi

if [ "$failures" -gt 0 ]; then
  echo "LICENCES FAIL: $failures"
  exit 1
fi
echo "LICENCES OK"
