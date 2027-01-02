# L2: Security and privacy review

Issue: [#46](https://github.com/occupysaas/serenehr/issues/46)

- **Area:** Release
- **Size:** Medium
- **Needs:** [A4](a4-retention.md), [R5](r5-share-sign-off.md), [I3](i3-import-time-off-files.md), [T5](t5-whos-out.md), [E6](e6-change-requests.md), [E7](e7-reports.md)
- **For 0.1.0:** yes
- **Notes:** maintainer-only
- **Unblocks:** [L3](l3-first-release.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Review access on every read path, exports, email, files, the import key and the log.
- Look through a database after somebody was deleted, and compare [the guide](../retention.md) with what stays.

## Out of scope

- Paid audits.

## Code areas

- `docs/reviews`

## Decisions needed

- What must be fixed before 0.1.0.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-l2-security-privacy-review-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-l2-security-privacy-review.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `l2-security-privacy-review`. The pull request says `Closes #46`.
