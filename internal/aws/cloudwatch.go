package aws

import (
	"context"
	"errors"
	"fmt"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	cwtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
)

// How long CloudWatch keeps each resolution (R3 spec T22): 1-minute data
// for 15 days, 5-minute data for 63 days, and hourly data after that.
const (
	cwMinuteRetention     = 15 * 24 * time.Hour
	cwFiveMinuteRetention = 63 * 24 * time.Hour
)

// CloudWatchPeriod is the period to ask CloudWatch for when the load
// chart's is want and the window starts at start: want rounded up to a
// whole multiple of the finest resolution CloudWatch still keeps at
// start, and never under a minute, since RDS metrics have no finer data
// (R3 spec T5, T22).
func CloudWatchPeriod(start, now time.Time, want time.Duration) time.Duration {
	step := time.Minute
	switch age := now.Sub(start); {
	case age > cwFiveMinuteRetention:
		step = time.Hour
	case age > cwMinuteRetention:
		step = 5 * time.Minute
	}
	n := (want + step - 1) / step
	return max(n, 1) * step
}

// opMetrics is the CloudWatch read, as errors name it.
const opMetrics = "cloudwatch:GetMetricData"

// rdsNamespace is where CloudWatch keeps RDS's metrics.
const rdsNamespace = "AWS/RDS"

// CWMetric is one CloudWatch RDS metric with its statistic, such as
// FreeableMemory's Average.
type CWMetric struct {
	// Name is the metric's name in the AWS/RDS namespace.
	Name string
	// Stat is the statistic, such as "Average" or "Minimum".
	Stat string
}

// MetricsQuery asks for an instance's CloudWatch metrics over a range.
type MetricsQuery struct {
	// InstanceID is the DB instance identifier, CloudWatch's dimension.
	InstanceID string
	// Start and End bound the range.
	Start, End time.Time
	// Period is the load chart's; CloudWatchPeriod raises it to one
	// CloudWatch has data for.
	Period time.Duration
	// Now is the clock's time, for CloudWatch's retention.
	Now time.Time
	// Metrics are the series to fetch, in the order the result keeps.
	Metrics []CWMetric
}

// CWSeries is one metric's points over the range.
type CWSeries struct {
	// Metric is the series asked for.
	Metric CWMetric
	// Points are one per period from the range's start, in time order;
	// Missing where CloudWatch has no value (spec F5).
	Points []Point
}

// Metrics is a range's CloudWatch series and the period they use.
type Metrics struct {
	// Series are in the order the query asked for them.
	Series []CWSeries
	// Period is what CloudWatchPeriod chose, so the screen can say when
	// it is coarser than the load chart's (R3 spec T22).
	Period time.Duration
}

// CloudWatch reads CloudWatch's RDS metrics.
type CloudWatch interface {
	// Metrics makes one GetMetricData call for every series, and one more
	// for each further page AWS returns (R3 spec T13). Once denied for an
	// instance, it returns the denial without asking again that session.
	Metrics(ctx context.Context, q MetricsQuery) (Metrics, error)
}

// CloudWatch returns the session's CloudWatch reader.
func (s *Session) CloudWatch() CloudWatch { return cloudWatch{s} }

type cloudWatch struct{ s *Session }

func (c cloudWatch) Metrics(ctx context.Context, q MetricsQuery) (Metrics, error) {
	if c.s.cwDenied.has(q.InstanceID) {
		return Metrics{}, &Error{Kind: KindDenied, Op: opMetrics, Action: opMetrics}
	}
	period := CloudWatchPeriod(q.Start, q.Now, q.Period)
	// CloudWatch steps each series from StartTime rounded down only to the
	// minute, so a coarser period starts on its own boundary to land on
	// the grid.
	start := q.Start.UTC().Truncate(period)
	queries := make([]cwtypes.MetricDataQuery, len(q.Metrics))
	index := make(map[string]int, len(q.Metrics))
	for i, m := range q.Metrics {
		id := fmt.Sprintf("m%d", i)
		index[id] = i
		queries[i] = cwtypes.MetricDataQuery{
			Id: awssdk.String(id),
			MetricStat: &cwtypes.MetricStat{
				Metric: &cwtypes.Metric{
					Namespace: awssdk.String(rdsNamespace), MetricName: awssdk.String(m.Name),
					Dimensions: []cwtypes.Dimension{{Name: awssdk.String("DBInstanceIdentifier"), Value: awssdk.String(q.InstanceID)}},
				},
				Period: awssdk.Int32(int32(period / time.Second)), //nolint:gosec // at most 455 days of hours: fits
				Stat:   awssdk.String(m.Stat),
			},
		}
	}
	values := make([]map[time.Time]float64, len(q.Metrics))
	for i := range values {
		values[i] = map[time.Time]float64{}
	}
	var token *string
	for {
		var out *cloudwatch.GetMetricDataOutput
		err := c.s.do(ctx, opMetrics, func(ctx context.Context) error {
			var err error
			out, err = c.s.cw.GetMetricData(ctx, &cloudwatch.GetMetricDataInput{
				StartTime: awssdk.Time(start), EndTime: awssdk.Time(q.End.UTC()),
				MetricDataQueries: queries, ScanBy: cwtypes.ScanByTimestampAscending, NextToken: token,
			})
			return err
		})
		if err != nil {
			if e, ok := errors.AsType[*Error](err); ok && e.Kind == KindDenied && (e.Action == "" || e.Action == opMetrics) {
				c.s.cwDenied.add(q.InstanceID)
			}
			return Metrics{}, err
		}
		for _, r := range out.MetricDataResults {
			i, ok := index[awssdk.ToString(r.Id)]
			if !ok {
				continue
			}
			for j, ts := range r.Timestamps {
				if j < len(r.Values) {
					values[i][ts.UTC()] = r.Values[j]
				}
			}
		}
		if token = out.NextToken; token == nil {
			break
		}
	}
	m := Metrics{Period: period}
	for i, metric := range q.Metrics {
		m.Series = append(m.Series, CWSeries{Metric: metric, Points: grid(start, q.End, period, values[i])})
	}
	return m, nil
}

// grid lays values on one point per period from start, which is on a
// period boundary, up to end; a period with no value is Missing.
func grid(start, end time.Time, period time.Duration, values map[time.Time]float64) []Point {
	var pts []Point
	for t := start; t.Before(end); t = t.Add(period) {
		v, ok := values[t]
		pts = append(pts, Point{Time: t, Value: v, Missing: !ok})
	}
	return pts
}
