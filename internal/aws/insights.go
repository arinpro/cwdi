package aws

import (
	"context"
	"fmt"
	"math"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/pi"
	pitypes "github.com/aws/aws-sdk-go-v2/service/pi/types"
)

// Limits from the spec: 10 waits plus "other" in the chart (AC6), and up
// to 25 statements in top SQL (AC10), the API's own maximum.
const (
	topWaits   = 10
	topSQLRows = 25
)

// loadPageSize is the most series one GetResourceMetrics page may hold:
// the API's maximum, well above the 12 a load asks for (total, 10 waits,
// vCPUs), so the load stays one call (AC9).
const loadPageSize = 25

// retention is how far back the API accepts a StartTime by default.
// Performance Insights refuses an earlier start, and its clock runs a
// little ahead of ours, so a window keeps one period clear of the limit.
const retention = 7 * 24 * time.Hour

// Performance Insights metric and dimension names cwdi uses.
const (
	metricLoad  = "db.load.avg"
	metricVCPUs = "os.general.numVCPUs.avg"
	groupWait   = "db.wait_event" //nolint:gosec // G101 false positive: a PI dimension group name, not a credential
	dimWaitName = "db.wait_event.name"
	// groupSQL is where full SQL text lives for every engine: the M2 spike
	// found GetDimensionKeyDetails serves no other group.
	groupSQL      = "db.sql"
	dimSQLID      = groupSQL + ".id"
	dimDigest     = groupSQL + ".tokenized_id"
	dimStatement  = "statement"
	statusPartial = "AVAILABLE_PARTIAL_DATA"
)

// The Performance Insights operations, as errors name them.
const (
	opLoad    = "pi:GetResourceMetrics"
	opTopSQL  = "pi:DescribeDimensionKeys"
	opSQLText = "pi:GetDimensionKeyDetails"
)

// LoadQuery asks for one instance's database load over a window that
// ends at the session's clock (spec F13).
type LoadQuery struct {
	// ResourceID is the instance's DbiResourceId.
	ResourceID string
	// Span is the window's length, and Period the resolution of its points
	// (spec AC7).
	Span, Period time.Duration
	// WithVCPUs adds os.general.numVCPUs to the same call (ADR 0010); use it
	// only when Enhanced Monitoring is on.
	WithVCPUs bool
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

// Series is the load for one wait event.
type Series struct {
	// Wait is the wait event's name, such as "CPU" or "IO:DataFileRead".
	Wait string
	// Points are the load for that wait, in time order.
	Points []Point
}

// Load is average active sessions over the window: the total, the top
// waits, the rest as Other, and the vCPU counter when asked for.
type Load struct {
	// Total is db.load.avg for the whole instance.
	Total []Point
	// ByWait is the load of the top waits (at most 10, spec AC6).
	ByWait []Series
	// Other is Total less the top waits, at Total's times.
	Other []Point
	// VCPUs is os.general.numVCPUs, or nil when not asked for.
	VCPUs []Point
}

// TopSQLQuery asks for the statements that carried the most load.
type TopSQLQuery struct {
	// ResourceID is the instance's DbiResourceId.
	ResourceID string
	// Engine picks the dimension group from the engine table (AC11).
	Engine string
	// Span is the window's length, and Period the resolution Performance
	// Insights averages over.
	Span, Period time.Duration
}

// TopSQL is up to 25 statements by load, each split by wait event.
type TopSQL struct {
	// Waits names the partitions; each row's ByWait follows this order.
	Waits []string
	// Start and End are the window the rows cover; ExampleQuery takes
	// them so a later lookup asks about the same window.
	Start, End time.Time
	// Rows are the statements, heaviest first, as Performance Insights
	// returns them.
	Rows []SQLRow
}

// SQLRow is one tokenized statement. Text is untrusted: anyone who can
// run SQL on the database controls it, so it must be sanitised before it
// is drawn (spec AC23).
type SQLRow struct {
	// ID is the db.sql_tokenized id: the digest. It is not a db.sql id,
	// so it can't be passed to Insights.SQLText; Insights.ExampleSQL finds
	// one from it.
	ID string
	// Text is the tokenized statement: literals replaced by placeholders.
	Text string
	// Total is the statement's average load over the window, in sessions.
	Total float64
	// ByWait splits Total by wait event, in TopSQL.Waits order.
	ByWait []float64
}

// SQLText is a statement's full text as Performance Insights stores it.
type SQLText struct {
	// Text is the statement; untrusted, like SQLRow.Text.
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
	// TokenizedID is the digest: SQLRow.ID.
	TokenizedID string
	// Start and End are the window of the rows the digest came from:
	// TopSQL.Start and TopSQL.End. Rebuilding the window from the clock
	// later would ask about a different stretch of time.
	Start, End time.Time
	// Period is the resolution, as in TopSQLQuery.
	Period time.Duration
}

// SQLTextQuery asks for one statement's full text.
type SQLTextQuery struct {
	// ResourceID is the instance's DbiResourceId.
	ResourceID string
	// SQLID is a db.sql id, as ExampleSQL returns.
	SQLID string
}

// Insights reads Performance Insights. Every method is one read call.
type Insights interface {
	// Load makes one GetResourceMetrics call (AC9).
	Load(ctx context.Context, q LoadQuery) (Load, error)
	// TopSQL makes one DescribeDimensionKeys call (AC9, AC10).
	TopSQL(ctx context.Context, q TopSQLQuery) (TopSQL, error)
	// ExampleSQL makes one DescribeDimensionKeys call and returns the
	// db.sql id of the heaviest statement of a digest in the window, or ""
	// when none ran in it, or when the digest is empty (no call then)
	// (spec AC12). Performance Insights keeps full
	// text only for db.sql, never for the digest itself.
	ExampleSQL(ctx context.Context, q ExampleQuery) (string, error)
	// SQLText makes one GetDimensionKeyDetails call for a db.sql id: the
	// id of one concrete statement, as ExampleSQL returns.
	SQLText(ctx context.Context, q SQLTextQuery) (SQLText, error)
}

// Insights returns the session's Performance Insights reader.
func (s *Session) Insights() Insights { return insights{s} }

type insights struct{ s *Session }

// window returns the start and end of a span that ends now. The start
// stays at least one period (a minute, if none is set) inside retention,
// so the 7d preset isn't refused.
func (in insights) window(span, period time.Duration) (start, end time.Time) {
	end = in.s.now().UTC()
	return end.Add(-min(span, retention-margin(period))), end
}

// margin is how far inside retention a window's start stays: one period,
// or a minute if none is set.
func margin(period time.Duration) time.Duration { return max(period, time.Minute) }

func (in insights) Load(ctx context.Context, q LoadQuery) (Load, error) {
	start, end := in.window(q.Span, q.Period)
	queries := []pitypes.MetricQuery{
		{Metric: awssdk.String(metricLoad)},
		{Metric: awssdk.String(metricLoad), GroupBy: &pitypes.DimensionGroup{Group: awssdk.String(groupWait), Limit: awssdk.Int32(topWaits)}},
	}
	if q.WithVCPUs {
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
			MetricQueries:   queries,
			MaxResults:      awssdk.Int32(loadPageSize),
		})
		return err
	})
	if err != nil {
		return Load{}, err
	}
	if out.NextToken != nil {
		// A chart missing some series would look right and be wrong.
		return Load{}, &Error{Kind: KindOther, Op: opLoad, Code: "IncompleteResponse",
			err: fmt.Errorf("series continue on another page despite MaxResults %d", loadPageSize)}
	}
	var l Load
	for _, m := range out.MetricList {
		if m.Key == nil {
			continue
		}
		points := toPoints(m.DataPoints, end)
		switch {
		case awssdk.ToString(m.Key.Metric) == metricVCPUs:
			l.VCPUs = points
		case m.Key.Dimensions[dimWaitName] != "":
			l.ByWait = append(l.ByWait, Series{Wait: m.Key.Dimensions[dimWaitName], Points: points})
		default:
			l.Total = points
		}
	}
	l.Other = other(l.Total, l.ByWait)
	return l, nil
}

