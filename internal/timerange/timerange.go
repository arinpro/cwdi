// Package timerange holds the time ranges a view shows: the console's
// presets, custom relative windows and fixed absolute ranges, the period
// each is fetched at, and the instance's retention limit
// (docs/specs/cwdi-r1b-console-parity.md B1 to B7, ADR 0013).
//
// It has no clock of its own: callers pass now and the zone, so every rule
// here is a pure function of its arguments.
package timerange

import (
	"fmt"
	"slices"
	"time"
)

const (
	day  = 24 * time.Hour
	week = 7 * day
)

// Default is the window a view starts with (spec B1).
const Default = 3 * time.Hour

// maxPoints is the most data points per series a period may give (B5):
// Performance Insights returns at most 600 per series in one response,
// the last ones, with no page token for the rest (found against real AWS
// before v0.1.0), so a period giving more would lose the range's start.
const maxPoints = 600

// MaxLength is the longest range a call can return whole: past it even a
// day's period gives more than 600 points, and AWS would drop the start
// (FB10).
const MaxLength = maxPoints * day

// presets are the console's windows, in the order t cycles them (B1).
var presets = [...]time.Duration{5 * time.Minute, 30 * time.Minute, 3 * time.Hour, 12 * time.Hour}

// periods are the Performance Insights periods, finest first (B5).
var periods = [...]time.Duration{time.Second, time.Minute, 5 * time.Minute, time.Hour, day}

// Retention bounds (FB4, FB12): Performance Insights keeps 7 days at
// least and 731 at most, so a value outside them is an error in the data.
const (
	minRetention = week
	maxRetention = 731 * day
)

// Range is a view's time range: a relative window ending now, or a fixed
// one. The zero Range is a relative window of no length; build one with
// Relative or Fixed (a literal with only From and To set is relative, not
// fixed).
type Range struct {
	// Span is how far back a relative window reaches; unused when fixed.
	Span time.Duration
	// From and To bound a fixed range; unused when relative.
	From, To time.Time
	// fixed marks a fixed range. A flag, not a zero From, so no instant
	// is mistaken for "relative".
	fixed bool
}

// Relative returns the window of span ending now.
func Relative(span time.Duration) Range { return Range{Span: span} }

// Fixed returns the range from from to to.
func Fixed(from, to time.Time) Range { return Range{From: from, To: to, fixed: true} }

// IsFixed reports whether r is a fixed range (spec B7).
func (r Range) IsFixed() bool { return r.fixed }

// Length is how long r is.
func (r Range) Length() time.Duration {
	if r.IsFixed() {
		return r.To.Sub(r.From)
	}
	return r.Span
}

// Name is a relative window as --window spells it, in the largest unit
// that divides it ("3h", "90m", "2w"), or "" for a fixed range.
func (r Range) Name() string {
	if r.IsFixed() {
		return ""
	}
	for _, u := range units {
		if r.Span >= u.d && r.Span%u.d == 0 {
			return fmt.Sprintf("%d%c", r.Span/u.d, u.letter)
		}
	}
	return r.Span.String() // not a whole number of minutes: never from ParseWindow
}

// Presets returns the console's windows, shortest first (spec B1).
func Presets() []time.Duration {
	return slices.Clone(presets[:]) // slicing the array alone would let callers change the table
}

// Period is the finest Performance Insights period that gives at most
// 600 points over length, or a day when none does (spec B5). It depends
// on the range alone, never on the terminal's size.
func Period(length time.Duration) time.Duration {
	for _, p := range periods {
		if length <= maxPoints*p {
			return p
		}
	}
	return day
}

// Step is the range t (by > 0) or T (by < 0) moves to from r (spec B1).
// From a relative window it's the next preset longer (t) or shorter (T)
// than it, wrapping around, so presets cycle and a custom window joins
// the cycle where it fits. From a fixed range, both keys go to the
// preset nearest its length.
func Step(r Range, by int) Range {
	switch {
	case r.IsFixed():
		return Relative(nearest(r.Length()))
	case by > 0:
		for _, p := range presets {
			if p > r.Span {
				return Relative(p)
			}
		}
		return Relative(presets[0])
	default:
		for _, p := range slices.Backward(presets[:]) {
			if p < r.Span {
				return Relative(p)
			}
		}
		return Relative(presets[len(presets)-1])
	}
}

// nearest is the preset closest to length by ratio, the longer on a tie.
// A ratio, not a difference, because spans are compared on a log scale:
// 7h is "about 12h" more than "about 3h" (4h away against 5h, but 1.7×
// against 2.3×).
func nearest(length time.Duration) time.Duration {
	best, bestRatio := presets[0], ratio(presets[0], length)
	for _, p := range presets[1:] {
		if r := ratio(p, length); r <= bestRatio { // <=: ascending order, so a tie takes the longer
			best, bestRatio = p, r
		}
	}
	return best
}

