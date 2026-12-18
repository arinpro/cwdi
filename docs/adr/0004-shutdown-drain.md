# 0004. Drain traffic before shutting down

- Status: Superseded by [0007](0007-retire-service-adrs-for-a-cli.md)
- Date: 2026-12-07
- Deciders: @arinpro

## Context
Today, on SIGTERM, `Server.Serve` (`internal/server/server.go`) marks itself
not-ready and calls `http.Server.Shutdown` at the same moment. `Shutdown`
closes the listener immediately. But load balancers and Kubernetes take a
few seconds to notice the failing readiness probe, or to remove the pod
from the Service endpoints, which happens asynchronously. During that
window, new connections are still routed to a pod that has stopped
accepting them, and are refused. Every rolling deploy therefore drops some
requests.

The [production-readiness bar](../production-readiness.md) requires:

- **Criterion 1:** `/readyz` returns 503 at once, the server keeps serving
  for `APP_SHUTDOWN_DRAIN` (default 5 s), then drains in-flight requests for
  up to `APP_SHUTDOWN_TIMEOUT` (10 s). A test proves a request arriving
  during the drain is served.
- **Criterion 5:** Helm's `terminationGracePeriodSeconds` is at least drain
  plus shutdown plus 5 s.
- **Failure modes:**
  - a second SIGTERM forces an immediate exit
  - drain plus shutdown exceeding the grace period fails config validation
- **Compatibility:** shutdown becomes slower by the drain, and `0s` turns it
  off.

Forces:
- **This is a failure-behaviour change,** which ADR 0001 says needs an ADR.
- **Not every platform is Kubernetes.** Cloud Run, Nomad, ECS and plain VMs
  behind a load balancer have the same propagation delay.
- **The image is distroless,** with no shell, so a `preStop: exec sleep`
  hook isn't possible. Recent Kubernetes versions offer a native `sleep`
  lifecycle action that needs no shell.
- **Local runs and tests** shouldn't wait 5 s every time they stop.
- **Operators need an escape hatch** when they want the process gone now.

## Options considered
### Option A: In-app drain, on by default
On the first SIGTERM, readiness flips to 503, the server keeps accepting for
`APP_SHUTDOWN_DRAIN` (5 s), then calls `Shutdown` with
`APP_SHUTDOWN_TIMEOUT`. A second signal exits immediately. Config
validation rejects inconsistent values, and Helm derives the grace period.

- **Pros:**
  - Works on every platform.
  - Testable in Go.
  - Matches criterion 1 exactly.
- **Cons:**
  - Every stop, including local `Ctrl-C`, waits 5 s unless the drain is set
    to `0s`. The second-signal rule softens this: press `Ctrl-C` twice.
- **Cost to change later:** low. It's a default value.

### Option B: Kubernetes `preStop` sleep, app unchanged
The Helm chart adds a native `lifecycle.preStop.sleep` of 5 s, so
Kubernetes delays SIGTERM while endpoints update. The application keeps its
current behaviour.

- **Pros:**
  - No application code.
  - The well-known Kubernetes pattern.
- **Cons:**
  - Kubernetes-only: other platforms still drop requests.
  - Needs a recent Kubernetes version for the native sleep action.
  - Not testable in the app's own tests.
  - Criterion 1 would be rewritten.
- **Cost to change later:** low.

### Option C: In-app drain, off by default, on in Helm
Same mechanism as A, but `APP_SHUTDOWN_DRAIN` defaults to `0s`, and the
Helm chart (and documentation for other platforms) sets `5s`.

- **Pros:**
  - Local runs and tests stop instantly.
  - Production gets the drain through the chart.
- **Cons:**
  - A deployment that doesn't use the chart silently drops requests unless
    someone remembers the setting. The safe behaviour isn't the default.
- **Cost to change later:** low.

## Decision
Option A. On the first SIGTERM, `/readyz` returns 503 and the server keeps
serving for `APP_SHUTDOWN_DRAIN` (default 5 s), then drains in-flight
requests for up to `APP_SHUTDOWN_TIMEOUT` (10 s). A second SIGTERM or SIGINT
exits immediately with a logged warning. The app validates only its own
values (drain ≥ 0, shutdown > 0), because it can't see the platform's grace
period. The Helm chart derives `terminationGracePeriodSeconds` from
drain + shutdown + 5 s, and fails to render if an override sets it lower.

The safe behaviour is the default and works on every platform, not only
Kubernetes. B leaves non-Kubernetes deployments dropping requests. C makes
forgetting a setting silently unsafe.

## Consequences
- **Easier:** zero dropped requests during rolling deploys on any platform,
  proven by a Go test.
- **Harder:** every stop waits 5 s. Locally, press Ctrl-C twice or set
  `APP_SHUTDOWN_DRAIN=0s`.

**Watch:**
- refused or reset connections during deploys (should be zero)
- deploys that take noticeably longer than replicas × 5 s
