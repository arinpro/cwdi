package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

// tickDue sends the auto-refresh tick of the view's current chain, as
// tea.Tick would once its interval passed, and lets the fetch settle.
func tickDue(d *driver) {
	d.send(refreshTickMsg{gen: d.m.view.gen})
	d.settleAll()
}

func TestAutoKeyTurnsRefreshOnAtOneMinute(t *testing.T) {
	f := hourFake()
	d := open(t, f)
	d.send(press("a"))
	if d.m.refresh != time.Minute || !d.m.view.nextAt.Equal(testNow.Add(time.Minute)) {
		t.Errorf("after a: interval %v, next at %v; want 1m, due a minute from now", d.m.refresh, d.m.view.nextAt)
	}
	if d.m.flash.text != "auto refresh every 1m" {
		t.Errorf("after a: confirmation %q, want auto refresh every 1m", d.m.flash.text)
	}
	loads := f.Calls("Load")
	tickDue(d)
	if n := f.Calls("Load") - loads; n != 1 {
		t.Errorf("the tick a minute later made %d load calls, want 1", n)
	}
}

func TestAutoOnDoesNotFetchAtOnce(t *testing.T) {
	f := hourFake()
	d := open(t, f)
	loads := f.Calls("Load")
	d.send(press("a"))
	d.settleAll()
	if n := f.Calls("Load") - loads; n != 0 {
		t.Errorf("turning auto refresh on made %d load calls, want none until the interval passes (r refreshes now)", n)
	}
}

func TestAutoKeyUsesTheRefreshFlagsInterval(t *testing.T) {
	d := openConfig(t, hourFake(), func(c *Config) { c.Refresh = 45 * time.Second })
	if d.m.refresh != 45*time.Second {
		t.Fatalf("--refresh 45s starts with interval %v, want 45s", d.m.refresh)
	}
	d.send(press("a"))
	if d.m.refresh != 0 || d.m.flash.text != "auto refresh off" {
		t.Errorf("a with --refresh on: interval %v, confirmation %q; want off, and auto refresh off", d.m.refresh, d.m.flash.text)
	}
	d.send(press("a"))
	if d.m.refresh != 45*time.Second || !d.m.view.nextAt.Equal(testNow.Add(45*time.Second)) {
		t.Errorf("a again: interval %v, next at %v; want --refresh's 45s", d.m.refresh, d.m.view.nextAt)
	}
	if d.m.flash.text != "auto refresh every 45s" {
		t.Errorf("a again: confirmation %q, want auto refresh every 45s", d.m.flash.text)
	}
}

func TestAutoOffVoidsThePendingTick(t *testing.T) {
	f := hourFake()
	d := openConfig(t, f, func(c *Config) { c.Refresh = time.Minute })
	due := d.m.view.gen // its tick is scheduled
	d.send(press("a"))
	loads := f.Calls("Load")
	d.send(refreshTickMsg{gen: due})
	d.settleAll()
	if n := f.Calls("Load") - loads; n != 0 {
		t.Errorf("the tick scheduled before a turned it off made %d load calls, want none", n)
	}
	if !d.m.view.nextAt.IsZero() {
		t.Errorf("next refresh at %v after turning it off, want none", d.m.view.nextAt)
	}
}

// AC15's idle bound holds with the key: on and off again, a view left
// for 10 minutes makes no call.
func TestAutoOffMakesNoCalls(t *testing.T) {
	f := hourFake()
	d := open(t, f)
	d.send(press("a"))
	before := f.Calls("Load") + f.Calls("Top")
	d.send(press("a"))
	d.settleAll()
	d.clockAt(10 * time.Minute)
	d.send(clockMsg{})
	tickDue(d) // even a tick of the current chain, should one arrive
	if n := f.Calls("Load") + f.Calls("Top") - before; n != 0 {
		t.Errorf("10 minutes with auto refresh off made %d calls, want 0 (AC15)", n)
	}
}

