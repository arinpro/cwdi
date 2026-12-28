package aws

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/smithy-go/encoding/cbor"
)

const opListCounters = "ListAvailableResourceMetrics"

// counterPages answers the counter list with the two captured pages, in
// turn by NextToken.
func counterPages(t *testing.T) *fixtureTransport {
	t.Helper()
	p1, p2 := readFixture(t, "pi/counters-page-1.json"), readFixture(t, "pi/counters-page-2.json")
	return &fixtureTransport{respond: func(_ string, req *http.Request) *http.Response {
		if piRequest(t, req)["NextToken"] != nil {
			return piReply(t, http.StatusOK, p2)
		}
		return piReply(t, http.StatusOK, p1)
	}}
}

func TestCounterListPagesAndCaches(t *testing.T) {
	rt := counterPages(t)
	in := newTestSession(t, rt).Insights()
	got := in.CounterList(context.Background(), CounterListQuery{ResourceID: "db-X"})
	if got.ByTable || !got.Names["os.network.rx"] || !got.Names["db.Transactions.xact_commit"] {
		t.Fatalf("CounterList() = %d names, ByTable %v; want both pages' counters", len(got.Names), got.ByTable)
	}
	if n := rt.count(opListCounters); n != 2 {
		t.Errorf("%d calls, want 2: every page", n)
	}
	req := piRequest(t, rt.reqs[0])
	if types, _ := req["MetricTypes"].(cbor.List); len(types) != 2 || types[0] != cbor.String("os") || types[1] != cbor.String("db") {
		t.Errorf("MetricTypes = %v, want os and db", req["MetricTypes"])
	}
	if tok := piRequest(t, rt.reqs[1])["NextToken"]; tok != cbor.String("page-2") {
		t.Errorf("second call's NextToken = %v, want the first page's", tok)
	}
	in.CounterList(context.Background(), CounterListQuery{ResourceID: "db-X"})
	if n := rt.count(opListCounters); n != 2 {
		t.Errorf("%d calls after a second ask, want 2: once per instance per session", n)
	}
	in.CounterList(context.Background(), CounterListQuery{ResourceID: "db-Y"})
	if n := rt.count(opListCounters); n != 4 {
		t.Errorf("%d calls after another instance, want 4", n)
	}
}

func TestCounterListDeniedOnceByTable(t *testing.T) {
	denied := readFixture(t, "pi/error-access-denied.json")
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piReply(t, http.StatusForbidden, denied)
	}}
	in := newTestSession(t, rt).Insights()
	for range 2 {
		if got := in.CounterList(context.Background(), CounterListQuery{ResourceID: "db-X"}); !got.ByTable || !got.Denied || got.Names != nil || got.Err != nil {
			t.Fatalf("CounterList() = %+v, want ByTable and Denied without Err, each time", got)
		}
	}
	if n := rt.count(opListCounters); n != 1 {
		t.Errorf("%d calls, want 1: a denial isn't asked again for the instance", n)
	}
	in.CounterList(context.Background(), CounterListQuery{ResourceID: "db-Y"})
	if n := rt.count(opListCounters); n != 2 {
		t.Errorf("%d calls after another instance, want 2: IAM can scope it per instance", n)
	}
}

func TestCounterListThrottledAskedAgain(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piError(t, http.StatusBadRequest, "ThrottlingException", "Rate exceeded")
	}}
	in := newTestSession(t, rt).Insights()
	if got := in.CounterList(context.Background(), CounterListQuery{ResourceID: "db-X"}); !got.ByTable || got.Denied {
		t.Fatalf("CounterList() = %+v, want ByTable for this call, not Denied", got)
	} else if e, ok := errors.AsType[*Error](got.Err); !ok || e.Kind != KindThrottled {
		t.Errorf("CounterList().Err = %v, want the throttling, so the widgets can name it (T20)", got.Err)
	}
	before := rt.count(opListCounters)
	in.CounterList(context.Background(), CounterListQuery{ResourceID: "db-X"})
	if rt.count(opListCounters) == before {
		t.Error("throttled list not asked again, want it asked on the next call")
	}
}

// piWidget is a widget of n concrete Performance Insights series.
func piWidget(title string, n int) Widget {
	w := Widget{Title: title, Unit: UnitCount}
	for i := range n {
		w.Series = append(w.Series, SeriesSpec{Source: SourcePI, Name: fmt.Sprintf("db.%s.c%d", title, i), Stat: "avg"})
	}
	return w
}

