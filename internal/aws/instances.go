package aws

import (
	"context"
	"strconv"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	rdstypes "github.com/aws/aws-sdk-go-v2/service/rds/types"

	"github.com/arinpro/cwdi/internal/timerange"
)

// pageSize is how many instances each DescribeDBInstances call asks for
// (spec AC4).
const pageSize = 100

// Instance is one RDS or Aurora DB instance as cwdi shows it.
type Instance struct {
	// ID is the DB instance identifier.
	ID string
	// ResourceID is the DbiResourceId Performance Insights is keyed by.
	ResourceID string
	// Engine is the RDS engine name; see EngineFor.
	Engine string
	// EngineVersion is the engine's version, such as "16.4" (R1b B13).
	EngineVersion string
	// Class is the instance class, such as "db.r6g.large".
	Class string
	// Status is the RDS status, such as "available".
	Status string
	// Cluster is the instance's DB cluster, or "". Its role in the
	// cluster comes from Instances.ClusterRoles (R1b B13, ADR 0014).
	Cluster string
	// ReplicaOf is the instance, or Multi-AZ DB cluster, a read replica
	// copies, or "".
	ReplicaOf string
	// InsightsMode is the Database Insights mode: "standard" or "advanced".
	InsightsMode string
	// PIEnabled says whether Performance Insights is on (spec AC21).
	PIEnabled bool
	// MonitoringInterval is Enhanced Monitoring's interval in seconds; 0 is
	// off (ADR 0010).
	MonitoringInterval int32
	// ProcessorVCPUs is coreCount × threadsPerCore from ProcessorFeatures,
	// or 0 when they aren't set (ADR 0010).
	ProcessorVCPUs int
	// Account is the AWS account the instance belongs to, from its ARN, or
	// "" when the ARN doesn't hold twelve digits there (ADR 0016).
	Account string
	// Retention is how far back Performance Insights keeps this instance's
	// data: PerformanceInsightsRetentionPeriod, 7 days when absent and
	// kept within 7 to 731 days (R1b spec B6, FB4, FB12).
	Retention time.Duration
}

// Page is one page of a listing.
type Page struct {
	// Instances are the page's instances of supported engines.
	Instances []Instance
	// Account is the first account any instance on the page names,
	// unsupported engines included, or "" (ADR 0016, R1b B17).
	Account string
}

// Instances lists and describes DB instances. Every method is a read.
type Instances interface {
	// List pages through DescribeDBInstances 100 at a time (AC4), calling
	// page for each page as it arrives (F9). It returns how many instances
	// had unsupported engines (AC3).
	List(ctx context.Context, page func(Page) error) (skipped int, err error)
	// Describe fetches one instance by identifier in a single call (AC9).
	// For an unsupported engine it returns an Instance holding only the
	// Account with its KindUnsupported error, so the header can still
	// name the account (B17).
	Describe(ctx context.Context, id string) (Instance, error)
	// ClusterRoles reads cluster members' roles, by instance identifier:
	// true for the writer, false for a reader. With cluster "" it pages
	// through every cluster in the region, 100 at a time; otherwise it
	// makes one call filtered to that cluster (R1b B13, B14, ADR 0014).
	// With an error it still returns the roles of the pages already read.
	ClusterRoles(ctx context.Context, cluster string) (map[string]bool, error)
}

// Instances returns the session's instance reader.
func (s *Session) Instances() Instances { return instances{s} }

type instances struct{ s *Session }

func (in instances) List(ctx context.Context, page func(Page) error) (int, error) {
	skipped := 0
	var marker *string
	for {
		var out *rds.DescribeDBInstancesOutput
		err := in.s.do(ctx, opListInstances, func(ctx context.Context) error {
			var err error
			out, err = in.s.rds.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{
				MaxRecords: awssdk.Int32(pageSize), Marker: marker,
			})
			return err
		})
		if err != nil {
			return skipped, err
		}
		var got Page
		for _, d := range out.DBInstances {
			// The account comes before the engine filter: a page of
			// skipped engines still names it.
			if got.Account == "" {
				got.Account = accountFromARN(awssdk.ToString(d.DBInstanceArn))
			}
			if _, ok := EngineFor(awssdk.ToString(d.Engine)); !ok {
				skipped++
				continue
			}
			got.Instances = append(got.Instances, toInstance(d))
		}
		if err := page(got); err != nil {
			return skipped, err
		}
		if out.Marker == nil || *out.Marker == "" {
			return skipped, nil
		}
		marker = out.Marker
	}
}

