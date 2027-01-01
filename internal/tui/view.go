package tui

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/tui/chart"
	"github.com/arinpro/cwdi/internal/tui/sanitize"
)

// screen is which view the UI shows.
type screen int

const (
	screenList screen = iota
	screenInstance
	screenSQL // a statement's full text (AC12)
)

// Messages the view shows; tests and the spec quote them.
const (
	piOffText  = "Performance Insights is off for this instance"
	noLoadText = "no load data in this window"
	noSQLText  = "no SQL load in this window"
	// noTabLoadText is any other tab's, F1's words.
	noTabLoadText = "no load in this range"
	throttled     = "throttled by AWS; press r to retry"
	goneHint      = "instance may be gone; Esc and r to re-list"
	staleFormat   = "stale · fetched %s"
	// barWidth is the cells of a top-SQL row's bar.
	barWidth = 16
)

// viewKey handles a key on the instance screen.
func (m *Model) viewKey(msg tea.KeyPressMsg) tea.Cmd {
	if cmd, ok := m.focusKey(msg); ok {
		return cmd
	}
	if v := &m.view; key.Matches(msg, m.keys.Return) && !v.cursorOn && v.only != "" {
		// After the cursor, esc shows every wait again, before it clears
		// a filter, a scope or a full-size widget's choice, or leaves
		// (ADR 0018, amended).
		id := m.cursorRow()
		v.only = ""
		m.keepCursorOn(id)
		if m.focus() == focusLegend {
			// The legend never has focus with nothing highlighted.
			m.view.focus = focusTop
		}
		m.syncKeys()
		return nil
	}
	if m.view.telemetry {
		if cmd, ok := m.telemetryKey(msg); ok {
			return cmd
		}
	}
	switch {
	case key.Matches(msg, m.keys.PanelTab):
		return m.openTelemetryTab(msg.Code == '9') // 8 Metrics, 9 Events
	case key.Matches(msg, m.keys.Return) && m.view.cursorOn:
		// The chart's cursor goes first, then a kept filter (B18).
		m.view.cursorOn = false
		m.syncKeys()
	case key.Matches(msg, m.keys.Cursor):
		// c: the cursor on its newest bar, or hidden, as esc hides it.
		if m.view.cursorOn {
			m.view.cursorOn = false
			m.syncKeys()
			break
		}
		m.moveCursor(&m.view.chartState, 0)
	case key.Matches(msg, m.keys.Left): // offered only while c shows the cursor
		m.moveCursor(&m.view.chartState, -1)
	case key.Matches(msg, m.keys.Right):
		m.moveCursor(&m.view.chartState, 1)
	case key.Matches(msg, m.keys.Wait), key.Matches(msg, m.keys.WaitBack):
		// The rows change: the cursor stays on its statement if listed.
		by := 1
		if key.Matches(msg, m.keys.WaitBack) {
			by = -1
		}
		m.chooseWait(by)
	case key.Matches(msg, m.keys.Return) && m.view.filter != "":
		// A kept filter goes first; the next Esc leaves.
		m.view.filter, m.view.cursor = "", 0
		m.syncKeys()
	case key.Matches(msg, m.keys.Return) && m.view.scope != nil:
		// Then the scope, before the view is left.
		return m.setScope(nil)
	case key.Matches(msg, m.keys.Filter):
		m.view.filtering = true
	case key.Matches(msg, m.keys.Return):
		// Leaving a view cancels its calls (AC17). A view opened by
		// --instance has no list behind it yet, so leaving starts one.
		m.cancelView()
		m.setScreen(screenList)
		if !m.listed {
			return m.startListing()
		}
	case key.Matches(msg, m.keys.Refresh):
		return m.refreshView()
	case key.Matches(msg, m.keys.Window):
		m.openPicker()
	case key.Matches(msg, m.keys.Up):
		m.view.cursor = max(0, m.view.cursor-1)
	case key.Matches(msg, m.keys.Sort), key.Matches(msg, m.keys.SortBack):
		// s moves to the next column, heaviest first or A to Z; S
		// reverses it. The SQL tab has v0.1.0's columns, the others their
		// load and name (D7).
		s := &m.view.sorts[m.view.tab]
		switch {
		case key.Matches(msg, m.keys.SortBack):
			s.up = !s.up
		case m.view.tab == aws.GroupSQL:
			s.by, s.up = (s.by+1)%sortColumns, false
		case s.by == sortLoad:
			s.by, s.up = sortName, false
		default:
			s.by, s.up = sortLoad, false
		}
		m.view.cursor = 0
	case key.Matches(msg, m.keys.Expand):
		if msg.String() == "-" {
			if l, ok := m.lineAt(); ok && collapsible(&m.view, l) {
				m.collapse() // not from another digest's line
			}
			return nil
		}
		return m.expand()
	case key.Matches(msg, m.keys.Slice), key.Matches(msg, m.keys.SliceBack):
		by := 1
		if key.Matches(msg, m.keys.SliceBack) {
			by = -1
		}
		return m.switchSlice(m.nextSlice(by))
	case key.Matches(msg, m.keys.TabNum):
		// 1–7 are fixed; a hidden tab's number, or the open one's, does
		// nothing (D5).
		g := aws.Group(msg.Code - '0')
		if g == m.view.tab || !slices.Contains(m.offered(), g) {
			return nil
		}
		return m.switchTab(g)
	case key.Matches(msg, m.keys.Down):
		m.view.cursor = max(0, min(m.view.cursor+1, len(m.lines())-1))
	case key.Matches(msg, m.keys.Top):
		m.view.cursor = 0
	case key.Matches(msg, m.keys.Bottom):
		m.view.cursor = max(0, len(m.lines())-1)
	case key.Matches(msg, m.keys.Open) && m.view.tab != aws.GroupSQL:
		return m.toggleScope() // D9, amended: enter scopes
	case key.Matches(msg, m.keys.Open):
		l, ok := m.lineAt()
		if !m.view.top.have || !ok || l.note != "" {
			return nil
		}
		if l.child {
			return m.openStatement(l.row)
		}
		return m.openDetail(m.whole(l.row))
	}
	return nil
}

