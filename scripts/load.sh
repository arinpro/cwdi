#!/usr/bin/env bash
# Load gate (docs/production-readiness.md criterion 16; targets from
# docs/slo.md). Starts the binary, sends LOAD_RATE requests a second for
# LOAD_DURATION with vegeta
# (pinned in tools/go.mod), and fails if p99 latency is LOAD_P99_MAX_MS or
# more, or the error rate is LOAD_ERROR_MAX or more. A miss is retried once
# (shared CI runners are noisy); it fails only if both runs miss.
#
# Usage: scripts/load.sh <binary>
#   LOAD_RATE=200  LOAD_DURATION=60s  LOAD_P99_MAX_MS=300  LOAD_ERROR_MAX=0.001
#   LOAD_TARGETS=test/load/targets.txt ("METHOD /path" per line)
# Tests: LOAD_REPORTS=a.json,b.json judges those vegeta reports as runs 1
# and 2 instead of running anything (scripts/load_test.sh).
set -euo pipefail
cd "$(dirname "$0")/.."

rate=${LOAD_RATE:-200}
duration=${LOAD_DURATION:-60s}
p99_max_ms=${LOAD_P99_MAX_MS:-300}
error_max=${LOAD_ERROR_MAX:-0.001}
targets=${LOAD_TARGETS:-test/load/targets.txt}

# judge <run> <report.json>: prints the run's numbers; fails on a miss.
judge() {
  local run=$1 report=$2 vals requests success p50 p99
  if ! vals=$(yq -p json -oy '[.requests, .success, .latencies."50th", .latencies."99th"] | join(" ")' "$report" 2>/dev/null) ||
    ! read -r requests success p50 p99 < <(printf '%s\n' "$vals") || ! [[ "$requests" =~ ^[0-9]+$ ]]; then
    echo "run $run: cannot read vegeta report $report"
    return 1
  fi
  if [ "$requests" -eq 0 ]; then
    echo "run $run: no requests were sent"
    return 1
  fi
  awk -v run="$run" -v n="$requests" -v ok="$success" -v p50="$p50" -v p99="$p99" \
    -v p99max="$p99_max_ms" -v errmax="$error_max" 'BEGIN {
      err = 1 - ok; miss = 0
      printf "run %d: p50 %.1f ms, p99 %.1f ms, error rate %.3f%% (%d requests)\n", run, p50 / 1e6, p99 / 1e6, err * 100, n
      if (p99 / 1e6 >= p99max) { printf "run %d: p99 %.1f ms is not under %d ms\n", run, p99 / 1e6, p99max; miss = 1 }
      # Compare in parts per million: 1 - 0.999 is not exactly 0.001.
      if (int(err * 1e6 + 0.5) >= int(errmax * 1e6 + 0.5)) {
        printf "run %d: error rate %.3f%% is not under %.3f%%\n", run, err * 100, errmax * 100; miss = 1
      }
      exit miss
    }'
}

tmp=$(mktemp -d "${TMPDIR:-/tmp}/load.XXXXXX")
pid=""
# shellcheck disable=SC2329 # run by the trap below
cleanup() {
  [ -z "$pid" ] || { kill "$pid" 2>/dev/null && wait "$pid" 2>/dev/null; } || true
  rm -rf "$tmp"
}
trap cleanup EXIT

# attack <run>: writes $tmp/<run>.json from a real run against the binary.
attack() {
  "$tmp/vegeta" attack -targets "$tmp/targets" -rate "$rate/s" -duration "$duration" -timeout 5s |
    "$tmp/vegeta" report -type=json >"$tmp/$1.json"
}

# start_server: starts the binary on a random port pair, trying another
# pair if it exits early (port taken). Sets pid and base.
start_server() {
  local attempt port
  for attempt in 1 2 3; do
    port=$((20000 + RANDOM % 20000))
    base="http://127.0.0.1:$port"
    APP_ADDR="127.0.0.1:$port" APP_METRICS_ADDR="127.0.0.1:$((port + 1))" APP_LOG_LEVEL=error "$bin" >"$tmp/server.log" 2>&1 &
    pid=$!
    for _ in $(seq 50); do
      curl -fsS "$base/readyz" >/dev/null 2>&1 && return 0
      kill -0 "$pid" 2>/dev/null || break # exited: likely a port clash
      sleep 0.1
    done
    kill "$pid" 2>/dev/null && wait "$pid" 2>/dev/null
    pid=
    [ "$attempt" -eq 3 ] || echo "server didn't start on port $port; trying another" >&2
  done
  cat "$tmp/server.log"
  echo "server never became ready" >&2
  exit 1
}

if [ -n "${LOAD_REPORTS:-}" ]; then
  IFS=, read -r -a reports < <(printf '%s\n' "$LOAD_REPORTS")
  report_for() { echo "${reports[$(($1 - 1))]}"; }
  run_once() { :; }
else
  bin=${1:?usage: load.sh <binary>}
  # Built before the server starts, so a cold build can't skew run 1.
  go build -modfile="$PWD/tools/go.mod" -o "$tmp/vegeta" github.com/tsenart/vegeta/v12
  start_server
  grep -vE '^[[:space:]]*(#|$)' "$targets" | awk -v base="$base" '{ print $1 " " base $2 }' >"$tmp/targets"
  [ -s "$tmp/targets" ] || { echo "no targets in $targets" >&2; exit 1; }
  echo "load: $rate req/s for $duration against $(wc -l <"$tmp/targets" | tr -d ' ') target(s); limits p99 < ${p99_max_ms} ms, errors < $error_max"
  report_for() { echo "$tmp/$1.json"; }
  run_once() { attack "$1"; }
fi

for run in 1 2; do
  run_once "$run"
  if judge "$run" "$(report_for "$run")"; then
    echo "LOAD PASS"
    exit 0
  fi
  [ "$run" -eq 2 ] || echo "missed the target; retrying once"
done
echo "LOAD FAIL: both runs missed the target"
exit 1
