package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

var (
	deniedEvents    = &aws.Error{Kind: aws.KindDenied, Op: "rds:DescribeEvents", Action: "rds:DescribeEvents"}
	throttledEvents = &aws.Error{Kind: aws.KindThrottled, Op: "rds:DescribeEvents"}
)

// someEvents are two events in the chart's window, oldest first: the
// instance's backup and its cluster's failover.
func someEvents() aws.Events {
	return aws.Events{List: []aws.Event{
		{Time: testNow.Add(-150 * time.Second), Categories: []string{"backup"}, Message: "Backing up DB instance"},
		{Time: testNow.Add(-90 * time.Second), FromCluster: true, Categories: []string{"failover"}, Message: "Completed failover to DB instance: db-1"},
	}}
}

// openEvents opens the instance at w×h with Telemetry's Events on
// screen, f's events set by set.
func openEvents(t *testing.T, w, h int, set func(*awstest.Fake)) (*driver, *awstest.Fake) {
	t.Helper()
	f := telemetryFake()
	f.EventsResult = someEvents()
	set(f)
	d := open(t, f)
	d.resize(w, h)
	d.key("9")
	return d, f
}

// eventsBox is the view from the Events tab's title down, plain.
func eventsBox(t *testing.T, d *driver) string {
	t.Helper()
	v := plain(d.view())
	_, box, ok := strings.Cut(v, "Events")
	if !ok {
		t.Fatalf("no Events tab on screen:\n%s", v)
	}
	return box
}

func TestEventsQueryCoversTheChartAndTheCluster(t *testing.T) {
	for _, cluster := range []string{"", "aurora-1"} {
		f := telemetryFake()
		i := viewInst()
		i.Cluster = cluster
		f.Pages = [][]aws.Instance{{i}}
		d := open(t, f)
		d.key("m")
		q := f.LastEventsQuery()
		if q.InstanceID != "db-1" || q.Cluster != cluster || !q.Start.Equal(d.m.view.asked.Start) || !q.End.Equal(d.m.view.asked.End) || !q.Now.Equal(testNow) {
			t.Errorf("Events query %+v, want db-1, cluster %q, over the chart's range %+v, now %v (T10, T13)", q, cluster, d.m.view.asked, testNow)
		}
	}
}

func TestEventsListOldestFirstWithTimeCategoryAndNote(t *testing.T) {
	d, _ := openEvents(t, 120, 40, func(*awstest.Fake) {})
	box := eventsBox(t, d)
	if !strings.HasPrefix(box, " (2)") {
		t.Errorf("Events tab title %q, want its count, 2 (T1)", strings.SplitN(box, "\n", 2)[0])
	}
	backup := strings.Index(box, "12/19 11:57:30  backup")
	failover := strings.Index(box, "12/19 11:58:30  failover")
	if backup < 0 || failover < 0 || failover < backup {
		t.Fatalf("want the backup, then the cluster's failover, each with its time and category (T10):\n%s", box)
	}
	for _, note := range []string{"Backing up DB instance", "Completed failover to DB instance: db-1"} {
		if !strings.Contains(box, note) {
			t.Errorf("no note %q in the list (T10):\n%s", note, box)
		}
	}
}

func TestEventTimesInTheChartsZone(t *testing.T) {
	ist := time.FixedZone("IST", 5*3600+1800)
	f := telemetryFake()
	f.EventsResult = someEvents()
	d := openConfig(t, f, func(c *Config) { c.Location = ist })
	d.resize(120, 40)
	d.key("9")
	if box := eventsBox(t, d); !strings.Contains(box, "12/19 17:27:30  backup") {
		t.Errorf("want the backup at 17:27:30 IST, the chart's zone (T10):\n%s", box)
	}
}

func TestNoEventsInThisRange(t *testing.T) {
	d, _ := openEvents(t, 120, 40, func(f *awstest.Fake) { f.EventsResult = aws.Events{} })
	if box := eventsBox(t, d); !strings.Contains(box, noEventsNote) || !strings.HasPrefix(box, " (0)") {
		t.Errorf("an empty range, want Events (0) and %q (T12):\n%s", noEventsNote, box)
	}
}

