package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

// usersLoad is the chart split by user.
func usersLoad() aws.Load {
	return aws.Load{
		Total: pts(1, 2, 3, 2),
		BySlice: []aws.Series{
			{Name: "report_ro", Points: pts(0.5, 1, 2, 1)},
			{Name: "app", Points: pts(0.5, 0.5, 0.5, 0.5)},
		},
		Other: pts(0, 0.5, 0.5, 0.5),
	}
}

// usersSQL is top SQL split by user.
func usersSQL() aws.Top {
	return aws.Top{
		Partitions: []string{"report_ro", "app"},
		Rows: []aws.Row{
			{ID: "s1", Text: "SELECT * FROM orders WHERE id = ?", Total: 3, BySlice: []float64{2, 1}},
			{ID: "s2", Text: "UPDATE stock SET n = n - ?", Total: 1, BySlice: []float64{0, 1}},
		},
	}
}

// slicesFake is tabsFake(groups...) answering the users slice.
func slicesFake(groups ...aws.Group) *awstest.Fake {
	f := tabsFake(groups...)
	f.LoadBySlice = map[aws.Group]aws.Load{aws.GroupUsers: usersLoad()}
	f.TopBySlice = map[aws.Group]aws.Top{aws.GroupUsers: usersSQL()}
	return f
}

// openSlices opens slicesFake(groups...)'s view at 140×40.
func openSlices(t *testing.T, groups ...aws.Group) (*driver, *awstest.Fake) {
	t.Helper()
	f := slicesFake(groups...)
	d := open(t, f)
	d.resize(140, 40)
	return d, f
}

// chartTitle is the chart's top border, as text.
func chartTitle(d *driver) string { return line(plain(d.view()), "Database load") }

func TestSliceKeyCyclesTheInstancesSlicesInConsoleOrder(t *testing.T) {
	d, _ := openSlices(t, aws.GroupHosts, aws.GroupUsers, aws.GroupDatabases)
	got := make([]aws.Group, 0, 5)
	for range 5 {
		d.key("b")
		got = append(got, d.m.view.slice)
	}
	want := []aws.Group{aws.GroupSQL, aws.GroupUsers, aws.GroupHosts, aws.GroupDatabases, aws.GroupWaits}
	if !slices.Equal(got, want) {
		t.Errorf("b steps %v, want the console's order %v, back to waits", got, want)
	}
	d.key("B")
	if d.m.view.slice != aws.GroupDatabases {
		t.Errorf("B from waits gave %v, want databases", d.m.view.slice)
	}
}

func TestChartTitleNamesTheSlice(t *testing.T) {
	d, _ := openSlices(t, aws.GroupUsers)
	waitsWide := chartTitle(d)
	d.key("b")
	d.key("b")
	if l := chartTitle(d); !strings.Contains(l, "Database load · average active sessions (AAS) by user") {
		t.Errorf("wide title %q, want it to name the user slice", l)
	}
	d.resize(100, 40)
	if l := chartTitle(d); !strings.Contains(l, "Database load · by user") {
		t.Errorf("narrow title %q, want it to name the user slice", l)
	}
	if !strings.Contains(waitsWide, "(AAS) by wait") {
		t.Errorf("waits' title %q, want v0.1.0's", waitsWide)
	}
}

func TestWaitsSliceKeepsV010Title(t *testing.T) {
	d, _ := openSlices(t, aws.GroupUsers)
	d.resize(100, 40)
	if l := chartTitle(d); !strings.Contains(l, "Database load · AAS") {
		t.Errorf("narrow waits title %q, want v0.1.0's", l)
	}
}

func TestSliceChangeMakesOneChartAndOneTabCall(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	loads, tops, b := f.Calls("Load"), f.Calls("Top"), d.m.view.asked
	d.key("b")
	d.key("b")
	if n, m := f.Calls("Load")-loads, f.Calls("Top")-tops; n != 2 || m != 2 {
		t.Errorf("two slice changes made %d chart and %d tab calls, want 2 and 2 (D4)", n, m)
	}
	lq, tq := f.LastLoadQuery(), f.LastTopQuery()
	if lq.Slice != aws.GroupUsers || tq.Slice != aws.GroupUsers || tq.Tab != aws.GroupSQL {
		t.Errorf("chart by %v, rows by %v on tab %v; want both by users on SQL", lq.Slice, tq.Slice, tq.Tab)
	}
	if !lq.Start.Equal(b.Start) || !tq.End.Equal(b.End) || lq.Period != b.Period {
		t.Errorf("slice fetched %v–%v by %v, want the chart's %v–%v by %v", lq.Start, tq.End, lq.Period, b.Start, b.End, b.Period)
	}
}

