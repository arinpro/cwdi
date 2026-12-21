package aws

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	rdstypes "github.com/aws/aws-sdk-go-v2/service/rds/types"
)

// fleet answers DescribeDBInstances from a generated list of instances,
// honouring MaxRecords and Marker the way RDS does. Markers are offsets.
func fleet(t *testing.T, engines []string) *fixtureTransport {
	t.Helper()
	return &fixtureTransport{respond: func(op string, req *http.Request) *http.Response {
		if op != "DescribeDBInstances" {
			t.Errorf("unexpected operation %s", op)
			return reply(http.StatusBadRequest, "text/plain", nil)
		}
		form := formOf(t, req)
		max, _ := strconv.Atoi(form.Get("MaxRecords")) // checked by the tests
		if max == 0 {
			max = 100
		}
		start, _ := strconv.Atoi(form.Get("Marker")) // "" is the first page
		end := min(start+max, len(engines))
		var b strings.Builder
		b.WriteString(`<DescribeDBInstancesResponse xmlns="http://rds.amazonaws.com/doc/2014-10-31/"><DescribeDBInstancesResult><DBInstances>`)
		for i := start; i < end; i++ {
			fmt.Fprintf(&b, `<DBInstance><DBInstanceIdentifier>db-%03d</DBInstanceIdentifier><DbiResourceId>db-RES%03d</DbiResourceId><Engine>%s</Engine><DBInstanceClass>db.r6g.large</DBInstanceClass><DBInstanceStatus>available</DBInstanceStatus><PerformanceInsightsEnabled>true</PerformanceInsightsEnabled></DBInstance>`, i, i, engines[i])
		}
		b.WriteString(`</DBInstances>`)
		if end < len(engines) {
			fmt.Fprintf(&b, `<Marker>%d</Marker>`, end)
		}
		b.WriteString(`</DescribeDBInstancesResult></DescribeDBInstancesResponse>`)
		return rdsReply(http.StatusOK, []byte(b.String()))
	}}
}

func formOf(t *testing.T, req *http.Request) url.Values {
	t.Helper()
	form, err := url.ParseQuery(string(bodyOf(req)))
	if err != nil {
		t.Fatal(err)
	}
	return form
}

func repeat(engine string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = engine
	}
	return out
}

func TestListPagesHundredAtATime(t *testing.T) {
	rt := fleet(t, repeat("postgres", 250))
	var got int
	skipped, err := newTestSession(t, rt).Instances().List(context.Background(), func(page []Instance) error {
		got += len(page)
		return nil
	})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if got != 250 || skipped != 0 {
		t.Errorf("listed %d (skipped %d), want 250 (0)", got, skipped)
	}
	if n := rt.count("DescribeDBInstances"); n != 3 {
		t.Errorf("%d DescribeDBInstances calls, want 3 (AC4)", n)
	}
	for _, req := range rt.reqs {
		if m := formOf(t, req).Get("MaxRecords"); m != "100" {
			t.Errorf("MaxRecords = %q, want 100", m)
		}
	}
}

