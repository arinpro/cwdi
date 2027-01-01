package tui

import (
	"context"
	"math"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/timerange"
)

// noFetch is a panel's fetch id when nothing is in flight for it.
const noFetch = -1

// panel is one part of the instance view and what it last fetched. Data
// stays when a later fetch fails, marked stale with when it arrived (F1,
// F2); each panel fails on its own (F4).
type panel[T any] struct {
	data    T
	have    bool      // data holds a fetched result
	fetched time.Time // when data arrived, by the injected clock
	err     error     // the latest fetch's failure, if it failed
	id      int       // the fetch in flight, or noFetch; one at most (F6)
}

// settle records a fetch's outcome.
func (p *panel[T]) settle(data T, err error, now time.Time) {
	p.id = noFetch
	if err != nil {
		p.err = err
		return
	}
	p.data, p.have, p.fetched, p.err = data, true, now, nil
}

// chartState is a load chart's own state: its data and the range they
// cover, its split, its cursor and the wait it shows alone. The
// instance's chart is the view's; a digest's detail draws its own (D9,
// amended), so neither touches the other.
type chartState struct {
	load panel[aws.Load]
	// loadBounds are the instants and period of load's data, which the
	// x-axis labels: not those of a refresh still in flight (B8).
	loadBounds timerange.Bounds
	// slice is what the chart, and the instance's rows, are split by:
	// zero is Waits, as LoadQuery's is (spec D1).
	slice aws.Group
	// cursorOn says the chart's cursor is shown, at cursorAt: a time, not
	// a column, so a refresh or a resize keeps it on the same moment
	// (B18).
	cursorOn bool
	cursorAt time.Time
	// only is the wait the chart shows alone, by its label, or "" for
	// all of them (B19): a name, so a refresh keeps it.
	only string
	// legendAt is where the last frame drew each series' name in the
	// chart's legend or readout, which a click reads (D3): drawing knows
	// each name's columns, so a click needs no guess at cut, shortened
	// or wide names.
	legendAt []legendSpan
	// prior are labels already on screen, the instance's for a digest's
	// chart: a series takes its label there by key, "(2)" and all, and
	// with it its colour, and a new one is numbered on from them, so a
	// digest never takes another's name (D9, amended). A new label's
	// colour is the next in the palette, which repeats after its ten as
	// the rows' bars do. The instance's chart has none.
	prior *labelSet
}

// toggleOnly shows label's series alone, or all again when it already
// is (D3).
func (c *chartState) toggleOnly(label string) {
	if c.only == label {
		c.only = ""
		return
	}
	c.only = label
}

// drawn reports that the chart has points to draw, and so bars for the
// cursor to stand on. Its data is empty until a first answer.
func (c *chartState) drawn() bool { return anyPoint(c.load.data.Total) }

