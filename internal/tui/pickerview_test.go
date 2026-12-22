package tui

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws/awstest"
	"github.com/arinpro/cwdi/internal/timerange"
)

var (
	backspace = tea.KeyPressMsg{Code: tea.KeyBackspace}
	left      = tea.KeyPressMsg{Code: tea.KeyLeft}
	right     = tea.KeyPressMsg{Code: tea.KeyRight}
)

// setField replaces the focused absolute field's text with s.
func setField(d *driver, s string) {
	for range 12 {
		d.send(backspace)
	}
	d.typeText(s)
}

// pick opens the picker with t and applies the relative window span
// from the grid, moving to its cell with the arrows as a user would.
func pick(d *driver, span time.Duration) {
	d.t.Helper()
	d.send(press("t"))
	if d.m.view.picker.tab != tabRelative {
		d.send(press("tab"))
	}
	for r, row := range grid {
		for c, g := range row {
			if g != span {
				continue
			}
			p := d.m.view.picker
			for p.row < r {
				d.send(press("down"))
			}
			for p.row > r {
				d.send(press("up"))
			}
			for p.col < c {
				d.send(right)
			}
			for p.col > c {
				d.send(left)
			}
			d.send(press("enter"))
			return
		}
	}
	d.t.Fatalf("%v isn't on the picker's grid", span)
}

// fillAbsolute switches to Absolute and types a range into its fields.
func fillAbsolute(d *driver, startDate, startTime, endDate, endTime string) {
	if d.m.view.picker.tab != tabAbsolute {
		d.send(press("tab"))
	}
	for d.m.view.picker.field != 0 {
		d.send(press("down"))
	}
	for _, s := range []string{startDate, startTime, endDate, endTime} {
		setField(d, s)
		d.send(press("down"))
	}
}

func TestTOpensThePickerOnTheCurrentRange(t *testing.T) {
	fk := hourFake()
	d := openConfig(t, fk, func(c *Config) { c.Range = timerange.Relative(3 * time.Hour) })
	for _, k := range []string{"T", "c"} {
		d.send(press(k))
		d.settleAll()
		if d.m.view.picker != nil || d.m.rng.Span != 3*time.Hour || fk.Calls("Load") != 1 {
			t.Fatalf("%s opened a picker or changed the range; it's gone (B16)", k)
		}
	}
	d.send(press("t"))
	p := d.m.view.picker
	if p == nil || p.tab != tabRelative || grid[p.row][p.col] != 3*time.Hour {
		t.Fatalf("picker %+v, want Relative on 3h (B16)", p)
	}
	from, to := testNow.Add(-2*time.Hour), testNow.Add(-time.Hour)
	d = openConfig(t, hourFake(), func(c *Config) { c.Range = timerange.Fixed(from, to) })
	d.send(press("t"))
	p = d.m.view.picker
	if want := [4]string{"2026/12/19", "10:00:00", "2026/12/19", "11:00:00"}; p == nil || p.tab != tabAbsolute || p.fields != want {
		t.Errorf("picker %+v, want Absolute with %q (B4)", p, want)
	}
}

func TestPickerOpensInTheSelectedZone(t *testing.T) {
	from, to := testNow.Add(-2*time.Hour), testNow.Add(-time.Hour)
	d := openConfig(t, hourFake(), func(c *Config) { c.Location, c.Range = plus4, timerange.Fixed(from, to) })
	d.send(press("t"))
	if got := d.m.view.picker.fields[1]; got != "14:00:00" {
		t.Errorf("start time %q at +04, want 14:00:00 (B9)", got)
	}
	d.send(press("esc"))
	d.send(press("z"))
	d.send(press("t"))
	if got := d.m.view.picker.fields[1]; got != "10:00:00" {
		t.Errorf("start time %q after z, want 10:00:00 in UTC (B9)", got)
	}
	if !strings.Contains(d.view(), "Time range") || !strings.Contains(line(d.view(), "Time range"), "UTC") {
		t.Errorf("picker doesn't name the zone it reads times in:\n%s", d.view())
	}
}

