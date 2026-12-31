package aws

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/aws/smithy-go/encoding/cbor"
)

func dimsQuery(id, engine string) DimensionsQuery {
	return DimensionsQuery{ResourceID: id, Engine: engine}
}

func TestDimensionsKeepsTheSevenInTabOrder(t *testing.T) {
	rt := piFixture(t, "pi/dimensions-postgres.json")
	got := newTestSession(t, rt).Insights().Dimensions(context.Background(), dimsQuery("db-X", "postgres"))
	want := []Group{GroupSQL, GroupWaits, GroupHosts, GroupUsers, GroupSessionTypes, GroupApplications, GroupDatabases}
	if !slices.Equal(got.Groups, want) || got.ByEngine {
		t.Errorf("Dimensions() = %+v, want all seven in tab order, from AWS (D16)", got)
	}
	req := piRequest(t, rt.reqs[0])
	if m, _ := req["Metrics"].(cbor.List); len(m) != 1 || m[0].(cbor.String) != "db.load" {
		t.Errorf("Metrics = %v, want db.load only", req["Metrics"])
	}
}

func TestDimensionsAlwaysOffersWaitsAndSQL(t *testing.T) {
	got := newTestSession(t, piFixture(t, "pi/dimensions-partial.json")).Insights().Dimensions(context.Background(), dimsQuery("db-X", "postgres"))
	want := []Group{GroupSQL, GroupWaits, GroupHosts, GroupUsers}
	if !slices.Equal(got.Groups, want) {
		t.Errorf("Groups = %v, want %v: waits and SQL always, unknown groups dropped (D16)", got.Groups, want)
	}
}

func TestDimensionsCachedPerInstance(t *testing.T) {
	rt := piFixture(t, "pi/dimensions-postgres.json")
	in := newTestSession(t, rt).Insights()
	ctx := context.Background()
	in.Dimensions(ctx, dimsQuery("db-A", "postgres"))
	in.Dimensions(ctx, dimsQuery("db-A", "postgres"))
	if n := rt.count("ListAvailableResourceDimensions"); n != 1 {
		t.Errorf("%d calls for one instance, want 1 (D18)", n)
	}
	in.Dimensions(ctx, dimsQuery("db-B", "postgres"))
	if n := rt.count("ListAvailableResourceDimensions"); n != 2 {
		t.Errorf("%d calls for two instances, want 2", n)
	}
}

func TestDimensionsDeniedFallsBackForTheSession(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piError(t, http.StatusForbidden, "NotAuthorizedException", "not authorized to perform: pi:ListAvailableResourceDimensions")
	}}
	in := newTestSession(t, rt).Insights()
	ctx := context.Background()
	got := in.Dimensions(ctx, dimsQuery("db-A", "mysql"))
	want := []Group{GroupSQL, GroupWaits, GroupHosts, GroupUsers, GroupDatabases}
	if !got.ByEngine || !slices.Equal(got.Groups, want) {
		t.Errorf("denied Dimensions() = %+v, want MySQL's table, by engine (D16)", got)
	}
	again := in.Dimensions(ctx, dimsQuery("db-B", "oracle-ee"))
	if n := rt.count(""); n != 1 {
		t.Errorf("%d calls after a denial, want 1: a denial covers the session", n)
	}
	if !again.ByEngine || !slices.Equal(again.Groups, []Group{GroupSQL, GroupWaits, GroupHosts, GroupUsers}) {
		t.Errorf("after a denial Dimensions() = %+v, want Oracle's table", again)
	}
}

func TestDimensionsFailureRetriesNextOpen(t *testing.T) {
	fail := true
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		if fail {
			return piError(t, http.StatusBadRequest, "InvalidArgumentException", "something else went wrong")
		}
		return piReply(t, http.StatusOK, readFixture(t, "pi/dimensions-postgres.json"))
	}}
	in := newTestSession(t, rt).Insights()
	ctx := context.Background()
	if got := in.Dimensions(ctx, dimsQuery("db-A", "postgres")); !got.ByEngine || len(got.Groups) != 7 {
		t.Errorf("failed Dimensions() = %+v, want PostgreSQL's table, by engine", got)
	}
	fail = false
	if got := in.Dimensions(ctx, dimsQuery("db-A", "postgres")); got.ByEngine {
		t.Errorf("second Dimensions() = %+v, want AWS's answer: a failure isn't cached (D16)", got)
	}
	if n := rt.count(""); n != 2 {
		t.Errorf("%d calls, want 2", n)
	}
}

func TestDimensionsForAnUnknownEngineOffersWaitsAndSQL(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piError(t, http.StatusForbidden, "NotAuthorizedException", "denied")
	}}
	got := newTestSession(t, rt).Insights().Dimensions(context.Background(), dimsQuery("db-A", "docdb"))
	if !slices.Equal(got.Groups, []Group{GroupSQL, GroupWaits}) {
		t.Errorf("Groups = %v, want SQL and waits", got.Groups)
	}
}

