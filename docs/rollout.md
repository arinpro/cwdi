# Rollout and rollback

How a change reaches production and how it is undone. Rollback must always
be possible: every change is designed so the old and new versions can run
side by side (code review checks this).

## Before releasing
- `main` is green, including the load gate (`make load`, run on every push
  to main) and `release-check`.
- Breaking changes follow [COMPATIBILITY.md](../COMPATIBILITY.md) and are
  listed first in the release notes.
- **Config changes:** new settings have safe defaults, so the old version
  ignores them and the new one runs without them.
- **Data changes** (when a service has data): expand, then contract. Add the
  new shape and write both; read the new shape; remove the old shape only
  in a later release, after rolling back past it is no longer needed.
- Know the current release, so you know what you'd roll back to:
  `helm history <release>`.

## Rolling out
1. Push a semver tag (`vX.Y.Z`); the release workflow publishes the
   signed image.
2. Look up the release image's digest, then upgrade pinned to it:
   ```sh
   docker buildx imagetools inspect ghcr.io/arinpro/cwdi:<version> \
     --format '{{json .Manifest.Digest}}'
   ```
   ```sh
   helm upgrade <release> deploy/helm/cwdi \
     --set image.tag=<version>@sha256:<digest> --wait --timeout 10m
   ```
   The Deployment uses Kubernetes' default rolling update (up to 25% extra
   pods, up to 25% unavailable, rounded so a small deployment adds one new
   pod before removing an old one), and each old pod drains for
   `APP_SHUTDOWN_DRAIN` before stopping (ADR 0004), so a rollout drops no
   requests. The PodDisruptionBudget guards against node drains, not
   rollouts. Pods are spread across nodes only where possible by default.
   In production with at least as many nodes as replicas, set
   `spread.strict=true` to require an even spread (at most one more pod on
   any node). The cost: while a node is down or cordoned it still counts,
   so replacement pods may stay Pending until it returns or is removed
   from the cluster.
3. Watch for 15 minutes:
   - `kubectl rollout status deployment/<deployment>` completes
   - no burn-rate alerts (docs/slo.md); error ratio and p99 match the last
     release (the queries are in the runbooks)
   - logs show no new errors: `kubectl logs -l app.kubernetes.io/instance=<release> --since=15m | grep '"level":"ERROR"'`
4. If anything looks wrong, roll back first and investigate after.

## Rolling back
- **The release:**
  ```sh
  helm rollback <release>            # to the previous revision
  helm rollback <release> <revision> # to a specific one (helm history)
  ```
  This restores the previous image digest and values together. Pods drain
  as in a rollout.
- **A config-only change:** roll back the same way; values are part of the
  revision.
- **After a data change:** only roll back past it if the expand/contract
  steps above were followed; otherwise roll forward with a fix.
- **Confirm:** `helm history <release>` shows the rollback, `/version`
  reports the old version, and the alerts clear.

## Afterwards
Any rollback of a release, any page and any SLO budget breach gets an
incident note from [incidents/TEMPLATE.md](incidents/TEMPLATE.md).
