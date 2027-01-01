# Spec: cwdi R1b, console parity for R1's screens

- Status: Agreed
- Roadmap: `docs/roadmaps/cwdi.md`, release R1b
- Amends: `docs/specs/cwdi-load-and-top-sql.md` (R1): AC7's presets,
  default and periods, AC10's share column, the `--window` flag, AC9's
  call counts and the threat model's cost row are superseded by this
  spec
- Amended by ADR 0015 (2026-12-22): B16 replaces B1's cycle and B4's `c`
  with `t` opening the picker (goal 2, B1, B4, B16 and the key table)
- Amended by ADR 0016 (2026-12-22): B17 adds the account to the header
- Amended 2026-12-22: B18 (a cursor on the chart) and B19 (one wait, and
  top SQL by it), from the UI review; the wait filter moves here from R2
- Amended 2026-12-22: B20 (`a` turns auto refresh on and off), amending
  R1's AC15
- ADRs: ADR 0013, ADR 0014

## 1. Problem and users

The users are R1's: engineers and DBAs who live in a shell and already
know the CloudWatch Database Insights console.

Side by side with the console's instance dashboard, R1's screens show the
same data differently, enough to slow down someone moving between the two:

- **The chart has no axes.** You can't read the AAS value of a bar, or
  tell when a spike happened.
- **The windows differ.** There's no 30m or 12h, no custom duration and no
  absolute range, so "show me 14:00 to 15:30 yesterday" during an incident
  can't be done.
- **Top SQL shows a share** (53.8%) where the console shows AAS (0.32), and
  it has no calls, rows or latency, the first things a DBA checks after
  load.
- **The header lacks the role** (writer, reader, replica) **and the engine
  version.**

Windows and `--window` are public behaviour (`COMPATIBILITY.md`). Changing
them is free only before the first tag, so R1b ships before v0.1.0.

## 2. Goals and non-goals

### Goals
1. A readable chart: a y-axis in AAS and an x-axis in time, in local time
   (default) or UTC.
2. The console's presets 5m, 30m, 3h and 12h, picked with `t` (ADR 0015);
   the default is 3h.
3. Custom relative ranges: any 1 to 9999 minutes, hours, days or weeks,
   from a quick grid or typed, in the app and with `--window`.
4. Custom absolute ranges: typed start and end, in the app and with
   `--from`/`--to`, read in the selected zone.
5. Resolution follows the span: the finest Performance Insights period
   that gives at most 600 points per series.
6. Ranges past the instance's actual retention (7 days to 24 months) are
   refused with the limit stated, keeping R1's margin (one period, at least a minute).
7. Top SQL in AAS, with Calls/sec, Rows/sec and average latency per call
   where the engine has them; hidden below 110 columns, always in
   the detail pane.
8. The header shows role and engine version.
9. *(Amended by [R2](cwdi-r2-slice-and-drill.md) D18.)* No more calls per refresh than R1, except FB2's single retry per instance
   per session. A listing with any cluster member adds one paged
   `rds:DescribeDBClusters` sequence, and opening a cluster member by
   `--instance` at most one filtered call. An absolute range isn't
   auto-refreshed.

### Non-goals
- A calendar grid for absolute ranges (roadmap: decided later).
- Line view (roadmap: decided later).
- Remembering the window or zone between runs: cwdi writes nothing to
  disk.
- Timezones other than local and UTC (the console has only those two).
- Slices, top tables, filtering and drill-down (R2).

## 3. Behaviour and acceptance criteria

### Windows
- [x] **B1** The presets are 5m, 30m, 3h and 12h, picked with `t` in the
  picker (B16); the default is 3h. ~~`t`/`T` cycle the presets and wrap,
  from a custom window to the next preset each way, and from an absolute
  range to the preset nearest its span by ratio.~~ (Superseded by ADR
  0015.)
- [x] **B2** `--window` accepts `<n><unit>`, n from 1 to 9999 and unit
  `m`, `h`, `d` or `w`, which includes R1's `15m`, `1h`, `6h`, `24h` and
  `7d`. Anything else exits 2 with a message naming the accepted form.
