package tui

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/arinpro/cwdi/internal/timerange"
	"github.com/arinpro/cwdi/internal/tui/chart"
)

// chartGeom is the load chart's layout at the terminal's width: what
// loadPanel draws, and what the cursor's keys, a click on the chart and
// the time axis map through, so they can't disagree about which bar is
// which.
type chartGeom struct {
	spec chart.Spec
	// labels name spec's bands; all names every band of the load, which
	// the legend lists even when one wait is shown alone.
	labels, all []string
	// gutter is the y-axis labels' width; the plot starts one cell after.
	gutter         int
	scale          float64
	top, mid, zero string
	// start and end are the first and last points' instants, or the
	// range's with fewer than two points: what the readout's time layout
	// is chosen for.
	start, end time.Time
	// layout is how Plot lays the points out as bars.
	layout           chart.Layout
	firstAt          []time.Time
	totalAtEachPoint []float64 // NaN where Total is missing
}

// chartGeometry lays the chart out for the current width. The y-axis's
// labels take a gutter as wide as the widest, which depends on the
// scale, which depends on the chart's width. It starts at the zero
// label's width and only grows, bounded by the widest label, so this
// ends, and the labels are those of the width drawn.
func (m *Model) chartGeometry() chartGeom {
	v := &m.view
	series, labels := seriesOf(v)
	// All-zero or tiny load keeps a readable scale: the vCPU count, else
	// one session (FB8).
	g := chartGeom{spec: chart.Spec{Series: series, Line: float64(v.vcpus), Min: 1}, labels: labels, all: labels, gutter: len("0.00")}
	if k := slices.Index(labels, v.only); v.only != "" && k >= 0 {
		// One wait alone is on its own scale, as in the console: no vCPU
		// line, and a floor of a hundredth so an idle wait keeps an axis.
		g.spec = chart.Spec{Series: series[k : k+1], Min: 0.01}
		g.labels = labels[k : k+1]
	}
	w := m.inner()
	for {
		g.spec.Width = max(1, w-g.gutter-1)
		g.scale = chart.Scale(g.spec)
		g.top, g.mid, g.zero = yLabels(g.scale)
		if lw := max(len(g.top), len(g.mid)); lw > g.gutter {
			g.gutter = lw
			continue
		}
		break
	}
	total := v.load.data.Total
	g.firstAt = make([]time.Time, len(total))
	g.totalAtEachPoint = make([]float64, len(total))
	for i, p := range total {
		g.firstAt[i] = p.Time
		g.totalAtEachPoint[i] = math.NaN()
		if !p.Missing {
			g.totalAtEachPoint[i] = p.Value
		}
	}
	g.start, g.end = v.loadBounds.Start, v.loadBounds.End
	if len(total) > 1 {
		g.start, g.end = total[0].Time, total[len(total)-1].Time
	}
	g.layout = chart.Lay(chart.Points(g.spec), g.spec.Width)
	return g
}

// bar is the bar holding instant t: the one averaging the last point at
// or before it. An instant outside the chart takes the nearer end's bar.
func (g chartGeom) bar(t time.Time) int {
	p, _ := slices.BinarySearchFunc(g.firstAt, t, func(at, t time.Time) int { return at.Compare(t) })
	if p == len(g.firstAt) || !g.firstAt[p].Equal(t) {
		p-- // the point before t
	}
	return g.layout.BarOf(p)
}

// barTime is bar k's instant: its first point's, which the cursor keeps.
func (g chartGeom) barTime(k int) time.Time {
	lo, _ := g.layout.Points(k)
	if lo >= len(g.firstAt) {
		return time.Time{}
	}
	return g.firstAt[lo]
}

// reading is what the cursor's bar holds: its first point's instant,
// each band's average over the bar's points as Plot drew it (NaN for
// none), and the total's; gap says no band has a value there.
type reading struct {
	at     time.Time
	values []float64
	total  float64
	gap    bool
}

