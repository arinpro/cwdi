# Spec: cwdi R1, load and top SQL

- Status: Agreed
- Roadmap: `docs/roadmaps/cwdi.md`, release R1
- ADRs: ADR 0007, ADR 0008, ADR 0009, ADR 0010, ADR 0011, ADR 0012

## 1. Problem and users

**Problem.** Engineers and DBAs on call for RDS or Aurora want to know why
the database is slow right now. Today that means leaving the shell for the
CloudWatch Database Insights console in a browser. The console is slow to
navigate, lives in a different place from the work, and often needs a
separate console login when the shell already has working credentials.

**Users.** Engineers and DBAs whose AWS credentials come from the SDK default
chain (env vars, shared config, SSO, `--profile`). They work in a terminal on
macOS or Linux and investigate one database at a time, usually during an
incident or a performance review.

**What R1 gives them.**
1. Pick an RDS or Aurora instance in one region: Aurora and RDS PostgreSQL
   and MySQL, MariaDB, Oracle or SQL Server.
2. See its database load over a preset window, stacked by wait event,
   against its vCPU count.
3. See which SQL statements drive that load, read any statement's full text,
   and copy it to the clipboard.

All of this happens without leaving the terminal, without mutating anything
in AWS, with a small and predictable number of API calls, and without SQL
text ever being written to disk, logs or a cache.

## 2. Goals and non-goals

### Goals
1. **Read-only by construction.** Every AWS call cwdi makes on resources
   is a read on ADR 0009's explicit allow-list. Anything else is rejected
   before it reaches the network, and tests check this. The SDK's
   credential providers (STS for assume-role, SSO) obtain credentials and
   are outside this rule.
2. **Few, predictable API calls.** *(Amended by
   [R2](cwdi-r2-slice-and-drill.md) D18 and D21: opening an instance adds
   one dimensions call, and a refresh one more call while a digest is
   expanded. Amended by [R1b](cwdi-r1b-console-parity.md) B14: a view can add FB2's single
   statistics retry, once per instance per session; a listing with any
   cluster member adds one paged `DescribeDBClusters` sequence, and one
   with none adds no call; opening a cluster member by `--instance` adds
   one filtered `DescribeDBClusters` call; an absolute range makes no
   calls on refresh ticks. B20: `a` turns auto refresh on without
   `--refresh`.)*
   - Opening or refreshing an instance view makes at most 3 AWS calls: 2
     Performance Insights calls, plus at most 1 for the vCPU count.
   - Listing makes one `DescribeDBInstances` call per 100 instances;
     opening an instance not yet listed (`--instance`) adds one filtered
     call.
   - Full SQL text costs one call per statement, only when you open or
     copy it, retried only while Performance Insights reports `PROCESSING`;
     it's held in memory for the session.
   - With no `--refresh`, a view left open makes zero calls.
3. **Responsive while fetching.**
   - The first frame draws in under 200 ms, before any AWS call returns.
   - Keys are handled in under 50 ms while calls are in flight.
   - Every fetch shows a spinner, and `Esc` or switching views cancels it.
4. **Works with existing AWS setups.** cwdi uses the SDK default chain plus
   `--profile` and `--region`, and adds no credential handling of its own.
5. **Engines.**
   - Aurora and RDS PostgreSQL and MySQL, MariaDB, Oracle and SQL Server,
     each tested with fixtures of its dimension names.
   - Binaries for macOS and Linux on amd64 and arm64.
6. **SQL text stays in memory.** cwdi never writes it to disk, logs or a
   cache. The only way out is a copy you ask for.

### Non-goals
- **Changing AWS state:** enabling Performance Insights or Enhanced
  Monitoring, creating performance analysis reports, tagging, or changing
  any setting.
- **Storing or exporting data:** no local history, CSV or JSON export, or
  offline mode.
- **Alerting, background monitoring or a daemon:** cwdi runs only while you
  are looking at it.
- **A web or GUI front end.**
- **DocumentDB**, and engines Performance Insights doesn't support.

Later releases, per the roadmap and not in R1: slicing by user, host,
database or application; drilling down; `--from/--to`; CloudWatch metrics;
the fleet view; Windows.

## 3. Behaviour and acceptance criteria

