package main

import (
	"strings"
	"testing"
)

func runArgs(args ...string) (code int, stdout, stderr string) {
	var out, errOut strings.Builder
	code = run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestRunVersionPrintsBuildInfoAndExits0(t *testing.T) {
	code, stdout, stderr := runArgs("--version")
	if code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	// Tests run without -ldflags, so the version values are the defaults.
	if want := "cwdi dev (commit none, built unknown)\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

func TestRunHelpPrintsUsageAndExits0(t *testing.T) {
	for _, arg := range []string{"--help", "-h"} {
		code, stdout, stderr := runArgs(arg)
		if code != 0 {
			t.Errorf("%s: exit code = %d, want 0", arg, code)
		}
		if !strings.Contains(stdout, "Usage:") || !strings.Contains(stdout, "--window") {
			t.Errorf("%s: stdout = %q, want the usage text", arg, stdout)
		}
		if stderr != "" {
			t.Errorf("%s: stderr = %q, want empty", arg, stderr)
		}
	}
}

func TestRunBadFlagExits2WithMessageOnStderr(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string // in stderr
	}{
		{"unknown window", []string{"--window", "2h"}, `cwdi: --window "2h": must be one of`},
		{"refresh too short", []string{"--refresh", "5s"}, "cwdi: --refresh 5s: must be at least 30s"},
		{"unknown flag", []string{"--nope"}, "cwdi: flag provided but not defined: -nope"},
		{"positional argument", []string{"db-1"}, `cwdi: unexpected argument "db-1"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := runArgs(tc.args...)
			if code != 2 {
				t.Errorf("exit code = %d, want 2", code)
			}
			if !strings.Contains(stderr, tc.want) {
				t.Errorf("stderr = %q, want it to contain %q", stderr, tc.want)
			}
			if !strings.Contains(stderr, "cwdi --help") {
				t.Errorf("stderr = %q, want a pointer to cwdi --help", stderr)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
		})
	}
}

func TestRunValidFlagsExits1UntilTUIExists(t *testing.T) {
	code, stdout, stderr := runArgs("--window", "15m")
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "the terminal UI isn't built yet") {
		t.Errorf("stderr = %q, want the not-built-yet message", stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
}
