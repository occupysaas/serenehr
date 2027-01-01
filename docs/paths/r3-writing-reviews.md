# R3: Self-review and manager review

Issue: [#23](https://github.com/occupysaas/serenehr/issues/23)

- **Area:** Reviews
- **Size:** Large
- **Needs:** [R2](r2-review-cycles.md)
- **For 0.1.0:** yes
- **Unblocks:** [R4](r4-peer-feedback.md), [R5](r5-share-sign-off.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Write with drafts that are saved, goals beside the form, and reminders.
- A manager's draft is visible to nobody else, administrators included, until it is submitted.

## What R2 left for this item

- The first saved word makes a row in `review_papers`. Until then the writer moves with the manager, so whoever
  saves has to be the writer at that moment: read the round `FOR SHARE`, because ending and withdrawing lock it.
- A paper that was set aside comes back when its writer is the writer again. There is never a second one.
- Messages about the start of a round and its due dates. N1 has deadlines, but nothing for a start.
- Take out the sentences that say nobody can write yet (`reviews.notYet`, `reviews.startNotYet`).
- It comes in the same release as R2.

## Out of scope

- Text written by AI.

## Code areas

- `internal/reviews`
- `web/src/reviews`

## Decisions needed

- When each side sees what the other wrote.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-r3-writing-reviews-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-r3-writing-reviews.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `r3-writing-reviews`. The pull request says `Closes #23`.
