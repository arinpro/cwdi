package tui

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/tui/chart"
	"github.com/arinpro/cwdi/internal/tui/sanitize"
)

// chartMode is how Telemetry's widgets are drawn (R3 spec T7).
type chartMode int

const (
	// modeBraille draws lines in Braille dots, the default.
	modeBraille chartMode = iota
	// modeBlocks draws bars in block characters, for fonts without
	// Braille.
	modeBlocks
)

// widgetSeries is one line of a widget: its legend label and its values
// on the widget's time axis, NaN where a point is missing.
type widgetSeries struct {
	Label  string
	Values []float64
	// Note says why the series has no values, such as a missing
	// permission (R3 spec T16): a line under the widget's title says it,
	// and the legend marks the series hollow.
	Note string
}

// widgetSpec is what a widget draws: one of the engine table's widgets
// with its data for the window from Start to End.
type widgetSpec struct {
	Title string
	// CloudWatch marks a widget with any series from CloudWatch, which
	// bills per metric (T4).
	CloudWatch bool
	Unit       aws.Unit
	Series     []widgetSeries
	Start, End time.Time
	// Points is the window's number of periods, from Start: a series
	// with fewer values is missing its last points, as CloudWatch's often
	// are. 0 means the longest series' length.
	Points int
	// Cursor is the point the load chart's cursor is on, or -1 (T5).
	Cursor int
	// Latest says there's no load chart to put a cursor on, so with the
	// cursor hidden the full view's stat lines read each series' latest
	// point rather than naming it alone (T6).
	Latest bool
	// Selected draws the title in the accent: the grid's selection (T4).
	Selected bool
	// Note, when set, is drawn centred in the plot in place of the
	// series, which have nothing to draw: why the widget is empty (T8,
	// T9, T17, T20, T21), with no line for the series' own notes, which
	// would repeat it.
	Note string
}

// widgetChrome is a widget's lines besides its plot: the title, the
// axis's ticks and times, and the legend.
const widgetChrome = 4

// drawWidget draws w in height lines of at most width cells (T4, T5,
// T7): its title, with a cw mark when any series is from CloudWatch and
// cut with … to fit; the plot, labelled at its top, middle and bottom in
// w's unit; the time axis; and the legend, a colour per series. Braille
// draws every series as a line, and a cell they share takes the later
// one's colour; blocks draws the first series' bars, the legend saying
// 1 of N. The cursor's point is tinted: one column in Braille, its bar
// in blocks. Titles and labels are sanitised here, as they may carry
// names AWS gave.
func (s styles) drawWidget(w widgetSpec, width, height int, mode chartMode, loc *time.Location) []string {
	if width <= 0 || height <= 0 {
		return nil
	}
	series := w.Series
	if mode == modeBlocks && len(series) > 1 {
		series = series[:1]
	}
	n := w.axis()
	h := max(1, height-widgetChrome)
	out := []string{s.widgetTitle(w, width)}
	var rows []string
	gutter := 0
	if w.Note != "" {
		rows = s.noteRows(w.Note, width, h)
	} else {
		// Series that can't draw say why on a line of their own, so the
		// legend keeps the names of those that do (T16, T17).
		if notes := w.seriesNotes(); notes != "" && h > 1 {
			out = append(out, s.dim.Render(truncate(notes, width)))
			h--
		}
		rows, gutter = s.plotRows(series, 0, -1, w, n, width, h, mode, 0)
	}
	out = append(out, rows...)
	out = append(out, s.widgetAxis(w, width, gutter, n, mode, loc)...)
	out = append(out, s.widgetLegend(w, width, mode))
	return widgetBox(out, width, height)
}

// seriesNotes are w's series' notes, each once, in series order and
// sanitised: what the line under the title says.
func (w widgetSpec) seriesNotes() string {
	var notes []string
	for _, se := range w.Series {
		if n := sanitize.String(se.Note); n != "" && !slices.Contains(notes, n) {
			notes = append(notes, n)
		}
	}
	return strings.Join(notes, " · ")
}

