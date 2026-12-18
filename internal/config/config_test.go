package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

// env returns a lookup function backed by a map.
func env(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr []string // substrings every error must contain
	}{
		{
			name: "defaults when nothing is set",
			env:  map[string]string{},
			want: Default(),
		},
		{
			name: "overrides every field",
			env: map[string]string{
				EnvAddr:              "127.0.0.1:9091",
				EnvLogLevel:          "debug",
				EnvShutdownTimeout:   "30s",
				EnvReadHeaderTimeout: "2s",
			},
			want: func() Config {
				c := Default()
				c.Addr = "127.0.0.1:9091"
				c.LogLevel = slog.LevelDebug
				c.ShutdownTimeout = 30 * time.Second
				c.ReadHeaderTimeout = 2 * time.Second
				return c
			}(),
		},
		{
			name: "overrides every runtime limit",
			env: map[string]string{
				EnvShutdownDrain:  "2s",
				EnvReadTimeout:    "3s",
				EnvWriteTimeout:   "4s",
				EnvIdleTimeout:    "5s",
				EnvMaxHeaderBytes: "8KiB",
				EnvMaxBodyBytes:   "2MiB",
			},
			want: func() Config {
				c := Default()
				c.ShutdownDrain = 2 * time.Second
				c.ReadTimeout = 3 * time.Second
				c.WriteTimeout = 4 * time.Second
				c.IdleTimeout = 5 * time.Second
				c.MaxHeaderBytes = 8 << 10
				c.MaxBodyBytes = 2 << 20
				return c
			}(),
		},
		{
			name: "zero drain is allowed and turns the drain off",
			env:  map[string]string{EnvShutdownDrain: "0s"},
			want: func() Config { c := Default(); c.ShutdownDrain = 0; return c }(),
		},
		{
			name:    "negative drain",
			env:     map[string]string{EnvShutdownDrain: "-1s"},
			wantErr: []string{EnvShutdownDrain, "must not be negative"},
		},
		{
			name:    "zero write timeout",
			env:     map[string]string{EnvWriteTimeout: "0s"},
			wantErr: []string{EnvWriteTimeout, "must be positive"},
		},
		{
			name:    "size with unknown unit",
			env:     map[string]string{EnvMaxBodyBytes: "1XB"},
			wantErr: []string{EnvMaxBodyBytes},
		},
		{
			name:    "zero size",
			env:     map[string]string{EnvMaxHeaderBytes: "0"},
			wantErr: []string{EnvMaxHeaderBytes, "must be positive"},
		},
		{
			name: "reports every new problem at once",
			env: map[string]string{
				EnvShutdownDrain:  "-1s",
				EnvIdleTimeout:    "soon",
				EnvMaxHeaderBytes: "-1KiB",
				EnvMaxBodyBytes:   "1.5MiB",
			},
			wantErr: []string{EnvShutdownDrain, EnvIdleTimeout, EnvMaxHeaderBytes, EnvMaxBodyBytes},
		},
		{
			name: "port zero is allowed for tests",
			env:  map[string]string{EnvAddr: "127.0.0.1:0"},
			want: func() Config { c := Default(); c.Addr = "127.0.0.1:0"; return c }(),
		},
		{
			name:    "address without port",
			env:     map[string]string{EnvAddr: "localhost"},
			wantErr: []string{EnvAddr},
		},
		{
			name:    "port out of range",
			env:     map[string]string{EnvAddr: ":70000"},
			wantErr: []string{EnvAddr, "invalid port"},
		},
		{
			name:    "unknown log level",
			env:     map[string]string{EnvLogLevel: "loud"},
			wantErr: []string{EnvLogLevel},
		},
		{
			name:    "negative timeout",
			env:     map[string]string{EnvShutdownTimeout: "-1s"},
			wantErr: []string{EnvShutdownTimeout, "must be positive"},
		},
		{
			name:    "duration without unit",
			env:     map[string]string{EnvReadHeaderTimeout: "5"},
			wantErr: []string{EnvReadHeaderTimeout},
		},
		{
			name: "metrics address can be moved",
			env:  map[string]string{EnvMetricsAddr: "127.0.0.1:9100"},
			want: func() Config { c := Default(); c.MetricsAddr = "127.0.0.1:9100"; return c }(),
		},
		{
			name: "empty metrics address turns metrics off",
			env:  map[string]string{EnvMetricsAddr: ""},
			want: func() Config { c := Default(); c.MetricsAddr = ""; return c }(),
		},
		{
			name:    "invalid metrics address",
			env:     map[string]string{EnvMetricsAddr: "nope"},
			wantErr: []string{EnvMetricsAddr},
		},
		{
			name:    "metrics on the app port",
			env:     map[string]string{EnvAddr: ":8080", EnvMetricsAddr: "0.0.0.0:8080"},
			wantErr: []string{EnvMetricsAddr, "same port as " + EnvAddr},
		},
		{
			name: "port zero for both is allowed for tests",
			env:  map[string]string{EnvAddr: "127.0.0.1:0", EnvMetricsAddr: "127.0.0.1:0"},
			want: func() Config { c := Default(); c.Addr = "127.0.0.1:0"; c.MetricsAddr = "127.0.0.1:0"; return c }(),
		},
		{
			name: "tracing on with the OTLP endpoint",
			env:  map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "http://collector:4318"},
			want: func() Config { c := Default(); c.TracingEnabled = true; return c }(),
		},
		{
			name: "tracing on with the traces endpoint",
			env:  map[string]string{"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT": "http://collector:4318/v1/traces"},
			want: func() Config { c := Default(); c.TracingEnabled = true; return c }(),
		},
		{
			name: "tracing off when the SDK is disabled",
			env: map[string]string{
				"OTEL_EXPORTER_OTLP_ENDPOINT": "http://collector:4318",
				"OTEL_SDK_DISABLED":           "true",
			},
			want: Default(),
		},
		{
			name: "tracing off with the traces exporter set to none",
			env: map[string]string{
				"OTEL_EXPORTER_OTLP_ENDPOINT": "http://collector:4318",
				"OTEL_TRACES_EXPORTER":        "none",
			},
			want: Default(),
		},
		{
			name: "tracing on with the traces exporter set to otlp",
			env: map[string]string{
				"OTEL_EXPORTER_OTLP_ENDPOINT": "http://collector:4318",
				"OTEL_TRACES_EXPORTER":        "otlp",
			},
			want: func() Config { c := Default(); c.TracingEnabled = true; return c }(),
		},
		{
			name: "unsupported traces exporter",
			env: map[string]string{
				"OTEL_EXPORTER_OTLP_ENDPOINT": "http://collector:4318",
				"OTEL_TRACES_EXPORTER":        "zipkin",
			},
			wantErr: []string{"OTEL_TRACES_EXPORTER", "zipkin"},
		},
		{
			name: "grpc protocol is rejected, not silently sent as HTTP",
			env: map[string]string{
				"OTEL_EXPORTER_OTLP_ENDPOINT": "http://collector:4317",
				"OTEL_EXPORTER_OTLP_PROTOCOL": "grpc",
			},
			wantErr: []string{"OTEL_EXPORTER_OTLP_PROTOCOL", "http/protobuf"},
		},
		{
			name: "traces protocol overrides the general one",
			env: map[string]string{
				"OTEL_EXPORTER_OTLP_ENDPOINT":        "http://collector:4318",
				"OTEL_EXPORTER_OTLP_PROTOCOL":        "grpc",
				"OTEL_EXPORTER_OTLP_TRACES_PROTOCOL": "http/protobuf",
			},
			want: func() Config { c := Default(); c.TracingEnabled = true; return c }(),
		},
		{
			name: "protocol is not checked while tracing is off",
			env:  map[string]string{"OTEL_EXPORTER_OTLP_PROTOCOL": "grpc"},
			want: Default(),
		},
		{
			name: "tracing off with an empty endpoint",
			env:  map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": ""},
			want: Default(),
		},
		{
			name: "reports every problem at once",
			env: map[string]string{
				EnvAddr:            "nope",
				EnvShutdownTimeout: "0s",
			},
			wantErr: []string{EnvAddr, EnvShutdownTimeout},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Load(env(tc.env))
			if len(tc.wantErr) > 0 {
				if err == nil {
					t.Fatalf("Load() error = nil, want error mentioning %v", tc.wantErr)
				}
				for _, s := range tc.wantErr {
					if !strings.Contains(err.Error(), s) {
						t.Errorf("Load() error = %q, want it to mention %q", err, s)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() error = %v, want nil", err)
			}
			if got != tc.want {
				t.Errorf("Load() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestDefaultIncludesRuntimeLimits(t *testing.T) {
	got := Default()
	want := Config{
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
	if got != want {
		t.Errorf("Default() = %+v, want %+v", got, want)
	}
}

func TestParseBytes(t *testing.T) {
	tests := []struct {
		in      string
		want    int64
		wantErr bool
	}{
		{in: "1048576", want: 1 << 20},
		{in: "512B", want: 512},
		{in: "64KiB", want: 64 << 10},
		{in: "1MiB", want: 1 << 20},
		{in: " 2GiB ", want: 2 << 30},
		{in: "0", wantErr: true},
		{in: "-1KiB", wantErr: true},
		{in: "1XB", wantErr: true},
		{in: "1.5MiB", wantErr: true},
		{in: "KiB", wantErr: true},
		{in: "", wantErr: true},
		{in: "9999999999999GiB", wantErr: true}, // overflows int64
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			got, err := parseBytes(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseBytes(%q) = %d, want an error", tc.in, got)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Errorf("parseBytes(%q) = %d, %v; want %d, nil", tc.in, got, err, tc.want)
			}
		})
	}
}

// FuzzLoad checks that arbitrary input never panics and that any accepted
// configuration satisfies the invariants the server relies on.
func FuzzLoad(f *testing.F) {
	f.Add(":8080", "info", "10s", "5s", "5s", "64KiB", "1MiB", "15s", "30s", "60s", ":9464")
	f.Add("127.0.0.1:0", "DEBUG", "1ms", "1h", "0s", "1", "1048576", "1ns", "0s", "-1s", "127.0.0.1:0")
	f.Add("", "", "", "", "", "", "", "", "", "", "")
	f.Add("[::1]:443", "warn+2", "-5s", "0", "-1s", "0", "1XB", "abc", "1h", "0", "[::]:443")

	f.Fuzz(func(t *testing.T, addr, level, shutdown, readHeader, drain, maxHeader, maxBody, read, write, idle, metrics string) {
		cfg, err := Load(env(map[string]string{
			EnvAddr:              addr,
			EnvLogLevel:          level,
			EnvShutdownTimeout:   shutdown,
			EnvReadHeaderTimeout: readHeader,
			EnvShutdownDrain:     drain,
			EnvMaxHeaderBytes:    maxHeader,
			EnvMaxBodyBytes:      maxBody,
			EnvReadTimeout:       read,
			EnvWriteTimeout:      write,
			EnvIdleTimeout:       idle,
			EnvMetricsAddr:       metrics,
		}))
		if err != nil {
			return
		}
		if cfg.ShutdownTimeout <= 0 || cfg.ReadHeaderTimeout <= 0 || cfg.ReadTimeout <= 0 || cfg.WriteTimeout <= 0 || cfg.IdleTimeout <= 0 {
			t.Fatalf("accepted non-positive timeout: %+v", cfg)
		}
		if cfg.ShutdownDrain < 0 || cfg.MaxHeaderBytes <= 0 || cfg.MaxBodyBytes <= 0 {
			t.Fatalf("accepted negative drain or non-positive size: %+v", cfg)
		}
		if err := validateAddr(cfg.Addr); err != nil {
			t.Fatalf("accepted invalid address %q: %v", cfg.Addr, err)
		}
		if cfg.MetricsAddr != "" {
			if err := validateAddr(cfg.MetricsAddr); err != nil {
				t.Fatalf("accepted invalid metrics address %q: %v", cfg.MetricsAddr, err)
			}
			if samePort(cfg.Addr, cfg.MetricsAddr) {
				t.Fatalf("accepted metrics on the app port: %q and %q", cfg.Addr, cfg.MetricsAddr)
			}
		}
	})
}
