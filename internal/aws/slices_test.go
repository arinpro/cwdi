package aws

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/aws/smithy-go/encoding/cbor"
)

// filterOf returns a metric query's or a request's Filter as a Go map.
func filterOf(m cbor.Map) map[string]string {
	f, _ := m["Filter"].(cbor.Map)
	if f == nil {
		return nil
	}
	out := map[string]string{}
	for k, v := range f {
		s, _ := v.(cbor.String)
		out[k] = string(s)
	}
	return out
}

func groupOf(t *testing.T, m cbor.Map, field string) (string, int64) {
	t.Helper()
	g, ok := m[field].(cbor.Map)
	if !ok {
		t.Fatalf("no %s in %v", field, m)
	}
	return string(g["Group"].(cbor.String)), cborInt(t, g["Limit"])
}

func TestLoadSlicedByUserGroupsByDbUser(t *testing.T) {
	rt := piFixture(t, "pi/load-by-user.json")
	q := hour
	q.Slice = GroupUsers
	got, err := newTestSession(t, rt).Insights().Load(context.Background(), q)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	queries := piRequest(t, rt.reqs[0])["MetricQueries"].(cbor.List)
	if g, l := groupOf(t, queries[1].(cbor.Map), "GroupBy"); g != "db.user" || l != 10 {
		t.Errorf("GroupBy = %s limit %d, want db.user limit 10 (D2)", g, l)
	}
	want := []Series{{Name: "report_ro", Key: "report_ro"}, {Name: "app_rw", Key: "app_rw"}}
	if len(got.BySlice) != len(want) {
		t.Fatalf("BySlice = %+v, want %d series", got.BySlice, len(want))
	}
	for i, s := range got.BySlice {
		if s.Name != want[i].Name || s.Key != want[i].Key || len(s.Points) != 3 {
			t.Errorf("series %d = %s/%s with %d points, want %s/%s with 3", i, s.Name, s.Key, len(s.Points), want[i].Name, want[i].Key)
		}
	}
	if total := sent(got.Total, fixtureFirst, fixedNow); len(total) != 3 || total[0].Value != 3 {
		t.Errorf("Total = %+v, want the ungrouped series", total)
	}
	if other := sent(got.Other, fixtureFirst, fixedNow); other[0].Value != 0.5 {
		t.Errorf("Other[0] = %v, want 0.5: the total less the users", other[0].Value)
	}
}

func TestLoadSlicedBySQLKeysSeriesByDigest(t *testing.T) {
	body := []byte(`{"MetricList":[{"Key":{"Metric":"db.load.avg","Dimensions":{"db.sql_tokenized.id":"D1","db.sql_tokenized.statement":"SELECT ?"}},` +
		`"DataPoints":[{"Timestamp":{"$time":"2026-12-18T11:58:00Z"},"Value":1.0}]}]}`)
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response { return piReply(t, http.StatusOK, body) }}
	q := hour
	q.Slice = GroupSQL
	got, err := newTestSession(t, rt).Insights().Load(context.Background(), q)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(got.BySlice) != 1 || got.BySlice[0].Name != "SELECT ?" || got.BySlice[0].Key != "D1" {
		t.Errorf("BySlice = %+v, want the digest's text named and its id as the key", got.BySlice)
	}
}

// A scoped load filters its total and slice (D11) and leaves the vCPU
// counter out: AWS may refuse the scope's filter, so T26 couldn't retry
// it (R3 spec T26).
func TestLoadScopedFiltersTotalAndSliceWithoutVCPUs(t *testing.T) {
	rt := piFixture(t, "pi/load.json")
	q := hour
	q.WithVCPUs = true
	q.Scope = Scope{Group: GroupUsers, Key: "report_ro"}
	if _, err := newTestSession(t, rt).Insights().Load(context.Background(), q); err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	queries := piRequest(t, rt.reqs[0])["MetricQueries"].(cbor.List)
	if len(queries) != 2 {
		t.Fatalf("%d metric queries, want 2: total and slice, no counter", len(queries))
	}
	for i, name := range []string{"total", "by slice"} {
		if f := filterOf(queries[i].(cbor.Map)); f["db.user.name"] != "report_ro" || len(f) != 1 {
			t.Errorf("%s query filter = %v, want db.user.name=report_ro (D11)", name, f)
		}
	}
}

