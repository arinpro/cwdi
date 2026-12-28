package aws

import (
	"testing"
	"time"
)

// TestCloudWatchPeriod holds spec T5 and T22: CloudWatch's RDS metrics have
// no data finer than a minute, and keep 1-minute data 15 days, 5-minute
// data 63 days and hourly data after that, so a period is raised to a
// whole multiple of what the window's start still has.
func TestCloudWatchPeriod(t *testing.T) {
	day := 24 * time.Hour
	tests := []struct {
		name  string
		age   time.Duration // how far back the window starts
		want  time.Duration
		wantP time.Duration
	}{
		{"no period is a minute", time.Hour, 0, time.Minute},
		{"finer than a minute is a minute", time.Hour, time.Second, time.Minute},
		{"a whole minute stays", time.Hour, 5 * time.Minute, 5 * time.Minute},
		{"part of a minute rounds up", time.Hour, 90 * time.Second, 2 * time.Minute},
		{"just inside 15 days keeps minutes", 15*day - time.Minute, time.Minute, time.Minute},
		{"past 15 days is 5 minutes", 15*day + time.Minute, time.Minute, 5 * time.Minute},
		{"past 15 days rounds up to 5 minutes", 16 * day, 6 * time.Minute, 10 * time.Minute},
		{"past 63 days is an hour", 63*day + time.Minute, 5 * time.Minute, time.Hour},
		{"past 63 days keeps whole hours", 100 * day, 3 * time.Hour, 3 * time.Hour},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := CloudWatchPeriod(fixedNow.Add(-tc.age), fixedNow, tc.want); got != tc.wantP {
				t.Errorf("CloudWatchPeriod(%v back, %v) = %v, want %v", tc.age, tc.want, got, tc.wantP)
			}
		})
	}
}