func TestPickerEnterAppliesWithOneLoadAndOneTopSQLCall(t *testing.T) {
	tests := []struct {
		name  string
		enter func(d *driver)
		check func(t *testing.T, d *driver, fk *awstest.Fake)
	}{
		// From 1h, where the picker opens, Right is 2h.
		{"a grid cell", func(d *driver) { d.send(right) }, func(t *testing.T, d *driver, fk *awstest.Fake) {
			if d.m.rng.IsFixed() || d.m.rng.Span != 2*time.Hour {
				t.Errorf("range %v, want the 2h window", d.m.rng)
			}
		}},
		{"a typed window", func(d *driver) { d.typeText("90m") }, func(t *testing.T, d *driver, fk *awstest.Fake) {
			if d.m.rng.Span != 90*time.Minute || fk.LastLoadQuery().End.Sub(fk.LastLoadQuery().Start) != 90*time.Minute {
				t.Errorf("range %v, query %+v, want 90m", d.m.rng, fk.LastLoadQuery())
			}
		}},
		{"an absolute range", func(d *driver) { fillAbsolute(d, "2026/12/19", "09:00:00", "2026/12/19", "10:30:00") }, func(t *testing.T, d *driver, fk *awstest.Fake) {
			q := fk.LastLoadQuery()
			if !d.m.rng.IsFixed() || !q.Start.Equal(testNow.Add(-3*time.Hour)) || !q.End.Equal(testNow.Add(-90*time.Minute)) {
				t.Errorf("range %v, query %+v, want the fixed 09:00–10:30 (B7)", d.m.rng, q)
			}
			if !strings.Contains(d.view(), "range 2026/12/19 09:00:00") {
				t.Errorf("header lacks the fixed range (B7):\n%s", d.view())
			}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fk := hourFake()
			d := open(t, fk)
			loads, sqls := fk.Calls("Load"), fk.Calls("TopSQL")
			d.send(press("t"))
			tc.enter(d)
			d.send(press("enter"))
			d.settleAll()
			if d.m.view.picker != nil {
				t.Fatalf("Enter didn't apply: %q", d.m.view.picker.err)
			}
			if fk.Calls("Load") != loads+1 || fk.Calls("TopSQL") != sqls+1 {
				t.Errorf("Load %d→%d, TopSQL %d→%d, want one more of each (B4)", loads, fk.Calls("Load"), sqls, fk.Calls("TopSQL"))
			}
			tc.check(t, d, fk)
		})
	}
}

func TestPickerEscMakesNoCallAndKeepsTheFetch(t *testing.T) {
	fk := hourFake()
	d := open(t, fk)
	fk.Block = make(chan struct{})
	defer close(fk.Block)
	before := fk.Calls("Load")
	d.send(press("r")) // a fetch in flight
	waitFor(t, func() bool { return fk.Calls("Load") == before+1 })
	rng, loads := d.m.rng, fk.Calls("Load")
	d.send(press("t"))
	d.typeText("90m")
	d.send(press("esc"))
	if d.m.view.picker != nil || d.m.screen != screenInstance || d.m.rng != rng {
		t.Errorf("after Esc: picker %v, screen %v, range %v, want closed on the view with %v (B4)", d.m.view.picker, d.m.screen, d.m.rng, rng)
	}
	if fk.Cancelled() != 0 || fk.Calls("Load") != loads || d.m.view.load.id == noFetch {
		t.Errorf("Esc cancelled %d calls or made %d, want the fetch left running (B4)", fk.Cancelled(), fk.Calls("Load")-loads)
	}
}

func TestPickerTakesOnlyItsKeys(t *testing.T) {
	fk := hourFake()
	d := open(t, fk)
	loads, rng := fk.Calls("Load"), d.m.rng
	d.send(press("t"))
	d.send(press("down")) // off the cell it opened on, so a reset would show
	row, col := d.m.view.picker.row, d.m.view.picker.col
	for _, k := range []string{"q", "?", "r", "t", "T", "z"} {
		d.send(press(k))
	}
	d.settleAll()
	if p := d.m.view.picker; p != nil && (p.row != row || p.col != col) {
		t.Errorf("picker moved to %d,%d from %d,%d: t reopened or reset it (B16)", p.row, p.col, row, col)
	}
	if d.m.view.picker.typed != "" {
		t.Errorf("typed %q, want none of those keys to type", d.m.view.picker.typed)
	}
	if d.quit || d.m.showHelp || d.m.utc || d.m.rng != rng || fk.Calls("Load") != loads || d.m.view.picker == nil {
		t.Errorf("a key acted through the picker: quit %v, help %v, utc %v, range %v, loads %d→%d (B4, B9)",
			d.quit, d.m.showHelp, d.m.utc, d.m.rng, loads, fk.Calls("Load"))
	}
	if !strings.Contains(plain(d.view()), "esc cancel") {
		t.Errorf("the footer doesn't show the picker's keys:\n%s", d.view())
	}
}

