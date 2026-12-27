# Contributing

Thanks for taking the time. Small, focused changes are easiest to review.

## Before you start
- For anything beyond a small fix, open an issue first so we can agree on the
  approach.
- Significant design choices are recorded as ADRs in `docs/adr`.
- Planned work follows the [roadmap](docs/roadmaps/cwdi.md). Each release
  has a spec in `docs/specs` and one tracking issue, in the GitHub
  milestone for the version it ships in, with a checklist of its steps.
  Comment there if you want to pick up or discuss one of them.

## Development
```bash
make setup             # one-time: installs the pinned tools, enables the pre-commit hook
make check             # must pass before opening a PR
make smoke             # for changes to runtime behaviour
make test-integration  # the binary and the AWS layer against an AWS emulator
```

`make check` runs formatting, golangci-lint, race tests with at least 70%
coverage, govulncheck, gitleaks, the pin and licence checks and a build;
CI runs the same, plus fuzzing and the integration tests. The integration
tests need Docker: run `make emulator-image` once, otherwise they skip.

cwdi must never change anything in AWS. Only `internal/aws` talks to AWS,
and it refuses any operation that isn't on its read-only allow-list
([ADR 0009](docs/adr/0009-read-only-enforcement.md)); adding one means
updating the allow-list and the IAM policy in the README together.

## Pull requests
- Branch from `main`; one logical change per PR.
- Title in [Conventional Commits](https://www.conventionalcommits.org) form,
  e.g. `fix(tui): keep the cursor on its row after a refresh`. PRs are
  squash-merged, so the title becomes the commit message.
- Add or update tests for behaviour changes. Bug fixes start with a test that
  reproduces the bug.
- Fill in the PR template; delete sections that don't apply.

## Releases
A maintainer tags `vX.Y.Z` on `main` and the release workflow does the
rest. Before tagging, merge `docs/releases/vX.Y.Z.md`, starting
`# cwdi vX.Y.Z`: its highlights become the release notes, in place of
the generated changelog, and the steps to verify the release are added
after them. `make release-check` checks every notes file's name and
title; it needs goreleaser, syft and Homebrew (to load the cask it
renders). List any breaking change first, with a migration note
([COMPATIBILITY.md](COMPATIBILITY.md)). A stable tag without its
notes file stops the release before anything is published; a
pre-release tag (`vX.Y.Z-rc.1`) gets the changelog GoReleaser generates.

## AI assistance
AI tools are welcome. You are responsible for every line you submit: you
should be able to explain it, and it must pass the same checks as any other
change.
