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
	return fleetWithARNs(t, engines, nil)
}

// fleetWithARNs is fleet with instance i's ARN replaced by arns[i], so a
// test can give some instances an unreadable one; the rest are in
// account 123456789012.
func fleetWithARNs(t *testing.T, engines []string, arns map[int]string) *fixtureTransport {
	t.Helper()
	arnOf := func(i int) string {
		if a, ok := arns[i]; ok {
			return a
		}
		return fmt.Sprintf("arn:aws:rds:eu-west-1:123456789012:db:db-%03d", i)
	}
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
			fmt.Fprintf(&b, `<DBInstance><DBInstanceArn>%s</DBInstanceArn><DBInstanceIdentifier>db-%03d</DBInstanceIdentifier><DbiResourceId>db-RES%03d</DbiResourceId><Engine>%s</Engine><DBInstanceClass>db.r6g.large</DBInstanceClass><DBInstanceStatus>available</DBInstanceStatus><PerformanceInsightsEnabled>true</PerformanceInsightsEnabled></DBInstance>`, arnOf(i), i, i, engines[i])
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
	skipped, err := newTestSession(t, rt).Instances().List(context.Background(), func(page Page) error {
		got += len(page.Instances)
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
	skipped, err := newTestSession(t, rt).Instances().List(context.Background(), func(page Page) error {
		for _, in := range page.Instances {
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
	_, err := newTestSession(t, rt).Instances().List(context.Background(), func(Page) error {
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
	_, err := newTestSession(t, rt).Instances().List(context.Background(), func(Page) error { return stop })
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
		PIEnabled: true, MonitoringInterval: 60, ProcessorVCPUs: 8, Account: "123456789012", Retention: 7 * 24 * time.Hour,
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

func TestAccountFromARN(t *testing.T) {
	tests := []struct{ name, arn, want string }{
		{"aws", "arn:aws:rds:eu-west-1:123456789012:db:orders", "123456789012"},
		{"China", "arn:aws-cn:rds:cn-north-1:210987654321:db:orders", "210987654321"},
		{"GovCloud", "arn:aws-us-gov:rds:us-gov-west-1:000000000001:db:orders", "000000000001"},
		{"eleven digits", "arn:aws:rds:eu-west-1:12345678901:db:orders", ""},
		{"thirteen digits", "arn:aws:rds:eu-west-1:1234567890123:db:orders", ""},
		{"letters", "arn:aws:rds:eu-west-1:12345678901a:db:orders", ""},
		{"escape sequence", "arn:aws:rds:eu-west-1:\x1b]52;c;x\a:db:orders", ""},
		{"non-ASCII digits", "arn:aws:rds:eu-west-1:١٢٣٤٥٦٧٨٩٠١٢:db:orders", ""},
		{"empty", "", ""},
		{"not an ARN", "orders-writer", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := accountFromARN(tc.arn); got != tc.want {
				t.Errorf("accountFromARN(%q) = %q, want %q", tc.arn, got, tc.want)
			}
		})
	}
}

func FuzzAccountFromARN(f *testing.F) {
	for _, s := range []string{"arn:aws:rds:eu-west-1:123456789012:db:orders", "arn:aws:rds::12:db:x", "arn:::::", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := accountFromARN(s)
		if got == "" {
			return
		}
		if len(got) != 12 || strings.Trim(got, "0123456789") != "" {
			t.Errorf("accountFromARN(%q) = %q, want twelve ASCII digits or nothing", s, got)
		}
	})
}

func TestListReportsTheAccountEvenForUnsupportedPages(t *testing.T) {
	// The first page holds only engines cwdi skips.
	rt := fleet(t, append(repeat("docdb", 100), "postgres"))
	var accounts []string
	var listed int
	_, err := newTestSession(t, rt).Instances().List(context.Background(), func(p Page) error {
		accounts = append(accounts, p.Account)
		listed += len(p.Instances)
		return nil
	})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(accounts) != 2 || accounts[0] != "123456789012" || accounts[1] != "123456789012" || listed != 1 {
		t.Errorf("page accounts %q with %d instances, want the account on both pages, unsupported-only included", accounts, listed)
	}
}

func TestListIgnoresUnreadableARNs(t *testing.T) {
	rt := fleetWithARNs(t, []string{"postgres", "postgres", "postgres"}, map[int]string{
		0: "arn:aws:rds:eu-west-1:not-an-account:db:db-000",
		1: "arn:aws:rds:eu-west-1:210987654321:db:db-001",
		// The third is the default account: the first readable one wins.
	})
	var page Page
	_, err := newTestSession(t, rt).Instances().List(context.Background(), func(p Page) error { page = p; return nil })
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if page.Account != "210987654321" {
		t.Errorf("page account %q, want the first readable one, not a later one", page.Account)
	}
	if page.Instances[0].Account != "" || page.Instances[1].Account != "210987654321" {
		t.Errorf("instance accounts %q, %q, want none for the unreadable ARN", page.Instances[0].Account, page.Instances[1].Account)
	}
}

func TestDescribeGivesTheAccountWithUnsupportedError(t *testing.T) {
	body := bytes.Replace(readFixture(t, "rds/describe-one.xml"), []byte("<Engine>aurora-postgresql</Engine>"), []byte("<Engine>docdb</Engine>"), 1)
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response { return rdsReply(http.StatusOK, body) }}
	in, err := newTestSession(t, rt).Instances().Describe(context.Background(), "orders-writer")
	if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindUnsupported {
		t.Fatalf("Describe(docdb) error = %v, want KindUnsupported", err)
	}
	if in.Account != "123456789012" || in.ID != "" {
		t.Errorf("Describe(docdb) = %+v, want only the account set alongside the error", in)
	}
	rt = &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return rdsReply(http.StatusOK, readFixture(t, "rds/describe-one.xml"))
	}}
	if in, err := newTestSession(t, rt).Instances().Describe(context.Background(), "orders-writer"); err != nil || in.Account != "123456789012" {
		t.Errorf("Describe() = account %q, %v, want 123456789012", in.Account, err)
	}
}
