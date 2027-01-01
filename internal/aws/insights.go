package aws

import (
	"context"
	"errors"
	"math"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/pi"
	pitypes "github.com/aws/aws-sdk-go-v2/service/pi/types"
	"github.com/aws/smithy-go"
)

// Limits from the spec: 10 waits plus "other" in the chart (AC6), and up
// to 25 statements in top SQL (AC10), the API's own maximum.
const (
	topWaits   = 10
	topSQLRows = 25
)

// Performance Insights metric and dimension names cwdi uses.
const (
	metricLoad  = "db.load.avg"
	metricVCPUs = "os.general.numVCPUs.avg"
	groupWait   = "db.wait_event" //nolint:gosec // G101 false positive: a PI dimension group name, not a credential
	dimWaitName = "db.wait_event.name"
	// groupSQL is where full SQL text lives for every engine: the M2 spike
	// found GetDimensionKeyDetails serves no other group.
	groupSQL        = "db.sql"
	dimSQLID        = groupSQL + ".id"
	dimDigest       = groupSQL + ".tokenized_id"
	dimStatement    = "statement"
	dimSQLStatement = groupSQL + "." + dimStatement
	statusPartial   = "AVAILABLE_PARTIAL_DATA"
)

// The Performance Insights operations, as errors name them.
const (
	opLoad    = "pi:GetResourceMetrics"
	opTopSQL  = "pi:DescribeDimensionKeys"
	opSQLText = "pi:GetDimensionKeyDetails"
)

// LoadQuery asks for one instance's database load over a range.
type LoadQuery struct {
	// ResourceID is the instance's DbiResourceId.
	ResourceID string
	// Start and End bound the range, and Period is the resolution of its
	// points: the caller resolves them, retention included, with
	// timerange.Resolve (R1b spec B5, B6). Points after End are dropped
	// (spec F13).
	Start, End time.Time
	Period     time.Duration
	// WithVCPUs adds os.general.numVCPUs to the same call (ADR 0010,
	// ADR 0019) when the call could be repeated without it (R3 spec T26):
	// unscoped, on Waits or a slice that has answered for the instance,
	// within RetainedFrom, and not after AWS rejected it for the instance
	// this session. Otherwise Load.VCPUs is nil.
	WithVCPUs bool
	// RetainedFrom is the oldest instant Performance Insights keeps for
	// the instance, or zero: a rejection of a range starting before it may
	// be the range's, so it doesn't retry without the counter (R3 spec
	// T26).
	RetainedFrom time.Time
	// Slice is what the load is split by; zero is Waits (spec D1).
	Slice Group
	// Scope narrows the load to one row of a tab (spec D9, D11); the
	// vCPU count is never scoped.
	Scope Scope
}

// Point is one sample. Missing is true where Performance Insights has no
// value, which a chart draws as a gap, never as zero (spec F5).
type Point struct {
	// Time is the start of the point's period, in UTC.
	Time time.Time
	// Value is the average over the period; 0 when Missing.
	Value float64
	// Missing is true where Performance Insights returned no value.
	Missing bool
}

// Series is the load of one member of the slice, such as one wait event
// or one user.
type Series struct {
	// Name is what the screen shows: a wait's name such as "CPU", a user,
	// or a digest's text. Untrusted, like Row.Text.
	Name string
	// Key identifies the series, as Row.ID does a row: the name, or a
	// digest's id when sliced by SQL.
	Key string
	// Points are the load for that wait, in time order.
	Points []Point
}

// Load is average active sessions over the window: the total, the top
// waits, the rest as Other, and the vCPU counter when asked for.
type Load struct {
	// Total is db.load.avg for the whole instance.
	Total []Point
	// BySlice is the load of the slice's top 10 (spec AC6, D2).
	BySlice []Series
	// Other is Total less the top 10, at Total's times.
	Other []Point
	// VCPUs is os.general.numVCPUs, or nil when not asked for.
	VCPUs []Point
}

// TopQuery asks for a tab's rows that carried the most load.
type TopQuery struct {
	// ResourceID is the instance's DbiResourceId.
	ResourceID string
	// Engine picks the SQL tab's statistics from the engine table (AC11).
	Engine string
	// Tab is what the rows are; zero is SQL (spec D5).
	Tab Group
	// Slice is what each row is split by; zero is Waits (spec D6).
	Slice Group
	// Start, End and Period are as in LoadQuery.
	Start, End time.Time
	Period     time.Duration
}

