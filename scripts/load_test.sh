#!/usr/bin/env bash
# Tests the load gate's decision in scripts/load.sh against fixture vegeta
# reports in scripts/testdata/load (LOAD_REPORTS stands in for real runs).
# Usage: scripts/load_test.sh
set -euo pipefail
cd "$(dirname "$0")/.."
d=scripts/testdata/load
failures=0

pass() { echo "ok    $1"; }
fail() { echo "FAIL  $1: $2"; failures=$((failures + 1)); }

# expect <name> <pass|fail> <output substring> <report...>
expect() {
  local name=$1 want=$2 msg=$3 out rc=0 reports=""
  shift 3
  for r in "$@"; do reports+="${reports:+,}$d/$r"; done
  out=$(LOAD_REPORTS=$reports scripts/load.sh 2>&1) || rc=$?
  if { [ "$want" = pass ] && [ "$rc" -eq 0 ]; } || { [ "$want" = fail ] && [ "$rc" -ne 0 ]; }; then
    if grep -qF -- "$msg" < <(printf '%s\n' "$out"); then pass "$name"; return; fi
  fi
  fail "$name" "want $want with '$msg', got exit $rc: $out"
}

expect "under both thresholds passes" pass "run 1: p50 0.9 ms, p99 2.5 ms, error rate 0.000%" ok.json
expect "p99 of exactly 300 ms fails" fail "p99 300.0 ms is not under 300 ms" edge.json edge.json
expect "p99 just under 300 ms with errors under 0.1% passes" pass "LOAD PASS" justunder.json
expect "error rate of 0.1% fails" fail "error rate 0.100% is not under 0.100%" errors.json errors.json
expect "a miss then a pass passes on the retry" pass "run 2: p50 0.9 ms, p99 2.5 ms" slow.json ok.json
expect "two misses fail, reporting both runs" fail "run 2: p50 1.0 ms, p99 350.0 ms" slow.json slow.json
expect "an unparseable report fails" fail "cannot read" bad.json bad.json
expect "a missing report fails" fail "cannot read" nope.json nope.json
expect "a run with no requests fails" fail "no requests" empty.json empty.json

if [ "$failures" -gt 0 ]; then
  echo "LOAD TESTS FAIL: $failures"
  exit 1
fi
echo "LOAD TESTS PASS"
