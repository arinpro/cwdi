package aws

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/aws/smithy-go"
)

// Kind says what went wrong with an AWS call, so callers can react without
// inspecting SDK error types.
type Kind int

// The kinds of failure cwdi distinguishes.
const (
	// KindOther is any error not covered below; Code holds the raw AWS code.
	KindOther Kind = iota
	// KindThrottled means AWS kept throttling after the retries (spec F1).
	KindThrottled
	// KindDenied means the caller lacks a permission; Action names it when
	// AWS says which (spec AC22).
	KindDenied
	// KindNotFound means the resource doesn't exist, such as an unknown
	// instance identifier (spec F7).
	KindNotFound
	// KindTimeout means the call ran out of time (spec F2).
	KindTimeout
	// KindRefused means cwdi itself refused the call because the operation
	// isn't on its read-only allow-list (spec AC19, ADR 0009).
	KindRefused
	// KindUnsupported means the instance's engine isn't one cwdi supports
	// (spec AC3); Code holds the engine name.
	KindUnsupported
)

// Error is the error every AWS call returns. Its message never contains
// SQL text (spec AC20): it carries the operation, an action and an AWS
// error code, and for KindOther the underlying error's text too, so a
// network failure without a code can still be diagnosed. That text comes
// from AWS or the endpoint, so it is untrusted: the TUI sanitises it
// before drawing it, like all AWS text (spec AC23).
type Error struct {
	// Kind classifies the failure.
	Kind Kind
	// Op is the operation, such as "pi:GetResourceMetrics".
	Op string
	// Action is the IAM action a denial names, or the refused operation.
	Action string
	// Code is the AWS error code, when AWS returned one.
	Code string
	err  error
}

func (e *Error) Error() string {
	switch e.Kind {
	case KindRefused:
		return fmt.Sprintf("cwdi refused %s: it is not a read operation on cwdi's allow-list", e.Action)
	case KindDenied:
		if e.Action != "" {
			return fmt.Sprintf("%s: access denied: missing permission %s", e.Op, e.Action)
		}
		return fmt.Sprintf("%s: access denied (%s)", e.Op, e.Code)
	case KindThrottled:
		return fmt.Sprintf("%s: throttled by AWS", e.Op)
	case KindTimeout:
		return fmt.Sprintf("%s: timed out", e.Op)
	case KindNotFound:
		return fmt.Sprintf("%s: not found (%s)", e.Op, e.Code)
	case KindUnsupported:
		return fmt.Sprintf("%s: engine %q is not supported by cwdi", e.Op, e.Code)
	case KindOther:
		return e.otherMessage()
	default:
		return e.otherMessage()
	}
}

// otherMessage describes an error of no particular kind.
func (e *Error) otherMessage() string {
	if e.err != nil {
		return fmt.Sprintf("%s: %v", e.Op, e.err)
	}
	return fmt.Sprintf("%s: %s", e.Op, e.Code)
}

// Unwrap returns the underlying SDK error.
func (e *Error) Unwrap() error { return e.err }

// Error codes AWS uses for throttling, denials and missing instances,
// across RDS (awsquery) and Performance Insights.
var (
	throttleCodes = map[string]bool{
		"Throttling": true, "ThrottlingException": true, "TooManyRequests": true,
		"TooManyRequestsException": true, "RequestLimitExceeded": true,
	}
	deniedCodes = map[string]bool{
		"AccessDenied": true, "AccessDeniedException": true,
		"NotAuthorizedException": true, "UnauthorizedOperation": true,
	}
	notFoundCodes = map[string]bool{"DBInstanceNotFound": true, "DBInstanceNotFoundFault": true}
)

// classify turns an SDK error from op into an *Error. Errors that are
// already *Error (the allow-list's refusals) pass through unchanged.
func classify(op string, err error) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*Error](err); ok {
		return err
	}
	e := &Error{Kind: KindOther, Op: op, err: err}
	if errors.Is(err, context.DeadlineExceeded) {
		e.Kind = KindTimeout
		return e
	}
	apiErr, ok := errors.AsType[smithy.APIError](err)
	if !ok {
		return e
	}
	e.Code = apiErr.ErrorCode()
	switch {
	case throttleCodes[e.Code]:
		e.Kind = KindThrottled
	case deniedCodes[e.Code]:
		e.Kind = KindDenied
		e.Action = deniedAction(apiErr.ErrorMessage())
		if e.Action == "" && ownPermission(op, e.Code) {
			// AC22: a call that needs only its own permission names it
			// even when AWS's message doesn't reach cwdi.
			e.Action = op
		}
	case e.Code == "InvalidArgumentException" && strings.Contains(apiErr.ErrorMessage(), kmsDecrypt):
		// AC22: Performance Insights encrypted with a customer-managed key
		// answers top SQL and statement text this way without kms:Decrypt
		// (captured in #37); it's a denial, not a bad argument.
		e.Kind = KindDenied
		e.Action = kmsDecrypt
	case notFoundCodes[e.Code]:
		e.Kind = KindNotFound
	}
	return e
}

// kmsDecrypt is the permission a customer-managed key needs.
const kmsDecrypt = "kms:Decrypt"

// ownPermission says whether a denial with code of op can only be of op's
// own permission. RDS and EC2 calls need nothing else; EC2's short denial
// names no action. A Performance Insights AccessDeniedException is IAM
// refusing the call itself, and its message never reaches cwdi: AWS names
// it Message, and the SDK reads only message for an error its model lacks
// (captured in #37). A key's denial comes as InvalidArgumentException.
// CloudWatch's comes the same way, its code set to AccessDenied by the
// query-compatible header AWS adds (captured in #59).
func ownPermission(op, code string) bool {
	switch op {
	case opListInstances, opClusters, opInstanceTypes, opEvents:
		return true
	case opLoad, opTopSQL, opSQLText, opDimensions:
		return code == "AccessDeniedException"
	case opMetrics:
		return code == "AccessDenied"
	}
	return false
}

// deniedPrefix starts the action in AWS's denial messages.
const deniedPrefix = "not authorized to perform: "

// actionPattern is an IAM action: a service prefix and an operation.
var actionPattern = regexp.MustCompile(`^[a-z0-9-]+:[A-Za-z0-9]+`)

// deniedAction extracts the IAM action from a denial message such as
// "User: ... is not authorized to perform: pi:GetResourceMetrics on ...".
// It returns "" when the message names none. The result only ever has the
// shape service:Action, so a hostile message can't smuggle text through.
func deniedAction(msg string) string {
	_, rest, ok := strings.Cut(msg, deniedPrefix)
	if !ok {
		return ""
	}
	return actionPattern.FindString(rest)
}
