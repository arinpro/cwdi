# Spec: cwdi R1b, console parity for R1's screens

- Status: Agreed
- Roadmap: `docs/roadmaps/cwdi.md`, release R1b
- Amends: `docs/specs/cwdi-load-and-top-sql.md` (R1): AC7, AC10's share
  column and the `--window` flag are superseded by this spec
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
2. The console's presets 5m, 30m, 3h and 12h on `t`/`T`; the default is 3h.
3. Custom relative ranges: any 1 to 9999 minutes, hours, days or weeks,
   from a quick grid or typed, in the app and with `--window`.
4. Custom absolute ranges: typed start and end, in the app and with
   `--from`/`--to`, read in the selected zone.
5. Resolution follows the span: the coarsest Performance Insights period
   that still gives at least 100 points.
6. Ranges past the instance's actual retention (7 days to 24 months) are
   refused with the limit stated.
7. Top SQL in AAS, with Calls/sec, Rows/sec and average latency per call
   where the engine has them; hidden below about 110 columns, always in
   the detail pane.
8. The header shows role and engine version.
9. No more calls per refresh than R1; the listing adds one paged
   `rds:DescribeDBClusters` sequence.

### Non-goals
- A calendar grid for absolute ranges (roadmap: decided later).
- Line view (roadmap: decided later).
- Remembering the window or zone between runs: cwdi writes nothing to
  disk.
- Timezones other than local and UTC (the console has only those two).
- Slices, top tables, filtering and drill-down (R2).

## 3. Behaviour and acceptance criteria

### Windows
- [ ] **B1** `t`/`T` cycle the presets 5m → 30m → 3h → 12h and wrap; the
  default is 3h. From a custom window, `t` goes to the next preset longer
  than it (wrapping) and `T` to the next shorter one.
- [ ] **B2** `--window` accepts `<n><unit>`, n from 1 to 9999 and unit
  `m`, `h`, `d` or `w`, which includes R1's `15m`, `1h`, `6h`, `24h` and
  `7d`. Anything else exits 2 with a message naming the accepted form.
- [ ] **B3** `--from`/`--to` take `YYYY/MM/DD hh:mm:ss` or ISO 8601
  (`2026-12-18T14:00:00`, optional `Z` or offset). Without an offset the
  time is read in the selected zone. Exit 2 when only one is given, when
  combined with `--window`, when start isn't before end, or when end is in
  the future.
- [ ] **B4** `c` in the instance view opens a picker. `Tab` switches
  Relative and Absolute. Relative: the console's grid (minutes 5, 10, 15,
  30, 45; hours 1, 2, 3, 6, 8, 12; days 1 to 6; weeks 1 to 4) with arrows
  and `Enter`, plus a typed duration and unit. Absolute: four typed fields
  (start date and time, end date and time), validated as you type. `Enter`
  applies and makes the same calls as a window change; `Esc` cancels and
  makes no calls.
- [ ] **B5** The period is the coarsest of 1s, 1m, 5m, 1h and 1d that
  gives at least 100 points. Table test: 5m and 30m → 1s; 3h → 1m; 12h,
  1d and 2d → 5m; 7d and 4w → 1h; 15 months → 1d. Resizing never changes
  it.
- [ ] **B6** The retention limit is the instance's
  `PerformanceInsightsRetentionPeriod` from the listing, 7 days when
  absent. A range starting before it shows `range starts before this
  instance's retention (N days)` and makes no Performance Insights call.
- [ ] **B7** An absolute range is fixed: the header shows the range, not a
  window name; `r` refetches the same range; `--refresh` doesn't move it,
  and the header says `fixed range`.

### Chart
- [ ] **B8** The y-axis has at least 3 labels in AAS (0, middle, top of the
  scale) with 2 decimals. The x-axis has at least 3 time labels under tick
  marks: `hh:mm` for spans up to a day, `MM/DD hh:mm` up to 7 days,
  `MM/DD` beyond, with the zone (`local` or `UTC`) shown. Both fit at
  80×24.
