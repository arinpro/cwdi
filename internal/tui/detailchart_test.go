package tui

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

// withText gives f's first digest, s1, a statement to show.
func withText(f *awstest.Fake) {
	f.Examples = map[string]string{"s1": "q1"}
	f.SQLTexts = map[string]aws.SQLText{"q1": {Status: "AVAILABLE", Text: "SELECT * FROM orders WHERE id = 7"}}
}

// openDetailChart opens openDigests' first digest, its chart answered.
func openDetailChart(t *testing.T) (*driver, *awstest.Fake) {
	t.Helper()
	d, f := openDigests(t)
	withText(f)
	d.key("enter")
	d.settleAll()
	if d.m.screen != screenSQL || d.m.detail.chart == nil {
		t.Fatalf("enter on a digest: screen %v, chart %v; want its detail with a chart", d.m.screen, d.m.detail.chart)
	}
	return d, f
}

// chartBox is the screen's text above the detail's box: the chart's.
func chartBox(v string) string {
	box, _, _ := strings.Cut(v, "SQL detail")
	return box
}

// enter on a digest opens its detail under a chart of its own load: one
// call, scoped to it, by the instance's slice over the instance chart's
// range (D9, amended).
func TestEnterOnADigestOpensItsDetailUnderItsChart(t *testing.T) {
	d, f := openDigests(t)
	loads := f.Calls("Load")
	bounds, slice := d.m.view.loadBounds, d.m.view.slice
	d.key("enter")
	d.settleAll()
	q := f.LastLoadQuery()
	if n := f.Calls("Load") - loads; n != 1 || q.Scope != (aws.Scope{Group: aws.GroupSQL, Key: "s1"}) {
		t.Errorf("%d chart calls, the last scoped %+v; want 1, to SQL/s1", n, q.Scope)
	}
	if q.Slice != wire(slice) || !q.Start.Equal(bounds.Start) || !q.End.Equal(bounds.End) || q.Period != bounds.Period || q.WithVCPUs {
		t.Errorf("chart query %+v; want the instance's slice and range %+v, no vCPU question", q, bounds)
	}
	v := plain(d.view())
	if !strings.Contains(chartBox(v), "Database load") || strings.Contains(v, "scope:") {
		t.Errorf("want the chart above the detail, with no scope line:\n%s", v)
	}
	if d.m.view.scope != nil {
		t.Errorf("the instance's chart was scoped: %v", d.m.view.scope)
	}
}

// A digest with no ID opens its text alone: AWS refuses an empty filter.
func TestNoIDDigestDetailHasNoChart(t *testing.T) {
	d, f := openDigests(t)
	f.TopResult.Rows[0].ID = ""
	d.key("r")
	d.settleAll()
	loads := f.Calls("Load")
	d.key("enter")
	d.settleAll()
	if d.m.screen != screenSQL || d.m.detail.chart != nil || f.Calls("Load") != loads || strings.Contains(plain(d.view()), "Database load") {
		t.Errorf("screen %v, chart %v, %d chart calls; want the text alone", d.m.screen, d.m.detail.chart, f.Calls("Load")-loads)
	}
}

// openStatementChart opens the detail of openDigests' first digest's
// first statement.
func openStatementChart(t *testing.T) (*driver, *awstest.Fake) {
	t.Helper()
	d, f := openDigests(t)
	d.key("+")
	d.settleAll()
	d.key("j")
	return d, f
}

// enter on a statement under an expanded digest opens its detail under
// its digest's chart: the console scopes to db.sql_tokenized for a
// statement too, as it has no chart of a statement alone (D9, amended
// 2027-01-01). One call, as for the digest's own detail.
func TestEnterOnAStatementOpensItUnderItsDigestsChart(t *testing.T) {
	d, f := openStatementChart(t)
	loads := f.Calls("Load")
	bounds, slice := d.m.view.loadBounds, d.m.view.slice
	d.key("enter")
	d.settleAll()
	q := f.LastLoadQuery()
	if n := f.Calls("Load") - loads; n != 1 || q.Scope != (aws.Scope{Group: aws.GroupSQL, Key: "s1"}) {
		t.Errorf("%d chart calls, the last scoped %+v; want 1, to the digest SQL/s1", n, q.Scope)
	}
	if q.Slice != wire(slice) || !q.Start.Equal(bounds.Start) || !q.End.Equal(bounds.End) || q.Period != bounds.Period || q.WithVCPUs {
		t.Errorf("chart query %+v; want the instance's slice and range %+v, no vCPU question", q, bounds)
	}
	v := plain(d.view())
	if d.m.detail.row.ID != "q7" || !strings.Contains(chartBox(v), "Database load") || !strings.Contains(v, "SELECT * FROM orders WHERE id = 7") {
		t.Errorf("detail of %q; want q7's text under the chart:\n%s", d.m.detail.row.ID, v)
	}
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "c cursor") || !strings.Contains(bar, "w/W") {
		t.Errorf("bar %q; want the chart's keys", bar)
	}
	if d.m.view.scope != nil {
		t.Errorf("the instance's chart was scoped: %v", d.m.view.scope)
	}
}

