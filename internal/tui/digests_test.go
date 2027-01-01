package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

// stmts is a digest's statements: s1's two literals, split by wait in
// the opposite order to the rows' partitions.
func stmts() aws.Top {
	return aws.Top{
		Partitions:    []string{"IO:DataFileRead", "CPU"},
		PartitionKeys: []string{"IO:DataFileRead", "CPU"},
		Rows: []aws.Row{
			{ID: "q7", Text: "SELECT * FROM orders WHERE id = 7", Total: 2, BySlice: []float64{2, 0}},
			{ID: "q9", Text: "SELECT * FROM orders WHERE id = 9", Total: 1, BySlice: []float64{0, 1}},
		},
	}
}

// digestsFake is slicesFake with users, answering Statements.
func digestsFake() *awstest.Fake {
	f := slicesFake(aws.GroupUsers)
	f.StatementsResult = stmts()
	return f
}

func openDigests(t *testing.T) (*driver, *awstest.Fake) {
	t.Helper()
	f := digestsFake()
	d := open(t, f)
	d.resize(140, 40)
	return d, f
}

func TestPlusExpandsTheDigestIntoItsStatements(t *testing.T) {
	d, f := openDigests(t)
	d.key("+")
	if n := f.Calls("Statements"); n != 1 {
		t.Errorf("expanding made %d Statements calls, want 1 (D14)", n)
	}
	if q := f.LastStatementsQuery(); q.Digest != "s1" || q.Slice != 0 || q.ResourceID != "db-RES1" {
		t.Errorf("Statements query %+v, want s1's, by waits", q)
	}
	v := plain(d.view())
	for _, want := range []string{"▾ SELECT * FROM orders WHERE id = ?", "↳ SELECT * FROM orders WHERE id = 7", "↳ SELECT * FROM orders WHERE id = 9"} {
		if !strings.Contains(v, want) {
			t.Errorf("view lacks %q (D13):\n%s", want, v)
		}
	}
	if l, _ := d.m.lineAt(); l.child || l.row.ID != "s1" {
		t.Errorf("cursor on %+v, want the digest", l)
	}
}

func TestPlusOnTheOpenDigestDoesNothing(t *testing.T) {
	d, f := openDigests(t)
	d.key("+")
	d.key("+")
	if n := f.Calls("Statements"); n != 1 {
		t.Errorf("+ on the open digest made a call: %d, want 1 in all", n)
	}
}

func TestPlusOnAnotherDigestCollapsesTheFirst(t *testing.T) {
	d, f := openDigests(t)
	d.key("+")
	d.key("G") // s2, under s1's two statements
	d.key("+")
	if d.m.view.open == nil || d.m.view.open.digest.ID != "s2" || f.LastStatementsQuery().Digest != "s2" {
		t.Fatalf("after + on s2 the open digest is %+v, want s2", d.m.view.open)
	}
	if n := strings.Count(plain(d.view()), "↳"); n != 2 {
		t.Errorf("%d statements drawn, want s2's 2 only: s1 collapsed", n)
	}
}

func TestMinusCollapsesFromAChild(t *testing.T) {
	d, f := openDigests(t)
	d.key("+")
	d.key("j")
	if l, _ := d.m.lineAt(); !l.child {
		t.Fatalf("j from the digest isn't on its statement")
	}
	calls := f.Calls("Statements") + f.Calls("Load") + f.Calls("Top")
	d.key("-")
	if d.m.view.open != nil || d.m.view.cursor != 0 || strings.Contains(plain(d.view()), "↳") {
		t.Errorf("- on a child: open %v, cursor %d; want collapsed onto the digest", d.m.view.open, d.m.view.cursor)
	}
	if n := f.Calls("Statements") + f.Calls("Load") + f.Calls("Top"); n != calls {
		t.Errorf("collapsing made %d calls, want none", n-calls)
	}
}

func TestCursorMovesThroughChildren(t *testing.T) {
	d, _ := openDigests(t)
	d.key("+")
	ids := make([]string, 0, 4)
	for range 4 {
		l, _ := d.m.lineAt()
		ids = append(ids, l.row.ID)
		d.key("j")
	}
	if got := strings.Join(ids, ","); got != "s1,q7,q9,s2" {
		t.Errorf("j stepped %s, want s1,q7,q9,s2", got)
	}
}

func TestRefreshRefetchesTheStatements(t *testing.T) {
	d, f := openDigests(t)
	d.key("+")
	s, l, tp := f.Calls("Statements"), f.Calls("Load"), f.Calls("Top")
	d.key("r")
	if a, b, c := f.Calls("Statements")-s, f.Calls("Load")-l, f.Calls("Top")-tp; a != 1 || b != 1 || c != 1 {
		t.Errorf("a refresh made %d Statements, %d Load, %d Top calls; want 1 each (D18)", a, b, c)
	}
	if d.m.view.open == nil {
		t.Errorf("a refresh collapsed the digest")
	}
}

