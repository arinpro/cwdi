package aws

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/pi"
	pitypes "github.com/aws/aws-sdk-go-v2/service/pi/types"
	"github.com/aws/aws-sdk-go-v2/service/rds"
)

// listCall and loadCall make one real call through the session's
// classifying wrapper, so errors arrive exactly as callers will see them.
func listCall(ctx context.Context, s *Session) error {
	return s.do(ctx, "rds:DescribeDBInstances", func(ctx context.Context) error {
		_, err := s.rds.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{})
		return err
	})
}

func loadCall(ctx context.Context, s *Session) error {
	return s.do(ctx, "pi:GetResourceMetrics", func(ctx context.Context) error {
		_, err := s.pi.GetResourceMetrics(ctx, &pi.GetResourceMetricsInput{
			ServiceType: pitypes.ServiceTypeRds, Identifier: awssdk.String("db-X"),
			StartTime: awssdk.Time(fixedNow.Add(-time.Hour)), EndTime: awssdk.Time(fixedNow),
			MetricQueries: []pitypes.MetricQuery{{Metric: awssdk.String("db.load.avg")}},
		})
		return err
	})
}

func TestDenialNamesTheMissingAction(t *testing.T) {
	tests := []struct {
		name       string
		call       func(context.Context, *Session) error
		respond    func(t *testing.T) *http.Response
		wantAction string
		wantCode   string
	}{
		{
			name: "RDS AccessDenied names its action",
			call: listCall,
			respond: func(t *testing.T) *http.Response {
				return rdsReply(http.StatusForbidden, readFixture(t, "rds/error-access-denied.xml"))
			},
			wantAction: "rds:DescribeDBInstances", wantCode: "AccessDenied",
		},
		{
			name: "RDS AccessDeniedException without an action falls back to the listing action",
			call: listCall,
			respond: func(t *testing.T) *http.Response {
				return rdsReply(http.StatusForbidden, readFixture(t, "rds/error-access-denied-exception.xml"))
			},
			wantAction: "rds:DescribeDBInstances", wantCode: "AccessDeniedException",
		},
		{
			name: "PI NotAuthorizedException names its action",
			call: loadCall,
			respond: func(t *testing.T) *http.Response {
				return piError(t, http.StatusBadRequest, "NotAuthorizedException",
					"User: arn:aws:iam::123456789012:user/reader is not authorized to perform: pi:GetResourceMetrics on resource: arn:aws:pi:us-east-1:123456789012:metrics/rds/db-X")
			},
			wantAction: "pi:GetResourceMetrics", wantCode: "NotAuthorizedException",
		},
		{
			// Load works without kms:Decrypt in fact (#37); this is the
			// parse of a NotAuthorizedException naming another action.
			name: "a NotAuthorizedException naming another action keeps that action",
			call: loadCall,
			respond: func(t *testing.T) *http.Response {
				return piError(t, http.StatusBadRequest, "NotAuthorizedException",
					"User: arn:aws:iam::123456789012:user/reader is not authorized to perform: kms:Decrypt on resource: arn:aws:kms:us-east-1:123456789012:key/1234")
			},
			wantAction: "kms:Decrypt", wantCode: "NotAuthorizedException",
		},
		{
			name: "a PI denial without an action keeps the raw code",
			call: loadCall,
			respond: func(t *testing.T) *http.Response {
				return piError(t, http.StatusBadRequest, "NotAuthorizedException", "Not authorized")
			},
			wantAction: "", wantCode: "NotAuthorizedException",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response { return tc.respond(t) }}
			err := tc.call(context.Background(), newTestSession(t, rt))
			e, ok := errors.AsType[*Error](err)
			if !ok || e.Kind != KindDenied {
				t.Fatalf("error = %v, want a KindDenied *Error", err)
			}
			if e.Action != tc.wantAction || e.Code != tc.wantCode {
				t.Errorf("Action, Code = %q, %q, want %q, %q", e.Action, e.Code, tc.wantAction, tc.wantCode)
			}
			if want := tc.wantAction; want == "" {
				want = tc.wantCode
				if !strings.Contains(err.Error(), want) {
					t.Errorf("message %q does not name %q", err.Error(), want)
				}
			} else if !strings.Contains(err.Error(), want) {
				t.Errorf("message %q does not name %q", err.Error(), want)
			}
		})
	}
}

func TestThrottlingRetriesThreeTimesThenReportsThrottled(t *testing.T) {
	tests := []struct {
		name    string
		op      string
		call    func(context.Context, *Session) error
		respond func(t *testing.T) *http.Response
	}{
		{"RDS Throttling", "DescribeDBInstances", listCall, func(t *testing.T) *http.Response {
			return rdsReply(http.StatusBadRequest, readFixture(t, "rds/error-throttling.xml"))
		}},
		{"PI ThrottlingException", "GetResourceMetrics", loadCall, func(t *testing.T) *http.Response {
			return piError(t, http.StatusBadRequest, "ThrottlingException", "Rate exceeded")
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response { return tc.respond(t) }}
			err := tc.call(context.Background(), newTestSession(t, rt))
			if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindThrottled {
				t.Fatalf("error = %v, want a KindThrottled *Error", err)
			}
			if n := rt.count(tc.op); n != maxAttempts {
				t.Errorf("%d attempts reached the wire, want %d", n, maxAttempts)
			}
		})
	}
}

