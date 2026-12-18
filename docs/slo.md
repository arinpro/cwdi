# Service level objectives

Two SLOs, both measured over a rolling **30 days** from the service's own
request metric, `http_server_request_duration_seconds` (see the README's
Observability section). Each project should review these numbers before its
first release and change them here, in `deploy/alerts/slo.rules.yaml` and in
its tests, together.

| SLO | Objective | Error budget (30 days) |
|---|---|---|
| Availability | 99.9% of requests succeed | 0.1%: about 43 minutes of total outage |
| Latency | 99% of requests finish within 300 ms (p99 < 300 ms) | 1% of requests may be slower |

## What counts
- **Good request (availability):** any response that isn't a 5xx. A 4xx is
  the client's problem, not ours.
- **Fast request (latency):** answered in 300 ms or less. The histogram has a
  bucket at exactly 0.3 s, so this is counted, not estimated.
- **Excluded:** requests labelled `http_route="unmatched"` (paths with no
  route, and requests rejected before routing, such as a 413), and the
  kubelet probes `/healthz` and `/readyz`. Scanners and oversized uploads
  would otherwise move the numbers without saying anything about the
  service; steady probe 200s would dilute a real outage on a quiet service,
  and `/readyz` answers 503 on purpose while a pod drains (ADR 0004). If you
  add routes that aren't user traffic, add them to the exclusion.

## SLIs (PromQL)
Error ratios over a window `W`, for this service only. The metric name is
shared by every OpenTelemetry-instrumented service, and one scrape `job` may
cover many of them (annotation-based scraping puts every pod in one job), so
the rules select on `service_name`. The service sets it on every request
series from `OTEL_SERVICE_NAME` (default: the project name). Install the
rule file once per service; if you override `OTEL_SERVICE_NAME`, change the
selectors to match (`SLOMetricsMissing` fires until you do). Ratios are kept
per `namespace`, so prod and staging seen by one Prometheus have separate
SLOs and alerts say which one is failing. Scrape configs normally add
`namespace`; if yours doesn't, everything is one SLO. With several clusters
in one Prometheus, add your cluster label to the `by (...)` clauses too.

```promql
# Availability: share of requests that failed. The "or 0 *" fallback makes
# it 0, not missing, before any 5xx has been recorded.
(
  sum by (service_name, namespace) (rate(http_server_request_duration_seconds_count{service_name="cwdi", http_route!~"unmatched|/healthz|/readyz", http_response_status_code=~"5.."}[W]))
  or
  0 * sum by (service_name, namespace) (rate(http_server_request_duration_seconds_count{service_name="cwdi", http_route!~"unmatched|/healthz|/readyz"}[W]))
)
/
sum by (service_name, namespace) (rate(http_server_request_duration_seconds_count{service_name="cwdi", http_route!~"unmatched|/healthz|/readyz"}[W]))

# Latency: share of requests slower than 300 ms
1 - (
  sum by (service_name, namespace) (rate(http_server_request_duration_seconds_bucket{service_name="cwdi", http_route!~"unmatched|/healthz|/readyz", le="0.3"}[W]))
  /
  sum by (service_name, namespace) (rate(http_server_request_duration_seconds_count{service_name="cwdi", http_route!~"unmatched|/healthz|/readyz"}[W]))
)
```

`deploy/alerts/slo.rules.yaml` records these as
`service:slo_availability_errors:ratio_rate<W>` and
`service:slo_latency_errors:ratio_rate<W>` for W in 5m, 30m, 1h, 2h, 6h, 1d
and 3d.

## Alerts
Multi-window, multi-burn-rate alerts, from the Google SRE workbook,
"Alerting on SLOs". A burn rate of 1 spends the budget in exactly 30 days.
Each alert needs a long window, to show the burn is real, and a short one,
to show it's still happening, so alerts also resolve quickly.

| Alert | Fires when | Severity | Budget spent before it fires |
|---|---|---|---|
| `SLOAvailabilityBurnFast`, `SLOLatencyBurnFast` | burn > 14.4× over 1h **and** 5m, or > 6× over 6h **and** 30m | `page` | 2% or 5% |
| `SLOAvailabilityBurnSlow`, `SLOLatencyBurnSlow` | burn > 3× over 1d **and** 2h, or > 1× over 3d **and** 6h | `ticket` | 10% |
| `SLOLatencyBucketMissing` | traffic for 30m but no `le="0.3"` bucket, so latency isn't measured | `ticket` | n/a |
| `SLOMetricsMissing` | no request metrics with this `service_name` for 30m, so no SLO is measured | `ticket` | n/a |

Each alert links to its runbook through its `runbook_url` annotation:
[availability](runbooks/slo-availability-burn.md),
[latency](runbooks/slo-latency-burn.md). With no user traffic the ratios
are undefined and the burn alerts don't fire. If every pod is down, no
metrics arrive and only `SLOMetricsMissing` (a ticket) notices, after 30
minutes: page on a synthetic probe or on your platform's `up` alert if a
full outage must page sooner.

A pod's first 5xx of a given route and status creates a new series, and
`rate()` can't count a counter's first sample, so the errors in that first
scrape are missed. Sustained failures are caught one scrape later; only a
burst shorter than one scrape interval, on a pod that never had that error
before, goes uncounted.

## Error budget policy
- **Budget left:** ship as normal.
- **A fast-burn page:** mitigate first (roll back, scale out), then write a
  short incident note.
- **Budget exhausted for the 30-day window:** stop feature releases. Only
  reliability fixes and rollbacks ship until the budget recovers or the
  owner decides otherwise and records why.

## Before release
`make load` checks the latency target before code ships: 200 req/s for 60s
against the routes in `test/load/targets.txt`, failing if p99 is 300 ms or
more or the error rate 0.1% or more (one retry for noisy runners). It runs
on every push to main and in `release-check`. It measures one instance on a
CI runner, so it catches regressions, not production capacity.

## Using the rules
`deploy/alerts/slo.rules.yaml` is a plain Prometheus rule file, so
`promtool` can check and unit-test it (`make alerts-check`, in CI). For the
Prometheus Operator, wrap its `groups:` in a `PrometheusRule`:

```yaml
apiVersion: monitoring.coreos.com/v1
kind: PrometheusRule
metadata:
  name: cwdi-slo
spec:
  groups: # paste the groups from deploy/alerts/slo.rules.yaml here
```

Keep `runbook_url` as a repository path in this file: `make alerts-check`
fails unless it names a runbook that exists (an `#anchor` is fine). When you
publish the rules, rewrite it to the runbook's URL in the published copy,
for example with `yq` in your deploy step.
