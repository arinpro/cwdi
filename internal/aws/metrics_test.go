package aws

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/aws/smithy-go/encoding/cbor"
)

// The CloudWatch fixtures are real GetMetricData answers (#59) for
// cwdi-test, an RDS PostgreSQL instance, with their times moved to the
// half hour before fixedNow.
var halfHour = MetricsQuery{
	InstanceID: "cwdi-test", Start: fixedNow.Add(-30 * time.Minute), End: fixedNow,
	Period: time.Second, Now: fixedNow,
	Metrics: []CWMetric{{"FreeableMemory", "Average"}, {"ReadIOPS", "Average"}, {"FreeStorageSpace", "Minimum"}},
}

const opGetMetricData = "GetMetricData"

// cwFixture answers each GetMetricData request with the next of names, in
// order, as CBOR.
func cwFixture(t *testing.T, names ...string) *fixtureTransport {
	t.Helper()
	bodies := make([][]byte, 0, len(names))
	for _, n := range names {
		bodies = append(bodies, readFixture(t, n))
	}
	i := 0
	return &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		b := bodies[min(i, len(bodies)-1)]
		i++
		return piReply(t, http.StatusOK, b)
	}}
}

// cwError answers with a CloudWatch error of the given type and message.
func cwError(t *testing.T, status int, typ, msg string) *http.Response {
	t.Helper()
	return piErrorNS(t, status, "com.amazonaws.cloudwatch#"+typ, msg)
}

// cwDeniedReply is CloudWatch's real denial: a CBOR body, and the
// query-compatible header that sets the SDK's code to AccessDenied.
func cwDeniedReply(t *testing.T) *http.Response {
	t.Helper()
	r := piReply(t, http.StatusForbidden, readFixture(t, "cloudwatch/error-access-denied.json"))
	r.Header.Set("X-Amzn-Query-Error", "AccessDenied;Sender")
	return r
}

func TestMetricsMakesOneCallForAllSeries(t *testing.T) {
	rt := cwFixture(t, "cloudwatch/metrics.json")
	got, err := newTestSession(t, rt).CloudWatch().Metrics(context.Background(), halfHour)
	if err != nil {
		t.Fatalf("Metrics() error = %v", err)
	}
	if n := rt.count(""); n != 1 {
		t.Fatalf("%d requests, want 1 for all three series (R3 spec T13)", n)
	}
	if got.Period != time.Minute {
		t.Errorf("Period = %v, want a minute: CloudWatch has nothing finer", got.Period)
	}
	req := piRequest(t, rt.reqs[0])
	if s, e := cborTime(t, req["StartTime"]), cborTime(t, req["EndTime"]); !s.Equal(halfHour.Start) || !e.Equal(halfHour.End) {
		t.Errorf("window = %v to %v, want %v to %v", s, e, halfHour.Start, halfHour.End)
	}
	qs, _ := req["MetricDataQueries"].(cbor.List)
	if len(qs) != 3 {
		t.Fatalf("%d queries, want 3", len(qs))
	}
	for i, q := range qs {
		stat := q.(cbor.Map)["MetricStat"].(cbor.Map)
		metric := stat["Metric"].(cbor.Map)
		dim := metric["Dimensions"].(cbor.List)[0].(cbor.Map)
		want := halfHour.Metrics[i]
		if metric["Namespace"] != cbor.String("AWS/RDS") || metric["MetricName"] != cbor.String(want.Name) ||
			stat["Stat"] != cbor.String(want.Stat) || cborInt(t, stat["Period"]) != 60 ||
			dim["Name"] != cbor.String("DBInstanceIdentifier") || dim["Value"] != cbor.String("cwdi-test") {
			t.Errorf("query %d = %v, want AWS/RDS %v of cwdi-test at 60 s", i, q, want)
		}
	}
	if len(got.Series) != 3 {
		t.Fatalf("%d series, want 3", len(got.Series))
	}
	for i, s := range got.Series {
		if s.Metric != halfHour.Metrics[i] {
			t.Errorf("series %d is %v, want %v, in the order asked", i, s.Metric, halfHour.Metrics[i])
		}
		if len(s.Points) != 30 {
			t.Errorf("%v has %d points, want one a minute for 30 minutes", s.Metric, len(s.Points))
		}
	}
}

func TestMetricsKeepsGapsMissing(t *testing.T) {
	rt := cwFixture(t, "cloudwatch/metrics.json")
	got, err := newTestSession(t, rt).CloudWatch().Metrics(context.Background(), halfHour)
	if err != nil {
		t.Fatalf("Metrics() error = %v", err)
	}
	// The fixture's FreeableMemory has no value at fixedNow-20m.
	gap := fixedNow.Add(-20 * time.Minute)
	for _, p := range got.Series[0].Points {
		if p.Time.Equal(gap) && !p.Missing {
			t.Errorf("point at %v = %v, want Missing: a gap is never drawn as zero (spec F5)", gap, p.Value)
		}
		if !p.Time.Equal(gap) && p.Missing {
			t.Errorf("point at %v is Missing, want a value", p.Time)
		}
	}
}

