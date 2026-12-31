package aws

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

// opInstanceTypes is the EC2 operation the vCPU line falls back on; AC22
// names it when it's denied.
const opInstanceTypes = "ec2:DescribeInstanceTypes"

// serverlessClass is Aurora Serverless v2's class, whose capacity moves,
// so no source gives a fixed vCPU count (spec AC8).
const serverlessClass = "db.serverless"

// VCPUs looks up vCPU counts by instance class: ADR 0010's third source,
// after ProcessorFeatures and Performance Insights' os.general.numVCPUs
// (ADR 0019; see Instance.KnownVCPUs).
type VCPUs interface {
	// ForClass returns the class's default vCPU count from EC2, or 0 when
	// EC2 doesn't know the class. It makes at most one call per class for
	// the session: answers and misses are cached, errors are not, so a
	// denial is retried once the permission may have been granted.
	ForClass(ctx context.Context, class string) (int, error)
}

// VCPUs returns the session's vCPU lookup.
func (s *Session) VCPUs() VCPUs { return vcpus{s} }

type vcpus struct{ s *Session }

// classCache holds ForClass results, misses as 0, and the lookups in
// flight, so concurrent lookups of one class share a call. It lives on the
// Session, not on vcpus, because Session.VCPUs returns a new vcpus each
// time; one mutex guards both maps, since each fetch runs on its own
// goroutine.
type classCache struct {
	mu      sync.Mutex
	counts  map[string]int
	pending map[string]chan struct{} // closed when that lookup ends
	waiting int                      // lookups waiting on another's
}

// waitingFor reports how many lookups are waiting on another's, so tests
// can tell when concurrent lookups have queued.
func (c *classCache) waitingFor() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.waiting
}

// claim returns the cached count for class (cached true), or claims the
// lookup for the caller, who must call done. While another lookup of the
// class is in flight it waits for that one, then checks again; it gives
// up with ctx.
func (c *classCache) claim(ctx context.Context, class string) (n int, cached bool, err error) {
	for {
		c.mu.Lock()
		if n, ok := c.counts[class]; ok {
			c.mu.Unlock()
			return n, true, nil
		}
		wait, busy := c.pending[class]
		if !busy {
			c.pending[class] = make(chan struct{})
			c.mu.Unlock()
			return 0, false, nil
		}
		c.waiting++
		c.mu.Unlock()
		select {
		case <-wait: // it ended: cached, or failed and free to try again
		case <-ctx.Done():
		}
		c.mu.Lock()
		c.waiting--
		c.mu.Unlock()
		if ctx.Err() != nil {
			return 0, false, ctx.Err()
		}
	}
}

// done ends the caller's lookup of class, caching n unless the lookup
// failed, and wakes any lookups waiting on it.
func (c *classCache) done(class string, n int, failed bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !failed {
		c.counts[class] = n
	}
	close(c.pending[class])
	delete(c.pending, class)
}

func (v vcpus) ForClass(ctx context.Context, class string) (n int, err error) {
	// EC2 has no ".tpc" classes: they are RDS's customised Oracle ones.
	// Nor does it have a class without "db.": asking for an empty type
	// would list every type. And serverless is always unknown (AC8).
	name, isDB := strings.CutPrefix(class, "db.")
	if !isDB || name == "" || strings.Contains(class, ".tpc") || class == serverlessClass {
		return 0, nil
	}
	n, cached, err := v.s.vcpus.claim(ctx, class)
	if cached || err != nil {
		return n, err
	}
	defer func() { v.s.vcpus.done(class, n, err != nil) }()
	return v.lookUp(ctx, name)
}

// lookUp asks EC2 for the vCPUs of the EC2 type name; a type EC2 doesn't
// have is 0, not an error.
func (v vcpus) lookUp(ctx context.Context, name string) (int, error) {
	var out *ec2.DescribeInstanceTypesOutput
	err := v.s.do(ctx, opInstanceTypes, func(ctx context.Context) error {
		var err error
		out, err = v.s.ec2.DescribeInstanceTypes(ctx, &ec2.DescribeInstanceTypesInput{
			InstanceTypes: []ec2types.InstanceType{ec2types.InstanceType(name)},
		})
		return err
	})
	if awsErr, ok := errors.AsType[*Error](err); ok && awsErr.Code == "InvalidInstanceType" {
		return 0, nil // a class EC2 doesn't have: a miss, cached like one
	}
	if err != nil {
		return 0, err
	}
	n := 0
	for _, t := range out.InstanceTypes {
		if t.VCpuInfo != nil && t.VCpuInfo.DefaultVCpus != nil {
			n = int(*t.VCpuInfo.DefaultVCpus)
		}
	}
	return n, nil
}

// KnownVCPUs returns ADR 0010's first two sources for i, as ADR 0019
// amends them: the count its ProcessorFeatures give (0 if none), and,
// when they give none, whether the load call should ask Performance
// Insights for os.general.numVCPUs, which it answers without Enhanced
// Monitoring. A serverless instance has neither (spec AC8): its capacity
// scales.
func (i Instance) KnownVCPUs() (n int, askLoad bool) {
	switch {
	case i.Serverless():
		return 0, false
	case i.ProcessorVCPUs > 0:
		return i.ProcessorVCPUs, false
	}
	return 0, true
}

// Serverless reports whether i is Aurora Serverless v2, whose vCPU count
// is always unknown (spec AC8).
func (i Instance) Serverless() bool { return i.Class == serverlessClass }
