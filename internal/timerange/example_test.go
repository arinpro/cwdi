package timerange_test

import (
	"fmt"
	"strings"
	"time"

	"github.com/arinpro/cwdi/internal/timerange"
)

func ExamplePeriod() {
	for _, d := range []time.Duration{30 * time.Minute, 3 * time.Hour, 48 * time.Hour, 7 * 24 * time.Hour} {
		fmt.Println(d, "→", timerange.Period(d))
	}
	// Output:
	// 30m0s → 1m0s
	// 3h0m0s → 1m0s
	// 48h0m0s → 5m0s
	// 168h0m0s → 1h0m0s
}

func ExampleStep() {
	r := timerange.Relative(timerange.Default)
	names := make([]string, 0, 4)
	for range 4 {
		r = timerange.Step(r, 1)
		names = append(names, r.Name())
	}
	fmt.Println(strings.Join(names, " "))

	from := time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)
	fmt.Println(timerange.Step(timerange.Fixed(from, from.Add(7*time.Hour)), -1).Name())
	// Output:
	// 12h 5m 30m 3h
	// 12h
}

func ExampleResolve() {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	week := 7 * 24 * time.Hour

	b, _ := timerange.Resolve(timerange.Relative(week), now, week)
	fmt.Println(b.Start.Format(time.RFC3339), b.End.Format(time.RFC3339), b.Period)

	_, err := timerange.Resolve(timerange.Relative(30*24*time.Hour), now, week)
	fmt.Println(err)
	// Output:
	// 2026-12-13T13:00:00Z 2026-12-20T12:00:00Z 1h0m0s
	// range starts before this instance's retention (7 days)
}
