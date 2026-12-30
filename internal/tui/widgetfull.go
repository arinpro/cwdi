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
// before a hover; but where there's no cursor to show (w.Latest), the
// latest point with data stands in for it. A series with a note says
// it instead, and one with no point says no data. The label and note
// may be names AWS gave, so they're sanitised (T18).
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
	switch {
	case w.Cursor >= 0:
		at = w.Cursor
	case !w.Latest:
		return strings.TrimSuffix(head, "  ")
	}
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

// drawFullLines draws w full size in Braille (T6), as the console lays
// out a chart: fullHead, the plot of every series and the time axis,
// then the legend under them, ending at the bottom. The legend's items
// sit side by side, wrapped to width; it takes legendRows of the room,
// and when its lines don't all fit, those with sel's item are shown and
// the last ends saying how many more. sel is the series ↑↓ chose, or -1:
// its line is drawn on top and the others dim.
func (s styles) drawFullLines(w widgetSpec, sel int, note string, width, height int, loc *time.Location) []string {
	lines, _ := s.fullLayout(w, sel, note, width, height, loc)
	return lines
}

// legendPlace is where a series' item sits in the full view's legend:
// its line, counted over every line the items wrap to, shown or not,
// and the cell its mark starts at.
type legendPlace struct{ line, col int }

// fullLayout is drawFullLines, with each series' place in its legend,
// which ↑↓ move between (T6); none under a widget note.
func (s styles) fullLayout(w widgetSpec, sel int, note string, width, height int, loc *time.Location) ([]string, []legendPlace) {
	if width <= 0 || height <= 0 {
		return nil, nil
	}
	out := s.fullHead(w, note, width)
	room := height - len(out) - 2 // the axis's two lines
	if w.Note != "" {
		return widgetBox(append(out, s.noteRows(w.Note, width, max(1, room+2))...), width, height), nil
	}
	legend, places := s.fullLegend(w, sel, width, room, loc)
	n := w.axis()
	rows, gutter := s.plotRows(w.Series, 0, sel, w, n, width, max(1, room-len(legend)), modeBraille, 0)
	out = append(out, rows...)
	out = append(out, s.widgetAxis(w, width, gutter, n, modeBraille, loc)...)
	return widgetBox(append(out, legend...), width, height), places
}

// fullLegend is w's legend in the full view: legendItems wrapped to
// width, in legendRows of room. When they need more lines, they're
// wrapped again leaving room for "  +N", the lines from the one with
// sel's item (or the first) are shown, and the last says how many items
// are hidden. places are the series' items', as legendPlace says.
func (s styles) fullLegend(w widgetSpec, sel, width, room int, loc *time.Location) (out []string, places []legendPlace) {
	items, at := s.legendItems(w, sel, loc)
	lines, lineOf, colOf := wrapItems(items, width)
	// The series' items are the last: the cursor's time may open them.
	place := func() []legendPlace {
		first := len(items) - len(w.Series)
		ps := make([]legendPlace, len(w.Series))
		for k := range ps {
			ps[k] = legendPlace{lineOf[first+k], colOf[first+k]}
		}
		return ps
	}
	shown := legendRows(room, len(lines))
	if shown >= len(lines) {
		return lines, place()
	}
	more := fmt.Sprintf("  +%d", len(items))
	lines, lineOf, colOf = wrapItems(items, max(1, width-lipgloss.Width(more)))
	shown = legendRows(room, len(lines))
	if shown == 0 {
		return nil, nil // no legend: ↑↓ step a series at a time
	}
	first := 0
	if at >= 0 {
		first = max(0, min(lineOf[at]-shown+1, len(lines)-shown))
	}
	hidden := 0
	for _, l := range lineOf {
		if l < first || l >= first+shown {
			hidden++
		}
	}
	out = lines[first : first+shown]
	if hidden > 0 {
		out[shown-1] += s.dim.Render(fmt.Sprintf("  +%d", hidden))
	}
	return out, place()
}

// legendRows is how many of n legend lines the Braille full view draws
// in room lines beside its plot: a third of the room, as the console
// gives its chart the most, but at least 2 while the plot keeps
// minFullPlot rows, and down to 1 while it keeps a row, so the legend
// always shows.
func legendRows(room, n int) int {
	return max(min(n, max(room/3, 2), room-minFullPlot), min(n, 1, room-1), 0)
}

