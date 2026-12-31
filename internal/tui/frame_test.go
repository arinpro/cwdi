package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

// sizes are the terminal sizes the frame tests draw at: the smallest
// cwdi supports and a common larger one.
var sizes = []struct{ w, h int }{{80, 24}, {120, 40}}

// screens opens each screen of f's first instance at the driver's size:
// the list, the instance view, the range picker and the SQL detail.
func screens(t *testing.T, f func() *awstest.Fake, w, h int) map[string]*driver {
	t.Helper()
	list := drive(t, f())
	list.send(tea.WindowSizeMsg{Width: w, Height: h})
	list.settleAll()
	out := map[string]*driver{"list": list}
	for _, name := range []string{"instance", "picker", "detail"} {
		d := open(t, f())
		d.send(tea.WindowSizeMsg{Width: w, Height: h})
		switch name {
		case "picker":
			d.send(press("t"))
		case "detail":
			d.send(press("enter"))
			d.settleAll()
		}
		out[name] = d
	}
	return out
}

func TestKeyBarSitsOnTheLastRow(t *testing.T) {
	for _, s := range sizes {
		for name, d := range screens(t, hourFake, s.w, s.h) {
			t.Run(fmt.Sprintf("%s at %dx%d", name, s.w, s.h), func(t *testing.T) {
				lines := strings.Split(d.view(), "\n")
				if len(lines) != s.h {
					t.Fatalf("view is %d lines, want the terminal's %d:\n%s", len(lines), s.h, plain(d.view()))
				}
				last := lines[len(lines)-1]
				if p := plain(last); !strings.Contains(p, "esc") && !strings.Contains(p, "quit") {
					t.Errorf("last line %q, want the key bar", plain(last))
				}
				if lipgloss.Width(last) != s.w || !strings.Contains(last, opening(ts.fill)) {
					t.Errorf("key bar %q is %d wide, want a filled bar across %d", last, lipgloss.Width(last), s.w)
				}
				for k, l := range lines {
					if lipgloss.Width(l) > s.w {
						t.Errorf("line %d is %d wide, over %d: %q", k, lipgloss.Width(l), s.w, plain(l))
					}
				}
			})
		}
	}
}

// panelLines is how many lines the box whose top border holds title
// takes in v, borders included, or 0 if there's none.
func panelLines(v, title string) int {
	lines := strings.Split(plain(v), "\n")
	for k, l := range lines {
		if strings.HasPrefix(l, "╭") && strings.Contains(l, title) {
			for e := k; e < len(lines); e++ {
				if strings.HasPrefix(lines[e], "╰") {
					return e - k + 1
				}
			}
		}
	}
	return 0
}

// manySQL is f with n top-SQL rows.
func manySQL(n int) func() *awstest.Fake {
	return func() *awstest.Fake {
		f := hourFake()
		rows := make([]aws.Row, n)
		for k := range rows {
			rows[k] = aws.Row{ID: fmt.Sprintf("s%d", k), Text: fmt.Sprintf("SELECT %d", k), Total: float64(n - k), BySlice: []float64{float64(n - k), 0}}
		}
		f.TopResult.Rows = rows
		return f
	}
}

// The chart takes about 55% of the lines under the breadcrumb and top
// SQL the rest, however many statements it has, so the layout doesn't
// jump as a refresh brings more or fewer.
func TestChartTakesAboutHalfTheScreen(t *testing.T) {
	for _, n := range []int{2, 25} {
		d := open(t, manySQL(n)())
		d.send(tea.WindowSizeMsg{Width: 160, Height: 45})
		chart, sql := panelLines(d.view(), "Database load"), panelLines(d.view(), tabPanelTitle)
		if chart == 0 || sql == 0 {
			t.Fatalf("with %d statements, a panel is missing:\n%s", n, plain(d.view()))
		}
		if share := chart * 100 / (chart + sql); share < 50 || share > 60 {
			t.Errorf("with %d statements the chart is %d lines and top SQL %d: %d%%, want about 55%%", n, chart, sql, share)
		}
		if want := chartLines(chart + sql); chart != want {
			t.Errorf("with %d statements the chart is %d lines, want its share, %d, whatever top SQL holds", n, chart, want)
		}
	}
}

