package aws

import (
	"context"
	"errors"
	"slices"
	"sync"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/pi"
	pitypes "github.com/aws/aws-sdk-go-v2/service/pi/types"
)

const (
	opDimensions = "pi:ListAvailableResourceDimensions"
	// metricDBLoad is db.load without a statistic, as the dimensions call
	// names metrics.
	metricDBLoad = "db.load"
)

// DimensionsQuery asks which groups an instance has.
type DimensionsQuery struct {
	// ResourceID is the instance's DbiResourceId.
	ResourceID string
	// Engine picks the fallback table when AWS can't be asked.
	Engine string
}

// Dims is the slices and tabs to offer for an instance.
type Dims struct {
	// Groups are in tab order, and always hold SQL and Waits (spec D16).
	Groups []Group
	// ByEngine is true when Groups come from the engine table rather than
	// from AWS, so the screen can say it is going by the engine.
	ByEngine bool
}

// dimsCache remembers each instance's answer, and whether AWS denied the
// call, for the session (spec D16).
type dimsCache struct {
	mu     sync.Mutex
	byID   map[string][]Group
	denied bool
}

func (c *dimsCache) get(id string) (groups []Group, ok, denied bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	groups, ok = c.byID[id]
	return groups, ok, c.denied
}

func (c *dimsCache) put(id string, groups []Group) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byID == nil {
		c.byID = map[string][]Group{}
	}
	c.byID[id] = groups
}

func (c *dimsCache) deny() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.denied = true
}

func (in insights) Dimensions(ctx context.Context, q DimensionsQuery) Dims {
	cached, ok, denied := in.s.dims.get(q.ResourceID)
	if ok {
		return Dims{Groups: slices.Clone(cached)}
	}
	byEngine := Dims{Groups: engineGroups(q.Engine), ByEngine: true}
	if denied {
		return byEngine
	}
	var out *pi.ListAvailableResourceDimensionsOutput
	err := in.s.do(ctx, opDimensions, func(ctx context.Context) error {
		var err error
		out, err = in.s.pi.ListAvailableResourceDimensions(ctx, &pi.ListAvailableResourceDimensionsInput{
			ServiceType: pitypes.ServiceTypeRds, Identifier: awssdk.String(q.ResourceID),
			Metrics: []string{metricDBLoad},
			// Under fine-grained access, only the groups the caller may
			// query with the calls cwdi makes.
			AuthorizedActions: []pitypes.FineGrainedAction{
				pitypes.FineGrainedActionDescribeDimensionKeys, pitypes.FineGrainedActionGetResourceMetrics,
			},
		})
		return err
	})
	if err == nil && out.NextToken != nil {
		// A partial list would hide groups for the session: go by the
		// engine for this open, as for any other failure.
		return byEngine
	}
	if err != nil {
		// A denial covers every instance for the session; any other failure
		// is asked again on the next open (spec D16). A denial naming
		// another action, such as a KMS key's, says nothing about this
		// permission.
		if e, ok := errors.AsType[*Error](err); ok && e.Kind == KindDenied && (e.Action == "" || e.Action == opDimensions) {
			in.s.dims.deny()
		}
		return byEngine
	}
	listed := map[string]bool{}
	for _, m := range out.MetricDimensions {
		for _, g := range m.Groups {
			listed[awssdk.ToString(g.Group)] = true
		}
	}
	var got []Group
	for _, g := range allGroups {
		// SQL and Waits are v0.1.0's chart and table: always offered.
		if g == GroupSQL || g == GroupWaits || listed[groups[g].pi] {
			got = append(got, g)
		}
	}
	in.s.dims.put(q.ResourceID, got)
	return Dims{Groups: slices.Clone(got)}
}

// engineGroups is the fallback table's groups for an engine, or SQL and
// Waits for one cwdi doesn't know.
func engineGroups(engine string) []Group {
	if e, ok := EngineFor(engine); ok {
		return slices.Clone(e.Groups)
	}
	return []Group{GroupSQL, GroupWaits}
}