// sortColumn is a top-SQL column the rows can be sorted by.
type sortColumn int

// The columns s cycles through, in the panel's order.
const (
	sortLoad sortColumn = iota
	sortCalls
	sortRows
	sortLatency
	sortColumns // how many there are
)

// sortName sorts a tab other than SQL by its rows' names (D7); SQL's s
// cycles only the columns above.
const sortName = sortColumns + 1

// sortHeads are the columns' headings, and sortNames how a title says them.
var (
	sortHeads = [sortColumns]string{"LOAD", "CALLS/S", "ROWS/S", "MS/CALL"}
	sortNames = [sortColumns]string{"load", "calls/s", "rows/s", "ms/call"}
)

// value is r's value in column c, and whether the engine reported it.
func (c sortColumn) value(r aws.Row) (float64, bool) {
	switch c {
	case sortCalls:
		return r.Calls.Value, r.Calls.Known
	case sortRows:
		return r.Rows.Value, r.Rows.Known
	case sortLatency:
		return r.LatencyMS.Value, r.LatencyMS.Known
	case sortLoad, sortColumns, sortName:
	}
	return r.Total, true
}

// sortedRows is top SQL by load, heaviest first.
func sortedRows(top aws.Top) []aws.Row {
	rows := slices.Clone(top.Rows)
	slices.SortStableFunc(rows, func(a, b aws.Row) int { return cmpDesc(a.Total, b.Total) })
	return rows
}

// rows is the open tab as the panel draws it, in its sort. The table,
// the cursor, Enter and the detail's place all read it, so they can't
// disagree. On the SQL tab a statistic the engine doesn't report sorts
// last either way: reversing puts the least first, not the unknown. Ties
// keep load order there; elsewhere a load tie goes by name, then ID, so
// the order never depends on AWS's.
func (m *Model) rows() []aws.Row {
	v := &m.view
	rows := m.loadRows()
	if v.filter != "" {
		// A SQL row shows each whitespace run as one space: match its
		// text, and the filter's, with whitespace as the row shows it.
		shown := strings.ToLower
		if v.tab == aws.GroupSQL {
			shown = func(s string) string { return strings.ToLower(oneSpace(s)) }
		}
		f := shown(v.filter)
		rows = slices.DeleteFunc(rows, func(r aws.Row) bool { return !strings.Contains(shown(r.Text), f) })
	}
	s := m.sort()
	if v.tab != aws.GroupSQL {
		slices.SortStableFunc(rows, func(a, b aws.Row) int {
			byName := cmp.Or(cmp.Compare(strings.ToLower(a.Text), strings.ToLower(b.Text)), cmp.Compare(a.ID, b.ID), cmp.Compare(a.SupportID, b.SupportID))
			c := byName
			if s.by != sortName {
				c = cmp.Or(cmpDesc(a.Total, b.Total), byName)
			}
			if s.up {
				return -c
			}
			return c
		})
		return rows
	}
	slices.SortStableFunc(rows, func(a, b aws.Row) int {
		x, xok := s.by.value(a)
		y, yok := s.by.value(b)
		switch {
		case xok != yok:
			if xok {
				return -1
			}
			return 1
		case s.up:
			return -cmpDesc(x, y)
		}
		return cmpDesc(x, y)
	})
	return rows
}

// heaviest is the most load any of rows has: the bars' scale, whatever
// the rows are sorted by.
func heaviest(rows []aws.Row) float64 {
	h := 0.0
	for _, r := range rows {
		h = max(h, r.Total)
	}
	return h
}

// loadRows is top SQL by load, heaviest first, before the text filter
// and the sort. With one wait shown alone it is the statements with load
// in that wait, each row's load being that wait's part, as the console
// lists them (B19); other is the load outside the chart's named waits.
// It reads the per-wait split the Top SQL call already has, so it makes
// no call, and it can only list the statements that call returned.
func (m *Model) loadRows() []aws.Row {
	return m.following(sortedRows(m.view.top.data), m.partitions())
}