// Top is up to 25 rows of a tab by load, each split by the slice.
type Top struct {
	// Partitions names the partitions; each row's BySlice follows this order.
	Partitions []string
	// PartitionKeys identify the partitions, in the same order, as
	// Series.Key does a chart's series: names can repeat, as two digests'
	// text can.
	PartitionKeys []string
	// Start and End are the window the rows cover; ExampleQuery takes
	// them so a later lookup asks about the same window.
	Start, End time.Time
	// Rows are the statements, heaviest first, as Performance Insights
	// returns them.
	Rows []Row
}

// Row is one row of a tab: a digest, a wait, a host and so on, or one
// statement of a digest. Text is untrusted: anyone who can run SQL on the
// database controls it, and names such as users and applications too, so
// it must be sanitised before it is drawn (spec AC23, F8).
type Row struct {
	// ID identifies the row and is what a Scope's Key takes. On the SQL tab
	// it is the db.sql_tokenized id: the digest. It is not a db.sql id, so
	// it can't be passed to Insights.SQLText; Insights.ExampleSQL finds one
	// from it. A statement from Insights.Statements has its db.sql id.
	// Other tabs use the name.
	ID string
	// Text is what the screen shows: the tokenized statement (literals
	// replaced by placeholders), a statement as AWS returns it (which it
	// may shorten), or the name.
	Text string
	// SupportID is the id the console shows for hosts and users, or "".
	SupportID string
	// Total is the statement's average load over the window, in sessions.
	Total float64
	// BySlice splits Total by the slice, in Top.Partitions order.
	BySlice []float64
	// Calls, Rows and LatencyMS are the statement's calls per second,
	// rows per second and average latency per call in milliseconds, over
	// the window (R1b B11). Only the SQL tab has them.
	Calls, Rows, LatencyMS Stat
}

// Stat is one statistic of a statement. Known is false when AWS gave
// none, or a value that isn't a finite number ≥ 0 (R1b FB3, FB12).
type Stat struct {
	Value float64
	Known bool
}

// SQLText is a statement's full text as Performance Insights stores it.
type SQLText struct {
	// Text is the statement; untrusted, like Row.Text.
	Text string
	// Status is AVAILABLE, AVAILABLE_PARTIAL_DATA, PROCESSING or
	// UNAVAILABLE (spec AC12).
	Status string
	// Truncated is true when Performance Insights kept only part of the
	// text: Status is AVAILABLE_PARTIAL_DATA (spec AC13).
	Truncated bool
}

// ExampleQuery asks for the statement that carried the most load among
// those of one digest.
type ExampleQuery struct {
	// ResourceID is the instance's DbiResourceId.
	ResourceID string
	// TokenizedID is the digest: Row.ID.
	TokenizedID string
	// Start and End are the window of the rows the digest came from:
	// Top.Start and Top.End, kept inside retention by the caller.
	// Rebuilding the window from the clock later would ask about a
	// different stretch of time.
	Start, End time.Time
	// Period is the resolution, as in TopQuery.
	Period time.Duration
}

// SQLTextQuery asks for one statement's full text.
type SQLTextQuery struct {
	// ResourceID is the instance's DbiResourceId.
	ResourceID string
	// SQLID is a db.sql id, as ExampleSQL returns.
	SQLID string
}

// StatementsQuery asks for the statements of one digest (spec D13).
type StatementsQuery struct {
	// ResourceID is the instance's DbiResourceId.
	ResourceID string
	// Digest is the digest: Row.ID of a SQL tab's row.
	Digest string
	// Slice is what each statement is split by; zero is Waits.
	Slice Group
	// Start, End and Period are as in TopQuery.
	Start, End time.Time
	Period     time.Duration
}

