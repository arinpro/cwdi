package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

// hostsTop is the hosts tab's rows, split by wait as someSQL's are.
func hostsTop() aws.Top {
	return aws.Top{
		Partitions: []string{"CPU", "IO:DataFileRead"},
		Rows: []aws.Row{
			{ID: "10.0.0.7", Text: "10.0.0.7", SupportID: "H-SEVEN", Total: 2, BySlice: []float64{2, 0}},
			{ID: "10.0.0.8", Text: "10.0.0.8", SupportID: "H-EIGHT", Total: 1, BySlice: []float64{0, 1}},
		},
	}
}

// tabsFake is fakeWith(viewInst()) on an instance whose dimensions are
// SQL, waits and groups, with rows for the hosts and users tabs.
func tabsFake(groups ...aws.Group) *awstest.Fake {
	f := fakeWith(viewInst())
	f.DimsResult = aws.Dims{Groups: append([]aws.Group{aws.GroupSQL, aws.GroupWaits}, groups...)}
	f.TopByTab = map[aws.Group]aws.Top{
		aws.GroupHosts: hostsTop(),
		aws.GroupUsers: {Partitions: []string{"CPU"}, Rows: []aws.Row{{ID: "app", Text: "app", SupportID: "U-APP", Total: 1, BySlice: []float64{1}}}},
	}
	return f
}

// openTabs opens tabsFake(groups...)'s view at 140×40.
func openTabs(t *testing.T, groups ...aws.Group) (*driver, *awstest.Fake) {
	t.Helper()
	f := tabsFake(groups...)
	d := open(t, f)
	d.resize(140, 40)
	return d, f
}

// tabPanelTitle is the tab bar of an instance whose dimensions haven't
// listed more than v0.1.0's two: where tests before R2 found the panel by
// its "Top SQL" title.
const tabPanelTitle = "SQL · waits"

// aboutLine is the tab panel's first line, saying what its rows are:
// where its title's right side said it before R2 (spec D3).
func aboutLine(v string) string {
	lines := strings.Split(plain(v), "\n")
	for i, l := range lines {
		if strings.Contains(l, "╭─") && strings.Contains(l, tabPanelTitle) && i+1 < len(lines) {
			return unframe(lines[i+1])
		}
	}
	return ""
}

// tabTitle is the tab panel's top border, as text.
func tabTitle(d *driver) string {
	for _, l := range strings.Split(plain(d.view()), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "╭─") && !strings.Contains(l, "Database load") {
			return l
		}
	}
	return ""
}