// following narrows rows, split by waits (their labels), to the series w
// follows, as the chart draws it alone; rows without load in it go. With
// no series followed they're as given.
func (m *Model) following(rows []aws.Row, waits []string) []aws.Row {
	v := &m.view
	if v.only == "" {
		return rows
	}
	if m.unsplitIn(waits) != "" {
		return nil // the wait can't be told apart: the caller says why
	}
	part := func(r aws.Row) float64 {
		at := func(k int) float64 {
			if k < 0 || k >= len(r.BySlice) {
				return 0
			}
			return r.BySlice[k]
		}
		if v.only != "other" {
			return at(slices.Index(waits, v.only))
		}
		_, named := seriesOf(&v.chartState)
		rest := r.Total
		for k, w := range waits {
			if w != "other" && slices.Contains(named, w) {
				rest -= at(k)
			}
		}
		return max(rest, 0)
	}
	out := rows[:0]
	for _, r := range rows {
		// other is a difference of floats: 3 - 2.9 - 0.1 leaves about
		// 1e-16, which is round-off, not load. The chart's other drops
		// it the same way (aws.other).
		p := part(r)
		if p < 1e-9 {
			continue
		}
		// The bar draws the wait's part alone: in its colour, or in
		// other's grey for other.
		r.BySlice = make([]float64, len(r.BySlice))
		if k := slices.Index(waits, v.only); k >= 0 && k < len(r.BySlice) {
			r.BySlice[k] = p
		}
		r.Total = p
		out = append(out, r)
	}
	return out // rows sorts it, by the part for the load sort
}

// partitions are the labels of what the open tab splits its rows' load
// by, the slice's series, labelled as the chart's are (labelsOf), so the
// two compare like with like.
func (m *Model) partitions() []string { return labelsOf(&m.view).parts }

// unsplit is the wait the chart names that Top SQL doesn't split its
// rows by and that the wait shown alone needs, or "". The two calls each
// take their own top waits, so a statement's load in such a wait is in
// no part Top SQL gives: shown alone, it can't be told; under other, it
// can't be told apart from other.
func (m *Model) unsplit() string { return m.unsplitIn(m.partitions()) }

// unsplitIn is unsplit for an answer split by waits, such as the
// statements', whose call picks its own top waits.
func (m *Model) unsplitIn(waits []string) string {
	v := &m.view
	if v.only != "other" {
		if v.only != "" && !slices.Contains(waits, v.only) {
			return v.only
		}
		return ""
	}
	_, labels := seriesOf(&v.chartState)
	for _, l := range labels {
		if l != "other" && !slices.Contains(waits, l) {
			return l
		}
	}
	return ""
}

// whole is the statement r stands for in the Top SQL call's own rows: a
// row shown under one wait carries only that wait's part, and the
// detail shows the whole statement.
func (m *Model) whole(r aws.Row) aws.Row {
	for _, w := range m.view.top.data.Rows {
		if w.ID == r.ID {
			return w
		}
	}
	return r
}

// statsWidth is the narrowest terminal that shows the statistics
// columns (R1b B12); below it the statement text keeps the room.
const statsWidth = 110

// statText is a statistic as a cell: "-" when unknown, two decimals below
// 10,000, k, M or G with one decimal above, and ">999.9G" past that, so it
// always fits 8 cells. The NaN and Inf checks repeat aws's on purpose:
// a Stat can be built by hand.
func statText(s aws.Stat) string {
	v := s.Value
	if !s.Known || math.IsNaN(v) || math.IsInf(v, 0) {
		return "-"
	}
	switch {
	case v < 1e4:
		return fmt.Sprintf("%.2f", v)
	case v < 1e6:
		return fmt.Sprintf("%.1fk", v/1e3)
	case v < 1e9:
		return fmt.Sprintf("%.1fM", v/1e6)
	case v < 999.95e9:
		return fmt.Sprintf("%.1fG", v/1e9)
	}
	return ">999.9G"
}

// loadText is a row's load in AAS in at most 6 cells, so the statistics
// stay under their labels: "<0.01" for a load above zero but under a
// hundredth, as the console does; two decimals below 1,000, then k with
// one decimal, and ">999k" past that.
func loadText(v float64) string {
	switch {
	case v > 0 && v < 0.01:
		return "<0.01"
	case v < 1000:
		return fmt.Sprintf("%.2f", v)
	case v < 999950:
		return fmt.Sprintf("%.1fk", v/1e3)
	}
	return ">999k"
}

// blankStats is statCells' width in spaces, for a line with none.
var blankStats = fmt.Sprintf("%8s %8s %8s ", "", "", "")

// statCells are r's three statistics as right-aligned cells.
func statCells(r aws.Row) string {
	return fmt.Sprintf("%8s %8s %8s ", statText(r.Calls), statText(r.Rows), statText(r.LatencyMS))
}

// cursorRow is the key of the line under the cursor, or "".
func (m *Model) cursorRow() string {
	if l, ok := m.lineAt(); ok {
		return lineKey(l)
	}
	return ""
}

// rowKey tells r from the tab's other rows. On the hosts and users tabs
// the ID is the name, which two rows can share ("Unknown"), so the
// Support ID goes with it (spec F7).
func rowKey(r aws.Row) string { return r.ID + "\x00" + r.SupportID }

// keepCursorOn puts the cursor back on the digest id after new rows
// arrive, as the list keeps its cursor on an instance; when the digest
// is gone it stays at its place, within the rows.
func (m *Model) keepCursorOn(id string) {
	lines := m.lines()
	if k := slices.IndexFunc(lines, func(l tabLine) bool { return lineKey(l) == id }); k >= 0 {
		m.view.cursor = k
		return
	}
	m.view.cursor = max(0, min(m.view.cursor, len(lines)-1))
}

