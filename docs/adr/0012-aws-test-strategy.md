# 0012. AWS test strategy

- Status: Accepted
- Amended: 2026-12-18, before merge, after review: where emulator setup lives, real denial shapes (chosen by the author)
- Amended: 2026-12-18, after merge, when planning M2: the emulator's documented behaviour; denials and assume-role leave the emulator; an M2 spike settles RDS and Performance Insights coverage (chosen by the author)
- Amended: 2026-12-18, in M2b: the spike's results; assume-role runs on the emulator's own STS behind a recording proxy (approved with the M2 plan); AC4 stays fixture-only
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
- **What it implements** (*amended:* unverified; see the correction below):
  - `pi:GetResourceMetrics`, `DescribeDimensionKeys`,
    `GetDimensionKeyDetails` and `ListAvailableResourceDimensions`, and
    `rds:DescribeDBInstances`.
  - Load and dimension keys come from activity that its emulated database
    engines record as they run SQL, so tests can create real-looking load.
  - ~~It evaluates IAM policies, so `AccessDenied` is real.~~

  *Corrected when planning M2 (2026-12-18), from the emulator's user guide
  (fidelity, security, CLI reference) and release notes:*
  - The emulator **never denies a request signed with its own key**. IAM
    policies are evaluated by some services, "not the same way as AWS";
    the docs say not to use it to test security. Its `AccessDenied` means
    a bad signature, not a missing permission.
  - The user guide documents neither RDS nor Performance Insights. RDS
    appears in release notes (including served database endpoints);
    Performance Insights support is unconfirmed. The operation list above
    is unverified.
  - STS `AssumeRole` isn't documented; only `AssumeRoleWithWebIdentity`
    is named.
  - On start it writes fresh credentials, a config file and its CA into a
    per-port folder under `HOME`.
  - Unimplemented operations answer `501 NotImplemented`.
- **Gaps:**
  - `GetResourceMetrics` with `GroupBy` (load by wait, AC6) returns
    **501**.
  - OS counters such as `os.general.numVCPUs` return **0**.
  - *Amended:* both gaps are unverified too; the M2 spike checks them.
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
*Amended:* the options as presented before the M2 correction; where they
rely on the emulator's IAM evaluation or its gaps, see Context.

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
    the IAM errors. *Amended:* not the IAM errors (see Context).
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
and refuses to run unless the endpoint is loopback. *Amended:* they run
the emulator with `HOME` set to a temporary directory, so its generated
credentials never land in the developer's home. They cover:
- the allow-list middleware against real signing (AC19) *(amended in
  M2b: mutating calls through a session's own clients, in an
  integration-tagged test in `internal/aws`, since cwdi's exported API
  can't send one)*;
- the endpoint override (AC24);
- listing and paging (AC4) *(amended in M2b: fixture-only; the emulator
  allows 40 instances per region, see Consequences)*;
- ~~denial paths per service (AC22);~~ *Amended:* not on the emulator,
  which never denies its own signed requests; AC22 is fixture-only (see
  below);
- an assume-role profile resolving credentials (ADR 0009) ~~, or a stubbed
  STS if the emulator's STS can't serve it~~ ~~*Amended:* against a stubbed
  STS (a loopback `httptest` server answering `AssumeRole`), since the
  emulator doesn't document `AssumeRole`. The stub hands out the
  emulator's generated key pair (read from its folder under the temporary
  `HOME`), because the emulator rejects requests signed with any other
  key~~ *Amended in M2b:* against the emulator's own STS, which the spike
  found serves `AssumeRole`. `AWS_ENDPOINT_URL_STS` and `AWS_ENDPOINT_URL`
  point at a plain-HTTP loopback proxy that forwards to the emulator and
  records each request's operation and signing key. The test fails unless
  the listing is signed with the role session's key and token, so an
  ignored role is caught even though the source key is valid;
- top SQL and SQL text on activity the tests generate (AC10, AC12).

Denial messages (AC22) are fixture-tested with each service's real error
shape. *Amended:* this is their only test layer, because the emulator
never returns a policy denial.

*Amended:* M2 starts with a spike that runs the pinned emulator and records
which of `rds:DescribeDBInstances` and the Performance Insights reads it
really serves, and whether a created instance produces Performance
Insights activity. Each item in the list above that the emulator can't
serve moves to fixtures, and the spike's result is recorded in this ADR's
Consequences. Product code is the same either way (F14).

*Amended:* the spike checks, against the pinned emulator:
- which of `rds:DescribeDBInstances` and the four Performance Insights
  reads it serves, and whether grouped `GetResourceMetrics` and OS
  counters behave as the Gaps above say;
