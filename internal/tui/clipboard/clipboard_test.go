package clipboard

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeTools records what Copy runs, without running anything.
type fakeTools struct {
	env   map[string]string
	found map[string]bool // tool name → on PATH
	fail  map[string]bool // tool name → exits non-zero
	ran   []string        // "name arg1 arg2"
	stdin []string
	dead  []bool // whether each run had a deadline within the timeout
}

func (f *fakeTools) copier() Copier {
	return Copier{
		Env: func(k string) string { return f.env[k] },
		LookPath: func(name string) (string, error) {
			if f.found[name] {
				return "/fake/bin/" + name, nil
			}
			return "", errors.New("not found")
		},
		Run: func(ctx context.Context, path string, args []string, stdin string) error {
			name := filepath.Base(path)
			f.ran = append(f.ran, strings.Join(append([]string{name}, args...), " "))
			f.stdin = append(f.stdin, stdin)
			d, ok := ctx.Deadline()
			f.dead = append(f.dead, ok && time.Until(d) <= toolTimeout)
			if f.fail[name] {
				return errors.New("exit status 1")
			}
			return nil
		},
	}
}

func TestCopyRunsTheFirstToolFoundLocally(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		found   []string
		wantRun string
	}{
		{"macOS", nil, []string{"pbcopy", "xclip"}, "pbcopy"},
		{"pbcopy before every other tool", map[string]string{"WAYLAND_DISPLAY": "w", "DISPLAY": ":0"}, []string{"pbcopy", "wl-copy", "xclip", "xsel"}, "pbcopy"},
		{"Wayland", map[string]string{"WAYLAND_DISPLAY": "wayland-0", "DISPLAY": ":0"}, []string{"wl-copy", "xclip"}, "wl-copy"},
		{"X11 with xclip", map[string]string{"DISPLAY": ":0"}, []string{"xclip", "xsel"}, "xclip -selection clipboard"},
		{"X11 with xsel only", map[string]string{"DISPLAY": ":0"}, []string{"xsel"}, "xsel --clipboard --input"},
		{"wl-copy missing falls to X11", map[string]string{"WAYLAND_DISPLAY": "w", "DISPLAY": ":0"}, []string{"xclip"}, "xclip -selection clipboard"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeTools{env: tc.env, found: map[string]bool{}}
			for _, n := range tc.found {
				f.found[n] = true
			}
			got := f.copier().Copy(context.Background(), "SELECT 1")
			if got.Outcome != Copied {
				t.Fatalf("Copy() = %+v, want Copied", got)
			}
			if !slices.Equal(f.ran, []string{tc.wantRun}) {
				t.Errorf("ran %q, want only %q", f.ran, tc.wantRun)
			}
			if f.stdin[0] != "SELECT 1" {
				t.Errorf("stdin = %q, want the text", f.stdin[0])
			}
			if !f.dead[0] {
				t.Errorf("the tool ran without a %v deadline", toolTimeout)
			}
		})
	}
}

func TestCopySendsOSC52WhenNoToolCopies(t *testing.T) {
	tests := []struct {
		name  string
		env   map[string]string
		found []string
		fail  []string
		ran   int
	}{
		{"over SSH (SSH_TTY)", map[string]string{"SSH_TTY": "/dev/pts/1"}, []string{"pbcopy"}, nil, 0},
		{"over SSH (SSH_CONNECTION)", map[string]string{"SSH_CONNECTION": "10.0.0.1 22 10.0.0.2 22"}, []string{"pbcopy"}, nil, 0},
		{"no tool found", nil, nil, nil, 0},
		{"X11 tool but no display", nil, []string{"xclip", "xsel", "wl-copy"}, nil, 0},
		{"the tool fails", nil, []string{"pbcopy"}, []string{"pbcopy"}, 1},
		{"only the first tool is tried", map[string]string{"WAYLAND_DISPLAY": "w", "DISPLAY": ":0"}, []string{"wl-copy", "xclip"}, []string{"wl-copy"}, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeTools{env: tc.env, found: map[string]bool{}, fail: map[string]bool{}}
			for _, n := range tc.found {
				f.found[n] = true
			}
			for _, n := range tc.fail {
				f.fail[n] = true
			}
			if got := f.copier().Copy(context.Background(), "SELECT 1"); got.Outcome != OSC52 {
				t.Fatalf("Copy() = %+v, want OSC52", got)
			}
			if len(f.ran) != tc.ran {
				t.Errorf("ran %q, want %d tool runs", f.ran, tc.ran)
			}
		})
	}
}

func TestCopyAbandonedByTheCallerSendsNothing(t *testing.T) {
	f := &fakeTools{found: map[string]bool{"pbcopy": true}}
	c := f.copier()
	ctx, cancel := context.WithCancel(context.Background())
	run := c.Run
	c.Run = func(rctx context.Context, path string, args []string, stdin string) error {
		cancel() // the user leaves the view while the tool runs
		_ = run(rctx, path, args, stdin)
		return errors.New("signal: killed")
	}
	got := c.Copy(ctx, "SELECT 1")
	if got.Outcome != Refused {
		t.Fatalf("Copy() = %+v after the caller cancelled, want Refused: nothing may be sent", got)
	}
}

func TestCopyAfterTheCallerGaveUpSendsNothing(t *testing.T) {
	tests := []struct {
		name  string
		env   map[string]string
		found []string
	}{
		{"over SSH", map[string]string{"SSH_TTY": "/dev/pts/1"}, nil},
		{"no tool found", nil, nil},
		{"a local tool", nil, []string{"pbcopy"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeTools{env: tc.env, found: map[string]bool{}}
			for _, n := range tc.found {
				f.found[n] = true
			}
			c := f.copier()
			c.Run = func(ctx context.Context, _ string, _ []string, _ string) error { return ctx.Err() }
			ctx, cancel := context.WithCancel(context.Background())
			cancel() // the user left the view before the copy ran
			if got := c.Copy(ctx, "SELECT 1"); got.Outcome != Refused {
				t.Fatalf("Copy() = %+v with its context done, want Refused: nothing may be sent", got)
			}
		})
	}
}

