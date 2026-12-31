//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/jackc/pgx/v5"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/test/integration/emulator"
)

// readPolicy grants exactly the reads cwdi makes: the documented IAM
// policy (spec AC22).
const readPolicy = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":[` +
	`"rds:DescribeDBInstances","pi:GetResourceMetrics","pi:DescribeDimensionKeys","pi:GetDimensionKeyDetails",` +
	`"ec2:DescribeInstanceTypes"],"Resource":"*"}]}`

// These tests run cwdi's AWS layer against the pinned AWS Emulator, over
// real SigV4 signing and TLS (ADR 0012). Setup that changes state goes
// through plain SDK clients: cwdi itself can't make those calls.

// cwdiReads are the only operations cwdi may send (ADR 0009).
var cwdiReads = []string{"DescribeDBInstances", "DescribeDBClusters", "GetResourceMetrics", "DescribeDimensionKeys", "GetDimensionKeyDetails", "ListAvailableResourceDimensions", "ListAvailableResourceMetrics", "DescribeInstanceTypes", "GetMetricData", "DescribeEvents"}

const testPassword = "cwdi-test-password-1"

func openSession(t *testing.T, profile string) *aws.Session {
	t.Helper()
	s, err := aws.Open(context.Background(), aws.Settings{Profile: profile})
	if err != nil {
		t.Fatalf("aws.Open() error = %v", err)
	}
	return s
}

// createInstance creates a postgres instance with Performance Insights on.
func createInstance(t *testing.T, ctx context.Context, r *rds.Client, id string) {
	t.Helper()
	_, err := r.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: awssdk.String(id), DBInstanceClass: awssdk.String("db.t4g.micro"),
		Engine: awssdk.String("postgres"), DBName: awssdk.String("app"),
		MasterUsername: awssdk.String("cwdi"), MasterUserPassword: awssdk.String(testPassword),
		AllocatedStorage: awssdk.Int32(20), EnablePerformanceInsights: awssdk.Bool(true),
	})
	if err != nil {
		t.Fatalf("CreateDBInstance(%s): %v", id, err)
	}
}

// waitAvailable waits for an instance to become available and returns
// its endpoint port.
func waitAvailable(t *testing.T, ctx context.Context, r *rds.Client, id string) int32 {
	t.Helper()
	var port int32
	err := emulator.WaitFor(ctx, 2*time.Minute, func(ctx context.Context) error {
		out, err := r.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: awssdk.String(id)})
		if err != nil {
			return err
		}
		d := out.DBInstances[0]
		if s := awssdk.ToString(d.DBInstanceStatus); s != "available" {
			return fmt.Errorf("status %s", s)
		}
		port = awssdk.ToInt32(d.Endpoint.Port)
		return nil
	})
	if err != nil {
		t.Fatalf("%s never became available: %v", id, err)
	}
	return port
}

