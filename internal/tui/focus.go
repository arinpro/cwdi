package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
)

// focusLevel is where the instance screen's panel has focus (R3 spec
// T29, ADR 0021): its rows, the open panel's tab row, or the top row
// with Load analysis and Telemetry. The rows are the zero value, so a
// new view starts there.
type focusLevel int

const (
	focusRows focusLevel = iota
	focusSub
	focusTop
	// focusLegend is the load chart's legend, above the top row: ←→
	// choose a wait there, as w and W do.
	focusLegend
)

// hasSub reports whether the open panel draws a sub-tab row: Load
// analysis has none with Performance Insights off, so focus skips it.
func (m *Model) hasSub() bool {
	v := &m.view
	return v.telemetry || v.inst.PIEnabled
}

// atFirst reports whether ↑ on the panel's rows would move nowhere: the
// first row of the table, a widget in the grid's top row, the first
// event, or none of them; a full-size widget with a series on its
// legend's first line chosen, or none (in blocks, its bands scrolled to
// the top), as the grid's top row climbs (T29).
func (m *Model) atFirst() bool {
	v := &m.view
	switch {
	case !v.telemetry:
		return v.cursor == 0
	case v.full && m.chartMode() == modeBlocks:
		return v.fullTop == 0
	case v.full && v.fullSel >= 0 && v.fullSel < len(v.fullPlaces):
		// The first series' line, not 0: the cursor's time can fill the
		// legend's first line alone (T29).
		return v.fullPlaces[v.fullSel].line == v.fullPlaces[0].line
	case v.full:
		return v.fullSel <= 0 // not drawn yet: a line is a series
	case v.onEvents:
		return v.event == 0
	}
	return v.widget < m.gridCols()
}

// tabRowsLive reports whether the tab rows are on screen and take
// input: not while the view is looked up, the range is refused (only its
// error is drawn, B6) or the picker replaces the panel, nor, with
// Performance Insights on, while the dimensions are still asked for,
// when the keys wait too (D21).
func (m *Model) tabRowsLive() bool {
	v := &m.view
	return m.screen == screenInstance && v.describeID == noFetch && v.rangeErr == nil && v.picker == nil &&
		(!v.inst.PIEnabled || v.keep == nil)
}

// focus is where keys and drawing take the focus to be: the stored one
// while the tab rows are live, else the rows. A view opens on a tab row,
// and a range change keeps it there, while the dimensions may still be
// asked for or the range refused; then the tab rows take no keys (D21,
// B6), so nothing may act or be drawn as if they had focus. The stored
// focus comes back once they're live.
func (m *Model) focus() focusLevel {
	switch {
	case !m.tabRowsLive():
		return focusRows
	case m.view.focus == focusLegend && !m.legendLive():
		// The legend went (a refresh failed or came back empty): its
		// keys act as the top row's until it's drawn again.
		return focusTop
	}
	return m.view.focus
}

// legendLive reports whether the load chart draws a legend whose series
// ←→ can choose between: while it has load to draw (ADR 0021, amended).
func (m *Model) legendLive() bool {
	// As loadPanel draws it: a slice with load but no series of its own
	// draws "no <slice> data" instead (F1), with nothing to highlight.
	v := &m.view
	return m.loadDrawn() && (len(v.load.data.BySlice) > 0 || v.slice == aws.GroupWaits)
}

// setFocus moves the focus to f and offers the keys that act there.
func (m *Model) setFocus(f focusLevel) {
	m.view.focus = f
	m.syncKeys()
}

// tabBarWidth is the room the panel's border gives its tab row: the
// box's width less its corners, title padding and a dash or two.
func (m *Model) tabBarWidth() int { return m.width - 8 }

// titleOffset is the cells before a box's title: "╭─ " (or "╭› ").
const titleOffset = 3

// startFocus is where a view's focus starts, as the console's does: on
// the open panel's tab row, Top SQL highlighted; with Performance
// Insights off Load analysis has none, so on the top row (T29).
func startFocus(i aws.Instance) focusLevel {
	if i.PIEnabled {
		return focusSub
	}
	return focusTop
}

