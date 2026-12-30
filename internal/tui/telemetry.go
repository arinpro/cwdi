package tui

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/timerange"
)

// Results of Telemetry's three fetches, delivered inside fetchDoneMsg.
// They are independent, so one failing leaves the others drawn (T20).
type (
	cwResult struct {
		metrics aws.Metrics
		err     error
	}
	piResult struct {
		// widgets are the engine table's, their per-volume patterns
		// expanded by the instance's counter list (T9).
		widgets  []aws.Widget
		counters aws.Counters
		// list is the counter list the widgets were expanded by, which
		// says when it was denied or failed (T9).
		list aws.CounterList
		err  error
	}
	evResult struct {
		events aws.Events
		err    error
	}
)

// A widget's or series' notes, saying why it has nothing to draw (R3
// spec T8, T9, T16, T17, T21).
const (
	noDataNote     = "No data in this range"
	listDeniedNote = "needs pi:ListAvailableResourceMetrics"
	cwDeniedNote   = "needs cloudwatch:GetMetricData"
	piOffNote      = "Performance Insights is off"
	rejectedNote   = "not available on this instance"
)

// metricsData is what Telemetry's Metrics draw from: the bounds both
// fetches asked for, so every series sits on the load chart's axis.
type metricsData struct {
	bounds timerange.Bounds
}

// widgetWidth is the narrowest a Metrics widget's box is drawn, and
// widgetInner the narrowest its content gets inside the box's borders
// and padding: test new text in a widget at widgetInner. widgetHeight is
// its lines: the box, the title in its top border, then 6 plot rows, the
// axis's 2 and the legend (T4).
const (
	widgetWidth  = 36
	widgetInner  = widgetWidth - 4
	widgetHeight = widgetChrome + 6 + 1 // the title's line becomes the borders' 2
)

// switchPanel shows Telemetry (on) or Load analysis under the chart
// (T1). Each fetches as T27 says: Telemetry when it has nothing yet or
// a refresh ran while it was hidden, Load analysis's rows (and an
// expanded digest's statements) when one ran while they were hidden.
// Neither clears the other's state: the filter and scope stay.
func (m *Model) switchPanel(on bool) tea.Cmd {
	v := &m.view
	if v.telemetry == on {
		return nil
	}
	v.telemetry, v.full = on, false
	if v.focus == focusSub && !m.hasSub() {
		v.focus = focusTop // PI-off Load analysis has no sub row (T29)
	}
	m.syncKeys()
	if !v.inst.PIEnabled {
		return m.switchPIOff(on)
	}
	if v.rangeErr != nil {
		return nil // the range can't be fetched (R1b B6)
	}
	if on {
		if v.telAsked && !v.telStale {
			return nil
		}
		return m.fetchTelemetry(v.asked)
	}
	if !v.topStale {
		return nil
	}
	v.topStale = false
	return tea.Batch(m.fetchTop(v.asked), m.statementsFor(v.asked))
}

// switchPIOff shows or hides Telemetry on a view with Performance
// Insights off, where it is all there is to fetch (T17): shown, it
// fetches as switchPanel does and starts its own auto-refresh, as the
// view didn't; a newer chain voids an older one. Hidden, its ticks go on
// marking it out of date, as they do with the chart's view.
func (m *Model) switchPIOff(on bool) tea.Cmd {
	v := &m.view
	if !on {
		return nil
	}
	var fetch tea.Cmd
	if !v.telAsked || v.telStale {
		fetch = m.refreshView()
	}
	v.gen++
	return tea.Batch(fetch, m.tick())
}

