# 0001. Record architecture decisions

- Status: Accepted
- Date: 2026-11-21
- Deciders: @arinpro

## Context
Decisions about structure, dependencies and failure behaviour outlive the
conversations that produced them. Without a record, the reasoning is lost
and the same questions get re-argued, or a decision gets reversed without
knowing what it was protecting.

## Options considered
### Option A: No formal record
Decisions live in PR descriptions and chat. **Pros:** zero overhead.
**Cons:** hard to find, no single place to see what's current.

### Option B: Architecture Decision Records in the repo
One short Markdown file per significant decision, numbered, versioned with
the code. **Pros:** reviewable in PRs, next to the code, cheap.
**Cons:** needs the discipline to write them.

## Decision
Option B. Any significant change (a new component, storage, a public API,
failure behaviour) gets an ADR before implementation. Each ADR sets out
the context and the real options; the maintainer makes the decision.

## Consequences
New contributors can read `docs/adr` to understand why the system looks the
way it does. Superseded decisions stay, marked as superseded, so history is
preserved.
