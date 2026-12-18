package server

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
)

// Handlers read the request's ID with RequestID and log with the request's
// context, so LogHandler adds it to their log lines as request_id.
func ExampleLogHandler() {
	opts := &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.Attr{} // drop the timestamp so the output is stable
		}
		return a
	}}
	logger := slog.New(LogHandler(slog.NewJSONHandler(os.Stdout, opts)))
	s, mux := New(Options{Logger: slog.New(slog.DiscardHandler)})
	mux.HandleFunc("GET /hello", func(w http.ResponseWriter, r *http.Request) {
		logger.InfoContext(r.Context(), "saying hello")
		fmt.Fprintln(w, "request", RequestID(r.Context()))
	})

	req := httptest.NewRequest(http.MethodGet, "/hello", nil)
	req.Header.Set("X-Request-ID", "req-42")
	rec := httptest.NewRecorder()
	s.http.Handler.ServeHTTP(rec, req)
	fmt.Print(rec.Body.String())
	fmt.Println(RequestID(context.Background()) == "")
	// Output:
	// {"level":"INFO","msg":"saying hello","request_id":"req-42"}
	// request req-42
	// true
}
