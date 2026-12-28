package aws

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	cwtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/pi"
	pitypes "github.com/aws/aws-sdk-go-v2/service/pi/types"
	"github.com/aws/aws-sdk-go-v2/service/rds"
)

// refusedCall is a call cwdi must never send: the allow-list must stop it
// before it is serialised or signed (spec AC19, ADR 0009).
type refusedCall struct {
	name   string
	action string
	call   func(context.Context, *Session) error
}

var refusedCalls = []refusedCall{
	{"mutating RDS operation", "rds:DeleteDBInstance", func(ctx context.Context, s *Session) error {
		_, err := s.rds.DeleteDBInstance(ctx, &rds.DeleteDBInstanceInput{DBInstanceIdentifier: awssdk.String("db1"), SkipFinalSnapshot: awssdk.Bool(true)})
		return err
	}},
	{"mutating PI operation", "pi:CreatePerformanceAnalysisReport", func(ctx context.Context, s *Session) error {
		_, err := s.pi.CreatePerformanceAnalysisReport(ctx, &pi.CreatePerformanceAnalysisReportInput{
			ServiceType: pitypes.ServiceTypeRds, Identifier: awssdk.String("db-X"),
			StartTime: awssdk.Time(fixedNow.Add(-1)), EndTime: awssdk.Time(fixedNow),
		})
		return err
	}},
	{"unlisted RDS read", "rds:DescribeDBSnapshots", func(ctx context.Context, s *Session) error {
		_, err := s.rds.DescribeDBSnapshots(ctx, &rds.DescribeDBSnapshotsInput{})
		return err
	}},
	{"mutating EC2 operation", "ec2:TerminateInstances", func(ctx context.Context, s *Session) error {
		_, err := s.ec2.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{"i-0123456789abcdef0"}})
		return err
	}},
	{"unlisted EC2 read", "ec2:DescribeInstances", func(ctx context.Context, s *Session) error {
		_, err := s.ec2.DescribeInstances(ctx, &ec2.DescribeInstancesInput{})
		return err
	}},
	{"mutating CloudWatch operation", "cloudwatch:PutMetricData", func(ctx context.Context, s *Session) error {
		_, err := s.cw.PutMetricData(ctx, &cloudwatch.PutMetricDataInput{
			Namespace: awssdk.String("cwdi"), MetricData: []cwtypes.MetricDatum{{MetricName: awssdk.String("m"), Value: awssdk.Float64(1)}},
		})
		return err
	}},
	{"unlisted CloudWatch read", "cloudwatch:ListMetrics", func(ctx context.Context, s *Session) error {
		_, err := s.cw.ListMetrics(ctx, &cloudwatch.ListMetricsInput{})
		return err
	}},
	{"unlisted PI read", "pi:GetResourceMetadata", func(ctx context.Context, s *Session) error {
		_, err := s.pi.GetResourceMetadata(ctx, &pi.GetResourceMetadataInput{
			ServiceType: pitypes.ServiceTypeRds, Identifier: awssdk.String("db-X"),
		})
		return err
	}},
}

func TestAllowListRefusesOperationsBeforeSigning(t *testing.T) {
	for _, tc := range refusedCalls {
		t.Run(tc.name, func(t *testing.T) {
			rt := &fixtureTransport{}
			s, creds := newSigningCountedSession(rt)
			err := tc.call(context.Background(), s)
			awsErr, ok := errors.AsType[*Error](err)
			if !ok || awsErr.Kind != KindRefused || awsErr.Action != tc.action {
				t.Fatalf("error = %v, want a KindRefused *Error naming %s", err, tc.action)
			}
			if n := rt.count(""); n != 0 {
				t.Errorf("%d requests reached the wire, want 0", n)
			}
			if n := creds.n.Load(); n != 0 {
				t.Errorf("credentials fetched %d times, want 0: a refused call must stop before signing (AC19)", n)
			}
		})
	}
}