// A statement's detail offers the keys its digest's does, at cwdi's
// narrowest, a common and a wide terminal: the chart's keys included.
func TestStatementDetailBarIsTheDigestDetails(t *testing.T) {
	for _, w := range []int{80, 120, 224} {
		d, f := openDigests(t)
		withText(f)
		f.SQLTexts["q7"] = f.SQLTexts["q1"] // the same text: the same scroll
		d.resize(w, 40)
		d.key("enter")
		d.settleAll()
		digest := plain(lastLine(d.view()))
		d.key("esc")
		d.settleAll()
		d.key("+")
		d.settleAll()
		d.key("j")
		d.key("enter")
		d.settleAll()
		if got := plain(lastLine(d.view())); d.m.detail.row.ID != "q7" || got != digest || !strings.Contains(got, "c cursor") {
			t.Errorf("at %d columns, q7's bar %q (detail of %q); want the digest's %q", w, got, d.m.detail.row.ID, digest)
		}
	}
}

// A statement's chart that failed is asked again by r, still scoped to
// its digest, not to the statement.
func TestStatementChartFailureThenRAsksForTheDigest(t *testing.T) {
	d, f := openStatementChart(t)
	f.Errs = map[string]error{"Load": rejected}
	d.key("enter")
	d.settleAll()
	if !d.m.detailChartFailed() {
		t.Fatalf("the statement's chart didn't fail")
	}
	f.Errs = nil
	loads := f.Calls("Load")
	d.key("r")
	d.settleAll()
	if n, q := f.Calls("Load")-loads, f.LastLoadQuery(); n != 1 || q.Scope.Key != "s1" || !d.m.detail.chart.drawn() {
		t.Errorf("r: %d chart calls scoped %+v, drawn %v; want 1, to s1, drawn", n, q.Scope, d.m.detail.chart.drawn())
	}
}

// The detail's chart is its own: esc goes back to the instance exactly
// as left, with no call, whatever was done on the detail's chart.
func TestEscLeavesTheInstanceUntouched(t *testing.T) {
	d, f := openDigests(t)
	d.key("w")
	d.key("w") // the second wait alone
	d.key("c")
	d.key("left") // the cursor off its newest bar
	before, state := plain(d.view()), d.m.view.chartState
	row := d.m.view.cursor
	loads := f.Calls("Load")
	d.key("enter")
	d.settleAll()
	d.key("w")
	d.key("c")
	d.key("right")
	d.key("esc") // hides the detail's cursor
	d.key("esc")
	d.settleAll()
	v := &d.m.view
	if d.m.screen != screenInstance || f.Calls("Load")-loads != 1 {
		t.Errorf("esc: screen %v, %d chart calls since enter; want the instance, the detail's one alone", d.m.screen, f.Calls("Load")-loads)
	}
	if v.only != state.only || v.cursorOn != state.cursorOn || !v.cursorAt.Equal(state.cursorAt) || v.cursor != row {
		t.Errorf("the instance's chart changed: alone %q, cursor %v at %v, row %d", v.only, v.cursorOn, v.cursorAt, v.cursor)
	}
	if after := plain(d.view()); after != before {
		t.Errorf("the instance after esc differs from before enter:\n%s\n---\n%s", before, after)
	}
}

