#!/usr/bin/env bash
# Smoke test: run the real binary and check its flags, exit codes and
# output (spec section 4). Usage: scripts/smoke.sh <binary>
set -euo pipefail

bin=${1:?usage: smoke.sh <binary>}
out=$(mktemp "${TMPDIR:-/tmp}/smoke-out.XXXXXX")
err=$(mktemp "${TMPDIR:-/tmp}/smoke-err.XXXXXX")
trap 'rm -f "$out" "$err"' EXIT

# Keep the developer's AWS setup out: no config, no region, no profile.
export AWS_CONFIG_FILE=/dev/null AWS_SHARED_CREDENTIALS_FILE=/dev/null AWS_EC2_METADATA_DISABLED=true
unset AWS_REGION AWS_DEFAULT_REGION AWS_PROFILE AWS_DEFAULT_PROFILE AWS_ENDPOINT_URL

fail() { echo "SMOKE FAIL: $*"; echo "--- stdout"; cat "$out"; echo "--- stderr"; cat "$err"; exit 1; }

# expect <exit code> <stream: out|err> <substring> -- <args...>
expect() {
  local code=$1 stream=$2 want=$3 rc=0
  shift 4
  "$bin" "$@" >"$out" 2>"$err" || rc=$?
  [ "$rc" = "$code" ] || fail "cwdi $*: exit $rc, want $code"
  local file=$out; [ "$stream" = err ] && file=$err
  grep -qF -- "$want" "$file" || fail "cwdi $*: std$stream lacks '$want'"
  [ "$code" != 2 ] || [ ! -s "$out" ] || fail "cwdi $*: usage error wrote to stdout"
  echo "ok  cwdi $* -> $rc"
}

expect 0 out 'cwdi ' -- --version
expect 0 out 'Usage:' -- --help
expect 2 err "--window \"2x\" isn't <1-9999><m|h|d|w>" -- --window 2x
expect 2 err '--from and --to go together' -- --from '2026/12/18 14:00:00'
expect 2 err '--to is in the future' -- --from '2026/12/18 14:00:00' --to '9998/01/01 00:00:00'
expect 2 err '--window can'"'"'t be used with --from and --to' -- --window 1h --from 2026-12-18T14:00:00Z --to 2026-12-18T15:00:00Z
expect 2 err '--refresh 5s: must be at least 30s' -- --refresh 5s
expect 2 err '--charts "lines": must be braille or blocks' -- --charts lines
expect 2 err 'flag provided but not defined' -- --nope
expect 2 err 'no AWS region: set --region or AWS_REGION' -- --window 15m
expect 2 err 'no AWS region: set --region or AWS_REGION' -- --utc --from 2026-12-18T14:00:00 --to 2026-12-18T15:00:00
expect 2 err 'nosuch' -- --profile nosuch --region us-east-1
# Smoke runs without a terminal, so valid flags stop at the terminal check.
expect 2 err 'cwdi needs an interactive terminal' -- --region us-east-1
echo "SMOKE PASS"
