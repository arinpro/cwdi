// Package server wires HTTP routes, middleware and graceful shutdown.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/arinpro/cwdi/internal/version"
)

// Server is an HTTP server with health endpoints and graceful shutdown.
// Create one with New; the zero value is not usable.
type Server struct {
	logger          *slog.Logger
	info            version.Info
	shutdownTimeout time.Duration
	shutdownDrain   time.Duration
	http            *http.Server
	ready           atomic.Bool
}

// Options configures a Server.
type Options struct {
	Logger            *slog.Logger
	Info              version.Info
	ReadHeaderTimeout time.Duration
	ShutdownTimeout   time.Duration
	// ShutdownDrain is how long Serve keeps serving after it reports
	// not-ready, before it stops accepting. Zero means no drain. ADR 0004.
	ShutdownDrain time.Duration
	// ReadTimeout, WriteTimeout and IdleTimeout are passed to http.Server.
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	IdleTimeout  time.Duration
	// MaxHeaderBytes caps request headers (http.Server.MaxHeaderBytes).
	MaxHeaderBytes int
	// MaxBodyBytes caps request bodies. Zero means no limit.
	MaxBodyBytes int64
	// NewRequestID generates IDs for requests that arrive without a valid
	// X-Request-ID. Nil means 128 random bits, hex-encoded.
	NewRequestID func() string
	// Wrap, if set, wraps the whole handler chain (outermost). WrapMux, if
	// set, wraps only the mux (innermost). Telemetry plugs in through these,
	// so this package doesn't depend on it.
	Wrap    func(http.Handler) http.Handler
	WrapMux func(http.Handler) http.Handler
}

// New returns a Server. Add application routes to the returned mux before
// calling Serve.
func New(opts Options) (*Server, *http.ServeMux) {
	s := &Server{
		logger:          opts.Logger,
		info:            opts.Info,
		shutdownTimeout: opts.ShutdownTimeout,
		shutdownDrain:   opts.ShutdownDrain,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /readyz", s.handleReady)
	mux.HandleFunc("GET /version", s.handleVersion)

	newID := opts.NewRequestID
	if newID == nil {
		newID = newRequestID
	}
	// Outermost first. requestID comes first so every log line, panics
	// included, carries the ID. capBody must see the real ResponseWriter, so
	// it sits outside logRequests' status recorder. recoverer and
	// rejectOversized sit inside logRequests so 500s and 413s are
	// access-logged.
	var h http.Handler = mux
	if opts.WrapMux != nil {
		h = opts.WrapMux(h)
	}
	h = rejectOversized(opts.MaxBodyBytes, h)
	h = recoverer(s.logger, h)
	h = logRequests(s.logger, h)
	h = capBody(opts.MaxBodyBytes, h)
	h = requestID(newID, h)
	if opts.Wrap != nil {
		h = opts.Wrap(h)
	}

	s.http = &http.Server{
		Handler:           h,
		ReadHeaderTimeout: opts.ReadHeaderTimeout,
		ReadTimeout:       opts.ReadTimeout,
		WriteTimeout:      opts.WriteTimeout,
		IdleTimeout:       opts.IdleTimeout,
		MaxHeaderBytes:    opts.MaxHeaderBytes,
		ErrorLog:          slog.NewLogLogger(s.logger.Handler(), slog.LevelError),
	}
	return s, mux
}

// Handler returns the full handler chain (middleware and routes) that Serve
// serves, for tests that drive it without a listener.
func (s *Server) Handler() http.Handler { return s.http.Handler }

// Serve accepts connections on ln until ctx is cancelled. It then reports
// not-ready, keeps serving for the drain period so load balancers can stop
// routing here, stops accepting, and waits up to the shutdown timeout for
// in-flight requests to finish. It returns nil after a clean shutdown.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	serveErr := make(chan error, 1)
	go func() {
		s.ready.Store(true)
		s.logger.Info("server started", "addr", ln.Addr().String(), "version", s.info.Version)
		serveErr <- s.http.Serve(ln)
	}()

	select {
	case err := <-serveErr:
		s.ready.Store(false)
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	s.ready.Store(false)
	if s.shutdownDrain > 0 {
		// Load balancers notice the failing readiness probe, or the endpoint
		// removal, only after a few seconds. Keep serving until they have,
		// and close each connection after its response so clients reconnect
		// to another instance. ADR 0004.
		s.http.SetKeepAlivesEnabled(false)
		s.logger.Info("draining", "drain", s.shutdownDrain.String())
		drain := time.NewTimer(s.shutdownDrain)
		select {
		case <-drain.C:
		case err := <-serveErr:
			drain.Stop()
			return fmt.Errorf("serve: %w", err)
		}
	}
	s.logger.Info("shutting down", "timeout", s.shutdownTimeout.String())
	// The parent ctx is already cancelled; keep its values but not its
	// cancellation, and give in-flight requests the shutdown timeout.
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.shutdownTimeout)
	defer cancel()
	if err := s.http.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	s.logger.Info("server stopped")
	return nil
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleReady(w http.ResponseWriter, _ *http.Request) {
	if !s.ready.Load() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not ready"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *Server) handleVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.info)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The header is already sent, so an encoding error can't change the
	// response; the client sees a truncated body.
	_ = json.NewEncoder(w).Encode(v)
}

// Timeouts for the metrics server. A scrape is a small GET answered from
// memory, so these are short.
const (
	metricsReadHeaderTimeout = 5 * time.Second
	metricsWriteTimeout      = 10 * time.Second
	metricsIdleTimeout       = 60 * time.Second
	metricsShutdownTimeout   = 1 * time.Second
)

// ServeMetrics serves h at GET /metrics on ln until ctx is cancelled, then
// shuts down within a short bound. Every other path is 404, so nothing but
// metrics is reachable on this port.
func ServeMetrics(ctx context.Context, ln net.Listener, h http.Handler, logger *slog.Logger) error {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", h)
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: metricsReadHeaderTimeout,
		WriteTimeout:      metricsWriteTimeout,
		IdleTimeout:       metricsIdleTimeout,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	logger.Info("metrics server started", "addr", ln.Addr().String())

	select {
	case err := <-errc:
		return fmt.Errorf("metrics server: %w", err)
	case <-ctx.Done():
	}
	// The parent context is already cancelled; the shutdown gets its own bound.
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), metricsShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil {
		return fmt.Errorf("metrics server shutdown: %w", err)
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("metrics server: %w", err)
	}
	logger.Info("metrics server stopped")
	return nil
}
