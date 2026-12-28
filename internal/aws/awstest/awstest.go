// Package awstest provides a fake of internal/aws's read interfaces for
// tests of the packages that consume them, such as the TUI. It counts
// calls (spec AC9), can block until a call is cancelled (AC16, AC17), and
// returns configured results or errors. It never talks to AWS.
package awstest

import (
	"context"
	"sync"

	"github.com/arinpro/cwdi/internal/aws"
)

// Fake implements aws.Instances, aws.Insights, aws.CloudWatch,
// aws.EventsReader and aws.VCPUs. Set its fields before
// use; its methods are safe for concurrent use.
type Fake struct {
	// Pages are the instance pages List delivers, in order. A page's
	// Account is its first instance's that has one, unless PageAccounts
	// gives it: a page of only unsupported engines still has one.
	Pages        [][]aws.Instance
	PageAccounts []string
	// Skipped is what List reports as unsupported engines.
	Skipped int
	// Described answers Describe by identifier; a missing one is NotFound.
	// When Errs["Describe"] fails it, an Instance holding only the
	// described one's Account comes with the error, as for an
	// unsupported engine.
	Described map[string]aws.Instance
	// Clusters answers ClusterRoles by cluster ("" for all), as roles by
	// instance identifier; a missing cluster has no members.
	Clusters map[string]map[string]bool
	// LoadResult and TopResult answer Load and Top.
	LoadResult aws.Load
	TopResult  aws.Top
	// TopByTab answers Top for a tab it holds, in place of TopResult, and
	// TopErrs fails it, after the call is counted.
	TopByTab map[aws.Group]aws.Top
	TopErrs  map[aws.Group]error
	// LoadBySlice and TopBySlice answer Load and Top for a slice they
	// hold, in place of LoadResult and TopResult (TopByTab comes first),
	// and LoadErrs fails Load for a slice, after the call is counted.
	LoadBySlice map[aws.Group]aws.Load
	TopBySlice  map[aws.Group]aws.Top
	LoadErrs    map[aws.Group]error
	// CounterLists answers CounterList by resource id; a missing one is
	// ByTable. CountersResult answers Counters.
	CounterLists   map[string]aws.CounterList
	CountersResult aws.Counters
	// MetricsResult answers CloudWatch's Metrics.
	MetricsResult aws.Metrics
	// EventsResult answers Events.
	EventsResult aws.Events
	// StatementsResult answers Statements, and DimsResult Dimensions.
	StatementsResult aws.Top
	DimsResult       aws.Dims
	// DimsByID answers Dimensions for an instance it holds, by resource
	// id, in place of DimsResult.
	DimsByID map[string]aws.Dims
	// Examples answers ExampleSQL by digest; a missing one is "" (no
	// statement in the window).
	Examples map[string]string
	// SQLTexts answers SQLText by SQL id.
	SQLTexts map[string]aws.SQLText
	// VCPUsByClass answers ForClass; a missing class is a miss (0). Unlike
	// the real lookup, the fake caches nothing, so every call counts.
	VCPUsByClass map[string]int
	// Errs makes a method fail, keyed by method name ("List", "Load", ...).
	Errs map[string]error
	// Block, when not nil, holds every call until it is closed or the
	// call's context is done.
	Block chan struct{}
	// BlockOnly, when not nil, limits Block to the methods it holds.
	BlockOnly map[string]bool

	mu           sync.Mutex
	calls        map[string]int
	cancelled    int
	lastLoad     aws.LoadQuery
	clusterCalls []string
	lastTop      aws.TopQuery
	lastStmts    aws.StatementsQuery
	lastDims     aws.DimensionsQuery
	lastText     aws.SQLTextQuery
	lastEx       aws.ExampleQuery
	lastMetrics  aws.MetricsQuery
	lastCounters aws.CountersQuery
	lastEvents   aws.EventsQuery
}

// LastExampleQuery returns the query of the latest ExampleSQL call.
func (f *Fake) LastExampleQuery() aws.ExampleQuery {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastEx
}

// LastSQLTextQuery returns the query of the latest SQLText call.
func (f *Fake) LastSQLTextQuery() aws.SQLTextQuery {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastText
}

