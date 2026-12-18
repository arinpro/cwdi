//go:build integration

package aws

import (
	"context"
	"errors"
	"testing"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/pi"
	pitypes "github.com/aws/aws-sdk-go-v2/service/pi/types"
	"github.com/aws/aws-sdk-go-v2/service/rds"

	"github.com/arinpro/cwdi/test/integration/emulator"
)

// AC19 against real signing: a session opened the way cwdi opens it,
// with real credentials and endpoint, refuses mutating calls before they
// reach the AWS Emulator, while its reads do reach it. Run by make
// test-integration (ADR 0012).
func TestAllowListRefusesMutationsAgainstTheEmulator(t *testing.T) {
	ctx := context.Background()
	e := emulator.Start(t)
	setup := rds.NewFromConfig(e.SetupConfig(t))
	_, err := setup.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: awssdk.String("keep-me"), DBInstanceClass: awssdk.String("db.t4g.micro"),
		Engine: awssdk.String("postgres"), MasterUsername: awssdk.String("cwdi"),
		MasterUserPassword: awssdk.String("cwdi-test-password-1"), AllocatedStorage: awssdk.Int32(20),
	})
	if err != nil {
		t.Fatalf("setup CreateDBInstance: %v", err)
	}
	rec := e.Recorder(t)
	e.UseFor(t, rec.URL, "")
	s, err := Open(ctx, Settings{Now: time.Now})
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}

	mutations := map[string]func() error{
		"rds:DeleteDBInstance": func() error {
			_, err := s.rds.DeleteDBInstance(ctx, &rds.DeleteDBInstanceInput{
				DBInstanceIdentifier: awssdk.String("keep-me"), SkipFinalSnapshot: awssdk.Bool(true),
			})
			return err
		},
		"pi:CreatePerformanceAnalysisReport": func() error {
			_, err := s.pi.CreatePerformanceAnalysisReport(ctx, &pi.CreatePerformanceAnalysisReportInput{
				ServiceType: pitypes.ServiceTypeRds, Identifier: awssdk.String("db-X"),
				StartTime: awssdk.Time(time.Now().Add(-time.Hour)), EndTime: awssdk.Time(time.Now()),
			})
			return err
		},
	}
	for action, call := range mutations {
		err := call()
		if refused, ok := errors.AsType[*Error](err); !ok || refused.Kind != KindRefused || refused.Action != action {
			t.Errorf("%s: error = %v, want KindRefused naming it", action, err)
		}
	}
	if calls := rec.Calls(); len(calls) != 0 {
		t.Fatalf("refused calls reached the emulator: %+v", calls)
	}

	// The same session's reads do reach it, signed and accepted, so the
	// empty record above isn't a broken route.
	if _, err := s.rds.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{}); err != nil {
		t.Fatalf("DescribeDBInstances through the same session: %v", err)
	}
	if calls := rec.Calls(); len(calls) != 1 || calls[0].Op != "DescribeDBInstances" || calls[0].Status != 200 {
		t.Errorf("calls = %+v, want one accepted DescribeDBInstances", calls)
	}
	out, err := setup.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: awssdk.String("keep-me")})
	if err != nil || len(out.DBInstances) != 1 {
		t.Errorf("keep-me after the refused delete: %v, %d instances; want it still there", err, len(out.DBInstances))
	}
}