- [ ] **B9** `z` switches local and UTC for the axis, the header's range and
  the absolute fields; `--utc` starts in UTC. Tests inject the zone.

### Top SQL
- [ ] **B10** Each row's load is its average AAS over the window, with 2
  decimals, replacing R1's share. The bar is scaled to the top row; its
  split by wait is unchanged.
- [ ] **B11** Calls/sec, Rows/sec and Avg latency (ms)/call come from
  `AdditionalMetrics` on the same `DescribeDimensionKeys` call, with names
  in the per-engine table. A statistic the engine doesn't have shows `-`.
  AC9's call counts are unchanged (counting fake).
- [ ] **B12** Below 110 columns the statistics columns are hidden, Rows/sec
  first, then Calls/sec, then latency. The detail pane always shows all
  three for its statement.

### Header and listing
- [ ] **B13** The instance header shows role and engine version. Role:
  Instance; Replica (from `ReadReplicaSourceDBInstanceIdentifier`); Writer
  or Reader (from `DBClusterMembers` in `rds:DescribeDBClusters`), one paged
  call sequence with each listing, never per view refresh. Denied or
  failing → role `unknown` and the listing still works. The operation joins
  the allow-list and the README's IAM policy; the policy test covers it.
- [ ] **B14** A view makes the same calls as R1 (AC9); a listing adds at
  most one paged `DescribeDBClusters` sequence.

### Docs
- [ ] **B15** The README (usage, keys, flags, IAM policy),
  `COMPATIBILITY.md` and R1's spec (marked superseded where amended) match
  this spec.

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
| `--from`, `--to` | A fixed absolute range (new) | none; both required; `YYYY/MM/DD hh:mm:ss` or ISO 8601; start before end; end not in the future; else exit 2. Retention is checked when the view opens (B6) |
| `--utc` | Start in UTC instead of local time (new) | off |
| `--refresh` | Auto-refresh | unchanged (≥ 30s); no effect on an absolute range, which the header shows |
| `--profile`, `--region`, `--instance`, `--version` | | unchanged |

### Keys
| Where | Key | Action |
|---|---|---|
| Instance | `t` / `T` | Next or previous preset (5m, 30m, 3h, 12h); from a custom window, the nearest preset in that direction |
| Instance | `c` | Open the custom range picker (new) |
| Instance | `z` | Switch local time and UTC (new) |
| Picker | `Tab` | Switch Relative and Absolute |
| Picker | `↑↓←→` | Move in the relative grid or between fields |
| Picker | typing | Duration, date or time (digits, `/`, `:`, unit letters only) |
| Picker | `Enter` | Apply; refused with an inline message while a field is invalid |
| Picker | `Esc` | Close without changes and without calls |

All other keys are unchanged from R1.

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
| FB1 | `DescribeDBClusters` denied or failing | Role shows `unknown` and the header names the denied action (as AC22). The listing and every view keep working. Retried only with the next listing |
| FB2 | Performance Insights rejects a statistic (`InvalidArgumentException` naming an `AdditionalMetrics` entry) | Top SQL is retried once without statistics, and the engine is remembered for the session so later calls skip them; the columns show `-`. At most one extra call per engine per session |
| FB3 | A statistic missing for one row | That cell shows `-`; nothing else changes |
| FB4 | Retention unknown or changed | 7 days when the listing has no value; a later listing picks up a change |
| FB5 | A range with no data | The chart draws gaps (F5) and says `no data in this range`; no error |
| FB6 | A range past retention or in the future | Refused before any call: inline in the picker, exit 2 from flags (B3), or B6's message when the view opens |
| FB7 | Local times around a daylight-saving change | A local time that doesn't exist is refused inline; one that happens twice takes the earlier occurrence and the header shows the offset. UTC has neither |
| FB8 | All-zero or tiny load | The y-axis keeps a minimum scale (the vCPU count if known, else 1.00); labels never collapse or divide by zero |
| FB9 | A refresh tick while the picker is open | The view behind keeps refreshing; applying a range cancels any fetch in flight (F6) |
| FB10 | Many points (up to about 1,800 per series at 1s) | One call, as now; whether AWS returns all of them is verified before v0.1.0 (open question 1) |
| FB11 | Narrow terminal (80 to 109 columns) | Statistics hidden (B12); axes still fit at 80×24 (B8); below 80×24, F10 applies |

