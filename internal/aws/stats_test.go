package aws

import (
	"context"
	"errors"
	"math"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/aws/smithy-go/encoding/cbor"
)

func topSQLCall(t *testing.T, s *Session, engine string) (TopSQL, error) {
	t.Helper()
	return topSQLOf(t, s, "db-X", engine)
}

func topSQLOf(t *testing.T, s *Session, resourceID, engine string) (TopSQL, error) {
	t.Helper()
	return s.Insights().TopSQL(context.Background(), TopSQLQuery{
		ResourceID: resourceID, Engine: engine, Start: fixedNow.Add(-time.Hour), End: fixedNow, Period: time.Minute,
	})
}

// askedStats is the AdditionalMetrics a PI request carried, or nil.
func askedStats(t *testing.T, req *http.Request) []string {
	t.Helper()
	list, ok := piRequest(t, req)["AdditionalMetrics"].(cbor.List)
	if !ok {
		return nil
	}
	var out []string
	for _, v := range list {
		out = append(out, string(v.(cbor.String)))
	}
	return out
}

func TestTopSQLAsksForEngineStatistics(t *testing.T) {
	const p = "db.sql_tokenized.stats."
	tests := []struct {
		engines []string
		want    []string
	}{
		{[]string{"postgres", "aurora-postgresql"}, []string{p + "calls_per_sec.avg", p + "rows_per_sec.avg", p + "avg_latency_per_call.avg"}},
		{[]string{"mysql", "mariadb", "aurora-mysql"}, []string{p + "count_star_per_sec.avg", p + "sum_rows_examined_per_sec.avg", p + "sum_timer_wait_per_call.avg"}},
		{[]string{"oracle-ee", "oracle-se2", "oracle-ee-cdb", "oracle-se2-cdb", "custom-oracle-ee", "custom-oracle-ee-cdb"}, []string{p + "executions_per_sec.avg", p + "rows_processed_per_sec.avg", p + "elapsed_time_per_exec.avg"}},
		{[]string{"sqlserver-ee", "sqlserver-se", "sqlserver-ex", "sqlserver-web", "custom-sqlserver-ee", "custom-sqlserver-se", "custom-sqlserver-web"}, []string{p + "execution_count_per_sec.avg", p + "total_rows_per_sec.avg", p + "total_elapsed_time_per_call.avg"}},
	}
	seen := 0
	for _, tc := range tests {
		for _, engine := range tc.engines {
			t.Run(engine, func(t *testing.T) {
				rt := piFixture(t, "pi/topsql-postgres.json")
				if _, err := topSQLCall(t, newTestSession(t, rt), engine); err != nil {
					t.Fatalf("TopSQL() error = %v", err)
				}
				if got := askedStats(t, rt.reqs[0]); !slices.Equal(got, tc.want) {
					t.Errorf("AdditionalMetrics = %v, want %v", got, tc.want)
				}
			})
			seen++
		}
	}
	if seen != len(engines) {
		t.Errorf("table covers %d engines, cwdi supports %d", seen, len(engines))
	}
}

func TestTopSQLReadsStatistics(t *testing.T) {
	top, err := topSQLCall(t, newTestSession(t, piFixture(t, "pi/topsql-postgres.json")), "postgres")
	if err != nil {
		t.Fatalf("TopSQL() error = %v", err)
	}
	first, second := top.Rows[0], top.Rows[1]
	if want := (Stat{12.5, true}); first.Calls != want {
		t.Errorf("Calls = %+v, want %+v", first.Calls, want)
	}
	if want := (Stat{40, true}); first.Rows != want {
		t.Errorf("Rows = %+v, want %+v", first.Rows, want)
	}
	if want := (Stat{0.75, true}); first.LatencyMS != want {
		t.Errorf("LatencyMS = %+v, want %+v", first.LatencyMS, want)
	}
	// FB3: a statistic missing for one row is unknown; the rest stand.
	if second.Calls != (Stat{3, true}) || second.Rows.Known || second.LatencyMS.Known {
		t.Errorf("second row stats = %+v %+v %+v, want calls 3 and the rest unknown", second.Calls, second.Rows, second.LatencyMS)
	}
}

