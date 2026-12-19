# Architecture

cwdi is a single binary with no server and no persistent state. The R1
spec ([specs/cwdi-load-and-top-sql.md](specs/cwdi-load-and-top-sql.md))
describes its behaviour; the ADRs in [adr/](adr/) record why it's built
this way.

```mermaid
flowchart LR
  main[cmd/cwdi\nrun] --> cli[internal/cli\nflags and window presets]
  main --> ver[internal/version\nbuild info]
  main --> tui[internal/tui\nBubble Tea UI]
  main --> aws[internal/aws\nread-only AWS access]
  main --> clip
  tui --> aws
  tui --> chart[internal/tui/chart\nload chart as text]
  tui --> san[internal/tui/sanitize\nsafe terminal text]
  tui --> clip[internal/tui/clipboard\ncopy]
  aws -. allow-listed reads .-> AWS[(RDS, Performance Insights, EC2)]
```

`main` builds the AWS clients and the clipboard and hands them to the UI,
so the UI depends on interfaces it can be tested with.

## Packages
- **`cmd/cwdi`**: `main` only wires things; `run(args, stdout, stderr)`
  returns the exit code, so tests drive it without `os.Exit`. Exit codes:
  0 for a normal quit, 1 for a runtime error, 2 for a usage error.
- **`internal/cli`**: parses and validates the command line into
  `cli.Options`. Every invalid input is a `*cli.UsageError`. It also holds
  the window presets (AC7), which the TUI reuses.
- **`internal/version`**: build info set with `-ldflags`.
- **`internal/aws`** (ADR 0009): the only package that imports the AWS
  SDK. Each service client gets an allow-list middleware that refuses any
  operation not on the list before signing. Callers see narrow read-only
  interfaces and typed errors. `internal/aws/awstest` is a fake of those
  interfaces for the UI's tests.
- **`internal/tui`** (ADR 0008): the Bubble Tea model and views, and the
  only package that imports Bubble Tea. Fetches run as commands with
  cancellable contexts, so the UI never blocks on AWS.
- **`internal/tui/chart`**: draws the load chart as text (stacked waits
  against the vCPU line); pure functions, no Bubble Tea.
- **`internal/tui/sanitize`**: makes every string from AWS safe to draw:
  control and escape sequences, invalid UTF-8.
- **`internal/tui/clipboard`** (ADR 0011): copies SQL text to the
  clipboard through a local tool on its standard input, or asks the
  terminal to set it (OSC 52) over SSH or when no local tool is found. The
  only package that runs programs.

## Decisions
See [adr/](adr/). ADR 0007 retired the service template's ADRs; 0008–0012
cover the TUI library, read-only enforcement, the vCPU source, clipboard
copy and the AWS test strategy.
