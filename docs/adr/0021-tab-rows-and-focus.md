# 0021. Tab rows and focus

- Status: Accepted
- Date: 2026-12-29
- Amended: 2027-01-01, by the owner: the load chart's legend is a focus above the top row, where `←→` choose a wait (see Amendments)
- Amended: 2026-12-31, by the owner: from a tab row, keys and clicks that act on the selected row first only show it
- Amended: 2026-12-30, before merge, after trying it: the focused row's open tab is not underlined, as the underline looked out of place; the `›` marks focus without colour (chosen by the author)
- Deciders: @arinpro
- Spec: [cwdi R3, telemetry](../specs/cwdi-r3-telemetry.md), T1, T27, T29, T30
- Amends: [ADR 0020](0020-telemetry-keys.md) (how the panels are switched and shown)
- Amended: 2026-12-29, before merge, after review: a row key pressed on a tab row returns focus to the rows and acts, instead of doing nothing, so no shipped key sequence changes (chosen by the author)
- Amended: 2026-12-29, before merge: the tab rows work as the console's, and `tab` is removed; breaking, so the next release is 0.2.0 (chosen by the author; see Amendments)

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
has focus, `↓` moves down a level, `enter` and `esc` return to the rows,
and keys that act on rows return focus to the rows, then act. `m` is removed; `1`–`9` stay as direct jumps.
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
<!-- Drafted with Claude; chosen by the author from presented options. -->
Option A.

- A row above the panel shows the top level: Load analysis and
  Telemetry, the open one as a pill.
- `↑`/`↓` (and `k`/`j`, bound with them) move focus between the
  panel's rows, its sub-tab row and the top row. `↑` on the first row
  of a table, the widget grid or the event list moves up a level.
- `tab`/`shift+tab` cycle the tabs of the focused row. With focus on the
  rows, they cycle the sub-tabs, as before.
- The focused row's open tab is drawn bright, with a `›` before it. The other row's open tab is grey~~, and the table's `›` dims~~. *(Amended 2026-12-31, by the owner after trying it:)* while a tab row has focus, the table and the event list draw no selection at all; `↓` shows it again on the same row.
- While a tab row has focus, `↓` moves focus down one level and `esc`
  returns it to the rows. Keys that act on rows (~~scope, expand,~~ filter,
  sort, copy, first and last row~~, `enter` to open~~) first return focus to
  the rows, then act, so a shipped key pressed after an overshooting `↑`
  still does what it did; only `esc` takes one press more. *(Amended
  2026-12-31, by the owner, once the selection was no longer drawn
  there:)* `enter` and `+`/`-`, which act on the selected row, only
  return focus to the rows and show it; the next press acts. So does a
  click on a row, widget or event, and the wheel's first tick: nothing
  acts on a row the screen doesn't show as chosen. Every other
  key works as on the rows. The R3 spec's T29 lists each
  key. With focus on the rows, `esc` unwinds as ADR 0020 and ADR 0018
  say.
- The key bar follows the focus and names where `tab` goes
  (`tab Telemetry`).
- `m` is removed. It never shipped, so removing it isn't breaking.
  `1`–`9` stay as direct jumps, and pressing one moves the focus to the
  rows.
- The cursor, scope, filter and slice keys don't change.

B was rejected because it only shows a mnemonic. C was rejected because
SQL to Metrics takes seven presses. D was rejected because it breaks
`tab`, which has cycled the sub-tabs since R2.

## Consequences
- **Easier:** both levels are visible, as in the console. Telemetry can
  be found without knowing a key, and a third top-level tab (R5) fits
  the same model.
- **Harder:** focus is new state that every panel draws and tests, at
  80×24 too. The table loses a line.
- **Watch:** users switching the top level by surprise after pressing
  `↑` too far, which would mean the focus mark isn't clear enough. Also
  watch the key bar's width at 80 columns.

