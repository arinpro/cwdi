package aws

import (
	"time"
)

// How long CloudWatch keeps each resolution (R3 spec T22): 1-minute data
// for 15 days, 5-minute data for 63 days, and hourly data after that.
const (
	cwMinuteRetention     = 15 * 24 * time.Hour
	cwFiveMinuteRetention = 63 * 24 * time.Hour
)

// CloudWatchPeriod is the period to ask CloudWatch for when the load
// chart's is want and the window starts at start: want rounded up to a
// whole multiple of the finest resolution CloudWatch still keeps at
// start, and never under a minute, since RDS metrics have no finer data
// (R3 spec T5, T22).
func CloudWatchPeriod(start, now time.Time, want time.Duration) time.Duration {
	step := time.Minute
	switch age := now.Sub(start); {
	case age > cwFiveMinuteRetention:
		step = time.Hour
	case age > cwMinuteRetention:
		step = 5 * time.Minute
	}
	n := (want + step - 1) / step
	return max(n, 1) * step
}