func TestSliceChangeResplitsTheStatements(t *testing.T) {
	d, f := openDigests(t)
	d.key("+")
	s := f.Calls("Statements")
	d.key("b") // by SQL
	if n := f.Calls("Statements") - s; n != 1 || f.LastStatementsQuery().Slice != aws.GroupSQL {
		t.Errorf("slice change made %d Statements calls by %v, want 1 by SQL (D4)", n, f.LastStatementsQuery().Slice)
	}
	f.Block = make(chan struct{})
	d.send(press("b"))
	waitFor(t, func() bool { return f.Calls("Statements") == s+2 })
	cancelled := f.Cancelled()
	d.send(press("b")) // again, before it answers
	waitFor(t, func() bool { return f.Cancelled() >= cancelled+3 })
	close(f.Block)
	d.settleAll()
	if d.m.view.open == nil || d.m.view.open.stmts.err != nil {
		t.Errorf("after quick slice changes: open %v; want the digest open, its statements clean", d.m.view.open)
	}
}

func TestTabChangeCollapses(t *testing.T) {
	d, f := openDigests(t)
	d.key("+")
	d.stepTab("right")
	d.stepTab("left")
	if d.m.view.open != nil || f.Calls("Statements") != 1 {
		t.Errorf("tab and back: open %v, %d Statements calls; want collapsed, no new call (D21)", d.m.view.open, f.Calls("Statements"))
	}
}

func TestRangeChangeCollapses(t *testing.T) {
	d, f := openDigests(t)
	d.key("+")
	pick(d, 30*time.Minute)
	d.settleAll()
	if d.m.view.open != nil || f.Calls("Statements") != 1 {
		t.Errorf("range change: open %v, %d Statements calls; want collapsed, no new call (F12)", d.m.view.open, f.Calls("Statements"))
	}
}

func TestAnotherInstanceOpensCollapsed(t *testing.T) {
	f := twoViews(nil)
	f.StatementsResult = stmts()
	d := open(t, f)
	d.resize(140, 40)
	d.key("+")
	openSecond(d)
	if d.m.view.open != nil || f.Calls("Statements") != 1 {
		t.Errorf("db-2 opened with %v open, %d Statements calls; want collapsed (D21)", d.m.view.open, f.Calls("Statements"))
	}
}

func TestDetailAndWaitKeepTheDigestOpen(t *testing.T) {
	d, f := openDigests(t)
	d.key("+")
	d.key("enter") // the digest's detail
	d.key("esc")
	d.key("w")
	if d.m.view.open == nil || f.Calls("Statements") != 1 {
		t.Errorf("the detail and w: open %v, %d Statements calls; want kept, no call (D21)", d.m.view.open, f.Calls("Statements"))
	}
}

func TestCollapsedThenExpandedFetchesAgain(t *testing.T) {
	d, f := openDigests(t)
	d.key("+")
	d.key("-")
	d.key("+")
	if n := f.Calls("Statements"); n != 2 {
		t.Errorf("%d Statements calls, want 2: collapsed statements are dropped (D14)", n)
	}
}

func TestRefreshWithoutTheDigestCollapses(t *testing.T) {
	d, f := openDigests(t)
	d.key("+")
	f.TopResult.Rows = f.TopResult.Rows[1:] // s1 gone
	d.key("r")
	if d.m.view.open != nil || strings.Contains(plain(d.view()), "↳") {
		t.Errorf("rows without s1: open %v; want collapsed", d.m.view.open)
	}
}

func TestDefaultsMakeNoStatementsCall(t *testing.T) {
	d, f := openDigests(t)
	d.key("r")
	if n := f.Calls("Statements"); n != 0 {
		t.Errorf("%d Statements calls with nothing expanded, want none (D19)", n)
	}
}

func TestChildBarsUseTheChartsColours(t *testing.T) {
	d, _ := openDigests(t)
	d.key("+")
	colours := d.m.st.waitColours(&d.m.view)
	prefix := func(label string) string {
		return strings.Split(d.m.st.styleFor(colours, label).Render("x"), "x")[0]
	}
	io, cpu := prefix("IO:DataFileRead"), prefix("CPU")
	if io == "" || io == cpu {
		t.Skip("no colours to tell apart")
	}
	if raw := rawLine(d.view(), "id = 7"); !strings.Contains(raw, io) || strings.Contains(raw, cpu) {
		t.Errorf("q7's bar, all IO, isn't drawn in IO's colour alone: %q", raw)
	}
}

func TestEmptyDigestSaysNoStatementsCaptured(t *testing.T) {
	d, f := openDigests(t)
	f.StatementsResult = aws.Top{}
	d.key("+")
	if !strings.Contains(plain(d.view()), "no statements captured for this digest") || d.m.view.open == nil {
		t.Errorf("an empty digest doesn't say so, or collapsed (F10)")
	}
	d.key("j")
	d.key("enter")
	if d.m.screen != screenInstance || d.m.view.scope != nil {
		t.Errorf("enter on the note opened or scoped something")
	}
}