// legendItems are w's legend items and the index of
// sel's (-1 for none). An item is a series' mark and label: in its
// colour, or dim while another is selected, and the selected's label
// bold. With the cursor shown, the items open with its time and each
// carries its value there, as the console's tooltip; where there's no
// cursor to show (w.Latest), the latest value with data. There's no
// minimum or maximum, as the console shows none. A series with a note
// says it, and one with no point says no data; the label and note may
// be names AWS gave, so they're sanitised (T18).
func (s styles) legendItems(w widgetSpec, sel int, loc *time.Location) (items []string, at int) {
	at = -1
	if w.Cursor >= 0 {
		items = append(items, s.dim.Render("at "+w.pointTime(w.Cursor, loc)))
	}
	for k, se := range w.Series {
		label := sanitize.String(se.Label)
		if k == sel {
			label, at = lipgloss.NewStyle().Bold(true).Render(label), len(items)
		}
		var item string
		switch latest := lastPoint(se.Values); {
		case se.Note != "":
			item = s.dim.Render("□") + " " + label + " " + s.dim.Render(sanitize.String(se.Note))
		default:
			mark := s.waits[k%len(s.waits)].Render("■")
			if sel >= 0 && k != sel {
				mark = s.dim.Render("■")
			}
			item = mark + " " + label
			switch {
			case latest < 0:
				item += " " + s.dim.Render("no data")
			case w.Cursor >= 0:
				value := "–" // the cursor is on a missing point
				if w.Cursor < len(se.Values) && !math.IsNaN(se.Values[w.Cursor]) {
					value = formatUnit(se.Values[w.Cursor], w.Unit)
				}
				item += " " + value
			case w.Latest:
				item += " " + formatUnit(se.Values[latest], w.Unit)
			}
		}
		items = append(items, item)
	}
	return items, at
}

// lastPoint is the index of values' last point with data, or -1.
func lastPoint(values []float64) int {
	for i := len(values) - 1; i >= 0; i-- {
		if !math.IsNaN(values[i]) {
			return i
		}
	}
	return -1
}

// wrapItems lays items out on lines of width, two spaces apart, as many
// to a line as fit, an item wider than a line cut to it, and says which
// line each went on and the cell it starts at.
func wrapItems(items []string, width int) (lines []string, lineOf, colOf []int) {
	lineOf, colOf = make([]int, len(items)), make([]int, len(items))
	for i, item := range items {
		item = truncate(item, width)
		switch n := len(lines); {
		case n > 0 && lipgloss.Width(lines[n-1])+2+lipgloss.Width(item) <= width:
			colOf[i] = lipgloss.Width(lines[n-1]) + 2
			lines[n-1] += "  " + item
		default:
			lines = append(lines, item)
		}
		lineOf[i] = len(lines) - 1
	}
	return lines, lineOf, colOf
}

// lineMove is the series a line up (by -1) or down (1) from sel in the
// legend at places: the one on that line whose item starts nearest
// sel's, the first if two are as near; sel itself when there's no such
// line, and with none chosen, ↓ the first (T6).
func lineMove(places []legendPlace, sel, by int) int {
	if sel < 0 || sel >= len(places) {
		if by > 0 && len(places) > 0 {
			return 0
		}
		return sel
	}
	to, best := sel, -1
	for k, p := range places {
		if p.line != places[sel].line+by {
			continue
		}
		if d := abs(p.col - places[sel].col); best < 0 || d < best {
			to, best = k, d
		}
	}
	return to
}

func abs(n int) int { return max(n, -n) }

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
	if width <= 0 || height <= 0 {
		return nil, 0
	}
	out := s.fullHead(w, note, width)
	room := height - len(out) - 2 // the axis's two lines
	if w.Note != "" {
		// Every series is the note's: none is hidden to scroll to.
		return widgetBox(append(out, s.noteRows(w.Note, width, max(1, room+2))...), width, height), len(w.Series)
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
				if _, g := s.plotRows(w.Series[k:k+1], k, -1, w, n, width, band-1, modeBlocks, gutter); g > gutter {
					gutter, grew = g, true
				}
			}
		}
		for k := top; k < top+fit; k++ {
			out = append(out, s.seriesStat(w, k, loc))
			rows, _ := s.plotRows(w.Series[k:k+1], k, -1, w, n, width, band-1, modeBlocks, gutter)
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
	return widgetBox(out, width, height), fit
}
