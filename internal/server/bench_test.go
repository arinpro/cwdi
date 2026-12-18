package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/arinpro/cwdi/internal/version"
)

// BenchmarkHealthz measures the full request path (recover → log → mux →
// handler) for the cheapest endpoint: a floor for every other route.
// Compare branches with `make bench-compare`.
func BenchmarkHealthz(b *testing.B) {
	s, _ := New(Options{
		Logger:            slog.New(slog.NewJSONHandler(io.Discard, nil)),
		Info:              version.Info{Version: "bench"},
		ReadHeaderTimeout: time.Second,
		ShutdownTimeout:   time.Second,
	})
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		rec := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}
