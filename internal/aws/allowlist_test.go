package aws

import (
	"context"
	"errors"
	"testing"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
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
	{"unlisted RDS read", "rds:DescribeDBClusters", func(ctx context.Context, s *Session) error {
		_, err := s.rds.DescribeDBClusters(ctx, &rds.DescribeDBClustersInput{})
		return err
	}},
	{"unlisted PI read", "pi:ListAvailableResourceMetrics", func(ctx context.Context, s *Session) error {
		_, err := s.pi.ListAvailableResourceMetrics(ctx, &pi.ListAvailableResourceMetricsInput{
			ServiceType: pitypes.ServiceTypeRds, Identifier: awssdk.String("db-X"), MetricTypes: []string{"os"},
		})
		return err
	}},
}

func TestAllowListRefusesOperationsBeforeTheyReachTheWire(t *testing.T) {
	for _, tc := range refusedCalls {
		t.Run(tc.name, func(t *testing.T) {
			rt := &fixtureTransport{}
			err := tc.call(context.Background(), newTestSession(t, rt))
			awsErr, ok := errors.AsType[*Error](err)
			if !ok || awsErr.Kind != KindRefused || awsErr.Action != tc.action {
				t.Fatalf("error = %v, want a KindRefused *Error naming %s", err, tc.action)
			}
			if n := rt.count(""); n != 0 {
				t.Errorf("%d requests reached the wire, want 0", n)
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
			err := call(context.Background(), newTestSession(t, rt))
			if awsErr, ok := errors.AsType[*Error](err); ok && awsErr.Kind == KindRefused {
				t.Fatalf("%s was refused: %v", op, err)
			}
			if rt.count(op) == 0 {
				t.Errorf("%s never reached the wire", op)
			}
		})
	}
}

func TestAllowListCoversExactlyTheReadsCwdiMakes(t *testing.T) {
	want := []string{"PI DescribeDimensionKeys", "PI GetDimensionKeyDetails", "PI GetResourceMetrics", "RDS DescribeDBInstances"}
	got := allowedOperations()
	if len(got) != len(want) {
		t.Fatalf("allowedOperations() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("allowedOperations() = %v, want %v", got, want)
		}
	}
}