func TestListSkipsUnsupportedEnginesAndCountsThem(t *testing.T) {
	rt := fleet(t, []string{"postgres", "docdb", "aurora-mysql", "neptune", "sqlserver-se"})
	var engines []string
	skipped, err := newTestSession(t, rt).Instances().List(context.Background(), func(page []Instance) error {
		for _, in := range page {
			engines = append(engines, in.Engine)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if want := "postgres,aurora-mysql,sqlserver-se"; strings.Join(engines, ",") != want {
		t.Errorf("listed engines %v, want %s", engines, want)
	}
	if skipped != 2 {
		t.Errorf("skipped = %d, want 2 (docdb, neptune)", skipped)
	}
}

func TestListDeliversFirstPageBeforeTheRest(t *testing.T) {
	rt := fleet(t, repeat("mysql", 150))
	var callsAtFirstPage int
	_, err := newTestSession(t, rt).Instances().List(context.Background(), func([]Instance) error {
		if callsAtFirstPage == 0 {
			callsAtFirstPage = rt.count("DescribeDBInstances")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if callsAtFirstPage != 1 {
		t.Errorf("first page delivered after %d calls, want 1 (F9)", callsAtFirstPage)
	}
}

func TestListStopsWhenThePageCallbackFails(t *testing.T) {
	rt := fleet(t, repeat("mysql", 250))
	stop := errors.New("stop")
	_, err := newTestSession(t, rt).Instances().List(context.Background(), func([]Instance) error { return stop })
	if !errors.Is(err, stop) {
		t.Fatalf("List() error = %v, want the callback's error", err)
	}
	if n := rt.count(""); n != 1 {
		t.Errorf("%d calls, want 1", n)
	}
}

func TestDescribeFiltersByIdentifierInOneCall(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return rdsReply(http.StatusOK, readFixture(t, "rds/describe-one.xml"))
	}}
	got, err := newTestSession(t, rt).Instances().Describe(context.Background(), "orders-writer")
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	want := Instance{
		ID: "orders-writer", ResourceID: "db-ABCDEFGHIJKLMNOPQRSTUVWXYZ", Engine: "aurora-postgresql", EngineVersion: "16.4",
		Class: "db.r6g.2xlarge", Status: "available", Cluster: "orders", InsightsMode: "advanced",
		PIEnabled: true, MonitoringInterval: 60, ProcessorVCPUs: 8, Retention: 7 * 24 * time.Hour,
	}
	if got != want {
		t.Errorf("Describe() = %+v\nwant %+v", got, want)
	}
	if n := rt.count("DescribeDBInstances"); n != 1 {
		t.Errorf("%d calls, want 1 (AC9)", n)
	}
	if id := formOf(t, rt.reqs[0]).Get("DBInstanceIdentifier"); id != "orders-writer" {
		t.Errorf("DBInstanceIdentifier = %q, want orders-writer", id)
	}
}

func TestDescribeEmptyResultIsNotFound(t *testing.T) {
	empty := []byte(`<DescribeDBInstancesResponse xmlns="http://rds.amazonaws.com/doc/2014-10-31/">
<DescribeDBInstancesResult><DBInstances/></DescribeDBInstancesResult></DescribeDBInstancesResponse>`)
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response { return rdsReply(http.StatusOK, empty) }}
	_, err := newTestSession(t, rt).Instances().Describe(context.Background(), "gone-db")
	if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindNotFound {
		t.Fatalf("Describe() error = %v, want KindNotFound for an empty result", err)
	}
}

func TestDescribeUnknownInstanceIsNotFound(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return rdsReply(http.StatusNotFound, readFixture(t, "rds/error-not-found.xml"))
	}}
	_, err := newTestSession(t, rt).Instances().Describe(context.Background(), "gone-db")
	if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindNotFound {
		t.Fatalf("Describe() error = %v, want KindNotFound (F7)", err)
	}
}

func TestEngineTableCoversEverySupportedEngine(t *testing.T) {
	supported := []string{
		"aurora-postgresql", "aurora-mysql", "postgres", "mysql", "mariadb",
		"oracle-ee", "oracle-se2", "oracle-ee-cdb", "oracle-se2-cdb",
		"sqlserver-ee", "sqlserver-se", "sqlserver-ex", "sqlserver-web",
		"custom-oracle-ee", "custom-oracle-ee-cdb", "custom-sqlserver-ee", "custom-sqlserver-se", "custom-sqlserver-web",
	}
	for _, name := range supported {
		e, ok := EngineFor(name)
		if !ok || e.TopSQLGroup != "db.sql_tokenized" {
			t.Errorf("EngineFor(%q) = %+v, %v; want supported with db.sql_tokenized", name, e, ok)
		}
	}
	for _, name := range []string{"docdb", "neptune", "aurora", "", "POSTGRES"} {
		if _, ok := EngineFor(name); ok {
			t.Errorf("EngineFor(%q) is supported, want unsupported (AC3)", name)
		}
	}
}

func TestDescribeUnsupportedEngineIsUnsupported(t *testing.T) {
	body := bytes.Replace(readFixture(t, "rds/describe-one.xml"), []byte("<Engine>aurora-postgresql</Engine>"), []byte("<Engine>docdb</Engine>"), 1)
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response { return rdsReply(http.StatusOK, body) }}
	_, err := newTestSession(t, rt).Instances().Describe(context.Background(), "orders-writer")
	e, ok := errors.AsType[*Error](err)
	if !ok || e.Kind != KindUnsupported {
		t.Fatalf("Describe(docdb) error = %v, want KindUnsupported, as List skips it (AC3)", err)
	}
	if !strings.Contains(e.Error(), "docdb") {
		t.Errorf("Error() = %q, want it to name the engine", e.Error())
	}
}

func TestRetentionFromListingClamped(t *testing.T) {
	const day = 24 * time.Hour
	cases := []struct {
		name string
		days *int32
		want time.Duration
	}{
		{"absent", nil, 7 * day},
		{"zero", awssdk.Int32(0), 7 * day},
		{"negative", awssdk.Int32(-3), 7 * day},
		{"seven", awssdk.Int32(7), 7 * day},
		{"a month", awssdk.Int32(31), 31 * day},
		{"the maximum", awssdk.Int32(731), 731 * day},
		{"too many", awssdk.Int32(9999), 731 * day},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := toInstance(rdstypes.DBInstance{Engine: awssdk.String("postgres"), PerformanceInsightsRetentionPeriod: tc.days})
			if got.Retention != tc.want {
				t.Errorf("Retention = %v, want %v", got.Retention, tc.want)
			}
		})
	}
}
