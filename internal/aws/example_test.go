package aws_test

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/arinpro/cwdi/internal/aws"
)

// Open's result depends on the machine's AWS configuration, so this
// example is compiled but not run.
func ExampleOpen() {
	s, err := aws.Open(context.Background(), aws.Settings{Region: "eu-west-1", Now: time.Now})
	if errors.Is(err, aws.ErrNoRegion) {
		fmt.Println("set --region or AWS_REGION")
		return
	}
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(s.Region())
	_, _ = s.Instances().List(context.Background(), func(page []aws.Instance) error {
		for _, in := range page {
			fmt.Println(in.ID, in.Engine)
		}
		return nil
	})
}

func ExampleEngineFor() {
	for _, name := range []string{"aurora-postgresql", "docdb"} {
		e, ok := aws.EngineFor(name)
		fmt.Println(name, ok, e.TopSQLGroup)
	}
	// Output:
	// aurora-postgresql true db.sql_tokenized
	// docdb false
}

func ExampleError() {
	var err error = &aws.Error{Kind: aws.KindDenied, Op: "pi:GetResourceMetrics", Action: "pi:GetResourceMetrics", Code: "NotAuthorizedException"}
	if e, ok := errors.AsType[*aws.Error](err); ok && e.Kind == aws.KindDenied {
		fmt.Println("missing permission:", e.Action)
	}
	fmt.Println(err)
	// Output:
	// missing permission: pi:GetResourceMetrics
	// pi:GetResourceMetrics: access denied: missing permission pi:GetResourceMetrics
}
