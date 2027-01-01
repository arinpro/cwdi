# Spec: cwdi R3, telemetry

- Status: Agreed
- Roadmap: `docs/roadmaps/cwdi.md`, release R3
- Amends: R1's AC8 (the Enhanced Monitoring clause, T26), R2's D18 and
  D21 (Telemetry's calls and events, T27; T26's retry), ADR 0010's
  second step (ADR 0019) and ADR 0020's panel switching (ADR 0021)
- Builds on: `docs/specs/cwdi-load-and-top-sql.md` (R1),
  `docs/specs/cwdi-r1b-console-parity.md` (R1b) and
  `docs/specs/cwdi-r2-slice-and-drill.md` (R2)
- Tracking issue: #51
- ADRs: ADR 0019 (vCPU count source, revisiting ADR 0010), ADR 0020
  (Telemetry keys), ADR 0021 (tab rows and focus, amending ADR 0020);
  amends ADR 0009's allow-list (T19)

## 1. Problem and users

The users are R1's: engineers and DBAs who already have AWS credentials
and live in a terminal, usually in the middle of an incident on an RDS or
Aurora instance.

After R2, cwdi answers "what is the database waiting on, which SQL causes
it, and who runs it?". It doesn't answer "what was the host doing at the
time?": CPU, memory, disk and network, and the database's own counters
(connections, transactions, cache hits, deadlocks). Nor does it show what
happened to the instance (a failover, a reboot, a parameter change). For
these, users still open the console's **Database Telemetry** tab.

### The console, as observed

On one instance per engine in Database Insights standard mode
(us-east-1, 2026-12-28; Performance Insights on, Enhanced Monitoring off
on all of them):

- **Database Telemetry** has five tabs: Metrics, Logs, Slow SQL Queries,
  Events and OS Processes. In standard mode, Logs, Slow SQL Queries,
  Events and OS Processes say "You need to onboard to Database Insights
  Advanced". The RDS console still shows events, the process list and
  logs for the same instance, and the APIs behind them answer in
  standard mode, so by the roadmap's rule they are not Advanced-only.
- **Metrics** is a grid of line-chart widgets, three across, each with a
  title naming its unit, a y axis, a time axis and a legend naming each
  series. The dashboard can be customised (Create widget, Reset
  dashboard). An empty widget says "No data available within the time
  range."
- **The default widgets differ by engine**, in number and in source:

| Engine (as observed) | Widgets | CloudWatch metrics among them |
|---|---|---|
| RDS PostgreSQL 18.3 | 19 | 8 |
| RDS MySQL 8.4 and MariaDB | 23 | 11 |
| Aurora MySQL 3.10 (reader) | 21 | 16 |
| Aurora PostgreSQL 17.9 (reader) | 18 | 3 |
| Oracle SE2 19c | 14 | 7 |
| SQL Server Express 2019 | 13 | 3 |

  The rest come from Performance Insights' `os.*` and `db.*` counters.
  A widget's title doesn't fix its source: "EBS I/O operations" is
  CloudWatch's ReadIOPS and WriteIOPS on MySQL and Performance Insights'
  `os.diskIO.*` on Oracle. SQL Server's OS counters are Windows ones
  (`os.disks.*`, `os.memory.physAvailKb`) and it has no CPU total.
  Oracle's and SQL Server's counter names contain spaces
  (`db.SQL Statistics.Batch Requests`). Appendix A lists every widget,
  engine by engine; the engine table (§4) is built from it.
- **No replica-lag widget** on either Aurora reader by default.
- **The OS counters arrive without Enhanced Monitoring** on every engine
  above, `os.general.numVCPUs` included. ADR 0010 assumed they need it.

## 2. Goals and non-goals

### Goals

1. **Where it lives.** A key switches the panel under the load chart
   between **Load analysis** (R2's top tables) and **Telemetry**, which
   has two tabs, **Metrics** and **Events**, as the console's Database
   Telemetry tab does. Nothing for Telemetry is fetched until it opens.
2. **Which metrics.** The console's default Metrics widgets for the
   instance's engine: the same titles, series and sources (Performance
   Insights or CloudWatch), for the load chart's window.
3. **How they're drawn.** A grid of small line charts, as many across as
   the terminal's width allows (three at about 120 columns), scrolling
   for the rest. Each chart has its title (with a mark on those from
   CloudWatch, which are billed per metric), y labels at the top, middle
   and bottom of its range, the time axis, and a coloured legend, one
   colour per series. Lines are drawn with Braille characters: each
   character cell holds a 2×4 grid of dots, so a chart 27 columns by
   5 rows has 54×20 points, and several series can overlay. A cell has
   one colour, so where series share a cell, the one later in the
   legend colours it; exact values come from the full-size view (goal
   5). The load chart's cursor shows as a column in every chart.
4. **A fallback for fonts without Braille.** A setting draws each chart
   with block characters instead: a single-series widget as filled bars;
   a multi-series one as its first series' bars, the legend saying
   `1 of N`, with every series in its own row in the full-size view.
5. **One chart in full.** Enter on a chart opens it full size, in the
   load chart's columns, each series named; while the cursor shows,
   with its value at the cursor, its minimum and its maximum, and
   without a load chart for a cursor, at its latest point.
6. **Events, as the console lists them.** The Events tab lists the RDS
   events in the load chart's window, the instance's and, for an Aurora
   member, its cluster's (a failover is a cluster event): time,
   category and the event's note. The console's Events tab also shows a severity, but
   `DescribeEvents` returns none and the console's mapping from category
   isn't documented, so cwdi leaves it out. Nothing is marked on
   the charts, as in the console. Enter on an event moves the load
   chart's cursor to the bar that holds its time, so the load legend and
   every metric chart show that moment; the top tables keep covering the
   whole window, as the cursor leaves them today (R1b B18). This one key
   goes beyond the console.