func TestEventsDeniedSaysSoAndMetricsDraw(t *testing.T) {
	d, _ := openEvents(t, 120, 40, func(f *awstest.Fake) { f.Errs = map[string]error{"Events": deniedEvents} })
	if box := eventsBox(t, d); !strings.Contains(box, eventsDeniedNote) {
		t.Errorf("a denied DescribeEvents, want %q (T16):\n%s", eventsDeniedNote, box)
	}
	if s := specFor(t, d, "CPU Utilization"); s.Note != "" {
		t.Errorf("CPU Utilization says %q with events denied, want it drawn (T20)", s.Note)
	}
	d.key("8")
	if v := plain(d.view()); strings.Contains(v, eventsDeniedNote) {
		t.Errorf("the Metrics tab names the events' denial:\n%s", v)
	}
}

func TestEventsDeniedOnRefreshDropsTheList(t *testing.T) {
	d, f := openEvents(t, 120, 40, func(*awstest.Fake) {})
	f.Errs = map[string]error{"Events": deniedEvents}
	d.key("r")
	box := eventsBox(t, d)
	if !strings.Contains(box, eventsDeniedNote) || strings.Contains(box, "Backing up") || strings.Contains(box, "stale") {
		t.Errorf("a denied refresh, want %q in place of the last list, not it marked stale (T16):\n%s", eventsDeniedNote, box)
	}
	if strings.HasPrefix(box, " (") {
		t.Errorf("the Events tab still counts the dropped list: %q", strings.SplitN(box, "\n", 2)[0])
	}
	d.resize(224, 40) // room for every key, enter included
	bar := plain(lastLine(d.view()))
	if strings.Contains(bar, "▲") {
		t.Errorf("key bar %q marks the denied list as failed data kept on screen", bar)
	}
	if strings.Contains(bar, "go to event") {
		t.Errorf("key bar %q offers enter on a dropped list", bar)
	}
}

func TestClusterEventsDeniedListsTheInstances(t *testing.T) {
	d, _ := openEvents(t, 120, 40, func(f *awstest.Fake) {
		f.EventsResult = aws.Events{List: someEvents().List[:1], ClusterErr: deniedEvents}
	})
	box := eventsBox(t, d)
	if !strings.Contains(box, clusterDeniedNote) || !strings.Contains(box, "Backing up DB instance") {
		t.Errorf("the cluster's events denied, want the instance's listed and %q:\n%s", clusterDeniedNote, box)
	}
}

func TestEventsThrottledKeepsTheLastListStale(t *testing.T) {
	d, f := openEvents(t, 120, 40, func(*awstest.Fake) {})
	f.Errs = map[string]error{"Events": throttledEvents}
	d.key("r")
	box := eventsBox(t, d)
	if !strings.Contains(box, "Backing up DB instance") || !strings.Contains(box, "stale") || !strings.Contains(box, throttled) {
		t.Errorf("a throttled refresh, want the last list kept and marked stale (T20):\n%s", box)
	}
}

func TestEventsThrottledWithNothingKeptSaysSo(t *testing.T) {
	d, _ := openEvents(t, 120, 40, func(f *awstest.Fake) { f.Errs = map[string]error{"Events": throttledEvents} })
	if box := eventsBox(t, d); !strings.Contains(box, throttled) || strings.Contains(box, noEventsNote) {
		t.Errorf("a throttled first fetch, want %q, not an empty list (T20):\n%s", throttled, box)
	}
}

func TestEventsOlderThanRetention(t *testing.T) {
	for _, tc := range []struct {
		name   string
		events aws.Events
		listed bool
	}{
		{"wholly", aws.Events{TooOld: true}, false},
		{"partly", aws.Events{List: someEvents().List, Partial: true}, true},
	} {
		d, _ := openEvents(t, 120, 40, func(f *awstest.Fake) { f.EventsResult = tc.events })
		box := eventsBox(t, d)
		if !strings.Contains(box, retentionNote) {
			t.Errorf("%s older than 14 days, want %q (T22):\n%s", tc.name, retentionNote, box)
		}
		if strings.Contains(box, noEventsNote) {
			t.Errorf("%s older than 14 days says %q (T22)", tc.name, noEventsNote)
		}
		if got := strings.Contains(box, "Backing up"); got != tc.listed {
			t.Errorf("%s older than 14 days, listed = %v, want %v", tc.name, got, tc.listed)
		}
	}
}