// queried returns each request's metric names, in order.
func queried(t *testing.T, rt *fixtureTransport) [][]string {
	t.Helper()
	out := make([][]string, 0, len(rt.reqs))
	for _, req := range rt.reqs {
		var names []string
		qs, _ := piRequest(t, req)["MetricQueries"].(cbor.List)
		for _, q := range qs {
			names = append(names, string(q.(cbor.Map)["Metric"].(cbor.String)))
		}
		out = append(out, names)
	}
	return out
}

var counterWindow = CountersQuery{ResourceID: "db-X", Start: fixedNow.Add(-time.Hour), End: fixedNow, Period: time.Minute}

func emptyMetrics(t *testing.T) *fixtureTransport {
	t.Helper()
	return &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piReply(t, http.StatusOK, []byte(`{"AlignedStartTime": {"$time": "2026-12-18T11:00:00Z"}, "AlignedEndTime": {"$time": "2026-12-18T12:00:00Z"}, "Identifier": "db-X", "MetricList": []}`))
	}}
}

func TestCountersBatchesToTheLimit(t *testing.T) {
	rt := emptyMetrics(t)
	q := counterWindow
	// 20 is over the limit on its own: a full 15 and a 5. Largest first,
	// each into the first request with room: 15; 6 + 6; 5 + 4. Table
	// order alone would take 4 requests (12, 4, 15, 5).
	q.Widgets = []Widget{piWidget("a", 6), piWidget("b", 6), piWidget("c", 4), freeMemory, piWidget("d", 20)}
	if _, err := newTestSession(t, rt).Insights().Counters(context.Background(), q); err != nil {
		t.Fatalf("Counters() error = %v", err)
	}
	got := queried(t, rt)
	sizes := make([]int, len(got))
	for i, b := range got {
		sizes[i] = len(b)
	}
	if want := []int{15, 12, 9}; !slices.Equal(sizes, want) {
		t.Errorf("batch sizes = %v, want %v: whole widgets packed first-fit, largest first, to %d", sizes, want, counterBatch)
	}
	if got[0][0] != "db.d.c0.avg" || got[1][0] != "db.a.c0.avg" || got[2][5] != "db.c.c0.avg" {
		t.Errorf("names = %q; want each counter with its statistic, largest pieces first", got)
	}
	for _, b := range got {
		for _, n := range b {
			if n == "FreeableMemory.Average" || strings.HasPrefix(n, "FreeableMemory") {
				t.Errorf("CloudWatch's %q sent to Performance Insights", n)
			}
		}
	}
}

func TestCountersReadsEachSeries(t *testing.T) {
	rt := piFixture(t, "pi/counter-metrics.json")
	q := counterWindow
	q.Widgets = []Widget{network}
	got, err := newTestSession(t, rt).Insights().Counters(context.Background(), q)
	if err != nil {
		t.Fatalf("Counters() error = %v", err)
	}
	for _, key := range []string{"os.network.tx.avg", "os.network.rx.avg"} {
		if len(got.Series[key]) == 0 {
			t.Errorf("Series[%q] is empty, want the captured points", key)
		}
	}
	req := piRequest(t, rt.reqs[0])
	if req["PeriodAlignment"] != cbor.String("START_TIME") || req["PeriodInSeconds"] == nil {
		t.Errorf("request = %v, want the period and start-aligned points, as the load chart's", req)
	}
}

func TestCountersKeepsGapsMissing(t *testing.T) {
	rt := piFixture(t, "pi/counter-metrics.json")
	q := counterWindow
	q.Widgets = []Widget{network}
	got, err := newTestSession(t, rt).Insights().Counters(context.Background(), q)
	if err != nil {
		t.Fatalf("Counters() error = %v", err)
	}
	if !slices.ContainsFunc(got.Series["os.network.tx.avg"], func(p Point) bool { return p.Missing }) {
		t.Error("no Missing point in tx, want the fixture's gap kept Missing")
	}
}

