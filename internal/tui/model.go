package tui

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/timerange"
	"github.com/arinpro/cwdi/internal/tui/clipboard"
	"github.com/arinpro/cwdi/internal/tui/sanitize"
)

// Minimum terminal size the UI draws in (spec F10).
const (
	minWidth  = 80
	minHeight = 24
)

// Instances is what the UI needs from AWS to list instances, and to find
// the one --instance names. The session from internal/aws and its test
// fake both satisfy it, as they do Insights and VCPUs.
type Instances interface {
	List(ctx context.Context, page func(aws.Page) error) (skipped int, err error)
	Describe(ctx context.Context, id string) (aws.Instance, error)
	ClusterRoles(ctx context.Context, cluster string) (map[string]bool, error)
}

// Insights is what the instance view and the SQL detail read from
// Performance Insights.
type Insights interface {
	Load(ctx context.Context, q aws.LoadQuery) (aws.Load, error)
	Top(ctx context.Context, q aws.TopQuery) (aws.Top, error)
	ExampleSQL(ctx context.Context, q aws.ExampleQuery) (string, error)
	SQLText(ctx context.Context, q aws.SQLTextQuery) (aws.SQLText, error)
	Dimensions(ctx context.Context, q aws.DimensionsQuery) aws.Dims
	Statements(ctx context.Context, q aws.StatementsQuery) (aws.Top, error)
	// CounterList and Counters feed Telemetry's Metrics (R3 spec T9, T13).
	CounterList(ctx context.Context, q aws.CounterListQuery) aws.CounterList
	Counters(ctx context.Context, q aws.CountersQuery) (aws.Counters, error)
}

// CloudWatch is what Telemetry's Metrics read from CloudWatch (T13).
type CloudWatch interface {
	Metrics(ctx context.Context, q aws.MetricsQuery) (aws.Metrics, error)
}

// Events is what Telemetry's Events tab reads (R3 spec T10, T13).
type Events interface {
	Events(ctx context.Context, q aws.EventsQuery) (aws.Events, error)
}

// VCPUs looks up an instance class's vCPU count (ADR 0010).
type VCPUs interface {
	ForClass(ctx context.Context, class string) (int, error)
}

// Config is everything the UI needs from the command.
type Config struct {
	// Instances lists the region's instances.
	Instances Instances
	// Insights and VCPUs feed the instance view.
	Insights Insights
	VCPUs    VCPUs
	// CloudWatch feeds Telemetry's CloudWatch series.
	CloudWatch CloudWatch
	// Events feeds Telemetry's Events tab.
	Events Events
	// Now is the clock that stamps fetched data (spec F1, F2).
	Now func() time.Time
	// Version is cwdi's version, which the header's badge shows.
	Version string
	// Region and Profile name where cwdi is looking; Profile is "" for the
	// SDK default chain.
	Region, Profile string
	// Endpoint is the AWS endpoint override, or "" for AWS's own (AC24).
	Endpoint string
	// Range is the starting time range (--window, or --from and --to).
	Range timerange.Range
	// Location is the local zone, which times are shown and read in
	// unless UTC is chosen; nil means time.Local. Tests inject it.
	Location *time.Location
	// UTC starts in UTC instead of the local zone (--utc); z switches.
	UTC bool
	// Instance opens this instance's view at start instead of the list
	// (--instance); "" shows the list.
	Instance string
	// Refresh is the auto-refresh interval (--refresh); 0 is off.
	Refresh time.Duration
	// BlockCharts draws Telemetry's charts in block characters instead
	// of Braille (--charts blocks, R3 spec T7).
	BlockCharts bool
	// Copier copies a statement's text for y (ADR 0011); main passes
	// clipboard.New(os.Getenv).
	Copier clipboard.Copier
}

// Model is the UI's Bubble Tea model. Every AWS call runs as a command
// with its own context, whose cancel function the model holds, so Esc and
// quitting cancel calls in flight (ADR 0008, spec AC17 and AC18).
type Model struct {
	cfg           Config
	width, height int
	showHelp      bool
	// account is the AWS account the listing named, or "" (B17, ADR
	// 0016). accountDone says a listing or --instance's lookup has ended,
	// so a missing account is drawn as none rather than as pending.
	account     string
	accountDone bool
	// flash is the key bar's confirmation, if one is up.
	flash flash
	// refresh is the auto-refresh interval now, 0 when it's off: --refresh
	// starts it, and a turns it on and off for the session (B20).
	refresh time.Duration
	// clockOn says a clock tick is on its way (startClock).
	clockOn bool
	keys    keyMap
	// st are the styles of the theme in use (theme.go).
	st      styles
	spinner spinner.Model

	// fetches maps each call in flight to its cancel function.
	fetches   map[int]context.CancelFunc
	nextFetch int

	screen screen
	list   listState
	listed bool // a listing has been started this session
	// notice is said above the list, such as why --instance didn't open.
	notice string
	rng    timerange.Range // the view's time range; t and T step it
	utc    bool            // times are shown in UTC, not the local zone (B9)
	view   viewState
	// removed are the tabs AWS rejected, by instance resource ID, for the
	// session (D17); saidByEngine says D16's line was shown.
	removed map[string][]aws.Group
	// removedSlices are the slices D17 removed, by the same key.
	removedSlices map[string][]aws.Group
	saidByEngine  bool
	detail        detailState
	roles         rolesState
	// examples and texts keep what the SQL detail fetched, in memory only
	// and for the session (AC12): a digest's heaviest statement in a
	// window, and a statement's text once Performance Insights has it.
	examples map[exampleKey]string
	texts    map[string]aws.SQLText
}