func TestMoreThan1000Events(t *testing.T) {
	d, _ := openEvents(t, 120, 40, func(f *awstest.Fake) {
		f.EventsResult = aws.Events{List: someEvents().List, More: true}
	})
	if box := eventsBox(t, d); !strings.Contains(box, moreEventsNote) || !strings.HasPrefix(box, " (1,000+)") {
		t.Errorf("past the cap, want Events (1,000+) and %q (T24):\n%s", moreEventsNote, box)
	}
}

func TestEventNotesSanitised(t *testing.T) {
	hostile := "Reboot \x1b]52;c;ZXZpbA==\x07by\u202e admin\r\nnow"
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		d, _ := openEvents(t, size[0], size[1], func(f *awstest.Fake) {
			f.EventsResult = aws.Events{List: []aws.Event{
				{Time: testNow.Add(-time.Minute), Categories: []string{"noti\x1b[31mfication"}, Message: hostile},
			}}
		})
		v := d.view()
		if p := plain(v); !strings.Contains(p, "Reboot") || !strings.Contains(p, "fication") {
			t.Fatalf("%dx%d: the hostile event isn't drawn, so the test can't see it sanitised:\n%s", size[0], size[1], p)
		}
		for _, bad := range []string{"\x1b]52", "\u202e", "\x1b[31m", "\r"} {
			if strings.Contains(v, bad) {
				t.Errorf("%dx%d: the view carries %q from an event (T18)", size[0], size[1], bad)
			}
		}
		for i, l := range strings.Split(plain(v), "\n") {
			if w := len([]rune(l)); w > size[0] {
				t.Errorf("%dx%d: line %d is %d cells, wider than the terminal: %q", size[0], size[1], i, w, l)
			}
		}
	}
}

func TestUpDownMoveBetweenEvents(t *testing.T) {
	d, _ := openEvents(t, 120, 40, func(*awstest.Fake) {})
	for _, step := range []struct {
		key  string
		want int
	}{{"up", 0}, {"down", 1}, {"down", 1}, {"up", 0}} {
		d.key(step.key)
		if d.m.view.event != step.want {
			t.Fatalf("after %s, event %d selected, want %d (T1)", step.key, d.m.view.event, step.want)
		}
	}
	if w := d.m.view.widget; w != 0 {
		t.Errorf("↑↓ on Events moved the selected widget to %d", w)
	}
}

func TestEventsListScrollsToTheSelection(t *testing.T) {
	d, _ := openEvents(t, 80, 24, func(f *awstest.Fake) {
		var list []aws.Event
		for k := range 40 {
			list = append(list, aws.Event{Time: testNow.Add(time.Duration(k-40) * time.Second), Categories: []string{"notification"}, Message: "event " + string(rune('A'+k%26)) + "-" + time.Duration(k).String()})
		}
		f.EventsResult = aws.Events{List: list}
	})
	for range 39 {
		d.key("down")
	}
	if box := eventsBox(t, d); !strings.Contains(box, "event N-39ns") {
		t.Errorf("the last event selected, want it on screen:\n%s", box)
	}
}

func TestEnterOnEventMovesTheCursorToItsBar(t *testing.T) {
	d, f := openEvents(t, 120, 40, func(*awstest.Fake) {})
	before := calls(f)
	d.key("down") // the failover, 90 s before now
	d.key("enter")
	v := &d.m.view
	if !v.cursorOn {
		t.Fatal("enter on an event didn't show the chart's cursor (T11)")
	}
	g := d.m.chartGeometry()
	at := someEvents().List[1].Time
	if g.bar(v.cursorAt) != g.bar(at) || v.cursorAt.After(at) {
		t.Errorf("cursor at %v, want the bar holding %v (T11)", v.cursorAt, at)
	}
	if !v.onEvents || !telemetryOn(d) {
		t.Errorf("enter on an event left the Events tab")
	}
	wantCalls(t, "enter on an event", made(f, before), map[string]int{})
	// Every metric chart shows the same bar (T11, T5).
	axis := pointAxis(d.m.view.metrics.bounds)
	if s := specFor(t, d, "CPU Utilization"); s.Cursor != int(v.cursorAt.Sub(axis.Start)/axis.Period) {
		t.Errorf("CPU Utilization's cursor at point %d, want the event's bar at %v", s.Cursor, v.cursorAt)
	}
	// The chart's readout, above Telemetry's box: the list itself also
	// holds the event's time.
	if chart, _, _ := strings.Cut(plain(d.view()), "Metrics (19)"); !strings.Contains(chart, "11:58") {
		t.Errorf("the load legend doesn't read the event's minute (T11):\n%s", chart)
	}
}

