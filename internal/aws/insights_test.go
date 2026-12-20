package aws

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/smithy-go/encoding/cbor"
)

// piRequest decodes the CBOR body of a Performance Insights request, so
// tests can check what cwdi asked for.
func piRequest(t *testing.T, req *http.Request) cbor.Map {
	t.Helper()
	v, err := cbor.Decode(bodyOf(req))
	if err != nil {
		t.Fatalf("request is not CBOR: %v", err)
	}
	m, ok := v.(cbor.Map)
	if !ok {
		t.Fatalf("request is %T, want a CBOR map", v)
	}
	return m
}

func cborTime(t *testing.T, v cbor.Value) time.Time {
	t.Helper()
	tm, err := cbor.AsTime(v)
	if err != nil {
		t.Fatalf("not a timestamp: %v", err)
	}
	return tm.UTC()
}

func cborInt(t *testing.T, v cbor.Value) int64 {
	t.Helper()
	n, err := cbor.AsInt64(v)
	if err != nil {
		t.Fatalf("not an integer: %v", err)
	}
	return n
}

// piFixture answers every PI request with the named JSON fixture and keeps
// each request body for inspection.
func piFixture(t *testing.T, name string) *fixtureTransport {
	t.Helper()
	body := readFixture(t, name)
	return &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piReply(t, http.StatusOK, body)
	}}
}

var hour = LoadQuery{ResourceID: "db-ABCDEFGHIJKLMNOPQRSTUVWXYZ", Span: time.Hour, Period: time.Minute}

func TestLoadAsksForTotalAndTopTenWaitsInOneCall(t *testing.T) {
	rt := piFixture(t, "pi/load.json")
	if _, err := newTestSession(t, rt).Insights().Load(context.Background(), hour); err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if n := rt.count(""); n != 1 {
		t.Fatalf("%d calls, want 1 GetResourceMetrics (AC9)", n)
	}
	req := piRequest(t, rt.reqs[0])
	queries, _ := req["MetricQueries"].(cbor.List)
	if len(queries) != 2 {
		t.Fatalf("%d metric queries, want 2 (total, by wait)", len(queries))
	}
	byWait := queries[1].(cbor.Map)["GroupBy"].(cbor.Map)
	if g := byWait["Group"].(cbor.String); g != "db.wait_event" {
		t.Errorf("GroupBy = %q, want db.wait_event", g)
	}
	if l := cborInt(t, byWait["Limit"]); l != 10 {
		t.Errorf("Limit = %d, want 10 (AC6)", l)
	}
}

func TestLoadEndsAtInjectedNowAndDropsFuturePoints(t *testing.T) {
	rt := piFixture(t, "pi/load.json")
	got, err := newTestSession(t, rt).Insights().Load(context.Background(), hour)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	req := piRequest(t, rt.reqs[0])
	if end := cborTime(t, req["EndTime"]); !end.Equal(fixedNow) {
		t.Errorf("EndTime = %v, want the injected now %v (F13)", end, fixedNow)
	}
	if start := cborTime(t, req["StartTime"]); !start.Equal(fixedNow.Add(-time.Hour)) {
		t.Errorf("StartTime = %v, want now - 1h", start)
	}
	if p := cborInt(t, req["PeriodInSeconds"]); p != 60 {
		t.Errorf("PeriodInSeconds = %d, want 60", p)
	}
	for _, p := range got.Total {
		if p.Time.After(fixedNow) {
			t.Errorf("kept a point at %v, after now", p.Time)
		}
	}
	if len(got.Total) != 3 {
		t.Errorf("%d total points, want 3 (the future one dropped)", len(got.Total))
	}
}

func TestLoadKeepsMissingPointsAsGaps(t *testing.T) {
	got, err := newTestSession(t, piFixture(t, "pi/load.json")).Insights().Load(context.Background(), hour)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	gap := got.Total[1]
	if !gap.Missing || gap.Value != 0 {
		t.Errorf("second point = %+v, want a missing point, not a zero (F5)", gap)
	}
}

