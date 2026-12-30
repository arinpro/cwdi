package tui

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/arinpro/cwdi/internal/aws"
)

// openChart opens the view on someLoad's four points at 120×40.
func openChart(t *testing.T) *driver {
	t.Helper()
	d := open(t, fakeWith(viewInst()))
	d.resize(120, 40)
	return d
}

// legendLine is the line under the chart's time labels: the legend, or
// the cursor's readout.
func legendLine(d *driver) string {
	lines := strings.Split(plain(d.view()), "\n")
	for i, l := range lines {
		if strings.Contains(l, "┬") && i+2 < len(lines) {
			return unframe(lines[i+2])
		}
	}
	return ""
}

// chartRows are the chart's lines, its y-labels and plot, as drawn.
func chartRows(v string) []string {
	lines := strings.Split(v, "\n")
	var rows []string
	in := false
	for _, l := range lines {
		p := plain(l)
		switch {
		case strings.Contains(p, "Database load"):
			in = true
		case in && strings.Contains(p, "┬"):
			return rows
		case in:
			rows = append(rows, l)
		}
	}
	return rows
}

// minute is the readout's time for point k of someLoad, as the view writes it.
func minute(d *driver, k int) string {
	return someLoad().Total[k].Time.In(d.m.location()).Format("15:04")
}

func presses(d *driver, k string, n int) {
	for range n {
		d.send(press(k))
	}
}

func TestCTurnsTheCursorOnAtTheNewestColumn(t *testing.T) {
	d := openChart(t)
	if l := legendLine(d); !strings.Contains(l, "■ CPU") || strings.Contains(l, "total") {
		t.Fatalf("before c the legend reads %q, want the waits' names only", l)
	}
	d.send(press("c"))
	// The newest point: CPU 1, IO:DataFileRead 0.5, other 0.5, total 2.
	l := legendLine(d)
	for _, want := range []string{minute(d, 3), "CPU 1.00", "IO:DataFileRead 0.50", "other 0.50", "total 2.00"} {
		if !strings.Contains(l, want) {
			t.Errorf("readout %q lacks %q", l, want)
		}
	}
}

func TestHAndLMoveTheCursorToo(t *testing.T) {
	d := openChart(t)
	d.send(press("c"))
	presses(d, "h", 300)
	if l := legendLine(d); !strings.Contains(l, minute(d, 0)) {
		t.Errorf("after h, readout %q, want the oldest point's time %s", l, minute(d, 0))
	}
	presses(d, "l", 300)
	if l := legendLine(d); !strings.Contains(l, minute(d, 3)) {
		t.Errorf("after l, readout %q, want the newest point's time %s", l, minute(d, 3))
	}
}

func TestCursorStopsAtTheEnds(t *testing.T) {
	d := openChart(t)
	d.send(press("c"))
	presses(d, "left", 300) // far more than the chart's columns
	// The oldest point: CPU 0.5, IO:DataFileRead 0.5, other 0, total 1.
	l := legendLine(d)
	if !strings.Contains(l, minute(d, 0)) || !strings.Contains(l, "total 1.00") {
		t.Errorf("readout %q at the left end, want %s and total 1.00", l, minute(d, 0))
	}
	presses(d, "right", 300)
	if l := legendLine(d); !strings.Contains(l, minute(d, 3)) || !strings.Contains(l, "total 2.00") {
		t.Errorf("readout %q at the right end, want %s and total 2.00", l, minute(d, 3))
	}
}

func TestReadoutShowsEachWaitAndTheTotal(t *testing.T) {
	d := openChart(t)
	d.send(press("c"))
	// Walk left until the readout names point 2: CPU 2, IO 0.5, other 0.5.
	for range 200 {
		if strings.Contains(legendLine(d), minute(d, 2)) {
			break
		}
		d.send(press("left"))
	}
	l := legendLine(d)
	for _, want := range []string{minute(d, 2), "CPU 2.00", "IO:DataFileRead 0.50", "other 0.50", "total 3.00"} {
		if !strings.Contains(l, want) {
			t.Errorf("readout %q lacks %q", l, want)
		}
	}
}