func TestStatementsFailureShowsAndKeepsChildren(t *testing.T) {
	d, f := openDigests(t)
	d.key("+")
	f.Errs = map[string]error{"Statements": &aws.Error{Kind: aws.KindThrottled, Op: "pi:DescribeDimensionKeys"}}
	d.key("r")
	v := plain(d.view())
	if !strings.Contains(v, "id = 7") || !strings.Contains(v, "can't list statements") {
		t.Errorf("a failed refetch should keep the statements and say so (F4):\n%s", v)
	}
	d.key("-")
	d.key("+")
	if v := plain(d.view()); strings.Contains(v, "id = 7") || !strings.Contains(v, "can't list statements") {
		t.Errorf("a failed first fetch should say so alone:\n%s", v)
	}
}

func TestChildTextIsSanitisedOnOneLine(t *testing.T) {
	d, f := openDigests(t)
	f.StatementsResult.Rows[0].Text = "SELECT 1\n-- \x1b]52;c;aGk=\x07 evil"
	d.key("+")
	v := d.view()
	if strings.Contains(v, "\x1b]52") || !strings.Contains(plain(v), `↳ SELECT 1 -- \x1b]52`) {
		t.Errorf("a statement's escape or newline reached the screen (F8):\n%s", plain(v))
	}
}

// On Top SQL enter opens the detail, a digest's or a statement's, and
// never scopes the instance's chart: a digest's detail asks for a chart
// of its own, a statement's for none, and esc asks for nothing (D9,
// amended).
func TestEnterOnTheSQLTabScopesNothing(t *testing.T) {
	for _, c := range []struct {
		keys  []string
		chart int // the detail's own chart's calls
	}{{nil, 1}, {[]string{"+", "j"}, 0}} {
		d, f := openDigests(t)
		for _, k := range c.keys {
			d.key(k)
		}
		loads := f.Calls("Load")
		d.key("enter")
		d.settleAll()
		if d.m.screen != screenSQL || d.m.view.scope != nil || f.Calls("Load")-loads != c.chart {
			t.Errorf("enter after %q: screen %v, scope %v, %d chart calls; want the detail, unscoped, %d", c.keys, d.m.screen, d.m.view.scope, f.Calls("Load")-loads, c.chart)
		}
		d.key("esc")
		d.settleAll()
		if d.m.view.scope != nil || f.Calls("Load")-loads != c.chart {
			t.Errorf("esc after %q: scope %v, %d chart calls; want no more", c.keys, d.m.view.scope, f.Calls("Load")-loads-c.chart)
		}
	}
}

func TestEnterOnAChildOpensThatStatement(t *testing.T) {
	d, f := openDigests(t)
	f.SQLTexts = map[string]aws.SQLText{"q9": {Text: "SELECT * FROM orders WHERE id = 9 -- full", Status: "AVAILABLE"}}
	d.key("+")
	d.key("j")
	d.key("j") // q9
	d.key("enter")
	if d.m.screen != screenSQL || f.Calls("ExampleSQL") != 0 || f.LastSQLTextQuery().SQLID != "q9" {
		t.Fatalf("enter on q9: screen %v, %d ExampleSQL calls, text of %q; want q9's detail with no example call (D15)", d.m.screen, f.Calls("ExampleSQL"), f.LastSQLTextQuery().SQLID)
	}
	if !strings.Contains(plain(d.view()), "id = 9 -- full") {
		t.Errorf("detail lacks q9's text")
	}
	if !strings.Contains(plain(d.view()), "2 of 2") {
		t.Errorf("detail doesn't count q9 among the digest's statements")
	}
}

func TestClickOnAChildSelectsThenOpensIt(t *testing.T) {
	d, _ := openDigests(t)
	d.key("+")
	y := lineOf(d.view(), "↳ SELECT * FROM orders WHERE id = 9")
	d.send(click(y))
	if l, _ := d.m.lineAt(); l.row.ID != "q9" {
		t.Fatalf("a click on q9 put the cursor on %q", l.row.ID)
	}
	d.send(click(y))
	d.settleAll()
	if d.m.screen != screenSQL {
		t.Errorf("a second click on q9 didn't open it")
	}
}

func TestHelpListsPlusMinus(t *testing.T) {
	d, _ := openDigests(t)
	d.key("?")
	if !strings.Contains(plain(d.view()), "+/-") {
		t.Errorf("? help lacks +/-")
	}
}

