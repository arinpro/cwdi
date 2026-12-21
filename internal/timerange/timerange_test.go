package timerange

import (
	"errors"
	"testing"
	"time"
)

// Performance Insights returns at most 600 points per series in one
// response, keeping the last ones (found against real AWS before v0.1.0:
// a 15-minute range at 1s came back as its last 10 minutes), so the period
// gives at most 600 (spec B5, open question 1).
func TestPeriodIsFinestWithAtMost600Points(t *testing.T) {
	cases := []struct {
		name   string
		length time.Duration
		want   time.Duration
	}{
		{"5m", 5 * time.Minute, time.Second},
		{"10m is exactly 600 seconds", 10 * time.Minute, time.Second},
		{"one second past 10m", 10*time.Minute + time.Second, time.Minute},
		{"15m", 15 * time.Minute, time.Minute},
		{"30m", 30 * time.Minute, time.Minute},
		{"3h", 3 * time.Hour, time.Minute},
		{"10h is exactly 600 minutes", 10 * time.Hour, time.Minute},
		{"one second past 10h", 10*time.Hour + time.Second, 5 * time.Minute},
		{"12h", 12 * time.Hour, 5 * time.Minute},
		{"1d", day, 5 * time.Minute},
		{"2d", 2 * day, 5 * time.Minute},
		{"50h is exactly 600 five-minute points", 50 * time.Hour, 5 * time.Minute},
		{"one second past 50h", 50*time.Hour + time.Second, time.Hour},
		{"7d", week, time.Hour},
		{"25d is exactly 600 hours", 25 * day, time.Hour},
		{"one second past 25d", 25*day + time.Second, day},
		{"4w", 4 * week, day},
		{"15 months", 456 * day, day},
		{"over 600 days still uses 1d (more than 600 points; FB10)", 700 * day, day},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Period(tc.length); got != tc.want {
				t.Errorf("Period(%v) = %v, want %v", tc.length, got, tc.want)
			}
		})
	}
}

func TestPresetsAreTheConsoles(t *testing.T) {
	want := []time.Duration{5 * time.Minute, 30 * time.Minute, 3 * time.Hour, 12 * time.Hour}
	got := Presets()
	if len(got) != len(want) {
		t.Fatalf("Presets() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Presets() = %v, want %v", got, want)
		}
	}
	got[0] = time.Hour // callers can't change the table
	if Presets()[0] != want[0] {
		t.Error("Presets() shares its table with callers")
	}
	if Default != 3*time.Hour {
		t.Errorf("Default = %v, want 3h", Default)
	}
}

func TestStepCyclesPresetsAndWraps(t *testing.T) {
	cases := []struct {
		from time.Duration
		by   int
		want time.Duration
	}{
		{5 * time.Minute, 1, 30 * time.Minute},
		{30 * time.Minute, 1, 3 * time.Hour},
		{3 * time.Hour, 1, 12 * time.Hour},
		{12 * time.Hour, 1, 5 * time.Minute},
		{5 * time.Minute, -1, 12 * time.Hour},
		{3 * time.Hour, -1, 30 * time.Minute},
	}
	for _, tc := range cases {
		got := Step(Relative(tc.from), tc.by)
		if got != Relative(tc.want) {
			t.Errorf("Step(%v, %d) = %+v, want %v", tc.from, tc.by, got, tc.want)
		}
	}
}

func TestStepFromCustomWindowGoesToNextPresetEachWay(t *testing.T) {
	cases := []struct {
		from time.Duration
		by   int
		want time.Duration
	}{
		{time.Hour, 1, 3 * time.Hour},
		{time.Hour, -1, 30 * time.Minute},
		{2 * day, 1, 5 * time.Minute},     // longer than every preset: wraps to the first
		{2 * day, -1, 12 * time.Hour},     // the longest shorter one
		{time.Minute, -1, 12 * time.Hour}, // shorter than every preset: wraps to the last
		{time.Minute, 1, 5 * time.Minute},
	}
	for _, tc := range cases {
		got := Step(Relative(tc.from), tc.by)
		if got != Relative(tc.want) {
			t.Errorf("Step(%v, %d) = %+v, want %v", tc.from, tc.by, got, tc.want)
		}
	}
}

func TestStepFromFixedRangeTakesNearestPresetByRatio(t *testing.T) {
	from := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		length, want time.Duration
	}{
		{2 * time.Hour, 3 * time.Hour},
		{7 * time.Hour, 12 * time.Hour},
		{day, 12 * time.Hour},
		{10 * time.Minute, 5 * time.Minute},
		{15 * time.Minute, 30 * time.Minute},
		{6 * time.Hour, 12 * time.Hour}, // a tie (both 2×): the longer
		{0, 12 * time.Hour},             // no length: the longest
	}
	for _, tc := range cases {
		for _, by := range []int{1, -1} {
			got := Step(Fixed(from, from.Add(tc.length)), by)
			if got != Relative(tc.want) {
				t.Errorf("Step(fixed %v, %d) = %+v, want %v", tc.length, by, got, tc.want)
			}
		}
	}
}

