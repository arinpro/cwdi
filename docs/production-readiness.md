# Production-readiness bar

What this service guarantees out of the box, each item backed by a test or a
CI check. ADRs, comments and tests cite these by number ("criterion 7").
Numbers are defaults; a project can override them. If you change a
default, update the item here so the ADRs and tests that cite it stay true.

## Runtime
1. On SIGTERM, `/readyz` returns 503 at once, but the server keeps serving
   for `APP_SHUTDOWN_DRAIN` (default 5 s), then drains in-flight requests
   for up to `APP_SHUTDOWN_TIMEOUT` (10 s). A test proves a request arriving
   during the drain window succeeds.
2. Server limits are set and configurable:
   - read 15 s, write 30 s, idle 60 s
   - max header size 64 KiB
   - request bodies over `APP_MAX_BODY_BYTES` (default 1 MiB) get a 413
3. Helm sets `GOMEMLIMIT` to 90% of the container's memory limit.
4. Every request has an ID. A valid incoming `X-Request-ID` is kept,
   otherwise one is generated. It's echoed in the response and appears in
   every log line for that request.
5. The Helm chart renders:
   - a PodDisruptionBudget, and spreading of pods across nodes
   - a dedicated ServiceAccount with no API token mounted
   - an optional NetworkPolicy
   - `terminationGracePeriodSeconds` of at least drain + shutdown + 5 s

   CI checks the rendered output.

## Observability (OpenTelemetry)
6. Request rate, error and duration metrics per route pattern, following
   OTel naming conventions, served on `/metrics` on a separate internal port
   (`APP_METRICS_ADDR`, default `:9464`), never on the public port.
7. Tracing is off by default and turns on through the standard
   `OTEL_EXPORTER_OTLP_ENDPOINT`. An incoming `traceparent` is continued,
   and the trace and span IDs appear in logs.
8. Telemetry never breaks requests. A test with an unreachable exporter
   shows requests still succeed and latency is unaffected.
9. Monitoring and operations files are included:
   - `docs/slo.md`: 99.9% availability over 30 days, p99 under 300 ms
   - `deploy/alerts/`: burn-rate alert rules, validated in CI
   - each alert links to a runbook that exists

## Supply chain
10. Every GitHub Action is pinned to a full commit SHA, and a CI check fails
    on any action that isn't. All tool versions live pinned in one place,
    with no `@latest`.
11. The base image is pinned by digest and kept current by Dependabot.
12. `make licenses` fails on any licence outside MIT, BSD-2/3-Clause,
    Apache-2.0, ISC and MPL-2.0 in a module that ships (compiled into the
    binary or copied into the image). Test-only and tool dependencies are
    reported, and fail only for AGPL, SSPL or BUSL. Exceptions need an entry
    with a reason and a review-by date; an expired exception fails. It runs
    in CI. Releases include a generated `THIRD_PARTY_NOTICES` file in the
    archives and the image (ADR 0003).
13. CodeQL runs on PRs and weekly. `release-check` scans the image and fails
    on fixable HIGH or CRITICAL vulnerabilities.

## Tests
14. `api/openapi.yaml` describes every route. A contract test fails if a
    registered route, status code or response field is missing from the
    spec, or the other way round.
15. Integration tests live behind a build tag and run with
    `make test-integration` against the real binary. CI runs them.
16. `make load` sends 200 req/s for 60 s and fails if p99 is 300 ms or more,
    or the error rate is 0.1% or more. It runs on pushes to main and in
    `release-check`, not on every PR (shared CI runners are too noisy).
