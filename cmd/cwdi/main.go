// Command cwdi is a read-only terminal UI for AWS CloudWatch Database
// Insights. See README.md and docs/specs/cwdi-load-and-top-sql.md.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"golang.org/x/term"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/cli"
	"github.com/arinpro/cwdi/internal/tui"
	"github.com/arinpro/cwdi/internal/tui/clipboard"
	"github.com/arinpro/cwdi/internal/version"
)

// Exit codes (spec section 4; public under COMPATIBILITY.md).
const (
	exitOK      = 0
	exitRuntime = 1
	exitUsage   = 2
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// deps are run's effects on the terminal, injected so tests need none.
type deps struct {
	// isTerminal reports whether w is an interactive terminal.
	isTerminal func(w io.Writer) bool
	// startUI runs the UI until the user quits.
	startUI func(ctx context.Context, c tui.Config) error
}

// run holds the program so tests can drive it without os.Exit. It returns
// the process exit code.
func run(args []string, stdout, stderr io.Writer) int {
	return runWith(args, stdout, stderr, deps{
		isTerminal: isTerminal,
		startUI: func(ctx context.Context, c tui.Config) error {
			return tui.Run(ctx, c)
		},
	})
}

// location is the zone times are shown and read in: UTC with --utc, else
// the local zone.
func location(utc bool) *time.Location {
	if utc {
		return time.UTC
	}
	return time.Local
}

// isTerminal reports whether w is a terminal. The standard library can't
// tell: os.ModeCharDevice is true for /dev/null as well.
func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

func runWith(args []string, stdout, stderr io.Writer, d deps) int {
	// main is where the real clock and zone are injected.
	opts, err := cli.Parse(args, cli.Env{Now: time.Now, Local: time.Local})
	if err != nil {
		if ue, ok := errors.AsType[*cli.UsageError](err); ok {
			fmt.Fprintf(stderr, "cwdi: %s\nRun 'cwdi --help' for usage.\n", ue.Msg)
			return exitUsage
		}
		fmt.Fprintf(stderr, "cwdi: %v\n", err)
		return exitRuntime
	}

	switch {
	case opts.Help:
		cli.Usage(stdout)
		return exitOK
	case opts.Version:
		v := version.Get()
		fmt.Fprintf(stdout, "cwdi %s (commit %s, built %s)\n", v.Version, v.Commit, v.Date)
		return exitOK
	}

	// Loading the AWS config reads only the environment and files. A
	// missing region (AC1) or a broken profile is a config error: exit 2.
	ctx := context.Background()
	session, err := aws.Open(ctx, aws.Settings{Profile: opts.Profile, Region: opts.Region})
	if err != nil {
		fmt.Fprintf(stderr, "cwdi: %v\n", err)
		return exitUsage
	}

	// After --help, --version and every config check, so those work
	// without a terminal (spec section 4).
	if !d.isTerminal(stdout) {
		fmt.Fprintln(stderr, "cwdi needs an interactive terminal") // the spec's wording, which names cwdi
		return exitUsage
	}

	// The UI restores the terminal before it returns, so the error, a
	// recovered panic included (F15), prints on a usable shell.
	if err := d.startUI(ctx, tui.Config{
		Instances: session.Instances(),
		Insights:  session.Insights(),
		VCPUs:     session.VCPUs(),
		Now:       time.Now, // main is where the real clock is injected
		Region:    session.Region(),
		Profile:   session.Profile(),
		Endpoint:  session.Endpoint(),
		Range:     opts.Range,
		Location:  location(opts.UTC),
		Instance:  opts.Instance,
		Refresh:   opts.Refresh,
		Copier:    clipboard.New(os.Getenv), // only the clipboard package runs programs (ADR 0011)
	}); err != nil {
		fmt.Fprintf(stderr, "cwdi: %v\n", err)
		return exitRuntime
	}
	return exitOK
}
