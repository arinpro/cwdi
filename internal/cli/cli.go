// Package cli parses and validates cwdi's command line.
//
// It holds the flag surface described in the spec
// (docs/specs/cwdi-load-and-top-sql.md, section 4) and the window presets of
// AC7, so the rest of the program receives values that are already valid.
package cli

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
)

// MinRefresh is the shortest auto-refresh interval allowed (spec AC15): any
// shorter would make Performance Insights calls, and their cost, too frequent.
const MinRefresh = 30 * time.Second

// defaultWindow is the window preset used when --window isn't given.
const defaultWindow = "1h"

// Window is a time-window preset: how far back the view looks, and the
// Performance Insights period its data points are fetched at.
type Window struct {
	// Name is the preset as typed on the command line, such as "1h".
	Name string
	// Span is how far back from now the window reaches.
	Span time.Duration
	// Period is the Performance Insights period (PeriodInSeconds) used for
	// this window.
	Period time.Duration
}

// windows is the AC7 table, in the order t and T cycle through it.
var windows = [...]Window{
	{"5m", 5 * time.Minute, time.Second},
	{"15m", 15 * time.Minute, time.Second},
	{"1h", time.Hour, time.Minute},
	{"3h", 3 * time.Hour, time.Minute},
	{"6h", 6 * time.Hour, 5 * time.Minute},
	{"24h", 24 * time.Hour, 5 * time.Minute},
	{"7d", 7 * 24 * time.Hour, time.Hour},
}

// Windows returns the window presets, shortest first.
func Windows() []Window {
	return slices.Clone(windows[:]) // slicing the array alone would let callers change the table
}

// ParseWindow returns the preset named s, which must match a preset name
// exactly (for example "15m" or "7d").
func ParseWindow(s string) (Window, error) {
	for _, w := range windows {
		if w.Name == s {
			return w, nil
		}
	}
	return Window{}, &UsageError{Msg: fmt.Sprintf("--window %q: must be one of %s", s, windowNames())}
}

func windowNames() string {
	names := make([]string, len(windows))
	for i, w := range windows {
		names[i] = w.Name
	}
	return strings.Join(names, ", ")
}

// Options is a validated command line.
type Options struct {
	// Profile is the AWS shared-config profile; empty means the SDK default.
	Profile string
	// Region is the AWS region; empty means the SDK default chain decides.
	Region string
	// Instance opens this DB instance's view directly; empty shows the list.
	Instance string
	// Window is the starting time window.
	Window Window
	// Refresh is the auto-refresh interval; zero means off.
	Refresh time.Duration
	// Version asks for build information instead of the UI.
	Version bool
	// Help asks for usage instead of the UI.
	Help bool
}

// UsageError reports an invalid command line. Callers exit with code 2.
type UsageError struct {
	// Msg says what is wrong, without a "cwdi:" prefix.
	Msg string
}

// Error returns the message.
func (e *UsageError) Error() string { return e.Msg }

// Parse parses args (without the program name) into Options. Every invalid
// input returns a *UsageError. Parse writes nothing: reporting is the
// caller's job.
func Parse(args []string) (Options, error) {
	var (
		o              Options
		window         string
		refresh        string
		help, helpLong bool
	)
	fs := flag.NewFlagSet("cwdi", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // the flag package would print its own copy of the error
	fs.StringVar(&o.Profile, "profile", "", "")
	fs.StringVar(&o.Region, "region", "", "")
	fs.StringVar(&o.Instance, "instance", "", "")
	fs.StringVar(&window, "window", defaultWindow, "")
	// A string, not fs.Duration, so the error can name the rule.
	fs.StringVar(&refresh, "refresh", "", "")
	fs.BoolVar(&o.Version, "version", false, "")
	fs.BoolVar(&helpLong, "help", false, "")
	fs.BoolVar(&help, "h", false, "")

	if err := fs.Parse(args); err != nil {
		return Options{}, &UsageError{Msg: err.Error()}
	}
	if fs.NArg() > 0 {
		return Options{}, &UsageError{Msg: fmt.Sprintf("unexpected argument %q", fs.Arg(0))}
	}
	o.Help = help || helpLong

	w, err := ParseWindow(window)
	if err != nil {
		return Options{}, err
	}
	o.Window = w

	if refresh != "" {
		d, err := time.ParseDuration(refresh)
		if err != nil {
			return Options{}, &UsageError{Msg: fmt.Sprintf("--refresh %q: not a duration (for example 30s or 2m)", refresh)}
		}
		if d < MinRefresh {
			return Options{}, &UsageError{Msg: fmt.Sprintf("--refresh %s: must be at least %s", refresh, MinRefresh)}
		}
		o.Refresh = d
	}
	return o, nil
}

// Usage writes the --help text to w.
func Usage(w io.Writer) {
	// Errors writing help text have nowhere useful to go.
	_, _ = fmt.Fprintf(w, `cwdi: a read-only terminal UI for AWS CloudWatch Database Insights.

Usage:
  cwdi [--profile NAME] [--region REGION] [--instance ID] [--window 1h] [--refresh DURATION]
  cwdi --version
  cwdi --help

Flags:
  --profile NAME      AWS shared config profile (default: the SDK default chain)
  --region REGION     AWS region (default: the SDK default chain)
  --instance ID       open this DB instance's view directly, skipping the list
  --window PRESET     starting time window: %s (default %s)
  --refresh DURATION  auto-refresh interval, at least %s (default: off; press r to refresh)
  --version           print version information and exit
  --help, -h          print this help and exit

cwdi only reads from AWS; it never changes anything.
`, windowNames(), defaultWindow, MinRefresh)
}