func TestDefaultSliceMakesV010Queries(t *testing.T) {
	_, f := openSlices(t, aws.GroupUsers)
	if s := f.LastLoadQuery().Slice; s != 0 && s != aws.GroupWaits {
		t.Errorf("default chart by %v, want waits (D19)", s)
	}
	if s := f.LastTopQuery().Slice; s != 0 && s != aws.GroupWaits {
		t.Errorf("default rows by %v, want waits (D19)", s)
	}
}

func TestFastSliceSwitchingDropsTheEarlierResults(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	f.Block = make(chan struct{})
	d.send(press("b")) // SQL
	d.send(press("b")) // users
	waitFor(t, func() bool { return f.Cancelled() == 2 })
	close(f.Block)
	d.settleAll()
	if got := f.Cancelled(); got != 2 {
		t.Errorf("%d calls cancelled, want the SQL slice's chart and tab calls (F5)", got)
	}
	if l := labelsOf(&d.m.view).series; !slices.Equal(l, []string{"report_ro", "app"}) {
		t.Errorf("chart's series %q, want the users slice's alone", l)
	}
}

func TestSliceChangeKeepsTabFilterCursorClearsWait(t *testing.T) {
	d, _ := openSlices(t, aws.GroupUsers)
	d.key("w")
	d.key("/")
	d.key("o")
	d.key("enter")
	d.key("j")
	filter, cursor := d.m.view.filter, d.m.view.cursor
	d.key("b")
	v := &d.m.view
	if v.only != "" || v.tab != aws.GroupSQL || v.filter != filter || v.cursor != cursor {
		t.Errorf("after b: following %q, tab %v, filter %q, cursor %d; want none, SQL, %q, %d (D21)", v.only, v.tab, v.filter, v.cursor, filter, cursor)
	}
}

func TestWaitFollowsAUserSeriesWithNoCall(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("b")
	d.key("b")
	tops := f.Calls("Top")
	d.key("w")
	if d.m.view.only != "report_ro" {
		t.Fatalf("w follows %q, want report_ro", d.m.view.only)
	}
	if n := f.Calls("Top") - tops; n != 0 {
		t.Errorf("w made %d calls, want none (D3)", n)
	}
	if a := aboutLine(d.view()); !strings.Contains(a, "following user report_ro") {
		t.Errorf("first line %q, want following user report_ro", a)
	}
	if rows := d.m.rows(); len(rows) != 1 || rows[0].ID != "s1" {
		t.Errorf("rows %v, want only s1, which has report_ro's load", rows)
	}
}

func TestRowsHeadingNamesTheSlice(t *testing.T) {
	d, _ := openSlices(t, aws.GroupUsers)
	if !strings.Contains(plain(d.view()), " WAITS ") {
		t.Fatalf("waits slice's heading lacks WAITS")
	}
	d.key("b")
	d.key("b")
	if v := plain(d.view()); !strings.Contains(v, " USERS ") || strings.Contains(v, " WAITS ") {
		t.Errorf("users slice's rows heading isn't USERS:\n%s", v)
	}
}

func TestSliceWithNoSeriesDrawsOnlyOtherNamedNoData(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	f.LoadBySlice[aws.GroupUsers] = aws.Load{Total: pts(1, 1, 1, 1), Other: pts(1, 1, 1, 1)}
	d.key("b")
	d.key("b")
	if v := plain(d.view()); !strings.Contains(v, "■ no user data") {
		t.Errorf("legend lacks \"no user data\" (F1):\n%s", v)
	}
}

func TestUntrustedSeriesNamesAreSanitised(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	f.LoadBySlice[aws.GroupUsers] = aws.Load{Total: pts(1, 1, 1, 1),
		BySlice: []aws.Series{{Name: "evil\x1b]52;c;aGk=\x07", Points: pts(1, 1, 1, 1)}}, Other: pts(0, 0, 0, 0)}
	d.key("b")
	d.key("b")
	if v := d.view(); strings.Contains(v, "\x1b]52") || !strings.Contains(plain(v), `evil\x1b]52`) {
		t.Errorf("a user's escape reached the screen, or its name isn't shown escaped (F8)")
	}
}

func TestRejectedSliceIsRemovedAndChartGoesBackToWaits(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	f.LoadErrs = map[aws.Group]error{aws.GroupSQL: rejected}
	d.key("b")
	v := &d.m.view
	if v.slice != aws.GroupWaits && v.slice != 0 {
		t.Errorf("slice %v, want waits after SQL's refusal (D17)", v.slice)
	}
	if !strings.Contains(plain(d.view()), "by SQL isn't available for this instance") {
		t.Errorf("no line says the SQL slice was removed")
	}
	if v.load.err != nil || !v.load.have {
		t.Errorf("chart error %v, have %v; want waits' chart drawn", v.load.err, v.load.have)
	}
	d.key("b")
	if v.slice != aws.GroupUsers {
		t.Errorf("b went to %v, want users: SQL is gone", v.slice)
	}
}