// The other half of AC19, that a refused operation never reaches the
// emulator, needs a session's unexported clients: it is tested in
// internal/aws (allowlist_integration_test.go).
func TestEmulatorAcceptsEveryReadCwdiSigns(t *testing.T) {
	ctx := context.Background()
	e := emulator.Start(t)
	r := rds.NewFromConfig(e.SetupConfig(t))
	createInstance(t, ctx, r, "reads-1")
	waitAvailable(t, ctx, r, "reads-1")
	rec := e.Recorder(t)
	e.UseFor(t, rec.URL, "")
	s := openSession(t, "")

	var account string
	if _, err := s.Instances().List(ctx, func(p aws.Page) error { account = p.Account; return nil }); err != nil {
		t.Fatalf("List() error = %v", err)
	}
	in, err := s.Instances().Describe(ctx, "reads-1")
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	// The emulator's ARNs name an account like AWS's (ADR 0016).
	if account == "" || in.Account != account {
		t.Errorf("listing account %q, Describe account %q: want the same twelve digits", account, in.Account)
	}
	if _, err := s.Insights().Top(ctx, aws.TopQuery{ResourceID: in.ResourceID, Engine: in.Engine, Start: time.Now().Add(-time.Hour), End: time.Now(), Period: time.Minute}); err != nil {
		t.Fatalf("Top() error = %v", err)
	}
	// The emulator answers these two with errors (grouped load is 501, the
	// id is unknown); what matters here is what reached it and how.
	_, _ = s.Insights().Load(ctx, aws.LoadQuery{ResourceID: in.ResourceID, Start: time.Now().Add(-time.Hour), End: time.Now(), Period: time.Minute})
	_, _ = s.Insights().ExampleSQL(ctx, aws.ExampleQuery{ResourceID: in.ResourceID, TokenizedID: "UNKNOWN", Start: time.Now().Add(-time.Hour), End: time.Now(), Period: time.Minute})
	_, _ = s.Insights().SQLText(ctx, aws.SQLTextQuery{ResourceID: in.ResourceID, SQLID: "UNKNOWN"})
	_, _ = s.VCPUs().ForClass(ctx, in.Class)
	_, _ = s.Instances().ClusterRoles(ctx, "")
	// R2's reads: the emulator may not serve them, but they must be signed
	// and reach it (ADR 0017).
	_ = s.Insights().Dimensions(ctx, aws.DimensionsQuery{ResourceID: in.ResourceID, Engine: in.Engine})
	_, _ = s.Insights().Statements(ctx, aws.StatementsQuery{ResourceID: in.ResourceID, Digest: "UNKNOWN", Start: time.Now().Add(-time.Hour), End: time.Now(), Period: time.Minute})
	// R3's reads: likewise signed and sent, served or not (ADR 0009).
	_, _ = s.CloudWatch().Metrics(ctx, aws.MetricsQuery{InstanceID: in.ID, Start: time.Now().Add(-time.Hour), End: time.Now(), Now: time.Now(), Metrics: []aws.CWMetric{{Name: "FreeableMemory", Stat: "Average"}}})
	_, _ = s.Events().Events(ctx, aws.EventsQuery{InstanceID: in.ID, Start: time.Now().Add(-time.Hour), End: time.Now(), Now: time.Now()})
	list := s.Insights().CounterList(ctx, aws.CounterListQuery{ResourceID: in.ResourceID})
	_, _ = s.Insights().Counters(ctx, aws.CountersQuery{ResourceID: in.ResourceID, Start: time.Now().Add(-time.Hour), End: time.Now(), Period: time.Minute, Widgets: aws.Expand(aws.WidgetsFor(in.Engine), list)})

	calls := rec.Calls()
	if len(calls) < 9 {
		t.Fatalf("%d calls reached the emulator, want at least 9: %+v", len(calls), calls)
	}
	reached := map[string]bool{}
	for _, c := range calls {
		reached[c.Op] = true
	}
	for _, op := range []string{"ListAvailableResourceDimensions", "ListAvailableResourceMetrics", "GetMetricData", "DescribeEvents"} {
		if !reached[op] {
			t.Errorf("%s never reached the emulator: %+v", op, calls)
		}
	}
	// Top, ExampleSQL and Statements each make one.
	ddk := 0
	for _, c := range calls {
		if c.Op == "DescribeDimensionKeys" {
			ddk++
		}
	}
	if ddk != 3 {
		t.Errorf("%d DescribeDimensionKeys calls reached the emulator, want 3 (Top, ExampleSQL, Statements): %+v", ddk, calls)
	}
	for _, c := range calls {
		// cwdi's API can only send reads; this catches the SDK adding a
		// call of its own (such as endpoint discovery) that IAM would need.
		if !slices.Contains(cwdiReads, c.Op) {
			t.Errorf("%s reached the emulator; cwdi may send only %v (AC19)", c.Op, cwdiReads)
		}
		if c.KeyID != e.KeyID || c.Status == 403 {
			t.Errorf("%s signed with %q got %d, want signed with the emulator's key and accepted", c.Op, c.KeyID, c.Status)
		}
	}
}

func TestEmulatorVCPUsForClassAsksEC2OncePerClass(t *testing.T) {
	ctx := context.Background()
	e := emulator.Start(t)
	rec := e.Recorder(t)
	e.UseFor(t, rec.URL, "")
	v := openSession(t, "").VCPUs()
	for range 2 {
		// t4g.micro has 2 vCPUs in EC2, and the emulator serves EC2's data.
		if n, err := v.ForClass(ctx, "db.t4g.micro"); err != nil || n != 2 {
			t.Fatalf("ForClass(db.t4g.micro) = %d, %v; want 2, nil", n, err)
		}
	}
	asks := 0
	for _, c := range rec.Calls() {
		if c.Op == "DescribeInstanceTypes" {
			asks++
		}
	}
	if asks != 1 {
		t.Errorf("DescribeInstanceTypes calls = %d, want 1 for two lookups of one class (ADR 0010)", asks)
	}
}

func TestEmulatorEndpointOverrideIsReported(t *testing.T) {
	e := emulator.Start(t)
	e.UseFor(t, e.Endpoint, "")
	s := openSession(t, "")
	if got := s.Endpoint(); got != e.Endpoint {
		t.Errorf("Endpoint() = %q, want %q (AC24)", got, e.Endpoint)
	}
	if _, err := s.Instances().List(context.Background(), func(aws.Page) error { return nil }); err != nil {
		t.Fatalf("List() through the override = %v, want it to reach the emulator over its TLS", err)
	}
}

