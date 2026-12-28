package aws

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The events fixtures are real DescribeEvents answers (#59) for cwdi-test,
// an Aurora PostgreSQL member, and its cluster cwdi-test-cluster, with
// their times moved to the three hours before fixedNow.
var threeHours = EventsQuery{
	InstanceID: "cwdi-test", Cluster: "cwdi-test-cluster",
	Start: fixedNow.Add(-3 * time.Hour), End: fixedNow, Now: fixedNow,
}

const opDescribeEvents = "DescribeEvents"

// eventsForm is a DescribeEvents request's form.
func eventsForm(t *testing.T, req *http.Request) url.Values {
	t.Helper()
	form, err := url.ParseQuery(string(bodyOf(req)))
	if err != nil {
		t.Fatalf("request is not a form: %v", err)
	}
	return form
}

// eventsByType answers a DescribeEvents request with the instance's or
// the cluster's fixture, by its SourceType.
func eventsByType(t *testing.T, instance, cluster string) *fixtureTransport {
	t.Helper()
	ib, cb := readFixture(t, instance), readFixture(t, cluster)
	return &fixtureTransport{respond: func(_ string, req *http.Request) *http.Response {
		if eventsForm(t, req).Get("SourceType") == "db-cluster" {
			return rdsReply(http.StatusOK, cb)
		}
		return rdsReply(http.StatusOK, ib)
	}}
}

func TestEventsInstanceAndCluster(t *testing.T) {
	rt := eventsByType(t, "rds/describe-events-instance.xml", "rds/describe-events-cluster.xml")
	got, err := newTestSession(t, rt).Events().Events(context.Background(), threeHours)
	if err != nil {
		t.Fatalf("Events() error = %v", err)
	}
	if n := rt.count(opDescribeEvents); n != 2 {
		t.Fatalf("%d calls, want 2: the instance's and its cluster's (R3 spec T13)", n)
	}
	for _, req := range rt.reqs {
		f := eventsForm(t, req)
		want := map[string]string{"db-instance": "cwdi-test", "db-cluster": "cwdi-test-cluster"}[f.Get("SourceType")]
		if f.Get("SourceIdentifier") != want || want == "" {
			t.Errorf("request for %s %q, want the instance or its cluster", f.Get("SourceType"), f.Get("SourceIdentifier"))
		}
		if f.Get("StartTime") != "2026-12-18T09:00:00Z" || f.Get("EndTime") != "2026-12-18T12:00:00Z" {
			t.Errorf("window %s to %s, want the query's", f.Get("StartTime"), f.Get("EndTime"))
		}
	}
	var fromInstance, fromCluster int
	for i, e := range got.List {
		if i > 0 && e.Time.Before(got.List[i-1].Time) {
			t.Errorf("event %d at %v comes before %v: want oldest first (R3 spec T10)", i, e.Time, got.List[i-1].Time)
		}
		if e.FromCluster {
			fromCluster++
		} else {
			fromInstance++
		}
		if e.Message == "" || e.Time.IsZero() {
			t.Errorf("event %d = %+v, want a time and a message", i, e)
		}
	}
	if fromInstance == 0 || fromCluster == 0 {
		t.Errorf("%d instance and %d cluster events, want both", fromInstance, fromCluster)
	}
	if got.More || got.Partial || got.TooOld {
		t.Errorf("More, Partial, TooOld = %v, %v, %v, want all false", got.More, got.Partial, got.TooOld)
	}
}

func TestEventsNoClusterOneSource(t *testing.T) {
	rt := eventsByType(t, "rds/describe-events-instance.xml", "rds/describe-events-cluster.xml")
	q := threeHours
	q.Cluster = ""
	got, err := newTestSession(t, rt).Events().Events(context.Background(), q)
	if err != nil {
		t.Fatalf("Events() error = %v", err)
	}
	if n := rt.count(opDescribeEvents); n != 1 {
		t.Errorf("%d calls, want 1 for an instance in no cluster", n)
	}
	for _, e := range got.List {
		if e.FromCluster {
			t.Errorf("event %+v is from a cluster", e)
		}
	}
}

// pagedEvents answers each DescribeEvents request with n events a page
// and a Marker, for ever, so only cwdi's cap stops it.
func pagedEvents(n int) *fixtureTransport {
	return &fixtureTransport{respond: func(_ string, req *http.Request) *http.Response {
		var b strings.Builder
		b.WriteString(`<DescribeEventsResponse xmlns="http://rds.amazonaws.com/doc/2014-10-31/"><DescribeEventsResult><Marker>next</Marker><Events>`)
		for i := range n {
			fmt.Fprintf(&b, `<Event><SourceIdentifier>cwdi-test</SourceIdentifier><SourceType>db-instance</SourceType><Message>event %d</Message><EventCategories><EventCategory>notification</EventCategory></EventCategories><Date>2026-12-18T11:%02d:00Z</Date></Event>`, i, i%60)
		}
		b.WriteString(`</Events></DescribeEventsResult></DescribeEventsResponse>`)
		return rdsReply(http.StatusOK, []byte(b.String()))
	}}
}

func TestEventsPagesAndCapsAt1000(t *testing.T) {
	rt := pagedEvents(100)
	got, err := newTestSession(t, rt).Events().Events(context.Background(), threeHours)
	if err != nil {
		t.Fatalf("Events() error = %v", err)
	}
	if len(got.List) != 1000 || !got.More {
		t.Errorf("%d events, More = %v; want 1000 and More (R3 spec T24)", len(got.List), got.More)
	}
	// 1000 from the instance's pages, then one cluster page passes the cap.
	if n := rt.count(opDescribeEvents); n > 11 {
		t.Errorf("%d calls, want paging to stop once past 1000", n)
	}
	if m := eventsForm(t, rt.reqs[1]).Get("Marker"); m != "next" {
		t.Errorf("second call's Marker = %q, want the first page's", m)
	}
}

func TestEventsTooOldMakesNoCall(t *testing.T) {
	rt := pagedEvents(1)
	q := threeHours
	q.Start, q.End = fixedNow.Add(-20*24*time.Hour), fixedNow.Add(-15*24*time.Hour)
	got, err := newTestSession(t, rt).Events().Events(context.Background(), q)
	if err != nil || !got.TooOld || len(got.List) != 0 {
		t.Errorf("Events() = %+v, %v; want TooOld and no events", got, err)
	}
	if n := rt.count(""); n != 0 {
		t.Errorf("%d calls, want none: RDS keeps events 14 days (R3 spec T22)", n)
	}
}

func TestEventsPartlyOld(t *testing.T) {
	rt := pagedEvents(1)
	q := threeHours
	q.Cluster = ""
	q.Start = fixedNow.Add(-20 * 24 * time.Hour)
	got, err := newTestSession(t, rt).Events().Events(context.Background(), q)
	if err != nil {
		t.Fatalf("Events() error = %v", err)
	}
	if !got.Partial || got.TooOld {
		t.Errorf("Partial, TooOld = %v, %v; want a partial list", got.Partial, got.TooOld)
	}
	if s := eventsForm(t, rt.reqs[0]).Get("StartTime"); s != "2026-12-04T12:00:00Z" {
		t.Errorf("StartTime = %s, want 14 days back, all RDS keeps", s)
	}
}

func TestEventsDeniedOnceNotAskedAgain(t *testing.T) {
	denied := readFixture(t, "rds/error-access-denied-events.xml")
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return rdsReply(http.StatusForbidden, denied)
	}}
	ev := newTestSession(t, rt).Events()
	for range 2 {
		_, err := ev.Events(context.Background(), threeHours)
		if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindDenied || e.Action != "rds:DescribeEvents" {
			t.Fatalf("error = %v, want a denial naming rds:DescribeEvents (spec AC22)", err)
		}
	}
	if n := rt.count(""); n != 1 {
		t.Errorf("%d requests, want 1: a denial isn't asked again for the instance (R3 spec T13)", n)
	}
	other := threeHours
	other.InstanceID, other.Cluster = "cwdi-other", ""
	_, _ = ev.Events(context.Background(), other)
	if n := rt.count(""); n != 2 {
		t.Errorf("%d requests after another instance, want 2: the denial is per instance", n)
	}
}

func TestEventErrorsNeverIncludeMessages(t *testing.T) {
	hostile := "\x1b]52;c;cGF5bG9hZA==\x07 secret-host.internal"
	first := true
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		if first {
			first = false
			return rdsReply(http.StatusOK, []byte(`<DescribeEventsResponse xmlns="http://rds.amazonaws.com/doc/2014-10-31/"><DescribeEventsResult><Marker>next</Marker><Events><Event><Message>`+hostile+`</Message><Date>2026-12-18T11:00:00Z</Date></Event></Events></DescribeEventsResult></DescribeEventsResponse>`))
		}
		return rdsReply(http.StatusInternalServerError, readFixture(t, "rds/error-throttling.xml"))
	}}
	q := threeHours
	q.Cluster = ""
	_, err := newTestSession(t, rt).Events().Events(context.Background(), q)
	if err == nil {
		t.Fatal("Events() error = nil, want the second page's failure")
	}
	if strings.Contains(err.Error(), "secret-host") || strings.Contains(err.Error(), "\x1b") {
		t.Errorf("error %q carries an event's message (R3 spec T28)", err)
	}
}
