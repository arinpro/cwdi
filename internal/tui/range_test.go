package tui

import (
	"strings"
	"testing"
	"time"
	_ "time/tzdata" // zone data for the daylight-saving case, in the test binary only

	tea "charm.land/bubbletea/v2"

	"github.com/arinpro/cwdi/internal/aws"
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
	for _, want := range []string{"fixed range", "range 2026/12/19 14:00:00 +04:00 – 2026/12/19 15:00:00 +04:00 local"} {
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
	d := openConfig(t, f, func(c *Config) {
		c.Range, c.UTC = timerange.Fixed(testNow.Add(-2*time.Hour), testNow.Add(-time.Hour)), true
	})
	if want := "range 2026/12/19 10:00:00 – 2026/12/19 11:00:00 UTC"; !strings.Contains(d.view(), want) {
		t.Errorf("view lacks %q:\n%s", want, d.view())
	}
}

func TestFixedRangeFitsAt80x24(t *testing.T) {
	f := fakeWith(viewInst())
	d := openConfig(t, f, func(c *Config) {
		c.Range = timerange.Fixed(testNow.Add(-2*time.Hour), testNow.Add(-time.Hour))
		c.Location = time.FixedZone("minus9", -9*3600) // local: the widest form, with offsets
	})
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	v := d.view()
	for _, want := range []string{"fixed range", "2026/12/19 02:00:00 -09:00 local"} {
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

func TestRefreshPausedOnFixedRangeResumesOnAWindow(t *testing.T) {
	f := fakeWith(viewInst())
	d := openConfig(t, f, func(c *Config) {
		c.Refresh = 10 * time.Millisecond
		c.Range = timerange.Fixed(testNow.Add(-2*time.Hour), testNow.Add(-time.Hour))
	})
	d.quiet() // fails on any tick
	if l := f.Calls("Load"); l != 1 {
		t.Fatalf("Calls(Load) = %d with a fixed range, want 1: no ticks (B7, B14)", l)
	}
	pick(d, 30*time.Minute)
	waitFor(t, func() bool {
		select {
		case msg := <-d.msgs:
			d.send(msg)
		default:
		}
		return f.Calls("Load") >= 4
	})
	if d.m.rng.IsFixed() {
		t.Error("picking a window left the range fixed")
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
	if q := f.LastLoadQuery(); f.Calls("Load") != 1 || q.End.Sub(q.Start) != 30*day || q.Period != day {
		t.Errorf("31-day retention: %d Load calls, last %+v; want 1, the last 30 days at 1d", f.Calls("Load"), q)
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

func TestFixedRangeHeaderShowsTheOffsetOfARepeatedTime(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	// 01:30 happened twice on 2026-11-01; ParseTime takes the first, at
	// -04:00 (FB7). 01:45 at -05:00 is the second hour's.
	from, err := timerange.ParseTime("2026/11/01 01:30:00", ny)
	if err != nil {
		t.Fatal(err)
	}
	to := time.Date(2026, 11, 1, 6, 45, 0, 0, time.UTC)
	f := fakeWith(viewInst())
	d := openConfig(t, f, func(c *Config) {
		c.Now = func() time.Time { return to.Add(time.Hour) }
		c.Range = timerange.Fixed(from, to)
		c.Location = ny
	})
	if want := "range 2026/11/01 01:30:00 -04:00 – 2026/11/01 01:45:00 -05:00 local"; !strings.Contains(d.view(), want) {
		t.Errorf("view lacks %q:\n%s", want, d.view())
	}
}

func TestDetailUsesTheInstancesRetention(t *testing.T) {
	month := viewInst()
	month.Retention = 31 * day
	f := fakeDetail()
	f.Pages = [][]aws.Instance{{month}}
	f.TopSQLResult.Start, f.TopSQLResult.End = testNow.Add(-30*day), testNow
	c := &clock{now: testNow}
	d := openConfig(t, f, func(cfg *Config) {
		cfg.Now = c.Now
		cfg.Range = timerange.Relative(30 * day)
	})
	c.now = testNow.Add(2 * day) // the rows' start has aged past 31 days
	d.send(press("enter"))
	d.settleAll()
	if want, q := c.now.Add(-31*day+day), f.LastExampleQuery(); !q.Start.Equal(want) {
		t.Errorf("ExampleSQL start %v, want %v: one period inside the instance's 31 days", q.Start, want)
	}
}

func TestDetailRetryClampsAgainAtTheTimeOfTheCall(t *testing.T) {
	f := fakeDetail()
	f.TopSQLResult.Start, f.TopSQLResult.End = testNow.Add(-7*day+time.Hour), testNow
	c := &clock{now: testNow}
	d := openConfig(t, f, func(cfg *Config) {
		cfg.Now = c.Now
		cfg.Range = timerange.Relative(7 * day)
	})
	f.Errs = map[string]error{"ExampleSQL": &aws.Error{Kind: aws.KindThrottled, Op: "pi:DescribeDimensionKeys"}}
	d.send(press("enter"))
	d.settleAll()
	f.Errs = nil
	c.now = testNow.Add(10 * time.Minute)
	d.send(press("r"))
	d.settleAll()
	if want, q := c.now.Add(-7*day+time.Hour), f.LastExampleQuery(); f.Calls("ExampleSQL") != 2 || !q.Start.Equal(want) {
		t.Errorf("%d ExampleSQL calls, last start %v; want 2, the retry from %v", f.Calls("ExampleSQL"), q.Start, want)
	}
}