func TestCtrlCQuitsFromThePicker(t *testing.T) {
	d := open(t, hourFake())
	d.send(press("t"))
	d.send(press("ctrl+c"))
	if !d.quit {
		t.Error("Ctrl-C in the picker didn't quit (B4)")
	}
}

func TestAbsoluteFieldsTakeOnlyTheirCharacters(t *testing.T) {
	d := open(t, hourFake())
	d.send(press("t"))
	d.send(press("tab"))
	setField(d, "2026/12/19:ab-x99")
	if got := d.m.view.picker.fields[0]; got != "2026/12/19" {
		t.Errorf("date field %q, want only digits and / up to 10 (B4)", got)
	}
	d.send(press("down"))
	setField(d, "09:00:00/77")
	if got := d.m.view.picker.fields[1]; got != "09:00:00" {
		t.Errorf("time field %q, want only digits and : up to 8 (B4)", got)
	}
	d.send(press("down"))
	setField(d, "2026/12/1")
	if !strings.Contains(d.view(), "the end date must be YYYY/MM/DD") {
		t.Errorf("an unfinished date isn't flagged as typed (B4):\n%s", d.view())
	}
}

func TestGridArrowsMoveAndStopAtEdges(t *testing.T) {
	d := open(t, hourFake())
	d.send(press("t"))
	for range 5 {
		d.send(press("up"))
		d.send(left)
	}
	if p := d.m.view.picker; p.row != 0 || p.col != 0 {
		t.Fatalf("cursor %d,%d, want the top-left corner", p.row, p.col)
	}
	for range 9 {
		d.send(right)
	}
	if p := d.m.view.picker; p.col != 4 {
		t.Errorf("col %d on the 5-cell minutes row, want 4", p.col)
	}
	for range 9 {
		d.send(press("down"))
	}
	if p := d.m.view.picker; p.row != 3 || p.col != 3 {
		t.Errorf("cursor %d,%d, want the last week cell (rows differ in length)", p.row, p.col)
	}
}

func TestInvalidEnterMakesNoCallAndSaysWhy(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	long := viewInst()
	long.Retention = 731 * 24 * time.Hour
	tests := []struct {
		name   string
		fields [4]string
		want   string
	}{
		{"a future end", [4]string{"2026/12/19", "06:00:00", "2026/12/19", "08:00:00"}, "the range ends in the future"}, // NY is UTC-5: 08:00 is 13:00Z
		{"a skipped local time", [4]string{"2026/03/08", "02:30:00", "2026/03/08", "04:00:00"}, "daylight-saving gap"},  // FB7
		{"past retention", [4]string{"2024/01/01", "00:00:00", "2024/01/02", "00:00:00"}, "retention (731 days)"},       // FB6
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fk := fakeWith(long)
			fk.LoadResult = hourFake().LoadResult
			d := openConfig(t, fk, func(c *Config) { c.Location = ny })
			loads := fk.Calls("Load")
			d.send(press("t"))
			fillAbsolute(d, tc.fields[0], tc.fields[1], tc.fields[2], tc.fields[3])
			d.send(press("enter"))
			d.settleAll()
			if d.m.view.picker == nil || fk.Calls("Load") != loads {
				t.Fatalf("an invalid range applied or made %d calls (FB6, FB7)", fk.Calls("Load")-loads)
			}
			if !strings.Contains(d.view(), tc.want) {
				t.Errorf("picker doesn't say %q:\n%s", tc.want, d.view())
			}
		})
	}
}

func TestRefreshTickWhilePickerOpenRefreshesTheView(t *testing.T) {
	fk := hourFake()
	d := openConfig(t, fk, func(c *Config) { c.Refresh = time.Minute })
	d.send(press("t"))
	loads := fk.Calls("Load")
	d.send(refreshTickMsg{gen: d.m.view.gen})
	d.settleAll()
	if fk.Calls("Load") != loads+1 || d.m.view.picker == nil {
		t.Errorf("a tick behind the picker made %d load calls, picker open %v; want 1 and open (FB9)", fk.Calls("Load")-loads, d.m.view.picker != nil)
	}
}

func TestApplyingCancelsAFetchInFlight(t *testing.T) {
	fk := hourFake()
	d := open(t, fk)
	fk.Block = make(chan struct{})
	defer close(fk.Block)
	d.send(press("r"))
	d.send(press("t"))
	d.typeText("90m")
	d.send(press("enter"))
	waitFor(t, func() bool { return fk.Cancelled() >= 2 }) // the refresh's load and top SQL (FB9, F6)
}

