# cwdi

[![ci](https://github.com/arinpro/cwdi/actions/workflows/ci.yml/badge.svg)](https://github.com/arinpro/cwdi/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/arinpro/cwdi.svg)](https://pkg.go.dev/github.com/arinpro/cwdi)
[![License](https://img.shields.io/github/license/arinpro/cwdi)](LICENSE)

A read-only terminal UI for engineers and DBAs to explore AWS CloudWatch
Database Insights (database load, top SQL, waits) without leaving the shell.

> **Status:** pre-1.0 (0.x). R1 in the [roadmap](docs/roadmaps/cwdi.md) is
> built: list instances, see load and top SQL, open and copy a statement.
> Until 1.0, a breaking change to flags or keys bumps the minor version
> (see [COMPATIBILITY.md](COMPATIBILITY.md)).

## Why

When an RDS or Aurora database is slow, the question is "what is it doing
right now?". Usually that means leaving the terminal for the Database
Insights console, which is slow to navigate and often needs a separate
console login. cwdi answers it in the terminal with the AWS credentials you
already use: pick an instance, see its database load by wait event against
its vCPUs, and see which SQL statements drive it. It never changes anything
in AWS, and it keeps API calls (and their cost) few and predictable.

## Install

| Method | Command |
|---|---|
| Binary | Download from [Releases](https://github.com/arinpro/cwdi/releases) (macOS and Linux, amd64 and arm64) |
| Go | `go install github.com/arinpro/cwdi/cmd/cwdi@latest` (Go 1.26 or later) |
| From source | `make build`, then `bin/cwdi` |

**Requirements:**
- AWS credentials that the AWS CLI would find (environment, shared config,
  SSO or an instance role), allowed the read-only actions in
  [IAM permissions](#iam-permissions).
- RDS or Aurora instances with Performance Insights (Database Insights)
  turned on. cwdi lists the others but can't show their load.
- A terminal of at least 80×24.

cwdi asks the terminal for its background colour and picks a dark or
light theme to match; a terminal that doesn't answer gets the dark one.
It draws in 24-bit colour, which terminals with 256 or 16 colours get
the nearest of, and `NO_COLOR` turns colour off.

Every release is signed and comes with SBOMs and build provenance. The
commands to verify a download are at the bottom of each release's notes.

## Quick start

```sh
cwdi --region eu-west-1          # or set AWS_REGION / AWS_PROFILE as usual
```

1. Pick an instance with `↑`/`↓` (or `/` to filter) and press `Enter`.
2. Read its load by wait event against its vCPUs, with the top SQL below.
   Press `t` to pick the time range.
3. Move through top SQL with `↑`/`↓`, press `Enter` to read a statement
   in full, and `y` to copy it. The bar at the bottom shows the keys the
   screen offers; `?` shows them all, grouped, over the screen; `q` quits.

## Supported database engines

Every engine Performance Insights supports, except DocumentDB:

<!-- supported-engines: checked by internal/aws/engines_readme_test.go -->
| Engine | RDS engine names |
|---|---|
| Aurora PostgreSQL | `aurora-postgresql` |
| Aurora MySQL | `aurora-mysql` |
| RDS for PostgreSQL | `postgres` |
| RDS for MySQL | `mysql` |
| RDS for MariaDB | `mariadb` |
| RDS for Oracle | `oracle-ee`, `oracle-se2`, `oracle-ee-cdb`, `oracle-se2-cdb` |
| RDS for SQL Server | `sqlserver-ee`, `sqlserver-se`, `sqlserver-ex`, `sqlserver-web` |
| RDS Custom for Oracle | `custom-oracle-ee`, `custom-oracle-ee-cdb` |
| RDS Custom for SQL Server | `custom-sqlserver-ee`, `custom-sqlserver-se`, `custom-sqlserver-web` |

Instances of other engines are hidden, and the list says how many.
Performance Insights must be turned on for an instance to show its load;
without it the list marks the instance `PI off`. Aurora Serverless v2
has no fixed vCPU count, so its chart shows `vCPU: unknown`.

## Usage

```
cwdi [--profile NAME] [--region REGION] [--instance ID]
     [--window DURATION | --from TIME --to TIME] [--utc] [--refresh DURATION]
cwdi --version
cwdi --help
```

| Flag | Meaning |
|---|---|
| `--profile` | AWS shared config profile (default: the SDK default chain) |
| `--region` | AWS region (default: the SDK default chain) |
| `--instance` | Open this DB instance's view directly, skipping the list |
| `--window` | Starting window back from now: 1 to 9999 of `m`, `h`, `d` or `w`, such as `30m`, `3h` or `2w` (default `3h`) |
| `--from`, `--to` | A fixed range instead of a window, both required: `YYYY/MM/DD hh:mm:ss` or RFC 3339 (`2026-12-18T14:00:00Z`); without an offset, read in local time (or UTC with `--utc`). The end can't be in the future |
| `--utc` | Read and show times in UTC instead of local time; `z` switches back |
| `--refresh` | Auto-refresh interval, at least `30s`, and starts with it on; off by default (`a` turns it on, `r` refreshes once), and paused while a fixed range is shown |

A range can reach back only as far as the instance keeps Performance
Insights data (7 days unless its retention is longer). A window reaching
further starts at that limit; a fixed range starting before it is refused
in the view, with no call made. A range can be at most 600 days: a longer
window starts 600 days back, and a longer fixed range is refused. The data's resolution follows the range's
length: the finest of 1 second, 1 minute, 5 minutes, 1 hour or 1 day that
gives at most 600 points, the most Performance Insights returns in one
response. So windows up to 10 minutes are drawn per second, 15m or 30m
per minute, 12h per 5 minutes and 30d per day.

The chart draws a bar per point, stacked by wait, with a blank column
between bars, as the console does. When the points don't fit, each bar
averages an equal group of neighbouring points, so a short spike in a
long range reads lower than its peak. The chart takes about half the
screen and top SQL the rest, however many statements it lists.

The chart's cursor reads one moment: the legend line becomes its time,
each wait with load then, and the total, as the bar's average, so it
matches the bar, to the second on a chart drawn per second. Waits at
zero are left out. Without colour (`NO_COLOR`) the bar isn't marked:
the readout's time says which it is. It keeps its time across a
refresh, and a new range or instance hides it.

`w` shows one wait alone on its own scale, without the vCPU line, as the
console does when you pick a wait; the legend dims the others. Top SQL
then lists only statements with load in that wait, with that wait's part
as their load; `other` is load outside the chart's named waits. It reads
the per-wait split the Top SQL call already returns, so it makes no
call, and can only list statements that call returned. The two calls
each take their own top waits: when the chart names a wait top SQL
doesn't split out, that wait, and `other`, can't be told apart, and top
SQL says so rather than list a wrong share. The SQL detail still
shows the whole statement. A new range shows all waits again.

The key bar shows every key from 160 columns, a few more while auto
refresh counts down; a narrower terminal drops the least used keys
first, `z` among them, shortening `r/a refresh/auto` to `r refresh`
before dropping it, and `?` lists them all.

Exit codes: 0 for a normal quit, 1 for a runtime error, 2 for a usage error.

| Where | Key | Does |
|---|---|---|
| Anywhere | `q`, `Ctrl-C` | Quit, cancelling calls in flight |
| Anywhere | `?` | Show or hide every key in a box over the screen; while it's open, `?` or `Esc` close it, `q` and `Ctrl-C` still quit, and other keys do nothing |
| Anywhere | `r` | Refresh what's shown |
| List, Instance | `z` | Show times in local time or UTC; the range and data stay the same |
| List | `↑`/`k`, `↓`/`j` | Move |
| List, Instance | `g`/`Home`, `G`/`End` | First or last row |
| List | `/` | Filter by substring; `Esc` clears it, `Enter` keeps it |
| List | `Enter` | Open the instance: its load by wait and top SQL |
| List | `Esc` | Cancel calls in flight, or clear the filter |
| Instance | `t` | Pick the time range (see below) |
| Instance | `a` | Turn auto refresh on, every minute or at `--refresh`'s interval, or off; it lasts for the session, and the first refresh comes an interval later. The key bar pairs it with `r` (`r/a refresh/auto`) |
| Instance | `↑`/`k`, `↓`/`j` | Move through top SQL |
| Instance | `s`, `S` | Sort top SQL by the next column (load, calls/s, rows/s, ms/call), or reverse the sort |
| Instance | `/` | Filter top SQL by text in the statement; `Esc` clears it, `Enter` keeps it |
| Instance | `Enter` | Open the statement's full text |
| Instance | `←`/`h`, `→`/`l` | Put a cursor on the load chart and move it a bar; a click on the chart puts it on the nearest bar (see below) |
| Instance | `w`, `W` | Show the next or previous wait alone on the chart, and only its statements in top SQL; after the last, all again |
| Instance | `Esc` | Hide the chart's cursor; else clear a kept filter; otherwise back to the list, cancelling the view's calls |
| SQL detail | `↑`/`k`, `↓`/`j`, `PgUp`, `PgDn` | Scroll; the key bar offers `↑↓ scroll` when the statement doesn't fit, and `?` lists the rest |
| SQL detail | `g`/`Home`, `G`/`End` | First or last line |
| SQL detail | `y` | Copy the full text (see below) |
| SQL detail | `r` | Fetch again what's missing, such as text still loading |
| SQL detail | `Esc` | Back to the instance, cancelling its calls and any copy |

The mouse works too: the wheel moves through rows or scrolls the detail,
a click selects a row, and a click on the selected row opens it. A box
with more rows than it shows, such as a long top SQL, list or statement,
has a scrollbar in its right border. To select text on screen while cwdi
has the mouse, hold `Shift` (`Option` in iTerm2 and Terminal.app).

The last line lists the keys that act on the screen, and a narrow
terminal ends it with `? more`. Its right side says how old the data
shown is (`● 12s ago`) and, while auto refresh is on, when the next
refresh comes (`· next in 48s`). When a refresh fails and older data stays, it says so instead
(`▲ refresh failed (throttled) · data 2m old`). For three seconds after
a copy, a range change, `z` or `a`, it confirms what happened instead.

Sorting by a column marks it with `▼`, or `▲` when reversed; a statistic
the engine doesn't report sorts last either way. Below 110 columns,
where the statistics aren't drawn, the box's title names the column.

`t` opens a range picker under the chart, on the range shown. `Tab`
switches between Relative, a grid of windows from 5 minutes to 4 weeks
that holds the presets `5m`, `30m`, `3h` and `12h`, with a custom row
under it (`↓` from the last row, or just type) for any window such as
`90m`, which it reads back before you apply it, and Absolute, a start
and end typed as `YYYY/MM/DD` and `hh:mm:ss` in the zone shown. `Enter`
applies; `Esc` closes it without changing anything. It says what's wrong
as you type: a range ending in the future, one past the instance's
retention, or a local time a daylight-saving change skips. An absolute
range is fixed, as with `--from` and `--to`: `--refresh` pauses until
you pick a window again.

The load chart's y-axis is in average active sessions (AAS), from 0 to at
least 1.00, or to the vCPU count when it's known. The x-axis labels times
in the zone the caption names (`local` or `UTC`): `hh:mm` within one date,
`MM/DD hh:mm` for other ranges of up to 7 days, and the date for longer
ones, with the year when the range crosses one or spans more than 6
months.

Each top-SQL row shows its load in average active sessions (AAS) over the
window, with a bar split by wait event. The bars are half a line high,
so neighbouring rows stay apart, and step in half cells; even a light
statement shows half a cell, and a dot means none. From 110 columns wide it also
shows the statement's calls per second, rows per second and average
latency per call in milliseconds, from Performance Insights' SQL
statistics; the SQL detail always shows them. A statistic the engine
doesn't report shows `-`. On MySQL, MariaDB and Aurora MySQL, rows per
second counts rows examined. A load under 0.01 AAS shows `<0.01`, as in
the console.

The same statement can appear twice, as it does in the console: once
under the ID the database gave it, with its statistics, and once with
none. Performance Insights files samples taken before the database had
assigned the ID under an ID of its own (one starting `pi-`), and cwdi
shows what Performance Insights returns.

The header names the region, the profile and the AWS account. cwdi reads
the account from the instance ARNs the listing already returns, so it
needs no extra call or permission; it shows `…` until the listing
answers, and nothing in a region with no instances. A narrow terminal
drops the labels, then the profile, before the account.

The line under the header shows where you are (`instances / db-1 / SQL
2 of 7`), then the instance's role, engine version, class and status.
The role is `Replica` for a read replica, or `Writer` or `Reader` for a
member of an Aurora or Multi-AZ DB cluster; a standalone instance shows
none. A narrow
terminal drops the class first, then `instances /`, so the role stays
after any identifier. A member's role reads `role …` until the listing
has read it.

When the chart's legend is too long for the terminal, waits go by their
event name (`IO:DataFileRead` is `DataFileRead`), then the lightest go,
counted as `+N`; `other` always stays.

A top-SQL row is a digest: its literals are replaced by placeholders.
`Enter` shows the statement of that digest with the most load in the
range, under `statement with values`: as Performance Insights stored it,
literals included, with SQL keywords, functions, strings, numbers and
comments in colour. Above it, the detail shows the digest, then under
headings its load in AAS with a bar split by wait, each wait's share on
its own line (the three heaviest, the rest as `other`), and the
statistics. cwdi keeps fetched
text in memory for the session only, and never writes it to disk or to
its error output.

**Where copied text goes.** On your own machine, `y` hands the text to
the first clipboard tool found (`pbcopy`, `wl-copy`, `xclip` or `xsel`)
on its standard input, and says `copied the SQL to the clipboard`
only when that tool succeeds. Over SSH, or with no tool, it asks your
terminal to set the clipboard (OSC 52) and says so: whether the terminal or
tmux honours that is up to its settings. Terminal.app doesn't, and over
100 KB of text isn't sent; cwdi says why instead. Once copied, the text
is wherever your clipboard keeps it, including any clipboard history.

## IAM permissions

cwdi only reads. This is the whole policy it needs; cwdi's RDS,
Performance Insights and EC2 clients refuse any other call before signing
it, and a test checks this block against that allow-list, so the two
can't drift apart (ADR 0009, [SECURITY.md](SECURITY.md#what-cwdi-promises)).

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
        "rds:DescribeDBClusters",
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

- `rds:DescribeDBClusters` gives a cluster member's role (Writer or
  Reader), once per listing that has any cluster member, or once when
  `--instance` opens one. Without it, the role says `unknown` and names
  the missing permission; everything else works.
- `ec2:DescribeInstanceTypes` is the last place cwdi looks for an
  instance's vCPU count; without it the vCPU line may say `unknown`.
- `kms:Decrypt` is needed only when a customer-managed KMS key encrypts
  Performance Insights data; AWS checks it when cwdi reads that data.
  Replace `REGION`, `ACCOUNT` and `KEY-ID` with that key's ARN, or drop
  the statement if your data uses the AWS-managed key. Never widen it to
  `*`: that would let the role decrypt with every key in the account.
- The `pi:` actions can be narrowed to
  `arn:aws:pi:<region>:<account>:metrics/rds/<DbiResourceId>`.

## How it works

The full behaviour is in the [R1 spec](docs/specs/cwdi-load-and-top-sql.md).

See [docs/architecture.md](docs/architecture.md) and the decisions in
[docs/adr](docs/adr). In short: `cmd/cwdi` parses flags through
`internal/cli`; the AWS layer (`internal/aws`) is the only package
that talks to AWS, and refuses anything but allow-listed reads before
signing; the UI (`internal/tui`) is built on Bubble Tea.

## Limitations and non-goals

cwdi never changes AWS state (it won't enable Performance Insights or
create reports), stores no history and exports nothing, runs only while
you're looking at it, and doesn't support DocumentDB. The goal is
read-only parity with the Database Insights instance dashboard: later
releases add slicing and drill-down, telemetry (metrics, events, OS
processes, logs), a fleet view and Advanced-mode views; see the
[roadmap](docs/roadmaps/cwdi.md).

## Contributing

Bug reports, ideas and pull requests are welcome: see
[CONTRIBUTING.md](CONTRIBUTING.md). Report security issues privately, as
[SECURITY.md](SECURITY.md) describes.

cwdi is built with AI assistance (Claude Code); every change is reviewed
and must pass the same tests and checks.

## License

[Apache 2.0](LICENSE).
