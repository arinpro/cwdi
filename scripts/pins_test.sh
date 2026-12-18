#!/usr/bin/env bash
# Tests scripts/pins_check.sh against fixture repos in scripts/testdata/pins
# (each case breaks one rule; "good" breaks none), then checks this repo
# and lints its workflows. Usage: scripts/pins_test.sh
set -euo pipefail
cd "$(dirname "$0")/.."
fixtures=scripts/testdata/pins
failures=0

pass() { echo "ok    $1"; }
fail() { echo "FAIL  $1: $2"; failures=$((failures + 1)); }

# expect <case> <pass|fail> [message substring]
expect() {
  local case=$1 want=$2 msg=${3:-} out rc=0
  out=$(scripts/pins_check.sh "$fixtures/$case" 2>&1) || rc=$?
  if [ "$want" = pass ] && [ "$rc" -eq 0 ]; then
    pass "$case passes"
  elif [ "$want" = fail ] && [ "$rc" -ne 0 ] && grep -qF -- "$msg" < <(printf '%s\n' "$out"); then
    pass "$case fails: $msg"
  else
    fail "$case" "want $want ${msg:+($msg) }got exit $rc: $out"
  fi
}

expect good pass
expect tag-pin fail "actions/checkout@v4"
expect short-sha fail "actions/checkout@34e1148"
expect at-latest fail "@latest"
expect version-latest fail "version: latest"
expect from-no-digest fail "golang:1.26.11"
expect script-image fail "(aquasec/trivy:0.77.0)"
expect script-image fail "(alpine:3.20)"
expect script-digest fail "tools/images.Dockerfile"
expect env-floating fail "GORELEASER_VERSION=latest"
expect env-floating fail "SYFT_VERSION=~> v1"

if out=$(scripts/pins_check.sh . 2>&1); then pass "this repo"; else fail "this repo" "$out"; fi
if out=$(go tool -modfile=tools/go.mod actionlint 2>&1); then pass "actionlint"; else fail "actionlint" "$out"; fi

if [ "$failures" -gt 0 ]; then
  echo "PIN TESTS FAIL: $failures"
  exit 1
fi
echo "PIN TESTS PASS"
