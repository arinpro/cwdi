package tui

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/timerange"
)

// Results of Telemetry's two fetches, delivered inside fetchDoneMsg. They
// are independent, so one failing leaves the other's series drawn (T20).
type (
	cwResult struct {
		metrics aws.Metrics
		err     error
	}
	piResult struct {
		// widgets are the engine table's, their per-volume patterns
		// expanded by the instance's counter list (T9).
		widgets  []aws.Widget
		counters aws.Counters
		err      error
	}
)

// metricsData is what Telemetry's Metrics draw from: the bounds both
// fetches asked for, so every series sits on the load chart's axis.
type metricsData struct {
	bounds timerange.Bounds
}

// widgetWidth is the narrowest a Metrics widget is drawn, and
// widgetHeight its lines: its title, 6 plot rows, the axis's 2 and the
// legend (T4).
const (
	widgetWidth  = 36
	widgetHeight = widgetChrome + 6
)

// switchPanel shows Telemetry (on) or Load analysis under the chart
// (T1). Each fetches as T27 says: Telemetry when it has nothing yet or
// a refresh ran while it was hidden, Load analysis's rows (and an
// expanded digest's statements) when one ran while they were hidden.
// Neither clears the other's state: the filter and scope stay.
func (m *Model) switchPanel(on bool) tea.Cmd {
	v := &m.view
	if v.telemetry == on {
		return nil
	}
	v.telemetry = on
	m.syncKeys()
	if v.rangeErr != nil {
		return nil // the range can't be fetched (R1b B6)
	}
	if on {
		if v.metricsAsked && !v.metricsStale {
			return nil
		}
		return m.fetchMetrics(v.asked)
	}
	if !v.topStale {
		return nil
	}
	v.topStale = false
	return tea.Batch(m.fetchTop(v.asked), m.statementsFor(v.asked))
}

// fetchMetrics starts Telemetry's Metrics fetches over b (T13): one
// CloudWatch call for every CloudWatch series of the instance's widgets,
// and, with Performance Insights on, the counter list (cached for the
// session by the AWS layer) and the counters it expands to. A fetch in
// flight is cancelled first.
func (m *Model) fetchMetrics(b timerange.Bounds) tea.Cmd {
	v := &m.view
	m.finish(v.cw.id)
	m.finish(v.pi.id)
	v.cw.id, v.pi.id = noFetch, noFetch
	v.metricsAsked, v.metricsStale = true, false
	v.metrics = metricsData{bounds: b}
	widgets := aws.WidgetsFor(v.inst.Engine)
	var cmds []tea.Cmd
	if q := cloudWatchMetrics(widgets); len(q) > 0 {
		cw, mq := m.cfg.CloudWatch, aws.MetricsQuery{
			InstanceID: v.inst.ID, Start: b.Start, End: b.End, Period: b.Period, Now: m.cfg.Now(), Metrics: q,
		}
		var cmd tea.Cmd
		v.cw.id, cmd = m.fetch(func(ctx context.Context) tea.Msg {
			r, err := cw.Metrics(ctx, mq)
			return cwResult{metrics: r, err: err}
		})
		cmds = append(cmds, cmd)
	}
	if v.inst.PIEnabled {
		insights, id := m.cfg.Insights, v.inst.ResourceID
		var cmd tea.Cmd
		v.pi.id, cmd = m.fetch(func(ctx context.Context) tea.Msg {
			list := insights.CounterList(ctx, aws.CounterListQuery{ResourceID: id})
			expanded := aws.Expand(widgets, list)
			c, err := insights.Counters(ctx, aws.CountersQuery{ResourceID: id, Start: b.Start, End: b.End, Period: b.Period, Widgets: expanded})
			return piResult{widgets: expanded, counters: c, err: err}
		})
		cmds = append(cmds, cmd)
	}
	return tea.Batch(cmds...)
}

