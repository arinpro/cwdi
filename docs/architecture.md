# Architecture

cwdi is a single binary with no server and no persistent state. The R1
spec ([specs/cwdi-load-and-top-sql.md](specs/cwdi-load-and-top-sql.md))
describes its behaviour; the ADRs in [adr/](adr/) record why it's built
this way.

```mermaid
flowchart LR
  main[cmd/cwdi\nrun] --> cli[internal/cli\nflags and window presets]
  main --> ver[internal/version\nbuild info]
  main -. M3 .-> tui[internal/tui\nBubble Tea UI]
  tui -. M2 .-> aws[internal/aws\nread-only AWS access]
  aws -. allow-listed reads .-> AWS[(RDS, Performance Insights, EC2)]
```

Dotted edges are planned, with the milestone that adds them.

## Packages
- **`cmd/cwdi`**: `main` only wires things; `run(args, stdout, stderr)`
  returns the exit code, so tests drive it without `os.Exit`. Exit codes:
  0 for a normal quit, 1 for a runtime error, 2 for a usage error.
- **`internal/cli`**: parses and validates the command line into
  `cli.Options`. Every invalid input is a `*cli.UsageError`. It also holds
  the window presets (AC7), which the TUI reuses.
- **`internal/version`**: build info set with `-ldflags`.
- **`internal/aws`** (M2, ADR 0009): the only package that imports the AWS
  SDK. Each service client gets an allow-list middleware that refuses any
  operation not on the list before signing. Callers see narrow read-only
  interfaces and typed errors.
- **`internal/tui`** (M3, ADR 0008): the Bubble Tea model, views and our own
  chart package. Fetches run as commands with cancellable contexts, so the
  UI never blocks on AWS.

## Decisions
See [adr/](adr/). ADR 0007 retired the service template's ADRs; 0008–0012
cover the TUI library, read-only enforcement, the vCPU source, clipboard
copy and the AWS test strategy.