// renderInstance draws the instance view in lines lines, under the
// breadcrumb: the load panel, and the top-SQL panel or the range picker
// below it (AC5).
func (m *Model) renderInstance(lines int) string {
	v := &m.view
	i := v.inst
	var out []string
	if note := m.roleNote(i); note != "" {
		out = append(out, m.st.dim.Render(truncate(note, m.width)))
	}
	switch {
	case v.describeID != noFetch:
		out = append(out, m.st.dim.Render("looking up "+truncate(sanitize.String(i.ID), m.width-14)+" …"))
	case !i.PIEnabled:
		// It explains, and offers no fix: cwdi changes nothing (AC21).
		out = append(out, piOffText)
		// Telemetry's CloudWatch series still draw (R3 spec T17), under
		// the top row that switches to them (T29).
		switch avail := lines - len(out); {
		case v.telemetry && v.picker != nil:
			out = append(out, m.renderPicker(avail)...)
		case v.telemetry && v.rangeErr != nil:
			out = append(out, m.st.err.Render(truncate(v.rangeErr.Error(), m.width)))
		case v.telemetry:
			row, _ := m.topRow()
			out = append(out, row)
			out = append(out, m.telemetryPanel(avail-1)...)
		case m.tabRowsLive():
			// Only while it takes keys: with the range refused it can't
			// (B6), as the PI-on view's panel isn't drawn then.
			row, _ := m.topRow()
			out = append(out, row)
		}
	case v.rangeErr != nil:
		out = append(out, m.st.err.Render(truncate(v.rangeErr.Error(), m.width)))
		if v.picker != nil { // the way out of a refused range (B4)
			out = append(out, m.renderPicker(lines-len(out))...)
		}
	default:
		avail := lines - len(out) // less the role note if any
		colours := m.st.waitColours(v)
		if v.picker != nil {
			// The chart takes what the picker doesn't need.
			below := m.renderPicker(avail - minChartLines)
			out = append(out, m.loadPanel(&v.chartState, max(minChartLines, avail-len(below)), colours, m.scopeNote())...)
			out = append(out, below...)
			break
		}
		// A fixed share each, so the layout holds still as a refresh
		// brings more statements or fewer.
		chartN := chartLines(avail)
		if v.telemetry && !v.onEvents && !v.full {
			// Metrics' grid: its borders, its status lines and a bare
			// widget (a plot row, the axis and the legend).
			chartN = chartLinesLeaving(avail, 2+len(m.telemetryStatus())+widgetChrome+1)
		}
		out = append(out, m.loadPanel(&v.chartState, chartN, colours, m.scopeNote())...)
		// The top row takes its line from the panel, not the chart
		// (T29).
		row, _ := m.topRow()
		out = append(out, row)
		if v.telemetry {
			out = append(out, m.telemetryPanel(avail-chartN-1)...)
		} else {
			out = append(out, m.tabPanel(avail-chartN-1, colours)...)
		}
	}
	if lines > 0 && len(out) > lines {
		out = out[:lines]
	}
	return strings.Join(out, "\n")
}

// chartLines is the load panel's share of avail lines: chartShare of
// them, but never under minChartLines. Top SQL's 45% is then at least
// its minSQLLines whenever both minimums fit, so it needs no clamp.
func chartLines(avail int) int {
	return max(minChartLines, avail*chartShare/100)
}

// chartLinesLeaving is chartLines, less what the panel under the top
// row needs to reach need lines, down to minChartLines: at 80×24 under
// a role note and two status lines, the top row's line would otherwise
// cut Metrics' widgets below their axis and legend (T4, T29). Wherever
// the panel has room the shares stay as they are.
func chartLinesLeaving(avail, need int) int {
	chartN := chartLines(avail)
	short := need - (avail - chartN - 1) // the top row's line
	return max(minChartLines, chartN-max(0, short))
}

// minChartLines is the least the load panel takes, borders included: 5
// chart rows (the y-axis's 3 labels need 3), the 2 time-axis lines and
// the legend.
const minChartLines = 2 + 5 + 3

// chartShare is the percentage of the lines under the breadcrumb the
// chart takes, at least minChartLines; top SQL takes the rest, at least
// minSQLLines: its borders, headings and a statement.
const (
	chartShare  = 55
	minSQLLines = 2 + 1 + 1
)