### Startup and listing
- [x] **AC1** `cwdi` starts with the SDK default chain. `--profile` and
  `--region` override it. With no region resolved, it exits with code 2 and
  the message `no AWS region: set --region or AWS_REGION`.
- [x] **AC2** The first screen is the instance list for the region. Columns:
  identifier, engine, class, status, Performance Insights (on or off),
  Database Insights mode (standard or advanced), and cluster for Aurora. It
  is sorted by identifier, and `/` filters it by substring. While the
  filter input has focus, every printable key, including `q`, `r`, `?`,
  `j` and `k`, goes into the filter; only `Esc`, `Enter` and `Ctrl-C` act
  as keys. In the filter, `Esc` clears and leaves it, and calls in flight
  go on; `Enter` keeps the filter and leaves it. A test types `mysql-qa-replica` into the filter and checks
  cwdi neither quits nor refetches.
- [x] **AC3** The list includes the supported engines (Aurora and RDS
  PostgreSQL and MySQL, MariaDB, Oracle, SQL Server). Other engines returned
  by `DescribeDBInstances`, such as DocumentDB and Neptune, are left out,
  and a footer says how many.
- [x] **AC4** Listing pages `DescribeDBInstances` with 100 instances per
  call. A fixture of 250 instances makes exactly 3 calls.

### Instance view: load
- [x] **AC5** `Enter` on an instance opens its view: a load chart on top and
  top SQL below.
- [x] **AC6** The load chart shows average active sessions (`db.load.avg`),
  stacked by the top 10 `db.wait_event` values plus "other", for the
  selected window.
- [x] **AC7** *(The presets, default and periods are superseded by [R1b](cwdi-r1b-console-parity.md) B1, B2 and B5; resampling to the terminal width still holds.)* Window presets are 5m, 15m, 1h, 3h, 6h, 24h and 7d; the
  default is 1h. `t` and `T` cycle through them. Each preset maps to a
  fixed Performance Insights period: 5m and 15m use 1s, 1h and 3h use 60s,
  6h and 24h use 300s, 7d uses 3600s. The chart resamples to the terminal
  width.
- [x] **AC8** *(Amended by [R3](cwdi-r3-telemetry.md) T26: the counter is
  requested whether or not Enhanced Monitoring is on.)* When the vCPU count is known, it's drawn as a horizontal line.
  When unknown (for example Aurora Serverless v2, or the source isn't
  available), the chart shows `vCPU: unknown` and no line. Per ADR 0010
  the count comes from `ProcessorFeatures` when set, else from
  `os.general.numVCPUs` in the load call (requested only with Enhanced
  Monitoring on; 0 counts as absent), else from `ec2:DescribeInstanceTypes`
  for the class (answers and misses cached per class; classes containing
  `.tpc` skipped), else unknown; `db.serverless` is always unknown. Tests cover a
  customised Oracle class, Enhanced Monitoring off, and a `.tpc` class
  across two refreshes.
- [x] **AC9** *(The call counts are amended by [R1b](cwdi-r1b-console-parity.md) B14 and [R2](cwdi-r2-slice-and-drill.md) D18.)* Load and top SQL for one window come from exactly 1
  `GetResourceMetrics` call and 1 `DescribeDimensionKeys` call, plus at
  most 1 call for the vCPU count. Opening a view whose instance isn't in
  the listed data (opened with `--instance`) adds 1
  `DescribeDBInstances` call filtered to that identifier, once per open,
  never per refresh. Opening a statement's detail adds at most 2 calls
  (AC12), never per refresh: the example once per digest per window, the
  text once per statement per session. Test: a counting fake client.

### Instance view: top SQL
- [x] **AC10** *(The share column is superseded by [R1b](cwdi-r1b-console-parity.md) B10.)* Top SQL lists up to 25 statements grouped by the
  tokenized-SQL dimension for the engine, sorted by load. Each row has its
  share of load and a bar split by wait event; the split comes from the
  same call, so no extra call.