// viewState is the instance view: its instance, its chart and rows, and
// the vCPU count for the chart's line.
type viewState struct {
	inst aws.Instance
	// describeID is the Describe call of a view opened by --instance,
	// until it answers; the panels wait for it.
	describeID int
	chartState
	// asked are the bounds the last refresh asked for, which a tab opened
	// since fetches over: the chart's, once its call answers.
	asked timerange.Bounds
	// top is the open tab's rows, tab that tab (spec D5).
	top panel[aws.Top]
	tab aws.Group
	// scope is the row the chart is narrowed to, or nil (spec D9).
	scope *scoped
	// open is the SQL tab's expanded digest, or nil (spec D13).
	open *expansion
	// sliceProbe is set while the chart's call in flight is a slice's
	// first, over a range the chart last answered for without error: a
	// refusal of it is the slice's (D17).
	sliceProbe bool
	// keep is the tab and slice waiting for the dimensions, or nil; no
	// panel's call starts until they answer.
	keep *kept
	// dims are the instance's dimensions once dimsID, their call, has
	// answered: the tabs it offers (D16).
	dims   aws.Dims
	dimsID int
	// picker is the custom range picker while it's open (R1b B4).
	picker *pickerState
	// vcpus is the count once known (0 until then), vcpuErr why the last
	// lookup failed, and vcpuID that lookup in flight (ADR 0010).
	vcpus   int
	vcpuErr error
	vcpuID  int
	// askedLoad says the load in flight asks for os.general.numVCPUs.
	askedLoad bool
	// gen tells this view's auto-refresh ticks from those of a view left
	// before: leaving or opening a view changes it.
	gen int
	// cursor is the open tab's row under the marker, in the order the
	// panel draws them. The tab is the view's only list, so its keys need
	// no focus to move between panels.
	cursor int
	// sorts are each tab's sort, by group: going back to a tab keeps its
	// own.
	sorts [aws.GroupDatabases + 1]tabSort
	// filter keeps the rows whose names contain it, case aside;
	// filtering says it's being typed, when it takes every key.
	filter    string
	filtering bool
	// nextAt is when the next auto-refresh is due, by the injected clock.
	nextAt time.Time
	// rangeErr is why the range can't be fetched (R1b B6): the view says
	// so instead of making calls.
	rangeErr error
	// telemetry says Telemetry is the panel under the chart, not Load
	// analysis (R3 spec T1).
	telemetry bool
	// focus is where ↑↓ and tab act: the panel's rows or one of its two
	// tab rows (R3 spec T29, ADR 0021).
	focus focusLevel
	// legendWas is the series shown alone as focus reached the legend
	// ("" for all): ↓ off it shows that again, its highlight a hover.
	legendWas string
	// legendRow is the table's selected row as focus reached the legend:
	// ↓ off it selects that row again, a hover having filtered the rows.
	legendRow string
	// cw and pi are Metrics' CloudWatch and Performance Insights data,
	// fetched independently (T20) over metrics.bounds, as the Events
	// tab's ev is. telAsked says Telemetry has been fetched at all (T2),
	// and telStale that a refresh ran while it was hidden; topStale says
	// the same of Load analysis's rows while Telemetry was on screen
	// (T27).
	cw                 panel[aws.Metrics]
	pi                 panel[piResult]
	metrics            metricsData
	telAsked, telStale bool
	topStale           bool
	// ev is the Events tab's list, fetched with Metrics but
	// independently of them (R3 spec T13, T20).
	ev panel[aws.Events]
	// onEvents says Telemetry's open tab is Events, not Metrics (T1).
	onEvents bool
	// widget is the selected Metrics widget, in reading order, and
	// event the selected event, oldest first.
	widget, event int
	// gridTop is the first row of widgets the last frame showed, and
	// eventTop its first event: the next frame scrolls from them only as
	// far as the selection needs, so a click on a whole row or a shown
	// event leaves everything where it was (T30).
	gridTop, eventTop int
	// full says the selected widget is open full size (R3 spec T6).
	// In blocks, fullTop is its first series shown, and fullRoom how many
	// the last frame had room for, which ↑↓ scroll by, as the SQL
	// detail's room. In Braille, fullSel is the series ↑↓ chose, or -1,
	// and fullPlaces where the last frame put each series' legend item,
	// which ↑↓ move between a line at a time.
	full                       bool
	fullTop, fullRoom, fullSel int
	fullPlaces                 []legendPlace
}

// Results of the view's calls, delivered inside fetchDoneMsg.
type (
	loadResult struct {
		load   aws.Load
		bounds timerange.Bounds
		err    error
	}
	topResult struct {
		top aws.Top
		err error
	}
	dimsResult struct {
		dims aws.Dims
	}
	vcpuResult struct {
		n   int
		err error
	}
	describeResult struct {
		inst aws.Instance
		err  error
	}
)

// refreshTickMsg is an auto-refresh tick of the view generation gen.
type refreshTickMsg struct{ gen int }

// openView shows i's view and fetches it, unless Performance Insights is
// off there: then it makes no call at all (AC21).
func (m *Model) openView(i aws.Instance) tea.Cmd {
	m.cancelView()
	// The last view's tab and slice are kept if this instance has them
	// (D21); the scope, w, the filter and the cursors start afresh.
	// Another instance's answers are no D17 evidence for this one: only
	// this instance's own chart can say a refusal is the tab's or slice's.
	tab, slice := m.view.tab, m.view.slice
	if k := m.view.keep; k != nil {
		tab, slice = k.tab, k.slice // the last view never got to choose
	}
	m.view = viewState{inst: i, describeID: noFetch, chartState: chartState{load: panel[aws.Load]{id: noFetch}, slice: aws.GroupWaits},
		top: panel[aws.Top]{id: noFetch}, tab: aws.GroupSQL, dimsID: noFetch, vcpuID: noFetch, gen: m.view.gen + 1,
		cw: panel[aws.Metrics]{id: noFetch}, pi: panel[piResult]{id: noFetch}, ev: panel[aws.Events]{id: noFetch}}
	m.view.focus = startFocus(i) // on Top SQL, as the console (T29)
	m.notice = ""
	m.setScreen(screenInstance) // with PI off, it offers no fetch keys (AC21)
	v := &m.view
	if !i.PIEnabled {
		v.keep = &kept{tab: tab, slice: slice} // for the next view
		return nil
	}
	v.tab = tab
	if slices.Contains(m.slices(), slice) {
		v.slice = slice // Waits, or SQL unless D17 removed it here
	}
	if tab != aws.GroupSQL && tab != aws.GroupWaits || v.slice != slice {
		// Whether the instance has them is the dimensions' to say: they
		// go first, and their answer starts the panels' calls. The AWS
		// layer keeps an instance's answer, so a reopen waits for no call.
		v.keep = &kept{tab: tab, slice: slice}
		v.tab, v.slice = aws.GroupSQL, aws.GroupWaits
		m.syncKeys()
		return tea.Batch(m.fetchDims(), m.tick())
	}
	return tea.Batch(m.refreshView(), m.fetchDims(), m.tick())
}

