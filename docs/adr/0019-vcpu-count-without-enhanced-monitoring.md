# 0019. The vCPU count without Enhanced Monitoring

- Status: Accepted
- Date: 2026-12-28
- Deciders: @arinpro
- Spec: [cwdi R3, telemetry](../specs/cwdi-r3-telemetry.md), goal 11 and T26
- Revisits: [ADR 0010](0010-vcpu-count-source.md)

## Context
ADR 0010 takes the load chart's vCPU line from three sources, in order:
`ProcessorFeatures` from the listing, then Performance Insights'
`os.general.numVCPUs` in the load call, then `ec2:DescribeInstanceTypes`
(cached per class). It asks Performance Insights only when Enhanced
Monitoring is on (`MonitoringInterval` > 0), on the premise that OS
counters need it, "so an instance without it never risks a failed load
call": one unknown name fails the whole `GetResourceMetrics` request.

That premise was wrong on every engine observed. On 2026-12-28, with
Enhanced Monitoring off on all of them (us-east-1), Performance Insights
listed its `os.*` counters and returned `os.general.numVCPUs` data points
on RDS PostgreSQL 18.3, MySQL, MariaDB, Oracle SE2, SQL Server Express,
and Aurora PostgreSQL and Aurora MySQL (Serverless v2 writer and reader).
The failure ADR 0010 guards against is real, though: SQL Server rejected
a different OS counter, `os.cpuUtilization.total`, and the whole request
failed ("The specified metric is not a known metric").

Today, an instance without Enhanced Monitoring (most of them) gets its
line from EC2, which needs the optional `ec2:DescribeInstanceTypes`
permission; without it the line says `vCPU: unknown`. Classes with no EC2
equivalent (Oracle's `*.tpc*.mem*x`) are unknown either way.

R3 adds `pi:ListAvailableResourceMetrics` (spec goal 10), paged and
listed once per instance per session before Telemetry's first fetch, which says whether
the instance has the counter. R1's AC9 and R2's D18 bound the calls per
view: at most one for the vCPU count.

Serverless v2 (`db.serverless`) returned the counter too; ADR 0010 shows
it as unknown because its capacity scales. What the counter means there
wasn't checked.

## Options considered
### Option A: Ask Performance Insights on every instance; EC2 when it can't answer
Drop the Enhanced Monitoring gate: every load call asks for
`os.general.numVCPUs` (after `ProcessorFeatures`, as now). If the call is
rejected for that name, cwdi repeats it once without the counter and
remembers, for that instance for the session, not to ask again. EC2 stays
the fallback when the counter is absent or 0.
**Pros:** the line appears on nearly every instance with no extra call
and no EC2 permission; EC2 is kept for classes and engines where the
counter is missing. **Cons:** an engine or version that rejects the name
costs one failed call, once per instance per session, which can exceed
AC9 on that first view. **Cost to change later:** low; the gate is one
function (`vcpus.go`).

### Option B: Ask Performance Insights when the instance's counter list has it
Call `pi:ListAvailableResourceMetrics` when an instance opens (R3 already
adds the call, for Telemetry) and ask for `os.general.numVCPUs` only if it
is listed. EC2 remains the fallback.
**Pros:** never a failed load call. **Cons:** the list calls (several
pages: about a hundred counters at 25 a page) move from Telemetry's
first open to every instance's first open, more calls on
open than D18 allows and against R3's T2 (no Telemetry call until it
opens); without the list permission, cwdi falls back to the Enhanced
Monitoring gate. **Cost to change later:** low.

### Option C: Keep ADR 0010 as it is
Leave the Enhanced Monitoring gate; record that the premise was wrong
but the guard is cheap.
**Pros:** no change, no risk of a failed load call. **Cons:** users
without `ec2:DescribeInstanceTypes` keep seeing `vCPU: unknown` on
instances where Performance Insights could have answered; an extra EC2
call per class. **Cost to change later:** low.

### Option D: Performance Insights only; drop EC2
Ask Performance Insights on every instance, as A, and remove the EC2
fallback, its client, permission and allow-list entry.
**Pros:** one AWS service and one permission fewer; simpler code.
**Cons:** removing a documented permission's use is visible to users who
granted it; any engine or class where the counter is missing loses its
line with no fallback; unverified beyond the seven engines observed.
**Cost to change later:** medium; bringing EC2 back re-adds a client,
a permission and tests.

## Decision
<!-- Drafted with Claude; chosen by the author from presented options. -->
Option A. ADR 0010's order stays, without its Enhanced Monitoring gate:

1. `ProcessorFeatures` from the listing, when both values are set.
2. `os.general.numVCPUs` in the load call, on every instance but
   `db.serverless` (spec T26 gives the retry's conditions). If AWS
   rejects the request for that name, cwdi repeats it once without the
   counter and doesn't ask again for that instance in the session. A
   value of 0 counts as absent.
3. `ec2:DescribeInstanceTypes`, as ADR 0010 says: cached per class, and
   skipped for classes EC2 can't have.

`db.serverless` stays `vCPU: unknown`, since its capacity scales, though
Performance Insights returns the counter there. This amends ADR 0010's
second step; the rest of ADR 0010 stands.

B was rejected because it moves `pi:ListAvailableResourceMetrics` to
every instance's first open, which takes calls D18 doesn't allow
and breaks R3's T2. C was rejected because it keeps users without the
EC2 permission on `unknown` when Performance Insights could answer. D
was rejected because it drops a working fallback on evidence from seven
engines.

## Consequences
- **Easier:** the vCPU line appears on nearly every provisioned instance
  without `ec2:DescribeInstanceTypes`, and with fewer EC2 calls.
- **Harder:** the load call gains a retry path, which needs its own
  test, and one first view per instance can cost one call more than AC9
  allows if the name is rejected; R3's spec records that exception
  (T26).
- **Watch:** any engine or version that rejects the counter, which would
  show as that retry. If it's common, revisit B.
