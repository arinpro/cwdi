# Incident <YYYY-MM-DD>: <short title>

<!-- Copy to docs/incidents/<YYYY-MM-DD>-<kebab-title>.md. Fill the log while
     it happens (rough notes are fine), the postmortem within a week.
     Blameless: describe what the system and process allowed, not who
     slipped. Write one for every page, any SLO budget breach, any data
     loss or security event, and any rollback of a release. -->

- **Status:** investigating | mitigated | resolved
- **Severity:** SEV1 (users broadly affected) | SEV2 (partial or degraded) | SEV3 (no user impact)
- **Roles:** incident lead: <name> · comms: <name> (one person may do both solo)
- **Detected by:** <alert, user report, ...>

## Log
<!-- UTC times. What was seen, decided and done, as it happened. -->
| Time (UTC) | What |
|---|---|
| hh:mm | Alert `<name>` fired |
| hh:mm | Mitigated by <action> |
| hh:mm | Resolved: <how confirmed> |

## Communication
<!-- Who was told what, and when: users, customers, status page. -->

## Postmortem

### Impact
<!-- Who was affected, how, for how long; requests failed or slowed; error
     budget used (see docs/slo.md); any data affected. -->

### Root cause
<!-- The chain of causes, down to the one we can fix. Ask "why" until the
     answer is about the system, not a person. -->

### What went well

### What went badly

### Where we got lucky

### Actions
<!-- Each action prevents a recurrence, detects it sooner, or reduces its
     impact. Each has an owner and a tracking issue. -->
| Action | Type (prevent, detect, mitigate) | Owner | Issue |
|---|---|---|---|