7. **Fetched only while visible.** Telemetry's metrics and events are
   fetched when Telemetry opens, and on `r` and a range change while it
   is on screen. A panel is *out of date* when the range it last fetched
   differs from the chart's, or `r` or a tick on a relative range ran while it was hidden; it
   fetches when shown. They cover the load chart's window and period
   (never finer than 1 minute for CloudWatch's RDS metrics, which have no
   finer data). Auto-refresh (`--refresh` or `a`) fetches them again only
   while Telemetry is on screen and the range is relative; an absolute
   range makes no calls on ticks, as R1b's B14 says.
   CloudWatch's `GetMetricData` is billed per metric requested (about
   $0.01 per 1,000 in us-east-1, 2026-12): one fetch of Aurora MySQL's
   defaults, about 16 CloudWatch metrics, costs about $0.00016, and the
   fastest auto-refresh, every 30 seconds, about $0.02 an hour. Performance
   Insights' counters cost nothing extra. The help screen states how
   many CloudWatch metrics one fetch requests for the open instance.
8. **Three new permissions, all optional.** `cloudwatch:GetMetricData`,
   `rds:DescribeEvents` and `pi:ListAvailableResourceMetrics` join the
   README's policy, but cwdi works without them, as it does without
   `rds:DescribeDBClusters` today.
   Without `cloudwatch:GetMetricData`, each CloudWatch widget says it
   needs that permission, and the Performance Insights widgets still
   draw. Without `rds:DescribeEvents`, the Events tab says so. Without
   `pi:ListAvailableResourceMetrics`, the two per-volume widgets say
   so and the rest draw (goal 10). None is a breaking change (`COMPATIBILITY.md`: a new feature's optional
   permission), so existing policies keep working.
9. **Instances without Performance Insights.** Telemetry still opens:
   the CloudWatch widgets and the events draw for the chosen window, and
   each Performance Insights widget says Performance Insights is off.
10. **Names as the console sends them.** One unknown counter name fails
    the whole `GetResourceMetrics` request ("The specified metric is not
    a known metric", SQL Server, `os.cpuUtilization.total`, 2026-12-28).
    Each console widget sends a fixed list of names, drawn whether the
    instance lists them or not (Oracle's `os.diskIO.readIOsPS` isn't
    listed, and AWS answers it), so cwdi sends the engine table's names
    as they are; M2 sent every one to a real instance of its family and
    AWS answered each. The two per-volume widgets are the exception: the
    console names volumes there that vary by engine and don't follow the
    instance's (`nvme2n1` to `nvme5n1` on PostgreSQL, `nvme2n1` on MySQL,
    `nvme1n1` to `nvme4n1` and more on MariaDB, `nvme1n1` on Oracle, all
    on the same storage). So cwdi asks Performance Insights which
    counters the instance has (`pi:ListAvailableResourceMetrics`, once
    per instance per session; free and optional; the console makes the
    same call when an instance opens) and draws one series per volume it
    lists. Without that permission those two widgets say so. An engine
    or version not in the table uses its family's widgets (a new MySQL
    version uses MySQL's).
11. **The vCPU line without Enhanced Monitoring.** Performance Insights'
    `os.general.numVCPUs` came without Enhanced Monitoring on every
    engine observed, so the load chart asks for it on those instances
    too, with EC2 kept as the fallback (ADR 0019).

### Non-goals

- **Pixel-accurate lines.** A terminal draws characters on a grid, so
  any text chart approximates the console's line; Braille is the closest
  that works in every terminal. Charts drawn as pixels (the kitty, iTerm2
  and Sixel graphics protocols) are a later option, on the roadmap's
  "Decided later" list.
- **Replica lag.** CloudWatch has it (`AuroraReplicaLag`, `ReplicaLag`),
  and the RDS console's Monitoring tab lists every CloudWatch metric, but
  Database Insights' default Metrics dashboard has no replica-lag widget
  on Aurora readers (2026-12-28), and cwdi follows that dashboard. On the
  roadmap's "Decided later" list.
- **Customising the dashboard** (Create widget, Reset dashboard): cwdi
  shows the defaults.
- **Box-drawing lines** (`─╭╯`): solid, but 5 heights per chart against
  Braille's 20, and overlapping series hide each other (compared side by
  side, 2026-12-28).
- **Event marks on the time axis.** The list already gives each event's
  time, and the console marks nothing; marks would also crowd a long
  window (daily backups over 7 days). On the roadmap's "Decided later"
  list.
- Logs, the process list and slow SQL: R3b and R5.

## 3. Behaviour and acceptance criteria

