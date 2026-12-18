# Roadmap: cwdi

A read-only terminal UI for AWS CloudWatch Database Insights. Each release is
useful on its own; each gets its own spec when it starts. This is
a plan, not a tracker: change it only when the plan changes.

| Release | After it, the user can… |
|---|---|
| **R1 (v0.1.0): Load and top SQL** | List RDS/Aurora instances in one region and pick one. See DB load over a preset window (5m–7d), stacked by wait event, against the vCPU line. See a top-SQL table and open any statement's full text. Refresh with `r` or opt-in `--refresh`. Starts by converting the service template to a CLI. |
| **R2 (v0.2.0): Slice and drill** | Slice load by user, host, database or application as well as by wait. Drill from a wait into the SQL behind it, and from SQL into its waits. Use absolute `--from/--to` ranges for incident forensics. |
| **R3 (v0.3.0): Metrics** | See CloudWatch and OS counters (CPU, IOPS, connections, replica lag) beside the load chart for the same window, fetched in batches to keep `GetMetricData` cost low. |
| **R4 (v0.4.0): Fleet overview** | Start from a region-wide view: load per instance, sorted by load per vCPU, with drill-down into any instance. |

## Later, not yet placed
- Copy full SQL to the clipboard (OSC 52).
- Windows terminals.
- First-class Oracle and SQL Server dimensions (best-effort until then).