func TestLoadSplitsByWaitWithOther(t *testing.T) {
	got, err := newTestSession(t, piFixture(t, "pi/load.json")).Insights().Load(context.Background(), hour)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	names := make([]string, 0, len(got.ByWait))
	for _, s := range got.ByWait {
		names = append(names, s.Wait)
	}
	if !slices.Equal(names, []string{"CPU", "IO:DataFileRead"}) {
		t.Errorf("waits = %v, want [CPU IO:DataFileRead]", names)
	}
	// First point: total 3.0, waits 2.0 + 0.5, so "other" is 0.5.
	if o := got.Other[0]; o.Missing || math.Abs(o.Value-0.5) > 1e-9 {
		t.Errorf("other[0] = %+v, want 0.5", o)
	}
	if !got.Other[1].Missing {
		t.Errorf("other[1] = %+v, want missing where the total is missing", got.Other[1])
	}
}

func TestLoadAsksForVCPUsOnlyWhenTold(t *testing.T) {
	rt := piFixture(t, "pi/load.json")
	q := hour
	q.WithVCPUs = true
	got, err := newTestSession(t, rt).Insights().Load(context.Background(), q)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if n := len(piRequest(t, rt.reqs[0])["MetricQueries"].(cbor.List)); n != 3 {
		t.Errorf("%d metric queries with vCPUs, want 3 in the same call (ADR 0010)", n)
	}
	if len(got.VCPUs) != 3 || got.VCPUs[0].Value != 8 {
		t.Errorf("VCPUs = %+v, want 3 points of 8", got.VCPUs)
	}
}

func TestTopSQLMapsEachEngineFixture(t *testing.T) {
	tests := []struct{ engine, first string }{
		{"aurora-postgresql", "SELECT * FROM orders WHERE customer_id = $1"},
		{"aurora-mysql", "SELECT `id`, `total` FROM `orders` WHERE `status` = ?"},
		{"postgres", "SELECT count ( * ) FROM sessions WHERE expires_at < $1"},
		{"mysql", "SELECT * FROM `users` WHERE `email` = ?"},
		{"mariadb", "SELECT `sku` FROM `stock` WHERE `qty` < ?"},
		{"oracle-ee", "SELECT order_id FROM orders WHERE ROWNUM <= :1"},
		{"sqlserver-se", "SELECT TOP ( @P0 ) id FROM dbo.orders WHERE status = @P1"},
	}
	for _, tc := range tests {
		t.Run(tc.engine, func(t *testing.T) {
			rt := piFixture(t, "pi/topsql-"+tc.engine+".json")
			got, err := newTestSession(t, rt).Insights().TopSQL(context.Background(), TopSQLQuery{
				ResourceID: "db-X", Engine: tc.engine, Span: time.Hour, Period: time.Minute,
			})
			if err != nil {
				t.Fatalf("TopSQL() error = %v", err)
			}
			if len(got.Rows) != 2 || got.Rows[0].Text != tc.first || got.Rows[0].ID == "" {
				t.Fatalf("rows = %+v, want 2 with the first %q", got.Rows, tc.first)
			}
			if r := got.Rows[0]; r.Total != 2.5 || len(r.ByWait) != 2 || r.ByWait[0] != 1.5 {
				t.Errorf("first row = %+v, want total 2.5 split [1.5 1]", r)
			}
			if !slices.Equal(got.Waits, []string{"CPU", "IO:DataFileRead"}) {
				t.Errorf("waits = %v, want [CPU IO:DataFileRead]", got.Waits)
			}
		})
	}
}

func TestTopSQLAsksForAtMost25AndSplitsByWait(t *testing.T) {
	rt := piFixture(t, "pi/topsql-postgres.json")
	_, err := newTestSession(t, rt).Insights().TopSQL(context.Background(), TopSQLQuery{
		ResourceID: "db-X", Engine: "postgres", Span: time.Hour, Period: time.Minute,
	})
	if err != nil {
		t.Fatalf("TopSQL() error = %v", err)
	}
	if n := rt.count("DescribeDimensionKeys"); n != 1 {
		t.Fatalf("%d calls, want 1 DescribeDimensionKeys (AC9)", n)
	}
	req := piRequest(t, rt.reqs[0])
	if m := cborInt(t, req["MaxResults"]); m != 25 {
		t.Errorf("MaxResults = %d, want 25 (AC10)", m)
	}
	group := req["GroupBy"].(cbor.Map)
	if g := group["Group"].(cbor.String); g != "db.sql_tokenized" {
		t.Errorf("GroupBy = %q, want db.sql_tokenized", g)
	}
	if p := req["PartitionBy"].(cbor.Map)["Group"].(cbor.String); p != "db.wait_event" {
		t.Errorf("PartitionBy = %q, want db.wait_event (the split needs no extra call)", p)
	}
}