func TestAutoOnAFixedRangeWaitsForAWindow(t *testing.T) {
	f := hourFake()
	d := open(t, f)
	d.send(press("t"))
	fillAbsolute(d, "2026/12/19", "09:00:00", "2026/12/19", "10:00:00")
	d.send(press("enter"))
	d.settleAll()
	d.send(press("a"))
	if d.m.refresh != time.Minute || !strings.Contains(d.m.flash.text, "paused for a fixed range") {
		t.Errorf("a on a fixed range: interval %v, flash %q; want on, and paused for a fixed range", d.m.refresh, d.m.flash.text)
	}
	loads := f.Calls("Load")
	tickDue(d)
	if n := f.Calls("Load") - loads; n != 0 {
		t.Errorf("a tick on a fixed range made %d load calls, want auto refresh paused (B7)", n)
	}
	d.send(press("t"))
	d.send(press("tab"))
	d.send(press("enter")) // a window again
	d.settleAll()
	if d.m.view.nextAt.IsZero() {
		t.Error("back on a window, no refresh is due: want auto refresh resumed")
	}
	loads = f.Calls("Load")
	tickDue(d)
	if n := f.Calls("Load") - loads; n != 1 {
		t.Errorf("a tick back on a window made %d load calls, want 1", n)
	}
}

func TestAutoCarriesToTheNextInstance(t *testing.T) {
	second := viewInst()
	second.ID = "db-2"
	f := fakeWith(viewInst())
	f.Pages = [][]aws.Instance{{viewInst(), second}}
	d := open(t, f)
	d.send(press("a"))
	d.send(press("esc"))
	d.settleAll()
	d.send(press("down"))
	d.send(press("enter"))
	d.settleAll()
	if d.m.view.inst.ID != "db-2" {
		t.Fatalf("opened %q, want db-2", d.m.view.inst.ID)
	}
	if d.m.view.nextAt.IsZero() {
		t.Error("the next instance has no refresh due: want auto refresh kept for the session")
	}
	loads := f.Calls("Load")
	tickDue(d)
	if n := f.Calls("Load") - loads; n != 1 {
		t.Errorf("a tick on the next instance made %d load calls, want 1", n)
	}
}

func TestFreshnessCountsDownWhileAutoIsOn(t *testing.T) {
	d := open(t, hourFake())
	d.resize(165, 40)
	d.send(press("a"))
	d.clockAt(12 * time.Second)
	d.send(clockMsg{})
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "● 12s ago · next in 48s") {
		t.Errorf("auto refresh on: key bar %q, want 12s ago · next in 48s", bar)
	}
	d.send(press("a"))
	d.send(clockMsg{})
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "next in") {
		t.Errorf("auto refresh off: key bar %q, want no next refresh", bar)
	}
}

// r and a share one item, as s/S and w/W do, so a reads as the refresh
// it is: r/a refresh/auto wherever a works, r refresh elsewhere. The
// item is the same on and off; the countdown beside it says which.
func TestRefreshItemPairsRAndA(t *testing.T) {
	d := drive(t, hourFake())
	d.settle()
	if l := plain(lastLine(d.view())); d.m.keys.Auto.Enabled() || !strings.Contains(l, "r refresh") || strings.Contains(l, "r/a") {
		t.Errorf("list key bar %q, a enabled %v; want r refresh alone: auto refresh is the instance view's", l, d.m.keys.Auto.Enabled())
	}
	d.send(press("enter"))
	d.settleAll()
	d.key("down") // to the rows, from the Top SQL tab (T29)
	d.resize(160, 45)
	for _, state := range []string{"off", "on"} {
		if state == "on" {
			d.send(press("a"))
		}
		if l := plain(lastLine(d.view())); !strings.Contains(l, "r/a refresh/auto") || strings.Contains(l, "a auto") {
			t.Errorf("key bar %q with auto refresh %s, want one r/a refresh/auto item", l, state)
		}
	}
	var group string
	for _, g := range d.m.helpGroups() {
		for _, k := range g.keys {
			if k.Help().Key == "r/a" {
				group = g.name
			}
		}
	}
	if group != "Time" {
		t.Errorf("? lists r/a under %q, want Time", group)
	}
	dd := openDetail(t, fakeDetail(), func(*Config) {})
	if dd.m.keys.Auto.Enabled() || strings.Contains(plain(lastLine(dd.view())), "r/a") {
		t.Error("a works on the SQL detail, which doesn't refresh on its own")
	}
	// Where the detail's text failed, r retries it: r refresh, not the
	// view's pair, though the view was shown first.
	f := fakeDetail()
	f.Errs = map[string]error{"SQLText": errors.New("boom"), "ExampleSQL": errors.New("boom")}
	dd = openDetail(t, f, func(*Config) {})
	dd.resize(160, 40)
	if l := plain(lastLine(dd.view())); !strings.Contains(l, "r refresh") || strings.Contains(l, "r/a") {
		t.Errorf("detail without its text: key bar %q, want r refresh alone", l)
	}
	off := viewInst()
	off.PIEnabled = false
	if dd := open(t, fakeWith(off)); dd.m.keys.Auto.Enabled() {
		t.Error("a works on a view with Performance Insights off, which has nothing to refresh")
	}
}

