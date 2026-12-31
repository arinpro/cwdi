# 0009. How read-only is enforced

- Status: Accepted
- Amended: 2026-12-18, before merge, after review: IAM permissions cwdi needs but never calls; scope of the allow-list, SDK confinement and integration setup (chosen by the author)
- Date: 2026-12-18
- Deciders: @arinpro
- Spec: [cwdi R1, load and top SQL](../specs/cwdi-load-and-top-sql.md)

## Context
"It never mutates AWS resources" is cwdi's first promise (the README,
spec goal 1). The spec makes it testable:

- **AC19:** the AWS client layer allows only `Describe*`, `Get*` and
  `List*` operations, plus `sts:GetCallerIdentity` if used. Any other
  operation fails *before it's signed*, and a test tries a mutating
  operation and checks it's refused.
- **Threat model:** "a code path, a bug or a future change calls a mutating
  API with the user's credentials" (tampering and elevation).

Forces:
- **The SDK clients are broad.** The AWS SDK for Go v2 `rds`, `pi` and
  `cloudwatch` clients expose every operation, including `DeleteDBInstance`
  and `CreatePerformanceAnalysisReport`. Anyone holding a `*rds.Client` can
  call them.
- **The user's credentials are often powerful.** Engineers on call
  commonly have admin or power-user roles, so IAM won't stop a mistake.
- **Later releases add services:** CloudWatch in R3, possibly EC2 for the
  vCPU count (ADR 0010). The mechanism must cover new clients without
  relying on memory.
- **Not every safe name is a read, and vice versa.** In the APIs cwdi uses,
  reads are named `Describe*`, `Get*` or `List*`, but a prefix rule is a
  heuristic. An explicit list of operations is exact but needs updating per
  feature.
- **The SDK middleware stack** lets us run a step before serialisation and
  signing, where the operation name is known
  (`awsmiddleware.GetOperationName`). That is where a runtime check would
  go.
- **Tests:** ADR 0012 decides the AWS test strategy. A runtime check can be
  tested against any client, including one with no network.