// fetchTelemetry starts Telemetry's fetches over b (T13): one CloudWatch
// call for every CloudWatch series of the instance's widgets; with
// Performance Insights on, the counter list (cached for the session by
// the AWS layer) and the counters it expands to; and the events of the
// instance and its cluster, PI or not (T17). Fetches in flight are
// cancelled first.
func (m *Model) fetchTelemetry(b timerange.Bounds) tea.Cmd {
	v := &m.view
	m.finish(v.cw.id)
	m.finish(v.pi.id)
	m.finish(v.ev.id)
	v.cw.id, v.pi.id, v.ev.id = noFetch, noFetch, noFetch
	v.telAsked, v.telStale = true, false
	v.metrics = metricsData{bounds: b}
	widgets := aws.WidgetsFor(v.inst.Engine)
	var cmds []tea.Cmd
	if q := cloudWatchMetrics(widgets); len(q) > 0 {
		cw, mq := m.cfg.CloudWatch, aws.MetricsQuery{
			InstanceID: v.inst.ID, Start: b.Start, End: b.End, Period: b.Period, Now: m.cfg.Now(), Metrics: q,
		}
		var cmd tea.Cmd
		v.cw.id, cmd = m.fetch(func(ctx context.Context) tea.Msg {
			r, err := cw.Metrics(ctx, mq)
			return cwResult{metrics: r, err: err}
		})
		cmds = append(cmds, cmd)
	}
	if v.inst.PIEnabled {
		insights, id := m.cfg.Insights, v.inst.ResourceID
		var cmd tea.Cmd
		v.pi.id, cmd = m.fetch(func(ctx context.Context) tea.Msg {
			list := insights.CounterList(ctx, aws.CounterListQuery{ResourceID: id})
			expanded := aws.Expand(widgets, list)
			c, err := insights.Counters(ctx, aws.CountersQuery{ResourceID: id, Start: b.Start, End: b.End, Period: b.Period, Widgets: expanded})
			return piResult{widgets: expanded, counters: c, list: list, err: err}
		})
		cmds = append(cmds, cmd)
	}
	return tea.Batch(append(cmds, m.fetchEvents(b))...)
}

// fetchEvents starts the Events tab's fetch over b: the AWS layer pages
// DescribeEvents for the instance and its cluster, and makes no call for
// a range RDS no longer keeps or a source denied before (T13, T22).
func (m *Model) fetchEvents(b timerange.Bounds) tea.Cmd {
	v := &m.view
	events, q := m.cfg.Events, aws.EventsQuery{
		InstanceID: v.inst.ID, Cluster: v.inst.Cluster, Start: b.Start, End: b.End, Now: m.cfg.Now(),
	}
	var cmd tea.Cmd
	v.ev.id, cmd = m.fetch(func(ctx context.Context) tea.Msg {
		e, err := events.Events(ctx, q)
		return evResult{events: e, err: err}
	})
	return cmd
}

// cloudWatchMetrics are the CloudWatch series of ws, in table order. No
// engine's table names one twice (the AWS layer's tests check), so each
// is asked for once.
func cloudWatchMetrics(ws []aws.Widget) []aws.CWMetric {
	var out []aws.CWMetric
	for _, w := range ws {
		for _, s := range w.Series {
			if s.Source == aws.SourceCloudWatch {
				out = append(out, aws.CWMetric{Name: s.Name, Stat: s.Stat})
			}
		}
	}
	return out
}

// telemetryKey handles a key while Telemetry is on screen, and reports
// whether it did; the rest go on to the view's keys, which act on the
// load chart (T1, ADR 0020). Load analysis's table keys are disabled
// there by syncKeys, so they reach nothing.
func (m *Model) telemetryKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	v := &m.view
	if v.full {
		if m.fullKey(msg) {
			return nil, true
		}
	}
	if v.onEvents && m.eventsKey(msg) {
		return nil, true
	}
	switch {
	case key.Matches(msg, m.keys.Open):
		if len(m.widgets()) > 0 {
			v.full, v.fullTop, v.fullSel = true, 0, -1
			m.syncKeys()
		}
		return nil, true
	case key.Matches(msg, m.keys.Return) && !v.cursorOn:
		// The cursor goes first (the view's Esc); then back to Load
		// analysis, its filter and scope kept.
		return m.switchPanel(false), true
	case key.Matches(msg, m.keys.TabNum):
		return m.backAtTab(aws.Group(msg.Code - '0')), true
	case key.Matches(msg, m.keys.Up):
		v.widget = m.rowMove(-1)
		return nil, true
	case key.Matches(msg, m.keys.Down):
		v.widget = m.rowMove(1)
		return nil, true
	case m.onGrid() && (key.Matches(msg, m.keys.Left) || key.Matches(msg, m.keys.Right)):
		by := 1
		if key.Matches(msg, m.keys.Left) {
			by = -1
		}
		v.widget = max(0, min(v.widget+by, len(m.widgets())-1))
		return nil, true
	}
	return nil, false
}