// loadPanel draws chart c's box in n lines: note (the scope, say) and a
// status line when the last fetch failed, then the chart, its time axis
// and its legend, under a caption naming the zone and the vCPU count
// (AC6, AC8).
func (m *Model) loadPanel(c *chartState, n int, colours map[string]lipgloss.Style, note string) []string {
	p := &c.load
	w := m.inner()
	title := lipgloss.NewStyle().Bold(true).Render("Database load")
	by := sliceInfos[c.slice].name
	switch {
	case m.width >= statsWidth:
		title += m.st.dim.Render(" · average active sessions (AAS) by " + by)
	case c.slice == aws.GroupWaits:
		title += m.st.dim.Render(" · AAS") // v0.1.0's (D20)
	default:
		title += m.st.dim.Render(" · by " + by) // the slice before the unit (D1)
	}
	line := m.vcpuLabel()
	if c.only != "" {
		line = "vCPU line hidden" // one wait is on its own scale (B19)
	}
	right := m.st.dim.Render(m.zoneName() + " · " + line)
	status := m.st.panelStatus(p.err, p.have, p.fetched.Format("15:04:05"), errorText(p.err))
	var out []string
	if note != "" {
		out = append(out, m.st.accent.Render(note)) // the scope (D9); box cuts it to fit
	}
	if status != "" {
		out = append(out, status)
	}
	c.legendAt = nil // until a legend with names is drawn
	// The view's legend, when focus is on it: its line gets the › and
	// its chosen wait the pill. A digest's detail chart has no focus.
	focused := m.screen == screenInstance && m.focus() == focusLegend
	legendRow := -1
	if !p.have {
		return m.st.box(m.width, n, title, right, out, false) // the keys act on top SQL, not here
	}
	g := m.geometryOf(c)
	spec, labels, gutter, scale := g.spec, g.labels, g.gutter, g.scale
	top, mid, zero := g.top, g.mid, g.zero
	cursor, tintLo, tintHi := -1, -1, -1
	if c.cursorOn {
		cursor = g.bar(c.cursorAt)
		tintLo, tintHi = g.layout.Cols(cursor)
	}
	// Under the chart: the tick line, the time labels and the legend,
	// all inside the box's borders.
	spec.Height = max(1, n-2-len(out)-3)
	lines, owners := chart.Plot(spec)
	styles := make([]lipgloss.Style, len(labels))
	for k, l := range labels {
		styles[k] = colours[l]
	}
	// The middle label sits on the row the chart draws its value in.
	midRow := chart.Row(scale/2, scale, len(lines))
	for r, l := range lines {
		label := ""
		switch r {
		case 0:
			label = top
		case len(lines) - 1:
			label = zero
		case midRow:
			label = mid
		}
		out = append(out, m.st.dim.Render(fmt.Sprintf("%*s ", gutter, label))+m.st.colourCells(l, owners[r], styles, tintLo, tintHi))
	}
	ticks, times := m.xAxis(c, g)
	pad := strings.Repeat(" ", gutter+1)
	out = append(out, m.st.dim.Render(pad+ticks), m.st.dim.Render(pad+times))
	switch {
	case !anyPoint(p.data.Total):
		out = append(out, noLoadText) // F5: gaps, not a flat zero line (FB5)
	case cursor >= 0:
		when := g.read(cursor).at.In(m.location()).Format(g.readoutLayout(m.location()))
		line, spans := m.st.readout(when, labels, g.read(cursor), colours, w, c.only == "", c.slice == aws.GroupWaits)
		legendRow, out, c.legendAt = len(out), append(out, line), spans
	case len(p.data.BySlice) == 0 && c.slice != aws.GroupWaits:
		// The slice names no series: only other, which is all of it (F1).
		out = append(out, m.st.other.Render("■")+" no "+by+" data")
	default:
		line, spans := m.st.legendOn(g.all, colours, w, c.only, c.slice == aws.GroupWaits, focused)
		legendRow, out, c.legendAt = len(out), append(out, line), spans
	}
	box := m.st.box(m.width, n, title, right, out, false) // the keys act on top SQL, not here
	if focused && legendRow >= 0 && 1+legendRow < len(box)-1 {
		// The › takes the box's left edge, as a tab row's takes its
		// corner, so focus costs the legend no width.
		if rest, ok := strings.CutPrefix(box[1+legendRow], m.st.edge.Render("│")); ok {
			box[1+legendRow] = m.st.accent.Render("›") + rest
		}
	}
	return box
}

// vcpuLabel names the chart's line: the count, or unknown with why when a
// lookup failed (AC8, AC22).
func (m *Model) vcpuLabel() string {
	v := &m.view
	switch {
	case v.vcpus > 0:
		return fmt.Sprintf("vCPU: %d", v.vcpus)
	case v.vcpuErr != nil:
		return "vCPU: unknown (" + shortError(v.vcpuErr) + ")"
	}
	return "vCPU: unknown"
}

// shortError is err as briefly as a label allows: a denial names only the
// action it lacks.
func shortError(err error) string {
	if e, ok := errors.AsType[*aws.Error](err); ok && e.Kind == aws.KindDenied && e.Action != "" {
		return "missing permission " + e.Action
	}
	return sanitize.String(err.Error())
}

// maxRows is the most rows a tab shows: the most its call asks for.
const maxRows = 25