func TestApplyingAbsolutePausesAutoRefreshAndRelativeResumesIt(t *testing.T) {
	fk := hourFake()
	d := openConfig(t, fk, func(c *Config) { c.Refresh = time.Minute })
	d.send(press("t"))
	fillAbsolute(d, "2026/12/19", "09:00:00", "2026/12/19", "10:00:00")
	d.send(press("enter"))
	d.settleAll()
	loads := fk.Calls("Load")
	d.send(refreshTickMsg{gen: d.m.view.gen})
	d.settleAll()
	if fk.Calls("Load") != loads {
		t.Errorf("a tick on a fixed range made %d calls, want auto-refresh paused (B7)", fk.Calls("Load")-loads)
	}
	d.send(press("t"))
	d.send(press("tab"))
	d.send(press("enter")) // the grid cell under the cursor
	d.settleAll()
	loads = fk.Calls("Load")
	d.send(refreshTickMsg{gen: d.m.view.gen})
	d.settleAll()
	if d.m.rng.IsFixed() || fk.Calls("Load") != loads+1 {
		t.Errorf("after a relative window, a tick made %d calls, want auto-refresh resumed (B7)", fk.Calls("Load")-loads)
	}
}

func TestPickerFitsAt80x24(t *testing.T) {
	for _, tab := range []int{tabRelative, tabAbsolute} {
		d := open(t, hourFake())
		d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
		d.send(press("t"))
		if tab == tabAbsolute {
			d.send(press("tab"))
			setField(d, "2026/12/1") // a message too
		} else {
			d.typeText("0m")
		}
		v := d.view()
		if n := strings.Count(v, "\n") + 1; n > 24 {
			t.Errorf("tab %d: view is %d lines, over 24", tab, n)
		}
		for _, l := range strings.Split(v, "\n") {
			if w := lipgloss.Width(l); w > 80 {
				t.Errorf("tab %d: line is %d wide: %q", tab, w, l)
			}
		}
		if d.m.view.picker.err == "" || !strings.Contains(v, d.m.view.picker.err) || !strings.Contains(plain(v), "esc cancel") {
			t.Errorf("tab %d: at 80×24 the message or the keys don't show:\n%s", tab, v)
		}
	}
}

func TestTIsOnlyAViewKey(t *testing.T) {
	d := drive(t, hourFake())
	d.settle()
	if d.m.keys.Window.Enabled() {
		t.Error("t is offered on the list")
	}
	off := viewInst()
	off.PIEnabled = false
	d = open(t, fakeWith(off))
	d.send(press("t"))
	if d.m.view.picker != nil {
		t.Error("t on a view with Performance Insights off opened a picker")
	}
}

func TestATickFromBeforeAFixedRangeDoesNotJoinTheResumedRefresh(t *testing.T) {
	fk := hourFake()
	d := openConfig(t, fk, func(c *Config) { c.Refresh = time.Minute })
	old := d.m.view.gen // a tick of this chain is still due
	d.send(press("t"))
	fillAbsolute(d, "2026/12/19", "09:00:00", "2026/12/19", "10:00:00")
	d.send(press("enter"))
	d.settleAll()
	d.send(press("t"))
	d.send(press("tab"))
	d.send(press("enter")) // a window again: auto-refresh resumes
	d.settleAll()
	loads := fk.Calls("Load")
	d.send(refreshTickMsg{gen: old})
	d.settleAll()
	if n := fk.Calls("Load") - loads; n != 0 {
		t.Errorf("the old chain's tick made %d calls, want none: two chains would double the calls (B7)", n)
	}
}

func TestTypedWindowTakesOnlyDigitsAndUnits(t *testing.T) {
	d := open(t, hourFake())
	d.send(press("t"))
	d.typeText("1x2-34 56m7")
	if got := d.m.view.picker.typed; got != "12345" {
		t.Errorf("typed %q, want only digits and units, up to 5 (B4)", got)
	}
}