func TestLoadScopedToADigestFiltersByItsID(t *testing.T) {
	rt := piFixture(t, "pi/load.json")
	q := hour
	q.Scope = Scope{Group: GroupSQL, Key: "D1"}
	if _, err := newTestSession(t, rt).Insights().Load(context.Background(), q); err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	queries := piRequest(t, rt.reqs[0])["MetricQueries"].(cbor.List)
	if f := filterOf(queries[0].(cbor.Map)); f["db.sql_tokenized.id"] != "D1" {
		t.Errorf("filter = %v, want db.sql_tokenized.id=D1", f)
	}
}

func TestLoadScopeFiltersBySupportIDWhenSet(t *testing.T) {
	// Two hosts can share a name ("Unknown"); their ids tell them apart
	// (spec F7).
	rt := piFixture(t, "pi/load.json")
	q := hour
	q.Scope = Scope{Group: GroupHosts, Key: "Unknown", SupportID: "H-2"}
	if _, err := newTestSession(t, rt).Insights().Load(context.Background(), q); err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	queries := piRequest(t, rt.reqs[0])["MetricQueries"].(cbor.List)
	if f := filterOf(queries[0].(cbor.Map)); f["db.host.id"] != "H-2" || len(f) != 1 {
		t.Errorf("filter = %v, want db.host.id=H-2 alone", f)
	}
}

func TestLoadScopeIgnoresASupportIDTheGroupHasNot(t *testing.T) {
	rt := piFixture(t, "pi/load.json")
	q := hour
	q.Scope = Scope{Group: GroupDatabases, Key: "orders", SupportID: "X"}
	if _, err := newTestSession(t, rt).Insights().Load(context.Background(), q); err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	queries := piRequest(t, rt.reqs[0])["MetricQueries"].(cbor.List)
	if f := filterOf(queries[0].(cbor.Map)); f["db.name"] != "orders" || len(f) != 1 {
		t.Errorf("filter = %v, want db.name=orders: databases have no support id", f)
	}
}

func TestLoadZeroSliceIsWaits(t *testing.T) {
	rt := piFixture(t, "pi/load.json")
	got, err := newTestSession(t, rt).Insights().Load(context.Background(), hour)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	queries := piRequest(t, rt.reqs[0])["MetricQueries"].(cbor.List)
	for i, q := range queries {
		if f := filterOf(q.(cbor.Map)); f != nil {
			t.Errorf("query %d filter = %v, want none without a scope", i, f)
		}
	}
	if g, _ := groupOf(t, queries[1].(cbor.Map), "GroupBy"); g != "db.wait_event" {
		t.Errorf("GroupBy = %s, want db.wait_event as in v0.1.0", g)
	}
	if got.BySlice[0].Name != "CPU" || got.BySlice[0].Key != "CPU" {
		t.Errorf("first series = %s/%s, want CPU/CPU", got.BySlice[0].Name, got.BySlice[0].Key)
	}
}

func topQuery(tab, slice Group) TopQuery {
	return TopQuery{ResourceID: "db-X", Engine: "postgres", Tab: tab, Slice: slice, Start: fixedNow.Add(-time.Hour), End: fixedNow, Period: time.Minute}
}

