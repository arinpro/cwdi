// Package clipboard copies text to the user's clipboard (ADR 0011).
//
// In a local session it runs the first native tool found, with the text
// on stdin and no shell. Over SSH, with no tool, or when the tool fails,
// it leaves the copy to the terminal: Copy returns OSC52, and the caller
// sends the text through its own output, so the request can't interleave
// with a frame being drawn. This package never writes to the terminal.
package clipboard

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// toolTimeout bounds a native tool's run (spec AC14).
const toolTimeout = 2 * time.Second

// waitDelay is how long RunTool waits, once the tool is killed or has
// exited, for its stdin copy to finish before giving up on it.
const waitDelay = 500 * time.Millisecond

// maxOSC52 is the most text sent as OSC 52: terminals drop or truncate
// larger requests, so a bigger copy is refused rather than half-sent.
const maxOSC52 = 100 * 1024

// Outcome says what Copy did.
type Outcome int

const (
	// Copied means a native tool took the text and exited 0.
	Copied Outcome = iota
	// OSC52 means the caller must send the text to the terminal as an
	// OSC 52 request; whether the terminal honours it can't be known.
	OSC52
	// Refused means nothing was copied; Result.Reason says why.
	Refused
)

// Result is what Copy did, and why when it copied nothing.
type Result struct {
	// Outcome is Copied, OSC52 or Refused.
	Outcome Outcome
	// Reason explains a refusal for the user. It never holds the text.
	Reason string
}

// Copier copies text to the clipboard. Every field must be set; main
// passes os.Getenv, exec.LookPath and RunTool, and tests pass fakes.
type Copier struct {
	// Env reads an environment variable.
	Env func(key string) string
	// LookPath finds a tool on PATH. A hostile PATH is accepted as the
	// user's own configuration (ADR 0011's threat model row).
	LookPath func(name string) (string, error)
	// Run runs the tool at path with args, the text on stdin. It must not
	// use a shell, and must return when ctx is done.
	Run func(ctx context.Context, path string, args []string, stdin string) error
}

// tool is a native clipboard command and the arguments that make it read
// the clipboard text from stdin.
type tool struct {
	name string
	args []string
}

// Copy copies text. Locally it runs only the first tool found, waiting
// at most 2 s; it falls back to OSC 52 when that tool fails, when none is
// found, and always over SSH, where a local tool would fill the remote
// machine's clipboard.
func (c Copier) Copy(ctx context.Context, text string) Result {
	if !c.remote() {
		if t, path, ok := c.find(); ok {
			ctx, cancel := context.WithTimeout(ctx, toolTimeout)
			err := c.Run(ctx, path, t.args, text)
			cancel()
			if err == nil {
				return Result{Outcome: Copied}
			}
		}
	}
	switch {
	case c.Env("TERM_PROGRAM") == "Apple_Terminal":
		return Result{Outcome: Refused, Reason: "can't copy: Terminal.app ignores OSC 52 and no clipboard tool worked"}
	case len(text) > maxOSC52:
		return Result{Outcome: Refused, Reason: "can't copy: over 100 KB is too much to send to the terminal (OSC 52)"}
	}
	return Result{Outcome: OSC52}
}

// remote reports whether cwdi runs over SSH.
func (c Copier) remote() bool {
	return c.Env("SSH_TTY") != "" || c.Env("SSH_CONNECTION") != ""
}

// find returns the first native tool on PATH that fits the session.
func (c Copier) find() (tool, string, bool) {
	tools := []tool{{name: "pbcopy"}}
	if c.Env("WAYLAND_DISPLAY") != "" {
		tools = append(tools, tool{name: "wl-copy"})
	}
	if c.Env("DISPLAY") != "" {
		tools = append(tools,
			tool{name: "xclip", args: []string{"-selection", "clipboard"}},
			tool{name: "xsel", args: []string{"--clipboard", "--input"}})
	}
	for _, t := range tools {
		if path, err := c.LookPath(t.name); err == nil {
			return t, path, true
		}
	}
	return tool{}, "", false
}

// RunTool runs a clipboard tool without a shell, with stdin as its input.
// Its stdout and stderr stay nil, so they go to /dev/null: xclip, xsel and
// wl-copy leave a child serving the selection, and with a pipe Wait would
// block on that child until the deadline. WaitDelay caps the wait for the
// stdin copy once the tool is killed or has exited.
func RunTool(ctx context.Context, path string, args []string, stdin string) error {
	cmd := exec.CommandContext(ctx, path, args...) //nolint:gosec // G204: path comes from LookPath of a fixed tool name, args are constants; no data reaches them
	cmd.Stdin = strings.NewReader(stdin)
	cmd.WaitDelay = waitDelay
	return cmd.Run()
}
