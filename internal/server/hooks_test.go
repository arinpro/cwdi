package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Wrap is outermost (it runs before the request ID exists); WrapMux is
// innermost (it sees the ID and the request the mux receives).
func TestWrapHooksPositions(t *testing.T) {
	var outerID, innerID = "unset", "unset"
	s, mux := New(Options{
		Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)),
		Wrap: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				outerID = RequestID(r.Context())
				next.ServeHTTP(w, r)
			})
		},
		WrapMux: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				innerID = RequestID(r.Context())
				next.ServeHTTP(w, r)
			})
		},
		NewRequestID: func() string { return "id-1" },
	})
	mux.HandleFunc("GET /x", func(http.ResponseWriter, *http.Request) {})

	s.http.Handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))

	if outerID != "" || innerID != "id-1" {
		t.Errorf("Wrap saw ID %q, WrapMux saw %q; want \"\" (outermost) and \"id-1\" (around the mux)", outerID, innerID)
	}
}

func TestLogHandlerExtraAttrsStayTopLevel(t *testing.T) {
	var logs bytes.Buffer
	trace := func(context.Context) []slog.Attr { return []slog.Attr{slog.String("trace_id", "t-1")} }
	base := slog.New(LogHandler(slog.NewJSONHandler(&logs, nil), trace))
	ctx := context.WithValue(context.Background(), requestIDKey{}, "r-1")

	base.InfoContext(ctx, "plain")
	base.WithGroup("db").InfoContext(ctx, "grouped")

	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("not JSON: %s", line)
		}
		if entry["trace_id"] != "t-1" || entry["request_id"] != "r-1" {
			t.Errorf("line %q: trace_id=%v request_id=%v, want both top-level", entry["msg"], entry["trace_id"], entry["request_id"])
		}
	}
}

func TestServeMetrics(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	metrics := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "metric_a 1\n") })
	go func() { served <- ServeMetrics(ctx, ln, metrics, slog.New(slog.NewJSONHandler(io.Discard, nil))) }()
	base := "http://" + ln.Addr().String()
	client := &http.Client{Timeout: 3 * time.Second}

	resp, err := client.Get(base + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "metric_a 1\n" {
		t.Errorf("GET /metrics = %d %q, want 200 with the handler's output", resp.StatusCode, body)
	}
	resp, err = client.Get(base + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("GET /healthz on the metrics port = %d, want 404 (metrics only)", resp.StatusCode)
	}

	cancel()
	select {
	case err := <-served:
		if err != nil {
			t.Errorf("ServeMetrics() = %v, want nil after cancel", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ServeMetrics did not return after cancel")
	}
}

// run stops the service when the metrics server fails, so the failure must
// be reported, not swallowed.
func TestServeMetricsReportsListenerFailure(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan error, 1)
	go func() {
		served <- ServeMetrics(context.Background(), ln, http.NotFoundHandler(), slog.New(slog.NewJSONHandler(io.Discard, nil)))
	}()
	time.Sleep(50 * time.Millisecond) // let Serve start accepting
	_ = ln.Close()

	select {
	case err := <-served:
		if err == nil {
			t.Error("ServeMetrics() = nil after its listener failed, want an error")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ServeMetrics did not return after its listener failed")
	}
}
