package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/timerange"
)

// tabInfo is how the view names a tab and draws its rows (spec D5, D6).
type tabInfo struct {
	// name is the tab bar's, and short the bar's when narrow (F11).
	name, short string
	// noun and nouns count its rows and name them in messages.
	noun, nouns string
	// head is the heading over its rows' names.
	head string
	// support says its rows have a Support ID column: hosts and users.
	support bool
	// title is the tab bar's name, as the console has it ("Top SQL");
	// name is how messages and the breadcrumb say it.
	title string
}

// tabInfos are the seven tabs, keyed by group.
var tabInfos = map[aws.Group]tabInfo{
	aws.GroupSQL:          {"SQL", "SQL", "statement", "statements", "STATEMENT", false, "Top SQL"},
	aws.GroupWaits:        {"waits", "wait", "wait", "waits", "WAIT", false, "Top waits"},
	aws.GroupHosts:        {"hosts", "host", "host", "hosts", "HOST", true, "Top hosts"},
	aws.GroupUsers:        {"users", "user", "user", "users", "USER", true, "Top users"},
	aws.GroupSessionTypes: {"session types", "sess", "session type", "session types", "SESSION TYPE", false, "Top session types"},
	aws.GroupApplications: {"applications", "app", "application", "applications", "APPLICATION", false, "Top applications"},
	aws.GroupDatabases:    {"databases", "db", "database", "databases", "DATABASE", false, "Top databases"},
}

// tabOrder is the bar's order, which 1–7 number (ADR 0018).
var tabOrder = []aws.Group{
	aws.GroupSQL, aws.GroupWaits, aws.GroupHosts, aws.GroupUsers,
	aws.GroupSessionTypes, aws.GroupApplications, aws.GroupDatabases,
}

// offered are the tabs the open instance has, in the bar's order: those
// its dimensions list (D16), less any AWS rejected for it this session
// (D17). SQL and waits, v0.1.0's, are always offered, so until the
// dimensions answer the bar holds those two.
func (m *Model) offered() []aws.Group {
	v := &m.view
	removed := m.removed[v.inst.ResourceID]
	out := make([]aws.Group, 0, len(tabOrder))
	for _, g := range tabOrder {
		always := g == aws.GroupSQL || g == aws.GroupWaits
		if !always && (!slices.Contains(v.dims.Groups, g) || slices.Contains(removed, g)) {
			continue
		}
		out = append(out, g)
	}
	return out
}

// tabBar is the panel's title: the offered tabs, the open one in the
// pill. When the names don't fit in width it uses the short ones, and
// below that only the open tab, between ‹ › (F11).
func (m *Model) tabBar(width int) string {
	bar, _ := m.tabBarSpans(width)
	return bar
}

// tabBarSpans is tabBar and where each tab sits in it, by its group
// (T30). The narrowest form shows only the open tab.
func (m *Model) tabBarSpans(width int) (string, []tabSpan) {
	tabs := m.offered()
	open := m.openTabStyle(focusSub)
	for _, short := range []bool{false, true} {
		names := make([]string, len(tabs))
		for k, g := range tabs {
			names[k] = tabInfos[g].title
			if short {
				names[k] = tabInfos[g].short
			}
		}
		bar, spans := m.tabRowParts(names, slices.Index(tabs, m.view.tab), open, "·")
		if lipgloss.Width(bar) <= width {
			for k := range spans {
				spans[k].tab = int(tabs[spans[k].tab])
			}
			return bar, spans
		}
	}
	bar := open.Render("‹ " + tabInfos[m.view.tab].title + " ›")
	return bar, []tabSpan{{from: 0, to: lipgloss.Width(bar), tab: int(m.view.tab)}}
}

// nextTab is the offered tab by steps after the open one, wrapping.
func (m *Model) nextTab(by int) aws.Group {
	tabs := m.offered()
	k := max(0, slices.Index(tabs, m.view.tab))
	return tabs[((k+by)%len(tabs)+len(tabs))%len(tabs)]
}

// switchTab opens tab g as D21's tab-change row says: one call for its
// rows, the filter cleared, the cursor on the first row, w's series
// kept. The open tab's call in flight is cancelled and its result
// dropped (F5), and its rows go: another tab's would be wrong, even
// marked stale.
func (m *Model) switchTab(g aws.Group) tea.Cmd {
	v := &m.view
	m.finish(v.top.id)
	v.top = panel[aws.Top]{id: noFetch}
	v.tab = g
	m.collapse() // the digest is the SQL tab's (D21)
	v.filter, v.filtering, v.cursor = "", false, 0
	// The scope is a row of the tab left, so it goes, and the chart with
	// it: one more chart call, only then (D10, D21).
	var chart tea.Cmd
	if v.scope != nil {
		v.scope = nil
		chart = m.restartChart()
	}
	m.syncKeys()
	b, ok := m.switchBounds()
	if !ok {
		return chart
	}
	return tea.Batch(chart, m.fetchTop(b))
}

// switchBounds is the range a tab or slice change fetches over, and
// false when it makes no call. It's the range the last refresh asked
// for: the chart's own instants once it answers, so the rows add up to
// what it shows and w's series is the same minutes. After a failed chart
// call they're still the range the user asked for, not the stale
// chart's. A fresh window only when no refresh has asked yet.
func (m *Model) switchBounds() (timerange.Bounds, bool) {
	v := &m.view
	if !v.inst.PIEnabled || v.describeID != noFetch {
		return timerange.Bounds{}, false
	}
	if v.asked != (timerange.Bounds{}) {
		return v.asked, true
	}
	b, err := timerange.Resolve(m.rng, m.cfg.Now(), m.retention())
	return b, err == nil // refreshView says why, as for any refresh
}

// rejectTab removes the open tab for this instance for the session, says
// so in a line and opens the lowest-numbered tab left (D17). SQL and
// waits are never removed: their caller shows the failure instead.
func (m *Model) rejectTab() tea.Cmd {
	v := &m.view
	if m.removed == nil {
		m.removed = map[string][]aws.Group{}
	}
	m.removed[v.inst.ResourceID] = append(m.removed[v.inst.ResourceID], v.tab)
	m.setFlash(tabInfos[v.tab].name+" isn't available for this instance", false)
	return m.switchTab(m.offered()[0])
}

// tabSort is how one tab's rows are sorted: by is the column, heaviest
// or busiest first, A to Z for names, unless up reverses it.
type tabSort struct {
	by sortColumn
	up bool
}

// sort is the open tab's sort; each tab keeps its own.
func (m *Model) sort() tabSort { return m.view.sorts[m.view.tab] }
