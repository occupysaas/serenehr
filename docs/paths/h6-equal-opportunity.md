# H6: Voluntary equal-opportunity questions

Issue: [#33](https://github.com/occupysaas/serenehr/issues/33)

- **Area:** Hiring
- **Size:** Medium
- **Needs:** [H2](h2-apply.md)
- **For 0.1.0:** no

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Optional questions with the official US wording, stored apart from the application.
- Nobody who decides on hiring can see an answer. Only totals are reported.

## Out of scope

- Filing government reports.

## Code areas

- `internal/eeo`

## Decisions needed

- Who may see the totals.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-h6-equal-opportunity-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-h6-equal-opportunity.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `h6-equal-opportunity`. The pull request says `Closes #33`.
