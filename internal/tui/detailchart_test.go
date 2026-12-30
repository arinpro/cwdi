package tui

import (
	"strings"
	"testing"

	"github.com/arinpro/cwdi/internal/aws"
)

// enter on a digest opens its detail under a load chart scoped to it:
// the statement's text and the chart, one call each (D9, amended).
func TestEnterOnADigestOpensItsDetailUnderAScopedChart(t *testing.T) {
	d, f := openDigests(t)
	loads := f.Calls("Load")
	d.key("enter")
	d.settleAll()
	if d.m.screen != screenSQL {
		t.Fatalf("enter on a digest: screen %v, want its detail", d.m.screen)
	}
	if q := f.LastLoadQuery().Scope; q != (aws.Scope{Group: aws.GroupSQL, Key: "s1"}) || f.Calls("Load")-loads != 1 {
		t.Errorf("chart scope %+v with %d calls, want SQL/s1 with 1", q, f.Calls("Load")-loads)
	}
	v := plain(d.view())
	for _, want := range []string{"Database load", "scope: statement SELECT * FROM orders", "SQL detail", "LOAD"} {
		if !strings.Contains(v, want) {
			t.Errorf("detail lacks %q:\n%s", want, v)
		}
	}
	if strings.Index(v, "Database load") > strings.Index(v, "SQL detail") {
		t.Errorf("the chart isn't above the detail:\n%s", v)
	}
}

// esc goes back to the instance as it was left: unscoped, its chart
// as it was drawn, with no call.
func TestEscFromTheDetailRestoresTheChartWithNoCall(t *testing.T) {
	d, f := openDigests(t)
	before := plain(d.view())
	f.LoadResult = aws.Load{Total: pts(1, 1, 1, 1), BySlice: []aws.Series{{Name: "CPU", Points: pts(1, 1, 1, 1)}}} // the digest's own
	d.key("enter")
	d.settleAll()
	loads := f.Calls("Load")
	d.key("esc")
	d.settleAll()
	if d.m.screen != screenInstance || d.m.view.scope != nil || f.Calls("Load") != loads {
		t.Errorf("esc: screen %v, scope %v, %d chart calls; want the instance unscoped, no call", d.m.screen, d.m.view.scope, f.Calls("Load")-loads)
	}
	if after := plain(d.view()); after != before {
		t.Errorf("the instance after esc differs from before enter:\n%s\n---\n%s", before, after)
	}
}

// The chart's own state on the instance (the wait shown alone, the
// cursor, the row it's on) is the detail chart's to change, and back as
// it was after esc.
func TestEscRestoresTheWaitAloneAndTheCursor(t *testing.T) {
	d, _ := openDigests(t)
	d.key("w")
	d.key("w") // the second wait alone
	only := d.m.view.only
	d.key("c")
	d.key("left") // the cursor off its newest bar
	at := d.m.view.cursorAt
	d.key("j") // the second row
	d.key("enter")
	d.settleAll()
	if d.m.view.only != "" || d.m.view.cursorOn {
		t.Errorf("the detail's chart: alone %q, cursor %v; want all, hidden", d.m.view.only, d.m.view.cursorOn)
	}
	d.key("w") // the first wait alone, which hides the second row
	d.key("c")
	d.key("c") // shown on its newest bar, then hidden
	d.key("esc")
	v := &d.m.view
	if v.only != only || !v.cursorOn || !v.cursorAt.Equal(at) || v.cursor != 1 {
		t.Errorf("after esc: alone %q, cursor %v at %v, row %d; want %q, shown at %v, 1", v.only, v.cursorOn, v.cursorAt, v.cursor, only, at)
	}
}

// enter offers to unscope only on the scoped row; on another, to scope.
func TestEnterNamesScopeOrUnscopeByTheRow(t *testing.T) {
	d, f := openSlices(t, aws.GroupHosts)
	f.TopByTab[aws.GroupHosts] = aws.Top{Rows: []aws.Row{
		{ID: "web-1", Text: "web-1", Total: 2},
		{ID: "web-2", Text: "web-2", Total: 1},
	}}
	d.key("3")
	d.key("enter")
	d.key("j")
	if h := d.m.keys.Open.Help().Desc; h != "scope" {
		t.Errorf("enter on an unscoped row, another scoped: %q, want scope", h)
	}
}

// A click on the detail's plot puts the cursor there, as on the
// instance's.
func TestClickOnTheDetailsChartShowsTheCursor(t *testing.T) {
	d, _ := openDigests(t)
	d.key("enter")
	d.settleAll()
	y := lineOf(d.view(), "1.50")
	d.send(clickAt(40, y))
	if !d.m.view.cursorOn || d.m.screen != screenSQL {
		t.Errorf("a click on the detail's plot: cursor %v, screen %v; want shown, the detail kept", d.m.view.cursorOn, d.m.screen)
	}
}

// On a tall terminal the detail's chart grows with it, past its least,
// as the instance's does.
func TestDetailChartGrowsWithTheTerminal(t *testing.T) {
	d, _ := openDigests(t)
	d.resize(140, 60)
	d.key("enter")
	d.settleAll()
	lines := strings.Split(plain(d.view()), "\n")
	top, bottom := -1, -1
	for i, l := range lines {
		if top < 0 && strings.Contains(l, "Database load") {
			top = i
		}
		if top >= 0 && bottom < 0 && strings.HasPrefix(l, "╰") {
			bottom = i
		}
	}
	if n := bottom - top + 1; n <= minChartLines {
		t.Errorf("the detail's chart takes %d lines at 140×60, want more than its least, %d", n, minChartLines)
	}
}

