# R5: Sharing and sign-off

Issue: [#25](https://github.com/occupysaas/serenehr/issues/25)

- **Area:** Reviews
- **Size:** Medium
- **Needs:** [R3](r3-writing-reviews.md)
- **For 0.1.0:** yes
- **Unblocks:** [R6](r6-calibration.md), [L2](l2-security-privacy-review.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Share the finished review, let the person comment and confirm they have read it.
- A signed review can't change. A correction is a new version.

## Out of scope

- Pay decisions.

## Code areas

- `internal/reviews`
- `web/src/reviews`

## Decisions needed

- What happens when someone won't confirm.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-r5-share-sign-off-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-r5-share-sign-off.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `r5-share-sign-off`. The pull request says `Closes #25`.
