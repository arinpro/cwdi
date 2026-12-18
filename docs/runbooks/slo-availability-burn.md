# SLO: availability error budget burn

Alerts: `SLOAvailabilityBurnFast` (severity `page`) and
`SLOAvailabilityBurnSlow` (severity `ticket`). Defined in
`deploy/alerts/slo.rules.yaml`; the SLO is in [../slo.md](../slo.md).

`<deployment>` below is the chart's Deployment:
`kubectl get deployment -l app.kubernetes.io/instance=<release> -o name`
(the name drops the chart suffix when the release name already contains it).

## What it means
More than 0.1% of routed requests are failing with a 5xx, fast enough to
spend the 30-day budget early:
- **Fast:** at 14.4× (1h and 5m) or 6× (6h and 30m), the budget is gone in
  about 2 to 5 days. Users are seeing errors now.
- **Slow:** at 3× (1d and 2h) or 1× (3d and 6h), a smaller steady leak that
  would still exhaust the budget within the month.

Requests labelled `http_route="unmatched"` and the kubelet probes
(`/healthz`, `/readyz`) are not counted. If the alert has a `namespace`
label, add `namespace="<it>"` to the queries below.

## Check
1. Is it still happening, and how bad?
   ```promql
   service:slo_availability_errors:ratio_rate5m{service_name="cwdi"}
   ```
2. Which routes and status codes?
   ```promql
   sum by (http_route, http_response_status_code) (
     rate(http_server_request_duration_seconds_count{service_name="cwdi", http_response_status_code=~"5.."}[5m]))
   ```
3. Did it start with a deploy? Compare the onset with the rollout history:
   `kubectl rollout history <deployment>`.
4. Are pods healthy?
   `kubectl get pods -l app.kubernetes.io/instance=<release>`. Look for
   restarts, `OOMKilled` and readiness failures. A rising `go_goroutines` or
   `process_resident_memory_bytes` near the memory limit points at a leak or
   overload.
5. Read the errors. Logs are JSON; 500s from panics are logged at `ERROR`
   with the request's `request_id` and `trace_id`:
   `kubectl logs -l app.kubernetes.io/instance=<release> --since=15m --tail=-1 --prefix --max-log-requests=20 | grep '"level":"ERROR"'`
(with `-l`, `kubectl logs` shows only 10 lines per pod unless `--tail=-1`).
   With tracing on, look up a `trace_id` in the tracing backend to see where
   the request failed.
6. Is a dependency failing? 502/503/504 usually come from something
   downstream.

## Mitigate
- **Started with a deploy:** roll back first, investigate after.
  `helm rollback <release>` (or `kubectl rollout undo <deployment>`).
- **Overload** (CPU at its limit, latency also burning): scale out with
  `kubectl scale <deployment> --replicas=<n>`,
  then raise `replicaCount` in your values so the next deploy keeps it.
- **One bad pod:** delete it; the PodDisruptionBudget keeps the others
  serving.
- **A failing dependency:** fail over or degrade the feature that uses it,
  and contact its owner.

## If `SLOMetricsMissing` fires
No request metrics carry `service_name="cwdi"`, so none of
the SLO alerts can fire. Probes keep the series alive while a pod runs, so
one of these is true:
- **The service is down or not scraped.** Check the pods, and the scrape
  target's health in Prometheus (`up`). Treat a full outage as a page.
- **`OTEL_SERVICE_NAME` changed.** Find what is exported:
  `count by (service_name) (http_server_request_duration_seconds_count)`.
  Change the `service_name` selectors in `deploy/alerts/slo.rules.yaml` and
  their tests to match, or restore the name.

## Escalate
Page the service owner if the fast alert keeps firing 30 minutes after
mitigation, or if more than half the budget is gone. After a page, write a
short incident note: what happened, impact, cause, what you changed.
Follow the error budget policy in [../slo.md](../slo.md).
