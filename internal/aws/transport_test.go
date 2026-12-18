package aws

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/retry"
	"github.com/aws/aws-sdk-go-v2/credentials"
)

// fixtureTransport stands in for AWS: it answers each request with
// respond and counts requests per operation, so tests see exactly what
// reached the wire after the SDK's own middleware, signing and retries.
type fixtureTransport struct {
	respond func(op string, req *http.Request) *http.Response

	mu    sync.Mutex
	calls map[string]int
	reqs  []*http.Request
}

func (f *fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	op := operationOf(req)
	f.mu.Lock()
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[op]++
	f.reqs = append(f.reqs, req)
	f.mu.Unlock()
	if f.respond == nil {
		return reply(http.StatusBadRequest, "text/plain", nil), nil
	}
	return f.respond(op, req), nil
}

// count returns how many requests for op reached the transport; "" counts
// every operation.
func (f *fixtureTransport) count(op string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	if op == "" {
		n := 0
		for _, c := range f.calls {
			n += c
		}
		return n
	}
	return f.calls[op]
}

// operationOf names the operation a request carries: the RPCv2 path for
// Performance Insights, the Action form field for RDS (awsquery).
func operationOf(req *http.Request) string {
	if i := strings.LastIndex(req.URL.Path, "/operation/"); i >= 0 {
		return req.URL.Path[i+len("/operation/"):]
	}
	if req.Body == nil {
		return ""
	}
	body, _ := io.ReadAll(req.Body) // a test double: a read error just means no action
	req.Body = io.NopCloser(bytes.NewReader(body))
	form, _ := url.ParseQuery(string(body)) // as above
	return form.Get("Action")
}

func reply(status int, contentType string, body []byte) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{contentType}},
		Body:       io.NopCloser(bytes.NewReader(body)),
	}
}

// fixedNow is the clock every test session uses.
var fixedNow = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

// newTestSession builds a session whose clients talk to rt, with static
// credentials and a fixed clock.
func newTestSession(t *testing.T, rt http.RoundTripper) *Session {
	t.Helper()
	cfg := awssdk.Config{
		Region:      "us-east-1",
		Credentials: credentials.NewStaticCredentialsProvider("AKIDTEST", "SECRETTEST", ""),
		HTTPClient:  &http.Client{Transport: rt},
		// The SDK's standard retryer with no backoff: the same attempts and
		// retry rules, without seconds of sleeping in tests.
		Retryer: func() awssdk.Retryer {
			return retry.NewStandard(func(o *retry.StandardOptions) {
				o.Backoff = retry.BackoffDelayerFunc(func(int, error) (time.Duration, error) { return 0, nil })
			})
		},
	}
	return newSession(cfg, "", func() time.Time { return fixedNow })
}
