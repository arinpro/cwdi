# SLO: latency error budget burn

Alerts: `SLOLatencyBurnFast` (severity `page`), `SLOLatencyBurnSlow` and
`SLOLatencyBucketMissing` (severity `ticket`). Defined in
`deploy/alerts/slo.rules.yaml`; the SLO is in [../slo.md](../slo.md).

`<deployment>` below is the chart's Deployment:
`kubectl get deployment -l app.kubernetes.io/instance=<release> -o name`
(the name drops the chart suffix when the release name already contains it).

## What it means
More than 1% of routed requests are taking longer than 300 ms, fast enough
to spend the 30-day budget early. The fast alert means users are seeing
slow responses now; the slow alert means a steady regression that would
exhaust the budget within the month.

## Check
1. How bad, and since when?
   ```promql
   service:slo_latency_errors:ratio_rate5m{service_name="cwdi"}
   histogram_quantile(0.99, sum by (le) (rate(http_server_request_duration_seconds_bucket{service_name="cwdi", http_route!~"unmatched|/healthz|/readyz"}[5m])))
   ```
2. Which routes are slow?
   ```promql
   histogram_quantile(0.99, sum by (le, http_route) (
     rate(http_server_request_duration_seconds_bucket{service_name="cwdi", http_route!~"unmatched|/healthz|/readyz"}[5m])))
   ```
3. Did it start with a deploy? Compare with
   `kubectl rollout history <deployment>`.
4. Is the service starved?
   - **CPU throttling:** compare CPU use with the container's limit.
   - **Memory pressure:** `process_resident_memory_bytes` near the limit
     makes Go's GC work harder (the chart sets `GOMEMLIMIT` to 90% of it);
     `go_gc_duration_seconds` rising confirms it.
   - **Goroutine build-up:** a rising `go_goroutines` usually means requests
     are waiting on something slow.
5. Is a dependency slow? With tracing on, open a slow request's trace (its
   `trace_id` is in the access log) and see which span takes the time.
6. Did traffic jump? Compare `sum(rate(http_server_request_duration_seconds_count{service_name="cwdi"}[5m]))`
   with last week's.

## Mitigate
- **Started with a deploy:** `helm rollback <release>`.
- **Overload or CPU throttling:** scale out with
  `kubectl scale <deployment> --replicas=<n>`,
  or raise the CPU limit, then make it permanent in your values.
- **Memory pressure:** raise the memory limit (`GOMEMLIMIT` follows it).
- **A slow dependency:** add or tighten its timeout, serve a degraded
  response, and contact its owner.

## If `SLOLatencyBucketMissing` fires
The service has traffic but exports no `le="0.3"` bucket, so the latency
SLO isn't measured and its burn alerts can't fire. Usually the histogram
buckets changed in `internal/telemetry` (they must include `0.3`; a test,
`TestHistogramHasSLOBucket`, guards it). (A changed `OTEL_SERVICE_NAME`
raises `SLOMetricsMissing` instead.) Check what is exported:
```promql
count by (le) (http_server_request_duration_seconds_bucket{service_name="cwdi"})
```
Restore the bucket, or change the SLO threshold, the rules and their tests
together.

## Escalate
Page the service owner if the fast alert keeps firing 30 minutes after
mitigation. After a page, write a short incident note, and follow the
error budget policy in [../slo.md](../slo.md).