### The panel
- [x] **T1** *(Amended by ADR 0021: two visible tab rows replace `m`;
  amended again, as the console: `←→` on a tab row replace `tab`.)*
  The panel under the load chart has two levels, drawn as two tab rows:
  a top row with DB Load Analysis and Database Telemetry, and the open
  one's tabs beneath it, named as the console's (`Top SQL` to `Top
  databases`), the open tab of each a pill. Telemetry has two tabs,
  Metrics (with its widget count) and Events (with its event count).
  `←→`/`h l` on a focused tab row open the previous or next tab of that
  row, stopping at its ends (T29): on the sub-tab row the open panel's
  tabs, on the top row the panels. There is no `tab` key. Each panel
  reopens at the tab it last had open, as `m` did. `8` opens Metrics and `9` Events from either panel, and
  `1`–`7` return to Load analysis at that tab (ADR 0020); a hidden tab's
  number does nothing, as in ADR 0018. There is no `m` key. `↑↓`/`j k` move
  between widget rows or between events; `c` shows the chart cursor and
  `←→` move it while it shows (ADR 0020, amended). Load analysis's table keys (`+`/`-`, `/`,
  `s`/`S`, `y`, `g`/`G`) do nothing while Telemetry is on screen;
  `w`/`W` still act on the load chart, which stays on screen. `esc` *(amended 2026-12-30, after trying it: the cursor
  first, as the grid's)* hides the cursor, then clears a full-size
  widget's chosen series (T6), then leaves the full-size widget, then
  goes back to Load analysis, never clearing its filter or scope.
  *(Amended 2027-01-01, ADR 0018: after the cursor, `esc` shows every
  series again if `w`/`W` chose one, before the steps above.)*
- [x] **T29** Focus (ADR 0021, amended; *2027-01-01: the load chart's
  legend is a focus above the top row, where `←→` choose a series as
  `w`/`W` do; see the ADR*), on the instance screen's panel
  only; on the instance list and the SQL detail `↑`/`k` keep their
  meaning. A view opens with focus on the sub-tab row, its Top SQL tab
  highlighted, as the console's page opens; with Performance Insights
  off, on the top row. `↓`/`j` from there enters the panel's rows: a
  table's rows, the widget grid or the event list. `↑`/`k` on the first row, a widget in the grid's top row
  (since #81 `↑` moves the grid a row, so from the top row it has
  nowhere else to go) or the first event, or with none, moves it to the sub-tab row,
  and again to the top row; `↓`/`j` moves it back down a level at a
  time. Where the panel has no sub-tab row (Load analysis with
  Performance Insights off), focus skips it both ways. The focused tab
  row's open tab is drawn bright, with a `›` at the start of the row; the
  other row's open tab is grey~~, and the table's `›` dims~~. *(Amended
  2026-12-31, after trying it: the dim `›` still lit its row, so the
  first row looked chosen.)* While a tab row has focus the table and the
  event list draw no selection, neither `›` nor a lit row; `↓` brings it
  back on the row it was on. In a full-size
  widget `↑↓` choose its series (in blocks, scroll its bands); *(amended
  2026-12-30, after trying it)* `↑` from its legend's first line, or with none
  chosen (in blocks, with its bands at the top), moves focus to the
  sub-tab row, as from the grid's top row, clearing the chosen series, the widget staying open until
  a tab is opened or `esc` closes it. While a tab row has focus:
  - `←→`/`h l` open the row's previous or next tab, stopping at its
    ends. *(Amended 2026-12-30, after trying it:)* while the chart's
    cursor shows they move it instead, returning focus to the rows, as
    the row keys below do: a shown cursor decides, not focus.
  - Keys that act on the rows first return focus to the rows, then act
    as they would there, so what shipped keeps working after an
    overshooting `↑`: `/`, `s`/`S`, `g`/`G` (`Home`/`End`)
    (`y` acts only in the SQL detail, which has no tab rows).
    *(Amended 2026-12-31: with the selection not drawn, `enter` and
    `+`/`-` acted on a row the screen didn't show as chosen.)* `enter`
    and `+`/`-`, which act on the selected row, widget or event, only
    return focus to the rows, showing the selection; the next acts.
  - Every other key works as it does on the rows: `esc` (hide the
    cursor, clear the filter, clear the scope, leave Telemetry, back to
    the list), `c`, `w`/`W`, `b`/`B`, `t`, `r`, `a`, `z`, `?`,
    `q`/`Ctrl-C`, and `1`–`9`, which also return focus to the rows.
  The key bar follows the focus: on a tab row it shows `←→ tabs`, where
  `↑`/`↓` go and `c cursor`, and at 80 columns `←→ tabs` is the last to
  drop. While the dimensions are still asked for or the range is
  refused, the tab rows take no keys (D21, B6): focus acts as on the
  rows until they're live, then returns to where it was, unless the
  wheel put it on the rows meanwhile. With Performance Insights off and
  the range refused, Load analysis draws no top row (`8`/`9` still open
  Telemetry); leaving Telemetry from its sub row puts focus on the top
  row, since Load analysis has no sub row then.
  Opening another instance resets the panel to Load analysis (T27), with
  focus on its Top SQL tab again; a range change keeps the panel and
  the focus. The top row costs one line: at 80×24 the panel shows one row
  fewer.
- [x] **T30** The mouse, as R1b's #24 has it for rows. A click on a tab
  in either tab row opens it, as `←→` to it would (T27's calls)~~, and
  puts focus on the rows~~. *(Amended 2026-12-31, after trying it: the
  first row lit up instead of the tab clicked. A click on a tab now
  puts focus on that tab's row, the tab highlighted, as in the console;
  `↓` or a click on a row enters the rows.)* *(Amended 2026-12-31: from
  a tab row, where no selection is drawn, a click on a row, widget or
  event only selects it, even the selected one; the next click acts.)*
  A click on a widget selects it, and a click on
  the selected widget opens it full size, as `enter` does; a click on an
  event selects it, and a click on the selected event moves the cursor
  to it. On a full-size widget, a click on a legend item chooses its
  series (T6). Any click on a widget, an event or a row also puts focus on the
  rows; in a full-size widget, a click on a legend name does, and a click
  that chooses nothing (the plot, a gap, `+N`, blocks) leaves focus. The wheel moves through rows, widgets or events as `↑↓` do, but
  never moves focus to or between tab rows: while a tab row has focus,
  its first tick only returns focus to the rows, showing the selection
  where it was *(amended 2026-12-31; it also moved a row, so the
  selection appeared one below)*. A click on the load chart moves
  its cursor *(amended 2026-12-30, after trying it: it left focus on a
  tab row, so the next `→` stepped its tabs, not the cursor)* and puts
  focus on the rows, so `←→` move the cursor; so does `c` showing it
  from a tab row, and while it shows `←→` on a tab row move it, focus
  going to the rows. A click in Telemetry never acts on Load
  analysis's hidden table. While the help, the range picker or a filter
  being typed is open, the mouse does nothing, as now.
- [x] **T2** Until Telemetry first opens on an instance, cwdi makes no
  CloudWatch, `DescribeEvents` or Telemetry Performance Insights call for
  it. Leaving Telemetry makes the calls T27 gives.

### Metrics
- [x] **T3** Metrics shows the engine table's widgets for the instance's
  engine (§4), in its order, each with the table's title, series and
  sources. An engine or version not in the table uses its family's
  widgets.
- [x] **T4** *(Amended 2026-12-29: the grid fills the panel's
  height and shows a scrollbar; one row with empty lines under it read as
  paging sideways.)* Each widget is a Braille line chart in a box, as the
  panels are, its border lit when it's selected: its title in the top
  border (a `cw` mark when any series comes from CloudWatch), y labels at the top, middle
  and bottom of its range in the widget's unit, the time axis, and a
  legend with one colour per series; where series share a cell, the one
  later in the legend colours it. A legend too long for its line drops
  series from the end for `+N`; when not even the first name fits beside
  the count, that name is cut with `…` rather than dropped. *(Amended
  2026-12-30, after trying it: a widget whose names were all long said
  only `+2`. In Braille only: blocks, which shows its first series with
  `1 of N`, still cuts a long name's line at its end, losing the count.)*
  Widgets sit as many across as fit
  at 36 columns each, at least one, in rows that fill the panel's
  height: a row that doesn't fit shows its top lines, cut off at the
  panel's border, and the selected widget's row is always shown whole.
  When the panel is shorter than one full-height row, widgets shrink to
  fit it, keeping their axis and legend, as now, and that one row is all
  the grid shows. When not every row fits, the panel's right border shows a scrollbar,
  as the Events list's does; `↑↓` move the selection a row, in its
  column (to the next row's last widget when that row is shorter),
  scrolling the grid a row at a time, and `←→` move it a widget back or
  on in reading order. `c` shows the chart's cursor, or hides it as
  `esc` does, here and on every panel with a load chart; while it
  shows, `←→` move it, as they do elsewhere with or without it. Where `↑↓`
  move, the key bar shows `↑↓←→ move` and `c cursor`; on a full-size
  widget it keeps `←→ cursor`. The load
  chart keeps its size.
- [x] **T5** Every widget covers the load chart's window at its period,
  and CloudWatch's at no finer than 60 s. The load chart's cursor shows
  as one highlighted column in every widget, at the same time. *(Added
  2026-12-30, as the console draws them:)* each widget's plot draws a dim
  horizontal line at each y label, under its data.
- [x] **T6** *(Amended 2026-12-30: with the cursor hidden, no values,
  as the console shows none before a hover, unless no cursor can be
  shown.)* Enter on a widget opens it full size in the load chart's
  columns, each series named; while the cursor shows, each with its
  value at the cursor, its minimum and its maximum for the window.
  Where there's no load chart for the cursor (PI off, no load in the
  window, or a failed load call), each shows its latest value, minimum
  and maximum instead. *(Amended 2026-12-30, as the console lays out
  and highlights its charts:)* in Braille the series are a legend under
  the plot and its time axis, named side by side and wrapped, taking up
  to a third of the room; when they need more lines, those with the
  chosen series show and the last says `+N`. While the cursor shows,
  the legend opens with its time and each series carries its value
  there, as the console's tooltip; where there's no cursor, its latest
  value; there's no minimum or maximum, as the console shows neither.
  `↑↓` (and the wheel), a legend line at a time to the item nearest
  above or below, or a click on a legend item (T30), choose a
  series, whose line is drawn over the others, which dim, as hovering a
  legend item does in the console; once one is chosen, `←→` step the
  choice along the legend while the cursor is hidden (once shown, they
  move it); a click on the
  chosen item clears the choice, and so does Esc (T1). `--charts blocks` keeps each series' line,
  with its value, minimum and maximum, above its own band, and `↑↓`
  scroll the bands. Esc goes back to the grid.
- [x] **T7** With `--charts blocks`, each widget draws without Braille: a
  single-series widget as filled bars, a multi-series one as its first
  series' bars with `1 of N` in the legend; its full-size view shows
  every series, one row of bars each.
- [x] **T8** A widget with no data in the window says `No data in this
  range`, as the console's does.
- [x] **T9** Before its first metrics fetch for an instance, cwdi lists
  the instance's counters with `pi:ListAvailableResourceMetrics` (`os`
  and `db` types, every page AWS returns, once per instance per
  session) and expands each per-volume pattern into one series per
  listed disk device (`nvme*`, `xvd*`; RDS also lists `filesystem`,
  `rdsdev` and, on Oracle, `rdsdbdata`, the same disks again, which the
  console doesn't draw). Every other series is sent as the table has it,
  listed or not, and no widget is hidden. A list with no `os` counters
  yet (a new instance) isn't kept, so the next fetch asks again. Denied, the per-volume
  widgets say `needs pi:ListAvailableResourceMetrics` and the list
  isn't asked for again for the session (as R2's D16, per instance as
  T13 says); throttled or timed out, they draw no series for this fetch
  and the list is asked for again on the next.

### Events
- [x] **T10** Events lists the RDS events for the instance in the load
  chart's window, and for an Aurora member its cluster's too, merged
  oldest first: time (in the chart's time zone),
  category and the event's note.
- [x] **T11** Enter on an event moves the load chart's cursor to the bar
  that contains its time; the load legend and every metric chart show
  that bar, and the top tables still cover the whole window (R1b B18).
  It makes no call.
- [x] **T12** No events in the window: `No events in this range`.

### Fetching and cost
- [x] **T13** Opening Telemetry, and `r` or a range change while it is on
  screen, fetch its metrics and events (a hidden panel whose data is out
  of date fetches when shown again): `GetMetricData` for all the open
  instance's CloudWatch series, one call unless AWS pages the answer
  (100,800 points a call); `DescribeEvents`, one call for the instance
  and one for its cluster, each paged as AWS returns it; and as few
  `GetResourceMetrics` calls as the API's per-request limit allows for
  its counters. With Performance Insights off, no Performance Insights
  call is made. Each of the three new reads, denied once on an
  instance, is not made again for that instance in the session (as
  R2's D16, scoped to the instance because IAM policies can be). A newer fetch cancels an
  older one and drops its results.
- [x] **T14** Auto-refresh (`--refresh` or `a`) fetches Telemetry again only
  while it is the panel on screen and the range is relative; hidden, or
  on an absolute range (R1b B14), a tick makes none of T13's calls.
- [x] **T15** The help screen states how many CloudWatch metrics one
  fetch requests for the open instance, and that CloudWatch bills each.

### Permissions and missing data
- [x] **T16** Without `cloudwatch:GetMetricData`, each widget's CloudWatch
  series is replaced by `needs cloudwatch:GetMetricData`; its other
  series still draw. Without `rds:DescribeEvents`, the Events tab says
  `needs rds:DescribeEvents`. Without either, the rest of cwdi works.
- [x] **T17** With Performance Insights off, Telemetry opens: CloudWatch
  series and events draw, and each Performance Insights series says
  `Performance Insights is off`.
- [x] **T18** Every text from AWS on these screens (event notes, metric
  and unit names) is sanitised as AC23 requires.
- [x] **T19** cwdi's read-only allow-list (ADR 0009) gains
  `cloudwatch:GetMetricData`, `rds:DescribeEvents` and
  `pi:ListAvailableResourceMetrics`, and nothing else; the README's
  policy lists them, and the policy test checks it.

### The vCPU line
- [x] **T26** The load call asks for `os.general.numVCPUs` whenever
  `ProcessorFeatures` don't give the count, Enhanced Monitoring or not,
  except on `db.serverless` (ADR 0019), and the call could be repeated
  without it: it has no scope, its slice is Waits or one that has
  answered for the instance in the session, and its range is within
  Performance Insights' retention. *(Amended in review of #58: a call
  that couldn't be repeated leaves the counter out, so a rejection of
  its slice or scope is never blamed on the counter; the TUI falls back
  to EC2, and the next refresh asks again.)* If AWS rejects such a call
  with an `InvalidArgumentException`, cwdi repeats it once without the
  counter, doesn't ask again for that instance in the session, and falls
  back to EC2 as ADR 0010 does. The retry runs before R2's D17, so only
  a rejection of the retried call can remove a slice. This retry, at
  most once per instance per session, joins R1b's FB2 retry as an
  exception to R2's D18. AC8's Enhanced-Monitoring-off case now expects
  the counter in the load call.

### Calls per event
- [x] **T27** *(Amended by ADR 0021: the tab-row, click and focus
  rows are new.)* R2's D21 table gains these rows; every other event makes
  D21's calls, and while Telemetry is on screen the hidden top table
  makes none (no `DescribeDimensionKeys`). Tests count them. "T13's" is
  T13's calls, each paged as AWS returns it, less any denied or
  rejected for the instance (T13, T21) and, with Performance Insights
  off, less the Performance Insights ones; the counter list only on an
  instance's first fetch. "Back to Load analysis" is `←`
  on the top row or a click on its tab (ADR 0021, T30), `esc`'s last
  step, or the number of its open tab.

  | Event | Calls |
  |---|---|
  | `→` on the top row, a click on its Telemetry tab (T30), `8` or `9` to Telemetry, first time or out of date | T13's |
  | The same, up to date; `8`/`9`/`←→` or a tab click within it | none |
  | Back to Load analysis, up to date; filter and scope kept | none |
  | Back to Load analysis, out of date; filter and scope kept | 1 DDK, plus 1 DDK if a digest is expanded (D21's Refresh, without its GRM) |
  | `1`–`7` from Telemetry to a different tab | D21's tab change (its DDK covers the current range) |
  | `r`, a range change, or an auto-refresh tick on a relative range, Telemetry on screen | D18's refresh calls without its DDKs (the chart's GRM with T26's counter, its vCPU and cluster lookups, T26's retry), plus T13's; with Performance Insights off, none of the GRM |
  | Auto-refresh tick on an absolute range | none (R1b B14) |
  | Another instance opened | D21's row; the panel resets to Load analysis, so no Telemetry call |
  | Cursor move, Enter on an event, `esc` before its last step, a focus move (`↑`/`↓` between the panel's rows and the tab rows, T29) | none |
  | Load analysis's table keys while Telemetry is on screen | none (they do nothing); `w`/`W` as D21 |


## 4. Interfaces

### Keys (ADR 0020, amended by ADR 0021)
| Key | Does |
|---|---|
| `←→` / `h l` | on a tab row: the row's previous or next tab, or, on the top row, the panels; on Metrics' grid: a widget back or on; with the chart's cursor shown, on the rows or a full-size widget: move it |
| `c` | show the chart's cursor on its newest bar, or hide it |
| `8` / `9` | open Metrics / Events, from either panel; shown only in `?` |
| `1`–`7` | R2's tabs; from Telemetry, back to Load analysis at that tab; shown only in `?` |
| `↑↓` / `j k` | move between rows, widget rows or events; `↑`/`k` on the first row moves focus to the sub-tab row, then the top row, and `↓`/`j` back down a level at a time (T29) |
| `enter` | open a widget full size; on an event, move the cursor to its bar; on a tab row, return focus to the rows first |
| `esc` | in Telemetry: leave a full-size widget, then hide the cursor, then go back to Load analysis; there, as ADR 0018 says; the same on a tab row |

The key bar follows the focus (T29). Load analysis's table keys, except
`w`/`W` on the chart, do nothing while Telemetry is on screen.

**Breaking (0.2.0).** As the console's tab rows (ADR 0021, amended),
three shipped keys change: `tab` and `shift+tab` no longer change tabs
(`←→` on the tab row do); `←→` no longer show the chart's cursor (`c`
does, then `←→` move it); and a view opens with focus on its Top SQL
tab, so the first `↓` enters the rows rather than selecting the second
row. `enter`, `esc` and the row keys pressed on opening do what they did.
`m`, `8` and `9` came after v0.1.3, so removing `m` breaks no release.

### Flag
- `--charts braille|blocks` (default `braille`): how Telemetry's
  widgets are drawn (T7). It doesn't change the load chart, which stays
  bars. Flags are public surface.

### The engine table
- A table in `internal/aws`, beside `engines.go`'s per-engine facts: for
  each engine family, its widgets in the console's order, each with its
  title, unit and series, and each series' source (a Performance
  Insights counter with its statistic, or a CloudWatch `AWS/RDS` metric
  with its statistic). A series is concrete or a per-volume pattern
  (T9).
- Filled from the console as observed on 2026-12-28 (§1), each widget's
  names as its "View in metrics" query shows them. A test checks each
  Performance Insights name against the names a real instance of its
  family answered, and each per-volume pattern against that instance's
  counter list. A counter AWS gives in KB (`os.swap.*`,
  `os.memory.physAvailKb`, `os.diskIO.rdstemp.*KbPS`) is scaled to the
  bytes its widget's title names.

### AWS calls (all reads)
| Call | When | Permission |
|---|---|---|
| `pi:ListAvailableResourceMetrics` | once per instance per session, before the first metrics fetch, every page AWS returns (one, as observed: `MaxResults` is ignored by the CLI and refused through the SDK) | optional |
| `pi:GetResourceMetrics` | each Telemetry fetch, batched to the API's limit | already required |
| `cloudwatch:GetMetricData` | each Telemetry fetch, one call unless paged | optional |
| `rds:DescribeEvents` | each Telemetry fetch, for the instance and an Aurora member's cluster, paged by AWS | optional |

`cloudwatch` is a new SDK client in `internal/aws` (a new module,
`service/cloudwatch`, justified in its PR), under ADR 0009's
allow-list. The README's policy gains the three actions, each with a
line saying what works without it.

## 5. Failure modes and edge cases

- [x] **T20** **One source fails, the others draw.** Performance
  Insights, CloudWatch and events are fetched independently; a failure
  in one (denied, throttled, timed out) shows in the widgets or tab it
  feeds, naming the cause, and the rest draw. A throttled or timed-out
  source keeps its last data, marked stale, until the next fetch.
- [x] **T21** **A rejected counter.** If `GetResourceMetrics` still
  rejects a name as unknown (AWS changed its names since the table was
  checked), the widgets in that batch say `not available on this
  instance` and the other batches draw; that batch is not sent again
  for the instance in the session.
- [x] **T22** **Old windows.** CloudWatch keeps 1-minute data for 15
  days, 5-minute data for 63 days and hourly data for 455 days; for a
  window reaching past one of these, the CloudWatch period is the next
  coarser one, and the full-size widget says which. RDS keeps events for
  14 days: a window wholly older than that makes no `DescribeEvents`
  call and says `RDS keeps events for 14 days` instead of an empty
  list; a window partly older lists what AWS returns, with that note.
- [x] **T23** **Narrow terminals.** A title too long for its widget is
  shortened with `…`; the full-size view shows it whole.
- [x] **T24** **Many events.** The list holds every event in the window,
  paging `DescribeEvents` as AWS returns it, up to 1,000 in the merged
  list, then stops paging; past that it
  says `more than 1,000 events in this range` and asks for a shorter
  one.
- Calls use R1's timeouts and cancellation; none of them retries on its
  own beyond the SDK's standard retry.
- An instance deleted mid-session: its calls fail as R1's do, and
  Telemetry says so.

## 6. Threat model

**Assets.** The AWS account's resources, which cwdi must never change;
the account's bill (CloudWatch charges per metric requested) and its
shared API quotas; what the user's terminal shows; and the data on these
screens (event notes can name hosts, users and parameter groups).

**Entry points and trust boundaries.** Responses from Performance
Insights, CloudWatch and RDS events are untrusted text and numbers. The
`--charts` flag and keys come from the user, who is trusted. AWS
credentials stay with the SDK, as in R1.

| Threat (STRIDE) | Mitigation |
|---|---|
| **Elevation of privilege / tampering:** the new CloudWatch client, or a new RDS call, mutates the account | ADR 0009's allow-list refuses any call not on it before signing; R3 adds only three reads (T19) |
| **Denial of service / cost:** fetching loops run up the bill or exhaust the account's `GetMetricData` quota, slowing other tools | No fetch until Telemetry opens, none while hidden or on an absolute range's ticks, no repeat of a denied call, a newer fetch cancels an older one (T2, T13, T14, T27); the cost is stated (T15) |
| **Tampering with the terminal:** an event note or metric label carries escape sequences | Sanitised as AC23 requires (T18) |
| **Information disclosure:** event notes or metric values written to disk or logs | None written: Telemetry data stays in memory (T28) |
| **Denial of service:** values that break the renderer (NaN, infinities, negatives, a flat or empty series) crash or hang the view | **T25** below, with a fuzz test of the chart renderer (production-readiness item 9) |

- [x] **T28** Event notes and metric values never reach the logger,
  error messages or disk, as R1's AC20 requires for SQL text; a test
  with a hostile event fixture checks the log output.
- [x] **T25** The chart renderer draws any series, including NaN,
  infinities, negatives, one point, a flat line and none, without
  panicking, in bounded time, and within its box; a fuzz test covers it.

Spoofing and repudiation add nothing beyond R1: the SDK authenticates
every call, and cwdi records nothing.

## 7. Open questions

1. ~~**`GetResourceMetrics`' per-request limit**~~ Answered in M2: 15
   metric queries a request, as AWS's API reference says; a 16th is
   refused (`ValidationException`, real call, 2026-12-28). The CPU
   widget is seven series on every engine but SQL Server (two), so a
   fetch makes two or three calls.

## Milestones

Each is one PR that says "Part of #51". Each updates the README, the
user guide and the `?` box for its keys and flags, and keeps the
call-count tests passing (R2's D18 and D21, T27).

| | Milestone | Criteria | Depends on |
|---|---|---|---|
| M1 | **The vCPU line.** `os.general.numVCPUs` without the Enhanced Monitoring gate, the one retry, EC2 as fallback | T26; ADR 0019 | none |
| M2 | **The AWS layer.** The CloudWatch client and the three new reads under ADR 0009's allow-list (an entry in its Amendments; the README policy); the engine table from Appendix A with its per-volume patterns (the CPU list and `GetResourceMetrics`' per-request limit checked against AWS); the counter list's pages and pattern expansion; batching; paging; fixtures from real responses | AWS layer of: T3 (table), T9 (list, expansion), T13 (calls, paging), T21 (batch rejection), T22 (CloudWatch periods), T24 (event paging); T19 | none |
| M3 | **The chart renderer.** Braille lines, shared cells, y labels and axis, the cursor column, block-character mode, the fuzz test | T4 (the widget), T5 (drawing), T7, T25 | none |
| M4 | **Telemetry and Metrics.** `m`, `8`/`9`, `tab`, the grid, the full-size view, `esc`'s order, table keys off, no data, missing permissions, PI off, narrow terminals, fetching only while visible, the help screen's count, the calls per event | T1, T2, T3 (grid), T4 (widgets per row), T5 (window and cursor), T6, T8, T9 (the per-volume widgets' messages), T13 and T14 (metrics), T15, T16 (CloudWatch), T17 (metrics), T18 (metric names), T20 (metrics), T21 (message), T22 (the full-size note), T23, T27 (all rows but Enter), T28 (metrics); ADR 0020 | M2, M3 |
| M5 | **Events.** The list with cluster events, Enter to move the cursor, no events, past 14 days, more than 1,000 | T10–T12, T13 and T14 (events), T16 (events), T17 (events), T18 (event notes), T20 (events), T22 (14 days), T24, T27 (Enter), T28 (events) | M2, M4 |
| M6 | **Tab rows and focus.** The top row, focus between the rows, `←→` on the focused row (`tab` removed, amended), `m` removed (README key table, `?` help and user guide too), the key bar at 80 columns, clicking a tab, the wheel kept off the tab rows (it sends `↑`/`↓` today) | T1 (amended), T29, T27 (the tab-row and focus moves), T30 (tabs, the wheel and focus); ADR 0021 | M5 |
| M7 | **The grid scrolls down.** Rows fill the panel, the last cut off; the selected row whole; the scrollbar; 80×24 and wide terminals; clicking a widget or an event | T4 (amended), T30 (widgets, events, no click through to the hidden table) | M5 |

M1, M2 and M3 can run in parallel; M4 needs M2 and M3, M5 needs M4, and M6 and M7 need M5. M6 and M7 can
run in parallel, but both change the panel's height at 80×24: whichever
merges second rebases its 80×24 tests on the other.

## Appendix A: the console's default widgets, as observed

Names are as each widget's "View in metrics" query names them. M2
sent every Performance Insights name below to a real instance of its
family, and AWS answered each, listed by the instance or not
(`testdata/pi/table-<family>.json`).

Database Insights › Database Telemetry › Metrics, standard mode,
us-east-1, 2026-12-28, Enhanced Monitoring off. Statistics are `.avg`
unless shown. **[cw]** marks a CloudWatch `AWS/RDS` metric; the rest are
Performance Insights counters. `{a,b}` stands for several series.

### RDS PostgreSQL 18.3 (19)
1. CPU Utilization (Percent): `os.cpuUtilization.{steal,guest,irq,wait,user,system,nice}`, no total or idle; the same on every engine but SQL Server
2. Free Memory (Bytes): FreeableMemory [cw]
3. IO latency (Seconds): ReadLatency, WriteLatency [cw]
4. EBS I/O operations (Per second): ReadIOPS, WriteIOPS [cw]
5. EBS IO read operations by volume: `os.diskIO.<volume>.readIOsPS`, one per volume the instance lists (the console's own volume names vary; §2 goal 10)
6. EBS IO write operations by volume: `os.diskIO.<volume>.writeIOsPS`
7. IO throughput (Bytes per second): ReadThroughput, WriteThroughput [cw]
8. Free storage space (Bytes) (Minimum): FreeStorageSpace [cw, Minimum]
9. Vacuum: Max used transaction IDs: `db.Transactions.max_used_xact_ids.max`
10. Max time idle in transaction (Seconds): `db.state.idle_in_transaction_max_time.max`
11. Network throughput (Bytes per second): `os.network.{tx,rx}`
12. Connection Utilization (Connections): `db.User.numbackends`
13. Sessions: `db.state.{idle_in_transaction_aborted_count,idle_in_transaction_count,idle_count,active_count}`
14. Tuples: DML (Tuples per second): `db.SQL.tup_{deleted,updated,inserted}`
15. Tuples: Reads (Tuples per second): `db.SQL.tup_{returned,fetched}`
16. Transactions (per second): `db.Transactions.xact_{commit,rollback}`
17. Transaction in progress: `db.Transactions.{blocked,active}_transactions`
18. IO cache vs. disk reads (Pages per second): `db.IO.blks_read`, `db.Cache.blks_hit`
19. Deadlocks (Deadlocks per minute): `db.Concurrency.deadlocks`

### RDS MySQL 8.4 and MariaDB (23)
1–8. As PostgreSQL's 1–8.
9. Network throughput: `os.network.{tx,rx}`
10. Connection Utilization: `db.Users.Threads_connected`
11. Sessions: DBLoad [cw], `db.Users.{Threads_running,Aborted_clients}`
12. Logins (Connections): `db.Users.{Connections,Aborted_connects}`
13. InnoDB history list length: `db.Transactions.trx_rseg_history_len`
14. Queries (Per second): `db.SQL.Queries`
15. DML (Rows per second): `db.SQL.Innodb_rows_{deleted,updated,inserted}`
16. Select throughput: `db.SQL.Com_select`
17. Active transactions vs. locks: `db.Transactions.active_transactions`, `db.Locks.innodb_row_lock_waits`
18. Buffer pool hit ratio (Percent): `db.Cache.innoDB_buffer_pool_hit_rate`
19. IO cache vs. disk reads: `db.Cache.{Innodb_buffer_pool_reads,innoDB_buffer_pool_hits}`
20. Row lock time (Milliseconds): `db.Locks.Innodb_row_lock_time`
21. Deadlocks (per minute): `db.Locks.innodb_deadlocks`
22. Swap space usage (Bytes): SwapUsage [cw]
23. Bin log disk usage (Bytes): BinLogDiskUsage [cw]

### Aurora MySQL 3.10 (21)
CPU; Free Memory: FreeableMemory [cw]; Out of Memory Kills:
`os.memory.outOfMemoryKillCount`; I/O Latency:
`os.diskIO.auroraStorage.{readLatency,writeLatency}`, `os.diskIO.rdstemp.await`;
IO operations, IO throughput and IO disk queue depth, each for
`os.diskIO.auroraStorage.*` and `os.diskIO.rdstemp.*`; Network; then
MySQL's 10–14; Query latency: SelectLatency, InsertLatency,
UpdateLatency, DeleteLatency, CommitLatency, DMLLatency, DDLLatency [cw];
Query throughput: SelectThroughput, InsertThroughput, UpdateThroughput,
DeleteThroughput, CommitThroughput, DMLThroughput, DDLThroughput [cw]; then MySQL's 15 and 17–21.

### Aurora PostgreSQL 17.9 (18)
1. CPU Utilization: `os.cpuUtilization.*`
2. Free Memory: FreeableMemory [cw]
3. I/O Latency (Milliseconds): CommitLatency [cw], `os.diskIO.{readLatency,writeLatency,await}`
4. IO operations: `os.diskIO.auroraStorage.{readIOsPS,writeIOsPS}`, `os.diskIO.rdstemp.{readIOsPS,writeIOsPS}`
5. IO throughput: `os.diskIO.auroraStorage.{readThroughput,writeThroughput}`, `os.diskIO.rdstemp.{readKbPS,writeKbPS}`
6. IO disk queue depth: `os.diskIO.auroraStorage.diskQueueDepth`, `os.diskIO.rdstemp.avgQueueLen`
7–10. As PostgreSQL's 9–12 (12 as `db.User.numbackends.max`).
11. Sessions: DBLoad [cw], `db.state.{idle_in_transaction_aborted_count,idle_in_transaction_count}`
12. Queries (Per second): `db.SQL.{queries_started,queries_finished}`
13–18. As PostgreSQL's 14–19.

### Oracle SE2 19c (14)
1. CPU Utilization: `os.cpuUtilization.*`
2. Free Memory: FreeableMemory [cw]
3. IO latency: ReadLatency, WriteLatency [cw]
4. EBS I/O operations: `os.diskIO.{readIOsPS,writeIOsPS}`
5–6. EBS IO read and write operations by volume: `os.diskIO.<volume>.{readIOsPS,writeIOsPS}`
7. IO throughput: ReadThroughput, WriteThroughput [cw]
8. Free storage space (Minimum): FreeStorageSpace [cw, Minimum]
9. Network throughput: `os.network.{tx,rx}`
10. Connections (Count): DatabaseConnections [cw]
11. Logons (Logons per second): `db.User.logons cumulative`
12. Redo size (Bytes per second): `db.Redo.redo size`
13. Swap space usage (Bytes): `os.swap.{total,free,cached}`
14. Swapping (Bytes): `os.swap.{in,out}`

### SQL Server Express 2019 (13)
1. CPU Utilization: `os.cpuUtilization.{kern,user}`
2. Free memory available (Bytes): `os.memory.physAvailKb`
3. IO latency: ReadLatency, WriteLatency [cw]
4. IO operations (per second): `os.disks.{rdCountPS,wrCountPS}`
5. IO throughput: `os.disks.{rdBytesPS,wrBytesPS}`
6. Free storage space (Minimum): FreeStorageSpace [cw, Minimum]
7. Network throughput: `os.network.{rdBytesPS,wrBytesPS}`
8. Connection Utilization: `db.General Statistics.User Connections`
9. Batch requests (Per second): `db.SQL Statistics.Batch Requests`
10. Stored procedure compilations: `db.SQL Statistics.{SQL Re-Compilations,SQL Compilations}`
11. Transaction in progress: `db.Databases.Active Transactions (_Total)`
12. Processes blocked: `db.General Statistics.Processes blocked`
13. Deadlocks (per second): `db.Locks.Number of Deadlocks (_Total)`

Not observed: MariaDB beyond its first rows and its last (the same as
MySQL's), and Aurora writers (the readers were opened).

