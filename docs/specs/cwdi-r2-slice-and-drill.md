# Spec: cwdi R2, slice and drill

- Status: Agreed
- Roadmap: `docs/roadmaps/cwdi.md`, release R2
- Builds on: `docs/specs/cwdi-load-and-top-sql.md` (R1) and
  `docs/specs/cwdi-r1b-console-parity.md` (R1b)
- Amends: R1's goal 2, AC9 and cost threat, and R1b's goal 9, B14 and
  cost threat (call counts: D18 adds the dimensions call when an
  instance opens, and a call while a digest is expanded); R1b's B19 (the
  panel's `Top SQL · <wait>` title becomes the tab bar, D5, and what the
  rows follow moves to the panel's first line, D3)
- Tracking issue: #39
- ADRs: ADR 0017, ADR 0018

## 1. Problem and users

The users are R1's: engineers and DBAs who already have AWS credentials
and live in a terminal, usually in the middle of an incident on an RDS or
Aurora instance.

v0.1.0 answers "what is the database waiting on, and which SQL causes
it?". It doesn't answer the next questions in an investigation:

- **Who** is causing the load: which user, host, application or database?
- **Which session types** are busy: a parallel worker, autovacuum?
- **What exactly ran:** which literal statements sit behind a digest?
- **What one thing looks like on its own:** one user's waits, or one
  statement's load by host.

For any of these, users still open the console. After R2, everything on
the console's "Database load" chart and its "DB Load Analysis" tables can
be read in cwdi, except plans and lock analysis, which need Advanced mode
(R5).

### The console, as observed

On an RDS for PostgreSQL 18.3 instance in Database Insights standard mode
(us-east-1, 2026-12-25):

- **Sliced by** offers Database, Application, Host, Session type, SQL,
  User and Waits; Waits is the default. Plans and the blocking dimensions
  need Advanced mode.
- **DB Load Analysis** has seven tabs: Top SQL, Top waits, Top hosts, Top
  users, Top session types, Top applications, Top databases. On RDS for
  PostgreSQL all seven appear, though AWS's documentation lists session
  types and applications for Aurora PostgreSQL only.
- Every tab's first column is the row's load **split by the chart's
  slice** ("Load by users (AAS)" when sliced by User). Top hosts and Top
  users add a Support ID. Each tab has a search box and pages.
- Each row has a radio button. Selecting one **scopes** the chart to that
  row: a chip `Scope to : db.user : report_ro ×` appears above it, and the
  chart shows only that row's load, still sliced as chosen. There is one
  scope at a time. It stays when the slice changes; switching tabs or the
  × clears it. The open tab's rows are not filtered by it.
- On Top SQL, `+` expands a digest into child rows, one per literal
  statement, each with its own load bar. Child rows have no radio button.

### The API, as tested

Against the same instance with the AWS CLI:

- `DescribeDimensionKeys` serves every tab's group (`db.sql_tokenized`,
  `db.wait_event`, `db.host`, `db.user`, `db.session_type`,
  `db.application`, `db`), partitioned by any slice.
- `Filter` works across groups in both `GetResourceMetrics` and
  `DescribeDimensionKeys` (a digest sliced by user; a user sliced by wait).
- A digest's statements are `db.sql` keys filtered by
  `db.sql.tokenized_id` (or `db.sql_tokenized.id`).
- One `GetResourceMetrics` call can carry every slice (8 queries, 45
  series), though R2 fetches only the slice shown.
- Session types come back as AWS spells them (`parallelworker`); the
  console shows `parallel worker`.

## 2. Goals and non-goals

### Goals
1. **Slice the load chart** by any dimension the console offers for the
   instance: Waits, SQL, User, Host, Database, Application, Session type.
   Each series is drawn and labelled as wait series are today: the top 10
   plus "other".
2. **Seven top tables:** SQL, waits, hosts, users, session types,
   applications, databases. Each row's load is split by the chart's
   current slice. Columns match the console's.
3. **Scope the chart to any row** of any tab (*amended 2026-12-30:* of
   any tab but SQL, whose rows open the statement): one at a time, kept across
   slice changes, cleared by switching tabs, `enter` (`space` until
   0.2.0, D9 amended) or `esc`.
4. **Expand a SQL digest** into its literal statements, each with its own
   load; `enter` on one opens that exact statement's detail.
