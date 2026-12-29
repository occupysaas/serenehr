# R6: Comparing ratings

Issue: [#26](https://github.com/occupysaas/serenehr/issues/26)

- **Area:** Reviews
- **Size:** Medium
- **Needs:** [R5](r5-share-sign-off.md)
- **For 0.1.0:** no

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Ratings across teams for the people who run the cycle, with changes and reasons recorded.

## Out of scope

- Forced distributions.
- Automatic ratings.

## Code areas

- `web/src/reviews`

## Decisions needed

- Who may change a rating after it was submitted.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-r6-calibration-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-r6-calibration.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `r6-calibration`. The pull request says `Closes #26`.