func TestRangeNameAndLength(t *testing.T) {
	from := time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)
	cases := []struct {
		r      Range
		name   string
		length time.Duration
		fixed  bool
	}{
		{Relative(3 * time.Hour), "3h", 3 * time.Hour, false},
		{Relative(90 * time.Minute), "90m", 90 * time.Minute, false},
		{Relative(2 * day), "2d", 2 * day, false},
		{Relative(2 * week), "2w", 2 * week, false},
		{Fixed(from, from.Add(time.Hour)), "", time.Hour, true},
	}
	for _, tc := range cases {
		if got := tc.r.Name(); got != tc.name {
			t.Errorf("%+v.Name() = %q, want %q", tc.r, got, tc.name)
		}
		if got := tc.r.Length(); got != tc.length {
			t.Errorf("%+v.Length() = %v, want %v", tc.r, got, tc.length)
		}
		if got := tc.r.IsFixed(); got != tc.fixed {
			t.Errorf("%+v.IsFixed() = %v, want %v", tc.r, got, tc.fixed)
		}
	}
}

func TestResolve(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name      string
		r         Range
		retention time.Duration
		want      Bounds
	}{
		{
			"a relative window ends now",
			Relative(3 * time.Hour), week,
			Bounds{now.Add(-3 * time.Hour), now, time.Minute},
		},
		{
			"7d on 7-day retention uses 1h and starts 6d23h back",
			Relative(week), week,
			Bounds{now.Add(-(6*day + 23*time.Hour)), now, time.Hour},
		},
		{
			"a 1s-period window's margin is a minute",
			Relative(10 * time.Minute), 10*time.Minute + 30*time.Second,
			Bounds{now.Add(-(9*time.Minute + 30*time.Second)), now, time.Second},
		},
		{
			"a relative window on long retention isn't clipped",
			Relative(30 * day), 31 * day,
			Bounds{now.Add(-30 * day), now, day},
		},
		{
			"a fixed range is kept as given",
			Fixed(now.Add(-2*day), now.Add(-day)), week,
			Bounds{now.Add(-2 * day), now.Add(-day), 5 * time.Minute},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Resolve(tc.r, now, tc.retention)
			if err != nil {
				t.Fatalf("Resolve() error = %v", err)
			}
			if !got.Start.Equal(tc.want.Start) || !got.End.Equal(tc.want.End) || got.Period != tc.want.Period {
				t.Errorf("Resolve() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestResolveRefusesRangesPastRetention(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		r    Range
	}{
		{"a relative window longer than the retention", Relative(8 * day)},
		{"a fixed range starting before the limit", Fixed(now.Add(-8*day), now.Add(-day))},
		{"a fixed range starting inside the margin", Fixed(now.Add(-week+30*time.Second), now.Add(-week+10*time.Minute))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Resolve(tc.r, now, week)
			var be *BeforeRetentionError
			if !errors.As(err, &be) {
				t.Fatalf("Resolve() error = %v, want *BeforeRetentionError", err)
			}
			if want := "range starts before this instance's retention (7 days)"; err.Error() != want {
				t.Errorf("error = %q, want %q", err, want)
			}
		})
	}
}

func TestClampRetention(t *testing.T) {
	cases := []struct {
		in, want time.Duration
	}{
		{0, week},
		{-day, week},
		{day, week},
		{week, week},
		{31 * day, 31 * day},
		{731 * day, 731 * day},
		{9999 * day, 731 * day},
	}
	for _, tc := range cases {
		if got := ClampRetention(tc.in); got != tc.want {
			t.Errorf("ClampRetention(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestFixedRangeAtZeroTimeIsStillFixed(t *testing.T) {
	r := Fixed(time.Time{}, time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC))
	if !r.IsFixed() {
		t.Fatal("Fixed(zero time, …).IsFixed() = false: a fixed range must not depend on From being non-zero")
	}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	var be *BeforeRetentionError
	if _, err := Resolve(r, now, week); !errors.As(err, &be) {
		t.Errorf("Resolve() error = %v, want *BeforeRetentionError", err)
	}
}

func TestNameOfSpanThatIsNotWholeMinutes(t *testing.T) {
	if got := Relative(90 * time.Second).Name(); got != "1m30s" {
		t.Errorf("Name() = %q, want %q", got, "1m30s")
	}
}

func TestResolveRefusesInvalidRanges(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		r    Range
		want string
	}{
		{"a reversed fixed range", Fixed(now.Add(-time.Hour), now.Add(-2*time.Hour)), "the range must end after it starts"},
		{"an empty fixed range", Fixed(now.Add(-time.Hour), now.Add(-time.Hour)), "the range must end after it starts"},
		{"a fixed range ending in the future", Fixed(now.Add(-time.Hour), now.Add(time.Minute)), "the range ends in the future"},
		{"a relative window of no length", Relative(0), "the window must be longer than zero"},
		{"the zero Range", Range{}, "the window must be longer than zero"},
		{"a negative relative window", Relative(-time.Hour), "the window must be longer than zero"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Resolve(tc.r, now, week)
			var ie *InvalidRangeError
			if !errors.As(err, &ie) {
				t.Fatalf("Resolve() error = %v, want *InvalidRangeError", err)
			}
			if err.Error() != tc.want {
				t.Errorf("error = %q, want %q", err, tc.want)
			}
		})
	}
	// A fixed range ending exactly now is allowed.
	if _, err := Resolve(Fixed(now.Add(-time.Hour), now), now, week); err != nil {
		t.Errorf("Resolve(range ending now) error = %v", err)
	}
}

func TestEarliestIsAMarginInsideRetention(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		r    Range
		want time.Time
	}{
		{"one period, for a 7d window's 1h", Relative(week), now.Add(-week + time.Hour)},
		{"a minute, for a 1s period", Relative(30 * time.Minute), now.Add(-week + time.Minute)},
		{"from a fixed range's own length", Fixed(now.Add(-3*day), now.Add(-day)), now.Add(-week + 5*time.Minute)},
	}
	for _, tc := range cases {
		if got := Earliest(tc.r, now, week); !got.Equal(tc.want) {
			t.Errorf("%s: Earliest() = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Past 600 days even 1d gives more than 600 points, and AWS would return
// only the last 600, dropping the range's start without saying so (FB10).
// Like the retention limit (B6), a window starts at it and a fixed range
// past it is refused.
func TestRangesStopAt600Days(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	long := 731 * day
	b, err := Resolve(Relative(100*week), now, long)
	// From noon, 600 days touch 601 daily buckets: the start moves up to
	// the next midnight.
	if want := now.Add(-600 * day).Truncate(day).Add(day); err != nil || !b.Start.Equal(want) || b.Period != day {
		t.Errorf("Resolve(100w) = %+v, %v, want from %v, the last 600 daily buckets, at 1d", b, err, want)
	}
	if _, err := Resolve(Fixed(now.Add(-600*day), now), now, long); err != nil {
		t.Errorf("Resolve(exactly 600 days) error = %v, want none", err)
	}
	_, err = Resolve(Fixed(now.Add(-700*day), now.Add(-time.Hour)), now, long)
	var ie *InvalidRangeError
	if !errors.As(err, &ie) || err.Error() != "a range can be at most 600 days" {
		t.Errorf("Resolve(700 days fixed) error = %v, want an *InvalidRangeError saying at most 600 days", err)
	}
}

// buckets is how many of period's buckets [start, end) touches: AWS
// counts the one start falls in, though start is inside it.
func buckets(start, end time.Time, period time.Duration) int {
	first := start.Truncate(period)
	return int((end.Sub(first) + period - 1) / period)
}

// A range ending now, off a period's boundary, would touch one bucket
// more than its length gives; AWS would drop the oldest without saying so.
// Resolve starts it on the next boundary, so a request never asks for more
// than 600 points (B5, FB10).
func TestResolveNeverAsksForMoreThan600Points(t *testing.T) {
	base := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	lengths := []time.Duration{10 * time.Minute, 10 * time.Hour, 50 * time.Hour, 25 * day, 600 * day, 30 * time.Minute, 7 * day}
	offsets := []time.Duration{0, 400 * time.Millisecond, 30 * time.Second, 7 * time.Hour}
	for _, length := range lengths {
		for _, off := range offsets {
			now := base.Add(off)
			for _, r := range []Range{Relative(length), Fixed(now.Add(-length).Add(-time.Hour), now.Add(-time.Hour))} {
				b, err := Resolve(r, now, 731*day)
				if err != nil {
					t.Fatalf("Resolve(%v at %v) error = %v", r, now, err)
				}
				if n := buckets(b.Start, b.End, b.Period); n > maxPoints {
					t.Errorf("Resolve(%v) at %v = %v–%v at %v: %d buckets, want at most %d", length, now, b.Start, b.End, b.Period, n, maxPoints)
				}
				if lost := b.Start.Sub(now.Add(-length)); !r.IsFixed() && (lost < 0 || lost >= b.Period) {
					t.Errorf("Resolve(%v) at %v starts %v after the window, want under one period (%v)", length, now, lost, b.Period)
				}
			}
		}
	}
}