// fetchDoneMsg ends the fetch id, carrying what it returned.
type fetchDoneMsg struct {
	id     int
	result tea.Msg
}

// New returns the model for c.
func New(c Config) *Model {
	st := newStyles(newTheme(true)) // dark until the terminal says otherwise
	return &Model{
		cfg:     c,
		refresh: c.Refresh,
		st:      st,
		keys:    newKeyMap(),
		spinner: spinner.New(spinner.WithSpinner(spinner.Dot)),
		fetches: map[int]context.CancelFunc{},
		list:    listState{id: noListing},
		rng:     c.Range,
		utc:     c.UTC,
		view: viewState{describeID: noFetch, chartState: chartState{load: panel[aws.Load]{id: noFetch}, slice: aws.GroupWaits}, top: panel[aws.Top]{id: noFetch}, tab: aws.GroupSQL, dimsID: noFetch, vcpuID: noFetch,
			cw: panel[aws.Metrics]{id: noFetch}, pi: panel[piResult]{id: noFetch}, ev: panel[aws.Events]{id: noFetch}},
		detail: detailState{id: noFetch, copyID: noFetch},
		roles:  rolesState{id: noFetch},

		examples: map[exampleKey]string{},
		texts:    map[string]aws.SQLText{},
	}
}

// Init implements tea.Model: it starts listing the region's instances, or
// opens the instance --instance names.
func (m *Model) Init() tea.Cmd {
	// The theme follows the terminal's background once it answers;
	// until then, and if it never does, it's the dark one.
	if m.cfg.Instance != "" {
		return tea.Batch(tea.RequestBackgroundColor, m.openByID(m.cfg.Instance))
	}
	return tea.Batch(tea.RequestBackgroundColor, m.startListing())
}

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	model, cmd := m.update(msg)
	if v := &m.view; v.focus == focusLegend && v.only == "" {
		// The legend has focus only while it highlights a series: what
		// shows them all again (esc, w or W past the end, b, a click,
		// a refresh without it) hands focus to the top row.
		v.focus = focusTop
	}
	cmd = tea.Batch(cmd, m.shownAgain())
	// Some keys' offers follow state a key press doesn't change, such as
	// a listing ending, so they're brought up to date after every message.
	m.syncKeys()
	return model, tea.Batch(cmd, m.startClock())
}

// update handles msg for Update, which starts the clock after it.
func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case clockMsg:
		return m, m.clockTick()
	case tea.MouseClickMsg, tea.MouseWheelMsg:
		return m, m.mouse(msg.(tea.MouseMsg))
	case tea.WindowSizeMsg:
		// Only a redraw: resizing never refetches (F10).
		m.width, m.height = msg.Width, msg.Height
		if m.screen == screenSQL {
			m.detail.wrap(m.inner())
		}
		return m, nil
	case tea.BackgroundColorMsg:
		m.st = newStyles(newTheme(msg.IsDark()))
		m.detail.repaint()
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	case fetchDoneMsg:
		m.finish(msg.id)
		return m, m.viewResult(msg.id, msg.result)
	case refreshTickMsg:
		return m, m.autoRefresh(msg)
	case tea.PasteMsg:
		switch {
		case m.screen == screenList && m.list.filtering:
			m.list.filter += oneLine(msg.Content)
			m.list.cursor = 0
		case m.screen == screenInstance && m.view.filtering:
			// A statement pasted with its line breaks reads as its row
			// shows it: each break or tab a space, not glued words.
			m.view.filter += oneLine(strings.Map(asciiSpaceToSpace, msg.Content))
			m.view.cursor = 0
		}
		return m, nil
	case spinner.TickMsg:
		// Tick only while something is in flight, so an idle cwdi does
		// nothing at all.
		if len(m.fetches) == 0 {
			return m, nil
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	case pageMsg, listDoneMsg:
		return m, m.updateList(msg)
	}
	return m, nil
}

func (m *Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// Below 80×24 only the too-small screen shows, and it says q quits:
	// nothing else may take the key, not even a filter or picker hidden
	// behind it.
	if m.tooSmallNow() {
		if key.Matches(msg, m.keys.Quit) {
			m.cancelAll()
			return m, tea.Quit
		}
		return m, nil
	}
	// The ? help sits over the screen: only closing it or quitting (q
	// quits everywhere, AC18) acts, so Esc or Enter can't leave or change
	// what's under it.
	if m.showHelp {
		switch {
		case key.Matches(msg, m.keys.Quit):
			m.cancelAll()
			return m, tea.Quit
		case key.Matches(msg, m.keys.Help), msg.String() == "esc":
			m.showHelp = false
		}
		return m, nil
	}
	// The filter takes every printable key first (AC2), and so does the
	// range picker (R1b B4).
	if m.screen == screenList && m.list.filtering {
		return m, m.filterKey(msg)
	}
	if m.screen == screenInstance && m.view.picker != nil {
		return m, m.pickerKey(msg)
	}
	if m.screen == screenInstance && m.view.filtering {
		quit, changed := typeFilter(&m.view.filter, &m.view.filtering, msg)
		if quit {
			m.cancelAll()
			return m, tea.Quit
		}
		if changed {
			m.view.cursor = 0
		}
		m.syncKeys()
		return m, nil
	}
	switch {
	case key.Matches(msg, m.keys.Quit):
		m.cancelAll()
		return m, tea.Quit
	case key.Matches(msg, m.keys.Help):
		m.showHelp = !m.showHelp
		return m, nil
	case key.Matches(msg, m.keys.Zone):
		// Only how times are shown changes: the range keeps its instants
		// and nothing is fetched (R1b B9).
		m.utc = !m.utc
		zone := "local"
		if m.utc {
			zone = "UTC"
		}
		m.setFlash("times in "+zone, true)
		return m, nil
	case key.Matches(msg, m.keys.Auto):
		return m, m.toggleAuto()
	}
	switch m.screen {
	case screenList:
		if cmd, ok := m.listKey(msg); ok {
			return m, cmd
		}
	case screenInstance:
		return m, m.viewKey(msg)
	case screenSQL:
		return m, m.detailKey(msg)
	}
	return m, nil
}