// A narrow chart averages several points into a column; the readout
// reads the column, so it matches the bar drawn.
func TestReadoutAveragesTheColumnsPoints(t *testing.T) {
	f := fakeWith(viewInst())
	vals := make([]float64, 400) // more points than columns
	for i := range vals {
		vals[i] = float64(i % 2) // 0, 1, 0, 1: each column averages 0.5
	}
	f.LoadResult = aws.Load{Total: pts(vals...), BySlice: []aws.Series{{Name: "CPU", Points: pts(vals...)}}, Other: pts(make([]float64, 400)...)}
	d := open(t, f)
	d.resize(120, 40)
	d.send(press("c"))
	if l := legendLine(d); !strings.Contains(l, "CPU 0.50") || !strings.Contains(l, "total 0.50") {
		t.Errorf("readout %q, want the column's average, CPU 0.50", l)
	}
}

func TestReadoutLeavesOutWaitsAtZero(t *testing.T) {
	d := openChart(t)
	d.send(press("c"))
	presses(d, "left", 300) // the oldest point: other is 0 there
	if l := legendLine(d); strings.Contains(l, "other") {
		t.Errorf("readout %q names other, which is 0.00 at that minute", l)
	}
}

func TestReadoutOfAMissingColumnSaysNoData(t *testing.T) {
	f := fakeWith(viewInst())
	nan := pts(1, 1, 1, 1)
	nan[0].Missing = true
	f.LoadResult = aws.Load{Total: nan, BySlice: []aws.Series{{Name: "CPU", Points: nan}}, Other: nan}
	d := open(t, f)
	d.resize(120, 40)
	d.send(press("c"))
	presses(d, "left", 300)
	if l := legendLine(d); !strings.Contains(l, "no data") || strings.Contains(l, "total") {
		t.Errorf("readout %q over a missing point, want no data", l)
	}
}

func TestReadoutNarrowsButKeepsTheTotal(t *testing.T) {
	f := fakeWith(viewInst())
	waits := make([]aws.Series, 0, 8)
	for _, w := range []string{"Timeout:PgSleep", "CPU", "IO:WalSync", "LWLock:WALWrite", "Client:ClientRead", "Lock:transactionid", "LWLock:BufferContent", "IO:WalWrite"} {
		waits = append(waits, aws.Series{Name: w, Points: pts(0.25, 0.25, 0.25, 0.25)})
	}
	f.LoadResult = aws.Load{Total: pts(2.5, 2.5, 2.5, 2.5), BySlice: waits, Other: pts(0.5, 0.5, 0.5, 0.5)}
	d := open(t, f)
	d.resize(80, 24)
	d.send(press("c"))
	l := legendLine(d)
	if !strings.Contains(l, "total 2.50") || !strings.Contains(l, "+") {
		t.Errorf("readout %q at 80 columns, want waits dropped as +n and the total kept", l)
	}
	if !strings.Contains(l, "PgSleep 0.25") || strings.Contains(l, "Timeout:") {
		t.Errorf("readout %q at 80 columns, want short names first", l)
	}
	for _, s := range strings.Split(plain(d.view()), "\n") {
		if w := len([]rune(s)); w > 80 {
			t.Errorf("line %q is %d wide", s, w)
		}
	}
}

func TestCursorTintsItsColumnAndKeepsTheBars(t *testing.T) {
	d := openChart(t)
	before := chartRows(d.view())
	d.send(press("c"))
	after := chartRows(d.view())
	if len(before) == 0 || len(before) != len(after) {
		t.Fatalf("chart rows %d before the cursor, %d after", len(before), len(after))
	}
	// The tint's background code, which lipgloss may join to a bar's
	// foreground in one sequence.
	tint := strings.TrimSuffix(strings.TrimPrefix(strings.SplitN(d.m.st.cursor.Render("x"), "x", 2)[0], "\x1b["), "m")
	if tint == "" {
		t.Fatal("the cursor style draws no colour")
	}
	for r := range after {
		if plain(after[r]) != plain(before[r]) {
			t.Errorf("row %d reads %q with the cursor, %q without: the cursor must keep the bars", r, plain(after[r]), plain(before[r]))
		}
		if strings.Count(after[r], tint) != 1 {
			t.Errorf("row %d has %d tinted runs, want the cursor's one column", r, strings.Count(after[r], tint))
		}
	}
	// The newest column's foot is CPU: under the tint it keeps CPU's
	// colour, in the same sequence as the tint.
	cpu := strings.TrimSuffix(strings.TrimPrefix(strings.SplitN(d.m.st.waitColours(&d.m.view)["CPU"].Render("x"), "x", 2)[0], "\x1b["), "m")
	foot := after[len(after)-1]
	seq, _, _ := strings.Cut(foot, tint)
	seq = seq[max(0, strings.LastIndex(seq, "\x1b[")):] + tint
	if cpu == "" || !strings.Contains(seq, cpu) {
		t.Errorf("the cursor's foot is drawn %q, want CPU's colour %q under the tint", seq, cpu)
	}
}