// tabPanel draws the open tab's box in n lines (D5, D6): titled with the
// tab bar, then a status line when the last fetch failed, the line
// saying what the rows are, the column headings and a row each, blank
// below the last.
func (m *Model) tabPanel(n int, colours map[string]lipgloss.Style) []string {
	v := &m.view
	p := &v.top
	info := tabInfos[v.tab]
	sqlTab := v.tab == aws.GroupSQL
	text := errorText(p.err)
	// Only with no rows of its own: "doesn't report" above stale rows
	// would contradict itself.
	if sqlTab && !p.have && noTopSQL(p.err, &v.load) {
		text = sanitize.String(v.inst.Engine) + " doesn't report top SQL" // F12
	}
	// Each row's load is its average active sessions (R1b B10), from this
	// call alone, so the panel needs nothing from the chart (F4).
	wide := m.width >= statsWidth
	w := m.inner()
	// The title is the bar; what the rows are takes the first line
	// (D3, D5), so a long bar never cuts it.
	title := m.tabBar(m.tabBarWidth())
	box := func(lines []string) []string { return m.panelBox(n, title, lines) }
	var out []string
	if status := m.st.panelStatus(p.err, p.have, p.fetched.Format("15:04:05"), text); status != "" {
		out = append(out, status)
	}
	rows := m.rows()
	s := m.sort()
	about := "load in AAS · " + plural(len(rows), info.noun, info.nouns)
	filtered := v.filter != "" || v.filtering
	if filtered {
		caret := ""
		if v.filtering {
			caret = "▏"
		}
		about = fmt.Sprintf("/ %s%s · %d of %d", sanitize.String(v.filter), caret, len(rows), len(m.loadRows()))
	}
	if sqlTab && !wide && s.by != sortLoad {
		about += " · by " + sortNames[s.by] // the column isn't drawn
	}
	if len(p.data.Rows) >= maxRows {
		// The call's limit: AWS may have more, which the console doesn't
		// list either (F9).
		about += fmt.Sprintf(" · top %d", maxRows)
	}
	if v.only != "" {
		about += " · following " + sliceInfos[v.slice].name + " " + v.only // B19's title, now here (D3)
	}
	what := "top SQL"
	if !sqlTab {
		what = "the " + info.name + " tab"
	}
	switch {
	case !p.have:
		return box(out)
	case len(rows) == 0 && m.unsplit() != "":
		why := what + " doesn't split out " + m.unsplit() + ", so its " + info.nouns + " can't be told"
		if v.only == "other" {
			why = what + " doesn't split out " + m.unsplit() + ", so its other can't be told apart"
		}
		return box(append(out, why+m.st.dim.Render(" · w/W for all "+sliceInfos[v.slice].all)))
	case len(rows) == 0 && v.only != "" && len(m.loadRows()) == 0:
		return box(append(out, "no "+info.noun+" has load in "+v.only+m.st.dim.Render(" · w/W for all "+sliceInfos[v.slice].all)))
	case len(rows) == 0 && filtered && len(p.data.Rows) > 0:
		return box(append(out, m.st.dim.Render(about), "no "+info.noun+" matches the filter"))
	case len(rows) == 0 && sqlTab:
		return box(append(out, noSQLText))
	case len(rows) == 0:
		return box(append(out, noTabLoadText)) // F1
	}
	out = append(out, m.st.dim.Render(about))
	// The headings sit over their cells: after the marker, load and bar.
	// The sorted column's arrow points the way its values go down the
	// panel.
	arrow := "▼"
	if s.up {
		arrow = "▲"
	}
	h := sortHeads
	name := info.head
	if sqlTab || s.by != sortName {
		h[s.by] += arrow
	} else {
		name += arrow
	}
	support := !sqlTab && info.support && wide // the first column a narrow panel drops (F11)
	head := fmt.Sprintf("  %6s %-*s ", h[sortLoad], barWidth, sliceInfos[v.slice].head)
	switch {
	case sqlTab && wide:
		head += fmt.Sprintf("%8s %8s %8s ", h[sortCalls], h[sortRows], h[sortLatency])
	case support:
		head += fmt.Sprintf("%-*s ", supportWidth, "SUPPORT ID")
	}
	out = append(out, m.st.head.Render(head+name))
	top := heaviest(m.loadRows())
	lines := m.lines()
	room := min(len(lines), n-2-len(out))
	if room <= 0 {
		return box(out)
	}
	// The lines shown keep the cursor in view.
	start := max(0, min(v.cursor-room+1, len(lines)-room))
	from := len(out) // the rows' first line
	stmtLabels := labelsOf(v).stmts
	// With focus on a tab row no row is drawn selected, so only the tab
	// stands out (T29, amended).
	rowsFocused := m.focus() == focusRows
	for k, l := range lines[start : start+room] {
		r := l.row
		selected := rowsFocused && start+k == v.cursor
		marker := "  "
		isScope := v.scope != nil && rowKey(v.scope.row) == rowKey(r)
		switch {
		case selected && isScope:
			marker = "›◆"
		case selected:
			marker = "› "
		case isScope:
			marker = "◆ " // the row the chart is scoped to
		}
		if l.note != "" {
			// A note sits where a statement's text would.
			lead := marker + strings.Repeat(" ", 7+barWidth+1)
			if sqlTab && wide {
				lead += blankStats
			}
			row := lead + m.st.dim.Render(truncate(l.note, w-lipgloss.Width(lead)))
			if selected {
				row = m.st.on(m.st.sel, row, w)
			}
			out = append(out, row)
			continue
		}
		lead := marker + fmt.Sprintf("%6s ", loadText(r.Total))
		rest := " "
		switch {
		case l.child && sqlTab && wide:
			rest += blankStats // a statement's call has no statistics
		case sqlTab && wide:
			rest += statCells(r)
		case support:
			rest += pad(truncate(oneLine(sanitize.String(r.SupportID)), supportWidth), supportWidth) + " "
		}
		// Names come from AWS: sanitised, then cut to the column (F8).
		room := w - lipgloss.Width(lead) - barWidth - lipgloss.Width(rest)
		switch {
		case sqlTab:
			// Coloured as the SQL detail colours it; sqlRow sanitises it
			// line by line, so a comment ends at its line as it does there.
			text := r.Text
			switch {
			case l.child:
				text = childText(text)
			case v.open != nil && r.ID == v.open.digest.ID:
				text = "▾ " + text
			}
			rest += m.st.sqlRow(text, room)
		default:
			// The other tabs' names aren't SQL.
			rest += truncate(oneLine(sanitize.String(r.Text)), room)
		}
		waits := m.partitions()
		if l.child {
			waits = stmtLabels
		}
		row := lead + m.st.bar(r, waits, top, colours) + rest
		if selected {
			// The selection fills the row, behind the wait bar's colours.
			row = m.st.on(m.st.sel, row, w)
		}
		out = append(out, row)
	}
	return m.st.scrollbar(box(out), from, room, start, len(lines))
}

