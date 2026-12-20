package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/arinpro/cwdi/internal/timerange"
)

const day = 24 * time.Hour

// retentionMsg is B6's message for 7-day retention.
const retentionMsg = "range starts before this instance's retention (7 days)"

// clock is a settable clock for tests whose time moves on.
type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

func TestFixedRangeHeaderSaysFixed(t *testing.T) {
	f := fakeWith(viewInst())
	from, to := testNow.Add(-2*time.Hour), testNow.Add(-time.Hour)
	d := openConfig(t, f, func(c *Config) {
		c.Range = timerange.Fixed(from, to)
		c.Location = time.FixedZone("plus4", 4*3600)
	})
	v := d.view()
	for _, want := range []string{"fixed range", "range 2026/12/19 14:00:00 – 2026/12/19 15:00:00 local"} {
		if !strings.Contains(v, want) {
			t.Errorf("view lacks %q:\n%s", want, v)
		}
	}
	if strings.Contains(line(v, "cwdi"), "window") {
		t.Errorf("header names a window for a fixed range: %q", line(v, "cwdi"))
	}
	q := f.LastLoadQuery()
	if !q.Start.Equal(from) || !q.End.Equal(to) || q.Period != time.Minute {
		t.Errorf("load query %+v, want the fixed hour at 1m", q)
	}
}

func TestFixedRangeHeaderInUTC(t *testing.T) {
	f := fakeWith(viewInst())
	d := openConfig(t, f, func(c *Config) { c.Range = timerange.Fixed(testNow.Add(-2*time.Hour), testNow.Add(-time.Hour)) })
	if want := "range 2026/12/19 10:00:00 – 2026/12/19 11:00:00 UTC"; !strings.Contains(d.view(), want) {
		t.Errorf("view lacks %q:\n%s", want, d.view())
	}
}

func TestFixedRangeFitsAt80x24(t *testing.T) {
	f := fakeWith(viewInst())
	d := openConfig(t, f, func(c *Config) { c.Range = timerange.Fixed(testNow.Add(-2*time.Hour), testNow.Add(-time.Hour)) })
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	v := d.view()
	for _, want := range []string{"fixed range", "2026/12/19 11:00:00 UTC"} {
		if !strings.Contains(v, want) {
			t.Errorf("80×24 view lacks %q:\n%s", want, v)
		}
	}
	assertFits(t, v, 80, 24)
}

func TestFixedRangeBeforeRetentionShowsMessageWithNoCalls(t *testing.T) {
	f := fakeWith(viewInst())
	d := openConfig(t, f, func(c *Config) { c.Range = timerange.Fixed(testNow.Add(-8*day), testNow.Add(-7*day)) })
	if !strings.Contains(d.view(), retentionMsg) {
		t.Errorf("view lacks B6's message:\n%s", d.view())
	}
	if l, s := f.Calls("Load"), f.Calls("TopSQL"); l != 0 || s != 0 {
		t.Errorf("Load %d, TopSQL %d calls; want none (B6)", l, s)
	}
}

func TestFixedRangeAgedPastRetentionRShowsMessageNoCall(t *testing.T) {
	f := fakeWith(viewInst())
	c := &clock{now: testNow}
	d := openConfig(t, f, func(cfg *Config) {
		cfg.Now = c.Now
		cfg.Range = timerange.Fixed(testNow.Add(-6*day), testNow.Add(-5*day))
	})
	if l := f.Calls("Load"); l != 1 {
		t.Fatalf("Calls(Load) = %d at open, want 1", l)
	}
	c.now = testNow.Add(2 * day) // the range's start is now 8 days back
	d.send(press("r"))
	d.settleAll()
	if l, s := f.Calls("Load"), f.Calls("TopSQL"); l != 1 || s != 1 {
		t.Errorf("r on an aged range made Load %d, TopSQL %d calls in all; want 1 each (B7)", l, s)
	}
	if !strings.Contains(d.view(), retentionMsg) {
		t.Errorf("view lacks B6's message:\n%s", d.view())
	}
	if q := f.LastLoadQuery(); !q.Start.Equal(testNow.Add(-6 * day)) {
		t.Errorf("load start %v: a fixed range must never be clamped", q.Start)
	}
}

func TestRefreshPausedOnFixedRangeResumesOnT(t *testing.T) {
	f := fakeWith(viewInst())
	d := openConfig(t, f, func(c *Config) {
		c.Refresh = 10 * time.Millisecond
		c.Range = timerange.Fixed(testNow.Add(-2*time.Hour), testNow.Add(-time.Hour))
	})
	d.quiet() // fails on any tick
	if l := f.Calls("Load"); l != 1 {
		t.Fatalf("Calls(Load) = %d with a fixed range, want 1: no ticks (B7, B14)", l)
	}
	d.send(press("t"))
	waitFor(t, func() bool {
		select {
		case msg := <-d.msgs:
			d.send(msg)
		default:
		}
		return f.Calls("Load") >= 4
	})
	if d.m.rng.IsFixed() {
		t.Error("t left the range fixed")
	}
}

