package aws_test

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/arinpro/cwdi/internal/aws"
)

// Open's result depends on the machine's AWS configuration, so this
// example is compiled but not run.
func ExampleOpen() {
	s, err := aws.Open(context.Background(), aws.Settings{Region: "eu-west-1"})
	if errors.Is(err, aws.ErrNoRegion) {
		fmt.Println("set --region or AWS_REGION")
		return
	}
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(s.Region())
	_, _ = s.Instances().List(context.Background(), func(page aws.Page) error {
		for _, in := range page.Instances {
			fmt.Println(in.ID, in.Engine)
		}
		return nil
	})
}

func ExampleEngineFor() {
	for _, name := range []string{"aurora-postgresql", "docdb"} {
		e, ok := aws.EngineFor(name)
		fmt.Println(name, ok, e.TopSQLGroup)
	}
	// Output:
	// aurora-postgresql true db.sql_tokenized
	// docdb false
}

func ExampleError() {
	var err error = &aws.Error{Kind: aws.KindDenied, Op: "pi:GetResourceMetrics", Action: "pi:GetResourceMetrics", Code: "NotAuthorizedException"}
	if e, ok := errors.AsType[*aws.Error](err); ok && e.Kind == aws.KindDenied {
		fmt.Println("missing permission:", e.Action)
	}
	fmt.Println(err)
	// Output:
	// missing permission: pi:GetResourceMetrics
	// pi:GetResourceMetrics: access denied: missing permission pi:GetResourceMetrics
}

// ForClass needs AWS credentials, so this example is compiled but not run.
func ExampleVCPUs() {
	s, err := aws.Open(context.Background(), aws.Settings{Region: "eu-west-1"})
	if err != nil {
		fmt.Println(err)
		return
	}
	in := aws.Instance{Class: "db.r6g.large", ResourceID: "db-ABC"}
	// ADR 0019's order: ProcessorFeatures, then the load call's counter,
	// then EC2.
	n, askLoad := in.KnownVCPUs()
	if n == 0 && askLoad {
		end := time.Now()
		l, err := s.Insights().Load(context.Background(), aws.LoadQuery{
			ResourceID: in.ResourceID, Start: end.Add(-time.Hour), End: end, Period: time.Minute, WithVCPUs: true,
		})
		for _, p := range l.VCPUs {
			if err == nil && !p.Missing && p.Value > 0 {
				n = int(p.Value) // the latest point with a value
			}
		}
	}
	if n == 0 && !in.Serverless() {
		// One EC2 call for the class at most; a later lookup is cached.
		n, err = s.VCPUs().ForClass(context.Background(), in.Class)
	}
	fmt.Println(n, err)
}

// Full text needs AWS credentials, so this example is compiled but not
// run. A top-SQL row is a digest; its full text is that of the heaviest
// statement of the digest in the window.
func ExampleInsights_ExampleSQL() {
	s, err := aws.Open(context.Background(), aws.Settings{Region: "eu-west-1"})
	if err != nil {
		fmt.Println(err)
		return
	}
	ctx, in := context.Background(), aws.Instance{ResourceID: "db-ABC", Engine: "postgres"}
	top, err := s.Insights().Top(ctx, aws.TopQuery{ResourceID: in.ResourceID, Engine: in.Engine, Start: time.Now().Add(-time.Hour), End: time.Now(), Period: time.Minute})
	if err != nil || len(top.Rows) == 0 {
		return
	}
	id, err := s.Insights().ExampleSQL(ctx, aws.ExampleQuery{ResourceID: in.ResourceID, TokenizedID: top.Rows[0].ID, Start: top.Start, End: top.End, Period: time.Minute})
	if err != nil || id == "" {
		fmt.Println("no statement of this digest in this window")
		return
	}
	text, err := s.Insights().SQLText(ctx, aws.SQLTextQuery{ResourceID: in.ResourceID, SQLID: id})
	if err == nil && text.Truncated {
		fmt.Printf("[truncated by Performance Insights at %d bytes]\n", len(text.Text))
	}
}

// Open's result depends on the machine's AWS configuration, so this
// example is compiled but not run.
func ExampleInsights_Dimensions() {
	s, err := aws.Open(context.Background(), aws.Settings{Region: "eu-west-1"})
	if err != nil {
		fmt.Println(err)
		return
	}
	dims := s.Insights().Dimensions(context.Background(), aws.DimensionsQuery{ResourceID: "db-ABC", Engine: "postgres"})
	if dims.ByEngine {
		fmt.Println("going by the engine")
	}
	fmt.Println(len(dims.Groups), "ways to split load")
}

