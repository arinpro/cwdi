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

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/cli"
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

// run holds the program so tests can drive it without os.Exit. It returns
// the process exit code.
func run(args []string, stdout, stderr io.Writer) int {
	opts, err := cli.Parse(args)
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
	if _, err := aws.Open(context.Background(), aws.Settings{
		Profile: opts.Profile, Region: opts.Region, Now: time.Now,
	}); err != nil {
		fmt.Fprintf(stderr, "cwdi: %v\n", err)
		return exitUsage
	}

	// Milestone M3 replaces this with the terminal check and the TUI.
	fmt.Fprintln(stderr, "cwdi: the terminal UI isn't built yet")
	return exitRuntime
}