// key presses k and hands the model what that starts until no call is
// in flight.
func (d *driver) key(k string) {
	d.t.Helper()
	switch k {
	case "shift+tab":
		d.send(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	default:
		d.send(press(k))
	}
	d.settleAll()
}

func TestTabBarListsTheInstancesTabsInOrder(t *testing.T) {
	d, _ := openTabs(t, aws.GroupUsers, aws.GroupHosts)
	if got := tabTitle(d); !strings.Contains(got, "SQL · waits · hosts · users") {
		t.Errorf("tab bar %q, want SQL · waits · hosts · users (D5)", got)
	}
	if !strings.Contains(d.view(), d.m.st.tabPill.Render(" SQL ")) {
		t.Error("the open tab, SQL, isn't highlighted")
	}
	if strings.Contains(tabTitle(d), "Top SQL") {
		t.Errorf("tab bar %q still says Top SQL", tabTitle(d))
	}
}

func TestTabBarOffersSQLAndWaitsBeforeDimensionsAnswer(t *testing.T) {
	f := tabsFake(aws.GroupHosts)
	f.Block = make(chan struct{})
	d := driveConfig(t, f, func(*Config) {})
	close(f.Block) // the listing
	d.settle()
	f.Block = make(chan struct{})
	d.send(press("enter"))
	if got := d.m.offered(); len(got) != 2 || got[0] != aws.GroupSQL || got[1] != aws.GroupWaits {
		t.Errorf("offered before the dimensions answer = %v, want SQL and waits", got)
	}
	close(f.Block)
	d.settleAll()
	if got := d.m.offered(); len(got) != 3 {
		t.Errorf("offered after = %v, want SQL, waits and hosts", got)
	}
}

func TestTabBarShortensThenShowsOnlyTheOpenTab(t *testing.T) {
	d, _ := openTabs(t, aws.GroupHosts, aws.GroupUsers, aws.GroupSessionTypes, aws.GroupApplications, aws.GroupDatabases)
	d.key("4") // users
	full := plain(d.m.tabBar(200))
	if !strings.Contains(full, "SQL · waits · hosts · users · session types · applications · databases") {
		t.Errorf("wide bar %q, want every name in full", full)
	}
	short := plain(d.m.tabBar(50))
	if !strings.Contains(short, "SQL · wait · host · user · sess · app · db") {
		t.Errorf("narrow bar %q, want the short names (F11)", short)
	}
	only := plain(d.m.tabBar(20))
	if strings.TrimSpace(only) != "‹ users ›" {
		t.Errorf("narrowest bar %q, want ‹ users › (F11)", only)
	}
}

func TestDimensionsCalledOnceWhenTheViewOpens(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	if n := f.Calls("Dimensions"); n != 1 {
		t.Errorf("Calls(Dimensions) = %d, want 1 (D16)", n)
	}
	if q := f.LastDimensionsQuery(); q.ResourceID != "db-RES1" || q.Engine != "postgres" {
		t.Errorf("Dimensions query = %+v, want db-RES1 on postgres", q)
	}
	d.key("r")
	if n := f.Calls("Dimensions"); n != 1 {
		t.Errorf("after a refresh Calls(Dimensions) = %d, want still 1 (D18)", n)
	}
}

func TestLeavingTheViewCancelsTheDimensionsCall(t *testing.T) {
	f := tabsFake()
	d := drive(t, f)
	d.settle()
	f.Block = make(chan struct{})
	d.send(press("enter"))
	d.send(press("esc"))
	waitFor(t, func() bool { return f.Cancelled() >= 3 }) // load, top and dimensions
	if f.Calls("Dimensions") != 1 {
		t.Errorf("Calls(Dimensions) = %d, want 1", f.Calls("Dimensions"))
	}
}

func TestGoingByTheEngineIsSaidOnce(t *testing.T) {
	f := tabsFake()
	f.DimsResult = aws.Dims{Groups: []aws.Group{aws.GroupSQL, aws.GroupWaits, aws.GroupHosts}, ByEngine: true}
	d := open(t, f)
	if !strings.Contains(d.m.flash.text, "going by the engine") {
		t.Errorf("flash %q, want going by the engine (D16)", d.m.flash.text)
	}
	d.m.flash.text = ""
	d.key("esc")
	d.key("enter")
	if d.m.flash.text != "" {
		t.Errorf("second open flashed %q, want nothing: it's said once", d.m.flash.text)
	}
}

func TestTabCyclesAndShiftTabReverses(t *testing.T) {
	d, _ := openTabs(t, aws.GroupHosts)
	for _, step := range []struct {
		key  string
		want aws.Group
	}{
		{"tab", aws.GroupWaits}, {"tab", aws.GroupHosts}, {"tab", aws.GroupSQL},
		{"shift+tab", aws.GroupHosts}, {"shift+tab", aws.GroupWaits},
	} {
		d.key(step.key)
		if d.m.view.tab != step.want {
			t.Fatalf("after %s tab = %v, want %v (D5)", step.key, d.m.view.tab, step.want)
		}
	}
}

func TestNumberOpensItsTabAndAHiddenNumberDoesNothing(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	d.key("3")
	if d.m.view.tab != aws.GroupHosts {
		t.Errorf("3 opened %v, want hosts", d.m.view.tab)
	}
	calls := f.Calls("Top")
	d.key("4") // users: not this instance's
	if d.m.view.tab != aws.GroupHosts || f.Calls("Top") != calls {
		t.Errorf("4 on a hidden tab: tab %v, %d more calls; want nothing (D5)", d.m.view.tab, f.Calls("Top")-calls)
	}
	d.key("1")
	if d.m.view.tab != aws.GroupSQL {
		t.Errorf("1 opened %v, want SQL", d.m.view.tab)
	}
}

func TestTabChangeMakesOneTopCallForThatTab(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	load, top := f.Calls("Load"), f.Calls("Top")
	d.key("3")
	if f.Calls("Top") != top+1 || f.Calls("Load") != load {
		t.Errorf("tab change made %d Top and %d Load calls, want 1 and 0 (D8)", f.Calls("Top")-top, f.Calls("Load")-load)
	}
	if q := f.LastTopQuery(); q.Tab != aws.GroupHosts || q.ResourceID != "db-RES1" {
		t.Errorf("Top query = %+v, want the hosts tab of db-RES1", q)
	}
	if !strings.Contains(plain(d.view()), "10.0.0.7") {
		t.Error("the hosts tab doesn't show its rows")
	}
}

func TestRefreshFetchesOnlyTheOpenTab(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	d.key("3")
	top := f.Calls("Top")
	d.key("r")
	if f.Calls("Top") != top+1 || f.LastTopQuery().Tab != aws.GroupHosts {
		t.Errorf("refresh made %d Top calls, the last for %v; want 1, for hosts (D8)", f.Calls("Top")-top, f.LastTopQuery().Tab)
	}
}

func TestTabChangeClearsFilterAndPutsCursorOnFirstRowKeepsWait(t *testing.T) {
	d, _ := openTabs(t, aws.GroupHosts)
	d.key("/")
	d.typeText("e")
	d.key("enter")
	d.key("w")
	d.m.view.cursor = 1 // as if moved: w may have moved it to its row
	only := d.m.view.only
	if d.m.view.filter == "" || only == "" {
		t.Fatalf("setup: filter %q, only %q", d.m.view.filter, only)
	}
	d.key("3")
	if v := d.m.view; v.filter != "" || v.cursor != 0 || v.only != only {
		t.Errorf("after a tab change filter %q, cursor %d, only %q; want cleared, 0, %q (D21)", v.filter, v.cursor, v.only, only)
	}
}

func TestFastTabSwitchingDropsTheEarlierResult(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts, aws.GroupUsers)
	f.Block = make(chan struct{})
	d.send(press("3"))
	d.send(press("4"))
	waitFor(t, func() bool { return f.Cancelled() == 1 })
	close(f.Block)
	d.settleAll()
	v := plain(d.view())
	if d.m.view.tab != aws.GroupUsers || strings.Contains(v, "10.0.0.7") || !strings.Contains(v, "app") {
		t.Errorf("tab %v; the hosts call's rows must not be drawn (F5):\n%s", d.m.view.tab, v)
	}
}

