<!-- Title: Conventional Commits, e.g. "feat(api): add rate limit headers".
     Delete any section that doesn't apply. -->

## Why
<!-- The problem, in 1–2 lines. --> Fixes #

## What
<!-- The approach in 2–4 lines. Link the ADR if there is one. -->

## Testing
- [ ] `make check` passes
- <!-- New or changed tests and what they cover -->

## Risks and rollback
<!-- Only if this touches state, config, APIs or deploy behaviour. -->

## Review focus
<!-- The one or two places worth reading carefully (file:line). -->

## Readiness
- [ ] I read the whole diff, tests first, and can explain each change
- [ ] Each acceptance criterion maps to a test that would fail without it
- [ ] `COMPATIBILITY.md` checked: no unversioned breaking change
- [ ] I know how this rolls out and back (`docs/rollout.md`)
- [ ] New failure modes show in metrics or logs; runbooks updated
- [ ] No secrets; new dependencies meet ADR 0002 and 0003
