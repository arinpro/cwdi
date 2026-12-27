#!/usr/bin/env bash
# Tests scripts/publish_cask.sh against a fake gh (scripts/testdata/
# publish_cask/gh) that logs its calls. Usage: scripts/publish_cask_test.sh
set -euo pipefail
cd "$(dirname "$0")/.."
fixtures=scripts/testdata/publish_cask
failures=0
pass() { echo "ok    $1"; }
fail() { echo "FAIL  $1: $2"; failures=$((failures + 1)); }

work=$(mktemp -d "${TMPDIR:-/tmp}/publish_cask.XXXXXX") # macOS ignores TMPDIR without a template
trap 'rm -r "$work"' EXIT
mkdir "$work/bin" && cp "$fixtures/gh" "$work/bin/gh"
content=$(base64 < "$fixtures/cwdi.rb" | tr -d '\n')

# run <log> [cask]: runs the script for v1.2.3 with the fake gh first on
# PATH; its output goes to $work/out and its exit code to $rc.
run() {
  : > "$1"
  rc=0
  FAKE_GH_LOG=$1 PATH="$work/bin:$PATH" scripts/publish_cask.sh v1.2.3 "${2:-$fixtures/cwdi.rb}" > "$work/out" 2>&1 || rc=$?
}
# run_tag <log> <tag>: run, with another tag.
run_tag() {
  : > "$1"
  rc=0
  FAKE_GH_LOG=$1 PATH="$work/bin:$PATH" scripts/publish_cask.sh "$2" "$fixtures/cwdi.rb" > "$work/out" 2>&1 || rc=$?
}
has() { grep -qF -- "$2" "$1"; }

log=$work/new.log
FAKE_SHA= run "$log"
put=$(grep -F -- "-X PUT" "$log" || true)
if [ "$rc" -eq 0 ] && has "$log" "api repos/arinpro/homebrew-tap/contents/Casks/cwdi.rb --jq" &&
  grep -qF -- "-X PUT repos/arinpro/homebrew-tap/contents/Casks/cwdi.rb " < <(printf '%s\n' "$put") &&
  grep -qF -- "-f message=cwdi v1.2.3" < <(printf '%s\n' "$put") &&
  grep -qF -- "-f content=$content" < <(printf '%s\n' "$put") &&
  ! grep -qF -- "-f sha=" < <(printf '%s\n' "$put"); then
  pass "creates the cask when the tap has none"
else fail "new cask" "rc=$rc, calls: $(cat "$log")"; fi

log=$work/update.log
FAKE_SHA=abc123 FAKE_VERSION=1.2.2 run "$log"
if [ "$rc" -eq 0 ] && grep -F -- "-X PUT" "$log" | grep -qF -- "-f sha=abc123"; then
  pass "updates an older cask with its current sha, past gh's warnings"
else fail "update" "rc=$rc, calls: $(cat "$log")"; fi

log=$work/same.log
FAKE_SHA=abc123 FAKE_VERSION=1.2.3 run "$log"
if [ "$rc" -eq 0 ] && has "$log" "-X PUT"; then
  pass "rewrites the cask for the same version (a re-run)"
else fail "same version" "rc=$rc, calls: $(cat "$log")"; fi

log=$work/older.log
FAKE_SHA=abc123 FAKE_VERSION=1.10.0 run "$log"
if [ "$rc" -eq 0 ] && ! has "$log" "-X PUT" && has "$work/out" "1.10.0"; then
  pass "leaves a newer cask alone (an older line's patch)"
else fail "older tag" "rc=$rc, out: $(cat "$work/out"), calls: $(cat "$log")"; fi

log=$work/mismatch.log
FAKE_SHA= run_tag "$log" v1.2.4
if [ "$rc" -ne 0 ] && [ ! -s "$log" ] && has "$work/out" "1.2.3"; then
  pass "refuses a cask whose version isn't the tag (a snapshot left in dist/)"
else fail "mismatch" "rc=$rc, out: $(cat "$work/out"), calls: $(cat "$log")"; fi

for state in draft prerelease missing; do
  log=$work/$state.log
  FAKE_SHA= FAKE_RELEASE=$state run "$log"
  if [ "$rc" -ne 0 ] && ! has "$log" "-X PUT" && ! has "$log" "contents/Casks"; then
    pass "refuses while the release is $state"
  else fail "$state release" "rc=$rc, out: $(cat "$work/out"), calls: $(cat "$log")"; fi
done

log=$work/denied.log
FAKE_SHA= FAKE_GET_ERR="Bad credentials (HTTP 401)" run "$log"
if [ "$rc" -ne 0 ] && ! has "$log" "-X PUT"; then
  pass "stops when the tap can't be read for any reason but a 404"
else fail "denied" "rc=$rc, calls: $(cat "$log")"; fi

log=$work/missing.log
run "$log" "$work/none.rb"
if [ "$rc" -ne 0 ] && [ ! -s "$log" ] && has "$work/out" "$work/none.rb"; then
  pass "fails, naming it, when the cask wasn't rendered"
else fail "missing cask" "rc=$rc, out: $(cat "$work/out"), calls: $(cat "$log")"; fi

if [ "$failures" -gt 0 ]; then
  echo "PUBLISH CASK TESTS FAIL: $failures"
  exit 1
fi
echo "PUBLISH CASK TESTS OK"