func (in instances) Describe(ctx context.Context, id string) (Instance, error) {
	var out *rds.DescribeDBInstancesOutput
	err := in.s.do(ctx, opListInstances, func(ctx context.Context) error {
		var err error
		out, err = in.s.rds.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: awssdk.String(id)})
		return err
	})
	if err != nil {
		return Instance{}, err
	}
	if len(out.DBInstances) == 0 {
		return Instance{}, &Error{Kind: KindNotFound, Op: opListInstances, Code: "DBInstanceNotFound"}
	}
	found := toInstance(out.DBInstances[0])
	// --instance must refuse what the list skips (spec AC3).
	if _, ok := EngineFor(found.Engine); !ok {
		return Instance{Account: found.Account}, &Error{Kind: KindUnsupported, Op: opListInstances, Code: found.Engine}
	}
	return found, nil
}

func (in instances) ClusterRoles(ctx context.Context, cluster string) (map[string]bool, error) {
	roles := map[string]bool{}
	input := &rds.DescribeDBClustersInput{MaxRecords: awssdk.Int32(pageSize)}
	if cluster != "" {
		input.DBClusterIdentifier = awssdk.String(cluster)
	}
	for {
		var out *rds.DescribeDBClustersOutput
		err := in.s.do(ctx, opClusters, func(ctx context.Context) error {
			var err error
			out, err = in.s.rds.DescribeDBClusters(ctx, input)
			return err
		})
		if err != nil {
			// The pages already read still name their members' roles.
			return roles, err
		}
		for _, c := range out.DBClusters {
			for _, m := range c.DBClusterMembers {
				roles[awssdk.ToString(m.DBInstanceIdentifier)] = awssdk.ToBool(m.IsClusterWriter)
			}
		}
		if cluster != "" || out.Marker == nil || *out.Marker == "" {
			return roles, nil
		}
		input.Marker = out.Marker
	}
}

func toInstance(d rdstypes.DBInstance) Instance {
	return Instance{
		ID:                 awssdk.ToString(d.DBInstanceIdentifier),
		Account:            accountFromARN(awssdk.ToString(d.DBInstanceArn)),
		ResourceID:         awssdk.ToString(d.DbiResourceId),
		Engine:             awssdk.ToString(d.Engine),
		EngineVersion:      awssdk.ToString(d.EngineVersion),
		ReplicaOf:          replicaSource(d),
		Class:              awssdk.ToString(d.DBInstanceClass),
		Status:             awssdk.ToString(d.DBInstanceStatus),
		Cluster:            awssdk.ToString(d.DBClusterIdentifier),
		InsightsMode:       string(d.DatabaseInsightsMode),
		PIEnabled:          awssdk.ToBool(d.PerformanceInsightsEnabled),
		MonitoringInterval: awssdk.ToInt32(d.MonitoringInterval),
		ProcessorVCPUs:     processorVCPUs(d.ProcessorFeatures),
		Retention:          timerange.ClampRetention(time.Duration(awssdk.ToInt32(d.PerformanceInsightsRetentionPeriod)) * 24 * time.Hour),
	}
}

// processorVCPUs multiplies coreCount by threadsPerCore; 0 if either is
// missing or not a positive number.
func processorVCPUs(fs []rdstypes.ProcessorFeature) int {
	var cores, threads int
	for _, f := range fs {
		n, err := strconv.Atoi(awssdk.ToString(f.Value))
		if err != nil || n <= 0 {
			continue
		}
		switch awssdk.ToString(f.Name) {
		case "coreCount":
			cores = n
		case "threadsPerCore":
			threads = n
		}
	}
	return cores * threads
}

// replicaSource is what a read replica copies: an instance, or a Multi-AZ
// DB cluster; "" when d isn't a replica.
func replicaSource(d rdstypes.DBInstance) string {
	if src := awssdk.ToString(d.ReadReplicaSourceDBInstanceIdentifier); src != "" {
		return src
	}
	return awssdk.ToString(d.ReadReplicaSourceDBClusterIdentifier)
}

// accountFromARN is the account in an ARN, in any partition, or "" unless
// it's twelve ASCII digits. The check also keeps whatever else an
// endpoint override might put there off the screen (ADR 0016).
func accountFromARN(s string) string {
	a, err := arn.Parse(s)
	if err != nil || len(a.AccountID) != 12 {
		return ""
	}
	for _, c := range []byte(a.AccountID) {
		if c < '0' || c > '9' {
			return ""
		}
	}
	return a.AccountID
}