func TestTopForHostsTabPartitionedByUser(t *testing.T) {
	rt := piFixture(t, "pi/top-hosts-by-user.json")
	got, err := newTestSession(t, rt).Insights().Top(context.Background(), topQuery(GroupHosts, GroupUsers))
	if err != nil {
		t.Fatalf("Top() error = %v", err)
	}
	req := piRequest(t, rt.reqs[0])
	if g, l := groupOf(t, req, "GroupBy"); g != "db.host" || l != 25 {
		t.Errorf("GroupBy = %s limit %d, want db.host limit 25 (D6)", g, l)
	}
	if g, l := groupOf(t, req, "PartitionBy"); g != "db.user" || l != 10 {
		t.Errorf("PartitionBy = %s limit %d, want db.user limit 10", g, l)
	}
	if !slices.Equal(got.Partitions, []string{"report_ro", "app_rw"}) {
		t.Errorf("Partitions = %v, want the users", got.Partitions)
	}
	r := got.Rows[0]
	if r.ID != "10.0.0.7" || r.Text != "10.0.0.7" || r.SupportID != "H1" || r.Total != 1.5 || !slices.Equal(r.BySlice, []float64{1.25, 0.25}) {
		t.Errorf("first row = %+v, want host 10.0.0.7, support id H1, 1.5 split 1.25/0.25", r)
	}
}

func TestTopNonSQLTabAsksNoStatistics(t *testing.T) {
	rt := &fixtureTransport{respond: func(_ string, req *http.Request) *http.Response {
		if askedStats(t, req) != nil {
			return piError(t, http.StatusBadRequest, "InvalidArgumentException", "unknown metric")
		}
		return piReply(t, http.StatusOK, readFixture(t, "pi/top-hosts-by-user.json"))
	}}
	s := newTestSession(t, rt)
	got, err := s.Insights().Top(context.Background(), topQuery(GroupHosts, GroupWaits))
	if err != nil {
		t.Fatalf("Top() error = %v", err)
	}
	if n := rt.count(""); n != 1 {
		t.Errorf("%d calls, want 1: no statistics, so no FB2 retry", n)
	}
	if got.Rows[0].Calls.Known {
		t.Errorf("a host row has statistics: %+v", got.Rows[0])
	}
	if s.noStats.has("db-X") {
		t.Error("a hosts tab marked the instance as having no statistics")
	}
}

func TestTopTabsGroupByTheirDimension(t *testing.T) {
	tests := []struct {
		tab  Group
		want string
	}{
		{GroupSQL, "db.sql_tokenized"}, {GroupWaits, "db.wait_event"}, {GroupHosts, "db.host"}, {GroupUsers, "db.user"},
		{GroupSessionTypes, "db.session_type"}, {GroupApplications, "db.application"}, {GroupDatabases, "db"},
	}
	for _, tc := range tests {
		t.Run(tc.want, func(t *testing.T) {
			rt := piFixture(t, "pi/top-hosts-by-user.json")
			if _, err := newTestSession(t, rt).Insights().Top(context.Background(), topQuery(tc.tab, 0)); err != nil {
				t.Fatalf("Top() error = %v", err)
			}
			req := piRequest(t, rt.reqs[0])
			if g, _ := groupOf(t, req, "GroupBy"); g != tc.want {
				t.Errorf("GroupBy = %s, want %s", g, tc.want)
			}
			if tc.tab == GroupWaits {
				return // split by itself: TestTopWaitsTabUnderTheDefaultSliceIsSplitByItself
			}
			if g, _ := groupOf(t, req, "PartitionBy"); g != "db.wait_event" {
				t.Errorf("PartitionBy = %s, want db.wait_event for the zero slice", g)
			}
		})
	}
}

func TestTopZeroTabIsSQL(t *testing.T) {
	rt := piFixture(t, "pi/topsql-postgres.json")
	got, err := newTestSession(t, rt).Insights().Top(context.Background(), topQuery(0, 0))
	if err != nil {
		t.Fatalf("Top() error = %v", err)
	}
	if g, _ := groupOf(t, piRequest(t, rt.reqs[0]), "GroupBy"); g != "db.sql_tokenized" {
		t.Errorf("GroupBy = %s, want db.sql_tokenized as in v0.1.0", g)
	}
	if !got.Rows[0].Calls.Known {
		t.Errorf("SQL row has no statistics: %+v", got.Rows[0])
	}
}

func statementsQuery() StatementsQuery {
	return StatementsQuery{ResourceID: "db-X", Digest: "D1", Slice: GroupUsers, Start: fixedNow.Add(-time.Hour), End: fixedNow, Period: time.Minute}
}

