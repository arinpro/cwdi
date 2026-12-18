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
// after ProcessorFeatures and Enhanced Monitoring (see Instance.KnownVCPUs).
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

// classCache holds ForClass results, misses as 0. A mutex guards it,
// because each fetch runs on its own goroutine.
type classCache struct {
	mu     sync.Mutex
	counts map[string]int
}

func (c *classCache) get(class string) (int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n, ok := c.counts[class]
	return n, ok
}

func (c *classCache) put(class string, n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.counts[class] = n
}

func (v vcpus) ForClass(ctx context.Context, class string) (int, error) {
	// EC2 has no ".tpc" classes: they are RDS's customised Oracle ones.
	if strings.Contains(class, ".tpc") {
		return 0, nil
	}
	if n, ok := v.s.vcpus.get(class); ok {
		return n, nil
	}
	var out *ec2.DescribeInstanceTypesOutput
	err := v.s.do(ctx, opInstanceTypes, func(ctx context.Context) error {
		var err error
		out, err = v.s.ec2.DescribeInstanceTypes(ctx, &ec2.DescribeInstanceTypesInput{
			InstanceTypes: []ec2types.InstanceType{ec2types.InstanceType(strings.TrimPrefix(class, "db."))},
		})
		return err
	})
	if awsErr, ok := errors.AsType[*Error](err); ok && awsErr.Code == "InvalidInstanceType" {
		v.s.vcpus.put(class, 0) // a class EC2 doesn't have: a miss
		return 0, nil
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
	v.s.vcpus.put(class, n)
	return n, nil
}

// KnownVCPUs returns ADR 0010's first two sources for i: the count its
// ProcessorFeatures give (0 if none), and, when they give none, whether the
// load call should ask for os.general.numVCPUs, which needs Enhanced
// Monitoring on. A serverless instance has neither (spec AC8).
func (i Instance) KnownVCPUs() (n int, askLoad bool) {
	switch {
	case i.Serverless():
		return 0, false
	case i.ProcessorVCPUs > 0:
		return i.ProcessorVCPUs, false
	}
	return 0, i.MonitoringInterval > 0
}

// Serverless reports whether i is Aurora Serverless v2, whose vCPU count
// is always unknown (spec AC8).
func (i Instance) Serverless() bool { return i.Class == serverlessClass }