func TestNarrowKeyBarDropsPlusMinusFirst(t *testing.T) {
	d, _ := openDigests(t)
	for w := 209; w > 150; w-- {
		d.resize(w, 40)
		bar := plain(lastLine(d.view()))
		if strings.Contains(bar, "+/- expand") {
			continue
		}
		if !strings.Contains(bar, "b/B slice") {
			t.Errorf("at %d columns the bar %q lost b with +/-, or before it", w, bar)
		}
		return
	}
	t.Errorf("+/- expand never dropped")
}

func TestSliceChangeDrawsStatementsWithoutTheOldSplit(t *testing.T) {
	d, f := openDigests(t)
	d.key("+")
	f.Block = make(chan struct{})
	d.send(press("b"))
	waitFor(t, func() bool { return f.Calls("Statements") == 2 })
	if r := d.m.view.open.stmts.data.Rows[0]; r.BySlice != nil {
		t.Errorf("q7 keeps its waits split %v under the SQL slice's heading while it's re-split", r.BySlice)
	}
	close(f.Block)
	d.settleAll()
}

func TestPlusOnAnotherDigestCancelsTheFirstsCall(t *testing.T) {
	d, f := openDigests(t)
	f.Block = make(chan struct{})
	d.send(press("+"))
	waitFor(t, func() bool { return f.Calls("Statements") == 1 })
	d.send(press("G"))
	d.send(press("+"))
	waitFor(t, func() bool { return f.Cancelled() >= 1 })
	close(f.Block)
	d.settleAll()
	if d.m.view.open == nil || d.m.view.open.digest.ID != "s2" {
		t.Errorf("open %+v, want s2", d.m.view.open)
	}
}

func TestChildBarsTakeTheirDigestsColourBySQL(t *testing.T) {
	d, f := openDigests(t)
	f.LoadBySlice[aws.GroupSQL] = aws.Load{Total: pts(3, 3), BySlice: []aws.Series{
		{Name: "UPDATE stock SET n = n - ?", Key: "s2", Points: pts(1, 1)},
		{Name: "SELECT * FROM orders WHERE id = ?", Key: "s1", Points: pts(2, 2)},
	}}
	d.key("b") // by SQL
	// Split by SQL, a statement's one partition is its digest, unnamed.
	f.StatementsResult = aws.Top{Partitions: []string{""}, PartitionKeys: []string{"s1"},
		Rows: []aws.Row{{ID: "q7", Text: "SELECT * FROM orders WHERE id = 7", Total: 2, BySlice: []float64{2}}}}
	d.key("+")
	colours := d.m.st.waitColours(&d.m.view)
	s1 := strings.Split(d.m.st.styleFor(colours, labelsOf(&d.m.view).series[1]).Render("x"), "x")[0]
	if s1 == "" {
		t.Skip("no colours")
	}
	if raw := rawLine(d.view(), "id = 7"); !strings.Contains(raw, s1) {
		t.Errorf("q7's bar isn't in its digest's colour %q: %q", s1, raw)
	}
}

func TestTickLeavesTheStatementsCallInFlight(t *testing.T) {
	f := digestsFake()
	d := openConfig(t, f, func(c *Config) { c.Refresh = time.Minute })
	d.resize(140, 40)
	f.Block = make(chan struct{})
	d.send(press("+"))
	waitFor(t, func() bool { return f.Calls("Statements") == 1 })
	id := d.m.view.open.stmts.id
	d.send(refreshTickMsg{gen: d.m.view.gen})
	if d.m.view.open.stmts.id != id {
		t.Errorf("a tick with the statements in flight restarted their call; want it left alone (F6)")
	}
	close(f.Block)
	d.settleAll()
}

func TestWaitNarrowsTheStatementsToo(t *testing.T) {
	d, _ := openDigests(t)
	d.key("+")
	d.key("w") // CPU
	if d.m.view.only != "CPU" {
		t.Fatalf("following %q, want CPU", d.m.view.only)
	}
	v := plain(d.view())
	if strings.Contains(v, "id = 7") {
		t.Errorf("q7, all IO, is shown while following CPU:\n%s", v)
	}
	if l := line(v, "id = 9"); !strings.Contains(l, "1.00") {
		t.Errorf("q9 reads %q, want its CPU part 1.00", l)
	}
}

func TestMinusOnAnotherDigestDoesNothing(t *testing.T) {
	d, _ := openDigests(t)
	d.key("+")
	d.key("G") // s2, not expanded
	d.key("-")
	if d.m.view.open == nil {
		t.Errorf("- on s2 collapsed s1")
	}
}

func TestCursorOnAGoneNoteMovesToItsDigest(t *testing.T) {
	d, f := openDigests(t)
	f.Errs = map[string]error{"Statements": &aws.Error{Kind: aws.KindThrottled, Op: "pi:DescribeDimensionKeys"}}
	d.key("+")
	d.key("j") // the note
	if l, _ := d.m.lineAt(); l.note == "" {
		t.Fatalf("j isn't on the note")
	}
	f.Errs = nil
	d.key("r")
	if l, _ := d.m.lineAt(); l.row.ID != "s1" || l.child {
		t.Errorf("after the note went the cursor is on %+v, want its digest s1", l)
	}
}