- [x] **B3** `--from`/`--to` take `YYYY/MM/DD hh:mm:ss`, or RFC 3339
  (`2026-12-18T14:00:00Z`, `2026-12-18T14:00:00+04:00`), or the same
  form without the offset (`2026-12-18T14:00:00`). Without an offset the time is read in the selected zone. Exit
  2 when only one is given, when combined with `--window`, when start
  isn't before end, when end is in the future, or when a local time
  doesn't exist (FB7).
- [x] **B4** `t` in the instance view (`c` before B16) opens a picker. `Tab` switches
  Relative and Absolute. Relative: the console's grid (minutes 5, 10, 15,
  30, 45; hours 1, 2, 3, 6, 8, 12; days 1 to 6; weeks 1 to 4) with arrows
  and `Enter`, plus a typed duration and unit on a custom row under the
  grid (amended: `↓` from the last row or typing reaches it, `↑` leaves
  it, and it reads the window back before `Enter`). Absolute: four typed fields
  (start date and time, end date and time) taking only `YYYY/MM/DD` and
  `hh:mm:ss`, validated as you type. `Enter`
  applies and makes the same calls as a window change; `Esc` cancels and
  makes no calls. While the picker is open only its keys and `Ctrl-C`
  act (as with R1's list filter): `q`, `?`, `r` and `t` type or do
  nothing, and `Esc` closes the picker without cancelling the view's
  fetch or leaving the view.
- [x] **B5** The period is the finest of 1s, 1m, 5m, 1h and 1d that gives
  at most 600 points per series, the most Performance Insights returns in
  one response (open question 1): spans up to 10m use 1s, up to 10h 1m,
  up to 50h 5m, up to 25d 1h, and longer 1d. Table test, boundaries
  included: 5m → 1s (300); 10m → 1s (600); 10m1s → 1m; 15m → 1m (15);
  30m → 1m (30); 3h → 1m (180); 10h → 1m (600); 12h → 5m (144); 1d → 5m
  (288); 2d → 5m (576); 50h → 5m (600); 7d → 1h (168); 25d → 1h (600);
  4w → 1d (28); 15 months → 1d (456). Resizing never changes it; the
  chart still resamples to the terminal width (R1 AC7). A range that
  starts inside a bucket touches one more than its length gives, so one
  that would touch more than 600 starts on the next boundary instead,
  losing under a period. *Lowered from 2,000 after the real-AWS check
  before v0.1.0.*
- [x] **B6** The retention limit is the instance's
  `PerformanceInsightsRetentionPeriod` from the listing, 7 days when
  absent. As in R1, the earliest start is a margin inside that limit, one
  period or one minute, whichever is longer, because Performance
  Insights' clock runs ahead and it refuses a start at the limit. The
  period, and so the margin, come from the requested span (B5), never
  from the clipped one; then a relative window reaching past the margin
  starts there instead, as R1's window does (so `--window 7d` on 7-day
  retention uses 1h and starts 6d23h back, though 6d23h alone would use
  5m; a test covers that case). An absolute range
  starting before it shows `range starts before this instance's retention
  (N days)` and makes no Performance Insights call; so does a relative
  window longer than the retention itself. With B5's 600-point cap the
  margin is a day for spans over 25d (1d period). A range also stops at
  600 days, where even 1d passes 600 points: a window starts there, and a
  longer fixed range shows `a range can be at most 600 days`, with no
  call (FB10).
- [x] **B7** An absolute range is fixed: the header always shows the range
  and `fixed range`, not a window name. `r` refetches the same range;
  `--refresh` is paused while a fixed range is shown (a past range barely
  changes) and resumes with a relative window. If the range ages past
  retention while the view is open, `r` shows B6's message and makes no
  call, and so does `Enter` on a top-SQL row (the example statement's
  call, `ExampleSQL`); the range is never clamped.

### Chart
- [x] **B8** The y-axis has at least 3 labels in AAS (0, middle, top of the
  scale) with 2 decimals. The x-axis has at least 3 time labels under tick
  marks, chosen in this order: `hh:mm` for a range within one date;
  `MM/DD hh:mm` for any other range of up to 7 days (across midnight or a
  year included); for longer ranges `YYYY/MM/DD` when the range crosses a
  year or spans more than 6 months, else `MM/DD`. The zone (`local` or
  `UTC`) is shown. Both fit at
  80×24.
