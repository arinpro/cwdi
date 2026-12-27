#!/usr/bin/env bash
# Checks the last GoReleaser run (dist/) ships THIRD_PARTY_NOTICES (ADR
# 0003), the README and the user guide it links to in every binary
# archive, and renders the Homebrew cask (#36).
# Usage: scripts/release_contents.sh
set -euo pipefail
cd "$(dirname "$0")/.."
[ -f dist/artifacts.json ] || { echo "no dist/artifacts.json (run make release-check)" >&2; exit 1; }
failures=0
pass() { echo "ok    $1"; }
fail() { echo "FAIL  $1: $2"; failures=$((failures + 1)); }

archives=0
while IFS= read -r a; do
  archives=$((archives + 1))
  files=$(tar tzf "$a")
  for want in THIRD_PARTY_NOTICES README.md docs/usage.md; do
    if grep -qxF -- "$want" < <(printf '%s\n' "$files"); then pass "$a has $want"; else fail "$a" "no $want"; fi
  done
done < <(yq -p json -oy '.[] | select(.type == "Archive") | .path' dist/artifacts.json)
[ "$archives" -gt 0 ] || fail "archives" "none in dist/artifacts.json"

# The Homebrew cask GoReleaser renders (#36): every archive, with its
# checksum, the binary, and the quarantine hook macOS needs for a binary
# that isn't notarized.
cask=dist/homebrew/Casks/cwdi.rb
if [ -f "$cask" ]; then
  for p in darwin_amd64 darwin_arm64 linux_amd64 linux_arm64; do
    if grep -qE "url \"https://github.com/arinpro/cwdi/releases/download/v.*/cwdi_#\{version\}_${p}\.tar\.gz\"" "$cask"; then pass "cask downloads $p"; else fail "$cask" "no $p download"; fi
  done
  if [ "$(grep -cE '^ *sha256 "[0-9a-f]{64}"$' "$cask")" -eq 4 ]; then pass "cask checks 4 sha256s"; else fail "$cask" "not 4 sha256 lines"; fi
  if grep -qxF '  binary "cwdi"' "$cask"; then pass "cask installs cwdi"; else fail "$cask" "no binary \"cwdi\""; fi
  # Homebrew must load it: the text can look right and still not load
  # (#36). Loading also evaluates the macOS-only steps, on Linux too.
  if ! command -v brew >/dev/null; then
    fail "$cask" "brew isn't on PATH, so the cask can't be loaded"
  elif out=$(HOMEBREW_NO_AUTO_UPDATE=1 HOMEBREW_NO_ANALYTICS=1 brew ruby -e '
      c = Cask::CaskLoader::FromPathLoader.new(Pathname(ARGV[0]).expand_path).load(config: nil)
      steps = c.artifacts.grep(Cask::Artifact::PostflightSteps).flat_map(&:steps)
      lifts = steps.any? do |s|
        s["type"] == "run" && s.dig("command", "path") == "/usr/bin/xattr" &&
          s["args"] == ["-dr", "com.apple.quarantine", "{{staged_path}}/cwdi"] &&
          Array(s["guards"]).any? { |g| g["condition"] == "on" && g["value"] == "macos" }
      end
      puts(lifts ? "lifts-quarantine" : steps.inspect)' "$cask" 2>&1); then
    pass "Homebrew loads the cask"
    if grep -qxF lifts-quarantine < <(printf '%s\n' "$out"); then
      pass "cask lifts macOS quarantine from cwdi after install"
    else
      fail "$cask" "no macOS-only xattr step on {{staged_path}}/cwdi: $out"
    fi
  else
    fail "$cask" "Homebrew can't load it: $out"
  fi
else
  fail "$cask" "GoReleaser didn't render it"
fi

if [ "$failures" -gt 0 ]; then
  echo "RELEASE CONTENTS FAIL: $failures"
  exit 1
fi
echo "RELEASE CONTENTS OK"