// read reads bar k through the layout Plot averaged by, so the readout
// is what the bar shows.
func (g chartGeom) read(k int) reading {
	lo, hi := g.layout.Points(k)
	r := reading{values: make([]float64, len(g.spec.Series)), gap: true}
	if lo < len(g.firstAt) {
		r.at = g.firstAt[lo]
	}
	avg := func(vals []float64) float64 {
		sum, n := 0.0, 0
		for _, v := range vals[min(lo, len(vals)):min(hi, len(vals))] {
			if !math.IsNaN(v) && !math.IsInf(v, 0) {
				sum += max(v, 0)
				n++
			}
		}
		if n == 0 {
			return math.NaN()
		}
		return sum / float64(n)
	}
	for k, s := range g.spec.Series {
		r.values[k] = avg(s.Values)
		r.gap = r.gap && math.IsNaN(r.values[k])
	}
	r.total = avg(g.totalAtEachPoint)
	if math.IsNaN(r.total) && !r.gap {
		// PI missed the total where it has waits' load: theirs is it.
		r.total = 0
		for _, v := range r.values {
			if !math.IsNaN(v) {
				r.total += v
			}
		}
	}
	return r
}

// moveCursor moves the chart's cursor by one bar, or shows it on the
// newest bar (B18). Without load to read, it moves through the full-size
// widget's own points instead, when one is open (R3 spec T6).
func (m *Model) moveCursor(by int) {
	v := &m.view
	if !m.loadDrawn() {
		m.moveWidgetCursor(by)
		return
	}
	g := m.chartGeometry()
	last := g.layout.Count() - 1
	if !v.cursorOn {
		v.cursorOn, v.cursorAt = true, g.barTime(last)
	} else {
		v.cursorAt = g.barTime(min(last, max(0, g.bar(v.cursorAt)+by)))
	}
	m.syncKeys()
}

// loadDrawn reports whether the load chart has points for the cursor to
// stand on; with PI off it never has load.
func (m *Model) loadDrawn() bool {
	v := &m.view
	return v.load.have && anyPoint(v.load.data.Total)
}

// noLoad reports that there's no load chart for the cursor to follow:
// PI is off, or nothing is drawn and no first answer is coming, whether
// the load wasn't asked for, failed or answered with no points. A
// refresh in flight over an answer with no points is still no load. A
// first answer in flight, as after a slice or scope change, isn't, so
// a cursor on the chart waits for it (D21).
func (m *Model) noLoad() bool {
	v := &m.view
	return !v.inst.PIEnabled || (!m.loadDrawn() && (v.load.id == noFetch || v.load.have))
}

// widgetCursor reports whether the chart's cursor walks the open
// full-size widget's own points: no load chart to follow, as with PI
// off or no load in the window, and a widget with a point to show
// (R3 spec T6). Its time stays cursorAt, so the widget maps it as it
// maps a load bar's.
func (m *Model) widgetCursor() bool {
	_, ok := m.widgetCursorSpec()
	return ok
}

// widgetCursorSpec is the open widget when widgetCursor holds.
func (m *Model) widgetCursorSpec() (widgetSpec, bool) {
	v := &m.view
	if m.screen != screenInstance || !v.telemetry || v.onEvents || !v.full || !m.noLoad() {
		return widgetSpec{}, false
	}
	s, ok := m.openSpec()
	return s, ok && newestPoint(s) >= 0 // a widget with a note has none
}

// closeFull closes the full-size widget, by esc, a tab or the top row.
// A cursor that walked its points goes with it: without load nothing
// else can move it (R3 spec T6). One left on while load was in flight
// goes, if that load brings nothing, with dropStrandedCursor.
func (m *Model) closeFull() {
	v := &m.view
	if v.full && m.noLoad() {
		v.cursorOn = false
	}
	v.full = false
}

// dropStrandedCursor hides the chart's cursor when a result has left it
// nothing to stand on: no load, and no full-size widget with a point to
// walk, as when a refresh brings neither, a load call fails, or
// CloudWatch denies the open widget's series.
func (m *Model) dropStrandedCursor() {
	if m.view.cursorOn && m.noLoad() && !m.widgetCursor() {
		m.view.cursorOn = false
	}
}

// openSpec is the widget open full size, as it's drawn.
func (m *Model) openSpec() (widgetSpec, bool) {
	specs := m.widgetSpecs(m.widgets())
	if m.view.widget >= len(specs) {
		return widgetSpec{}, false
	}
	return specs[m.view.widget], true
}