func TestStatementsFiltersByDigestAndPartitionsBySlice(t *testing.T) {
	rt := piFixture(t, "pi/statements.json")
	got, err := newTestSession(t, rt).Insights().Statements(context.Background(), statementsQuery())
	if err != nil {
		t.Fatalf("Statements() error = %v", err)
	}
	if n := rt.count("DescribeDimensionKeys"); n != 1 {
		t.Fatalf("%d DescribeDimensionKeys calls, want 1 (D14)", n)
	}
	req := piRequest(t, rt.reqs[0])
	if g, l := groupOf(t, req, "GroupBy"); g != "db.sql" || l != 10 {
		t.Errorf("GroupBy = %s limit %d, want db.sql limit 10 (D13)", g, l)
	}
	dims, _ := req["GroupBy"].(cbor.Map)["Dimensions"].(cbor.List)
	if len(dims) != 2 || dims[0].(cbor.String) != "db.sql.id" || dims[1].(cbor.String) != "db.sql.statement" {
		t.Errorf("GroupBy dimensions = %v, want db.sql.id and db.sql.statement", dims)
	}
	if g, _ := groupOf(t, req, "PartitionBy"); g != "db.user" {
		t.Errorf("PartitionBy = %s, want the slice's db.user", g)
	}
	if f := filterOf(req); f["db.sql.tokenized_id"] != "D1" || len(f) != 1 {
		t.Errorf("filter = %v, want db.sql.tokenized_id=D1", f)
	}
	if len(got.Rows) != 2 || got.Rows[0].ID != "S1" || got.Rows[0].Total != 0.75 || got.Rows[0].Text == "" {
		t.Errorf("rows = %+v, want S1 first, 0.75, with its text", got.Rows)
	}
	if !got.Start.Equal(fixedNow.Add(-time.Hour)) || !got.End.Equal(fixedNow) {
		t.Errorf("window = %v–%v, want the query's", got.Start, got.End)
	}
}

func TestStatementsEmptyDigestMakesNoCall(t *testing.T) {
	rt := piFixture(t, "pi/statements.json")
	q := statementsQuery()
	q.Digest = ""
	got, err := newTestSession(t, rt).Insights().Statements(context.Background(), q)
	if err != nil || len(got.Rows) != 0 {
		t.Fatalf("Statements() = %+v, %v; want nothing", got, err)
	}
	if n := rt.count(""); n != 0 {
		t.Errorf("%d calls, want 0", n)
	}
}

func TestRejectedRecognisesInvalidArgument(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piError(t, http.StatusBadRequest, "InvalidArgumentException", "This group is not supported")
	}}
	_, err := newTestSession(t, rt).Insights().Top(context.Background(), topQuery(GroupSessionTypes, 0))
	if !Rejected(err) {
		t.Errorf("Rejected(%v) = false, want true (D17)", err)
	}
	if Rejected(errors.New("network down")) || Rejected(nil) {
		t.Error("Rejected is true for an error that isn't an invalid argument")
	}
	if !Rejected(&Error{Kind: KindOther, Op: opTopSQL, Code: "InvalidArgumentException"}) {
		t.Error("Rejected is false for an Error carrying AWS's code, as callers outside this package build it")
	}
	if Rejected(&Error{Kind: KindThrottled, Op: opTopSQL}) {
		t.Error("Rejected is true for a throttle")
	}
}

