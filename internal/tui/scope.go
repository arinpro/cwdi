package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/tui/sanitize"
)

// scoped is the row the chart is narrowed to (spec D9), as it was when
// scoped: its ID and Support ID make the filter, its name the line.
type scoped struct {
	tab aws.Group
	row aws.Row
}

// query is s as the chart's call takes it; the zero Scope for none.
func (s *scoped) query() aws.Scope {
	if s == nil {
		return aws.Scope{}
	}
	return aws.Scope{Group: s.tab, Key: s.row.ID, SupportID: s.row.SupportID}
}

// toggleScope scopes the chart to the row under the cursor, or clears the
// scope when that row is the scoped one (D9).
func (m *Model) toggleScope() tea.Cmd {
	v := &m.view
	l, ok := m.lineAt()
	if !ok || !scopable(l) {
		return nil
	}
	row := l.row
	if v.scope != nil && rowKey(v.scope.row) == rowKey(row) {
		return m.setScope(nil)
	}
	return m.setScope(&scoped{tab: v.tab, row: row})
}

// setScope narrows the chart to s, or widens it again for nil, as D21's
// scope row: one chart call over the range the last refresh asked for;
// the tab's rows, the filter, the cursors and the slice are kept, and w
// while its series is still there.
func (m *Model) setScope(s *scoped) tea.Cmd {
	v := &m.view
	v.scope = s
	cmd := m.restartChart()
	m.syncKeys()
	return cmd
}

// restartChart cancels the chart's call and starts it again from empty,
// as its series are another scope's or slice's: over the range the last
// refresh asked for, so it matches the rows. The vCPU question in flight
// carries over to the new call (D4); a slice probe doesn't, as a scoped
// refusal, or one just after, may be the scope's (D17).
func (m *Model) restartChart() tea.Cmd {
	v := &m.view
	asking := v.askedLoad && v.load.id != noFetch
	m.finish(v.load.id)
	v.load = panel[aws.Load]{id: noFetch}
	v.askedLoad = asking
	b, ok := m.switchBounds()
	if !ok {
		return nil
	}
	return m.fetchLoad(b)
}

// scopeNote is the instance chart's scope line, or "" while unscoped.
func (m *Model) scopeNote() string {
	if m.view.scope == nil {
		return ""
	}
	return m.scopeText()
}

// scopeText is the scope line: the row's kind and name, its Support ID
// when it has one (F7), and whether the rows still list it (D12).
func (m *Model) scopeText() string {
	v := &m.view
	s := v.scope
	text := "scope: " + tabInfos[s.tab].noun + " " + oneLine(sanitize.String(s.row.Text))
	if s.row.SupportID != "" {
		text += " · " + sanitize.String(s.row.SupportID)
	}
	// A scope is set on a listed row and goes with its tab, so the rows
	// are its tab's.
	if !slices.ContainsFunc(v.top.data.Rows, func(r aws.Row) bool { return rowKey(r) == rowKey(s.row) }) {
		text += " · not in this range's top 25"
	}
	return text
}

// scopable says whether enter can scope the chart to l: a row with a
// name (AWS refuses an empty filter, aws.ErrInvalidScope). Only the tabs
// other than Top SQL scope, and they have no statements or notes.
func scopable(l tabLine) bool { return l.row.ID != "" }
