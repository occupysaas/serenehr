# H2: Apply without an account

Issue: [#29](https://github.com/occupysaas/serenehr/issues/29)

- **Area:** Hiring
- **Size:** Large
- **Needs:** [H1](h1-jobs-careers-page.md)
- **For 0.1.0:** no
- **Unblocks:** [H3](h3-pipeline.md), [H6](h6-equal-opportunity.md), [H7](h7-open-apply.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Upload a résumé, check what was read, and send.
- Limits and spam checks that don't shut out people who use assistive programs.
- A private link that shows where the application stands.
- Applications and their files as a kind of record, with a period of its own: add them to `internal/retention`, where a test fails for a table that nobody listed.

## Out of scope

- Scoring applicants by AI.

## Code areas

- `internal/applications`
- `web/src/hiring`

## Decisions needed

- How uploaded files are made safe to open.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-h2-apply-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-h2-apply.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `h2-apply`. The pull request says `Closes #29`.
