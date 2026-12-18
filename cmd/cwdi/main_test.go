package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// isolateAWS points the AWS SDK at empty config files and clears the AWS
// environment, so the developer's own setup can't change a test's result.
func isolateAWS(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, kv := range [][2]string{{"AWS_CONFIG_FILE", "config"}, {"AWS_SHARED_CREDENTIALS_FILE", "credentials"}} {
		path := filepath.Join(dir, kv[1])
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv(kv[0], path)
	}
	for _, k := range []string{"AWS_REGION", "AWS_DEFAULT_REGION", "AWS_PROFILE", "AWS_DEFAULT_PROFILE", "AWS_ENDPOINT_URL"} {
		t.Setenv(k, "")
	}
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
}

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
	isolateAWS(t)
	t.Setenv("AWS_REGION", "us-east-1")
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

func TestRunWithNoRegionExits2WithMessage(t *testing.T) {
	isolateAWS(t)
	code, stdout, stderr := runArgs("--window", "15m")
	if code != 2 {
		t.Errorf("exit code = %d, want 2 (AC1)", code)
	}
	if want := "cwdi: no AWS region: set --region or AWS_REGION\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
}

func TestRunRegionFlagSatisfiesTheRegionCheck(t *testing.T) {
	isolateAWS(t)
	if code, _, stderr := runArgs("--region", "eu-west-1"); code != 1 || strings.Contains(stderr, "no AWS region") {
		t.Errorf("exit %d, stderr %q; want past the region check", code, stderr)
	}
}

func TestRunWithUnknownProfileExits2(t *testing.T) {
	isolateAWS(t)
	code, stdout, stderr := runArgs("--profile", "nope", "--region", "us-east-1")
	if code != 2 {
		t.Errorf("exit code = %d, want 2 for a config error", code)
	}
	if !strings.Contains(stderr, "nope") || stdout != "" {
		t.Errorf("stdout %q, stderr %q; want stderr naming the profile", stdout, stderr)
	}
}