// The instance's calls go on while the detail is open: a slice probe in
// flight at enter still removes a refused slice (D17).
func TestTheInstancesProbeLandsWhileTheDetailIsOpen(t *testing.T) {
	d, f := openDigests(t)
	f.LoadErrs = map[aws.Group]error{aws.GroupSQL: rejected}
	f.Block = make(chan struct{})
	f.BlockOnly = map[string]bool{"Load": true}
	d.send(press("b")) // by SQL, probing
	waitFor(t, func() bool { return d.m.view.sliceProbe })
	d.send(press("enter"))
	close(f.Block)
	d.settleAll()
	// The digest's chart was asked by the slice refused: it follows the
	// instance back to waits rather than show the refusal (D17).
	if c := d.m.detail.chart; c.slice != aws.GroupWaits || c.load.err != nil || !c.drawn() || f.LastLoadQuery().Slice != wire(aws.GroupWaits) {
		t.Errorf("digest's chart by %v, error %v, drawn %v; want it asked again by waits and drawn", c.slice, c.load.err, c.drawn())
	}
	d.key("esc")
	d.settleAll()
	if v := &d.m.view; v.slice != aws.GroupWaits || slices.Contains(d.m.slices(), aws.GroupSQL) || v.load.err != nil {
		t.Errorf("slice %v, offered %v, chart error %v; want SQL removed, waits drawn", v.slice, d.m.slices(), v.load.err)
	}
}

// esc hides the detail chart's cursor first, as everywhere (B18).
func TestEscHidesTheDetailCursorFirst(t *testing.T) {
	d, _ := openDetailChart(t)
	d.key("c")
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc hide cursor") {
		t.Errorf("bar %q, want esc to hide the cursor", bar)
	}
	d.key("esc")
	if d.m.screen != screenSQL || d.m.detail.chart.cursorOn {
		t.Errorf("esc with the cursor shown: screen %v, cursor %v; want the detail, hidden", d.m.screen, d.m.detail.chart.cursorOn)
	}
	d.key("esc")
	if d.m.screen != screenInstance {
		t.Errorf("a second esc: screen %v, want the instance", d.m.screen)
	}
}

// esc while the chart's call is in flight cancels it.
func TestEscCancelsTheChartInFlight(t *testing.T) {
	d, f := openDigests(t)
	f.Block = make(chan struct{})
	f.BlockOnly = map[string]bool{"Load": true}
	d.send(press("enter"))
	waitFor(t, func() bool { return d.m.detail.chart != nil && d.m.detail.chart.load.id != noFetch })
	id := d.m.detail.chart.load.id
	d.send(press("esc"))
	if _, ok := d.m.fetches[id]; ok {
		t.Errorf("the detail's chart call is still in flight after esc")
	}
	close(f.Block)
	d.settleAll()
}

// While the chart is first asked, its box is drawn empty and the bar
// offers none of its keys.
func TestDetailChartInFlightOffersNoChartKeys(t *testing.T) {
	d, f := openDigests(t)
	f.Block = make(chan struct{})
	f.BlockOnly = map[string]bool{"Load": true}
	d.send(press("enter"))
	waitFor(t, func() bool { return d.m.detail.chart != nil && d.m.detail.chart.load.id != noFetch })
	v := plain(d.view())
	bar := plain(lastLine(d.view()))
	if !strings.Contains(chartBox(v), "Database load") || strings.Contains(bar, "c cursor") || strings.Contains(bar, "w/W") {
		t.Errorf("chart in flight: bar %q\n%s", bar, v)
	}
	close(f.Block)
	d.settleAll()
}

// A digest with no load in the range says so, and offers no chart keys.
func TestDetailChartWithNoLoadSaysSo(t *testing.T) {
	d, f := openDigests(t)
	nan := pts(math.NaN(), math.NaN(), math.NaN(), math.NaN())
	f.LoadResult = aws.Load{Total: nan, Other: nan}
	d.key("enter")
	d.settleAll()
	bar := plain(lastLine(d.view()))
	if !strings.Contains(chartBox(plain(d.view())), noLoadText) || strings.Contains(bar, "c cursor") || strings.Contains(bar, "w/W") {
		t.Errorf("no load: bar %q\n%s", bar, plain(d.view()))
	}
}

