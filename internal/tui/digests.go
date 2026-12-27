package tui

import "github.com/arinpro/cwdi/internal/aws"

// tabLine is one line of the open tab under the cursor: a row, or, under
// an expanded digest, one of its statements or a note about them (spec
// D13).
type tabLine struct {
	row   aws.Row
	child bool   // a statement of the expanded digest
	note  string // set on a note line, which has no row
}

// lines is the open tab's rows, in m.rows' order, with the expanded
// digest's statements under it. The row cursor counts these.
func (m *Model) lines() []tabLine {
	rows := m.rows()
	out := make([]tabLine, 0, len(rows))
	for _, r := range rows {
		out = append(out, tabLine{row: r})
	}
	return out
}

// lineKey tells l from the tab's other lines: a statement's db.sql id
// and a note are kept apart from the rows' keys.
func lineKey(l tabLine) string {
	switch {
	case l.note != "":
		return "\x02note"
	case l.child:
		return "\x01" + l.row.ID
	}
	return rowKey(l.row)
}

// lineAt is the line under the cursor, if any.
func (m *Model) lineAt() (tabLine, bool) {
	lines := m.lines()
	if m.view.cursor < len(lines) {
		return lines[m.view.cursor], true
	}
	return tabLine{}, false
}