func TestEnterOnEventOutsideTheChartLeavesTheCursor(t *testing.T) {
	d, _ := openEvents(t, 120, 40, func(f *awstest.Fake) {
		f.EventsResult = aws.Events{List: []aws.Event{{Time: testNow.Add(-3 * time.Hour), Message: "old"}}}
	})
	d.key("enter")
	if d.m.view.cursorOn {
		t.Errorf("enter on an event outside the chart's window showed the cursor at %v", d.m.view.cursorAt)
	}
}

func TestEscFromEventsHidesTheCursorThenGoesBack(t *testing.T) {
	d, _ := openEvents(t, 120, 40, func(*awstest.Fake) {})
	d.key("enter")
	d.key("esc")
	if d.m.view.cursorOn || !telemetryOn(d) {
		t.Fatalf("first esc, want the cursor hidden and Events kept (T1)")
	}
	d.key("esc")
	if telemetryOn(d) {
		t.Errorf("second esc, want Load analysis back (T1)")
	}
}

func TestKeyBarOffersEnterOnEvents(t *testing.T) {
	d, _ := openEvents(t, 224, 40, func(*awstest.Fake) {})
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "enter go to event") || !strings.Contains(bar, "tab") {
		t.Errorf("Events key bar %q, want enter go to event and tab", bar)
	}
	d.key("8")
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "go to event") {
		t.Errorf("Metrics key bar %q offers an event's enter", bar)
	}
}

func TestPIOffEventsStillList(t *testing.T) {
	d, f := openPIOff(t, func(*Config) {})
	f.EventsResult = someEvents()
	d.key("9")
	if n := f.Calls("Events"); n != 1 {
		t.Fatalf("%d Events calls with Performance Insights off, want 1 (T17)", n)
	}
	if box := eventsBox(t, d); !strings.Contains(box, "Backing up DB instance") {
		t.Errorf("PI off, want the events listed (T17):\n%s", box)
	}
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "go to event") {
		t.Errorf("PI off has no chart, but the key bar %q offers enter on an event", bar)
	}
	d.key("enter")
	if d.m.view.cursorOn {
		t.Errorf("enter with PI off showed a cursor on no chart")
	}
}

func TestNewerFetchDropsAnOlderEventsAnswer(t *testing.T) {
	f := telemetryFake()
	d := open(t, f)
	f.Block, f.BlockOnly = make(chan struct{}), map[string]bool{"Events": true}
	defer close(f.Block)
	d.send(press("m"))
	waitFor(t, func() bool { return f.Calls("Events") == 1 })
	d.send(press("r"))
	waitFor(t, func() bool { return f.Cancelled() >= 1 })
	d.quiet()
	if v := d.m.view; v.ev.id == noFetch || v.ev.err != nil {
		t.Errorf("the cancelled events fetch settled the tab: id %d err %v; want the new one in flight", v.ev.id, v.ev.err)
	}
}

func TestRangeChangeDropsTheOldRangesEvents(t *testing.T) {
	d, f := openEvents(t, 120, 40, func(*awstest.Fake) {})
	f.Block = make(chan struct{})
	defer close(f.Block)
	d.run(d.m.applyRange(d.m.rng))
	if d.m.view.ev.have {
		t.Errorf("after a range change, the old range's events are still listed (F12)")
	}
}

func TestFreshnessCountsEvents(t *testing.T) {
	d, f := openEvents(t, 120, 40, func(*awstest.Fake) {})
	f.Errs = map[string]error{"Events": throttledEvents}
	d.key("r")
	d.send(clockMsg{})
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "▲") {
		t.Errorf("key bar %q after events' refresh failed, want the failure marked (F1)", bar)
	}
}

