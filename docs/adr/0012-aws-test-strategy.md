# 0012. AWS test strategy

- Status: Proposed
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
  - `AccessDenied` naming the missing action (AC22)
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
  - IAM `AccessDenied` paths (AC22);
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
<!-- The author's choice: written by them, or chosen from drafted options. -->

## Consequences
<!-- The author's choice, with the Decision: what becomes easier, what
     becomes harder, and what we'll watch to know if this was wrong. -->
