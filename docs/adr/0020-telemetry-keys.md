# 0020. Telemetry keys

- Status: Accepted; how the panels are shown and switched amended by [ADR 0021](0021-tab-rows-and-focus.md) (visible tab rows moved by focus; no `m`)
- Amended: 2026-12-29, before Telemetry shipped: the Metrics grid is navigated sideways, and `c` shows the cursor (chosen by the author; see Amendments)
- Date: 2026-12-28
- Deciders: @arinpro
- Spec: [cwdi R3, telemetry](../specs/cwdi-r3-telemetry.md), T1, T6, T11
- Extends: [ADR 0018](0018-r2-keys.md)

## Context
R3 adds a second panel under the load chart: Telemetry, with Metrics and
Events tabs, beside R2's Load analysis with its seven tabs (spec goal 1).
The keys must switch panels, switch Telemetry's tabs, move through
widgets and events, open a widget full size, and move the cursor to an
event (T1, T6, T11).

Keys are public surface (`COMPATIBILITY.md`): an existing key can't
change meaning in 0.x without a breaking note. Already bound on the
instance view: `q ? r a s S g G / t y z w W b B`, `j k` and `↑↓`
(move), `h l` and `←→` (the chart cursor, v0.1.0), `tab`/`shift+tab`
and `1`–`7` (R2's tabs), `space`, `+ -`, `enter` (open) and `esc`
(ADR 0018's unwinding order). Free letters include `m`, `e`, `v`, `p`,
`T`.

Common to every option below, since each follows an existing meaning:
- `↑↓`/`j k` move between widgets in reading order, or between events;
  `←→` stay the chart cursor, so the grid isn't navigated sideways.
- `enter` opens the selected widget full size, or moves the cursor to
  the selected event.
- `esc` first leaves a full-size widget, then unwinds as ADR 0018 says.
- `tab`/`shift+tab` cycle the open panel's tabs.

## Options considered
### Option A: `m` toggles the panel; tabs inside it
`m` switches between Load analysis and Telemetry (mnemonic: metrics).
`tab` cycles Load analysis's seven tabs or Telemetry's two. `1`–`7` keep
their fixed tabs and, pressed in Telemetry, switch back to Load analysis
at that tab; `8` opens Metrics and `9` Events from either panel.
**Pros:** two levels, as the console has; every existing key keeps its
meaning; one key to flip during an incident. **Cons:** `m` is one more
mnemonic. **Cost to change later:** low before 1.0.

### Option B: one flat tab bar of nine
Metrics and Events become tabs 8 and 9 after R2's seven; `tab` cycles
all nine; no panel key.
**Pros:** no new concept or key. **Cons:** unlike the console's two
levels; `tab` from SQL to Metrics takes seven presses; the tab bar may
not fit at 80 columns. **Cost to change later:** low.

### Option C: `T` toggles the panel
As A, with `T` (Telemetry) instead of `m`.
**Pros:** names the panel. **Cons:** `T` sits beside `t` (range), and a
shifted key is slower; elsewhere in cwdi a capital reverses its lower
case (`S`, `G`, `W`, `B`), which `T` wouldn't. **Cost to change later:**
low.

## Decision
<!-- Drafted with Claude; chosen by the author from presented options. -->
Option A.

- `m` switches the panel under the load chart between Load analysis and
  Telemetry.
- `tab`/`shift+tab` cycle the open panel's tabs: Load analysis's seven,
  or Telemetry's Metrics and Events.
- `1`–`7` keep their fixed tabs; pressed in Telemetry, they switch back
  to Load analysis at that tab.
- `8` opens Metrics and `9` opens Events, from either panel.
- The key bar adds `m telemetry`; `8` and `9` appear only in `?`.
- As in every option: `↑↓`/`j k` move between widgets in reading order
  or between events, `←→` stay the chart cursor, `enter` opens a widget
  full size or moves the cursor to an event. In Telemetry, `esc` leaves
  a full-size widget, then hides the chart cursor, then goes back to
  Load analysis, where it unwinds as ADR 0018 says; it never clears the
  hidden panel's filter or scope. Load analysis's table keys (`space`,
  `+ -`, `/`, `s S`, `y`, `g G`) do nothing while Telemetry is on
  screen, since they would change a table that can't be seen; `w W`
  still isolate a series of the load chart, which stays on screen.

Every existing key keeps its meaning, so R3 stays non-breaking. B was
rejected because a flat bar of nine tabs is unlike the console's two
levels, takes seven `tab` presses from SQL to Metrics, and may not fit
at 80 columns. C was rejected because `T` sits beside `t` (range), is
slower to press, and breaks cwdi's pattern where a capital letter
reverses its lower case (`S`, `G`, `W`, `B`).

## Consequences
- **Easier:** one key flips between the panels during an incident, and
  the structure matches the console.
- **Harder:** `m` is one more mnemonic, and the key bar gains an item at
  80 columns.
- **Watch:** the key bar's width. It narrows as ADR 0018 says, dropping
  `m` after `space` and `+`.

## Amendments
- 2026-12-29, before Telemetry shipped. Once the grid filled the panel
  with rows (spec T4, amended), ↑↓ stepping one widget at a time read as
  paging sideways. So on Metrics' grid, `↑↓` move the selection a row,
  in its column, and `←→` move it a widget back or on. The chart cursor
  moves there to a new key: `c` shows the cursor on its newest bar or
  hides it, and while it shows, `←→` move it. `c` works on every panel
  with a load chart. Elsewhere `←→` show and move the cursor as they have
  since v0.1.0, since nothing else there moves sideways, so no shipped key
  changes meaning. Where `↑↓` move, the key bar shows `↑↓←→ move` and
  `c cursor`; where they scroll or are off (a full-size widget), it keeps
  `←→ cursor` as before. The cursor's key drops late on narrow bars,
  where `←→ cursor` always did, so on Telemetry `m` goes first.
- 2026-12-29, by ADR 0021's amendment (chosen by the author): `←→`
  never show the chart's cursor, on any panel; only `c` does, and while
  it shows, `←→` move it, except on a tab row, where they move the tabs.
  On Metrics' grid `←→` still move between widgets while the cursor is
  hidden. The key bar shows `c cursor` wherever there's load, and
  `←→ cursor` while the cursor shows; `↑↓←→ move` stays on the grid
  only. `tab` and `shift+tab` no longer switch Metrics and Events: `←→`
  on Telemetry's tab row do, and `8`/`9` still open each. This is
  breaking, and ships in 0.2.0.