func TestLoadSeriesWithAnEmptyNameIsNotTheTotal(t *testing.T) {
	// Sessions with no application_name or no client host have an empty
	// name; their series must not be taken for the ungrouped total.
	body := []byte(`{"MetricList":[` +
		`{"Key":{"Metric":"db.load.avg"},"DataPoints":[{"Timestamp":{"$time":"2026-12-18T11:58:00Z"},"Value":3.0}]},` +
		`{"Key":{"Metric":"db.load.avg","Dimensions":{"db.application.name":""}},"DataPoints":[{"Timestamp":{"$time":"2026-12-18T11:58:00Z"},"Value":1.0}]},` +
		`{"Key":{"Metric":"db.load.avg","Dimensions":{"db.application.name":"reporting"}},"DataPoints":[{"Timestamp":{"$time":"2026-12-18T11:58:00Z"},"Value":0.5}]}]}`)
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response { return piReply(t, http.StatusOK, body) }}
	q := hour
	q.Slice = GroupApplications
	got, err := newTestSession(t, rt).Insights().Load(context.Background(), q)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if total := sent(got.Total, fixtureFirst, fixtureFirst); len(total) != 1 || total[0].Value != 3 {
		t.Errorf("Total = %+v, want the ungrouped 3.0", total)
	}
	if len(got.BySlice) != 1 || got.BySlice[0].Key != "reporting" {
		t.Errorf("BySlice = %+v, want reporting only: an unnamed member can't be told apart or scoped, so it's other, as in v0.1.0", got.BySlice)
	}
	if other := sent(got.Other, fixtureFirst, fixtureFirst); len(other) != 1 || other[0].Value != 2.5 {
		t.Errorf("Other = %+v, want 2.5: the total less reporting", other)
	}
}

func TestLoadRefusesAScopeWithNoKey(t *testing.T) {
	// AWS rejects an empty filter value, and dropping the filter would
	// draw the whole instance under a scope line: neither may happen.
	rt := piFixture(t, "pi/load.json")
	q := hour
	q.Scope = Scope{Group: GroupApplications}
	if _, err := newTestSession(t, rt).Insights().Load(context.Background(), q); !errors.Is(err, ErrInvalidScope) {
		t.Errorf("Load() error = %v, want ErrInvalidScope", err)
	}
	if n := rt.count(""); n != 0 {
		t.Errorf("%d calls, want 0", n)
	}
}

func TestTopPartitionsCarryTheirKeys(t *testing.T) {
	body := []byte(`{"PartitionKeys":[{"Dimensions":{"db.sql_tokenized.id":"D1","db.sql_tokenized.statement":"SELECT ?"}},` +
		`{"Dimensions":{"db.sql_tokenized.id":"D2","db.sql_tokenized.statement":"SELECT ?"}}],` +
		`"Keys":[{"Dimensions":{"db.user.name":"app_rw"},"Total":1.0,"Partitions":[0.75,0.25]}]}`)
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response { return piReply(t, http.StatusOK, body) }}
	got, err := newTestSession(t, rt).Insights().Top(context.Background(), topQuery(GroupUsers, GroupSQL))
	if err != nil {
		t.Fatalf("Top() error = %v", err)
	}
	if !slices.Equal(got.PartitionKeys, []string{"D1", "D2"}) || !slices.Equal(got.Partitions, []string{"SELECT ?", "SELECT ?"}) {
		t.Errorf("Partitions = %v keys %v, want two same-text digests told apart by D1, D2", got.Partitions, got.PartitionKeys)
	}
}

func TestRejectedSliceLeavesSQLStatisticsOn(t *testing.T) {
	// Sliced by something AWS rejects, the SQL tab's request and its retry
	// without statistics both fail: the slice was at fault, not the
	// statistics, so the instance keeps them (FB2, D17).
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piError(t, http.StatusBadRequest, "InvalidArgumentException", "This group is not supported")
	}}
	s := newTestSession(t, rt)
	_, err := s.Insights().Top(context.Background(), topQuery(GroupSQL, GroupApplications))
	if !Rejected(err) {
		t.Fatalf("Top() error = %v, want the rejection", err)
	}
	if s.noStats.has("db-X") {
		t.Error("a rejected slice turned the instance's statistics off for the session")
	}
}

func TestRefusedStatisticsUnderASliceAreStillRemembered(t *testing.T) {
	rt := rejectStats(t, "The requested metric is not valid")
	s := newTestSession(t, rt)
	if _, err := s.Insights().Top(context.Background(), topQuery(GroupSQL, GroupUsers)); err != nil {
		t.Fatalf("Top() error = %v, want the retry without statistics to answer", err)
	}
	if !s.noStats.has("db-X") {
		t.Error("refused statistics weren't remembered under a slice (FB2)")
	}
}

