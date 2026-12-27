package tui

import (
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
	rows := m.rows()
	if v.cursor >= len(rows) || rows[v.cursor].ID == "" {
		return nil // AWS refuses an empty filter (aws.ErrInvalidScope)
	}
	row := rows[v.cursor]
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
// refresh asked for, so it matches the rows. A slice probe and the vCPU
// question in flight carry over to the new call (D17, D4).
func (m *Model) restartChart() tea.Cmd {
	v := &m.view
	probe := v.sliceProbe
	asking := v.askedLoad && v.load.id != noFetch
	m.finish(v.load.id)
	v.load = panel[aws.Load]{id: noFetch}
	v.askedLoad = asking
	b, ok := m.switchBounds()
	if !ok {
		return nil
	}
	cmd := m.fetchLoad(b)
	v.sliceProbe = probe
	return cmd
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
	if v.top.have && s.tab == v.tab {
		listed := false
		for _, r := range v.top.data.Rows {
			if rowKey(r) == rowKey(s.row) {
				listed = true
				break
			}
		}
		if !listed {
			text += " · not in this range's top 25"
		}
	}
	return text
}
