# cwdi user guide

Everything cwdi shows and every key and flag, in more detail than the
[README](../README.md). The behaviour is specified in the
[R1 spec](https://github.com/arinpro/cwdi/blob/main/docs/specs/cwdi-load-and-top-sql.md) and its
[R1b amendments](https://github.com/arinpro/cwdi/blob/main/docs/specs/cwdi-r1b-console-parity.md).

## Starting cwdi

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
| `--instance` | Open this DB instance's view directly, skipping the list |
| `--window` | Starting window back from now: 1 to 9999 of `m`, `h`, `d` or `w`, such as `30m`, `3h` or `2w` (default `3h`) |
| `--from`, `--to` | A fixed range instead of a window, both required: `YYYY/MM/DD hh:mm:ss` or RFC 3339 (`2026-12-18T14:00:00Z`); without an offset, read in local time (or UTC with `--utc`). The end can't be in the future |
| `--utc` | Read and show times in UTC instead of local time; `z` switches back |
| `--refresh` | Auto-refresh interval, at least `30s`, and starts with it on; off by default (`a` turns it on, `r` refreshes once), and paused while a fixed range is shown |
| `--charts` | How Telemetry draws its charts: `braille` (default), as lines of Braille dots, or `blocks`, as bars of block characters, for fonts without Braille. The load chart is bars either way |

Exit codes: 0 for a normal quit, 1 for a runtime error, 2 for a usage error.

cwdi asks the terminal for its background colour and picks a dark or
light theme to match; a terminal that doesn't answer gets the dark one.
It draws in 24-bit colour, which terminals with 256 or 16 colours get
the nearest of, and `NO_COLOR` turns colour off.

## Keys

| Where | Key | Does |
|---|---|---|
| Anywhere | `q`, `Ctrl-C` | Quit, cancelling calls in flight; while typing a filter or in the range picker, only `Ctrl-C` |
| Anywhere | `?` | Show or hide every key in a box over the screen (while typing a filter or in the picker, it types or does nothing); while it's open, `?` or `Esc` close it, `q` and `Ctrl-C` still quit, and other keys do nothing |
| List, Instance | `r` | Refresh what's shown |
| List, Instance | `z` | Show times in local time or UTC; the range and data stay the same |
| List | `↑`/`k`, `↓`/`j` | Move |
| List, Instance | `g`/`Home`, `G`/`End` | First or last row |
| List | `/` | Filter by substring; `Esc` clears it, `Enter` keeps it |
| List | `Enter` | Open the instance: its load by wait and top SQL |
| List | `Esc` | Cancel calls in flight, or clear the filter |
| Instance | `t` | Pick the time range (see below) |
| Instance | `a` | Turn auto refresh on, every minute or at `--refresh`'s interval, or off; it lasts for the session, and the first refresh comes an interval later. The key bar pairs it with `r` (`r/a refresh/auto`) |
| Instance | `←`/`h`, `→`/`l` | On a tab row, open the previous or next tab of that row, unless the chart's cursor shows, which they move instead; a view opens with focus on its Top SQL tab (see Tabs) |
| Instance | `1`–`7` | A shortcut from anywhere in the view: open a tab by its number: `1` SQL, `2` waits, `3` hosts, `4` users, `5` session types, `6` applications, `7` databases; a tab the instance doesn't have does nothing. From Telemetry, back to the tabs at that one |
| Instance | `8`, `9` | A shortcut: open Telemetry's Metrics, or its Events |
| Telemetry | `↑↓`, `←→` | On Metrics, move the selected chart a row, or a chart back or on; with the chart's cursor showing, `←→` move it. With a chart full size, `↑↓` choose a series to highlight and then `←→` move along the legend (with `--charts blocks`, `↑↓` scroll its bands) |
| Instance | `c` | Show or hide the load chart's cursor, on its newest bar; while it shows, `←→` move it |
| Telemetry | `Enter` | On Metrics, open the selected chart full size (see below), and `Esc` goes back to the charts; on Events, move the chart's cursor to the selected event |
| Instance | `↑`/`k`, `↓`/`j` | Move through the tab's rows; `↑` on the first row moves focus to the tab rows, then to the load chart's legend, and `↓` back down (see Tabs) |
| Instance | `s`, `S` | Sort the tab by the next column, or reverse the sort: on SQL load, calls/s, rows/s and ms/call, on the others load and name |
| Instance | `/` | Filter the tab by text in its rows' names; `Esc` clears it, `Enter` keeps it |
| Instance | `Enter` | On the SQL tab, open the statement's full text; on an expanded digest's statement, that statement's. On the other tabs, scope the chart to the row; on the scoped row, clear it (see below) |
| Instance | `+`, `-` | On the SQL tab, expand the highlighted digest into its statements, or collapse it (see below) |
| Instance | `←`/`h`, `→`/`l` | On the rows or a chart full size, move the load chart's cursor a bar while `c` shows it; a click on the chart puts it on the nearest bar (see below) |
| Instance | `w`, `W` | Show the next or previous series of the slice alone on the chart (a wait, a user, …), and only the rows with load in it on the open tab; after the last, all again. A click on a name in the chart's legend, or in the cursor's readout, shows it alone, and again shows all. On the legend, `←→` do the same as a hover (see Tabs) |
| Instance | `b`, `B` | Split the chart and the rows' bars by the next or previous slice |
| Instance | `Esc` | Hide the chart's cursor; else show every series again, if one is shown alone; else clear a kept filter; else clear the scope; otherwise back to the list, cancelling the view's calls |
| SQL detail | `↑`/`k`, `↓`/`j`, `PgUp`, `PgDn` | Scroll; the key bar offers `↑↓ scroll` when the statement doesn't fit, and `?` lists the rest |
| SQL detail | `g`/`Home`, `G`/`End` | First or last line |
| SQL detail | `y` | Copy the full text (see below) |
| SQL detail | `c`, `←`/`→`, `w`/`W` | On the digest's chart: show or hide the cursor, move it, show one wait alone (see below) |
| SQL detail | `r` | Fetch again what's missing, such as text still loading or a chart that failed |
| SQL detail | `Esc` | Hide the chart's cursor; then back to the instance as you left it, cancelling the detail's calls and any copy |

The key bar shows every key from 224 columns, a few more while auto
refresh counts down; a narrower terminal drops the least used keys
first, `z` among them, shortening `r/a refresh/auto` to `r refresh`
before dropping it, and `?` lists them all.

The last line lists the keys that act on the screen, and a narrow
terminal ends it with `? more`. Its right side says how old the data
shown is (`● 12s ago`) and, while auto refresh is on, when the next
refresh comes (`· next in 48s`). When a refresh fails and older data
stays, it says so instead (`▲ refresh failed (throttled) · data 2m
old`). For three seconds after a copy, a range change, `z` or `a`, it
confirms what happened instead.

The mouse works too: the wheel moves through rows or scrolls the detail,
but never up into the tab rows; a click selects a row, and a click on
the selected row acts on it as `Enter` does: opens it on Top SQL, and
scopes the chart to it, or clears the scope, on the other tabs. A
click on a tab in either tab row opens
it and puts focus on that row, the tab highlighted, with no row shown
chosen; `↓`, a click on a row or the wheel enters the rows. In
Telemetry, a click selects a chart or an event, and a click on the
selected one opens the chart full size or moves the cursor to the
event, as `Enter` does. From a tab row a click on a row, chart or event
only selects it, even the one selected before, so nothing opens until
you see it chosen. On a chart full size, a click on a series' name
in the legend highlights its line. A box with more rows than it shows, such as a
long top SQL, list, statement or Telemetry's charts, has a scrollbar in
its right border. To select text on screen while cwdi
has the mouse, hold `Shift` (`Option` in iTerm2 and Terminal.app).

## The header

The header names the region, the profile and the AWS account. cwdi reads
the account from the instance ARNs the listing already returns, so it
needs no extra call or permission; it shows `…` until the listing
answers, and nothing in a region with no instances. A narrow terminal
drops the labels, then the profile, before the account.

The line under the header shows where you are (`instances / db-1 / SQL 2
of 7`), then the instance's role, engine version, class and status. The
role is `Replica` for a read replica, or `Writer` or `Reader` for a
member of an Aurora or Multi-AZ DB cluster; a standalone instance shows
none. A narrow terminal drops the class first, then `instances /`, so
the role stays after any identifier. A member's role reads `role …`
until the listing has read it.

## The instance list

Instances of [other engines](../README.md#supported-database-engines) are hidden, and the list says how many.
Performance Insights must be turned on for an instance to show its load;
without it the list marks the instance `PI off`. Aurora Serverless v2
has no fixed vCPU count, so its chart shows `vCPU: unknown`.

## Time ranges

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

A range can reach back only as far as the instance keeps Performance
Insights data (7 days unless its retention is longer). A window reaching
further starts at that limit; a fixed range starting before it is
refused in the view, with no call made. A range can be at most 600 days:
a longer window starts 600 days back, and a longer fixed range is
refused. The data's resolution follows the range's length: the finest of
1 second, 1 minute, 5 minutes, 1 hour or 1 day that gives at most 600
points, the most Performance Insights returns in one response. So
windows up to 10 minutes are drawn per second, 15m or 30m per minute,
12h per 5 minutes and 30d per day.

## The load chart

The load chart's y-axis is in average active sessions (AAS), from 0 to at
least 1.00, or to the vCPU count when it's known. The x-axis labels times
in the zone the caption names (`local` or `UTC`): `hh:mm` within one date,
`MM/DD hh:mm` for other ranges of up to 7 days, and the date for longer
ones, with the year when the range crosses one or spans more than 6
months.

The chart draws a bar per point, stacked by wait, with a blank column
between bars, as the console does. When the points don't fit, each bar
averages an equal group of neighbouring points, so a short spike in a
long range reads lower than its peak. The chart takes about half the
screen and top SQL the rest, however many statements it lists.

When the chart's legend is too long for the terminal, waits go by their
event name (`IO:DataFileRead` is `DataFileRead`), then the lightest go,
counted as `+N`; `other` always stays.

`c` puts a cursor on the chart's newest bar, and while it shows `←→`
move it a bar; a click on the chart puts it on the nearest bar, and
moves focus to the rows so `←→` move it, as `c` does from a tab row,
and `c` or `Esc` hide it. The cursor reads one moment: the legend line becomes its time,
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

## Tabs

The panel under the chart is titled with the instance's tabs, named as
the console's: `Top SQL · Top waits · Top hosts · Top users · Top
session types · Top applications · Top databases`, the open one
highlighted. cwdi asks Performance Insights
once per instance and session which of them the instance has
(`pi:ListAvailableResourceDimensions`); without that permission it goes
by the instance's engine and says so once. SQL and waits are always
there. If AWS refuses a tab the first time it opens for an instance,
while the chart is split by wait and its own call works, cwdi says so in a line, leaves that
tab out for the session and opens SQL; any other refusal shows in the
panel, as a failed call does.

Each tab lists up to 25 rows by load, with a bar split by wait: the
hosts and users tabs add a Support ID column from 110 columns wide.
Opening a tab, or refreshing, makes one call, for the open tab only;
each tab keeps its own sort, and changing tab clears the filter. The
panel's first line says what the rows are, `top 25` when the call
returned as many rows as it asks for, and which wait they follow while
`w` shows one. When the terminal is narrow, the bar shortens the names
(`SQL · wait · host · user · sess · app · db`), then shows only the open
tab.

Two tab rows sit under the chart, as in the console: the top one with
`DB Load Analysis` and `Database Telemetry`, and the open panel's tabs
beneath it, in the panel's border. A view opens with focus on the
`Top SQL` tab, as the console's page does; `←→` move along the row with
focus, stopping at its ends, and open each tab as they reach it. `↓`
goes down a level, to the panel's first row; `↑` on that row (or with
no rows) goes back up to the tabs, and again to the top row. The row
with focus has a `›` before it and its open tab bright, and the rows
show no selection. A key that acts on rows, such as `/` or `s`,
pressed on a tab row returns focus to the rows and acts there; `Enter`
and `+`/`-`, which act on the selected row, only return focus to the
rows and show which it is, and the next press acts. Every other key,
`Esc` included, works as it does on the rows. With Performance Insights off,
DB Load Analysis has no tabs: a view opens with focus on the top row,
and `↑` goes straight to it.

Above the top row, the load chart's legend takes focus too, as the
console's legend is hovered: `↑` on the top row moves there while the
chart draws a legend, and highlights a series shown alone, the one
`w`/`W` chose or else the first. A `›` marks the legend's line. `←→`
move the highlight, stopping at the ends, even while the cursor shows.
`↓` ends the hover, showing what showed before `↑`; `Enter`, a click
on a name, or a key that acts on the rows keeps the series and moves
focus to the rows; `Esc` shows every series and returns to the top
row. The top row costs the panel a line. The
numbers stay as shortcuts that work from anywhere in the view: `1`–`7`
open a tab, `8` and `9` Telemetry's, and each puts focus on the rows.

## Telemetry

`Database Telemetry` in the top tab row (`↑` to it, then `→`, or a
click) puts Telemetry under the chart in place of the tabs, and `DB
Load Analysis` (`←`) brings the tabs back, with their filter and scope
as they were; `8` opens it on its Metrics tab and `9` on its Events
tab, and `←→` on its own tab row switch between the two; the top row
reopens the one you left. Its
Metrics tab draws the console's default metric charts, each in a box
titled in its border, for the instance's engine, in the console's order,
as many across as fit at 36 columns each: Performance Insights counters,
and CloudWatch metrics, whose titles end in `cw`. Every chart covers the
load chart's range, so the chart's cursor stands at the same time in
each. The charts fill the panel in rows, the last cut off at its border,
with a scrollbar when they don't all fit; the load chart keeps its size.
`↑↓` move the selection a row, in its column, scrolling the charts a row
at a time, and `←→` move it a chart back or on; the selected chart's row
is always whole. `c` shows the load chart's cursor, and while it shows
`←→` move it, as elsewhere; `c` or `Esc` hide it. `w` `W` still act on
the load chart, and the tabs' keys do nothing until you go back. `Esc`
hides the cursor, then goes back to the tabs; `1`–`7` go back at that
tab.

Each chart draws a dim line at its y-axis labels, under the data, as
the console's charts do.

`Enter` opens the selected chart full size, across the panel. Under
the chart and its time axis, a legend names its series side by side,
wrapping onto more lines when needed, up to a third of the panel; when
there are more than fit, it ends with how many more, such as `+5`.
Once `c` shows the cursor, the legend opens with the cursor's time and
each series carries its value there, as hovering a chart does in the
console; `←→` move the cursor as before. With Performance Insights
off, no load in the range, or a failed load call, there's no cursor:
each series carries its latest value instead, as it does while a new
slice's load is on its way.
`↑↓` (a legend line at a time, to the name above or below), the mouse
wheel or a click on a series' name in the legend choose a series: its line is drawn over the others, which dim, and its
name is bold, as hovering a legend item does in the console; a click on
the chosen name clears the choice. Once a series is chosen, `←→` move
the choice along the legend while the cursor is hidden; once `c` shows
it, they move the cursor. `↑` from the legend's first line, or with
none chosen, moves focus up to the tab row, as from the top row of charts,
and clears the choice.
The legend shows the chosen series even when not all fit.
A title too long for a chart in the grid is cut with `…`; full size, it
is shown whole. On a chart full size, `Esc` first hides the cursor,
then clears a chosen series, then goes back to the charts; the top row and `1`–`7` leave Telemetry, which opens on the charts
next time.

With `--charts blocks`, a chart with more than one series draws its
first as bars and says `1 of N` in its legend; full size, every series
gets its own row of bars under a line with its name (and, with the
cursor, its value, minimum and maximum), which `↑↓` scroll.

CloudWatch keeps 1-minute data for 15 days, 5-minute data for 63 days
and hourly data after that. For a range reaching further back, cwdi asks
for the next coarser period, and a full-size chart with CloudWatch
metrics says which, such as `CloudWatch: 5-minute points; it keeps
1-minute data for 15 days`.

### Events

The Events tab lists the RDS events in the load chart's range, oldest
first: when (in the chart's time zone), the event's categories and its
note. For an Aurora instance, its cluster's events, a failover among
them, are listed with its own. `↑↓` select an event, and `Enter` moves
the chart's cursor to the bar holding it, so the load legend and every
metric chart read that moment; the tabs' rows still cover the whole
range. An event outside the chart's range, as one can be while a
refresh is still coming, leaves the cursor where it is. The tab's title
counts the events.

A range with none says `No events in this range`. RDS keeps events for
14 days: a range wholly older than that makes no call and says `RDS
keeps events for 14 days`, and a range partly older lists what RDS kept,
with that note. The list holds at most 1,000 events; past that it says
`more than 1,000 events in this range; choose a shorter one`. Without
`rds:DescribeEvents` the tab says `needs rds:DescribeEvents`, and
without it for the cluster alone, the instance's events are listed
under `cluster events: needs rds:DescribeEvents`. With Performance
Insights off, the events still list; there's no load chart for
`Enter` to move a cursor on.

### Calls

Telemetry makes no call until you first open it on an instance. It then
asks CloudWatch for its metrics in one call (CloudWatch bills each
metric; `?` says how many it asks for on the open instance),
Performance Insights for its counters and RDS for its events (one call
for the instance and one for its cluster, each paged as RDS answers),
and asks again on
`r`, a range change or an auto refresh only while it is on screen. While
it is, the tabs aren't fetched; going back fetches the open one if a
refresh ran meanwhile.

## Slices

`b` and `B` step what the chart is split by, in the console's order:
wait, SQL, user, host, database, application, session type, as the
instance has them. The chart's title names the slice
(`Database load · by user`), its legend shows the top 10 series and
`other`, and the open tab's bars are split the same way, under a
heading that names it (`USERS`). Under the SQL slice a series is named
by its statement's first words; two that start alike are told apart by
`(2)`. A slice with no series draws its load as `other`, labelled
`no user data` or similar.

Changing the slice makes two calls, one for the chart and one for the
open tab, over the same minutes as before; it keeps the tab, the filter
and the row cursor, and shows every series again. `w` and `W` then
follow the slice's series: `following user report_ro`.

If AWS refuses a slice the first time it's chosen, while the chart's
last answer over the same range worked, cwdi says so in a line, leaves
that slice out for the session and goes back to waits; any other
refusal shows in the chart's panel, as a failed call does. Waits is
never removed.

## Scope

`Enter` on a row narrows the chart to that row's load, still split by
the slice: the user `report_ro`'s waits, say.
A line under the chart's title names the row, with its Support ID for
a host or user (two hosts can both be named `Unknown`), and the row is
marked `◆`. The tab's rows stay the whole instance's, as in the console.
`Enter` on another row moves the scope; on the scoped row, or `Esc`
once the cursor and filter are gone, clears it. Each makes one call,
for the chart. A row with no name can't be scoped: AWS refuses an empty
filter.

The scope stays over slice changes and refreshes. If a refresh no
longer lists the row, the line says it's not in the range's top 25 and
the chart still shows its load. Changing tab or range clears it.

On the SQL tab, `Enter` opens the statement's detail instead, so a
statement doesn't scope the chart.

Opening another instance keeps the tab and slice when that instance has
them, and otherwise opens SQL by waits; the scope, `w`, the filter and
the cursors start afresh. If the new instance refuses the kept slice,
the chart shows the refusal until you change slice: the last instance's
answers say nothing about this one's, so the slice isn't left out. A
kept tab it refuses is left out only once its own chart has answered.

## Top SQL

Each top-SQL row shows its load in average active sessions (AAS) over
the window, with a bar split by wait event. The bars are half a line
high, so neighbouring rows stay apart, and step in half cells; even a
light statement shows half a cell, and a dot means none. From 110
columns wide it also shows the statement's calls per second, rows per
second and average latency per call in milliseconds, from Performance
Insights' SQL statistics; the SQL detail always shows them. A statistic
the engine doesn't report shows `-`. On MySQL, MariaDB and Aurora MySQL,
rows per second counts rows examined. A load under 0.01 AAS shows
`<0.01`, as in the console.

### Digests

A SQL row is a digest: the statement with its literals replaced by `?`.
`+` expands it into up to 10 of the statements that ran, as the console
does, each with its own load bar split by the slice and its text as
Performance Insights keeps it, which may be shortened. `Enter` on one
opens its full text. `-` on the digest or any of its statements
collapses it. One digest is expanded at a time.

Expanding makes one call. While expanded, a refresh fetches the
statements again and a slice change splits them anew, one call each;
changing tab, range or instance collapses it, and so does a refresh
that no longer lists the digest. While the filter or `w` hides the
digest it stays expanded and makes no call; it fetches once when it
shows again. Under `w` the statements follow the wait too, and say so
when none has load in it, or when their own split doesn't name it. A
digest with no statements captured says so. Statements can't be scoped.

Sorting by a column marks it with `▼`, or `▲` when reversed; a statistic
the engine doesn't report sorts last either way. Below 110 columns,
where the statistics aren't drawn, the panel's first line names the
column.

The same statement can appear twice, as it does in the console: once
under the ID the database gave it, with its statistics, and once with
none. Performance Insights files samples taken before the database had
assigned the ID under an ID of its own (one starting `pi-`), and cwdi
shows what Performance Insights returns.

## The SQL detail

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

Above the detail, a digest's own load chart shows its load over the
instance chart's range, split by the same slice: one call. `c`, `←→`,
`w`/`W` and clicks work on it as on the instance's chart, without
changing that one. It takes 40% of the space under the header and
shrinks, down to a two-row plot, so that at least three lines show for
the statement and any notes under it; `↑↓` scrolls the rest. A
statement under an expanded digest shows its digest's chart, as the
console does: it scopes a statement's load to its digest. A digest
with no ID has no chart, as AWS can't scope one to it.

**Where copied text goes.** On your own machine, `y` hands the text to
the first clipboard tool found (`pbcopy`, `wl-copy`, `xclip` or `xsel`)
on its standard input, and says `copied the SQL to the clipboard`
only when that tool succeeds. Over SSH, or with no tool, it asks your
terminal to set the clipboard (OSC 52) and says so: whether the terminal or
tmux honours that is up to its settings. Terminal.app doesn't, and over
100 KB of text isn't sent; cwdi says why instead. Once copied, the text
is wherever your clipboard keeps it, including any clipboard history.