## Amendments
- 2026-12-29, before merge, chosen by the author: the tab rows work as
  the console's. Trying the build next to the console, opening an
  instance there highlights the Top SQL tab and the arrow keys move
  along the tabs, while in cwdi `←→` showed the chart's cursor wherever
  they had nothing else to move, so they couldn't move along a tab row.
  - A view opens with focus on the open panel's tab row, its Top SQL tab
    highlighted; with Performance Insights off, Load analysis has no tab
    row, so focus starts on the top row. A range change leaves focus
    where it is.
  - On a focused tab row, `←→` (`h l`) open the previous or next tab and
    stop at the row's ends; on the top row they switch the panels.
  - `tab` and `shift+tab` are removed: `←→` cover what they did.
  - `←→` never show the chart's cursor; `c` does (ADR 0020, amended),
    and while it shows, `←→` move it on the rows or in a full-size
    widget. On a tab row they always move the tabs: focus decides.
  - `esc` on a tab row unwinds as on the rows: hide the cursor, clear
    the filter, clear the scope, leave Telemetry, back to the list. Now
    that a view opens on a tab row, this keeps shipped `esc` sequences
    unchanged.
  - The tabs take the console's names: `Top SQL` to `Top databases`,
    and `DB Load Analysis` and `Database Telemetry` on the top row.
    Messages and the breadcrumb keep the short names.
  - `1`–`9` stay, shown only in `?` help, as shortcuts from anywhere in
    the view.

  This is breaking. `tab` no longer changes tabs, `←→` no longer show
  the cursor, and the first `↓` in a view enters its rows instead of
  selecting the second row. COMPATIBILITY.md makes that a minor bump
  in 0.x, so the next release is 0.2.0, with these in its notes. The
  key bar keeps `c cursor` at 80 columns, since `←→` no longer say how
  to show the cursor.
- 2026-12-30, before release, chosen by the author after trying it: a
  click on the load chart moves focus to the rows. It showed the cursor
  but left focus on a tab row, so the next `→` stepped the tabs instead
  of moving the cursor the click had just put there. `c` showing the
  cursor from a tab row does the same; `c` hiding it leaves focus. And
  while the cursor shows, `←→` move it from a tab row too, returning
  focus to the rows as other row keys do; hidden, they move the tabs.
  This reverses "focus decides" above: a shown cursor decides.
  The breadcrumb no longer names the tab (or its row): the tab rows do.
- 2027-01-01, by the owner: the load chart's legend takes focus, as a
  level above the top row, as the console's legend is hovered to pick
  a series.
  - `↑` on the top row moves focus to the legend while the chart draws
    one (load to draw); with none (Performance Insights off, load not
    fetched yet, failed or empty) it does nothing, as before. `↓` on
    the legend returns to the top row, ending its hover (below); `↑`
    there does nothing.
  - As a tab row's focus highlights a tab, the legend's highlights a
    series, shown alone: arriving there chooses the first, as `w`
    would, unless `w`/`W` already chose one. `←→` choose the previous
    or next, stopping at the ends as a tab row's do, so one is always
    highlighted. They do so even while the cursor shows: here focus
    decides, as the `›` is on the legend, not the chart. The cursor
    stays where it is. `esc` there shows every series again and
    returns focus to the top row.
  - The highlight is a hover, as the console's legend's: `↓` off the
    legend shows what showed before `↑` (every series, or the one
    `w`/`W` chose, if the slice still has it). `enter` keeps the
    highlighted series, shown alone, and moves focus to the rows, as a
    click on its name keeps it.
  - The `›` takes the chart box's left edge on the legend line, so the
    legend keeps its width; the chosen series is drawn in the focus
    pill. The key bar shows `←→ waits` and `↓ tabs` (by the slice:
    `users`, and so on), and `↑ waits` on the top row.
  - If the legend goes (a refresh fails or comes back empty), its keys
    act as the top row's until it's drawn again. Other keys act as on
    a tab row: a key that acts on the rows (`/`, `s`, `c`, a number, a
    click) moves focus there and, as `enter`, keeps the highlighted
    series; only `↓` ends the hover. The legend has focus only while it
    highlights a series: whatever shows them all again (`esc`, `w`/`W`
    past the end, `b`, a click on the highlighted name, a refresh
    without it) hands focus to the top row. It works the same with
    Telemetry open, as the load chart is above both panels. A digest's
    detail chart takes no focus.