// periodSeconds converts a period to whole seconds for the API, clamped to
// int32 (the presets go up to 3600).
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
			out[i].Value = max(p.Value-sums[p.Time], 0)
		}
	}
	return out
}

func (in insights) TopSQL(ctx context.Context, q TopSQLQuery) (TopSQL, error) {
	engine, ok := EngineFor(q.Engine)
	if !ok {
		return TopSQL{}, &Error{Kind: KindUnsupported, Op: opTopSQL, Code: q.Engine}
	}
	start, end := in.window(q.Span, q.Period)
	input := &pi.DescribeDimensionKeysInput{
		ServiceType: pitypes.ServiceTypeRds, Identifier: awssdk.String(q.ResourceID),
		StartTime: awssdk.Time(start), EndTime: awssdk.Time(end), Metric: awssdk.String(metricLoad),
		GroupBy:     &pitypes.DimensionGroup{Group: awssdk.String(engine.TopSQLGroup), Limit: awssdk.Int32(topSQLRows)},
		PartitionBy: &pitypes.DimensionGroup{Group: awssdk.String(groupWait), Limit: awssdk.Int32(topWaits)},
		MaxResults:  awssdk.Int32(topSQLRows),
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
		return TopSQL{}, err
	}
	top := TopSQL{Start: start, End: end}
	for _, pk := range out.PartitionKeys {
		top.Waits = append(top.Waits, pk.Dimensions[dimWaitName])
	}
	idKey, textKey := engine.TopSQLGroup+".id", engine.TopSQLGroup+".statement"
	for _, k := range out.Keys {
		top.Rows = append(top.Rows, SQLRow{
			ID: k.Dimensions[idKey], Text: k.Dimensions[textKey],
			Total: awssdk.ToFloat64(k.Total), ByWait: k.Partitions,
		})
	}
	return top, nil
}

func (in insights) ExampleSQL(ctx context.Context, q ExampleQuery) (string, error) {
	if q.TokenizedID == "" {
		return "", nil
	}
	// The rows' start may have aged past retention while the view stayed
	// open (a 7d window with no refresh), and Performance Insights refuses
	// such a start, so it's kept inside as window() keeps it.
	start := q.Start
	if earliest := in.s.now().UTC().Add(-(retention - margin(q.Period))); start.Before(earliest) {
		start = earliest
	}
	input := &pi.DescribeDimensionKeysInput{
		ServiceType: pitypes.ServiceTypeRds, Identifier: awssdk.String(q.ResourceID),
		StartTime: awssdk.Time(start), EndTime: awssdk.Time(q.End), Metric: awssdk.String(metricLoad),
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