func TestTopSQLReportsTheWindowItsRowsCover(t *testing.T) {
	rt := piFixture(t, "pi/topsql-postgres.json")
	top, err := newTestSession(t, rt).Insights().TopSQL(context.Background(), TopSQLQuery{
		ResourceID: "db-X", Engine: "postgres", Span: time.Hour, Period: time.Minute,
	})
	if err != nil {
		t.Fatalf("TopSQL() error = %v", err)
	}
	req := piRequest(t, rt.reqs[0])
	if start := cborTime(t, req["StartTime"]); !top.Start.Equal(start) {
		t.Errorf("TopSQL.Start = %v, want the start it asked for, %v", top.Start, start)
	}
	if end := cborTime(t, req["EndTime"]); !top.End.Equal(end) {
		t.Errorf("TopSQL.End = %v, want the end it asked for, %v", top.End, end)
	}
}

func TestTopSQLRefusesAnUnsupportedEngine(t *testing.T) {
	rt := &fixtureTransport{}
	_, err := newTestSession(t, rt).Insights().TopSQL(context.Background(), TopSQLQuery{ResourceID: "db-X", Engine: "docdb", Span: time.Hour})
	if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindUnsupported || rt.count("") != 0 {
		t.Fatalf("TopSQL(docdb) = %v after %d calls, want KindUnsupported and no call", err, rt.count(""))
	}
}

func TestExampleSQLAsksForTheHeaviestStatementOfTheDigest(t *testing.T) {
	body := []byte(`{"Keys":[{"Dimensions":{"db.sql.id":"S1"},"Total":0.5}]}`)
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response { return piReply(t, http.StatusOK, body) }}
	// The rows were fetched earlier: the lookup must use their window,
	// not one rebuilt from the clock when Enter is pressed.
	start, end := fixedNow.Add(-2*time.Hour), fixedNow.Add(-90*time.Minute)
	got, err := newTestSession(t, rt).Insights().ExampleSQL(context.Background(), ExampleQuery{
		ResourceID: "db-X", TokenizedID: "T1", Start: start, End: end, Period: time.Minute,
	})
	if err != nil || got != "S1" {
		t.Fatalf("ExampleSQL() = %q, %v; want S1", got, err)
	}
	if n := rt.count(""); n != 1 {
		t.Fatalf("%d calls, want 1 (AC9)", n)
	}
	req := piRequest(t, rt.reqs[0])
	group := req["GroupBy"].(cbor.Map)
	if g := group["Group"].(cbor.String); g != "db.sql" {
		t.Errorf("GroupBy = %q, want db.sql: only it has full text (AC12)", g)
	}
	if l := cborInt(t, group["Limit"]); l != 1 {
		t.Errorf("GroupBy.Limit = %d, want 1: the heaviest statement only", l)
	}
	if dims := group["Dimensions"].(cbor.List); len(dims) != 1 || dims[0].(cbor.String) != "db.sql.id" {
		t.Errorf("GroupBy.Dimensions = %v, want only db.sql.id: the text comes from GetDimensionKeyDetails", dims)
	}
	if m := cborInt(t, req["MaxResults"]); m != 1 {
		t.Errorf("MaxResults = %d, want 1", m)
	}
	if f := req["Filter"].(cbor.Map); len(f) != 1 || f["db.sql.tokenized_id"].(cbor.String) != "T1" {
		t.Errorf("Filter = %v, want db.sql.tokenized_id = T1", f)
	}
	if _, ok := req["PartitionBy"]; ok {
		t.Error("asked for a wait split the detail doesn't draw")
	}
	if got := cborTime(t, req["StartTime"]); !got.Equal(start) {
		t.Errorf("StartTime = %v, want the rows' start %v", got, start)
	}
	if got := cborTime(t, req["EndTime"]); !got.Equal(end) {
		t.Errorf("EndTime = %v, want the rows' end %v, not now", got, end)
	}
	if p := cborInt(t, req["PeriodInSeconds"]); p != 60 {
		t.Errorf("PeriodInSeconds = %d, want 60", p)
	}
}