// Insights reads Performance Insights. Every method is at most one read
// call, apart from FB2's retry in Top.
type Insights interface {
	// Load makes one GetResourceMetrics call (AC9), apart from R3 spec
	// T26's retry without a rejected vCPU counter.
	Load(ctx context.Context, q LoadQuery) (Load, error)
	// Top makes one DescribeDimensionKeys call (AC9, AC10). On the SQL tab
	// a refused statistic retries once without them (R1b FB2).
	Top(ctx context.Context, q TopQuery) (Top, error)
	// Statements makes one DescribeDimensionKeys call for up to 10
	// statements of a digest, each split by the slice, or none when the
	// digest is empty (spec D13, D14).
	Statements(ctx context.Context, q StatementsQuery) (Top, error)
	// Dimensions says which of the seven groups an instance has, asking
	// AWS at most once per instance per session (spec D16, ADR 0017).
	Dimensions(ctx context.Context, q DimensionsQuery) Dims
	// ExampleSQL makes one DescribeDimensionKeys call and returns the
	// db.sql id of the heaviest statement of a digest in the window, or ""
	// when none ran in it, or when the digest is empty (no call then)
	// (spec AC12). Performance Insights keeps full
	// text only for db.sql, never for the digest itself.
	ExampleSQL(ctx context.Context, q ExampleQuery) (string, error)
	// SQLText makes one GetDimensionKeyDetails call for a db.sql id: the
	// id of one concrete statement, as ExampleSQL returns.
	SQLText(ctx context.Context, q SQLTextQuery) (SQLText, error)
	// CounterList lists an instance's os and db counters, every page,
	// asking AWS at most once per instance per session, for Expand's
	// per-volume series. It never fails: a denial or any other failure
	// goes by the engine table (ByTable), and only a denial (Denied) isn't
	// asked again for the instance (R3 spec T9).
	CounterList(ctx context.Context, q CounterListQuery) CounterList
	// Counters reads the widgets' Performance Insights series in as few
	// GetResourceMetrics calls as AWS's per-request limit allows. A
	// request refused as naming an unknown counter isn't sent again for
	// the instance; its widgets are Counters.Rejected (R3 spec T13, T21).
	Counters(ctx context.Context, q CountersQuery) (Counters, error)
}

// Insights returns the session's Performance Insights reader.
func (s *Session) Insights() Insights { return insights{s} }

type insights struct{ s *Session }

func (in insights) Load(ctx context.Context, q LoadQuery) (Load, error) {
	start, end := q.Start.UTC(), q.End.UTC()
	filter, err := q.Scope.filter()
	if err != nil {
		return Load{}, err
	}
	slice := q.Slice.slice()
	call := func(withVCPUs bool) (*pi.GetResourceMetricsOutput, error) {
		queries := []pitypes.MetricQuery{
			{Metric: awssdk.String(metricLoad), Filter: filter},
			{Metric: awssdk.String(metricLoad), Filter: filter, GroupBy: &pitypes.DimensionGroup{Group: awssdk.String(slice.pi), Limit: awssdk.Int32(topWaits)}},
		}
		if withVCPUs {
			queries = append(queries, pitypes.MetricQuery{Metric: awssdk.String(metricVCPUs)})
		}
		var out *pi.GetResourceMetricsOutput
		err := in.s.do(ctx, opLoad, func(ctx context.Context) error {
			var err error
			out, err = in.s.pi.GetResourceMetrics(ctx, &pi.GetResourceMetricsInput{
				ServiceType: pitypes.ServiceTypeRds, Identifier: awssdk.String(q.ResourceID),
				StartTime: awssdk.Time(start), EndTime: awssdk.Time(end),
				PeriodInSeconds: awssdk.Int32(periodSeconds(q.Period)),
				// Point.Time is a period's start; the API defaults to its end.
				PeriodAlignment: pitypes.PeriodAlignmentStartTime,
				// No MaxResults: Performance Insights applies it to the points
				// of each series, not to the series, and cuts them without a
				// NextToken, so any cap would truncate windows past it.
				MetricQueries: queries,
			})
			return err
		})
		return out, err
	}
	answered := q.ResourceID + "/" + slice.pi
	withVCPUs := q.WithVCPUs && in.vcpuRetry(q, filter, answered)
	out, err := call(withVCPUs)
	if withVCPUs && invalidArgument(err) {
		// T26: AWS's rejection doesn't name what it refused, so the counter
		// rides only in a call where nothing else can be at fault, and a
		// rejection of it is the counter's. The instance isn't asked for it
		// again this session, whatever the retry says, and the retry's
		// answer is the one D17 judges. EC2 gives the count instead (ADR
		// 0019); a call that couldn't retry leaves the counter out, and the
		// TUI asks EC2 or the next refresh asks again.
		in.s.noVCPUCounter.add(q.ResourceID)
		out, err = call(false)
	}
	if err != nil {
		return Load{}, err
	}
	in.s.answeredSlices.add(answered)
	if out.NextToken != nil {
		// A chart missing some series or points would look right and be wrong.
		return Load{}, &Error{Kind: KindOther, Op: opLoad, Code: "IncompleteResponse",
			err: errors.New("response continues on another page")}
	}
	// What AWS returns, as seen on RDS for PostgreSQL: the total twice
	// (once more as the grouped query's own total), each member of the
	// slice with its dimensions, and under a scope one more series keyed
	// only by the filter's dimension, echoing the scoped total. So: the
	// first series with no dimensions is the total; a member has the
	// slice's label (possibly empty, as an unset application name is);
	// anything else is the echo; and a key seen twice is the echo of a
	// member, as when a chart sliced by waits is scoped to one. A member
	// with an empty name stays in Other.
	var l Load
	seen := map[string]bool{}
	for _, m := range out.MetricList {
		if m.Key == nil {
			continue
		}
		label, member := m.Key.Dimensions[slice.label]
		key := m.Key.Dimensions[slice.key]
		switch {
		case awssdk.ToString(m.Key.Metric) == metricVCPUs:
			l.VCPUs = toPoints(m.DataPoints, end)
		case len(m.Key.Dimensions) == 0:
			if l.Total == nil {
				l.Total = toPoints(m.DataPoints, end)
			}
		case member && key != "" && !seen[key]:
			// A member with no name can't be told apart or scoped (AWS
			// rejects an empty filter), so it stays in Other, as in v0.1.0.
			seen[key] = true
			l.BySlice = append(l.BySlice, Series{Name: label, Key: key, Points: toPoints(m.DataPoints, end)})
		}
	}
	l.Total = span(l.Total, start, end, q.Period)
	l.Other = other(l.Total, l.BySlice)
	return l, nil
}

