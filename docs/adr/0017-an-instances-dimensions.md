# 0017. How cwdi knows an instance's dimensions

- Status: Accepted
- Date: 2026-12-25
- Deciders: @arinpro
- Spec: [cwdi R2, slice and drill](../specs/cwdi-r2-slice-and-drill.md) (D16, D17, open question 1)
- Related: [ADR 0009](0009-read-only-enforcement.md) (the read-only allow-list), [ADR 0012](0012-aws-test-strategy.md) (fixtures and real responses), [ADR 0014](0014-instance-role-from-describe-db-clusters.md) (an optional permission that degrades)

## Context
R2 offers seven slices of the load chart and seven top tables (spec goal
5). Which of them an instance has depends on its engine, and the console
shows only those. cwdi has to decide the same before it draws a tab bar
or lets `b` cycle to a slice.

What we know:
- **AWS's documentation is unreliable here.** The `DimensionGroup`
  reference lists `db.session_type` and `db.application` for Aurora
  PostgreSQL only, and doesn't name Oracle or SQL Server at all. On RDS
  for PostgreSQL 18.3 (2026-12-25) both groups returned data, and the
  console showed both tabs.
- **AWS can answer per instance.** `pi:ListAvailableResourceDimensions`
  with `--metrics db.load` returned, for that instance, `db`,
  `db.application`, `db.host`, `db.session_type`, `db.sql`,
  `db.sql_tokenized`, `db.user`, `db.wait_event` and
  `db.wait_event_type`: exactly the console's seven tabs plus two groups
  cwdi uses internally. It is a read. It isn't on cwdi's allow-list
  (ADR 0009) or in the README's IAM policy.
- **cwdi already keeps per-engine facts** in `internal/aws/engines.go`
  (the top-SQL group, which statistics each engine reports), checked
  against fixtures (ADR 0012).
- **IAM permissions are public surface** since v0.1.0
  (`COMPATIBILITY.md`): a new *required* permission breaks existing
  policies and needs a minor version bump. ADR 0014 set the precedent of
  an *optional* permission: cwdi works without it and says what it's
  missing.
- **The cost bound** (R1 AC9, R1b B14): a refresh makes one
  `GetResourceMetrics`, one `DescribeDimensionKeys` and at most one vCPU
  lookup, with B14's exceptions.
- **Real responses for the other engines** are being captured with #37,
  so a per-engine table can be filled from evidence rather than the
  documentation.

## Options considered

### Option A: a per-engine table in cwdi
`engines.go` gains each engine's slices and tabs, filled from real
responses (#37) and tested against fixtures. **Pros:** no new call or
permission; works offline in tests; the same for every user. **Cons:**
wrong for an engine or version nobody checked, and stale when AWS adds a
dimension until cwdi is updated; Oracle and SQL Server editions that need
their own licence can't be checked directly. **Cost to change later:**
low; a table can be replaced by a call without changing behaviour.

### Option B: ask AWS, optional, with the table as fallback
When an instance view first opens, cwdi calls
`pi:ListAvailableResourceDimensions` once and caches the answer for the
session. If the call is denied or fails, it falls back to Option A's
table and says so once, as ADR 0014 does for roles. **Pros:** exactly
the instance's dimensions, including those AWS adds later; no new
*required* permission, so nothing breaks. **Cons:** a new read on the
allow-list and an optional permission in the IAM policy and
`COMPATIBILITY.md`; one extra call on an instance's first open (outside
D18's refresh bound, which would have to say so); still needs Option A's
table for the fallback. **Cost to change later:** dropping the call
later is non-breaking; the permission stays documented as unused.

### Option C: offer everything, hide what AWS rejects
Every slice and tab is offered; when AWS rejects one for an instance
(`InvalidArgumentException`), it's hidden for the session (spec D17).
**Pros:** no table, no new call or permission. **Cons:** users see tabs
that fail on first use; each rejection costs a call and an error line;
it's unclear whether AWS rejects an unsupported group or returns it
empty, which this option can't tell apart from "no load". **Cost to
change later:** low.

### Option D: ask AWS, required
As B, without the fallback: the permission becomes required. **Pros:**
one source of truth, no table to maintain. **Cons:** breaks every
v0.1.0 IAM policy, so it needs a minor version bump and a migration
note, for little gain over B. **Cost to change later:** high; a required
permission can only be relaxed.

## Decision
<!-- Drafted with Claude; chosen by the author from presented options. -->
Option B. When an instance view first opens, cwdi calls
`pi:ListAvailableResourceDimensions` once for `db.load` and caches the
answer for the session; the slices and tabs offered are the dimension
groups it returns.

- The call is added to the allow-list as a read (ADR 0009).
- `pi:ListAvailableResourceDimensions` is added to the README's IAM
  policy as an **optional** permission, as ADR 0014 did for
  `rds:DescribeDBClusters`.
- If the call is denied, cwdi falls back, for every instance for the
  rest of the session, to a per-engine table in
  `internal/aws/engines.go`, built from real responses (#37), and says
  once that it is going by the engine; any other failure uses
  the table for that open and asks again on the next. Until #37's
  captures, the table holds what was seen on RDS for PostgreSQL and the
  documentation's list for the other engines.
- Spec D18 gains one call when an instance opens, until AWS has answered
  it for that instance or denied it once in the session. (Refreshes keep
  B14's calls, plus the spec's own call while a digest is expanded.)

Option A alone is wrong wherever we haven't checked and goes stale when
AWS adds a dimension. Option C shows tabs that fail on first use. Option
D breaks v0.1.0 IAM policies for no gain over B.

## Consequences
- **Easier:** cwdi shows what the console shows on any engine or
  version, including dimensions AWS adds later.
- **Harder:** two sources to keep consistent, the call and the fallback
  table. The README's IAM section and `COMPATIBILITY.md` gain an optional
  permission, and the allow-list gains an operation.
- **Watch:** users who often see the fallback message (the permission is
  commonly missing), and any engine where the call and the table
  disagree, which means the table needs updating.
