# 0010. Source of the vCPU count

- Status: Accepted; its second step amended by [ADR 0019](0019-vcpu-count-without-enhanced-monitoring.md) (no Enhanced Monitoring gate)
- Amended: 2026-12-18, before merge, after review: ProcessorFeatures first, the counter only with Enhanced Monitoring, cached EC2 misses (chosen by the author)
- Date: 2026-12-18
- Deciders: @arinpro
- Spec: [cwdi R1, load and top SQL](../specs/cwdi-load-and-top-sql.md)

## Context
The load chart draws average active sessions against the instance's vCPU
count. Load above that line means sessions are waiting for CPU or other
resources. The spec says:

- **AC8:** when the vCPU count is known, draw it as a line. When it's unknown
  (for example Aurora Serverless v2, or the source isn't available), show
  `vCPU: unknown` and no line.
- **AC9:** at most one call for the vCPU count per view.
- **Goal 2:** keep calls few and predictable.
- **R4** (roadmap) sorts the fleet by load per vCPU, so the same source will
  serve many instances.

What's available:
- **Performance Insights `os.general.numVCPUs`.** An OS counter, reported only
  when Enhanced Monitoring is on. It can be asked for in the *same*
  `GetResourceMetrics` call as `db.load.avg`, so it costs no extra call. (To
  confirm per engine in M4.)
- **`rds:DescribeDBInstances`** gives the instance class (`db.r6g.large`) but
  no vCPU count. `ProcessorFeatures` is filled in only when cores or threads
  were customised (mainly Oracle).
- **`ec2:DescribeInstanceTypes`** gives `VCpuInfo.DefaultVCpus` for the EC2
  type behind most classes (`db.r6g.large` → `r6g.large`). It needs another
  permission and service (ADR 0009's allow-list grows). Some RDS-only classes
  have no EC2 equivalent, such as Oracle's memory-optimised `*.tpc*.mem*x`
  classes.
- **A built-in table** of class to vCPUs, generated from published data at
  build time. No calls or permissions, but it goes stale when AWS adds
  classes.
- **Aurora Serverless v2** (`db.serverless`) has no fixed vCPU count. Capacity
  is in ACUs, which aren't vCPUs.

## Options considered
### Option A: Performance Insights first, then EC2, else unknown
Ask for `os.general.numVCPUs` in the load call. If it's absent, call
`ec2:DescribeInstanceTypes` once for the class and cache the answer per class
for the session. If that has no answer, or for `db.serverless`, show
unknown.
- **Pros:**
  - Accurate for nearly every provisioned class.
  - Free when Enhanced Monitoring is on, and at most one call otherwise,
    cached per class.
  - Stays current as AWS adds classes.
- **Cons:**
  - One more permission (`ec2:DescribeInstanceTypes`) and one more SDK
    service.
  - Users without that permission see unknown, with AC22's explanation.
- **Cost to change later:** low; one function behind an interface.

### Option B: Performance Insights first, then a built-in table, else unknown
As A, but the fallback is a generated `class → vCPUs` table in the binary,
refreshed by a `go generate` script from EC2 data and reviewed in a PR.
- **Pros:** no extra call or permission; works offline from AWS's side.
- **Cons:**
  - Stale for classes added after the build, which show unknown until a
    release.
  - We own a generator script and a data file.
- **Cost to change later:** low.

### Option C: Performance Insights only
Use `os.general.numVCPUs` when Enhanced Monitoring is on; otherwise unknown.
- **Pros:** zero extra calls, permissions or code.
- **Cons:**
  - No line for every instance without Enhanced Monitoring, which is often
    most of them.
  - R4's load-per-vCPU sort mostly can't work.
- **Cost to change later:** low; A or B can be added later.

## Decision
Option A, with the sources tried in this order:
1. **`ProcessorFeatures`** from the `DescribeDBInstances` result cwdi
   already has (`coreCount` × `threadsPerCore`), when both are set. This
   costs no call and is right for customised classes, where EC2's default
   would overstate the count.
2. **`os.general.numVCPUs`** in the load call, requested only when the
   listing shows Enhanced Monitoring is on (`MonitoringInterval` > 0), so an
   instance without it never risks a failed load call. A value of 0 counts
   as absent.
3. **`ec2:DescribeInstanceTypes`** for the class with its `db.` prefix
   stripped, called at most once per class for the session. Both the answer
   and a miss are cached. Classes EC2 can't have (any containing `.tpc`) are
   skipped without a call, and an invalid-type error counts as a miss, not
   an error.

When no source answers, or the class is `db.serverless`, the chart shows
`vCPU: unknown` (AC8).

`ec2:DescribeInstanceTypes` joins ADR 0009's allow-list and the documented
IAM policy. If it's denied, the chart says so per AC22, and the rest of the
view is unaffected; a denial isn't cached, so it's retried on the next
refresh once the permission may have been granted. At most one vCPU call
runs per view refresh, which keeps AC9's limit.

B was rejected because a built-in table goes stale as AWS adds classes, and
we'd own a generator and data file. C was rejected because most instances
run without Enhanced Monitoring, so the line and R4's load-per-vCPU sort
would usually be missing.

## Consequences
- **Easier:**
  - The vCPU line appears for nearly every provisioned instance.
  - R4 can sort the fleet with one cached call per distinct class.
- **Harder:**
  - A third AWS service (EC2) in `internal/aws`, one more allow-listed
    operation, and one more permission to document.
- **Watch:**
  - Classes with no EC2 equivalent, such as Oracle's `*.tpc*.mem*x` ones.
    If users report them, add a small override table.
  - Users whose roles lack `ec2:DescribeInstanceTypes`.
