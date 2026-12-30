package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/arinpro/cwdi/internal/tui/sanitize"
)

// minFullPlot is the fewest plot rows the full view keeps in Braille,
// before it shows fewer series' stat lines.
const minFullPlot = 3

// fullHead is a full-size widget's lines above its series (R3 spec T6,
// T22, T23): its title whole, sanitised and wrapped at spaces onto as
// many lines as width needs, with its cw mark; then note, dimmed, when
// there is one, such as why CloudWatch's period is coarser.
func (s styles) fullHead(w widgetSpec, note string, width int) []string {
	style := lipgloss.NewStyle()
	if w.Selected {
		style = s.accent
	}
	text := sanitize.String(w.Title)
	if w.CloudWatch {
		text += " cw"
	}
	lines := strings.Split(ansi.Wrap(text, max(1, width), ""), "\n")
	for i, l := range lines {
		if last := i == len(lines)-1; last && w.CloudWatch {
			// The mark is dimmed, as in the grid's title.
			body, _ := strings.CutSuffix(l, "cw")
			lines[i] = style.Render(body) + s.dim.Render("cw")
			continue
		}
		lines[i] = style.Render(l)
	}
	if note != "" {
		lines = append(lines, s.dim.Render(truncate(sanitize.String(note), width)))
	}
	return lines
}

// seriesStat is series k of w as the full view heads it (T6): its
// colour and label, then, while the cursor shows, its value at the
// cursor's point, at that point's time, and its minimum and maximum
// over the window, in w's unit. With the cursor hidden no point is
// chosen, so the label stands alone, as the console's legend does
// before a hover. A series with a note says it instead, and one with
// no point says no data. The label and note may be names AWS gave, so
// they're sanitised (T18).
func (s styles) seriesStat(w widgetSpec, k int, loc *time.Location) string {
	se := w.Series[k]
	label := sanitize.String(se.Label)
	if se.Note != "" {
		return s.dim.Render("□") + " " + label + "  " + s.dim.Render(sanitize.String(se.Note))
	}
	head := s.waits[k%len(s.waits)].Render("■") + " " + label + "  "
	at, lo, hi := -1, math.Inf(1), math.Inf(-1)
	for i, v := range se.Values {
		if !math.IsNaN(v) {
			at, lo, hi = i, min(lo, v), max(hi, v)
		}
	}
	if at < 0 {
		return head + s.dim.Render("no data")
	}
	if w.Cursor < 0 {
		return strings.TrimSuffix(head, "  ")
	}
	at = w.Cursor
	value := "–" // the cursor is on a missing point
	if at < len(se.Values) && !math.IsNaN(se.Values[at]) {
		value = formatUnit(se.Values[at], w.Unit)
	}
	return head + fmt.Sprintf("at %s %s  min %s  max %s",
		w.pointTime(at, loc), value, formatUnit(lo, w.Unit), formatUnit(hi, w.Unit))
}

// pointTime is the time point p of w's axis starts at, laid out as the
// axis is, with seconds when a period is under a minute, as the load
// chart's readout does.
func (w widgetSpec) pointTime(p int, loc *time.Location) string {
	period := w.End.Sub(w.Start) / time.Duration(max(w.axis(), 1))
	layout := timeLayout(w.Start, w.End, loc)
	if period < time.Minute && strings.HasSuffix(layout, "15:04") {
		layout += ":05"
	}
	return w.Start.Add(period * time.Duration(p)).In(loc).Format(layout)
}

// drawFullLines draws w full size in Braille (T6): fullHead, a stat line
// per series, which is its legend, then the plot of every series and the
// time axis. When the stat lines would leave the plot under minFullPlot
// rows, only those from top that fit are shown, with top clamped so the
// last fits, and a line says how many more ↑↓ reach. Down to one free
// line a stat stays, with the count after it; with one line or none,
// the plot alone is drawn. shown is how many stat lines were drawn, or
// every series when a widget note stands in for them, which the model
// scrolls by, as in blocks.
func (s styles) drawFullLines(w widgetSpec, top int, note string, width, height int, loc *time.Location) (lines []string, shown int) {
	lines, shown, _ = s.fullLines(w, top, note, width, height, loc)
	return lines, shown
}

