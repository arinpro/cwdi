package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/tui/sanitize"
)

// wheelLines is how far the wheel scrolls the SQL detail.
const wheelLines = 3

// mouse handles the wheel and the left button. The wheel moves as the
// arrows do, or scrolls the detail; a click selects a row on the list or
// in top SQL, and a click on the selected row acts on it, as Enter does.
// While something takes the keys (the help, the picker, a filter being
// typed) the mouse does nothing, so it can't act behind it.
func (m *Model) mouse(msg tea.MouseMsg) tea.Cmd {
	if m.tooSmallNow() || m.showHelp ||
		(m.screen == screenList && m.list.filtering) ||
		(m.screen == screenInstance && (m.view.picker != nil || m.view.filtering)) {
		return nil
	}
	switch msg := msg.(type) {
	case tea.MouseWheelMsg:
		code := tea.KeyDown
		if msg.Button == tea.MouseWheelUp {
			code = tea.KeyUp
		} else if msg.Button != tea.MouseWheelDown {
			return nil
		}
		if m.screen == screenInstance {
			// The wheel moves through the rows, never to the tab rows:
			// from a tab row its first tick only returns focus to the
			// rows, showing the selection where it was (T30).
			if m.view.focus != focusRows {
				m.setFocus(focusRows)
				return nil
			}
			if code == tea.KeyUp && m.atFirst() {
				return nil
			}
		}
		if m.screen == screenSQL {
			by := wheelLines
			if code == tea.KeyUp {
				by = -by
			}
			m.detail.scrollBy(by)
			return nil
		}
		_, cmd := m.handleKey(tea.KeyPressMsg{Code: code})
		return cmd
	case tea.MouseClickMsg:
		// The box's side borders aren't part of its rows.
		if msg.Button == tea.MouseLeft && msg.X > 0 && msg.X < m.width-1 {
			if m.chartClick(msg.X, msg.Y) {
				// The cursor shows and takes ←→, so focus goes to the
				// rows: a tab row keeping it would step its tabs (T30).
				// A detail's chart has no rows or tab rows.
				if m.screen == screenInstance {
					m.setFocus(focusRows)
				}
				return nil
			}
			if m.loadLegendClick(msg.X, msg.Y) {
				if m.focus() == focusLegend {
					// A click keeps the series, as enter does, so ↓ can't
					// undo it (ADR 0021, amended).
					m.setFocus(focusRows)
				}
				return nil
			}
			if cmd, ok := m.tabClick(msg.X, msg.Y); ok {
				return cmd
			}
			if m.screen == screenInstance && m.view.telemetry {
				// Never click: Load analysis's table is hidden (T30).
				return m.telemetryClick(msg.X, msg.Y)
			}
			return m.click(msg.Y)
		}
	}
	return nil
}

// click selects the row drawn on screen line y, or opens it if it's
// selected already. Rows are one line each under the cursor's marker,
// so the row is the cursor's plus y's distance from the marker; line y
// must start as that row does (its identifier, or its load), which rules
// out headers, borders, the chart and the key bar. It reads
// the screen render draws, so View keeps no state for it.
func (m *Model) click(y int) tea.Cmd {
	var cursor *int
	var labels []string
	switch {
	case m.screen == screenList:
		cursor = &m.list.cursor
		// fit can cut an identifier, but never below minColumn, so the
		// cells before its ellipsis always show.
		for _, r := range m.list.visible() {
			id := []rune(sanitize.String(r.ID))
			labels = append(labels, string(id[:min(len(id), minColumn[colID]-1)]))
		}
	case m.screen == screenInstance && m.view.inst.PIEnabled:
		cursor = &m.view.cursor
		// Every row starts with its load, as no other line does; a note
		// with its text.
		for _, l := range m.lines() {
			if l.note != "" {
				labels = append(labels, l.note)
				continue
			}
			labels = append(labels, loadText(l.row.Total))
		}
	default:
		return nil
	}
	// The rows are found by the selection's ›, which is drawn only while
	// they have focus (T29): draw them as if they had, which moves
	// nothing on screen, to find where the click is.
	held := m.view.focus
	m.view.focus = focusRows
	lines := strings.Split(ansi.Strip(m.render()), "\n")
	m.view.focus = held
	marker := -1
	for i, l := range lines {
		// The marker starts a row, inside the box's border: statement
		// text can hold a › too.
		// The top tab row's › (T29) sits outside any box.
		if strings.HasPrefix(l, "│") && strings.HasPrefix(strings.TrimLeft(l, " │"), "›") {
			marker = i
			break
		}
	}
	row := *cursor + y - marker
	// The line clicked must start the way that row does, after the
	// border and the marker: its identifier, or its load.
	if marker < 0 || y < 0 || y >= len(lines) || row < 0 || row >= len(labels) ||
		!strings.HasPrefix(strings.TrimLeft(lines[y], " │›◆"), labels[row]) { // ◆: the scoped row
		return nil
	}
	fromTab := m.focus() != focusRows
	if m.screen == screenInstance {
		m.setFocus(focusRows) // a click on a row (T30)
	}
	// From a tab row the selection isn't drawn: a click only selects,
	// even on the selected row (T30, amended).
	if row == *cursor && !fromTab {
		_, cmd := m.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
		return cmd
	}
	*cursor = row
	return nil
}

