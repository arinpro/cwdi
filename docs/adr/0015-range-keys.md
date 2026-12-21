# 0015. Range keys

- Status: Accepted
- Date: 2026-12-22
- Deciders: @arinpro
- Spec: [cwdi R1b, console parity for R1's screens](../specs/cwdi-r1b-console-parity.md)
- Supersedes: the key binding in [ADR 0013](0013-time-ranges-and-resolution.md) (`t`/`T` cycle the presets, `c` opens the picker); its presets, default and period rule stay

## Context
ADR 0013 put the console's presets (5m, 30m, 3h, 12h) on `t`/`T` and the
custom range picker on `c` (spec R1b B1, B4). The UI review on a real
instance before v0.1.0 (#10) found:

- **Three keys for one thing.** `t`, `T` and `c` all change the range;
  users reached for `t` expecting to choose one, then cycled past it.
- **The key bar.** The redesigned key bar shows every key a screen offers.
  At 80 columns `t/T window` and `c custom range` don't fit beside
  selecting, opening, sorting, filtering, refresh, help and quit.
- **The picker already holds the presets.** Its relative grid has every
  preset among its 21 cells, with arrows to move and Enter to apply.

Keys in the UI are public behaviour (`COMPATIBILITY.md`). Nothing is
tagged yet, so changing them now is free; after v0.1.0 removing a key is
a breaking change.

## Options considered

### Option A: `t` opens the picker; `T` and `c` go
`t` opens the range picker with the current range selected (its grid
cell when the window is on the grid, the typed field otherwise, or the
Absolute tab for a fixed range). `T` and `c` are removed. The key bar shows `t range`.

- Pros: one key to learn and one entry in the key bar; any range is two
  or three key presses away; the current range is visible when choosing.
- Cons: moving to the next preset takes `t`, an arrow and Enter instead
  of one `t`.
- Cost to change later: adding a cycle key later isn't breaking;
  changing what `t` does after v0.1.0 would be.

### Option B: Keep ADR 0013's keys
`t`/`T` cycle the presets and `c` opens the picker.

- Pros: one key press per preset step; no change to tests or docs.
- Cons: three keys in a key bar that can't fit them at 80 columns, so
  some keys only show under `?`; the confusion the review found stays.
- Cost to change later: after v0.1.0 any removal is breaking.

### Option C: `t` opens the picker; `T` steps back to the previous range
As A, but `T` returns to the range shown before the last change, like a
back button for time.

- Pros: one press to undo a range change while comparing two ranges.
- Cons: a key whose meaning depends on history, which the key bar can't
  explain in one word; another key to keep after v0.1.0.
- Cost to change later: as A, plus keeping `T`'s meaning stable.

## Decision
<!-- Drafted with Claude; chosen by the author from presented options. -->
Option A. `t` on the instance view opens the range picker, with the
current range selected: its grid cell when the window is on the grid,
the typed field otherwise, or the Absolute tab for a fixed range. `T` and `c` are removed.
The picker's hints name its keys, and the key bar shows `t range`. ADR
0013's presets, default and period rule are unchanged; the spec R1b key
table, goal 2, B1 and B4 are amended to match, and B16 records the
change.

Option B is rejected because three range keys don't fit an 80-column key
bar and confused users in the review. Option C is rejected because `T`
would mean something different depending on history, which one word in
the key bar can't explain.

## Consequences
- One range key to learn and to show. Stepping to the next preset takes
  `t`, an arrow and Enter instead of one press.
- The tests that drive `t`/`T` cycling become picker-driven, with the same
  ranges and fetches. B1's nearest-preset rule from a custom or absolute
  range goes with the cycle; the picker selects the current range instead.
- Adding a cycle key back after v0.1.0 isn't breaking; changing what `t`
  does would be.
- Watch for: users who want quick preset stepping. If they ask, a cycle
  key can come back without breaking anyone.