func TestCursorLeavesTheAxisAlone(t *testing.T) {
	d := openChart(t)
	ticks, times := line(d.view(), "┬"), line(d.view(), minute(d, 0))
	d.send(press("c"))
	if l := line(d.view(), "┬"); l != ticks {
		t.Errorf("tick line %q with the cursor, %q without", l, ticks)
	}
	if l := line(d.view(), minute(d, 0)); l != times {
		t.Errorf("time labels %q with the cursor, %q without", l, times)
	}
}

func TestEscHidesTheCursorBeforeGoingBack(t *testing.T) {
	d := openChart(t)
	d.send(press("c"))
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc hide cursor") {
		t.Errorf("key bar %q with the cursor on, want esc hide cursor", bar)
	}
	d.send(press("esc"))
	if d.m.screen != screenInstance {
		t.Fatalf("esc with the cursor on left the view; want it to hide the cursor")
	}
	if l := legendLine(d); strings.Contains(l, "total") || !strings.Contains(l, "■ CPU") {
		t.Errorf("legend %q after esc, want the waits' names back", l)
	}
	d.send(press("esc"))
	if d.m.screen != screenList {
		t.Errorf("second esc: screen %v, want the list", d.m.screen)
	}
}

// moved is someLoad with every point later by d.
func moved(by time.Duration) aws.Load {
	l := someLoad()
	shift := func(ps []aws.Point) []aws.Point {
		out := make([]aws.Point, len(ps))
		for i, p := range ps {
			p.Time = p.Time.Add(by)
			out[i] = p
		}
		return out
	}
	l.Total, l.Other = shift(l.Total), shift(l.Other)
	for i := range l.BySlice {
		l.BySlice[i].Points = shift(l.BySlice[i].Points)
	}
	return l
}

func TestCursorKeepsItsTimeAcrossARefresh(t *testing.T) {
	f := fakeWith(viewInst())
	d := open(t, f)
	d.resize(120, 40)
	d.send(press("c"))
	presses(d, "left", 300) // the oldest point, 11:56 by testNow
	want := minute(d, 0)
	// The refresh starts four minutes earlier: the cursor's minute is
	// now the fifth point.
	long := make([]float64, 8)
	for i := range long {
		long[i] = float64(i + 1)
	}
	f.LoadResult = aws.Load{Total: pts(long...), BySlice: []aws.Series{{Name: "CPU", Points: pts(long...)}}, Other: pts(make([]float64, 8)...)}
	d.send(press("r"))
	d.settleAll()
	if l := legendLine(d); !strings.Contains(l, want) || !strings.Contains(l, "CPU 5.00") {
		t.Errorf("readout %q after a refresh, want the same minute %s (CPU 5.00)", l, want)
	}
}

func TestCursorMovesToTheEndWhenItsTimeLeaves(t *testing.T) {
	f := fakeWith(viewInst())
	d := open(t, f)
	d.resize(120, 40)
	d.send(press("c"))
	presses(d, "left", 300) // the oldest point
	f.LoadResult = moved(10 * time.Minute)
	d.send(press("r"))
	d.settleAll()
	first := f.LoadResult.Total[0].Time.In(d.m.location()).Format("15:04")
	if l := legendLine(d); !strings.Contains(l, first) {
		t.Errorf("readout %q after its minute left the window, want the first column's %s", l, first)
	}
}

func TestCursorResetsOnANewRange(t *testing.T) {
	d := openChart(t)
	d.send(press("c"))
	d.run(d.m.applyRange(d.m.rng))
	d.settleAll()
	if l := legendLine(d); strings.Contains(l, "total") {
		t.Errorf("legend %q after a new range, want the cursor off", l)
	}
}

