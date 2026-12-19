<!-- Title: Conventional Commits, e.g. "feat(tui): add the instance list".
     Delete any section that doesn't apply. -->

## Why
<!-- The problem, in 1–2 lines. --> Fixes #

## What
<!-- The approach in 2–4 lines. Link the ADR if there is one. -->

## Testing
- [ ] `make check` passes
- <!-- New or changed tests and what they cover -->

## Risks and rollback
<!-- Only if this touches flags, keys, exit codes, IAM permissions or release artifacts. -->

## Review focus
<!-- The one or two places worth reading carefully (file:line). -->

## Readiness
- [ ] I read the whole diff and can explain each change
- [ ] New behaviour has a test that fails without it
- [ ] `COMPATIBILITY.md` checked: no unversioned breaking change to flags, keys, exit codes, IAM permissions or archive layout
- [ ] New failure modes are shown to the user (UI message or stderr)
- [ ] No secrets; any new dependency is justified and meets ADR 0003 and 0007