// startFetch registers a call in flight and returns its id and the command
// that runs it. fetch must return when its context is cancelled.
func (m *Model) startFetch(fetch func(context.Context) tea.Msg) (int, tea.Cmd) {
	// Calls end through their own cancel, never a parent context: the model
	// owns every call, and Run cancels what's left when the program ends.
	ctx, cancel := context.WithCancel(context.Background())
	id := m.nextFetch
	m.nextFetch++
	m.fetches[id] = cancel
	return id, func() tea.Msg { return fetchDoneMsg{id: id, result: fetch(ctx)} }
}

// fetch starts a call like startFetch and, if it's the only one in
// flight, starts the spinner too (AC16).
func (m *Model) fetch(f func(context.Context) tea.Msg) (int, tea.Cmd) {
	id, cmd := m.startFetch(f)
	if len(m.fetches) == 1 {
		return id, tea.Batch(cmd, m.spinner.Tick)
	}
	return id, cmd
}

// finish forgets the call id once it has ended, releasing its context.
func (m *Model) finish(id int) {
	if cancel, ok := m.fetches[id]; ok {
		cancel()
		delete(m.fetches, id)
	}
}

// setScreen shows s, offering only the keys that act there.
func (m *Model) setScreen(s screen) {
	m.screen = s
	m.syncKeys()
}