// On and off again during a fixed range leaves nothing to resume when a
// window is picked.
func TestAutoOffDuringAFixedRangeStaysOffOnAWindow(t *testing.T) {
	f := hourFake()
	d := open(t, f)
	d.send(press("t"))
	fillAbsolute(d, "2026/12/19", "09:00:00", "2026/12/19", "10:00:00")
	d.send(press("enter"))
	d.settleAll()
	d.send(press("a"))
	d.send(press("a"))
	d.send(press("t"))
	d.send(press("tab"))
	d.send(press("enter"))
	d.settleAll()
	if d.m.rng.IsFixed() {
		t.Fatal("still on the fixed range: want a window picked")
	}
	if !d.m.view.nextAt.IsZero() {
		t.Errorf("next refresh at %v on a window after turning it off, want none", d.m.view.nextAt)
	}
	loads := f.Calls("Load")
	tickDue(d)
	if n := f.Calls("Load") - loads; n != 0 {
		t.Errorf("a tick made %d load calls with auto refresh off, want none", n)
	}
}

// In the filter, a is text, as z is.
func TestAIsTextInTheFilter(t *testing.T) {
	d := open(t, hourFake())
	d.send(press("/"))
	d.typeText("a")
	if d.m.view.filter != "a" || d.m.refresh != 0 {
		t.Errorf("filter %q, interval %v after typing a, want a as text and auto refresh off", d.m.view.filter, d.m.refresh)
	}
}

// Off and on again within an interval leaves one chain of ticks: the one
// from before doesn't refresh too, which would double the calls.
func TestAutoOffAndOnKeepsOneChainOfTicks(t *testing.T) {
	f := hourFake()
	d := openConfig(t, f, func(c *Config) { c.Refresh = time.Minute })
	old := d.m.view.gen
	d.send(press("a"))
	d.send(press("a"))
	loads := f.Calls("Load")
	d.send(refreshTickMsg{gen: old})
	d.settleAll()
	if n := f.Calls("Load") - loads; n != 0 {
		t.Errorf("the old chain's tick made %d load calls, want none", n)
	}
	tickDue(d)
	if n := f.Calls("Load") - loads; n != 1 {
		t.Errorf("the new chain's tick made %d load calls, want 1", n)
	}
}

// Where the bar is tight, the item narrows to r refresh before r is
// dropped: a stays in ?, and r, the more used, stays on the bar.
func TestTightBarKeepsRBeforeA(t *testing.T) {
	// No chart keys, and no age on the right yet: room for r alone.
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{inst("a", "mysql")}}})
	d.settle()
	d.send(press("enter"))
	d.send(press("down")) // to the rows, from the Top SQL tab (T29)
	d.resize(100, 40)
	if l := plain(lastLine(d.view())); !strings.Contains(l, "r refresh") || strings.Contains(l, "r/a") {
		t.Errorf("100-column key bar %q, want r refresh without a", l)
	}
	if !d.m.keys.Auto.Enabled() {
		t.Error("a doesn't work at 100 columns: narrowing only hides its label")
	}
	// Narrower still, r goes too, before esc.
	d.resize(90, 40)
	if l := plain(lastLine(d.view())); strings.Contains(l, "refresh") || !strings.Contains(l, "esc back") {
		t.Errorf("90-column key bar %q, want r dropped and esc kept", l)
	}
}

// z goes before the pair narrows.
func TestNarrowBarDropsZBeforeNarrowingRA(t *testing.T) {
	d := openChart(t)
	d.resize(141, 40)
	if l := plain(lastLine(d.view())); strings.Contains(l, "z local/UTC") || !strings.Contains(l, "r/a refresh/auto") {
		t.Errorf("141-column key bar %q, want z dropped and r/a kept", l)
	}
}
