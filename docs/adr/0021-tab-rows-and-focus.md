# 0021. Tab rows and focus

- Status: Proposed
- Date: 2026-12-28
- Deciders: @arinpro
- Spec: [cwdi R3, telemetry](../specs/cwdi-r3-telemetry.md), T1, T27
- Amends: [ADR 0020](0020-telemetry-keys.md) (how the panels are switched and shown)

## Context
ADR 0020 gave cwdi the console's two levels: a top level with Load
analysis and Telemetry, and tabs under each. Only the second level is
drawn, though. The top level exists only in the `m` key, so a user who
doesn't know `m` can't find Telemetry. At 80 columns the key bar drops
`m` for width, and the sub-tab title (`SQL · waits · … · databases`)
already fills the panel's top border. In the console both levels are
visible tab rows, one above the other.

Constraints:
- Keys are public surface (`COMPATIBILITY.md`). `m`, `8` and `9` came
  with R3 (#67, #72), after the last release, v0.1.3, so changing them is
  not breaking. `tab`/`shift+tab` (cycle the sub-tabs), `1`–`7`, `↑↓`/`j k`
  (move rows) and `←→`/`h l` (the chart cursor) have shipped.
- `←→` can't be reused: they are the chart cursor (B18), and `enter` on
  an event moves it.
- A visible top row costs one line under the load chart. At 80×24 the
  table shows one row fewer.
- `esc` unwinds in ADR 0018's order, which ADR 0020 extended for
  Telemetry.

## Options considered
### Option A: two visible tab rows, moved by focus
A row above the panel shows Load analysis and Telemetry. `↑`/`↓` move
focus between the rows of the panel, its sub-tab row and the top row.
`↑` on the first row (of a table, the widget grid or the event list)
moves up a level. `tab`/`shift+tab` cycle the tabs of the focused row;
with focus on the rows they cycle the sub-tabs, as today. The focused
row's open tab is drawn brighter, with a `›` before it. While a tab row
has focus, `↓`, `enter` and `esc` return to the rows, and keys that act
on rows do nothing. `m` is removed; `1`–`9` stay as direct jumps.
**Pros:** both levels are visible, as in the console; nothing new to
learn, since `tab` and `↑↓` keep their meanings and the only new step is
`↑` on the first row, which did nothing before; it extends to a third
top-level tab (R5's Performance analysis). **Cons:** a focus state to
draw and test in every panel, including empty tables; pressing `↑` too
far and then `tab` switches the top level unexpectedly, unless the focus
mark is clear; two presses (`↑↑`) to reach the top row from the first
row. **Cost to change later:** low before 1.0; after a release, removing
the focus model would be breaking.

### Option B: a visible top row, `m` still switches
The same top row, with `m` drawn beside the tab it opens. No focus; keys
as in ADR 0020.
**Pros:** the smallest change, layout only; one key flips the panels.
**Cons:** `m` is still a mnemonic, now merely shown; with a third
top-level tab, `m` would cycle three. **Cost to change later:** low.

### Option C: a visible top row, one `tab` cycle through all nine tabs
`tab` goes SQL → … → databases → Metrics → Events → SQL, and the top-level
highlight follows. `m` is removed.
**Pros:** no new key or focus. **Cons:** ADR 0020's reason for rejecting
its own Option B still holds: SQL to Metrics takes seven presses.
**Cost to change later:** low.

### Option D: `tab` switches the top level, `[`/`]` the sub-tabs
`tab`/`shift+tab` cycle the top level; `[`/`]` move along the sub-tabs, as
in lazygit. `m` is removed.
**Pros:** one press to change level; a familiar pattern. **Cons:** breaking,
because `tab` has cycled the sub-tabs since R2 (a minor bump and a
migration note); `[`/`]` are two more keys to learn. **Cost to change
later:** medium, since it would be breaking again to undo.

## Decision

## Consequences
