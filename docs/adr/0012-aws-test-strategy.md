# 0012. AWS test strategy

- Status: Accepted
- Amended: 2026-12-18, before merge, after review: where emulator setup lives, real denial shapes (chosen by the author)
- Date: 2026-12-18
- Deciders: @arinpro
- Spec: [cwdi R1, load and top SQL](../specs/cwdi-load-and-top-sql.md)

## Context
Almost everything cwdi does depends on AWS responses. The spec's tests need:

- **Exact call counts:** 3 listing calls for 250 instances (AC4), and 1 + 1
  (+1) per view (AC9).
- **Timing and cancellation:** a client blocked for 5 s (AC16), and
  cancellation reaching the client (AC17).
- **Per-engine response shapes** for Aurora and RDS PostgreSQL and MySQL,
  MariaDB, Oracle and SQL Server (AC11).
- **Error paths:**
  - denials naming the missing action, with each service's own code (AC22)
  - Performance Insights turned off (AC21)
  - throttling and timeouts (F1, F2)
  - expired credentials (F3)
- **Mutating operations refused before signing** (AC19, ADR 0009).
- **Endpoint override shown in the header** (AC24).
- **Hostile content** in SQL text for the sanitiser (AC23, F11).

`make check` must stay fast, offline and green on macOS and Linux.
`make test-integration` exists for slower tests behind a build tag.

**The AWS Emulator** (github.com/aws/aws-emulator, CC0, checked 2026-12-18):
- **What it implements:**
  - `pi:GetResourceMetrics`, `DescribeDimensionKeys`,
    `GetDimensionKeyDetails` and `ListAvailableResourceDimensions`, and
    `rds:DescribeDBInstances`.
  - Load and dimension keys come from activity that its emulated database
    engines record as they run SQL, so tests can create real-looking load.
  - It evaluates IAM policies, so `AccessDenied` is real.
- **Gaps:**
  - `GetResourceMetrics` with `GroupBy` (load by wait, AC6) returns
    **501**.
  - OS counters such as `os.general.numVCPUs` return **0**.
  - It isn't confirmed which engines' data planes it runs.
- **Running it:**
  - Linux: a deb or RPM package, so CI is straightforward.
  - macOS: Docker only, from an image we build; there's no prebuilt image.
  - Telemetry is on by default (`--telemetry off`).
  - It's pointed at with `AWS_ENDPOINT_URL` and a CA bundle.
  - Its state lives in memory.
- **Pinning:** it changes many times a day, so it would be pinned under
  `tools/` like any other tool (`make pins-check`).

**Recorded fixtures** of real responses need a source: either captured from
a real account by a read-only script, with SQL text and identifiers
scrubbed, or hand-built from the API reference. Captured ones are closest
to reality per engine; hand-built ones need no account.

## Options considered
### Option A: Fakes and fixtures in `make check`, emulator in `test-integration`
- **Unit tests** use hand-written fakes behind ADR 0009's interfaces (call
  counting, blocking, injected errors, hostile strings). Per-engine JSON
  fixtures are decoded through the real SDK deserialisers.
- **Emulator tests** run in `make test-integration` and CI on Linux, with the
  emulator pinned under `tools/`. They cover what only a real wire can show:
  - the allow-list middleware against real signing (AC19);
  - the endpoint override (AC24);
  - listing and paging (AC4);
  - denial paths per service (AC22);
  - an assume-role profile resolving credentials (ADR 0009);
  - top SQL and SQL text on emulator-generated activity (AC10, AC12).
- Load by wait (AC6) and the vCPU count (AC8) stay fixture-only until the
  emulator implements them.
- **Pros:**
  - A fast, offline `make check`.
  - Real wire behaviour where it matters most: the read-only guarantee and
    the IAM errors.
  - Each gap has a named owner.
- **Cons:**
  - Two test styles to maintain.
  - Fixtures can drift from real AWS.
  - macOS developers need Docker to run integration tests locally.
- **Cost to change later:** low; the fakes are needed regardless.

### Option B: Fakes and fixtures only
As A's unit layer. No emulator anywhere.
- **Pros:** simplest; no new tool, Docker or pin.
- **Cons:**
  - Nothing exercises real SigV4 signing, middleware ordering or IAM
    evaluation.
  - AC19's "refused before signing" is tested only against our own fake
    stack.
- **Cost to change later:** low; A's layer can be added later.

### Option C: Emulator-first
Most AWS-facing tests run against the emulator, and fakes only cover timing
and cancellation.
- **Pros:** the most realistic behaviour, with fewer hand-written fixtures.
- **Cons:**
  - AC6 can't be tested at all (501).
  - `make check` would need Docker on macOS and get slower.
  - Every daily emulator change can break the suite.
- **Cost to change later:** medium.

## Decision
Option A. There are two layers.

**Unit tests (`make check`)** use hand-written fakes behind ADR 0009's
interfaces for call counts, blocking, cancellation, injected errors and
hostile strings. Per-engine JSON fixtures in `internal/aws/testdata/` are
decoded through the real SDK deserialisers. Fixtures are hand-built from the
API reference. Any captured from a real account must be scrubbed of SQL
text, identifiers and account IDs, and reviewed in the PR.

**Integration tests (`make test-integration`, CI on Linux)** run against the
AWS Emulator, pinned under `tools/` and started with `--telemetry off`.
Their setup (creating instances, generating activity) lives in
`test/integration` with plain SDK clients, under ADR 0009's one exception,
and refuses to run unless the endpoint is loopback. They cover:
- the allow-list middleware against real signing (AC19);
- the endpoint override (AC24);
- listing and paging (AC4);
- denial paths per service (AC22);
- an assume-role profile resolving credentials (ADR 0009), or a stubbed STS
  if the emulator's STS can't serve it;
- top SQL and SQL text on activity the tests generate (AC10, AC12).

Denial messages (AC22) are also fixture-tested with each service's real
error shape, because the emulator may not reproduce them.

Load by wait (AC6) and the vCPU count (AC8) are fixture-tested until the
emulator implements grouped `GetResourceMetrics` and OS counters. Product
code never special-cases the emulator (F14).

B was rejected because nothing would exercise real signing or IAM
evaluation, and the read-only promise deserves a real wire. C was rejected
because AC6 can't run on the emulator, and putting Docker and a
daily-changing tool in `make check` would make the gate slow and flaky.

## Consequences
- **Easier:**
  - `make check` stays fast and offline.
  - The read-only guarantee and the IAM errors are proven against a real
    AWS wire implementation.
- **Harder:**
  - Two test styles.
  - A pinned emulator to bump deliberately.
  - macOS developers need Docker for local integration runs.
- **Watch:**
  - Fixture drift. When real AWS behaviour disagrees with a fixture, fix
    the fixture and add a test.
  - The emulator implementing grouped metrics. When it does, move AC6 into
    integration.
  - Emulator bumps that break integration tests without any AWS change.
    Those mean the pin is moving too fast.