- [x] **B9** `z` switches how times are shown, local or UTC: the axis and
  the header's range. An applied range keeps the same instants and
  switching makes no call. The picker opens in the selected zone and its
  typed times are read in it; `z` isn't a picker key (B4). `--utc` starts in UTC. Tests inject the
  zone.
- [x] **B18** *(Amended by ADR 0021, 0.2.0: `c` shows the cursor on the
  newest bar and hides it; `←→` only move it while it shows, and on a
  focused tab row move the tabs instead.)* `←`/`h` and `→`/`l` show a
  cursor on the chart's newest bar, then move it a bar, stopping at
  either end; a click on the plot
  puts it on the bar under it, or the nearest one between bars. Its bar
  is tinted under the bands; the axis is unchanged. (Amended when the
  chart became separate bars, a bar per point or per equal group of
  points, as in the console.) The legend line becomes its time (to the
  second on a chart drawn per second) and each wait with
  load there, then `total`, the bar's averages by the rule the chart
  groups by; waits at zero are left out, a bar with no points reads
  `no data`, and it narrows like the legend, keeping the total. It's kept
  as a time, so a refresh keeps it; a time outside the chart goes to the
  nearer end. `Esc` hides it before anything else `Esc` does. A new range
  or instance hides it. No call.
- [x] **B19** *(Its panel title is replaced by [R2](cwdi-r2-slice-and-drill.md)'s tab bar, D5.)* `w` shows the next wait alone, in the legend's order with
  `other` last, then all again; `W` steps back. The chart draws it on its
  own scale without the vCPU line (the title says `vCPU line hidden`),
  the legend dims the others, and the cursor's readout is that wait's.
  It's kept by name across a refresh, and becomes all when a refresh
  doesn't name it or a new range is applied; the row cursor stays on its
  statement. Top SQL then lists the statements with load in that wait
  from the rows it has (no call), each row's load being that wait's part,
  its title `Top SQL · <wait>` and its filter count out of them; `other`
  is a row's load outside the chart's named waits, less round-off. When
  the chart names a wait top SQL doesn't split out, that wait shown
  alone, and `other`, list none and say they can't be told apart.
  Statistics stay the statement's, the bars scale to the heaviest part,
  `/` and `s` apply on top, and the SQL detail shows the whole statement.
  With no statement, it says so and that `w`/`W` return to all.
- [x] **B20** `a` in the instance view turns auto refresh on, at
  `--refresh`'s interval or 1 minute without it, or off, for the rest of
  the session, other instances included. On, the first refresh comes an
  interval later (`r` refreshes now) and the key bar counts down to it;
  off, nothing more is fetched, and a view left so for 10 minutes makes
  no call (AC15). A fixed range pauses it until a window is picked (B7).
  It confirms each change (`auto refresh every 1m`, `auto refresh off`,
  `auto refresh on · paused for a fixed range`). The bar pairs it with
  `r` as one item, `r/a refresh/auto`, as `s/S` and `w/W` pair keys,
  narrowing it to `r refresh` before dropping `r`; it holds every key
  from 160 columns, a few more while auto refresh counts down. Turning
  it on or off makes no call.

### Top SQL
- [x] **B10** Each row's load is its average AAS over the window, with 2
  decimals, replacing R1's share. The bar is scaled to the top row; its
  split by wait is unchanged.
- [x] **B11** Calls/sec, Rows/sec and Avg latency (ms)/call come from
  `AdditionalMetrics` on the same `DescribeDimensionKeys` call, with names
  in the per-engine table. A statistic the engine doesn't have shows `-`.
  AC9's call counts are unchanged except for FB2's retry (counting fake).

  Per-engine statistics (`db.sql_tokenized.stats.` + name, requested with
  `.avg`, the API's only statistic function); all are digest-level:

  | Engines | Calls/sec | Rows/sec | Latency (ms/call) |
  |---|---|---|---|
  | `postgres`, `aurora-postgresql` | `calls_per_sec` | `rows_per_sec` | `avg_latency_per_call` |
  | `mysql`, `mariadb`, `aurora-mysql` | `count_star_per_sec` | `sum_rows_examined_per_sec` | `sum_timer_wait_per_call` |
  | `oracle-*`, `custom-oracle-*` | `executions_per_sec` | `rows_processed_per_sec` | `elapsed_time_per_exec` |
  | `sqlserver-*`, `custom-sqlserver-*` | `execution_count_per_sec` | `total_rows_per_sec` | `total_elapsed_time_per_call` |

  Sources: the RDS user guide's SQL statistics pages for PostgreSQL,
  MySQL (which covers MariaDB), Oracle and SQL Server, and the Aurora
  user guide's pages for Aurora PostgreSQL and Aurora MySQL. MySQL has no
  single rows statistic; cwdi shows rows examined. Assumed, not read:
  MariaDB's own page, the custom engines (taken from their family), and
  SQL Server's digest latency unit (its statement-level twin says ms).
  FB2 keeps a wrong name from breaking top SQL.
- [x] **B12** Below 110 columns all three statistics columns are hidden. The
  detail pane always shows all three for its statement.

### Header and listing
- [x] **B13** The instance header shows role and engine version, the
  role right after the identifier so that 80 columns keep it. Role:
  none for a standalone instance (amended: it showed `Instance`, which
  only repeated the line); Replica (from
  `ReadReplicaSourceDBInstanceIdentifier`); Writer
  or Reader (from `DBClusterMembers` in `rds:DescribeDBClusters`), one paged
  call sequence with each listing that has any instance with a
  `DBClusterIdentifier` (none otherwise), never per view refresh. A view opened
  by `--instance` before any listing makes one `DescribeDBClusters` call
  filtered to its cluster, only when the instance is in one, once per
  open. Denied or failing → cluster members' role shows `unknown`;
  standalone instances and replicas, known from the listing, are
  unaffected, and the
  listing still works. The operation joins
  the allow-list and the README's IAM policy; the policy test covers it.
- [x] **B14** *(Amended by [R2](cwdi-r2-slice-and-drill.md) D18.)* A view makes the same calls as R1 (AC9), except FB2's single
  retry per instance per session, and an absolute range makes no calls on
  refresh ticks. A listing with any cluster member adds exactly one paged
  `DescribeDBClusters` sequence, and a listing with none adds no call;
  opening a cluster member by `--instance` adds exactly one filtered
  `DescribeDBClusters` call, once per open.

### Docs
- [x] **B15** The README (usage, keys, flags, IAM policy) and the user
  guide (`docs/usage.md`, which holds the detail),
  `COMPATIBILITY.md` and R1's spec (marked superseded where amended) match
  this spec. R1 items the milestones update: the bar's call limit (§2
  goals) and the threat model's cost row, F5's message (FB5 reuses it), F13 (an absolute range ends at its
  own end), the command synopsis and keys table, AC22's action list
  (`rds:DescribeDBClusters`), open question 5 (retention), and ADR 0009's
  allow-list (M5 records `rds:DescribeDBClusters` there).

### Range keys (ADR 0015)
- [x] **B16** `t` in the instance view opens the picker (B4) on the
  current range: its grid cell when the window is on the grid, the typed
  field otherwise, the Absolute tab for a fixed range. `T` and `c` do
  nothing. While the picker is open, `t` types or does nothing, as in B4;
  it doesn't reopen or reset the picker. The README's keys match.

### The account (ADR 0016)
- [x] **B17** The header shows the account (`account 123456789012`),
  read from the `DBInstanceArn` of any instance in the
  `rds:DescribeDBInstances` responses cwdi already receives, before the
  engine filter (the listing's pages, or the `--instance` listing, which
  returns the account even with its unsupported-engine error): no new
  call or permission. The account is the ARN's fifth field, in any
  partition, and must be twelve digits. The first ARN that passes gives
  the account; if none does, it's treated as no account (below).
  - It shows `account …` while the first listing is in flight.
  - When a listing ends without one (an error, as AC22, or no instances),
    it shows no account; the next listing tries again.
  - Once known, it stays for the session, through later failed listings.
  - The header narrows in this order, so the account stays at 80 columns:
    region, profile and account labelled; then `region · profile ·
    account`; then `region · account`, the profile dropped before the
    account; then the region alone. While the first listing is in flight,
    `…` stands in for the account in each form that has it; after a
    listing ended without one, those forms leave it out.

## 4. Interfaces

### Command
```
cwdi [--profile NAME] [--region REGION] [--instance ID]
     [--window DURATION | --from TIME --to TIME] [--utc] [--refresh DURATION]
cwdi --version
cwdi --help
```

| Flag | Meaning | Default and validation |
|---|---|---|
| `--window` | Starting window, relative to now | `3h`; `<1–9999><m\|h\|d\|w>`, else exit 2; not with `--from`/`--to` |
| `--from`, `--to` | A fixed absolute range (new) | none; both required; `YYYY/MM/DD hh:mm:ss` or RFC 3339 (offset optional); start before end; end not in the future; local time must exist (FB7); else exit 2. Retention is checked when the view opens (B6) |
| `--utc` | Start in UTC instead of local time (new) | off |
| `--refresh` | Auto-refresh | unchanged (≥ 30s); paused while an absolute range is shown (B7) |
| `--profile`, `--region`, `--instance`, `--version` | | unchanged |

### Keys
Every key in v0.1.0, by where it acts (`internal/tui/keys.go`, enabled
per screen by `syncKeys`). It supersedes R1's keys table. The key bar
offers what acts on the screen, and `?` lists it all.

| Where | Key | Action |
|---|---|---|
| Everywhere | `q`, `Ctrl-C` | Quit, cancelling calls in flight (AC18); while typing a filter or in the picker, only `Ctrl-C` |
| Everywhere | `?` | Show or hide every key in a box over the screen (#23); while typing a filter or in the picker, it types or does nothing |
| Terminal under 80×24 (F10) | `q`, `Ctrl-C` | Quit; no other key or the mouse acts |
| `?` box open | `?`, `Esc` | Close it; `q` and `Ctrl-C` still quit, and other keys do nothing (#23) |
| List | `↑`/`k`, `↓`/`j` | Move |
| List | `g`/`Home`, `G`/`End` | First or last row (#23) |
| List | `/` | Filter by substring (AC2) |
| List | `Enter` | Open the instance |
| List | `Esc` | Cancel calls in flight; with none, clear a kept filter (#24) |
| List | `r` | Refresh |
| List, instance | `z` | Show times in local time or UTC; no call |
| Typing a filter | text or a paste, `q` and `?` included | Type it |
| Typing a filter | `Backspace` | Drop a character |
| Typing a filter | `Enter` | Keep the filter |
| Typing a filter | `Esc` | Clear it and stop typing |
| Instance | `↑`/`k`, `↓`/`j`, `g`/`Home`, `G`/`End` | Move through top SQL |
| Instance | `Enter` | Open the statement's full text |
| Instance | `/` | Filter top SQL by statement text (#24); no call |
| Instance | `s`, `S` | Sort top SQL by the next column, or reverse the sort (#24); no call |
| Instance | `t` | Open the range picker on the current range (B16, ADR 0015) |
| Instance | `r` | Refresh |
| Instance | `a` | Auto refresh on or off (B20); no call |
| Instance, with load drawn | `c`, then `←`/`h`, `→`/`l` | The chart's cursor (B18, amended by ADR 0021); no call |
| Instance, with load drawn | `w`, `W` | One wait alone, and top SQL by it (B19); no call |
| Instance | `Esc` | Hide the chart's cursor; else clear a kept filter; else back to the list, cancelling the view's calls (B18, #24) |
| SQL detail | `↑`/`k`, `↓`/`j`, `PgUp`, `PgDn`, `g`/`Home`, `G`/`End` | Scroll (#23) |
| SQL detail | `y` | Copy the full text (AC14) |
| SQL detail | `r` | Only while text is missing: fetch it again |
| SQL detail | `Esc` | Back to the instance, cancelling its calls and any copy |
| Picker | `Tab` | Switch Relative and Absolute |
| Picker | `↑↓←→` | Move in the relative grid or between fields; `↓` from the grid's last row reaches the custom row, and `↑` leaves it |
| Picker | typing, `Backspace` | Duration (digits and a unit letter), date (`YYYY/MM/DD`) or time (`hh:mm:ss`) |
| Picker | `Enter` | Apply; refused with an inline message while a field is invalid |
| Picker | `Esc` | Close without changes and without calls |

On an instance with Performance Insights off, only `z`, `Esc`, `?` and
`q` act (AC21). The mouse works too (#24): the wheel moves or scrolls, a
click selects, a click on the selected row opens it, and a click on the
chart places its cursor (B18). It does nothing while the `?` box, the
picker or a filter being typed is open.

### AWS operations
- New: `rds:DescribeDBClusters`, added to the read-only allow-list
  (amending ADR 0009's list) and the README's IAM policy (ADR 0014).
- Changed: `pi:DescribeDimensionKeys` gains `AdditionalMetrics`; same
  action, no new permission.

### `COMPATIBILITY.md`
Nothing is released yet. R1b's surface (presets, default, `--window`
syntax, new flags and keys, the new IAM action) is recorded as public
behaviour from v0.1.0 on.

## 5. Failure modes and edge cases

R1's F1 to F15 still apply.

| # | Case | Behaviour |
|---|---|---|
| FB1 | `DescribeDBClusters` denied or failing | Cluster members' role shows `unknown` (Instance and Replica are unaffected) and a line under the header names the denied action (as AC22), so an 80-column header isn't cut. Members whose roles were read before a failure keep them. A member opened while the listing loads shows `role …`; if that listing is cancelled, the line says so. The listing and every view keep working. Retried only with the next listing, or the next open by `--instance` |
| FB2 | Performance Insights rejects a statistic (any `InvalidArgumentException` on a request that asked for statistics: AWS doesn't document the wording) | The first such refusal marks the instance as having no statistics for the session, and that call is retried once without them; later calls skip them, and the columns show `-`. If the fault was really elsewhere, the retry reports it as usual and the instance still shows `-`, which never leaves top SQL broken. Whether statistics are accepted can depend on the instance (engine version, `pg_stat_statements`), so it's remembered per instance. At most one extra call per instance per session |
| FB3 | A statistic missing for one row | That cell shows `-`; nothing else changes |
| FB4 | Retention unknown or changed | 7 days when the listing has no value; a later listing picks up a change |
| FB5 | A range with no data | The chart draws its axes across the range, its gaps blank, and shows R1's F5 message; no error |
| FB6 | A range past retention or in the future | Refused before any call. A future end: inline in the picker, exit 2 from flags (B3). Past retention: inline in the picker, and B6's message when a view opens with a range from flags (retention is only known from the listing) |
| FB7 | Local times around a daylight-saving change | A local time that doesn't exist is refused (inline in the picker, exit 2 from flags); one that happens twice takes the earlier occurrence and the header shows the offset. UTC has neither |
| FB8 | All-zero or tiny load | The y-axis keeps a minimum scale (the vCPU count if known, else 1.00); labels never collapse or divide by zero |
| FB9 | A refresh tick while the picker is open | The view behind keeps refreshing; applying a range cancels any fetch in flight (F6) |
| FB10 | Many points (at most 600 per series, B5) | One call, as now; AWS returns at most 600 per series in one response (open question 1). A range stops at 600 days: a window starts there, a longer fixed range is refused (B6) |
| FB11 | Narrow terminal (80 to 109 columns) | Statistics hidden (B12); axes still fit at 80×24 (B8); below 80×24, F10 applies |
| FB12 | Odd numbers from AWS (retention 0, negative or huge; a statistic that's negative, NaN or infinite) | Retention is clamped to 7 to 731 days; a statistic that isn't a finite number ≥ 0 shows `-` |

## 6. Threat model

R1's assets (credentials, the account's state, the terminal, SQL text) are
unchanged.

### Entry points
| Entry point | Trust |
|---|---|
| `--from`, `--to`, `--window`, `--utc` | The user's input, but parsed: malformed or extreme values must not crash cwdi or produce absurd calls |
| Picker fields | The same, while typing |
| `DescribeDBClusters` responses; engine version, retention and `DBInstanceArn` (the account, B17) from `DescribeDBInstances`; statistics from `DescribeDimensionKeys` | From AWS or an endpoint override (AC24): untrusted text and numbers. The account is drawn only if it's twelve digits |

### Threats and mitigations
| Threat | Mitigation |
|---|---|
| Terminal tampering (information disclosure, elevation): role, engine version or cluster names carrying escape sequences | They pass through R1's sanitiser (AC23); a test feeds escape sequences through each new field |
| Denial of service from input: `9999w`, year 0001, overflowing durations, very long pasted text | Parsers reject out-of-range values before any arithmetic, and fields cap their length. Fuzz tests cover the `--window`, `--from`/`--to` and picker parsers. Retention bounds every range before a call (B6) |
| Denial of service on cost or quota: custom ranges fetching too much, or stuck retries *(call counts amended by [R2](cwdi-r2-slice-and-drill.md) D18)* | One call per fetch (B14); resolution caps points at 600 per series (B5); the statistics retry is at most once per instance per session (FB2); `DescribeDBClusters` once per listing or `--instance` open, never per refresh (B13) |
| Tampering with numbers: an endpoint override returning absurd retention or statistics | Clamped or shown as `-` (FB12) |
| Elevation: the new operation widens what cwdi can do | `DescribeDBClusters` is read-only and joins the allow-list (ADR 0009) by name; the mutation-refusal test still covers everything else; the README policy test keeps the policy equal to the allow-list |
| Information disclosure: statistics or role reaching logs or disk | Nothing new is written anywhere (AC20) |

Accepted risk: a wrong local timezone on the machine shows wrong local
times; `--utc` and `z` work around it, and the zone is always shown.

## 7. Open questions

### Decisions that need an ADR
- **ADR 0013, time ranges and resolution:** the preset set and default,
  relative and absolute ranges, the period rule (finest with at most 600
  points) and the retention limit. Options include following the terminal width and a
  fixed span-to-period table.
- **ADR 0014, instance role through `rds:DescribeDBClusters`:** adding an
  operation to ADR 0009's allow-list and a permission to the IAM policy,
  against showing only what the listing already gives.

### Open questions (settled during the milestones)
1. Does AWS return all 2,000 points per series in one response with no
   `MaxResults`? *No: in the real-AWS session before v0.1.0 (us-east-1,
   PostgreSQL 18.7) a 33m20s or 15m range at 1s came back as its last 10
   minutes, 600 points, with no `NextToken`. B5's cap is 600 for every
   period (chosen by the author; only 1s could be checked, as 60s would
   need over 10 hours of data).*
2. The exact `AdditionalMetrics` names per engine (PostgreSQL, MySQL,
   MariaDB, Aurora, Oracle, SQL Server) and whether latency is in
   milliseconds. *Settled in M4 from AWS's per-engine pages: see the
   table under B11. The real-AWS session before v0.1.0 checks a
   PostgreSQL instance.*
3. Does `PerformanceInsightsRetentionPeriod` report Advanced mode's 15
   months (465 days), or does cwdi also need `DatabaseInsightsMode`?
   Checked against the API reference in M1.
4. Axis label spacing and how many time labels fit at 80×24: settled in
   M2 with golden tests.
5. The picker's layout at 80×24: settled in M3.

## Milestones

Each is one PR through `/pr`. M1, M4 and M5 can start as soon as this spec
and its ADRs are merged; M2 and M3 need M1.

### M1: Time ranges and resolution
B1, B2, B3, B5, B6, B7 (from flags) and the `--utc` flag's parsing and
zone plumbing (B9's flag); FB4, FB6 and FB7 for flags, FB12's retention
clamp. `internal/cli` parses windows and ranges (with fuzz tests);
`internal/aws` takes a start, end and period and reads retention from the
listing, including `ExampleSQL`, whose start clamp uses the hard-coded
7 days today. If it grows past one reviewable PR, the `internal/cli` parsing
splits off first. Depends on: none.

### M2: Chart axes and the timezone key
B8 and B9 (`z`); FB5, FB8 and FB11's axes. Golden tests at 80×24 and
wider. Whichever of M2 and M3 lands second makes the picker open in the
selected zone. Depends on: M1.

### M3: Custom range picker
B4, B7 from the picker, FB6, FB7 and FB9 inline. Depends on: M1.

### M4: Top SQL in AAS with statistics
B10, B11, B12, FB2, FB3, FB11's statistics and FB12's statistics; open
question 2 settled with fixtures. Depends on: none.

### M5: Role and engine version
B13, B14, FB1; `rds:DescribeDBClusters` in the allow-list (recorded in
ADR 0009), the README policy and AC22's action list. Depends on: none.

B15 is ticked in each milestone for the parts it changes, and checked as a
whole before v0.1.0.

B16 (ADR 0015) landed with the UI work before v0.1.0 (#10), after M3's
picker, which also dropped the superseded key rows and struck B1's cycle.
B17 (ADR 0016) lands with the same UI work.
