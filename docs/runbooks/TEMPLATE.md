# <Alert or task name>

<!-- Copy to docs/runbooks/<kebab-name>.md, fill in, and link it from the
     alert's runbook_url and from README.md here. Write for someone woken
     at 3am who has never seen this code: exact commands, no assumptions. -->

Alerts: `<AlertName>` (severity `page` or `ticket`). Defined in
`deploy/alerts/<file>.yaml`.

## What it means
<!-- What is broken for users, in one or two sentences, and how urgent. -->

## Check
<!-- Numbered steps from most to least likely cause. Each step: the exact
     query or command, and what a bad result looks like. -->
1. How bad, and since when?
   ```promql
   <query>
   ```
2. Did it start with a deploy? `kubectl rollout history <deployment>`.
3. <next most likely cause>

## Mitigate
<!-- Fastest safe way to stop the impact, per cause. Rollback first when a
     deploy caused it (see ../rollout.md). Fix the root cause later. -->
- **Started with a deploy:** `helm rollback <release>`.
- **<cause>:** <action>

## Escalate
<!-- Who to page and when; then the incident note (../incidents/TEMPLATE.md). -->
Page the service owner if impact continues 30 minutes after mitigation.
Afterwards, write an incident note from
[../incidents/TEMPLATE.md](../incidents/TEMPLATE.md).
