package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/help"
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
	List(ctx context.Context, page func([]aws.Instance) error) (skipped int, err error)
	Describe(ctx context.Context, id string) (aws.Instance, error)
	ClusterRoles(ctx context.Context, cluster string) (map[string]bool, error)
}

// Insights is what the instance view and the SQL detail read from
// Performance Insights.
type Insights interface {
	Load(ctx context.Context, q aws.LoadQuery) (aws.Load, error)
	TopSQL(ctx context.Context, q aws.TopSQLQuery) (aws.TopSQL, error)
	ExampleSQL(ctx context.Context, q aws.ExampleQuery) (string, error)
	SQLText(ctx context.Context, q aws.SQLTextQuery) (aws.SQLText, error)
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
	// Now is the clock that stamps fetched data (spec F1, F2).
	Now func() time.Time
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
	keys          keyMap
	help          help.Model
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
	detail detailState
	roles  rolesState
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
	return &Model{
		cfg:     c,
		st:      newStyles(newTheme(true)),
		keys:    newKeyMap(),
		help:    help.Model{ShortSeparator: " • ", FullSeparator: "    ", Ellipsis: "…", Styles: newStyles(newTheme(true)).help()},
		spinner: spinner.New(spinner.WithSpinner(spinner.Dot)),
		fetches: map[int]context.CancelFunc{},
		list:    listState{id: noListing},
		rng:     c.Range,
		utc:     c.UTC,
		view:    viewState{describeID: noFetch, load: panel[aws.Load]{id: noFetch}, sql: panel[aws.TopSQL]{id: noFetch}, vcpuID: noFetch},
		detail:  detailState{id: noFetch, copyID: noFetch},
		roles:   rolesState{id: noFetch},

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
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		// Only a redraw: resizing never refetches (F10).
		m.width, m.height = msg.Width, msg.Height
		if m.screen == screenSQL {
			m.detail.wrap(m.width)
		}
		return m, nil
	case tea.BackgroundColorMsg:
		m.st = newStyles(newTheme(msg.IsDark()))
		m.help.Styles = m.st.help()
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	case fetchDoneMsg:
		m.finish(msg.id)
		return m, m.viewResult(msg.id, msg.result)
	case refreshTickMsg:
		return m, m.autoRefresh(msg)
	case tea.PasteMsg:
		if m.screen == screenList && m.list.filtering {
			m.list.filter += oneLine(msg.Content)
			m.list.cursor = 0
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
	// The filter takes every printable key first (AC2), and so does the
	// range picker (R1b B4).
	if m.screen == screenList && m.list.filtering {
		return m, m.filterKey(msg)
	}
	if m.screen == screenInstance && m.view.picker != nil {
		return m, m.pickerKey(msg)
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
		return m, nil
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
// refresh, window or focus (AC21); arrows and Enter act on top SQL only
// while it has focus, and a detail offers r only while it lacks text.
func (m *Model) syncKeys() {
	onList, onView, onSQL := m.screen == screenList, m.screen == screenInstance, m.screen == screenSQL
	live := onView && m.view.inst.PIEnabled
	sqlFocus := live && m.view.focus == focusSQL
	set := func(on bool, bs ...*key.Binding) {
		for _, b := range bs {
			b.SetEnabled(on)
		}
	}
	set(onList, &m.keys.Filter, &m.keys.Back)
	set(onList || sqlFocus || onSQL, &m.keys.Up, &m.keys.Down)
	set(onList || sqlFocus, &m.keys.Open)
	set(!onList, &m.keys.Return)
	set(live, &m.keys.Window, &m.keys.WindowBack, &m.keys.Focus)
	set(onSQL, &m.keys.PageUp, &m.keys.PageDown, &m.keys.Copy)
	set(onList || live || (onSQL && !m.detail.have), &m.keys.Refresh)
	set(onList || onView, &m.keys.Zone)
	set(live, &m.keys.Custom)
}

// profileName is how the UI names the profile: "default chain" without one.
func (m *Model) profileName() string {
	if m.cfg.Profile == "" {
		return "default chain"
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
	return v
}

func (m *Model) render() string {
	// Before the first size message the size is unknown, not small.
	if m.width > 0 && (m.width < minWidth || m.height < minHeight) {
		return fmt.Sprintf("terminal too small (need %d×%d)", minWidth, minHeight)
	}
	head := m.header()
	var foot string
	switch {
	case m.screen == screenInstance && m.view.picker != nil:
		foot = m.st.dim.Render(truncate(pickerKeys, m.width))
	case m.showHelp:
		foot = m.help.FullHelpView(m.keys.FullHelp())
	default:
		foot = m.help.ShortHelpView(m.keys.ShortHelp())
	}
	// The lines left for the body once the header, the footer (as tall as
	// it is drawn now) and the two blank lines are placed.
	lines := m.height - lipgloss.Height(head) - lipgloss.Height(foot) - 2
	var body string
	switch m.screen {
	case screenList:
		if m.notice != "" {
			body = m.st.err.Render(truncate(sanitize.String(m.notice), m.width)) + "\n"
			lines--
		}
		body += m.renderList(lines)
	case screenInstance:
		body = m.renderInstance(lines)
	case screenSQL:
		body = m.renderDetail(lines)
	}
	return head + "\n\n" + body + "\n\n" + foot
}

// header names where cwdi is looking: region, profile, the time range, and
// the endpoint when it isn't AWS's own (AC24), plus a spinner while calls
// are in flight (AC16). The values come from configuration, which can hold
// anything, so they are sanitised like AWS strings. It's a bar: a badge and
// where cwdi looks on the left, the range and the spinner at the right
// edge. A fixed range says so, and its bounds take a line of their own so
// they fit at 80 columns (R1b B7).
func (m *Model) header() string {
	region, profile := sanitize.String(m.cfg.Region), sanitize.String(m.profileName())
	right := "window " + m.rng.Name()
	if m.rng.IsFixed() {
		right = "fixed range"
	}
	if len(m.fetches) > 0 {
		right += " " + m.spinner.View()
	}
	const badge = " cwdi "
	// Cut from the right, a long profile gives way first, then the
	// region, so the range and the spinner stay drawn.
	l := fmt.Sprintf(" %s │ profile %s", region, profile)
	if m.width > 0 {
		l = truncate(l, max(1, m.width-len(badge)-lipgloss.Width(right)-1))
	}
	pad := max(1, m.width-len(badge)-lipgloss.Width(l)-lipgloss.Width(right))
	out := m.st.sel.Render(badge) + m.st.accent.Render(l) + strings.Repeat(" ", pad) + m.st.accent.Render(right)
	if m.rng.IsFixed() {
		out += "\n" + m.st.dim.Render(truncate(m.rangeText(), m.width))
	}
	if m.cfg.Endpoint != "" {
		out += "\n" + m.st.dim.Render(truncate("endpoint: "+sanitize.String(m.cfg.Endpoint), m.width))
	}
	return out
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
