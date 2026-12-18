# Architecture

```mermaid
flowchart LR
  env[Environment] --> cfg[internal/config\nLoad + validate]
  cfg --> main[cmd/server\nrun]
  main --> srv[internal/server\nServer]
  sig[SIGINT / SIGTERM] --> main
  client[HTTP client] --> mw[Middleware\ntelemetry → request ID → body cap → log → recover → 413 → route]
  mw --> mux[ServeMux\n/healthz /readyz /version + app routes]
  srv --- mw
  main --> tel[internal/telemetry\nOTel metrics + traces]
  tel --> metrics[Metrics server\nAPP_METRICS_ADDR /metrics]
  tel -. OTLP/HTTP .-> collector[Trace collector]
```

## Request path
`Wrap` (telemetry) → `requestID` → `capBody` → `logRequests` → `recoverer`
→ `rejectOversized` → `WrapMux` (route) → `ServeMux` → handler.

- **`Wrap` and `WrapMux`** are plain `func(http.Handler) http.Handler` hooks
  in `server.Options`, so `internal/server` never imports OpenTelemetry
  (ADR 0002). `cmd/server` plugs in `telemetry.Middleware` (outermost: it
  times everything and continues an incoming `traceparent`) and
  `telemetry.RouteMiddleware` (directly around the mux). The route hook has
  to sit inside `requestID`, because that middleware passes a copy of the
  request down and the mux's matched pattern is only visible on the copy.
  `telemetry.Middleware` labels any request the mux didn't match
  `unmatched` (a 404, or a 413 answered before routing), never the raw
  path; a panicking handler is still counted under its route.

- **`requestID`** keeps a valid incoming `X-Request-ID` (1–128 visible ASCII
  characters) or generates one, echoes it, and puts it in the context.
  `server.LogHandler` adds it as a top-level `request_id` to every record
  logged with that context, even under `WithGroup`. It's outermost so every
  log line carries it.
- **`capBody`** wraps the body in `http.MaxBytesReader`, so a chunked body
  over `APP_MAX_BODY_BYTES` fails the handler's read with
  `*http.MaxBytesError`. It wraps the real `ResponseWriter`, so net/http can
  close the connection.
- **`logRequests`** logs method, path, status and duration (never query
  strings or bodies), including the 500s and 413s produced inside it.
- **`recoverer`** turns panics into a 500 and an error log.
- **`rejectOversized`** answers 413 before routing when the declared
  `Content-Length` is over the limit.

`http.Server` also enforces read, write, idle and header-size limits.

## Lifecycle
1. `config.Load` validates all settings and reports every problem at once.
2. `server.Serve` starts accepting and marks the service ready.
3. On the first SIGINT/SIGTERM, readiness flips to 503 and keep-alives turn
   off, but the server keeps serving for `APP_SHUTDOWN_DRAIN` (5 s), so
   load balancers stop routing here before it stops accepting (ADR 0004).
4. `http.Server.Shutdown` then waits up to `APP_SHUTDOWN_TIMEOUT` for
   in-flight requests.
5. A second signal at any point exits immediately (exit code 1) with a
   warning.

## Telemetry
- Metrics go through an OpenTelemetry meter provider to a Prometheus
  registry, served by `server.ServeMetrics` on `APP_METRICS_ADDR`. A view
  allowlists the request-metric labels, because otelhttp also records
  `server.address` from the client's `Host` header, which would let clients
  create unbounded series. The exporter also stamps `service_name` (from
  `OTEL_SERVICE_NAME`) on every series: the metric name is shared by every
  OTel-instrumented service, so the SLO rules select on it.
- Traces use a batch span processor with OTLP/HTTP, so export never blocks a
  request.
- After the app server stops, the metrics server gets up to 1 s to stop and
  the final span flush up to 3 s: 4 s at worst, inside the chart's 5 s grace
  margin (ADR 0004). A second signal still exits immediately during both.
- The metrics server is not tied to the signal context: it keeps serving
  through the drain and stops after the app server. If it fails, the
  service stops rather than running without metrics.

## Deployment
The Helm chart derives `terminationGracePeriodSeconds` from the drain and
shutdown settings (ADR 0004) and sets `GOMEMLIMIT` from the memory limit.
Pods run under a tokenless ServiceAccount, are covered by a
PodDisruptionBudget and spread across nodes; a NetworkPolicy is optional.
The metrics port is on the pod (with `prometheus.io/*` annotations) but not
the Service; with the NetworkPolicy on, only `networkPolicy.metricsFrom`
peers can reach it.
`scripts/helm_test.sh` checks the rendered output.

## Decisions
See [adr/](adr/). Specs for larger features live in [specs/](specs/).
