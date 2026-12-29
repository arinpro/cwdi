package tui

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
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
)

// hasSub reports whether the open panel draws a sub-tab row: Load
// analysis has none with Performance Insights off, so focus skips it.
func (m *Model) hasSub() bool {
	v := &m.view
	return v.telemetry || v.inst.PIEnabled
}

// atFirst reports whether ↑ on the panel's rows would move nowhere: the
// first row of the table, a widget in the grid's top row, the first
// event, or none of them. A full-size widget's ↑ scrolls its series
// instead, so it never is (T29).
func (m *Model) atFirst() bool {
	v := &m.view
	switch {
	case !v.telemetry:
		return v.cursor == 0
	case v.full:
		return false
	case v.onEvents:
		return v.event == 0
	}
	return v.widget < m.gridCols()
}

// setFocus moves the focus to f and offers the keys that act there.
func (m *Model) setFocus(f focusLevel) {
	m.view.focus = f
	m.syncKeys()
}

// focusKey handles the keys that move focus or act on a tab row, and
// reports whether it took msg; the rest go on as they would on the
// rows. On the rows only ↑ at the first row is its: it climbs a level.
// On a tab row, a key that acts on rows returns focus to them and then
// acts there, so a shipped key pressed after an overshooting ↑ still
// does what it did (ADR 0021). None makes a call but tab's (T27).
func (m *Model) focusKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	v := &m.view
	k := &m.keys
	if v.focus == focusRows {
		if key.Matches(msg, k.Up) && m.atFirst() {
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
		if v.focus == focusSub {
			m.setFocus(focusTop)
		}
		return nil, true
	case key.Matches(msg, k.Down):
		if v.focus == focusTop && m.hasSub() {
			m.setFocus(focusSub)
		} else {
			m.setFocus(focusRows)
		}
		return nil, true
	case key.Matches(msg, k.Tab), key.Matches(msg, k.TabBack):
		by := 1
		if key.Matches(msg, k.TabBack) {
			by = -1
		}
		return m.cycleRow(by), true
	case key.Matches(msg, k.Return):
		m.setFocus(focusRows)
		return nil, true
	case key.Matches(msg, k.Open), key.Matches(msg, k.Scope), key.Matches(msg, k.Expand),
		key.Matches(msg, k.Filter), key.Matches(msg, k.Sort), key.Matches(msg, k.SortBack),
		key.Matches(msg, k.Copy), key.Matches(msg, k.Top), key.Matches(msg, k.Bottom),
		key.Matches(msg, k.TabNum), key.Matches(msg, k.PanelTab):
		m.setFocus(focusRows) // then on to the rows' handling
	}
	return nil, false
}

// cycleRow moves the focused tab row's open tab by steps: on the top
// row, between the panels; on the sub row, along the open panel's tabs,
// as tab does on the rows. Focus stays on the row.
func (m *Model) cycleRow(by int) tea.Cmd {
	v := &m.view
	switch {
	case v.focus == focusTop:
		return m.switchPanel(!v.telemetry) // two panels: either way is the other
	case v.telemetry:
		return m.openTelemetryTab(!v.onEvents)
	}
	return m.switchTab(m.nextTab(by))
}
