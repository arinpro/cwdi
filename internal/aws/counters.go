package aws

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/pi"
	pitypes "github.com/aws/aws-sdk-go-v2/service/pi/types"
	"github.com/aws/smithy-go"
)

// opCounterList lists an instance's counters (R3 spec T9).
const opCounterList = "pi:ListAvailableResourceMetrics"

// counterBatch is the most metric queries GetResourceMetrics takes in one
// request: AWS's API reference says 15, and a 16th is refused (captured
// in #59).
const counterBatch = 15

// CounterListQuery names the instance whose counters to list.
type CounterListQuery struct {
	// ResourceID is the instance's DbiResourceId.
	ResourceID string
}

// CounterList is the Performance Insights counters an instance has, as
// pi:ListAvailableResourceMetrics lists them (R3 spec T9).
type CounterList struct {
	// Names holds each listed counter, without a statistic.
	Names map[string]bool
	// ByTable is true when the list couldn't be read: cwdi goes by the
	// engine table alone, and its per-volume widgets have no series.
	ByTable bool
	// Denied is true when AWS denied the list, now or earlier in the
	// session: the per-volume widgets say the permission is missing.
	Denied bool
	// Err is why the list couldn't be read when it wasn't denied, such as
	// throttling, so the per-volume widgets can name it (R3 spec T20);
	// nil otherwise. The list is asked for again on the next call.
	Err error
}

// CountersQuery asks for the Performance Insights series of widgets, as
// Expand left them, over a window.
type CountersQuery struct {
	// ResourceID is the instance's DbiResourceId.
	ResourceID string
	Start, End time.Time
	// Period is the load chart's.
	Period  time.Duration
	Widgets []Widget
}

// Counters is the Performance Insights series of a CountersQuery.
type Counters struct {
	// Series holds each series' points by its name and statistic, as in
	// "os.network.rx.avg"; a gap is Missing.
	Series map[string][]Point
	// Rejected are the indexes, in the query's Widgets, of the widgets
	// whose batch AWS refused as naming an unknown counter (R3 spec T21).
	Rejected []int
}

// counterCache remembers each instance's counter list for the session.
type counterCache struct {
	mu   sync.Mutex
	byID map[string]map[string]bool
}

func (c *counterCache) get(id string) (map[string]bool, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	names, ok := c.byID[id]
	return names, ok
}

func (c *counterCache) put(id string, names map[string]bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byID == nil {
		c.byID = map[string]map[string]bool{}
	}
	c.byID[id] = names
}

func (in insights) CounterList(ctx context.Context, q CounterListQuery) CounterList {
	if names, ok := in.s.counters.get(q.ResourceID); ok {
		return CounterList{Names: maps.Clone(names)}
	}
	if in.s.counterListDenied.has(q.ResourceID) {
		return CounterList{ByTable: true, Denied: true}
	}
	names := map[string]bool{}
	var token *string
	for {
		var out *pi.ListAvailableResourceMetricsOutput
		err := in.s.do(ctx, opCounterList, func(ctx context.Context) error {
			var err error
			out, err = in.s.pi.ListAvailableResourceMetrics(ctx, &pi.ListAvailableResourceMetricsInput{
				ServiceType: pitypes.ServiceTypeRds, Identifier: awssdk.String(q.ResourceID),
				MetricTypes: []string{"os", "db"}, NextToken: token,
			})
			return err
		})
		if err != nil {
			// A denial holds for the instance for the session (scoped per
			// instance, as IAM can be); anything else is asked again on the
			// next call (T9). A partial list would hide real series, so
			// either way this call goes by the table.
			if e, ok := errors.AsType[*Error](err); ok && e.Kind == KindDenied && (e.Action == "" || e.Action == opCounterList) {
				in.s.counterListDenied.add(q.ResourceID)
				return CounterList{ByTable: true, Denied: true}
			}
			return CounterList{ByTable: true, Err: err}
		}
		for _, m := range out.Metrics {
			names[awssdk.ToString(m.Metric)] = true
		}
		if token = out.NextToken; token == nil {
			break
		}
	}
	// A new instance may list no OS counters yet: such a list isn't kept,
	// so the next fetch asks again rather than leave the per-volume
	// widgets empty for the session. Every engine lists some once they
	// arrive, so this doesn't repeat for long.
	for n := range names {
		if strings.HasPrefix(n, "os.") {
			in.s.counters.put(q.ResourceID, names)
			break
		}
	}
	return CounterList{Names: maps.Clone(names)}
}

// counterJob is one GetResourceMetrics request: its queries' names, and
// the widgets they serve.
type counterJob struct {
	names   []string
	widgets []int
}

// key names the job in the session's rejected batches.
func (j counterJob) key(resourceID string) string {
	return resourceID + "\x00" + strings.Join(j.names, "\x00")
}