// onGrid reports whether ←→ move between Metrics' widgets: the grid is
// on screen and the chart's cursor is off, so they'd show it otherwise
// (T4). c turns it on, and then they move it, as elsewhere.
func (m *Model) onGrid() bool {
	v := &m.view
	return v.telemetry && !v.onEvents && !v.full && !v.cursorOn
}

// gridCols is how many widgets sit across the Metrics grid: as many as
// fit at widgetWidth, a space apart, at least one (T4).
func (m *Model) gridCols() int {
	return max(1, (m.inner()+1)/(widgetWidth+1))
}

// rowMove is the widget a row up (by -1) or down (1) from the selected
// one, in its column, so ↑↓ scroll the grid a row at a time (T4). Down
// from a row whose next is too short for the column lands on that row's
// last widget; past the first or last row the selection stays.
func (m *Model) rowMove(by int) int {
	w, n, cols := m.view.widget, len(m.widgets()), m.gridCols()
	switch to := w + by*cols; {
	case to < 0:
		return w
	case to < n:
		return to
	case w/cols < (n-1)/cols:
		return n - 1
	}
	return w
}

// fullKey handles a key while a widget is open full size (T6): esc
// leaves a shown cursor to the view's keys, which hide it, then clears
// a chosen series, then goes back to the grid (T1). In Braille ↑↓ choose a series to draw over the rest, a
// legend line at a time (lineMove), ↓ from none the first, stopping at
// the last line (↑ from the first line, or with none, climbs to the tab
// row first: focusKey, atFirst), and once one
// is chosen ←→ step along the legend too, whose items sit side by side,
// while the cursor is hidden: once shown, they move it; in blocks ↑↓ scroll its bands,
// stopping with the last at the bottom. The rest
// go on to the view's keys; it reports whether it took msg. None makes
// a call.
func (m *Model) fullKey(msg tea.KeyPressMsg) bool {
	v := &m.view
	switch {
	case key.Matches(msg, m.keys.Return) && v.cursorOn:
		return false
	case key.Matches(msg, m.keys.Return) && v.fullSel >= 0:
		v.fullSel = -1
		return true
	case key.Matches(msg, m.keys.Return):
		v.full = false
		m.syncKeys()
		return true
	case m.fullStepping() && (key.Matches(msg, m.keys.Left) || key.Matches(msg, m.keys.Right)):
		by := 1
		if key.Matches(msg, m.keys.Left) {
			by = -1
		}
		v.fullSel = max(0, min(v.fullSel+by, m.fullPick()-1))
		return true
	case key.Matches(msg, m.keys.Up), key.Matches(msg, m.keys.Down):
		by := 1
		if key.Matches(msg, m.keys.Up) {
			by = -1
		}
		switch ws := m.widgets(); {
		case m.chartMode() == modeBraille:
			switch n := m.fullPick(); {
			case n > 0 && len(v.fullPlaces) == n:
				v.fullSel = lineMove(v.fullPlaces, v.fullSel, by)
			case n > 0: // not drawn yet: a line is a series
				v.fullSel = max(0, min(v.fullSel+by, n-1))
			}
		case m.chartMode() == modeBlocks && v.widget < len(ws):
			last := len(ws[v.widget].Series) - max(1, v.fullRoom)
			v.fullTop = max(0, min(v.fullTop+by, last))
		}
		return true
	}
	return false
}

// fullStepping reports whether ←→ step the chosen series: one is
// chosen in the full view, which only Braille's ↑↓ and clicks do, and
// the cursor is hidden, as a shown cursor has ←→ first (T6).
func (m *Model) fullStepping() bool {
	v := &m.view
	return v.telemetry && !v.onEvents && v.full && v.fullSel >= 0 && !v.cursorOn
}

