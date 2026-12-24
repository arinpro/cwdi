# Spec: cwdi R2, slice and drill

- Status: Agreed
- Roadmap: `docs/roadmaps/cwdi.md`, release R2
- Builds on: `docs/specs/cwdi-load-and-top-sql.md` (R1) and
  `docs/specs/cwdi-r1b-console-parity.md` (R1b); nothing in them is
  superseded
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
3. **Scope the chart to any row** of any tab: one at a time, kept across
   slice changes, cleared by switching tabs, `space` or `esc`.
4. **Expand a SQL digest** into its literal statements, each with its own
   load; `enter` on one opens that exact statement's detail.
5. **Only what the engine supports:** slices and tabs are offered only
   where the engine has the dimension, and hidden otherwise.
6. **The same cost bounds as v0.1.0:** opening or refreshing an instance
   makes at most 3 calls (the chart's slice, the open tab, at most one
   vCPU lookup), plus one to learn its dimensions on its first open in a
   session; a change of slice, tab or scope makes at most 2; a digest
   expansion makes 1, cached.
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
- [ ] **D1** `b` cycles the chart's slice forward through the instance's
  available slices in the console's order (Waits, SQL, User, Host,
  Database, Application, Session type); `B` cycles backward. The chart's
  title names it: `Database load · by user`.
- [ ] **D2** A slice shows its top 10 series by load plus `other` (the
  total minus those series), labelled with the dimension's name (user,
  host, database, application, session type, wait). SQL series use the
  digest's first words, shortened as legend names are today.
- [ ] **D3** `w`/`W` isolate one series of the current slice on its own
  scale, as B19 does for waits; the open tab follows it from rows already
  fetched, with no call. Sliced by Waits, they behave as in v0.1.0.
- [ ] **D4** Changing the slice makes one `GetResourceMetrics` call for
  the chart and one `DescribeDimensionKeys` call to re-split the open
  tab's rows by the new slice. If the slice changes again first, both are
  cancelled and their results dropped.

### Tabs
- [ ] **D5** The panel under the chart is titled with a tab bar, `SQL ·
  waits · hosts · users · session types · applications · databases`,
  showing the instance's available tabs, the open one highlighted. `tab`
  and `shift+tab` cycle; `1`–`7` jump to one.
- [ ] **D6** Every tab lists up to 25 rows by load, each with a bar split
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

- [ ] **D7** `s`/`S` sort the open tab, `/` filters it by name, `g`/`G`
  and `pgup`/`pgdn` move, as on Top SQL today. A tab switch clears the
  filter text.
- [ ] **D8** Opening a tab makes one `DescribeDimensionKeys` call; a
  refresh makes one, for the open tab only.

### Scope
- [ ] **D9** `space` on a row scopes the chart to it: a line under the
  chart's title reads `scope: user report_ro`, and the chart shows only
  that row's load, still sliced by the current slice. `space` on the
  scoped row, or `esc`, clears it; `space` on another row of the same tab
  moves it there.
- [ ] **D10** The scope survives slice changes and refreshes. A tab
  change, a range change or opening another instance clears it.
- [ ] **D11** While scoped, the chart's calls carry the scope as their
  filter. The open tab is not filtered: its rows stay the whole
  instance's, as in the console.
- [ ] **D12** If a refresh no longer returns the scoped row, the chart
  shows zero load for it and the scope line stays; it is never dropped
  silently.

### Digests
- [ ] **D13** On the SQL tab, `+` expands the highlighted digest into up
  to 10 child statements and `-` collapses it. Each child shows its load
  bar, split by the slice, and its literal statement on one line.
- [ ] **D14** Expanding makes one `DescribeDimensionKeys` call (`db.sql`
  filtered by the digest), cached per digest and range, and refetched on
  refresh only while expanded.
- [ ] **D15** `enter` on a child opens that statement's detail (today's
  view, for that statement rather than the digest's top example). `space`
  does nothing on a child row, as in the console.

### Engines
- [ ] **D16** The slices and tabs offered are the dimension groups
  `pi:ListAvailableResourceDimensions` returns for the instance, asked
  once when its view first opens and cached for the session (ADR 0017).
  If that call is denied or fails, cwdi uses a per-engine table built
  from real responses and says once that it is going by the engine. A
  dimension the instance lacks is hidden, never shown empty.
- [ ] **D17** If AWS rejects a slice or tab for an instance
  (`InvalidArgumentException`), it's removed for that instance for the
  session with a one-line message, as FB2's statistics fallback does.

