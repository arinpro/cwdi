#!/usr/bin/env bash
# Checks the Prometheus alert rules in deploy/alerts: every alert has a
# severity and a runbook that exists, every alert is unit-tested, and the
# rules pass promtool's check and unit tests. Usage: scripts/alerts_test.sh
set -euo pipefail

cd "$(dirname "$0")/.."
# shellcheck source=scripts/lib.sh
. scripts/lib.sh
dir=deploy/alerts
# Pinned by digest (tools/images.Dockerfile) so rule evaluation can't change
# under us.
image=$(tool_image prometheus)
failures=0

pass() { echo "ok    $1"; }
fail() { echo "FAIL  $1: $2"; failures=$((failures + 1)); }

shopt -s nullglob
rules=("$dir"/*.rules.yaml)
tests=("$dir"/*.rules.test.yaml)
[ ${#rules[@]} -gt 0 ] || { echo "no rule files in $dir"; exit 1; }
command -v yq >/dev/null || { echo "yq is required (make setup)"; exit 1; }

# Alerts with at least one unit test that expects them to fire (a test that
# only expects silence passes even for an expression that can never match).
positive=""
for t in "${tests[@]}"; do
  positive+=$(yq '[.tests[].alert_rule_test[]? | select((.exp_alerts // []) | length > 0) | .alertname] | unique | .[]' "$t")$'\n'
done

# Every alert: severity page or ticket, a runbook that exists, and a test.
# runbook_url stays a repository path here (rewrite it when publishing), so
# CI can check it; an #anchor is allowed.
alerts=0
for f in "${rules[@]}"; do
  # Read yq's output first: in a process substitution its failure is lost
  # and the loop would silently check nothing.
  rows=$(yq '.groups[].rules[] | select(has("alert")) | [.alert, .labels.severity // "-", .annotations.runbook_url // "-"] | @tsv' "$f")
  while IFS=$'\t' read -r name severity runbook; do
    [ -n "$name" ] || continue
    alerts=$((alerts + 1))
    case "$severity" in
      page | ticket) pass "$name severity $severity" ;;
      *) fail "$name severity" "got '$severity', want page or ticket" ;;
    esac
    # yq prints "-" for a missing field: tab is whitespace to read, so an
    # empty field would shift the next one into its place.
    if [ "$runbook" = - ]; then
      fail "$name runbook" "no runbook_url annotation"
    elif [ -f "${runbook%%#*}" ]; then
      pass "$name runbook $runbook"
    else
      fail "$name runbook" "$runbook does not exist"
    fi
    if grep -qxF "$name" < <(printf '%s\n' "$positive"); then
      pass "$name has a unit test that fires it"
    else
      fail "$name unit test" "no alert_rule_test in $dir/*.rules.test.yaml expects it to fire"
    fi
  done < <(printf '%s\n' "$rows")
done
[ "$alerts" -gt 0 ] || fail "alerts" "no alerts found in $dir/*.rules.yaml"

# promtool: syntax and unit tests.
if docker info >/dev/null 2>&1; then
  promtool() { docker run --rm -v "$PWD/$dir:/alerts:ro" --entrypoint promtool "$image" "$@"; }
  for f in "${rules[@]}"; do
    if out=$(promtool check rules "/alerts/$(basename "$f")" 2>&1); then pass "promtool check $f"; else fail "promtool check $f" "$out"; fi
  done
  for f in "${tests[@]}"; do
    if out=$(promtool test rules "/alerts/$(basename "$f")" 2>&1); then pass "promtool test $f"; else fail "promtool test $f" "$out"; fi
  done
elif [ -n "${CI:-}" ]; then
  fail "promtool" "docker not available (required in CI)"
else
  echo "skip  promtool: docker not running; CI runs it"
fi

if [ "$failures" -gt 0 ]; then
  echo "ALERT TESTS FAIL: $failures"
  exit 1
fi
echo "ALERT TESTS PASS"