// A failed chart says why, as the load chart does, keeps the text, and
// r asks for it again, once.
func TestDetailChartFailureThenR(t *testing.T) {
	d, f := openDigests(t)
	withText(f)
	f.Errs = map[string]error{"Load": rejected}
	d.key("enter")
	d.settleAll()
	if d.m.detail.chart == nil {
		t.Fatalf("the detail has no chart")
	}
	v, bar := plain(d.view()), plain(lastLine(d.view()))
	if !strings.Contains(chartBox(v), errorText(rejected)[:10]) || !strings.Contains(v, "statement with values") {
		t.Errorf("a failed chart: want its error over the detail's text:\n%s", v)
	}
	if !strings.Contains(bar, "r refresh") || strings.Contains(bar, "c cursor") || strings.Contains(bar, "w/W") {
		t.Errorf("a failed chart's bar %q, want r and no chart keys", bar)
	}
	f.Errs = nil
	loads := f.Calls("Load")
	d.key("r")
	d.settleAll()
	if n := f.Calls("Load") - loads; n != 1 || !d.m.detail.chart.drawn() {
		t.Errorf("r: %d chart calls, drawn %v; want 1, drawn", n, d.m.detail.chart.drawn())
	}
	loads = f.Calls("Load")
	d.key("r")
	d.settleAll()
	if n := f.Calls("Load") - loads; n != 0 {
		t.Errorf("r over a drawn chart and text made %d chart calls, want none", n)
	}
}

// r while the chart's retry is in flight doesn't ask again.
func TestDetailChartRetryInFlightIsNotAskedTwice(t *testing.T) {
	d, f := openDigests(t)
	f.Errs = map[string]error{"Load": rejected}
	d.key("enter")
	d.settleAll()
	f.Errs = nil
	f.Block = make(chan struct{})
	f.BlockOnly = map[string]bool{"Load": true}
	loads := f.Calls("Load")
	d.send(press("r"))
	waitFor(t, func() bool { return f.Calls("Load")-loads == 1 })
	d.send(press("r"))
	close(f.Block)
	d.settleAll()
	if n := f.Calls("Load") - loads; n != 1 {
		t.Errorf("%d chart calls for two r's, want 1", n)
	}
}

// c, ←→ and w/W act on the detail's chart, never the instance's.
func TestDetailChartKeys(t *testing.T) {
	d, _ := openDetailChart(t)
	c := d.m.detail.chart
	d.key("c")
	if !c.cursorOn {
		t.Fatalf("c didn't show the detail chart's cursor")
	}
	at := c.cursorAt
	d.key("left")
	if !c.cursorAt.Before(at) {
		t.Errorf("← left the cursor at %v, want before %v", c.cursorAt, at)
	}
	d.key("right")
	if !c.cursorAt.Equal(at) {
		t.Errorf("→ put the cursor at %v, want %v", c.cursorAt, at)
	}
	d.key("w")
	if c.only == "" {
		t.Errorf("w showed no wait alone")
	}
	d.key("W")
	if c.only != "" {
		t.Errorf("W left %q alone, want all again", c.only)
	}
	d.key("c")
	if c.cursorOn {
		t.Errorf("c with the cursor shown left it shown, want it hidden")
	}
	d.key("c")
	if v := &d.m.view; v.cursorOn || v.only != "" {
		t.Errorf("the instance's chart changed: cursor %v, alone %q", v.cursorOn, v.only)
	}
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "←→ cursor") || !strings.Contains(bar, "w/W") {
		t.Errorf("bar %q, want the chart's keys", bar)
	}
}

// Clicks on the detail's plot and legend act as on the instance's.
func TestDetailChartClicks(t *testing.T) {
	d, _ := openDetailChart(t)
	c := d.m.detail.chart
	d.m.view.focus = focusTop // the instance's, as if left on its top row
	d.send(clickAt(40, lineOf(d.view(), "1.50")))
	if d.m.view.focus != focusTop {
		t.Errorf("a click on the detail's plot moved the instance's focus to %v", d.m.view.focus)
	}
	if !c.cursorOn || d.m.screen != screenSQL {
		t.Errorf("a click on the plot: cursor %v, screen %v; want shown, on the detail", c.cursorOn, d.m.screen)
	}
	d.key("c") // hidden: the legend again
	y := lineOf(d.view(), "■ IO:DataFileRead")
	x := strings.Index(plain(strings.Split(d.view(), "\n")[y]), "IO:DataFileRead")
	d.send(clickAt(x, y))
	if c.only != "IO:DataFileRead" {
		t.Errorf("a click on IO's name left %q alone, want IO", c.only)
	}
	if d.m.view.cursorOn || d.m.view.only != "" {
		t.Errorf("the instance's chart changed: cursor %v, alone %q", d.m.view.cursorOn, d.m.view.only)
	}
}

// The text scrolls under the chart as it did alone.
func TestDetailTextStillScrolls(t *testing.T) {
	d, f := openDigests(t)
	withText(f)
	f.SQLTexts["q1"] = aws.SQLText{Status: "AVAILABLE", Text: strings.Repeat("SELECT 1\n", 60)}
	d.key("enter")
	d.settleAll()
	d.key("down")
	if d.m.detail.scroll != 1 {
		t.Errorf("↓ scrolled to %d, want 1", d.m.detail.scroll)
	}
}