// cloudWatchMetrics are the CloudWatch series of ws, in table order. No
// engine's table names one twice (the AWS layer's tests check), so each
// is asked for once.
func cloudWatchMetrics(ws []aws.Widget) []aws.CWMetric {
	var out []aws.CWMetric
	for _, w := range ws {
		for _, s := range w.Series {
			if s.Source == aws.SourceCloudWatch {
				out = append(out, aws.CWMetric{Name: s.Name, Stat: s.Stat})
			}
		}
	}
	return out
}

// telemetryKey handles a key while Telemetry is on screen, and reports
// whether it did; the rest go on to the view's keys, which act on the
// load chart (T1, ADR 0020). Load analysis's table keys are disabled
// there by syncKeys, so they reach nothing.
func (m *Model) telemetryKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	v := &m.view
	switch {
	case key.Matches(msg, m.keys.Return) && !v.cursorOn:
		// The cursor goes first (the view's Esc); then back to Load
		// analysis, its filter and scope kept.
		return m.switchPanel(false), true
	case key.Matches(msg, m.keys.TabNum):
		return m.backAtTab(aws.Group(msg.Code - '0')), true
	case key.Matches(msg, m.keys.Up):
		v.widget = max(0, v.widget-1)
		return nil, true
	case key.Matches(msg, m.keys.Down):
		v.widget = max(0, min(v.widget+1, len(m.widgets())-1))
		return nil, true
	}
	return nil, false
}

// backAtTab goes back to Load analysis at tab g (T1): D21's tab change
// when g isn't the open tab, else as m does. A hidden tab's number does
// nothing (D5).
func (m *Model) backAtTab(g aws.Group) tea.Cmd {
	v := &m.view
	if !slices.Contains(m.offered(), g) {
		return nil
	}
	if g == v.tab {
		return m.switchPanel(false)
	}
	// The tab's own call covers the range, so the rows left behind
	// aren't fetched as well.
	v.telemetry, v.topStale = false, false
	return m.switchTab(g)
}

// widgets are the instance's Metrics widgets: once Performance Insights
// answered, the engine table's with its per-volume patterns expanded;
// until then the table's own (T3, T9).
func (m *Model) widgets() []aws.Widget {
	if m.view.pi.have {
		return m.view.pi.data.widgets
	}
	return aws.WidgetsFor(m.view.inst.Engine)
}

// gridShape is how many widgets sit across the Telemetry panel's width
// and how many rows of them its n lines show (T4): as many as fit at
// widgetWidth each, a space apart, at least one; the width each takes;
// and the height, widgetHeight unless the box is shorter, when one row
// of shorter widgets keeps each one's axis and legend.
func (m *Model) gridShape(n int) (cols, rows, width, height int) {
	inner := m.inner()
	cols = max(1, (inner+1)/(widgetWidth+1))
	width = (inner - (cols - 1)) / cols
	body := max(1, n-2) // the box's borders
	height = min(widgetHeight, body)
	return cols, max(1, body/height), width, height
}

// telemetryPanel draws Telemetry's box in n lines: the tab bar as its
// title, then the widgets in rows, scrolled to the selected one.
func (m *Model) telemetryPanel(n int) []string {
	v := &m.view
	ws := m.widgets()
	title := m.st.pill.Render(fmt.Sprintf(" Metrics (%d) ", len(ws)))
	cols, rows, width, height := m.gridShape(n)
	specs := m.widgetSpecs(ws)
	// The selected widget's row shows, at the bottom once past the
	// first rows, as the tables keep their cursor's row.
	top := max(0, v.widget/cols-rows+1)
	var out []string
	for r := top; r < top+rows && r*cols < len(specs); r++ {
		drawn := make([][]string, 0, cols)
		for k := r * cols; k < min(len(specs), (r+1)*cols); k++ {
			s := specs[k]
			s.Selected = k == v.widget
			drawn = append(drawn, m.st.drawWidget(s, width, height, modeBraille, m.location()))
		}
		for line := range height {
			parts := make([]string, len(drawn))
			for c, d := range drawn {
				parts[c] = pad(d[line], width)
			}
			out = append(out, strings.Join(parts, " "))
		}
	}
	return m.st.box(m.width, n, title, "", out, true) // the view's keys act here
}