func TestStatisticMissingOrOddIsUnknown(t *testing.T) {
	const name = "x.avg"
	tests := []struct {
		name string
		m    map[string]float64
		want Stat
	}{
		{"absent", map[string]float64{}, Stat{}},
		{"no map", nil, Stat{}},
		{"NaN", map[string]float64{name: math.NaN()}, Stat{}},
		{"+Inf", map[string]float64{name: math.Inf(1)}, Stat{}},
		{"negative", map[string]float64{name: -1}, Stat{}},
		{"zero", map[string]float64{name: 0}, Stat{0, true}},
		{"huge", map[string]float64{name: 1e12}, Stat{1e12, true}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := statOf(tc.m, name); got != tc.want {
				t.Errorf("statOf() = %+v, want %+v", got, tc.want)
			}
		})
	}
	if got := statOf(map[string]float64{"": 1}, ""); got.Known {
		t.Errorf("statOf with no name = %+v, want unknown: the engine lacks it", got)
	}
}

// rejectStats answers a TopSQL request that carries statistics with
// AWS's InvalidArgumentException, and any other with the fixture.
func rejectStats(t *testing.T, msg string) *fixtureTransport {
	t.Helper()
	body := readFixture(t, "pi/topsql-postgres.json")
	return &fixtureTransport{respond: func(_ string, req *http.Request) *http.Response {
		if askedStats(t, req) != nil {
			return piError(t, http.StatusBadRequest, "InvalidArgumentException", msg)
		}
		return piReply(t, http.StatusOK, body)
	}}
}

func TestRefusedStatisticsRetryOnceThenSkipForTheInstance(t *testing.T) {
	// AWS's wording isn't documented: any refusal counts, since the retry
	// without statistics succeeding is what shows they were the problem.
	for _, msg := range []string{
		"AdditionalMetrics contains an invalid metric",
		"Invalid metric: db.sql_tokenized.stats.rows_per_sec.avg",
		"The requested metric is not valid",
	} {
		t.Run(msg, func(t *testing.T) {
			rt := rejectStats(t, msg)
			s := newTestSession(t, rt)
			top, err := topSQLCall(t, s, "postgres")
			if err != nil {
				t.Fatalf("TopSQL() error = %v, want the retry's rows", err)
			}
			if n := rt.count("DescribeDimensionKeys"); n != 2 || askedStats(t, rt.reqs[1]) != nil {
				t.Fatalf("%d calls, the second asking %v; want 2, the retry without statistics", n, askedStats(t, rt.reqs[1]))
			}
			if r := top.Rows[0]; len(top.Rows) != 2 || r.Calls.Known || r.Rows.Known || r.LatencyMS.Known {
				t.Errorf("rows = %+v, want 2 with no statistics", top.Rows)
			}
			if _, err := topSQLCall(t, s, "postgres"); err != nil {
				t.Fatal(err)
			}
			if n := rt.count("DescribeDimensionKeys"); n != 3 || askedStats(t, rt.reqs[2]) != nil {
				t.Errorf("%d calls; want 3, the next one without statistics and no retry (FB2)", n)
			}
			_, _ = topSQLOf(t, s, "db-OTHER", "postgres") // only what it asks for matters here
			if askedStats(t, rt.reqs[3]) == nil {
				t.Error("another instance of the engine stopped asking for statistics; FB2 remembers per instance")
			}
		})
	}
}

func TestFaultBesidesStatisticsRetriesOnceThenStops(t *testing.T) {
	// Every request fails, with statistics or without: the fault is
	// elsewhere. It's reported, and the instance isn't marked as refusing.
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piError(t, http.StatusBadRequest, "InvalidArgumentException", "StartTime must be before EndTime")
	}}
	s := newTestSession(t, rt)
	for range 2 {
		_, err := topSQLCall(t, s, "postgres")
		if e, ok := errors.AsType[*Error](err); !ok || e.Code != "InvalidArgumentException" {
			t.Fatalf("error = %v, want InvalidArgumentException", err)
		}
	}
	if n := rt.count("DescribeDimensionKeys"); n != 3 || askedStats(t, rt.reqs[2]) == nil {
		t.Errorf("%d calls; want 3: one retry for the instance, then statistics asked for with no retry", n)
	}
}