// focusKey handles the keys that move focus or act on a tab row, and
// reports whether it took msg; the rest go on as they would on the
// rows. On the rows only ↑ at the first row is its: it climbs a level.
// On a tab row ←→ step its tabs while the chart's cursor is hidden; a
// key that acts on rows, ←→ with the cursor shown among them, returns
// focus to them and then acts there, but enter and +/-, which act on
// the selected row a tab row's focus doesn't draw, only return it; and
// every other key, esc included, works as on the rows (ADR 0021,
// amended). None makes a call but a tab change's (T27).
func (m *Model) focusKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	k := &m.keys
	if m.focus() == focusRows {
		if key.Matches(msg, k.Up) && m.atFirst() && m.tabRowsLive() {
			// A full-size widget's chosen series is a hover, as the
			// console's: it ends as focus leaves the legend (T6).
			m.view.fullSel = -1
			if m.hasSub() {
				m.setFocus(focusSub)
			} else {
				m.setFocus(focusTop)
			}
			return nil, true
		}
		return nil, false
	}
	switch {
	case key.Matches(msg, k.Up):
		switch {
		case m.focus() == focusSub:
			m.setFocus(focusTop)
		case m.focus() == focusTop && m.legendLive():
			// As a tab row's focus highlights a tab, the legend's shows a
			// wait: the one chosen, else the first, as w would choose.
			m.view.legendWas, m.view.legendRow = m.view.only, m.cursorRow()
			if m.view.only == "" {
				m.chooseWait(1)
			}
			m.setFocus(focusLegend)
		}
		return nil, true
	case key.Matches(msg, k.Down) && m.focus() == focusLegend:
		// Leaving ends the hover: what showed before ↑ shows again, if
		// the chart still draws it; a refresh meanwhile may have dropped
		// it while keeping the one highlighted.
		id, was := m.view.legendRow, m.view.legendWas
		if _, labels := seriesOf(&m.view.chartState); !slices.Contains(labels, was) {
			was = ""
		}
		m.view.only = was
		m.keepCursorOn(id)
		m.setFocus(focusTop)
		return nil, true
	case (key.Matches(msg, k.Left) || key.Matches(msg, k.Right)) && m.focus() == focusLegend:
		// On the legend ←→ move the chosen wait, even while the cursor
		// shows (focus is on the legend, not the chart), stopping at the
		// ends as a tab row does, so one is always highlighted.
		by := 1
		if key.Matches(msg, k.Left) {
			by = -1
		}
		_, labels := seriesOf(&m.view.chartState)
		if k := slices.Index(labels, m.view.only); k < 0 || k+by >= 0 && k+by < len(labels) {
			m.chooseWait(by)
		}
		return nil, true
	case key.Matches(msg, k.Down):
		if m.focus() == focusTop && m.hasSub() {
			m.setFocus(focusSub)
		} else {
			m.setFocus(focusRows)
		}
		return nil, true
	case (key.Matches(msg, k.Left) || key.Matches(msg, k.Right)) && m.view.cursorOn:
		m.setFocus(focusRows) // a shown cursor has them first: on to move it
	case key.Matches(msg, k.Left), key.Matches(msg, k.Right):
		by := 1
		if key.Matches(msg, k.Left) {
			by = -1
		}
		return m.stepRow(by), true
	case key.Matches(msg, k.Open), key.Matches(msg, k.Expand):
		// They act on the selected row, which a tab row's focus doesn't
		// draw: the first only enters the rows and shows it (T29, amended).
		m.setFocus(focusRows)
		return nil, true
	case key.Matches(msg, k.Filter), key.Matches(msg, k.Sort), key.Matches(msg, k.SortBack),
		key.Matches(msg, k.Top), key.Matches(msg, k.Bottom),
		key.Matches(msg, k.TabNum), key.Matches(msg, k.PanelTab),
		key.Matches(msg, k.Cursor) && !m.view.cursorOn: // the cursor takes ←→, as a click on the chart
		m.setFocus(focusRows) // then on to the rows' handling
	}
	return nil, false
}

// stepRow moves the focused tab row's open tab one back (by -1) or on
// (1), stopping at the row's ends as the console's arrows do: on the top
// row between the panels, on the sub row along the open panel's tabs.
// Focus stays on the row; a step past an end does nothing. The top row
// and Telemetry's have two tabs, so → opens the second and ← the first,
// and opening the open one does nothing.
func (m *Model) stepRow(by int) tea.Cmd {
	v := &m.view
	switch {
	case m.focus() == focusTop:
		return m.switchPanel(by > 0)
	case v.telemetry:
		return m.openTelemetryTab(by > 0)
	default:
		tabs := m.offered()
		if k := slices.Index(tabs, v.tab) + by; k >= 0 && k < len(tabs) {
			return m.switchTab(tabs[k])
		}
	}
	return nil
}

