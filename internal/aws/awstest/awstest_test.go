package awstest_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

// The fake must satisfy the interfaces the TUI consumes.
var (
	_ aws.Instances    = (*awstest.Fake)(nil)
	_ aws.Insights     = (*awstest.Fake)(nil)
	_ aws.VCPUs        = (*awstest.Fake)(nil)
	_ aws.CloudWatch   = (*awstest.Fake)(nil)
	_ aws.EventsReader = (*awstest.Fake)(nil)
)

func TestFakeAnswersForClassAndCountsIt(t *testing.T) {
	f := &awstest.Fake{VCPUsByClass: map[string]int{"db.r6g.large": 2}}
	for class, want := range map[string]int{"db.r6g.large": 2, "db.unknown": 0} {
		if n, err := f.ForClass(context.Background(), class); err != nil || n != want {
			t.Errorf("ForClass(%s) = %d, %v; want %d, nil", class, n, err, want)
		}
	}
	if n := f.Calls("ForClass"); n != 2 {
		t.Errorf("Calls(ForClass) = %d, want 2", n)
	}
}

func TestFakeListsInPagesAndCountsCalls(t *testing.T) {
	f := &awstest.Fake{
		Pages:   [][]aws.Instance{{{ID: "a"}, {ID: "b"}}, {{ID: "c"}}},
		Skipped: 1,
	}
	var got []string
	skipped, err := f.List(context.Background(), func(page aws.Page) error {
		for _, in := range page.Instances {
			got = append(got, in.ID)
		}
		return nil
	})
	if err != nil || skipped != 1 || len(got) != 3 {
		t.Fatalf("List() = %v, %d, %v; want a b c, 1, nil", got, skipped, err)
	}
	if n := f.Calls("List"); n != 1 {
		t.Errorf("Calls(List) = %d, want 1", n)
	}
}

func TestFakeReturnsItsConfiguredError(t *testing.T) {
	denied := &aws.Error{Kind: aws.KindDenied, Op: "pi:GetResourceMetrics", Action: "pi:GetResourceMetrics"}
	f := &awstest.Fake{Errs: map[string]error{"Load": denied}}
	if _, err := f.Load(context.Background(), aws.LoadQuery{}); !errors.Is(err, denied) {
		t.Fatalf("Load() error = %v, want the configured error", err)
	}
}

func TestFakeBlocksUntilCancelledAndRecordsIt(t *testing.T) {
	f := &awstest.Fake{Block: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := f.Top(ctx, aws.TopQuery{})
		done <- err
	}()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("TopSQL() error = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("TopSQL() did not return after cancellation")
	}
	if n := f.Cancelled(); n != 1 {
		t.Errorf("Cancelled() = %d, want 1", n)
	}
}

func TestFakeReleasesBlockedCallsWhenBlockCloses(t *testing.T) {
	f := &awstest.Fake{Block: make(chan struct{}), SQLTexts: map[string]aws.SQLText{"x": {Text: "SELECT 1", Status: "AVAILABLE"}}}
	close(f.Block)
	got, err := f.SQLText(context.Background(), aws.SQLTextQuery{ResourceID: "db-X", SQLID: "x"})
	if err != nil || got.Text != "SELECT 1" {
		t.Fatalf("SQLText() = %+v, %v; want SELECT 1", got, err)
	}
}

func TestFakeAnswersExampleSQLByDigest(t *testing.T) {
	f := &awstest.Fake{Examples: map[string]string{"T1": "S1"}}
	ctx := context.Background()
	if id, err := f.ExampleSQL(ctx, aws.ExampleQuery{TokenizedID: "T1"}); id != "S1" || err != nil {
		t.Errorf("ExampleSQL(T1) = %q, %v; want S1", id, err)
	}
	if id, err := f.ExampleSQL(ctx, aws.ExampleQuery{TokenizedID: "T2"}); id != "" || err != nil {
		t.Errorf("ExampleSQL(T2) = %q, %v; want none", id, err)
	}
	if q := f.LastExampleQuery(); q.TokenizedID != "T2" {
		t.Errorf("LastExampleQuery() = %+v, want T2's", q)
	}
	if n := f.Calls("ExampleSQL"); n != 2 {
		t.Errorf("Calls(ExampleSQL) = %d, want 2", n)
	}
}