func TestLoadScopedIgnoresTheFiltersEcho(t *testing.T) {
	q := hour
	q.Scope = Scope{Group: GroupUsers, Key: "report_ro"}
	got, err := newTestSession(t, piFixture(t, "pi/load-scoped.json")).Insights().Load(context.Background(), q)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(got.BySlice) != 2 || got.BySlice[0].Name != "CPU" || got.BySlice[1].Name != "IO:DataFileRead" {
		t.Errorf("BySlice = %+v, want CPU and IO:DataFileRead only: the db.user.id series echoes the filter", got.BySlice)
	}
	if total := sent(got.Total, fixtureFirst, fixtureFirst.Add(time.Minute)); len(total) != 2 || total[0].Value != 1 {
		t.Errorf("Total = %+v, want the scoped total", total)
	}
	if other := sent(got.Other, fixtureFirst, fixedNow); other[0].Value != 0.125 {
		t.Errorf("Other[0] = %v, want 0.125: the total less CPU and IO", other[0].Value)
	}
}

func TestLoadScopedToTheSlicesOwnMemberHasOneSeries(t *testing.T) {
	// Scoped to a wait and sliced by waits, the echo carries the wait's
	// name too; the member must still be drawn once.
	body := []byte(`{"MetricList":[` +
		`{"Key":{"Metric":"db.load.avg"},"DataPoints":[{"Timestamp":{"$time":"2026-12-18T11:58:00Z"},"Value":0.5}]},` +
		`{"Key":{"Metric":"db.load.avg","Dimensions":{"db.wait_event.name":"CPU"}},"DataPoints":[{"Timestamp":{"$time":"2026-12-18T11:58:00Z"},"Value":0.5}]},` +
		`{"Key":{"Metric":"db.load.avg"},"DataPoints":[{"Timestamp":{"$time":"2026-12-18T11:58:00Z"},"Value":0.5}]},` +
		`{"Key":{"Metric":"db.load.avg","Dimensions":{"db.wait_event.name":"CPU","db.wait_event.type":"CPU"}},"DataPoints":[{"Timestamp":{"$time":"2026-12-18T11:58:00Z"},"Value":0.5}]}]}`)
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response { return piReply(t, http.StatusOK, body) }}
	q := hour
	q.Scope = Scope{Group: GroupWaits, Key: "CPU"}
	got, err := newTestSession(t, rt).Insights().Load(context.Background(), q)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(got.BySlice) != 1 || got.BySlice[0].Key != "CPU" {
		t.Errorf("BySlice = %+v, want CPU once", got.BySlice)
	}
	if got.Other[0].Value != 0 {
		t.Errorf("Other[0] = %v, want 0", got.Other[0].Value)
	}
}

func TestLoadRefusesAScopeOfNoKnownGroup(t *testing.T) {
	rt := piFixture(t, "pi/load.json")
	q := hour
	q.Scope = Scope{Group: Group(99), Key: "x"}
	if _, err := newTestSession(t, rt).Insights().Load(context.Background(), q); !errors.Is(err, ErrInvalidScope) {
		t.Errorf("Load() error = %v, want ErrInvalidScope: an unknown group would draw the load unscoped", err)
	}
	if n := rt.count(""); n != 0 {
		t.Errorf("%d calls, want 0", n)
	}
}