func TestRejectedSliceStaysRemovedOnReopen(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	f.LoadErrs = map[aws.Group]error{aws.GroupSQL: rejected}
	d.key("b")
	d.key("esc")
	d.key("enter")
	d.key("b")
	if d.m.view.slice != aws.GroupUsers {
		t.Errorf("b after reopening went to %v, want users: SQL stays removed this session", d.m.view.slice)
	}
}

func TestRejectionAfterAFailedChartIsShownNotRemoved(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	f.Errs = map[string]error{"Load": rejected} // the range itself is refused
	d.key("r")
	f.Errs = nil
	f.LoadErrs = map[aws.Group]error{aws.GroupSQL: rejected}
	d.key("b")
	if d.m.view.slice != aws.GroupSQL || d.m.view.load.err == nil {
		t.Errorf("slice %v, error %v; want SQL kept, with the error shown", d.m.view.slice, d.m.view.load.err)
	}
}

func TestRejectionOfASliceThatAnsweredIsShownNotRemoved(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("b")
	f.LoadErrs = map[aws.Group]error{aws.GroupSQL: rejected}
	d.key("r")
	if d.m.view.slice != aws.GroupSQL || d.m.view.load.err == nil {
		t.Errorf("slice %v, error %v; want SQL kept: it has answered over this range", d.m.view.slice, d.m.view.load.err)
	}
}

func TestWaitsIsNeverRemoved(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("B") // users
	f.LoadErrs = map[aws.Group]error{aws.GroupWaits: rejected, 0: rejected}
	d.key("b") // waits
	if d.m.view.slice != aws.GroupWaits && d.m.view.slice != 0 {
		t.Errorf("slice %v, want waits kept", d.m.view.slice)
	}
	if d.m.view.load.err == nil {
		t.Errorf("waits' refusal isn't shown")
	}
	if strings.Contains(plain(d.view()), "isn't available") {
		t.Errorf("waits' refusal said a slice was removed")
	}
	if got := d.m.slices(); len(got) != 3 {
		t.Errorf("slices %v, want waits, SQL and users still offered", got)
	}
}

func TestDetailNamesTheSliceAndKeepsItsNames(t *testing.T) {
	f := slicesFake(aws.GroupUsers)
	f.Examples = map[string]string{"s1": "q1"}
	f.SQLTexts = map[string]aws.SQLText{"q1": {Text: "SELECT 1", Status: "AVAILABLE"}}
	top := usersSQL()
	top.Partitions[0] = "svc:report"
	f.TopBySlice[aws.GroupUsers] = top
	d := open(t, f)
	d.resize(100, 40) // narrow: waits would show only their event
	d.key("b")
	d.key("b")
	d.key("enter")
	v := plain(d.view())
	if !strings.Contains(v, "USERS") || strings.Contains(v, "WAITS") {
		t.Errorf("detail's heading doesn't name the users slice:\n%s", v)
	}
	if !strings.Contains(v, "svc:report") {
		t.Errorf("detail cut the user svc:report to its last part:\n%s", v)
	}
}

func TestRejectionBeforeTheLastSliceAnsweredIsShownNotRemoved(t *testing.T) {
	// The chart's last answer failed; a second b before the first slice
	// answers must not take the reset panel for a clean answer.
	d, f := openSlices(t, aws.GroupUsers)
	f.Errs = map[string]error{"Load": &aws.Error{Kind: aws.KindThrottled, Op: "pi:GetResourceMetrics"}}
	d.key("r")
	f.Errs = nil
	f.LoadErrs = map[aws.Group]error{aws.GroupSQL: rejected, aws.GroupUsers: rejected}
	f.Block = make(chan struct{})
	d.send(press("b")) // SQL
	d.send(press("b")) // users
	waitFor(t, func() bool { return f.Cancelled() == 2 })
	close(f.Block)
	d.settleAll()
	if d.m.view.slice != aws.GroupUsers || len(d.m.slices()) != 3 {
		t.Errorf("slice %v, offered %v; want users kept: the chart's last answer failed", d.m.view.slice, d.m.slices())
	}
}

func TestRejectionOverANewRangeIsShownNotRemoved(t *testing.T) {
	// A refresh over another range is in flight: the range is unproven,
	// so the slice's refusal may be the range's.
	d, f := openSlices(t, aws.GroupUsers)
	d.m.cfg.Now = func() time.Time { return testNow.Add(30 * time.Minute) }
	f.Block = make(chan struct{})
	d.send(press("r"))
	waitFor(t, func() bool { return f.Calls("Load") == 2 })
	f.LoadErrs = map[aws.Group]error{aws.GroupSQL: rejected}
	d.send(press("b"))
	close(f.Block)
	d.settleAll()
	if d.m.view.slice != aws.GroupSQL || d.m.view.load.err == nil {
		t.Errorf("slice %v, error %v; want SQL kept, with the error shown", d.m.view.slice, d.m.view.load.err)
	}
}