// noteRows are h blank plot rows with note, sanitised, dimmed and cut to
// width, centred on the middle one: no y labels, as there is no scale.
func (s styles) noteRows(note string, width, h int) []string {
	rows := make([]string, h)
	text := truncate(sanitize.String(note), width)
	lead := (width - lipgloss.Width(text)) / 2
	rows[(h-1)/2] = strings.Repeat(" ", lead) + s.dim.Render(text)
	return rows
}

// axis is the number of points on w's time axis: its window's, or its
// longest series' when that's longer or the window's isn't known.
func (w widgetSpec) axis() int {
	n := w.Points
	for _, se := range w.Series {
		n = max(n, len(se.Values))
	}
	return n
}

// plotRows draws series on a time axis of n points as h rows in width,
// each led by its y label (or blanks) in a gutter of the returned width,
// at least least, and a space. Series k takes the palette's colour
// first+k, so a band of the full view keeps its heading's. With sel a
// series of them (-1 for none), it's drawn last, so it owns every cell
// it shares, and the rest dim: the console's hover over a legend item
// (R3 spec T6). The labels' width depends on the scale, which in blocks depends
// on the plot's width, so the plot is drawn again with a wider gutter
// until its labels fit. The gutter only grows, so this ends, and the
// labels are at most a few characters wide (formatUnit).
func (s styles) plotRows(series []widgetSeries, first, sel int, w widgetSpec, n, width, h int, mode chartMode, least int) (rows []string, gutter int) {
	if sel < 0 || sel >= len(series) {
		sel = -1
	}
	// order[i] is the series drawn i-th: the selected one last.
	order := make([]int, 0, len(series))
	for k := range series {
		if k != sel {
			order = append(order, k)
		}
	}
	if sel >= 0 {
		order = append(order, sel)
	}
	cs := make([]chart.Series, len(series))
	for i, k := range order {
		se := series[k]
		// Padded with missing points to the axis, so a short series ends
		// where its data does rather than being stretched across.
		values := append(make([]float64, 0, n), se.Values...)
		for len(values) < n {
			values = append(values, math.NaN())
		}
		cs[i] = chart.Series{Label: se.Label, Values: values}
	}
	var (
		lines         []string
		owners        [][]int
		top, mid, bot string
		midRow        int
		tlo, thi      = -1, -1
	)
	gutter = least
	for {
		pw := max(1, width-gutter-1)
		tlo, thi = -1, -1
		var lo, hi float64
		if mode == modeBraille {
			lines, owners, lo, hi = chart.Lines(chart.LineSpec{Width: pw, Height: h, Series: cs})
			midRow = (h - 1) / 2
			if c := chart.LayLine(n, pw).Col(w.Cursor); c >= 0 {
				tlo, thi = c, c+1
			}
		} else {
			spec := chart.Spec{Width: pw, Height: h, Series: cs}
			if chart.Scale(spec) == 0 {
				// All zero: a scale of 0 to 1, as Braille's, so the labels
				// say zero rather than nothing.
				spec.Min = 1
			}
			lines, owners = chart.Plot(spec)
			hi = chart.Scale(spec)
			midRow = chart.Row(hi/2, hi, h)
			if w.Cursor >= 0 && w.Cursor < n {
				l := chart.Lay(n, pw)
				tlo, thi = l.Cols(l.BarOf(w.Cursor))
			}
		}
		top, mid, bot = formatUnit(hi, w.Unit), formatUnit(lo/2+hi/2, w.Unit), formatUnit(lo, w.Unit)
		g := max(len(top), len(mid), len(bot)) // the labels are ASCII
		if g <= gutter || gutter >= width {
			break
		}
		gutter = g
	}
	// Styles by owner, which is the drawing order.
	styles := make([]lipgloss.Style, len(series))
	for i, k := range order {
		styles[i] = s.waits[(first+k)%len(s.waits)]
		if sel >= 0 && k != sel {
			styles[i] = s.dim
		}
	}
	for _, r := range []int{0, midRow, len(lines) - 1} {
		lines[r] = gridLine(lines[r], owners[r])
	}
	rows = make([]string, len(lines))
	for r, l := range lines {
		label := ""
		switch r {
		case 0:
			label = top
		case len(lines) - 1:
			label = bot
		case midRow:
			label = mid
		}
		rows[r] = s.dim.Render(fmt.Sprintf("%*s ", gutter, label)) + s.colourCells(l, owners[r], styles, tlo, thi)
	}
	return rows, gutter
}

