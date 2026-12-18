# 0005. OpenTelemetry dependency budget

- Status: Superseded by [0007](0007-retire-service-adrs-for-a-cli.md)
- Date: 2026-12-07
- Deciders: @arinpro

## Context
ADR 0002 adopted OpenTelemetry and set watch thresholds: revisit if the
module count passes 60 and the binary grows more than 30%. Before
milestone M3 wrote any code, a probe built with ADR 0002's design (OTel
SDK, Prometheus exporter, OTLP/HTTP traces, `otelhttp`) measured:

| Linked in | Binary | Growth | Linked modules |
|---|---|---|---|
| Today's service (standard library only) | 6.4 MB | – | 0 |
| OTel API + SDK, no exporters | 7.4 MB | +20% | 12 |
| `otelhttp` | 7.9 MB | +29% | 10 |
| Metrics: SDK + Prometheus exporter | 9.9 MB | +62% | 21 |
| Traces: SDK + OTLP/HTTP exporter | 13.9 MB | +126% | 22 |
| All of ADR 0002 | 17.8 MB | +191% | 33 (80 in the module graph) |

Both thresholds trip at once. Most of the cost is the trace exporter, which
links gRPC and protobuf even in its HTTP form. Requirement: the
[production-readiness bar](../production-readiness.md), criteria 6–8.

## Options considered
### Option A: keep full OpenTelemetry, replace the thresholds
**Pros:** criteria 6–8 met in full with maintained, standard code.
**Cons:** the largest binary and dependency tree.
**Cost to change later:** low; everything stays inside `internal/telemetry`.

### Option B: in-house OTLP/JSON trace exporter
About 10 MB instead of 17.8 MB. **Cons:** we'd own roughly 200 lines of
protocol code (batching, retries) that must track the OTLP spec.

### Option C: metrics now, tracing deferred
About 10 MB. **Cons:** this is the option ADR 0002 rejected, because adding
tracing later means re-instrumenting.

## Decision
Option A. Keep ADR 0002's design as decided. The original thresholds were
estimates. For a production service, size and module count matter less than
how much code we depend on, which milestone M4 controls with pinned
versions, govulncheck, the licence gate and Dependabot.

## Consequences
- **Easier:** production-readiness criteria 6–8 met in full with
  standard, vendor-neutral telemetry.
- **Harder:** a larger dependency surface to keep updated, gRPC and
  protobuf included.

**Watch** (replaces ADR 0002's thresholds; the baseline is M3's release
build):
- the release binary over 25 MB
- more than 45 modules linked into the binary
- any HIGH or CRITICAL vulnerability in an OTel dependency that stays open
  for more than 14 days