func TestMetricsFollowsNextToken(t *testing.T) {
	rt := cwFixture(t, "cloudwatch/metrics-page-1.json", "cloudwatch/metrics-page-2.json")
	q := halfHour
	q.Metrics = q.Metrics[:1]
	got, err := newTestSession(t, rt).CloudWatch().Metrics(context.Background(), q)
	if err != nil {
		t.Fatalf("Metrics() error = %v", err)
	}
	if n := rt.count(opGetMetricData); n != 2 {
		t.Fatalf("%d calls, want 2: one per page", n)
	}
	if tok := piRequest(t, rt.reqs[1])["NextToken"]; tok != cbor.String("page-2") {
		t.Errorf("the second call's NextToken = %v, want the first page's, page-2", tok)
	}
	missing := 0
	for _, p := range got.Series[0].Points {
		if p.Missing {
			missing++
		}
	}
	if len(got.Series[0].Points) != 30 || missing != 0 {
		t.Errorf("%d points, %d missing; want 30 from both pages, none missing", len(got.Series[0].Points), missing)
	}
}

func TestMetricsDeniedOnceNotAskedAgain(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return cwDeniedReply(t)
	}}
	cw := newTestSession(t, rt).CloudWatch()
	for range 2 {
		_, err := cw.Metrics(context.Background(), halfHour)
		if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindDenied || e.Action != "cloudwatch:GetMetricData" {
			t.Fatalf("error = %v, want a denial naming cloudwatch:GetMetricData (spec AC22)", err)
		}
	}
	if n := rt.count(""); n != 1 {
		t.Errorf("%d requests for one instance, want 1: a denial isn't asked again (R3 spec T13)", n)
	}
	other := halfHour
	other.InstanceID = "cwdi-other"
	_, _ = cw.Metrics(context.Background(), other)
	if n := rt.count(""); n != 2 {
		t.Errorf("%d requests after another instance, want 2: the denial is per instance", n)
	}
}

func TestMetricsThrottledIsAskedAgain(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return cwError(t, http.StatusBadRequest, "Throttling", "Rate exceeded")
	}}
	cw := newTestSession(t, rt).CloudWatch()
	_, _ = cw.Metrics(context.Background(), halfHour)
	first := rt.count("")
	_, err := cw.Metrics(context.Background(), halfHour)
	if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindThrottled {
		t.Fatalf("error = %v, want KindThrottled", err)
	}
	if rt.count("") <= first {
		t.Error("a throttled call wasn't asked again: only a denial is remembered")
	}
}

// CloudWatch steps a series' points from StartTime rounded down to the
// minute, so a period over a minute must start on its own boundary for
// the points to land on the grid.
func TestMetricsAlignsTheStartToThePeriod(t *testing.T) {
	rt := &fixtureTransport{respond: func(_ string, req *http.Request) *http.Response {
		start := cborTime(t, piRequest(t, req)["StartTime"])
		ts := `[{"$time": "` + start.Format(time.RFC3339) + `"}, {"$time": "` + start.Add(5*time.Minute).Format(time.RFC3339) + `"}]`
		return piReply(t, http.StatusOK, []byte(`{"MetricDataResults": [{"Id": "m0", "StatusCode": "Complete", "Timestamps": `+ts+`, "Values": [1, 2]}]}`))
	}}
	q := halfHour
	q.Start, q.End, q.Period = fixedNow.Add(-27*time.Minute), fixedNow.Add(-20*time.Minute), 5*time.Minute
	q.Metrics = q.Metrics[:1]
	got, err := newTestSession(t, rt).CloudWatch().Metrics(context.Background(), q)
	if err != nil {
		t.Fatalf("Metrics() error = %v", err)
	}
	if s := cborTime(t, piRequest(t, rt.reqs[0])["StartTime"]); !s.Equal(fixedNow.Add(-30 * time.Minute)) {
		t.Errorf("StartTime = %v, want %v, the 5-minute boundary at or before the window's start", s, fixedNow.Add(-30*time.Minute))
	}
	for _, p := range got.Series[0].Points {
		if p.Missing {
			t.Errorf("point at %v is Missing, want CloudWatch's value there", p.Time)
		}
	}
	if len(got.Series[0].Points) != 2 {
		t.Errorf("%d points, want 2", len(got.Series[0].Points))
	}
}