func TestEnterOnANoteDoesNothing(t *testing.T) {
	d, f := openDigests(t)
	f.StatementsResult = aws.Top{}
	d.key("+")
	d.key("j") // the note
	d.key("enter")
	if d.m.screen != screenInstance || f.Calls("ExampleSQL") != 0 || f.Calls("SQLText") != 0 {
		t.Errorf("enter on a note: screen %v, %d calls; want nothing", d.m.screen, f.Calls("ExampleSQL")+f.Calls("SQLText"))
	}
}

func TestPlusIsOnlyOfferedOnASQLDigest(t *testing.T) {
	d, f := openDigests(t)
	d.key("4") // users
	d.key("+")
	if d.m.keys.Expand.Enabled() || f.Calls("Statements") != 0 {
		t.Errorf("+ on the users tab: offered %v, %d calls; want neither", d.m.keys.Expand.Enabled(), f.Calls("Statements"))
	}
	d.key("1")
	d.key("+")
	d.key("j") // q7
	d.key("+")
	if n := f.Calls("Statements"); n != 1 || d.m.view.open.digest.ID != "s1" {
		t.Errorf("+ on a statement made %d calls in all, open %q; want 1 and s1", n, d.m.view.open.digest.ID)
	}
}

func TestStatementDetailHasItsSplitAndCount(t *testing.T) {
	d, f := openDigests(t)
	st := stmts()
	st.Rows = append(st.Rows, aws.Row{ID: "q3", Text: "SELECT * FROM orders WHERE id = 3", Total: 0.5, BySlice: []float64{0.5, 0}})
	f.StatementsResult = st
	f.SQLTexts = map[string]aws.SQLText{"q9": {Text: "SELECT * FROM orders WHERE id = 9", Status: "AVAILABLE"}}
	d.key("+")
	d.key("j")
	d.key("j") // q9, second by load
	d.key("enter")
	d.send(tea.WindowSizeMsg{Width: 120, Height: 40})
	v := d.view()
	if !strings.Contains(plain(v), "2 of 3") {
		t.Errorf("q9's detail doesn't read 2 of 3")
	}
	w := strings.Join(waitLines(t, v), "\n")
	if !strings.Contains(w, "■ CPU") || strings.Contains(w, "IO:DataFileRead") {
		t.Errorf("q9, all CPU, shows waits %q (D15)", w)
	}
}

func TestDetailCountsDigests(t *testing.T) {
	d, _ := openDigests(t)
	d.key("+")
	d.key("G") // s2
	d.key("enter")
	if c := line(plain(d.view()), "instances / db-1"); !strings.Contains(c, "SQL 2 of 2") {
		t.Errorf("s2's detail crumb reads %q, want SQL 2 of 2: digests, not statements", c)
	}
	if !strings.Contains(plain(d.view()), "2 of 2") || strings.Contains(plain(d.view()), "4 of") {
		t.Errorf("s2's detail doesn't read 2 of 2")
	}
}

func TestTopFailureKeepsTheDigestOpen(t *testing.T) {
	d, f := openDigests(t)
	d.key("+")
	f.Errs = map[string]error{"Top": &aws.Error{Kind: aws.KindThrottled, Op: "pi:DescribeDimensionKeys"}}
	d.key("r")
	if d.m.view.open == nil || !strings.Contains(plain(d.view()), "↳") {
		t.Errorf("a failed rows call collapsed the digest (D21)")
	}
}

func TestRefreshCancelsTheStatementsCallInFlight(t *testing.T) {
	d, f := openDigests(t)
	f.Block = make(chan struct{})
	d.send(press("+"))
	waitFor(t, func() bool { return f.Calls("Statements") == 1 })
	if !strings.Contains(plain(d.view()), "loading statements…") {
		t.Errorf("no loading note while the statements are fetched")
	}
	d.send(press("r"))
	waitFor(t, func() bool { return f.Cancelled() >= 1 })
	close(f.Block)
	d.settleAll()
}

func TestRefreshKeepsTheCursorOnItsStatement(t *testing.T) {
	d, f := openDigests(t)
	d.key("+")
	d.key("j")
	d.key("j")           // q9
	st := stmts()        // a new answer: the view holds the old one's rows
	st.Rows[1].Total = 5 // q9, now first
	f.StatementsResult = st
	d.key("r")
	if l, _ := d.m.lineAt(); l.row.ID != "q9" {
		t.Errorf("after a refresh the cursor is on %q, want q9 (D21)", l.row.ID)
	}
}

