# 0016. The account in the header

- Status: Accepted
- Date: 2026-12-22
- Deciders: @arinpro
- Spec: [cwdi R1b, console parity for R1's screens](../specs/cwdi-r1b-console-parity.md) (B17)
- Related: [ADR 0009](0009-read-only-enforcement.md) (the read-only allow-list), [ADR 0014](0014-instance-role-from-describe-db-clusters.md) (an optional permission that degrades)

## Context
The header names the region and the profile (`cwdi  region eu-west-1
profile dev`), but not the AWS account. The UI review on a real instance
before v0.1.0 (#10) asked for it. An engineer with several accounts behind
one SSO login, or a profile named `default`, can't tell from the screen
whether it's production. The canvas shows `account 123456789012
(example-alias)`. Neither spec (R1, R1b) mentions the account.

Forces:
- **Read-only, and few calls (ADR 0009, spec R1's threat model).** Every
  operation cwdi sends is on an explicit allow-list, and the README's
  minimal IAM policy is checked against it by a test. The allow-list
  covers the clients `internal/aws` builds: RDS, Performance Insights and
  EC2. AC19 already allows `sts:GetCallerIdentity` "if used". Calls cost
  quota on the user's account, so R1 counts them.
- **Permissions are public surface (COMPATIBILITY.md).** Needing a new
  permission for an existing feature is breaking. A new feature that needs
  one is not, but every permission the policy grows makes cwdi harder to
  adopt.
- **What AWS offers:**
  - `sts:GetCallerIdentity` returns the account ID. It needs no
    permission: an explicit deny doesn't stop it. It's one call, to the
    regional STS endpoint.
  - `iam:ListAccountAliases` returns the alias (at most one). It needs
    `iam:ListAccountAliases`, which read-only roles often lack. IAM is
    global, so its client is a new kind.
  - Every `DBInstanceArn` that `rds:DescribeDBInstances` already returns
    holds the account ID (`arn:PARTITION:rds:REGION:ACCOUNT:db:NAME`). So
    does the filtered listing `--instance` makes.
- **The sources agree.** `DescribeDBInstances` lists only the instances of
  the account the credentials belong to; cross-account access means
  assuming a role in the other account, and STS then reports that account.
  So against AWS, STS and the ARNs name the same account. They can only
  differ behind an endpoint override, which the header already flags
  (AC24).
- **Nothing is released.** Any choice can change before v0.1.0 at no cost.
  After it, adding a call is fine, and removing a shown field is a UI
  change, not a breaking one.

## Options considered
### Option A: Account ID from STS and the alias from IAM
At startup, cwdi calls `sts:GetCallerIdentity` and `iam:ListAccountAliases`
once each, in parallel with the listing. The header shows
`account 123456789012 (prod-payments)`. Without the IAM permission it shows
the ID alone, and no line names the denial: the alias is a convenience.
- **Pros:**
  - Matches the canvas, and the alias is what people recognise.
  - The ID shows before the listing returns, and in a region with no
    instances.
- **Cons:**
  - Two new clients (STS and global IAM), on the allow-list and in the
    policy. One of them is a new permission.
  - Two more calls per start, each able to fail or be slow.
- **Cost to change later:** low. Dropping the alias later is a UI change.

### Option B: Account ID from STS only
As A, without the alias: one call, no new permission.
- **Pros:**
  - The ID shows at once, in any region.
  - No permission added: STS can't be denied.
- **Cons:**
  - A new STS client on the allow-list, and one more call per start.
  - No alias, so people read twelve digits.
- **Cost to change later:** low. Adding the alias later adds an optional
  permission, which is not breaking.

### Option C: Account ID from the instances' ARNs
cwdi reads `DBInstanceArn` from the `DescribeDBInstances` response it
already receives, from any instance in it, supported engine or not, and
the header shows the account it names. With
`--instance`, the filtered listing gives it the same way.
- **Pros:**
  - No new call, client, permission or allow-list entry.
  - Nothing new can fail except an ARN cwdi can't read, which shows no
    account.
- **Cons:**
  - Unknown until the listing's first page returns: the header shows
    `account …` until then.
  - Absent in a region with no instances at all, and when the listing
    fails. Those screens have nothing to look at anyway, and say why.
  - No alias.
- **Cost to change later:** low. STS or IAM can be added later under A or
  B without breaking anything.

### Option D: Don't show the account
Leave the header as it is.
- **Pros:** nothing to build or call.
- **Cons:** the review's finding stays open. The profile name is the only
  cue, and `default` says nothing.
- **Cost to change later:** none.

## Decision
<!-- Drafted with Claude; chosen by the author from presented options. -->
Option C. The header shows the AWS account that owns the instances:
`account 123456789012`. cwdi reads it from `DBInstanceArn` in the
`rds:DescribeDBInstances` responses it already receives: the listing's
pages, or the filtered listing `--instance` makes, from any instance in
them before the engine filter; an `--instance` of an unsupported engine
still gives its account with the error. The account is the ARN's fifth field and
must be twelve digits. The first ARN that passes gives the account; if
none does, the header shows no account, as for an empty listing. No call, client,
permission or allow-list entry is added.

The header shows `account …` while the first listing is in flight. When a
listing ends without one (an error, or a region with no instances), it
shows no account, and the next listing tries again. Once known, it stays
for the session: the region and credentials don't change. A narrow header
drops the profile before the account, so it stays at 80 columns (B17).
There is no alias.

We rejected A and B because each adds a client and a call per start for
something the listing already tells us. Against AWS, STS names the same
account as the ARNs, so B would add cost without information; A's only
addition, the alias, costs `iam:ListAccountAliases`, a permission
read-only roles often lack. D
leaves the review's finding open.

## Consequences
- ADR 0009's allow-list, the IAM policy and the call count stay the same.
- `internal/aws`'s listing interface changes: each page reports the
  account read before the engine filter (a page of only unsupported
  instances included), and `Describe` returns the account with its
  unsupported-engine error.
- "Is this production?" has an answer on screen, at no cost.
- `DBInstanceArn` becomes text from AWS drawn in the header; the
  twelve-digit check means nothing else is drawn.
- People read twelve digits instead of a name.
- If users ask for the alias, A's IAM call can be added later as an
  optional permission, which isn't breaking. If cwdi ever needs the
  account to build a request (an ARN for R3's CloudWatch calls, say),
  `sts:GetCallerIdentity` is the source for that, added then.
- Watch for: an empty region or a failed listing where the missing
  account confuses people, and requests for the alias.
