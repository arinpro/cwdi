package aws

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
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
	// Start, End and Period are as in LoadQuery.
	Start, End time.Time
	Period     time.Duration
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
	// Calls, Rows and LatencyMS are the statement's calls per second,
	// rows per second and average latency per call in milliseconds, over
	// the window (R1b B11).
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
	// TopSQL.Start and TopSQL.End, kept inside retention by the caller.
	// Rebuilding the window from the clock later would ask about a
	// different stretch of time.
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

func (in insights) Load(ctx context.Context, q LoadQuery) (Load, error) {
	start, end := q.Start.UTC(), q.End.UTC()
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
			// No MaxResults: Performance Insights applies it to the points
			// of each series, not to the series, and cuts them without a
			// NextToken, so any cap would truncate windows past it.
			MetricQueries: queries,
		})
		return err
	})
	if err != nil {
		return Load{}, err
	}
	if out.NextToken != nil {
		// A chart missing some series or points would look right and be wrong.
		return Load{}, &Error{Kind: KindOther, Op: opLoad, Code: "IncompleteResponse",
			err: errors.New("response continues on another page")}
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
	verdict, owner, err := in.s.stats.claim(ctx, engine.Name)
	if err != nil {
		return TopSQL{}, err
	}
	names := statNames(engine.Stats)
	if verdict == statsRefused {
		names = nil
	}
	out, err := in.describeTopSQL(ctx, q, engine, names)
	rejected := names != nil && statRejected(err, names)
	switch {
	case rejected:
		verdict = statsRefused
	case err == nil && names != nil:
		verdict = statsAccepted
	}
	if owner || rejected {
		in.s.stats.decide(engine.Name, verdict, owner)
	}
	if rejected {
		// FB2: one retry without statistics. The verdict is kept for the
		// session, so later calls for this engine make none.
		names = nil
		out, err = in.describeTopSQL(ctx, q, engine, nil)
	}
	if err != nil {
		return TopSQL{}, err
	}
	top := TopSQL{Start: q.Start.UTC(), End: q.End.UTC()}
	for _, pk := range out.PartitionKeys {
		top.Waits = append(top.Waits, pk.Dimensions[dimWaitName])
	}
	idKey, textKey := engine.TopSQLGroup+".id", engine.TopSQLGroup+".statement"
	for _, k := range out.Keys {
		row := SQLRow{
			ID: k.Dimensions[idKey], Text: k.Dimensions[textKey],
			Total: awssdk.ToFloat64(k.Total), ByWait: k.Partitions,
		}
		if names != nil {
			row.Calls = statOf(k.AdditionalMetrics, avg(engine.Stats.Calls))
			row.Rows = statOf(k.AdditionalMetrics, avg(engine.Stats.Rows))
			row.LatencyMS = statOf(k.AdditionalMetrics, avg(engine.Stats.Latency))
		}
		top.Rows = append(top.Rows, row)
	}
	return top, nil
}

// describeTopSQL makes TopSQL's one DescribeDimensionKeys call, asking
// for the statistics in stats.
func (in insights) describeTopSQL(ctx context.Context, q TopSQLQuery, engine Engine, stats []string) (*pi.DescribeDimensionKeysOutput, error) {
	start, end := q.Start.UTC(), q.End.UTC()
	input := &pi.DescribeDimensionKeysInput{
		ServiceType: pitypes.ServiceTypeRds, Identifier: awssdk.String(q.ResourceID),
		StartTime: awssdk.Time(start), EndTime: awssdk.Time(end), Metric: awssdk.String(metricLoad),
		GroupBy:           &pitypes.DimensionGroup{Group: awssdk.String(engine.TopSQLGroup), Limit: awssdk.Int32(topSQLRows)},
		PartitionBy:       &pitypes.DimensionGroup{Group: awssdk.String(groupWait), Limit: awssdk.Int32(topWaits)},
		MaxResults:        awssdk.Int32(topSQLRows),
		AdditionalMetrics: stats,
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
	return out, err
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

// statRejected reports whether err is Performance Insights refusing the
// statistics asked for (FB2): an InvalidArgumentException whose message
// names AdditionalMetrics or one of them. AWS's exact wording isn't
// documented, so the match ignores case and spacing in the field's name
// and accepts a statistic's short name ("calls_per_sec"). Only AWS's own
// message counts, not the SDK's text around it. Any other invalid
// argument is a real fault and isn't retried.
func statRejected(err error, asked []string) bool {
	apiErr, ok := errors.AsType[smithy.APIError](err)
	if !ok || apiErr.ErrorCode() != "InvalidArgumentException" {
		return false
	}
	msg := strings.ToLower(apiErr.ErrorMessage())
	if strings.Contains(strings.ReplaceAll(msg, " ", ""), "additionalmetric") {
		return true
	}
	return slices.ContainsFunc(asked, func(n string) bool {
		short := strings.TrimSuffix(n, ".avg")
		short = short[strings.LastIndex(short, ".")+1:]
		return strings.Contains(msg, strings.ToLower(short))
	})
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
