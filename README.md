# cwdi

[![ci](https://github.com/arinpro/cwdi/actions/workflows/ci.yml/badge.svg)](https://github.com/arinpro/cwdi/actions/workflows/ci.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/arinpro/cwdi)](https://goreportcard.com/report/github.com/arinpro/cwdi)
<!-- scorecard-badge --> [![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/arinpro/cwdi/badge)](https://scorecard.dev/viewer/?uri=github.com/arinpro/cwdi)

A read-only terminal UI for engineers and DBAs to explore AWS CloudWatch
Database Insights (database load, top SQL, waits) without leaving the shell.

> **Status:** pre-1.0 (0.x). R1 in the [roadmap](docs/roadmaps/cwdi.md) is
> built: list instances, see load and top SQL, open and copy a statement.
> Until 1.0, a breaking change to flags or keys bumps the minor version
> (see [COMPATIBILITY.md](COMPATIBILITY.md)).

## Why

When an RDS or Aurora database is slow, the question is "what is it doing
right now?". Today that means leaving the terminal for the Database Insights
console in a browser, which is slow to navigate and often needs a separate
console login even though the shell already has working credentials.

cwdi answers it in the terminal, with the AWS credentials you already use:
pick an instance, see its database load by wait event against its vCPUs, and
see which SQL statements drive it. It never changes anything in AWS, and it
keeps API calls (and their cost) few and predictable. The full behaviour is
in the [R1 spec](docs/specs/cwdi-load-and-top-sql.md).

## Usage

```
cwdi [--profile NAME] [--region REGION] [--instance ID] [--window 1h] [--refresh DURATION]
cwdi --version
cwdi --help
```

| Flag | Meaning |
|---|---|
| `--profile` | AWS shared config profile (default: the SDK default chain) |
| `--region` | AWS region (default: the SDK default chain) |
| `--instance` | Open this DB instance's view directly, skipping the list |
| `--window` | Starting time window: `5m`, `15m`, `1h` (default), `3h`, `6h`, `24h`, `7d` |
| `--refresh` | Auto-refresh interval, at least `30s`; off by default (press `r` to refresh) |

Exit codes: 0 for a normal quit, 1 for a runtime error, 2 for a usage error.

| Where | Key | Does |
|---|---|---|
| Anywhere | `q`, `Ctrl-C` | Quit, cancelling calls in flight |
| Anywhere | `?` | Show or hide every key |
| Anywhere | `r` | Refresh what's shown |
| List | `↑`/`k`, `↓`/`j` | Move |
| List | `/` | Filter by substring; `Esc` clears it, `Enter` keeps it |
| List | `Enter` | Open the instance: its load by wait and top SQL |
| List | `Esc` | Cancel calls in flight, or clear the filter |
| Instance | `t` / `T` | Next / previous time window |
| Instance | `Tab` | Move focus between the chart and top SQL |
| Instance | `↑`/`k`, `↓`/`j` | Move through top SQL (when it has focus) |
| Instance | `Enter` | Open the statement's full text |
| Instance | `Esc` | Back to the list, cancelling the view's calls |
| SQL detail | `↑`/`k`, `↓`/`j`, `PgUp`, `PgDn` | Scroll |
| SQL detail | `y` | Copy the full text (see below) |
| SQL detail | `r` | Fetch again what's missing, such as text still loading |
| SQL detail | `Esc` | Back to the instance, cancelling its calls and any copy |

A top-SQL row is a digest: its literals are replaced by placeholders.
`Enter` shows the heaviest statement of that digest in the window, as
Performance Insights stored it, literals included. cwdi keeps fetched
text in memory for the session only, and never writes it to disk or to
its error output.

**Where copied text goes.** On your own machine, `y` hands the text to
the first clipboard tool found (`pbcopy`, `wl-copy`, `xclip` or `xsel`)
on its standard input, and says `copied` only when that tool succeeds.
Over SSH, or with no tool, it asks your terminal to set the clipboard
(OSC 52) and says `sent to terminal (OSC 52)`: whether the terminal or
tmux honours that is up to its settings. Terminal.app doesn't, and over
100 KB of text isn't sent; cwdi says why instead. Once copied, the text
is wherever your clipboard keeps it, including any clipboard history.

### IAM permissions

cwdi only reads. This is the whole policy it needs; the AWS layer refuses
any other call before signing it, and a test checks this block against
that allow-list, so the two can't drift apart (ADR 0009).

<!-- minimal-iam-policy: checked by internal/aws/policy_test.go -->
```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Sid": "CwdiReads",
      "Effect": "Allow",
      "Action": [
        "rds:DescribeDBInstances",
        "pi:GetResourceMetrics",
        "pi:DescribeDimensionKeys",
        "pi:GetDimensionKeyDetails",
        "ec2:DescribeInstanceTypes"
      ],
      "Resource": "*"
    },
    {
      "Sid": "CwdiDecryptInsightsData",
      "Effect": "Allow",
      "Action": ["kms:Decrypt"],
      "Resource": "arn:aws:kms:REGION:ACCOUNT:key/KEY-ID"
    }
  ]
}
```

- `ec2:DescribeInstanceTypes` is the last place cwdi looks for an
  instance's vCPU count; without it the vCPU line may say `unknown`.
- `kms:Decrypt` is needed only when a customer-managed KMS key encrypts
  Performance Insights data; AWS checks it when cwdi reads that data.
  Replace `REGION`, `ACCOUNT` and `KEY-ID` with that key's ARN, or drop
  the statement if your data uses the AWS-managed key. Never widen it to
  `*`: that would let the role decrypt with every key in the account.
- The `pi:` actions can be narrowed to
  `arn:aws:pi:<region>:<account>:metrics/rds/<DbiResourceId>`.

## Install

| Method | Command |
|---|---|
| Binary | Download from [Releases](https://github.com/arinpro/cwdi/releases) (macOS and Linux, amd64 and arm64) |
| From source | `make build`, then `bin/cwdi` |

Every release is signed and comes with SBOMs and build provenance. The
commands to verify a download are at the bottom of each release's notes.

## How it works

See [docs/architecture.md](docs/architecture.md) and the decisions in
[docs/adr](docs/adr). In short: `cmd/cwdi` parses flags through
`internal/cli`; the AWS layer (`internal/aws`) is the only package
that talks to AWS, and refuses anything but allow-listed reads before
signing; the UI (`internal/tui`) is built on Bubble Tea.

## Limitations and non-goals

cwdi never changes AWS state (it won't enable Performance Insights or
create reports), stores no history and exports nothing, runs only while
you're looking at it, and doesn't support DocumentDB. Later releases add
slicing and drill-down, CloudWatch metrics and a fleet view; see the
[roadmap](docs/roadmaps/cwdi.md).

## Engineering practices

- **Quality gate:** `make check` runs gofmt, golangci-lint (incl. gosec,
  errorlint), race tests with ≥70% coverage, govulncheck, gitleaks, the pin
  and licence checks and a build. CI runs the same checks plus fuzzing,
  `make smoke` and the integration tests against the real binary.
- **Tests:** table-driven unit tests, `Example` tests and fuzz targets for
  every parser; AWS behaviour is tested with fakes and hand-built
  fixtures in `make check`, and against the pinned AWS Emulator in
  `make test-integration`, which also runs the race-built binary
  (ADR 0012). Locally the emulator runs in Docker: `make emulator-image`
  once, then run the tests outside any sandbox that hides `.aws` folders
  or Docker; without it the emulator tests skip.
- **Decisions:** specs in [docs/specs](docs/specs), ADRs in
  [docs/adr](docs/adr), and a numbered
  [production-readiness bar](docs/production-readiness.md).
- **Releases:** [semver](COMPATIBILITY.md); GoReleaser builds linux/darwin ×
  amd64/arm64 archives, with a changelog from Conventional Commits. The
  release config is checked on every relevant PR.
- **Supply chain:** cosign-signed checksums (keyless), SPDX SBOMs and
  build-provenance attestations. Everything a build pulls in is pinned, and
  `make pins-check` (in CI) fails if something isn't: GitHub Actions by
  commit SHA, Go tools as `tool` directives in `tools/go.mod`, other
  binaries in `tools/versions.env`. `make licenses` enforces the licence
  policy (ADR 0003), and every release ships `THIRD_PARTY_NOTICES`. CodeQL
  runs on PRs and weekly.
- **AI-assisted:** developed with Claude Code. Specs, design decisions and
  final reviews are mine; automated guardrails keep tests and checks honest.