- [x] **AC11** Engine dimension names live in one per-engine table. Each
  supported engine has a fixture test that maps its real
  `DescribeDimensionKeys` response to rows.
  *Closed by #37:* the table matches the statistic and dimension names
  seven real instances listed, one per engine (`names-*.json`); SQL
  Server's fallback gained applications and databases. A real RDS for
  MySQL response stands for the MySQL family's rows; the response layout
  is one API for every engine, so the other engines keep hand-built rows
  in their own names. Oracle SE2 and SQL Server Express stand for their
  other editions.
- [x] **AC12** `Enter` on a row opens a detail pane with the full text of
  the heaviest statement of that row's digest in the window. Performance
  Insights keeps full text only for `db.sql` statements, so cwdi makes 1
  `DescribeDimensionKeys` call grouped by `db.sql`, filtered to the
  row's `db.sql.tokenized_id`, limit 1, then 1 `GetDimensionKeyDetails`
  call for that statement. The pane says it shows the heaviest example,
  literals included; with no statement of the digest in the window it
  says so. The example is looked up once per digest per window (the
  heaviest statement can differ between windows), and the text is fetched
  once per statement per session; both are kept only in memory. An empty
  answer isn't kept: the window's last minutes may not be in Performance
  Insights yet, so a later open or `r` asks again. Only `AVAILABLE` and
  `AVAILABLE_PARTIAL_DATA` results are kept; for `PROCESSING` the pane says
  `still loading in Performance Insights; press r`, `y` copies nothing, and
  a later open or `r` fetches again.
- [x] **AC13** When Performance Insights reports the stored text as partial
  (`AVAILABLE_PARTIAL_DATA`), the pane shows
  `[truncated by Performance Insights at N bytes]`. A rule for text cut at
  an engine's fixed byte limit waits until those limits are confirmed from
  AWS's documentation (open question 3).
- [x] **AC14** `y` copies the full text per ADR 0011. In a local session
  it runs the first native tool found (`pbcopy`, `wl-copy`, `xclip`,
  `xsel`) with the text on stdin and no shell, and says "copied" only on
  exit 0, with a 2 s timeout; the tool's stdout and stderr go to
  `/dev/null`, so a tool that leaves a child running still reports success
  (tested with a forking fake).
  Over SSH, with no tool, or when the tool fails, it sends OSC 52
  and says "sent to terminal (OSC 52)". When `TERM_PROGRAM=Apple_Terminal`
  needs OSC 52, or the text is over 100 KB, it shows why and doesn't claim
  it copied. Tests cover each path through an injected command runner and
  environment.

### Refresh and responsiveness
- [x] **AC15** `r` refetches the current view. `--refresh <d>` turns on
  auto-refresh: values under 30s are rejected with exit 2, and without the
  flag there's no auto-refresh. A view left idle for 10 minutes without the
  flag makes 0 calls. *(Amended by [R1b](cwdi-r1b-console-parity.md) B20:
  `a` also turns it on, at the flag's interval or 1 minute, and off; with
  it off, the same 0 calls.)*
- [x] **AC16** While calls are in flight, the UI draws a spinner and handles
  keys. A test with a client blocked for 5s confirms navigation and `q`
  still work.
- [x] **AC17** Leaving a view or pressing `Esc` (outside the filter) cancels its in-flight calls
  through context. A test checks the fake client sees the cancellation.
  Amended by R1b: not the background `DescribeDBClusters` call for
  cluster members' roles, which only the next listing or quitting
  cancels.
- [x] **AC18** `q` or `Ctrl-C` exits with code 0 and restores the terminal,
  even when calls are in flight.

### Read-only and privacy
- [x] **AC19** The AWS client layer allows only the operations on ADR
  0009's explicit allow-list of service and operation pairs, all of them
  reads. Any other operation fails before it's signed. Tests try a mutating
  operation and an unlisted read operation and check both are refused.
- [x] **AC20** SQL text never reaches the logger, error messages or the
  filesystem. A test runs the binary with a sentinel statement, then greps
  the captured stderr and the binary's `HOME` and temporary directory for
  it (cwdi has no log; ADR 0007). Error strings hold AWS's messages, so a
  second test checks no request cwdi sends carries statement text that AWS
  could echo back.

### Instances that can't be read
- [x] **AC21** Instances with Performance Insights off show `PI off` in the
  list. Opening one explains that Performance Insights is disabled, and
  cwdi offers no fix that changes anything.