// span pads points, in time order and a period apart, with missing points
// back to start and on to end, so a chart of them spans the window asked
// for, as the console's does, rather than only the part with data:
// Performance Insights returns no points before an instance has any, nor
// for the minutes it hasn't processed yet. The padding steps from the
// first point, on Performance Insights' own grid. No points stays none,
// which the TUI draws as "no load data" (F5). A period that isn't
// positive can't step, so the points are left as they are.
func span(points []Point, start, end time.Time, period time.Duration) []Point {
	if len(points) == 0 || period <= 0 {
		return points
	}
	first, last := points[0].Time, points[len(points)-1].Time
	before := int(first.Sub(start) / period) // whole periods between start and first
	out := make([]Point, 0, max(0, before)+len(points))
	for i := before; i > 0; i-- {
		out = append(out, Point{Time: first.Add(-time.Duration(i) * period), Missing: true})
	}
	out = append(out, points...)
	for t := last.Add(period); t.Before(end); t = t.Add(period) {
		out = append(out, Point{Time: t, Missing: true})
	}
	return out
}

// periodSeconds converts a period to whole seconds for the API, clamped to
// int32 (the periods go up to 86400).
func periodSeconds(d time.Duration) int32 {
	return int32(min(max(d/time.Second, 0), math.MaxInt32))
}

// toPoints converts data points, dropping any after end: Performance
// Insights can return points past a skewed clock (spec F13).
func toPoints(dps []pitypes.DataPoint, end time.Time) []Point {
	points := make([]Point, 0, len(dps))
	for _, dp := range dps {
		if dp.Timestamp == nil || dp.Timestamp.After(end) {
			continue
		}
		p := Point{Time: dp.Timestamp.UTC(), Missing: dp.Value == nil}
		if dp.Value != nil {
			p.Value = *dp.Value
		}
		points = append(points, p)
	}
	return points
}

// other is the load not in the top waits: the total minus their sum at
// each time, never below zero, and missing wherever the total is.
func other(total []Point, waits []Series) []Point {
	sums := make(map[time.Time]float64, len(total))
	for _, s := range waits {
		for _, p := range s.Points {
			if !p.Missing {
				sums[p.Time] += p.Value
			}
		}
	}
	out := make([]Point, len(total))
	for i, p := range total {
		out[i] = Point{Time: p.Time, Missing: p.Missing}
		if !p.Missing {
			// A difference of floats: what's left when the waits make up
			// the total is round-off (about 1e-16), not load. The least
			// real load is one sampled session-second in a period, 1.2e-5
			// AAS even over a day, so a millionth is far below any.
			if v := p.Value - sums[p.Time]; v > 1e-6 {
				out[i].Value = v
			}
		}
	}
	return out
}