func TestCursorResetsOnANewInstance(t *testing.T) {
	d := openChart(t)
	d.send(press("c"))
	if !d.m.view.cursorOn {
		t.Fatal("the cursor isn't on before leaving")
	}
	// Leave with the cursor still on, as esc would without it.
	d.m.cancelView()
	d.m.setScreen(screenList)
	d.send(press("enter"))
	d.settleAll()
	if l := legendLine(d); strings.Contains(l, "total") {
		t.Errorf("legend %q on reopening, want the cursor off", l)
	}
}

// chartClick clicks plot column x on the chart's zero row.
func chartClick(d *driver, x int) {
	v := plain(d.view())
	y := lineOf(v, "│ 0.00 ")
	before, _, _ := strings.Cut(strings.Split(v, "\n")[y], "0.00 ")
	x0 := len([]rune(before)) + len("0.00 ")
	d.send(tea.MouseClickMsg{X: x0 + x, Y: y, Button: tea.MouseLeft})
}

func TestClickOnTheChartMovesTheCursor(t *testing.T) {
	d := openChart(t)
	chartClick(d, 0)
	if l := legendLine(d); !strings.Contains(l, minute(d, 0)) || !strings.Contains(l, "total 1.00") {
		t.Errorf("readout %q after a click on the first column, want %s", l, minute(d, 0))
	}
	if d.m.screen != screenInstance {
		t.Errorf("a click on the chart changed the screen to %v", d.m.screen)
	}
}

func TestClickOnTheChartGutterDoesNothing(t *testing.T) {
	d := openChart(t)
	chartClick(d, -3) // on the y-axis's label
	if l := legendLine(d); strings.Contains(l, "total") {
		t.Errorf("legend %q after a click on the axis labels, want the cursor off", l)
	}
}

func TestChartKeysShowOnlyWithLoadData(t *testing.T) {
	d := openChart(t)
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "c cursor") || !strings.Contains(bar, "↑↓ move") || strings.Contains(bar, "←→") {
		t.Errorf("key bar %q with load data, want ↑↓ move and c cursor: ←→ only move a shown cursor (ADR 0020, amended)", bar)
	}
	f := fakeWith(viewInst())
	f.Errs = map[string]error{"Load": errors.New("boom")}
	e := open(t, f)
	e.resize(120, 40)
	if bar := plain(lastLine(e.view())); strings.Contains(bar, "cursor") || strings.Contains(bar, "←→") {
		t.Errorf("key bar %q with no load data, want no cursor key and no ←→", bar)
	}
	e.send(press("c"))
	if l := legendLine(e); strings.Contains(l, "total") {
		t.Errorf("an arrow with no load data drew a readout: %q", l)
	}
}

// Below 160 columns the instance screen's bar can't hold every key: it
// drops the least used first and keeps the chart's and esc.
func TestKeyBarAt120KeepsTheChartKeysAndEsc(t *testing.T) {
	d := openChart(t)
	bar := plain(lastLine(d.view()))
	for _, want := range []string{"c cursor", "esc back", "? more"} {
		if !strings.Contains(bar, want) {
			t.Errorf("120-column key bar %q lacks %q", bar, want)
		}
	}
	if strings.Contains(bar, "z local/UTC") {
		t.Errorf("120-column key bar %q keeps z, the first key a narrow bar drops", bar)
	}
}

func TestEscHidesTheCursorBeforeClearingAFilter(t *testing.T) {
	d := openChart(t)
	d.send(press("/"))
	d.typeText("SELECT")
	d.send(press("enter"))
	d.send(press("c"))
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc hide cursor") {
		t.Errorf("key bar %q with a filter and the cursor, want esc hide cursor", bar)
	}
	d.send(press("esc"))
	if d.m.view.cursorOn || d.m.view.filter != "SELECT" {
		t.Errorf("after esc: cursor on %v, filter %q; want the cursor off and the filter kept", d.m.view.cursorOn, d.m.view.filter)
	}
}

// A narrow bar still says how to hide the cursor.
func TestNarrowKeyBarKeepsEscWhileTheCursorIsOn(t *testing.T) {
	d := openChart(t)
	d.resize(80, 24)
	d.send(press("c"))
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc hide cursor") || !strings.Contains(bar, "←→ cursor") {
		t.Errorf("80-column key bar %q with the cursor on, want ←→ cursor and esc hide cursor: nothing else says how to move it", bar)
	}
}