func TestFakeRecordsTheLatestQueries(t *testing.T) {
	f := &awstest.Fake{}
	ctx := context.Background()
	_, _ = f.Load(ctx, aws.LoadQuery{ResourceID: "db-A", Period: time.Second})
	_, _ = f.Load(ctx, aws.LoadQuery{ResourceID: "db-B", Period: time.Minute})
	_, _ = f.Top(ctx, aws.TopQuery{ResourceID: "db-B", Engine: "mysql"})
	if q := f.LastLoadQuery(); q.ResourceID != "db-B" || q.Period != time.Minute {
		t.Errorf("LastLoadQuery() = %+v, want db-B with a 1m period", q)
	}
	_, _ = f.SQLText(ctx, aws.SQLTextQuery{ResourceID: "db-B", SQLID: "S1"})
	if q := f.LastSQLTextQuery(); q.ResourceID != "db-B" || q.SQLID != "S1" {
		t.Errorf("LastSQLTextQuery() = %+v, want S1 on db-B", q)
	}
	if q := f.LastTopQuery(); q.ResourceID != "db-B" || q.Engine != "mysql" {
		t.Errorf("LastTopQuery() = %+v, want db-B on mysql", q)
	}
}

func TestFakePagesCarryTheirAccount(t *testing.T) {
	f := &awstest.Fake{
		Pages:        [][]aws.Instance{nil, {{ID: "a"}, {ID: "b", Account: "123456789012"}}},
		PageAccounts: []string{"210987654321"},
	}
	var got []string
	_, err := f.List(context.Background(), func(p aws.Page) error { got = append(got, p.Account); return nil })
	if err != nil || strings.Join(got, " ") != "210987654321 123456789012" {
		t.Errorf("page accounts %q, %v; want the override, then the first instance's", got, err)
	}
}

func TestFakeAnswersStatementsAndDimensionsAndCountsThem(t *testing.T) {
	stmts := aws.Top{Rows: []aws.Row{{ID: "S1"}}}
	dims := aws.Dims{Groups: []aws.Group{aws.GroupSQL, aws.GroupWaits}, ByEngine: true}
	f := &awstest.Fake{StatementsResult: stmts, DimsResult: dims}
	ctx := context.Background()
	got, err := f.Statements(ctx, aws.StatementsQuery{Digest: "D1"})
	if err != nil || len(got.Rows) != 1 || got.Rows[0].ID != "S1" {
		t.Fatalf("Statements() = %+v, %v; want the configured rows", got, err)
	}
	if q := f.LastStatementsQuery(); q.Digest != "D1" {
		t.Errorf("LastStatementsQuery() = %+v, want digest D1", q)
	}
	if d := f.Dimensions(ctx, aws.DimensionsQuery{ResourceID: "db-X"}); !d.ByEngine || len(d.Groups) != 2 {
		t.Errorf("Dimensions() = %+v, want the configured answer", d)
	}
	if q := f.LastDimensionsQuery(); q.ResourceID != "db-X" {
		t.Errorf("LastDimensionsQuery() = %+v, want db-X", q)
	}
	if f.Calls("Statements") != 1 || f.Calls("Dimensions") != 1 {
		t.Errorf("Calls = %d Statements, %d Dimensions; want 1 each", f.Calls("Statements"), f.Calls("Dimensions"))
	}
	f.Errs = map[string]error{"Statements": errors.New("boom")}
	if _, err := f.Statements(ctx, aws.StatementsQuery{}); err == nil {
		t.Error("Statements() ignored its configured error")
	}
}