func TestClickBelowANoteLandsOnItsRow(t *testing.T) {
	d, f := openDigests(t)
	f.StatementsResult = aws.Top{}
	d.key("+")
	d.send(click(lineOf(d.view(), "UPDATE stock")))
	if l, _ := d.m.lineAt(); l.row.ID != "s2" {
		t.Errorf("a click on s2, below the note, put the cursor on %+v", l)
	}
	d.send(click(lineOf(d.view(), noteEmpty)))
	if l, _ := d.m.lineAt(); l.note == "" {
		t.Errorf("a click on the note put the cursor on %+v", l)
	}
}

func TestStatementsHaveNoStatistics(t *testing.T) {
	d, _ := openDigests(t)
	d.key("+")
	v := plain(d.view())
	if l := line(v, "id = 7"); strings.Contains(l, " - ") {
		t.Errorf("q7's line has statistics cells: %q", l)
	}
	col := func(l, mark string) int {
		before, _, _ := strings.Cut(l, mark)
		return len([]rune(before))
	}
	if col(line(v, "id = 7"), "↳") != col(line(v, "▾ SELECT"), "▾") {
		t.Errorf("q7's text doesn't line up with its digest's")
	}
}

func TestEnterOnAStatementUnderWShowsItsWholeLoad(t *testing.T) {
	d, f := openDigests(t)
	st := stmts()
	st.Rows[1].Total, st.Rows[1].BySlice = 1.5, []float64{0.5, 1} // q9: IO 0.5, CPU 1
	f.StatementsResult = st
	f.SQLTexts = map[string]aws.SQLText{"q9": {Text: "SELECT * FROM orders WHERE id = 9", Status: "AVAILABLE"}}
	d.key("+")
	d.key("w") // CPU: q7 goes, q9 reads 1.00
	d.key("j")
	if l, _ := d.m.lineAt(); l.row.ID != "q9" {
		t.Fatalf("cursor on %q, want q9", l.row.ID)
	}
	d.key("enter")
	if v := plain(d.view()); !strings.Contains(v, "1.50 AAS") {
		t.Errorf("q9's detail under w doesn't show its whole 1.50 AAS:\n%s", v)
	}
}

func TestWaitHidingEveryStatementSaysSo(t *testing.T) {
	d, f := openDigests(t)
	f.StatementsResult = aws.Top{Partitions: []string{"IO:DataFileRead", "CPU"}, PartitionKeys: []string{"IO:DataFileRead", "CPU"},
		Rows: []aws.Row{{ID: "q7", Text: "SELECT * FROM orders WHERE id = 7", Total: 2, BySlice: []float64{0, 2}}}}
	d.key("+")
	for d.m.view.only != "IO:DataFileRead" {
		d.key("w")
	}
	if d.m.view.open == nil || !strings.Contains(plain(d.view()), "no statement has load in IO:DataFileRead") {
		t.Errorf("following IO, with no statement in it, doesn't say so:\n%s", plain(d.view()))
	}
}

func TestFilterHidingTheDigestKeepsItOpenWithoutCalls(t *testing.T) {
	d, f := openDigests(t)
	d.key("+")
	d.key("/")
	d.typeText("UPDATE")
	d.key("enter")
	if d.m.view.open == nil {
		t.Fatalf("a filter hiding s1 collapsed it (D21)")
	}
	d.key("r")
	if n := f.Calls("Statements"); n != 1 {
		t.Errorf("a refresh with s1 hidden made %d Statements calls in all, want 1", n)
	}
	d.key("esc") // the filter goes: s1 shows again
	if n := f.Calls("Statements"); n != 2 {
		t.Errorf("s1 shown again after a skipped refresh: %d Statements calls in all, want 2", n)
	}
	if !strings.Contains(plain(d.view()), "↳") {
		t.Errorf("s1 shown again without its statements")
	}
}

func TestWaitHidingTheDigestKeepsItOpen(t *testing.T) {
	d, f := openDigests(t)
	d.key("G") // s2: CPU 0, IO 1
	d.key("+")
	for d.m.view.only != "CPU" {
		d.key("w")
	}
	if d.m.openShown() {
		t.Fatalf("w on CPU didn't hide s2")
	}
	for d.m.view.only != "" {
		d.key("w")
	}
	if d.m.view.open == nil || f.Calls("Statements") != 1 {
		t.Errorf("w through IO and back: open %v, %d Statements calls; want open, 1 (D21)", d.m.view.open != nil, f.Calls("Statements"))
	}
}

func TestStatementsThatDontSplitOutTheWaitSaySo(t *testing.T) {
	d, f := openDigests(t)
	f.StatementsResult = aws.Top{Partitions: []string{"CPU"}, PartitionKeys: []string{"CPU"},
		Rows: []aws.Row{{ID: "q7", Text: "SELECT * FROM orders WHERE id = 7", Total: 2, BySlice: []float64{2}}}}
	d.key("+")
	for d.m.view.only != "IO:DataFileRead" {
		d.key("w")
	}
	v := plain(d.view())
	if !strings.Contains(v, "statements don't split out IO:DataFileRead") || strings.Contains(v, noteNone) {
		t.Errorf("statements without IO, following IO:\n%s", v)
	}
}

