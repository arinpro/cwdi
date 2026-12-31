package tui

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/tui/sanitize"
)

// sqlLabelWidth is the most cells a statement's series label takes: the
// digest's first words, as the console's legend shows them (spec D2).
const sqlLabelWidth = 24

// labelSet names the chart's series and the open tab's partitions, one
// label per key, so the chart, its legend, the rows' bars and w agree on
// a name and a colour. Labels are sanitised once, here.
type labelSet struct {
	// series follows v.load.data.BySlice, parts v.top.data.Partitions.
	series, parts []string
	// stmts follows the expanded digest's statements' partitions.
	stmts []string
	// order is every label once, the chart's first: the colours' order.
	order []string
	// byKey is each series' or partition's label by its key, and taken
	// how many labels each name has taken, for "(2)", "(3)", ….
	byKey map[string]string
	taken map[string]int
}

// labelsOf labels v's series and partitions. Keys tell apart series whose
// names repeat, as two digests' first words can; a repeated label takes
// " (2)", " (3)", … in the order the keys come, the chart's first.
func labelsOf(v *viewState) labelSet {
	return labelsFor(&v.chartState, v.top.data, v.open)
}

// labelsFor is labelsOf for chart c, with the rows top and the expanded
// digest open, either empty for a chart that has no rows.
func labelsFor(c *chartState, top aws.Top, open *expansion) labelSet {
	sql := c.slice == aws.GroupSQL
	byKey := map[string]string{}
	taken := map[string]int{"other": 1}
	if c.prior != nil {
		taken = maps.Clone(c.prior.taken)
	}
	var set labelSet
	label := func(key, name string) string {
		key = cmp.Or(key, name)
		if l, ok := byKey[key]; ok {
			return l
		}
		l := sanitize.String(name)
		if sql {
			l = firstWords(l, sqlLabelWidth)
		}
		var given string
		if c.prior != nil {
			given = c.prior.byKey[key]
		}
		if given != "" {
			l = given // the instance's own, (2) and all
		} else if n := taken[l]; n > 0 {
			taken[l] = n + 1
			l = fmt.Sprintf("%s (%d)", l, n+1)
		} else {
			taken[l] = 1
		}
		byKey[key] = l
		set.order = append(set.order, l)
		return l
	}
	for _, s := range c.load.data.BySlice {
		set.series = append(set.series, label(s.Key, s.Name))
	}
	t := top
	for k, name := range t.Partitions {
		key := ""
		if k < len(t.PartitionKeys) {
			key = t.PartitionKeys[k]
		}
		set.parts = append(set.parts, label(key, name))
	}
	if open != nil {
		// The statements' splits take the rows' labels, by key, so their
		// bars match the chart's colours.
		t := open.stmts.data
		for k, name := range t.Partitions {
			key := ""
			if k < len(t.PartitionKeys) {
				key = t.PartitionKeys[k]
			}
			set.stmts = append(set.stmts, label(key, name))
		}
	}
	set.byKey, set.taken = byKey, taken
	return set
}

// firstWords is s's leading words that fit width cells, on one line, or
// its first word cut with … when even that doesn't fit.
func firstWords(s string, width int) string {
	words := strings.Fields(s)
	if len(words) == 0 {
		return s
	}
	out := words[0]
	for _, w := range words[1:] {
		if len(out)+1+len(w) > width {
			break
		}
		out += " " + w
	}
	return truncate(out, width)
}

// sliceOrder is the slices in the console's order (spec D1).
var sliceOrder = []aws.Group{aws.GroupWaits, aws.GroupSQL, aws.GroupUsers, aws.GroupHosts,
	aws.GroupDatabases, aws.GroupApplications, aws.GroupSessionTypes}

// sliceInfo names a slice: in the chart's title ("by user") and the
// legend's F1 line; as the rows' bar heading; for all its series in a
// hint (w/W for all users); and in w/W's key, as the tab bar's short
// names, so no slice widens the key bar past wait (D20).
type sliceInfo struct{ name, head, all, short string }

var sliceInfos = map[aws.Group]sliceInfo{
	aws.GroupWaits:        {"wait", "WAITS", "waits", "wait"},
	aws.GroupSQL:          {"SQL", "SQL", "statements", "SQL"},
	aws.GroupUsers:        {"user", "USERS", "users", "user"},
	aws.GroupHosts:        {"host", "HOSTS", "hosts", "host"},
	aws.GroupDatabases:    {"database", "DATABASES", "databases", "db"},
	aws.GroupApplications: {"application", "APPLICATIONS", "applications", "app"},
	aws.GroupSessionTypes: {"session type", "SESSION TYPES", "session types", "sess"},
}

