# Architecture decision records

Why cwdi is built the way it is. Each record states the context, the
options considered and the decision ([ADR 0001](0001-record-architecture-decisions.md)).
Superseded records stay, so the reasoning behind earlier designs is kept;
a withdrawn record, which turned out not to be an architecture decision,
is removed.
New records start from [the template](0000-template.md).

cwdi began as a project generated from a Go service template; 0002–0005
were made for that service and retired when cwdi became a CLI (0007).

| ADR | Decision | Status |
|---|---|---|
| [0001](0001-record-architecture-decisions.md) | Record architecture decisions | Accepted |
| [0002](0002-opentelemetry-for-observability.md) | OpenTelemetry for metrics and tracing | Superseded by 0007 |
| [0003](0003-dependency-licence-policy.md) | Dependency licence policy | Accepted |
| [0004](0004-shutdown-drain.md) | Drain traffic before shutting down | Superseded by 0007 |
| [0005](0005-opentelemetry-dependency-budget.md) | OpenTelemetry dependency budget | Superseded by 0007 |
| 0006 | Described the maintainer's working process, not the software; removed | Withdrawn |
| [0007](0007-retire-service-adrs-for-a-cli.md) | Retire the service ADRs now that cwdi is a CLI | Accepted |
| [0008](0008-tui-and-charting-library.md) | TUI and charting library | Accepted |
| [0009](0009-read-only-enforcement.md) | How read-only is enforced | Accepted |
| [0010](0010-vcpu-count-source.md) | Source of the vCPU count | Accepted; second step amended by 0019 |
| [0011](0011-clipboard-copy.md) | Clipboard copy | Accepted |
| [0012](0012-aws-test-strategy.md) | AWS test strategy | Accepted |
| [0013](0013-time-ranges-and-resolution.md) | Time ranges and resolution | Accepted; keys superseded by 0015 |
| [0014](0014-instance-role-from-describe-db-clusters.md) | Instance role from DescribeDBClusters | Accepted |
| [0015](0015-range-keys.md) | Range keys | Accepted |
| [0016](0016-account-in-the-header.md) | The account in the header | Accepted |
| [0017](0017-an-instances-dimensions.md) | How cwdi knows an instance's dimensions | Accepted |
| [0018](0018-r2-keys.md) | Keys for slices, tabs, scope and digests | Accepted |
| [0019](0019-vcpu-count-without-enhanced-monitoring.md) | The vCPU count without Enhanced Monitoring | Accepted |
| [0020](0020-telemetry-keys.md) | Telemetry keys | Accepted; panel switching amended by 0021 |
| [0021](0021-tab-rows-and-focus.md) | Tab rows and focus | Accepted |
