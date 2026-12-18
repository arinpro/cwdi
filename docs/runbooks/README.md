# Runbooks

One file per operational task or alert: what it means, how to check, how to
fix, how to roll back. Write one when a feature adds a new failure mode,
starting from [TEMPLATE.md](TEMPLATE.md). Rollouts and rollbacks are in
[../rollout.md](../rollout.md); incident notes and postmortems start from
[../incidents/TEMPLATE.md](../incidents/TEMPLATE.md).

| Runbook | When |
|---|---|
| [slo-availability-burn.md](slo-availability-burn.md) | `SLOAvailabilityBurnFast` / `SLOAvailabilityBurnSlow`: too many 5xx |
| [slo-latency-burn.md](slo-latency-burn.md) | `SLOLatencyBurnFast` / `SLOLatencyBurnSlow`: too many requests over 300 ms |
