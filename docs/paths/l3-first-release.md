# L3: Release 0.1.0

Issue: [#47](https://github.com/occupysaas/serenehr/issues/47)

- **Area:** Release
- **Size:** Small
- **Needs:** [F2](f2-interviews.md), [C1](c1-client-checks.md), [E4](e4-directory-org-chart.md), [T4](t4-accrual.md), [R1](r1-goals.md), [I4](i4-real-import-check.md), [L1](l1-release-pipeline.md), [L2](l2-security-privacy-review.md)
- **For 0.1.0:** yes
- **Notes:** maintainer-only

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Release notes, quickstart, known gaps and the website entry.

## Out of scope

- Hiring (H1 to H7).

## Code areas

- `docs/`
- CHANGELOG.md

## Decisions needed

- Which interviewee tries it first.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-l3-first-release-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-l3-first-release.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `l3-first-release`. The pull request says `Closes #47`.