// syncKeys enables the keys that act on the screen shown, so the footer
// and the ? help offer only those. A view with nothing to fetch (PI off,
// as is the placeholder while --instance is looked up) offers no
// refresh or range (AC21); arrows and Enter act on top SQL, and a detail
// offers r only while it lacks text.
func (m *Model) syncKeys() {
	onList, onView, onSQL := m.screen == screenList, m.screen == screenInstance, m.screen == screenSQL
	// Until the dimensions say which tab and slice a view keeps, its keys
	// wait: a choice made sooner would be overwritten (D21).
	live := onView && m.view.inst.PIEnabled && m.view.keep == nil
	// With Performance Insights off there's no chart or table, but
	// Telemetry still opens for its CloudWatch series (R3 spec T17).
	piOff := onView && !m.view.inst.PIEnabled && m.view.describeID == noFetch
	piOffTel := piOff && m.view.telemetry
	set := func(on bool, bs ...*key.Binding) {
		for _, b := range bs {
			b.SetEnabled(on)
		}
	}
	// On the list, Esc cancels the calls in flight, else clears a kept
	// filter; with neither it does nothing, so it isn't offered. It stays
	// enabled: only its offer follows the state, never what it does.
	set(onList, &m.keys.Back)
	switch {
	case m.inFlight():
		m.keys.Back.SetHelp("esc", "cancel")
	case m.list.filter != "":
		m.keys.Back.SetHelp("esc", "clear")
	default:
		m.keys.Back.SetHelp("", "")
	}
	set(onList || live, &m.keys.Filter)
	// Esc hides the chart's cursor first, then clears a full-size chart's
	// chosen series or a kept filter, before it leaves the chart or the
	// view.
	m.keys.Return.SetHelp("esc", "back")
	switch {
	case onView && m.view.cursorOn, onSQL && m.detail.chart != nil && m.detail.chart.cursorOn:
		m.keys.Return.SetHelp("esc", "hide cursor")
	case onView && m.view.only != "":
		m.keys.Return.SetHelp("esc", "all "+sliceInfos[m.view.slice].all)
	case onView && m.view.full && m.view.fullSel >= 0:
		m.keys.Return.SetHelp("esc", "clear")
	case onView && m.view.full:
		m.keys.Return.SetHelp("esc", "grid")
	case onView && m.view.telemetry:
		// Back to Load analysis, its filter and scope kept (T1).
	case onView && m.view.filter != "":
		m.keys.Return.SetHelp("esc", "clear")
	case onView && m.view.scope != nil:
		m.keys.Return.SetHelp("esc", "unscope")
	}
	set(onList || live || onSQL, &m.keys.Up, &m.keys.Down, &m.keys.Top, &m.keys.Bottom)
	if piOff {
		// Between widgets, and up to the top row, the panels' switch;
		// ↓ only where it has somewhere to go (T29, AC21).
		set(piOffTel || m.tabRowsLive(), &m.keys.Up)
		set(piOffTel || m.focus() != focusRows, &m.keys.Down)
	}
	// In the SQL detail the arrows scroll the statement, offered only
	// when it's taller than the pane; elsewhere they move a cursor.
	m.keys.Up.SetHelp("↑↓", "move")
	if onSQL {
		m.keys.Up.SetHelp("", "")
		if d := &m.detail; d.have && len(d.lines) > d.room {
			m.keys.Up.SetHelp("↑↓", "scroll")
		}
	}
	// enter opens a statement's detail on the SQL tab, and on the others
	// scopes the chart to the row (D9, amended).
	l, ok := m.lineAt()
	set(onList || (live && (m.view.tab == aws.GroupSQL || ok && scopable(l))), &m.keys.Open)
	set(live, &m.keys.TabNum, &m.keys.Slice, &m.keys.SliceBack)
	set(live && ok && (expandable(&m.view, l) || collapsible(&m.view, l)), &m.keys.Expand)
	m.keys.Wait.SetHelp("w/W", sliceInfos[m.view.slice].short) // w follows the slice's series (D3)
	set(!onList, &m.keys.Return)
	set(live || piOffTel, &m.keys.Window)
	set(live, &m.keys.Sort, &m.keys.SortBack)
	// c shows or hides the cursor wherever there's load to put it on,
	// and only while it shows do ←→ move it: they never show it (ADR
	// 0020 and 0021, amended). On a tab row ←→ move the tabs instead.
	// A digest's detail, and a statement's, have its chart (D9, amended).
	hasLoad := live && m.loadDrawn()
	cursorOn := m.view.cursorOn
	if c := m.detail.chart; onSQL && c != nil {
		hasLoad, cursorOn = c.drawn(), c.cursorOn
	}
	set(hasLoad, &m.keys.Wait, &m.keys.WaitBack, &m.keys.Cursor)
	set(hasLoad && cursorOn, &m.keys.Left, &m.keys.Right)
	set(onSQL, &m.keys.PageUp, &m.keys.PageDown, &m.keys.Copy)
	// Telemetry keeps the chart's keys and the tab numbers, which go back
	// to Load analysis; the table's keys reach nothing there, so they
	// aren't offered (R3 spec T1, ADR 0020).
	set(live || piOff, &m.keys.PanelTab)
	if tel := live && m.view.telemetry; tel {
		set(false, &m.keys.Top, &m.keys.Bottom, &m.keys.Open, &m.keys.Filter, &m.keys.Sort, &m.keys.SortBack,
			&m.keys.Expand)
	}
	// enter opens the selected widget full size; there, ↑↓ scroll its
	// series (R3 spec T6, T7). On Events, ↑↓ move between events and
	// enter moves the chart's cursor to one, while there's a chart (T11).
	m.keys.Open.SetHelp("enter", "open")
	m.keys.scopes = live && m.view.tab != aws.GroupSQL && !m.view.telemetry // there enter opens a widget
	m.keys.detail = m.screen == screenSQL
	if m.keys.scopes {
		m.keys.Open.SetHelp("enter", "scope")
		if s := m.view.scope; ok && s != nil && rowKey(s.row) == rowKey(l.row) {
			m.keys.Open.SetHelp("enter", "unscope")
		}
	}
	if tel := (live || piOffTel) && m.view.telemetry; tel {
		set(!m.view.full, &m.keys.Open)
		// On the grid with the cursor off, ←→ move between widgets, with
		// load or without (T4); c turns the cursor on for them.
		if m.onGrid() {
			set(true, &m.keys.Left, &m.keys.Right)
		}
		if m.view.onEvents {
			set(m.canGoToEvent(), &m.keys.Open)
			m.keys.Open.SetHelp("enter", "go to event")
		}
		if v := &m.view; v.full {
			// In Braille, offered while there are series to choose between
			// (T6); in blocks, while some bands don't fit. Some always
			// show: at 80×24, cwdi's smallest, the head is the title (the
			// engine table's fit one line) and at most the period note,
			// which leaves 4 lines, and drawFull keeps a band from 2.
			ws := m.widgets()
			if m.chartMode() == modeBraille {
				set(m.fullPick() > 1, &m.keys.Up, &m.keys.Down)
				m.keys.Up.SetHelp("↑↓", "series")
				if m.fullStepping() {
					set(true, &m.keys.Left, &m.keys.Right)
				}
			} else {
				set(v.widget < len(ws) && v.fullRoom < len(ws[v.widget].Series), &m.keys.Up, &m.keys.Down)
				m.keys.Up.SetHelp("↑↓", "scroll")
			}
			if !m.keys.Up.Enabled() && m.tabRowsLive() {
				// Nothing to choose or scroll: ↑ still climbs (T29).
				m.keys.Up.SetEnabled(true)
				m.keys.Up.SetHelp("↑", "tabs")
			}
		}
	}
	// On the grid ←→ move between widgets, sharing ↑↓'s item; while the
	// cursor shows they move it, and the bar says so, esc naming how to
	// hide it; otherwise c says how to show it (T4).
	m.keys.Left.SetHelp("←→", "cursor")
	m.keys.Cursor.SetHelp("c", "cursor")
	switch {
	case m.onGrid() && m.keys.Up.Enabled() && m.keys.Up.Help().Desc == "move":
		m.keys.Up.SetHelp("↑↓←→", "move")
		m.keys.Left.SetHelp("", "")
	case m.fullStepping():
		m.keys.Left.SetHelp("←→", "series") // c still shows the cursor
	case m.keys.Left.Enabled():
		m.keys.Cursor.SetHelp("", "")
	}
	set(onList || live || piOffTel || (onSQL && (!m.detail.have || m.detailChartFailed())), &m.keys.Refresh)
	set(onList || onView, &m.keys.Zone)
	// a rides on r's item, as S does on s's: one refresh item, so a reads
	// as the refresh it is (B20).
	set(live || piOffTel, &m.keys.Auto)
	m.keys.Refresh.SetHelp("r", "refresh")
	if live || piOffTel {
		m.keys.Refresh.SetHelp("r/a", "refresh/auto")
	}
	m.syncTabRowKeys(onView, piOff)
}

