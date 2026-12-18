#!/usr/bin/env bash
# Rendered-output tests for the Helm chart: render with given values and
# assert on the manifests with yq, or expect the render to fail with a
# message. Usage: scripts/helm_test.sh [chart-dir]
set -euo pipefail

chart=${1:-deploy/helm/cwdi}
root=$(cd "$(dirname "$0")/.." && pwd)
failures=0

render() { helm template t "$chart" "$@"; }

# q <yq-expression> <helm args...>: print the expression's result.
# A failed render prints "RENDER FAILED" so the check can't pass on empty
# output.
q() {
  local expr=$1 out; shift
  if ! out=$(render "$@" 2>&1); then echo "RENDER FAILED: $out"; return; fi
  yq "$expr" < <(printf '%s\n' "$out")
}

# qa <yq-expression> <helm args...>: like q, but over all documents at once
# (for expressions that collect into an array).
qa() {
  local expr=$1 out; shift
  if ! out=$(render "$@" 2>&1); then echo "RENDER FAILED: $out"; return; fi
  yq ea "$expr" < <(printf '%s\n' "$out")
}

# count <kind> <helm args...>: how many manifests of that kind render.
count() {
  local kind=$1 out; shift
  if ! out=$(render "$@" 2>&1); then echo "RENDER FAILED: $out"; return; fi
  yq ea "[select(.kind == \"$kind\")] | length" < <(printf '%s\n' "$out")
}

pass() { echo "ok    $1"; }
fail() { echo "FAIL  $1: $2"; failures=$((failures + 1)); }

# check <name> <want> <got>
check() { if [ "$3" = "$2" ]; then pass "$1"; else fail "$1" "got '$3', want '$2'"; fi; }

# check_fails <name> <message substring> <helm args...>
check_fails() {
  local name=$1 want=$2 out; shift 2
  if out=$(render "$@" 2>&1); then
    fail "$name" "render succeeded, want an error containing '$want'"
  elif [[ "$out" != *"$want"* ]]; then
    fail "$name" "error was: $out"
  else
    pass "$name"
  fi
}

dep='select(.kind == "Deployment")'
pod="$dep | .spec.template.spec"
envq() { echo "$pod | .containers[0].env[] | select(.name == \"$1\") | .value"; }

# 1. Runtime settings reach the container with M1's defaults.
for kv in APP_SHUTDOWN_DRAIN=5s APP_READ_TIMEOUT=15s APP_WRITE_TIMEOUT=30s \
          APP_IDLE_TIMEOUT=60s APP_MAX_HEADER_BYTES=64KiB APP_MAX_BODY_BYTES=1MiB; do
  check "default $kv" "${kv#*=}" "$(q "$(envq "${kv%%=*}")")"
done

# 2-5. Grace period derived from drain + shutdown + 5s (ADR 0004).
check "grace period derived from defaults" 20 "$(q "$pod | .terminationGracePeriodSeconds")"
check "grace period derived from overrides" 75 \
  "$(q "$pod | .terminationGracePeriodSeconds" --set config.shutdownDrain=10s --set config.shutdownTimeout=1m)"
check_fails "grace override below required fails" "at least 20" --set terminationGracePeriodSeconds=10
check "grace override above required is kept" 60 \
  "$(q "$pod | .terminationGracePeriodSeconds" --set terminationGracePeriodSeconds=60)"
check "grace accepts Go duration forms" 100 \
  "$(q "$pod | .terminationGracePeriodSeconds" --set config.shutdownTimeout=1m30s)"
check "grace rounds sub-second drain up" 16 \
  "$(q "$pod | .terminationGracePeriodSeconds" --set config.shutdownDrain=500ms)"
check "grace accepts a bare 0 drain" 15 \
  "$(q "$pod | .terminationGracePeriodSeconds" --set config.shutdownDrain=0)"
check_fails "non-numeric grace override fails clearly" "whole number of seconds" --set terminationGracePeriodSeconds=thirty
check_fails "fractional grace override fails clearly" "whole number of seconds" --set terminationGracePeriodSeconds=25.7
check_fails "invalid duration fails clearly" "config.shutdownDrain" --set config.shutdownDrain=5x

