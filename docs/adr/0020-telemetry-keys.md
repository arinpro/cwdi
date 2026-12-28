# 0020. Telemetry keys

- Status: Proposed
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

## Consequences