func TestOtherErrorsAreNotRetried(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piError(t, http.StatusNotFound, "NotFoundException", "no such resource")
	}}
	if _, err := topSQLCall(t, newTestSession(t, rt), "postgres"); err == nil {
		t.Fatal("TopSQL() succeeded; want the error")
	}
	if n := rt.count("DescribeDimensionKeys"); n != 1 {
		t.Errorf("%d calls, want 1: only an invalid argument may be the statistics", n)
	}
}

func TestConcurrentRefusalsRetryOnceInAll(t *testing.T) {
	release := make(chan struct{})
	body := readFixture(t, "pi/topsql-postgres.json")
	rt := &fixtureTransport{respond: func(_ string, req *http.Request) *http.Response {
		if askedStats(t, req) != nil {
			<-release
			return piError(t, http.StatusBadRequest, "InvalidArgumentException", "AdditionalMetrics contains an invalid metric")
		}
		return piReply(t, http.StatusOK, body)
	}}
	s := newTestSession(t, rt)
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if _, err := topSQLCall(t, s, "postgres"); err != nil {
				t.Errorf("TopSQL() error = %v", err)
			}
		})
	}
	waitUntil(t, func() bool { return s.stats.waitingFor() == 5 }) // one asks, five wait
	close(release)
	wg.Wait()
	withStats := 0
	for _, req := range rt.reqs {
		if askedStats(t, req) != nil {
			withStats++
		}
	}
	if n := rt.count("DescribeDimensionKeys"); withStats != 1 || n != 7 {
		t.Errorf("%d calls, %d with statistics; want 7, one refused (FB2: one extra call per engine)", n, withStats)
	}
}

func TestUnrelatedFailureLeavesTheVerdictOpen(t *testing.T) {
	var mu sync.Mutex
	failing := true
	refuse := rejectStats(t, "The requested metric is not valid")
	rt := &fixtureTransport{respond: func(op string, req *http.Request) *http.Response {
		mu.Lock()
		f := failing
		mu.Unlock()
		if f {
			return piError(t, http.StatusNotFound, "NotFoundException", "no such resource")
		}
		return refuse.respond(op, req)
	}}
	s := newTestSession(t, rt)
	_, _ = topSQLCall(t, s, "postgres")
	mu.Lock()
	failing = false
	mu.Unlock()
	if _, err := topSQLCall(t, s, "postgres"); err != nil {
		t.Fatalf("TopSQL() error = %v; want the next call free to find out, and retry", err)
	}
	if n := rt.count("DescribeDimensionKeys"); n != 3 {
		t.Errorf("%d calls; want 3: the failure, then a refusal and its retry", n)
	}
}

func TestRetryFailingForAnotherReasonLeavesTheVerdictOpen(t *testing.T) {
	var mu sync.Mutex
	retries := 0
	refuse := rejectStats(t, "The requested metric is not valid")
	rt := &fixtureTransport{respond: func(op string, req *http.Request) *http.Response {
		if askedStats(t, req) == nil {
			mu.Lock()
			retries++
			first := retries == 1
			mu.Unlock()
			if first { // the first retry fails for an unrelated reason
				return piError(t, http.StatusNotFound, "NotFoundException", "no such resource")
			}
		}
		return refuse.respond(op, req)
	}}
	s := newTestSession(t, rt)
	_, _ = topSQLCall(t, s, "postgres")
	if _, err := topSQLCall(t, s, "postgres"); err != nil {
		t.Fatalf("TopSQL() error = %v; want the next call to retry again and succeed", err)
	}
	if n := rt.count("DescribeDimensionKeys"); n != 4 {
		t.Errorf("%d calls; want 4: refusal, failed retry, refusal, retry", n)
	}
}
