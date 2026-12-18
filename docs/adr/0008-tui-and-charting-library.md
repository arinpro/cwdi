# 0008. TUI and charting library

- Status: Accepted
- Date: 2026-12-18
- Deciders: @arinpro
- Amended: 2026-12-18, when building M3: a note that Bubble Tea itself pins a pseudo-version of `ultraviolet`, and that Bubbles' text widgets read the clipboard; the decision is unchanged (chosen by the author)
- Spec: [cwdi R1, load and top SQL](../specs/cwdi-load-and-top-sql.md)

## Context
cwdi is a terminal UI. The standard library has no terminal handling (raw
mode, alternate screen, key decoding, resize), so ADR 0007's dependency
rule allows a library here: it must have a permissive licence (ADR 0003),
be confined to one package (`internal/tui`), and be recorded by this ADR.

What the spec needs from the UI layer:
- **Async without blocking** (AC16, AC17): fetches run off the UI loop, keys
  are handled in under 50 ms while calls are in flight, and leaving a view
  cancels its calls. A test needs to drive the UI with a blocked fake
  client.
- **Widgets:** a filterable table (AC2), a scrollable text pane (AC12), a
  spinner, a help overlay, a small-terminal screen (F10).
- **A chart** (AC6–AC8): stacked load by wait over time, a horizontal vCPU
  line, gaps for missing points (F5), and resampling to the terminal width.
- **Clean exit** (AC18, F15): the terminal is restored on quit, `Ctrl-C` and
  panic.
- **Sanitised output** (AC23): every AWS string passes through our own
  sanitiser before it's drawn, whatever the library.
- **Testability** without a real terminal, so `make check` stays fast and
  runs in CI.
- **OSC 52** (AC14) is written by us or the library; ADR 0011 decides the
  fallback.

State of the candidates on 2026-12-18:

| Library | Licence | Latest release | Notes |
|---|---|---|---|
| Bubble Tea v2 (`charm.land/bubbletea/v2`) | MIT | v2.4.1, 2026-12-16 | Elm-style model/update/view; with Lip Gloss v2.1.1 and Bubbles v2.2.2 |
| ntcharts v2 | MIT | v2.11.0 (tag) | Charts for Bubble Tea v2; depends on a pseudo-versioned `ultraviolet`, `bubblezone` and `golang.org/x/image` |
| tview | MIT | v0.42.0, 2025-08-27 | Widget toolkit on tcell; no charts |
| tcell v3 | Apache-2.0 | v3.6.0, 2026-10-11 | Low-level screen and events; has a simulation screen for tests |
| termdash | Apache-2.0 | v0.22.1, 2026-12-05 | Dashboard widgets with line and bar charts; on tcell v2 and termbox |

## Options considered
### Option A: Bubble Tea v2 + Lip Gloss + Bubbles, charts written by us
The UI is a Bubble Tea model. Fetches are commands that return messages,
and each carries a context we cancel on `Esc`. Bubbles gives the table,
viewport, spinner, help and text input. The stacked chart is our own
package of about 200–300 lines using Unicode block or braille cells.
- **Pros:**
  - `Update` is a pure function of model and message, so AC16 and AC17 are
    plain unit tests without a terminal.
  - Widely used, MIT, released this week.
  - The chart does exactly what the spec needs (stacking, gaps, a vCPU line,
    resampling) and we can test it cell by cell.
- **Cons:**
  - We own the chart code.
  - Three Charm modules plus their `charmbracelet/x` helpers to keep
    updated.
- **Cost to change later:** high for the whole UI, as with any TUI library.
  Low for the chart, which is ours.

### Option B: Bubble Tea v2 stack + ntcharts v2
As A, but the chart comes from ntcharts (time series, streamline and bar
charts).
- **Pros:** less chart code to write; braille charts out of the box.
- **Cons:**
  - A small project (about 800 stars) that pins a pseudo-version of
    `ultraviolet` and pulls in `bubblezone` and `golang.org/x/image`.
  - Stacked areas with gaps and a threshold line may still need custom
    drawing.
- **Cost to change later:** low to medium; the chart sits behind one view.

### Option C: tview on tcell, charts written by us
Widget-based and imperative. Background fetches post updates through
`QueueUpdateDraw`.
- **Pros:** ready widgets (table, text view, forms, pages); mature.
- **Cons:**
  - Concurrency is by convention: touching a widget from the wrong goroutine
    is a data race.
  - Tests need tcell's simulation screen.
  - The last tview release was August 2025.
- **Cost to change later:** high.

### Option D: termdash
Dashboard widgets including line and bar charts, on tcell.
- **Pros:** charts included.
- **Cons:**
  - Built for fixed dashboards, so filterable lists, detail panes and
    navigation between views are awkward.
  - Pulls in both tcell v2 and termbox.
- **Cost to change later:** high.

## Decision
Option A. The UI uses Bubble Tea v2, Lip Gloss v2 and Bubbles v2
(`charm.land/*`, MIT), confined to `internal/tui`. No other package imports
them.

Each AWS fetch is a command that carries its own cancellable context and
returns a message. The model owns every cancel function, so `Esc` and
leaving a view cancel in-flight calls (AC17).

The load chart is our own package, `internal/tui/chart`, which draws
stacked series with gaps and a vCPU line using Unicode cells and resamples
to the width. It depends only on the standard library and has cell-level
golden tests. Every AWS string goes through the sanitiser before it reaches
a Lip Gloss style (AC23).

B was rejected because ntcharts adds a pseudo-versioned dependency and two
more modules for a chart we'd still need to bend to stacking, gaps and a
threshold line. C was rejected because its concurrency is by convention, so
a slip is a data race, and it needs a simulated screen to test. D was
rejected because it's built for fixed dashboards, not lists, filters and
detail panes.

## Consequences
- **Easier:**
  - AC16 and AC17 are unit tests on `Update` with a fake client, with no
    terminal involved.
  - The chart's behaviour is fully ours and fully tested.
- **Harder:**
  - We own about 300 lines of chart code.
  - The Charm modules move fast, and Dependabot will raise frequent bumps.
- **Watch:**
  - The chart package growing past about 500 lines, or R3 needing several
    chart types. If either happens, revisit ntcharts.
  - A Charm major version that breaks `internal/tui` within 6 months of v2.
- **Noted when building M3:**
  - Bubble Tea v2.4.1 and Lip Gloss v2.1.1 themselves require
    `github.com/charmbracelet/ultraviolet` at a pseudo-version, and
    Bubbles requires one of `rivo/uniseg`. So option A carries the same
    kind of pin this ADR counted against ntcharts. B is still rejected:
    ntcharts adds `bubblezone` and `golang.org/x/image` on top, for a
    chart we'd still have to bend. Watch for `ultraviolet` reaching a
    tagged release, and take it when Bubble Tea does.
  - Bubbles' `textinput` and `textarea` read the system clipboard by
    running pbpaste or xclip, which ADR 0011 keeps inside
    `internal/tui/clipboard`, and `list` reaches them through its filter.
    cwdi uses none of them: the list filter is its own small input.
    depguard denies the three by name, and a test in `cmd/cwdi` checks
    the binary's whole dependency graph, which depguard can't see.