// telemetryClick selects the widget or event drawn at x, y in Telemetry's
// box, or opens it if it's selected already, as enter does (T30): a
// widget full size, an event's moment under the chart's cursor. On a
// full-size widget, a click on a legend item chooses its series (T6).
// A click between widgets, on a note or on a border does nothing. It
// finds the box on the screen render draws and lays it out as
// telemetryPanel does.
func (m *Model) telemetryClick(x, y int) tea.Cmd {
	v := &m.view
	lines := strings.Split(ansi.Strip(m.render()), "\n")
	if v.full {
		if m.legendClick(lines, x, y) {
			m.setFocus(focusRows) // a click on a widget's legend (T30)
		}
		return nil
	}
	top, bottom := -1, -1
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "╭"):
			top, bottom = i, -1
		case strings.HasPrefix(l, "╰") && top >= 0 && bottom < 0:
			bottom = i
		}
	}
	// Telemetry's box is the last on screen: the picker and the help,
	// which draw under or over it, take no clicks.
	if top < 0 || bottom < 0 {
		return nil
	}
	n, rel := bottom-top+1, y-top-1 // rel: the body line clicked
	// From a tab row the selection isn't drawn: a click only selects,
	// even the selected widget or event (T30, amended).
	fromTab := m.focus() != focusRows
	open := func() tea.Cmd {
		_, cmd := m.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
		return cmd
	}
	if v.onEvents {
		notes, room, start := m.eventsLayout(n)
		k := start + rel - len(notes)
		if rel < len(notes) || rel-len(notes) >= room || k >= len(m.shownEvents()) {
			return nil
		}
		m.setFocus(focusRows) // a click on an event (T30)
		if k == v.event && !fromTab {
			return open()
		}
		v.event = k
		return nil
	}
	notes := len(m.telemetryStatus())
	g := m.gridAt(n, notes)
	rel -= notes
	col, in := (x-2)/(g.width+1), (x-2)%(g.width+1) // past the border and padding
	k := (g.top+rel/g.height)*g.cols + col
	if rel < 0 || rel >= g.body || x < 2 || in >= g.width || col >= g.cols || k >= len(m.widgets()) {
		return nil
	}
	m.setFocus(focusRows) // a click on a widget (T30)
	if k == v.widget && !fromTab {
		return open()
	}
	v.widget = k
	return nil
}

// legendClick chooses the series whose legend item is drawn at x, y in
// the Braille full view, or clears the choice if it's chosen already, as
// the console's legend toggles (T6). lines are the screen render draws:
// an item is a line under the time axis, from its mark (■ or □, after
// the border's padding or two spaces) to the next item's, or the "+N";
// the series is the one whose label the item starts with, the longest
// if some are prefixes of others. A click elsewhere does nothing; it
// reports whether the click was on an item.
func (m *Model) legendClick(lines []string, x, y int) bool {
	v := &m.view
	specs := m.widgetSpecs(m.widgets())
	if v.widget >= len(specs) || y < 0 || y >= len(lines) {
		return false
	}
	axis := -1
	for i := y - 1; i >= 0 && !strings.HasPrefix(lines[i], "╭"); i-- {
		if strings.Contains(lines[i], "┬") {
			axis = i
			break
		}
	}
	line := []rune(lines[y])
	if axis < 0 || x >= len(line) { // blocks draws its axis under its bands
		return false
	}
	starts := func(i int) bool {
		return i+1 < len(line) && (line[i] == '■' || line[i] == '□') && line[i+1] == ' ' &&
			(i == 2 || i >= 2 && string(line[i-2:i]) == "  ")
	}
	from := x
	for from >= 0 && !starts(from) {
		from--
	}
	if from < 0 {
		return false
	}
	to := from + 1
	for to < len(line) && !starts(to) && !strings.HasPrefix(string(line[to:]), "  +") {
		to++
	}
	item := strings.TrimRight(string(line[from+2:to]), " │┃")
	if x >= from+2+len([]rune(item)) {
		return false // the gap after it
	}
	switch pick := itemSeries(item, specs[v.widget].Series); {
	case pick < 0:
		return false
	case pick == v.fullSel:
		v.fullSel = -1
	default:
		v.fullSel = pick
	}
	return true
}