// fullPick is how many series ↑↓ choose from in the Braille full view:
// the open widget's, as its spec has them now (T6).
func (m *Model) fullPick() int {
	specs := m.widgetSpecs(m.widgets())
	if v := m.view; v.widget < len(specs) {
		return pickable(specs[v.widget])
	}
	return 0
}

// pickable is how many of s's series can be chosen: none under a widget
// note, which stands in for every series.
func pickable(s widgetSpec) int {
	if s.Note != "" {
		return 0
	}
	return len(s.Series)
}

// chartMode is how Telemetry's widgets are drawn: --charts (T7).
func (m *Model) chartMode() chartMode {
	if m.cfg.BlockCharts {
		return modeBlocks
	}
	return modeBraille
}

// backAtTab goes back to Load analysis at tab g (T1): D21's tab change
// when g isn't the open tab, else as the top row does. A hidden tab's
// number does nothing (D5).
func (m *Model) backAtTab(g aws.Group) tea.Cmd {
	v := &m.view
	if !slices.Contains(m.offered(), g) {
		return nil
	}
	if g == v.tab {
		return m.switchPanel(false)
	}
	// The tab's own call covers the range, so the rows left behind
	// aren't fetched as well.
	v.telemetry, v.topStale, v.full = false, false, false
	return m.switchTab(g)
}

// widgets are the instance's Metrics widgets: once Performance Insights
// answered, the engine table's with its per-volume patterns expanded;
// until then the table's own (T3, T9).
func (m *Model) widgets() []aws.Widget {
	if m.view.pi.have {
		return m.view.pi.data.widgets
	}
	return aws.WidgetsFor(m.view.inst.Engine)
}

// gridLayout is where Metrics' widgets sit in the Telemetry panel (T4).
type gridLayout struct {
	// cols widgets sit across, each width cells, a space apart.
	cols, width int
	// height is each widget's lines: widgetHeight, unless the body is
	// shorter, when one row of shorter widgets keeps each one's axis and
	// legend.
	height int
	// body is the lines the rows have, under the status lines.
	body int
	// rows is how many rows the widgets take, and top the first shown.
	rows, top int
}

// gridAt lays Metrics out in a panel of n lines whose first notes body
// lines are status: as many widgets across as fit at widgetWidth, at
// least one. Rows fill the body, the last cut off at the border, and the
// selected widget's row is whole, the grid scrolled from the last
// frame's only as far as that takes.
func (m *Model) gridAt(n, notes int) gridLayout {
	inner := m.inner()
	g := gridLayout{cols: m.gridCols()}
	g.width = (inner - (g.cols - 1)) / g.cols
	g.body = max(1, n-2-notes) // the box's borders
	g.height = min(widgetHeight, g.body)
	g.rows = (len(m.widgets()) + g.cols - 1) / g.cols
	g.top = follow(m.view.gridTop, m.view.widget/g.cols, max(1, g.body/g.height), g.rows)
	return g
}

// boxedWidget draws s in a box width by height, as the panels are: its
// title in the top border, the border lit when s is selected. A box too
// short to hold its axis and legend draws the widget bare.
func (m *Model) boxedWidget(s widgetSpec, width, height int) []string {
	const frame = 7 // the top border's cells besides the title
	// Inside its borders a box needs a plot row, the axis and the legend:
	// a shorter one draws the widget bare, which keeps them (T4).
	if height-2 < widgetChrome {
		return m.st.drawWidget(s, width, height, m.chartMode(), m.location())
	}
	// The title's line becomes the borders' two; the box's padding takes
	// a cell each side.
	d := m.st.drawWidget(s, width-4, height-1, m.chartMode(), m.location())
	// The selection's border takes the accent only while focus is on the
	// widgets (T29); its title keeps it, so the selection still shows.
	return m.st.box(width, height, m.st.widgetTitle(s, width-frame), "", d[1:], s.Selected && m.focus() == focusRows)
}

// follow is the first of total items to show in room, scrolled from top
// only as far as it takes to show sel: to it above, or to have it last
// below. A list shorter than before scrolls back as far as it can.
func follow(top, sel, room, total int) int {
	top = min(top, total-room, sel)
	return max(0, top, sel-room+1)
}

