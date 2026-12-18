// Command server runs the HTTP service.
//
// Configuration comes from environment variables (see internal/config).
// The process shuts down gracefully on SIGINT or SIGTERM.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/arinpro/cwdi/internal/app"
	"github.com/arinpro/cwdi/internal/config"
	"github.com/arinpro/cwdi/internal/server"
	"github.com/arinpro/cwdi/internal/telemetry"
	"github.com/arinpro/cwdi/internal/version"
)

const (
	// defaultServiceName names the service in telemetry unless
	// OTEL_SERVICE_NAME is set (the telemetry package applies it).
	defaultServiceName = "cwdi"
	// telemetryShutdownTimeout bounds the final span flush.
	telemetryShutdownTimeout = 3 * time.Second
)

func main() {
	// os.Exit skips deferred calls, so all cleanup lives in runWithSignals.
	if err := runWithSignals(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// runWithSignals runs the program with SIGINT and SIGTERM wired in.
func runWithSignals() error {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigs)
	return run(context.Background(), os.LookupEnv, os.Stdout, sigs, os.Exit)
}

// run holds the program so it can be tested without os.Exit or real
// signals: the first value on sigs starts a graceful shutdown, a second
// calls exit(1) (see watchSignals). A nil sigs means no signal handling.
func run(ctx context.Context, lookupEnv func(string) (string, bool), stdout io.Writer, sigs <-chan os.Signal, exit func(int)) error {
	cfg, err := config.Load(lookupEnv)
	if err != nil {
		return err
	}
	// LogHandler adds the request ID, and the trace and span IDs, to every
	// record logged with a request's context, so application logs correlate
	// with the access log and with traces.
	logger := slog.New(server.LogHandler(
		slog.NewJSONHandler(stdout, &slog.HandlerOptions{Level: cfg.LogLevel}),
		telemetry.TraceAttrs,
	))

	info := version.Get()
	tel, err := telemetry.New(ctx, telemetry.Options{
		ServiceName:    defaultServiceName, // OTEL_SERVICE_NAME overrides it
		ServiceVersion: info.Version,
		TracingEnabled: cfg.TracingEnabled,
		Logger:         logger,
	})
	if err != nil {
		return fmt.Errorf("telemetry: %w", err)
	}

	srv, mux := server.New(server.Options{
		Logger:            logger,
		Info:              info,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ShutdownTimeout:   cfg.ShutdownTimeout,
		ShutdownDrain:     cfg.ShutdownDrain,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		MaxHeaderBytes:    cfg.MaxHeaderBytes,
		MaxBodyBytes:      cfg.MaxBodyBytes,
		Wrap:              tel.Middleware,
		WrapMux:           tel.RouteMiddleware,
	})
	app.Register(mux, app.Deps{Logger: logger})

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	defer close(done) // stops watchSignals once run returns
	go watchSignals(done, sigs, cancel, exit, logger)
	// Registered after watchSignals starts, so it runs before close(done):
	// a second signal can still cut the flush short (ADR 0004).
	defer func() {
		// Flush buffered spans. Bounded, so a dead collector can't hold up
		// exit; with the metrics stop it fits the grace margin (ADR 0004).
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), telemetryShutdownTimeout)
		defer cancel()
		if err := tel.Shutdown(sctx); err != nil {
			logger.Warn("telemetry shutdown", "error", err.Error())
		}
	}()

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.Addr, err)
	}

	metricsErr := make(chan error, 1)
	if cfg.MetricsAddr == "" {
		metricsErr <- nil
	} else {
		mln, err := lc.Listen(ctx, "tcp", cfg.MetricsAddr)
		if err != nil {
			_ = ln.Close()
			return fmt.Errorf("listen on %s: %w", cfg.MetricsAddr, err)
		}
		// Not derived from ctx: ctx is cancelled when the drain starts, and
		// metrics must stay scrapeable through the drain. Stopped below,
		// after the app server.
		mctx, stopMetrics := context.WithCancel(context.WithoutCancel(ctx))
		defer stopMetrics()
		go func() {
			err := server.ServeMetrics(mctx, mln, tel.MetricsHandler(), logger)
			if err != nil {
				cancel() // running without metrics would be a silent outage
			}
			metricsErr <- err
		}()
		serveErr := srv.Serve(ctx, ln)
		stopMetrics()
		return errors.Join(serveErr, <-metricsErr)
	}
	return srv.Serve(ctx, ln)
}

// watchSignals turns the first signal into a graceful shutdown (cancel) and
// a second one into an immediate exit, so an operator is never stuck waiting
// for the drain (ADR 0004). It returns when done is closed or after exit.
func watchSignals(done <-chan struct{}, sigs <-chan os.Signal, cancel func(), exit func(int), logger *slog.Logger) {
	select {
	case s := <-sigs:
		if finished(done) {
			return
		}
		logger.Info("signal received; shutting down gracefully (send it again to exit immediately)", "signal", s.String())
		cancel()
	case <-done:
		return
	}
	select {
	case s := <-sigs:
		// select picks randomly when both are ready: a signal arriving as
		// run finishes must not turn a clean shutdown into exit(1).
		if finished(done) {
			return
		}
		logger.Warn("second signal received; exiting immediately without draining", "signal", s.String())
		exit(1)
	case <-done:
	}
}

// finished reports whether done is closed, without blocking.
func finished(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
}