### Cost and compatibility
- [ ] **D18** Opening or refreshing an instance view makes at most 3 AWS
  calls: one `GetResourceMetrics`, one `DescribeDimensionKeys`, at most
  one vCPU lookup; plus one `ListAvailableResourceDimensions` on the
  instance's first open in a session (ADR 0017). A slice, tab or scope change makes at most 2 calls; an
  expansion makes 1. Tests count them.
- [ ] **D19** With the defaults (slice Waits, tab SQL, no scope, nothing
  expanded) the refresh calls are v0.1.0's, so an existing user's cost
  doesn't change beyond the one call per instance per session (D16).
- [ ] **D20** Every v0.1.0 key, flag, exit code and IAM permission behaves
  as before; the only IAM addition is the optional
  `pi:ListAvailableResourceDimensions`. The README, the user guide, `COMPATIBILITY.md` and the `?`
  box list the new keys, and a test checks the key bar against the
  bindings.

## 4. Interfaces

**CLI:** no new flags.

**Keys** (instance view; ADR 0018):

| Key | Action | Enabled when |
|---|---|---|
| `b` / `B` | next / previous slice | Performance Insights on, load drawn |
| `tab` / `shift+tab`, `1`–`7` | next / previous tab, jump to a tab | not in a filter or the picker |
| `space` | scope to the highlighted row, or clear | a row (not a child statement) is highlighted |
| `+` / `-` | expand / collapse a digest | SQL tab, a digest highlighted |
| `w` / `W` | one series of the current slice | as B19 |
| `esc` | clears the filter, then the scope, then goes back | as now, plus the scope step |

The key bar adds `b slice`, `tab tabs`, `space scope` and `+ expand`,
ahead of the time keys; `1`–`7` appear only in `?`. Narrowing drops
`space` and `+` before `b`.

**Screen:** the chart's title is `Database load · by <slice>`, with the
scope line under it when scoped. The panel under the chart is titled with
the tab bar. The breadcrumb names the tab and row (`instances / db-1 /
users 2 of 5`).

**`internal/aws`:** `Load` takes the slice (a dimension group) and an
optional scope (one dimension = value) and returns that slice's series.
`TopSQL` becomes `Top(group, partitionBy, scope)` for any tab; the SQL
tab keeps its statistics and FB2's retry. A new `Statements(digest)`
serves D13; `ExampleSQL` becomes its top-1 case. A new `Dimensions()`
calls `pi:ListAvailableResourceDimensions`, the one new operation on the
allow-list (ADR 0017).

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
- **F9 More than 25 rows:** the top 25, with `top 25` in the tab's title.
- **F10 A digest with no captured statements:** `+` shows "no statements
  captured for this digest" and makes no further call until the next
  refresh.
- **F11 A narrow terminal:** the tab bar shortens names (`SQL · wait ·
  host · user · sess · app · db`), then shows only the open tab between
  `‹ ›`. Support ID is the first column dropped. Below 80×24 the
  too-small screen applies.
- **F12 A range change** clears the scope, collapses digests, drops the
  statements cache and fetches the current slice and tab for the new
  range.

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
| Denial of service against the bill or quota: cycling `tab`/`b`, many expansions | One fetch per panel, cancelled on change; a change costs at most 2 calls; expansions are cached; refresh cost unchanged | D18, D19, F5 |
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
user guide, the `?` box and `COMPATIBILITY.md` for its keys (D20), and
keeps the call-count tests (D18, D19) passing.

| | Milestone | Criteria | Depends on |
|---|---|---|---|
| M1 | **The AWS layer.** `Dimensions()` (the allow-listed read, the optional IAM permission, the engine fallback); `Load` with a slice and a scope; `Top` for any tab; `Statements(digest)`; fixtures from real responses | D16, D17, D18 at the AWS layer; ADR 0017 | none |
| M2 | **Tabs.** The tab bar, the seven tables and their columns, `tab` and `1`–`7`, sort and filter per tab, narrow widths | D5–D8, F9, F11 | M1 |
| M3 | **Slicing.** `b`/`B`, the slice's series and legend, `w`/`W` on any slice, tab rows split by the slice | D1–D4 | M1 |
| M4 | **Scope.** `space`, the scope line, filtered chart calls, `esc`'s order, a scoped row that disappears | D9–D12, F6, F7 | M2, M3 |
| M5 | **Digests.** `+`/`-`, child statements, `enter` on a child, the cache | D13–D15, F10 | M1 |

M2, M3 and M5 can run in parallel once M1 merges. Until #37 captures the
other engines, the fallback table gives engines other than PostgreSQL
the dimensions the documentation lists for every engine: waits, SQL,
user, host and database.
