# R5: Sharing and sign-off

Issue: [#25](https://github.com/occupysaas/serenehr/issues/25)

- **Area:** Reviews
- **Size:** Medium
- **Needs:** [R3](r3-writing-reviews.md)
- **For 0.1.0:** yes
- **Unblocks:** [R6](r6-calibration.md), [L2](l2-security-privacy-review.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Let the person comment on the finished review and confirm they have read it.
- A signed review can't change. A correction is a new version.

## What R3 left for this item

- There is no step of sharing anymore: both texts open at once when both are final (decision 145), and can't
  change from then on. `review_people.opened_at` says when, and `opened_to` who reads it besides the person.
- `mayRead` in `internal/reviews/read.go` is the only place that decides who reads what. Comments need it too.
- The two talk about it in a meeting. A comment is for what should be kept in writing.

## Out of scope

- Pay decisions.

## Code areas

- `internal/reviews`
- `web/src/reviews`

## Decisions needed

- What happens when someone won't confirm.
- Who may correct an open review, and whether the person sees what it said before.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-r5-share-sign-off-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-r5-share-sign-off.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `r5-share-sign-off`. The pull request says `Closes #25`.