func TestEngineGroupsByFamily(t *testing.T) {
	all := []Group{GroupSQL, GroupWaits, GroupHosts, GroupUsers, GroupSessionTypes, GroupApplications, GroupDatabases}
	mysql := []Group{GroupSQL, GroupWaits, GroupHosts, GroupUsers, GroupDatabases}
	oracle := []Group{GroupSQL, GroupWaits, GroupHosts, GroupUsers}
	sqlserver := []Group{GroupSQL, GroupWaits, GroupHosts, GroupUsers, GroupApplications, GroupDatabases}
	tests := map[string][]Group{
		"postgres": all, "aurora-postgresql": all,
		"mysql": mysql, "mariadb": mysql, "aurora-mysql": mysql,
		"oracle-ee": oracle, "custom-oracle-ee-cdb": oracle, "sqlserver-se": sqlserver, "custom-sqlserver-web": sqlserver,
	}
	for name, want := range tests {
		e, ok := EngineFor(name)
		if !ok || !slices.Equal(e.Groups, want) {
			t.Errorf("EngineFor(%q).Groups = %v, want %v", name, e.Groups, want)
		}
	}
}

func TestDimensionsAnswerIsTheCallersToChange(t *testing.T) {
	rt := piFixture(t, "pi/dimensions-postgres.json")
	in := newTestSession(t, rt).Insights()
	ctx := context.Background()
	for range 2 {
		got := in.Dimensions(ctx, dimsQuery("db-A", "postgres"))
		got.Groups[0] = GroupDatabases
	}
	if got := in.Dimensions(ctx, dimsQuery("db-A", "postgres")); got.Groups[0] != GroupSQL {
		t.Errorf("Groups = %v after a caller changed an earlier answer, want SQL first: the cache must not be shared", got.Groups)
	}
	e, _ := EngineFor("postgres")
	e.Groups[0] = GroupDatabases
	if again, _ := EngineFor("postgres"); again.Groups[0] != GroupSQL {
		t.Errorf("EngineFor().Groups = %v after a caller changed it, want SQL first", again.Groups)
	}
}

func TestDimensionsDenialOfAnotherActionFallsBackForThisOpenOnly(t *testing.T) {
	// A denial that names another action (a KMS key, say) says nothing
	// about this permission: the next instance is still asked.
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piError(t, http.StatusForbidden, "NotAuthorizedException", "not authorized to perform: kms:Decrypt on resource")
	}}
	in := newTestSession(t, rt).Insights()
	ctx := context.Background()
	if got := in.Dimensions(ctx, dimsQuery("db-A", "postgres")); !got.ByEngine {
		t.Errorf("Dimensions() = %+v, want the engine table", got)
	}
	in.Dimensions(ctx, dimsQuery("db-B", "postgres"))
	if n := rt.count(""); n != 2 {
		t.Errorf("%d calls, want 2: only a denial of this call covers the session", n)
	}
}

func TestDimensionsDenialNamingNoActionCoversTheSession(t *testing.T) {
	// AWS's denial may name no action; the call made was this one.
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piError(t, http.StatusForbidden, "AccessDeniedException", "Access denied")
	}}
	in := newTestSession(t, rt).Insights()
	ctx := context.Background()
	in.Dimensions(ctx, dimsQuery("db-A", "postgres"))
	in.Dimensions(ctx, dimsQuery("db-B", "postgres"))
	if n := rt.count(""); n != 1 {
		t.Errorf("%d calls, want 1", n)
	}
}

func TestDimensionsAsksOnlyForWhatTheCallerMayQuery(t *testing.T) {
	// With fine-grained access, AWS lists only the groups the caller may
	// read when asked for the actions cwdi makes.
	rt := piFixture(t, "pi/dimensions-postgres.json")
	newTestSession(t, rt).Insights().Dimensions(context.Background(), dimsQuery("db-X", "postgres"))
	acts, _ := piRequest(t, rt.reqs[0])["AuthorizedActions"].(cbor.List)
	got := make([]string, 0, len(acts))
	for _, a := range acts {
		got = append(got, string(a.(cbor.String)))
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"DescribeDimensionKeys", "GetResourceMetrics"}) {
		t.Errorf("AuthorizedActions = %v, want DescribeDimensionKeys and GetResourceMetrics", got)
	}
}

func TestDimensionsWithAnotherPageFallsBackForThisOpen(t *testing.T) {
	body := []byte(`{"MetricDimensions":[{"Metric":"db.load","Groups":[{"Group":"db.user"}]}],"NextToken":"more"}`)
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response { return piReply(t, http.StatusOK, body) }}
	in := newTestSession(t, rt).Insights()
	ctx := context.Background()
	if got := in.Dimensions(ctx, dimsQuery("db-A", "postgres")); !got.ByEngine || len(got.Groups) != 7 {
		t.Errorf("Dimensions() = %+v, want the engine table: a partial list would hide groups", got)
	}
	in.Dimensions(ctx, dimsQuery("db-A", "postgres"))
	if n := rt.count(""); n != 2 {
		t.Errorf("%d calls, want 2: a partial answer isn't cached", n)
	}
}