5. **Only what the engine supports:** slices and tabs are offered only
   where the engine has the dimension, and hidden otherwise.
6. **The same cost bounds as v0.1.0:** a refresh makes R1b B14's calls,
   plus one only while a digest is expanded; opening an instance adds one
   call to learn its dimensions until AWS has answered it for that
   instance or denied it once in the session; besides B14's exceptions
   (FB2's retry, the vCPU and cluster lookups), a slice change makes at
   most 3 calls, a tab change at most 2, a scope change 1, expanding a
   digest 1 (D21).
7. **No breaking change:** every v0.1.0 key, flag, exit code and IAM
   permission works as before; the one new permission is optional, so R2 ships as a non-breaking 0.x release
   (`COMPATIBILITY.md`).

### Non-goals
- Plans, blocking object/session/SQL and lock analysis: Advanced mode,
  roadmap R5.
- More than one scope at a time: the console doesn't allow it either.
- Pages: cwdi scrolls.
- The column-settings gear (roadmap "Not planned") and the line view of
  the chart (roadmap "Decided later").
- Start-up flags for the slice or tab (`--slice`, `--tab`): the console
  has no such link. Adding them later is non-breaking.

## 3. Behaviour and acceptance criteria

### Slicing
- [x] **D1** `b` cycles the chart's slice forward through the instance's
  available slices in the console's order (Waits, SQL, User, Host,
  Database, Application, Session type); `B` cycles backward. The chart's
  title names it: `Database load · by user`.
- [x] **D2** A slice shows its top 10 series by load plus `other` (the
  total minus those series), labelled with the dimension's name (user,
  host, database, application, session type, wait). SQL series use the
  digest's first words, shortened as legend names are today.