func TestCountersRejectedBatchNotResent(t *testing.T) {
	unknown := readFixture(t, "pi/error-unknown-metric.json")
	rt := &fixtureTransport{respond: func(_ string, req *http.Request) *http.Response {
		qs, _ := piRequest(t, req)["MetricQueries"].(cbor.List)
		if strings.HasPrefix(string(qs[0].(cbor.Map)["Metric"].(cbor.String)), "db.c.") {
			return piReply(t, http.StatusBadRequest, unknown)
		}
		return emptyMetrics(t).respond("", req)
	}}
	q := counterWindow
	q.Widgets = []Widget{piWidget("a", 6), piWidget("b", 6), piWidget("c", 4)}
	in := newTestSession(t, rt).Insights()
	for i := range 2 {
		got, err := in.Counters(context.Background(), q)
		if err != nil {
			t.Fatalf("call %d: Counters() error = %v, want the other batch's data", i, err)
		}
		if !slices.Equal(got.Rejected, []int{2}) {
			t.Errorf("call %d: Rejected = %v, want [2], the widget in the rejected batch", i, got.Rejected)
		}
	}
	if n := rt.count("GetResourceMetrics"); n != 3 {
		t.Errorf("%d calls, want 3: the rejected batch isn't sent again", n)
	}
	q.ResourceID = "db-Y"
	if _, err := in.Counters(context.Background(), q); err != nil {
		t.Fatalf("Counters() for another instance error = %v", err)
	}
	if n := rt.count("GetResourceMetrics"); n != 5 {
		t.Errorf("%d calls after another instance, want 5: the memory is per instance", n)
	}
}

func TestCountersDeniedIsTheError(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piError(t, http.StatusBadRequest, "AccessDeniedException", "")
	}}
	q := counterWindow
	q.Widgets = []Widget{network}
	_, err := newTestSession(t, rt).Insights().Counters(context.Background(), q)
	if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindDenied {
		t.Errorf("Counters() error = %v, want the denial", err)
	}
}

func TestCountersNoPISeriesNoCall(t *testing.T) {
	rt := emptyMetrics(t)
	q := counterWindow
	q.Widgets = []Widget{freeMemory}
	if _, err := newTestSession(t, rt).Insights().Counters(context.Background(), q); err != nil || rt.count("") != 0 {
		t.Errorf("Counters() = %v with %d calls, want no call for CloudWatch-only widgets", err, rt.count(""))
	}
}

func TestCountersOtherBatchesStillReturn(t *testing.T) {
	unknown := readFixture(t, "pi/error-unknown-metric.json")
	rt := &fixtureTransport{respond: func(_ string, req *http.Request) *http.Response {
		qs, _ := piRequest(t, req)["MetricQueries"].(cbor.List)
		if strings.HasPrefix(string(qs[0].(cbor.Map)["Metric"].(cbor.String)), "db.a.") {
			return piReply(t, http.StatusBadRequest, unknown)
		}
		return piReply(t, http.StatusOK, []byte(`{"AlignedStartTime": {"$time": "2026-12-18T11:00:00Z"}, "AlignedEndTime": {"$time": "2026-12-18T12:00:00Z"}, "Identifier": "db-X",
			"MetricList": [{"Key": {"Metric": "db.c.c0.avg"}, "DataPoints": [{"Timestamp": {"$time": "2026-12-18T11:59:00Z"}, "Value": 1.5}]}]}`))
	}}
	q := counterWindow
	// a and b fill the first batch, which AWS rejects; c is the second.
	q.Widgets = []Widget{piWidget("a", 6), piWidget("b", 6), piWidget("c", 4)}
	got, err := newTestSession(t, rt).Insights().Counters(context.Background(), q)
	if err != nil {
		t.Fatalf("Counters() error = %v, want the other batch's data", err)
	}
	if !slices.Equal(got.Rejected, []int{0, 1}) {
		t.Errorf("Rejected = %v, want [0 1], the widgets in the rejected batch", got.Rejected)
	}
	if !slices.ContainsFunc(got.Series["db.c.c0.avg"], func(p Point) bool { return !p.Missing && p.Value == 1.5 }) {
		t.Errorf("Series[db.c.c0.avg] = %v, want the second batch's point after the first was rejected", got.Series["db.c.c0.avg"])
	}
}

func TestCounterListIsACopy(t *testing.T) {
	in := newTestSession(t, counterPages(t)).Insights()
	first := in.CounterList(context.Background(), CounterListQuery{ResourceID: "db-X"})
	clear(first.Names)
	if again := in.CounterList(context.Background(), CounterListQuery{ResourceID: "db-X"}); len(again.Names) == 0 {
		t.Error("a caller's change to Names reached the session's cache")
	}
}