// widgetSpecs are ws drawn over the load chart's window: every series on
// pointAxis's period-aligned axis, with the chart's cursor at the same
// point in each (T5), or none while its time is off that axis, as when
// a refresh has answered for Telemetry but not yet for the chart.
func (m *Model) widgetSpecs(ws []aws.Widget) []widgetSpec {
	v := &m.view
	b := pointAxis(v.metrics.bounds)
	n := periods(b)
	cursor := -1
	if v.cursorOn && b.Period > 0 && !v.cursorAt.Before(b.Start) && v.cursorAt.Before(b.End) {
		cursor = int(v.cursorAt.Sub(b.Start) / b.Period)
	}
	cw := map[aws.CWMetric][]aws.Point{}
	for _, s := range v.cw.data.Series {
		cw[s.Metric] = s.Points
	}
	specs := make([]widgetSpec, len(ws))
	for i, w := range ws {
		spec := widgetSpec{Title: w.Title, Unit: w.Unit, Start: b.Start, End: b.End, Points: n, Cursor: cursor}
		for _, s := range w.Series {
			if strings.Contains(s.Name, "<") {
				continue // a per-volume pattern before the list expands it
			}
			var values []float64
			if s.Source == aws.SourceCloudWatch {
				spec.CloudWatch = true
				values = onAxis(cw[aws.CWMetric{Name: s.Name, Stat: s.Stat}], b, v.cw.data.Period)
			} else {
				values = onAxis(v.pi.data.counters.Series[s.Name+"."+s.Stat], b, b.Period)
			}
			label := s.Name
			if s.Volume != "" {
				label = s.Volume // an expanded pattern's legend names its volume
			}
			spec.Series = append(spec.Series, widgetSeries{Label: label, Values: values})
		}
		specs[i] = spec
	}
	return specs
}

// pointAxis is the axis AWS's points of b's period fall on: from the
// period boundary at or before b's start, through the period holding
// its end, as Performance Insights and CloudWatch both align them to
// boundaries the range's own start is seldom on. Truncate counts from
// the zero time, a midnight, so it finds AWS's boundaries for every
// period that divides a day, as cwdi's all do.
func pointAxis(b timerange.Bounds) timerange.Bounds {
	if b.Period <= 0 || !b.End.After(b.Start) {
		return b
	}
	start := b.Start.Truncate(b.Period)
	n := (b.End.Sub(start) + b.Period - 1) / b.Period
	return timerange.Bounds{Start: start, End: start.Add(n * b.Period), Period: b.Period}
}

// periods is the number of b's periods: for pointAxis's bounds, the
// widgets' points.
func periods(b timerange.Bounds) int {
	if b.Period <= 0 || !b.End.After(b.Start) {
		return 0
	}
	return int(b.End.Sub(b.Start) / b.Period)
}

// onAxis puts points, each covering step from its time, on b's axis of
// its own periods: an axis point takes the value of the point whose step
// its start falls in, so CloudWatch's coarser points (60 s at the
// finest) sit under the load chart's (T5). It goes by each point's time,
// not its place, since AWS may align a series' first point later than
// the range's start. An axis point no point covers, or a missing one's,
// is NaN.
func onAxis(points []aws.Point, b timerange.Bounds, step time.Duration) []float64 {
	n := periods(b)
	out := make([]float64, n)
	for i := range out {
		out[i] = math.NaN()
	}
	if step <= 0 {
		return out
	}
	for _, p := range points {
		if p.Missing {
			continue
		}
		from := p.Time.Sub(b.Start)
		// The first axis point at or after the point's time.
		i := max(0, int((from+b.Period-1)/b.Period))
		for ; i < n && time.Duration(i)*b.Period < from+step; i++ {
			out[i] = p.Value
		}
	}
	return out
}