- [x] **D3** `w`/`W` isolate one series of the current slice on its own
  scale, as B19 does for waits; the open tab follows it from rows already
  fetched, with no call. The panel's first line says what the rows
  follow (`following user report_ro`), where B19's panel title did.
  Sliced by Waits, they behave as in v0.1.0. A slice change shows all
  series again (D21). *(Amended 2026-12-30, after trying it, as the
  console's legend does:)* a click on a series' name in the load chart's
  legend, or in the cursor's readout there, shows it alone as `w` would,
  and a click on it again shows all; a click on `+N`, the readout's time
  or total, or between names does nothing.
- [x] **D4** Changing the slice makes one `GetResourceMetrics` call for
  the chart, one `DescribeDimensionKeys` call to re-split the open tab's
  rows by the new slice and, while a digest is expanded, one to re-split
  its statements (D14). If the slice changes again first, they are
  cancelled and their results dropped.

### Tabs
- [x] **D5** The panel under the chart is titled with a tab bar, `SQL ·
  waits · hosts · users · session types · applications · databases`,
  showing the instance's available tabs, the open one highlighted. `tab`
  and `shift+tab` cycle. `1`–`7` are fixed: `1` SQL, `2` waits, `3`
  hosts, `4` users, `5` session types, `6` applications, `7` databases;
  the number of a hidden tab does nothing, and `?` lists the numbers.
- [x] **D6** Every tab lists up to 25 rows by load, each with a bar split
  by the current slice and its load in AAS (`<0.01` when small). Columns:

  | Tab | Columns |
  |---|---|
  | SQL | statement, Calls/s, Rows/s, latency (as v0.1.0) |
  | waits | wait |
  | hosts | host, Support ID |
  | users | user, Support ID |
  | session types | session type |
  | applications | application |
  | databases | database |

- [x] **D7** `s`/`S` sort the open tab (the SQL tab by its v0.1.0
  columns; the others by load, then name), `/` filters it by name, and
  `g`/`G` move to the first and last row, as on Top SQL today. A tab
  switch clears the filter text.
- [x] **D8** Opening a tab makes one `DescribeDimensionKeys` call; a
  refresh makes one, for the open tab only.

### Scope
- [x] **D9** `space` on a row scopes the chart to it: a line under the
  chart's title reads `scope: user report_ro`, and the chart shows only
  that row's load, still sliced by the current slice. `space` on the
  scoped row, or `esc`, clears it; `space` on another row of the same tab
  moves it there. *(Amended 2026-12-30, after trying it, as a row has
  one action, as in the console:)* `enter` scopes, and `space` does
  nothing. On the tabs other than SQL, `enter` scopes as `space` did.
  On the SQL tab `enter` opens the statement's detail as before, so its
  rows no longer scope the chart; a statement's own load chart is to
  come on its detail screen, as the console shows it there (it shows
  the digest's: see the 2027-01-01 amendment below).
  *(Amended 2026-12-31:)* A digest's detail draws its own load chart
  above it: one call scoped to the digest, by the instance's slice and
  over the instance chart's range, with `c`, `←→`, `w`/`W` and clicks
  acting on it alone. It takes 40% of the space under the header, and
  shrinks to a two-row plot so three lines always show for the
  statement and any notes under it (AWS shortened it, a copy failed),
  the rest of the statement scrolling; `esc`
  hides its cursor first, then goes back to the instance as it was
  left, with no call. A statement under an expanded digest, or a
  digest with no ID, has no chart. *(Amended 2027-01-01, after checking
  the console:)* selecting a statement under an expanded digest scopes
  the console's chart to its `db.sql_tokenized`, the digest, and the
  console has no chart of one statement. So a statement's detail draws
  its digest's chart, as the digest's detail does: the same one call,
  keys and size. A digest with no ID still has none.
- [x] **D10** The scope survives slice changes and refreshes. A tab
  change, a range change or opening another instance clears it.
- [x] **D11** While scoped, the chart's calls carry the scope as their
  filter. The open tab is not filtered: its rows stay the whole
  instance's, as in the console.
- [x] **D12** If a refresh no longer returns the scoped row, the chart
  shows zero load for it and the scope line stays; it is never dropped
  silently. `space` does nothing on a digest's child statement: child
  rows can't be scoped, as in the console. *(Amended 2026-12-30, D9:)*
  no SQL row scopes; `enter` on one opens its detail.

### Digests
- [x] **D13** On the SQL tab, `+` expands the highlighted digest into up
  to 10 child statements and `-` collapses it (on a child row, `-`
  collapses its parent and highlights it). One digest is expanded at a
  time: expanding another collapses the first. Each child shows its load
  bar, split by the slice, and its literal statement on one line.
- [x] **D14** Expanding makes one `DescribeDimensionKeys` call (`db.sql`
  filtered by the digest, partitioned by the slice). The statements are
  kept only until the next refresh, slice or range change: while the
  digest is expanded, a refresh refetches them (one call) and a slice
  change re-splits them (one call, D4); collapsed, a digest's statements
  are dropped, so expanding it again always fetches current ones.
- [x] **D15** `enter` on a child opens that statement's detail (today's
  view, for that statement rather than the digest's top example), under
  its digest's chart (D9, amended 2027-01-01).

### Engines
- [x] **D16** The slices and tabs offered are those of the seven whose
  dimension groups `pi:ListAvailableResourceDimensions` returns for the
  instance (other groups it returns, such as `db.sql`, are not tabs),
  asked once when its view first opens and cached for the session (ADR
  0017). If that call is denied, cwdi uses a per-engine table for every
  instance for the rest of the session, makes no further dimensions call,
  and says once that it is going by the engine; if it fails
  otherwise, it uses the table for this open and asks again on the next.
  A dimension AWS doesn't list (or the table doesn't, on the fallback) is
  hidden; one that is listed but has no load in the range says so (F1).
  Waits and SQL, v0.1.0's chart and table, are always offered.
- [x] **D17** If AWS rejects a slice or tab for an instance
  (`InvalidArgumentException`), it's removed for that instance for the
  session with a one-line message: a rejected chart call removes the
  slice when it is that slice's first answer since it was chosen and
  the chart's last answer, over the same range, had no error; a
  rejected top-table call removes the tab when it is that tab's first
  answer since it opened, the chart is sliced by Waits (under another
  slice the refusal may be the slice's) and the chart's call over the
  same range has answered without error. AWS refuses other arguments
  with the same code, such as a range past retention: any other
  rejection shows in its panel as a failed call does (F4). On the SQL
  tab FB2's retry without statistics comes first; only a rejection of
  that retry removes the tab. What follows is D21's: a removed slice
  sends the chart back to Waits, a removed tab opens the
  lowest-numbered remaining tab. The Waits slice, and the SQL and
  waits tabs, are never removed: a rejection of them is shown in its
  panel as v0.1.0 shows any failed call (F3, F4).

### Cost and compatibility
- [x] **D18** *(Amended by [R3](cwdi-r3-telemetry.md) T26 and T27.)* A refresh makes R1b B14's calls (one `GetResourceMetrics`
  for the chart, one `DescribeDimensionKeys` for the open tab, at most one
  vCPU lookup, and B14's exceptions: FB2's single retry and the
  `DescribeDBClusters` lookups), plus one `DescribeDimensionKeys` while a
  digest is expanded (D14). Opening an instance adds one
  `ListAvailableResourceDimensions` until AWS has answered it for that
  instance, or denied it once in the session (D16). Every other event makes the
  calls D21's table gives. Tests count them. This amends R1's AC9 and
  R1b's B14.
- [x] **D19** With the defaults (slice Waits, tab SQL, no scope, nothing
  expanded) the refresh calls are v0.1.0's, so an existing user's cost
  doesn't change beyond the dimensions call when an instance opens
  (D16).
- [x] **D20** Every v0.1.0 key, flag, exit code and IAM permission behaves
  as before; the only IAM addition is the optional
  `pi:ListAvailableResourceDimensions`, which goes in the README's policy
  (described below it as optional, as `rds:DescribeDBClusters` is) so
  the policy test covers it. The README, the user guide and the `?` box
  list the new keys, and a test checks the key bar against the bindings.

### What each event does
- [x] **D21** *(Amended by [R3](cwdi-r3-telemetry.md) T27.)* Every event changes the view's state and makes calls as
  this table says, and tests cover each cell. "Kept" means unchanged;
  `GRM` is `GetResourceMetrics`, `DDK` is `DescribeDimensionKeys`.

  | Event | Slice | Tab | Scope | Expanded digest | `w` isolation | Filter | Row cursor | Chart cursor | Calls |
  |---|---|---|---|---|---|---|---|---|---|
  | Refresh (`r`, auto) | kept | kept | kept (D12) | kept, statements refetched | kept if the series is still there, else all (B19) | kept | on its row if still listed | kept | B14's, plus 1 DDK if a digest is expanded |
  | Slice change (`b`/`B`, D17 removal) | new | kept | kept | kept, statements re-split | cleared | kept | kept | kept | 1 GRM, 1 DDK, plus 1 DDK if a digest is expanded |
  | Tab change (`tab`, `1`–`7`, D17 removal) | kept | new | cleared | collapsed | kept | cleared | first row | kept | 1 DDK, plus 1 GRM if a scope was cleared |
  | Scope set, moved or cleared (`enter`, `esc`; `space` until 0.2.0) | kept | kept | new | kept | kept if the series is still there, else all | kept | kept | kept | 1 GRM |
  | Expand (`+` on a collapsed digest) | kept | kept | kept | the highlighted digest (another collapses) | kept | kept | on the digest | kept | 1 DDK |
  | `+` on an expanded digest | kept | kept | kept | kept | kept | kept | kept | kept | none |
  | Collapse (`-`) | kept | kept | kept | none | kept | kept | on the digest | kept | none |
  | `w`/`W` | kept | kept | kept | kept | new | kept | on its row if still listed | kept | none |
  | Range change (`t`, the picker) | kept | kept | cleared | collapsed | cleared | kept | first row | hidden | B14's for the new range |
  | Another instance opened | kept if it has it, else Waits | kept if it has it, else SQL | cleared | collapsed | cleared | cleared | first row | hidden | the dimensions call first, unless already answered for it or denied in the session (D16); then B14's |
  | A call fails (throttled, network) | kept | kept | kept | kept | kept | kept | kept | kept | none until the next refresh or event; the panel is marked stale (F4) |

  While the `/` filter takes text or the range picker is open, every key
  goes to it, so none of these events can start from a typed character.

## 4. Interfaces

**CLI:** no new flags.

**Keys** (instance view; ADR 0018):

| Key | Action | Enabled when |
|---|---|---|
| `b` / `B` | next / previous slice | Performance Insights on (a failed slice must not trap the chart) |
| `tab` / `shift+tab`, `1`–`7` | next / previous tab, jump to a tab | not in a filter or the picker |
| `enter` (`space` until 0.2.0) | scope to the highlighted row, or clear (D9, amended) | a named row on a tab other than SQL is highlighted |
| `+` / `-` | expand / collapse a digest | SQL tab; a digest (`+`), or an expanded digest or its child (`-`), highlighted |
| `w` / `W` | one series of the current slice | as B19 |
| `esc` | hides the chart cursor, then clears the filter, then the scope, then goes back *(amended 2027-01-01, ADR 0018: shows every series again after the cursor, before the filter)* | as now (B18), plus the scope step before going back |

While the `/` filter takes text or the range picker is open, every key
goes to it, as in v0.1.0 (D21).

The key bar adds `b/B slice`, `tab tabs`, `space scope` and `+/- expand`,
ahead of the time keys; `1`–`7` appear only in `?`. Narrowing drops
`space` and `+` before `b`. *(Amended 2026-12-30, D9:)* `enter scope`
or `enter unscope` takes `space scope`'s place and drop order, on the
tabs other than SQL.

**Screen:** the chart's title is `Database load · by <slice>`, with the
scope line under it when scoped. The panel under the chart is titled with
the tab bar. The breadcrumb names the tab and row (`instances / db-1 /
users 2 of 5`). *(Amended 2026-12-30: no longer: R3's tab rows name the
open tab and the table marks its row, and on Telemetry the place named
a table not on screen. The SQL detail keeps its own `SQL 2 of 5`.)*

**`internal/aws`:** `Load` takes the slice (a dimension group) and an
optional scope (one dimension = value) and returns that slice's series.
`TopSQL` becomes `Top`, given a tab and the slice its rows are split by,
for any tab; it takes no scope, since the tab is never filtered by one
(D11). The SQL tab keeps its statistics and FB2's retry. A new
`Statements(digest)` serves D13: one `DescribeDimensionKeys` call for
`db.sql` asking for `db.sql.id` and `db.sql.statement` (the text AWS
returns there, which it may shorten, drawn on one line). `enter` on a
child still fetches the full text with `GetDimensionKeyDetails`, as
today. `ExampleSQL` keeps its id-only request, so opening a digest's
detail carries no statement text in that call, as now. A new
`Dimensions()` calls `pi:ListAvailableResourceDimensions`, the one new
operation on the allow-list (ADR 0017).

**Public surface (`COMPATIBILITY.md`):** the new keys, once released.
Archive layout and exit codes are unchanged; the IAM policy gains one
optional permission, `pi:ListAvailableResourceDimensions` (ADR 0017).

## 5. Failure modes and edge cases
- **F1 No data for a dimension:** the tab says "no load in this range";
  the slice draws only `other`, labelled "no <dimension> data".
- **F2 A slice or tab the engine rejects:** D17.
- **F3 A denied permission:** the panel names the missing permission, as
  today; the rest of the view works.
- **F4 Throttling or a network error:** the last data stays, marked stale
  (R1b); `r` retries.
- **F5 Fast switching** (holding `tab` or `b`): one fetch per panel; an
  earlier one is cancelled and its result dropped. Calls never queue.
- **F6 The scoped row is gone after a refresh:** D12.
- **F7 Duplicate names** (two hosts named "Unknown"): rows are kept apart
  by ID, and a scope filters by ID where the dimension has one, never by a
  name two rows share.
- **F8 Names from AWS are untrusted:** sanitised before drawing (AC23) and
  cut to the column's width.
- **F9 More than 25 rows:** the top 25, with `top 25` on the panel's first
  line (D3).
- **F10 A digest with no captured statements:** the digest stays
  expanded and shows "no statements captured for this digest"; like any
  expanded digest it costs nothing more until the next refresh (D21).
- **F11 A narrow terminal:** the tab bar shortens names (`SQL · wait ·
  host · user · sess · app · db`), then shows only the open tab between
  `‹ ›`. Support ID is the first column dropped. Below 80×24 the
  too-small screen applies.
- **F12 A range change** clears the scope, collapses the digest, drops
  its statements and fetches the current slice and tab for the new range
  (D21).

## 6. Threat model

R2 adds no entry point; its new inputs are more AWS data and more calls.

- **Assets:** the AWS account and its bill; the read-only guarantee; SQL
  text, and now user names, host addresses and application names; the
  user's terminal.
- **Entry points and trust boundaries:** AWS responses carry new
  untrusted values (dimension names, literal statements) into cwdi. The
  user's keys are trusted.

| Threat | Mitigation | Criterion |
|---|---|---|
| Tampering / elevation: a new call mutates AWS | The one new operation, `ListAvailableResourceDimensions`, is a read; the allow-list refuses anything else before signing (ADR 0009) | D16, D20, AC19 |
| Denial of service against the bill or quota: cycling `tab`/`b`, many expansions | One fetch per panel, cancelled on change; every event makes exactly the calls D21 lists (a refresh: B14's plus one while a digest is expanded; any other event at most 3 besides B14's exceptions); one digest expanded at a time; the dimensions call stops after a denial | D13, D14, D16, D18, D19, D21, F5 |
| Information disclosure: literal statements with values | As today's statement detail: memory only, never on disk or in logs, leaves the process only with `y`; one line in the list | AC13, AC14, D13 |
| Information disclosure: host addresses and user names on screen | Shown only to someone these credentials already let read them, as the console does; never logged | Accepted risk |
| Terminal injection through names or statements | Every AWS string sanitised before drawing; fuzz tests cover the new columns | AC23, F8 |
| Spoofing: two rows with the same name | Scope by ID | F7 |

## 7. Open questions
1. **The fallback table's contents.** The documentation disagrees with
   RDS for PostgreSQL's real responses. D16's fallback table needs real
   `ListAvailableResourceDimensions` responses from MySQL, MariaDB,
   Oracle, SQL Server and both Aurora engines; collected with #37's
   captures.
2. **How many statements the console lists under a digest.** D13 assumes
   10; checked with a load that varies its literals.
3. **Display names.** Session types come back as `parallelworker`; the
   console shows `parallel worker`. cwdi shows AWS's value unless a fixed
   mapping is documented.
4. **The scope line for SQL.** The console shows `db.sql_tokenized:
   SELECT customer…`; cwdi shows `scope: SQL SELECT customer…`, shortened
   to fit.

## Milestones

Each is one PR that says "Part of #39". Each updates the README, the
user guide and the `?` box for its keys (D20), and keeps the call-count
tests passing (D18, D19).

| | Milestone | Criteria | Depends on |
|---|---|---|---|
| M1 | **The AWS layer.** `Dimensions()` (the allow-listed read, with an entry in ADR 0009's Amendments; the optional IAM permission; the engine fallback); `Load` with a slice and a scope; `Top` for any tab; `Statements(digest)`; fixtures from real responses | D16 and D17 at the AWS layer; D18 at the AWS layer; ADR 0017 | none |
| M2 | **Tabs.** The tab bar from the instance's dimensions, the seven tables and their columns, `tab` and `1`–`7`, sort and filter per tab, the panel's first line, narrow widths, a rejected tab | D5–D8, D16 and D17 (tabs), D19, D21 (the tab, filter and row-cursor columns; the failed-call row), F1, F3, F4, F5, F8, F9, F11 | M1 |
| M3 | **Slicing.** `b`/`B` over the instance's slices, the series and legend, `w`/`W` on any slice, tab rows split by the slice, a rejected slice | D1–D4, D16 and D17 (slices), D21 (the slice, `w` and chart-cursor columns), F1, F5 | M1 |
| M4 | **Scope.** `space`, the scope line, filtered chart calls, `esc`'s order, a scoped row that disappears, a range change, another instance opened | D9–D12, D18 (scope change), D21 (the scope column; the range-change and another-instance rows), F6, F7, F12 (scope) | M2, M3 |
| M5 | **Digests.** `+`/`-`, child statements split by the slice, `enter` on a child, refetch and re-split, a range change | D4 (statements), D13–D15, D21 (the expanded-digest column, in every row), F8 (statements), F10, F12 (digests) | M2, M3 |

M2 and M3 can run in parallel once M1 merges; M4 and M5 can run in
parallel once both have. Until #37 captures the other engines, the
fallback table holds only what is known: RDS and Aurora PostgreSQL get
all seven (seen on RDS for PostgreSQL; the documentation lists
application and session type for Aurora PostgreSQL); MySQL, MariaDB and
Aurora MySQL get waits, SQL, user, host and database (the documentation
names those engines for each); Oracle and SQL Server get waits, SQL,
user and host (documented for all engines; the `db` group's list leaves
them out).