// LastLoadQuery returns the query of the latest Load call.
func (f *Fake) LastLoadQuery() aws.LoadQuery {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastLoad
}

// LastTopQuery returns the query of the latest Top call.
func (f *Fake) LastTopQuery() aws.TopQuery {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastTop
}

// LastStatementsQuery returns the query of the latest Statements call.
func (f *Fake) LastStatementsQuery() aws.StatementsQuery {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastStmts
}

// LastDimensionsQuery returns the query of the latest Dimensions call.
func (f *Fake) LastDimensionsQuery() aws.DimensionsQuery {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastDims
}

// Calls returns how many times method was called.
func (f *Fake) Calls(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[method]
}

// Cancelled returns how many calls ended because their context was done.
func (f *Fake) Cancelled() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cancelled
}

// enter records a call to method, waits on Block, and returns the error the
// call should end with, if any.
func (f *Fake) enter(ctx context.Context, method string) error {
	f.mu.Lock()
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[method]++
	f.mu.Unlock()
	if f.Block != nil && (f.BlockOnly == nil || f.BlockOnly[method]) {
		select {
		case <-f.Block:
		case <-ctx.Done():
			f.mu.Lock()
			f.cancelled++
			f.mu.Unlock()
			return ctx.Err()
		}
	}
	return f.Errs[method]
}

// List implements aws.Instances.
func (f *Fake) List(ctx context.Context, page func(aws.Page) error) (int, error) {
	if err := f.enter(ctx, "List"); err != nil {
		return 0, err
	}
	for i, p := range f.Pages {
		got := aws.Page{Instances: p}
		if i < len(f.PageAccounts) {
			got.Account = f.PageAccounts[i]
		}
		for _, in := range p {
			if got.Account != "" {
				break
			}
			got.Account = in.Account
		}
		if err := page(got); err != nil {
			return f.Skipped, err
		}
	}
	return f.Skipped, nil
}

// Describe implements aws.Instances.
func (f *Fake) Describe(ctx context.Context, id string) (aws.Instance, error) {
	if err := f.enter(ctx, "Describe"); err != nil {
		return aws.Instance{Account: f.Described[id].Account}, err
	}
	in, ok := f.Described[id]
	if !ok {
		return aws.Instance{}, &aws.Error{Kind: aws.KindNotFound, Op: "rds:DescribeDBInstances", Code: "DBInstanceNotFound"}
	}
	return in, nil
}

// ClusterRoles implements aws.Instances. The clusters it was asked for
// are in ClusterCalls.
func (f *Fake) ClusterRoles(ctx context.Context, cluster string) (map[string]bool, error) {
	f.mu.Lock()
	f.clusterCalls = append(f.clusterCalls, cluster)
	f.mu.Unlock()
	// Like the real call, a failure may come with roles already read.
	err := f.enter(ctx, "ClusterRoles")
	return f.Clusters[cluster], err
}

// ClusterCalls returns the cluster each ClusterRoles call asked for, in
// order ("" for all).
func (f *Fake) ClusterCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.clusterCalls...)
}

// Load implements aws.Insights.
func (f *Fake) Load(ctx context.Context, q aws.LoadQuery) (aws.Load, error) {
	f.mu.Lock()
	f.lastLoad = q
	f.mu.Unlock()
	if err := f.enter(ctx, "Load"); err != nil {
		return aws.Load{}, err
	}
	if err := f.LoadErrs[q.Slice]; err != nil {
		return aws.Load{}, err
	}
	if l, ok := f.LoadBySlice[q.Slice]; ok {
		return l, nil
	}
	return f.LoadResult, nil
}

// Top implements aws.Insights.
func (f *Fake) Top(ctx context.Context, q aws.TopQuery) (aws.Top, error) {
	f.mu.Lock()
	f.lastTop = q
	f.mu.Unlock()
	if err := f.enter(ctx, "Top"); err != nil {
		return aws.Top{}, err
	}
	if err := f.TopErrs[q.Tab]; err != nil {
		return aws.Top{}, err
	}
	if t, ok := f.TopByTab[q.Tab]; ok {
		return t, nil
	}
	if t, ok := f.TopBySlice[q.Slice]; ok {
		return t, nil
	}
	return f.TopResult, nil
}