// newestPoint is the last point of s that any series has a value at,
// or -1: where c first shows a widget's cursor, as the stat lines once
// read the latest value.
func newestPoint(s widgetSpec) int {
	at := -1
	for _, se := range s.Series {
		for i := len(se.Values) - 1; i > at; i-- {
			if !math.IsNaN(se.Values[i]) {
				at = i
				break
			}
		}
	}
	return at
}

// moveWidgetCursor is moveCursor without load: it shows the cursor on
// the open widget's newest point with a value, or moves it by points,
// stopping at the axis's ends.
func (m *Model) moveWidgetCursor(by int) {
	s, ok := m.widgetCursorSpec()
	if !ok {
		return
	}
	v := &m.view
	b := pointAxis(v.metrics.bounds)
	step, own := m.widgetStep(s, b)
	at := newestPoint(s)
	if v.cursorOn {
		at = s.Cursor + by*step
	}
	at = max(0, min(s.Points-1, at))
	// On the start of one of the widget's own points, so the time read
	// out is the point's, as the console's.
	t := b.Start.Add(b.Period * time.Duration(at)).Truncate(own)
	if t.Before(b.Start) {
		t = b.Start
	}
	v.cursorOn, v.cursorAt = true, t
	m.syncKeys()
}

// widgetStep is how far ←→ move a widget's cursor without load, in axis
// points: a drawn column's worth, as the load chart's cursor moves a
// bar, in whole points of the widget's own, which may be coarser than
// the axis's (CloudWatch's minute on a seconds axis), so every press
// moves the highlight and reads a new point. own is that period, whose
// boundaries its points start on, as AWS aligns them.
func (m *Model) widgetStep(s widgetSpec, b timerange.Bounds) (step int, own time.Duration) {
	v := &m.view
	own = b.Period
	if s.CloudWatch && v.cw.data.Period > b.Period {
		own = v.cw.data.Period
	}
	per := max(1, int(own/b.Period))
	col := 1
	if v.fullCols > 0 {
		if m.chartMode() == modeBlocks {
			lo, hi := chart.Lay(s.Points, v.fullCols).Points(0) // a bar
			col = hi - lo
		} else {
			col = (s.Points + v.fullCols - 1) / v.fullCols // a cell
		}
	}
	return wholePoints(col, per), own
}

// wholePoints is the least whole number of source points, each per
// axis points, that covers col axis points, col at least 1, so a step
// ← takes back with → once each lands on its point's start.
func wholePoints(col, per int) int {
	return per * ((col + per - 1) / per)
}

// chartClick puts the cursor on the bar under a click at x, y, or the
// nearest one for a click between bars,
// and reports whether the click was on the plot. It reads the screen
// render draws, as click does: a plot line sits between the chart's
// title and its tick line, and starts with the y-axis's label or blanks.
func (m *Model) chartClick(x, y int) bool {
	v := &m.view
	if m.screen != screenInstance || !v.inst.PIEnabled || !v.load.have || !anyPoint(v.load.data.Total) {
		return false
	}
	lines := strings.Split(ansi.Strip(m.render()), "\n")
	title, ticks := -1, -1
	for i, l := range lines {
		switch {
		case title < 0 && strings.Contains(l, "Database load"):
			title = i
		case title >= 0 && strings.Contains(l, "┬"):
			ticks = i
		}
		if ticks >= 0 {
			break
		}
	}
	if title < 0 || ticks < 0 || y <= title || y >= ticks {
		return false
	}
	g := m.chartGeometry()
	// The box's border and padding, the gutter, then a space.
	x0 := 2 + g.gutter + 1
	row := []rune(lines[y])
	if len(row) < x0 {
		return false
	}
	if label := strings.TrimSpace(string(row[2 : 2+g.gutter])); label != "" && label != g.top && label != g.mid && label != g.zero {
		return false // a status line, not the plot
	}
	col := x - x0
	if col < 0 || col >= g.spec.Width {
		return false
	}
	v.cursorOn, v.cursorAt = true, g.barTime(g.layout.Nearest(col))
	m.syncKeys()
	return true
}

