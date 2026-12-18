// Package telemetry owns OpenTelemetry for the service: metrics, tracing
// and log correlation. It is the only package that imports OpenTelemetry
// (ADR 0002); the rest of the service sees plain http.Handler wrappers.
package telemetry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

// sloBuckets are the request-duration histogram boundaries in seconds. They
// include 0.3 so the p99 < 300 ms SLO is measured exactly, not interpolated.
var sloBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.3, 0.5, 1, 2.5, 5, 10}

// metricAttributes is the allowlist of request-metric labels. Anything else
// otelhttp records (server.address comes from the client's Host header) could
// create unbounded series.
var metricAttributes = []attribute.Key{
	"http.request.method", "http.response.status_code", "http.route",
}

// Options configures New.
type Options struct {
	// ServiceName and ServiceVersion identify the service in telemetry.
	ServiceName    string
	ServiceVersion string
	// TracingEnabled turns on span export over OTLP/HTTP, configured by the
	// standard OTEL_EXPORTER_OTLP_* variables.
	TracingEnabled bool
	// Logger receives telemetry errors, rate-limited; nil means slog.Default().
	Logger *slog.Logger
	// Now is the clock for rate-limiting error logs; nil means time.Now.
	Now func() time.Time

	// spanExporter replaces OTLP in tests (spans export synchronously).
	spanExporter sdktrace.SpanExporter
}

// Telemetry holds the service's meter and tracer providers and the HTTP
// instrumentation built from them.
type Telemetry struct {
	middleware func(http.Handler) http.Handler
	metrics    http.Handler
	shutdown   []func(context.Context) error
}

// New sets up metrics and, when enabled, tracing. Call Shutdown on exit.
func New(ctx context.Context, o Options) (*Telemetry, error) {
	logger := o.Logger
	if logger == nil {
		logger = slog.Default()
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	// Exporters report failures only through this process-wide handler. Set
	// it first, so errors while building them are rate-limited too.
	otel.SetErrorHandler(newErrorLogger(logger, now))

	// Our defaults first, then OTEL_RESOURCE_ATTRIBUTES and OTEL_SERVICE_NAME,
	// so an operator's settings win.
	res, err := resource.New(ctx,
		resource.WithAttributes(
			attribute.String("service.name", o.ServiceName),
			attribute.String("service.version", o.ServiceVersion),
		),
		resource.WithFromEnv(),
	)
	if err != nil {
		return nil, fmt.Errorf("telemetry resource: %w", err)
	}

	reg := prometheus.NewRegistry()
	if err := reg.Register(collectors.NewGoCollector()); err != nil {
		return nil, fmt.Errorf("register go collector: %w", err)
	}
	if err := reg.Register(collectors.NewProcessCollector(collectors.ProcessCollectorOpts{})); err != nil {
		return nil, fmt.Errorf("register process collector: %w", err)
	}
	exporter, err := otelprom.New(
		otelprom.WithRegisterer(reg),
		otelprom.WithoutScopeInfo(),
		// service_name on every request series: the metric name is shared by
		// every OTel-instrumented service, so SLO rules select on this.
		otelprom.WithResourceAsConstantLabels(attribute.NewAllowKeysFilter("service.name")),
	)
	if err != nil {
		return nil, fmt.Errorf("prometheus exporter: %w", err)
	}
	meters := sdkmetric.NewMeterProvider(
		sdkmetric.WithResource(res),
		sdkmetric.WithReader(exporter),
		sdkmetric.WithView(
			sdkmetric.NewView(
				sdkmetric.Instrument{Name: "http.server.request.duration"},
				sdkmetric.Stream{
					AttributeFilter: attribute.NewAllowKeysFilter(metricAttributes...),
					Aggregation:     sdkmetric.AggregationExplicitBucketHistogram{Boundaries: sloBuckets},
				},
			),
			// Request and response sizes aren't needed for rate, errors and
			// duration; dropping them keeps the series count down.
			sdkmetric.NewView(
				sdkmetric.Instrument{Name: "http.server.re*.body.size"},
				sdkmetric.Stream{Aggregation: sdkmetric.AggregationDrop{}},
			),
		),
	)

	t := &Telemetry{
		metrics:  promhttp.HandlerFor(reg, promhttp.HandlerOpts{}),
		shutdown: []func(context.Context) error{meters.Shutdown},
	}

	// With export off, a no-op tracer still carries an incoming traceparent
	// through the context, so logs correlate with the caller's trace.
	var tracer trace.TracerProvider = noop.NewTracerProvider()
	if o.TracingEnabled {
		var batch sdktrace.TracerProviderOption
		if o.spanExporter != nil {
			batch = sdktrace.WithSyncer(o.spanExporter)
		} else {
			// Reads OTEL_EXPORTER_OTLP_* itself. Export happens on a batch
			// goroutine, so a slow or dead collector never blocks a request.
			exp, err := otlptracehttp.New(ctx)
			if err != nil {
				_ = meters.Shutdown(ctx) // nothing was exported yet; the setup error matters
				return nil, fmt.Errorf("otlp trace exporter: %w", err)
			}
			batch = sdktrace.WithBatcher(exp)
		}
		tp := sdktrace.NewTracerProvider(sdktrace.WithResource(res), batch)
		tracer = tp
		t.shutdown = append(t.shutdown, tp.Shutdown)
	}

	t.middleware = otelhttp.NewMiddleware("http.server",
		otelhttp.WithMeterProvider(meters),
		otelhttp.WithTracerProvider(tracer),
		otelhttp.WithPropagators(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{})),
		otelhttp.WithRouteTracking(),
	)
	return t, nil
}