func TestExampleSQLKeepsAnOldSevenDayWindowInsideRetention(t *testing.T) {
	body := []byte(`{"Keys":[]}`)
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response { return piReply(t, http.StatusOK, body) }}
	// Rows fetched with --window 7d two hours ago, with no refresh since:
	// their start is now past retention.
	start, end := fixedNow.Add(-2*time.Hour-(retention-time.Hour)), fixedNow.Add(-2*time.Hour)
	_, err := newTestSession(t, rt).Insights().ExampleSQL(context.Background(), ExampleQuery{
		ResourceID: "db-X", TokenizedID: "T1", Start: start, End: end, Period: time.Hour,
	})
	if err != nil {
		t.Fatalf("ExampleSQL() error = %v", err)
	}
	req := piRequest(t, rt.reqs[0])
	if got, want := cborTime(t, req["StartTime"]), fixedNow.Add(-(retention - time.Hour)); !got.Equal(want) {
		t.Errorf("StartTime = %v, want %v: one period inside retention, or Performance Insights refuses it", got, want)
	}
	if got := cborTime(t, req["EndTime"]); !got.Equal(end) {
		t.Errorf("EndTime = %v, want the rows' end %v", got, end)
	}
}

func TestExampleSQLWithNoStatementInTheWindowIsEmpty(t *testing.T) {
	body := []byte(`{"Keys":[]}`)
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response { return piReply(t, http.StatusOK, body) }}
	got, err := newTestSession(t, rt).Insights().ExampleSQL(context.Background(), ExampleQuery{ResourceID: "db-X", TokenizedID: "T1", Start: fixedNow.Add(-time.Hour), End: fixedNow})
	if err != nil || got != "" {
		t.Fatalf("ExampleSQL() = %q, %v; want no statement and no error", got, err)
	}
}

func TestExampleSQLWithoutADigestMakesNoCall(t *testing.T) {
	rt := &fixtureTransport{}
	got, err := newTestSession(t, rt).Insights().ExampleSQL(context.Background(), ExampleQuery{ResourceID: "db-X", Start: fixedNow.Add(-time.Hour), End: fixedNow})
	if got != "" || err != nil || rt.count("") != 0 {
		t.Fatalf("ExampleSQL(no digest) = %q, %v after %d calls; want none and no call: an empty filter could name another digest's statement", got, err, rt.count(""))
	}
}

func TestExampleSQLDenialNamesTheAction(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piError(t, http.StatusBadRequest, "NotAuthorizedException", "is not authorized to perform: pi:DescribeDimensionKeys")
	}}
	_, err := newTestSession(t, rt).Insights().ExampleSQL(context.Background(), ExampleQuery{ResourceID: "db-X", TokenizedID: "T1", Start: fixedNow.Add(-time.Hour), End: fixedNow})
	if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindDenied || e.Op != "pi:DescribeDimensionKeys" || e.Action != "pi:DescribeDimensionKeys" {
		t.Fatalf("error = %v, want a denial naming pi:DescribeDimensionKeys (AC22)", err)
	}
}

func TestSQLTextReportsStatus(t *testing.T) {
	tests := []struct {
		status        string
		wantTruncated bool
	}{
		{"AVAILABLE", false},
		{"AVAILABLE_PARTIAL_DATA", true},
		{"PROCESSING", false},
	}
	for _, tc := range tests {
		t.Run(tc.status, func(t *testing.T) {
			body := []byte(`{"Dimensions":[{"Dimension":"db.sql.statement","Status":"` + tc.status + `","Value":"SELECT 1"}]}`)
			rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response { return piReply(t, http.StatusOK, body) }}
			got, err := newTestSession(t, rt).Insights().SQLText(context.Background(), SQLTextQuery{ResourceID: "db-X", SQLID: "ABC"})
			if err != nil {
				t.Fatalf("SQLText() error = %v", err)
			}
			if got.Status != tc.status || got.Truncated != tc.wantTruncated || got.Text != "SELECT 1" {
				t.Errorf("SQLText() = %+v, want status %s truncated %v", got, tc.status, tc.wantTruncated)
			}
			req := piRequest(t, rt.reqs[0])
			if g := req["Group"].(cbor.String); g != "db.sql" {
				t.Errorf("Group = %q, want db.sql", g)
			}
			if id := req["GroupIdentifier"].(cbor.String); id != "ABC" {
				t.Errorf("GroupIdentifier = %q, want ABC", id)
			}
		})
	}
}