func TestTopSQLFillsItsShareWithFewRows(t *testing.T) {
	few, many := open(t, manySQL(2)()), open(t, manySQL(25)())
	for _, d := range []*driver{few, many} {
		d.send(tea.WindowSizeMsg{Width: 120, Height: 40})
	}
	if a, b := panelLines(few.view(), tabPanelTitle), panelLines(many.view(), tabPanelTitle); a != b {
		t.Errorf("top SQL is %d lines with 2 statements and %d with 25, want its share either way", a, b)
	}
	if a, b := panelLines(few.view(), "Database load"), panelLines(many.view(), "Database load"); a != b {
		t.Errorf("the chart is %d lines with 2 statements and %d with 25, want its share either way", a, b)
	}
}

func TestSmallTerminalKeepsBothPanels(t *testing.T) {
	d := open(t, manySQL(25)())
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	chart, sql := panelLines(d.view(), "Database load"), panelLines(d.view(), tabPanelTitle)
	// 10: 2 borders, 5 plot rows, the axis's 2 rows and the legend; 5:
	// 2 borders, the first line (R2 D3), the headings and a statement.
	if chart < minChartLines || sql < 5 {
		t.Errorf("at 80×24 the chart is %d lines and top SQL %d; want at least %d and 5", chart, sql, minChartLines)
	}
	if !strings.Contains(plain(d.view()), "› ") {
		t.Error("at 80×24 no statement row shows")
	}
	if n := len(strings.Split(d.view(), "\n")); n > 24 {
		t.Errorf("the view is %d lines at 80×24", n)
	}
}

func TestHeaderLabelsAndNarrowing(t *testing.T) {
	header := func(change func(*Config), w int) string {
		d := driveConfig(t, hourFake(), change)
		d.send(tea.WindowSizeMsg{Width: w, Height: 30})
		d.settleAll()
		h := strings.Split(d.view(), "\n")[0]
		if lipgloss.Width(h) != w {
			t.Errorf("header %q is %d wide, want %d", plain(h), lipgloss.Width(h), w)
		}
		return plain(h)
	}
	wide := header(func(c *Config) { c.Version = "0.1.0" }, 120)
	for _, want := range []string{" cwdi 0.1.0 ", "region eu-west-1", "profile dev"} {
		if !strings.Contains(wide, want) {
			t.Errorf("header %q lacks %q", wide, want)
		}
	}
	if !strings.HasSuffix(strings.TrimRight(wide, " "), "last 1h") {
		t.Errorf("header %q, want the range at the right edge", wide)
	}
	if h := header(func(c *Config) { c.Profile = "" }, 120); !strings.Contains(h, "profile default (SDK)") {
		t.Errorf("header without a profile %q, want it to say the SDK's default", h)
	}
	narrow := header(func(c *Config) { c.Profile = strings.Repeat("long-profile-", 6) }, 80)
	if !strings.Contains(narrow, "eu-west-1") || !strings.HasSuffix(strings.TrimRight(narrow, " "), "last 1h") {
		t.Errorf("narrow header %q, want the region and the range kept", narrow)
	}
	if strings.Contains(narrow, "long-profile") {
		t.Errorf("narrow header %q, want the profile to give way after the labels", narrow)
	}
	if strings.Contains(narrow, "region ") {
		t.Errorf("narrow header %q, want the labels to give way first", narrow)
	}
}

func TestBreadcrumb(t *testing.T) {
	d := open(t, hourFake())
	if l := line(plain(d.view()), "instances /"); !strings.Contains(l, "instances / db-1") {
		t.Errorf("instance view breadcrumb %q, want instances / db-1", l)
	}
	d.send(press("down"))
	d.send(press("enter"))
	d.settleAll()
	if l := line(plain(d.view()), "instances /"); !strings.Contains(l, "instances / db-1 / SQL 2 of 2") {
		t.Errorf("detail breadcrumb %q, want instances / db-1 / SQL 2 of 2", l)
	}
}