func TestNoteLinesUpWithTheStatements(t *testing.T) {
	d, f := openDigests(t)
	f.StatementsResult = aws.Top{}
	d.key("+")
	v := plain(d.view())
	col := func(l, mark string) int {
		before, _, _ := strings.Cut(l, mark)
		return len([]rune(before))
	}
	if n, o := col(line(v, noteEmpty), noteEmpty), col(line(v, "▾ SELECT"), "▾"); n != o {
		t.Errorf("the note starts at column %d, the digest's text at %d", n, o)
	}
}

func TestStatementsThatDontSplitOutANamedWaitHaveNoOther(t *testing.T) {
	f := digestsFake()
	f.TopResult.Rows[0].Total = 4 // s1: CPU 2, IO 1, so 1 of other
	d := open(t, f)
	d.resize(140, 40)
	f.StatementsResult = aws.Top{Partitions: []string{"CPU"}, PartitionKeys: []string{"CPU"},
		Rows: []aws.Row{{ID: "q7", Text: "SELECT * FROM orders WHERE id = 7", Total: 2, BySlice: []float64{1}}}}
	d.key("+")
	for d.m.view.only != "other" {
		d.key("w")
	}
	v := plain(d.view())
	if strings.Contains(v, "↳") || !strings.Contains(v, "statements don't split out IO:DataFileRead") {
		t.Errorf("following other, statements without IO: IO's load would read as other:\n%s", v)
	}
}

func TestSliceChangeAfterASkippedRefreshMakesOneCall(t *testing.T) {
	d, f := openDigests(t)
	d.key("G") // s2: no CPU
	d.key("+")
	for d.m.view.only != "CPU" {
		d.key("w") // hides s2
	}
	if d.m.openShown() {
		t.Fatalf("w on CPU didn't hide s2")
	}
	d.key("r") // skipped: s2 is hidden
	n := f.Calls("Statements")
	d.key("b") // a new slice clears w: s2 shows
	if got := f.Calls("Statements") - n; got != 1 {
		t.Errorf("the slice change made %d Statements calls, want 1", got)
	}
}

// loadLegendAt is where name's item starts in the load chart's legend:
// the first line under the chart's time axis with it.
func loadLegendAt(t *testing.T, d *driver, name string) (x, y int) {
	t.Helper()
	lines := strings.Split(plain(d.view()), "\n")
	axis := -1
	for i, l := range lines {
		if axis < 0 && strings.Contains(l, "┬") {
			axis = i
		}
		if axis >= 0 && i > axis {
			if c := strings.Index(l, "■ "+name); c >= 0 {
				return len([]rune(l[:c])), i
			}
		}
	}
	t.Fatalf("no %q in the load legend:\n%s", name, strings.Join(lines, "\n"))
	return 0, 0
}

// A click on a name in the load chart's legend shows that series alone,
// as w does, and a click on it again shows them all (D3; the console's
// legend toggles so).
func TestClickALoadLegendNameShowsItAlone(t *testing.T) {
	d, _ := openDigests(t)
	x, y := loadLegendAt(t, d, "IO:DataFileRead")
	d.send(clickAt(x+3, y)) // on its name
	if d.m.view.only != "IO:DataFileRead" {
		t.Fatalf("click on IO:DataFileRead: alone %q, want it", d.m.view.only)
	}
	x, y = loadLegendAt(t, d, "IO:DataFileRead")
	d.send(clickAt(x, y)) // its mark
	if d.m.view.only != "" {
		t.Errorf("second click: alone %q, want every series again", d.m.view.only)
	}
	x, y = loadLegendAt(t, d, "CPU")
	d.send(clickAt(x+len([]rune("■ CPU"))+1, y)) // the gap after it
	if d.m.view.only != "" {
		t.Errorf("click between names: alone %q, want nothing chosen", d.m.view.only)
	}
	d.key("c") // the legend reads the cursor's values, then the total
	_, y = loadLegendAt(t, d, "CPU")
	before, _, ok := strings.Cut(strings.Split(plain(d.view()), "\n")[y], "total ")
	if !ok {
		t.Fatalf("no total in the readout:\n%s", plain(d.view()))
	}
	d.send(clickAt(len([]rune(before))+1, y)) // on the total
	if d.m.view.only != "" {
		t.Errorf("click on the readout's total: alone %q, want nothing chosen", d.m.view.only)
	}
	x, y = loadLegendAt(t, d, "CPU")
	d.send(clickAt(x+2, y))
	if d.m.view.only != "CPU" {
		t.Errorf("click on CPU with the cursor shown: alone %q, want CPU", d.m.view.only)
	}
}

