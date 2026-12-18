# 0002. OpenTelemetry for metrics and tracing

- Status: Superseded by [0007](0007-retire-service-adrs-for-a-cli.md)
- Date: 2026-12-07
- Deciders: @arinpro

## Context
The template's rule is "Standard library only". The
[production-readiness bar](../production-readiness.md) (criteria 6–8)
requires, for every generated service:

- **Metrics:** request rate, error and duration metrics per route pattern,
  on an internal `/metrics` port.
- **Tracing:** off by default, turned on by the standard
  `OTEL_EXPORTER_OTLP_ENDPOINT`. An incoming `traceparent` is continued, and
  trace and span IDs appear in logs.
- **Isolation:** telemetry failures never affect requests.

The standard library has no metrics exposition, tracing or exporters, so
meeting these criteria means either a dependency or writing the pieces
ourselves. When specifying the service, the maintainer agreed that the
rule should bend for observability. This ADR records how far it bends.

Forces:
- **Every generated service inherits the choice,** so dependency size,
  licences and churn are multiplied across all of them.
- **Licence policy (ADR on licences, pending):** permissive licences only.
  The OpenTelemetry Go modules are Apache-2.0. Their transitive
  dependencies need checking under that policy (production-readiness
  criterion 12).
- **Go version:** OpenTelemetry Go supports only recent Go releases, so the
  template's `go 1.23` directive would have to move up. (1.23 is already
  outside Go's own support window, so this is due regardless.)
- **Vendor neutrality:** operators of a commercial service will use whatever
  backend they already run (Prometheus, Grafana, Datadog, Honeycomb, a
  cloud provider's own).
- **The decision should also set the rule for future dependency
  exceptions,** so this one doesn't quietly become "anything goes."

## Options considered
### Option A: OpenTelemetry SDK, confined to one package
The OTel SDK provides metrics and traces. Metrics are exposed through the
OTel Prometheus exporter on `/metrics`, and traces go through the OTLP
exporter when the endpoint is set. HTTP instrumentation uses `otelhttp`. All
SDK and exporter wiring lives in one `internal/telemetry` package;
application code uses only the OTel API, never the SDK.

- **Pros:**
  - Vendor-neutral industry standard.
  - Meets criteria 6–8 completely.
  - Standard semantic conventions, so dashboards and alerts are portable.
  - Log correlation via trace context.
  - Swapping backends is configuration, not code.
- **Cons:**
  - The largest dependency tree of the options, roughly tens of modules,
    including the Prometheus client and protobuf.
  - Historically fast-moving APIs: metrics are now stable; some contrib
    packages are not.
  - Forces a Go version bump.
  - More to review on every Dependabot cycle.
- **Cost to change later:** low between backends (configuration). High to
  remove OTel itself, but contained by the single package.

### Option B: Prometheus client for metrics, no tracing
`prometheus/client_golang` provides metrics on `/metrics`. There's no span
export: incoming `traceparent` is parsed only so a trace ID can go into logs.

- **Pros:**
  - Smaller, very mature, stable API.
  - Prometheus is the most common metrics backend.
- **Cons:**
  - Doesn't meet criterion 7 (no tracing), so the bar would need changing.
  - Tied to the Prometheus metrics model.
  - Request flows across services can't be followed.
- **Cost to change later:** medium to high. Adding tracing later means
  adopting OTel anyway and re-instrumenting every metric site.

### Option C: Standard library only
Hand-written Prometheus text output (counters and histograms) and W3C
`traceparent` parsing for log correlation. No exporters.

- **Pros:**
  - Zero dependencies, so no licence or supply-chain surface.
  - Keeps the current rule intact.
- **Cons:**
  - Doesn't meet criterion 7.
  - We own a metrics implementation: histogram buckets, concurrency and
    format correctness, all subtle and easy to get wrong.
  - No ecosystem compatibility beyond Prometheus scraping.
- **Cost to change later:** high. A future move to OTel replaces all of it.

## Decision
Option A: the OpenTelemetry SDK, confined to `internal/telemetry`.
Application code uses only the OTel API.
- **Metrics** go out through the OTel Prometheus exporter on the internal
  port.
- **Traces** go out through OTLP when `OTEL_EXPORTER_OTLP_ENDPOINT` is set.
- **HTTP** is instrumented with `otelhttp`.

B and C were rejected because they fail production-readiness criterion 7
(tracing), and adding tracing later would mean re-instrumenting everything.

The rule becomes "standard library first". A new dependency compiled into
the service binary is allowed only when all four of these hold:
1. the standard library cannot meet a production-readiness criterion;
2. its licence passes the licence policy;
3. it is confined to one package;
4. an ADR records it.

Test-only and tool dependencies must meet rules 1–3 and be justified in the
approved milestone plan; they don't need an ADR.

## Consequences
- **Easier:** any backend works by configuration, and standard semantic
  conventions make dashboards portable.
- **Easier:** logs, metrics and traces correlate.
- **Harder:** tens of transitive modules to keep updated and
  licence-checked.
- **Harder:** the Go directive must move to a supported release.

**Watch:**
- the direct plus indirect module count (revisit above 60)
- binary size growth over 30%
- any breaking OTel upgrade

If two of these happen, revisit this ADR. (Revisited on 2026-12-07: both tripped; ADR 0005 keeps this design and replaces these thresholds.)