// telemetryPanel draws Telemetry's box in n lines: the tab bar as its
// title, then the widgets in rows, scrolled to the selected one.
func (m *Model) telemetryPanel(n int) []string {
	v := &m.view
	ws := m.widgets()
	title := m.telemetryTabs(len(ws))
	if v.onEvents {
		return m.eventsPanel(n, title)
	}
	out := m.telemetryStatus()
	specs := m.widgetSpecs(ws)
	if v.full && v.widget < len(specs) { // Expand keeps the table's count
		s, height := specs[v.widget], n-2-len(out)
		out = append(out, m.fullWidget(s, height)...)
		return m.panelBox(n, title, out)
	}
	notes := len(out)
	g := m.gridAt(n, notes)
	v.gridTop = g.top // where the next frame scrolls from, as fullRoom
	// Rows from the top one until the body's lines run out: the last
	// shows its top lines, cut off at the border (T4).
	for r := g.top; r < g.rows && len(out)-notes < g.body; r++ {
		drawn := make([][]string, 0, g.cols)
		for k := r * g.cols; k < min(len(specs), (r+1)*g.cols); k++ {
			s := specs[k]
			s.Selected = k == v.widget
			drawn = append(drawn, m.boxedWidget(s, g.width, g.height))
		}
		for line := range min(g.height, g.body-(len(out)-notes)) {
			parts := make([]string, len(drawn))
			for c, d := range drawn {
				parts[c] = pad(d[line], g.width)
			}
			out = append(out, strings.Join(parts, " "))
		}
	}
	box := m.panelBox(n, title, out)
	// Counted in lines, not rows, so the thumb moves as the lines do and
	// shows a cut-off row as part of what's in view.
	return m.st.scrollbar(box, notes, g.body, g.top*g.height, g.rows*g.height)
}

// telemetryStatus are Metrics' status lines, above the grid: a source
// whose refresh failed over data it keeps says so, as the tables do
// (T20); with nothing kept, its widgets' notes say it.
func (m *Model) telemetryStatus() []string {
	v := &m.view
	var out []string
	for _, src := range []struct {
		name string
		err  error
		have bool
		at   time.Time
		// dropped: the failure replaces the data, as CloudWatch's denial
		// does in its widgets (T16), so nothing stale is drawn to mark.
		dropped bool
	}{
		{"CloudWatch", v.cw.err, v.cw.have, v.cw.fetched, isKind(v.cw.err, aws.KindDenied)},
		{"Performance Insights", v.pi.err, v.pi.have, v.pi.fetched, false},
	} {
		if src.err != nil && src.have && !src.dropped {
			out = append(out, m.st.panelStatus(src.err, true, src.at.Format("15:04:05"), src.name+": "+errorText(src.err)))
		}
	}
	return out
}

// fullWidget draws s full size in the box's width and height lines (T6),
// with CloudWatch's period note when s has a CloudWatch series (T22). In
// blocks it keeps how many series had room, which ↑↓ scroll by; in
// Braille how many they choose from, the choice kept to them.
func (m *Model) fullWidget(s widgetSpec, height int) []string {
	v := &m.view
	note := ""
	if s.CloudWatch && v.cw.have {
		note = cwPeriodNote(v.metrics.bounds.Period, v.cw.data.Period)
	}
	if m.chartMode() == modeBraille {
		v.fullSel = min(v.fullSel, pickable(s)-1) // a refresh may bring fewer
		lines, places := m.st.fullLayout(s, v.fullSel, note, m.inner(), height, m.location())
		v.fullPlaces = places // kept as drawn, as fullRoom
		return lines
	}
	lines, shown := m.st.drawFull(s, v.fullTop, note, m.inner(), height, m.location())
	// Kept as drawn, so after a resize the next ↑ moves at once.
	v.fullRoom, v.fullTop = shown, max(0, min(v.fullTop, len(s.Series)-max(1, shown))) // as fullKey's
	return lines
}