// kept is the tab and slice a view opened with keeps once its instance's
// dimensions say it has them (D21).
type kept struct{ tab, slice aws.Group }

// fetchDims asks which dimensions the open instance has (D16): once an
// open, alongside the panels' calls, so opening is no slower. The AWS
// layer caches the answer for the session, so a reopen costs no call.
func (m *Model) fetchDims() tea.Cmd {
	v := &m.view
	insights := m.cfg.Insights
	q := aws.DimensionsQuery{ResourceID: v.inst.ResourceID, Engine: v.inst.Engine}
	var cmd tea.Cmd
	v.dimsID, cmd = m.fetch(func(ctx context.Context) tea.Msg {
		return dimsResult{dims: insights.Dimensions(ctx, q)}
	})
	return cmd
}

// fetchTop fetches the open tab's rows over b: one call (D8).
func (m *Model) fetchTop(b timerange.Bounds) tea.Cmd {
	v := &m.view
	insights := m.cfg.Insights
	q := aws.TopQuery{ResourceID: v.inst.ResourceID, Engine: v.inst.Engine, Tab: v.tab, Slice: wire(v.slice), Start: b.Start, End: b.End, Period: b.Period}
	var cmd tea.Cmd
	v.top.id, cmd = m.fetch(func(ctx context.Context) tea.Msg {
		t, err := insights.Top(ctx, q)
		return topResult{top: t, err: err}
	})
	return cmd
}

// openByID opens the view of the instance named by --instance: one
// filtered Describe call, then the view's own calls (AC9).
func (m *Model) openByID(id string) tea.Cmd {
	m.view = viewState{inst: aws.Instance{ID: id}, chartState: chartState{load: panel[aws.Load]{id: noFetch}, slice: aws.GroupWaits},
		top: panel[aws.Top]{id: noFetch}, tab: aws.GroupSQL, dimsID: noFetch, vcpuID: noFetch,
		cw: panel[aws.Metrics]{id: noFetch}, pi: panel[piResult]{id: noFetch}, ev: panel[aws.Events]{id: noFetch}}
	m.setScreen(screenInstance)
	instances := m.cfg.Instances
	var cmd tea.Cmd
	m.view.describeID, cmd = m.fetch(func(ctx context.Context) tea.Msg {
		i, err := instances.Describe(ctx, id)
		return describeResult{inst: i, err: err}
	})
	return cmd
}

// refreshView cancels the view's calls in flight and starts them again
// (F6): one load and one top-SQL call (AC9), and the vCPU lookup when the
// count isn't known and the load call can't carry it (ADR 0010).
func (m *Model) refreshView() tea.Cmd {
	v := &m.view
	// A view waiting for --instance's Describe has a placeholder instance,
	// PI off, so the first check covers it too; the second says so.
	if v.describeID != noFetch {
		return nil
	}
	if !v.inst.PIEnabled {
		return m.refreshPIOff()
	}
	if v.keep != nil {
		return nil
	}
	m.cancelPanels()
	b, err := timerange.Resolve(m.rng, m.cfg.Now(), m.retention())
	v.rangeErr = err
	if err != nil {
		return nil // refused before any call (B6, B7)
	}
	n, askLoad := v.inst.KnownVCPUs()
	if n > 0 {
		v.vcpus = n
	}
	v.askedLoad = askLoad && v.vcpus == 0
	v.asked = b
	cmds := []tea.Cmd{m.fetchLoad(b)}
	if v.telemetry {
		// Telemetry on screen: its calls in place of the hidden table's,
		// which fetches when shown again (T27).
		v.topStale = true
		cmds = append(cmds, m.fetchTelemetry(b))
	} else {
		v.telStale = v.telAsked
		cmds = append(cmds, m.fetchTop(b), m.statementsFor(b)) // D14, D18
	}
	if v.vcpus == 0 && !v.askedLoad {
		cmds = append(cmds, m.lookUpVCPUs())
	}
	return tea.Batch(cmds...)
}