## 6. Threat model

R1's assets (credentials, the account's state, the terminal, SQL text) are
unchanged.

### Entry points
| Entry point | Trust |
|---|---|
| `--from`, `--to`, `--window`, `--utc` | The user's input, but parsed: malformed or extreme values must not crash cwdi or produce absurd calls |
| Picker fields | The same, while typing |
| `DescribeDBClusters` responses; engine version and retention from `DescribeDBInstances`; statistics from `DescribeDimensionKeys` | From AWS or an endpoint override (AC24): untrusted text and numbers |

### Threats and mitigations
| Threat | Mitigation |
|---|---|
| Terminal tampering (information disclosure, elevation): role, engine version or cluster names carrying escape sequences | They pass through R1's sanitiser (AC23); a test feeds escape sequences through each new field |
| Denial of service from input: `9999w`, year 0001, overflowing durations, very long pasted text | Parsers reject out-of-range values before any arithmetic, and fields cap their length. Fuzz tests cover the `--window`, `--from`/`--to` and picker parsers. Retention bounds every range before a call (B6) |
| Denial of service on cost or quota: custom ranges fetching too much, or stuck retries | One call per fetch (B14); resolution caps points at about 1,800 per series (B5); the statistics retry is at most once per engine per session (FB2); `DescribeDBClusters` once per listing, never per refresh (B13) |
| Elevation: the new operation widens what cwdi can do | `DescribeDBClusters` is read-only and joins the allow-list (ADR 0009) by name; the mutation-refusal test still covers everything else; the README policy test keeps the policy equal to the allow-list |
| Information disclosure: statistics or role reaching logs or disk | Nothing new is written anywhere (AC20) |

Accepted risk: a wrong local timezone on the machine shows wrong local
times; `--utc` and `z` work around it, and the zone is always shown.

## 7. Open questions

### Decisions that need an ADR
- **ADR 0013, time ranges and resolution:** the preset set and default,
  relative and absolute ranges, the ≥100-points period rule and the
  retention limit. Options include following the terminal width and a
  fixed span-to-period table.
- **ADR 0014, instance role through `rds:DescribeDBClusters`:** adding an
  operation to ADR 0009's allow-list and a permission to the IAM policy,
  against showing only what the listing already gives.

### Open questions (settled during the milestones)
1. Does AWS return all ~1,800 points per series at 1s for a 30m window with
   no `MaxResults`? Verified in the real-AWS session before v0.1.0; if it
   caps them, the 100-point floor moves or 30m uses 1m.
2. The exact `AdditionalMetrics` names per engine (PostgreSQL, MySQL,
   MariaDB, Aurora, Oracle, SQL Server) and whether latency is in
   milliseconds. From the API reference, confirmed with fixtures captured
   from real AWS where possible; engines without an equivalent show `-`.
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
B1, B2, B3, B5, B6, B7 and the `--utc` flag's parsing and zone plumbing
(B9's flag). `internal/cli` parses windows and ranges (with fuzz tests);
`internal/aws` takes a start, end and period and reads retention from the
listing. Depends on: none.

### M2: Chart axes and the timezone key
B8 and B9 (`z`). Golden tests at 80×24 and wider. Depends on: M1.

### M3: Custom range picker
B4, with B7's header and FB6, FB7 inline. Depends on: M1.

### M4: Top SQL in AAS with statistics
B10, B11, B12, FB2, FB3; open question 2 settled with fixtures. Depends on:
none.

### M5: Role and engine version
B13, B14, FB1; `rds:DescribeDBClusters` in the allow-list and the README
policy. Depends on: none.

B15 is ticked in each milestone for the parts it changes, and checked as a
whole before v0.1.0.