// tabSpan is where a tab sits in a drawn tab row, in cells from the
// row's start, from inclusive and to exclusive, and which tab it is:
// for the top row 0 Load analysis and 1 Telemetry, for Load analysis's
// row its aws.Group, for Telemetry's 0 Metrics and 1 Events. Rows return
// their spans from the code that draws them, so a click reads the layout
// the screen shows (T30).
type tabSpan struct{ from, to, tab int }

// openTabStyle is how a tab row draws its open tab: bright with focus on
// the row, else grey (T29).
func (m *Model) openTabStyle(row focusLevel) lipgloss.Style {
	if m.focus() == row {
		return m.st.focusPill
	}
	return m.st.tabPill
}

// tabRowParts joins a tab row's names, the open one in style open and
// the rest dim, sep apart, and says where each sits.
func (m *Model) tabRowParts(names []string, open int, openStyle lipgloss.Style, sep string) (string, []tabSpan) {
	var b strings.Builder
	spans := make([]tabSpan, 0, len(names))
	x := 0
	for k, name := range names {
		if k > 0 {
			b.WriteString(m.st.dim.Render(sep))
			x += lipgloss.Width(sep)
		}
		style := m.st.dim
		if k == open {
			style = openStyle
		}
		cell := " " + name + " "
		b.WriteString(style.Render(cell))
		spans = append(spans, tabSpan{from: x, to: x + lipgloss.Width(cell), tab: k})
		x += lipgloss.Width(cell)
	}
	return b.String(), spans
}

// topRow is the line between the load chart and the panel: Load
// analysis and Telemetry, the open one a pill, with a › before them when
// the row has focus (R3 spec T1, T29).
func (m *Model) topRow() (string, []tabSpan) {
	open := 0
	if m.view.telemetry {
		open = 1
	}
	row, spans := m.tabRowParts([]string{"DB Load Analysis", "Database Telemetry"}, open, m.openTabStyle(focusTop), " ")
	mark := " "
	if m.focus() == focusTop {
		mark = m.st.accent.Render("›")
	}
	for k := range spans {
		spans[k].from++
		spans[k].to++
	}
	// Padded to the width, as every line under the header is, so an
	// overlay such as the help keeps the screen's shape.
	return pad(mark+row, m.width), spans
}

// panelBox frames the panel under the chart in n lines, its tab row as
// title: its border takes the accent while focus is on its rows, and the
// title its › while focus is on the row (T29).
func (m *Model) panelBox(n int, title string, body []string) []string {
	f := m.focus()
	return m.st.tabBox(m.width, n, title, body, f == focusRows, f == focusSub)
}

// syncTabRowKeys offers ←→ on a focused tab row and names in the key
// bar where ↑ and ↓ go from it (T29): the bar shows only those, esc, ?
// and q. With
// Performance Insights off, Load analysis's rows are none, so ↑ there
// names the tab rows it reaches.
func (m *Model) syncTabRowKeys(onView, piOff bool) {
	v := &m.view
	k := &m.keys
	k.tabRow = onView && m.focus() != focusRows
	k.Down.SetHelp("", "")
	if piOff && !v.telemetry && m.focus() == focusRows && m.tabRowsLive() {
		k.Up.SetHelp("↑", "tabs")
	}
	if !k.tabRow {
		return
	}
	all := sliceInfos[v.slice].all
	k.Up.SetHelp("", "")
	switch {
	case m.focus() == focusSub:
		k.Up.SetHelp("↑", "top tabs")
	case m.focus() == focusTop && m.legendLive():
		k.Up.SetHelp("↑", all)
	}
	k.Down.SetHelp("↓", "rows")
	switch {
	case m.focus() == focusLegend:
		k.Down.SetHelp("↓", "tabs")
	case m.focus() == focusTop && m.hasSub():
		k.Down.SetHelp("↓", "sub-tabs")
	}
	k.Left.SetEnabled(true)
	k.Right.SetEnabled(true)
	k.Up.SetEnabled(true)
	k.Down.SetEnabled(true)
	k.Left.SetHelp("←→", "tabs")
	switch {
	case m.focus() == focusLegend:
		k.Left.SetHelp("←→", all)
	case v.cursorOn:
		k.Left.SetHelp("←→", "cursor")
	}
}
