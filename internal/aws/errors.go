package aws

import "fmt"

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
)

// Error is the error every AWS call returns. Its message never contains
// SQL text (spec AC20): it carries only the operation, an action and an
// AWS error code.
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
	default:
		if e.err != nil {
			return fmt.Sprintf("%s: %v", e.Op, e.err)
		}
		return fmt.Sprintf("%s: %s", e.Op, e.Code)
	}
}

// Unwrap returns the underlying SDK error.
func (e *Error) Unwrap() error { return e.err }