- that `DescribeDBInstances` honours `MaxRecords` and `Marker`, so AC4's
  call count can be proven there;
- whether it accepts a request carrying a session token it never issued
  (what the assume-role test's credentials will carry);
- how a test sends STS to a stub while every other service goes to the
  emulator (for example `AWS_ENDPOINT_URL_STS`), both on loopback.

How the assume-role test is wired is settled in the M2 plan: the route to
the stub, plain HTTP or TLS, a source key the emulator rejects (so the test
fails if the role is ignored), the stub recording that `AssumeRole` was
called, and how the emulator's key folder reaches the test when it runs in
Docker on macOS.

Load by wait (AC6) and the vCPU count (AC8) are fixture-tested until the
emulator implements grouped `GetResourceMetrics` and OS counters. Product
code never special-cases the emulator (F14).

B was rejected because nothing would exercise real signing ~~or IAM
evaluation~~, and the read-only promise deserves a real wire. *Amended:*
IAM evaluation was a reason only before the Context was corrected; B
stays rejected for real signing and the middleware's place before it
(AC19). C was rejected
because AC6 can't run on the emulator (*amended:* the 501 is unverified;
C stays rejected on the next reason alone), and putting Docker and a
daily-changing tool in `make check` would make the gate slow and flaky.

## Consequences
- **Easier:**
  - `make check` stays fast and offline.
  - The read-only guarantee is proven against real request signing.
    *Amended:* the IAM errors are not; they rest on fixtures of each
    service's real error shape.
- **Harder:**
  - Two test styles.
  - A pinned emulator to bump deliberately.
  - macOS developers need Docker for local integration runs.
  - *Amended:* no test proves the documented IAM policy (ADR 0009) is
    sufficient; denials and their messages rest on fixtures.
- **M2 spike and M2b results** (emulator 1.0.1312, 2026-12-18):

  | Check | Result |
  |---|---|
  | `rds:DescribeDBInstances` | Served; `MaxRecords`/`Marker` honoured (25 instances as 20 + 5). |
  | Instances per region | 40, even after Service Quotas approves an increase, so AC4's 201 instances can't run here; AC4 is fixture-only. |
  | `pi:GetResourceMetrics` | Ungrouped served; grouped by `db.wait_event` is **501**. `os.general.numVCPUs` is always 0. |
  | `pi:DescribeDimensionKeys` | `db.sql_tokenized` with a wait partition served after SQL runs on the instance. |
  | `pi:GetDimensionKeyDetails` | Served for `db.sql` only; `db.sql_tokenized` is 400. |
  | `ec2:DescribeInstanceTypes` | *Added in M4a:* served with EC2's data (`t4g.micro` has 2 vCPUs), so ADR 0010's EC2 source runs in integration; its denial and invalid-type paths are fixture-only. |
  | Instance endpoints | One port each from `EMULATOR_LISTENER_PORT_RANGE`; the engine requires TLS from the emulator's CA and accepts simple SQL only. |
  | STS `AssumeRole` | Served for a role that trusts the account; issues session keys and a token. |
  | IAM for role sessions | **Evaluated**: a role without a policy is denied `rds:DescribeDBInstances`. Requests signed with the emulator's own key are never denied. |
  | Files under the temporary `HOME` | `.aws/emulator/<port>/`: `emulator_credentials`, `config`, `ca.pem`; removed when it stops. HTTPS only. |
  | Packages | `.deb` (amd64) and RPMs (x86_64, aarch64) signed by key `98BC F336 A3BE 53B7 34E9 67C5 2E5B F49B D940 F624`; `dnf` refuses the RPM, `rpm -i` works. |

- **Watch:**
  - Fixture drift. When real AWS behaviour disagrees with a fixture, fix
    the fixture and add a test.
  - The emulator implementing grouped metrics. When it does, move AC6 into
    integration.
  - Emulator bumps that break integration tests without any AWS change.
    *Amended in M2b:* bump `tools/versions.env` by hand and rerun the
    checks in the table above.
  - *Amended in M2b:* the emulator does evaluate IAM for role sessions,
    so the "never returns a policy denial" reasoning above holds only for
    its own key. A future amendment could test AC22's denials and the
    documented IAM policy through a role on the emulator; until then they
    stay fixture-only. The assume-role test shows only that a role
    allowed cwdi's four reads can list instances; there is no documented
    policy for it to read yet.
    Those mean the pin is moving too fast.
  - *Amended:* emulator bumps can change which reads it serves; rerun the
    spike's checks when bumping.