// Statements implements aws.Insights.
func (f *Fake) Statements(ctx context.Context, q aws.StatementsQuery) (aws.Top, error) {
	f.mu.Lock()
	f.lastStmts = q
	f.mu.Unlock()
	if err := f.enter(ctx, "Statements"); err != nil {
		return aws.Top{}, err
	}
	return f.StatementsResult, nil
}

// Dimensions implements aws.Insights. Like the real one it never fails:
// Errs and a cancelled Block are ignored, and DimsResult is the answer.
func (f *Fake) Dimensions(ctx context.Context, q aws.DimensionsQuery) aws.Dims {
	f.mu.Lock()
	f.lastDims = q
	f.mu.Unlock()
	_ = f.enter(ctx, "Dimensions") // the real call has no error to return
	if d, ok := f.DimsByID[q.ResourceID]; ok {
		return d
	}
	return f.DimsResult
}

// ExampleSQL implements aws.Insights.
func (f *Fake) ExampleSQL(ctx context.Context, q aws.ExampleQuery) (string, error) {
	f.mu.Lock()
	f.lastEx = q
	f.mu.Unlock()
	if err := f.enter(ctx, "ExampleSQL"); err != nil {
		return "", err
	}
	return f.Examples[q.TokenizedID], nil
}

// SQLText implements aws.Insights.
func (f *Fake) SQLText(ctx context.Context, q aws.SQLTextQuery) (aws.SQLText, error) {
	f.mu.Lock()
	f.lastText = q
	f.mu.Unlock()
	if err := f.enter(ctx, "SQLText"); err != nil {
		return aws.SQLText{}, err
	}
	return f.SQLTexts[q.SQLID], nil
}

// CounterList implements aws.Insights. Like the real one it never fails:
// Errs and a cancelled Block are ignored.
func (f *Fake) CounterList(ctx context.Context, q aws.CounterListQuery) aws.CounterList {
	_ = f.enter(ctx, "CounterList") // the real call has no error to return
	if l, ok := f.CounterLists[q.ResourceID]; ok {
		return l
	}
	return aws.CounterList{ByTable: true}
}

// Counters implements aws.Insights.
func (f *Fake) Counters(ctx context.Context, q aws.CountersQuery) (aws.Counters, error) {
	f.mu.Lock()
	f.lastCounters = q
	f.mu.Unlock()
	if err := f.enter(ctx, "Counters"); err != nil {
		return aws.Counters{}, err
	}
	return f.CountersResult, nil
}

// LastCountersQuery returns the query of the latest Counters call.
func (f *Fake) LastCountersQuery() aws.CountersQuery {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastCounters
}

// Metrics implements aws.CloudWatch.
func (f *Fake) Metrics(ctx context.Context, q aws.MetricsQuery) (aws.Metrics, error) {
	f.mu.Lock()
	f.lastMetrics = q
	f.mu.Unlock()
	if err := f.enter(ctx, "Metrics"); err != nil {
		return aws.Metrics{}, err
	}
	return f.MetricsResult, nil
}

// LastMetricsQuery returns the query of the latest Metrics call.
func (f *Fake) LastMetricsQuery() aws.MetricsQuery {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastMetrics
}

// Events implements aws.EventsReader.
func (f *Fake) Events(ctx context.Context, q aws.EventsQuery) (aws.Events, error) {
	f.mu.Lock()
	f.lastEvents = q
	f.mu.Unlock()
	if err := f.enter(ctx, "Events"); err != nil {
		return aws.Events{}, err
	}
	return f.EventsResult, nil
}

// LastEventsQuery returns the query of the latest Events call.
func (f *Fake) LastEventsQuery() aws.EventsQuery {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastEvents
}

// ForClass implements aws.VCPUs.
func (f *Fake) ForClass(ctx context.Context, class string) (int, error) {
	if err := f.enter(ctx, "ForClass"); err != nil {
		return 0, err
	}
	return f.VCPUsByClass[class], nil
}