func TestTooSmallScreenFrames(t *testing.T) {
	m := sized(t, testConfig(hourFake()))
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 16})
	v := m.View().Content
	lines := strings.Split(v, "\n")
	if len(lines) != 16 || !strings.HasPrefix(plain(lines[0]), "╭") {
		t.Fatalf("too-small screen is %d lines, want a 16-line box:\n%s", len(lines), plain(v))
	}
	for _, want := range []string{"terminal too small (need 80×24)", "now 60×16"} {
		if !strings.Contains(plain(v), want) {
			t.Errorf("too-small screen lacks %q:\n%s", want, plain(v))
		}
	}
	for _, l := range lines {
		if lipgloss.Width(l) != 60 {
			t.Errorf("line %q is %d wide, want 60", plain(l), lipgloss.Width(l))
		}
	}
	m.Update(tea.WindowSizeMsg{Width: 20, Height: 3})
	if got := m.View().Content; !strings.Contains(got, "terminal too small (need 80×24)") || strings.Contains(got, "╭") {
		t.Errorf("tiny terminal shows %q, want the plain line", got)
	}
}

func TestBadgeShowsDevForPseudoVersions(t *testing.T) {
	for v, want := range map[string]string{
		"v0.1.0":                               "v0.1.0",
		"0.1.0":                                "0.1.0",
		"dev":                                  "dev",
		"v0.0.0-20261221154954-304ee2611f89":   "dev",
		"v0.1.1-0.20261221154954-304ee2611f89": "dev",
		"v0.0.0-20261221154954-304ee2611f89+dirty": "dev",
	} {
		if got := badgeVersion(v); got != want {
			t.Errorf("badgeVersion(%q) = %q, want %q", v, got, want)
		}
	}
}

func TestListLinesSitUnderTheTableText(t *testing.T) {
	// The whole line, border included: the list's box has no padding, so
	// its marker column starts right after the border.
	framed := func(v, s string) string {
		for l := range strings.SplitSeq(plain(v), "\n") {
			if strings.Contains(l, s) {
				return l
			}
		}
		return ""
	}
	d := drive(t, twoInstances())
	d.settleAll()
	if l := framed(d.view(), "db-1"); !strings.HasPrefix(l, "│› db-1") {
		t.Errorf("selected row %q, want the marker right after the border", l)
	}
	for _, s := range []string{"IDENTIFIER", "db-2", "2 of 2 instances"} {
		if l := framed(d.view(), s); !strings.HasPrefix(l, "│  "+s) {
			t.Errorf("line %q, want it under the selected row's text", l)
		}
	}
	empty := drive(t, &awstest.Fake{})
	empty.settleAll()
	if l := framed(empty.view(), "no RDS/Aurora instances"); !strings.HasPrefix(l, "│  no RDS") {
		t.Errorf("empty list line %q, want it indented like the table", l)
	}
}

func TestBreadcrumbKeepsRoleAndStatusWhenNarrow(t *testing.T) {
	crumb := func(id string) string {
		i := viewInst()
		// A replica, so there's a role to keep: a standalone instance
		// has none (B13).
		i.ID, i.Class, i.EngineVersion, i.ReplicaOf = id, "db.r6g.16xlarge", "18.3", "db-primary"
		d := open(t, fakeWith(i))
		d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
		l := line(plain(d.view()), "Replica")
		if w := lipgloss.Width(l); w > 80 {
			t.Errorf("breadcrumb %q is %d wide, want at most 80", l, w)
		}
		return l
	}
	// The class gives way first: without it this one fits, prefix and all.
	mid := strings.Repeat("m", 20)
	if l := crumb(mid); !strings.Contains(l, "instances / "+mid) || !strings.Contains(l, "● available") || strings.Contains(l, "16xlarge") {
		t.Errorf("breadcrumb %q, want the class dropped before the prefix", l)
	}
	// Then the "instances /" prefix: the role and the status word say more.
	l := crumb(strings.Repeat("a", 30))
	if !strings.Contains(l, "● available") || strings.Contains(l, "16xlarge") {
		t.Errorf("breadcrumb %q, want the status kept and the class dropped", l)
	}
	// RDS identifiers run to 63 characters: the role still fits.
	long := strings.Repeat("b", 63)
	if l := crumb(long); !strings.Contains(l, long+" · Replica") {
		t.Errorf("breadcrumb %q, want the role right after a 63-character identifier", l)
	}
}