// profileName is how the UI names the profile: "default (SDK)" without
// one.
func (m *Model) profileName() string {
	if m.cfg.Profile == "" {
		return "default (SDK)"
	}
	return m.cfg.Profile
}

// cancelAll cancels every call in flight.
func (m *Model) cancelAll() {
	for id, cancel := range m.fetches {
		cancel()
		delete(m.fetches, id)
	}
}

// View implements tea.Model.
func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	// Clicks and the wheel come to cwdi; selecting text then needs Shift
	// (Option in some macOS terminals), which docs/usage.md says.
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

func (m *Model) render() string {
	// Before the first size message the size is unknown, not small.
	if m.tooSmallNow() {
		return m.tooSmall()
	}
	top := m.header()
	if m.height >= roomyHeight {
		top += "\n"
	}
	if c := m.crumb(); c != "" {
		top += "\n" + c
	}
	foot := m.keyBar()
	// The lines left for the body once the header, the breadcrumb and
	// the key bar (as tall as it is drawn now) are placed.
	lines := m.height - lipgloss.Height(top) - lipgloss.Height(foot)
	var body string
	switch m.screen {
	case screenList:
		if m.notice != "" {
			body = m.st.err.Render(truncate(sanitize.String(m.notice), m.width)) + "\n" + m.renderList(lines-1)
		} else {
			body = m.renderList(lines)
		}
	case screenInstance:
		body = m.renderInstance(lines)
		if m.view.full {
			// As the detail's below: drawing a widget full size says how
			// many series' stats fit, so whether ↑↓ scroll (R3 spec T6).
			m.syncKeys()
			foot = m.keyBar()
		}
	case screenSQL:
		if m.detail.chart != nil {
			// The digest's chart over its detail, the detail drawn
			// once: drawing it fits its scroll to its room.
			n := m.detailChartLines(lines)
			body = strings.Join(m.loadPanel(m.detail.chart, n, m.detailColours(), ""), "\n") + "\n" + m.renderDetail(lines-n)
		} else {
			body = m.renderDetail(lines)
		}
		// Drawing the detail fits its text to the pane, which says
		// whether ↑↓ has anything to scroll: the bar, one line however
		// it narrows, is drawn again to say so.
		m.syncKeys()
		foot = m.keyBar()
	}
	out := top + "\n" + fitLines(body, lines) + "\n" + foot
	if !m.showHelp {
		return out
	}
	screen, box := strings.Split(out, "\n"), m.helpBox()
	x, y := (m.width-lipgloss.Width(box[0]))/2, (len(screen)-len(box))/2
	return strings.Join(overlay(screen, box, x, y), "\n")
}

// roomyHeight is the height from which a blank line sets the header off.
const roomyHeight = 30

// fitLines pads or cuts s to exactly n lines, so what follows it sits at
// the same row whatever s holds. With n <= 0 (no size yet) s is kept.
func fitLines(s string, n int) string {
	if n <= 0 {
		return s
	}
	lines := strings.Split(s, "\n")
	for len(lines) < n {
		lines = append(lines, "")
	}
	return strings.Join(lines[:n], "\n")
}

// inner is the width inside a panel's box: its borders and padding take
// 4 cells. 0 while the size is unknown, as m.width is.
func (m *Model) inner() int {
	if m.width <= 0 {
		return 0
	}
	return max(1, m.width-4)
}

// tooSmallNow reports whether the terminal is under 80×24 (F10). Before
// the first size message the size is unknown, and it isn't.
func (m *Model) tooSmallNow() bool {
	return m.width > 0 && (m.width < minWidth || m.height < minHeight)
}

// tooSmall is the screen shown below 80×24 (F10): the spec's words in a
// box, the size now and the way out. A terminal too small for the box
// gets the words alone.
func (m *Model) tooSmall() string {
	need := fmt.Sprintf("terminal too small (need %d×%d)", minWidth, minHeight)
	if m.width < lipgloss.Width(need)+4 || m.height < 7 {
		return need
	}
	msg := []string{
		lipgloss.NewStyle().Bold(true).Render(need),
		"",
		m.st.warn.Render(fmt.Sprintf("now %d×%d", m.width, m.height)),
		m.st.dim.Render("resize the window, or press q to quit"),
	}
	body := make([]string, 0, m.height-2)
	for range (m.height - 2 - len(msg)) / 2 {
		body = append(body, "")
	}
	for _, l := range msg {
		pad := max(0, (m.width-4-lipgloss.Width(l))/2)
		body = append(body, strings.Repeat(" ", pad)+l)
	}
	return strings.Join(m.st.box(m.width, m.height, "cwdi", "", body, false), "\n")
}

