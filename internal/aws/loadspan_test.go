package aws

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

// loadReply answers a Load with a total holding one point per value, a
// period apart from first, and no waits: what Performance Insights sends
// for an instance with data for only part of the window.
func loadReply(t *testing.T, first time.Time, period time.Duration, values ...float64) *fixtureTransport {
	t.Helper()
	type dp struct {
		Timestamp map[string]string
		Value     float64
	}
	points := make([]dp, len(values))
	for i, v := range values {
		at := first.Add(time.Duration(i) * period).UTC().Format(time.RFC3339)
		points[i] = dp{Timestamp: map[string]string{"$time": at}, Value: v}
	}
	body, err := json.Marshal(map[string]any{
		"Identifier": hour.ResourceID,
		"MetricList": []any{map[string]any{
			"Key":        map[string]string{"Metric": "db.load.avg"},
			"DataPoints": points,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piReply(t, http.StatusOK, body)
	}}
}

// threeHourLoad is the 3h preset's query, as the TUI asks it.
var threeHourLoad = LoadQuery{ResourceID: hour.ResourceID, Start: fixedNow.Add(-3 * time.Hour), End: fixedNow, Period: time.Minute}

func TestLoadSpansTheWindowWhenDataStartsLate(t *testing.T) {
	// Data for only the last 15 minutes of 3 hours, as for a new
	// instance: the console draws all 3 hours, the data at the right.
	first := fixedNow.Add(-15 * time.Minute)
	rt := loadReply(t, first, time.Minute, 1, 2, 3)
	got, err := newTestSession(t, rt).Insights().Load(context.Background(), threeHourLoad)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(got.Total) != 180 {
		t.Fatalf("%d total points, want 180: one a minute across the 3 hours", len(got.Total))
	}
	if p := got.Total[0]; !p.Time.Equal(threeHourLoad.Start) || !p.Missing {
		t.Errorf("first point = %+v, want a missing point at the window's start %v", p, threeHourLoad.Start)
	}
	for i, p := range got.Total {
		if want := threeHourLoad.Start.Add(time.Duration(i) * time.Minute); !p.Time.Equal(want) {
			t.Fatalf("point %d at %v, want %v: one a minute, in order", i, p.Time, want)
		}
	}
	k := 180 - 15 // first's index
	for j, want := range []float64{1, 2, 3} {
		if p := got.Total[k+j]; p.Missing || p.Value != want {
			t.Errorf("point at %v = %+v, want %v as returned", p.Time, p, want)
		}
	}
}

func TestLoadSpansTheWindowWhenDataEndsEarly(t *testing.T) {
	// Performance Insights lags a few minutes: the window still runs to
	// its end, the last minutes missing.
	rt := loadReply(t, threeHourLoad.Start, time.Minute, 1, 2)
	got, err := newTestSession(t, rt).Insights().Load(context.Background(), threeHourLoad)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(got.Total) != 180 {
		t.Fatalf("%d total points, want 180", len(got.Total))
	}
	last := got.Total[len(got.Total)-1]
	if want := fixedNow.Add(-time.Minute); !last.Time.Equal(want) || !last.Missing {
		t.Errorf("last point = %+v, want a missing point at %v, the last period's start", last, want)
	}
	if !got.Other[len(got.Other)-1].Missing {
		t.Errorf("other's last point = %+v, want missing where the total is", got.Other[len(got.Other)-1])
	}
}

func TestLoadWithNoPointsStaysEmpty(t *testing.T) {
	// No points at all is "no load data in this window" (F5): no grid of
	// missing points to stand for it.
	got, err := newTestSession(t, loadReply(t, fixedNow, time.Minute)).Insights().Load(context.Background(), threeHourLoad)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(got.Total) != 0 {
		t.Errorf("%d total points, want none", len(got.Total))
	}
}

func TestLoadPaddingStepsFromThePointsTimes(t *testing.T) {
	// A window that doesn't start on a minute: the padding keeps the
	// returned points' grid, so every point is a period from the next.
	q := threeHourLoad
	q.Start = q.Start.Add(27 * time.Second)
	first := fixedNow.Add(-10 * time.Minute)
	got, err := newTestSession(t, loadReply(t, first, time.Minute, 4)).Insights().Load(context.Background(), q)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(got.Total) == 0 || got.Total[0].Time.Before(q.Start) {
		t.Fatalf("total = %d points from %v, want them from the window's start %v", len(got.Total), got.Total, q.Start)
	}
	if want := q.Start.Add(33 * time.Second); !got.Total[0].Time.Equal(want) {
		t.Errorf("first point at %v, want %v: the first minute on the returned grid in the window", got.Total[0].Time, want)
	}
	for i := 1; i < len(got.Total); i++ {
		if d := got.Total[i].Time.Sub(got.Total[i-1].Time); d != time.Minute {
			t.Fatalf("points %d and %d are %v apart, want a minute", i-1, i, d)
		}
	}
}

// sent is the points from from to to, both included: in a padded load,
// the ones at the times a fixture sends, so a test of what Load makes of
// them doesn't count the padding, which the tests above cover.
func sent(points []Point, from, to time.Time) []Point {
	var out []Point
	for _, p := range points {
		if !p.Time.Before(from) && !p.Time.After(to) {
			out = append(out, p)
		}
	}
	return out
}

// withData is points without the missing ones: in a padded load, what
// a fixture with no missing points sent, however long the window.
func withData(points []Point) []Point {
	var out []Point
	for _, p := range points {
		if !p.Missing {
			out = append(out, p)
		}
	}
	return out
}

// fixtureFirst is the first time the load fixtures send a point at.
var fixtureFirst = fixedNow.Add(-2 * time.Minute)
