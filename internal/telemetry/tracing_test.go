package telemetry

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

const (
	incomingTrace  = "4bf92f3577b34da6a3ce929d0e0e4736"
	incomingParent = "00f067aa0ba902b7"
	traceparent    = "00-" + incomingTrace + "-" + incomingParent + "-01"
)

func withTraceparent(r *http.Request) { r.Header.Set("traceparent", traceparent) }

func TestIncomingTraceparentContinued(t *testing.T) {
	spans := tracetest.NewInMemoryExporter()
	tel := newTestTelemetry(t, Options{TracingEnabled: true, spanExporter: spans})

	get(instrumented(tel), "/items/7", withTraceparent)

	got := spans.GetSpans()
	if len(got) != 1 {
		t.Fatalf("exported %d spans, want 1", len(got))
	}
	s := got[0]
	if s.SpanContext.TraceID().String() != incomingTrace {
		t.Errorf("trace ID = %s, want the incoming %s", s.SpanContext.TraceID(), incomingTrace)
	}
	if s.Parent.SpanID().String() != incomingParent {
		t.Errorf("parent span = %s, want the incoming %s", s.Parent.SpanID(), incomingParent)
	}
	if s.Name != "GET /items/{id}" {
		t.Errorf("span name = %q, want the route pattern", s.Name)
	}
}

func TestTraceAttrsCarryIDs(t *testing.T) {
	spans := tracetest.NewInMemoryExporter()
	tel := newTestTelemetry(t, Options{TracingEnabled: true, spanExporter: spans})
	var attrs []slog.Attr
	h := tel.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { attrs = TraceAttrs(r.Context()) }))

	get(h, "/", withTraceparent)

	want := []slog.Attr{
		slog.String("trace_id", incomingTrace),
		slog.String("span_id", spans.GetSpans()[0].SpanContext.SpanID().String()),
	}
	if !slices.EqualFunc(attrs, want, func(a, b slog.Attr) bool { return a.Equal(b) }) {
		t.Errorf("TraceAttrs() = %v, want %v", attrs, want)
	}
}

func TestTracingOffStillCorrelatesLogs(t *testing.T) {
	tel := newTestTelemetry(t, Options{})
	var attrs []slog.Attr
	h := tel.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { attrs = TraceAttrs(r.Context()) }))

	get(h, "/", withTraceparent)

	// Only the trace ID: with export off there is no span of our own, and the
	// span in the context is the caller's, which would mislead a log-to-span join.
	want := []slog.Attr{slog.String("trace_id", incomingTrace)}
	if !slices.EqualFunc(attrs, want, func(a, b slog.Attr) bool { return a.Equal(b) }) {
		t.Errorf("TraceAttrs() = %v, want only the caller's trace_id %v", attrs, want)
	}
}

func TestTraceAttrsEmptyWithoutTrace(t *testing.T) {
	if attrs := TraceAttrs(context.Background()); len(attrs) != 0 {
		t.Errorf("TraceAttrs(no span) = %v, want none", attrs)
	}
}

// Criterion 8 (docs/production-readiness.md): telemetry never breaks
// requests. Exports run, and fail, every few milliseconds while requests
// are measured.
func TestUnreachableCollectorDoesNotAffectRequests(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:1") // nothing listens on port 1
	t.Setenv("OTEL_BSP_SCHEDULE_DELAY", "5")                      // export every 5 ms
	t.Setenv("OTEL_EXPORTER_OTLP_TIMEOUT", "100")                 // fail fast instead of retrying
	logs := &syncBuffer{}
	tel := newTestTelemetry(t, Options{TracingEnabled: true, Logger: slog.New(slog.NewJSONHandler(logs, nil))})
	h := instrumented(tel)

	latencies := make([]time.Duration, 0, 200)
	for range 200 {
		start := time.Now()
		if code := get(h, "/items/1", withTraceparent); code != http.StatusOK {
			t.Fatalf("status = %d with an unreachable collector, want 200", code)
		}
		latencies = append(latencies, time.Since(start))
	}
	slices.Sort(latencies)
	if p99 := latencies[len(latencies)*99/100]; p99 > 25*time.Millisecond {
		t.Errorf("p99 latency = %v with an unreachable collector, want under 25ms", p99)
	}

	// Exports really failed, and New installed the rate-limited error log.
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(logs.String(), "telemetry error") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := strings.Count(logs.String(), `"msg":"telemetry error"`); n != 1 {
		t.Errorf("logged %d telemetry errors, want exactly 1 (exports must fail, logs rate-limited):\n%s", n, logs.String())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_ = tel.Shutdown(ctx) // may report the failed flush; it must not hang
	if took := time.Since(start); took > time.Second {
		t.Errorf("Shutdown took %v with an unreachable collector, want it bounded by ctx", took)
	}
}

func TestExporterErrorsLoggedOncePerMinute(t *testing.T) {
	var logs bytes.Buffer
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	h := newErrorLogger(slog.New(slog.NewJSONHandler(&logs, nil)), func() time.Time { return now })

	for range 5 {
		h.Handle(errors.New("export failed: connection refused"))
		now = now.Add(6 * time.Second) // 5 errors within 30s
	}
	if n := strings.Count(logs.String(), "export failed"); n != 1 {
		t.Fatalf("logged %d errors in 30s, want 1:\n%s", n, logs.String())
	}

	now = now.Add(61 * time.Second)
	h.Handle(errors.New("export failed: connection refused"))
	if n := strings.Count(logs.String(), "export failed"); n != 2 {
		t.Errorf("logged %d errors after a minute, want 2", n)
	}
	if !strings.Contains(logs.String(), `"suppressed":4`) {
		t.Errorf("second log should report the 4 suppressed errors:\n%s", logs.String())
	}
}

func TestResourceFromEnvironment(t *testing.T) {
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "deployment.environment=prod")
	t.Setenv("OTEL_SERVICE_NAME", "from-env")
	spans := tracetest.NewInMemoryExporter()
	tel := newTestTelemetry(t, Options{ServiceName: "default-name", TracingEnabled: true, spanExporter: spans})

	get(instrumented(tel), "/items/1")

	res := spans.GetSpans()[0].Resource
	got := map[string]string{}
	for _, kv := range res.Attributes() {
		got[string(kv.Key)] = kv.Value.AsString()
	}
	if got["deployment.environment"] != "prod" || got["service.name"] != "from-env" {
		t.Errorf("resource = %v, want OTEL_RESOURCE_ATTRIBUTES and OTEL_SERVICE_NAME applied", got)
	}
}

func TestServiceNameDefault(t *testing.T) {
	t.Setenv("OTEL_SERVICE_NAME", "")
	spans := tracetest.NewInMemoryExporter()
	tel := newTestTelemetry(t, Options{ServiceName: "default-name", TracingEnabled: true, spanExporter: spans})

	get(instrumented(tel), "/items/1")

	if name, _ := spans.GetSpans()[0].Resource.Set().Value("service.name"); name.AsString() != "default-name" {
		t.Errorf("service.name = %q, want the default", name.AsString())
	}
}

func TestNilLoggerDoesNotPanicOnExporterError(t *testing.T) {
	tel, err := New(context.Background(), Options{ServiceName: "x"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })

	otel.Handle(errors.New("export failed")) // must not panic
}

// syncBuffer is a goroutine-safe log sink: exporters log from their own
// goroutines.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