// counterJobs packs the widgets' Performance Insights series into as few
// requests of at most counterBatch queries as it can (T13), whole widgets
// each, so a rejection maps to widgets. A widget with more series than
// that is split into full requests and a remainder. The pieces go
// largest first into the first request with room (first-fit
// decreasing): table order alone would leave room unused, as 3 calls
// for PostgreSQL's 30 series where 2 hold them.
func counterJobs(ws []Widget) []counterJob {
	type piece struct {
		names  []string
		widget int
	}
	var pieces []piece
	for i, w := range ws {
		var names []string
		for _, s := range w.Series {
			if s.Source == SourcePI {
				names = append(names, s.Name+"."+s.Stat)
			}
		}
		for chunk := range slices.Chunk(names, counterBatch) {
			pieces = append(pieces, piece{chunk, i})
		}
	}
	// Stable, so equal pieces keep table order and the requests are the
	// same on every fetch: the rejected-batch memory is keyed by them.
	slices.SortStableFunc(pieces, func(a, b piece) int { return len(b.names) - len(a.names) })
	var jobs []counterJob
	for _, p := range pieces {
		i := slices.IndexFunc(jobs, func(j counterJob) bool { return len(j.names)+len(p.names) <= counterBatch })
		if i < 0 {
			jobs = append(jobs, counterJob{})
			i = len(jobs) - 1
		}
		// A widget's pieces never share a request: all but one are full.
		jobs[i].names = append(jobs[i].names, p.names...)
		jobs[i].widgets = append(jobs[i].widgets, p.widget)
	}
	return jobs
}

func (in insights) Counters(ctx context.Context, q CountersQuery) (Counters, error) {
	got := Counters{Series: map[string][]Point{}}
	start, end := q.Start.UTC(), q.End.UTC()
	scale := map[string]float64{}
	for _, w := range q.Widgets {
		for _, s := range w.Series {
			if s.Source == SourcePI && s.Scale != 0 {
				scale[s.Name+"."+s.Stat] = s.Scale
			}
		}
	}
	rejected := map[int]bool{}
	for _, job := range counterJobs(q.Widgets) {
		key := job.key(q.ResourceID)
		if in.s.rejectedBatches.has(key) {
			for _, i := range job.widgets {
				rejected[i] = true
			}
			continue
		}
		queries := make([]pitypes.MetricQuery, len(job.names))
		for i, n := range job.names {
			queries[i] = pitypes.MetricQuery{Metric: awssdk.String(n)}
		}
		var out *pi.GetResourceMetricsOutput
		err := in.s.do(ctx, opLoad, func(ctx context.Context) error {
			var err error
			out, err = in.s.pi.GetResourceMetrics(ctx, &pi.GetResourceMetricsInput{
				ServiceType: pitypes.ServiceTypeRds, Identifier: awssdk.String(q.ResourceID),
				StartTime: awssdk.Time(start), EndTime: awssdk.Time(end),
				PeriodInSeconds: awssdk.Int32(periodSeconds(q.Period)),
				// As Load's: Point.Time is a period's start, and no MaxResults.
				PeriodAlignment: pitypes.PeriodAlignmentStartTime,
				MetricQueries:   queries,
			})
			return err
		})
		if unknownCounter(err) {
			// One unknown name fails the whole request (T21): its widgets say
			// so, and it isn't sent again for the instance this session.
			in.s.rejectedBatches.add(key)
			for _, i := range job.widgets {
				rejected[i] = true
			}
			continue
		}
		if err != nil {
			return Counters{}, err
		}
		if out.NextToken != nil {
			return Counters{}, &Error{Kind: KindOther, Op: opLoad, Code: "IncompleteResponse",
				err: errors.New("response continues on another page")}
		}
		for _, m := range out.MetricList {
			if m.Key == nil {
				continue
			}
			key := awssdk.ToString(m.Key.Metric)
			points := toPoints(m.DataPoints, end)
			if f, ok := scale[key]; ok {
				for i := range points {
					points[i].Value *= f // a Missing point's 0 stays 0
				}
			}
			got.Series[key] = points
		}
	}
	for i := range q.Widgets {
		if rejected[i] {
			got.Rejected = append(got.Rejected, i)
		}
	}
	return got, nil
}

// unknownMetric is how AWS refuses a request naming a counter it doesn't
// know (captured in #59).
const unknownMetric = "not a known metric"

// unknownCounter reports whether AWS refused a request for naming an
// unknown counter. Other InvalidArgumentExceptions, such as a key's
// denial or a window AWS refuses, are errors of the fetch, not of its
// names, so they don't mark the batch for the session.
func unknownCounter(err error) bool {
	apiErr, ok := errors.AsType[smithy.APIError](err)
	return ok && Rejected(err) && strings.Contains(apiErr.ErrorMessage(), unknownMetric)
}
