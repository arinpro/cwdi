package telemetry

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// newTestTelemetry returns telemetry with tracing off and a discarded log.
func newTestTelemetry(t *testing.T, o Options) *Telemetry {
	t.Helper()
	if o.Logger == nil {
		o.Logger = slog.New(slog.NewJSONHandler(io.Discard, nil))
	}
	if o.ServiceName == "" {
		o.ServiceName = "test-service"
	}
	tel, err := New(context.Background(), o)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	return tel
}

type copiedKey struct{}

// copyRequest mimics server middleware that passes a copy of the request
// down (as requestID does with r.WithContext), so the mux's Pattern is set
// on a request the outer instrumentation never sees.
func copyRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), copiedKey{}, "copied")))
	})
}

// instrumented returns the handler chain the server builds, around a mux
// with /items/{id} and a failing /boom route.
func instrumented(tel *Telemetry) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /items/{id}", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") })
	mux.HandleFunc("GET /boom", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	return tel.Middleware(copyRequest(tel.RouteMiddleware(mux)))
}

func get(h http.Handler, target string, mutate ...func(*http.Request)) int {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for _, m := range mutate {
		m(req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func scrape(t *testing.T, tel *Telemetry) string {
	t.Helper()
	rec := httptest.NewRecorder()
	tel.MetricsHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /metrics = %d, want 200", rec.Code)
	}
	return rec.Body.String()
}

// countLines returns the request-count series lines in a scrape.
func countLines(scrape string) []string {
	var lines []string
	for _, l := range strings.Split(scrape, "\n") {
		if strings.HasPrefix(l, "http_server_request_duration_seconds_count{") {
			lines = append(lines, l)
		}
	}
	return lines
}

func TestMetricsPerRoutePattern(t *testing.T) {
	tel := newTestTelemetry(t, Options{})
	h := instrumented(tel)

	get(h, "/items/1")
	get(h, "/items/2")

	lines := countLines(scrape(t, tel))
	if len(lines) != 1 {
		t.Fatalf("got %d request-count series, want 1 for one route:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	if !strings.Contains(lines[0], `http_route="/items/{id}"`) || !strings.HasSuffix(lines[0], " 2") {
		t.Errorf("series = %s, want http_route=\"/items/{id}\" with count 2", lines[0])
	}
}

func TestUnmatchedRouteLabel(t *testing.T) {
	tel := newTestTelemetry(t, Options{})
	h := instrumented(tel)

	if code := get(h, "/secret-path-123"); code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", code)
	}

	out := scrape(t, tel)
	if strings.Contains(out, "secret-path-123") {
		t.Errorf("raw path leaked into metrics:\n%s", out)
	}
	if !regexp.MustCompile(`http_server_request_duration_seconds_count\{[^}]*http_route="unmatched"`).MatchString(out) {
		t.Errorf("no series labelled http_route=\"unmatched\":\n%s", strings.Join(countLines(out), "\n"))
	}
}

func TestHostHeaderDoesNotAddSeries(t *testing.T) {
	tel := newTestTelemetry(t, Options{})
	h := instrumented(tel)

	for i := range 20 {
		get(h, "/items/1", func(r *http.Request) { r.Host = fmt.Sprintf("attacker-%d.example", i) })
	}

	out := scrape(t, tel)
	if lines := countLines(out); len(lines) != 1 {
		t.Errorf("got %d series from 20 Host headers, want 1:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	if strings.Contains(out, "attacker-") {
		t.Errorf("Host header leaked into metrics")
	}
}

func TestHistogramHasSLOBucket(t *testing.T) {
	tel := newTestTelemetry(t, Options{})
	get(instrumented(tel), "/items/1")

	// [^\n]* rather than [^}]*: the route label value "/items/{id}" contains braces.
	if out := scrape(t, tel); !regexp.MustCompile(`http_server_request_duration_seconds_bucket\{[^\n]*le="0\.3"`).MatchString(out) {
		t.Errorf("no le=\"0.3\" bucket for the 300 ms SLO")
	}
}

func TestErrorsCountedByStatus(t *testing.T) {
	tel := newTestTelemetry(t, Options{})
	get(instrumented(tel), "/boom")

	re := regexp.MustCompile(`http_server_request_duration_seconds_count\{[^}]*http_response_status_code="500"[^}]*http_route="/boom"[^}]*\} 1`)
	if out := scrape(t, tel); !re.MatchString(out) {
		t.Errorf("no count of 1 for the 500 on /boom:\n%s", strings.Join(countLines(out), "\n"))
	}
}

func TestRuntimeMetricsExposed(t *testing.T) {
	tel := newTestTelemetry(t, Options{})
	out := scrape(t, tel)
	for _, name := range []string{"go_goroutines", "go_gc_duration_seconds", "process_resident_memory_bytes"} {
		if !strings.Contains(out, name) {
			t.Errorf("runtime metric %s missing", name)
		}
	}
}

var labelName = regexp.MustCompile(`([a-z_]+)="`)

// labelNames returns the sorted label names of a series line.
func labelNames(line string) []string {
	matches := labelName.FindAllStringSubmatch(line[:strings.LastIndex(line, "}")], -1)
	names := make([]string, 0, len(matches))
	for _, m := range matches {
		names = append(names, m[1])
	}
	slices.Sort(names)
	return names
}

// The label set is public contract (COMPATIBILITY.md), and SLO and alert
// queries depend on it, so an exporter upgrade that changes it must fail.
func TestRequestMetricLabelSet(t *testing.T) {
	tel := newTestTelemetry(t, Options{})
	h := instrumented(tel)
	get(h, "/items/1")
	get(h, "/boom")

	out := scrape(t, tel)
	if strings.Contains(out, "otel_scope_") {
		t.Errorf("scrape has otel_scope_* labels")
	}
	want := map[string][]string{
		"200": {"http_request_method", "http_response_status_code", "http_route", "service_name"},
		// otelhttp sets error.type on client metrics only; server errors are
		// told apart by status code. If an upgrade adds it, this fails, and
		// adding a label becomes a deliberate change.
		"500": {"http_request_method", "http_response_status_code", "http_route", "service_name"},
	}
	lines := countLines(out)
	if len(lines) != len(want) {
		t.Fatalf("got %d series, want %d:\n%s", len(lines), len(want), strings.Join(lines, "\n"))
	}
	for _, l := range lines {
		code := regexp.MustCompile(`http_response_status_code="(\d+)"`).FindStringSubmatch(l)[1]
		if got := labelNames(l); !slices.Equal(got, want[code]) {
			t.Errorf("status %s labels = %v, want %v", code, got, want[code])
		}
	}
}

// Requests answered before routing (the server's 413 for an oversized body)
// never reach RouteMiddleware; they must still get a route label.
func TestEarlyResponseLabelledUnmatched(t *testing.T) {
	tel := newTestTelemetry(t, Options{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /items/{id}", func(http.ResponseWriter, *http.Request) {})
	reject := func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		})
	}
	h := tel.Middleware(copyRequest(reject(tel.RouteMiddleware(mux))))

	get(h, "/items/1")

	re := regexp.MustCompile(`http_server_request_duration_seconds_count\{[^\n]*http_response_status_code="413"[^\n]*http_route="unmatched"`)
	if out := scrape(t, tel); !re.MatchString(out) {
		t.Errorf("413 answered before routing has no http_route=\"unmatched\":\n%s", strings.Join(countLines(out), "\n"))
	}
}

// The server's recoverer sits outside RouteMiddleware: a panic in a routed
// handler must still be counted under its route, not as unmatched.
func TestPanicKeepsRouteLabel(t *testing.T) {
	tel := newTestTelemetry(t, Options{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /panic", func(http.ResponseWriter, *http.Request) { panic("boom") })
	recoverer := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if recover() != nil {
					w.WriteHeader(http.StatusInternalServerError)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
	get(tel.Middleware(copyRequest(recoverer(tel.RouteMiddleware(mux)))), "/panic")

	re := regexp.MustCompile(`http_server_request_duration_seconds_count\{[^\n]*http_response_status_code="500"[^\n]*http_route="/panic"`)
	if out := scrape(t, tel); !re.MatchString(out) {
		t.Errorf("panic on /panic not counted under its route:\n%s", strings.Join(countLines(out), "\n"))
	}
}

// The SLO rules select this service's series by service_name, since the
// metric name is shared by every OTel-instrumented service.
func TestRequestMetricsCarryServiceName(t *testing.T) {
	t.Setenv("OTEL_SERVICE_NAME", "")
	tel := newTestTelemetry(t, Options{ServiceName: "orders"})
	get(instrumented(tel), "/items/1")

	lines := countLines(scrape(t, tel))
	if len(lines) != 1 || !strings.Contains(lines[0], `service_name="orders"`) {
		t.Errorf("series = %v, want service_name=\"orders\"", lines)
	}
}