// keyBar is the bottom line: the keys that act on the screen, or the
// picker's while it's open, on the bar's fill across the width.
func (m *Model) keyBar() string {
	room := max(1, m.width-2)
	// The right side says how fresh the data is; the keys get the rest.
	short := m.width < narrowWidth
	right := m.freshness(short, ago)
	// The keys make room for the age at its widest, so they don't come
	// and go as it gains a digit.
	reserve := lipgloss.Width(m.freshness(short, func(time.Duration) string { return "00m" }))
	if m.flashing() {
		right = m.flashText()
		reserve = lipgloss.Width(right)
	}
	var keys string
	switch {
	case m.screen == screenInstance && m.view.picker != nil:
		keys = m.pickerKeys()
	case m.screen == screenInstance && m.view.filtering, m.screen == screenList && m.list.filtering:
		// Typing takes every key but these.
		hint := func(k, desc string) key.Binding { return key.NewBinding(key.WithHelp(k, desc)) }
		keys = m.keyItems([]key.Binding{hint("enter", "keep"), hint("esc", "clear"), hint("ctrl+c", "quit")}, false)
	}
	if keys != "" && lipgloss.Width(keys)+rightGap+reserve > room {
		right, reserve = "", 0 // an input's hints come first
	}
	keyRoom := room
	if right != "" {
		keyRoom = max(1, room-max(reserve, lipgloss.Width(right))-rightGap)
	}
	if keys == "" {
		keys = m.shortKeys(keyRoom)
	}
	keys = truncate(keys, keyRoom)
	if right != "" {
		keys += strings.Repeat(" ", max(rightGap, room-lipgloss.Width(keys)-lipgloss.Width(right))) + right
	}
	return m.st.onFill(" "+truncate(keys, room), m.width)
}

// flash is a short confirmation in the key bar's right side, such as a
// copy's result, up until its time; ok says it worked.
type flash struct {
	text  string
	ok    bool
	until time.Time
}

// flashFor is how long a confirmation stays up.
const flashFor = 3 * time.Second

// setFlash puts text up in the key bar for flashFor. The clock keeps
// running until it's gone, on any screen.
func (m *Model) setFlash(text string, ok bool) {
	m.flash = flash{text: text, ok: ok, until: m.cfg.Now().Add(flashFor)}
}

// flashing reports whether a confirmation is up now.
func (m *Model) flashing() bool {
	return m.flash.text != "" && m.cfg.Now().Before(m.flash.until)
}

// flashText draws the confirmation: a tick in the ok colour, or the
// failure in the error colour. Its text can come from a tool or the
// environment, so it's sanitised like AWS strings.
func (m *Model) flashText() string {
	text := sanitize.String(m.flash.text)
	if m.flash.ok {
		return m.st.ok.Render("✓ " + text)
	}
	return m.st.err.Render(text)
}

// clockMsg is the clock's tick: a repaint, so the key bar's ages count.
type clockMsg struct{}

// rightGap is the least space between the keys and the key bar's right
// side: two cells, so that at 120 columns every key fits beside an age.
const rightGap = 2

// narrowWidth is the width below which the key bar's age is short.
const narrowWidth = 100

// clockEvery is how often the clock repaints.
const clockEvery = time.Second

// startClock starts the clock on the instance view, which shows an age,
// or while a confirmation is up, unless it runs already: one tick at a
// time, whatever starts it.
func (m *Model) startClock() tea.Cmd {
	if m.clockOn || (m.screen != screenInstance && !m.flashing()) {
		return nil
	}
	m.clockOn = true
	return tea.Tick(clockEvery, func(time.Time) tea.Msg { return clockMsg{} })
}

// clockTick handles a tick: it takes down an expired confirmation and
// schedules the next tick, or none off the screens that show an age with
// no confirmation up, where the clock stops until one starts it again.
// It makes no calls.
func (m *Model) clockTick() tea.Cmd {
	m.clockOn = false
	if !m.flashing() {
		m.flash = flash{}
	}
	return m.startClock()
}

// freshness is the key bar's right side on the instance view: how old
// the data on screen is, the oldest panel's, and when auto-refresh comes
// next; or, when a refresh failed and older data stays, that it did. With
// short, just the age. ago says the durations.
func (m *Model) freshness(short bool, ago func(time.Duration) string) string {
	v := &m.view
	if m.screen != screenInstance || !v.inst.PIEnabled && !v.telemetry {
		return ""
	}
	type shown struct {
		have bool
		at   time.Time
		err  error
	}
	// The panels on screen: the chart, and the table or Telemetry's two
	// sources, whichever is under it (R3 spec T1).
	panels := []shown{{v.load.have, v.load.fetched, v.load.err}, {v.top.have, v.top.fetched, v.top.err}}
	// With Performance Insights off, only CloudWatch has data (T17).
	if v.telemetry {
		// A CloudWatch or events denial drops its data from the screen
		// (T16), so none of it is there to be old.
		cwKept := v.cw.have && !isKind(v.cw.err, aws.KindDenied)
		evKept := v.ev.have && !isKind(v.ev.err, aws.KindDenied)
		panels = []shown{{v.load.have, v.load.fetched, v.load.err}, {cwKept, v.cw.fetched, v.cw.err}, {v.pi.have, v.pi.fetched, v.pi.err},
			{evKept, v.ev.fetched, v.ev.err}}
	}
	var oldest time.Time
	var failed error
	for _, p := range panels {
		if !p.have {
			continue
		}
		if oldest.IsZero() || p.at.Before(oldest) {
			oldest = p.at
		}
		if p.err != nil {
			failed = p.err
		}
	}
	if oldest.IsZero() {
		return ""
	}
	now := m.cfg.Now()
	age := ago(now.Sub(oldest))
	switch {
	case failed != nil && short:
		return m.st.warn.Render("▲ " + age + " old")
	case failed != nil:
		why := ""
		if r := shortReason(failed); r != "" {
			why = " (" + r + ")"
		}
		return m.st.warn.Render("▲ refresh failed" + why + " · data " + age + " old")
	case short:
		return m.st.ok.Render("●") + m.st.dim.Render(" "+age)
	}
	out := m.st.ok.Render("●") + m.st.dim.Render(" "+age+" ago")
	if m.refresh > 0 && !m.rng.IsFixed() && !v.nextAt.IsZero() {
		out += m.st.dim.Render(" · next in " + ago(max(0, v.nextAt.Sub(now))))
	}
	return out
}