func TestCopyRefusesWhatOSC52CantCarry(t *testing.T) {
	big := strings.Repeat("x", maxOSC52+1)
	tests := []struct {
		name   string
		env    map[string]string
		found  []string
		text   string
		want   Outcome
		reason string
	}{
		{"Terminal.app needs OSC 52", map[string]string{"TERM_PROGRAM": "Apple_Terminal"}, nil, "SELECT 1", Refused, "Terminal.app"},
		{"Terminal.app with pbcopy copies", map[string]string{"TERM_PROGRAM": "Apple_Terminal"}, []string{"pbcopy"}, "SELECT 1", Copied, ""},
		{"over 100 KB needs OSC 52", map[string]string{"SSH_TTY": "x"}, nil, big, Refused, "100 KB"},
		{"exactly 100 KB is sent", map[string]string{"SSH_TTY": "x"}, nil, big[1:], OSC52, ""},
		{"over 100 KB with a tool copies", nil, []string{"pbcopy"}, big, Copied, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeTools{env: tc.env, found: map[string]bool{}}
			for _, n := range tc.found {
				f.found[n] = true
			}
			got := f.copier().Copy(context.Background(), tc.text)
			if got.Outcome != tc.want || !strings.Contains(got.Reason, tc.reason) {
				t.Fatalf("Copy() = {%v %q}, want %v with a reason naming %q", got.Outcome, got.Reason, tc.want, tc.reason)
			}
			if got.Outcome == Refused && strings.Contains(got.Reason, tc.text) {
				t.Error("the reason holds the text: SQL must never reach a message (AC20)")
			}
		})
	}
}

// script writes an executable shell script into dir and returns its path.
func script(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRunToolPassesTextOnStdinOnly(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	tool := script(t, dir, "tool", `printf '%s|' "$#" > "`+out+`"; cat >> "`+out+`"`+"\n")
	if err := runTool(context.Background(), tool, nil, "SELECT 'x';"); err != nil {
		t.Fatalf("runTool() error = %v", err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b); got != "0|SELECT 'x';" {
		t.Errorf("the tool saw %q, want no arguments and the text on stdin", got)
	}
}

// TestRunToolReturnsWhileAForkedChildRuns is AC14's forking fake: xclip,
// xsel and wl-copy leave a child serving the selection. With its output
// on a pipe, Wait would block on that child until the timeout.
func TestRunToolReturnsWhileAForkedChildRuns(t *testing.T) {
	tool := script(t, t.TempDir(), "forks", "cat > /dev/null\nsleep 5 &\nexit 0\n")
	start := time.Now()
	if err := runTool(context.Background(), tool, nil, "SELECT 1"); err != nil {
		t.Fatalf("runTool() error = %v, want success: the tool exited 0", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("runTool() took %v, waiting on the forked child", d)
	}
}

func TestRunToolStopsAHangingTool(t *testing.T) {
	tool := script(t, t.TempDir(), "hangs", "exec sleep 10\n")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := runTool(ctx, tool, nil, "SELECT 1"); err == nil {
		t.Fatal("runTool() = nil for a tool killed at its deadline")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("runTool() took %v after a 200ms deadline", d)
	}
}

func TestRunToolReportsAFailingTool(t *testing.T) {
	tool := script(t, t.TempDir(), "fails", "cat > /dev/null\nexit 1\n")
	if err := runTool(context.Background(), tool, nil, "SELECT 1"); err == nil {
		t.Fatal("runTool() = nil for a tool that exited 1")
	}
}

// TestRunToolStopsWaitingOnStdinAChildHolds: a tool that exits while its
// child keeps stdin open unread would block the copy into the pipe
// forever; WaitDelay gives up on it.
//
// The script must work in every POSIX shell: dash (Ubuntu's /bin/sh)
// points a background job's stdin at /dev/null before applying <&0, so
// stdin is kept on fd 3 first. The test runs under each shell present.
func TestRunToolStopsWaitingOnStdinAChildHolds(t *testing.T) {
	ran := false
	for _, sh := range []string{"/bin/sh", "/bin/dash", "/bin/bash"} {
		if _, err := os.Stat(sh); err != nil {
			continue
		}
		ran = true
		t.Run(sh, func(t *testing.T) {
			tool := filepath.Join(t.TempDir(), "leaves")
			body := "#!" + sh + "\nexec 3<&0\nsleep 5 <&3 3<&- &\nexit 0\n"
			if err := os.WriteFile(tool, []byte(body), 0o700); err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			err := runTool(context.Background(), tool, nil, strings.Repeat("x", 1<<20))
			if !errors.Is(err, exec.ErrWaitDelay) {
				t.Errorf("runTool() error = %v, want ErrWaitDelay: input the tool never took isn't a copy", err)
			}
			if d := time.Since(start); d > 3*time.Second {
				t.Errorf("runTool() took %v: it waited on stdin the child never read", d)
			}
		})
	}
	if !ran {
		t.Skip("no POSIX shell found")
	}
}

func TestNewUsesThePackagesOwnRunner(t *testing.T) {
	c := New(func(string) string { return "" })
	if c.Env == nil || c.LookPath == nil || c.Run == nil {
		t.Fatalf("New() = %+v, want every field set", c)
	}
}
