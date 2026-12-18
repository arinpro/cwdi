#!/usr/bin/env bash
# Checks that everything this repo pulls in is pinned, so a build can't
# change without a commit:
#   - every GitHub Action is pinned to a full commit SHA (local ./ actions
#     and digest-pinned docker:// ones are exempt);
#   - nothing installs or runs a tool "@latest" or with "version: latest";
#   - every Dockerfile FROM has an @sha256 digest (scratch and earlier
#     stages are exempt);
#   - every version in tools/versions.env is exact (v1.2.3 or 1.2.3).
# It checks the format, not specific values, so Dependabot bumps pass.
# Usage: scripts/pins_check.sh [repo-root]
set -euo pipefail

root=${1:-.}
failures=0
fail() { echo "FAIL  $1: $2"; failures=$((failures + 1)); }

# find, not globstar: macOS ships bash 3.2.
files() {
  find "$root" \( -name .git -o -name testdata -o -name node_modules \) -prune -o -type f \( "$@" \) -print
}
workflows=() scripts=() makefiles=() dockerfiles=()
while IFS= read -r f; do workflows+=("$f"); done < <(
  files -path '*/.github/workflows/*.yml' -o -path '*/.github/workflows/*.yaml' -o -path '*/.github/actions/*/action.yml')
while IFS= read -r f; do scripts+=("$f"); done < <(files -path '*/scripts/*.sh')
while IFS= read -r f; do makefiles+=("$f"); done < <(files -name Makefile -o -name '*.mk')
while IFS= read -r f; do dockerfiles+=("$f"); done < <(files -name Dockerfile -o -name 'Dockerfile.*' -o -name '*.Dockerfile')

# Actions pinned to a full commit SHA.
for f in ${workflows[@]+"${workflows[@]}"}; do
  while IFS=: read -r line ref; do
    ref=${ref%%#*}
    ref=$(xargs < <(printf '%s\n' "$ref"))
    case "$ref" in
      ./* | docker://*@sha256:*) continue ;;
    esac
    [[ "$ref" =~ @[0-9a-f]{40}$ ]] || fail "$f:$line" "$ref is not pinned to a full commit SHA"
  done < <(grep -nE '^[[:space:]-]*uses:' "$f" | sed -E 's/^([0-9]+):[[:space:]-]*uses:[[:space:]]*/\1:/')
done

# No floating tool versions.
for f in ${workflows[@]+"${workflows[@]}"} ${scripts[@]+"${scripts[@]}"} ${makefiles[@]+"${makefiles[@]}"}; do
  case "$f" in */scripts/pins_check.sh | */scripts/pins_test.sh) continue ;; esac # they name the patterns
  while IFS=: read -r line text; do
    fail "$f:$line" "floating version: $(xargs < <(printf '%s\n' "$text"))"
  done < <(grep -nE '@latest([^[:alnum:]_-]|$)|version:[[:space:]]*["'\'']?latest["'\'']?[[:space:]]*$' "$f" || true)
done

# Exact versions in tools/versions.env, which Dependabot doesn't manage.
while IFS= read -r f; do
  while IFS=: read -r line text; do
    v=${text#*=}
    [[ "$v" =~ ^v?[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail "$f:$line" "$text is not an exact version"
  done < <(grep -nE '^[A-Z_]+_VERSION=' "$f" || true)
done < <(files -path '*/tools/versions.env')

# Base images by digest.
for f in ${dockerfiles[@]+"${dockerfiles[@]}"}; do
  stages=" "
  while read -r line _ rest; do
    # shellcheck disable=SC2086 # split the FROM arguments on purpose
    set -- $rest
    [[ "${1:-}" == --platform=* ]] && shift
    image=${1:-}
    [ "${2:-}" = AS ] || [ "${2:-}" = as ] && stages+="${3:-} "
    [ "$image" = scratch ] && continue
    [[ "$stages" == *" $image "* ]] && continue
    [[ "$image" =~ @sha256:[0-9a-f]{64}$ ]] || fail "$f:$line" "FROM $image has no @sha256 digest"
  done < <(grep -niE '^[[:space:]]*FROM[[:space:]]' "$f" | sed -E 's/^([0-9]+):[[:space:]]*/\1 /')
done

if [ "$failures" -gt 0 ]; then
  echo "PINS FAIL: $failures"
  exit 1
fi
echo "PINS OK"