func TestTooSmallScreenQuitsOnQ(t *testing.T) {
	small := tea.WindowSizeMsg{Width: 60, Height: 16}
	// The filter and the picker take q as text, but neither shows below
	// 80×24, where the screen says q quits.
	filtering := drive(t, twoInstances())
	filtering.settleAll()
	filtering.send(press("/"))
	picking := open(t, hourFake())
	picking.send(press("t"))
	for name, d := range map[string]*driver{"filtering": filtering, "picker open": picking} {
		d.m.Update(small)
		if _, cmd := d.m.Update(press("q")); !isQuit(cmd) {
			t.Errorf("%s: q on the too-small screen didn't quit", name)
		}
	}
}

func TestListStatusSitsOnTheBoxsLastLine(t *testing.T) {
	d := drive(t, twoInstances())
	d.settleAll()
	lines := strings.Split(plain(d.view()), "\n")
	for i, l := range lines {
		if strings.Contains(l, "2 of 2 instances") {
			if i+1 >= len(lines) || !strings.HasPrefix(lines[i+1], "╰") {
				t.Errorf("status line %d is not the box's last line:\n%s", i, plain(d.view()))
			}
			return
		}
	}
	t.Fatalf("no status line:\n%s", plain(d.view()))
}

func TestChartBoxFillsTheRestWithoutData(t *testing.T) {
	// A failed load still owns the space the chart would take, so the
	// key bar isn't left under a gap.
	f := hourFake()
	f.Errs = map[string]error{"Load": errors.New("load failed")}
	d := open(t, f)
	lines := strings.Split(plain(d.view()), "\n")
	chart, sql := panelLines(d.view(), "Database load"), panelLines(d.view(), tabPanelTitle)
	// The header, its blank line and the breadcrumb on top; the key bar
	// below; the top row between the two (T29).
	if top, bar, row := 3, 1, 1; chart+row+sql != len(lines)-top-bar {
		t.Errorf("chart %d + top row + Top SQL %d lines, want them to fill %d lines:\n%s", chart, sql, len(lines)-top-bar, plain(d.view()))
	}
}

// The split keeps each panel's minimum where 55% would cut into it, and
// gives the chart all it can when there's no room for both.
func TestSplitKeepsEachPanelsMinimum(t *testing.T) {
	for _, tc := range []struct{ avail, chart int }{
		{40, 22},                           // 55%
		{16, minChartLines},                // 55% is 8: the chart's minimum
		{minChartLines + 2, minChartLines}, // both minimums don't fit: the chart's wins
	} {
		if got := chartLines(tc.avail); got != tc.chart {
			t.Errorf("chartLines(%d) = %d, want %d", tc.avail, got, tc.chart)
		}
		if sql := tc.avail - chartLines(tc.avail); tc.avail >= minChartLines+minSQLLines && sql < minSQLLines {
			t.Errorf("chartLines(%d) leaves top SQL %d lines, under its %d", tc.avail, sql, minSQLLines)
		}
	}
	// Top SQL keeps its minimum at every height both minimums fit in.
	for avail := minChartLines + minSQLLines; avail <= 200; avail++ {
		if sql := avail - chartLines(avail); sql < minSQLLines {
			t.Errorf("chartLines(%d) leaves top SQL %d lines, under its %d", avail, sql, minSQLLines)
		}
	}
}

// The chart's title spells out AAS where there's room, so the
// abbreviation the rest of the screen uses is named once.
func TestChartTitleSpellsOutAAS(t *testing.T) {
	d := open(t, hourFake())
	d.send(tea.WindowSizeMsg{Width: 120, Height: 40})
	if l := line(d.view(), "Database load"); !strings.Contains(l, "average active sessions (AAS) by wait") {
		t.Errorf("chart title %q, want average active sessions (AAS) by wait", l)
	}
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	if l := line(d.view(), "Database load"); !strings.Contains(l, "Database load · AAS") {
		t.Errorf("chart title at 80 columns %q, want Database load · AAS", l)
	}
}