func TestTabKeysGoToTheFilterWhileTyping(t *testing.T) {
	d, _ := openTabs(t, aws.GroupHosts)
	d.key("/")
	d.typeText("3")
	d.send(press("tab"))
	if d.m.view.tab != aws.GroupSQL || d.m.view.filter != "3" {
		t.Errorf("in a filter: tab %v, filter %q; want SQL and 3 (D21)", d.m.view.tab, d.m.view.filter)
	}
}

func TestHostsTabShowsNameAndSupportID(t *testing.T) {
	d, _ := openTabs(t, aws.GroupHosts)
	d.key("3")
	v := plain(d.view())
	for _, want := range []string{"HOST", "SUPPORT ID", "10.0.0.7", "H-SEVEN"} {
		if !strings.Contains(v, want) {
			t.Errorf("hosts tab lacks %q (D6):\n%s", want, v)
		}
	}
	d.resize(100, 40) // under statsWidth
	if v := plain(d.view()); strings.Contains(v, "H-SEVEN") || !strings.Contains(v, "10.0.0.7") {
		t.Errorf("narrow hosts tab must drop Support ID first (F11):\n%s", v)
	}
}

func TestNonSQLTabSortsByLoadThenName(t *testing.T) {
	f := tabsFake(aws.GroupHosts)
	f.TopByTab[aws.GroupHosts] = aws.Top{Rows: []aws.Row{
		{ID: "b", Text: "beta", Total: 1}, {ID: "a", Text: "alpha", Total: 3}, {ID: "c", Text: "gamma", Total: 2},
	}}
	d := open(t, f)
	d.resize(140, 40)
	d.key("3")
	order := func() string {
		rows := d.m.rows()
		ids := make([]string, 0, len(rows))
		for _, r := range rows {
			ids = append(ids, r.ID)
		}
		return strings.Join(ids, "")
	}
	if got := order(); got != "acb" {
		t.Errorf("by load: %s, want acb (D7)", got)
	}
	d.key("s")
	if got := order(); got != "abc" {
		t.Errorf("by name: %s, want abc (alpha, beta, gamma)", got)
	}
	d.key("S")
	if got := order(); got != "cba" {
		t.Errorf("by name reversed: %s, want cba", got)
	}
	d.key("s")
	if got := order(); got != "acb" {
		t.Errorf("s again: %s, want load, acb", got)
	}
}

