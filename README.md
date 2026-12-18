# cwdi

[![ci](https://github.com/arinpro/cwdi/actions/workflows/ci.yml/badge.svg)](https://github.com/arinpro/cwdi/actions/workflows/ci.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/arinpro/cwdi)](https://goreportcard.com/report/github.com/arinpro/cwdi)
<!-- scorecard-badge --> [![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/arinpro/cwdi/badge)](https://scorecard.dev/viewer/?uri=github.com/arinpro/cwdi)

A read-only terminal UI for engineers and DBAs to explore AWS CloudWatch
Database Insights (database load, top SQL, waits) without leaving the shell.

> **Status:** experimental (v0.x). APIs may change between minor versions.

## Why

<!-- The problem this solves and why existing options weren't enough.
     Two or three short paragraphs; link the spec in docs/specs. -->

## Quickstart

```bash
make setup   # first time: Homebrew tools; Go tools come from tools/go.mod
make run     # http://localhost:8080
curl localhost:8080/healthz   # {"status":"ok"}
make check   # everything CI runs
```

| Endpoint | Purpose |
|---|---|
| `GET /healthz` | Liveness: the process is up |
| `GET /readyz` | Readiness: accepting traffic (503 while shutting down) |
| `GET /version` | Build version, commit, date |

Configuration (environment):

| Variable | Default | Meaning |
|---|---|---|
| `APP_ADDR` | `:8080` | Listen address |
| `APP_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `APP_SHUTDOWN_DRAIN` | `5s` | After SIGTERM, keep serving (while `/readyz` is 503) so load balancers stop routing here; `0s` turns it off |
| `APP_SHUTDOWN_TIMEOUT` | `10s` | Grace period for in-flight requests |
| `APP_READ_HEADER_TIMEOUT` | `5s` | Slow-header protection |
| `APP_READ_TIMEOUT` | `15s` | Time to read the whole request |
| `APP_WRITE_TIMEOUT` | `30s` | Time to write the response (streaming handlers extend it per request) |
| `APP_IDLE_TIMEOUT` | `60s` | Keep-alive idle time |
| `APP_MAX_HEADER_BYTES` | `64KiB` | Request header cap (`B`, `KiB`, `MiB`, `GiB`); net/http allows about 4 KiB of slack above it, then answers 431 |
| `APP_MAX_BODY_BYTES` | `1MiB` | Request body cap: a larger declared body gets 413; a chunked one fails the handler's read with `*http.MaxBytesError` |
| `APP_METRICS_ADDR` | `:9464` | Internal listener for `GET /metrics`; empty turns metrics off; must not share `APP_ADDR`'s port |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | unset | Turns on trace export over OTLP/HTTP (or `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT`) |
| `OTEL_SERVICE_NAME` | `cwdi` | Service name in telemetry |

Other OpenTelemetry variables that apply: `OTEL_RESOURCE_ATTRIBUTES`, the
`OTEL_EXPORTER_OTLP_*` exporter settings (headers, timeout, compression,
certificates) and the `OTEL_BSP_*` batch settings. `OTEL_SDK_DISABLED=true`
and `OTEL_TRACES_EXPORTER=none` turn tracing off; metrics stay on (use
`APP_METRICS_ADDR=` to turn them off). Traces are exported only as
`http/protobuf`: `OTEL_TRACES_EXPORTER` other than `otlp`/`none`, or an OTLP
protocol other than `http/protobuf`, fails startup rather than losing every
trace. `OTEL_PROPAGATORS` is ignored: W3C trace context and baggage are
always used.

Invalid configuration fails fast at startup, listing every problem at once.

Every response carries an `X-Request-ID` (a valid incoming one is kept), and
every log line written with the request's context includes it as
`request_id`. On SIGTERM the service drains and then shuts down; a second
SIGTERM or Ctrl-C exits immediately.

## Observability
- **Metrics** on `APP_METRICS_ADDR` (`:9464`), never on the public port:
  `http_server_request_duration_seconds` (histogram; labels
  `http_request_method`, `http_response_status_code`, `http_route`,
  `service_name`) gives rate, errors (by status code) and latency per route
  pattern, plus Go
  runtime (`go_*`) and process (`process_*`) metrics and `target_info`
  (the service's resource attributes). Requests that match no route,
  including those answered before routing such as a 413, are labelled
  `http_route="unmatched"`. The histogram has a 0.3 s bucket for the
  latency SLO.
- **Traces** are exported only when an OTLP endpoint is set. An incoming W3C
  `traceparent` is continued either way, and log lines written with the
  request's context carry `trace_id` (and, with tracing on, this service's
  `span_id`).
- **Failure:** an unreachable collector never affects requests; export
  errors are logged at most once a minute.
- The implementation is confined to `internal/telemetry` (ADRs 0002, 0005).
- **SLOs and alerts:** 99.9% availability and p99 under 300 ms over 30 days
  ([docs/slo.md](docs/slo.md)). Burn-rate alert rules are in
  `deploy/alerts/`, unit-tested with promtool (`make alerts-check`), and each
  links to a runbook in [docs/runbooks/](docs/runbooks/).
- **Operations:** [docs/rollout.md](docs/rollout.md) (rollout and rollback),
  a [runbook template](docs/runbooks/TEMPLATE.md) and an
  [incident and postmortem template](docs/incidents/TEMPLATE.md).
- **Production-readiness bar:** what the service guarantees, item by item,
  in [docs/production-readiness.md](docs/production-readiness.md).

## Install

| Method | Command |
|---|---|
| Binary | Download from [Releases](https://github.com/arinpro/cwdi/releases), then `./server` |
| Container | `docker run -p 8080:8080 ghcr.io/arinpro/cwdi:<version>` |
| Kubernetes | `helm install cwdi ./deploy/helm/cwdi` |
| From source | `docker compose -f deploy/compose.yaml up --build`, or `make run` |

### Kubernetes

The Helm chart in `deploy/helm/cwdi` passes every setting
above through `config` in `values.yaml` and adds what a production
cluster expects:

- **Grace period** derived from `config.shutdownDrain` +
  `config.shutdownTimeout` + 5s. Setting `terminationGracePeriodSeconds`
  lower fails the render, since pods would be killed mid-drain.
- **`GOMEMLIMIT`** at 90% of `resources.limits.memory`, so the garbage
  collector works within the container's limit.
- **A dedicated ServiceAccount** with no API token mounted.
- **A PodDisruptionBudget** (`maxUnavailable: 1`).
- **Pod spreading** across nodes (a preference, so small clusters still
  schedule).
- **An optional NetworkPolicy** limiting ingress to the http port.

`make helm-lint` lints the chart, tests its rendered output and validates
it against Kubernetes schemas.

Every release is signed and comes with SBOMs and build provenance. The
commands to verify a download are at the bottom of each release's notes.

## API

[api/openapi.yaml](api/openapi.yaml) is the HTTP contract: every route,
status code and response field. The contract test fails if the code and the
spec disagree in either direction, so the spec can't drift.

## How it works

See [docs/architecture.md](docs/architecture.md) and the decisions in
[docs/adr](docs/adr). In short: `cmd/server` wires config, logging and the
server; `internal/server` owns routing, middleware (request logging without
query strings, panic recovery) and a graceful shutdown that flips readiness
before draining connections.

## Limitations and non-goals

<!-- What this deliberately doesn't do. Honest limits read as maturity. -->

## Engineering practices

- **Quality gate:** `make check` runs gofmt, golangci-lint (incl. gosec,
  errorlint, bodyclose, contextcheck), race tests with ≥70% coverage,
  govulncheck, gitleaks, the pin and licence checks and a build. CI runs the
  same checks plus fuzzing, chart and alert tests, and a smoke test against
  the real binary.
- **Tests:** in layers.
  - Unit: table-driven tests, `httptest`, `Example` tests and fuzz targets.
  - Contract: `api/contract_test.go` checks the real handler chain against
    `api/openapi.yaml`.
  - Integration: `make test-integration` (in CI) runs the race-built binary
    with the contract, trace export to an OTLP receiver, the shutdown drain
    under traffic, and startup failures.
  - `make smoke`: a quick shell check of the binary.
  - Load: `make load` sends 200 req/s for 60s and fails if p99 is 300 ms or
    more or errors 0.1% or more (the SLO); it runs on main and in
    `release-check`.
- **Decisions:** recorded as ADRs in [docs/adr](docs/adr).
- **Releases:** [semver](COMPATIBILITY.md); GoReleaser builds linux/darwin ×
  amd64/arm64 binaries and a multi-arch image on GHCR, with a changelog from
  Conventional Commits. The release config is checked on every relevant PR.
- **Supply chain:** cosign-signed checksums and images (keyless), SPDX SBOMs
  and build-provenance attestations. Everything a build pulls in is pinned,
  and `make pins-check` (in CI) fails if something isn't:
  - GitHub Actions by commit SHA (version in a comment);
  - base images by digest;
  - Go tools as `tool` directives in `tools/go.mod` (run with
    `go tool -modfile=tools/go.mod <tool>`), container tools by digest in
    `tools/images.Dockerfile`, other binaries in `tools/versions.env`.

  Dependabot updates all of these except `tools/versions.env`: bump it when
  Dependabot bumps the matching action (`make tools` shows local drift).
  `make licenses` enforces the licence policy (ADR 0003, exceptions in
  `licenses/exceptions.yaml`), and every release ships
  `THIRD_PARTY_NOTICES`. CodeQL runs on PRs and weekly; `release-check`
  scans the images with Trivy and fails on fixable HIGH or CRITICAL
  vulnerabilities, also weekly.
- **Performance:** benchmarks with method and results in
  [docs/benchmarks.md](docs/benchmarks.md).
- **AI-assisted:** developed with Claude Code. Specs, design decisions and
  final reviews are mine; automated guardrails keep tests and checks honest.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) and the
[code of conduct](CODE_OF_CONDUCT.md). Help: [SUPPORT.md](SUPPORT.md).
Security issues: [SECURITY.md](SECURITY.md).

## License

[Apache-2.0](LICENSE)
