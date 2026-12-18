# Contributing

Thanks for taking the time. Small, focused changes are easiest to review.

## Before you start
- For anything beyond a small fix, open an issue first so we can agree on the
  approach.
- Significant design choices are recorded as ADRs in `docs/adr`.

## Development
```bash
make setup    # one-time tool install
make check    # must pass before opening a PR
make smoke    # for changes to runtime behaviour
```

## Pull requests
- Branch from `main`; one logical change per PR.
- Title in [Conventional Commits](https://www.conventionalcommits.org) form,
  e.g. `fix(config): reject zero shutdown timeout`. PRs are squash-merged, so
  the title becomes the commit message.
- Add or update tests for behaviour changes. Bug fixes start with a test that
  reproduces the bug.
- Fill in the PR template; delete sections that don't apply.

## AI assistance
AI tools are welcome. You are responsible for every line you submit: you
should be able to explain it, and it must pass the same checks as any other
change.
