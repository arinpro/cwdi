package aws

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/aws/smithy-go/encoding/cbor"
)

// asksVCPUs reports whether a load request names the vCPU counter.
func asksVCPUs(t *testing.T, req *http.Request) bool {
	t.Helper()
	qs, _ := piRequest(t, req)["MetricQueries"].(cbor.List)
	for _, q := range qs {
		if m, _ := q.(cbor.Map)["Metric"].(cbor.String); string(m) == metricVCPUs {
			return true
		}
	}
	return false
}

// refusing answers a load request with AWS's unknown-metric refusal (a
// real one, #59) when refuse says so, and with pi/load.json otherwise.
func refusing(t *testing.T, refuse func(req *http.Request) bool) *fixtureTransport {
	t.Helper()
	unknown, load := readFixture(t, "pi/error-unknown-metric.json"), readFixture(t, "pi/load.json")
	return &fixtureTransport{respond: func(_ string, req *http.Request) *http.Response {
		if refuse(req) {
			return piReply(t, http.StatusBadRequest, unknown)
		}
		return piReply(t, http.StatusOK, load)
	}}
}

// withCounter is hour asking for the vCPU counter, within retention.
func withCounter() LoadQuery {
	q := hour
	q.WithVCPUs = true
	q.RetainedFrom = fixedNow.Add(-7 * 24 * time.Hour)
	return q
}

func TestLoadRetriesWithoutARejectedVCPUCounter(t *testing.T) {
	rt := refusing(t, func(req *http.Request) bool { return asksVCPUs(t, req) })
	in := newTestSession(t, rt).Insights()
	got, err := in.Load(context.Background(), withCounter())
	if err != nil {
		t.Fatalf("Load() error = %v, want the retry's answer (R3 spec T26)", err)
	}
	if len(got.Total) == 0 {
		t.Error("Load() has no total, want the retry's load")
	}
	if n := len(rt.reqs); n != 2 || asksVCPUs(t, rt.reqs[1]) {
		t.Fatalf("%d calls, want 2, the second without the counter", n)
	}
	// Not asked again for that instance in the session.
	if _, err := in.Load(context.Background(), withCounter()); err != nil || len(rt.reqs) != 3 || asksVCPUs(t, rt.reqs[2]) {
		t.Errorf("the next load made %d calls in all (err %v), want one more, without the counter", len(rt.reqs), err)
	}
	// Another instance still asks.
	other := withCounter()
	other.ResourceID = "db-OTHER"
	_, _ = in.Load(context.Background(), other)
	if len(rt.reqs) < 4 || !asksVCPUs(t, rt.reqs[3]) {
		t.Errorf("another instance's load didn't ask for the counter: the rejection is per instance")
	}
}

// A call T26 couldn't retry doesn't ask for the counter at all, so its
// rejection is never the counter's (R3 spec T26, as amended): the TUI
// asks EC2 instead, or the next refresh asks again.
func TestLoadAsksForVCPUsOnlyWhereT26CouldRetry(t *testing.T) {
	scoped := Scope{Group: GroupUsers, Key: "app", SupportID: "16397"}
	for _, tc := range []struct {
		name   string
		change func(*LoadQuery)
		asks   bool
	}{
		{"waits, unscoped, within retention", func(*LoadQuery) {}, true},
		{"no counter wanted", func(q *LoadQuery) { q.WithVCPUs = false }, false},
		{"a slice new to the instance", func(q *LoadQuery) { q.Slice = GroupUsers }, false},
		{"a scope, whose filter AWS may refuse", func(q *LoadQuery) { q.Scope = scoped }, false},
		{"a range past retention", func(q *LoadQuery) { q.RetainedFrom = q.Start.Add(time.Minute) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt := piFixture(t, "pi/load.json")
			q := withCounter()
			tc.change(&q)
			if _, err := newTestSession(t, rt).Insights().Load(context.Background(), q); err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if got := asksVCPUs(t, rt.reqs[0]); got != tc.asks {
				t.Errorf("load call asked for the counter = %v, want %v", got, tc.asks)
			}
		})
	}
}

func TestLoadVCPURetryOnlyOnARejection(t *testing.T) {
	throttle := []byte(`{"__type":"ThrottlingException","Message":"Rate exceeded"}`)
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response { return piReply(t, http.StatusBadRequest, throttle) }}
	if _, err := newTestSession(t, rt).Insights().Load(context.Background(), withCounter()); err == nil {
		t.Fatal("Load() succeeded, want the throttle")
	}
	// The SDK's own retries of a throttle still ask for the counter;
	// T26's retry is the one that drops it.
	for i, req := range rt.reqs {
		if !asksVCPUs(t, req) {
			t.Errorf("call %d dropped the counter after a throttle, want no T26 retry", i)
		}
	}
}

func TestLoadVCPURetryOnASliceAnsweredBefore(t *testing.T) {
	refuse := false
	rt := refusing(t, func(req *http.Request) bool { return refuse && asksVCPUs(t, req) })
	in := newTestSession(t, rt).Insights()
	q := withCounter()
	q.Slice = GroupUsers
	q.WithVCPUs = false
	if _, err := in.Load(context.Background(), q); err != nil {
		t.Fatalf("first Load() error = %v", err)
	}
	refuse, q.WithVCPUs = true, true
	if _, err := in.Load(context.Background(), q); err != nil {
		t.Fatalf("Load() error = %v, want the retry's answer: users has answered here before", err)
	}
	if n := len(rt.reqs); n != 3 {
		t.Errorf("%d calls, want 3: the answered slice's refusal retried once", n)
	}
}

func TestLoadVCPURetryRefusedKeepsTheCounterOff(t *testing.T) {
	rt := refusing(t, func(*http.Request) bool { return true })
	in := newTestSession(t, rt).Insights()
	_, err := in.Load(context.Background(), withCounter())
	if !Rejected(err) || len(rt.reqs) != 2 {
		t.Fatalf("Load() = %v after %d calls, want the retry's rejection after 2 (D17 then judges it)", err, len(rt.reqs))
	}
	_, _ = in.Load(context.Background(), withCounter())
	if n := len(rt.reqs); n != 3 || asksVCPUs(t, rt.reqs[2]) {
		t.Errorf("%d calls, want one more without the counter: not asked again in the session", n)
	}
}
