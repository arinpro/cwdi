#!/usr/bin/env bash
# Smoke test: start the real binary, exercise it over HTTP, stop it with
# SIGTERM and require a clean exit. Usage: scripts/smoke.sh <binary>
set -euo pipefail

bin=${1:?usage: smoke.sh <binary>}
port=$(( 20000 + RANDOM % 20000 ))
base="http://127.0.0.1:$port"
metrics="http://127.0.0.1:$((port + 1))/metrics"
log=$(mktemp "${TMPDIR:-/tmp}/smoke.XXXXXX")

APP_ADDR="127.0.0.1:$port" APP_METRICS_ADDR="127.0.0.1:$((port + 1))" APP_SHUTDOWN_TIMEOUT=5s "$bin" >"$log" 2>&1 &
pid=$!
cleanup() { kill "$pid" 2>/dev/null || true; rm -f "$log"; }
trap cleanup EXIT

fail() { echo "SMOKE FAIL: $*"; echo "--- server log"; cat "$log"; exit 1; }

# Wait up to 5s for readiness.
for _ in $(seq 50); do
  curl -fsS "$base/readyz" >/dev/null 2>&1 && break
  sleep 0.1
done
curl -fsS "$base/readyz" >/dev/null || fail "never became ready"

expect() { # expect <path> <status> <body substring>
  local body status
  body=$(curl -sS -w '\n%{http_code}' "$base$1")
  status=${body##*$'\n'}
  body=${body%$'\n'*}
  [ "$status" = "$2" ] || fail "$1: status $status, want $2"
  [[ "$body" == *"$3"* ]] || fail "$1: body $body, want it to contain $3"
  echo "ok  $1 -> $status"
}

expect /healthz 200 '"status":"ok"'
expect /readyz 200 '"status":"ready"'
expect /version 200 '"version"'
expect /does-not-exist 404 ''

id=$(curl -sS -D - -o /dev/null -H 'X-Request-ID: smoke-1' "$base/healthz" | tr -d '\r' | awk -F': ' 'tolower($1)=="x-request-id"{print $2}')
[ "$id" = "smoke-1" ] || fail "X-Request-ID not echoed (got '$id')"
grep -q '"request_id":"smoke-1"' "$log" || fail "request ID missing from access log"
echo "ok  request ID echoed and logged"

code=$(head -c 2000000 /dev/zero | curl -s -o /dev/null -w '%{http_code}' -H 'X-Request-ID: smoke-big' --data-binary @- "$base/healthz")
[ "$code" = "413" ] || fail "body over APP_MAX_BODY_BYTES: status $code, want 413"
grep -q '"status":413.*"request_id":"smoke-big"' "$log" || fail "413 not in access log"
echo "ok  oversized body -> 413, logged"

expect /metrics 404 ''
m=$(curl -fsS "$metrics") || fail "metrics port not serving"
grep -q '^http_server_request_duration_seconds_count{.*http_route="/healthz"' < <(printf '%s\n' "$m") \
  || fail "no request metrics for /healthz on the metrics port"
grep -q '^go_goroutines ' < <(printf '%s\n' "$m") || fail "no Go runtime metrics"
echo "ok  metrics on their own port only"

curl -fsS -o /dev/null -H 'traceparent: 00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01' "$base/healthz"
grep -q '"trace_id":"4bf92f3577b34da6a3ce929d0e0e4736"' "$log" || fail "incoming trace ID missing from access log"
echo "ok  trace ID from traceparent logged"

# Shutdown drains (ADR 0004): not ready at once, but still serving.
kill -TERM "$pid"
for _ in $(seq 20); do
  [ "$(curl -s -o /dev/null -w '%{http_code}' "$base/readyz")" = "503" ] && break
  sleep 0.1
done
[ "$(curl -s -o /dev/null -w '%{http_code}' "$base/readyz")" = "503" ] || fail "/readyz not 503 during drain"
[ "$(curl -s -o /dev/null -w '%{http_code}' "$base/healthz")" = "200" ] || fail "new request refused during drain"
curl -fsS -o /dev/null "$metrics" || fail "metrics unreachable during drain"
echo "ok  drain: not ready, still serving, metrics still scrapeable"
if ! wait "$pid"; then fail "non-zero exit after SIGTERM"; fi
grep -q '"server stopped"' "$log" || fail "no clean shutdown in log"
echo "ok  graceful shutdown"

# A second signal skips the drain and exits at once.
: > "$log"
APP_ADDR="127.0.0.1:$port" APP_METRICS_ADDR="127.0.0.1:$((port + 1))" "$bin" >"$log" 2>&1 &
pid=$!
for _ in $(seq 50); do curl -fsS "$base/readyz" >/dev/null 2>&1 && break; sleep 0.1; done
kill -TERM "$pid"
sleep 0.2
kill -TERM "$pid"
rc=0; wait "$pid" || rc=$?
[ "$rc" = "1" ] || fail "second SIGTERM: exit code $rc, want 1"
grep -q 'second signal received' "$log" || fail "no warning logged for forced exit"
echo "ok  second signal exits immediately"
echo "SMOKE PASS"