func TestViewMakesOneLoadCallAndOneTopSQLCall(t *testing.T) {
	load := readFixture(t, "pi/load.json")
	top := readFixture(t, "pi/topsql-postgres.json")
	rt := &fixtureTransport{respond: func(op string, _ *http.Request) *http.Response {
		if op == "GetResourceMetrics" {
			return piReply(t, http.StatusOK, load)
		}
		return piReply(t, http.StatusOK, top)
	}}
	in := newTestSession(t, rt).Insights()
	if _, err := in.Load(context.Background(), hour); err != nil {
		t.Fatal(err)
	}
	if _, err := in.TopSQL(context.Background(), TopSQLQuery{ResourceID: "db-X", Engine: "postgres", Span: time.Hour, Period: time.Minute}); err != nil {
		t.Fatal(err)
	}
	if a, b, all := rt.count("GetResourceMetrics"), rt.count("DescribeDimensionKeys"), rt.count(""); a != 1 || b != 1 || all != 2 {
		t.Errorf("calls: %d load, %d top SQL, %d in all; want 1, 1, 2 (AC9)", a, b, all)
	}
}

func TestInsightsErrorsAreClassified(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piError(t, http.StatusBadRequest, "NotAuthorizedException", "is not authorized to perform: pi:DescribeDimensionKeys")
	}}
	_, err := newTestSession(t, rt).Insights().TopSQL(context.Background(), TopSQLQuery{ResourceID: "db-X", Engine: "mysql", Span: time.Hour})
	if e, ok := errors.AsType[*Error](err); !ok || e.Action != "pi:DescribeDimensionKeys" {
		t.Fatalf("error = %v, want a denial naming pi:DescribeDimensionKeys", err)
	}
}

func TestLoadAsksForStartAlignedPoints(t *testing.T) {
	rt := piFixture(t, "pi/load.json")
	if _, err := newTestSession(t, rt).Insights().Load(context.Background(), hour); err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	// The API defaults to END_TIME; Point.Time is the start of its period,
	// and end-aligned stamps would put the newest point after now.
	if a, _ := piRequest(t, rt.reqs[0])["PeriodAlignment"].(cbor.String); a != "START_TIME" {
		t.Errorf("PeriodAlignment = %q, want START_TIME", a)
	}
}

func TestSevenDayWindowStartsInsideRetention(t *testing.T) {
	week := 7 * 24 * time.Hour
	wantStart := fixedNow.Add(-week + time.Hour) // one period inside the API's 7-day limit
	t.Run("load", func(t *testing.T) {
		rt := piFixture(t, "pi/load.json")
		q := hour
		q.Span, q.Period = week, time.Hour
		if _, err := newTestSession(t, rt).Insights().Load(context.Background(), q); err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if start := cborTime(t, piRequest(t, rt.reqs[0])["StartTime"]); !start.Equal(wantStart) {
			t.Errorf("StartTime = %v, want %v", start, wantStart)
		}
	})
	t.Run("top SQL", func(t *testing.T) {
		rt := piFixture(t, "pi/topsql-postgres.json")
		q := TopSQLQuery{ResourceID: "db-X", Engine: "postgres", Span: week, Period: time.Hour}
		if _, err := newTestSession(t, rt).Insights().TopSQL(context.Background(), q); err != nil {
			t.Fatalf("TopSQL() error = %v", err)
		}
		if start := cborTime(t, piRequest(t, rt.reqs[0])["StartTime"]); !start.Equal(wantStart) {
			t.Errorf("StartTime = %v, want %v", start, wantStart)
		}
	})
}

func TestShortWindowIsNotClamped(t *testing.T) {
	rt := piFixture(t, "pi/load.json")
	if _, err := newTestSession(t, rt).Insights().Load(context.Background(), hour); err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if start := cborTime(t, piRequest(t, rt.reqs[0])["StartTime"]); !start.Equal(fixedNow.Add(-time.Hour)) {
		t.Errorf("StartTime = %v, want now - 1h", start)
	}
}