func TestEmulatorTopSQLAndTextFromGeneratedActivity(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	e := emulator.Start(t)
	setup := e.SetupConfig(t)
	r := rds.NewFromConfig(setup)
	createInstance(t, ctx, r, "activity-1")

	port := waitAvailable(t, ctx, r, "activity-1")
	if port >= emulator.ListenerBase+emulator.ListenerPorts {
		t.Fatalf("instance port %d is outside the published %d ports from %d", port, emulator.ListenerPorts, emulator.ListenerBase)
	}

	// The emulated engine requires TLS, with a certificate from the
	// emulator's CA.
	conn, err := pgx.Connect(ctx, fmt.Sprintf("postgres://cwdi:%s@127.0.0.1:%d/app?sslmode=verify-full&sslrootcert=%s",
		testPassword, port, url.QueryEscape(e.CAFile)))
	if err != nil {
		t.Fatalf("connect to the emulated postgres: %v", err)
	}
	defer conn.Close(ctx)
	for _, q := range []string{"CREATE TABLE cwdi_orders (id int, total int)", "INSERT INTO cwdi_orders VALUES (1, 10)"} {
		if _, err := conn.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	for i := range 50 {
		rows, err := conn.Query(ctx, fmt.Sprintf("SELECT total FROM cwdi_orders WHERE id = %d", i))
		if err != nil {
			t.Fatalf("query: %v", err)
		}
		rows.Close()
	}

	e.UseFor(t, e.Endpoint, "")
	s := openSession(t, "")
	in, err := s.Instances().Describe(ctx, "activity-1")
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	var top aws.Top
	err = emulator.WaitFor(ctx, 2*time.Minute, func(ctx context.Context) error {
		top, err = s.Insights().Top(ctx, aws.TopQuery{ResourceID: in.ResourceID, Engine: in.Engine, Start: time.Now().Add(-time.Hour), End: time.Now(), Period: time.Minute})
		if err != nil {
			return err
		}
		for _, row := range top.Rows {
			if strings.Contains(row.Text, "cwdi_orders") {
				return nil
			}
		}
		return errors.New("no top SQL row for cwdi_orders yet")
	})
	if err != nil {
		t.Fatalf("Top() never showed the generated activity: %v (rows %+v)", err, top.Rows)
	}
	if len(top.Rows) > 25 {
		t.Errorf("%d top SQL rows, want at most 25 (AC10)", len(top.Rows))
	}

	// cwdi's rows are tokenized digests; full text is keyed by a db.sql
	// id, which ExampleSQL finds from the digest (AC12). The orders digest
	// must lead to an orders statement, never to another digest's.
	var digest string
	for _, row := range top.Rows {
		if strings.Contains(row.Text, "cwdi_orders") {
			digest = row.ID
			break
		}
	}
	if digest == "" {
		t.Fatalf("no cwdi_orders digest among %d top-SQL rows", len(top.Rows))
	}
	sqlID, err := s.Insights().ExampleSQL(ctx, aws.ExampleQuery{ResourceID: in.ResourceID, TokenizedID: digest, Start: top.Start, End: top.End, Period: time.Minute})
	if err != nil || sqlID == "" {
		t.Fatalf("ExampleSQL(%s) = %q, %v; want the digest's heaviest statement", digest, sqlID, err)
	}
	text, err := s.Insights().SQLText(ctx, aws.SQLTextQuery{ResourceID: in.ResourceID, SQLID: sqlID})
	if err != nil {
		t.Fatalf("SQLText() error = %v", err)
	}
	if text.Status != "AVAILABLE" || !strings.Contains(text.Text, "cwdi_orders") {
		t.Errorf("SQLText() = %+v, want the available full text (AC12)", text)
	}
}

func TestEmulatorAssumeRoleProfileSignsWithTheRoleSession(t *testing.T) {
	ctx := context.Background()
	e := emulator.Start(t)
	roles := iam.NewFromConfig(e.SetupConfig(t))
	_, err := roles.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName: awssdk.String("cwdi-test"),
		AssumeRolePolicyDocument: awssdk.String(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow",` +
			`"Principal":{"AWS":"arn:aws:iam::000000000000:root"},"Action":"sts:AssumeRole"}]}`),
	})
	if err != nil {
		t.Fatalf("setup CreateRole: %v", err)
	}
	// The emulator evaluates IAM for role sessions, so the role needs
	// cwdi's read policy.
	_, err = roles.PutRolePolicy(ctx, &iam.PutRolePolicyInput{
		RoleName: awssdk.String("cwdi-test"), PolicyName: awssdk.String("cwdi-read"), PolicyDocument: awssdk.String(readPolicy),
	})
	if err != nil {
		t.Fatalf("setup PutRolePolicy: %v", err)
	}
	rec := e.Recorder(t)
	e.UseFor(t, rec.URL, "[profile cwdi-role]\nrole_arn = arn:aws:iam::000000000000:role/cwdi-test\nsource_profile = default\nregion = us-east-1\n")
	t.Setenv("AWS_ENDPOINT_URL_STS", rec.URL)

	if _, err := openSession(t, "cwdi-role").Instances().List(ctx, func(aws.Page) error { return nil }); err != nil {
		t.Fatalf("List() with an assume-role profile = %v", err)
	}
	var assumed, listed bool
	for _, c := range rec.Calls() {
		switch c.Op {
		case "AssumeRole":
			assumed = c.KeyID == e.KeyID && c.Status == 200
		case "DescribeDBInstances":
			listed = true
			// Signed with the source key would mean the role was ignored.
			if c.KeyID == e.KeyID || !c.Token {
				t.Errorf("DescribeDBInstances signed with %q (token %v), want the role session's key and token", c.KeyID, c.Token)
			}
		}
	}
	if !assumed || !listed {
		t.Errorf("calls %+v: want AssumeRole signed with the source key, then the listing", rec.Calls())
	}
}

