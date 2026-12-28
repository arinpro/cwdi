// Package cli parses and validates cwdi's command line.
//
// It holds the flag surface described in the specs
// (docs/specs/cwdi-load-and-top-sql.md and cwdi-r1b-console-parity.md,
// section 4), so the rest of the program receives values that are already
// valid. The time-range rules themselves live in internal/timerange.
package cli

import (
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/arinpro/cwdi/internal/timerange"
)

// MinRefresh is the shortest auto-refresh interval allowed (spec AC15): any
// shorter would make Performance Insights calls, and their cost, too frequent.
const MinRefresh = 30 * time.Second

// Options is a validated command line.
type Options struct {
	// Profile is the AWS shared-config profile; empty means the SDK default.
	Profile string
	// Region is the AWS region; empty means the SDK default chain decides.
	Region string
	// Instance opens this DB instance's view directly; empty shows the list.
	Instance string
	// Range is the starting time range: a relative window (--window), or a
	// fixed range (--from and --to).
	Range timerange.Range
	// UTC shows and reads times in UTC instead of the local zone (--utc).
	UTC bool
	// Refresh is the auto-refresh interval; zero means off.
	Refresh time.Duration
	// BlockCharts draws Telemetry's charts in block characters instead of
	// Braille (--charts blocks), for fonts without Braille (R3 spec T7).
	BlockCharts bool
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

// Env is what Parse needs from outside: the clock, to refuse a --to in the
// future, and the local zone, to read times written without an offset.
type Env struct {
	// Now is the current time.
	Now func() time.Time
	// Local is the zone times are read in without --utc.
	Local *time.Location
}

// Parse parses args (without the program name) into Options. Every invalid
// input returns a *UsageError. Parse writes nothing: reporting is the
// caller's job.
func Parse(args []string, env Env) (Options, error) {
	var (
		o              Options
		window         string
		from, to       string
		refresh        string
		charts         = "braille"
		help, helpLong bool
	)
	fs := flag.NewFlagSet("cwdi", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // the flag package would print its own copy of the error
	fs.StringVar(&o.Profile, "profile", "", "")
	fs.StringVar(&o.Region, "region", "", "")
	fs.StringVar(&o.Instance, "instance", "", "")
	fs.StringVar(&window, "window", "", "")
	fs.StringVar(&from, "from", "", "")
	fs.StringVar(&to, "to", "", "")
	fs.BoolVar(&o.UTC, "utc", false, "")
	// A string, not fs.Duration, so the error can name the rule.
	fs.StringVar(&refresh, "refresh", "", "")
	fs.StringVar(&charts, "charts", charts, "")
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

	// Which flags were given, not just their values: an empty --window is
	// an error, not the default.
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	r, err := parseRange(rangeFlags{window, from, to, set}, o.UTC, env)
	if err != nil {
		return Options{}, err
	}
	o.Range = r

	switch charts {
	case "braille":
	case "blocks":
		o.BlockCharts = true
	default:
		return Options{}, &UsageError{Msg: fmt.Sprintf("--charts %q: must be braille or blocks", charts)}
	}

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

// rangeFlags are the range flags' values, and which flags were given.
type rangeFlags struct {
	window, from, to string
	set              map[string]bool
}

// parseRange turns --window, --from and --to into the starting range
// (spec B2, B3). Retention isn't checked here: only the listing knows it,
// so the view checks it when it opens (B6).
func parseRange(f rangeFlags, utc bool, env Env) (timerange.Range, error) {
	window, from, to := f.window, f.from, f.to
	if !f.set["from"] && !f.set["to"] {
		if !f.set["window"] {
			return timerange.Relative(timerange.Default), nil
		}
		span, err := timerange.ParseWindow(window)
		if err != nil {
			return timerange.Range{}, &UsageError{Msg: "--window " + err.Error()}
		}
		return timerange.Relative(span), nil
	}
	switch {
	case !f.set["from"] || !f.set["to"]:
		return timerange.Range{}, &UsageError{Msg: "--from and --to go together: give both"}
	case f.set["window"]:
		return timerange.Range{}, &UsageError{Msg: "--window can't be used with --from and --to"}
	}
	loc := env.Local
	if utc {
		loc = time.UTC
	}
	start, err := timerange.ParseTime(from, loc)
	if err != nil {
		return timerange.Range{}, &UsageError{Msg: "--from " + err.Error()}
	}
	end, err := timerange.ParseTime(to, loc)
	if err != nil {
		return timerange.Range{}, &UsageError{Msg: "--to " + err.Error()}
	}
	switch {
	case !start.Before(end):
		return timerange.Range{}, &UsageError{Msg: "--from must be before --to"}
	case end.After(env.Now()):
		return timerange.Range{}, &UsageError{Msg: "--to is in the future"}
	}
	return timerange.Fixed(start, end), nil
}

// Usage writes the --help text to w.
func Usage(w io.Writer) {
	// Errors writing help text have nowhere useful to go.
	_, _ = fmt.Fprintf(w, `cwdi: a read-only terminal UI for AWS CloudWatch Database Insights.

Usage:
  cwdi [--profile NAME] [--region REGION] [--instance ID]
       [--window DURATION | --from TIME --to TIME] [--utc] [--refresh DURATION]
       [--charts braille|blocks]
  cwdi --version
  cwdi --help

Flags:
  --profile NAME      AWS shared config profile (default: the SDK default chain)
  --region REGION     AWS region (default: the SDK default chain)
  --instance ID       open this DB instance's view directly, skipping the list
  --window DURATION   starting window back from now: 1 to 9999 of m, h, d or w,
                      such as 30m, 3h or 2w (default 3h)
  --from TIME         start of a fixed range, with --to: YYYY/MM/DD hh:mm:ss or
                      RFC 3339 (2026-12-18T14:00:00Z); without an offset, local time
  --to TIME           end of a fixed range, not in the future
  --utc               read and show times in UTC instead of local time
  --refresh DURATION  auto-refresh interval, at least %s (default: off;
                      press a to turn it on, r to refresh)
  --charts MODE       how Telemetry draws its charts: braille (default) or
                      blocks, for fonts without Braille
  --version           print version information and exit
  --help, -h          print this help and exit

cwdi only reads from AWS; it never changes anything.
`, MinRefresh)
}