// A wait keeps one colour on screen: the chart takes the detail's LOAD
// bar's order, though the digest lists its waits in another.
func TestDetailChartColoursMatchTheLoadBar(t *testing.T) {
	d, f := openDigests(t)
	l := f.LoadResult
	l.BySlice = []aws.Series{l.BySlice[1], l.BySlice[0]} // the digest's order: IO first
	f.LoadResult = l
	d.key("enter")
	d.settleAll()
	if d.m.detail.palette[0] == "IO:DataFileRead" {
		t.Fatalf("the instance lists IO first too: palette %q", d.m.detail.palette)
	}
	want := d.m.st.coloursFor(d.m.detail.palette)["IO:DataFileRead"].Render("■") + " IO:DataFileRead"
	if !strings.Contains(chartBox(d.view()), want) {
		t.Errorf("the chart's IO mark isn't the LOAD bar's colour")
	}
}

// A wait the digest has and the instance hasn't takes the next colour
// after the LOAD bar's, not other's grey.
func TestDetailChartGivesADigestsOwnWaitAColour(t *testing.T) {
	d, f := openDigests(t)
	l := f.LoadResult
	l.BySlice = append(slices.Clone(l.BySlice), aws.Series{Name: "Lock:tuple", Points: pts(1, 1, 1, 1)})
	f.LoadResult = l
	d.key("enter")
	d.settleAll()
	n := len(d.m.detail.palette)
	want := d.m.st.waits[n%len(d.m.st.waits)].Render("■") + " Lock:tuple"
	if !strings.Contains(chartBox(d.view()), want) {
		t.Errorf("Lock:tuple isn't drawn in the wait colour after the LOAD bar's")
	}
}

// fourWaits opens, at w×h, the detail of a digest with four waits, the
// most the detail lists, and a seven-line statement.
func fourWaits(t *testing.T, w, h int) *driver {
	t.Helper()
	return fourWaitsWith(t, w, h, func(*awstest.Fake) {})
}

// fourWaitsWith is fourWaits, with change made to its fake first.
func fourWaitsWith(t *testing.T, w, h int, change func(*awstest.Fake)) *driver {
	t.Helper()
	waits := []string{"CPU", "IO:DataFileRead", "LWLock:BufferMapping", "Lock:tuple"}
	f := fakeWith(viewInst())
	f.LoadResult = aws.Load{
		Total: pts(1, 2, 3, 2),
		BySlice: []aws.Series{
			{Name: waits[0], Points: pts(0.5, 1, 2, 1)}, {Name: waits[1], Points: pts(0.2, 0.5, 0.5, 0.5)},
			{Name: waits[2], Points: pts(0.2, 0.3, 0.3, 0.3)}, {Name: waits[3], Points: pts(0.1, 0.2, 0.2, 0.2)},
		},
		Other: pts(0, 0, 0, 0),
	}
	f.TopResult = aws.Top{Partitions: waits, Rows: []aws.Row{{ID: "s1", Text: "SELECT o.id FROM orders o", Total: 2, BySlice: []float64{1, 0.5, 0.3, 0.2}}}}
	f.TopResult.Start, f.TopResult.End = sqlStart, sqlEnd
	f.Examples = map[string]string{"s1": "q1"}
	f.SQLTexts = map[string]aws.SQLText{"q1": {Status: "AVAILABLE", Text: "SELECT o.id\nFROM orders o\nJOIN customers c ON c.id = o.customer_id\nWHERE o.status = 'open'\nORDER BY o.id\nLIMIT 50\n-- end"}}
	change(f)
	d := open(t, f)
	d.resize(w, h)
	d.settleAll()
	d.key("enter")
	d.settleAll()
	if d.m.detail.chart == nil {
		t.Fatalf("no chart on the detail at %d×%d", w, h)
	}
	return d
}

// statementLines are the lines inside the detail's box under its
// "statement with values" divider: the statement shown, then its notes.
func statementLines(v string) []string {
	var out []string
	in := false
	for _, l := range strings.Split(plain(v), "\n") {
		switch {
		case strings.Contains(l, "statement with values"):
			in = true
		case in && strings.HasPrefix(l, "╰"):
			return out
		case in:
			out = append(out, strings.TrimSpace(strings.Trim(l, "│┃")))
		}
	}
	return out
}