// A window drawn per second reads to the second, so each step of the
// cursor reads a different time.
func TestReadoutOfAPerSecondChartShowsSeconds(t *testing.T) {
	sec := func(n int) []aws.Point {
		out := make([]aws.Point, n)
		for i := range out {
			out[i] = aws.Point{Time: testNow.Add(time.Duration(i-n) * time.Second), Value: 1}
		}
		return out
	}
	f := fakeWith(viewInst())
	f.LoadResult = aws.Load{Total: sec(60), BySlice: []aws.Series{{Name: "CPU", Points: sec(60)}}, Other: sec(60)}
	d := open(t, f)
	d.resize(120, 40)
	d.send(press("c"))
	first := strings.Fields(legendLine(d))[0]
	presses(d, "left", 3)
	second := strings.Fields(legendLine(d))[0]
	if len(first) != len("15:04:05") || first == second {
		t.Errorf("readout times %q then %q three columns back, want hh:mm:ss, each different", first, second)
	}
}

// Every key fits at 160 columns whatever Esc says (back, hide cursor or
// clear a kept filter); with auto refresh on, its countdown takes a few
// more.
func TestKeyBarAt224FitsEveryKeyInEachState(t *testing.T) {
	// 160 and 165 until R2's tab, slice, scope and digest keys (spec
	// D20), which a narrower bar drops first; 210 and 220 until R3's m
	// (R3 spec T1).
	for _, state := range []string{"back", "cursor", "filter", "auto"} {
		d := openChart(t)
		d.resize(224, 40)
		switch state {
		case "auto":
			d.resize(234, 40)
			d.send(press("a"))
			d.clockAt(4 * time.Second) // past the flash: the freshness at its longest
			d.send(clockMsg{})
		case "cursor":
			d.send(press("c"))
		case "filter":
			d.send(press("/"))
			d.typeText("SEL")
			d.send(press("enter"))
		}
		if bar := plain(lastLine(d.view())); !strings.Contains(bar, "z local/UTC") || !strings.Contains(bar, "b/B slice") || !strings.Contains(bar, "enter open") || !strings.Contains(bar, "+/- expand") || !strings.Contains(bar, "? help") {
			t.Errorf("%s: key bar %q, want every key", state, bar)
		}
	}
}

// PI can miss the total at a time it has a wait's load: the readout's
// total is then the waits', not a NaN drawn as >999k.
func TestReadoutTotalsTheWaitsWhenTheTotalIsMissing(t *testing.T) {
	f := fakeWith(viewInst())
	nan := math.NaN()
	f.LoadResult = aws.Load{
		Total:   pts(1, 2, 3, nan),
		BySlice: []aws.Series{{Name: "CPU", Points: pts(0.5, 1, 2, 1)}, {Name: "IO:DataFileRead", Points: pts(0.5, 0.5, 0.5, 0.5)}},
		Other:   pts(0, 0.5, 0.5, nan),
	}
	d := open(t, f)
	d.resize(120, 40)
	d.send(press("c"))
	if l := legendLine(d); !strings.Contains(l, "total 1.50") {
		t.Errorf("readout %q, want the waits' total 1.50", l)
	}
}

// A refresh that brings no points hides the cursor: nothing is drawn
// for it to stand on, and Esc goes back at once.
func TestCursorHidesWhenARefreshBringsNoLoad(t *testing.T) {
	f := fakeWith(viewInst())
	d := open(t, f)
	d.resize(120, 40)
	d.send(press("c"))
	nan := pts(math.NaN(), math.NaN(), math.NaN(), math.NaN())
	f.LoadResult = aws.Load{Total: nan, BySlice: []aws.Series{{Name: "CPU", Points: nan}}, Other: nan}
	d.send(press("r"))
	d.settleAll()
	if d.m.view.cursorOn {
		t.Error("the cursor is still on after a refresh with no load")
	}
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "hide cursor") {
		t.Errorf("key bar %q, want esc back", bar)
	}
}

// bars are the first columns of someLoad's bars at 120×40, read from
// the foot row: where a run of blocks starts after a blank.
func barStarts(d *driver) []int {
	rows := chartRows(d.view())
	_, plot, _ := strings.Cut(unframe(plain(rows[len(rows)-1])), "0.00 ")
	var starts []int
	prev := ' '
	for x, r := range []rune(plot) {
		if r != ' ' && r != '─' && (prev == ' ' || prev == '─') {
			starts = append(starts, x)
		}
		prev = r
	}
	return starts
}

