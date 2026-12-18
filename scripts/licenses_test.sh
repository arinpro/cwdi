#!/usr/bin/env bash
# Tests the licence policy in scripts/licenses.sh against fixture reports
# and exception files in scripts/testdata/licenses, with a fixed date.
# Usage: scripts/licenses_test.sh
set -euo pipefail
cd "$(dirname "$0")/.."
d=scripts/testdata/licenses
failures=0

pass() { echo "ok    $1"; }
fail() { echo "FAIL  $1: $2"; failures=$((failures + 1)); }

# expect <name> <pass|fail> <message substring> <shipped> <test-only> <tools> <exceptions>
expect() {
  local name=$1 want=$2 msg=$3 out rc=0
  out=$(TODAY=2026-12-07 OWN_MODULE=example.com/own \
    LICENSES_SHIPPED=$d/$4 LICENSES_TESTONLY=$d/$5 LICENSES_TOOLS=$d/$6 \
    LICENSES_EXCEPTIONS=$d/$7 scripts/licenses.sh 2>&1) || rc=$?
  if { [ "$want" = pass ] && [ "$rc" -eq 0 ]; } || { [ "$want" = fail ] && [ "$rc" -ne 0 ]; }; then
    if [ -z "$msg" ] || grep -qF -- "$msg" < <(printf '%s\n' "$out"); then pass "$name"; return; fi
  fi
  fail "$name" "want $want with '$msg', got exit $rc: $out"
}

expect "allowlisted shipped licences pass" pass "" shipped-ok.csv empty.csv empty.csv exc-none.yaml
expect "own module is not checked" pass "" shipped-own.csv empty.csv empty.csv exc-none.yaml
expect "no exception allows AGPL in shipped code" fail "github.com/x/agpl/pkg: AGPL-3.0 is not allowed anywhere" shipped-agpl.csv empty.csv empty.csv exc-agpl.yaml
expect "GPL shipped fails" fail "github.com/g/gpl/pkg: GPL-3.0" shipped-gpl.csv empty.csv empty.csv exc-none.yaml
expect "unknown shipped fails" fail "github.com/u/mystery: Unknown" shipped-unknown.csv empty.csv empty.csv exc-none.yaml
expect "exception allows shipped LGPL" pass "" shipped-lgpl.csv empty.csv empty.csv exc-lgpl.yaml
expect "LGPL without exception fails" fail "github.com/l/lgpl/v2/sub: LGPL-3.0" shipped-lgpl.csv empty.csv empty.csv exc-none.yaml
expect "expired exception fails" fail "expired" shipped-lgpl.csv empty.csv empty.csv exc-expired.yaml
expect "review more than 12 months out fails" fail "more than 12 months" shipped-lgpl.csv empty.csv empty.csv exc-toolong.yaml
expect "exception without reason fails" fail "missing reason" shipped-lgpl.csv empty.csv empty.csv exc-noreason.yaml
expect "exception with empty reason names reason" fail "missing reason" shipped-lgpl.csv empty.csv empty.csv exc-emptyreason.yaml
expect "exception dated in the future fails" fail "is in the future" shipped-lgpl.csv empty.csv empty.csv exc-future.yaml
expect "exception dated after its review fails" fail "is in the future" shipped-lgpl.csv empty.csv empty.csv exc-backwards.yaml
expect "GPL and unknown in test-only are reported, pass" pass "github.com/t/gpltool" shipped-ok.csv testonly-gpl.csv empty.csv exc-none.yaml
expect "AGPL in test-only fails" fail "github.com/t/agpl: AGPL-3.0" shipped-ok.csv testonly-agpl.csv empty.csv exc-none.yaml
expect "SSPL in tools fails" fail "github.com/t/sspl: SSPL-1.0" shipped-ok.csv empty.csv tools-sspl.csv exc-none.yaml
expect "stale exception warns" pass "warning: exception for github.com/gone/away" shipped-ok.csv empty.csv empty.csv exc-stale.yaml

if [ "$failures" -gt 0 ]; then
  echo "LICENCE TESTS FAIL: $failures"
  exit 1
fi
echo "LICENCE TESTS PASS"