func TestTopSplitByItsOwnGroupGivesEachRowItsTotal(t *testing.T) {
	// AWS halves a row's load when the split is the tab's own group, so
	// cwdi doesn't ask for that split: each row is its own one partition.
	rt := piFixture(t, "pi/top-hosts-by-user.json")
	got, err := newTestSession(t, rt).Insights().Top(context.Background(), topQuery(GroupHosts, GroupHosts))
	if err != nil {
		t.Fatalf("Top() error = %v", err)
	}
	if _, ok := piRequest(t, rt.reqs[0])["PartitionBy"]; ok {
		t.Error("request partitions by the tab's own group")
	}
	if !slices.Equal(got.Partitions, []string{"10.0.0.7", "10.0.0.8"}) || !slices.Equal(got.PartitionKeys, []string{"10.0.0.7", "10.0.0.8"}) {
		t.Errorf("Partitions = %v keys %v, want the rows themselves", got.Partitions, got.PartitionKeys)
	}
	if !slices.Equal(got.Rows[0].BySlice, []float64{1.5, 0}) || !slices.Equal(got.Rows[1].BySlice, []float64{0, 0.5}) {
		t.Errorf("BySlice = %v, %v; want each row's total in its own partition", got.Rows[0].BySlice, got.Rows[1].BySlice)
	}
}

func TestTopWaitsTabUnderTheDefaultSliceIsSplitByItself(t *testing.T) {
	rt := piFixture(t, "pi/top-hosts-by-user.json")
	if _, err := newTestSession(t, rt).Insights().Top(context.Background(), topQuery(GroupWaits, 0)); err != nil {
		t.Fatalf("Top() error = %v", err)
	}
	if _, ok := piRequest(t, rt.reqs[0])["PartitionBy"]; ok {
		t.Error("the waits tab under the default slice partitions by waits")
	}
}

func TestStatisticsUnderASliceSurviveAFailedRetry(t *testing.T) {
	// The slice is rejected, then the retry fails for another reason: the
	// statistics were never shown to be at fault.
	rt := &fixtureTransport{respond: func(_ string, req *http.Request) *http.Response {
		if askedStats(t, req) != nil {
			return piError(t, http.StatusBadRequest, "InvalidArgumentException", "This group is not supported")
		}
		return piError(t, http.StatusBadRequest, "ThrottlingException", "Rate exceeded")
	}}
	s := newTestSession(t, rt)
	_, _ = s.Insights().Top(context.Background(), topQuery(GroupSQL, GroupApplications))
	if s.noStats.has("db-X") {
		t.Error("a throttled retry under a slice turned the statistics off for the session")
	}
}

func TestLoadTakesTheFirstUngroupedSeriesAsTheTotal(t *testing.T) {
	// The ungrouped query answers first; a later series with no
	// dimensions (a member AWS sent without its name) mustn't replace it.
	body := []byte(`{"MetricList":[` +
		`{"Key":{"Metric":"db.load.avg"},"DataPoints":[{"Timestamp":{"$time":"2026-12-18T11:58:00Z"},"Value":3.0}]},` +
		`{"Key":{"Metric":"db.load.avg"},"DataPoints":[{"Timestamp":{"$time":"2026-12-18T11:58:00Z"},"Value":1.0}]}]}`)
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response { return piReply(t, http.StatusOK, body) }}
	got, err := newTestSession(t, rt).Insights().Load(context.Background(), hour)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if total := sent(got.Total, fixtureFirst, fixedNow); total[0].Value != 3 {
		t.Errorf("Total = %+v, want the first ungrouped series, 3.0", total)
	}
}

func TestStatementsSplitBySQLAreTheirDigestsOnly(t *testing.T) {
	// Split by SQL, every statement is all its digest: AWS's own answer to
	// that split doesn't add up, so cwdi doesn't ask for it.
	rt := piFixture(t, "pi/statements.json")
	q := statementsQuery()
	q.Slice = GroupSQL
	got, err := newTestSession(t, rt).Insights().Statements(context.Background(), q)
	if err != nil {
		t.Fatalf("Statements() error = %v", err)
	}
	if _, ok := piRequest(t, rt.reqs[0])["PartitionBy"]; ok {
		t.Error("request partitions statements by their own digest")
	}
	if !slices.Equal(got.PartitionKeys, []string{"D1"}) {
		t.Errorf("PartitionKeys = %v, want the digest alone", got.PartitionKeys)
	}
	for _, r := range got.Rows {
		if !slices.Equal(r.BySlice, []float64{r.Total}) {
			t.Errorf("row %s BySlice = %v, want its whole total %v in the digest", r.ID, r.BySlice, r.Total)
		}
	}
}