// supportWidth is the Support ID column's cells on the hosts and users
// tabs.
const supportWidth = 16

func cmpDesc(a, b float64) int {
	switch {
	case a > b:
		return -1
	case a < b:
		return 1
	}
	return 0
}

// bar draws r's load as barWidth cells scaled to top, split by wait in
// the legend's colours; load beyond the listed waits is grey. It's
// measured in eighths of a cell and drawn in half cells (half). A cell
// takes the colour of the wait at the middle of its filled eighths. Any
// load at all shows as at least half a cell, and none as a dim dot.
func (s styles) bar(r aws.Row, waits []string, top float64, colours map[string]lipgloss.Style) string {
	if r.Total <= 0 || top <= 0 {
		return s.dim.Render("·") + strings.Repeat(" ", barWidth-1)
	}
	const eighths = 8
	units := func(v float64) int { return min(barWidth*eighths, int(math.Round(v/top*barWidth*eighths))) }
	total := max(1, units(r.Total))
	// Each wait's span ends where its eighths end; other's ends at total.
	type span struct {
		end   int
		style lipgloss.Style
	}
	var spans []span
	cum, heaviest, most := 0.0, -1, 0.0
	for k, w := range r.BySlice {
		if k >= len(waits) || w <= 0 {
			continue
		}
		cum += w
		if w > most {
			heaviest, most = len(spans), w
		}
		spans = append(spans, span{units(cum), s.styleFor(colours, waits[k])})
	}
	// Under half an eighth, every span rounds to none: the one eighth
	// drawn goes to the heaviest wait rather than to other's grey.
	if heaviest >= 0 && units(r.Total) == 0 {
		spans[heaviest].end = 1
	}
	spans = append(spans, span{total, s.other})
	// Cells of one span are drawn as one run.
	var b, run strings.Builder
	cur := -1
	flush := func() {
		if cur >= 0 {
			b.WriteString(spans[cur].style.Render(run.String()))
		}
		run.Reset()
	}
	cells := (total + eighths - 1) / eighths
	for c := range cells {
		filled := min(eighths, total-c*eighths)
		mid := c*eighths + filled/2 // the middle of the cell's filled part
		k := len(spans) - 1
		for i, sp := range spans {
			if mid < sp.end {
				k = i
				break
			}
		}
		if k != cur {
			flush()
			cur = k
		}
		run.WriteString(half[filled])
	}
	flush()
	return b.String() + strings.Repeat(" ", barWidth-cells)
}

// partial is a cell filled n eighths from the left.
var partial = [...]string{"", "▏", "▎", "▍", "▌", "▋", "▊", "▉", "█"}

// half is how Top SQL draws a cell filled n eighths: half a line high,
// so the bars of neighbouring rows don't touch and merge into one shape
// (a full block fills its cell top to bottom, and terminal rows have no
// space between them). No glyph is both half high and an eighth wide, so
// the end rounds to the nearest half cell, and any load shows at least
// half of one.
var half = [...]string{"", "▖", "▖", "▖", "▖", "▖", "▄", "▄", "▄"}

// noTopSQL reports whether a top-SQL failure means the engine doesn't
// report the dimension (F12), rather than that the instance is gone (F7):
// Performance Insights says InvalidArgumentException for both, so only a
// load call that answered well on the same resource tells them apart.
// While it's in flight or after it failed, the gone hint stands.
func noTopSQL(sqlErr error, load *panel[aws.Load]) bool {
	return gone(sqlErr) && load.id == noFetch && load.have && load.err == nil
}

// gone reports whether err may say the instance's resource isn't there
// (F7). The PI error shape for it is unconfirmed (see the M4 plan).
func gone(err error) bool {
	e, ok := errors.AsType[*aws.Error](err)
	return ok && e.Code == "InvalidArgumentException"
}

// errorText is how a panel states err: throttling and a missing instance
// get the spec's words (F1, F7); anything else, a denial naming its action
// included (AC22), is its own message, sanitised as AWS text is.
func errorText(err error) string {
	switch {
	case err == nil:
		return ""
	case isKind(err, aws.KindThrottled):
		return throttled
	case gone(err):
		return goneHint + " · " + sanitize.String(err.Error())
	}
	return sanitize.String(err.Error())
}

func isKind(err error, k aws.Kind) bool {
	e, ok := errors.AsType[*aws.Error](err)
	return ok && e.Kind == k
}

// loadSeries returns the chart's series, the top waits then "other", on
// the total's time axis, and their labels. A point the total lacks a time
// for can't be placed, so it's left out.
func loadSeries(l aws.Load, names []string) ([]chart.Series, []string) {
	at := make(map[int64]int, len(l.Total))
	for k, p := range l.Total {
		at[p.Time.UnixNano()] = k
	}
	values := func(points []aws.Point) []float64 {
		v := make([]float64, len(l.Total))
		for k := range v {
			v[k] = math.NaN()
		}
		for _, p := range points {
			if k, ok := at[p.Time.UnixNano()]; ok && !p.Missing {
				v[k] = p.Value
			}
		}
		return v
	}
	series := make([]chart.Series, 0, len(l.BySlice)+1)
	labels := make([]string, 0, len(l.BySlice)+1)
	for k, w := range l.BySlice {
		name := names[k]
		series = append(series, chart.Series{Label: name, Values: values(w.Points)})
		labels = append(labels, name)
	}
	series = append(series, chart.Series{Label: "other", Values: values(l.Other)})
	return series, append(labels, "other")
}