func TestCursorStepsOneBar(t *testing.T) {
	d := openChart(t)
	d.send(press("c"))
	d.send(press("left"))
	if l := legendLine(d); !strings.Contains(l, minute(d, 2)) {
		t.Errorf("readout %q after two presses, want the bar before the newest, %s", l, minute(d, 2))
	}
	d.send(press("right"))
	if l := legendLine(d); !strings.Contains(l, minute(d, 3)) {
		t.Errorf("readout %q after one press back, want the newest bar, %s", l, minute(d, 3))
	}
}

func TestCursorTintsTheWholeBar(t *testing.T) {
	d := openChart(t)
	d.send(press("c"))
	g := d.m.chartGeometry()
	lo, hi := g.layout.Cols(g.layout.Count() - 1)
	if hi-lo < 2 {
		t.Fatalf("the newest bar is %d columns wide; the test needs a wider one", hi-lo)
	}
	tint := strings.TrimSuffix(strings.TrimPrefix(strings.SplitN(d.m.st.cursor.Render("x"), "x", 2)[0], "\x1b["), "m")
	rows := chartRows(d.view())
	foot := rows[len(rows)-1]
	_, after, ok := strings.Cut(foot, tint)
	if !ok {
		t.Fatalf("foot row %q has no tint", foot)
	}
	_, run, _ := strings.Cut(after, "m")
	run, _, _ = strings.Cut(run, "\x1b[")
	if n := len([]rune(run)); n != hi-lo {
		t.Errorf("the tinted run %q is %d cells, want the bar's %d", run, n, hi-lo)
	}
}

func TestClickInAGapPicksTheNearestBar(t *testing.T) {
	d := openChart(t)
	starts := barStarts(d)
	if len(starts) != 4 {
		t.Fatalf("bar starts %v, want someLoad's four bars", starts)
	}
	g := d.m.chartGeometry()
	_, hi := g.layout.Cols(1)
	chartClick(d, hi) // the first blank column after bar 1: nearest it
	if l := legendLine(d); !strings.Contains(l, minute(d, 1)) {
		t.Errorf("readout %q after a click just right of bar 1, want %s", l, minute(d, 1))
	}
	chartClick(d, starts[2]-1) // just left of bar 2
	if l := legendLine(d); !strings.Contains(l, minute(d, 2)) {
		t.Errorf("readout %q after a click just left of bar 2, want %s", l, minute(d, 2))
	}
}

func TestTicksSitWhereTheirTimeFalls(t *testing.T) {
	checkTicksByTime(t, openChart(t))
}

// With more points than bars, as on the console, a label is placed by
// its time, so its tick may fall between bars, but never more than a
// bar from the bar holding its time.
func TestTicksSitWhereTheirTimeFallsWhenPointsAreGrouped(t *testing.T) {
	f := fakeWith(viewInst())
	f.LoadResult.Total = spread(testNow.Add(-3*time.Hour), testNow, 181)
	f.LoadResult.Other = f.LoadResult.Total
	f.LoadResult.BySlice = nil
	d := open(t, f)
	d.resize(120, 40)
	if n := d.m.chartGeometry().layout.Count(); n >= 181 {
		t.Fatalf("%d bars for 181 points: want them grouped", n)
	}
	checkTicksByTime(t, d)
}

// spread is n points of load 1 from start to end.
func spread(start, end time.Time, n int) []aws.Point {
	p := make([]aws.Point, n)
	for i := range p {
		p[i] = aws.Point{Time: start.Add(end.Sub(start) * time.Duration(i) / time.Duration(n-1)), Value: 1}
	}
	return p
}

