package tui

import (
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/timerange"
)

// expansion is the SQL tab's expanded digest, as it was when expanded,
// and its statements (spec D13, D14). They're kept only while it stays
// expanded: collapsing drops them.
type expansion struct {
	digest aws.Row
	stmts  panel[aws.Top]
	// stale says a refresh or slice change skipped the call while the
	// filter or w hid the digest: it's made once the digest shows again.
	stale bool
}

// stmtsResult is a Statements call's answer.
type stmtsResult struct {
	top aws.Top
	err error
}

// The notes an expanded digest shows in place of, or under, its
// statements.
const (
	noteLoading = "loading statements…"
	noteEmpty   = "no statements captured for this digest" // F10
	noteFailed  = "can't list statements: "
	noteNone    = "no statement has load in "   // under w
	noteUnsplit = "statements don't split out " // under w
)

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
	v := &m.view
	rows := m.rows()
	out := make([]tabLine, 0, len(rows))
	for _, r := range rows[:min(len(rows), maxRows)] { // the call's limit
		out = append(out, tabLine{row: r})
		if v.open == nil || r.ID != v.open.digest.ID { // only ever the SQL tab's
			continue
		}
		p := &v.open.stmts
		// Under w they follow the series as the digest does (D3).
		children := m.following(sortedRows(p.data), labelsOf(v).stmts)
		for _, c := range children {
			out = append(out, tabLine{row: c, child: true})
		}
		gone := m.unsplitIn(labelsOf(v).stmts)
		switch {
		case gone != "" && len(p.data.Rows) > 0 && p.err == nil:
			out = append(out, tabLine{note: noteUnsplit + gone})
		case len(children) == 0 && len(p.data.Rows) > 0 && p.err == nil:
			out = append(out, tabLine{note: noteNone + v.only})
		case p.err != nil:
			out = append(out, tabLine{note: noteFailed + errorText(p.err)})
		case !p.have:
			out = append(out, tabLine{note: noteLoading})
		case len(p.data.Rows) == 0:
			out = append(out, tabLine{note: noteEmpty})
		}
	}
	return out
}

// expand opens the digest under the cursor into its statements with one
// call over the rows' range, collapsing any other (D13, D14); on the open
// digest it does nothing.
func (m *Model) expand() tea.Cmd {
	v := &m.view
	l, ok := m.lineAt()
	if !ok || !expandable(v, l) || v.open != nil && v.open.digest.ID == l.row.ID {
		return nil
	}
	b, ok := m.switchBounds()
	if !ok {
		return nil // no call can start, so it isn't shown loading
	}
	m.collapse()
	v.open = &expansion{digest: l.row, stmts: panel[aws.Top]{id: noFetch}}
	return m.fetchStatements(b)
}

// collapse closes the expanded digest, if any, dropping its statements
// and cancelling their call; the cursor goes to the digest. No call.
func (m *Model) collapse() {
	v := &m.view
	if v.open == nil {
		return
	}
	at := m.cursorRow()
	if l, ok := m.lineAt(); ok && (l.child || l.note != "") {
		at = rowKey(v.open.digest)
	}
	m.finish(v.open.stmts.id)
	v.open = nil
	m.keepCursorOn(at)
}

// expandable says whether + acts on l: a digest of the SQL tab.
func expandable(v *viewState, l tabLine) bool {
	return v.tab == aws.GroupSQL && !l.child && l.note == ""
}

// collapsible says whether - acts on l: the expanded digest, one of its
// statements, or its note.
func collapsible(v *viewState, l tabLine) bool {
	return v.open != nil && (l.child || l.note != "" || l.row.ID == v.open.digest.ID)
}

// fetchStatements starts the expanded digest's call over b, split by the
// open slice (D14). The statements drawn meanwhile stay.
func (m *Model) fetchStatements(b timerange.Bounds) tea.Cmd {
	v := &m.view
	v.open.stale = false // this call is the one a hidden digest skipped
	insights := m.cfg.Insights
	q := aws.StatementsQuery{ResourceID: v.inst.ResourceID, Digest: v.open.digest.ID, Slice: wire(v.slice), Start: b.Start, End: b.End, Period: b.Period}
	var cmd tea.Cmd
	v.open.stmts.id, cmd = m.fetch(func(ctx context.Context) tea.Msg {
		t, err := insights.Statements(ctx, q)
		return stmtsResult{top: t, err: err}
	})
	return cmd
}

// stmtsSettled records the statements' answer, the cursor kept on its
// line.
func (m *Model) stmtsSettled(id int, r stmtsResult) {
	v := &m.view
	if v.open == nil || id != v.open.stmts.id {
		return
	}
	at := m.cursorRow()
	if l, ok := m.lineAt(); ok && l.note != "" {
		at = rowKey(v.open.digest) // the note may go with this answer
	}
	v.open.stmts.settle(r.top, r.err, m.cfg.Now())
	m.keepCursorOn(at)
}

// openListed collapses the expanded digest once a rows answer no longer
// lists it: its statements have nothing to sit under. The filter or w
// only hiding it keeps it open (D21).
func (m *Model) openListed() {
	v := &m.view
	if v.open != nil && !slices.ContainsFunc(v.top.data.Rows, func(r aws.Row) bool { return r.ID == v.open.digest.ID }) {
		m.collapse()
	}
}

// openShown says whether the tab draws the expanded digest now.
func (m *Model) openShown() bool {
	rows := m.rows()
	return slices.ContainsFunc(rows[:min(len(rows), maxRows)], func(r aws.Row) bool { return r.ID == m.view.open.digest.ID })
}

// statementsFor is the statements call a refresh or slice change makes
// over b: none while the digest is hidden, as nobody would see it.
func (m *Model) statementsFor(b timerange.Bounds) tea.Cmd {
	v := &m.view
	if v.open == nil {
		return nil
	}
	if !m.openShown() {
		v.open.stale = true
		return nil
	}
	return m.fetchStatements(b)
}

// shownAgain makes the call a hidden digest skipped, once it shows.
func (m *Model) shownAgain() tea.Cmd {
	v := &m.view
	if m.screen != screenInstance || v.open == nil || !v.open.stale || !m.openShown() {
		return nil
	}
	b, ok := m.switchBounds()
	if !ok {
		return nil
	}
	v.open.stale = false
	return m.fetchStatements(b)
}

// digestNumber is the place among the rows of the cursor's digest, or of
// the digest whose statement or note it is on, counted from 1.
func (m *Model) digestNumber() int {
	n := 0
	for k, l := range m.lines() {
		if !l.child && l.note == "" {
			n++
		}
		if k == m.view.cursor {
			break
		}
	}
	return n
}

// childText is how a statement's line reads after its bar.
func childText(text string) string { return "↳ " + strings.TrimSpace(text) }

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