# 6-8. GOMEMLIMIT is 90% of the memory limit.
check "GOMEMLIMIT for 128Mi" 120795955B "$(q "$(envq GOMEMLIMIT)")"
check "GOMEMLIMIT for 1Gi" 966367641B "$(q "$(envq GOMEMLIMIT)" --set resources.limits.memory=1Gi)"
check "GOMEMLIMIT for 500M" 450000000B "$(q "$(envq GOMEMLIMIT)" --set resources.limits.memory=500M)"
check "GOMEMLIMIT omitted without a memory limit" "" \
  "$(q "$(envq GOMEMLIMIT)" --set resources.limits=null)"
check "renders with resources: null" 1 "$(count Deployment --set resources=null)"
check_fails "fractional numeric memory limit fails" "resources.limits.memory" --set-json resources.limits.memory=1.5
check_fails "unsupported memory quantity fails" "resources.limits.memory" --set resources.limits.memory=0.5Gi

# 9-10. Dedicated ServiceAccount; no API token in the pod.
check "ServiceAccount rendered without token" false \
  "$(q 'select(.kind == "ServiceAccount") | .automountServiceAccountToken')"
check "pod uses the ServiceAccount" t-cwdi "$(q "$pod | .serviceAccountName")"
check "pod does not mount a token" false "$(q "$pod | .automountServiceAccountToken")"
check "existing ServiceAccount: none rendered" 0 \
  "$(count ServiceAccount --set serviceAccount.create=false --set serviceAccount.name=foo)"
check "existing ServiceAccount: pod uses it" foo \
  "$(q "$pod | .serviceAccountName" --set serviceAccount.create=false --set serviceAccount.name=foo)"

# The kubelet can only enforce runAsNonRoot for a numeric user; distroless's
# "nonroot" is UID 65532.
check "pod runs as numeric user" 65532 "$(q "$pod | .securityContext.runAsUser")"
check "pod runs as numeric group" 65532 "$(q "$pod | .securityContext.runAsGroup")"
check "pod requires non-root" true "$(q "$pod | .securityContext.runAsNonRoot")"

check "token can be enabled for an account that needs it" "true true" \
  "$(q "$pod | .automountServiceAccountToken" --set serviceAccount.automountToken=true) $(q 'select(.kind == "ServiceAccount") | .automountServiceAccountToken' --set serviceAccount.automountToken=true)"

# 11. PodDisruptionBudget.
check "PDB maxUnavailable 1" 1 "$(q 'select(.kind == "PodDisruptionBudget") | .spec.maxUnavailable')"
check "PDB selects the pods" "$(q "$dep | .spec.selector.matchLabels")" \
  "$(q 'select(.kind == "PodDisruptionBudget") | .spec.selector.matchLabels')"
check "PDB can be disabled" 0 \
  "$(count PodDisruptionBudget --set podDisruptionBudget.enabled=false)"

# 12. Pods spread across nodes.
check "spread by hostname by default" kubernetes.io/hostname \
  "$(q "$pod | .topologySpreadConstraints[0].topologyKey")"
check "spread is a preference" ScheduleAnyway \
  "$(q "$pod | .topologySpreadConstraints[0].whenUnsatisfiable")"
check "spread.strict makes the default spread required" DoNotSchedule \
  "$(q "$pod | .topologySpreadConstraints[0].whenUnsatisfiable" --set spread.strict=true)"
check "spread.strict keeps spreading by hostname" kubernetes.io/hostname \
  "$(q "$pod | .topologySpreadConstraints[0].topologyKey" --set spread.strict=true)"
check "spread: null falls back to a preference" ScheduleAnyway \
  "$(q "$pod | .topologySpreadConstraints[0].whenUnsatisfiable" --set spread=null)"
check "spread override replaces the default" topology.kubernetes.io/zone \
  "$(q "$pod | .topologySpreadConstraints[0].topologyKey" \
      --set-json 'topologySpreadConstraints=[{"maxSkew":1,"topologyKey":"topology.kubernetes.io/zone","whenUnsatisfiable":"DoNotSchedule"}]')"
check "spread can be turned off" 0 \
  "$(q "$pod | .topologySpreadConstraints | length" --set-json 'topologySpreadConstraints=[]')"

# 13. NetworkPolicy.
check "NetworkPolicy off by default" 0 "$(count NetworkPolicy)"
np='select(.kind == "NetworkPolicy") | .spec'
npargs=(--set networkPolicy.enabled=true --set-json 'networkPolicy.ingressFrom=[{"podSelector":{"matchLabels":{"role":"gateway"}}}]')
check "NetworkPolicy allows only the http port" http "$(q "$np | .ingress[0].ports[0].port" "${npargs[@]}")"
check "NetworkPolicy uses the given peers" gateway "$(q "$np | .ingress[0].from[0].podSelector.matchLabels.role" "${npargs[@]}")"
check "NetworkPolicy restricts ingress only" Ingress "$(q "$np | .policyTypes | join(\",\")" "${npargs[@]}")"