// The click acts only where w does: not while the dimensions are asked
// for, when D21's reset would drop the choice without a word.
func TestClickALoadLegendNameWaitsForTheDimensions(t *testing.T) {
	d, _ := openDigests(t)
	x, y := loadLegendAt(t, d, "CPU")
	d.m.view.keep = &kept{tab: aws.GroupHosts} // as while the dimensions are asked for (D21)
	d.m.syncKeys()
	d.send(clickAt(x+2, y))
	if d.m.view.only != "" {
		t.Errorf("click with the dimensions asked for: alone %q, want nothing", d.m.view.only)
	}
}

// The click changes the rows as w does, so the cursor stays on a row:
// the second statement, which CPU alone hides, leaves it on the first.
func TestClickALoadLegendNameKeepsTheCursorOnARow(t *testing.T) {
	d, _ := openDigests(t)
	d.key("G") // s2: CPU 0, IO 1
	x, y := loadLegendAt(t, d, "CPU")
	d.send(clickAt(x+2, y))
	if l, ok := d.m.lineAt(); d.m.view.only != "CPU" || !ok || l.row.ID != "s1" {
		t.Errorf("click on CPU from s2: alone %q, cursor on %q (%v); want CPU, s1", d.m.view.only, l.row.ID, ok)
	}
}

// Each span sits where its name is drawn, measured as drawn: event
// names, two waits that share an event (kept whole), a wide name and a
// readout's time and total, none of which a guess from the text gets
// right.
func TestLegendSpansSitOnTheirNames(t *testing.T) {
	s := newStyles(newTheme(true))
	labels := []string{"Lock:tuple", "LWLock:tuple", "IO:WalSync", "数据库", "other"}
	colours := s.coloursFor(labels[:4])
	check := func(name, line string, spans []legendSpan) {
		t.Helper()
		plainLine := plain(line)
		if len(spans) != len(labels) {
			t.Fatalf("%s: %d spans for %q, want %d", name, len(spans), plainLine, len(labels))
		}
		for _, sp := range spans {
			// The cells from..to hold the mark, then the name as drawn:
			// whole, or the part after its last ":".
			cells := []rune{}
			for _, r := range plainLine {
				cells = append(cells, r)
				if lipgloss.Width(string(r)) == 2 {
					cells = append(cells, 0) // a wide rune's second cell
				}
			}
			got := strings.ReplaceAll(string(cells[sp.from:min(sp.to, len(cells))]), "\x00", "")
			short := sp.label[strings.LastIndex(sp.label, ":")+1:]
			if !strings.HasPrefix(got, "■ "+sp.label) && !strings.HasPrefix(got, "■ "+short) {
				t.Errorf("%s: span %d–%d for %q holds %q in %q", name, sp.from, sp.to, sp.label, got, plainLine)
			}
		}
	}
	line, spans := s.legend(labels, colours, 60, "", true, false) // too narrow for the full names
	if !strings.Contains(plain(line), "■ WalSync") || !strings.Contains(plain(line), "■ Lock:tuple") {
		t.Fatalf("legend %q, want event names with the twins kept whole", plain(line))
	}
	check("legend", line, spans)
	r := reading{values: []float64{0.4, 0.3, 0.2, 0.1, 0.05}, total: 1.05}
	line, spans = s.readout("21:45", labels, r, colours, 200, true, true)
	check("readout", line, spans)
}

// With one wait shown alone and the cursor on, the readout names it
// alone; a click on it shows them all again.
func TestClickTheReadoutOfAWaitAloneShowsAll(t *testing.T) {
	d, _ := openDigests(t)
	d.key("c")
	x, y := loadLegendAt(t, d, "CPU")
	d.send(clickAt(x+2, y))
	if d.m.view.only != "CPU" {
		t.Fatalf("click on CPU in the readout: alone %q, want CPU", d.m.view.only)
	}
	x, y = loadLegendAt(t, d, "CPU")
	d.send(clickAt(x+2, y))
	if d.m.view.only != "" {
		t.Errorf("click on CPU alone in the readout: alone %q, want all again", d.m.view.only)
	}
}

// A legend line naming no series, as a slice with no data's, takes no
// click: the last frame's names are gone with their line.
func TestClickOnALegendWithoutNamesDoesNothing(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	f.LoadBySlice[aws.GroupUsers] = aws.Load{Total: pts(1, 1, 1, 1), Other: pts(1, 1, 1, 1)}
	_, y := loadLegendAt(t, d, "CPU") // waits' legend, drawn first
	d.key("b")
	d.key("b") // users: "■ no user data"
	x, y2 := loadLegendAt(t, d, "no user data")
	if y2 != y {
		t.Fatalf("the legend moved from line %d to %d", y, y2)
	}
	for at := x; at < x+8; at++ {
		d.send(clickAt(at, y))
	}
	if d.m.view.only != "" {
		t.Errorf("click on \"no user data\": alone %q, want nothing", d.m.view.only)
	}
}
