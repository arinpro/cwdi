# Roadmap: cwdi

A read-only terminal UI for AWS CloudWatch Database Insights. Each release is
useful on its own; each gets its own spec when it starts. This is
a plan, not a tracker: change it only when the plan changes. Version numbers
are set at release time under semver 0.x rules (`COMPATIBILITY.md`), not
here.

## Goal: read-only parity with the instance dashboard

cwdi aims to show everything the Database Insights instance dashboard
shows, as far as it can be read:

- **Every read the console makes, cwdi can make.** Changing AWS state is
  out unless decided otherwise (see "Decided later").
- **Advanced-only views** appear when the instance is already in Database
  Insights Advanced mode, and otherwise say they need it. cwdi never
  switches the mode. A view is Advanced-only when AWS refuses it in
  standard mode, not when the console hides it (events, the process list
  and logs: the RDS console shows them in standard mode, observed
  2026-12-28).
- **Costs stay visible.** Anything billed per request or per GB scanned
  (CloudWatch metrics, and logs where the API chosen bills per scan) is
  fetched only when its view opens, and the docs say what it costs.
- **Same information, terminal shape.** Where a browser control doesn't fit
  a terminal, cwdi shows the same information another way, or leaves the
  control out (see "Not planned").

## Releases

| Release | After it, the user can… |
|---|---|
| **R1: Load and top SQL** | List RDS and Aurora instances in one region and pick one: Aurora and RDS PostgreSQL and MySQL, MariaDB, Oracle and SQL Server (not DocumentDB). See DB load over a preset window, stacked by wait event, against the vCPU line. See a top-SQL table, open any statement's full text and copy it to the clipboard (native tool locally, OSC 52 over SSH). cwdi itself never writes SQL text to disk, logs or a cache; once copied, the text is in the user's clipboard, outside cwdi's control. Instances without Performance Insights, or whose data the role can't read (`pi:GetResourceMetrics`, `pi:DescribeDimensionKeys`, `pi:GetDimensionKeyDetails`), are still listed and say why when opened. Refresh with `r` or opt-in `--refresh`. Starts by converting the service template to a CLI. |
| **R1b: Console parity for R1's screens** (before the first release) | Read the load chart's AAS scale and time axis, in local time or UTC. Pick the console's windows (5m, 30m, 3h, 12h) or a custom one: relative (any duration up to 4 digits of minutes, hours, days or weeks, from a quick grid or typed) or absolute (typed start and end, `YYYY/MM/DD` and `hh:mm:ss`), in the app or with `--window` and `--from/--to`. The resolution follows the span, and ranges past the instance's retention are refused with the limit stated. Top SQL shows load in AAS with Calls/sec, Rows/sec and average latency per call where the engine has them. The header shows the instance's role and engine version. `t` opens a range picker on the current range (ADR 0015). R1b amends R1's spec: its presets (5m–7d, default 1h, a fixed period each; AC7 and the `--window` flag) give way to these, `--window` still accepts today's values as durations, and `--from/--to` moves here from R2. That's free only before the first tag (`COMPATIBILITY.md`), so R1b ships before it; the new default window is set in its spec. |
| **R2: Slice and drill** | Slice load by user, host, database or session type as well as by wait, and by application on engines that have that dimension (PostgreSQL). See the matching top tables (waits, hosts, users, session types, applications, databases). Filter top SQL, expand a digest into its statements, and select any row to filter the chart by it: from SQL into its waits (from a wait into the SQL behind it moved to R1b, B19). |
| **R3: Telemetry** | See the instance's metrics beside the load chart for the same window, as the console's Metrics tab shows them: Performance Insights' OS and database counters (CPU, network, disk IO, sessions, connections, transactions, tuples, cache hits, deadlocks), and CloudWatch's memory, free storage, IOPS, IO latency and throughput (each engine's console defaults; the spec lists them). On PostgreSQL 18.3 the OS counters came without Enhanced Monitoring (2026-12-28), against ADR 0010's premise; the spec checks the other engines before relying on it. Fetched only when the view opens or refreshes, for a small fixed set of metrics at a coarse period: `GetMetricData` is billed per metric requested, so batching cuts calls and throttling, not cost. See RDS events in a list for the same window, as the console lists them, and move the cursor to one. |
| **R3b: Processes and logs** | See the OS process list at any point on the load chart, where Enhanced Monitoring is on, and the instance's logs on request, with their cost stated. Split from R3, whose metrics and events share the load chart's window; these are views opened on request, each with its own API and cost. |
| **R4: Fleet overview** | Start from a region-wide view: load per instance, sorted by load per vCPU, with drill-down into any instance. |
| **R5: Advanced and analysis** | On instances in Database Insights Advanced mode, see execution plans and lock analysis where the engine has them. See slow SQL; whether it needs Advanced, by the goal's rule, is checked in the spec. Where performance analysis reports exist, list them and read one as text (`pi:ListPerformanceAnalysisReports`, `pi:GetPerformanceAnalysisReport`), with a link that opens it in the console; which tier they need is checked in the spec. |

## Decided later
- **Onboard to Database Insights Advanced.** It modifies the instance and
  its bill (`rds:ModifyDBInstance` or `rds:ModifyDBCluster`).
- **Create a performance analysis report.** It stores a report in the
  account (`pi:CreatePerformanceAnalysisReport`).
- **Calling Services.** It needs Application Signals set up for the callers,
  through a separate service and API.
- **Line view of the load chart.** Stacked lines in character cells overlap
  and read worse than bars; a line for the total load alone is possible.
- **A calendar for the absolute range**, beside the typed fields.
- **Charts drawn as pixels** where the terminal supports it (the kitty,
  iTerm2 and Sixel graphics protocols), for lines like the console's.
  R3 draws them with Braille characters, which every terminal can show
  and which stay the fallback.
- **Event marks on the time axis.** The console only lists events; R3
  does the same (its spec).
- **Replica lag.** Not on the console's default dashboard for Aurora
  readers (observed 2026-12-28), so not in R3.
- **Windows terminals.**

## Not planned
Console conveniences a terminal doesn't need: **Pin to top**, **full
screen**, **Explore related** (it opens other CloudWatch consoles) and the
**column settings** gear (cwdi shrinks columns to fit the terminal
instead).