// widgetTitle is w's title cut to width, with its cw mark kept.
func (s styles) widgetTitle(w widgetSpec, width int) string {
	title := sanitize.String(w.Title)
	style := lipgloss.NewStyle()
	if w.Selected {
		style = s.accent
	}
	const mark = " cw"
	if !w.CloudWatch || width <= len(mark) {
		return style.Render(truncate(title, width))
	}
	return style.Render(truncate(title, width-len(mark))) + s.dim.Render(mark)
}

// widgetAxis is the time axis under a plot of n points whose gutter is
// gutter wide. As on the load chart, it runs from the first point's time
// to the last's, each point's being Start plus its periods, so a point
// sits under its own time: the last point is at the plot's right edge in
// Braille, and at the last bar in blocks, the line continuing past it.
// One point is labelled with its time alone; none spans the window.
func (s styles) widgetAxis(w widgetSpec, width, gutter, n int, mode chartMode, loc *time.Location) []string {
	pw := max(1, width-gutter-1)
	layout := timeLayout(w.Start, w.End, loc)
	// The period first: the window times a point's index would overflow
	// past about 178 days.
	period := w.End.Sub(w.Start) / time.Duration(max(n, 1))
	at := func(p int) time.Time { return w.Start.Add(period * time.Duration(p)) }
	var ticks, times string
	switch {
	case n == 0:
		ticks, times = xAxis(w.Start, w.End, pw, loc, layout)
	case n == 1:
		// One point: its time alone, or it would read as the window's.
		lw := min(pw, len(layout))
		ticks, times = xAxis(at(0), at(0), lw, loc, layout)
		ticks, times = ticks+strings.Repeat("─", pw-lw), times+strings.Repeat(" ", pw-lw)
	case mode == modeBraille:
		ticks, times = xAxis(at(0), at(n-1), pw, loc, layout)
	default:
		l := chart.Lay(n, pw)
		last := l.Count() - 1
		end, _ := l.Cols(last)
		first, _ := l.Points(last)
		ticks, times = xAxis(at(0), at(first), end+1, loc, layout)
		ticks, times = ticks+strings.Repeat("─", pw-end-1), times+strings.Repeat(" ", pw-end-1)
	}
	pad := strings.Repeat(" ", gutter+1)
	return []string{s.dim.Render(pad + ticks), s.dim.Render(pad + times)}
}