func TestSortIsKeptPerTab(t *testing.T) {
	d, _ := openTabs(t, aws.GroupHosts)
	d.key("s") // SQL by calls/s
	d.key("3")
	if s := d.m.sort(); s.by != sortLoad {
		t.Errorf("hosts tab sort = %v, want load: its own", s.by)
	}
	d.key("1")
	if s := d.m.sort(); s.by != sortCalls {
		t.Errorf("back on SQL sort = %v, want calls/s kept (M2)", s.by)
	}
}

func TestEmptyTabSaysNoLoadInThisRange(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	f.TopByTab[aws.GroupHosts] = aws.Top{}
	d.key("3")
	if v := plain(d.view()); !strings.Contains(v, "no load in this range") {
		t.Errorf("empty hosts tab lacks no load in this range (F1):\n%s", v)
	}
}

func TestFullPageSaysTop25(t *testing.T) {
	f := tabsFake(aws.GroupHosts)
	rows := make([]aws.Row, 0, 25)
	for k := range 25 {
		id := string(rune('a'+k%26)) + strings.Repeat("x", k)
		rows = append(rows, aws.Row{ID: id, Text: id, Total: float64(25 - k)})
	}
	f.TopByTab[aws.GroupHosts] = aws.Top{Rows: rows}
	d := open(t, f)
	d.resize(140, 40)
	d.key("3")
	if v := plain(d.view()); !strings.Contains(v, "top 25") {
		t.Errorf("a full page lacks top 25 (F9):\n%s", v)
	}
	d.key("1")
	if v := plain(d.view()); strings.Contains(v, "top 25") {
		t.Error("two statements say top 25")
	}
}

func TestUntrustedNamesAreSanitisedInTabRows(t *testing.T) {
	f := tabsFake(aws.GroupHosts)
	f.TopByTab[aws.GroupHosts] = aws.Top{Rows: []aws.Row{{ID: "h", Text: "evil\x1b]52;c;aGk=\x07host", SupportID: "S\x1b[31mID", Total: 1}}}
	d := open(t, f)
	d.resize(140, 40)
	d.key("3")
	v := d.view()
	if strings.Contains(v, "\x1b]52") || strings.Contains(v, "\x1b[31mID") {
		t.Error("a host name's escape codes reached the screen (F8)")
	}
}

func TestWaitFollowsOnAnyTab(t *testing.T) {
	d, _ := openTabs(t, aws.GroupHosts)
	d.key("3")
	d.key("w") // CPU, the heaviest
	v := plain(d.view())
	if !strings.Contains(v, "following wait CPU") {
		t.Errorf("first line lacks following wait CPU (D3):\n%s", v)
	}
	if !strings.Contains(v, "10.0.0.7") || strings.Contains(v, "10.0.0.8") {
		t.Errorf("following CPU must keep only the host with CPU load:\n%s", v)
	}
}