// refreshPIOff is refreshView with Performance Insights off: Telemetry's
// CloudWatch series are all there is (R3 spec T17), fetched only while
// it's on screen; hidden, it is marked out of date, as T27 has it.
func (m *Model) refreshPIOff() tea.Cmd {
	v := &m.view
	if !v.telemetry {
		v.telStale = v.telAsked
		return nil
	}
	m.cancelPanels()
	b, err := timerange.Resolve(m.rng, m.cfg.Now(), m.retention())
	v.rangeErr = err
	if err != nil {
		return nil // refused before any call (B6, B7)
	}
	v.asked = b
	return m.fetchTelemetry(b)
}

// fetchLoad starts the chart's call over b, split by the open slice.
func (m *Model) fetchLoad(b timerange.Bounds) tea.Cmd {
	v := &m.view
	v.sliceProbe = false
	insights := m.cfg.Insights
	lq := aws.LoadQuery{ResourceID: v.inst.ResourceID, Start: b.Start, End: b.End, Period: b.Period, WithVCPUs: v.askedLoad, Slice: wire(v.slice), Scope: v.scope.query(),
		RetainedFrom: m.cfg.Now().Add(-m.retention())} // T26 retries only within it
	var cmd tea.Cmd
	v.load.id, cmd = m.fetch(func(ctx context.Context) tea.Msg {
		l, err := insights.Load(ctx, lq)
		return loadResult{load: l, bounds: b, err: err}
	})
	return cmd
}

// lookUpVCPUs asks EC2 for the class's count: the last source before
// unknown, never for db.serverless (ADR 0010).
func (m *Model) lookUpVCPUs() tea.Cmd {
	v := &m.view
	if v.inst.Serverless() || v.vcpuID != noFetch {
		return nil
	}
	vcpus, class := m.cfg.VCPUs, v.inst.Class
	var cmd tea.Cmd
	v.vcpuID, cmd = m.fetch(func(ctx context.Context) tea.Msg {
		n, err := vcpus.ForClass(ctx, class)
		return vcpuResult{n: n, err: err}
	})
	return cmd
}