func TestAllowListPermitsEachListedOperation(t *testing.T) {
	window := &pi.GetResourceMetricsInput{
		ServiceType: pitypes.ServiceTypeRds, Identifier: awssdk.String("db-X"),
		StartTime: awssdk.Time(fixedNow.Add(-1)), EndTime: awssdk.Time(fixedNow),
		MetricQueries: []pitypes.MetricQuery{{Metric: awssdk.String("db.load.avg")}},
	}
	calls := map[string]func(context.Context, *Session) error{
		"DescribeDBInstances": func(ctx context.Context, s *Session) error {
			_, err := s.rds.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{})
			return err
		},
		"DescribeDBClusters": func(ctx context.Context, s *Session) error {
			_, err := s.rds.DescribeDBClusters(ctx, &rds.DescribeDBClustersInput{})
			return err
		},
		"GetResourceMetrics": func(ctx context.Context, s *Session) error {
			_, err := s.pi.GetResourceMetrics(ctx, window)
			return err
		},
		"DescribeDimensionKeys": func(ctx context.Context, s *Session) error {
			_, err := s.pi.DescribeDimensionKeys(ctx, &pi.DescribeDimensionKeysInput{
				ServiceType: pitypes.ServiceTypeRds, Identifier: awssdk.String("db-X"),
				StartTime: window.StartTime, EndTime: window.EndTime, Metric: awssdk.String("db.load.avg"),
				GroupBy: &pitypes.DimensionGroup{Group: awssdk.String("db.sql_tokenized")},
			})
			return err
		},
		"ListAvailableResourceDimensions": func(ctx context.Context, s *Session) error {
			_, err := s.pi.ListAvailableResourceDimensions(ctx, &pi.ListAvailableResourceDimensionsInput{
				ServiceType: pitypes.ServiceTypeRds, Identifier: awssdk.String("db-X"), Metrics: []string{"db.load"},
			})
			return err
		},
		"ListAvailableResourceMetrics": func(ctx context.Context, s *Session) error {
			_, err := s.pi.ListAvailableResourceMetrics(ctx, &pi.ListAvailableResourceMetricsInput{
				ServiceType: pitypes.ServiceTypeRds, Identifier: awssdk.String("db-X"), MetricTypes: []string{"os"},
			})
			return err
		},
		"DescribeEvents": func(ctx context.Context, s *Session) error {
			_, err := s.rds.DescribeEvents(ctx, &rds.DescribeEventsInput{})
			return err
		},
		"GetMetricData": func(ctx context.Context, s *Session) error {
			_, err := s.cw.GetMetricData(ctx, &cloudwatch.GetMetricDataInput{
				StartTime: awssdk.Time(fixedNow.Add(-time.Hour)), EndTime: awssdk.Time(fixedNow),
				MetricDataQueries: []cwtypes.MetricDataQuery{{Id: awssdk.String("m0"), Expression: awssdk.String("1")}},
			})
			return err
		},
		"DescribeInstanceTypes": func(ctx context.Context, s *Session) error {
			_, err := s.ec2.DescribeInstanceTypes(ctx, &ec2.DescribeInstanceTypesInput{
				InstanceTypes: []ec2types.InstanceType{"r6g.large"},
			})
			return err
		},
		"GetDimensionKeyDetails": func(ctx context.Context, s *Session) error {
			_, err := s.pi.GetDimensionKeyDetails(ctx, &pi.GetDimensionKeyDetailsInput{
				ServiceType: pitypes.ServiceTypeRds, Identifier: awssdk.String("db-X"),
				Group: awssdk.String("db.sql"), GroupIdentifier: awssdk.String("abc"),
			})
			return err
		},
	}
	for op, call := range calls {
		t.Run(op, func(t *testing.T) {
			rt := &fixtureTransport{}
			s, creds := newSigningCountedSession(rt)
			err := call(context.Background(), s)
			if awsErr, ok := errors.AsType[*Error](err); ok && awsErr.Kind == KindRefused {
				t.Fatalf("%s was refused: %v", op, err)
			}
			if rt.count(op) == 0 {
				t.Errorf("%s never reached the wire", op)
			}
			// Shows the signing counter works, so the refusal test's 0 means
			// something.
			if creds.n.Load() == 0 {
				t.Errorf("%s was sent unsigned", op)
			}
		})
	}
}

func TestAllowListCoversExactlyTheReadsCwdiMakes(t *testing.T) {
	want := []string{"CloudWatch GetMetricData", "EC2 DescribeInstanceTypes", "PI DescribeDimensionKeys", "PI GetDimensionKeyDetails", "PI GetResourceMetrics", "PI ListAvailableResourceDimensions", "PI ListAvailableResourceMetrics", "RDS DescribeDBClusters", "RDS DescribeDBInstances", "RDS DescribeEvents"}
	var got []string
	for svc, ops := range allowed {
		for op := range ops {
			got = append(got, svc+" "+op)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("allow-list = %v, want %v", got, want)
	}
}