func TestLoadAsksForEverySeriesInOnePage(t *testing.T) {
	rt := piFixture(t, "pi/load.json")
	q := hour
	q.WithVCPUs = true
	if _, err := newTestSession(t, rt).Insights().Load(context.Background(), q); err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	// total + 10 waits + vCPUs = 12 series.
	if m := cborInt(t, piRequest(t, rt.reqs[0])["MaxResults"]); m < 12 {
		t.Errorf("MaxResults = %d, want room for all 12 series (AC9: one call)", m)
	}
}

func TestLoadWithAnotherPageIsAnError(t *testing.T) {
	var doc map[string]any
	if err := json.Unmarshal(readFixture(t, "pi/load.json"), &doc); err != nil {
		t.Fatal(err)
	}
	doc["NextToken"] = "more"
	body, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response { return piReply(t, http.StatusOK, body) }}
	_, err = newTestSession(t, rt).Insights().Load(context.Background(), hour)
	if err == nil {
		t.Fatal("Load() succeeded with series left on a second page, want an error, not a partial chart")
	}
	if n := rt.count(""); n != 1 {
		t.Errorf("%d calls, want 1 (AC9)", n)
	}
}

func TestRequestsNeverCarryStatementText(t *testing.T) {
	// AC20: AWS's error messages reach the screen inside an Error, so
	// what cwdi sends must hold no SQL that AWS could echo back. Every
	// answer below carries statement text; no request may.
	const secret = "zqsecret41"
	keys := []byte(`{"Keys":[{"Dimensions":{"db.sql_tokenized.id":"T1","db.sql_tokenized.statement":"SELECT ? FROM t WHERE c = '` + secret + `'",` +
		`"db.sql.id":"S1","db.sql.statement":"SELECT 1 FROM t WHERE c = '` + secret + `'"},"Total":0.5}]}`)
	text := []byte(`{"Dimensions":[{"Dimension":"db.sql.statement","Status":"AVAILABLE","Value":"SELECT 1 FROM t WHERE c = '` + secret + `'"}]}`)
	rt := &fixtureTransport{respond: func(op string, _ *http.Request) *http.Response {
		if op == "GetDimensionKeyDetails" {
			return piReply(t, http.StatusOK, text)
		}
		return piReply(t, http.StatusOK, keys)
	}}
	in := newTestSession(t, rt).Insights()
	ctx := context.Background()
	top, err := in.TopSQL(ctx, TopSQLQuery{ResourceID: "db-X", Engine: "postgres", Span: time.Hour, Period: time.Minute})
	if err != nil || len(top.Rows) != 1 {
		t.Fatalf("TopSQL() = %+v, %v; want one row", top, err)
	}
	id, err := in.ExampleSQL(ctx, ExampleQuery{ResourceID: "db-X", TokenizedID: top.Rows[0].ID, Start: top.Start, End: top.End, Period: time.Minute})
	if err != nil || id != "S1" {
		t.Fatalf("ExampleSQL() = %q, %v; want S1", id, err)
	}
	got, err := in.SQLText(ctx, SQLTextQuery{ResourceID: "db-X", SQLID: id})
	if err != nil || !strings.Contains(got.Text, secret) {
		t.Fatalf("SQLText() = %+v, %v; want the statement", got, err)
	}
	if n := rt.count(""); n != 3 {
		t.Fatalf("%d requests, want 3", n)
	}
	for _, req := range rt.reqs {
		if strings.Contains(req.URL.String(), secret) || bytes.Contains(bodyOf(req), []byte(secret)) {
			t.Errorf("%s request carries statement text: %s", operationOf(req), bodyOf(req))
		}
		for k, v := range req.Header {
			if strings.Contains(strings.Join(v, " "), secret) {
				t.Errorf("%s request header %s carries statement text", operationOf(req), k)
			}
		}
	}
}

// Performance Insights applies MaxResults to the data points of each series,
// not to the number of series, and returns no NextToken when it cuts them:
// seen on RDS for PostgreSQL in us-east-1, where a 15m window at 1s periods
// came back with 25 points and no waits. Load must leave it unset so every
// point of the window arrives.
func TestLoadDoesNotCapPointsWithMaxResults(t *testing.T) {
	rt := piFixture(t, "pi/load.json")
	if _, err := newTestSession(t, rt).Insights().Load(context.Background(), hour); err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if m, ok := piRequest(t, rt.reqs[0])["MaxResults"]; ok {
		t.Errorf("MaxResults = %v, want unset: it caps points per series, so a window past 25 periods loses data", m)
	}
}
