# 0009. How read-only is enforced

- Status: Proposed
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
<!-- The author's choice: written by them, or chosen from drafted options. -->

## Consequences
<!-- The author's choice, with the Decision: what becomes easier, what
     becomes harder, and what we'll watch to know if this was wrong. -->