// chartHeight is the height of the digest's chart's box in v.
func chartHeight(v string) int {
	box := strings.Split(chartBox(plain(v)), "\n")
	top := slices.IndexFunc(box, func(l string) bool { return strings.Contains(l, "Database load") })
	return len(box) - 1 - top
}

// At 80×24, cwdi's smallest, the chart shrinks to 7 lines, its plot
// two rows, so three lines of the statement show under the detail's
// head of four waits (D9, amended).
func TestDetailChartAt80x24ShowsThreeLinesOfText(t *testing.T) {
	d := fourWaits(t, 80, 24)
	v := d.view()
	if n := len(strings.Split(v, "\n")); n != 24 {
		t.Errorf("%d lines, want 24", n)
	}
	if n := chartHeight(v); n != 7 {
		t.Errorf("the chart takes %d lines at 80×24, want 7", n)
	}
	want := []string{"SELECT o.id", "FROM orders o", "JOIN customers c ON c.id = o.customer_id"}
	if got := statementLines(v); !slices.Equal(got, want) {
		t.Errorf("statement shows %q, want %q", got, want)
	}
}

// A statement's detail at 80×24 keeps the same room as its digest's:
// the chart 7 lines, three of the statement under a head of four waits.
func TestStatementChartAt80x24ShowsThreeLinesOfText(t *testing.T) {
	waits := []string{"CPU", "IO:DataFileRead", "LWLock:BufferMapping", "Lock:tuple"}
	d := fourWaitsWith(t, 80, 24, func(f *awstest.Fake) {
		f.StatementsResult = aws.Top{Partitions: waits, PartitionKeys: waits, Rows: []aws.Row{{ID: "q7", Text: "SELECT o.id FROM orders o", Total: 2, BySlice: []float64{1, 0.5, 0.3, 0.2}}}}
		f.SQLTexts["q7"] = f.SQLTexts["q1"]
	})
	d.key("esc")
	d.settleAll()
	d.key("+")
	d.settleAll()
	d.key("j")
	d.key("enter")
	d.settleAll()
	v := d.view()
	if d.m.detail.row.ID != "q7" || d.m.detail.chart == nil {
		t.Fatalf("detail of %q, chart %v; want q7's, with a chart", d.m.detail.row.ID, d.m.detail.chart)
	}
	if n := len(strings.Split(v, "\n")); n != 24 {
		t.Errorf("%d lines, want 24", n)
	}
	if n := chartHeight(v); n != 7 {
		t.Errorf("the chart takes %d lines at 80×24, want 7", n)
	}
	want := []string{"SELECT o.id", "FROM orders o", "JOIN customers c ON c.id = o.customer_id"}
	if got := statementLines(v); !slices.Equal(got, want) {
		t.Errorf("statement shows %q, want %q\n%s", got, want, plain(v))
	}
}

// Where the statement has notes under it, such as AWS shortening it,
// they share its three lines: the chart keeps its size, and the rest of
// the statement scrolls (D9, amended 2026-12-31).
func TestDetailChartAt80x24SharesTheTextsLinesWithItsNotes(t *testing.T) {
	d := fourWaitsWith(t, 80, 24, func(f *awstest.Fake) {
		tx := f.SQLTexts["q1"]
		tx.Truncated = true
		f.SQLTexts["q1"] = tx
	})
	v := d.view()
	got := statementLines(v)
	if chartHeight(v) != 7 || len(got) != 3 || got[0] != "SELECT o.id" || !strings.Contains(got[2], "truncated") {
		t.Errorf("chart %d lines, statement and notes %q; want 7, then 2 lines and the note", chartHeight(v), got)
	}
	if bar := plain(lastLine(v)); !strings.Contains(bar, "↑↓ scroll") {
		t.Errorf("bar %q, want ↑↓ scroll offered", bar)
	}
	d.key("G")
	if got := statementLines(d.view()); len(got) != 3 || got[1] != "-- end" {
		t.Errorf("after G the statement shows %q, want its last line over the note", got)
	}
}

// On a taller terminal the chart grows: 40% of the body at 120×40.
func TestDetailChartGrowsWithTheTerminal(t *testing.T) {
	d := fourWaits(t, 120, 40)
	box := strings.Split(chartBox(plain(d.view())), "\n")
	top := slices.IndexFunc(box, func(l string) bool { return strings.Contains(l, "Database load") })
	if n := len(box) - 1 - top; n != 14 {
		t.Errorf("the chart takes %d lines at 120×40, want 14", n)
	}
}