## Options considered
### Option A: Runtime allow-list middleware plus narrow interfaces
`internal/aws` builds every SDK client through one constructor that adds an
Initialize-step middleware. It refuses any operation not on an explicit
list of service and operation pairs (for example `rds:DescribeDBInstances`,
`pi:GetResourceMetrics`). The concrete clients never leave the package:
callers get interfaces with only the read methods cwdi uses. A lint rule
(`depguard`) stops any other package importing the SDK service packages.
- **Pros:**
  - Two independent layers: a compile-time one (callers can't name a
    mutating method) and a runtime one (even code inside `internal/aws`
    can't send one).
  - Meets AC19 exactly.
  - The explicit list doubles as the documented minimal IAM policy.
- **Cons:**
  - Each new operation is added in two places, the interface and the list.
  - The list must be kept in step with the IAM policy in the README.
- **Cost to change later:** low; it's all in one package.

### Option B: Runtime allow-list middleware only, by prefix
The same middleware, but it allows any operation whose name starts with
`Describe`, `Get` or `List`. Clients are used directly wherever needed.
- **Pros:** the least code; new read operations work without edits.
- **Cons:**
  - A prefix rule is a heuristic, and future AWS read-named operations may
    have side effects or costs.
  - Nothing at compile time; mutating calls fail only when they run.
- **Cost to change later:** low.

### Option C: Narrow interfaces only, no runtime check
`internal/aws` exposes only read-method interfaces, and `depguard` keeps the
SDK packages inside it. A test reflects over the interfaces and fails if any
method name isn't a read.
- **Pros:** no runtime machinery; mistakes fail at compile time.
- **Cons:**
  - Code inside `internal/aws` can still call any method on the concrete
    client.
  - Doesn't meet AC19's "fails before it's signed": the spec would have to
    change.
- **Cost to change later:** low.

### Option D: Option A plus a built-in read-only session policy
As A, and cwdi also calls `sts:AssumeRole` on the user's own role with an
inline read-only session policy, so AWS itself refuses writes.
- **Pros:** enforcement by AWS, not just by our code.
- **Cons:**
  - Works only when the role can assume itself or a dedicated role exists.
    SSO roles usually can't, so it fails for most users.
  - Adds an STS call and failure modes.
  - `AssumeRole` is itself not a read.
- **Cost to change later:** medium.

## Decision
Option A. Every service client cwdi uses for resources is built by one
constructor in `internal/aws`. It adds an Initialize-step middleware that refuses any
operation missing from an explicit allow-list of service and operation
pairs, before the request is serialised or signed. The error names the
refused operation.

The middleware is attached to each service client that `internal/aws`
builds, never to the shared `aws.Config`. Credential providers (STS for
assume-role profiles, SSO and SSO-OIDC) build their own clients from that
config and are outside the allow-list's scope: they obtain credentials, they
don't touch resources. An integration test resolves an assume-role profile
to prove they still work.

The whole AWS SDK (`github.com/aws/aws-sdk-go-v2/...`) and
`github.com/aws/smithy-go` are confined to `internal/aws`, which this ADR
records under ADR 0007's dependency rule. Concrete clients never leave it:
callers get interfaces holding only the read methods cwdi uses, typed
errors (throttled, denied with the action, not found, timed out), and
region resolution. A `depguard` rule stops every other package from
importing either module.

The one exception is integration-test setup. Creating emulated instances
and generating activity (ADR 0012) needs mutating calls, so that code lives
in `test/integration`, behind the `integration` build tag, with plain SDK
clients and a `depguard` exclusion for that folder only. Product code never
imports it, and it never runs against real AWS: it refuses to start unless
`AWS_ENDPOINT_URL` points at a loopback address.

The README's minimal IAM policy is the allow-list plus a short, named list
of extra permissions that AWS checks on cwdi's behalf but that cwdi never
calls itself. Today that list holds only `kms:Decrypt`, needed when a
customer-managed key encrypts Performance Insights data. A test checks the
policy equals exactly the allow-list plus that list.

B was rejected because a name prefix is a heuristic, not a guarantee, and
it catches nothing at compile time. C was rejected because code inside
`internal/aws` could still send a mutating call, which fails AC19. D was
rejected because self-assuming a role fails for most SSO users, and
`AssumeRole` isn't itself a read.

## Consequences
- **Easier:**
  - A mutating call needs two deliberate edits plus a lint exception, so it
    can't happen by accident.
  - AC19 is a direct unit test.
  - The IAM policy is checked against the code by a test, so it can't drift.
- **Harder:**
  - Each new AWS operation (R3's CloudWatch, the vCPU source of ADR 0010)
    means editing the interface, the allow-list and the policy, all in one
    PR.
- **Watch:**
  - Any PR that touches the allow-list gets a security review.
  - The list growing past about 15 operations would suggest the interfaces
    are too broad.

## Amendments
- R1b (ADR 0014) adds `rds:DescribeDBClusters` to the allow-list and the
  README's IAM policy, for cluster members' roles. It is a read, with the
  security review this ADR requires.
- R2 (ADR 0017) adds `pi:ListAvailableResourceDimensions` to the
  allow-list and the README's IAM policy, to learn which slices and tabs
  an instance has. It is a read of metadata, made once per instance per
  session; a denial falls back to the engine table, so the permission is
  optional.
- R3 (spec `cwdi-r3-telemetry`, T19) adds `cloudwatch:GetMetricData`
  and `rds:DescribeEvents` to the allow-list and the README's IAM
  policy, for the Telemetry panel's CloudWatch series and events. Both
  are reads, made only while that panel is on screen; a denial affects
  only what each feeds, so both permissions are optional. The CloudWatch
  client carries the same allow-list as every other client.
- R3 (T19, T9) also adds `pi:ListAvailableResourceMetrics`: which
  counters an instance has, read once per instance per session before
  Telemetry's first fetch, for the volumes its two per-volume widgets
  draw. Without it only those two widgets say so, so it is optional
  too.