// itemSeries is the series a legend item names, after its mark: the one
// whose label it is, or starts with before a space and its value, or
// which starts with it when it's cut with …; the longest label, so "Read
// IOPS 3" is Read IOPS's, not Read's. -1 for none.
func itemSeries(item string, series []widgetSeries) int {
	pick, best := -1, -1
	cut, cutOff := strings.CutSuffix(item, "…")
	for k, se := range series {
		label := sanitize.String(se.Label)
		if (item == label || strings.HasPrefix(item, label+" ") || cutOff && strings.HasPrefix(label, cut)) && len(label) > best {
			pick, best = k, len(label)
		}
	}
	return pick
}

// tabClick opens the tab drawn at x, y in either tab row, as tab to it
// would (T27's calls), and puts focus on the rows (T30). It reports
// whether y is a tab row: a click there between tabs does nothing. It
// finds the top row on the screen render draws, by its text, and lays
// the rows out with the code that draws them.
func (m *Model) tabClick(x, y int) (tea.Cmd, bool) {
	v := &m.view
	if !m.tabRowsLive() {
		return nil, false
	}
	lines := strings.Split(ansi.Strip(m.render()), "\n")
	row, _ := m.topRow()
	want := ansi.Strip(row)
	top := -1
	for i, l := range lines {
		if l == want {
			top = i
			break
		}
	}
	if top < 0 || (y != top && (y != top+1 || !m.hasSub())) {
		return nil, false
	}
	hit := func(spans []tabSpan, from int) (int, bool) {
		for _, s := range spans {
			if x >= from+s.from && x < from+s.to {
				return s.tab, true
			}
		}
		return 0, false
	}
	var cmd tea.Cmd
	// Focus goes to the row clicked, its tab highlighted, as in the
	// console; ↓ or a click on a row enters the rows (T30, amended).
	f := focusSub
	switch {
	case y == top:
		f = focusTop
		_, spans := m.topRow()
		k, ok := hit(spans, 0)
		if !ok {
			return nil, true
		}
		cmd = m.switchPanel(k == 1)
	case v.telemetry:
		_, spans := m.telemetryTabSpans(len(m.widgets()))
		k, ok := hit(spans, titleOffset)
		if !ok {
			return nil, true
		}
		cmd = m.openTelemetryTab(k == 1)
	default:
		_, spans := m.tabBarSpans(m.tabBarWidth())
		k, ok := hit(spans, titleOffset)
		if !ok {
			return nil, true
		}
		if g := aws.Group(k); g != v.tab {
			cmd = m.switchTab(g)
		}
	}
	m.setFocus(f)
	return cmd, true
}

// loadLegendClick shows alone the series whose name is clicked in the
// load chart's legend, or in the cursor's readout there, or all again
// when it's shown alone already: as w steps to it (D3), and as the
// console's legend toggles. It reports whether the click was on a name.
// The legend is the line two under the chart's tick line, and the names
// are where the frame drew them (legendAt).
func (m *Model) loadLegendClick(x, y int) bool {
	c := m.chartOnScreen()
	if c == nil || !m.keys.Wait.Enabled() { // as w: only where it's offered
		return false
	}
	lines := strings.Split(ansi.Strip(m.render()), "\n") // and legendAt with it
	axis := -1
	for i, l := range lines {
		if strings.Contains(l, "Database load") {
			for j := i + 1; j < len(lines) && axis < 0; j++ {
				if strings.Contains(lines[j], "┬") {
					axis = j
				}
			}
			break
		}
	}
	if axis < 0 || y != axis+2 {
		return false
	}
	col := x - 2 // the box's border and padding
	k := slices.IndexFunc(c.legendAt, func(s legendSpan) bool { return col >= s.from && col < s.to })
	if k < 0 {
		return false
	}
	// The instance's rows change, as w's: the cursor stays on its
	// statement if listed. A detail's chart changes no rows, so there it
	// stays where it is.
	id := m.cursorRow()
	if label := c.legendAt[k].label; m.focus() == focusLegend {
		c.only = label // from the legend a click keeps it, as enter does
	} else {
		c.toggleOnly(label)
	}
	m.keepCursorOn(id)
	return true
}
