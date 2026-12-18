package aws_test

import (
	"errors"
	"fmt"

	"github.com/arinpro/cwdi/internal/aws"
)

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