// slices are the instance's slices in order: Waits and SQL always (D16),
// the others as its dimensions name them, less those D17 removed this
// session; only Waits is never removed.
func (m *Model) slices() []aws.Group {
	v := &m.view
	removed := m.removedSlices[v.inst.ResourceID]
	out := make([]aws.Group, 0, len(sliceOrder))
	for _, g := range sliceOrder {
		if g != aws.GroupWaits && ((g != aws.GroupSQL && !slices.Contains(v.dims.Groups, g)) || slices.Contains(removed, g)) {
			continue
		}
		out = append(out, g)
	}
	return out
}

// nextSlice is the slice by steps from the open one, wrapping around.
func (m *Model) nextSlice(by int) aws.Group {
	all := m.slices()
	k := max(0, slices.Index(all, m.view.slice))
	return all[((k+by)%len(all)+len(all))%len(all)]
}

// switchSlice splits the chart and the open tab's rows by s, as D21's
// slice-change row: w is cleared; the tab, filter, cursor and range are
// kept, and the rows stay until their re-split answer. The chart starts
// again, as the old series are another slice's. One chart call and one
// tab call, over the range the last refresh asked for (D4); a change
// before they answer cancels them (F5).
func (m *Model) switchSlice(s aws.Group) tea.Cmd {
	v := &m.view
	if s == v.slice {
		return nil // one slice to step through: nothing changes, so no call
	}
	// The chart answered over this range under another slice, or a slice
	// change since that answer is still in flight: a refusal now is the
	// slice's, not the range's (D17).
	// While scoped, a refusal may be the scope's: no probe.
	probe := v.scope == nil && (v.sliceProbe || (v.load.have && v.load.err == nil && v.loadBounds == v.asked))
	// A chart call in flight that asked for the vCPU count hands the
	// question on: the count rides in the same call, so it adds none. Once
	// a call has answered it, the count is a refresh's to ask (D4).
	asking := v.askedLoad && v.load.id != noFetch
	m.finish(v.load.id)
	m.finish(v.top.id)
	// restartChart has these steps; the slice's probe is set after both
	// calls start, so it isn't shared.
	v.top.id = noFetch
	// The rows stay, without the old split: drawn under the new slice's
	// heading, or kept after a failed re-split, it would name the wrong
	// series.
	v.top.data = withoutSplit(v.top.data)
	if v.open != nil {
		// Its statements are re-split too, with one call (D4).
		m.finish(v.open.stmts.id)
		v.open.stmts.id = noFetch
		v.open.stmts.data = withoutSplit(v.open.stmts.data)
	}
	v.load = panel[aws.Load]{id: noFetch}
	v.slice, v.only = s, ""
	v.askedLoad = asking
	m.syncKeys()
	b, ok := m.switchBounds()
	if !ok {
		return nil
	}
	cmd := m.fetchLoad(b)
	if v.telemetry {
		// The rows are hidden: they're split again when shown (T27).
		v.topStale = true
	} else {
		cmd = tea.Batch(cmd, m.fetchTop(b), m.statementsFor(b))
	}
	v.sliceProbe = probe
	return cmd
}

// wire is s as a query takes it: Waits is the zero slice, so with the
// defaults the requests are v0.1.0's exactly (D19).
func wire(s aws.Group) aws.Group {
	if s == aws.GroupWaits {
		return 0
	}
	return s
}

// withoutSplit is t's rows with their totals and nothing split by.
func withoutSplit(t aws.Top) aws.Top {
	t.Partitions, t.PartitionKeys = nil, nil
	t.Rows = slices.Clone(t.Rows)
	for k := range t.Rows {
		t.Rows[k].BySlice = nil
	}
	return t
}

// rejectSlice removes the open slice for this instance for the session
// and goes back to Waits (D17).
func (m *Model) rejectSlice() tea.Cmd {
	v := &m.view
	if m.removedSlices == nil {
		m.removedSlices = map[string][]aws.Group{}
	}
	m.removedSlices[v.inst.ResourceID] = append(m.removedSlices[v.inst.ResourceID], v.slice)
	m.setFlash("by "+sliceInfos[v.slice].name+" isn't available for this instance", false)
	refused := v.slice
	cmd := m.switchSlice(aws.GroupWaits)
	// A digest's chart opened while the slice was probed was asked by it
	// too: it follows the instance back to waits (D17), its call by the
	// refused slice cancelled and what it showed by it cleared.
	if c := m.detail.chart; c != nil && c.slice == refused {
		m.finish(c.load.id)
		c.slice, c.cursorOn, c.only = aws.GroupWaits, false, ""
		cmd = tea.Batch(cmd, m.fetchDetailChart())
	}
	return cmd
}
