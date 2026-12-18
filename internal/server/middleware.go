package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"
)

// statusRecorder captures the status code written by a handler.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// logRequests logs one line per request with method, path, status and
// duration. It never logs bodies or query strings, which may hold secrets.
func logRequests(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		logger.LogAttrs(r.Context(), slog.LevelInfo, "request",
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("status", rec.status),
			slog.Duration("duration", time.Since(start)),
		)
	})
}

// capBody caps request bodies at limit bytes (no cap when limit is 0) with
// http.MaxBytesReader, so a handler reading a too-large body of unknown
// length (chunked) gets *http.MaxBytesError.
//
// It must wrap the real ResponseWriter, outside logRequests' recorder:
// MaxBytesReader tells net/http to close the connection only when it can
// reach the server's own writer.
func capBody(limit int64, next http.Handler) http.Handler {
	if limit <= 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

// rejectOversized answers 413 before routing when the declared
// Content-Length exceeds limit. It sits inside logRequests so rejections
// are access-logged.
func rejectOversized(limit int64, next http.Handler) http.Handler {
	if limit <= 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > limit {
			// The body stays unread, so don't let the connection be reused.
			w.Header().Set("Connection", "close")
			http.Error(w, http.StatusText(http.StatusRequestEntityTooLarge), http.StatusRequestEntityTooLarge)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// recoverer turns a handler panic into a 500 and a logged error, so one bad
// request can't take the process down.
func recoverer(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer recoverPanic(r.Context(), logger, w, r.URL.Path)
		next.ServeHTTP(w, r)
	})
}

// recoverPanic is deferred by recoverer. recover() works here because this
// function is itself the deferred call; the context is passed explicitly so
// the panic log keeps the request's ID.
func recoverPanic(ctx context.Context, logger *slog.Logger, w http.ResponseWriter, path string) {
	v := recover()
	if v == nil {
		return
	}
	if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
		panic(v) // net/http uses this panic to abort a response; let it through.
	}
	logger.ErrorContext(ctx, "handler panic", "panic", v, "path", path)
	http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
}
