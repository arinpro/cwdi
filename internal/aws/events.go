package aws

import (
	"context"
	"errors"
	"slices"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	rdstypes "github.com/aws/aws-sdk-go-v2/service/rds/types"
)

// opEvents is the RDS events read, as errors name it.
const opEvents = "rds:DescribeEvents"

const (
	// eventsRetention is how long RDS keeps events (R3 spec T22).
	eventsRetention = 14 * 24 * time.Hour
	// maxEvents caps the merged list (R3 spec T24).
	maxEvents = 1000
	// eventsPage is DescribeEvents' largest page.
	eventsPage = 100
)

// EventsQuery asks for an instance's RDS events over a range.
type EventsQuery struct {
	// InstanceID is the DB instance identifier.
	InstanceID string
	// Cluster is the instance's DB cluster, or "": a cluster's events,
	// failovers among them, are listed too (R3 spec T10).
	Cluster string
	// Start and End bound the range.
	Start, End time.Time
	// Now is the clock's time, for RDS's 14 days of events.
	Now time.Time
}

// Event is one RDS event.
type Event struct {
	// Time is when it happened, in UTC.
	Time time.Time
	// FromCluster is true for the instance's cluster's events.
	FromCluster bool
	// Categories are RDS's event categories, such as "failover".
	Categories []string
	// Message is RDS's note. Untrusted, like Row.Text: the screen
	// sanitises it, and no error or log carries it (R3 spec T18, T28).
	Message string
}

// Events is a range's events, oldest first.
type Events struct {
	// List is at most 1,000 events, oldest first.
	List []Event
	// More is true when the range has more than List holds.
	More bool
	// Partial is true when the range starts before RDS's 14 days.
	Partial bool
	// TooOld is true when the whole range is older than 14 days; List is
	// then empty and no call was made.
	TooOld bool
	// ClusterErr is the cluster's denial, when IAM allows the instance's
	// events but not its cluster's; List then holds the instance's.
	ClusterErr error
}

// EventsReader reads RDS events.
type EventsReader interface {
	// Events pages DescribeEvents for the instance, and for its cluster
	// when it has one, each until it passes 1,000 events, and keeps the
	// oldest 1,000 of both (R3 spec T13, T24). A denial is remembered per
	// source for the session and not asked again. Any failure is the
	// error, except a denial of the cluster alone: Events.ClusterErr.
	Events(ctx context.Context, q EventsQuery) (Events, error)
}

// Events returns the session's RDS events reader.
func (s *Session) Events() EventsReader { return events{s} }

type events struct{ s *Session }

// eventSource is one source of events: the instance, or its cluster.
type eventSource struct {
	typ rdstypes.SourceType
	id  string
}

// key names the source in the session's denials: instance and cluster
// identifiers can coincide, and IAM can allow one and deny the other.
func (src eventSource) key() string { return string(src.typ) + "/" + src.id }

func (ev events) Events(ctx context.Context, q EventsQuery) (Events, error) {
	oldest := q.Now.Add(-eventsRetention)
	if q.End.Before(oldest) {
		return Events{TooOld: true}, nil
	}
	out := Events{Partial: q.Start.Before(oldest)}
	if out.Partial {
		q.Start = oldest // all RDS keeps
	}
	list, more, err := ev.source(ctx, q, eventSource{rdstypes.SourceTypeDbInstance, q.InstanceID})
	if err != nil {
		return Events{}, err
	}
	out.List, out.More = list, more
	if q.Cluster != "" {
		list, more, err := ev.source(ctx, q, eventSource{rdstypes.SourceTypeDbCluster, q.Cluster})
		// Only a denial is soft: IAM can scope the cluster out and leave
		// the instance readable. Anything else fails the read, so a list
		// missing the cluster's events never passes for the whole.
		if e, ok := errors.AsType[*Error](err); err != nil && (!ok || e.Kind != KindDenied) {
			return Events{}, err
		}
		out.List, out.More, out.ClusterErr = append(out.List, list...), out.More || more, err
	}
	// Each source's list is its oldest events, so the merge's oldest 1,000
	// are complete: anything a source didn't fetch is newer than its last.
	slices.SortStableFunc(out.List, func(a, b Event) int { return a.Time.Compare(b.Time) })
	if len(out.List) > maxEvents {
		out.List, out.More = out.List[:maxEvents], true
	}
	return out, nil
}

// source pages DescribeEvents for one source until it runs out or holds
// more than 1,000 events, saying whether it stopped early. A denial is
// remembered for that source and returned without asking again.
func (ev events) source(ctx context.Context, q EventsQuery, src eventSource) ([]Event, bool, error) {
	if ev.s.eventsDenied.has(src.key()) {
		return nil, false, &Error{Kind: KindDenied, Op: opEvents, Action: opEvents}
	}
	var list []Event
	var marker *string
	for {
		page, next, err := ev.page(ctx, q, src, marker)
		if err != nil {
			if e, ok := errors.AsType[*Error](err); ok && e.Kind == KindDenied && (e.Action == "" || e.Action == opEvents) {
				ev.s.eventsDenied.add(src.key())
			}
			return nil, false, err
		}
		list = append(list, page...)
		if marker = next; marker == nil {
			return list, false, nil
		}
		if len(list) > maxEvents {
			return list, true, nil
		}
	}
}

// page makes one DescribeEvents call and returns its events and the
// marker for the next page, or nil.
func (ev events) page(ctx context.Context, q EventsQuery, src eventSource, marker *string) ([]Event, *string, error) {
	var res *rds.DescribeEventsOutput
	err := ev.s.do(ctx, opEvents, func(ctx context.Context) error {
		var err error
		res, err = ev.s.rds.DescribeEvents(ctx, &rds.DescribeEventsInput{
			SourceType: src.typ, SourceIdentifier: awssdk.String(src.id),
			StartTime: awssdk.Time(q.Start.UTC()), EndTime: awssdk.Time(q.End.UTC()),
			MaxRecords: awssdk.Int32(eventsPage), Marker: marker,
		})
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	list := make([]Event, 0, len(res.Events))
	for _, e := range res.Events {
		list = append(list, Event{
			Time: awssdk.ToTime(e.Date).UTC(), FromCluster: src.typ == rdstypes.SourceTypeDbCluster,
			Categories: e.EventCategories, Message: awssdk.ToString(e.Message),
		})
	}
	return list, res.Marker, nil
}
