//go:build integration

// Package integration tests the real cwdi binary, built with the race
// detector: its flags, exit codes and output (spec section 4). Run with
// make test-integration. Milestone M2 adds AWS Emulator tests here
// (ADR 0012).
package integration

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// binary is the cwdi binary built once by TestMain.
var binary string

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	dir, err := os.MkdirTemp("", "integration")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)
	binary = filepath.Join(dir, "cwdi")
	build := exec.Command("go", "build", "-race", "-o", binary, "../../cmd/cwdi")
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "build cwdi:", err)
		return 1
	}
	return m.Run()
}

// cwdi runs the binary with args and an empty environment, so nothing from
// the developer's AWS setup leaks in, and returns its exit code and output.
func cwdi(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Env = []string{}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exitErr):
		code = exitErr.ExitCode()
	default:
		t.Fatalf("run cwdi %q: %v", args, err)
	}
	return code, out.String(), errOut.String()
}

func TestVersionPrintsBuildInfoAndExits0(t *testing.T) {
	code, stdout, stderr := cwdi(t, "--version")
	if code != 0 || !strings.HasPrefix(stdout, "cwdi ") || stderr != "" {
		t.Errorf("cwdi --version = (%d, %q, %q), want (0, \"cwdi ...\", \"\")", code, stdout, stderr)
	}
}

func TestHelpPrintsUsageAndExits0(t *testing.T) {
	code, stdout, stderr := cwdi(t, "--help")
	if code != 0 || !strings.Contains(stdout, "Usage:") || stderr != "" {
		t.Errorf("cwdi --help = (%d, %q, %q), want (0, usage, \"\")", code, stdout, stderr)
	}
}

func TestBadFlagExits2WithMessageOnStderr(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--window", "2h"}, `--window "2h": must be one of`},
		{[]string{"--refresh", "5s"}, "--refresh 5s: must be at least 30s"},
		{[]string{"--nope"}, "flag provided but not defined"},
	} {
		code, stdout, stderr := cwdi(t, tc.args...)
		if code != 2 || !strings.Contains(stderr, tc.want) || stdout != "" {
			t.Errorf("cwdi %q = (%d, %q, %q), want (2, \"\", containing %q)", tc.args, code, stdout, stderr, tc.want)
		}
	}
}

func TestValidFlagsExit1UntilTUIExists(t *testing.T) {
	code, stdout, stderr := cwdi(t, "--window", "15m")
	if code != 1 || !strings.Contains(stderr, "isn't built yet") || stdout != "" {
		t.Errorf("cwdi --window 15m = (%d, %q, %q), want (1, \"\", not-built-yet)", code, stdout, stderr)
	}
}
