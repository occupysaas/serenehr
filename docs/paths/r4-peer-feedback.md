# R4: Feedback from colleagues

Issue: [#24](https://github.com/occupysaas/serenehr/issues/24)

- **Area:** Reviews
- **Size:** Medium
- **Needs:** [R3](r3-writing-reviews.md)
- **For 0.1.0:** no

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Choose colleagues, ask them, and collect answers.
- Say plainly before writing who will see the name.
- No anonymous results for groups that are too small.

## Out of scope

- Feedback outside a cycle.

## Code areas

- `internal/reviews`

## Decisions needed

- The smallest group for anonymous results.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-r4-peer-feedback-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-r4-peer-feedback.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `r4-peer-feedback`. The pull request says `Closes #24`.