func (in insights) Top(ctx context.Context, q TopQuery) (Top, error) {
	engine, ok := EngineFor(q.Engine)
	if !ok {
		return Top{}, &Error{Kind: KindUnsupported, Op: opTopSQL, Code: q.Engine}
	}
	tab := q.Tab.tab()
	var names []string
	if tab == GroupSQL && !in.s.noStats.has(q.ResourceID) {
		names = statNames(engine.Stats)
	}
	out, err := in.describeTop(ctx, q, names)
	if names != nil && invalidArgument(err) {
		// FB2: AWS doesn't document how it words a refused statistic, so
		// the first invalid argument on a request with statistics marks
		// the instance as having none, for the session, and this call
		// retries once without them. That bounds the cost at one extra
		// call per instance, and top SQL never stays broken; if the fault
		// was really elsewhere, the retry reports it and the instance
		// shows "-" for its statistics. Two first fetches of one instance
		// at once could each retry; the TUI keeps one in flight per view.
		//
		// R2's slices add a second suspect: a slice AWS rejects (spec D17).
		// Under any slice but Waits, only a retry that answers convicts the
		// statistics; under Waits, v0.1.0's verdict stands. A slice AWS
		// keeps rejecting then costs two calls a fetch, until the TUI
		// removes it (D17), which is what bounds that case (D18).
		names = nil
		out, err = in.describeTop(ctx, q, nil)
		if q.Slice.sliceGroup() == GroupWaits || err == nil {
			in.s.noStats.add(q.ResourceID)
		}
	}
	if err != nil {
		return Top{}, err
	}
	d := groups[tab]
	top := toTop(out, q.Slice.slice(), q.Start, q.End, func(k pitypes.DimensionKeyDescription) Row {
		row := Row{ID: k.Dimensions[d.key], Text: k.Dimensions[d.label], SupportID: k.Dimensions[d.support]}
		if names != nil {
			row.Calls = statOf(k.AdditionalMetrics, avg(engine.Stats.Calls))
			row.Rows = statOf(k.AdditionalMetrics, avg(engine.Stats.Rows))
			row.LatencyMS = statOf(k.AdditionalMetrics, avg(engine.Stats.Latency))
		}
		return row
	})
	if tab == q.Slice.sliceGroup() {
		splitBySelf(&top)
	}
	return top, nil
}

// splitBySelf makes each row its own one partition. A tab split by its
// own group isn't asked of AWS, which answers it with half of each row's
// load in its partition (seen on RDS for PostgreSQL).
func splitBySelf(top *Top) {
	top.Partitions, top.PartitionKeys = nil, nil
	for i := range top.Rows {
		top.Partitions = append(top.Partitions, top.Rows[i].Text)
		top.PartitionKeys = append(top.PartitionKeys, top.Rows[i].ID)
	}
	for i := range top.Rows {
		top.Rows[i].BySlice = make([]float64, len(top.Rows))
		top.Rows[i].BySlice[i] = top.Rows[i].Total
	}
}

// toTop reads a DescribeDimensionKeys answer partitioned by slice: row
// makes each key's row, and toTop adds its load and split.
func toTop(out *pi.DescribeDimensionKeysOutput, slice groupDims, start, end time.Time, row func(pitypes.DimensionKeyDescription) Row) Top {
	top := Top{Start: start.UTC(), End: end.UTC()}
	for _, pk := range out.PartitionKeys {
		top.Partitions = append(top.Partitions, pk.Dimensions[slice.label])
		top.PartitionKeys = append(top.PartitionKeys, pk.Dimensions[slice.key])
	}
	for _, k := range out.Keys {
		r := row(k)
		r.Total, r.BySlice = awssdk.ToFloat64(k.Total), k.Partitions
		top.Rows = append(top.Rows, r)
	}
	return top
}