// A notice under the text still fits at 80×24, with the chart.
func TestDetailFitsWithStatusLines(t *testing.T) {
	d := fourWaits(t, 80, 24)
	d.m.detail.notice = "copy failed: no clipboard"
	v := plain(d.view())
	if lines := strings.Split(v, "\n"); len(lines) != 24 || !strings.Contains(v, "copy failed") || !strings.Contains(v, "Database load") {
		t.Errorf("with a notice: %d lines\n%s", len(lines), v)
	}
}

// The digest's chart is split as the instance's is: by its slice.
func TestDetailChartFollowsTheInstancesSlice(t *testing.T) {
	d, f := openDigests(t)
	d.key("b")
	d.settleAll()
	if d.m.view.slice == aws.GroupWaits {
		t.Fatalf("b left the slice on waits")
	}
	d.key("enter")
	d.settleAll()
	if q := f.LastLoadQuery(); q.Slice != wire(d.m.view.slice) || d.m.detail.chart.slice != d.m.view.slice {
		t.Errorf("chart sliced %v (state %v), want the instance's %v", q.Slice, d.m.detail.chart.slice, d.m.view.slice)
	}
}

// Before the instance's chart first answers a new range, the digest's
// is asked over that range, the one the rows came from.
func TestDetailChartAsksOverTheRangeAskedBeforeTheFirstAnswer(t *testing.T) {
	d, f := openDigests(t)
	f.Block = make(chan struct{})
	f.BlockOnly = map[string]bool{"Load": true}
	pick(d, 30*time.Minute) // another range: its chart in flight
	d.quiet()               // the rows answer; the chart doesn't
	if v := &d.m.view; !v.loadBounds.Start.IsZero() || !v.top.have {
		t.Fatalf("after the range change: chart bounds %v, rows %v; want none yet, rows", v.loadBounds, v.top.have)
	}
	d.send(press("enter"))
	waitFor(t, func() bool { return d.m.detail.chart != nil && d.m.detail.chart.load.id != noFetch })
	close(f.Block)
	d.settleAll()
	if q, b := f.LastLoadQuery(), d.m.view.asked; !q.Start.Equal(b.Start) || !q.End.Equal(b.End) {
		t.Errorf("chart over %v–%v, want the range asked, %v–%v", q.Start, q.End, b.Start, b.End)
	}
}

// An answer to a detail's chart left with esc never lands on the next
// detail's.
func TestAStaleChartAnswerIsDropped(t *testing.T) {
	d, f := openDigests(t)
	withText(f)
	f.Block = make(chan struct{})
	f.BlockOnly = map[string]bool{"Load": true}
	d.send(press("enter"))
	waitFor(t, func() bool { return d.m.detail.chart != nil && d.m.detail.chart.load.id != noFetch })
	stale := d.m.detail.chart.load.id
	d.send(press("esc"))
	close(f.Block)
	d.settleAll()
	d.key("enter")
	d.settleAll()
	d.send(fetchDoneMsg{id: stale, result: detailChartResult{err: rejected}})
	if c := d.m.detail.chart; c.load.err != nil || !c.drawn() {
		t.Errorf("a stale answer landed: error %v, drawn %v", c.load.err, c.drawn())
	}
}

// At 80 columns, with the cursor shown over a statement long enough to
// scroll, the bar keeps y: the detail's own key goes last, w/W before it.
func TestDetailBarKeepsCopyWithTheCursorAt80(t *testing.T) {
	d, f := openDigests(t)
	withText(f)
	f.SQLTexts["q1"] = aws.SQLText{Status: "AVAILABLE", Text: strings.Repeat("SELECT 1\n", 60)}
	d.resize(80, 24)
	d.key("enter")
	d.settleAll()
	d.key("c")
	bar := plain(lastLine(d.view()))
	for _, want := range []string{"y copy SQL", "←→ cursor", "esc hide cursor"} {
		if !strings.Contains(bar, want) {
			t.Errorf("bar %q lacks %q", bar, want)
		}
	}
}

