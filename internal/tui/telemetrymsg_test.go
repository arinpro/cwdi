package tui

import (
	"math"
	"strings"
	"testing"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

// specFor is the drawn spec of the instance's widget titled title.
func specFor(t *testing.T, d *driver, title string) widgetSpec {
	t.Helper()
	for _, s := range d.m.widgetSpecs(d.m.widgets()) {
		if s.Title == title {
			return s
		}
	}
	t.Fatalf("no widget titled %q", title)
	return widgetSpec{}
}

// hasPoint reports whether any of s's series has a value to draw.
func hasPoint(s widgetSpec) bool {
	for _, se := range s.Series {
		for _, v := range se.Values {
			if !math.IsNaN(v) {
				return true
			}
		}
	}
	return false
}

// openTelemetryWith opens Telemetry on telemetryFake after set changes it.
func openTelemetryWith(t *testing.T, set func(*awstest.Fake)) (*driver, *awstest.Fake) {
	t.Helper()
	f := telemetryFake()
	set(f)
	d := open(t, f)
	d.resize(120, 40)
	d.key("m")
	return d, f
}

var (
	throttledPI = &aws.Error{Kind: aws.KindThrottled, Op: "pi:GetResourceMetrics"}
	throttledCW = &aws.Error{Kind: aws.KindThrottled, Op: "cloudwatch:GetMetricData"}
	deniedCW    = &aws.Error{Kind: aws.KindDenied, Op: "cloudwatch:GetMetricData", Action: "cloudwatch:GetMetricData"}
)

func TestNoDataInThisRange(t *testing.T) {
	d, _ := openTelemetry(t)
	if got := specFor(t, d, "Deadlocks").Note; got != noDataNote {
		t.Errorf("Deadlocks, with no points, says %q, want %q (T8)", got, noDataNote)
	}
	if got := specFor(t, d, "CPU Utilization").Note; got != "" {
		t.Errorf("CPU Utilization, with points, says %q, want no note", got)
	}
	if !strings.Contains(d.view(), noDataNote) {
		t.Errorf("view lacks %q:\n%s", noDataNote, d.view())
	}
}

func TestPerVolumeWidgetsSayListDenied(t *testing.T) {
	d, _ := openTelemetryWith(t, func(f *awstest.Fake) {
		f.CounterLists = map[string]aws.CounterList{"db-RES1": {ByTable: true, Denied: true}}
	})
	for _, title := range []string{"EBS IO read operations by volume", "EBS IO write operations by volume"} {
		if got := specFor(t, d, title).Note; got != "needs pi:ListAvailableResourceMetrics" {
			t.Errorf("%s says %q, want the list's permission (T9)", title, got)
		}
	}
	if got := specFor(t, d, "CPU Utilization").Note; got != "" {
		t.Errorf("CPU Utilization says %q, want it drawn: only the per-volume widgets need the list", got)
	}
}

func TestListThrottledNamesCause(t *testing.T) {
	d, _ := openTelemetryWith(t, func(f *awstest.Fake) {
		f.CounterLists = map[string]aws.CounterList{"db-RES1": {ByTable: true, Err: throttledPI}}
	})
	if got := specFor(t, d, "EBS IO read operations by volume").Note; got != throttled {
		t.Errorf("a per-volume widget says %q after a throttled list, want %q (T9, T20)", got, throttled)
	}
}

func TestCloudWatchDeniedReplacesItsSeriesOnly(t *testing.T) {
	d, _ := openTelemetryWith(t, func(f *awstest.Fake) {
		f.Errs = map[string]error{"Metrics": deniedCW}
	})
	if got := specFor(t, d, "Free Memory").Note; got != cwDeniedNote {
		t.Errorf("Free Memory says %q, want %q (T16)", got, cwDeniedNote)
	}
	if s := specFor(t, d, "CPU Utilization"); s.Note != "" || !hasPoint(s) {
		t.Errorf("CPU Utilization = note %q, points %v; want Performance Insights' series drawn", s.Note, hasPoint(s))
	}
	// A widget mixing the sources draws its other series, and the denied
	// one's legend says why.
	mixed := []aws.Widget{{Title: "mixed", Unit: aws.UnitPercent, Series: []aws.SeriesSpec{
		{Source: aws.SourcePI, Name: "os.cpuUtilization.user", Stat: "avg"},
		{Source: aws.SourceCloudWatch, Name: "FreeableMemory", Stat: "Average"},
	}}}
	s := d.m.widgetSpecs(mixed)[0]
	if s.Note != "" || !hasPoint(s) || s.Series[1].Note != cwDeniedNote {
		t.Errorf("mixed widget = note %q, points %v, CloudWatch series note %q; want its PI series drawn and %q on the other",
			s.Note, hasPoint(s), s.Series[1].Note, cwDeniedNote)
	}
}

func TestRejectedBatchSaysNotAvailable(t *testing.T) {
	d, _ := openTelemetryWith(t, func(f *awstest.Fake) {
		f.CountersResult.Rejected = []int{18} // Deadlocks
	})
	if got := specFor(t, d, "Deadlocks").Note; got != rejectedNote {
		t.Errorf("a rejected widget says %q, want %q (T21)", got, rejectedNote)
	}
	if s := specFor(t, d, "CPU Utilization"); s.Note != "" || !hasPoint(s) {
		t.Errorf("CPU Utilization = note %q; want the other batches drawn", s.Note)
	}
}

func TestOneSourceFailsOtherDraws(t *testing.T) {
	d, _ := openTelemetryWith(t, func(f *awstest.Fake) {
		f.Errs = map[string]error{"Counters": throttledPI}
	})
	if got := specFor(t, d, "CPU Utilization").Note; got != throttled {
		t.Errorf("CPU Utilization says %q with Performance Insights throttled, want %q (T20)", got, throttled)
	}
	if s := specFor(t, d, "Free Memory"); s.Note != "" || !hasPoint(s) {
		t.Errorf("Free Memory = note %q; want CloudWatch drawn while Performance Insights fails", s.Note)
	}
}

func TestThrottledSourceKeepsDataMarkedStale(t *testing.T) {
	for _, tc := range []struct {
		method, widget, name string
		err                  error
	}{
		{"Metrics", "Free Memory", "CloudWatch", throttledCW},
		{"Counters", "CPU Utilization", "Performance Insights", throttledPI},
	} {
		t.Run(tc.method, func(t *testing.T) {
			d, f := openTelemetry(t)
			f.Errs = map[string]error{tc.method: tc.err}
			d.key("r")
			if s := specFor(t, d, tc.widget); s.Note != "" || !hasPoint(s) {
				t.Errorf("%s = note %q after a throttled refresh; want its last data kept (T20)", tc.widget, s.Note)
			}
			v := plain(d.view())
			if !strings.Contains(v, tc.name+": "+throttled) || !strings.Contains(v, "stale") {
				t.Errorf("view lacks %q marked stale:\n%s", tc.name+": "+throttled, v)
			}
		})
	}
}

func TestNoNoteWhileFetching(t *testing.T) {
	d, _ := openTelemetry(t)
	d.m.view.pi.id = 7 // a fetch in flight: its data may yet come
	if got := specFor(t, d, "Deadlocks").Note; got != "" {
		t.Errorf("Deadlocks says %q while Performance Insights is fetching, want no note yet", got)
	}
}
