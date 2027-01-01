# cwdi

**CloudWatch Database Insights, right in your terminal.**

cwdi is a read-only terminal UI for database performance on Amazon RDS
and Aurora. See database load by wait event, find the SQL behind it, and
read and copy the full statements, using the AWS credentials you
already have.

[![ci](https://github.com/arinpro/cwdi/actions/workflows/ci.yml/badge.svg)](https://github.com/arinpro/cwdi/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/arinpro/cwdi.svg)](https://pkg.go.dev/github.com/arinpro/cwdi)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/arinpro/cwdi/badge)](https://scorecard.dev/viewer/?uri=github.com/arinpro/cwdi)
[![License](https://img.shields.io/github/license/arinpro/cwdi)](LICENSE)

## Why cwdi?

When a database is slow, the first question is simple: what is it doing
right now? Answering it usually means opening the AWS console, finding
Database Insights, picking the instance and setting the time range.
cwdi answers it from the terminal you already have open:

```sh
cwdi --instance db-1 --window 30m
```

## Features

- **Database load:** average active sessions by wait event, against the
  instance's vCPUs, with a cursor to read any moment.
- **Wait events:** show one wait on its own, with the SQL behind it.
- **Top SQL:** statements by load, split by wait, with calls and rows
  per second and latency per call, sorted and filtered as you need.
- **Tabs, as in the console:** load by wait, host, user, session type,
  application and database, each sorted and filtered on its own.
- **Digests:** expand a SQL row into the literal statements that ran,
  each with its load, and read any one in full.
- **Scope:** narrow the chart to one user, host or other row, as the
  console does.
- **Slices:** split the chart, and every tab's bars, by wait, SQL, user,
  host, database, application or session type.
- **SQL inspection:** the full statement with its values, highlighted,
  and copied to your clipboard with one key, over SSH too.
- **Any time range:** the console's presets, a custom window, or a fixed
  start and end, in local time or UTC. `--from` and `--to` give a range
  you can share.
- **Every RDS and Aurora engine** Performance Insights supports.

**Read-only by design.** cwdi never modifies AWS resources. Its AWS
clients refuse any call outside an allow-list of read-only actions, and
the [IAM policy](#iam-permissions) it needs is that list, plus
`kms:Decrypt` where a customer-managed key encrypts the data. It keeps
API calls, and their cost, few and predictable.

> **Status:** early development (0.x). This first release covers
> instance discovery, database load, top SQL and SQL inspection; more of
> the Database Insights dashboard follows on the way to 1.0. Until then,
> a breaking change to flags or keys bumps the minor version
> ([COMPATIBILITY.md](COMPATIBILITY.md)).

## Install

| Method | Command |
|---|---|
| Homebrew | `brew install arinpro/tap/cwdi` (macOS and Linux; from v0.1.2) |
| Binary | Download from [Releases](https://github.com/arinpro/cwdi/releases) (macOS and Linux, amd64 and arm64) |
| Go | `go install github.com/arinpro/cwdi/cmd/cwdi@latest` (Go 1.26 or later) |
| From source | `make build`, then `bin/cwdi` |

Every release is signed and comes with SBOMs and build provenance; each
release's notes end with the commands to verify it.

**Requirements:**
- AWS credentials the AWS CLI would find (environment, shared config,
  SSO or an instance role), allowed the [IAM policy](#iam-permissions).
- Instances with Performance Insights (Database Insights) turned on.
  cwdi lists the others, marked `PI off`, but can't show their load.
- A terminal of at least 80×24.

## Quick start

```sh
cwdi --region eu-west-1          # or set AWS_REGION / AWS_PROFILE as usual
```

1. Pick an instance with `↑`/`↓`, or `/` to filter, and press `Enter`.
2. Read its load by wait event against its vCPUs, with top SQL below.
   Press `t` to pick the time range.
3. Move through top SQL, press `Enter` to read a statement in full, and
   `y` to copy it.

The bar at the bottom shows the keys each screen offers, `?` lists them
all, and `q` quits.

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
Instances without Performance Insights are listed, marked `PI off`.

## Usage

```
cwdi [--profile NAME] [--region REGION] [--instance ID]
     [--window DURATION | --from TIME --to TIME] [--utc] [--refresh DURATION]
     [--charts braille|blocks]
cwdi --version
cwdi --help
```

| Flag | Meaning |
|---|---|
| `--profile` | AWS shared config profile (default: the SDK default chain) |
| `--region` | AWS region (default: the SDK default chain) |
| `--instance` | Open this instance directly, skipping the list |
| `--window` | A window back from now, such as `30m`, `3h` or `2w` (default `3h`) |
| `--from`, `--to` | A fixed range: `YYYY/MM/DD hh:mm:ss` or RFC 3339; local time unless it has an offset or `--utc` is set |
| `--utc` | Read and show times in UTC |
| `--refresh` | Start with auto refresh on, at this interval (at least `30s`) |
| `--charts` | Draw Telemetry's charts in `braille` (default) or `blocks`, for fonts without Braille |

Exit codes: 0 for a normal quit, 1 for a runtime error, 2 for a usage
error.

| Screen | Key | Does |
|---|---|---|
| Any | `?` | Show every key (not while typing a filter or in the picker) |
| List, instance | `r` | Refresh |
| Any | `q`, `Ctrl-C` | Quit (in a filter or the picker, only `Ctrl-C`) |
| List, instance | `↑↓` or `jk`, `g` `G` | Move, first, last |
| List, instance | `/` | Filter |
| List, instance | `Enter` | Open; on the tabs other than Top SQL, scope the chart to the row, or clear it |
| List, instance | `z` | Local time or UTC |
| List | `Esc` | Cancel calls in flight, or clear the filter |
| Instance | `t` | Time range |
| Instance | `a` | Auto refresh on or off |
| Instance | `c` | Show or hide the chart cursor |
| Instance | `←→` or `hl` | Move the chart cursor, once `c` shows it |
| Instance | `w`, `W` | One series of the slice on its own: next, previous |
| Instance | `b`, `B` | Next slice, previous slice |
| Instance | `+`, `-` | Expand a SQL digest into its statements, collapse it |
| Instance | `←→` or `hl` on a tab row | Previous tab, next tab; while the chart cursor shows, they move it instead. A view opens on its Top SQL tab |
| Instance | `↓` from a tab row, `↑` on the first row | Move focus down to the rows, and back up to the tab rows (the open panel's tabs, then DB Load Analysis and Database Telemetry, then the load chart's legend) |
| Instance | `←→` or `hl` on the legend | Highlight one series of the slice on its own, the first as `↑` reaches the legend: previous, next. `Enter` keeps it; `↓` shows what showed before; `Esc` shows them all and returns to the tab rows |
| Instance | `1`–`7`, `8`, `9` | Shortcuts: a tab by number; Telemetry's metrics, its events |
| Instance | `s`, `S` | Sort the tab by the next column, reverse it |
| Instance | `Esc` | Hide the cursor, show every series again, clear the filter, clear the scope, or go back |
| Telemetry | `↑↓←→` | On Metrics, move between charts: a row, or one back or on (`←→` move the cursor while it shows) |
| Telemetry | `Enter`, `Esc` | Open a chart full size, its legend under it with the values at the cursor; `Esc` hides the cursor, clears a chosen series, then goes back to the charts |
| Telemetry | `↑↓`, `←→` | Full size, choose a series to highlight, a legend line at a time; once one is chosen, `←→` move the choice along the legend (they move the cursor while it shows). A click on a name chooses it, or clears it if chosen. With `--charts blocks`, `↑↓` scroll its bands |
| Telemetry | `↑↓`, `Enter` | On Events, select an event; move the chart's cursor to it |
| SQL detail | `↑↓`, `PgUp` `PgDn`, `g` `G` | Scroll |
| SQL detail | `y` | Copy the statement |
| SQL detail | `r` | Fetch text still missing |
| SQL detail | `Esc` | Back |

The mouse works too: scroll, click to select, and click again to open;
a click on a tab opens it.
The [user guide](docs/usage.md) covers every screen, key and flag in
detail.

## IAM permissions

cwdi only reads. This is the whole policy it needs. Its RDS, Performance
Insights and EC2 clients refuse any other call before signing it, and a
test checks this block against that allow-list, so the two can't drift
apart (ADR 0009, [SECURITY.md](SECURITY.md#what-cwdi-promises)).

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
        "rds:DescribeEvents",
        "pi:GetResourceMetrics",
        "pi:DescribeDimensionKeys",
        "pi:GetDimensionKeyDetails",
        "pi:ListAvailableResourceDimensions",
        "pi:ListAvailableResourceMetrics",
        "ec2:DescribeInstanceTypes",
        "cloudwatch:GetMetricData"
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
- `pi:ListAvailableResourceDimensions` tells cwdi which ways to split
  load an instance has, once per instance per session. Without it, cwdi
  goes by the instance's engine and says so; everything else works.
- `pi:ListAvailableResourceMetrics` (from R3) tells cwdi which disk
  volumes an instance has, once per instance per session, for
  Telemetry's two per-volume charts. Without it, those two charts say
  so; everything else works.
- `cloudwatch:GetMetricData` (from R3) reads the CloudWatch metrics on
  the Telemetry panel (memory, storage, IOPS, IO latency and throughput),
  only while that panel is on screen; CloudWatch bills it per metric.
  Without it, those series say so; the rest of Telemetry works.
- `rds:DescribeEvents` (from R3) lists the instance's RDS events, and an Aurora
  member's cluster events, on Telemetry's Events tab. Without it, that
  tab says so; everything else works.
- `ec2:DescribeInstanceTypes` is the last place cwdi looks for an
  instance's vCPU count, after its processor settings and Performance
  Insights, which gives it on nearly every instance; without it the vCPU
  line says `unknown` only where neither gave one.
- `kms:Decrypt` is needed only when a customer-managed KMS key encrypts
  Performance Insights data; AWS checks it for the top tables and
  statement text (the load chart works without it).
  Replace `REGION`, `ACCOUNT` and `KEY-ID` with that key's ARN, or drop
  the statement if your data uses the AWS-managed key. Never widen it to
  `*`: that would let the role decrypt with every key in the account.
- The `pi:` actions can be narrowed to
  `arn:aws:pi:<region>:<account>:metrics/rds/<DbiResourceId>`.

## Limitations

cwdi never changes AWS state: it won't turn on Database Insights or
create reports. It stores no history, exports nothing, runs only while
you're looking at it, and doesn't support DocumentDB.

## Roadmap

cwdi is heading for read-only parity with the Database Insights instance
dashboard: next, load sliced by user, host and database; then CloudWatch
metrics and RDS events beside the chart; then a fleet view of a whole
region, and views for Database Insights Advanced mode. See the [roadmap](docs/roadmaps/cwdi.md).

## Contributing

Bug reports, ideas and pull requests are welcome: see
[CONTRIBUTING.md](CONTRIBUTING.md). The [architecture](docs/architecture.md)
and [design decisions](docs/adr) explain how cwdi is built. Report
security issues privately, as [SECURITY.md](SECURITY.md) describes.

## License

[Apache 2.0](LICENSE). cwdi is an independent project, not affiliated
with or endorsed by Amazon Web Services.