func TestRRefetchesAFixedRange(t *testing.T) {
	f := fakeWith(viewInst())
	from, to := testNow.Add(-2*time.Hour), testNow.Add(-time.Hour)
	d := openConfig(t, f, func(c *Config) { c.Range = timerange.Fixed(from, to) })
	d.send(press("r"))
	d.settleAll()
	if q := f.LastLoadQuery(); f.Calls("Load") != 2 || !q.Start.Equal(from) || !q.End.Equal(to) {
		t.Errorf("r made %d Load calls, last %+v; want 2, the same range", f.Calls("Load"), q)
	}
}

func TestRelativeWindowUsesInstanceRetention(t *testing.T) {
	month := viewInst()
	month.Retention = 31 * day
	f := fakeWith(month)
	openConfig(t, f, func(c *Config) { c.Range = timerange.Relative(30 * day) })
	if q := f.LastLoadQuery(); f.Calls("Load") != 1 || q.End.Sub(q.Start) != 30*day || q.Period != time.Hour {
		t.Errorf("31-day retention: %d Load calls, last %+v; want 1, the last 30 days at 1h", f.Calls("Load"), q)
	}

	week := viewInst()
	week.Retention = 7 * day
	f = fakeWith(week)
	d := openConfig(t, f, func(c *Config) { c.Range = timerange.Relative(30 * day) })
	if f.Calls("Load") != 0 || !strings.Contains(d.view(), retentionMsg) {
		t.Errorf("7-day retention: %d Load calls, view:\n%s\nwant none and B6's message", f.Calls("Load"), d.view())
	}
}

func TestRetentionUnknownIsSevenDays(t *testing.T) {
	f := fakeWith(viewInst()) // Retention zero: what a fake or old listing gives
	openConfig(t, f, func(c *Config) { c.Range = timerange.Relative(7 * day) })
	if q := f.LastLoadQuery(); !q.Start.Equal(testNow.Add(-7*day + time.Hour)) {
		t.Errorf("load start %v, want one period inside 7 days (FB4)", q.Start)
	}
}

func TestBoundsFollowPeriodRule(t *testing.T) {
	f := fakeWith(viewInst())
	openConfig(t, f, func(c *Config) { c.Range = timerange.Relative(2 * day) })
	if q := f.LastLoadQuery(); q.Period != 5*time.Minute || !q.Start.Equal(testNow.Add(-2*day)) || !q.End.Equal(testNow) {
		t.Errorf("load query %+v, want the last 2 days at 5m (B5)", q)
	}
}

func TestEnterOnAgedFixedRangeShowsMessageNoCall(t *testing.T) {
	f := fakeDetail()
	from, to := testNow.Add(-6*day), testNow.Add(-5*day)
	f.TopSQLResult.Start, f.TopSQLResult.End = from, to
	c := &clock{now: testNow}
	d := openConfig(t, f, func(cfg *Config) {
		cfg.Now = c.Now
		cfg.Range = timerange.Fixed(from, to)
	})
	c.now = testNow.Add(2 * day)
	d.send(press("enter"))
	d.settleAll()
	if e := f.Calls("ExampleSQL"); e != 0 {
		t.Errorf("%d ExampleSQL calls, want none (B7)", e)
	}
	if !strings.Contains(d.view(), retentionMsg) {
		t.Errorf("detail lacks B6's message:\n%s", d.view())
	}
}

func TestEnterOnAgedRelativeWindowClampsTheStart(t *testing.T) {
	f := fakeDetail()
	f.TopSQLResult.Start, f.TopSQLResult.End = testNow.Add(-7*day+time.Hour), testNow
	c := &clock{now: testNow}
	d := openConfig(t, f, func(cfg *Config) {
		cfg.Now = c.Now
		cfg.Range = timerange.Relative(7 * day)
	})
	c.now = testNow.Add(2 * time.Hour) // the rows' start has aged past retention
	d.send(press("enter"))
	d.settleAll()
	q := f.LastExampleQuery()
	if want := c.now.Add(-7*day + time.Hour); f.Calls("ExampleSQL") != 1 || !q.Start.Equal(want) || !q.End.Equal(testNow) {
		t.Errorf("ExampleSQL %d calls, last %+v; want 1 from %v to the rows' end", f.Calls("ExampleSQL"), q, want)
	}
	if q.Period != time.Hour {
		t.Errorf("ExampleSQL period %v, want the window's 1h", q.Period)
	}
}
