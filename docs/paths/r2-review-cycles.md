# R2: Review cycles and forms

Issue: [#22](https://github.com/occupysaas/serenehr/issues/22)

- **Area:** Reviews
- **Size:** Large
- **Needs:** [A1](a1-roles-access.md), [N1](n1-notifications.md)
- **For 0.1.0:** yes
- **Unblocks:** [R3](r3-writing-reviews.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Administrators choose the people, questions, rating scale and dates, and preview before starting.
- Handle joiners, leavers and changed managers during a cycle.
- BambooHR's public API has goals but no review cycles, so this design is ours.

## Out of scope

- Peer feedback (R4).

## Code areas

- `internal/reviews`
- `web/src/reviews`

## Decisions needed

- Who writes the review when the manager changed in the middle of the year.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-r2-review-cycles-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-r2-review-cycles.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `r2-review-cycles`. The pull request says `Closes #22`.
