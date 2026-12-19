# 0003. Dependency licence policy

- Status: Accepted
- Date: 2026-12-07
- Deciders: @arinpro

## Context
Services built from this template are meant to be sold or run commercially.
A dependency's licence becomes the product's legal obligation: strong
copyleft (GPL, AGPL) can require releasing the service's own source, and
"source-available" licences (SSPL, BUSL) can forbid commercial use outright.
Go links dependencies statically into one binary, which removes the
dynamic-linking arguments some LGPL interpretations rely on.

The [production-readiness bar](../production-readiness.md) (criterion 12)
requires:
- **Allowlist:** `make licenses` fails on any dependency licence outside
  MIT, BSD-2-Clause, BSD-3-Clause, Apache-2.0, ISC and MPL-2.0. The
  maintainer chose these when specifying the template: permissive only, plus MPL-2.0, whose copyleft
  covers only modified files of the dependency itself.
- **Exceptions:** each needs an entry with a reason.
- **Undetectable licences** are denied until an exception exists.

Related: ADR 0002 makes OpenTelemetry the first runtime dependency (all
Apache-2.0, with transitive modules to check), and separates runtime
dependencies from test-only and tool dependencies.

Forces:
- **Attribution is an obligation too.** MIT, BSD, ISC and Apache-2.0 all
  require their copyright and licence notices to be passed on when the
  software is distributed. Apache-2.0 also requires passing on any NOTICE
  file. The bar checks which licences are allowed, but not that these
  notices ship with releases. That's a gap in criterion 12 whichever option
  is chosen.
- **Not everything ships.** Test-only and tool dependencies (a load
  generator, a contract-test library, linters) never reach customers, so
  their licences don't bind the product, only how you use them.
- **Unexamined exceptions pile up,** so the exceptions process needs a
  review date.
- **Which tool detects licences** (`go-licenses`, or a Syft SBOM plus a
  policy) is open question 9, settled in M4's plan, not here.

## Options considered
### Option A: Allowlist for everything
Every module in `go.mod` is checked: runtime, test and tool. Anything
outside the allowlist, or undetectable, fails unless it's listed in
`licenses/exceptions.yaml` (module, licence, reason, approved by, date,
review-by date).

- **Pros:**
  - One rule.
  - Nothing slips through on a technicality.
- **Cons:**
  - Blocks test or tool dependencies whose licences don't affect the
    product, creating exceptions noise.
- **Cost to change later:** low. Loosening is a configuration change.

### Option B: Allowlist for what ships, reported for the rest
The allowlist and exceptions file apply to modules compiled into the
service binary or copied into its image. Test-only and tool dependencies
are listed with their licences in the CI summary and the SBOM, but don't
fail the build, except AGPL, SSPL and BUSL, which fail everywhere because
they restrict how you can even use or host the software.

- **Pros:**
  - Enforces exactly what binds the product.
  - Matches ADR 0002's runtime versus test split.
  - Less noise.
- **Cons:**
  - Two rules to understand.
  - Relies on the tool telling shipped modules apart from test-only ones
    correctly, so M4 must verify that.
- **Cost to change later:** low.

### Option C: Denylist
Block known copyleft and restrictive licences (GPL, LGPL, AGPL, SSPL,
BUSL, EUPL, …) and allow everything else.

- **Pros:**
  - Fewest false alarms.
- **Cons:**
  - New, unusual or custom licences pass silently, which is exactly the
    risk a commercial policy exists to catch.
  - Contradicts the bar's "undetectable licences are denied."
- **Cost to change later:** medium. Moving to an allowlist later surfaces
  every accumulated surprise at once.

### Attribution, for any option
Releases include a generated `THIRD_PARTY_NOTICES` file (licence texts,
copyright lines and any Apache NOTICE content for every shipped module) in
the archives and the image. Taking this up means adding it to criterion 12
(M4).

## Decision
Option B. The allowlist (MIT, BSD-2/3-Clause, Apache-2.0, ISC, MPL-2.0) and
`licenses/exceptions.yaml` apply to every module compiled into the service
binary or copied into its image. Unknown or undetectable licences fail.
Test-only and tool dependencies are listed in the CI summary and SBOM
without failing, except AGPL, SSPL and BUSL, which fail everywhere.

Licence obligations attach to what we distribute, so that's what the gate
enforces. This matches ADR 0002's runtime versus test split. A would create
exception noise for things customers never receive. C lets unknown
licences through.

Each exception records module, licence, reason, approver, date and a
review-by date no more than 12 months out. An expired exception fails the
build.

Releases ship a generated `THIRD_PARTY_NOTICES` file in the archives and
the image. Production-readiness criterion 12 is extended to require it.

## Consequences
- **Easier:** the product carries no copyleft or source-available
  obligations, and attribution is met automatically.
- **Harder:** M4 must prove the tool tells shipped modules apart from
  test-only ones correctly.
- **Harder:** exceptions need yearly re-review.

**Watch:**
- a licence change in an already-approved dependency (Dependabot bumps
  re-run the check)
- growth in the number of exceptions