// cwPeriodNote says CloudWatch answered at cw, coarser than the load
// chart's period chart at the finest CloudWatch keeps for recent data
// (a minute), because the window reaches past its 15 or 63 days of
// finer data (T22); "" when it isn't coarser.
func cwPeriodNote(chart, cw time.Duration) string {
	if cw <= roundUp(chart, time.Minute) {
		return ""
	}
	kept := "it keeps 1-minute data for 15 days"
	if cw > roundUp(chart, 5*time.Minute) {
		kept = "it keeps 5-minute data for 63 days"
	}
	return fmt.Sprintf("CloudWatch: %s points; %s", periodName(cw), kept)
}

// roundUp is d rounded up to a whole number of steps, at least one.
func roundUp(d, step time.Duration) time.Duration {
	return max(1, (d+step-1)/step) * step
}

// periodName names a period of whole minutes or hours: 5-minute,
// hourly, 2-hour.
func periodName(d time.Duration) string {
	switch {
	case d == time.Hour:
		return "hourly"
	case d%time.Hour == 0:
		return fmt.Sprintf("%d-hour", d/time.Hour)
	}
	return fmt.Sprintf("%d-minute", d/time.Minute)
}

// widgetSpecs are ws drawn over the load chart's window: every series on
// pointAxis's period-aligned axis, with the chart's cursor at the same
// point in each (T5). A time off that axis, as when a refresh has
// answered for Telemetry but not yet for the chart, is clamped to its
// nearer end, as the chart clamps it to a bar, so a shown cursor always
// has a point to read values at (T6). Without a load chart there's no
// cursor to show, so each is marked Latest.
func (m *Model) widgetSpecs(ws []aws.Widget) []widgetSpec {
	v := &m.view
	b := pointAxis(v.metrics.bounds)
	n := periods(b)
	cursor := -1
	if v.cursorOn && b.Period > 0 && n > 0 {
		cursor = max(0, min(n-1, int(v.cursorAt.Sub(b.Start)/b.Period)))
	}
	latest := !m.loadDrawn()
	cw := map[aws.CWMetric][]aws.Point{}
	for _, s := range v.cw.data.Series {
		cw[s.Metric] = s.Points
	}
	// The table, to tell a per-volume widget the list left empty: Expand
	// keeps each of the table's widgets at its index, so ws[i] is table[i].
	table := aws.WidgetsFor(v.inst.Engine)
	rejected := map[int]bool{}
	for _, i := range v.pi.data.counters.Rejected {
		rejected[i] = true
	}
	specs := make([]widgetSpec, len(ws))
	for i, w := range ws {
		spec := widgetSpec{Title: w.Title, Unit: w.Unit, Start: b.Start, End: b.End, Points: n, Cursor: cursor, Latest: latest}
		drawn := false
		for _, s := range w.Series {
			if strings.Contains(s.Name, "<") {
				continue // a per-volume pattern before the list expands it
			}
			se := widgetSeries{Label: s.Name}
			if s.Volume != "" {
				se.Label = s.Volume // an expanded pattern's legend names its volume
			}
			if s.Source == aws.SourceCloudWatch {
				spec.CloudWatch = true
			}
			if se.Note = m.seriesNote(s, rejected[i]); se.Note == "" {
				if s.Source == aws.SourceCloudWatch {
					se.Values = onAxis(cw[aws.CWMetric{Name: s.Name, Stat: s.Stat}], b, v.cw.data.Period)
				} else {
					se.Values = onAxis(v.pi.data.counters.Series[s.Name+"."+s.Stat], b, b.Period)
				}
				drawn = drawn || slices.ContainsFunc(se.Values, func(x float64) bool { return !math.IsNaN(x) })
			}
			spec.Series = append(spec.Series, se)
		}
		if !drawn {
			spec.Note = m.widgetNote(spec.Series, i < len(table) && hasPattern(table[i]))
		}
		specs[i] = spec
	}
	return specs
}

