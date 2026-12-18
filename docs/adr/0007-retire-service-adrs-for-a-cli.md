# 0007. Retire the service ADRs now that cwdi is a CLI

- Status: Accepted
- Amended: 2026-12-18, before merge, after review: cwdi ships no container image (chosen by the author)
- Supersedes: [0002](0002-opentelemetry-for-observability.md), [0004](0004-shutdown-drain.md), [0005](0005-opentelemetry-dependency-budget.md)
- Date: 2026-12-18
- Deciders: @arinpro
- Spec: [cwdi R1, load and top SQL](../specs/cwdi-load-and-top-sql.md)

## Context
cwdi was generated from a service template and is now a CLI: a
terminal UI the user starts, looks at, and quits. Milestone M1 of the
[spec](../specs/cwdi-load-and-top-sql.md) removes the HTTP server, OpenAPI
contract, Helm chart, alerts, load test and telemetry. Three accepted ADRs
exist only for those parts:

- [0002](0002-opentelemetry-for-observability.md): OpenTelemetry metrics
  and traces. It also sets the project's **dependency rule**: a dependency
  compiled into the binary needs the standard library to fall short of a
  production-readiness criterion, a passing licence, confinement to one
  package, and an ADR.
- [0004](0004-shutdown-drain.md): draining HTTP traffic before shutdown.
- [0005](0005-opentelemetry-dependency-budget.md): OpenTelemetry's
  dependency budget, which amends 0002's thresholds.

The [production-readiness bar](../production-readiness.md) these ADRs cite
is service-shaped: criteria 1–9, 14 and 16 are about the HTTP server, Helm,
metrics, alerts and load. Criteria 10, 12, CodeQL from 13 (supply chain)
and 15 (integration tests) still apply to a CLI; 11 and the image scan in 13
only concern a container image.

What the spec requires:
- **Shutdown:** `q` or `Ctrl-C` exits with code 0 and restores the
  terminal, even with calls in flight (AC18). A panic restores the terminal
  first (F15). Nothing needs to drain.
- **Privacy:** cwdi writes nothing to stdout once it's running, and nothing
  to disk. SQL text never reaches logs (goal 6, AC20).
- **Diagnosis:** AWS errors, throttling and staleness are shown in the UI
  (F1–F4, AC22). Nothing in the spec asks for metrics, traces or a log.

Forces:
- **R1 still needs new dependencies:** the AWS SDK and a TUI library (ADR
  0008). 0002's rule is written against readiness criteria that M1 deletes,
  so it must be restated, not dropped.
- **Users run cwdi on their own laptops.** Exporting telemetry from there
  would send instance identifiers and SQL dimensions to an endpoint.
- **Debugging AWS behaviour** (throttling, slow calls, odd responses) is
  the support question most likely to come up.

## Options considered
### Option A: Retire all three, carry over the dependency rule, no replacement
Mark 0002, 0004 and 0005 `Superseded by 0007`. Restate 0002's dependency
rule with "the standard library can't meet a spec requirement" in place of
"a production-readiness criterion". M1 rewrites the readiness bar for a
CLI: it keeps 10–13 and 15, and adds the CLI's own criteria (terminal
restored, read-only allow-list, nothing written to disk). There's no
runtime telemetry or log; problems show in the UI and on stderr after
exit.
- **Pros:** the smallest binary and dependency surface; matches the spec
  as written; nothing to keep private on disk.
- **Cons:** no record of AWS calls for a bug report beyond what the UI
  shows.
- **Cost to change later:** low. A debug log (Option B) can be added in a
  later release without breaking anything.

### Option B: As A, plus an opt-in `--debug-log FILE`
Same as A, and `--debug-log FILE` writes one JSON line per AWS call:
operation, duration, attempts, request ID, error code. It never writes SQL
text or dimension values. With the flag unset, nothing is written.
- **Pros:** bug reports and throttling investigations get facts; `slog`
  from the standard library is enough.
- **Cons:** changes the spec: "nothing to disk" becomes "nothing to disk
  unless you ask", and it needs a new acceptance criterion, a flag and a
  threat-model row. A future change could leak SQL into the file.
- **Cost to change later:** low to add; removing the flag later is a
  breaking change under `COMPATIBILITY.md`.

### Option C: Retire 0004 only, keep OpenTelemetry for opt-in tracing
Keep 0002 and 0005 and trace AWS SDK calls through OTLP when
`OTEL_EXPORTER_OTLP_ENDPOINT` is set.
- **Pros:** detailed latency data, in a standard format.
- **Cons:** roughly triples the binary (0005 measured 17.8 MB against 6.4
  MB) for a CLI that rarely needs it; it exports instance and SQL dimensions
  off the laptop; it keeps a service-shaped readiness bar alive.
- **Cost to change later:** medium; the instrumentation spreads into the
  AWS client layer.

## Decision
Option A. ADRs 0002, 0004 and 0005 are superseded by this ADR: cwdi has no
HTTP server to drain and no telemetry to export.

0002's dependency rule carries over, restated. A dependency compiled into
the binary is allowed only when all four of these hold:
1. the standard library can't meet a requirement in an agreed spec;
2. its licence passes ADR 0003;
3. it is confined to one package;
4. an ADR records it.

Test-only and tool dependencies need rules 1–3 and a justification in the
approved milestone plan.

cwdi ships release archives only, no container image: M1 removes the
`Dockerfile`, `deploy/` and the image scan. M1 rewrites
`docs/production-readiness.md` for a CLI. It keeps the supply-chain criteria
that don't concern an image (today 10, 12, and CodeQL from 13) and the
integration-test criterion (15), drops base-image pinning (11) and the image
scan (part of 13), and adds the CLI's own: the terminal is restored on
exit and on panic, only allow-listed read operations are made, and nothing is written to disk. cwdi has no
runtime telemetry or log file; problems are shown in the UI and, after
exit, on stderr.

B was rejected for now: a debug log trades the "nothing to disk" promise
for diagnostics nobody has asked for yet, and it can be added later without
breaking anything. C was rejected because tracing roughly triples the
binary and would export instance and SQL dimensions off users' laptops.

## Consequences
- **Easier:** the smallest binary and dependency surface. The privacy
  promise is simple to state and test. The readiness bar matches what cwdi
  is.
- **Harder:** bug reports about AWS behaviour depend on what the UI shows
  and on the user's own description.
- **Watch:** if two or more issues can't be diagnosed without a record of
  AWS calls, revisit with Option B.
