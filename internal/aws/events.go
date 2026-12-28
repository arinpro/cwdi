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
}

// EventsReader reads RDS events.
type EventsReader interface {
	// Events pages DescribeEvents for the instance, and for its cluster
	// when it has one, until the merged list passes 1,000 (R3 spec T13,
	// T24). Once denied for an instance, it returns the denial without
	// asking again that session.
	Events(ctx context.Context, q EventsQuery) (Events, error)
}

// Events returns the session's RDS events reader.
func (s *Session) Events() EventsReader { return events{s} }

type events struct{ s *Session }

func (ev events) Events(ctx context.Context, q EventsQuery) (Events, error) {
	oldest := q.Now.Add(-eventsRetention)
	if q.End.Before(oldest) {
		return Events{TooOld: true}, nil
	}
	if ev.s.eventsDenied.has(q.InstanceID) {
		return Events{}, &Error{Kind: KindDenied, Op: opEvents, Action: opEvents}
	}
	out := Events{Partial: q.Start.Before(oldest)}
	if out.Partial {
		q.Start = oldest // all RDS keeps
	}
	sources := []struct {
		typ rdstypes.SourceType
		id  string
	}{{rdstypes.SourceTypeDbInstance, q.InstanceID}}
	if q.Cluster != "" {
		sources = append(sources, struct {
			typ rdstypes.SourceType
			id  string
		}{rdstypes.SourceTypeDbCluster, q.Cluster})
	}
	for _, src := range sources {
		var marker *string
		for len(out.List) <= maxEvents {
			page, next, err := ev.page(ctx, q, src.typ, src.id, marker)
			if err != nil {
				return Events{}, err
			}
			out.List = append(out.List, page...)
			if marker = next; marker == nil {
				break
			}
		}
	}
	slices.SortStableFunc(out.List, func(a, b Event) int { return a.Time.Compare(b.Time) })
	if len(out.List) > maxEvents {
		out.List, out.More = out.List[:maxEvents], true
	}
	return out, nil
}

// page makes one DescribeEvents call and returns its events and the
// marker for the next page, or nil.
func (ev events) page(ctx context.Context, q EventsQuery, typ rdstypes.SourceType, id string, marker *string) ([]Event, *string, error) {
	var res *rds.DescribeEventsOutput
	err := ev.s.do(ctx, opEvents, func(ctx context.Context) error {
		var err error
		res, err = ev.s.rds.DescribeEvents(ctx, &rds.DescribeEventsInput{
			SourceType: typ, SourceIdentifier: awssdk.String(id),
			StartTime: awssdk.Time(q.Start.UTC()), EndTime: awssdk.Time(q.End.UTC()),
			MaxRecords: awssdk.Int32(eventsPage), Marker: marker,
		})
		return err
	})
	if err != nil {
		if e, ok := errors.AsType[*Error](err); ok && e.Kind == KindDenied && (e.Action == "" || e.Action == opEvents) {
			ev.s.eventsDenied.add(q.InstanceID)
		}
		return nil, nil, err
	}
	list := make([]Event, 0, len(res.Events))
	for _, e := range res.Events {
		list = append(list, Event{
			Time: awssdk.ToTime(e.Date).UTC(), FromCluster: typ == rdstypes.SourceTypeDbCluster,
			Categories: e.EventCategories, Message: awssdk.ToString(e.Message),
		})
	}
	return list, res.Marker, nil
}