func TestRefreshAfterASliceChangeIsNotItsFirstAnswer(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	f.Block = make(chan struct{})
	d.send(press("b"))
	waitFor(t, func() bool { return f.Calls("Load") == 2 })
	d.m.cfg.Now = func() time.Time { return testNow.Add(30 * time.Minute) }
	f.LoadErrs = map[aws.Group]error{aws.GroupSQL: rejected}
	d.send(press("r")) // a new range, unproven
	close(f.Block)
	d.settleAll()
	if d.m.view.slice != aws.GroupSQL || d.m.view.load.err == nil {
		t.Errorf("slice %v, error %v; want SQL kept: the refusal came over a new range", d.m.view.slice, d.m.view.load.err)
	}
}

func TestNarrowLegendKeepsAHostsWholeName(t *testing.T) {
	labels := []string{"fe80::1", "10.0.0.7:5432", "other"}
	s := newStyles(newTheme(true))
	got := plain(s.legend(labels, s.coloursFor(labels[:2]), 30, "", false))
	if !strings.Contains(got, "fe80::1") {
		t.Errorf("narrow host legend %q, want names whole, not cut after a colon", got)
	}
}

func TestHelpListsTheSliceKeys(t *testing.T) {
	d, _ := openSlices(t, aws.GroupUsers)
	d.key("?")
	if !strings.Contains(plain(d.view()), "b/B") {
		t.Errorf("? help lacks b/B")
	}
}

func TestSQLSeriesUseTheDigestsFirstWords(t *testing.T) {
	v := &viewState{slice: aws.GroupSQL}
	v.load.data.BySlice = []aws.Series{{Key: "d1", Name: "SELECT name, email FROM customers WHERE id = ?"}}
	if got := labelsOf(v).series; got[0] != "SELECT name, email FROM" {
		t.Errorf("label %q, want the first words that fit %d cells", got[0], sqlLabelWidth)
	}
	v.load.data.BySlice[0].Name = "SELECT_a_very_long_function_name_that_never_ends()"
	if got := labelsOf(v).series[0]; len([]rune(got)) != sqlLabelWidth || got[len(got)-len("…"):] != "…" {
		t.Errorf("label %q, want a first word cut to %d cells with …", got, sqlLabelWidth)
	}
}

func TestRepeatedSeriesNamesGetDistinctLabelsAndColours(t *testing.T) {
	v := &viewState{slice: aws.GroupSQL}
	v.load.data.BySlice = []aws.Series{
		{Key: "d1", Name: "SELECT * FROM orders WHERE id = ?"},
		{Key: "d2", Name: "SELECT * FROM orders WHERE customer = ?"},
	}
	v.top.data = aws.Top{Partitions: []string{"SELECT * FROM orders WHERE customer = ?", "SELECT * FROM orders WHERE id = ?"}, PartitionKeys: []string{"d2", "d1"}}
	set := labelsOf(v)
	if set.series[0] == set.series[1] || set.series[1] != set.series[0]+" (2)" {
		t.Errorf("labels %q, want the second digest's marked (2)", set.series)
	}
	if !slices.Equal(set.parts, []string{set.series[1], set.series[0]}) {
		t.Errorf("rows' labels %q, want the chart's by key, %q", set.parts, set.series)
	}
	s := newStyles(newTheme(true))
	c := s.coloursFor(set.order)
	if c[set.series[0]].Render("x") == c[set.series[1]].Render("x") {
		t.Errorf("both digests drawn in one colour")
	}
}

func TestSameTextUnderTwoKeysIsTwoSeries(t *testing.T) {
	v := &viewState{slice: aws.GroupSQL}
	v.load.data.BySlice = []aws.Series{{Key: "d1", Name: "COMMIT"}, {Key: "d2", Name: "COMMIT"}}
	if got := labelsOf(v).series; !slices.Equal(got, []string{"COMMIT", "COMMIT (2)"}) {
		t.Errorf("labels %q, want one per digest", got)
	}
}

func TestWaitsLabelsAreTheSanitisedNames(t *testing.T) {
	v := &viewState{}
	v.load.data.BySlice = []aws.Series{{Name: "IO:DataFileRead"}, {Name: "Lock:\x1b[31m"}}
	if got := labelsOf(v).series; !slices.Equal(got, []string{"IO:DataFileRead", `Lock:\x1b[31m`}) {
		t.Errorf("labels %q, want the names, sanitised and not shortened", got)
	}
}