func TestPickerShowsUnderARangeError(t *testing.T) {
	fk := hourFake()
	d := openConfig(t, fk, func(c *Config) { c.Range = timerange.Relative(30 * 24 * time.Hour) }) // past 7 days' retention
	if d.m.view.rangeErr == nil {
		t.Fatal("no range error to start from")
	}
	d.send(press("t"))
	if v := d.view(); !strings.Contains(v, "Time range") || !strings.Contains(v, "retention") {
		t.Fatalf("the picker or the error isn't drawn:\n%s", v)
	}
	loads := fk.Calls("Load")
	for range len("30d") { // it opens on the window shown, typed
		d.send(backspace)
	}
	d.typeText("1h")
	d.send(press("enter"))
	d.settleAll()
	if d.m.view.rangeErr != nil || fk.Calls("Load") != loads+1 {
		t.Errorf("picking 1h left error %v and made %d calls, want a fetch (B4)", d.m.view.rangeErr, fk.Calls("Load")-loads)
	}
}

func TestPickerOpensOnTheRangeShownNotTheOneBefore(t *testing.T) {
	fk := hourFake()
	from, to := testNow.Add(-2*time.Hour), testNow.Add(-time.Hour)
	d := openConfig(t, fk, func(c *Config) { c.Range = timerange.Fixed(from, to) })
	fk.Block = make(chan struct{})
	defer close(fk.Block)
	pick(d, 5*time.Minute) // a window; its load hasn't answered
	d.send(press("t"))
	if got := d.m.view.picker.fields[3]; got != "12:00:00" {
		t.Errorf("end time %q, want now (12:00:00), not the fixed range's end (B4)", got)
	}
}

func TestPickerOpensAWindowOffTheGridAsTyped(t *testing.T) {
	d := openConfig(t, hourFake(), func(c *Config) { c.Range = timerange.Relative(90 * time.Minute) })
	d.send(press("t"))
	d.send(press("enter"))
	d.settleAll()
	if d.m.rng.IsFixed() || d.m.rng.Span != 90*time.Minute {
		t.Errorf("Enter on opening changed 90m to %v, want it kept (B4)", d.m.rng)
	}
}

func TestArrowsTakeOverFromATypedWindow(t *testing.T) {
	d := openConfig(t, hourFake(), func(c *Config) { c.Range = timerange.Relative(90 * time.Minute) })
	d.send(press("t"))    // on the custom row, 90m typed
	d.send(press("up"))   // back to the grid, at 5m
	d.send(press("down")) // to the hours row, 1h
	d.send(press("enter"))
	d.settleAll()
	if d.m.rng.Span != time.Hour {
		t.Errorf("range %v after an arrow and Enter, want the 1h cell, not the typed 90m (B4)", d.m.rng)
	}
}

func TestAbsoluteFromAWindowAtTheRetentionLimitApplies(t *testing.T) {
	var ticks atomic.Int64 // the clock moves on a second each time it's read
	now := func() time.Time { return testNow.Add(time.Duration(ticks.Add(1)) * time.Second) }
	fk := hourFake()
	d := openConfig(t, fk, func(c *Config) { c.Range, c.Now = timerange.Relative(week7), now })
	loads := fk.Calls("Load")
	d.send(press("t"))
	d.send(press("tab"))
	d.send(press("enter"))
	d.settleAll()
	if p := d.m.view.picker; p != nil {
		t.Fatalf("the 1w window's own instants were refused: %q (B4, FB6)", p.err)
	}
	if fk.Calls("Load") != loads+1 {
		t.Errorf("applying made %d load calls, want 1", fk.Calls("Load")-loads)
	}
}

func TestAbsoluteFromAWindowPast600DaysApplies(t *testing.T) {
	long := viewInst()
	long.Retention = 731 * 24 * time.Hour
	fk := fakeWith(long)
	d := open(t, fk)
	fk.Block = make(chan struct{})
	defer close(fk.Block)
	d.send(press("t"))
	d.typeText("100w")
	d.send(press("enter")) // its load hasn't answered: the fields come from the window
	d.send(press("t"))
	d.send(press("tab"))
	if p := d.m.view.picker; p.err != "" {
		t.Errorf("the picker refuses what it filled in: %q (FB10)", p.err)
	}
}

func TestAbsoluteFromAWindowPastTheRetentionApplies(t *testing.T) {
	long := viewInst()
	long.Retention = 731 * 24 * time.Hour
	d := openConfig(t, fakeWith(long), func(c *Config) { c.Range = timerange.Relative(105 * week7) }) // refused: past retention
	d.send(press("t"))
	d.send(press("tab"))
	if p := d.m.view.picker; p.err != "" {
		t.Errorf("the picker refuses what it filled in: %q (FB10)", p.err)
	}
}