// Open's result depends on the machine's AWS configuration, so this
// example is compiled but not run.
func ExampleInsights_Statements() {
	s, err := aws.Open(context.Background(), aws.Settings{Region: "eu-west-1"})
	if err != nil {
		fmt.Println(err)
		return
	}
	ctx, in := context.Background(), aws.Instance{ResourceID: "db-ABC", Engine: "postgres"}
	q := aws.TopQuery{ResourceID: in.ResourceID, Engine: in.Engine, Tab: aws.GroupSQL, Slice: aws.GroupUsers, Start: time.Now().Add(-time.Hour), End: time.Now(), Period: time.Minute}
	top, err := s.Insights().Top(ctx, q)
	if err != nil || len(top.Rows) == 0 {
		return
	}
	stmts, err := s.Insights().Statements(ctx, aws.StatementsQuery{ResourceID: in.ResourceID, Digest: top.Rows[0].ID, Slice: q.Slice, Start: top.Start, End: top.End, Period: q.Period})
	if err == nil && len(stmts.Rows) == 0 {
		fmt.Println("no statements captured for this digest")
	}
}

func ExampleCloudWatchPeriod() {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	// A 15-minute window of the load chart's 1-second points: CloudWatch's
	// RDS metrics have nothing finer than a minute.
	fmt.Println(aws.CloudWatchPeriod(now.Add(-15*time.Minute), now, time.Second))
	// Twenty days back, CloudWatch keeps only 5-minute data.
	fmt.Println(aws.CloudWatchPeriod(now.Add(-20*24*time.Hour), now, time.Minute))
	// Output:
	// 1m0s
	// 5m0s
}

// Metrics needs AWS credentials, so this example is compiled but not run.
func ExampleCloudWatch() {
	s, err := aws.Open(context.Background(), aws.Settings{Region: "eu-west-1"})
	if err != nil {
		fmt.Println(err)
		return
	}
	now := time.Now()
	m, err := s.CloudWatch().Metrics(context.Background(), aws.MetricsQuery{
		InstanceID: "orders-db", Start: now.Add(-time.Hour), End: now, Period: time.Minute, Now: now,
		Metrics: []aws.CWMetric{{Name: "FreeableMemory", Stat: "Average"}, {Name: "FreeStorageSpace", Stat: "Minimum"}},
	})
	if e, ok := errors.AsType[*aws.Error](err); ok && e.Kind == aws.KindDenied {
		fmt.Println("needs", e.Action)
		return
	}
	for _, series := range m.Series {
		fmt.Println(series.Metric.Name, len(series.Points), "points at", m.Period)
	}
}

// Events needs AWS credentials, so this example is compiled but not run.
func ExampleEventsReader() {
	s, err := aws.Open(context.Background(), aws.Settings{Region: "eu-west-1"})
	if err != nil {
		fmt.Println(err)
		return
	}
	now := time.Now()
	ev, err := s.Events().Events(context.Background(), aws.EventsQuery{
		InstanceID: "orders-db-1", Cluster: "orders-db", Start: now.Add(-24 * time.Hour), End: now, Now: now,
	})
	switch {
	case err != nil:
		fmt.Println(err)
	case ev.TooOld:
		fmt.Println("RDS keeps events for 14 days")
	default:
		for _, e := range ev.List {
			fmt.Println(e.Time.Format(time.RFC3339), e.Categories, e.FromCluster)
		}
	}
}

func ExampleWidgetsFor() {
	ws := aws.WidgetsFor("oracle-ee") // an Oracle edition: Oracle's widgets
	fmt.Println(len(ws), ws[0].Title, ws[0].Unit)
	for _, s := range ws[3].Series {
		fmt.Println(ws[3].Title+":", s.Name, s.Stat)
	}
	fmt.Println(aws.WidgetsFor("db2-se") == nil)
	// Output:
	// 14 CPU Utilization Percent
	// EBS I/O operations: os.diskIO.readIOsPS avg
	// EBS I/O operations: os.diskIO.writeIOsPS avg
	// true
}

func ExampleExpand() {
	ws := aws.WidgetsFor("postgres")[4:6] // the two per-volume widgets
	list := aws.CounterList{Names: map[string]bool{
		"os.diskIO.nvme1n1.readIOsPS": true, "os.diskIO.nvme2n1.readIOsPS": true,
		"os.diskIO.rdsdev.readIOsPS":   true, // an aggregate, not a device: left out
		"os.diskIO.nvme1n1.writeIOsPS": true,
	}}
	for _, w := range aws.Expand(ws, list) {
		for _, s := range w.Series {
			fmt.Println(w.Title+":", s.Volume)
		}
	}
	denied := aws.Expand(ws, aws.CounterList{ByTable: true, Denied: true})
	fmt.Println(len(denied), len(denied[0].Series))
	// Output:
	// EBS IO read operations by volume: nvme1n1
	// EBS IO read operations by volume: nvme2n1
	// EBS IO write operations by volume: nvme1n1
	// 2 0
}
