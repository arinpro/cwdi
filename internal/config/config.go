// Package config loads and validates service configuration from the
// environment.
//
// Configuration is read once at startup through an injected lookup function,
// so tests never touch the real process environment.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"strconv"
	"strings"
	"time"
)

// Environment variable names.
const (
	EnvAddr              = "APP_ADDR"
	EnvLogLevel          = "APP_LOG_LEVEL"
	EnvShutdownTimeout   = "APP_SHUTDOWN_TIMEOUT"
	EnvReadHeaderTimeout = "APP_READ_HEADER_TIMEOUT"
	EnvShutdownDrain     = "APP_SHUTDOWN_DRAIN"
	EnvReadTimeout       = "APP_READ_TIMEOUT"
	EnvWriteTimeout      = "APP_WRITE_TIMEOUT"
	EnvIdleTimeout       = "APP_IDLE_TIMEOUT"
	EnvMaxHeaderBytes    = "APP_MAX_HEADER_BYTES"
	EnvMaxBodyBytes      = "APP_MAX_BODY_BYTES"
	EnvMetricsAddr       = "APP_METRICS_ADDR"
)

// Config is the validated service configuration.
type Config struct {
	// Addr is the TCP address to listen on, such as ":8080" or "127.0.0.1:0".
	Addr string
	// LogLevel is the minimum level written to the log.
	LogLevel slog.Level
	// ShutdownTimeout bounds how long in-flight requests get to finish.
	ShutdownTimeout time.Duration
	// ShutdownDrain is how long the server keeps serving after it reports
	// not-ready, so load balancers stop routing to it before it stops
	// accepting. Zero turns the drain off. See ADR 0004.
	ShutdownDrain time.Duration
	// ReadHeaderTimeout protects against slow-header (Slowloris) clients.
	ReadHeaderTimeout time.Duration
	// ReadTimeout bounds reading the whole request, body included.
	ReadTimeout time.Duration
	// WriteTimeout bounds writing the response. Streaming handlers extend it
	// with http.NewResponseController(w).SetWriteDeadline.
	WriteTimeout time.Duration
	// IdleTimeout bounds how long a keep-alive connection may sit idle.
	IdleTimeout time.Duration
	// MaxHeaderBytes caps the size of request headers.
	MaxHeaderBytes int
	// MaxBodyBytes caps the size of request bodies.
	MaxBodyBytes int64
	// MetricsAddr is where /metrics is served, on its own listener so it is
	// never public. Empty turns metrics off.
	MetricsAddr string
	// TracingEnabled is true when an OTLP endpoint is configured through the
	// standard OTEL_* variables and the SDK isn't disabled.
	TracingEnabled bool
}

// Default returns the configuration used when no variables are set.
func Default() Config {
	return Config{
		Addr:              ":8080",
		LogLevel:          slog.LevelInfo,
		ShutdownTimeout:   10 * time.Second,
		ShutdownDrain:     5 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    64 << 10,
		MaxBodyBytes:      1 << 20,
		MetricsAddr:       ":9464",
	}
}

// Load builds a Config from defaults overridden by environment variables.
// lookup is usually os.LookupEnv. All problems are reported together, so a
// misconfigured deployment shows every mistake at once.
func Load(lookup func(string) (string, bool)) (Config, error) {
	cfg := Default()
	var errs []error

	if v, ok := lookup(EnvAddr); ok {
		if err := validateAddr(v); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", EnvAddr, err))
		} else {
			cfg.Addr = v
		}
	}

	if v, ok := lookup(EnvLogLevel); ok {
		var lvl slog.Level
		if err := lvl.UnmarshalText([]byte(strings.TrimSpace(v))); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", EnvLogLevel, err))
		} else {
			cfg.LogLevel = lvl
		}
	}

	durations := []struct {
		name  string
		dst   *time.Duration
		parse func(string) (time.Duration, error)
	}{
		{EnvShutdownTimeout, &cfg.ShutdownTimeout, parsePositiveDuration},
		{EnvShutdownDrain, &cfg.ShutdownDrain, parseNonNegativeDuration},
		{EnvReadHeaderTimeout, &cfg.ReadHeaderTimeout, parsePositiveDuration},
		{EnvReadTimeout, &cfg.ReadTimeout, parsePositiveDuration},
		{EnvWriteTimeout, &cfg.WriteTimeout, parsePositiveDuration},
		{EnvIdleTimeout, &cfg.IdleTimeout, parsePositiveDuration},
	}
	for _, d := range durations {
		v, ok := lookup(d.name)
		if !ok {
			continue
		}
		parsed, err := d.parse(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", d.name, err))
			continue
		}
		*d.dst = parsed
	}

	if v, ok := lookup(EnvMaxHeaderBytes); ok {
		n, err := parseBytes(v)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("%s: %w", EnvMaxHeaderBytes, err))
		case n > math.MaxInt32:
			// http.Server.MaxHeaderBytes is an int; anything this large is a
			// mistake, not a header limit.
			errs = append(errs, fmt.Errorf("%s: must be at most %d bytes", EnvMaxHeaderBytes, math.MaxInt32))
		default:
			cfg.MaxHeaderBytes = int(n)
		}
	}
	if v, ok := lookup(EnvMaxBodyBytes); ok {
		n, err := parseBytes(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", EnvMaxBodyBytes, err))
		} else {
			cfg.MaxBodyBytes = n
		}
	}

	if v, ok := lookup(EnvMetricsAddr); ok {
		switch err := validateAddr(v); {
		case v == "":
			cfg.MetricsAddr = ""
		case err != nil:
			errs = append(errs, fmt.Errorf("%s: %w", EnvMetricsAddr, err))
		default:
			cfg.MetricsAddr = v
		}
	}
	if cfg.MetricsAddr != "" && samePort(cfg.Addr, cfg.MetricsAddr) {
		errs = append(errs, fmt.Errorf("%s: %q uses the same port as %s (%q); metrics must not be served publicly",
			EnvMetricsAddr, cfg.MetricsAddr, EnvAddr, cfg.Addr))
	}
	tracing, err := tracingEnabled(lookup)
	if err != nil {
		errs = append(errs, err)
	}
	cfg.TracingEnabled = tracing

	if err := errors.Join(errs...); err != nil {
		return Config{}, fmt.Errorf("invalid configuration: %w", err)
	}
	return cfg, nil
}