func TestFakeAnswersBySlice(t *testing.T) {
	byUser := aws.Load{BySlice: []aws.Series{{Name: "app"}}}
	usersTop := aws.Top{Partitions: []string{"app"}}
	rejected := errors.New("rejected")
	f := &awstest.Fake{LoadResult: aws.Load{BySlice: []aws.Series{{Name: "CPU"}}},
		LoadBySlice: map[aws.Group]aws.Load{aws.GroupUsers: byUser},
		LoadErrs:    map[aws.Group]error{aws.GroupHosts: rejected},
		TopResult:   aws.Top{Partitions: []string{"CPU"}},
		TopBySlice:  map[aws.Group]aws.Top{aws.GroupUsers: usersTop}}
	ctx := context.Background()
	if got, _ := f.Load(ctx, aws.LoadQuery{Slice: aws.GroupUsers}); got.BySlice[0].Name != "app" {
		t.Errorf("Load(users) = %+v, want LoadBySlice's", got)
	}
	if got, _ := f.Load(ctx, aws.LoadQuery{}); got.BySlice[0].Name != "CPU" {
		t.Errorf("Load(waits) = %+v, want LoadResult", got)
	}
	if _, err := f.Load(ctx, aws.LoadQuery{Slice: aws.GroupHosts}); !errors.Is(err, rejected) {
		t.Errorf("Load(hosts) error = %v, want LoadErrs'", err)
	}
	if got, _ := f.Top(ctx, aws.TopQuery{Slice: aws.GroupUsers}); got.Partitions[0] != "app" {
		t.Errorf("Top(by users) = %+v, want TopBySlice's", got)
	}
	if n := f.Calls("Load"); n != 3 {
		t.Errorf("Calls(Load) = %d, want 3: a failed slice still counts", n)
	}
}

func TestFakeAnswersDimensionsByInstance(t *testing.T) {
	f := &awstest.Fake{DimsResult: aws.Dims{Groups: []aws.Group{aws.GroupSQL}},
		DimsByID: map[string]aws.Dims{"db-B": {Groups: []aws.Group{aws.GroupHosts}}}}
	ctx := context.Background()
	if got := f.Dimensions(ctx, aws.DimensionsQuery{ResourceID: "db-B"}); len(got.Groups) != 1 || got.Groups[0] != aws.GroupHosts {
		t.Errorf("Dimensions(db-B) = %+v, want DimsByID's", got)
	}
	if got := f.Dimensions(ctx, aws.DimensionsQuery{ResourceID: "db-A"}); got.Groups[0] != aws.GroupSQL {
		t.Errorf("Dimensions(db-A) = %+v, want DimsResult", got)
	}
}

func TestFakeAnswersTopByTab(t *testing.T) {
	hosts := aws.Top{Rows: []aws.Row{{ID: "h1"}}}
	rejected := errors.New("rejected")
	f := &awstest.Fake{TopResult: aws.Top{Rows: []aws.Row{{ID: "s1"}}},
		TopByTab: map[aws.Group]aws.Top{aws.GroupHosts: hosts},
		TopErrs:  map[aws.Group]error{aws.GroupUsers: rejected}}
	ctx := context.Background()
	if got, _ := f.Top(ctx, aws.TopQuery{Tab: aws.GroupHosts}); len(got.Rows) != 1 || got.Rows[0].ID != "h1" {
		t.Errorf("Top(hosts) = %+v, want TopByTab's", got)
	}
	if got, _ := f.Top(ctx, aws.TopQuery{Tab: aws.GroupSQL}); got.Rows[0].ID != "s1" {
		t.Errorf("Top(SQL) = %+v, want TopResult", got)
	}
	if _, err := f.Top(ctx, aws.TopQuery{Tab: aws.GroupUsers}); !errors.Is(err, rejected) {
		t.Errorf("Top(users) error = %v, want TopErrs'", err)
	}
	if n := f.Calls("Top"); n != 3 {
		t.Errorf("Calls(Top) = %d, want 3: a failed tab still counts", n)
	}
}
