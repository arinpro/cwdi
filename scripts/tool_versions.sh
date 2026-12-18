#!/usr/bin/env bash
# Warns when a locally installed tool differs from its pin in
# tools/versions.env. A warning, not a failure: Homebrew moves on its own
# schedule, and CI always uses the pins.
set -euo pipefail
cd "$(dirname "$0")/.."
# shellcheck source=tools/versions.env
. tools/versions.env

check() {
  local name=$1 want=${2#v} got
  command -v "$name" >/dev/null || return 0
  got=$("${@:3}" 2>/dev/null | grep -oE '[0-9]+\.[0-9]+\.[0-9]+' | head -1 || true)
  if [ -n "$got" ] && [ "$got" != "$want" ]; then
    echo "warning: $name $got installed, tools/versions.env pins $want (CI uses the pin)"
  fi
}
check golangci-lint "$GOLANGCI_LINT_VERSION" golangci-lint version
check goreleaser "$GORELEASER_VERSION" goreleaser --version
check helm "$HELM_VERSION" helm version --short
check syft "$SYFT_VERSION" syft version
check cosign "$COSIGN_VERSION" cosign version
check gitleaks "$GITLEAKS_VERSION" gitleaks version
