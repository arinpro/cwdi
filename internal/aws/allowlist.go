package aws

import (
	"context"
	"slices"
	"strings"

	"github.com/aws/smithy-go/middleware"
)

// allowed is every operation cwdi may send, by SDK service ID and
// operation name. All are reads. It is the single source of truth for
// ADR 0009: adding to it needs a reason in the PR.
var allowed = map[string]map[string]bool{
	"RDS": {"DescribeDBInstances": true},
	"PI": {
		"GetResourceMetrics":     true,
		"DescribeDimensionKeys":  true,
		"GetDimensionKeyDetails": true,
	},
}

// allowedOperations lists the allow-list as sorted "SERVICE Operation"
// strings, for tests and docs.
func allowedOperations() []string {
	var ops []string
	for svc, set := range allowed {
		for op := range set {
			ops = append(ops, svc+" "+op)
		}
	}
	slices.Sort(ops)
	return ops
}

// allowListID names the middleware in the SDK's stack.
const allowListID = "cwdiReadOnlyAllowList"

// addAllowList puts the allow-list first in the Initialize step, so a
// refused operation is stopped before it is validated, serialised or
// signed. The SDK sets the service ID and operation name in the context
// before the stack runs.
func addAllowList(stack *middleware.Stack) error {
	return stack.Initialize.Add(middleware.InitializeMiddlewareFunc(allowListID, checkAllowed), middleware.Before)
}

func checkAllowed(ctx context.Context, in middleware.InitializeInput, next middleware.InitializeHandler) (middleware.InitializeOutput, middleware.Metadata, error) {
	svc, op := middleware.GetServiceID(ctx), middleware.GetOperationName(ctx)
	if !allowed[svc][op] {
		action := strings.ToLower(svc) + ":" + op
		return middleware.InitializeOutput{}, middleware.Metadata{}, &Error{Kind: KindRefused, Op: action, Action: action}
	}
	return next.HandleInitialize(ctx, in)
}
