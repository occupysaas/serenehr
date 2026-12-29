# H5: From offer to employee

Issue: [#32](https://github.com/occupysaas/serenehr/issues/32)

- **Area:** Hiring
- **Size:** Large
- **Needs:** [H4](h4-interviews-scorecards.md), [O2](o2-signatures.md)
- **For 0.1.0:** no

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Offer, approval and signature. Then make the employee record without typing anything twice.

## Out of scope

- Background checks.

## Code areas

- `internal/applications`

## Decisions needed

- Which applicant data stays behind.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-h5-offer-to-hire-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-h5-offer-to-hire.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `h5-offer-to-hire`. The pull request says `Closes #32`.