func TestEnterIsOfferedOnlyOnTheSQLTab(t *testing.T) {
	d, _ := openTabs(t, aws.GroupHosts)
	if !d.m.keys.Open.Enabled() {
		t.Error("enter isn't offered on the SQL tab")
	}
	d.key("3")
	if d.m.keys.Open.Enabled() {
		t.Error("enter is offered on the hosts tab, where it does nothing")
	}
	d.key("enter")
	if d.m.screen != screenInstance {
		t.Errorf("enter on a host opened screen %v", d.m.screen)
	}
}

func TestBreadcrumbNamesTabAndRow(t *testing.T) {
	d, _ := openTabs(t, aws.GroupHosts)
	d.key("3")
	d.key("down")
	if l := line(plain(d.view()), "instances /"); !strings.Contains(l, "instances / db-1 / hosts 2 of 2") {
		t.Errorf("breadcrumb %q, want instances / db-1 / hosts 2 of 2", l)
	}
}

// rejected is the error AWS answers a group the instance doesn't have
// with, as internal/aws classifies it.
var rejected = &aws.Error{Kind: aws.KindOther, Op: "pi:DescribeDimensionKeys", Code: "InvalidArgumentException"}

func TestRejectedTabIsRemovedAndSQLOpens(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	f.TopErrs = map[aws.Group]error{aws.GroupHosts: rejected}
	d.key("3")
	if d.m.view.tab != aws.GroupSQL {
		t.Errorf("after a rejection tab = %v, want SQL (D17)", d.m.view.tab)
	}
	if strings.Contains(tabTitle(d), "hosts") {
		t.Errorf("tab bar %q still offers hosts", tabTitle(d))
	}
	if !strings.Contains(d.m.flash.text, "hosts") {
		t.Errorf("flash %q, want a line naming hosts", d.m.flash.text)
	}
	if f.LastTopQuery().Tab != aws.GroupSQL {
		t.Errorf("last Top query for %v, want SQL's rows fetched", f.LastTopQuery().Tab)
	}
}

func TestRejectionOfATabThatAnsweredIsShownNotRemoved(t *testing.T) {
	// AWS refuses other arguments with the same code, such as a range
	// past retention: a tab that has answered for this instance isn't
	// what it refuses.
	d, f := openTabs(t, aws.GroupHosts)
	d.key("3")
	f.TopErrs = map[aws.Group]error{aws.GroupHosts: rejected}
	d.key("r")
	if d.m.view.tab != aws.GroupHosts || len(d.m.offered()) != 3 || d.m.view.top.err == nil {
		t.Errorf("tab %v, offered %v, error %v; want hosts kept, with the error shown (D17, F4)", d.m.view.tab, d.m.offered(), d.m.view.top.err)
	}
}

func TestRejectionWhileTheChartFailsIsShownNotRemoved(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	f.Errs = map[string]error{"Load": rejected} // the range itself is refused
	d.key("r")
	f.TopErrs = map[aws.Group]error{aws.GroupHosts: rejected}
	d.key("3")
	if d.m.view.tab != aws.GroupHosts || len(d.m.offered()) != 3 {
		t.Errorf("tab %v, offered %v; want hosts kept while the chart's call fails too", d.m.view.tab, d.m.offered())
	}
}

func TestTabChangeFetchesTheChartsInstants(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	b := d.m.view.loadBounds
	d.m.cfg.Now = func() time.Time { return testNow.Add(3 * time.Minute) } // the chart is 3 minutes old
	d.key("3")
	if q := f.LastTopQuery(); !q.Start.Equal(b.Start) || !q.End.Equal(b.End) || q.Period != b.Period {
		t.Errorf("hosts fetched %v–%v by %v, want the chart's %v–%v by %v", q.Start, q.End, q.Period, b.Start, b.End, b.Period)
	}
}