// TestEmulatorTopSQLWithStatisticsAnswersTwice asks for top SQL with
// R1b's statistics twice. Whether the emulator takes AdditionalMetrics or
// refuses them, both calls answer, and a refusal costs one retry for the
// whole session (FB2): at most three DescribeDimensionKeys, one refused.
func TestEmulatorTopSQLWithStatisticsAnswersTwice(t *testing.T) {
	ctx := context.Background()
	e := emulator.Start(t)
	r := rds.NewFromConfig(e.SetupConfig(t))
	createInstance(t, ctx, r, "stats-1")
	waitAvailable(t, ctx, r, "stats-1")
	rec := e.Recorder(t)
	e.UseFor(t, rec.URL, "")
	s := openSession(t, "")
	in, err := s.Instances().Describe(ctx, "stats-1")
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	for range 2 {
		if _, err := s.Insights().Top(ctx, aws.TopQuery{ResourceID: in.ResourceID, Engine: in.Engine, Start: time.Now().Add(-time.Hour), End: time.Now(), Period: time.Minute}); err != nil {
			t.Fatalf("Top() error = %v", err)
		}
	}
	var statuses []int
	for _, c := range rec.Calls() {
		if c.Op == "DescribeDimensionKeys" {
			statuses = append(statuses, c.Status)
		}
	}
	refused := len(statuses) - 2
	if refused < 0 || refused > 1 || slices.Index(statuses, 200) < refused {
		t.Errorf("DescribeDimensionKeys statuses %v; want two answers, after at most one refusal", statuses)
	}
	t.Logf("DescribeDimensionKeys statuses: %v", statuses)
}

// TestEmulatorClusterRolesNameTheWriter creates an Aurora PostgreSQL
// cluster with one instance and reads its role the way a listing does,
// then the way --instance does (R1b B13, ADR 0014).
func TestEmulatorClusterRolesNameTheWriter(t *testing.T) {
	ctx := context.Background()
	e := emulator.Start(t)
	r := rds.NewFromConfig(e.SetupConfig(t))
	if _, err := r.CreateDBCluster(ctx, &rds.CreateDBClusterInput{
		DBClusterIdentifier: awssdk.String("roles-c"), Engine: awssdk.String("aurora-postgresql"),
		MasterUsername: awssdk.String("cwdi"), MasterUserPassword: awssdk.String(testPassword),
	}); err != nil {
		t.Fatalf("CreateDBCluster: %v", err)
	}
	if _, err := r.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: awssdk.String("roles-w"), DBClusterIdentifier: awssdk.String("roles-c"),
		DBInstanceClass: awssdk.String("db.r6g.large"), Engine: awssdk.String("aurora-postgresql"),
	}); err != nil {
		t.Fatalf("CreateDBInstance in the cluster: %v", err)
	}
	e.UseFor(t, e.Endpoint, "")
	s := openSession(t, "")
	for _, cluster := range []string{"", "roles-c"} {
		roles, err := s.Instances().ClusterRoles(ctx, cluster)
		if err != nil {
			t.Fatalf("ClusterRoles(%q) error = %v", cluster, err)
		}
		if w, ok := roles["roles-w"]; !ok || !w {
			t.Errorf("ClusterRoles(%q) = %v, want roles-w as the writer", cluster, roles)
		}
	}
}