// When the instance's refusal of a probed slice lands while the digest's
// chart is still asked by that slice, that call is cancelled, not left
// in flight beside the one by waits, and esc then leaves none.
func TestARefusedProbeCancelsTheDetailChartsCall(t *testing.T) {
	d, f := openDigests(t)
	f.LoadErrs = map[aws.Group]error{aws.GroupSQL: rejected}
	f.Block = make(chan struct{})
	f.BlockOnly = map[string]bool{"Load": true}
	d.send(press("b")) // by SQL, probing
	waitFor(t, func() bool { return d.m.view.sliceProbe })
	d.send(press("enter"))
	waitFor(t, func() bool { return d.m.detail.chart != nil && d.m.detail.chart.load.id != noFetch })
	c := d.m.detail.chart
	old := c.load.id
	c.cursorOn, c.only = true, "report_ro" // as if it had drawn by the slice
	// The instance's answer first, both real calls still blocked.
	d.send(fetchDoneMsg{id: d.m.view.load.id, result: loadResult{err: rejected}})
	if _, ok := d.m.fetches[old]; ok {
		t.Errorf("the digest's chart's call by the refused slice is still in flight")
	}
	if c.cursorOn || c.only != "" {
		t.Errorf("cursor %v, alone %q kept from the refused slice; want them cleared", c.cursorOn, c.only)
	}
	close(f.Block)
	d.settleAll()
	d.key("esc")
	if n := len(d.m.fetches); n != 0 {
		t.Errorf("%d calls in flight after esc, want none", n)
	}
}

// Sliced by SQL, a digest whose first words another's share is told
// apart on the instance's chart by "(2)": its own chart keeps that name
// and its colour, rather than naming itself afresh and so taking the
// other's.
func TestDetailChartKeepsTheInstancesNameForItsDigest(t *testing.T) {
	d, f := openDigests(t)
	two := []aws.Series{
		{Key: "s1", Name: "SELECT * FROM orders WHERE id = ?", Points: pts(2, 2)},
		{Key: "s2", Name: "SELECT * FROM orders WHERE customer = ?", Points: pts(1, 1)},
	}
	f.LoadBySlice[aws.GroupSQL] = aws.Load{Total: pts(3, 3), BySlice: two}
	d.key("b") // by SQL
	d.settleAll()
	want := labelsOf(&d.m.view).series[1]
	if !strings.HasSuffix(want, "(2)") {
		t.Fatalf("instance labels %q, want the second marked (2)", labelsOf(&d.m.view).series)
	}
	f.LoadBySlice[aws.GroupSQL] = aws.Load{Total: pts(1, 1), BySlice: two[1:]} // the digest's own
	d.key("down")
	d.key("enter")
	d.settleAll()
	c := d.m.detail.chart
	if _, got := seriesOf(c); len(got) == 0 || got[0] != want {
		t.Errorf("the digest's chart names its series %q, want the instance's %q", got, want)
	}
	inst := d.m.st.coloursFor(labelsOf(&d.m.view).order)
	if got := d.m.st.styleFor(d.m.detailColours(), want).Render("x"); got != d.m.st.styleFor(inst, want).Render("x") {
		t.Errorf("the digest drawn in %q on its chart, want the instance's %q", got, d.m.st.styleFor(inst, want).Render("x"))
	}
}

// A digest the instance's chart doesn't draw (past its ten series)
// has no name there to keep: its own chart names it afresh, but never
// with a name a digest on the instance's chart has. With fewer than ten
// labels on screen its colour is its own too; past ten the palette
// repeats, as the rows' bars do.
func TestDetailChartNamesADigestOffTheInstancesChartApart(t *testing.T) {
	d, f := openDigests(t)
	a := aws.Series{Key: "s1", Name: "SELECT * FROM orders WHERE id = ?", Points: pts(2, 2)}
	f.LoadBySlice[aws.GroupSQL] = aws.Load{Total: pts(2, 2), BySlice: []aws.Series{a}}
	d.key("b") // by SQL
	d.settleAll()
	taken := labelsOf(&d.m.view).series[0]
	f.LoadBySlice[aws.GroupSQL] = aws.Load{Total: pts(1, 1), BySlice: []aws.Series{
		{Key: "s2", Name: "SELECT * FROM orders WHERE customer = ?", Points: pts(1, 1)}}}
	d.key("down")
	d.key("enter")
	d.settleAll()
	_, got := seriesOf(d.m.detail.chart)
	if len(got) == 0 || got[0] == taken {
		t.Fatalf("the digest's chart names its series %q, the name of the instance's %q", got, taken)
	}
	cs := d.m.detailColours()
	if d.m.st.styleFor(cs, got[0]).Render("x") == d.m.st.styleFor(cs, taken).Render("x") {
		t.Errorf("%q drawn in %q's colour", got[0], taken)
	}
}
