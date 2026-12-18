# Production-readiness bar

What cwdi guarantees, each item backed by a test or a CI check. ADRs,
comments and tests cite these by number ("criterion 2"). If you change one,
update it here so whatever cites it stays true. Rewritten for a CLI by
ADR 0007; an item not yet met names the milestone of
[the R1 spec](specs/cwdi-load-and-top-sql.md) that delivers it.

## Runtime
1. The terminal is restored on every exit: `q`, `Ctrl-C`, a runtime error
   and a panic. The panic message prints after the terminal is restored
   (spec AC18, F15). *Delivered by M3.*
2. Only read operations on ADR 0009's explicit allow-list reach AWS. Any
   other operation is refused before it's signed, and a test proves it
   (spec AC19). *Delivered by M2.*
3. cwdi writes nothing to disk, and SQL text never reaches stderr, error
   messages or a file (spec goal 6, AC20). *Delivered by M5.*
4. Usage errors exit 2 with a message on stderr and nothing on stdout;
   `--version` and `--help` work without a terminal or AWS credentials
   (spec section 4). `make smoke` and the integration tests check it.

## Supply chain
5. Every GitHub Action is pinned to a full commit SHA, and a CI check fails
   on any action that isn't. All tool versions live pinned in one place,
   with no `@latest` (`make pins-check`).
6. `make licenses` fails on any licence outside MIT, BSD-2/3-Clause,
   Apache-2.0, ISC and MPL-2.0 in a module compiled into the binary.
   Test-only and tool dependencies are reported, and fail only for AGPL,
   SSPL or BUSL. Exceptions need an entry with a reason and a review-by
   date; an expired exception fails. Releases include a generated
   `THIRD_PARTY_NOTICES` in every archive (ADR 0003).
7. CodeQL runs on PRs and weekly. `govulncheck` runs in `make check`.

## Tests
8. Integration tests live behind the `integration` build tag and run with
   `make test-integration` against the race-built binary and the pinned
   AWS Emulator. CI runs them with `EMULATOR_REQUIRED=1`, so they can't
   silently skip.
9. Every parser has a `Fuzz` test, and CI fuzzes each target briefly.