// anyPoint reports whether any of points isn't missing.
func anyPoint(points []aws.Point) bool {
	for _, p := range points {
		if !p.Missing {
			return true
		}
	}
	return false
}

// waitColours gives each wait its colour: the chart's waits in stack
// order, then any other wait top SQL names, so a wait has one colour in
// both panels. Wait names are sanitised, as the labels are.
func (s styles) waitColours(v *viewState) map[string]lipgloss.Style {
	return s.coloursFor(labelsOf(v).order)
}

// seriesOf is chart c's series and their labels (labelsFor): a series'
// label doesn't depend on the rows, which are labelled after.
func seriesOf(c *chartState) ([]chart.Series, []string) {
	return loadSeries(c.load.data, labelsFor(c, aws.Top{}, nil).series)
}

// coloursFor gives the waits in order the theme's wait colours in turn,
// and "other" its grey.
func (s styles) coloursFor(order []string) map[string]lipgloss.Style {
	c := map[string]lipgloss.Style{"other": s.other}
	for k, name := range order {
		c[name] = s.waits[k%len(s.waits)]
	}
	return c
}

func (s styles) styleFor(c map[string]lipgloss.Style, label string) lipgloss.Style {
	if s, ok := c[label]; ok {
		return s
	}
	return s.other
}

// colourCells colours a chart line by its cells' owners, a run at a
// time, tinting the cursor's bar, the columns [lo, hi).
func (s styles) colourCells(line string, owners []int, styles []lipgloss.Style, lo, hi int) string {
	in := func(x int) bool { return x >= lo && x < hi }
	cells := []rune(line)
	var b strings.Builder
	for start := 0; start < len(cells); {
		// A run is all inside the cursor's bar or all outside it, so the
		// bar alone is tinted.
		end := start + 1
		for end < len(cells) && owners[end] == owners[start] && in(end) == in(start) {
			end++
		}
		run := string(cells[start:end])
		var st lipgloss.Style
		plainRun := false
		switch o := owners[start]; {
		case o >= 0 && o < len(styles):
			st = styles[o]
		case o == chart.LineCell:
			st = s.line
		case o == chart.Grid:
			st = s.edge
		default:
			plainRun = true
		}
		switch {
		case in(start):
			// The tint goes under the cell's own colour: the bar stays.
			b.WriteString(st.Background(s.cursor.GetBackground()).Render(run))
		case plainRun:
			b.WriteString(run)
		default:
			b.WriteString(st.Render(run))
		}
		start = end
	}
	return b.String()
}

// legend names the bands in their colours in width. When the full names
// don't fit, each wait goes by its event name (IO:WalSync is WalSync),
// unless two would share one; when even those don't fit, the lightest
// waits go, "other" stays, and +N counts what went. labels are the
// waits, heaviest first, then "other"; colours are keyed by full name.
func (s styles) legend(labels []string, colours map[string]lipgloss.Style, width int, only string, events bool) (string, []legendSpan) {
	return s.legendOn(labels, colours, width, only, events, false)
}

// legendOn is legend, with the wait shown alone drawn in the focus pill
// while focused: focus is on the legend, where ←→ choose it (ADR 0021,
// amended).
func (s styles) legendOn(labels []string, colours map[string]lipgloss.Style, width int, only string, events, focused bool) (string, []legendSpan) {
	var spans []legendSpan
	draw := func(names []string, keep []int, dropped int) string {
		var items itemLine
		for _, k := range keep {
			if only != "" && labels[k] != only {
				// One wait shown alone: the others recede (B19).
				items.add(s.edge.Render("■ "+names[k]), labels[k])
				continue
			}
			name := names[k]
			if focused && labels[k] == only {
				name = s.focusPill.Render(name)
			}
			items.add(colours[labels[k]].Render("■")+" "+name, labels[k])
		}
		if dropped > 0 {
			items.add(s.dim.Render(fmt.Sprintf("+%d", dropped)), "")
		}
		spans = items.spans
		return strings.Join(items.items, "  ")
	}
	all := make([]int, len(labels))
	for k := range all {
		all[k] = k
	}
	return narrow(labels, all, only, draw, width, events), spans
}

// legendSpan is where a legend or readout line drew a series' name, its
// mark included: columns from, up to to, from the line's start.
type legendSpan struct {
	from, to int
	label    string
}

// itemLine gathers a legend line's items, joined by two spaces, and the
// columns of those that name a series (a label; "" for +n, a time or a
// total), measured as drawn, so wide characters count twice.
type itemLine struct {
	items []string
	spans []legendSpan
	col   int
}

func (l *itemLine) add(item, label string) {
	if len(l.items) > 0 {
		l.col += 2
	}
	w := lipgloss.Width(item)
	if label != "" {
		l.spans = append(l.spans, legendSpan{from: l.col, to: l.col + w, label: label})
	}
	l.items, l.col = append(l.items, item), l.col+w
}

// eventNames is each label's part after its last ":", the label itself
// when it has none or when two labels would share one.
func eventNames(labels []string) []string {
	short := make([]string, len(labels))
	count := map[string]int{}
	for k, l := range labels {
		short[k] = l[strings.LastIndex(l, ":")+1:]
		count[short[k]]++
	}
	for k := range short {
		if count[short[k]] > 1 || short[k] == "" {
			short[k] = labels[k]
		}
	}
	return short
}
