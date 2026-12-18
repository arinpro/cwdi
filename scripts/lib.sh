# shellcheck shell=bash
# Shared helpers for scripts/. Source it: . "$(dirname "$0")/lib.sh"

# tool_image <stage>: the pinned image reference for a container tool,
# from tools/images.Dockerfile, so its version is written in one place.
tool_image() {
  local root ref
  root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
  ref=$(awk -v s="$1" 'toupper($1) == "FROM" && $3 == "AS" && $4 == s { print $2 }' "$root/tools/images.Dockerfile")
  [ -n "$ref" ] || { echo "tool_image: no '$1' stage in tools/images.Dockerfile" >&2; return 1; }
  echo "$ref"
}
