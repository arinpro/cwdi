//go:build integration

package integration

import (
	"bytes"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/arinpro/cwdi/internal/apitest"
)

// TestBinaryMatchesContract checks the shipped binary, not only the handler
// chain the contract test builds: each documented operation's 405, its 413
// on the app port, and the 200 of each simple GET must validate against
// api/openapi.yaml.
func TestBinaryMatchesContract(t *testing.T) {
	spec, err := apitest.Load("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p := start(t, "APP_MAX_BODY_BYTES=16")
	for _, op := range spec.Operations() {
		base := p.app
		if op.Path == "/metrics" {
			base = p.metrics
		}
		type probe struct {
			method string
			body   string
			want   int
		}
		// 405 and 413 hold for any route. A 200 needs a real request, so
		// only bodiless GETs without path parameters are probed here; the
		// contract test's scenarios cover the rest.
		var cases []probe
		if op.Method == http.MethodGet && !strings.Contains(op.Path, "{") {
			cases = append(cases, probe{op.Method, "", http.StatusOK})
		}
		if m := spec.WrongMethod(op.Path); m != "" {
			cases = append(cases, probe{m, "", http.StatusMethodNotAllowed})
		}
		if base == p.app {
			cases = append(cases, probe{op.Method, strings.Repeat("x", 17), http.StatusRequestEntityTooLarge})
		}
		for _, c := range cases {
			t.Run(op.Route()+" "+http.StatusText(c.want), func(t *testing.T) {
				var body io.Reader
				if c.body != "" {
					body = strings.NewReader(c.body)
				}
				resp, err := do(t, c.method, base+op.Path, nil, body)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				b, err := io.ReadAll(resp.Body)
				if err != nil {
					t.Fatal(err)
				}
				if resp.StatusCode != c.want {
					t.Fatalf("status = %d, want %d; body %s", resp.StatusCode, c.want, b)
				}
				if err := spec.Check(t.Context(), op.Route(), resp, b); err != nil {
					t.Errorf("response does not match openapi.yaml: %v\nbody: %s", err, b)
				}
			})
		}
	}
}

func TestRequestID(t *testing.T) {
	p := start(t)
	tests := []struct {
		name   string
		sent   string
		echoed bool // false: a new ID replaces it
	}{
		{"valid ID is echoed", "it-123", true},
		{"missing ID is generated", "", false},
		{"ID with a space is replaced", "a b", false},
		{"overlong ID is replaced", strings.Repeat("x", 129), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := http.Header{}
			if tc.sent != "" {
				h.Set("X-Request-ID", tc.sent)
			}
			_, got, _ := mustGet(t, p.app+"/version", h)
			id := got.Get("X-Request-ID")
			switch {
			case tc.echoed && id != tc.sent:
				t.Errorf("X-Request-ID = %q, want %q echoed", id, tc.sent)
			case !tc.echoed && (id == "" || id == tc.sent):
				t.Errorf("X-Request-ID = %q, want a generated ID", id)
			}
			if !eventually(2*time.Second, func() bool { return strings.Contains(p.log.String(), `"request_id":"`+id+`"`) }) {
				t.Errorf("request ID %q not in the access log", id)
			}
		})
	}
}

func TestMetricsOnlyOnMetricsPort(t *testing.T) {
	p := start(t)
	mustGet(t, p.app+"/version", nil)
	if status, _, _ := mustGet(t, p.app+"/metrics", nil); status != http.StatusNotFound {
		t.Errorf("GET /metrics on the app port = %d, want 404", status)
	}
	status, _, body := mustGet(t, p.metrics+"/metrics", nil)
	if status != http.StatusOK || !contains(body, "http_server_request_duration_seconds_count{", `http_route="/version"`) {
		t.Errorf("metrics port: status %d, no request metrics for /version:\n%.500s", status, body)
	}
}