func TestCountersOtherRefusalsNotRemembered(t *testing.T) {
	for name, reply := range map[string]string{
		// A customer-managed key's denial comes as InvalidArgumentException
		// (captured in #37), and so may a window AWS refuses.
		"key denied":     string(readFixture(t, "pi/error-kms-decrypt.json")),
		"window refused": `{"__type": "InvalidArgumentException", "Message": "The specified StartTime is out of range"}`,
		// Only InvalidArgumentException is the captured refusal of a name.
		"other code": `{"__type": "com.amazon.coral.validate#ValidationException", "message": "The specified metric is not a known metric"}`,
	} {
		t.Run(name, func(t *testing.T) {
			rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
				return piReply(t, http.StatusBadRequest, []byte(reply))
			}}
			q := counterWindow
			q.Widgets = []Widget{network}
			in := newTestSession(t, rt).Insights()
			for range 2 {
				if got, err := in.Counters(context.Background(), q); err == nil || len(got.Rejected) != 0 {
					t.Fatalf("Counters() = %v, %v; want the error, no widget rejected", got, err)
				}
			}
			if n := rt.count("GetResourceMetrics"); n != 2 {
				t.Errorf("%d calls, want 2: only an unknown counter marks the batch for the session", n)
			}
		})
	}
}

func TestCountersScalesKilobytes(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piReply(t, http.StatusOK, []byte(`{"AlignedStartTime": {"$time": "2026-12-18T11:00:00Z"}, "AlignedEndTime": {"$time": "2026-12-18T12:00:00Z"}, "Identifier": "db-X",
			"MetricList": [{"Key": {"Metric": "os.swap.free.avg"}, "DataPoints": [{"Timestamp": {"$time": "2026-12-18T11:58:00Z"}, "Value": 2}, {"Timestamp": {"$time": "2026-12-18T11:59:00Z"}}]},
			               {"Key": {"Metric": "os.network.rx.avg"}, "DataPoints": [{"Timestamp": {"$time": "2026-12-18T11:59:00Z"}, "Value": 2}]}]}`))
	}}
	q := counterWindow
	q.Widgets = []Widget{{Title: "Swap", Unit: UnitBytes, Series: kilobytes("os.swap.free")}, network}
	got, err := newTestSession(t, rt).Insights().Counters(context.Background(), q)
	if err != nil {
		t.Fatalf("Counters() error = %v", err)
	}
	if swap := got.Series["os.swap.free.avg"]; len(swap) != 2 || swap[0].Value != 2048 || !swap[1].Missing {
		t.Errorf("swap = %v, want 2 KB as 2048 bytes and the gap still Missing", swap)
	}
	if rx := got.Series["os.network.rx.avg"]; len(rx) != 1 || rx[0].Value != 2 {
		t.Errorf("rx = %v, want an unscaled counter as AWS gave it", rx)
	}
}

// Each family's real table, expanded by its real list, takes the fewest
// calls 15 queries a request allow (T13).
func TestCountersPacksEachTableInFewestCalls(t *testing.T) {
	for _, family := range telemetryFamilies {
		t.Run(family, func(t *testing.T) {
			rt := emptyMetrics(t)
			q := counterWindow
			q.Widgets = Expand(WidgetsFor(familyEngines[family]), realCounters(t, family))
			n := 0
			for _, w := range q.Widgets {
				for _, s := range w.Series {
					if s.Source == SourcePI {
						n++
					}
				}
			}
			if _, err := newTestSession(t, rt).Insights().Counters(context.Background(), q); err != nil {
				t.Fatalf("Counters() error = %v", err)
			}
			if got, want := rt.count("GetResourceMetrics"), (n+counterBatch-1)/counterBatch; got != want {
				t.Errorf("%d calls for %d series, want %d", got, n, want)
			}
		})
	}
}

func TestCounterListWithoutOSCountersAskedAgain(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piReply(t, http.StatusOK, []byte(`{"Metrics": [{"Metric": "db.SQL.Queries", "Unit": "Queries per second"}]}`))
	}}
	in := newTestSession(t, rt).Insights()
	for range 2 {
		if got := in.CounterList(context.Background(), CounterListQuery{ResourceID: "db-X"}); got.ByTable || !got.Names["db.SQL.Queries"] {
			t.Fatalf("CounterList() = %+v, want the list as AWS gave it", got)
		}
	}
	if n := rt.count(opListCounters); n != 2 {
		t.Errorf("%d calls, want 2: a list with no OS counters yet isn't kept", n)
	}
}