func TestNotFoundIsItsOwnKind(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return rdsReply(http.StatusNotFound, readFixture(t, "rds/error-not-found.xml"))
	}}
	err := listCall(context.Background(), newTestSession(t, rt))
	if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindNotFound || e.Code != "DBInstanceNotFound" {
		t.Fatalf("error = %v, want a KindNotFound *Error with code DBInstanceNotFound", err)
	}
}

func TestNotImplementedIsAnOrdinaryError(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piError(t, http.StatusNotImplemented, "NotImplemented", "operation GetResourceMetrics with MetricQuery.GroupBy is not implemented")
	}}
	err := loadCall(context.Background(), newTestSession(t, rt))
	e, ok := errors.AsType[*Error](err)
	if !ok || e.Kind != KindOther || e.Code != "NotImplemented" {
		t.Fatalf("error = %v, want a KindOther *Error with code NotImplemented", err)
	}
	if n := rt.count("GetResourceMetrics"); n != 1 {
		t.Errorf("%d attempts, want 1: a 501 is not retried", n)
	}
}

func TestCallTimesOutAfterTheSessionTimeout(t *testing.T) {
	block := &fixtureTransport{respond: func(_ string, req *http.Request) *http.Response {
		<-req.Context().Done()
		return reply(http.StatusServiceUnavailable, "text/plain", nil)
	}}
	s := newTestSession(t, block)
	if s.timeout != 15*time.Second {
		t.Errorf("default timeout = %v, want 15s (spec F2)", s.timeout)
	}
	s.timeout = 50 * time.Millisecond
	err := loadCall(context.Background(), s)
	if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindTimeout {
		t.Fatalf("error = %v, want a KindTimeout *Error", err)
	}
}

func TestCancellationIsNotATimeout(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := loadCall(ctx, newTestSession(t, &fixtureTransport{}))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want one wrapping context.Canceled", err)
	}
	if e, ok := errors.AsType[*Error](err); ok && e.Kind == KindTimeout {
		t.Errorf("a cancelled call was reported as a timeout")
	}
}

var actionShape = regexp.MustCompile(`^[a-z0-9-]+:[A-Za-z0-9]+$`)

func TestDeniedActionParsing(t *testing.T) {
	tests := map[string]string{
		"User: x is not authorized to perform: rds:DescribeDBInstances on resource: y": "rds:DescribeDBInstances",
		"is not authorized to perform: kms:Decrypt":                                    "kms:Decrypt",
		"Not authorized":                        "",
		"not authorized to perform: ":           "",
		"not authorized to perform: <script>:x": "",
	}
	for msg, want := range tests {
		if got := deniedAction(msg); got != want {
			t.Errorf("deniedAction(%q) = %q, want %q", msg, got, want)
		}
	}
}

func FuzzDeniedAction(f *testing.F) {
	f.Add("User: x is not authorized to perform: rds:DescribeDBInstances on resource: y")
	f.Add("not authorized to perform: kms:Decrypt")
	f.Add("not authorized to perform: \x1b]52;c;AAAA\x07")
	f.Fuzz(func(t *testing.T, msg string) {
		if got := deniedAction(msg); got != "" && !actionShape.MatchString(got) {
			t.Fatalf("deniedAction(%q) = %q, not a service:Action", msg, got)
		}
	})
}

func TestRetriesStayCappedWhenTheUserAsksForMore(t *testing.T) {
	// AWS_MAX_ATTEMPTS or a profile's max_attempts end up here; cwdi's cap
	// must win so a throttled API isn't hammered (F1).
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piError(t, http.StatusBadRequest, "ThrottlingException", "Rate exceeded")
	}}
	cfg := newTestConfig(rt)
	cfg.RetryMaxAttempts = 10
	s := newSession(cfg, "")
	if err := loadCall(context.Background(), s); err == nil {
		t.Fatal("loadCall() succeeded, want a throttling error")
	}
	if n := rt.count("GetResourceMetrics"); n != maxAttempts {
		t.Errorf("%d attempts with max_attempts 10, want the cap of %d", n, maxAttempts)
	}
}

