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
- [ ] I read the whole diff, tests first, and can explain each change
- [ ] Each acceptance criterion maps to a test that would fail without it
- [ ] `COMPATIBILITY.md` checked: no unversioned breaking change
- [ ] I know how this reaches users and how to undo it (release notes, `COMPATIBILITY.md`)
- [ ] New failure modes are shown to the user (UI message or stderr)
- [ ] No secrets; new dependencies meet ADR 0007 and 0003
