# 0014. Instance role from DescribeDBClusters

- Status: Accepted
- Amended: 2026-12-20, before merge, after review: a view opened by `--instance` makes one filtered call; a denial affects only cluster members' role; no call when no listed instance is in a cluster; Option B's cost restated (chosen by the author)
- Date: 2026-12-20
- Deciders: @arinpro
- Spec: [cwdi R1b, console parity for R1's screens](../specs/cwdi-r1b-console-parity.md)

## Context
The console's instance header shows a role: Instance, Replica, Writer or
Reader. R1b's spec (B13) adds it to cwdi's header, with the engine version.

What the listing cwdi already makes (`rds:DescribeDBInstances`) gives:

- **Instance:** no `DBClusterIdentifier` and no read-replica source.
- **Replica:** `ReadReplicaSourceDBInstanceIdentifier` is set.
- **Aurora member:** `DBClusterIdentifier` is set, but not whether the
  instance is the cluster's writer or a reader. That's in `DBClusterMembers`
  (`IsClusterWriter`), returned by `rds:DescribeDBClusters`.

The forces:

- **Read-only by construction (ADR 0009).** Every operation is named in the
  allow-list and in the README's IAM policy, kept equal by a test; adding
  one means editing the interface, the allow-list and the policy together,
  with a security review.
- **Calls and cost (AC9).** A view refresh makes only Performance
  Insights calls. RDS describe calls are free but count against API
  throttling, shared with other tools on the account.
- **Permissions in the field.** Roles written from R1's README policy
  don't have `rds:DescribeDBClusters`; cwdi must keep working for them.
- **Roles change.** A failover swaps writer and reader; the listing is
  where cwdi learns current state.

## Options considered

### Option A: One paged DescribeDBClusters with each listing
With each instance listing (startup and `r` on the list) that has any
instance in a cluster, call `DescribeDBClusters` for the region, 100 clusters per page, and map each
member's `IsClusterWriter` to Writer or Reader. Never per view refresh. If
it's denied or fails, the role shows `unknown` and the header names the
denied action (as AC22).

- Pros: the console's roles exactly; one call sequence per listing,
  however many clusters; a failover shows after the next listing; a missing
  permission degrades one field, nothing else.
- Cons: one more operation in the allow-list and one more IAM permission
  (a security review, per ADR 0009); one more call sequence per listing,
  even when no instance is in a cluster.
- Cost to change later: removing the permission after v0.1.0 is fine
  (fewer permissions isn't breaking); adding it later is a policy change
  users must apply.

### Option B: Only what the listing gives
Show Instance, Replica, or `Aurora` (no writer or reader split), with no new
call or permission.

- Pros: no new operation, permission or call.
- Cons: deviates from the console for Aurora, where the writer or reader
  distinction is the useful part (load on a reader means something
  different from load on the writer).
- Cost to change later: adding Option A later is a new feature needing a
  new permission, which `COMPATIBILITY.md` doesn't count as breaking;
  users with minimal policies would see `unknown` until they add it.

### Option C: DescribeDBClusters per cluster, when its view opens
Call `DescribeDBClusters` filtered to one cluster when an Aurora instance's
view opens, cached for the session.

- Pros: no call at all for users who never open an Aurora view; the call
  is tied to the screen that shows the role.
- Cons: one call per cluster opened instead of one per listing; the role
  goes stale after a failover until the session restarts, or the cache
  needs its own refresh rule; the list can never show roles.
- Cost to change later: low.

## Decision
<!-- Drafted with Claude; chosen by the author from presented options. -->
Option A. With each instance listing (at startup and on `r` in the list)
that has any instance with a `DBClusterIdentifier`, cwdi calls
`rds:DescribeDBClusters` for the region, 100 clusters per page,
and maps each member's `IsClusterWriter` to Writer or Reader. Instances
outside a cluster are Instance, or Replica when
`ReadReplicaSourceDBInstanceIdentifier` is set. The call is never made per
view refresh. A view opened by `--instance` runs before any listing, so it
makes one `DescribeDBClusters` call filtered to its cluster, only when the
instance has a `DBClusterIdentifier`, once per open. If either is denied or
fails, cluster members' role shows `unknown` (Instance and Replica come
from the listing and are unaffected), the header names the denied action as
AC22 does, and everything else works.
`rds:DescribeDBClusters` joins the allow-list and the README's IAM policy
(ADR 0009), with the security review ADR 0009 requires.

Option B was rejected because the writer or reader split is the useful part
of the role for Aurora and R1b aims at the console's header; its lower
cost (no new permission) doesn't make up for that. Option C costs one call per cluster opened, leaves roles
stale after a failover, and can't show roles in the list. The `--instance`
call isn't Option C: it happens only on that path, where no listing has
run, and the next listing refreshes the role as usual.

## Consequences
- The header matches the console's roles; a failover shows after the next
  listing, not mid-view.
- The minimal IAM policy gains one read-only action. Roles built from R1's
  README keep working: standalone instances and replicas show their role,
  cluster members show `unknown` with the action named.
- Opening by `--instance` adds at most one filtered call per open.
- A listing with any cluster member makes one more call sequence; a
  listing with none makes no extra call. Watch for throttling in accounts with many
  clusters; it's paged like `DescribeDBInstances`.
- The cluster data is there for R4's fleet view if it needs it.
