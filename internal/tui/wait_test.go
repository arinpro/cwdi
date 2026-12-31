package tui

import (
	"math"
	"strings"
	"testing"

	"github.com/arinpro/cwdi/internal/aws"
)

func TestWCyclesThroughEachWaitThenAll(t *testing.T) {
	d := openChart(t)
	for _, want := range []string{"CPU", "IO:DataFileRead", "other", ""} {
		d.send(press("w"))
		if d.m.view.only != want {
			t.Errorf("after w: showing %q, want %q", d.m.view.only, want)
		}
	}
	for _, want := range []string{"other", "IO:DataFileRead", "CPU", ""} {
		d.send(press("W"))
		if d.m.view.only != want {
			t.Errorf("after W: showing %q, want %q", d.m.view.only, want)
		}
	}
}

// yTop is the chart's top y-label.
func yTop(d *driver) string {
	rows := chartRows(d.view())
	if len(rows) == 0 {
		return ""
	}
	return strings.Fields(strings.Trim(plain(rows[0]), "│ "))[0]
}

func TestOneWaitUsesItsOwnScale(t *testing.T) {
	d := openChart(t)
	if top := yTop(d); top != "3.00" {
		t.Fatalf("all waits: top label %q, want 3.00, the heaviest column", top)
	}
	presses(d, "w", 2) // IO:DataFileRead, 0.5 throughout
	if top := yTop(d); top != "0.50" {
		t.Errorf("IO:DataFileRead alone: top label %q, want 0.50, its own peak", top)
	}
}

func TestOneWaitHidesTheVCPULine(t *testing.T) {
	d := openChart(t)
	d.send(press("w")) // CPU, peaking at 2: the vCPU count
	for _, r := range chartRows(d.view()) {
		if strings.Contains(plain(r), "─") {
			t.Errorf("chart row %q draws the vCPU line with one wait shown", plain(r))
		}
	}
	if l := line(d.view(), "Database load"); !strings.Contains(l, "vCPU line hidden") {
		t.Errorf("chart title %q, want it to say the vCPU line is hidden", l)
	}
	d.send(press("W")) // all again
	if l := line(d.view(), "Database load"); !strings.Contains(l, "vCPU: 2") {
		t.Errorf("chart title %q back on all waits, want the vCPU count", l)
	}
}

func TestOneWaitDimsTheOthersInTheLegend(t *testing.T) {
	d := openChart(t)
	d.send(press("w"))
	colours := d.m.st.waitColours(&d.m.view)
	raw := rawLine(d.view(), "■ IO:DataFileRead")
	if !strings.Contains(raw, colours["CPU"].Render("■")) {
		t.Errorf("legend %q, want CPU's swatch in its colour", raw)
	}
	if strings.Contains(raw, colours["IO:DataFileRead"].Render("■")) {
		t.Errorf("legend %q, want the other waits dimmed", raw)
	}
}

func TestReadoutWithOneWaitShowsOnlyIt(t *testing.T) {
	d := openChart(t)
	d.send(press("w"))
	d.send(press("c"))
	l := legendLine(d)
	if !strings.Contains(l, "CPU 1.00") || strings.Contains(l, "IO:") || strings.Contains(l, "total") {
		t.Errorf("readout %q with CPU alone, want CPU 1.00 only", l)
	}
}

func TestOneWaitFallsBackWhenTheWaitIsGone(t *testing.T) {
	f := fakeWith(viewInst())
	d := open(t, f)
	d.resize(120, 40)
	presses(d, "w", 2) // IO:DataFileRead
	l := someLoad()
	l.BySlice = l.BySlice[:1] // the refresh no longer names it
	f.LoadResult = l
	d.send(press("r"))
	d.settleAll()
	if d.m.view.only != "" {
		t.Errorf("after a refresh without IO:DataFileRead: showing %q, want all", d.m.view.only)
	}
	// CPU and other stack to 2.5 at their tallest: all waits again.
	if top := yTop(d); top != "2.50" {
		t.Errorf("top label %q, want all waits' 2.50", top)
	}
}

func TestOneWaitKeepsItsWaitAcrossARefresh(t *testing.T) {
	d := openChart(t)
	d.send(press("w"))
	d.send(press("r"))
	d.settleAll()
	if d.m.view.only != "CPU" {
		t.Errorf("after a refresh: showing %q, want CPU still", d.m.view.only)
	}
}

func TestWaitKeyShowsWithLoadData(t *testing.T) {
	d := open(t, fakeWith(viewInst()))
	d.resize(150, 40)
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "w/W wait") {
		t.Errorf("key bar %q, want w/W wait", bar)
	}
	f := fakeWith(viewInst())
	f.LoadResult = aws.Load{}
	e := open(t, f)
	e.resize(150, 40)
	if bar := plain(lastLine(e.view())); strings.Contains(bar, "wait") {
		t.Errorf("key bar %q with no load data, want no wait key", bar)
	}
}

// One wait shown alone reads even where it's zero: the readout isn't
// left with only a time.
func TestReadoutWithOneWaitShowsItAtZero(t *testing.T) {
	d := openChart(t)
	presses(d, "w", 3) // other: 0 in the oldest column
	d.send(press("c"))
	presses(d, "left", 200)
	if l := legendLine(d); !strings.Contains(l, "other 0.00") {
		t.Errorf("readout %q at other's zero, want other 0.00", l)
	}
}

// A narrow legend keeps the wait shown alone, as it keeps other.
func TestNarrowLegendKeepsTheShownWait(t *testing.T) {
	f := fakeWith(viewInst())
	l := someLoad()
	for _, w := range []string{"LWLock:BufferContentLongName", "Lock:transactionidLongName", "IO:WalSyncLongName", "Client:ClientReadLongName", "IO:WALWriteLongName", "Timeout:PgSleepLongName"} {
		l.BySlice = append(l.BySlice, aws.Series{Name: w, Points: pts(0.1, 0.1, 0.1, 0.1)})
	}
	f.LoadResult = l
	d := open(t, f)
	d.resize(80, 24)
	presses(d, "w", 8) // Timeout:PgSleepLongName, the last named wait
	if l := legendLine(d); !strings.Contains(l, "PgSleepLongName") {
		t.Errorf("80-column legend %q, want the wait shown alone kept", l)
	}
}

// A refresh that brings no load shows all waits again: w/W are off with
// nothing to draw, so a wait kept alone would have no way back.
func TestARefreshWithNoLoadShowsAllWaitsAgain(t *testing.T) {
	f := fakeWith(viewInst())
	d := open(t, f)
	d.resize(120, 40)
	presses(d, "w", 3) // other, which every load names
	nan := pts(math.NaN(), math.NaN(), math.NaN(), math.NaN())
	f.LoadResult = aws.Load{Total: nan, BySlice: []aws.Series{{Name: "CPU", Points: nan}}, Other: nan}
	d.send(press("r"))
	d.settleAll()
	if d.m.view.only != "" {
		t.Errorf("after a refresh with no load: showing %q, want all", d.m.view.only)
	}
}
