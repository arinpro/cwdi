package cli

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func parse(t *testing.T, args ...string) (Options, error) {
	t.Helper()
	return Parse(args)
}

func TestParseDefaultsToOneHourWindowAndNoRefresh(t *testing.T) {
	got, err := parse(t)
	if err != nil {
		t.Fatalf("Parse() error = %v, want nil", err)
	}
	if got.Window.Name != "1h" {
		t.Errorf("Window.Name = %q, want %q", got.Window.Name, "1h")
	}
	if got.Refresh != 0 {
		t.Errorf("Refresh = %v, want 0 (off)", got.Refresh)
	}
}

func TestParseAcceptsEveryWindowPreset(t *testing.T) {
	// The AC7 table: each preset's span and its fixed Performance Insights
	// period.
	tests := []struct {
		name   string
		span   time.Duration
		period time.Duration
	}{
		{"5m", 5 * time.Minute, time.Second},
		{"15m", 15 * time.Minute, time.Second},
		{"1h", time.Hour, time.Minute},
		{"3h", 3 * time.Hour, time.Minute},
		{"6h", 6 * time.Hour, 5 * time.Minute},
		{"24h", 24 * time.Hour, 5 * time.Minute},
		{"7d", 7 * 24 * time.Hour, time.Hour},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parse(t, "--window", tc.name)
			if err != nil {
				t.Fatalf("Parse(--window %s) error = %v", tc.name, err)
			}
			want := Window{Name: tc.name, Span: tc.span, Period: tc.period}
			if got.Window != want {
				t.Errorf("Window = %+v, want %+v", got.Window, want)
			}
		})
	}
	if n := len(Windows()); n != len(tests) {
		t.Errorf("len(Windows()) = %d, want %d", n, len(tests))
	}
}

func TestParseRejectsUnknownWindow(t *testing.T) {
	for _, w := range []string{"2h", "1H", "", "60m", "1h "} {
		if _, err := parse(t, "--window", w); err == nil {
			t.Errorf("Parse(--window %q) error = nil, want an error", w)
		}
	}
}

func TestParseRejectsRefreshUnder30s(t *testing.T) {
	for _, d := range []string{"5s", "29s", "29.9s", "0s", "-1m"} {
		_, err := parse(t, "--refresh", d)
		if err == nil {
			t.Errorf("Parse(--refresh %s) error = nil, want an error", d)
			continue
		}
		if !strings.Contains(err.Error(), "30s") {
			t.Errorf("Parse(--refresh %s) error = %q, want it to name the 30s minimum", d, err)
		}
	}
}

func TestParseAcceptsRefreshOf30sOrMore(t *testing.T) {
	for _, tc := range []struct {
		arg  string
		want time.Duration
	}{{"30s", 30 * time.Second}, {"1m", time.Minute}, {"2m30s", 150 * time.Second}} {
		got, err := parse(t, "--refresh", tc.arg)
		if err != nil {
			t.Fatalf("Parse(--refresh %s) error = %v", tc.arg, err)
		}
		if got.Refresh != tc.want {
			t.Errorf("Parse(--refresh %s).Refresh = %v, want %v", tc.arg, got.Refresh, tc.want)
		}
	}
}

func TestParseRejectsMalformedRefresh(t *testing.T) {
	for _, d := range []string{"30", "soon", "1x"} {
		if _, err := parse(t, "--refresh", d); err == nil {
			t.Errorf("Parse(--refresh %q) error = nil, want an error", d)
		}
	}
}

func TestParseKeepsProfileRegionAndInstance(t *testing.T) {
	got, err := parse(t, "--profile", "prod", "--region", "eu-west-1", "--instance", "db-1")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if got.Profile != "prod" || got.Region != "eu-west-1" || got.Instance != "db-1" {
		t.Errorf("Parse() = %+v, want profile prod, region eu-west-1, instance db-1", got)
	}
}

func TestParseRecognisesVersionAndHelp(t *testing.T) {
	for _, tc := range []struct {
		arg           string
		version, help bool
	}{{"--version", true, false}, {"--help", false, true}, {"-h", false, true}} {
		got, err := parse(t, tc.arg)
		if err != nil {
			t.Fatalf("Parse(%s) error = %v", tc.arg, err)
		}
		if got.Version != tc.version || got.Help != tc.help {
			t.Errorf("Parse(%s) = Version %v, Help %v; want %v, %v", tc.arg, got.Version, got.Help, tc.version, tc.help)
		}
	}
}

func TestParseRejectsUnknownFlagAndPositionalArgs(t *testing.T) {
	for _, args := range [][]string{{"--nope"}, {"db-1"}, {"--window", "1h", "extra"}} {
		if _, err := parse(t, args...); err == nil {
			t.Errorf("Parse(%q) error = nil, want an error", args)
		}
	}
}

func TestParseReturnsUsageErrorForInvalidInput(t *testing.T) {
	for _, args := range [][]string{{"--nope"}, {"--window", "2h"}, {"--refresh", "5s"}, {"extra"}} {
		_, err := parse(t, args...)
		var ue *UsageError
		if !errors.As(err, &ue) {
			t.Errorf("Parse(%q) error = %v (%T), want a *UsageError", args, err, err)
		}
	}
}

func TestUsageNamesEveryFlag(t *testing.T) {
	var b strings.Builder
	Usage(&b)
	for _, f := range []string{"--profile", "--region", "--instance", "--window", "--refresh", "--version", "--help"} {
		if !strings.Contains(b.String(), f) {
			t.Errorf("Usage() doesn't mention %s:\n%s", f, b.String())
		}
	}
}

func TestWindowsReturnsACopy(t *testing.T) {
	ws := Windows()
	ws[0].Name = "changed"
	if Windows()[0].Name != "5m" {
		t.Errorf("Windows()[0].Name = %q after changing a returned slice, want %q", Windows()[0].Name, "5m")
	}
}