// checkTicksByTime fails unless each tick on d's time axis is within a
// bar of the bar holding its label's time, and the first and last ticks
// are on the oldest and newest bars.
func checkTicksByTime(t *testing.T, d *driver) {
	t.Helper()
	g := d.m.chartGeometry()
	ticks, labels := d.m.xAxis(&d.m.view.chartState, g)
	tr, lr := []rune(ticks), []rune(labels)
	var at []int
	for x, r := range tr {
		if r == '┬' {
			at = append(at, x)
		}
	}
	if len(at) < 2 {
		t.Fatalf("tick line %q has %d ticks, want at least 2", ticks, len(at))
	}
	if first, _ := g.layout.Cols(0); at[0] != first {
		t.Errorf("first tick at %d, want on the oldest bar at %d", at[0], first)
	}
	if last, _ := g.layout.Cols(g.layout.Count() - 1); at[len(at)-1] != last {
		t.Errorf("last tick at %d, want on the newest bar at %d", at[len(at)-1], last)
	}
	const lw = len("15:04")
	for _, x := range at {
		// Labels are clamped inside the axis, which ends at the newest bar.
		from := min(max(0, x-lw/2), max(0, at[len(at)-1]+1-lw))
		clock, err := time.ParseInLocation("15:04", string(lr[from:from+lw]), time.UTC)
		if err != nil {
			t.Fatalf("label under the tick at %d: %v", x, err)
		}
		y, m, day := testNow.Date()
		when := time.Date(y, m, day, clock.Hour(), clock.Minute(), 0, 0, time.UTC)
		k := g.bar(when)
		if near := g.layout.Nearest(x); near < k-1 || near > k+1 {
			t.Errorf("the tick for %s is at column %d, by bar %d; its time is in bar %d", when.Format("15:04"), x, near, k)
		}
	}
}

// One bar is labelled with its own time, not the range's: drawn at the
// left, it would otherwise read as the range's start.
func TestALoneBarIsLabelledWithItsOwnTime(t *testing.T) {
	f := fakeWith(viewInst())
	at := testNow.Add(-2 * time.Minute)
	f.LoadResult = aws.Load{Total: []aws.Point{{Time: at, Value: 1}}, Other: []aws.Point{{Time: at, Value: 1}}}
	d := open(t, f)
	d.resize(120, 40)
	if l := strings.TrimSpace(unframe(plain(xLabels(t, d.view())))); l != at.Format("15:04") {
		t.Errorf("x-axis labels %q under a lone bar at %s, want only its time", l, at.Format("15:04"))
	}
}

// A click on the chart shows its cursor and gives it ←→: focus goes to
// the rows, as any other click there does, so a tab row that had it
// doesn't step its tabs on the next → (T30, ADR 0021 amended).
func TestChartClickGivesTheCursorTheSideArrows(t *testing.T) {
	for _, where := range []string{"Load analysis", "Telemetry"} {
		d, _ := openTelemetry(t)
		if where == "Load analysis" {
			d.key("esc")
		}
		d.key("up") // focus on the sub-tab row
		for d.m.focus() == focusRows {
			d.key("up")
		}
		tel, events := d.m.view.telemetry, d.m.view.onEvents
		chartClick(d, 0)
		if !d.m.view.cursorOn || d.m.focus() != focusRows {
			t.Fatalf("%s: click on the chart from a tab row: cursor %v, focus %v; want the cursor shown, focus on the rows", where, d.m.view.cursorOn, d.m.focus())
		}
		at := d.m.view.cursorAt
		d.key("right")
		if v := d.m.view; !v.cursorAt.After(at) || v.telemetry != tel || v.onEvents != events {
			t.Errorf("%s: right after the click: cursor moved on %v, telemetry %v, events %v; want the cursor moved, the tab kept", where, v.cursorAt.After(at), v.telemetry, v.onEvents)
		}
	}
}

// c on a tab row shows the cursor and, as a click on the chart does,
// moves focus to the rows, so ←→ move it; c hiding it leaves focus
// (ADR 0021 amended).
func TestCOnATabRowGivesTheCursorTheSideArrows(t *testing.T) {
	d, _ := openTelemetry(t)
	for d.m.focus() == focusRows {
		d.key("up")
	}
	d.key("c")
	if !d.m.view.cursorOn || d.m.focus() != focusRows {
		t.Fatalf("c on a tab row: cursor %v, focus %v; want the cursor shown, focus on the rows", d.m.view.cursorOn, d.m.focus())
	}
	at := d.m.view.cursorAt
	d.key("left") // c puts it on the newest bar
	if v := d.m.view; !v.cursorAt.Before(at) || v.onEvents || v.telemetry != true {
		t.Errorf("left after c: cursor moved back %v, events %v; want the cursor moved, Metrics kept", v.cursorAt.Before(at), v.onEvents)
	}
	d.key("up")
	for d.m.focus() == focusRows {
		d.key("up")
	}
	f := d.m.focus()
	d.key("c")
	if d.m.view.cursorOn || d.m.focus() != f {
		t.Errorf("c on a tab row with the cursor shown: cursor %v, focus %v; want it hidden, focus kept on %v", d.m.view.cursorOn, d.m.focus(), f)
	}
}
