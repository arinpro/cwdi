#!/usr/bin/env bash
# Scans release images with Trivy (pinned in tools/images.Dockerfile):
# fails on HIGH or CRITICAL vulnerabilities that have a fix, then prints
# everything else as a report. Unfixed ones are reported, not failed: there
# is nothing to upgrade to yet.
# Usage: scripts/image_scan.sh [image...]
#   With no images, scans those in dist/artifacts.json (the last GoReleaser
#   run, e.g. make release-check).
set -euo pipefail
cd "$(dirname "$0")/.."
# shellcheck source=scripts/lib.sh
. scripts/lib.sh

images=("$@")
if [ ${#images[@]} -eq 0 ]; then
  [ -f dist/artifacts.json ] || { echo "no images given and no dist/artifacts.json (run make release-check)" >&2; exit 1; }
  while IFS= read -r i; do images+=("$i"); done < <(
    yq -p json -oy '.[] | select(.type == "Docker Image") | .name' dist/artifacts.json | grep -v ':latest')
fi
[ ${#images[@]} -gt 0 ] || { echo "no images to scan" >&2; exit 1; }

trivy_image=$(tool_image trivy)
# The socket lets Trivy read images that exist only in the local daemon; the
# named volume caches its vulnerability database between runs.
trivy() {
  docker run --rm -v /var/run/docker.sock:/var/run/docker.sock \
    -v cwdi-trivy-cache:/root/.cache "$trivy_image" image --quiet "$@"
}

failures=0
for img in "${images[@]}"; do
  echo "== $img"
  # Exit code 3 means findings; anything else non-zero is Trivy failing
  # (database download, image not found), which is not a vulnerability.
  rc=0
  trivy --ignore-unfixed --severity HIGH,CRITICAL --exit-code 3 "$img" || rc=$?
  case $rc in
    0) echo "ok    $img: no fixable HIGH or CRITICAL vulnerabilities" ;;
    3) echo "FAIL  $img: fixable HIGH or CRITICAL vulnerabilities (above)"; failures=$((failures + 1)) ;;
    *) echo "FAIL  $img: the scan itself failed (exit $rc), see Trivy's output above"; failures=$((failures + 1)); continue ;;
  esac
  echo "-- full report (not failing)"
  trivy --exit-code 0 "$img"
done

if [ "$failures" -gt 0 ]; then
  echo "IMAGE SCAN FAIL: $failures"
  exit 1
fi
echo "IMAGE SCAN PASS"