// TestEventNotesNeverInErrorsOrNotices is T28's unit half for events:
// cwdi has no logger and writes no file, so the text it makes besides
// the list (notes, status lines, the notice, the key bar's failure)
// must never hold an event's note, whichever way the fetch ends.
func TestEventNotesNeverInErrorsOrNotices(t *testing.T) {
	const secret = "secret-host.internal user=admin"
	for _, err := range []error{nil, throttledEvents, deniedEvents} {
		d, f := openEvents(t, 120, 40, func(f *awstest.Fake) {
			f.EventsResult = aws.Events{List: []aws.Event{{Time: testNow.Add(-time.Minute), Message: secret}}, ClusterErr: deniedEvents}
		})
		f.Errs = map[string]error{"Events": err}
		d.key("r")
		d.key("enter")
		texts := []string{d.m.flash.text, d.m.notice, errorText(d.m.view.ev.err), d.m.freshness(false, ago), lastLine(plain(d.view()))}
		for _, l := range strings.Split(plain(d.view()), "\n") {
			if strings.Contains(l, "stale") || strings.Contains(l, "needs") || strings.Contains(l, "throttled") {
				texts = append(texts, l)
			}
		}
		for _, s := range texts {
			if strings.Contains(s, "secret-host") {
				t.Errorf("%q holds an event's note (T28)", s)
			}
		}
	}
}

func TestMReopensTheTabLeft(t *testing.T) {
	d, _ := openEvents(t, 120, 40, func(*awstest.Fake) {})
	d.key("m")
	d.key("m")
	if !telemetryOn(d) || !d.m.view.onEvents {
		t.Errorf("m back to Telemetry, want the Events tab it was left on")
	}
}

func TestNarrowEventsBarKeepsMOverTab(t *testing.T) {
	d, _ := openEvents(t, 224, 40, func(*awstest.Fake) {})
	for w := 224; w >= 80; w-- {
		d.resize(w, 40)
		bar := plain(lastLine(d.view()))
		if !strings.Contains(bar, "m load analysis") && strings.Contains(bar, "tab tabs") {
			t.Fatalf("at %d columns the Events bar %q dropped m, the way back, before tab", w, bar)
		}
	}
}

func TestRefreshKeepsTheSelectedEvent(t *testing.T) {
	d, f := openEvents(t, 120, 40, func(f *awstest.Fake) {
		f.EventsResult = aws.Events{List: append(someEvents().List, aws.Event{Time: testNow.Add(-30 * time.Second), Message: "third"})}
	})
	d.key("down") // the failover
	// The window moved on: the backup fell off its front.
	f.EventsResult = aws.Events{List: f.EventsResult.List[1:]}
	d.key("r")
	if got := d.m.shownEvents()[d.m.view.event].Message; got != someEvents().List[1].Message {
		t.Errorf("after a refresh the selection moved to %q, want the failover it was on", got)
	}
	// An event that fell off leaves the first selected.
	f.EventsResult = aws.Events{List: f.EventsResult.List[1:]}
	d.key("r")
	if got := d.m.shownEvents()[d.m.view.event].Message; got != "third" {
		t.Errorf("the selected event fell off, selection on %q, want the first, third", got)
	}
}

func TestRangeChangeSelectsTheFirstEvent(t *testing.T) {
	d, _ := openEvents(t, 120, 40, func(*awstest.Fake) {})
	d.key("down")
	d.run(d.m.applyRange(d.m.rng))
	d.settleAll()
	if d.m.view.event != 0 {
		t.Errorf("after a range change, event %d selected, want the first of the new range's", d.m.view.event)
	}
}

func TestRefreshKeepsTheSelectedEventAmongEqualTimes(t *testing.T) {
	// Pairs alike in all but one of what tells events apart.
	at := testNow.Add(-time.Minute)
	for name, pair := range map[string][]aws.Event{
		"note":   {{Time: at, Message: "Monitoring Interval changed"}, {Time: at, Message: "Performance Insights has been enabled"}},
		"source": {{Time: at, Message: "Backing up"}, {Time: at, FromCluster: true, Message: "Backing up"}},
		"time":   {{Time: at, Message: "Backing up"}, {Time: at.Add(time.Second), Message: "Backing up"}},
	} {
		d, _ := openEvents(t, 120, 40, func(f *awstest.Fake) { f.EventsResult = aws.Events{List: pair} })
		d.key("down")
		d.key("r")
		if d.m.view.event != 1 {
			t.Errorf("%s: after a refresh, event %d selected, want 1: the same event, not the first like it", name, d.m.view.event)
		}
	}
}