// ago is a duration as the key bar says it: whole seconds, minutes or
// hours, the largest that fits.
func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	}
	return fmt.Sprintf("%dh", int(d/time.Hour))
}

// shortReason is why a call failed, in a word or two for the key bar,
// or "" when cwdi can't say; the panel shows the whole message.
func shortReason(err error) string {
	e, ok := errors.AsType[*aws.Error](err)
	if !ok {
		return ""
	}
	switch e.Kind {
	case aws.KindThrottled:
		return "throttled"
	case aws.KindDenied:
		return "access denied"
	case aws.KindNotFound:
		return "not found"
	case aws.KindTimeout:
		return "timed out"
	case aws.KindRefused:
		return "refused"
	case aws.KindUnsupported:
		return "unsupported"
	case aws.KindOther:
	}
	return ""
}

// shortKeys is the key bar's keys within room cells: every enabled key
// when they fit, else the bar drops keys in narrowDrops' order and ?
// reads "more", since the ? help lists them all.
func (m *Model) shortKeys(room int) string {
	var on []key.Binding
	for _, b := range m.keys.ShortHelp() {
		if offered(b) {
			on = append(on, b)
		}
	}
	line := m.keyItems(on, false)
	for _, drop := range m.keys.narrowDrops(m.screen == screenInstance && m.view.telemetry) {
		if lipgloss.Width(line) <= room {
			break
		}
		if drop.Help() == m.keys.Return.Help() && m.screen == screenInstance && (m.view.filter != "" || m.view.cursorOn || m.view.only != "") {
			continue // Esc hides the cursor, shows all series or clears the filter: the bar must say so
		}
		if drop.Help() == m.keys.Refresh.Help() && m.keys.Auto.Enabled() {
			// r/a narrows to r before r goes: r is the more used, and ?
			// still names a (B20).
			short := key.NewBinding(key.WithHelp("r", "refresh"))
			for i := range on {
				if on[i].Help() == drop.Help() {
					on[i] = short
				}
			}
			if line = m.keyItems(on, true); lipgloss.Width(line) <= room {
				break
			}
			drop = short
		}
		on = slices.DeleteFunc(on, func(b key.Binding) bool { return b.Help() == drop.Help() })
		line = m.keyItems(on, true)
	}
	return line
}

// offered reports whether b is shown in the key bar and help: enabled,
// with a key to name. A binding with no help acts but isn't offered.
func offered(b key.Binding) bool { return b.Enabled() && b.Help().Key != "" }

// keyItems draws bindings as the key bar does: the key in the accent, its
// action muted, three cells apart. With more, ? reads "more".
func (m *Model) keyItems(bs []key.Binding, more bool) string {
	items := make([]string, 0, len(bs))
	for _, b := range bs {
		h := b.Help()
		if more && h.Key == m.keys.Help.Help().Key {
			h.Desc = "more"
		}
		items = append(items, m.st.accent.Bold(true).Render(h.Key)+" "+m.st.dim.Render(h.Desc))
	}
	return strings.Join(items, "   ")
}

// header is the bar at the top: cwdi's badge, then where it's looking
// (region and profile), and the time range at the right edge with a
// spinner while calls are in flight (AC16). The endpoint, when it isn't
// AWS's own (AC24), and a fixed range's bounds (R1b B7) take lines of
// their own. The values come from configuration, which can hold
// anything, so they're sanitised like AWS strings.
func (m *Model) header() string {
	region, profile := sanitize.String(m.cfg.Region), sanitize.String(m.cfg.Profile)
	label := func(l string) string { return m.st.dim.Render(l) }
	value := func(v string) string { return lipgloss.NewStyle().Bold(true).Render(v) }
	right := m.st.accent.Render("last " + m.rng.Name())
	if m.rng.IsFixed() {
		right = m.st.accent.Render("fixed range")
	}
	if len(m.fetches) > 0 {
		right += " " + m.st.accent.Render(m.spinner.View())
	}
	right += " "
	badge := " cwdi "
	if v := badgeVersion(sanitize.String(m.cfg.Version)); v != "" {
		badge = " cwdi " + v + " "
	}
	badge = m.st.pill.Render(badge)
	// Where cwdi looks, from the most to the least said: the labels give
	// way first, then the profile, so the region and range stay drawn.
	withProfile := value(profile)
	if profile == "" {
		withProfile = value("default") + label(" (SDK)")
	}
	short := profile
	if short == "" {
		short = "default"
	}
	// The account outlasts the profile: it's what says which account
	// this is when the profile is "default" (B17). Pending, it's "…";
	// once a listing ended without one, it's left out.
	acct := sanitize.String(m.account) // twelve digits already (internal/aws)
	if acct == "" && !m.accountDone {
		acct = "…"
	}
	labelled := label("  region ") + value(region) + label("   profile ") + withProfile
	compact := "  " + value(region) + label(" · ") + value(short)
	options := []string{labelled, compact, "  " + value(region)}
	if acct != "" {
		options = []string{
			labelled + label("   account ") + value(acct),
			compact + label(" · ") + value(acct),
			"  " + value(region) + label(" · ") + value(acct),
			"  " + value(region),
		}
	}
	room := m.width - lipgloss.Width(badge) - lipgloss.Width(right) - 1
	left := options[len(options)-1]
	for _, o := range options {
		if m.width <= 0 || lipgloss.Width(o) <= room {
			left = o
			break
		}
	}
	if m.width > 0 {
		left = truncate(left, max(1, room))
	}
	pad := max(1, m.width-lipgloss.Width(badge)-lipgloss.Width(left)-lipgloss.Width(right))
	out := badge + m.st.onFill(left+strings.Repeat(" ", pad)+right, max(0, m.width-lipgloss.Width(badge)))
	if m.rng.IsFixed() {
		out += "\n" + m.st.dim.Render(truncate(m.rangeText(), m.width))
	}
	if m.cfg.Endpoint != "" {
		out += "\n" + m.st.dim.Render(truncate("endpoint: "+sanitize.String(m.cfg.Endpoint), m.width))
	}
	return out
}