// describeTop makes Top's one DescribeDimensionKeys call, asking for the
// statistics in stats.
func (in insights) describeTop(ctx context.Context, q TopQuery, stats []string) (*pi.DescribeDimensionKeysOutput, error) {
	input := &pi.DescribeDimensionKeysInput{
		GroupBy:           &pitypes.DimensionGroup{Group: awssdk.String(groups[q.Tab.tab()].pi), Limit: awssdk.Int32(topSQLRows)},
		MaxResults:        awssdk.Int32(topSQLRows),
		AdditionalMetrics: stats,
	}
	if q.Tab.tab() != q.Slice.sliceGroup() {
		input.PartitionBy = &pitypes.DimensionGroup{Group: awssdk.String(q.Slice.slice().pi), Limit: awssdk.Int32(topWaits)}
	}
	return in.describe(ctx, q.ResourceID, q.Start, q.End, q.Period, input)
}

// describe makes one DescribeDimensionKeys call of db.load over a window,
// completing input with the instance, the window and the period.
func (in insights) describe(ctx context.Context, resourceID string, start, end time.Time, period time.Duration, input *pi.DescribeDimensionKeysInput) (*pi.DescribeDimensionKeysOutput, error) {
	input.ServiceType, input.Identifier = pitypes.ServiceTypeRds, awssdk.String(resourceID)
	input.StartTime, input.EndTime, input.Metric = awssdk.Time(start.UTC()), awssdk.Time(end.UTC()), awssdk.String(metricLoad)
	if period > 0 {
		input.PeriodInSeconds = awssdk.Int32(periodSeconds(period))
	}
	var out *pi.DescribeDimensionKeysOutput
	err := in.s.do(ctx, opTopSQL, func(ctx context.Context) error {
		var err error
		out, err = in.s.pi.DescribeDimensionKeys(ctx, input)
		return err
	})
	return out, err
}

// topStatements is the most statements a digest expands into (spec D13).
const topStatements = 10

func (in insights) Statements(ctx context.Context, q StatementsQuery) (Top, error) {
	if q.Digest == "" {
		return Top{Start: q.Start.UTC(), End: q.End.UTC()}, nil
	}
	input := &pi.DescribeDimensionKeysInput{
		// The text, which AWS may shorten, comes in this answer: one call
		// draws all the rows. The full text still comes from SQLText.
		GroupBy: &pitypes.DimensionGroup{
			Group: awssdk.String(groupSQL), Dimensions: []string{dimSQLID, dimSQLStatement}, Limit: awssdk.Int32(topStatements),
		},
		Filter:     map[string]string{dimDigest: q.Digest},
		MaxResults: awssdk.Int32(topStatements),
	}
	// Split by SQL, every statement is all its own digest. AWS's answer to
	// that split doesn't add up (seen on RDS for PostgreSQL: a statement of
	// 0.199 split 0.213 and 0.001), so it isn't asked for.
	bySQL := q.Slice.sliceGroup() == GroupSQL
	if !bySQL {
		input.PartitionBy = &pitypes.DimensionGroup{Group: awssdk.String(q.Slice.slice().pi), Limit: awssdk.Int32(topWaits)}
	}
	out, err := in.describe(ctx, q.ResourceID, q.Start, q.End, q.Period, input)
	if err != nil {
		return Top{}, err
	}
	top := toTop(out, q.Slice.slice(), q.Start, q.End, func(k pitypes.DimensionKeyDescription) Row {
		return Row{ID: k.Dimensions[dimSQLID], Text: k.Dimensions[dimSQLStatement]}
	})
	if bySQL {
		// The one partition is the digest; its name is the caller's, who
		// expanded it from a row that has its text.
		top.Partitions, top.PartitionKeys = []string{""}, []string{q.Digest}
		for i := range top.Rows {
			top.Rows[i].BySlice = []float64{top.Rows[i].Total}
		}
	}
	return top, nil
}

// Rejected reports whether AWS refused a request's arguments
// (InvalidArgumentException), as it refuses a group an instance doesn't
// have: the caller then stops offering that slice or tab (spec D17).
func Rejected(err error) bool {
	// Code is set from AWS's answer, so this holds for any *Error, as the
	// TUI's tests build them, and not only for one wrapping the SDK's.
	if e, ok := errors.AsType[*Error](err); ok && e.Code == codeInvalidArgument {
		return true
	}
	return invalidArgument(err)
}