// widgetLegend names the series drawn in their colours, narrowed to fit
// as the load chart's legend is, except that when not even the first
// name fits beside the count it is cut with … rather than dropped (T4);
// in blocks, the first with 1 of N.
func (s styles) widgetLegend(w widgetSpec, width int, mode chartMode) string {
	labels := make([]string, len(w.Series))
	for k, se := range w.Series {
		labels[k] = sanitize.String(se.Label)
	}
	if mode == modeBlocks && len(labels) > 0 {
		l := s.waits[0].Render("■") + " " + labels[0]
		if len(labels) > 1 {
			l += s.dim.Render(fmt.Sprintf("  1 of %d", len(labels)))
		}
		return truncate(l, width)
	}
	draw := func(names []string, keep []int, dropped int) string {
		items := make([]string, 0, len(keep)+1)
		for _, k := range keep {
			mark := s.waits[k%len(s.waits)].Render("■")
			if w.Series[k].Note != "" {
				mark = s.dim.Render("□") // drawn nowhere: its note says why
			}
			items = append(items, mark+" "+names[k])
		}
		if dropped > 0 {
			items = append(items, s.dim.Render(fmt.Sprintf("+%d", dropped)))
		}
		return strings.Join(items, "  ")
	}
	shown := make([]int, len(labels))
	for k := range shown {
		shown[k] = k
	}
	if width <= 0 || len(labels) == 0 || lipgloss.Width(draw(labels, []int{0}, len(labels)-1)) <= width {
		return narrow(labels, shown, "", draw, width, false)
	}
	// Not even the first name fits beside the count, where narrow would
	// drop every name for a bare "+N": cut it to make room, so the
	// legend still names a series (T4).
	more := 0
	if len(labels) > 1 {
		more = lipgloss.Width(fmt.Sprintf("  +%d", len(labels)-1))
	}
	cut := slices.Clone(labels)
	cut[0] = truncate(cut[0], width-2-more) // its mark and a space
	return truncate(draw(cut, []int{0}, len(labels)-1), width)
}

// widgetBox is lines made exactly height long, each cut to width.
func widgetBox(lines []string, width, height int) []string {
	out := make([]string, height)
	for i := range out {
		if i < len(lines) {
			out[i] = truncate(lines[i], width)
		}
	}
	return out
}

// byteUnits are the byte prefixes, each 1024 of the one before.
var byteUnits = []string{"B", "KB", "MB", "GB", "TB", "PB"}

// formatUnit is v as a y label in u: up to 3 significant digits (2
// below 1), bytes in base 1024 and counts in base 1000 with a prefix
// once they reach 1,000.
func formatUnit(v float64, u aws.Unit) string {
	switch u {
	case aws.UnitPercent:
		return number(v) + "%"
	case aws.UnitBytes:
		return scaled(v, 1024, byteUnits)
	case aws.UnitBytesPerSecond:
		return scaled(v, 1024, byteUnits) + "/s"
	case aws.UnitMilliseconds:
		return number(v) + "ms"
	case aws.UnitSeconds:
		return number(v) + "s"
	case aws.UnitPerSecond, aws.UnitPerMinute, aws.UnitCount:
		// Plain numbers, as is a unit cwdi doesn't know: below.
	}
	return scaled(v, 1000, []string{"", "k", "M", "G", "T"})
}

// scaled is v divided by base until under 1,000 or out of prefixes.
func scaled(v, base float64, units []string) string {
	i := 0
	for i < len(units)-1 && math.Abs(v) >= 1000 {
		v /= base
		i++
	}
	return number(v) + units[i]
}

// number is v with up to 3 significant digits, 2 below 1, and in
// exponent form when it's too large or small to write out.
func number(v float64) string {
	a := math.Abs(v)
	switch {
	case a == 0 || math.IsNaN(v):
		return "0"
	case a >= 1e15 || a < 1e-4:
		return strconv.FormatFloat(v, 'g', 2, 64)
	case a >= 100:
		return strconv.FormatFloat(v, 'f', 0, 64)
	}
	digits := 3
	if a < 1 {
		digits = 2
	}
	decimals := max(0, digits-1-int(math.Floor(math.Log10(a))))
	s := strconv.FormatFloat(v, 'f', decimals, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}

// gridLine draws a grid line in a plot row at a y label, as the
// console's charts do (R3 spec T5): each blank cell becomes ─, owned by
// chart.Grid, and a cell with data keeps it, so the data draws over the
// line. A gap is blank, so the line runs across it, as on the console.
func gridLine(line string, owners []int) string {
	cells := []rune(line)
	for x, c := range cells {
		if c == ' ' {
			cells[x], owners[x] = '─', chart.Grid
		}
	}
	return string(cells)
}
