# 0011. Clipboard copy

- Status: Accepted
- Amended: 2026-12-18, before merge, after review: how the tool's output is discarded; how OSC 52 reaches the terminal (chosen by the author)
- Date: 2026-12-18
- Deciders: @arinpro
- Spec: [cwdi R1, load and top SQL](../specs/cwdi-load-and-top-sql.md)

## Context
`y` in the SQL detail pane copies the full statement (AC14). The spec says:

- **AC14:** copy via OSC 52. When the terminal is known not to support it,
  or the text is over the size limit, show why and don't claim it copied.
  This ADR decides any fallback.
- **Goal 6 and the threat model:** cwdi writes SQL nowhere but the screen
  and a copy you ask for. Once copied, the text is outside cwdi's control
  (an accepted risk).
- **Platforms:** macOS and Linux, often over SSH into a bastion or jump host.

How OSC 52 behaves:
- The program writes an escape sequence and the *user's* terminal sets its
  clipboard. This works across SSH and inside tmux, which is the only way a
  remote cwdi reaches the local clipboard.
- **There's no acknowledgement:** cwdi can't tell whether it worked.
- **Support varies:**
  - kitty, WezTerm, Alacritty, Ghostty, foot and Windows Terminal support
    it.
  - iTerm2 needs a setting turned on.
  - tmux passes it through only with `set-clipboard on`.
  - macOS Terminal.app doesn't support it.
- Terminals cap the payload, commonly around 100 KB or less.

The local alternatives run a program with the text on stdin:
- **macOS:** `pbcopy`, which is always present.
- **Linux:** `wl-copy` on Wayland, `xclip` or `xsel` on X11, when installed.
- These report success through their exit code, but over SSH they'd set the
  *remote* machine's clipboard, which is useless and misleading.

Running a program is a new capability. With no shell, the text on stdin and
the path resolved by `exec.LookPath`, there's no injection surface, but it's
still a process cwdi starts.

## Options considered
### Option A: Native tool locally, OSC 52 over SSH or as a last resort
When the session is local (no `SSH_TTY` or `SSH_CONNECTION`), use `pbcopy`,
or `wl-copy`, `xclip` or `xsel` when found on `PATH`. Pass the text on stdin
with a 2 s timeout and report "copied" only on exit 0. Over SSH, or when no
tool is found, send OSC 52 and say "sent to terminal (OSC 52)", unless the
terminal is known not to support it or the text is over 100 KB, in which
case say why.
- **Pros:**
  - Confirmed copies in the common local case.
  - Works on Terminal.app.
  - Correct over SSH.
  - The message never claims more than cwdi knows.
- **Cons:**
  - cwdi starts external processes.
  - Detecting SSH is a heuristic: `sudo` or `mosh` can hide it.
  - More code paths to test.
- **Cost to change later:** low; one package behind a `Copier` interface.

### Option B: OSC 52 only
Always send OSC 52. Say "sent to terminal (OSC 52)". Refuse with a reason
for known-unsupported terminals (`TERM_PROGRAM=Apple_Terminal`) and text
over 100 KB. Suggest selecting with the mouse instead.
- **Pros:**
  - No processes started.
  - One path, correct over SSH.
- **Cons:**
  - Never confirmed.
  - Doesn't work on Terminal.app or on tmux without `set-clipboard on`,
    which is the default setup for many macOS users.
- **Cost to change later:** low; A can be added later.

### Option C: OSC 52 and the native tool, always both
Send OSC 52 and also run the native tool when local.
- **Pros:** the best chance that something lands.
- **Cons:**
  - Two writes, and over SSH the remote clipboard gets the text for no
    benefit.
  - The message can't say which one worked.
- **Cost to change later:** low.

## Decision
Option A. Copying goes through a `Copier` in `internal/tui/clipboard`.

**In a local session** (neither `SSH_TTY` nor `SSH_CONNECTION` set), it
uses the first native tool found:
- `pbcopy` on macOS;
- `wl-copy` when `WAYLAND_DISPLAY` is set;
- otherwise `xclip -selection clipboard` or `xsel --clipboard --input` when
  `DISPLAY` is set.

Each tool's path is resolved with `exec.LookPath` and run without a shell.
The text goes on stdin, with a 2 s timeout and no arguments built from
data. The tool's stdout and stderr are left `nil`, so they go to
`/dev/null` rather than through a pipe cwdi reads, and `cmd.WaitDelay` caps
the wait. `xclip`, `xsel` and `wl-copy` leave a child serving the
selection; with a pipe, `Wait` would block on that child until the timeout.
A test uses a fake tool that leaves a background child running. cwdi
reports "copied" only on exit 0. If the tool fails, it falls back to
OSC 52.

**Over SSH, or with no tool found,** cwdi sends OSC 52 and reports "sent to
terminal (OSC 52)". The clipboard package never writes to the terminal: it
returns the OSC 52 request, and `internal/tui` sends it through Bubble
Tea's own output, so it can't interleave with a frame the renderer is
drawing. It refuses, with a reason, when
`TERM_PROGRAM=Apple_Terminal` or when the text is over 100 KB.

B was rejected because it can't copy at all in macOS Terminal.app or in
default tmux, and never confirms success. C was rejected because it writes
twice, sets a useless remote clipboard over SSH, and can't say which write
worked.

## Consequences
- **Easier:**
  - Confirmed copies for the common local case, Terminal.app included.
  - Correct behaviour over SSH.
- **Harder:**
  - cwdi starts external processes. The threat model gains a row: the
    binary is found on `PATH`, so a hostile `PATH` is accepted as user
    configuration, and the text is passed only on stdin.
  - Four code paths to test, through an injected command runner and
    environment.
- **Watch:**
  - Reports of copying to the wrong clipboard when SSH detection misses, as
    with `sudo -E`, `mosh` or nested shells.
  - Terminals that need a different size cap.