// routeMatchedKey holds a *bool that RouteMiddleware sets when the mux
// matched a route pattern.
type routeMatchedKey struct{}

// Middleware starts a span and records request metrics. Apply it outermost,
// so it covers every other middleware. A request that never matched a route
// (a 404, or one answered before routing, such as a 413) is labelled
// http.route="unmatched", never with its raw path.
func (t *Telemetry) Middleware(next http.Handler) http.Handler {
	return t.middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		matched := new(bool)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), routeMatchedKey{}, matched)))
		if !*matched {
			if l, ok := otelhttp.LabelerFromContext(r.Context()); ok {
				l.Add(attribute.String("http.route", "unmatched"))
			}
		}
	}))
}

// RouteMiddleware records the route pattern the mux matched. Apply it
// directly around the mux, inside any middleware that copies the request.
func (t *Telemetry) RouteMiddleware(next http.Handler) http.Handler {
	return otelhttp.RouteMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Deferred, so a panicking handler (recovered further out) is still
		// counted under its route. The mux sets r.Pattern on this request.
		defer func() {
			if matched, ok := r.Context().Value(routeMatchedKey{}).(*bool); ok && r.Pattern != "" {
				*matched = true
			}
		}()
		next.ServeHTTP(w, r)
	}))
}

// MetricsHandler serves the Prometheus text exposition: request metrics plus
// Go runtime and process metrics.
func (t *Telemetry) MetricsHandler() http.Handler { return t.metrics }

// Shutdown flushes and stops the providers. Bound it with ctx.
func (t *Telemetry) Shutdown(ctx context.Context) error {
	errs := make([]error, 0, len(t.shutdown))
	for _, f := range t.shutdown {
		errs = append(errs, f(ctx))
	}
	return errors.Join(errs...)
}

// TraceAttrs returns trace_id and span_id for the span in ctx, or nothing
// outside a trace. Pass it to server.LogHandler so every log line written
// with a request's context can be joined to its trace. With tracing off the
// span in ctx is the caller's (remote), so only the trace ID is returned.
func TraceAttrs(ctx context.Context) []slog.Attr {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return nil
	}
	if sc.IsRemote() {
		return []slog.Attr{slog.String("trace_id", sc.TraceID().String())}
	}
	return []slog.Attr{
		slog.String("trace_id", sc.TraceID().String()),
		slog.String("span_id", sc.SpanID().String()),
	}
}

// errorLogInterval limits telemetry error logs: a dead collector fails every
// export, and one line a minute is enough to notice it.
const errorLogInterval = time.Minute

// errorLogger is the otel.ErrorHandler. It logs at most one error per
// interval and reports how many it suppressed in between.
type errorLogger struct {
	logger *slog.Logger
	now    func() time.Time

	mu         sync.Mutex
	last       time.Time
	suppressed int
}

func newErrorLogger(l *slog.Logger, now func() time.Time) *errorLogger {
	return &errorLogger{logger: l, now: now}
}

// Handle implements otel.ErrorHandler.
func (e *errorLogger) Handle(err error) {
	e.mu.Lock()
	t := e.now()
	if !e.last.IsZero() && t.Sub(e.last) < errorLogInterval {
		e.suppressed++
		e.mu.Unlock()
		return
	}
	suppressed := e.suppressed
	e.last, e.suppressed = t, 0
	e.mu.Unlock()
	e.logger.Error("telemetry error", "error", err.Error(), "suppressed", suppressed)
}