func TestTabOpenedDuringARefreshFetchesItsInstants(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	d.m.cfg.Now = func() time.Time { return testNow.Add(3 * time.Minute) }
	f.Block = make(chan struct{})
	d.send(press("r"))
	waitFor(t, func() bool { return f.Calls("Load") == 2 })
	want := f.LastLoadQuery()
	d.send(press("3"))
	close(f.Block)
	d.settleAll()
	if q := f.LastTopQuery(); q.Tab != aws.GroupHosts || !q.Start.Equal(want.Start) || !q.End.Equal(want.End) {
		t.Errorf("hosts fetched %v–%v, want the refresh's %v–%v: the chart will show those", q.Start, q.End, want.Start, want.End)
	}
}

func TestRejectionBeforeTheChartAnswersIsShownNotRemoved(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	d.m.view.load = panel[aws.Load]{id: noFetch} // as before the first load answers
	f.TopErrs = map[aws.Group]error{aws.GroupHosts: rejected}
	d.key("3")
	if d.m.view.tab != aws.GroupHosts || len(d.m.offered()) != 3 {
		t.Errorf("tab %v, offered %v; want hosts kept: without the chart's answer the range may be what AWS refused", d.m.view.tab, d.m.offered())
	}
}

func TestTabOpenedAfterAFailedChartFetchesTheAskedRange(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	d.m.cfg.Now = func() time.Time { return testNow.Add(30 * time.Minute) }
	f.Errs = map[string]error{"Load": &aws.Error{Kind: aws.KindThrottled, Op: "pi:GetResourceMetrics"}}
	d.key("r")
	want := f.LastLoadQuery()
	d.key("3")
	if q := f.LastTopQuery(); !q.Start.Equal(want.Start) || !q.End.Equal(want.End) {
		t.Errorf("hosts fetched %v–%v, want the refresh's %v–%v, not the stale chart's", q.Start, q.End, want.Start, want.End)
	}
}

func TestCursorStaysOnItsRowAmongSharedNames(t *testing.T) {
	f := tabsFake(aws.GroupHosts)
	f.TopByTab[aws.GroupHosts] = aws.Top{Rows: []aws.Row{
		{ID: "Unknown", Text: "Unknown", SupportID: "H-2", Total: 1},
		{ID: "Unknown", Text: "Unknown", SupportID: "H-1", Total: 1},
	}}
	d := open(t, f)
	d.resize(140, 40)
	d.key("3")
	if rows := d.m.rows(); rows[0].SupportID != "H-1" {
		t.Errorf("shared names in order %v, want H-1 first: by Support ID after the name", rows)
	}
	d.key("down")
	d.key("r")
	if r := d.m.rows()[d.m.view.cursor]; r.SupportID != "H-2" {
		t.Errorf("after a refresh the cursor is on %s, want H-2 kept (F7)", r.SupportID)
	}
}

func TestBreadcrumbNamesAnEmptyTab(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	f.TopByTab[aws.GroupHosts] = aws.Top{}
	d.key("3")
	if l := line(plain(d.view()), "instances /"); !strings.Contains(l, "instances / db-1 / hosts") {
		t.Errorf("breadcrumb %q, want the empty tab named", l)
	}
}

func TestRejectedTabStaysRemovedOnReopen(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	f.TopErrs = map[aws.Group]error{aws.GroupHosts: rejected}
	d.key("3")
	d.key("esc")
	d.key("enter")
	if got := d.m.offered(); len(got) != 2 {
		t.Errorf("reopened instance offers %v, want hosts removed for the session", got)
	}
	d.m.view.inst.ResourceID = "db-OTHER" // another instance: its own removals
	if got := d.m.offered(); len(got) != 3 {
		t.Errorf("another instance offers %v, want hosts", got)
	}
}

