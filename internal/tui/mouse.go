package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/arinpro/cwdi/internal/tui/sanitize"
)

// wheelLines is how far the wheel scrolls the SQL detail.
const wheelLines = 3

// mouse handles the wheel and the left button. The wheel moves as the
// arrows do, or scrolls the detail; a click selects a row on the list or
// in top SQL, and a click on the selected row opens it, as Enter does.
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
				return nil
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
	lines := strings.Split(ansi.Strip(m.render()), "\n")
	marker := -1
	for i, l := range lines {
		// The marker starts a row, inside the box's border: statement
		// text can hold a › too.
		if strings.HasPrefix(strings.TrimLeft(l, " │"), "›") {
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
	if row == *cursor {
		_, cmd := m.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
		return cmd
	}
	*cursor = row
	return nil
}
