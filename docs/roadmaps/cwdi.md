# Roadmap: cwdi

A read-only terminal UI for AWS CloudWatch Database Insights. Each release is
useful on its own; each gets its own spec when it starts. This is
a plan, not a tracker: change it only when the plan changes. Version numbers
are set at release time under semver 0.x rules (`COMPATIBILITY.md`), not
here.

| Release | After it, the user can… |
|---|---|
| **R1: Load and top SQL** | List RDS/Aurora PostgreSQL and MySQL instances in one region and pick one. See DB load over a preset window (5m–7d), stacked by wait event, against the vCPU line. See a top-SQL table and open any statement's full text. Refresh with `r` or opt-in `--refresh`. Starts by converting the service template to a CLI. |
| **R2: Slice and drill** | Slice load by user, host, database or application as well as by wait. Drill from a wait into the SQL behind it, and from SQL into its waits. Use absolute `--from/--to` ranges for incident forensics. |
| **R3: Metrics** | See CloudWatch and OS counters (CPU, IOPS, connections, replica lag) beside the load chart for the same window, fetched in batches to keep `GetMetricData` cost low. |
| **R4: Fleet overview** | Start from a region-wide view: load per instance, sorted by load per vCPU, with drill-down into any instance. |

## Later, not yet placed
- Copy full SQL to the clipboard (OSC 52).
- Windows terminals.
- First-class Oracle and SQL Server (until then they may be listed but are untested).