// viewResult takes the result of the view's call id. A result of a call
// since cancelled or replaced is dropped.
func (m *Model) viewResult(id int, result tea.Msg) tea.Cmd {
	v := &m.view
	switch r := result.(type) {
	case cwResult:
		if id == v.cw.id { // an older fetch's answer is dropped
			v.cw.settle(r.metrics, r.err, m.cfg.Now())
		}
	case piResult:
		if id == v.pi.id {
			v.pi.settle(r, r.err, m.cfg.Now())
		}
	case evResult:
		if id == v.ev.id {
			prev, had := m.selectedEvent()
			v.ev.settle(r.events, r.err, m.cfg.Now())
			v.event = 0
			if had {
				v.event = reselect(m.shownEvents(), prev)
			}
		}
	case loadResult:
		if id != v.load.id {
			return nil
		}
		probe := v.sliceProbe
		v.sliceProbe = false
		if probe && r.err != nil && aws.Rejected(r.err) && v.slice != aws.GroupWaits {
			v.load.id = noFetch
			return m.rejectSlice() // D17; any other refusal shows as a failure
		}
		v.load.settle(r.load, r.err, m.cfg.Now())
		if r.err == nil {
			v.loadBounds = r.bounds
		}
		if _, labels := seriesOf(&v.chartState); v.only != "" && !slices.Contains(labels, v.only) {
			// The refresh no longer names it: all again, the row cursor
			// kept on its statement as w/W keep it.
			id := m.cursorRow()
			v.only = ""
			m.keepCursorOn(id)
		}
		if !anyPoint(v.load.data.Total) && (v.cursorOn || v.only != "") {
			// Nothing drawn: the cursor has nowhere to stand, and w/W are
			// off, so a wait kept alone would have no way back.
			id := m.cursorRow()
			v.cursorOn, v.only = false, ""
			m.keepCursorOn(id)
		}
		m.syncKeys() // the chart's keys need its data
		if !v.askedLoad {
			return nil
		}
		if n := lastVCPUs(r.load.VCPUs); r.err == nil && n > 0 {
			v.vcpus, v.vcpuErr = n, nil
			return nil
		}
		// No count from Performance Insights, 0 being absent, or no answer
		// at all: the class is the next source (ADR 0010).
		return m.lookUpVCPUs()
	case topResult:
		// AWS refuses other arguments with the same code, such as a range
		// past retention: only a tab's first answer, over a range the
		// chart's call took, says the tab is what it refuses.
		// Under another slice the refusal may be the slice's, or the pair's.
		if id == v.top.id && r.err != nil && aws.Rejected(r.err) && v.tab != aws.GroupSQL && v.tab != aws.GroupWaits &&
			v.slice == aws.GroupWaits && !v.top.have && v.load.have && v.load.err == nil {
			v.top.id = noFetch
			return m.rejectTab() // D17; SQL's and waits' show as any failure
		}
		if id == v.top.id {
			at := m.cursorRow()
			v.top.settle(r.top, r.err, m.cfg.Now())
			m.openListed() // a failed call keeps the rows, and so the digest
			m.keepCursorOn(at)
		}
	case stmtsResult:
		m.stmtsSettled(id, r)
	case dimsResult:
		if id != v.dimsID {
			return nil
		}
		v.dimsID, v.dims = noFetch, r.dims
		if r.dims.ByEngine && !m.saidByEngine {
			m.saidByEngine = true // once a session (D16)
			m.setFlash("going by the engine: can't list this instance's dimensions", false)
		}
		if k := v.keep; k != nil {
			v.keep = nil
			if slices.Contains(m.offered(), k.tab) {
				v.tab = k.tab
			}
			if slices.Contains(m.slices(), k.slice) {
				v.slice = k.slice
			}
			m.syncKeys()
			return m.refreshView()
		}
		m.syncKeys()
	case vcpuResult:
		if id != v.vcpuID {
			return nil
		}
		v.vcpuID = noFetch
		v.vcpuErr = r.err
		if r.err == nil {
			v.vcpus = r.n
		}
	case describeResult:
		if id != v.describeID {
			return nil
		}
		v.describeID = noFetch
		if m.account == "" {
			m.account = r.inst.Account // set alongside an unsupported engine's error too (B17)
		}
		if r.err != nil {
			// An unknown ID lands on the list with the reason (F7).
			m.notice = "can't open " + v.inst.ID + ": " + r.err.Error()
			m.setScreen(screenList)
			return m.startListing()
		}
		m.accountDone = true // no listing runs until Esc
		// --instance runs before any listing, so a cluster member's role
		// needs its own call, filtered to its cluster, once per open (B14).
		if r.inst.Cluster != "" {
			return tea.Batch(m.openView(r.inst), m.fetchRoles(r.inst.Cluster))
		}
		return m.openView(r.inst)
	case rolesResult:
		if id != m.roles.id {
			return nil // from a listing or open since replaced
		}
		m.roles = rolesState{id: noFetch, writer: r.writer, err: r.err}
	case exampleResult, textResult, copyResult, detailChartResult:
		return m.detailResult(id, r)
	}
	return nil
}

// lastVCPUs is the latest count in points, or 0 when there's none.
func lastVCPUs(points []aws.Point) int {
	for i := len(points) - 1; i >= 0; i-- {
		if !points[i].Missing {
			return int(math.Round(points[i].Value))
		}
	}
	return 0
}

// tick schedules the view's next auto-refresh, only with --refresh, so an
// idle view without it makes no calls (AC15). A fixed range pauses it: a
// past range barely changes, so ticks would only spend calls (R1b B7).
func (m *Model) tick() tea.Cmd {
	if m.refresh <= 0 || m.rng.IsFixed() {
		return nil
	}
	gen := m.view.gen
	m.view.nextAt = m.cfg.Now().Add(m.refresh)
	return tea.Tick(m.refresh, func(time.Time) tea.Msg { return refreshTickMsg{gen: gen} })
}

// defaultAutoRefresh is the interval a turns auto refresh on at without
// --refresh: twice the floor, so a view left on costs no more than the
// flag would (B20).
const defaultAutoRefresh = time.Minute

