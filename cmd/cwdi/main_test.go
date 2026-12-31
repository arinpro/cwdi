package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arinpro/cwdi/internal/tui"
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
		{"malformed window", []string{"--window", "2x"}, `cwdi: --window "2x" isn't <1-9999><m|h|d|w>`},
		{"only --from", []string{"--from", "2026/12/18 14:00:00"}, "cwdi: --from and --to go together"},
		{"--window with a range", []string{"--window", "1h", "--from", "2026/12/18 14:00:00", "--to", "2026/12/18 15:00:00"}, "cwdi: --window can't be used with --from and --to"},
		{"start not before end", []string{"--from", "2026/12/18 15:00:00", "--to", "2026/12/18 14:00:00"}, "cwdi: --from must be before --to"},
		{"end in the future", []string{"--from", "2026/12/18 14:00:00", "--to", "9998/12/18 15:00:00"}, "cwdi: --to is in the future"},
		{"malformed time", []string{"--from", "yesterday", "--to", "2026/12/18 15:00:00"}, `cwdi: --from "yesterday" isn't`},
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

func TestRunWithoutTerminalExits2WithMessage(t *testing.T) {
	isolateAWS(t)
	t.Setenv("AWS_REGION", "us-east-1")
	code, stdout, stderr := runArgs("--window", "15m")
	if code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
	if want := "cwdi needs an interactive terminal\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
}

// fakeUI records the Config the UI was started with and returns err.
type fakeUI struct {
	started bool
	cfg     tui.Config
	err     error
}

func (f *fakeUI) start(_ context.Context, c tui.Config) error {
	f.started, f.cfg = true, c
	return f.err
}

func runOnTerminal(ui *fakeUI, args ...string) (code int, stdout, stderr string) {
	var out, errOut strings.Builder
	code = runWith(args, &out, &errOut, deps{
		isTerminal: func(io.Writer) bool { return true },
		startUI:    ui.start,
	})
	return code, out.String(), errOut.String()
}

func TestRunStartsUIOnTerminalAndExits0(t *testing.T) {
	isolateAWS(t)
	t.Setenv("AWS_ENDPOINT_URL", "https://127.0.0.1:9297")
	ui := &fakeUI{}
	code, stdout, stderr := runOnTerminal(ui, "--region", "eu-west-1", "--window", "15m")
	if code != 0 || stdout != "" || stderr != "" {
		t.Errorf("run = (%d, %q, %q), want (0, \"\", \"\")", code, stdout, stderr)
	}
	if !ui.started {
		t.Fatal("the UI wasn't started")
	}
	c := ui.cfg
	if c.Region != "eu-west-1" || c.Profile != "" || c.Endpoint != "https://127.0.0.1:9297" || c.Range.Name() != "15m" || c.Instances == nil {
		t.Errorf("UI config = %+v, want region eu-west-1, no profile, the endpoint override, window 15m and instances", c)
	}
	if c.Location != time.Local || c.UTC {
		t.Errorf("UI zone = %v, UTC %v, want local without --utc", c.Location, c.UTC)
	}
}

func TestRunPassesInstanceWindowRefreshToUI(t *testing.T) {
	isolateAWS(t)
	ui := &fakeUI{}
	code, _, stderr := runOnTerminal(ui, "--region", "eu-west-1", "--instance", "db-1", "--window", "6h", "--refresh", "45s", "--charts", "blocks")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	c := ui.cfg
	if c.Instance != "db-1" || c.Range.Name() != "6h" || c.Refresh != 45*time.Second {
		t.Errorf("UI config: instance %q, window %q, refresh %v; want db-1, 6h, 45s", c.Instance, c.Range.Name(), c.Refresh)
	}
	if !c.BlockCharts {
		t.Error("UI config: BlockCharts false, want --charts blocks passed on (R3 spec T7)")
	}
	if c.Insights == nil || c.VCPUs == nil || c.CloudWatch == nil || c.Events == nil || c.Now == nil {
		t.Errorf("UI config lacks the view's readers or clock: %+v", c)
	}
	if cp := c.Copier; cp.Env == nil || cp.LookPath == nil || cp.Run == nil {
		t.Errorf("UI config lacks a working copier for y: %+v", cp)
	}
}

func TestRunPassesFixedRangeAndUTCToUI(t *testing.T) {
	isolateAWS(t)
	ui := &fakeUI{}
	code, _, stderr := runOnTerminal(ui, "--region", "eu-west-1", "--utc", "--from", "2026/12/18 14:00:00", "--to", "2026-12-18T15:00:00")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	c := ui.cfg
	from := time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)
	if !c.Range.IsFixed() || !c.Range.From.Equal(from) || c.Range.Length() != time.Hour {
		t.Errorf("UI range = %+v, want 14:00 to 15:00 UTC, fixed", c.Range)
	}
	if c.Location != time.Local || !c.UTC {
		t.Errorf("UI zone = %v, UTC %v, want UTC chosen, local to switch back to, with --utc", c.Location, c.UTC)
	}
}

func TestRunReportsUIErrorAndExits1(t *testing.T) {
	isolateAWS(t)
	ui := &fakeUI{err: errors.New("program experienced a panic")}
	code, stdout, stderr := runOnTerminal(ui, "--region", "eu-west-1")
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if want := "cwdi: program experienced a panic\n"; stderr != want || stdout != "" {
		t.Errorf("stdout %q, stderr %q; want stderr %q", stdout, stderr, want)
	}
}

func TestRunChecksTerminalOnlyAfterConfig(t *testing.T) {
	isolateAWS(t)
	ui := &fakeUI{}
	var out, errOut strings.Builder
	checked := false
	code := runWith([]string{"--window", "15m"}, &out, &errOut, deps{
		isTerminal: func(io.Writer) bool { checked = true; return false },
		startUI:    ui.start,
	})
	if code != 2 || !strings.Contains(errOut.String(), "no AWS region") || checked || ui.started {
		t.Errorf("run = %d, stderr %q, terminal checked %v, UI started %v; want the region error first", code, errOut.String(), checked, ui.started)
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
	// Past the region check, the next stop is the terminal check.
	if code, _, stderr := runArgs("--region", "eu-west-1"); !strings.Contains(stderr, "interactive terminal") {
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