// seriesNote says why series s draws nothing, or "" when it has data to
// draw or is still to come: in the spec's order, its batch rejected
// with no points of its own (T21), Performance Insights off (T17),
// CloudWatch denied (T16), or its source's failure with no earlier data
// to keep (T20).
func (m *Model) seriesNote(s aws.SeriesSpec, rejected bool) string {
	v := &m.view
	if s.Source == aws.SourceCloudWatch {
		switch {
		case isKind(v.cw.err, aws.KindDenied):
			return cwDeniedNote
		case v.cw.err != nil && !v.cw.have:
			return errorText(v.cw.err)
		}
		return ""
	}
	switch {
	case rejected && !answered(v.pi.data.counters, s):
		// Only the refused batch's series: a widget split over batches
		// keeps those another answered, idle ones included.
		return rejectedNote
	case !v.inst.PIEnabled:
		return piOffNote
	case v.pi.err != nil && !v.pi.have:
		return errorText(v.pi.err)
	}
	return ""
}

// answered reports whether c holds s, points or not: AWS returns every
// series of a batch it answered, an idle one with only missing points.
func answered(c aws.Counters, s aws.SeriesSpec) bool {
	_, ok := c.Series[s.Name+"."+s.Stat]
	return ok
}

// widgetNote says why a widget whose series are series draws nothing:
// its first series' note; for a per-volume widget the list left without
// series, the list's denial or failure (T9); else, once no fetch is in
// flight, that the window has no data (T8). While one is, it's "": the
// data may yet come.
func (m *Model) widgetNote(series []widgetSeries, perVolume bool) string {
	v := &m.view
	for _, se := range series {
		if se.Note != "" {
			return se.Note
		}
	}
	if perVolume && len(series) == 0 {
		l := v.pi.data.list
		switch {
		case !v.inst.PIEnabled:
			return piOffNote
		case v.pi.err != nil && !v.pi.have:
			return errorText(v.pi.err)
		case l.Denied:
			return listDeniedNote
		case l.Err != nil:
			return errorText(l.Err)
		}
	}
	if v.cw.id != noFetch || v.pi.id != noFetch || !v.telAsked {
		return ""
	}
	return noDataNote
}

// hasPattern reports whether w has a per-volume pattern (T9).
func hasPattern(w aws.Widget) bool {
	return slices.ContainsFunc(w.Series, func(s aws.SeriesSpec) bool { return strings.Contains(s.Name, "<") })
}

// pointAxis is the axis AWS's points of b's period fall on: from the
// period boundary at or before b's start, through the period holding
// its end, as Performance Insights and CloudWatch both align them to
// boundaries the range's own start is seldom on. Truncate counts from
// the zero time, a midnight, so it finds AWS's boundaries for every
// period that divides a day, as cwdi's all do.
func pointAxis(b timerange.Bounds) timerange.Bounds {
	if b.Period <= 0 || !b.End.After(b.Start) {
		return b
	}
	start := b.Start.Truncate(b.Period)
	n := (b.End.Sub(start) + b.Period - 1) / b.Period
	return timerange.Bounds{Start: start, End: start.Add(n * b.Period), Period: b.Period}
}

// periods is the number of b's periods: for pointAxis's bounds, the
// widgets' points.
func periods(b timerange.Bounds) int {
	if b.Period <= 0 || !b.End.After(b.Start) {
		return 0
	}
	return int(b.End.Sub(b.Start) / b.Period)
}

// onAxis puts points, each covering step from its time, on b's axis of
// its own periods: an axis point takes the value of the point whose step
// its start falls in, so CloudWatch's coarser points (60 s at the
// finest) sit under the load chart's (T5). It goes by each point's time,
// not its place, since AWS may align a series' first point later than
// the range's start. An axis point no point covers, or a missing one's,
// is NaN.
func onAxis(points []aws.Point, b timerange.Bounds, step time.Duration) []float64 {
	n := periods(b)
	out := make([]float64, n)
	for i := range out {
		out[i] = math.NaN()
	}
	if step <= 0 {
		return out
	}
	for _, p := range points {
		if p.Missing {
			continue
		}
		from := p.Time.Sub(b.Start)
		// The first axis point at or after the point's time.
		i := max(0, int((from+b.Period-1)/b.Period))
		for ; i < n && time.Duration(i)*b.Period < from+step; i++ {
			out[i] = p.Value
		}
	}
	return out
}