// pseudoVersion matches the end of a Go pseudo-version, which a build
// from a checkout gets: a 14-digit time and a 12-digit commit.
var pseudoVersion = regexp.MustCompile(`[0-9]{14}-[0-9a-f]{12}(\+dirty)?$`)

// badgeVersion is v as the badge shows it: "dev" for a pseudo-version,
// which is too long for the header and names no release.
func badgeVersion(v string) string {
	if pseudoVersion.MatchString(v) {
		return "dev"
	}
	return v
}

// crumb is the line under the header on an instance's screens: where you
// are, then the instance's role, engine, class and status.
func (m *Model) crumb() string {
	if m.screen == screenList {
		return ""
	}
	i := m.view.inst
	// Not ›, which marks the selection.
	sep := m.st.dim.Render(" / ")
	prefix := m.st.dim.Render("instances") + sep
	path := m.st.accent.Render(sanitize.String(i.ID))
	if m.screen == screenSQL {
		// The detail's own place: a refresh landing after it opened
		// doesn't move it.
		path += sep + m.st.accent.Render(fmt.Sprintf("SQL %d of %d", m.detail.k, m.detail.n))
	}
	// No tab or row on the instance screen: the tab rows name the open
	// tab and the table marks its row, and on Telemetry a table's place
	// would name what isn't on screen.
	dot := m.st.dim.Render(" · ")
	engine := strings.TrimSpace(sanitize.String(i.Engine) + " " + sanitize.String(i.EngineVersion))
	var rest []string
	if role := m.roleText(i); role != "" {
		rest = append(rest, m.st.role(role).Render(role))
	}
	if engine != "" {
		rest = append(rest, engine)
	}
	class := sanitize.String(i.Class)
	var status string
	if s := sanitize.String(i.Status); s != "" {
		status = m.st.status(s).Render("●") + " " + m.st.status(s).Render(s)
	}
	join := func(withPrefix, withClass bool) string {
		parts := slices.Clone(rest)
		if withClass && class != "" {
			parts = append(parts, class)
		}
		if status != "" {
			parts = append(parts, status)
		}
		lead := path
		if withPrefix {
			lead = prefix + path
		}
		return " " + strings.Join(append([]string{lead}, parts...), dot)
	}
	// The class gives way first, then the "instances /" prefix: the role
	// and the status say more, and the role stays after the longest
	// identifier at 80 columns (R1b B13).
	for _, fit := range [][2]bool{{true, true}, {true, false}} {
		if line := join(fit[0], fit[1]); m.width <= 0 || lipgloss.Width(line) <= m.width {
			return line
		}
	}
	return truncate(join(false, false), m.width)
}

// rangeText is a fixed range as the header shows it, in the selected zone:
// "range 2026/12/18 14:00:00 +04:00 – 2026/12/18 15:00:00 +04:00 local".
// Local times carry their offset, so a time a daylight-saving change
// repeats says which of its two instants it is (FB7).
func (m *Model) rangeText() string {
	loc, zone, layout := m.location(), m.zoneName(), "2006/01/02 15:04:05 -07:00"
	if m.utc {
		layout = "2006/01/02 15:04:05"
	}
	return fmt.Sprintf("range %s – %s %s", m.rng.From.In(loc).Format(layout), m.rng.To.In(loc).Format(layout), zone)
}

// zoneName names the zone times are shown in, as captions say it.
func (m *Model) zoneName() string {
	if m.utc {
		return "UTC"
	}
	return "local"
}

// location is the zone times are shown and read in: UTC once chosen,
// else the local zone.
func (m *Model) location() *time.Location {
	if m.utc {
		return time.UTC
	}
	if m.cfg.Location == nil {
		return time.Local
	}
	return m.cfg.Location
}

// retention is the view's instance's retention limit: 7 days when the
// listing gave none (FB4).
func (m *Model) retention() time.Duration {
	return timerange.ClampRetention(m.view.inst.Retention)
}

// Run draws the UI on the alternate screen until the user quits. Bubble
// Tea restores the terminal before Run returns, even after a panic, which
// it reports as tea.ErrProgramPanic (F15). opts let tests use in-memory
// input and output.
func Run(ctx context.Context, c Config, opts ...tea.ProgramOption) error {
	m := New(c)
	err := runProgram(ctx, m, opts...)
	m.cancelAll() // whatever was still in flight when the program ended
	return err
}

// runProgram runs model to completion. A SIGINT ends it like Ctrl-C, a
// normal quit (AC18), so it returns nil for that.
func runProgram(ctx context.Context, model tea.Model, opts ...tea.ProgramOption) error {
	p := tea.NewProgram(model, append([]tea.ProgramOption{tea.WithContext(ctx)}, opts...)...)
	_, err := p.Run()
	if errors.Is(err, tea.ErrInterrupted) {
		return nil
	}
	return err
}
