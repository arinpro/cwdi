package aws

import (
	"context"
	"strings"

	"github.com/aws/smithy-go/middleware"
)

// allowed is every operation cwdi may send, by SDK service ID and
// operation name. All are reads. It is the single source of truth for
// ADR 0009: adding to it needs a reason in the PR.
var allowed = map[string]map[string]bool{
	"RDS": {
		"DescribeDBInstances": true, "DescribeDBClusters": true,
		// Telemetry's Events tab (R3 spec T10); optional in the IAM
		// policy, as a denial says so in that tab alone.
		"DescribeEvents": true,
	},
	// Telemetry's CloudWatch series (R3 spec T13); optional in the IAM
	// policy, as a denial says so in those series alone.
	"CloudWatch": {"GetMetricData": true},
	"PI": {
		"GetResourceMetrics":     true,
		"DescribeDimensionKeys":  true,
		"GetDimensionKeyDetails": true,
		// Which slices and tabs an instance has (ADR 0017); optional in
		// the IAM policy, as a denial falls back to the engine table.
		"ListAvailableResourceDimensions": true,
		// Which counters an instance has, for the volumes Telemetry's
		// per-volume widgets draw (R3 spec T9); optional, as a denial
		// leaves only those two widgets empty.
		"ListAvailableResourceMetrics": true,
	},
	// The vCPU line's last source when the instance and its load don't
	// give the count (ADR 0010).
	"EC2": {"DescribeInstanceTypes": true},
}

// extraPermissions are what AWS checks on cwdi's behalf without cwdi
// calling them, so the documented IAM policy needs them too (ADR 0009):
// kms:Decrypt when a customer-managed key encrypts Performance Insights
// data.
var extraPermissions = []string{"kms:Decrypt"}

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
