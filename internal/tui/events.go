package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/tui/sanitize"
)

// The Events tab's notes (R3 spec T12, T16, T22, T24).
const (
	noEventsNote      = "No events in this range"
	eventsDeniedNote  = "needs rds:DescribeEvents"
	clusterDeniedNote = "cluster events: needs rds:DescribeEvents"
	retentionNote     = "RDS keeps events for 14 days"
	moreEventsNote    = "more than 1,000 events in this range; choose a shorter one"
)

const (
	// eventTimeLayout is an event's time: the day as the chart's axis
	// writes it for a multi-day window, to the second, since RDS's
	// events are. RDS keeps 14 days, so the year never differs.
	eventTimeLayout = "01/02 15:04:05"
	// maxCategoryWidth caps the categories column, so a long list of
	// them leaves room for the note.
	maxCategoryWidth = 24
)

// openTelemetryTab shows Telemetry with its Events tab open (events) or
// its Metrics: 8, 9, ←→ on its tab row and clicks (T1). Within
// Telemetry it makes no call (T27); from Load analysis it fetches as
// switchPanel does.
func (m *Model) openTelemetryTab(events bool) tea.Cmd {
	cmd := m.switchPanel(true)
	v := &m.view
	if v.onEvents != events {
		v.full = false // a full-size widget belongs to Metrics
	}
	v.onEvents = events
	m.syncKeys()
	return cmd
}

// shownEvents are the events the tab lists: the last fetched, unless
// DescribeEvents was since denied, which drops them as CloudWatch's
// denial drops its series (T16).
func (m *Model) shownEvents() []aws.Event {
	v := &m.view
	if !v.ev.have || isKind(v.ev.err, aws.KindDenied) {
		return nil
	}
	return v.ev.data.List
}

// selectedEvent is the event selected on the tab, if any.
func (m *Model) selectedEvent() (aws.Event, bool) {
	list := m.shownEvents()
	if m.view.event >= len(list) {
		return aws.Event{}, false
	}
	return list[m.view.event], true
}

// reselect is prev's index in list, which a refresh fetched: the same
// event, though a relative window's older events have dropped off its
// front and moved every index, so enter still goes to the moment the
// selection showed. An event no longer listed leaves the first selected,
// as a denial does, which drops the list. Two events alike in all three
// differ at most in their categories, so either is the same moment.
func reselect(list []aws.Event, prev aws.Event) int {
	return max(0, slices.IndexFunc(list, func(e aws.Event) bool {
		return e.Time.Equal(prev.Time) && e.FromCluster == prev.FromCluster && e.Message == prev.Message
	}))
}

// eventsKey handles ↑↓ and enter on the Events tab, reporting whether it
// took msg. None makes a call (T27).
func (m *Model) eventsKey(msg tea.KeyPressMsg) bool {
	v := &m.view
	switch {
	case key.Matches(msg, m.keys.Up):
		v.event = max(0, v.event-1)
	case key.Matches(msg, m.keys.Down):
		v.event = max(0, min(v.event+1, len(m.shownEvents())-1))
	case key.Matches(msg, m.keys.Open):
		m.cursorToEvent()
	default:
		return false
	}
	return true
}

// canGoToEvent reports whether enter has a bar to move the cursor to:
// an event selected and a chart with load (T11). With Performance
// Insights off there's no load, so no chart.
func (m *Model) canGoToEvent() bool {
	v := &m.view
	return m.loadDrawn() && v.event < len(m.shownEvents())
}

// cursorToEvent moves the load chart's cursor to the bar holding the
// selected event's time, so the legend and every widget read that
// moment; the top tables keep the whole window (T11, R1b B18). An event
// outside the chart's window, as one can be while the chart's refresh
// is still to answer, leaves the cursor where it is.
func (m *Model) cursorToEvent() {
	v := &m.view
	if !m.canGoToEvent() {
		return
	}
	at, b := m.shownEvents()[v.event].Time, v.loadBounds
	if at.Before(b.Start) || !at.Before(b.End) {
		return
	}
	g := m.chartGeometry()
	v.cursorOn, v.cursorAt = true, g.barTime(g.bar(at))
	m.syncKeys()
}

