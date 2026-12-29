# H4: Interviews and scorecards

Issue: [#31](https://github.com/occupysaas/serenehr/issues/31)

- **Area:** Hiring
- **Size:** Medium
- **Needs:** [H3](h3-pipeline.md)
- **For 0.1.0:** no
- **Unblocks:** [H5](h5-offer-to-hire.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Plan interviews and collect scorecards. Interviewers write theirs before seeing others.

## Out of scope

- Video calls.

## Code areas

- `web/src/hiring`

## Decisions needed

- How calendars are connected, if at all.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-h4-interviews-scorecards-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-h4-interviews-scorecards.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `h4-interviews-scorecards`. The pull request says `Closes #31`.