// ratio is how many times longer the longer of a and b is: at least 1 for
// a positive b. A b of zero or less gives +Inf or a negative ratio for
// every preset, so nearest takes the longest (Resolve refuses such a
// range anyway).
func ratio(a, b time.Duration) float64 {
	return float64(max(a, b)) / float64(min(a, b))
}

// Bounds is what a fetch asks Performance Insights for.
type Bounds struct {
	// Start and End are the instants the data covers.
	Start, End time.Time
	// Period is the resolution of its points.
	Period time.Duration
}

// BeforeRetentionError reports a range that starts before the instance's
// retention allows (spec B6). Callers show it instead of making a call.
type BeforeRetentionError struct {
	// Days is the instance's retention.
	Days int
}

// Error is the message B6 specifies.
func (e *BeforeRetentionError) Error() string {
	return fmt.Sprintf("range starts before this instance's retention (%d days)", e.Days)
}

// InvalidRangeError reports a range no call can ask for: a fixed range
// that doesn't end after it starts or ends in the future, or a window of
// no length. Callers validate before Resolve; this is its own check, so
// a bad range never reaches Performance Insights (FB6).
type InvalidRangeError struct {
	// Reason says what is wrong.
	Reason string
}

// Error returns the reason.
func (e *InvalidRangeError) Error() string { return e.Reason }

// Resolve turns r into the bounds to fetch at now, for an instance that
// keeps retention (spec B5, B6).
//
// A start that would make the request touch more than 600 buckets moves
// up to its period's next boundary.
//
// The earliest start is a margin inside the retention, one period or a
// minute, whichever is longer, because Performance Insights' clock runs a
// little ahead of ours and it refuses a start at the limit. The period,
// and so the margin, come from r's own length, never from a clipped one.
// A relative window reaching past the margin starts there instead; one
// longer than the retention itself, or a fixed range starting before the
// margin, is refused with a *BeforeRetentionError. A fixed range is never
// clipped (B7). A range no call can ask for, such as a fixed one over 600
// days, is refused with an *InvalidRangeError; a window that long starts
// 600 days back, as at the retention limit.
func Resolve(r Range, now time.Time, retention time.Duration) (Bounds, error) {
	if err := check(r, now); err != nil {
		return Bounds{}, err
	}
	period := Period(r.Length())
	earliest := Earliest(r, now, retention)
	refused := &BeforeRetentionError{Days: int(retention / day)}
	if r.IsFixed() {
		if r.From.Before(earliest) {
			return Bounds{}, refused // says more than the length check after it
		}
		if r.Length() > MaxLength {
			return Bounds{}, &InvalidRangeError{Reason: fmt.Sprintf("a range can be at most %d days", MaxLength/day)}
		}
		return Bounds{Start: fitPoints(r.From, r.To, period), End: r.To, Period: period}, nil
	}
	if r.Span > retention {
		return Bounds{}, refused
	}
	start := now.Add(-r.Span)
	start = latest(start, earliest, now.Add(-MaxLength))
	return Bounds{Start: fitPoints(start, now, period), End: now, Period: period}, nil
}

// Earliest is the first instant r may start at, for an instance that keeps
// retention: a margin inside it of one period of r (from r's own length)
// or a minute, whichever is longer (spec B6). Resolve applies it; a caller
// reusing bounds fetched earlier checks them against it.
func Earliest(r Range, now time.Time, retention time.Duration) time.Time {
	return now.Add(-retention + max(Period(r.Length()), time.Minute))
}

// check refuses a range that can't be fetched, whatever its retention.
func check(r Range, now time.Time) error {
	switch {
	case !r.IsFixed() && r.Span <= 0:
		return &InvalidRangeError{Reason: "the window must be longer than zero"}
	case r.IsFixed() && !r.To.After(r.From):
		return &InvalidRangeError{Reason: "the range must end after it starts"}
	case r.IsFixed() && r.To.After(now):
		return &InvalidRangeError{Reason: "the range ends in the future"}
	}
	return nil
}

// fitPoints is start, or when [start, end) would touch more than
// maxPoints buckets of period, the first boundary after it. A start inside
// a bucket makes AWS count that bucket too, so a range of 600 periods
// starting off a boundary touches 601 and would lose its oldest point
// (B5, FB10); starting on the next boundary loses less than a period
// instead, and only that partial bucket's data. Buckets are whole periods
// since the zero time, which for every period up to a day are also Unix's.
func fitPoints(start, end time.Time, period time.Duration) time.Time {
	down := start.Truncate(period)
	if end.Sub(down) <= maxPoints*period {
		return start
	}
	return down.Add(period)
}

// latest is the latest of ts.
func latest(ts ...time.Time) time.Time {
	l := ts[0]
	for _, t := range ts[1:] {
		if t.After(l) {
			l = t
		}
	}
	return l
}

// ClampRetention turns PerformanceInsightsRetentionPeriod into the limit
// cwdi uses: 7 days when the listing has none (zero), and otherwise kept
// within the 7 to 731 days Performance Insights offers (FB4, FB12).
func ClampRetention(d time.Duration) time.Duration {
	return min(max(d, minRetention), maxRetention)
}