// samePort reports whether two valid addresses use the same fixed port.
// Port 0 (pick any free port) never collides.
func samePort(a, b string) bool {
	_, pa, errA := net.SplitHostPort(a)
	_, pb, errB := net.SplitHostPort(b)
	return errA == nil && errB == nil && pa == pb && pa != "0"
}

// tracingEnabled follows the OpenTelemetry environment conventions: traces
// are exported when an OTLP endpoint is set, unless OTEL_SDK_DISABLED is
// true or OTEL_TRACES_EXPORTER is none. Settings the service can't honour
// (another exporter, or an OTLP protocol other than http/protobuf) are
// errors, so a misconfigured platform fails at startup instead of quietly
// losing every trace. The exporter reads the remaining OTEL_* variables.
func tracingEnabled(lookup func(string) (string, bool)) (bool, error) {
	get := func(k string) string { v, _ := lookup(k); return strings.TrimSpace(v) }
	if strings.EqualFold(get("OTEL_SDK_DISABLED"), "true") {
		return false, nil
	}
	if get("OTEL_EXPORTER_OTLP_ENDPOINT") == "" && get("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") == "" {
		return false, nil
	}
	switch exp := get("OTEL_TRACES_EXPORTER"); exp {
	case "none":
		return false, nil
	case "", "otlp":
	default:
		return false, fmt.Errorf("OTEL_TRACES_EXPORTER: %q is not supported; use otlp or none", exp)
	}
	key, proto := "OTEL_EXPORTER_OTLP_TRACES_PROTOCOL", get("OTEL_EXPORTER_OTLP_TRACES_PROTOCOL")
	if proto == "" {
		key, proto = "OTEL_EXPORTER_OTLP_PROTOCOL", get("OTEL_EXPORTER_OTLP_PROTOCOL")
	}
	if proto != "" && proto != "http/protobuf" {
		return false, fmt.Errorf("%s: %q is not supported; traces are exported as http/protobuf", key, proto)
	}
	return true, nil
}

func validateAddr(addr string) error {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 0 || n > 65535 {
		return fmt.Errorf("invalid port %q", port)
	}
	return nil
}

func parsePositiveDuration(s string) (time.Duration, error) {
	d, err := time.ParseDuration(strings.TrimSpace(s))
	if err != nil {
		return 0, err
	}
	if d <= 0 {
		return 0, fmt.Errorf("must be positive, got %s", d)
	}
	return d, nil
}

func parseNonNegativeDuration(s string) (time.Duration, error) {
	d, err := time.ParseDuration(strings.TrimSpace(s))
	if err != nil {
		return 0, err
	}
	if d < 0 {
		return 0, fmt.Errorf("must not be negative, got %s", d)
	}
	return d, nil
}

// byteUnits are the accepted size suffixes. Binary units only, so "MiB" is
// never ambiguous with a decimal megabyte.
var byteUnits = []struct {
	suffix string
	scale  int64
}{
	{"GiB", 1 << 30},
	{"MiB", 1 << 20},
	{"KiB", 1 << 10},
	{"B", 1},
}

// parseBytes parses a positive whole number of bytes, optionally with a B,
// KiB, MiB or GiB suffix: "1048576", "64KiB", "1MiB".
func parseBytes(s string) (int64, error) {
	s = strings.TrimSpace(s)
	num, scale := s, int64(1)
	for _, u := range byteUnits {
		if rest, ok := strings.CutSuffix(s, u.suffix); ok {
			num, scale = rest, u.scale
			break
		}
	}
	n, err := strconv.ParseInt(num, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid size %q: want a whole number with an optional B, KiB, MiB or GiB suffix", s)
	}
	if n <= 0 {
		return 0, fmt.Errorf("must be positive, got %q", s)
	}
	if n > math.MaxInt64/scale {
		return 0, fmt.Errorf("size %q is too large", s)
	}
	return n * scale, nil
}