func TestRejectedSQLOrWaitsShowsInThePanel(t *testing.T) {
	for _, g := range []aws.Group{aws.GroupSQL, aws.GroupWaits} {
		d, f := openTabs(t, aws.GroupHosts)
		f.TopErrs = map[aws.Group]error{g: rejected}
		d.key(map[aws.Group]string{aws.GroupSQL: "1", aws.GroupWaits: "2"}[g])
		d.key("r")
		if d.m.view.tab != g || len(d.m.offered()) != 3 {
			t.Errorf("rejected %v: tab %v, offered %v; want it kept (D17)", g, d.m.view.tab, d.m.offered())
		}
		if d.m.view.top.err == nil {
			t.Errorf("rejected %v: the panel shows no error (F4)", g)
		}
	}
}

func TestDeniedTabNamesThePermission(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	f.TopErrs = map[aws.Group]error{aws.GroupHosts: &aws.Error{Kind: aws.KindDenied, Op: "pi:DescribeDimensionKeys", Action: "pi:DescribeDimensionKeys"}}
	d.key("3")
	if v := plain(d.view()); !strings.Contains(v, "pi:DescribeDimensionKeys") || d.m.view.tab != aws.GroupHosts {
		t.Errorf("a denied tab must stay open and name the permission (F3):\n%s", v)
	}
}

func TestThrottledTabKeepsRowsStale(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	d.key("3")
	d.key("/")
	d.typeText("10.0")
	d.key("enter")
	d.key("down")
	if d.m.view.cursor != 1 {
		t.Fatalf("setup: cursor %d, want 1", d.m.view.cursor)
	}
	f.TopErrs = map[aws.Group]error{aws.GroupHosts: &aws.Error{Kind: aws.KindThrottled, Op: "pi:DescribeDimensionKeys"}}
	d.key("r")
	v := plain(d.view())
	if !strings.Contains(v, "10.0.0.7") || !strings.Contains(v, "stale") {
		t.Errorf("a throttled refresh must keep the rows, marked stale (F4):\n%s", v)
	}
	// D21's failed-call row: everything kept, and no call until the next
	// refresh or event.
	if mv := d.m.view; mv.tab != aws.GroupHosts || mv.filter != "10.0" || mv.cursor != 1 {
		t.Errorf("after a failed call: tab %v, filter %q, cursor %d; want hosts, 10.0, 1 kept (D21)", mv.tab, mv.filter, mv.cursor)
	}
	top, load := f.Calls("Top"), f.Calls("Load")
	d.quiet()
	if f.Calls("Top") != top || f.Calls("Load") != load {
		t.Errorf("a failed call was retried: %d Top and %d Load calls since, want none (D21)", f.Calls("Top")-top, f.Calls("Load")-load)
	}
}

func TestFailedCallKeepsTheWaitFollowed(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	d.key("3")
	d.key("w")
	only := d.m.view.only
	f.TopErrs = map[aws.Group]error{aws.GroupHosts: &aws.Error{Kind: aws.KindThrottled, Op: "pi:DescribeDimensionKeys"}}
	d.key("r")
	if d.m.view.only != only || only == "" {
		t.Errorf("after a failed call w follows %q, want %q kept (D21)", d.m.view.only, only)
	}
}

func TestRangeChangeAndWaitKeepTheTab(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	d.key("3")
	d.key("w")
	if d.m.view.tab != aws.GroupHosts {
		t.Errorf("w moved the tab to %v, want hosts kept (D21)", d.m.view.tab)
	}
	d.run(d.m.applyRange(d.m.rng))
	d.settleAll()
	if d.m.view.tab != aws.GroupHosts || f.LastTopQuery().Tab != aws.GroupHosts {
		t.Errorf("after a range change tab %v, last Top for %v; want hosts kept and fetched (D21)", d.m.view.tab, f.LastTopQuery().Tab)
	}
}

func TestLoadTiesGoByNameThenID(t *testing.T) {
	f := tabsFake(aws.GroupHosts)
	f.TopByTab[aws.GroupHosts] = aws.Top{Rows: []aws.Row{
		{ID: "z", Text: "beta", Total: 1}, {ID: "y", Text: "alpha", Total: 1},
		{ID: "x2", Text: "gamma", Total: 1}, {ID: "x1", Text: "gamma", Total: 1},
	}}
	d := open(t, f)
	d.resize(140, 40)
	d.key("3")
	rows := d.m.rows()
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	if got := strings.Join(ids, ","); got != "y,z,x1,x2" {
		t.Errorf("equal loads in order %s, want y,z,x1,x2: by name, then ID, whatever AWS's order (D7)", got)
	}
}