# 13b. Metrics port (M3): internal only, never on the Service.
check "metrics address passed to the app" :9464 "$(q "$(envq APP_METRICS_ADDR)")"
check "metrics container port from the address" 9464 \
  "$(q "$pod | .containers[0].ports[] | select(.name == \"metrics\") | .containerPort")"
check "metrics port follows a moved address" 9100 \
  "$(q "$pod | .containers[0].ports[] | select(.name == \"metrics\") | .containerPort" --set config.metricsAddr=0.0.0.0:9100)"
check "metrics port not on the Service" 0 \
  "$(qa '[select(.kind == "Service") | .spec.ports[] | select(.name == "metrics")] | length')"
check "scrape annotations by default" "true 9464 /metrics" \
  "$(qa "$dep | .spec.template.metadata.annotations | [.\"prometheus.io/scrape\", .\"prometheus.io/port\", .\"prometheus.io/path\"] | join(\" \")")"
check "scrape annotations can be turned off" null \
  "$(q "$dep | .spec.template.metadata.annotations" --set metrics.podAnnotations=false)"
check "metrics disabled: env is empty" "" "$(q "$(envq APP_METRICS_ADDR)" --set config.metricsAddr=)"
check "metrics disabled: no port" 0 \
  "$(qa "[$pod | .containers[0].ports[] | select(.name == \"metrics\")] | length" --set config.metricsAddr=)"
check "metrics disabled: no annotations" null \
  "$(q "$dep | .spec.template.metadata.annotations" --set config.metricsAddr=)"
check_fails "metrics address without a port fails" "config.metricsAddr" --set config.metricsAddr=localhost
check_fails "metrics port 0 fails" "config.metricsAddr" --set config.metricsAddr=:0
check_fails "metrics on the http port fails" "config.metricsAddr" --set config.metricsAddr=0.0.0.0:8080
check "NetworkPolicy: no metrics rule without scrapers" 1 \
  "$(q "$np | .ingress | length" "${npargs[@]}")"
check "NetworkPolicy: metrics rule for scrapers" "metrics monitoring" \
  "$(q "$np | .ingress[1] | [.ports[0].port, .from[0].namespaceSelector.matchLabels.team] | join(\" \")" "${npargs[@]}" \
      --set-json 'networkPolicy.metricsFrom=[{"namespaceSelector":{"matchLabels":{"team":"monitoring"}}}]')"

# Images must name a numeric user, or runAsNonRoot can't be verified when the
# chart's runAsUser isn't set. Dockerfiles have no trailing comments, so the
# line must be exactly this.
for f in Dockerfile deploy/Dockerfile.local; do
  check "$f USER is numeric" "USER 65532:65532" "$(grep '^USER' "$f")"
done

# 14. Schema validation of the default and an all-features render.
# Oldest Kubernetes minor the chart supports; pinned so results don't drift.
kube_version=1.31.0
# kubeconform_check <name> <helm args...>
kubeconform_check() {
  local name=$1 out; shift
  if out=$(render "$@" | go tool -modfile="$root/tools/go.mod" kubeconform -strict -summary -kubernetes-version "$kube_version" 2>&1); then
    pass "kubeconform $name"
  elif [ -z "${CI:-}" ] && grep -qiE "download|dial tcp|no such host|x509|tls" < <(printf '%s\n' "$out"); then
    echo "skip  kubeconform $name: schemas unreachable (offline?); CI runs it"
  else
    fail "kubeconform $name" "$out"
  fi
}
if go tool -modfile="$root/tools/go.mod" -n kubeconform >/dev/null 2>&1; then
  kubeconform_check defaults
  kubeconform_check "all features" --set networkPolicy.enabled=true \
    --set-json 'networkPolicy.metricsFrom=[{"namespaceSelector":{}}]'
elif [ -n "${CI:-}" ]; then
  fail "kubeconform" "go tool kubeconform unavailable (required in CI)"
else
  echo "skip  kubeconform unavailable (offline module download?); CI runs it"
fi

if [ "$failures" -gt 0 ]; then
  echo "HELM TESTS FAIL: $failures"
  exit 1
fi
echo "HELM TESTS PASS"