- [x] **AC22** On a denial (RDS `AccessDenied` or
  `AccessDeniedException`, Performance Insights `AccessDeniedException`
  or `NotAuthorizedException`,
  EC2 `UnauthorizedOperation`), the view names the missing action when the
  error identifies it (`pi:GetResourceMetrics`, `pi:DescribeDimensionKeys`,
  `pi:GetDimensionKeyDetails`, `ec2:DescribeInstanceTypes` for the vCPU
  line, `kms:Decrypt` for a customer-managed key, or, amended by R1b,
  `rds:DescribeDBClusters` for a cluster member's role).
  If the listing call itself is denied, cwdi shows
  `rds:DescribeDBInstances`. Otherwise it shows the raw error code.
  *Amended by #37:* Performance Insights' `AccessDeniedException`
  reaches cwdi without its message, so cwdi names the call's own
  permission; and a customer-managed key without `kms:Decrypt` answers
  top SQL and statement text with `InvalidArgumentException` asking for
  it (load still works), which cwdi treats as that denial.
  Fixtures use each service's real denial shape, since the emulator never
  returns policy denials (ADR 0012).
  *Closed by #37:* the RDS, EC2, Performance Insights and `kms:Decrypt`
  fixtures are real denials, captured with a federation token missing
  each permission.

### From the threat model
- [x] **AC23** Every string from AWS passes through one sanitiser before
  it's drawn. A `Fuzz` test checks that its output never contains `ESC`,
  `BEL` or C1 control bytes.
- [x] **AC24** When the endpoint isn't AWS's own (an override is set), the
  header shows it.

## 4. Interfaces

### Command
*(Superseded by [R1b](cwdi-r1b-console-parity.md)'s synopsis, which adds
`--from`/`--to` and `--utc`; the [README](../../README.md#usage) has the
current one.)*
```
cwdi [--profile NAME] [--region REGION] [--instance ID] [--window 1h] [--refresh DURATION]
cwdi --version
cwdi --help
```

| Flag | Meaning | Default and validation |
|---|---|---|
| `--profile` | AWS shared config profile | SDK default chain |
| `--region` | AWS region | SDK chain; exit 2 if none resolves |
| `--instance` | Opens this DB instance's view directly, skipping the list | none; unknown ID → message on the list screen, not an exit |
| `--window` | Starting window preset (superseded by [R1b](cwdi-r1b-console-parity.md)'s `--window`, `--from`/`--to` and `--utc`) | `1h`; must be one of 5m, 15m, 1h, 3h, 6h, 24h, 7d, else exit 2 |
| `--refresh` | Auto-refresh interval (Go duration) | off; must be ≥ 30s, else exit 2 |
| `--version` | Prints version, commit and build date (`internal/version`) | none |

- **Environment.** Only what the AWS SDK reads (`AWS_PROFILE`,
  `AWS_REGION`, `AWS_ENDPOINT_URL` and so on). `AWS_ENDPOINT_URL` is what
  lets tests point cwdi at the AWS Emulator. `NO_COLOR` turns off colour.
  cwdi has no `CWDI_*` variables in R1.
- **Exit codes.** 0 for a normal quit. 1 for an unrecoverable runtime
  error, with a message on stderr after the terminal is restored. 2 for a
  usage or config error.
- **Output.** The TUI runs on the alternate screen. cwdi writes nothing to
  stdout once it's running, and nothing to disk.
- **Not a terminal.** If stdout isn't a TTY, cwdi exits 2 with
  `cwdi needs an interactive terminal`. `--version`, `--help` and flag
  validation run before this check, so they work without a terminal (as in
  `make smoke`). Tests for exit 2 also check the stderr message, so a
  usage error can't pass as a TTY error or the reverse.

### Keys
| Where | Key | Action |
|---|---|---|
| Everywhere | `q` / `Ctrl-C` | Quit |
| Everywhere | `?` | Key help |
| Everywhere | `r` | Refresh the current view |
| Everywhere | `Esc` | Back, cancelling in-flight calls |
| List | `↑↓` / `j k` | Move |
| List | `/` | Filter (while typing, only `Esc`, `Enter` and `Ctrl-C` act as keys; `Esc` clears and leaves the filter) |
| List | `Enter` | Open the instance |
| Instance | `t` / `T` | Next / previous window (superseded: R1b B16 and ADR 0015, `t` opens the range picker) |
| Instance | `Tab` | Move focus between chart and top SQL (superseded before v0.1.0, #10: top SQL is the view's only list, so `↑↓` and `Enter` always act on it) |
| Instance | `Enter` on SQL | Open full text |
| SQL detail | `y` | Copy the full text (native tool locally, OSC 52 over SSH) |
| SQL detail | `↑↓` | Scroll |

*(Superseded by [R1b](cwdi-r1b-console-parity.md#keys)'s keys table,
which lists every key in v0.1.0.)*

Flags, keys and exit codes count as public behaviour for
`COMPATIBILITY.md`, which milestone 1 rewrites for a CLI.

## 5. Failure modes and edge cases

| # | Situation | Behaviour |
|---|---|---|
| F1 | **Throttling** (`ThrottlingException`, `TooManyRequests`) | The SDK's standard retryer: up to 3 attempts with jittered backoff. After that the panel shows `throttled by AWS; press r to retry` and keeps its last data, marked stale with the time it was fetched. |
| F2 | **Network error or timeout** | Each call has a 15s timeout. On failure, the panel shows the error and keeps the last data, marked stale. cwdi never exits for this. |
| F3 | **Credentials expired** (an SSO token or an assumed role's session) | The SDK error is shown with its own hint. cwdi doesn't try to log in. Pressing `r` after you log in elsewhere works without restarting. |
| F4 | **Partial failure** (load loads but top SQL fails, or the reverse) | Each panel shows its own state. One failing never blanks the other. |
| F5 | **No data in the window** (a quiet DB, or Performance Insights just turned on) | The chart says `no load data in this window`, not a flat zero line. Missing points within a series are drawn as gaps, not zeros: left blank, as on the console, with the chart still spanning the whole window; the cursor's readout says `no data` for one, which tells it from zero load. |
| F6 | **Overlapping refreshes** | An auto-refresh tick is skipped while the previous fetch is still in flight. Pressing `r` cancels the in-flight fetch and starts a new one. At most one fetch runs per panel. |
| F7 | **Instance stopped, deleted or renamed mid-session** | A refresh makes only Performance Insights calls (AC9), so it shows the error Performance Insights returns for the missing resource, with the hint `instance may be gone; Esc and r to re-list`. `Esc` goes back to the list, and `r` there re-lists. `--instance` with an unknown ID gets `DBInstanceNotFound` from its filtered `DescribeDBInstances` call. |
| F8 | **Region with no supported instances** | The list says `no RDS/Aurora instances in <region>` and names the profile and region in use. |
| F9 | **Too many instances** (thousands) | Listing loads page by page, and the list is usable after the first page arrives. Filtering is local and makes no calls. |
| F10 | **Small terminal** (under 80×24) | A `terminal too small (need 80×24)` screen until it's resized. Resizing redraws without refetching. |
| F11 | **Very long or unusual SQL** (MBs, non-UTF-8, control characters) | Invalid UTF-8 and control characters, including escape sequences, are shown escaped, never passed to the terminal. Only the text Performance Insights returned is held in memory, and its truncation is marked as in AC13. |
| F12 | **Engine-specific dimension missing** | The panel says that the engine doesn't report this, rather than showing an empty table with no reason. |
| F13 | **Clock skew** | The window ends at the injected clock's "now" (no `time.Now()` in logic). Future points the API returns are dropped. *(R1b: an absolute range ends at its own end, and points after it are dropped; see [R1b](cwdi-r1b-console-parity.md) B7.)* |
| F14 | **Unsupported or unimplemented operation** (`501 NotImplemented` from the emulator) | Shown like any other AWS error. Tests that hit an emulator gap use fixtures instead. Nothing special-cases the emulator in the product code. |
| F15 | **Panic inside the TUI** | The terminal is restored before the panic message prints, so the shell is left usable. |

## 6. Threat model

### Assets
- **The user's AWS credentials and session.** cwdi borrows them and must
  not widen what they're used for.
- **AWS resources.** Their integrity: cwdi must never change them.
- **SQL text and dimension values** (statements, users, hosts) from
  Performance Insights. They can hold customer data, such as emails, IDs and
  tokens in literals.
- **The user's terminal and shell session,** since cwdi writes escape
  sequences to it.
- **API cost and quota.** Calls are billed and throttled per account, so
  other tools on that account share them.

### Entry points and trust boundaries
- **Trusted:** command-line flags and the environment, supplied by the
  user; AWS config and credentials, through the SDK chain.
- **Semi-trusted:** AWS API responses. They're authentic over TLS, but their
  *content* is untrusted: anyone who can run SQL against the database
  controls the SQL text, and therefore the bytes cwdi draws on screen.
- **The terminal:** the boundary where untrusted text becomes bytes the
  terminal interprets.
- **The clipboard (native tool or OSC 52):** past it, the text is out of
  cwdi's control. The native tool is an external program found on `PATH`
  (ADR 0011).
- **`AWS_ENDPOINT_URL` and endpoint overrides:** trusted as user
  configuration, used for the emulator. A wrong value sends signed requests
  elsewhere.

### Threats and mitigations

| STRIDE | Threat | Mitigation |
|---|---|---|
| Tampering, Elevation | A code path, a bug or a future change calls a mutating API with the user's credentials. | An allow-list of operations in the client layer, checked before signing (AC19). Docs list the minimal read-only IAM policy and advise running under it. |
| Tampering (of the terminal) | A database user embeds terminal escape sequences in SQL (OSC 52 clipboard writes, title changes, hyperlinks, cursor moves) that run when cwdi draws them. | Every string from AWS is sanitised before it's drawn (AC23, F11). A fuzz test on the sanitiser, plus tests with hostile fixtures. |
| Information disclosure | SQL literals leak through logs, crash output, a cache or temporary files. | SQL is kept only in memory and never logged; errors never include statement text (AC20). Panic output prints no model state (F15). |
| Information disclosure | Copied SQL ends up in clipboard history or a multiplexer buffer. | **Accepted risk:** copying is an explicit action by the user (`y`), and the docs say where the text goes. |
| Tampering, Information disclosure | A hostile binary earlier on `PATH` named `pbcopy`, `wl-copy`, `xclip` or `xsel` receives copied SQL, or the tool is abused through its arguments. | **Accepted risk** for `PATH`: it's user configuration, and whoever controls it already runs code as the user. Mitigated otherwise: no shell, fixed arguments, the text only on stdin, a 2 s timeout, and the tool's output discarded (AC14). |
| Information disclosure | A misconfigured or hostile `AWS_ENDPOINT_URL` captures signed requests. | **Accepted risk:** it's user configuration and the SDK's standard behaviour. The header shows the endpoint whenever it isn't AWS's own (AC24). |
| Denial of service (cost and quota) *(call counts amended by [R1b](cwdi-r1b-console-parity.md) B14 and [R2](cwdi-r2-slice-and-drill.md) D18)* | Auto-refresh or retry loops burn Performance Insights quota or cost, or throttle other tools on the account. | Refresh is opt-in, by `--refresh` or `a`, with a 30s floor and a 1-minute default for `a` (AC15, R1b B20). There are at most 3 calls per refresh, plus one filtered listing call when opening by `--instance` (AC9), no overlapping fetches (F6), and retries are capped (F1). |
| Denial of service (local) | A huge response exhausts memory or freezes the UI. | Results are capped: 25 SQL rows and 10 waits plus "other" (AC6, AC10). Fetches run off the UI loop (AC16), and long text is paged in the view. |
| Spoofing | Not applicable beyond TLS and SigV4, which the SDK handles. cwdi accepts no inbound connections. | None needed. |
| Repudiation | Not applicable: cwdi makes only read calls, which CloudTrail records under the user's identity. | None needed. |

## 7. Open questions

### Decisions that need an ADR
| ADR | Decision |
|---|---|
| ADR 0007 | Retire the service template's ADRs (0002 OpenTelemetry, 0004 shutdown drain, 0005 OpenTelemetry budget) now that cwdi is a CLI, and decide what replaces them, if anything. |
| ADR 0008 | TUI and charting library. |
| ADR 0009 | How read-only is enforced: SDK middleware allow-list, narrow per-service interfaces, or both. |
| ADR 0010 | Source of the vCPU count, and what Serverless v2 shows. |
| ADR 0011 | Clipboard: OSC 52 only, or with a fallback that runs `pbcopy`, `xclip` or `wl-copy`. |
| ADR 0012 | AWS test strategy: hand-written fakes and recorded fixtures, the AWS Emulator (github.com/aws/aws-emulator), or both, and where each applies. |

### Open questions (settled during the milestones)
1. How long does Performance Insights keep 1-second data? If it's shorter
   than 15 minutes on some engines, AC7's 15m mapping changes.
2. ~~What is `DescribeDimensionKeys`' real `MaxResults` cap for top SQL?~~
   Settled: the API model caps it at 25 (0..25), matching AC10.
3. ~~How does each engine signal truncated SQL text? AC13 needs a
   reliable rule per engine.~~ Partly settled in M5: `AVAILABLE_PARTIAL_DATA`
   marks truncation for every engine. Still open: the fixed per-engine
   limits on AWS's "Accessing more SQL text in the Performance Insights
   dashboard" page. Search results quoted Oracle 1,000 bytes and MySQL
   4,096, but the page didn't load for checking, PostgreSQL's limit is set
   per instance (`track_activity_query_size`), and an engine may cut
   before a multibyte character or replace a broken one, so a length rule
   needs confirmed figures and real samples first.
4. Should `--instance` also accept an Aurora cluster ID and open its writer?
5. Do Database Insights' Advanced and Standard modes change what the
   Performance Insights API returns within 7 days? If not, the mode column
   is shown for information only. *(Retention itself is now read per
   instance: [R1b](cwdi-r1b-console-parity.md) B6.)*
6. ~~Which Performance Insights operations does the AWS Emulator actually
   implement?~~ ~~Settled in ADR 0012: all four reads, but grouped
   `GetResourceMetrics` returns 501 and OS counters return 0.~~ Reopened
   by ADR 0012's amendment: the M2 spike records which reads the pinned
   emulator serves, and the result goes in ADR 0012's Consequences.
   **Settled in M2b:** all four reads, with grouped `GetResourceMetrics`
   a 501, OS counters 0 and full text for `db.sql` only; see ADR 0012's
   Consequences.
7. ~~Where does the minimal IAM policy live, the README or a policy file
   that tests read?~~ Settled in M5: the README, after a marker that
   `internal/aws/policy_test.go` finds. ADR 0009 makes the allow-list
   plus its named extras (`kms:Decrypt`) its source, and that test checks
   they match.
8. ~~Does the CLI still ship a container image?~~ Settled in ADR 0007:
   no. Release archives only.

## Milestones

Each milestone is one PR, aiming for under about 400 changed lines
(milestone 1 is mostly deletions).

### M1: Convert the service template to a CLI
**Goal.** cwdi builds as a CLI binary with no service parts, and `make
check`, `smoke` and `test-integration` exercise that binary.

**Acceptance criteria**
- [x] HTTP server, OpenAPI contract, Helm chart, alerts, load test,
  telemetry and their CI jobs, scripts and docs are removed (per ADR 0007).
- [x] `cmd/cwdi` parses the flags in section 4 and validates them
  (`--window` and `--refresh` validation, exit 2 with a message), and
  `--version` prints build info; no TUI or AWS SDK yet. Region resolution
  (AC1) needs the SDK chain, so it's in M2.
- [x] `make smoke` and `make test-integration` run the binary
  (`--version`, `--help`, exit codes for bad flags).
- [x] The Readiness checklist in `.github/pull_request_template.md` no
  longer asks about `docs/rollout.md` or runbooks; `## Readiness` stays.
- [x] `COMPATIBILITY.md` describes the CLI's public surface (flags, keys,
  exit codes, archive layout).
- [x] The `Dockerfile`, `deploy/`, the image scan and any image config in
  `.goreleaser.yaml` are removed (ADR 0007: no container image).
- [x] `docs/production-readiness.md` is rewritten for a CLI per ADR 0007:
  action pinning, the licence gate, CodeQL and integration tests kept;
  base-image pinning and the image scan dropped; plus terminal restored on
  exit and panic, read-only allow-list, nothing written to disk.
- [x] References to the retired ADRs are updated: the Readiness item on
  dependencies cites ADR 0007 and 0003, and the contributor docs no
  longer describe telemetry, the HTTP server, `make
  load`, `helm-lint` or `alerts-check`.

**Depends on:** ADR 0007 accepted.

### M2: Read-only AWS access layer
**Goal.** One package lists instances and fetches load, top SQL and SQL
text for every supported engine, and can only make read calls.

**Acceptance criteria**
- [x] AC1's region resolution through the SDK default chain (flag, env,
  then the profile's `region` in shared config), with exit 2 and its
  message when none resolves.
- [x] AC3, AC4, AC9 (the call counts), AC19.
- [x] AC11 and AC22: closed by #37 with names, a response and denials
  captured from a real account (see their notes).
- [x] F1 and F2 (retries capped, per-call timeout) and F13 (injected
  clock) at the client level.
- [x] Engine fixtures for Aurora PostgreSQL, Aurora MySQL, RDS PostgreSQL,
  MySQL, MariaDB, Oracle and SQL Server.
- [x] Per ADR 0009: an explicit operation allow-list enforced by middleware
  on each service client (not the shared config) before signing; read-only
  interfaces, typed errors and region resolution as the package's only
  exports; a `depguard` rule keeping all of `aws-sdk-go-v2` and `smithy-go`
  inside `internal/aws`, except `test/integration`.
- [x] An assume-role profile still resolves credentials (integration
  test, against the emulator's own STS per ADR 0012 as amended in M2b).
- [x] F14: a `501 NotImplemented` is shown like any other AWS error, and
  product code has no emulator-specific path.
- [x] The endpoint override is detected and exposed through the interface
  the TUI consumes (AC24's data; the header itself is M3).
- [x] Per ADR 0012 (as amended): fakes and per-engine fixtures in `make
  check`, including AC22's denials in each service's documented error
  shape (now real captures; see AC22). A
  spike first records what the pinned AWS Emulator (`--telemetry off`)
  serves; it then runs in `make test-integration` and Linux CI, covering
  AC19 against real signing and the endpoint override, plus whichever of
  AC4, AC10 and AC12 the spike shows it serves (the rest stay fixture
  tests).

**Depends on:** M1, ADR 0009, ADR 0012.

### M3: TUI shell and instance list
**Goal.** A responsive TUI with the instance list, filtering, help and
clean exit, against an interface the TUI package defines and a fake.

**Acceptance criteria**
- [x] AC2, AC5 (navigation into an empty view), AC16, AC17, AC18, AC21
  (list marker), AC23, AC24.
- [x] F8, F9, F10, F15.
- [x] The not-a-terminal check (section 4), run after `--version`, `--help`
  and flag validation, with its exit code and message.

**Depends on:** M1, ADR 0008. Can run in parallel with M2: the TUI defines
the interface it consumes, and M2 implements it.

### M4: Instance view: load chart and top SQL
**Goal.** Opening an instance shows load by wait and top SQL for the
chosen window, with refresh.

**Acceptance criteria**
- [x] AC1 end to end, AC6, AC7, AC8, AC10, AC15, AC21 (the open message).
- [x] F1 and F2 in the UI (the throttle message, last data kept and
  marked stale with its fetch time, no exit), F3, F4, F5, F6, F7, F12.
- [x] AC9's vCPU call bound (at most one call per refresh, the cache per
  class living in `internal/aws`) and AC22's
  `ec2:DescribeInstanceTypes` message, once the EC2 call exists.
- [x] `--instance` and `--window` open the view directly.
- [x] The vCPU source per ADR 0010, with `ec2:DescribeInstanceTypes` added
  to the allow-list and its interface in `internal/aws`.

**Depends on:** M2, M3, ADR 0010.

### M5: SQL detail, copy and privacy
**Goal.** Full SQL text in a detail pane, copied safely, with the privacy
promise tested end to end.

**Acceptance criteria**
- [x] AC12, AC13, AC14, AC20; F11.
- [x] README documents usage, keys, and the minimal read-only IAM policy
  (open question 7 settled), and says where copied text goes. A test
  checks the documented policy is exactly ADR 0009's allow-list plus its
  named extras (`kms:Decrypt`).

**Depends on:** M4, ADR 0011.