func TestNameSortMarksTheNameHeading(t *testing.T) {
	d, _ := openTabs(t, aws.GroupHosts)
	d.key("3")
	d.key("s")
	if l := line(plain(d.view()), "SUPPORT ID"); !strings.Contains(l, "HOST▼") || strings.Contains(l, "LOAD▼") {
		t.Errorf("headings %q, want the arrow on HOST (D7)", l)
	}
	d.key("S")
	if l := line(plain(d.view()), "SUPPORT ID"); !strings.Contains(l, "HOST▲") {
		t.Errorf("headings %q, want HOST▲ reversed", l)
	}
}

func TestTabThatDoesntSplitOutTheWaitSaysSo(t *testing.T) {
	d, _ := openTabs(t, aws.GroupUsers)
	d.key("4") // users: split by CPU only
	d.key("w")
	d.key("w") // IO:DataFileRead, which the users call doesn't split out
	if v := plain(d.view()); !strings.Contains(v, "the users tab doesn't split out IO:DataFileRead, so its users can't be told") {
		t.Errorf("users tab under a wait it doesn't split out:\n%s", v)
	}
}

func TestDefaultsMakeV010RefreshCalls(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	load, top := f.Calls("Load"), f.Calls("Top")
	d.key("r")
	if f.Calls("Load") != load+1 || f.Calls("Top") != top+1 {
		t.Errorf("refresh made %d Load and %d Top calls, want 1 and 1 (D19)", f.Calls("Load")-load, f.Calls("Top")-top)
	}
	q := f.LastTopQuery()
	if q.Tab != aws.GroupSQL || q.Slice != 0 {
		t.Errorf("default Top query = %+v, want the SQL tab by waits, v0.1.0's request (D19)", q)
	}
	if lq := f.LastLoadQuery(); lq.Slice != 0 || lq.Scope != (aws.Scope{}) {
		t.Errorf("default Load query = %+v, want unsliced and unscoped", lq)
	}
}

func TestHelpListsTheTabNumbers(t *testing.T) {
	d, _ := openTabs(t, aws.GroupHosts)
	d.key("?")
	if v := plain(d.view()); !strings.Contains(v, "Tabs") || !strings.Contains(v, "1–7") {
		t.Errorf("? help lacks the Tabs group and 1–7 (D5):\n%s", v)
	}
}

func TestKeyBarShowsTabWhenThereIsRoom(t *testing.T) {
	d, _ := openTabs(t, aws.GroupHosts)
	d.resize(200, 40)
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "tab tabs") {
		t.Errorf("200-column key bar %q lacks tab tabs (D20)", bar)
	}
	d.resize(160, 40)
	bar := plain(lastLine(d.view()))
	if strings.Contains(bar, "tab tabs") || !strings.Contains(bar, "z local/UTC") {
		t.Errorf("160-column key bar %q, want tab dropped before v0.1.0's keys (D20)", bar)
	}
}

func TestBreadcrumbDropsTheTabsPlaceBeforeTheClass(t *testing.T) {
	i := viewInst()
	// A short identifier: at 80 columns the class fits once the tab's
	// place has gone, and not with it.
	i.ID, i.Class, i.EngineVersion, i.ReplicaOf = "db-1x", "db.r6g.16xlarge", "18.3", "db-primary"
	d := open(t, fakeWith(i))
	d.resize(80, 24)
	l := line(plain(d.view()), "instances /")
	if strings.Contains(l, "SQL 1 of 2") || !strings.Contains(l, "16xlarge") {
		t.Errorf("breadcrumb %q, want the tab's place dropped and the class kept (spec §4, R1b B13)", l)
	}
}