// toggleAuto turns auto refresh on, at --refresh's interval or the
// default, or off (B20). On, the first refresh comes an interval from
// now (r refreshes at once), on a new chain of ticks: one from before
// an off and on again would double the calls. Off, autoRefresh ignores
// the tick on its way.
func (m *Model) toggleAuto() tea.Cmd {
	if m.refresh > 0 {
		m.refresh = 0
		m.view.nextAt = time.Time{}
		m.setFlash("auto refresh off", true)
		return nil
	}
	m.refresh = m.cfg.Refresh
	if m.refresh <= 0 {
		m.refresh = defaultAutoRefresh
	}
	if m.rng.IsFixed() {
		m.setFlash("auto refresh on · paused for a fixed range", true)
		return nil // applyRange starts it on a window (B7)
	}
	m.setFlash("auto refresh every "+ago(m.refresh), true)
	m.view.gen++ // one chain of ticks, however often a is pressed
	return m.tick()
}

// autoRefresh handles a tick: it refetches unless a fetch is still in
// flight, which it leaves alone (F6), and schedules the next tick. A tick
// from a view since left ends that view's ticking.
func (m *Model) autoRefresh(t refreshTickMsg) tea.Cmd {
	if t.gen != m.view.gen || m.rng.IsFixed() || m.refresh <= 0 { // leaving or reopening a view changes gen
		return nil // a fixed range pauses auto-refresh (B7)
	}
	// While a statement's detail covers the view, or calls are in flight,
	// only keep ticking: a hidden view's refetch costs calls nobody sees.
	if m.screen != screenInstance || m.panelsInFlight() {
		return m.tick()
	}
	return tea.Batch(m.refreshView(), m.tick())
}

func (m *Model) panelsInFlight() bool {
	v := m.view
	return v.load.id != noFetch || v.top.id != noFetch || v.vcpuID != noFetch ||
		v.cw.id != noFetch || v.pi.id != noFetch || v.ev.id != noFetch ||
		v.open != nil && v.open.stmts.id != noFetch
}

// cancelPanels cancels the view's calls in flight.
func (m *Model) cancelPanels() {
	v := &m.view
	for _, id := range []*int{&v.load.id, &v.top.id, &v.vcpuID, &v.cw.id, &v.pi.id, &v.ev.id} {
		m.finish(*id) // cancels it, if it is in flight
		*id = noFetch
	}
	if v.open != nil {
		m.finish(v.open.stmts.id)
		v.open.stmts.id = noFetch
	}
}

// cancelView cancels every call of the view, its Describe included, and
// stops its auto-refresh (AC17).
func (m *Model) cancelView() {
	m.cancelPanels()
	m.finish(m.view.describeID)
	m.finish(m.view.dimsID)
	m.view.describeID, m.view.dimsID = noFetch, noFetch
	m.view.gen++
}

// applyRange shows r and refetches the view for it, cancelling any fetch
// in flight (F6, R1b FB9): the picker's Enter makes the same
// calls (B4). Auto-refresh pauses on a fixed range and resumes on a
// window (B7).
func (m *Model) applyRange(r timerange.Range) tea.Cmd {
	wasFixed := m.rng.IsFixed()
	m.rng = r
	if r.IsFixed() {
		m.setFlash("fixed range", true)
	} else {
		m.setFlash("range "+r.Name(), true)
	}
	// The old range's data would be wrong under the new header, even
	// marked stale, so the panels start empty.
	m.cancelPanels()
	m.view.load = panel[aws.Load]{id: noFetch}
	m.view.loadBounds = timerange.Bounds{} // the old range's, like its data
	m.view.top = panel[aws.Top]{id: noFetch}
	m.view.open = nil // its statements are the old range's (F12)
	m.view.cw = panel[aws.Metrics]{id: noFetch}
	m.view.pi = panel[piResult]{id: noFetch}
	m.view.ev = panel[aws.Events]{id: noFetch}
	m.view.cursor = 0
	// A new range starts on the whole chart: its waits, and so what
	// other means, are the new range's.
	m.view.cursorOn, m.view.only = false, ""
	m.view.scope = nil // the row may not be the new range's (F12)
	m.syncKeys()
	if wasFixed && !r.IsFixed() {
		m.view.gen++ // a tick still due from before the fixed range is void
		return tea.Batch(m.refreshView(), m.tick())
	}
	return m.refreshView()
}
