# E7: Reports and export

Issue: [#11](https://github.com/occupysaas/serenehr/issues/11)

- **Area:** People
- **Size:** Medium
- **Needs:** [E2](e2-employment-history.md), [A1](a1-roles-access.md)
- **For 0.1.0:** yes
- **Unblocks:** [L2](l2-security-privacy-review.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Headcount, joiners and leavers, and a list builder with export.
- Reports never show a field that the reader can't open.

## Out of scope

- Scheduled reports.

## Code areas

- `internal/reports`
- `web/src/reports`

## Decisions needed

- The smallest group that a summary may show.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-e7-reports-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-e7-reports.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `e7-reports`. The pull request says `Closes #11`.
