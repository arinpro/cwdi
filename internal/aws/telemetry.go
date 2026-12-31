package aws

import (
	"slices"
	"strings"
)

// Unit is what a Telemetry widget's values measure, as its title names it.
type Unit string

// The units the engine table's widgets use.
const (
	UnitPercent        Unit = "Percent"
	UnitBytes          Unit = "Bytes"
	UnitBytesPerSecond Unit = "Bytes/s"
	UnitPerSecond      Unit = "Per second"
	UnitPerMinute      Unit = "Per minute"
	UnitSeconds        Unit = "Seconds"
	UnitMilliseconds   Unit = "Milliseconds"
	UnitCount          Unit = "Count"
)

// SeriesSource says where a widget's series comes from.
type SeriesSource int

// The two sources of Telemetry's series (R3 spec §4).
const (
	// SourcePI is a Performance Insights counter, read with
	// GetResourceMetrics.
	SourcePI SeriesSource = iota
	// SourceCloudWatch is a CloudWatch AWS/RDS metric, read with
	// GetMetricData.
	SourceCloudWatch
)

// volume stands for a volume's name in a per-volume pattern, as in
// "os.diskIO.<volume>.readIOsPS".
const volume = "<volume>"

// SeriesSpec is one series of a widget.
type SeriesSpec struct {
	Source SeriesSource
	// Name is the counter or metric. A Performance Insights name holding
	// "<volume>" is a pattern: Expand makes it one series per volume the
	// instance lists (R3 spec T9).
	Name string
	// Stat is the statistic: "avg" or "max" for Performance Insights,
	// "Average" or "Minimum" for CloudWatch.
	Stat string
	// Volume is the volume a pattern was expanded for, for the legend;
	// "" otherwise.
	Volume string
	// Scale turns AWS's values into the widget's unit: 1024 for a counter
	// AWS gives in KB under a widget in bytes; 0 means 1. Counters applies
	// it.
	Scale float64
}

// pattern reports whether the series is a per-volume pattern.
func (s SeriesSpec) pattern() bool { return strings.Contains(s.Name, volume) }

// Widget is one chart of Telemetry's Metrics tab.
type Widget struct {
	Title  string
	Unit   Unit
	Series []SeriesSpec
}

// Expand fits widgets to an instance's counter list (R3 spec T9): each
// per-volume pattern becomes one series per volume the list holds, in
// name order, and every other series stays as the table has it, listed
// or not, as the console draws them. Without a list (ByTable) a pattern
// has no series, so its widget has none: the caller says why. ws is not
// changed.
func Expand(ws []Widget, l CounterList) []Widget {
	out := make([]Widget, len(ws))
	for i, w := range ws {
		var series []SeriesSpec
		for _, s := range w.Series {
			if s.pattern() {
				series = append(series, l.volumes(s)...)
				continue
			}
			series = append(series, s)
		}
		w.Series = series
		out[i] = w
	}
	return out
}

// volumes expands a pattern into a series for each listed name it
// matches with a one-part volume name, sorted. A list with no names
// (ByTable) matches none.
func (l CounterList) volumes(s SeriesSpec) []SeriesSpec {
	before, after, _ := strings.Cut(s.Name, volume)
	var out []SeriesSpec
	for name := range l.Names {
		rest, ok := strings.CutPrefix(name, before)
		if !ok {
			continue
		}
		v, ok := strings.CutSuffix(rest, after)
		if !ok || !blockDevice(v) {
			continue
		}
		e := s // every field of the pattern, Scale included
		e.Name, e.Volume = name, v
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b SeriesSpec) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// blockDevice reports whether a listed volume is a disk device. RDS also
// lists aggregates of the same disks (filesystem, rdsdev, and rdsdbdata
// on Oracle), which would draw one disk's IO two or three times; the
// console's per-volume widgets name only devices (nvme* on Nitro
// instances, xvd* on older Xen ones).
func blockDevice(v string) bool {
	return !strings.Contains(v, ".") && (strings.HasPrefix(v, "nvme") || strings.HasPrefix(v, "xvd"))
}

// counter and metric build the table's series.
func counter(name, stat string) SeriesSpec {
	return SeriesSpec{Source: SourcePI, Name: name, Stat: stat}
}
func metric(name, stat string) SeriesSpec {
	return SeriesSpec{Source: SourceCloudWatch, Name: name, Stat: stat}
}

// counters is several Performance Insights counters, each its average:
// the console's widgets ask for anything else one counter at a time.
func counters(names ...string) []SeriesSpec {
	out := make([]SeriesSpec, len(names))
	for i, n := range names {
		out[i] = counter(n, "avg")
	}
	return out
}

// kilobytes is counters given in KB, for a widget in bytes.
func kilobytes(names ...string) []SeriesSpec {
	out := counters(names...)
	for i := range out {
		out[i].Scale = 1024
	}
	return out
}

// metrics is several CloudWatch metrics, each its average.
func metrics(names ...string) []SeriesSpec {
	out := make([]SeriesSpec, len(names))
	for i, n := range names {
		out[i] = metric(n, "Average")
	}
	return out
}

func widget(title string, unit Unit, series ...SeriesSpec) Widget {
	return Widget{Title: title, Unit: unit, Series: series}
}

// telemetryFamilies are the engine table's families, each with its real
// counter list and the names AWS accepted from its table, captured in
// testdata/pi.
var telemetryFamilies = []string{"postgres", "aurora-postgresql", "mysql", "mariadb", "aurora-mysql", "oracle", "sqlserver"}

// telemetryFamily is the family of an RDS engine cwdi supports: Oracle's
// and SQL Server's editions share their family's widgets (R3 spec T3).
func telemetryFamily(engine string) string {
	if _, ok := EngineFor(engine); !ok {
		return ""
	}
	name := strings.TrimPrefix(engine, "custom-")
	for _, f := range []string{"oracle", "sqlserver"} {
		if strings.HasPrefix(name, f+"-") {
			return f
		}
	}
	return name
}

// WidgetsFor returns the default Telemetry widgets of an engine's family
// in the console's order (R3 spec T3, Appendix A), or nil for an engine
// cwdi doesn't support. The slices are the caller's.
func WidgetsFor(engine string) []Widget {
	ws := engineWidgets[telemetryFamily(engine)]
	if ws == nil {
		return nil
	}
	out := slices.Clone(ws)
	for i := range out {
		out[i].Series = slices.Clone(out[i].Series)
	}
	return out
}
