# 0013. Time ranges and resolution

- Status: Accepted
- Amended: 2026-12-20, before merge, after review: the period rule caps points at 2,000 per series instead of flooring them at 100 (the floor allowed up to ~6,000 for spans under 100 minutes); R1's retention margin (one period, at least a minute) kept; input formats made exact (chosen by the author)
- Amended: 2026-12-21, before v0.1.0, after the real-AWS check: Performance Insights returns at most 600 points per series in one response, so the period rule caps points at 600 instead of 2,000 (chosen by the author)
- Superseded in part: 2026-12-22, the `t`/`T` cycle and `c` key by [ADR 0015](0015-range-keys.md); the presets, default and period rule stand
- Date: 2026-12-20
- Deciders: @arinpro
- Spec: [cwdi R1b, console parity for R1's screens](../specs/cwdi-r1b-console-parity.md)

## Context
R1 had seven window presets (5m, 15m, 1h, 3h, 6h, 24h, 7d; default 1h),
each mapped to a fixed Performance Insights period (R1 spec AC7). The
Database Insights console the users know offers 5m, 30m, 3h and 12h, plus
a custom range: relative (minutes, hours, days or weeks) or absolute
(start and end date and time). R1b's spec (B1 to B7) brings cwdi in line.

The forces:

- **Public behaviour.** `--window`, its default and the `t`/`T` cycle are
  covered by `COMPATIBILITY.md`. Nothing is tagged yet, so changing them
  now is free; after v0.1.0 it's a breaking change.
- **The API's periods.** `GetResourceMetrics` accepts only 1s, 60s, 300s,
  3600s and 86400s. Any span has to map to one of them.
- **Points per call.** Load is one call (AC9). Too fine a period means
  thousands of points per series, and AWS's default cap per series without
  `MaxResults` is undocumented (seen: 600 returned whole). Too coarse a
  period leaves a chart of a few wide bars.
- **Retention.** An instance keeps 7 days (Standard) up to 24 months, given
  by `PerformanceInsightsRetentionPeriod` in the listing cwdi already
  makes. R1 hard-codes 7 days.
- **Resizing.** R1 resamples to the terminal width without refetching
  (AC7, F10); a period tied to the width would make resizing fetch.

## Options considered

### Option A: Console presets, custom ranges, period from a fixed point cap
`t`/`T` cycle 5m, 30m, 3h, 12h; default 3h. `--window` and the picker
accept any 1 to 9999 minutes, hours, days or weeks; `--from`/`--to` and the
picker take an absolute range. The period is the finest allowed one that
gives at most 600 points per series. The limit is the instance's own
retention, a margin inside it as in R1 (one period, at least a minute).

- Pros: the same windows as the console; any span works with one rule;
  never more than 600 points per series; resizing never refetches; R1's
  `--window` values keep working as durations.
- Cons: the default changes from 1h to 3h. The jump from 1s to 1m leaves
  spans from just over 10 minutes up to roughly the chart's width in
  minutes with one bar per minute, fewer bars than the chart has columns,
  and each coarser step does the same: 12h draws 144 five-minute bars and
  30d 30 daily ones.
- Cost to change later: the cap is one constant; the presets and default
  are public after v0.1.0.

A first draft floored the points instead (the coarsest period giving at
least 100). Because 1s and 1m are 60 times apart, every span under 100
minutes then fell to 1s: 1h fetched 3,600 points per series and 99m about
5,940. The cap bounds every response instead.

### Option B: Period follows the terminal width
As A, but the period is the coarsest one giving at least one point per
chart column.

- Pros: the tightest fit; fewer points on narrow terminals.
- Cons: resizing across a threshold changes the period and refetches,
  against R1's "resizing redraws without refetching"; the chosen period,
  and so the numbers, depend on the window size, which makes runs harder to
  compare.
- Cost to change later: low, but it ties `internal/aws` queries to layout.

### Option C: R1's fixed table, extended
Keep a hand-written span-to-period table, adding rows for 30m, 12h and the
custom ranges.

- Pros: every mapping is visible and reviewed; no rule to reason about.
- Cons: custom spans fall between rows and need rounding rules, which is a
  rule anyway; the table grows with every preset.
- Cost to change later: low; it's a table.

### Option D: Keep R1's presets and add the console's
Cycle 5m, 15m, 30m, 1h, 3h, 6h, 12h, 24h, 7d; default 1h; custom ranges as A.

- Pros: no behaviour R1 users had disappears; default unchanged.
- Cons: nine presets to cycle through with `t`, and a different set from the
  console, which is what R1b is meant to fix; the custom picker already
  covers every extra span.
- Cost to change later: removing presets after v0.1.0 is breaking.

## Decision
<!-- Drafted with Claude; chosen by the author from presented options. -->
Option A. cwdi's windows match the Database Insights console:

- `t`/`T` cycle the presets 5m, 30m, 3h and 12h; the default is 3h.
- Custom relative ranges of 1 to 9999 minutes, hours, days or weeks come
  from `--window` or the picker (quick grid or typed).
- Custom absolute ranges come from `--from`/`--to` (`YYYY/MM/DD hh:mm:ss`,
  or RFC 3339 with or without the offset) or the picker's typed fields
  (`YYYY/MM/DD` and `hh:mm:ss` only), read in the selected zone unless an
  offset is given.
- The period is the finest of 1s, 1m, 5m, 1h and 1d that gives at most
  600 points per series, independent of the terminal's size.
- The earliest start is a margin inside the instance's
  `PerformanceInsightsRetentionPeriod` (7 days when absent): one period or
  one minute, whichever is longer, as in R1. The period comes from the
  requested span; relative windows reaching past the margin then start
  there; absolute ranges starting
  earlier, and relative windows longer than the retention, are refused
  before any call.

Option B was rejected because resizing would refetch and change the
numbers shown. Option C needs rounding rules for custom spans, a rule
anyway, plus a growing table. Option D keeps nine presets that differ from
the console, which R1b exists to fix.

## Consequences
- R1's `--window` values still work as durations, but the default moves
  from 1h to 3h and `t`/`T` cycle four presets instead of seven. That's
  free only before the first tag, so R1b ships before v0.1.0.
- One rule covers every span. Load stays one call, with at most 600
  points per series, the most AWS returns in one response (found in the
  real-AWS check before v0.1.0; spec open question 1).
- Spans from just over 10 minutes up to roughly the chart's width in
  minutes get one bar per minute, fewer than the chart has columns: 15m
  and 30m show 15 and 30 bars. Each coarser step has the same gap: 12h
  draws 144 five-minute bars, 30d 30 daily ones.
- A range starting inside a bucket touches one bucket more than its
  length gives; one that would touch more than 600 starts on the next
  boundary, losing under a period, rather than AWS dropping a point.
- Past 600 days even 1d gives more than 600 points, so a range stops at
  600 days (possible with 2 years' retention): a window starts there, as
  at the retention limit, and a longer fixed range is refused.
- The retention margin is one period, so it grows with the period: an
  hour up to 25d, a day beyond. That's needed, not chosen: the start of a
  1d request is a day's boundary, and a margin under a period could land
  it before the retention.
- The retention limit is the instance's own, so Advanced instances can look
  back further, if the API reports their retention there (open question 3).
- The calendar grid for absolute ranges is deferred; typing is the only
  input until then.