// vcpuRetry reports whether a load call could be repeated without the
// vCPU counter if AWS rejected it (R3 spec T26), and so may ask for it:
// the instance hasn't rejected the counter this session, the call has no
// scope (whose filter AWS may refuse), its slice is Waits or has answered
// for the instance, by answered's key, and its range starts within
// Performance Insights' retention.
func (in insights) vcpuRetry(q LoadQuery, filter map[string]string, answered string) bool {
	known := q.Slice.sliceGroup() == GroupWaits || in.s.answeredSlices.has(answered)
	return known && filter == nil && !q.Start.Before(q.RetainedFrom) && !in.s.noVCPUCounter.has(q.ResourceID)
}

// avg is a statistic's AdditionalMetrics name: ".avg" is the only
// statistic function Performance Insights supports. An absent statistic
// stays "".
func avg(name string) string {
	if name == "" {
		return ""
	}
	return name + ".avg"
}

// statNames is what TopSQL asks for: the engine's statistics, nil when
// it has none.
func statNames(s StatNames) []string {
	var out []string
	for _, n := range []string{s.Calls, s.Rows, s.Latency} {
		if n != "" {
			out = append(out, avg(n))
		}
	}
	return out
}

// statOf reads one statistic. The numbers come from AWS or an endpoint
// override, so a value that isn't a finite number ≥ 0 counts as unknown
// (FB12).
func statOf(m map[string]float64, name string) Stat {
	v, ok := m[name]
	if name == "" || !ok || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return Stat{}
	}
	return Stat{Value: v, Known: true}
}

// codeInvalidArgument is the code AWS refuses a request's arguments with.
const codeInvalidArgument = "InvalidArgumentException"

// invalidArgument reports whether err is Performance Insights refusing a
// request's arguments, as it refuses a statistic it doesn't know (FB2).
func invalidArgument(err error) bool {
	apiErr, ok := errors.AsType[smithy.APIError](err)
	return ok && apiErr.ErrorCode() == codeInvalidArgument
}

func (in insights) ExampleSQL(ctx context.Context, q ExampleQuery) (string, error) {
	if q.TokenizedID == "" {
		return "", nil
	}
	input := &pi.DescribeDimensionKeysInput{
		ServiceType: pitypes.ServiceTypeRds, Identifier: awssdk.String(q.ResourceID),
		StartTime: awssdk.Time(q.Start), EndTime: awssdk.Time(q.End), Metric: awssdk.String(metricLoad),
		// Only the id: the text, with its literals, comes from SQLText, so
		// this call carries none.
		GroupBy:    &pitypes.DimensionGroup{Group: awssdk.String(groupSQL), Dimensions: []string{dimSQLID}, Limit: awssdk.Int32(1)},
		Filter:     map[string]string{dimDigest: q.TokenizedID},
		MaxResults: awssdk.Int32(1),
	}
	if q.Period > 0 {
		input.PeriodInSeconds = awssdk.Int32(periodSeconds(q.Period))
	}
	var out *pi.DescribeDimensionKeysOutput
	err := in.s.do(ctx, opTopSQL, func(ctx context.Context) error {
		var err error
		out, err = in.s.pi.DescribeDimensionKeys(ctx, input)
		return err
	})
	if err != nil {
		return "", err
	}
	if len(out.Keys) == 0 {
		return "", nil
	}
	return out.Keys[0].Dimensions[dimSQLID], nil
}

func (in insights) SQLText(ctx context.Context, q SQLTextQuery) (SQLText, error) {
	var out *pi.GetDimensionKeyDetailsOutput
	err := in.s.do(ctx, opSQLText, func(ctx context.Context) error {
		var err error
		out, err = in.s.pi.GetDimensionKeyDetails(ctx, &pi.GetDimensionKeyDetailsInput{
			ServiceType: pitypes.ServiceTypeRds, Identifier: awssdk.String(q.ResourceID),
			Group: awssdk.String(groupSQL), GroupIdentifier: awssdk.String(q.SQLID),
			RequestedDimensions: []string{dimStatement},
		})
		return err
	})
	if err != nil {
		return SQLText{}, err
	}
	for _, d := range out.Dimensions {
		if awssdk.ToString(d.Dimension) == groupSQL+"."+dimStatement {
			status := string(d.Status)
			return SQLText{Text: awssdk.ToString(d.Value), Status: status, Truncated: status == statusPartial}, nil
		}
	}
	return SQLText{Status: string(pitypes.DetailStatusUnavailable)}, nil
}