// telemetryTabs is Telemetry's tab bar, the open tab as a pill: Metrics
// with its widget count and Events with its event count, once fetched
// (T1).
func (m *Model) telemetryTabs(widgets int) string {
	bar, _ := m.telemetryTabSpans(widgets)
	return bar
}

// telemetryTabSpans is telemetryTabs and where its two tabs sit: 0
// Metrics, 1 Events (T30).
func (m *Model) telemetryTabSpans(widgets int) (string, []tabSpan) {
	v := &m.view
	// No count until there's a list: none fetched yet, a first fetch
	// failed, or a denial dropped it.
	events := "Events"
	if v.ev.have && !isKind(v.ev.err, aws.KindDenied) {
		n := fmt.Sprintf("%d", len(v.ev.data.List))
		if v.ev.data.More {
			n = "1,000+"
		}
		events += " (" + n + ")"
	}
	open := 0
	if v.onEvents {
		open = 1
	}
	return m.tabRowParts([]string{fmt.Sprintf("Metrics (%d)", widgets), events}, open, m.openTabStyle(focusSub), "·")
}

// eventsLayout is the Events tab's layout in a box of n lines: its
// notes, the room left for events under them, and the first event shown,
// so the selected one is in view, the list scrolled from the last
// frame's only as far as that takes.
func (m *Model) eventsLayout(n int) (notes []string, room, start int) {
	v := &m.view
	w := m.inner()
	note := func(s string) { notes = append(notes, m.st.dim.Render(truncate(s, w))) }
	e, list := v.ev.data, m.shownEvents()
	switch {
	case isKind(v.ev.err, aws.KindDenied):
		note(eventsDeniedNote) // T16
	case v.ev.err != nil && !v.ev.have:
		notes = append(notes, m.st.err.Render(truncate(errorText(v.ev.err), w)))
	case !v.ev.have:
		// Still to come.
	case e.TooOld:
		note(retentionNote) // no call was made (T22)
	default:
		if v.ev.err != nil {
			// A failed refresh keeps the last list, marked stale (T20).
			notes = append(notes, m.st.panelStatus(v.ev.err, true, v.ev.fetched.Format("15:04:05"), truncate(errorText(v.ev.err), w)))
		}
		if e.Partial {
			note(retentionNote)
		}
		if e.More {
			note(moreEventsNote) // T24
		}
		if e.ClusterErr != nil {
			if isKind(e.ClusterErr, aws.KindDenied) {
				note(clusterDeniedNote)
			} else {
				note("cluster events: " + errorText(e.ClusterErr))
			}
		}
		if len(list) == 0 {
			note(noEventsNote) // T12
		}
	}
	room = max(1, n-2-len(notes)) // the box's borders
	start = follow(v.eventTop, v.event, room, len(list))
	return notes, room, start
}

// eventsPanel draws the Events tab's box in n lines under title: its
// notes, then the events oldest first, scrolled to the selected one.
func (m *Model) eventsPanel(n int, title string) []string {
	v := &m.view
	w := m.inner()
	list := m.shownEvents()
	notes, room, start := m.eventsLayout(n)
	v.eventTop = start // where the next frame scrolls from
	catW := 0
	for _, ev := range list {
		catW = max(catW, lipgloss.Width(categories(ev)))
	}
	catW = min(catW, maxCategoryWidth)
	out := notes
	rowsFocused := m.focus() == focusRows // else none drawn selected (T29)
	for k := start; k < min(len(list), start+room); k++ {
		ev := list[k]
		selected := rowsFocused && k == v.event
		marker := "  "
		if selected {
			marker = "› "
		}
		row := marker + ev.Time.In(m.location()).Format(eventTimeLayout) + "  "
		if catW > 0 {
			row += pad(truncate(categories(ev), catW), catW) + "  "
		}
		// The note comes from AWS: sanitised, then cut to the box (T18).
		row += truncate(oneLine(sanitize.String(ev.Message)), max(0, w-lipgloss.Width(row)))
		if selected {
			row = m.st.on(m.st.sel, row, w)
		}
		out = append(out, row)
	}
	box := m.panelBox(n, title, out)
	return m.st.scrollbar(box, len(notes), room, start, len(list))
}

// categories is an event's categories as one sanitised line: RDS's
// text, like its note (T18).
func categories(ev aws.Event) string {
	return oneLine(sanitize.String(strings.Join(ev.Categories, ", ")))
}