// fullLines is drawFullLines, with the plot's width in cells, or 0 when
// none is drawn: what ←→ step a widget's own cursor by (T6).
func (s styles) fullLines(w widgetSpec, top int, note string, width, height int, loc *time.Location) (lines []string, shown, cols int) {
	if width <= 0 || height <= 0 {
		return nil, 0, 0
	}
	out := s.fullHead(w, note, width)
	room := height - len(out) - 2 // the axis's two lines
	if w.Note != "" {
		// Every series is the note's: none is hidden to scroll to.
		return widgetBox(append(out, s.noteRows(w.Note, width, max(1, room+2))...), width, height), len(w.Series), 0
	}
	// The lines for stats: what minFullPlot leaves, but at least 2 (a
	// stat and how many more) while the plot keeps a row, so no series
	// is drawn unnamed.
	k := min(len(w.Series), max(room-minFullPlot, min(2, room-1), 0))
	shown = k
	if k < len(w.Series) && k > 1 {
		shown = k - 1 // one line says how many more
	}
	top = max(0, min(top, len(w.Series)-shown))
	for i := top; i < top+shown; i++ {
		out = append(out, s.seriesStat(w, i, loc))
	}
	if more := s.dim.Render(fmt.Sprintf("↑↓ %d more", len(w.Series)-shown)); shown < k {
		out = append(out, more)
	} else if shown < len(w.Series) && shown > 0 {
		out[len(out)-1] += "  " + more // one line: after the stat
	}
	n := w.axis()
	rows, gutter := s.plotRows(w.Series, 0, w, n, width, max(1, room-k), modeBraille, 0)
	out = append(out, rows...)
	out = append(out, s.widgetAxis(w, width, gutter, n, modeBraille, loc)...)
	return widgetBox(out, width, height), shown, plotWidth(width, gutter)
}

// plotWidth is a plot's width in cells beside a gutter, as plotRows
// lays it out.
func plotWidth(width, gutter int) int { return max(1, width-gutter-1) }

// drawFull draws w full size in blocks (T6, T7): fullHead, then each
// series from top under its stat line, in equal bands of bars, and the
// time axis. The bands share one gutter, so every band's bars sit over
// the same times. As many series are drawn as have room for a heading
// and a row of bars; when that's not all of them, a line above the axis
// says how many more ↑↓ reach, so none is left out unseen. top is
// clamped so the last band is the last series; shown is how many were
// drawn, or every series when a widget note stands in for them, which
// the model scrolls by, as the SQL detail keeps its room.
func (s styles) drawFull(w widgetSpec, top int, note string, width, height int, loc *time.Location) (lines []string, shown int) {
	lines, shown, _ = s.fullBlocks(w, top, note, width, height, loc)
	return lines, shown
}

// fullBlocks is drawFull, with the plot's width in cells, or 0 when
// none is drawn, as fullLines.
func (s styles) fullBlocks(w widgetSpec, top int, note string, width, height int, loc *time.Location) (lines []string, shown, cols int) {
	if width <= 0 || height <= 0 {
		return nil, 0, 0
	}
	out := s.fullHead(w, note, width)
	room := height - len(out) - 2 // the axis's two lines
	if w.Note != "" {
		// Every series is the note's: none is hidden to scroll to.
		return widgetBox(append(out, s.noteRows(w.Note, width, max(1, room+2))...), width, height), len(w.Series), 0
	}
	fit := min(len(w.Series), max(0, room/2))
	if fit < len(w.Series) {
		room-- // the line saying how many more
		fit = max(0, room/2)
	}
	top = max(0, min(top, len(w.Series)-fit))
	more := len(w.Series) - fit
	n := w.axis()
	gutter := 0
	if fit > 0 {
		band := room / fit
		// The widest gutter any band needs. A wider gutter narrows every
		// plot, which can change a band's scale and so its labels, so this
		// repeats until no band widens it; it only grows, so it ends.
		for grew := true; grew; {
			grew = false
			for k := top; k < top+fit; k++ {
				if _, g := s.plotRows(w.Series[k:k+1], k, w, n, width, band-1, modeBlocks, gutter); g > gutter {
					gutter, grew = g, true
				}
			}
		}
		for k := top; k < top+fit; k++ {
			out = append(out, s.seriesStat(w, k, loc))
			rows, _ := s.plotRows(w.Series[k:k+1], k, w, n, width, band-1, modeBlocks, gutter)
			out = append(out, rows...)
		}
	}
	axisAt := height - 2
	if more > 0 {
		axisAt--
	}
	for len(out) < axisAt {
		out = append(out, "")
	}
	if more > 0 {
		out = append(out, s.dim.Render(fmt.Sprintf("↑↓ %d more", more)))
	}
	out = append(out, s.widgetAxis(w, width, gutter, n, modeBlocks, loc)...)
	if fit == 0 {
		return widgetBox(out, width, height), fit, 0
	}
	return widgetBox(out, width, height), fit, plotWidth(width, gutter)
}
