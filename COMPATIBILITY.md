# Compatibility policy

This project follows [Semantic Versioning 2.0.0](https://semver.org).

## What is covered
These are the public surface. Changing them incompatibly is a **breaking
change**:

- Command-line flags: names, accepted values (such as the `--window`
  form and the `--from`/`--to` time formats), defaults and validation
  rules (such as the 30s `--refresh` minimum).
- Keys in the terminal UI and what they do.
- Exit codes: 0 for a normal quit, 1 for a runtime error, 2 for a usage
  error.
- Release artifacts: the binary name (`cwdi`) and the archive layout:
  `cwdi_<version>_<os>_<arch>.tar.gz` holding `cwdi`, `LICENSE`,
  `README.md`, `docs/usage.md` and `THIRD_PARTY_NOTICES`
  (`.goreleaser.yaml`), and the build provenance attached beside them as
  `cwdi_<version>.intoto.jsonl` (`.github/workflows/release.yml`), and
  the Homebrew install name `arinpro/tap/cwdi` (the cask in
  `arinpro/homebrew-tap`).
- The AWS permissions cwdi needs (the documented IAM policy). Needing a new
  permission for an existing feature is breaking; a new feature that needs
  one is not. A permission the README calls optional (such as
  `rds:DescribeDBClusters` or `pi:ListAvailableResourceDimensions`) only
  narrows what cwdi shows when it's missing, so adding one isn't breaking.

Not covered: anything under `internal/`, the wording of messages, the
layout and colours of the UI, and behaviour explicitly marked experimental
in the docs.

## Before 1.0 (now)
The interface is still evolving. In `0.x`:
- a **breaking change** bumps the minor version (`0.3.4` → `0.4.0`)
- everything else bumps the patch version (`0.3.4` → `0.3.5`)

Breaking changes are listed first in the release notes with a migration
note.

## From 1.0
- breaking change → major version; in Go this also changes the module path
  (`/v2`), so it will be rare and deliberate
- new feature → minor; fixes and internal changes → patch

## Deprecation
A feature is deprecated before it is removed:
1. The release notes and docs mark it deprecated and name the replacement.
2. Where possible, using it prints a warning once on stderr.
3. It is removed no earlier than the next breaking release, and after at
   least one release in which it was deprecated.

## Supported versions
Only the latest release receives fixes. See [SUPPORT.md](SUPPORT.md).