// TestTracesReachCollector sends a request with a traceparent to the binary
// with tracing on, and checks an OTLP/HTTP receiver gets a span in the same
// trace: the template's one external dependency, on its real wire format.
func TestTracesReachCollector(t *testing.T) {
	const traceID = "4bf92f3577b34da6a3ce929d0e0e4736"
	var mu sync.Mutex
	var bodies [][]byte
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/v1/traces" && r.Header.Get("Content-Type") == "application/x-protobuf" {
			mu.Lock()
			bodies = append(bodies, b)
			mu.Unlock()
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer collector.Close()

	p := start(t, "OTEL_EXPORTER_OTLP_ENDPOINT="+collector.URL)
	h := http.Header{}
	h.Set("traceparent", "00-"+traceID+"-00f067aa0ba902b7-01")
	if status, _, _ := mustGet(t, p.app+"/version", h); status != http.StatusOK {
		t.Fatalf("GET /version = %d", status)
	}
	// Shutting down flushes buffered spans.
	p.signal(t, syscall.SIGTERM)
	if code := p.wait(t, 10*time.Second); code != 0 {
		t.Fatalf("exit code %d\n%s", code, p.log)
	}
	want, _ := hex.DecodeString(traceID)
	mu.Lock()
	defer mu.Unlock()
	for _, b := range bodies {
		if bytes.Contains(b, want) {
			return
		}
	}
	t.Errorf("no exported span in trace %s (%d export requests)\n%s", traceID, len(bodies), p.log)
}

// TestDrainKeepsServing checks ADR 0004 under steady traffic: after
// SIGTERM, /readyz turns 503 at once, every request during the drain still
// succeeds, and the process then exits 0.
func TestDrainKeepsServing(t *testing.T) {
	p := start(t, "APP_SHUTDOWN_DRAIN=1s")
	stop := make(chan struct{})
	var failures []string
	var sent int
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			sent++
			resp, err := get(t, p.app+"/version", nil)
			if err != nil {
				failures = append(failures, err.Error())
				continue
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				failures = append(failures, resp.Status)
			}
		}
	}()

	time.Sleep(100 * time.Millisecond)
	sigAt := time.Now()
	p.signal(t, syscall.SIGTERM)
	notReady := eventually(500*time.Millisecond, func() bool {
		status, _, _ := mustGet(t, p.app+"/readyz", nil)
		return status == http.StatusServiceUnavailable
	})
	time.Sleep(time.Until(sigAt.Add(700 * time.Millisecond))) // still inside the 1s drain
	close(stop)
	<-done

	if !notReady {
		t.Error("/readyz did not turn 503 within 500ms of SIGTERM")
	}
	if len(failures) > 0 {
		t.Errorf("%d of %d requests failed during the drain, first: %s", len(failures), sent, failures[0])
	}
	if code := p.wait(t, 5*time.Second); code != 0 {
		t.Errorf("exit code %d after SIGTERM, want 0\n%s", code, p.log)
	}
}

func TestSecondSignalExitsAtOnce(t *testing.T) {
	p := start(t, "APP_SHUTDOWN_DRAIN=30s")
	p.signal(t, syscall.SIGTERM)
	if !eventually(time.Second, func() bool {
		status, _, _ := mustGet(t, p.app+"/readyz", nil)
		return status == http.StatusServiceUnavailable
	}) {
		t.Fatal("never started draining")
	}
	p.signal(t, syscall.SIGTERM)
	if code := p.wait(t, 2*time.Second); code != 1 {
		t.Errorf("exit code %d after a second SIGTERM, want 1", code)
	}
}

// TestBadConfigFailsAtStartup: misconfiguration stops the process with an
// error naming the setting, instead of starting half-working.
func TestBadConfigFailsAtStartup(t *testing.T) {
	tests := []struct{ name, env, want string }{
		{"bad duration", "APP_SHUTDOWN_DRAIN=soon", "APP_SHUTDOWN_DRAIN"},
		{"unsupported OTLP protocol", "OTEL_EXPORTER_OTLP_PROTOCOL=grpc", "OTEL_EXPORTER_OTLP_PROTOCOL"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := startNoWait(t, tc.env, "OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:1")
			if code := p.wait(t, 5*time.Second); code == 0 {
				t.Fatal("exit code 0, want non-zero")
			}
			if !strings.Contains(p.log.String(), tc.want) {
				t.Errorf("startup error does not name %s:\n%s", tc.want, p.log)
			}
		})
	}
}