// The denials AWS really returned (#37) name the missing action (AC22).
// Performance Insights denies with AccessDeniedException, whose message
// the SDK loses (AWS sends "Message"; for an error its model lacks the SDK
// reads only "message"), so the call's own permission is the one denied
// (the fixtures go to the SDK as captured, keys and all); and a
// customer-managed key without kms:Decrypt isn't a denial at all but an
// InvalidArgumentException asking for that permission, answered by top SQL
// and statement text, while load still works.
func TestRealDenialsNameTheAction(t *testing.T) {
	topCall := func(ctx context.Context, s *Session) error {
		_, err := s.Insights().Top(ctx, TopQuery{ResourceID: "db-X", Engine: "postgres", Start: fixedNow.Add(-time.Hour), End: fixedNow, Period: time.Minute})
		return err
	}
	textCall := func(ctx context.Context, s *Session) error {
		_, err := s.Insights().SQLText(ctx, SQLTextQuery{ResourceID: "db-X", SQLID: "ABC"})
		return err
	}
	clustersCall := func(ctx context.Context, s *Session) error {
		_, err := s.Instances().ClusterRoles(ctx, "")
		return err
	}
	metricsCall := func(ctx context.Context, s *Session) error {
		_, err := s.CloudWatch().Metrics(ctx, MetricsQuery{InstanceID: "db1", Start: fixedNow.Add(-time.Hour), End: fixedNow, Now: fixedNow, Metrics: []CWMetric{{"FreeableMemory", "Average"}}})
		return err
	}
	eventsCall := func(ctx context.Context, s *Session) error {
		_, err := s.Events().Events(ctx, EventsQuery{InstanceID: "db1", Start: fixedNow.Add(-time.Hour), End: fixedNow, Now: fixedNow})
		return err
	}
	tests := []struct {
		name       string
		call       func(context.Context, *Session) error
		respond    func(t *testing.T) *http.Response
		wantAction string
	}{
		{"RDS DescribeDBClusters", clustersCall, func(t *testing.T) *http.Response {
			return rdsReply(http.StatusForbidden, readFixture(t, "rds/error-access-denied-clusters.xml"))
		}, "rds:DescribeDBClusters"},
		{"PI GetResourceMetrics", loadCall, func(t *testing.T) *http.Response {
			return piReply(t, http.StatusForbidden, readFixture(t, "pi/error-access-denied.json"))
		}, "pi:GetResourceMetrics"},
		{"PI DescribeDimensionKeys", topCall, func(t *testing.T) *http.Response {
			return piReply(t, http.StatusForbidden, readFixture(t, "pi/error-access-denied.json"))
		}, "pi:DescribeDimensionKeys"},
		{"PI GetDimensionKeyDetails", textCall, func(t *testing.T) *http.Response {
			return piReply(t, http.StatusForbidden, readFixture(t, "pi/error-access-denied.json"))
		}, "pi:GetDimensionKeyDetails"},
		{"CloudWatch GetMetricData", metricsCall, cwDeniedReply, "cloudwatch:GetMetricData"},
		{"RDS DescribeEvents", eventsCall, func(t *testing.T) *http.Response {
			return rdsReply(http.StatusForbidden, readFixture(t, "rds/error-access-denied-events.xml"))
		}, "rds:DescribeEvents"},
		{"RDS DescribeEvents, a message naming nothing", eventsCall, func(*testing.T) *http.Response {
			return rdsReply(http.StatusForbidden, []byte(`<ErrorResponse><Error><Type>Sender</Type><Code>AccessDenied</Code><Message>Access Denied</Message></Error></ErrorResponse>`))
		}, "rds:DescribeEvents"},
		{"a key's kms:Decrypt on top SQL", topCall, func(t *testing.T) *http.Response {
			return piReply(t, http.StatusBadRequest, readFixture(t, "pi/error-kms-decrypt.json"))
		}, "kms:Decrypt"},
		{"a key's kms:Decrypt on statement text", textCall, func(t *testing.T) *http.Response {
			return piReply(t, http.StatusBadRequest, readFixture(t, "pi/error-kms-decrypt.json"))
		}, "kms:Decrypt"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response { return tc.respond(t) }}
			err := tc.call(context.Background(), newTestSession(t, rt))
			e, ok := errors.AsType[*Error](err)
			if !ok || e.Kind != KindDenied || e.Action != tc.wantAction {
				t.Fatalf("error = %#v, want KindDenied naming %s", err, tc.wantAction)
			}
			if !strings.Contains(err.Error(), tc.wantAction) {
				t.Errorf("message %q does not name %s", err.Error(), tc.wantAction)
			}
		})
	}
}

// Only the key's message makes an InvalidArgumentException a denial; a
// bad argument stays an error of its own.
func TestInvalidArgumentIsNotADenial(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return piError(t, http.StatusBadRequest, "InvalidArgumentException", "This Key ID is not valid.")
	}}
	err := loadCall(context.Background(), newTestSession(t, rt))
	if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindOther || e.Code != "InvalidArgumentException" {
		t.Fatalf("error = %#v, want KindOther with code InvalidArgumentException", err)
	}
}
