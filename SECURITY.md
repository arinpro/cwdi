# Security policy

## Supported versions
cwdi is pre-1.0. Only the latest release receives security fixes; please
check that the issue still occurs there before reporting.

## Reporting a vulnerability
Please **do not open a public issue.** Use GitHub's
[private vulnerability reporting](https://github.com/arinpro/cwdi/security/advisories/new) for this
repository.

Include what you found, how to reproduce it, and the impact you expect.
You'll get an acknowledgement within 3 working days and a status update
within 10. Once a fix is released, the advisory is published with credit to
you unless you prefer otherwise.

## What cwdi promises
These are the guarantees a report can show broken; each is enforced in
code and covered by tests.

- **Read-only.** cwdi never changes anything in AWS. Its RDS,
  Performance Insights and EC2 clients refuse, before signing, any
  operation not on cwdi's read-only allow-list
  ([ADR 0009](docs/adr/0009-read-only-enforcement.md)). The IAM policy in
  the [README](README.md#iam-permissions) is that list plus
  `kms:Decrypt`, which AWS checks when cwdi reads encrypted Performance
  Insights data. The AWS SDK's own credential providers (STS for assumed
  roles, SSO) make their usual calls to get credentials; those are
  outside the allow-list by design and change nothing.
- **SQL text stays private.** Statement text fetched from Performance
  Insights is kept in memory for the session only. It is never written to
  disk, logs or error output, and leaves the process only when you copy it
  (the [user guide](docs/usage.md#the-sql-detail) says where copied text
  goes).
- **Safe terminal output.** Every string from AWS is sanitised before it
  is drawn, so names or SQL text can't inject terminal escape sequences.
- **No credentials handled directly.** cwdi uses the AWS SDK's standard
  credential chain and never reads, stores or prints credentials itself.

## In scope
- A way to make cwdi send a mutating AWS request.
- SQL text or credentials reaching disk, logs, error output or the network
  other than the AWS API and your clipboard.
- Terminal escape injection through data from AWS.
- Vulnerabilities in cwdi's dependencies that affect cwdi (`govulncheck`
  runs in CI; a report with a reachable path helps).
- Problems with release signing, SBOMs or provenance.

## Out of scope
- What your IAM credentials allow other tools to do: cwdi can't limit a
  role that's broader than its documented policy.
- Your terminal's or tmux's handling of OSC 52 clipboard requests, and
  clipboard history kept by other software.
- Denial of service against your own terminal by your own AWS data.

## Verifying a release
Every release's checksums are signed with cosign (keyless) and come with
SPDX SBOMs and build-provenance attestations. The provenance is also
attached to the release as `cwdi_<version>.intoto.jsonl`. The commands to
verify a download are at the bottom of each release's notes.

The Homebrew cask (`brew install arinpro/tap/cwdi`) installs the same
archives, checked against their sha256. cwdi isn't notarized by Apple,
so on macOS the cask removes the quarantine mark from the `cwdi` binary
after install; otherwise macOS would refuse to run it. To check a
download yourself, use the commands in the release notes.