// readout is the legend line while the cursor is on (B18): the column's
// instant, then each band with load there and its value, and the total
// when withTotal; with one wait shown alone, it's that wait alone.
// Bands at zero are left out, so those with load fit. It narrows as the
// legend does, to the event names and then by dropping waits from the
// end for a "+n", keeping other and the total.
func (s styles) readout(when string, labels []string, r reading, colours map[string]lipgloss.Style, width int, withTotal, events bool) string {
	head := s.accent.Render(when)
	if r.gap {
		return head + "  " + s.dim.Render("no data")
	}
	var shown []int
	for k, v := range r.values {
		// One wait shown alone reads even at zero, so the line isn't
		// left with a time alone.
		if !math.IsNaN(v) && (v > 0 || len(r.values) == 1) {
			shown = append(shown, k)
		}
	}
	tail := s.dim.Render("total ") + loadText(r.total)
	draw := func(names []string, keep []int, dropped int) string {
		items := []string{head}
		for _, k := range keep {
			items = append(items, colours[labels[k]].Render("■")+" "+names[k]+" "+loadText(r.values[k]))
		}
		if dropped > 0 {
			items = append(items, s.dim.Render(fmt.Sprintf("+%d", dropped)))
		}
		if withTotal {
			items = append(items, tail)
		}
		return strings.Join(items, "  ")
	}
	return narrow(labels, shown, "", draw, width, events)
}

// stepWait shows the next wait alone, in the legend's order with other
// last, then all of them again; by -1 steps back (B19).
func (m *Model) stepWait(by int) {
	v := &m.view
	if !v.load.have || !anyPoint(v.load.data.Total) {
		return
	}
	_, labels := seriesOf(v)
	// All is one more step in the cycle, after the last and before the
	// first: index len(labels).
	k := slices.Index(labels, v.only)
	if v.only == "" || k < 0 {
		k = len(labels)
	}
	k = (k + by + len(labels) + 1) % (len(labels) + 1)
	v.only = ""
	if k < len(labels) {
		v.only = labels[k]
	}
}

// narrow is the longest of draw's forms that fits width, as the legend
// and the readout narrow: every label shown in full, then as event
// names, then dropping waits from the end for a "+n". A last "other"
// and the label pin (the wait shown alone; "" for none) are never
// dropped. shown indexes labels.
func narrow(labels []string, shown []int, pin string, draw func(names []string, keep []int, dropped int) string, width int, events bool) string {
	fits := func(l string) bool { return width <= 0 || lipgloss.Width(l) <= width }
	if l := draw(labels, shown, 0); fits(l) {
		return l
	}
	// Only a wait's name has an event after its last ":"; a host's or a
	// statement's would lose its start.
	names := labels
	if events {
		names = eventNames(labels)
	}
	if l := draw(names, shown, 0); fits(l) {
		return l
	}
	kept := func(k int) bool { return labels[k] == pin || (k == len(labels)-1 && labels[k] == "other") }
	var waits []int
	for _, k := range shown {
		if !kept(k) {
			waits = append(waits, k)
		}
	}
	// The first keep droppable waits, and the kept ones, in shown order.
	pick := func(keep int) []int {
		out := make([]int, 0, len(shown))
		for _, k := range shown {
			if kept(k) || slices.Contains(waits[:keep], k) {
				out = append(out, k)
			}
		}
		return out
	}
	for keep := len(waits) - 1; keep >= 0; keep-- {
		if l := draw(names, pick(keep), len(waits)-keep); fits(l) {
			return l
		}
	}
	return truncate(draw(names, pick(0), len(waits)), width)
}

// readoutLayout is the x-axis's time layout, to the second when the
// chart is drawn per second: ten minutes or less (ADR 0013), where a
// minute spans several columns and the cursor would read the same time
// at each.
func (g chartGeom) readoutLayout(loc *time.Location) string {
	layout := timeLayout(g.start, g.end, loc)
	if len(g.firstAt) > 1 && g.firstAt[1].Sub(g.firstAt[0]) < time.Minute && strings.HasSuffix(layout, "15:04") {
		layout += ":05"
	}
	return layout
}