// A chart call in flight when enter is pressed is cancelled by the
// detail's; esc then asks for the instance's chart again.
func TestEscAsksAgainForAChartInFlightAtEnter(t *testing.T) {
	d, f := openDigests(t)
	f.Block = make(chan struct{})
	d.send(press("r"))
	waitFor(t, func() bool { return f.Calls("Load") == 2 })
	d.send(press("enter"))
	close(f.Block)
	d.settleAll()
	loads := f.Calls("Load")
	d.key("esc")
	d.settleAll()
	if f.Calls("Load")-loads != 1 || f.LastLoadQuery().Scope != (aws.Scope{}) || !d.m.view.load.have {
		t.Errorf("esc after an interrupted chart: %d calls, scope %+v, drawn %v; want 1 unscoped call, drawn", f.Calls("Load")-loads, f.LastLoadQuery().Scope, d.m.view.load.have)
	}
}

// The detail's chart takes the chart's keys and its clicks: c, ←→,
// w/W, a click on the plot or on a legend name.
func TestDetailChartTakesTheChartsKeysAndClicks(t *testing.T) {
	d, _ := openDigests(t)
	d.key("enter")
	d.settleAll()
	bar := plain(lastLine(d.view()))
	for _, want := range []string{"c cursor", "w/W wait", "esc back"} {
		if !strings.Contains(bar, want) {
			t.Errorf("detail bar %q lacks %q", bar, want)
		}
	}
	d.key("c")
	if !d.m.view.cursorOn {
		t.Errorf("c on the detail didn't show the cursor")
	}
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "←→") {
		t.Errorf("bar %q lacks ←→ with the cursor shown", bar)
	}
	d.key("c")
	x, y := loadLegendAt(t, d, "IO:DataFileRead")
	d.send(clickAt(x+2, y))
	if d.m.view.only != "IO:DataFileRead" {
		t.Errorf("a legend click on the detail: alone %q", d.m.view.only)
	}
	d.key("w")
	if d.m.view.only == "IO:DataFileRead" {
		t.Errorf("w on the detail didn't step the wait")
	}
}

// The text still scrolls under the chart, and the chart's keys don't
// take ↑↓ from it.
func TestDetailTextScrollsUnderTheChart(t *testing.T) {
	d, f := openDigests(t)
	long := strings.Repeat("SELECT 1;\n", 60)
	f.SQLTexts = map[string]aws.SQLText{"q7": {Text: long, Status: "AVAILABLE"}}
	f.Examples = map[string]string{"s1": "q7"}
	d.key("enter")
	d.settleAll()
	d.key("down")
	if d.m.detail.scroll != 1 {
		t.Errorf("↓ on the detail scrolled to %d, want 1", d.m.detail.scroll)
	}
}

// A failed chart says so in its box; the text shows below, and r asks
// for the chart again.
func TestDetailChartFailureThenR(t *testing.T) {
	d, f := openDigests(t)
	f.Examples = map[string]string{"s1": "q7"} // the text shows: r is offered for the chart alone
	f.SQLTexts = map[string]aws.SQLText{"q7": {Text: "SELECT 7", Status: "AVAILABLE"}}
	f.Errs = map[string]error{"Load": rejected}
	d.key("enter")
	d.settleAll()
	if v := plain(d.view()); !strings.Contains(v, "Database load") || !strings.Contains(v, "SQL detail") || d.m.view.load.err == nil {
		t.Fatalf("a failed chart: err %v\n%s", d.m.view.load.err, v)
	}
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "c cursor") {
		t.Errorf("bar %q offers the cursor with no chart", bar)
	}
	f.Errs = nil
	loads := f.Calls("Load")
	d.key("r")
	d.settleAll()
	if f.Calls("Load")-loads != 1 || !d.m.view.load.have || d.m.view.load.err != nil {
		t.Errorf("r after a failed chart: %d calls, drawn %v, err %v; want 1, drawn", f.Calls("Load")-loads, d.m.view.load.have, d.m.view.load.err)
	}
	loads = f.Calls("Load")
	d.key("r")
	d.settleAll()
	if f.Calls("Load") != loads {
		t.Errorf("r with the chart drawn made %d chart calls, want none", f.Calls("Load")-loads)
	}
}

// A second r while the chart's retry is in flight asks nothing more.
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
	waitFor(t, func() bool { return f.Calls("Load") == loads+1 })
	d.send(press("r"))
	close(f.Block)
	d.settleAll()
	if n := f.Calls("Load") - loads; n != 1 {
		t.Errorf("two r's over a failed chart made %d chart calls, want 1", n)
	}
}

// At cwdi's smallest, the chart and the detail's head both fit, with the
// key bar on the last line.
func TestDetailWithChartFitsAt80x24(t *testing.T) {
	d, _ := openDigests(t)
	d.resize(80, 24)
	d.key("enter")
	d.settleAll()
	lines := strings.Split(plain(d.view()), "\n")
	if len(lines) != 24 {
		t.Fatalf("%d lines at 80×24, want 24", len(lines))
	}
	v := strings.Join(lines, "\n")
	for _, want := range []string{"Database load", "■ CPU", "SQL detail", "LOAD", "esc back"} {
		if !strings.Contains(v, want) {
			t.Errorf("80×24 detail lacks %q:\n%s", want, v)
		}
	}
	for _, l := range lines {
		if w := len([]rune(l)); w > 80 {
			t.Errorf("a line %d wide at 80: %q", w, l)
		}
	}
}
