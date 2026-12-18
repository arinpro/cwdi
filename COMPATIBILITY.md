# Compatibility policy

This project follows [Semantic Versioning 2.0.0](https://semver.org).

## What is covered
These are the public surface. Changing them incompatibly is a **breaking
change**:

- HTTP endpoints: paths, methods, status codes, response fields and their
  types, as defined in [api/openapi.yaml](api/openapi.yaml). The contract
  test keeps the spec and the code in step, so a change to the spec's
  surface is a change to the API
- Configuration: environment variable names, accepted values and defaults
- Exported Go API of non-`internal` packages (if any)
- Release artifacts: binary name, archive layout, image name and entrypoint
- Default ports and on-the-wire formats, including the metrics port
  (`:9464`)
- Metrics: metric names, label names and the meaning of label values on
  `/metrics` (dashboards and alerts depend on them). Adding a metric or a
  label value is not breaking; renaming or removing one is.

Not covered: anything under `internal/`, log message text, metric label
ordering, and behaviour explicitly marked experimental in the docs.

## Before 1.0 (now)
The API is still evolving. In `0.x`:
- a **breaking change** bumps the minor version (`0.3.4` → `0.4.0`)
- everything else bumps the patch version (`0.3.4` → `0.3.5`)

Breaking changes are listed first in the release notes with a migration note.

## From 1.0
- breaking change → major version; in Go this also changes the module path
  (`/v2`), so it will be rare and deliberate
- new feature → minor; fixes and internal changes → patch

## Deprecation
A feature is deprecated before it is removed:
1. The release notes and docs mark it deprecated and name the replacement.
2. Where possible, using it logs a warning once at startup.
3. It is removed no earlier than the next breaking release, and after at
   least one release in which it was deprecated.

## Supported versions
Only the latest release receives fixes. See [SUPPORT.md](SUPPORT.md).
